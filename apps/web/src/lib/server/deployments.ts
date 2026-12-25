import {
  isCursor,
  isDeployment,
  isDeploymentPage,
  isEventPage,
  isFailureOutput,
  isOverview,
  isProjectStatus,
  isRuntimeInstance,
  type RouteBinding,
} from "../deployments.ts";
import { projectIDPattern } from "../projects.ts";
import {
  BodyLimitError,
  localHostname,
  plainLocalOrigin,
  readText,
  reply,
} from "./local-api.ts";
import { proxyEventStream } from "./event-stream.ts";

export type Resource =
  | "overview"
  | "status"
  | "instances"
  | "history"
  | "deployment"
  | "failure-output"
  | "events"
  | "stream"
  | "logs";
const unavailable = "Deployment service is unavailable. Try again.";
const deploymentFields = [
  "id",
  "project_id",
  "git_url",
  "branch",
  "app_port",
  "health_path",
  "status",
  "commit_sha",
  "image_reference",
  "image_id",
  "instance_id",
  "readiness_passed",
  "readiness_attempts",
  "readiness_status_code",
  "readiness_checked_at",
  "failure_stage",
  "failure_reason",
  "started_at",
  "finished_at",
  "created_at",
  "updated_at",
];
const instanceFields = [
  "id",
  "deployment_id",
  "container_id",
  "observed_status",
  "running",
  "exit_code",
  "oom_killed",
  "host_port",
  "observed_at",
  "created_at",
  "updated_at",
  "absent_at",
  "retire_after",
];
const bindingFields = [
  "project_id",
  "deployment_id",
  "instance_id",
  "container_id",
  "host_port",
];
const desiredFields = [
  "project_id",
  "deployment_id",
  "running",
  "instance_count",
  "generation",
  "retry_after",
  "updated_at",
];
const recoveryFields = [
  "id",
  "project_id",
  "deployment_id",
  "instance_id",
  "generation",
  "status",
  "readiness_passed",
  "readiness_attempts",
  "readiness_status_code",
  "readiness_checked_at",
  "failure_reason",
  "created_at",
  "updated_at",
  "finished_at",
];

function pick(value: object, keys: string[]) {
  const record = value as Record<string, unknown>;
  return Object.fromEntries(keys.map((key) => [key, record[key]]));
}
function binding(value: RouteBinding | null) {
  return value === null ? null : pick(value, bindingFields);
}

function applicationURL(active: RouteBinding | null) {
  const template = process.env.SHIPYARD_APP_URL_TEMPLATE;
  if (!active || !template || template.split("{project}").length !== 2)
    return null;
  try {
    const url = new URL(template.replace("{project}", active.project_id));
    if (
      !["http:", "https:"].includes(url.protocol) ||
      url.username ||
      url.password ||
      url.search ||
      url.hash ||
      url.pathname !== "/" ||
      !url.hostname.startsWith(`${active.project_id}.`)
    )
      return null;
    return url.href;
  } catch {
    return null;
  }
}

function upstreamPath(resource: Resource, id?: string) {
  switch (resource) {
    case "overview":
      return "/api/overview";
    case "status":
    case "instances":
      return `/api/projects/${id}/${resource}`;
    case "history":
      return `/api/projects/${id}/deployments`;
    case "deployment":
      return `/api/deployments/${id}`;
    default:
      return `/api/deployments/${id}/${resource}`;
  }
}

function validQuery(resource: Resource, query: URLSearchParams) {
  const allowed =
    resource === "history"
      ? ["limit", "offset"]
      : resource === "events"
        ? ["after", "limit"]
        : resource === "stream"
          ? ["after"]
          : resource === "logs"
            ? ["tail", "follow", "instance_id"]
            : [];
  for (const [key, value] of query) {
    if (!allowed.includes(key) || query.getAll(key).length !== 1) return false;
    if (key === "instance_id") {
      if (!projectIDPattern.test(value)) return false;
    } else if (key === "follow") {
      if (value !== "true" && value !== "false") return false;
    } else if (key === "after") {
      if (!isCursor(value)) return false;
    } else if (
      !/^(0|[1-9][0-9]*)$/.test(value) ||
      !Number.isSafeInteger(Number(value)) ||
      (key === "limit" && (Number(value) < 1 || Number(value) > 100)) ||
      (key === "tail" && (Number(value) < 1 || Number(value) > 1000))
    )
      return false;
  }
  return true;
}

