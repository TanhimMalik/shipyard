import {
  CircleCheck,
  CircleX,
  Clock3,
  ExternalLink,
  LoaderCircle,
  type LucideIcon,
} from "lucide-react";
import type { ReactNode } from "react";
import {
  failureSummary,
  type Deployment,
  type DeploymentStatus,
} from "../../lib/deployments.ts";

// Use aria-disabled while a request runs: a disabled button drops keyboard focus.
export const actionClass =
  "inline-flex min-h-11 items-center justify-center gap-2 rounded-lg bg-primary px-4 text-sm font-semibold text-primary-foreground hover:bg-primary-hover disabled:cursor-wait disabled:opacity-60 aria-disabled:cursor-wait aria-disabled:opacity-60";
export const secondaryClass =
  "inline-flex min-h-11 items-center justify-center gap-2 rounded-lg border border-border-strong bg-card px-3 text-sm font-medium hover:bg-muted disabled:cursor-wait disabled:opacity-60 aria-disabled:cursor-wait aria-disabled:opacity-60";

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
export function deploymentLabel({ status, failure_stage: stage }: Deployment) {
  return status === "FAILED" && stage && failedSteps[stage]
    ? `Failed at ${failedSteps[stage]}`
    : labels[status];
}
export function DeploymentResult({ deployment }: { deployment: Deployment }) {
  const { status } = deployment;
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
        <p className={`font-medium ${color}`}>{deploymentLabel(deployment)}</p>
        {reason && (
          <p className="mt-0.5 text-[0.8125rem] [overflow-wrap:anywhere] text-secondary-foreground">
            {reason}
          </p>
        )}
      </div>
    </div>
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
export function Setting({
  label,
  mono = false,
  children,
}: {
  label: string;
  mono?: boolean;
  children: ReactNode;
}) {
  return (
    <div className="flex justify-between gap-4 py-2.5">
      <dt className="shrink-0 text-muted-foreground">{label}</dt>
      <dd
        className={`min-w-0 text-right [overflow-wrap:anywhere] ${mono ? "font-mono text-[0.8125rem]" : ""}`}
      >
        {children}
      </dd>
    </div>
  );
}
export function RepositoryLink({ url }: { url: string }) {
  return (
    <a
      href={url}
      target="_blank"
      rel="noopener noreferrer"
      className="text-primary underline underline-offset-4"
    >
      {url.replace(/^https:\/\/(github\.com\/)?|\.git$/g, "")}
      <ExternalLink size={13} className="ml-1.5 inline" aria-hidden="true" />
      <span className="sr-only"> (opens in a new tab)</span>
    </a>
  );
}
export function RepositorySetting({ url }: { url: string }) {
  return (
    <Setting label="Repository">
      <RepositoryLink url={url} />
    </Setting>
  );
}
