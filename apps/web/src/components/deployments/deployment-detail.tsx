"use client";

import { CircleX, Clock3, ExternalLink } from "lucide-react";
import { useCallback, type ReactNode } from "react";
import {
  getDeployment,
  getProjectStatus,
} from "../../lib/deployment-client.ts";
import { duration } from "../../lib/deployment-steps.ts";
import {
  failureSummary,
  isUnfinished,
  type Deployment,
  type ProjectStatus,
} from "../../lib/deployments.ts";
import { projectState } from "../../lib/project-state.ts";
import { stateIcons } from "../projects/status-line";
import { DeploymentSteps } from "./deployment-steps";
import { FailureOutput } from "./failure-output";
import { LogPanel } from "./log-panel";
import {
  deploymentLabel,
  LoadError,
  Loading,
  RepositorySetting,
  secondaryClass,
  Setting,
  Timestamp,
} from "./presentation";
import { useRemoteData } from "./use-remote-data";

export function DeploymentDetail({ id }: { id: string }) {
  return (
    <DeploymentDetailContent key={id.toLowerCase()} id={id.toLowerCase()} />
  );
}
function DeploymentDetailContent({ id }: { id: string }) {
  const load = useCallback(
    async (signal: AbortSignal) => {
      const deployment = await getDeployment(id, signal);
      const status = await getProjectStatus(deployment.project_id, signal);
      return { deployment, status, loadedAt: Date.now() };
    },
    [id],
  );
  const { data, error, refresh } = useRemoteData(load, 3000);
  const heading = (error || !data) && (
    <div className="space-y-5">
      <h1 className="text-3xl font-semibold tracking-tight sm:text-[2.125rem]">
        Deployment
      </h1>
      {error ? (
        <LoadError error={error} retry={refresh} />
      ) : (
        <Loading>Loading deployment…</Loading>
      )}
    </div>
  );
  if (!data) return heading;

  const { deployment, status, loadedAt } = data;
  const failed = deployment.status === "FAILED";
  const unfinished = isUnfinished(deployment.status);
  const active = status.active?.deployment_id === deployment.id;
  const container = status.instances.find(
    (item) =>
      (active
        ? item.id === status.active?.instance_id
        : item.deployment_id === deployment.id) &&
      item.container_id &&
      !item.absent_at,
  );
  const sections = [
    failed ? (
      deployment.failure_stage !== "FETCHING_SOURCE" && (
        <FailureOutput
          key="output"
          deploymentID={deployment.id}
          stage={deployment.failure_stage}
        />
      )
    ) : container ? (
      <LogPanel
        key="output"
        deploymentID={deployment.id}
        instanceID={container.id}
      />
    ) : (
      !unfinished && (
        <section
          key="output"
          aria-labelledby="removed-output-heading"
          className="space-y-3"
        >
          <h2
            id="removed-output-heading"
            className="text-[1.0625rem] font-semibold"
          >
            Container output
          </h2>
          <p className="text-sm text-muted-foreground">
            This container was removed, and its output went with it.
          </p>
        </section>
      )
    ),
    <div
      key="steps"
      className="grid gap-x-14 gap-y-10 @min-[56rem]:grid-cols-[minmax(0,1fr)_16rem]"
    >
      <DeploymentSteps deployment={deployment} now={loadedAt} online={!error} />
      <section
        className="min-w-0 space-y-3.5"
        aria-labelledby="release-heading"
      >
        <h2 id="release-heading" className="text-[1.0625rem] font-semibold">
          Release
        </h2>
        <dl className="divide-y divide-border border-y border-border text-sm">
          <RepositorySetting url={deployment.git_url} />
          <Setting label="Commit" mono={!!deployment.commit_sha}>
            <span title={deployment.commit_sha ?? undefined}>
              {deployment.commit_sha?.slice(0, 12) ?? "Not fetched"}
            </span>
          </Setting>
          <Setting label="Image" mono={!!deployment.image_id}>
            <span title={deployment.image_id ?? undefined}>
              {deployment.image_id?.replace("sha256:", "").slice(0, 12) ??
                "Not built"}
            </span>
          </Setting>
          <Setting label="Port" mono>
            {deployment.app_port}
          </Setting>
          <Setting label="Health check" mono>
            {deployment.health_path}
          </Setting>
        </dl>
      </section>
    </div>,
  ];
  return (
    <div className="space-y-8">
      {heading || (
        <div className="flex flex-wrap items-start justify-between gap-4">
          <Outcome deployment={deployment} status={status} now={loadedAt} />
          {active && status.app_url && (
            <a
              href={status.app_url}
              target="_blank"
              rel="noopener noreferrer"
              className={secondaryClass}
            >
              Open application
              <ExternalLink size={14} aria-hidden="true" />
              <span className="sr-only"> (opens in a new tab)</span>
            </a>
          )}
        </div>
      )}
      {failed && (
        <section
          role="alert"
          aria-label="Why it failed"
          className="rounded-lg border border-danger/30 bg-danger-subtle px-5 py-4.5"
        >
          <p className="text-[1.0625rem] font-semibold [overflow-wrap:anywhere]">
            {failureSummary(deployment)}
          </p>
          <p className="mt-1.5 text-[0.9375rem] [overflow-wrap:anywhere] text-secondary-foreground">
            {deployment.readiness_passed === false &&
              `Shipyard checked ${deployment.health_path} ${deployment.readiness_attempts === 1 ? "once" : `${deployment.readiness_attempts} times`}. `}
            A failed deployment never replaces the release that is live.
          </p>
        </section>
      )}
      {/* While deploying, the output appears late, so it goes below the steps. */}
      {unfinished ? sections.toReversed() : sections}
    </div>
  );
}

