"use client";

import { Pause, Play, RotateCw, Terminal } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import {
  isLogEntry,
  withoutTerminalCodes,
  type LogEntry,
} from "../../lib/deployments.ts";

type Line = LogEntry & { key: string };
const maxFrames = 1000,
  maxCharacters = 512 * 1024;
type LogPanelProps = { deploymentID: string; instanceID?: string };
export function LogPanel(props: LogPanelProps) {
  return (
    <LogPanelContent
      key={`${props.deploymentID}:${props.instanceID ?? "active"}`}
      {...props}
    />
  );
}
function LogPanelContent({ deploymentID, instanceID }: LogPanelProps) {
  const [lines, setLines] = useState<Line[]>([]);
  const [paused, setPaused] = useState(false);
  const [revision, setRevision] = useState(0);
  const [status, setStatus] = useState("Connecting…");
  const [filter, setFilter] = useState("all");
  const [follow, setFollow] = useState(true);
  const output = useRef<HTMLPreElement | null>(null);
  useEffect(() => {
    if (paused) return;
    const query = new URLSearchParams({ tail: "200", follow: "true" });
    if (instanceID) query.set("instance_id", instanceID);
    const source = new EventSource(
      `/api/deployments/${encodeURIComponent(deploymentID)}/logs?${query}`,
    );
    let finished = false,
      activeSession = false,
      failures = 0,
      session = 0,
      sequence = 0;
    let buffered: Line[] = [];
    const stop = (message: string) => {
      finished = true;
      source.close();
      setStatus(message);
    };
    source.addEventListener("log-session", (event) => {
      try {
        const data: unknown = JSON.parse((event as MessageEvent).data);
        if (
          typeof data !== "object" ||
          data === null ||
          !("instance_id" in data) ||
          typeof data.instance_id !== "string" ||
          data.instance_id.length !== 36
        )
          throw new Error("Invalid session");
        // Docker chunks can be grouped differently on replay. Start each bounded
        // session from its latest tail instead of appending duplicate output.
        buffered = [];
        session++;
        sequence = 0;
        setLines([]);
        activeSession = true;
        failures = 0;
        setStatus("Following container output");
      } catch {
        stop("Could not read this log stream. Reconnect to try again.");
      }
    });
    source.addEventListener("log", (event) => {
      try {
        const entry: unknown = JSON.parse((event as MessageEvent).data);
        if (!activeSession || !isLogEntry(entry))
          throw new Error("Invalid log entry");
        buffered.push({ ...entry, key: `${session}:${sequence++}` });
        let size = buffered.reduce((sum, line) => sum + line.message.length, 0);
        while (buffered.length > maxFrames || size > maxCharacters) {
          const removed = buffered.shift();
          if (removed) size -= removed.message.length;
        }
        setLines([...buffered]);
      } catch {
        stop("Could not read this log stream. Reconnect to try again.");
      }
    });
    source.addEventListener("log-error", () =>
      stop("Container logs are unavailable. Check the instance and reconnect."),
    );
    source.addEventListener("done", (event) => {
      try {
        const data = JSON.parse((event as MessageEvent).data) as {
          reason?: string;
        };
        if (data.reason === "window_complete") {
          activeSession = false;
          setStatus("Reconnecting to container output…");
          return;
        }
        stop(
          data.reason === "limit"
            ? "Output limit reached. Reconnect for the latest output."
            : "Container output ended.",
        );
      } catch {
        stop("Log stream ended.");
      }
    });
    source.onerror = () => {
      if (finished) return;
      if (source.readyState === EventSource.CLOSED) {
        stop("Container logs are unavailable. Check the engine and reconnect.");
        return;
      }
      failures++;
      if (failures >= 3)
        stop("Could not connect to container logs. Reconnect to try again.");
      else setStatus("Reconnecting to container output…");
    };
    return () => {
      finished = true;
      source.close();
    };
  }, [deploymentID, instanceID, paused, revision]);
  useEffect(() => {
    if (follow && output.current)
      output.current.scrollTop = output.current.scrollHeight;
  }, [lines, follow]);
  const visible = lines.filter(
    (line) => filter === "all" || filter === line.stream,
  );
  return (
    <section
      aria-labelledby="container-output-heading"
      className="overflow-hidden rounded-lg border border-border bg-card"
    >
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border px-4 py-3">
        <div className="flex items-center gap-2">
          <Terminal size={16} aria-hidden="true" />
          <h2 id="container-output-heading" className="text-sm font-medium">
            Container output
          </h2>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <label className="sr-only" htmlFor="log-stream-filter">
            Output stream
          </label>
          <select
            id="log-stream-filter"
            value={filter}
            onChange={(event) => setFilter(event.target.value)}
            className="min-h-9 rounded-md border border-border-strong bg-background px-2 text-xs"
          >
            <option value="all">All output</option>
            <option value="stdout">stdout</option>
            <option value="stderr">stderr</option>
          </select>
          <button
            type="button"
            onClick={() => {
              setPaused((value) => !value);
              setStatus(paused ? "Connecting…" : "Paused");
            }}
            className="inline-flex min-h-9 items-center gap-1.5 rounded-md border border-border-strong px-2 text-xs hover:bg-muted"
          >
            {paused ? (
              <Play size={13} aria-hidden="true" />
            ) : (
              <Pause size={13} aria-hidden="true" />
            )}
            {paused ? "Resume" : "Pause"}
          </button>
          <button
            type="button"
            disabled={paused}
            onClick={() => {
              setLines([]);
              setStatus("Connecting…");
              setRevision((n) => n + 1);
            }}
            className="inline-flex min-h-9 items-center gap-1.5 rounded-md border border-border-strong px-2 text-xs hover:bg-muted disabled:opacity-50"
          >
            <RotateCw size={13} aria-hidden="true" />
            Reconnect
          </button>
        </div>
      </div>
      <pre
        ref={output}
        tabIndex={0}
        aria-label="Docker container logs"
        className="h-80 overflow-auto bg-terminal p-4 font-mono text-xs leading-6 text-terminal-foreground"
      >
        {visible.length ? (
          visible.map((line) => (
            <span
              key={line.key}
              className="break-all whitespace-pre-wrap"
              title={line.stream}
            >
              {withoutTerminalCodes(line.message)}
            </span>
          ))
        ) : (
          <span className="text-terminal-foreground/60">
            {paused
              ? "Output is paused."
              : "Waiting for container output. Logs appear once a managed container is available."}
          </span>
        )}
      </pre>
      <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border px-4 py-2 text-xs text-muted-foreground">
        <p role="status">{status}</p>
        <label className="flex min-h-8 items-center gap-2">
          <input
            type="checkbox"
            checked={follow}
            onChange={(event) => setFollow(event.target.checked)}
            className="accent-primary"
          />
          Follow output
        </label>
      </div>
      <p className="border-t border-border px-4 py-2 text-xs text-muted-foreground">
        Live Docker stdout/stderr, starting with the latest 200 lines. Reconnect
        refreshes the tail.
      </p>
    </section>
  );
}