function publicResponse(
  resource: Resource,
  data: unknown,
  id: string | undefined,
  url: URL,
  queued: boolean,
) {
  if (
    (resource === "deployment" || (resource === "history" && queued)) &&
    isDeployment(data)
  ) {
    if (
      resource === "deployment" &&
      data.id.toLowerCase() !== id?.toLowerCase()
    )
      throw new Error("Wrong deployment");
    if (
      resource === "history" &&
      data.project_id.toLowerCase() !== id?.toLowerCase()
    )
      throw new Error("Wrong project");
    return pick(data, deploymentFields);
  }
  if (resource === "history" && !queued && isDeploymentPage(data)) {
    const offset = Number(url.searchParams.get("offset") ?? 0);
    if (
      data.deployments.some(
        (d) => d.project_id.toLowerCase() !== id?.toLowerCase(),
      ) ||
      (data.next_offset !== null && data.next_offset <= offset)
    )
      throw new Error("Wrong history");
    return {
      deployments: data.deployments.map((d) => pick(d, deploymentFields)),
      next_offset: data.next_offset,
    };
  }
  if (
    resource === "status" &&
    typeof data === "object" &&
    data !== null &&
    isProjectStatus({ ...data, app_url: null })
  ) {
    const status = {
      ...data,
      app_url: null,
    } as import("../deployments.ts").ProjectStatus;
    if (
      (status.active &&
        status.active.project_id.toLowerCase() !== id?.toLowerCase()) ||
      (status.desired &&
        status.desired.project_id.toLowerCase() !== id?.toLowerCase()) ||
      (status.recovery &&
        status.recovery.project_id.toLowerCase() !== id?.toLowerCase())
    )
      throw new Error("Wrong project status");
    const recovery = status.recovery;
    return {
      active: binding(status.active),
      desired: status.desired ? pick(status.desired, desiredFields) : null,
      instances: status.instances.map((i) => pick(i, instanceFields)),
      recovery: recovery
        ? {
            ...pick(recovery, recoveryFields),
            previous: binding(recovery.previous),
            target: binding(recovery.target),
          }
        : null,
      app_url: applicationURL(status.active),
    };
  }
  if (
    resource === "instances" &&
    typeof data === "object" &&
    data !== null &&
    "instances" in data &&
    Array.isArray(data.instances) &&
    data.instances.length <= 200 &&
    data.instances.every(isRuntimeInstance)
  )
    return { instances: data.instances.map((i) => pick(i, instanceFields)) };
  if (resource === "failure-output" && isFailureOutput(data))
    return { output: data.output };
  if (resource === "events" && isEventPage(data)) {
    let after = url.searchParams.get("after") ?? "0";
    for (const event of data.events) {
      if (
        event.deployment_id.toLowerCase() !== id?.toLowerCase() ||
        BigInt(event.id) <= BigInt(after)
      )
        throw new Error("Wrong event order");
      after = event.id;
    }
    if (data.next_after !== null && data.next_after !== after)
      throw new Error("Wrong event cursor");
    return {
      events: data.events.map((event) =>
        pick(event, [
          "id",
          "deployment_id",
          "kind",
          "message",
          "metadata",
          "created_at",
        ]),
      ),
      next_after: data.next_after,
    };
  }
  if (resource === "overview" && isOverview(data))
    return {
      project_count: data.project_count,
      observed_running_count: data.observed_running_count,
      unfinished_count: data.unfinished_count,
      attention_count: data.attention_count,
      recent_deployments: data.recent_deployments.map((row) => ({
        project_name: row.project_name,
        deployment: pick(row.deployment, deploymentFields),
      })),
    };
  throw new Error("Invalid deployment response");
}

