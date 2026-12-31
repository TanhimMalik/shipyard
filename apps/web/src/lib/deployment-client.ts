import {
  isDeployment,
  isDeploymentPage,
  isEventPage,
  isFailureOutput,
  isOverview,
  isProjectStatus,
  type Deployment,
  type DeploymentPage,
  type EventPage,
  type FailureOutput,
  type Overview,
  type ProjectStatus,
} from "./deployments.ts";
import { projectState, type ProjectSummary } from "./project-state.ts";

export class DeploymentRequestError extends Error {
  status: number;
  constructor(message: string, status: number) {
    super(message);
    this.name = "DeploymentRequestError";
    this.status = status;
  }
}

async function requestData<T>(
  path: string,
  valid: (value: unknown) => value is T,
  signal?: AbortSignal,
  post = false,
): Promise<T> {
  const controller = new AbortController();
  const abort = () => controller.abort();
  if (signal?.aborted) abort();
  else signal?.addEventListener("abort", abort, { once: true });
  const timeout = setTimeout(abort, 6000);
  const fallback = post
    ? "Could not confirm deployment. Check history before trying again."
    : "Deployment service is unavailable. Try again.";
  try {
    const response = await fetch(path, {
      method: post ? "POST" : "GET",
      cache: "no-store",
      signal: controller.signal,
      ...(post
        ? { headers: { "Content-Type": "application/json" }, body: "{}" }
        : {}),
    });
    const reader = response.body?.getReader();
    const chunks: Uint8Array[] = [];
    let bytes = 0;
    const cancelRead = () => {
      void reader?.cancel().catch(() => {});
    };
    controller.signal.addEventListener("abort", cancelRead, { once: true });
    try {
      if (reader)
        while (true) {
          const chunk = await reader.read();
          controller.signal.throwIfAborted();
          if (chunk.done) break;
          bytes += chunk.value.byteLength;
          if (bytes > 2 * 1024 * 1024) {
            await reader.cancel();
            throw new Error("Response too large");
          }
          chunks.push(chunk.value);
        }
    } finally {
      controller.signal.removeEventListener("abort", cancelRead);
      reader?.releaseLock();
    }
    const data = new Uint8Array(bytes);
    let offset = 0;
    for (const chunk of chunks) {
      data.set(chunk, offset);
      offset += chunk.byteLength;
    }
    const value: unknown = JSON.parse(
      new TextDecoder("utf-8", { fatal: true }).decode(data),
    );
    if (!response.ok) {
      const message =
        typeof value === "object" &&
        value !== null &&
        "error" in value &&
        typeof value.error === "string" &&
        value.error.length <= 200
          ? value.error
          : fallback;
      throw new DeploymentRequestError(message, response.status);
    }
    if (!valid(value)) throw new Error("Invalid deployment data");
    return value;
  } catch (error) {
    if (error instanceof DeploymentRequestError) throw error;
    throw new DeploymentRequestError(fallback, 503);
  } finally {
    clearTimeout(timeout);
    signal?.removeEventListener("abort", abort);
  }
}

export function getOverview(signal?: AbortSignal): Promise<Overview> {
  return requestData("/api/overview", isOverview, signal);
}
export function getProjectStatus(
  id: string,
  signal?: AbortSignal,
): Promise<ProjectStatus> {
  return requestData(
    `/api/projects/${encodeURIComponent(id)}/status`,
    isProjectStatus,
    signal,
  );
}
export async function getProjectSummary(
  id: string,
  signal?: AbortSignal,
): Promise<ProjectSummary> {
  const [status, history] = await Promise.all([
    getProjectStatus(id, signal),
    listDeployments(id, 0, signal),
  ]);
  return {
    state: projectState(status, history.deployments, Date.now()),
    latest: history.deployments[0],
  };
}
export function getDeployment(
  id: string,
  signal?: AbortSignal,
): Promise<Deployment> {
  return requestData(
    `/api/deployments/${encodeURIComponent(id)}`,
    isDeployment,
    signal,
  );
}
export function getFailureOutput(
  id: string,
  signal?: AbortSignal,
): Promise<FailureOutput> {
  return requestData(
    `/api/deployments/${encodeURIComponent(id)}/failure-output`,
    isFailureOutput,
    signal,
  );
}
export function listDeployments(
  projectID: string,
  offset = 0,
  signal?: AbortSignal,
): Promise<DeploymentPage> {
  return requestData(
    `/api/projects/${encodeURIComponent(projectID)}/deployments?limit=20&offset=${offset}`,
    isDeploymentPage,
    signal,
  );
}
export function queueDeployment(
  projectID: string,
  signal?: AbortSignal,
): Promise<Deployment> {
  return requestData(
    `/api/projects/${encodeURIComponent(projectID)}/deployments`,
    isDeployment,
    signal,
    true,
  );
}
export function listEvents(
  id: string,
  after = "0",
  signal?: AbortSignal,
): Promise<EventPage> {
  return requestData(
    `/api/deployments/${encodeURIComponent(id)}/events?after=${encodeURIComponent(after)}&limit=100`,
    isEventPage,
    signal,
  );
}
