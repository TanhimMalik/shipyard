import { Check, Circle, LoaderCircle, X } from "lucide-react";
import type { Deployment } from "../../lib/deployments.ts";

const stages = [
  ["QUEUED", "Queue"],
  ["FETCHING_SOURCE", "Source"],
  ["BUILDING", "Build"],
  ["STARTING", "Start"],
  ["HEALTH_CHECKING", "Readiness"],
  ["ACTIVATING", "Route"],
  ["RUNNING", "Activated"],
] as const;
export function DeploymentStages({ deployment }: { deployment: Deployment }) {
  const current =
    deployment.status === "FAILED"
      ? deployment.failure_stage
      : deployment.status === "SUPERSEDED"
        ? "RUNNING"
        : deployment.status;
  const position = stages.findIndex(([stage]) => stage === current);
  return (
    <section
      className="rounded-lg border border-border bg-card p-4 sm:p-5"
      aria-labelledby="deployment-progress"
    >
      <h2 id="deployment-progress" className="text-sm font-semibold">
        Deployment progress
      </h2>
      <ol className="mt-4 grid grid-cols-2 gap-x-3 gap-y-4 @min-[30rem]:grid-cols-4 @min-[38rem]:grid-cols-7">
        {stages.map(([stage, label], index) => {
          const failed = deployment.status === "FAILED" && index === position;
          const complete =
            index < position || (stage === "RUNNING" && index === position);
          const active = !failed && !complete && index === position;
          return (
            <li
              key={stage}
              className="min-w-0"
              aria-current={active || failed ? "step" : undefined}
            >
              <span
                aria-hidden="true"
                className={`mb-2 block h-0.5 rounded-full ${failed ? "bg-danger" : complete ? "bg-success" : active ? "bg-info" : "bg-border-strong"}`}
              />
              <span
                className={`inline-flex items-center gap-1.5 text-xs font-medium ${failed ? "text-danger" : complete ? "text-success" : active ? "text-info" : "text-muted-foreground"}`}
              >
                {failed ? (
                  <X size={13} aria-hidden="true" />
                ) : complete ? (
                  <Check size={13} aria-hidden="true" />
                ) : active ? (
                  <LoaderCircle
                    size={13}
                    className="motion-safe:animate-spin"
                    aria-hidden="true"
                  />
                ) : (
                  <Circle size={11} aria-hidden="true" />
                )}
                {label}
                <span className="sr-only">
                  :{" "}
                  {failed
                    ? "failed"
                    : complete
                      ? "completed"
                      : active
                        ? "in progress"
                        : "not started"}
                </span>
              </span>
            </li>
          );
        })}
      </ol>
    </section>
  );
}
