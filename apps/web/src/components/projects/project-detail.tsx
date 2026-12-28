"use client";

import { ExternalLink } from "lucide-react";
import Link from "next/link";
import { useCallback, type ReactNode } from "react";
import { getProject } from "../../lib/project-client.ts";
import {
  getProjectStatus,
  listDeployments,
} from "../../lib/deployment-client.ts";
import { elapsed, projectState } from "../../lib/project-state.ts";
import { DeployButton } from "../deployments/deploy-button";
import { DeploymentTable } from "../deployments/deployment-table";
import {
  LoadError,
  Loading,
  secondaryClass,
} from "../deployments/presentation";
import { useRemoteData } from "../deployments/use-remote-data";
import { StatusLine } from "./status-line";

const recentCount = 6;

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
      return { project, status, history, loadedAt: Date.now() };
    },
    [id],
  );
  const state = useRemoteData(load, 5000);
  if (!state.data)
    return (
      <div className="space-y-5">
        <h1 className="text-3xl font-semibold tracking-tight">Project</h1>
        {state.error ? (
          <LoadError error={state.error} retry={state.refresh} />
        ) : (
          <Loading>Loading project…</Loading>
        )}
      </div>
    );
  const { project, status, history, loadedAt } = state.data;
  const current = projectState(status, history.deployments, loadedAt);
  const release = history.deployments.find(
    (item) => item.id === current.releaseID,
  );
  const checkedAt = status.instances.find(
    (item) => item.id === status.active?.instance_id,
  )?.observed_at;
  return (
    <div className="space-y-8">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <h1 className="min-w-0 text-3xl font-semibold tracking-tight [overflow-wrap:anywhere] sm:text-[2.125rem]">
          {project.name}
        </h1>
        <div className="flex flex-wrap items-start gap-2.5">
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
          <DeployButton projectID={id} disabled={current.kind === "busy"} />
        </div>
      </div>
      <nav
        aria-label="Project navigation"
        className="mb-6 flex gap-7 border-b border-border text-sm"
      >
        <Link
          href={`/projects/${id}`}
          aria-current="page"
          className="-mb-px flex min-h-11 items-center border-b-2 border-primary font-semibold"
        >
          Overview
        </Link>
        <Link
          href={`/projects/${id}/deployments`}
          className="flex min-h-11 items-center text-muted-foreground hover:text-foreground"
        >
          Deployments
        </Link>
        <Link
          href={`/projects/${id}/logs`}
          className="flex min-h-11 items-center text-muted-foreground hover:text-foreground"
        >
          Logs
        </Link>
      </nav>
      {state.error ? (
        <LoadError error={state.error} retry={state.refresh} />
      ) : (
        <StatusLine
          state={current}
          commit={release?.commit_sha}
          checked={checkedAt ? elapsed(checkedAt, loadedAt) : undefined}
        />
      )}
      <div className="grid gap-x-14 gap-y-10 @min-[56rem]:grid-cols-[minmax(0,1fr)_16rem]">
        <section
          className="min-w-0 space-y-3.5"
          aria-labelledby="recent-deployments-heading"
        >
          <div className="flex flex-wrap items-baseline justify-between gap-3">
            <h2
              id="recent-deployments-heading"
              className="text-[1.0625rem] font-semibold"
            >
              Recent deployments
            </h2>
            {history.deployments.length > recentCount && (
              <Link
                href={`/projects/${id}/deployments`}
                className="rounded-sm text-sm text-primary underline underline-offset-4"
              >
                {history.next_offset === null
                  ? `Show all ${history.deployments.length}`
                  : "Show all"}
              </Link>
            )}
          </div>
          <DeploymentTable
            deployments={history.deployments.slice(0, recentCount)}
          />
        </section>
        <section
          className="min-w-0 space-y-3.5"
          aria-labelledby="settings-heading"
        >
          <h2 id="settings-heading" className="text-[1.0625rem] font-semibold">
            Settings
          </h2>
          <dl className="divide-y divide-border border-y border-border text-sm">
            <Setting label="Repository">
              <a
                href={project.git_url}
                target="_blank"
                rel="noopener noreferrer"
                className="text-primary underline underline-offset-4"
              >
                {project.git_url.replace(
                  /^https:\/\/(github\.com\/)?|\.git$/g,
                  "",
                )}
                <ExternalLink
                  size={13}
                  className="ml-1.5 inline"
                  aria-hidden="true"
                />
                <span className="sr-only"> (opens in a new tab)</span>
              </a>
            </Setting>
            <Setting label="Branch" mono>
              {project.branch}
            </Setting>
            <Setting label="Port" mono>
              {project.app_port}
            </Setting>
            <Setting label="Health check" mono>
              {project.health_path}
            </Setting>
            {status.active && !status.app_url && (
              <Setting label="Address">Not configured</Setting>
            )}
          </dl>
        </section>
      </div>
    </div>
  );
}
function Setting({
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
