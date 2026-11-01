import { Check, ChevronRight, LoaderCircle, X } from "lucide-react";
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
    <ol
      aria-label="Deployment stages"
      className="flex flex-wrap items-center gap-1.5 rounded-lg border border-border bg-card p-4"
    >
      {stages.map(([stage, label], index) => {
        const failed = deployment.status === "FAILED" && index === position;
        const complete =
          index < position || (stage === "RUNNING" && index === position);
        const active = !failed && !complete && index === position;
        return (
          <li
            key={stage}
            className="flex items-center gap-1.5"
            aria-current={active || failed ? "step" : undefined}
          >
            {index > 0 && (
              <ChevronRight
                size={13}
                className="text-muted-foreground"
                aria-hidden="true"
              />
            )}
            <span
              className={`inline-flex items-center gap-1.5 rounded-md px-2 py-1.5 text-xs ${failed ? "bg-danger/10 text-danger" : complete ? "text-success" : active ? "bg-muted text-foreground" : "text-muted-foreground"}`}
            >
              {failed ? (
                <X size={13} aria-hidden="true" />
              ) : complete ? (
                <Check size={13} aria-hidden="true" />
              ) : active ? (
                <LoaderCircle size={13} aria-hidden="true" />
              ) : null}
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
  );
}
