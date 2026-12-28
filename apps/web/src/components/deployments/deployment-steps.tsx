"use client";

import { CircleCheck, CircleDashed, CircleX, LoaderCircle } from "lucide-react";
import { deploymentSteps, duration } from "../../lib/deployment-steps.ts";
import { isUnfinished, type Deployment } from "../../lib/deployments.ts";
import { LoadError, Timestamp } from "./presentation";
import { useDeploymentEvents } from "./use-deployment-events";

const recentCount = 5;

const states = {
  done: {
    icon: CircleCheck,
    label: "done",
    color: "text-success",
    bar: "bg-success/60",
  },
  failed: {
    icon: CircleX,
    label: "failed",
    color: "text-danger",
    bar: "bg-danger",
  },
  current: {
    icon: LoaderCircle,
    label: "in progress",
    color: "text-info motion-safe:animate-spin",
    bar: "bg-info",
  },
  waiting: {
    icon: CircleDashed,
    label: "not started",
    color: "text-muted-foreground",
    bar: "",
  },
};

export function DeploymentSteps({
  deployment,
  now,
  online,
}: {
  deployment: Deployment;
  now: number;
  online: boolean;
}) {
  const { events, error, reconnect } = useDeploymentEvents(
    deployment.id,
    online,
  );
  const steps = deploymentSteps(deployment, events ?? [], now);
  const total = steps.reduce((sum, step) => sum + (step.ms ?? 0), 0);
  const unfinished = isUnfinished(deployment.status);
  const recoveries = (events ?? [])
    .filter((event) =>
      ["INSTANCE_RECOVERED", "INSTANCE_RECOVERY_FAILED"].includes(event.kind),
    )
    .reverse();
  return (
    <div className="min-w-0 space-y-10">
      <section className="space-y-3.5" aria-labelledby="steps-heading">
        <h2 id="steps-heading" className="text-[1.0625rem] font-semibold">
          {unfinished ? "Progress" : "Where the time went"}
        </h2>
        <ol className="divide-y divide-border border-y border-border text-sm">
          {steps.map(({ name, state, ms }) => {
            const { icon: Icon, label, color, bar } = states[state];
            return (
              <li
                key={name}
                aria-current={state === "current" ? "step" : undefined}
                className="flex items-center gap-3 py-2.5"
              >
                <Icon
                  size={17}
                  className={`shrink-0 ${color}`}
                  aria-hidden="true"
                />
                <span
                  className={`w-23 shrink-0 sm:w-29 ${state === "failed" ? "font-semibold text-danger" : state === "waiting" ? "text-muted-foreground" : ""}`}
                >
                  {name}
                  <span className="sr-only">: {label}</span>
                </span>
                <span
                  aria-hidden="true"
                  className="flex h-3 min-w-0 flex-1 overflow-hidden rounded-xs bg-border"
                >
                  {ms !== null && (
                    <span
                      className={`rounded-xs ${bar}`}
                      style={{
                        width: `${Math.max(0.8, (ms / Math.max(total, 1)) * 100)}%`,
                      }}
                    />
                  )}
                </span>
                <span
                  className={`w-21 shrink-0 text-right whitespace-nowrap tabular-nums ${ms === null ? "text-muted-foreground" : ""}`}
                >
                  {ms !== null
                    ? duration(ms)
                    : state === "waiting"
                      ? unfinished
                        ? "Waiting"
                        : "Not reached"
                      : events && !unfinished && "Not timed"}
                </span>
              </li>
            );
          })}
        </ol>
        {online && error && <LoadError error={error} retry={reconnect} />}
      </section>
      {recoveries.length > 0 && (
        <section className="space-y-3.5" aria-labelledby="recoveries-heading">
          <div className="flex flex-wrap items-baseline justify-between gap-3">
            <h2
              id="recoveries-heading"
              className="text-[1.0625rem] font-semibold"
            >
              Recoveries
            </h2>
            {recoveries.length > recentCount && (
              <p className="text-[0.8125rem] text-muted-foreground">
                Latest {recentCount}
              </p>
            )}
          </div>
          <ul className="divide-y divide-border border-y border-border text-sm">
            {recoveries.slice(0, recentCount).map((event) => {
              const failed = event.kind === "INSTANCE_RECOVERY_FAILED";
              const { icon: Icon, color } = states[failed ? "failed" : "done"];
              return (
                <li key={event.id} className="flex items-start gap-3 py-2.5">
                  <Icon
                    size={17}
                    className={`mt-0.5 shrink-0 ${color}`}
                    aria-hidden="true"
                  />
                  <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">
                    {failed
                      ? event.message
                      : "The app stopped, and Shipyard started a new copy."}
                  </span>
                  <span className="shrink-0 text-secondary-foreground">
                    <Timestamp value={event.created_at} />
                  </span>
                </li>
              );
            })}
          </ul>
        </section>
      )}
    </div>
  );
}
