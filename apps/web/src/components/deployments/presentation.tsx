import { CircleCheck, CircleX, Clock3, LoaderCircle } from "lucide-react";
import type { DeploymentStatus } from "../../lib/deployments.ts";

export const actionClass =
  "inline-flex min-h-11 items-center justify-center gap-2 rounded-lg bg-primary px-4 text-sm font-semibold text-primary-foreground hover:bg-primary-hover disabled:cursor-wait disabled:opacity-60";
export const secondaryClass =
  "inline-flex min-h-11 items-center justify-center gap-2 rounded-lg border border-border-strong bg-card px-3 text-sm font-medium hover:bg-muted disabled:cursor-wait disabled:opacity-60";

const labels: Record<DeploymentStatus, string> = {
  QUEUED: "Queued",
  FETCHING_SOURCE: "Fetching source",
  BUILDING: "Building",
  STARTING: "Starting",
  HEALTH_CHECKING: "Checking readiness",
  ACTIVATING: "Activating route",
  RUNNING: "Activated",
  SUPERSEDED: "Superseded",
  FAILED: "Failed",
};
export function StatusBadge({ status }: { status: DeploymentStatus }) {
  const Icon =
    status === "FAILED"
      ? CircleX
      : status === "RUNNING"
        ? CircleCheck
        : status === "SUPERSEDED" || status === "QUEUED"
          ? Clock3
          : LoaderCircle;
  return (
    <span
      className={`inline-flex items-center gap-1.5 rounded-md border px-2 py-1 text-xs font-medium whitespace-nowrap ${status === "FAILED" ? "border-danger/30 bg-danger/10 text-danger" : status === "RUNNING" ? "border-success/30 bg-success/10 text-success" : "border-border bg-muted text-secondary-foreground"}`}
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
