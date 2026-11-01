import { isCursor, isDeploymentEvent, isLogEntry } from "../deployments.ts";
import { projectIDPattern } from "../projects.ts";
import { reply } from "./local-api.ts";

const encoder = new TextEncoder();
const maximumFrame = 512 * 1024;
const maximumSession = 2 * 1024 * 1024;

function cleanFrame(
  frame: string,
  kind: "stream" | "logs",
  deploymentID: string,
  after: string,
) {
  if (frame.startsWith(":")) return { text: ": heartbeat\n\n", cursor: after };
  let event = "message",
    cursor: string | undefined;
  const values: string[] = [];
  for (const line of frame.split("\n")) {
    if (line.startsWith(":")) continue;
    const index = line.indexOf(":");
    const field = index < 0 ? line : line.slice(0, index);
    const raw = index < 0 ? "" : line.slice(index + 1);
    const value = raw.startsWith(" ") ? raw.slice(1) : raw;
    if (field === "event") event = value;
    else if (field === "data") values.push(value);
    else if (field === "id") cursor = value;
    else if (field === "retry" && /^\d{1,5}$/.test(value))
      return { text: "retry: 2000\n\n", cursor: after };
    else if (field !== "") throw new Error("Invalid event field");
  }
  if (!values.length) return { text: "", cursor: after };
  if (
    cursor !== undefined &&
    (kind !== "stream" ||
      event !== "deployment-event" ||
      !isCursor(cursor) ||
      BigInt(cursor) <= BigInt(after))
  )
    throw new Error("Invalid event cursor");
  const data: unknown = JSON.parse(values.join("\n"));
  let output: object;
  if (
    kind === "stream" &&
    event === "deployment-event" &&
    isDeploymentEvent(data) &&
    data.deployment_id.toLowerCase() === deploymentID.toLowerCase() &&
    cursor === data.id
  )
    output = {
      id: data.id,
      deployment_id: data.deployment_id,
      kind: data.kind,
      message: data.message,
      metadata: data.metadata,
      created_at: data.created_at,
    };
  else if (
    kind === "logs" &&
    event === "log" &&
    isLogEntry(data) &&
    cursor === undefined
  )
    output = { stream: data.stream, message: data.message };
  else if (
    kind === "logs" &&
    event === "log-session" &&
    typeof data === "object" &&
    data !== null &&
    "instance_id" in data &&
    typeof data.instance_id === "string" &&
    projectIDPattern.test(data.instance_id)
  )
    output = { instance_id: data.instance_id };
  else if (
    event === "done" &&
    typeof data === "object" &&
    data !== null &&
    "reason" in data &&
    ["window_complete", "eof", "limit"].includes(String(data.reason))
  )
    output = { reason: data.reason };
  else if (
    (kind === "stream" && event === "stream-error") ||
    (kind === "logs" && event === "log-error")
  )
    output = {
      error:
        kind === "stream"
          ? "Deployment events are unavailable. Reconnecting may help."
          : "Container logs are unavailable. Reconnecting may help.",
    };
  else throw new Error("Invalid event payload");
  return {
    text: `${cursor === undefined ? "" : `id: ${cursor}\n`}event: ${event}\ndata: ${JSON.stringify(output)}\n\n`,
    cursor: cursor ?? after,
  };
}

export function proxyEventStream(
  response: Response,
  kind: "stream" | "logs",
  deploymentID: string,
  signal: AbortSignal,
  startAfter = "0",
) {
  if (
    response.headers
      .get("Content-Type")
      ?.split(";")[0]
      ?.trim()
      .toLowerCase() !== "text/event-stream" ||
    !response.body ||
    !isCursor(startAfter)
  ) {
    void response.body?.cancel();
    return reply({ error: "Live updates are unavailable. Try again." }, 503);
  }
  const reader = response.body.getReader();
  let canceled = false;
  const cancel = () => {
    void reader.cancel().catch(() => {});
  };
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      signal.addEventListener("abort", cancel, { once: true });
      void (async () => {
        const decoder = new TextDecoder("utf-8", { fatal: true });
        let pending = "",
          bytes = 0,
          outputBytes = 0,
          after = startAfter;
        try {
          signal.throwIfAborted();
          while (true) {
            const chunk = await reader.read();
            signal.throwIfAborted();
            if (chunk.done) {
              pending += decoder.decode();
              if (pending.trim()) throw new Error("Incomplete event");
              break;
            }
            bytes += chunk.value.byteLength;
            if (bytes > maximumSession) throw new Error("Stream limit");
            pending += decoder.decode(chunk.value, { stream: true });
            // The Go handlers emit LF framing; reject control-bearing CR frames.
            if (pending.includes("\r"))
              throw new Error("Invalid event framing");
            let end: number;
            while ((end = pending.indexOf("\n\n")) >= 0) {
              if (end > maximumFrame) throw new Error("Event limit");
              const frame = cleanFrame(
                pending.slice(0, end),
                kind,
                deploymentID,
                after,
              );
              after = frame.cursor;
              pending = pending.slice(end + 2);
              if (frame.text && !canceled) {
                const value = encoder.encode(frame.text);
                outputBytes += value.byteLength;
                if (outputBytes > maximumSession)
                  throw new Error("Output limit");
                controller.enqueue(value);
              }
            }
            if (pending.length > maximumFrame) throw new Error("Event limit");
          }
        } catch {
          if (!canceled && !signal.aborted) {
            const event = kind === "stream" ? "stream-error" : "log-error";
            controller.enqueue(
              encoder.encode(
                `event: ${event}\ndata: {"error":"Live updates were interrupted. Reconnecting may help."}\n\n`,
              ),
            );
          }
        } finally {
          signal.removeEventListener("abort", cancel);
          await reader.cancel().catch(() => {});
          reader.releaseLock();
          if (!canceled) controller.close();
        }
      })();
    },
    cancel() {
      canceled = true;
      cancel();
    },
  });
  return new Response(body, {
    headers: {
      "Content-Type": "text/event-stream",
      "Cache-Control": "no-store",
      "X-Content-Type-Options": "nosniff",
      "X-Accel-Buffering": "no",
    },
  });
}
