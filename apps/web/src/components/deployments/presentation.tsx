import {
  CircleCheck,
  CircleX,
  Clock3,
  LoaderCircle,
  type LucideIcon,
} from "lucide-react";
import {
  failureSummary,
  type Deployment,
  type DeploymentStatus,
} from "../../lib/deployments.ts";

export const actionClass =
  "inline-flex min-h-11 items-center justify-center gap-2 rounded-lg bg-primary px-4 text-sm font-semibold text-primary-foreground hover:bg-primary-hover disabled:cursor-wait disabled:opacity-60";
export const secondaryClass =
  "inline-flex min-h-11 items-center justify-center gap-2 rounded-lg border border-border-strong bg-card px-3 text-sm font-medium hover:bg-muted disabled:cursor-wait disabled:opacity-60";

const labels: Record<DeploymentStatus, string> = {
  QUEUED: "Queued",
  FETCHING_SOURCE: "Fetching source",
  BUILDING: "Building",
  STARTING: "Starting",
  HEALTH_CHECKING: "Health check",
  ACTIVATING: "Activating route",
  RUNNING: "Live",
  SUPERSEDED: "Replaced",
  FAILED: "Failed",
};
const failedSteps: Record<string, string> = {
  FETCHING_SOURCE: "source checkout",
  BUILDING: "build",
  STARTING: "start",
  HEALTH_CHECKING: "health check",
  ACTIVATING: "routing",
};
const icons: Record<DeploymentStatus, LucideIcon> = {
  QUEUED: Clock3,
  FETCHING_SOURCE: LoaderCircle,
  BUILDING: LoaderCircle,
  STARTING: LoaderCircle,
  HEALTH_CHECKING: LoaderCircle,
  ACTIVATING: LoaderCircle,
  RUNNING: CircleCheck,
  SUPERSEDED: Clock3,
  FAILED: CircleX,
};
export function DeploymentResult({ deployment }: { deployment: Deployment }) {
  const { status, failure_stage: stage } = deployment;
  const Icon = icons[status];
  const failed = status === "FAILED";
  const reason = failed ? failureSummary(deployment) : null;
  const color = failed
    ? "text-danger"
    : status === "RUNNING"
      ? "text-success"
      : "text-secondary-foreground";
  return (
    <div className="flex items-start gap-2">
      <Icon
        size={16}
        className={`mt-0.5 shrink-0 ${color}`}
        aria-hidden="true"
      />
      <div className="min-w-0">
        <p className={`font-medium ${color}`}>
          {failed && stage && failedSteps[stage]
            ? `Failed at ${failedSteps[stage]}`
            : labels[status]}
        </p>
        {reason && (
          <p className="mt-0.5 text-[0.8125rem] [overflow-wrap:anywhere] text-secondary-foreground">
            {reason}
          </p>
        )}
      </div>
    </div>
  );
}
export function StatusBadge({ status }: { status: DeploymentStatus }) {
  const Icon = icons[status];
  return (
    <span
      className={`inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-medium whitespace-nowrap ${status === "FAILED" ? "bg-danger/10 text-danger" : status === "RUNNING" ? "bg-success-subtle text-success-foreground" : "bg-muted text-secondary-foreground"}`}
    >
      <Icon size={13} aria-hidden="true" />
      {labels[status]}
    </span>
  );
}
export function Timestamp({ value }: { value: string | null }) {
  if (!value)
    return <span className="text-muted-foreground">Not recorded</span>;
  return (
    <time dateTime={value} title={new Date(value).toLocaleString()}>
      {new Date(value).toLocaleString(undefined, {
        month: "short",
        day: "numeric",
        hour: "2-digit",
        minute: "2-digit",
      })}
    </time>
  );
}
export function LoadError({
  error,
  retry,
}: {
  error: string;
  retry: () => void;
}) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-danger/30 bg-card p-4">
      <p role="alert" className="text-sm text-danger">
        {error}
      </p>
      <button type="button" onClick={retry} className={secondaryClass}>
        Retry
      </button>
    </div>
  );
}
export function Loading({ children = "Loading…" }: { children?: string }) {
  return (
    <p
      role="status"
      className="flex items-center gap-2 py-5 text-sm text-muted-foreground"
    >
      <LoaderCircle
        size={16}
        className="animate-spin motion-reduce:animate-none"
        aria-hidden="true"
      />
      {children}
    </p>
  );
}
