import { projectIDPattern } from "./projects.ts";

export const deploymentStatuses = [
  "QUEUED",
  "FETCHING_SOURCE",
  "BUILDING",
  "STARTING",
  "HEALTH_CHECKING",
  "ACTIVATING",
  "RUNNING",
  "SUPERSEDED",
  "FAILED",
] as const;
export type DeploymentStatus = (typeof deploymentStatuses)[number];
export type Deployment = {
  id: string;
  project_id: string;
  git_url: string;
  branch: string;
  app_port: number;
  health_path: string;
  status: DeploymentStatus;
  commit_sha: string | null;
  image_reference: string | null;
  image_id: string | null;
  instance_id: string | null;
  readiness_passed: boolean | null;
  readiness_attempts: number | null;
  readiness_status_code: number | null;
  readiness_checked_at: string | null;
  failure_stage: string | null;
  failure_reason: string | null;
  started_at: string | null;
  finished_at: string | null;
  created_at: string;
  updated_at: string;
};
export type DeploymentPage = {
  deployments: Deployment[];
  next_offset: number | null;
};
export type RouteBinding = {
  project_id: string;
  deployment_id: string;
  instance_id: string;
  container_id: string;
  host_port: number;
};
export type RuntimeInstance = {
  id: string;
  deployment_id: string;
  container_id: string | null;
  observed_status: string | null;
  running: boolean | null;
  exit_code: number | null;
  oom_killed: boolean | null;
  host_port: number | null;
  observed_at: string | null;
  created_at: string;
  updated_at: string;
  absent_at: string | null;
  retire_after: string | null;
};
export type DesiredApp = {
  project_id: string;
  deployment_id: string;
  running: boolean;
  instance_count: number;
  generation: number;
  retry_after: string | null;
  updated_at: string;
};
export type Recovery = {
  id: string;
  project_id: string;
  deployment_id: string;
  instance_id: string;
  generation: number;
  status: "STARTING" | "HEALTH_CHECKING" | "ACTIVATING" | "FAILED" | "COMPLETE";
  previous: RouteBinding;
  target: RouteBinding | null;
  readiness_passed: boolean | null;
  readiness_attempts: number | null;
  readiness_status_code: number | null;
  readiness_checked_at: string | null;
  failure_reason: string | null;
  created_at: string;
  updated_at: string;
  finished_at: string | null;
};
export type ProjectStatus = {
  active: RouteBinding | null;
  desired: DesiredApp | null;
  instances: RuntimeInstance[];
  recovery: Recovery | null;
  app_url: string | null;
};
export type DeploymentEvent = {
  id: string;
  deployment_id: string;
  kind: string;
  message: string;
  metadata: Record<string, unknown>;
  created_at: string;
};
export type EventPage = {
  events: DeploymentEvent[];
  next_after: string | null;
};
export type Overview = {
  project_count: number;
  observed_running_count: number;
  unfinished_count: number;
  attention_count: number;
  recent_deployments: { project_name: string; deployment: Deployment }[];
};
export type FailureOutput = { output: string | null };
export type LogEntry = { stream: "stdout" | "stderr"; message: string };

