"use client";

import { ArrowLeft, ExternalLink, GitBranch } from "lucide-react";
import Link from "next/link";
import { useCallback, type ReactNode } from "react";
import {
  getDeployment,
  getProjectStatus,
} from "../../lib/deployment-client.ts";
import { instanceState } from "../../lib/deployments.ts";
import { DeploymentStages } from "./deployment-stages";
import { EventTimeline } from "./event-timeline";
import { FailureOutput } from "./failure-output";
import { LogPanel } from "./log-panel";
import { LoadError, Loading, StatusBadge, Timestamp } from "./presentation";
import { useRemoteData } from "./use-remote-data";

export function DeploymentDetail({ id }: { id: string }) {
  return (
    <DeploymentDetailContent key={id.toLowerCase()} id={id.toLowerCase()} />
  );
}
function DeploymentDetailContent({ id }: { id: string }) {
  const load = useCallback(
    (signal: AbortSignal) => getDeployment(id, signal),
    [id],
  );
  const state = useRemoteData(load, 3000);
  const deployment = state.data;
  const projectID = deployment?.project_id;
  const loadStatus = useCallback(
    (signal: AbortSignal) =>
      projectID ? getProjectStatus(projectID, signal) : Promise.resolve(null),
    [projectID],
  );
  const status = useRemoteData(loadStatus, 5000);
  if (!deployment)
    return (
      <div className="space-y-5">
        <h1 className="text-3xl font-semibold tracking-tight">Deployment</h1>
        {state.error ? (
          <LoadError error={state.error} retry={state.refresh} />
        ) : (
          <Loading>Loading deployment…</Loading>
        )}
      </div>
    );
  const failed = deployment.status === "FAILED";
  const active = status.data?.active?.deployment_id === deployment.id;
  const instance = active
    ? status.data?.instances.find(
        (item) => item.id === status.data?.active?.instance_id,
      )
    : status.data?.instances.find(
        (item) => item.deployment_id === deployment.id,
      );
  return (
    <div className="space-y-6">
      <Link
        href={`/projects/${deployment.project_id}`}
        className="inline-flex min-h-10 items-center gap-2 rounded-sm text-sm text-secondary-foreground hover:text-foreground"
      >
        <ArrowLeft size={15} aria-hidden="true" />
        Back to project
      </Link>
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 className="flex flex-wrap items-baseline gap-x-3 gap-y-1 text-3xl font-semibold tracking-tight">
            Deployment
            <span className="font-mono text-lg font-medium text-muted-foreground">
              {deployment.id.slice(0, 8)}
            </span>
          </h1>
          <p className="mt-2 flex flex-wrap items-center gap-1.5 font-mono text-xs text-muted-foreground">
            <GitBranch size={13} aria-hidden="true" />
            <span className="min-w-0 break-all">
              {deployment.branch}
            </span> · {deployment.commit_sha?.slice(0, 8) ?? "Commit pending"}
          </p>
        </div>
        <StatusBadge status={deployment.status} />
      </div>
      {state.error && <LoadError error={state.error} retry={state.refresh} />}
      <DeploymentStages deployment={deployment} />
      {deployment.failure_reason && (
        <section
          role="alert"
          className="rounded-lg border border-danger/30 bg-danger/5 p-4"
        >
          <h2 className="text-sm font-semibold text-danger">
            Deployment failed
            {deployment.failure_stage
              ? ` during ${deployment.failure_stage.toLowerCase().replaceAll("_", " ")}`
              : ""}
          </h2>
          <p className="mt-2 text-sm text-secondary-foreground">
            {deployment.failure_reason}
          </p>
          <p className="mt-2 text-xs text-muted-foreground">
            A failed replacement does not replace the previously active release.
          </p>
        </section>
      )}
      {failed && deployment.failure_stage !== "FETCHING_SOURCE" && (
        <FailureOutput
          deploymentID={deployment.id}
          stage={deployment.failure_stage}
        />
      )}
      <dl className="grid gap-px overflow-hidden rounded-lg border border-border bg-border sm:grid-cols-2 lg:grid-cols-4">
        <Info label="Source commit" mono>
          {deployment.commit_sha ?? "Not fetched"}
        </Info>
        <Info label="Readiness at deployment">
          {deployment.readiness_passed === null
            ? "Not checked"
            : deployment.readiness_passed
              ? "Passed HTTP readiness"
              : "Readiness failed"}
          {deployment.readiness_checked_at && (
            <p className="mt-1 text-xs text-muted-foreground">
              <Timestamp value={deployment.readiness_checked_at} />
            </p>
          )}
        </Info>
        <Info label="Completed">
          <Timestamp value={deployment.finished_at} />
        </Info>
        <Info label="Current container observation">
          {instanceState(instance)}
          {instance?.observed_at && (
            <p className="mt-1 text-xs text-muted-foreground">
              <Timestamp value={instance.absent_at ?? instance.observed_at} />
            </p>
          )}
        </Info>
      </dl>
      <div className="grid gap-6 xl:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]">
        <EventTimeline deploymentID={id} />
        <section className="h-fit rounded-lg border border-border bg-card p-4">
          <h2 className="mb-4 text-sm font-medium">Release details</h2>
          <dl className="space-y-4 text-sm">
            <div>
              <dt className="text-xs text-muted-foreground">Repository</dt>
              <dd className="mt-1 break-all">
                <a
                  href={deployment.git_url}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="inline-flex items-start gap-1.5 text-primary underline-offset-4 hover:underline"
                >
                  {deployment.git_url}
                  <ExternalLink
                    size={13}
                    className="mt-1 shrink-0"
                    aria-hidden="true"
                  />
                  <span className="sr-only"> (opens in a new tab)</span>
                </a>
              </dd>
            </div>
            <div>
              <dt className="text-xs text-muted-foreground">Image</dt>
              <dd className="mt-1 font-mono text-xs break-all">
                {deployment.image_id ?? "Not built"}
              </dd>
            </div>
            <div>
              <dt className="text-xs text-muted-foreground">Application</dt>
              <dd className="mt-1 font-mono text-xs break-all">
                Port {deployment.app_port} · {deployment.health_path}
              </dd>
            </div>
            <div>
              <dt className="text-xs text-muted-foreground">Created</dt>
              <dd className="mt-1">
                <Timestamp value={deployment.created_at} />
              </dd>
            </div>
            <div>
              <dt className="text-xs text-muted-foreground">Route role</dt>
              <dd className="mt-1">
                {status.error
                  ? "Route status unavailable"
                  : !status.data
                    ? "Loading route…"
                    : active
                      ? "Current active release"
                      : "Not the current active release"}
              </dd>
            </div>
            {active && status.data?.app_url && (
              <div>
                <a
                  href={status.data.app_url}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="inline-flex min-h-10 items-center gap-2 rounded-md border border-border-strong px-3 text-xs hover:bg-muted"
                >
                  Open application
                  <ExternalLink size={13} aria-hidden="true" />
                  <span className="sr-only"> (opens in a new tab)</span>
                </a>
              </div>
            )}
          </dl>
          <p className="mt-5 border-t border-border pt-4 text-xs leading-5 text-muted-foreground">
            Readiness is the saved result from this deployment. Container
            observations and the active route can change after recovery.
          </p>
        </section>
      </div>
      {!failed && (
        <LogPanel
          key={instance?.id ?? id}
          deploymentID={id}
          instanceID={instance?.id}
        />
      )}
    </div>
  );
}
function Info({
  label,
  children,
  mono = false,
}: {
  label: string;
  children: ReactNode;
  mono?: boolean;
}) {
  return (
    <div className="min-w-0 bg-card p-4">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd
        className={`mt-2 text-sm break-all ${mono ? "font-mono text-xs" : ""}`}
      >
        {children}
      </dd>
    </div>
  );
}
