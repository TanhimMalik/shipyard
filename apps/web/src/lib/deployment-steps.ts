import type { Deployment, DeploymentEvent } from "./deployments.ts";

export type DeploymentStep = {
  name: string;
  state: "done" | "failed" | "current" | "waiting";
  ms: number | null;
};

// Each step lasts from its own event until the next step's event.
const steps = [
  ["QUEUED", "Queue", "DEPLOYMENT_CREATED"],
  ["FETCHING_SOURCE", "Source", "SOURCE_FETCH_STARTED"],
  ["BUILDING", "Build", "BUILD_STARTED"],
  ["STARTING", "Start", "INSTANCE_STARTING"],
  ["HEALTH_CHECKING", "Health check", "HEALTH_CHECK_STARTED"],
  ["ACTIVATING", "Route", "ACTIVATION_STARTED"],
] as const;

export function deploymentSteps(
  deployment: Deployment,
  events: DeploymentEvent[],
  now: number,
): DeploymentStep[] {
  const failed = deployment.status === "FAILED";
  const stage = failed ? deployment.failure_stage : deployment.status;
  const position = steps.findIndex(([status]) => status === stage);
  const reached = position === -1 ? steps.length : position;
  const starts = steps.map(([, , kind]) => {
    const event = events.find((item) => item.kind === kind);
    return event ? Date.parse(event.created_at) : null;
  });
  const finish = deployment.finished_at
    ? Date.parse(deployment.finished_at)
    : now;

  return steps.map(([, name], index) => {
    const start = starts[index] ?? null;
    const isLast = index === reached || index === steps.length - 1;
    const end = starts[index + 1] ?? (isLast ? finish : null);
    return {
      name,
      state:
        index < reached
          ? "done"
          : index > reached
            ? "waiting"
            : failed
              ? "failed"
              : "current",
      ms:
        index > reached || start === null || end === null
          ? null
          : Math.max(0, end - start),
    };
  });
}

export function duration(ms: number) {
  const seconds = ms / 1000;
  if (seconds < 0.05) return "<0.1s";
  if (seconds < 59.95) return `${seconds.toFixed(1)}s`;
  const whole = Math.round(seconds);
  return `${Math.floor(whole / 60)}m ${whole % 60}s`;
}