type RecordValue = Record<string, unknown>;
function record(value: unknown): value is RecordValue {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}
function text(value: unknown, max = 2048): value is string {
  return typeof value === "string" && value.length > 0 && value.length <= max;
}
function id(value: unknown): value is string {
  return text(value, 36) && projectIDPattern.test(value);
}
function date(value: unknown): value is string {
  return text(value, 64) && Number.isFinite(Date.parse(value));
}
function integer(
  value: unknown,
  min = 0,
  max = Number.MAX_SAFE_INTEGER,
): value is number {
  return (
    typeof value === "number" &&
    Number.isSafeInteger(value) &&
    value >= min &&
    value <= max
  );
}
function nullable(value: unknown, check: (value: unknown) => boolean) {
  return value === null || check(value);
}
function bool(value: unknown): value is boolean {
  return typeof value === "boolean";
}
function port(value: unknown) {
  return integer(value, 1, 65535);
}
function container(value: unknown) {
  return typeof value === "string" && /^[0-9a-f]{64}$/.test(value);
}
function safeURL(value: unknown, httpsOnly = false) {
  if (!text(value)) return false;
  try {
    const url = new URL(value);
    return (
      (url.protocol === "https:" || (!httpsOnly && url.protocol === "http:")) &&
      !url.username &&
      !url.password
    );
  } catch {
    return false;
  }
}
export function isCursor(value: unknown): value is string {
  return (
    typeof value === "string" &&
    /^(0|[1-9][0-9]{0,18})$/.test(value) &&
    BigInt(value) <= 9223372036854775807n
  );
}
export function isDeployment(value: unknown): value is Deployment {
  if (
    !record(value) ||
    !id(value.id) ||
    !id(value.project_id) ||
    !safeURL(value.git_url, true) ||
    !text(value.branch, 255) ||
    !port(value.app_port) ||
    !text(value.health_path, 2048) ||
    !deploymentStatuses.includes(value.status as DeploymentStatus) ||
    !date(value.created_at) ||
    !date(value.updated_at)
  )
    return false;
  return (
    nullable(
      value.commit_sha,
      (v) => typeof v === "string" && /^(?:[0-9a-f]{40}|[0-9a-f]{64})$/.test(v),
    ) &&
    nullable(value.image_reference, (v) => text(v, 512)) &&
    nullable(
      value.image_id,
      (v) => typeof v === "string" && /^sha256:[0-9a-f]{64}$/.test(v),
    ) &&
    nullable(value.instance_id, id) &&
    nullable(value.readiness_passed, bool) &&
    nullable(value.readiness_attempts, (v) => integer(v, 1, 2147483647)) &&
    nullable(value.readiness_status_code, (v) => integer(v, 0, 999)) &&
    nullable(value.readiness_checked_at, date) &&
    nullable(value.failure_stage, (v) => text(v, 64)) &&
    nullable(value.failure_reason, (v) => text(v, 1024)) &&
    nullable(value.started_at, date) &&
    nullable(value.finished_at, date)
  );
}
export function isDeploymentPage(value: unknown): value is DeploymentPage {
  return (
    record(value) &&
    Array.isArray(value.deployments) &&
    value.deployments.length <= 100 &&
    value.deployments.every(isDeployment) &&
    nullable(
      value.next_offset,
      (v) => integer(v, 1) && (value.deployments as unknown[]).length > 0,
    )
  );
}
export function isRouteBinding(value: unknown): value is RouteBinding {
  return (
    record(value) &&
    id(value.project_id) &&
    id(value.deployment_id) &&
    id(value.instance_id) &&
    container(value.container_id) &&
    port(value.host_port)
  );
}
export function isRuntimeInstance(value: unknown): value is RuntimeInstance {
  return (
    record(value) &&
    id(value.id) &&
    id(value.deployment_id) &&
    nullable(value.container_id, container) &&
    nullable(value.observed_status, (v) =>
      [
        "created",
        "running",
        "paused",
        "restarting",
        "removing",
        "exited",
        "dead",
      ].includes(String(v)),
    ) &&
    nullable(value.running, bool) &&
    nullable(value.exit_code, (v) => integer(v, -2147483648, 2147483647)) &&
    nullable(value.oom_killed, bool) &&
    nullable(value.host_port, port) &&
    nullable(value.observed_at, date) &&
    date(value.created_at) &&
    date(value.updated_at) &&
    nullable(value.absent_at, date) &&
    nullable(value.retire_after, date)
  );
}
export function isDesiredApp(value: unknown): value is DesiredApp {
  return (
    record(value) &&
    id(value.project_id) &&
    id(value.deployment_id) &&
    bool(value.running) &&
    integer(value.instance_count, 0, 1) &&
    value.instance_count === (value.running ? 1 : 0) &&
    integer(value.generation, 1) &&
    nullable(value.retry_after, date) &&
    date(value.updated_at)
  );
}
export function isRecovery(value: unknown): value is Recovery {
  return (
    record(value) &&
    !("token" in value) &&
    id(value.id) &&
    id(value.project_id) &&
    id(value.deployment_id) &&
    id(value.instance_id) &&
    integer(value.generation, 1) &&
    [
      "STARTING",
      "HEALTH_CHECKING",
      "ACTIVATING",
      "FAILED",
      "COMPLETE",
    ].includes(String(value.status)) &&
    isRouteBinding(value.previous) &&
    nullable(value.target, isRouteBinding) &&
    nullable(value.readiness_passed, bool) &&
    nullable(value.readiness_attempts, (v) => integer(v, 1)) &&
    nullable(value.readiness_status_code, (v) => integer(v, 0, 999)) &&
    nullable(value.readiness_checked_at, date) &&
    nullable(value.failure_reason, (v) => text(v, 1024)) &&
    date(value.created_at) &&
    date(value.updated_at) &&
    nullable(value.finished_at, date) &&
    value.previous.project_id === value.project_id &&
    value.previous.deployment_id === value.deployment_id &&
    value.previous.instance_id !== value.instance_id &&
    (value.target === null ||
      (isRouteBinding(value.target) &&
        value.target.project_id === value.project_id &&
        value.target.deployment_id === value.deployment_id &&
        value.target.instance_id === value.instance_id))
  );
}
export function isProjectStatus(value: unknown): value is ProjectStatus {
  return (
    record(value) &&
    nullable(value.active, isRouteBinding) &&
    nullable(value.desired, isDesiredApp) &&
    Array.isArray(value.instances) &&
    value.instances.length <= 1000 &&
    value.instances.every(isRuntimeInstance) &&
    nullable(value.recovery, isRecovery) &&
    nullable(value.app_url, safeURL)
  );
}
export function isDeploymentEvent(value: unknown): value is DeploymentEvent {
  return (
    record(value) &&
    isCursor(value.id) &&
    value.id !== "0" &&
    id(value.deployment_id) &&
    text(value.kind, 80) &&
    text(value.message, 1024) &&
    record(value.metadata) &&
    JSON.stringify(value.metadata).length <= 4096 &&
    date(value.created_at)
  );
}
export function isEventPage(value: unknown): value is EventPage {
  return (
    record(value) &&
    Array.isArray(value.events) &&
    value.events.length <= 100 &&
    value.events.every(isDeploymentEvent) &&
    nullable(value.next_after, isCursor)
  );
}
export function isOverview(value: unknown): value is Overview {
  return (
    record(value) &&
    [
      "project_count",
      "observed_running_count",
      "unfinished_count",
      "attention_count",
    ].every((k) => integer(value[k])) &&
    (value.observed_running_count as number) <=
      (value.project_count as number) &&
    (value.attention_count as number) <= (value.project_count as number) &&
    Array.isArray(value.recent_deployments) &&
    value.recent_deployments.length <= 20 &&
    value.recent_deployments.every(
      (v) =>
        record(v) && text(v.project_name, 100) && isDeployment(v.deployment),
    )
  );
}
export function isFailureOutput(value: unknown): value is FailureOutput {
  return record(value) && nullable(value.output, (v) => text(v, 65536));
}
export function withoutTerminalCodes(value: string) {
  return value.replace(/\u001b\[[0-?]*[ -/]*[@-~]/g, "");
}
export type OutputLine = { time: string | null; text: string };
// Docker puts a UTC timestamp before each line of container output.
export function outputLines(value: string): OutputLine[] {
  return withoutTerminalCodes(value)
    .replace(/\r?\n$/, "")
    .split(/\r?\n/)
    .map((line) => {
      const match =
        /^(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d)(?:\.\d+)?Z(?: (.*))?$/.exec(line);
      return match
        ? { time: `${match[1]}Z`, text: match[2] ?? "" }
        : { time: null, text: line };
    });
}
export function isLogEntry(value: unknown): value is LogEntry {
  return (
    record(value) &&
    (value.stream === "stdout" || value.stream === "stderr") &&
    typeof value.message === "string" &&
    value.message.length <= 65536
  );
}
export function failureSummary(deployment: Deployment) {
  if (
    deployment.readiness_status_code === null ||
    deployment.failure_reason !==
      "Application did not become ready before the readiness deadline."
  )
    return deployment.failure_reason;
  return deployment.readiness_status_code === 0
    ? `Last check: no answer on port ${deployment.app_port}.`
    : `Last check: ${deployment.health_path} returned ${deployment.readiness_status_code}.`;
}
export function isUnfinished(status: DeploymentStatus) {
  return status !== "RUNNING" && status !== "SUPERSEDED" && status !== "FAILED";
}
export function instanceState(instance?: RuntimeInstance | null) {
  if (!instance) return "Not observed";
  if (instance.absent_at) return "Missing";
  if (instance.running === null) return "Not observed";
  if (instance.running && instance.observed_status === "running")
    return "Running";
  return instance.observed_status
    ? instance.observed_status.charAt(0).toUpperCase() +
        instance.observed_status.slice(1)
    : "Stopped";
}
