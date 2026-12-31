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
export type ProjectSummary = {
  state: ProjectState;
  latest: Deployment | undefined;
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

export function isHealthy(summary: ProjectSummary | null) {
  return (
    summary?.state.kind === "running" && summary.latest?.status !== "FAILED"
  );
}

export function overallState(
  projects: { name: string; summary: ProjectSummary | null }[],
): ProjectState {
  const others = projects.filter(({ summary }) => !isHealthy(summary));
  const healthy = projects.length - others.length;
  const result = (
    kind: ProjectState["kind"],
    title: string,
    before: string,
  ) => ({
    kind,
    title,
    before,
    releaseID: null,
    after: "",
  });
  if (projects.length === 0)
    return result(
      "idle",
      "No projects yet",
      "Add a Git repository with a Dockerfile to deploy your first app.",
    );
  if (others.length === 0)
    return result(
      "running",
      "Everything is running",
      healthy === 1 ? "1 project is live." : `${healthy} projects are live.`,
    );

  const kindOf = (summary: ProjectSummary | null) =>
    !summary || summary.latest?.status === "FAILED"
      ? "attention"
      : summary.state.kind;
  const kind =
    (["attention", "busy"] as const).find((item) =>
      others.some(({ summary }) => kindOf(summary) === item),
    ) ?? "idle";
  const matching = others.filter(({ summary }) => kindOf(summary) === kind);
  const [first] = matching;
  const [one, many] = {
    attention: ["needs attention", "need attention"],
    busy: [
      `is ${first?.summary?.state.title.toLowerCase()}`,
      "are deploying or recovering",
    ],
    idle: ["is not deployed yet", "are not deployed yet"],
  }[kind];
  return result(
    kind,
    matching.length === 1
      ? `${first?.name} ${one}`
      : `${matching.length} projects ${many}`,
    healthy
      ? `${healthy} of ${projects.length} projects ${healthy === 1 ? "is" : "are"} running normally.`
      : "",
  );
}