export async function proxyDeployments(
  request: Request,
  resource: Resource,
  id?: string,
) {
  if (process.env.VERCEL !== undefined)
    return reply(
      { error: "Deployment management is unavailable on this deployment." },
      503,
    );
  let requestURL: URL, incoming: URL, api: URL;
  try {
    requestURL = new URL(request.url);
    const host = request.headers.get("Host");
    if (
      !localHostname(requestURL.hostname) ||
      !["http:", "https:"].includes(requestURL.protocol) ||
      !host ||
      /[\s/@?#\\]/.test(host)
    )
      throw new Error("Invalid host");
    incoming = plainLocalOrigin(`${requestURL.protocol}//${host}`);
  } catch {
    return reply(
      { error: "Deployment access is unavailable from this host." },
      403,
    );
  }
  const method = request.method === "HEAD" ? "GET" : request.method;
  if (
    request.method === "HEAD" &&
    (resource === "stream" || resource === "logs")
  )
    return reply({ error: "Use GET for live updates." }, 405);
  if (method !== "GET" && !(method === "POST" && resource === "history"))
    return reply({ error: "Method not allowed." }, 405);
  if (
    (resource !== "overview" && (!id || !projectIDPattern.test(id))) ||
    !validQuery(resource, requestURL.searchParams) ||
    (method === "POST" && requestURL.search !== "")
  )
    return reply({ error: "Check the deployment request." }, 400);
  const cursor = request.headers.get("Last-Event-ID");
  if (resource === "stream" && cursor !== null && !isCursor(cursor))
    return reply({ error: "Use a valid event cursor." }, 400);
  if (method === "POST") {
    const site = request.headers.get("Sec-Fetch-Site"),
      origin = request.headers.get("Origin");
    if (
      (site !== null && site !== "same-origin" && site !== "none") ||
      (origin !== null && origin !== incoming.origin)
    )
      return reply(
        { error: "Cross-origin deployment requests are not allowed." },
        403,
      );
  }
  try {
    api = plainLocalOrigin(
      process.env.SHIPYARD_API_URL ??
        (process.env.NODE_ENV === "production" ? "" : "http://127.0.0.1:8080"),
    );
    if (api.origin === incoming.origin || api.origin === requestURL.origin)
      throw new Error("Recursive origin");
  } catch {
    return reply({ error: unavailable }, 503);
  }
  const streaming = resource === "stream" || resource === "logs";
  const signal = AbortSignal.any([
    request.signal,
    AbortSignal.timeout(streaming ? 35000 : 4000),
  ]);
  let body: string | undefined;
  if (method === "POST") {
    if (
      request.headers
        .get("Content-Type")
        ?.split(";")[0]
        ?.trim()
        .toLowerCase() !== "application/json"
    )
      return reply({ error: "Use application/json." }, 415);
    try {
      const text = await readText(request.body, 64 * 1024, signal);
      const value: unknown = text === "" ? {} : JSON.parse(text);
      if (
        typeof value !== "object" ||
        value === null ||
        Array.isArray(value) ||
        Object.keys(value).length
      )
        throw new Error("Invalid queue body");
      body = "{}";
    } catch (error) {
      return reply(
        {
          error:
            error instanceof BodyLimitError
              ? "Deployment request is too large."
              : "Send an empty JSON object to deploy.",
        },
        error instanceof BodyLimitError ? 413 : 400,
      );
    }
  }
  const url = new URL(upstreamPath(resource, id), api);
  url.search = requestURL.search;
  const headers: Record<string, string> = {
    Accept: streaming ? "text/event-stream" : "application/json",
  };
  if (method === "POST") headers["Content-Type"] = "application/json";
  if (resource === "stream" && cursor !== null)
    headers["Last-Event-ID"] = cursor;
  try {
    const response = await fetch(url, {
      method,
      body,
      headers,
      cache: "no-store",
      redirect: "error",
      signal,
    });
    if (streaming && response.status === 200)
      return proxyEventStream(
        response,
        resource,
        id!,
        signal,
        cursor ?? requestURL.searchParams.get("after") ?? "0",
      );
    if (!streaming && response.status === (method === "POST" ? 201 : 200)) {
      const data: unknown = JSON.parse(
        await readText(response.body, 2 * 1024 * 1024, signal),
      );
      return reply(
        publicResponse(resource, data, id, requestURL, method === "POST"),
        response.status,
      );
    }
    await response.body?.cancel();
    const messages: Record<number, string> = {
      400: "Check the deployment request.",
      404: "Project or deployment not found.",
      409: "This project already has an operation in progress.",
      410: "Logs are no longer available for this instance.",
      413: "Deployment request is too large.",
      415: "Use application/json.",
      429: "Too many live streams. Close another stream and retry.",
    };
    if (messages[response.status])
      return reply({ error: messages[response.status] }, response.status);
  } catch {
    /* Keep upstream diagnostics and configuration on the server. */
  }
  return reply({ error: unavailable }, 503);
}
