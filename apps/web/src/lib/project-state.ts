import {
  instanceState,
  isUnfinished,
  type Deployment,
  type DeploymentStatus,
  type ProjectStatus,
  type RuntimeInstance,
} from "./deployments.ts";

export type ProjectState = {
  kind: "running" | "busy" | "attention" | "idle";
  title: string;
  before: string;
  releaseID: string | null;
  after: string;
};

// Builds pause container checks, so only a much older check is out of date.
const staleAfter = 10 * 60 * 1000;

const steps: Partial<Record<DeploymentStatus, string>> = {
  QUEUED: "Waiting to start",
  FETCHING_SOURCE: "Fetching the source for",
  BUILDING: "Building",
  STARTING: "Starting",
  HEALTH_CHECKING: "Checking the health of",
  ACTIVATING: "Switching traffic to",
};

export function elapsed(from: string | number, to: string | number) {
  const seconds = Math.max(
    1,
    Math.floor((new Date(to).getTime() - new Date(from).getTime()) / 1000),
  );
  const [unit, size] = (
    [
      ["day", 86_400],
      ["hour", 3600],
      ["minute", 60],
    ] as const
  ).find(([, size]) => seconds >= size) ?? ["second", 1];
  const count = Math.floor(seconds / size);
  return `${count} ${unit}${count === 1 ? "" : "s"}`;
}

function whyStopped(instance: RuntimeInstance) {
  if (instance.absent_at) return "The container is missing.";
  if (instance.oom_killed) return "The container ran out of memory.";
  if (instance.running)
    return `The container is ${instance.observed_status ?? "not ready"}.`;
  return instance.exit_code === null
    ? "The container stopped."
    : `The container stopped with exit code ${instance.exit_code}.`;
}

export function projectState(
  { active, desired, instances, recovery }: ProjectStatus,
  deployments: Deployment[],
  now: number,
): ProjectState {
  const instance = instances.find((item) => item.id === active?.instance_id);
  const running = instanceState(instance) === "Running";
  const pending = deployments.find((item) => isUnfinished(item.status));

  if (pending)
    return {
      kind: "busy",
      title: "Deploying",
      before: steps[pending.status] ?? "Deploying",
      releaseID: pending.id,
      after: !active
        ? "."
        : running
          ? ". The current release stays live until it is ready."
          : ". The current release is not running.",
    };

  if (!active)
    return {
      kind: "idle",
      title: "Not deployed yet",
      before: deployments.length
        ? "No deployment has succeeded yet. The list below shows why."
        : "Deploy this project to give it an address.",
      releaseID: null,
      after: "",
    };

  const releaseID = active.deployment_id;
  if (recovery && !["FAILED", "COMPLETE"].includes(recovery.status))
    return {
      kind: "busy",
      title: "Recovering",
      before: `${instance && !running ? `${whyStopped(instance)} ` : ""}Shipyard is starting a new copy of`,
      releaseID,
      after: ".",
    };

  const checkedAt = instance?.absent_at ? now : instance?.observed_at;
  if (
    !instance ||
    !checkedAt ||
    now - new Date(checkedAt).getTime() > staleAfter
  )
    return {
      kind: "attention",
      title: "Status unknown",
      before: "Shipyard has not checked release",
      releaseID,
      after: checkedAt ? ` for ${elapsed(checkedAt, now)}.` : " yet.",
    };

  if (!running) {
    const retry = desired?.retry_after;
    return {
      kind: "attention",
      title: "Not running",
      before: "Release",
      releaseID,
      after: [
        ` is down. ${whyStopped(instance)}`,
        retry && recovery?.failure_reason,
        retry &&
          (new Date(retry).getTime() > now
            ? `Shipyard tries again in ${elapsed(now, retry)}.`
            : "Shipyard will try again soon."),
      ]
        .filter(Boolean)
        .join(" "),
    };
  }

  const liveSince = deployments.find(
    (item) => item.id === releaseID,
  )?.finished_at;
  return {
    kind: "running",
    title: "Running",
    before: "Release",
    releaseID,
    after: liveSince
      ? ` has been live for ${elapsed(liveSince, now)}.`
      : " is live.",
  };
}