function Outcome({
  deployment,
  status,
  now,
}: {
  deployment: Deployment;
  status: ProjectStatus;
  now: number;
}) {
  const { status: result, finished_at: finishedAt } = deployment;
  const failed = result === "FAILED";
  const state =
    status.active?.deployment_id === deployment.id
      ? projectState(status, [deployment], now)
      : null;
  const problem = state && state.kind !== "running" ? state : null;
  const { icon: Icon, className } = problem
    ? stateIcons[problem.kind]
    : failed
      ? { icon: CircleX, className: "text-danger" }
      : result === "SUPERSEDED"
        ? { icon: Clock3, className: "text-muted-foreground" }
        : stateIcons[result === "RUNNING" ? "running" : "busy"];
  let title: ReactNode = deploymentLabel(deployment);
  if (problem) title = problem.title;
  else if (result === "SUPERSEDED") title = "Replaced by a newer release";
  else if (result === "RUNNING" && finishedAt)
    title = `Live since ${new Date(finishedAt).toLocaleDateString(undefined, { month: "short", day: "numeric" })}`;
  return (
    <div className="flex min-w-0 flex-[1_1_20rem] gap-3.5">
      <Icon
        size={30}
        className={`mt-1 shrink-0 max-sm:size-6.5 ${className}`}
        aria-hidden="true"
      />
      <div className="min-w-0">
        <div role="status">
          <h1 className="text-[1.6875rem] leading-tight font-semibold tracking-tight sm:text-[2.125rem]">
            {title}
          </h1>
        </div>
        {problem && (
          <p className="mt-2 text-[0.9375rem]">
            {problem.before} {problem.releaseID?.slice(0, 8)}
            {problem.after}
          </p>
        )}
        <p className="mt-2 text-[0.9375rem] [overflow-wrap:anywhere] text-secondary-foreground">
          Started <Timestamp value={deployment.created_at} /> from{" "}
          {deployment.commit_sha ? (
            <>
              commit{" "}
              <span className="font-mono text-[0.8125rem]">
                {deployment.commit_sha.slice(0, 8)}
              </span>{" "}
              on
            </>
          ) : (
            "branch"
          )}{" "}
          <span className="font-mono text-[0.8125rem]">
            {deployment.branch}
          </span>
          .
          {finishedAt &&
            ` ${failed ? "Stopped after" : "Took"} ${duration(Date.parse(finishedAt) - Date.parse(deployment.created_at))}.`}
        </p>
      </div>
    </div>
  );
}
