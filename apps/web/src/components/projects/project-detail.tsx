"use client";

import {
  ArrowLeft,
  Box,
  ExternalLink,
  GitBranch,
  Route,
  Target,
  Terminal,
} from "lucide-react";
import Link from "next/link";
import { useCallback, type ReactNode } from "react";
import { getProject } from "../../lib/project-client.ts";
import {
  getProjectStatus,
  listDeployments,
} from "../../lib/deployment-client.ts";
import { instanceState, isUnfinished } from "../../lib/deployments.ts";
import { DeployButton } from "../deployments/deploy-button";
import { DeploymentTable } from "../deployments/deployment-table";
import {
  LoadError,
  Loading,
  secondaryClass,
  Timestamp,
} from "../deployments/presentation";
import { useRemoteData } from "../deployments/use-remote-data";

export function ProjectDetail({ id }: { id: string }) {
  return <ProjectContent key={id.toLowerCase()} id={id.toLowerCase()} />;
}
function ProjectContent({ id }: { id: string }) {
  const load = useCallback(
    async (signal: AbortSignal) => {
      const [project, status, history] = await Promise.all([
        getProject(id, signal),
        getProjectStatus(id, signal),
        listDeployments(id, 0, signal),
      ]);
      return { project, status, history };
    },
    [id],
  );
  const state = useRemoteData(load, 5000);
  if (!state.data)
    return (
      <div className="space-y-5">
        <Link
          href="/projects"
          className="inline-flex min-h-10 items-center gap-2 rounded-sm text-sm text-secondary-foreground"
        >
          <ArrowLeft size={15} aria-hidden="true" />
          Back to projects
        </Link>
        <h1 className="text-3xl font-semibold tracking-tight">Project</h1>
        {state.error ? (
          <LoadError error={state.error} retry={state.refresh} />
        ) : (
          <Loading>Loading project…</Loading>
        )}
      </div>
    );
  const { project, status, history } = state.data;
  const current = status.instances.find(
    (instance) => instance.id === status.active?.instance_id,
  );
  const unfinished = history.deployments.some((deployment) =>
    isUnfinished(deployment.status),
  );
  const recovering =
    status.recovery && !["FAILED", "COMPLETE"].includes(status.recovery.status);
  return (
    <div className="space-y-6">
      <Link
        href="/projects"
        className="inline-flex min-h-10 items-center gap-2 rounded-sm text-sm text-secondary-foreground hover:text-foreground"
      >
        <ArrowLeft size={15} aria-hidden="true" />
        Back to projects
      </Link>
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="min-w-0">
          <h1 className="text-3xl font-semibold tracking-tight [overflow-wrap:anywhere]">
            {project.name}
          </h1>
          <p className="mt-2 flex flex-wrap items-center gap-1.5 font-mono text-xs break-all text-muted-foreground">
            <GitBranch size={13} className="shrink-0" aria-hidden="true" />
            <span className="min-w-0 break-all">{project.branch}</span>
            <span className="text-border-strong">/</span>
            <span className="min-w-0 break-all">{project.slug}</span>
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {status.active && status.app_url && (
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
          <DeployButton
            projectID={id}
            disabled={unfinished || Boolean(recovering)}
          />
        </div>
      </div>
      <nav
        aria-label="Project navigation"
        className="flex gap-5 border-b border-border text-sm"
      >
        <Link
          href={`/projects/${id}`}
          aria-current="page"
          className="border-b-2 border-primary px-1 pb-3 font-medium"
        >
          Overview
        </Link>
        <Link
          href={`/projects/${id}/deployments`}
          className="px-1 pb-3 text-muted-foreground hover:text-foreground"
        >
          Deployments
        </Link>
        <Link
          href={`/projects/${id}/logs`}
          className="px-1 pb-3 text-muted-foreground hover:text-foreground"
        >
          Logs
        </Link>
      </nav>
      {state.error && <LoadError error={state.error} retry={state.refresh} />}
      {recovering && (
        <div
          role="status"
          className="rounded-lg border border-info/30 bg-info/5 p-4 text-sm"
        >
          <p className="font-medium">Recovering the desired release</p>
          <p className="mt-1 text-muted-foreground">
            {status.recovery?.status.toLowerCase().replaceAll("_", " ")}.
            Deployment history stays unchanged while a new instance is checked.
          </p>
        </div>
      )}
      {status.desired?.retry_after && (
        <div className="rounded-lg border border-warning/30 bg-warning/5 p-4 text-sm">
          <p className="font-medium text-warning">
            Recovery is waiting to retry
          </p>
          <p className="mt-1 text-secondary-foreground">
            {status.recovery?.failure_reason ??
              "The previous recovery could not complete."}{" "}
            Next eligible attempt:{" "}
            <Timestamp value={status.desired.retry_after} />.
          </p>
        </div>
      )}
      <div className="grid gap-4 @min-[36rem]:grid-cols-3">
        <section className="rounded-lg border border-border bg-card p-4 sm:p-5">
          <h2 className="flex items-center gap-2 text-sm font-semibold">
            <Route size={16} className="text-success" aria-hidden="true" />
            Active route
          </h2>
          {status.active ? (
            <>
              <Link
                href={`/deployments/${status.active.deployment_id}`}
                className="mt-3 inline-block rounded-sm font-mono text-sm font-medium underline-offset-4 hover:underline"
              >
                {status.active.deployment_id.slice(0, 8)}
              </Link>
              <p className="mt-2 text-xs leading-5 text-muted-foreground">
                The release selected by the saved route.
              </p>
              {!status.app_url && (
                <p className="mt-3 text-xs text-muted-foreground">
                  Application URL is not configured.
                </p>
              )}
            </>
          ) : (
            <>
              <p className="mt-3 text-sm font-medium">No active release</p>
              <p className="mt-2 text-xs leading-5 text-muted-foreground">
                A route appears after a deployment passes readiness and
                activation.
              </p>
            </>
          )}
        </section>
        <section className="rounded-lg border border-border bg-card p-4 sm:p-5">
          <h2 className="flex items-center gap-2 text-sm font-semibold">
            <Box size={16} className="text-info" aria-hidden="true" />
            Container status
          </h2>
          <p
            className={`mt-3 text-sm font-medium ${current?.absent_at ? "text-danger" : ""}`}
          >
            {instanceState(current)}
          </p>
          {current?.container_id && (
            <p className="mt-2 font-mono text-xs text-muted-foreground">
              {current.container_id.slice(0, 12)}
            </p>
          )}
          <p className="mt-2 text-xs text-muted-foreground">
            {current?.absent_at ? "Observed missing " : "Last inspected "}
            <Timestamp
              value={current?.absent_at ?? current?.observed_at ?? null}
            />
          </p>
          <Link
            href={`/projects/${id}/logs`}
            className="mt-3 inline-flex min-h-9 items-center gap-2 rounded-sm text-xs text-secondary-foreground hover:text-foreground"
          >
            <Terminal size={13} aria-hidden="true" />
            View container logs
          </Link>
        </section>
        <section className="rounded-lg border border-border bg-card p-4 sm:p-5">
          <h2 className="flex items-center gap-2 text-sm font-semibold">
            <Target
              size={16}
              className="text-muted-foreground"
              aria-hidden="true"
            />
            Desired release
          </h2>
          {status.desired ? (
            <>
              <Link
                href={`/deployments/${status.desired.deployment_id}`}
                className="mt-3 inline-block rounded-sm font-mono text-sm font-medium underline-offset-4 hover:underline"
              >
                {status.desired.deployment_id.slice(0, 8)}
              </Link>
              <p className="mt-2 text-xs leading-5 text-muted-foreground">
                {status.desired.running
                  ? "One running instance requested."
                  : "No running instance requested."}{" "}
                The engine compares this target with Docker observations.
              </p>
            </>
          ) : (
            <>
              <p className="mt-3 text-sm font-medium">Not set yet</p>
              <p className="mt-2 text-xs leading-5 text-muted-foreground">
                A successful deployment becomes this project’s desired release.
              </p>
            </>
          )}
        </section>
      </div>
      <section
        className="space-y-3"
        aria-labelledby="recent-deployments-heading"
      >
        <div className="flex flex-wrap items-center justify-between gap-3">
          <h2
            id="recent-deployments-heading"
            className="text-lg font-semibold tracking-tight"
          >
            Recent deployments
          </h2>
          <Link
            href={`/projects/${id}/deployments`}
            className="inline-flex min-h-10 items-center rounded-sm text-xs text-muted-foreground hover:text-foreground"
          >
            View full history
          </Link>
        </div>
        <DeploymentTable deployments={history.deployments.slice(0, 5)} />
      </section>
      <details className="rounded-lg border border-border bg-card">
        <summary className="cursor-pointer px-4 py-4 text-sm font-medium">
          Project configuration
        </summary>
        <dl className="grid gap-x-8 border-t border-border px-4 sm:grid-cols-2">
          <Config label="Git repository">
            <a
              href={project.git_url}
              target="_blank"
              rel="noopener noreferrer"
              className="text-primary underline-offset-4 hover:underline"
            >
              {project.git_url}
              <span className="sr-only"> (opens in a new tab)</span>
            </a>
          </Config>
          <Config label="Branch">{project.branch}</Config>
          <Config label="Application port">{project.app_port}</Config>
          <Config label="Readiness path">{project.health_path}</Config>
          <Config label="Project ID">{project.id}</Config>
          <Config label="Updated">
            <Timestamp value={project.updated_at} />
          </Config>
        </dl>
      </details>
      <p className="text-xs leading-5 text-muted-foreground">
        Container state is the latest recorded Docker observation. Passing
        deployment readiness does not guarantee continuous HTTP health.
      </p>
    </div>
  );
}
function Config({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="min-w-0 border-b border-border py-4 last:border-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="mt-2 font-mono text-xs break-all">{children}</dd>
    </div>
  );
}
