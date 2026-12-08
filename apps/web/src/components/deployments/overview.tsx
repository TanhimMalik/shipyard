"use client";

import {
  Activity,
  ArrowUpRight,
  FolderOpen,
  GitPullRequest,
  Plus,
  TriangleAlert,
} from "lucide-react";
import Link from "next/link";
import { useCallback } from "react";
import { getOverview } from "../../lib/deployment-client.ts";
import { DeploymentTable } from "./deployment-table";
import { actionClass, LoadError, Loading } from "./presentation";
import { useRemoteData } from "./use-remote-data";

export function Overview() {
  const load = useCallback((signal: AbortSignal) => getOverview(signal), []);
  const state = useRemoteData(load, 5000);
  const overview = state.data;
  return (
    <div className="space-y-7">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-3xl font-semibold tracking-tight">Overview</h1>
          <p className="mt-2 text-sm text-muted-foreground">
            Project status and recent deployments.
          </p>
        </div>
        <Link href="/projects/new" className={actionClass}>
          <Plus size={16} aria-hidden="true" />
          New project
        </Link>
      </div>
      {state.error && <LoadError error={state.error} retry={state.refresh} />}
      {!overview && !state.error ? (
        <Loading>Loading overview…</Loading>
      ) : (
        overview && (
          <>
            <dl className="grid grid-cols-2 gap-px overflow-hidden rounded-lg border border-border bg-border @min-[40rem]:grid-cols-4">
              {[
                {
                  label: "Projects",
                  value: overview.project_count,
                  icon: FolderOpen,
                  color: "text-muted-foreground",
                },
                {
                  label: "Last seen running",
                  value: overview.observed_running_count,
                  icon: Activity,
                  color: "text-success",
                },
                {
                  label: "In progress",
                  value: overview.unfinished_count,
                  icon: GitPullRequest,
                  color: "text-info",
                },
                {
                  label: "Needs attention",
                  value: overview.attention_count,
                  icon: TriangleAlert,
                  color: "text-warning",
                },
              ].map(({ label, value, icon: Icon, color }) => (
                <div
                  key={label}
                  className="min-w-0 bg-card p-3 @min-[52rem]:p-5"
                >
                  <dt className="flex items-center gap-2 text-xs font-medium text-secondary-foreground @min-[52rem]:text-sm">
                    <span
                      className={`flex size-7 shrink-0 items-center justify-center rounded-md bg-muted ${color}`}
                    >
                      <Icon size={15} aria-hidden="true" />
                    </span>
                    {label}
                  </dt>
                  <dd className="mt-2 text-3xl leading-none font-semibold tracking-tight tabular-nums sm:mt-4">
                    {value}
                  </dd>
                </div>
              ))}
            </dl>
            {overview.project_count === 0 ? (
              <section className="rounded-lg border border-border bg-card px-6 py-12 text-center">
                <div className="mx-auto mb-4 flex size-11 items-center justify-center rounded-lg bg-success-subtle text-success-foreground">
                  <FolderOpen size={22} aria-hidden="true" />
                </div>
                <h2 className="text-base font-medium">
                  Deploy your first project
                </h2>
                <p className="mx-auto mt-2 max-w-sm text-sm leading-6 text-muted-foreground">
                  Add a Git repository with a Dockerfile to start a deployment.
                </p>
              </section>
            ) : (
              <section className="space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <h2 className="text-lg font-semibold tracking-tight">
                    Recent deployments
                  </h2>
                  <Link
                    href="/projects"
                    className="inline-flex min-h-10 items-center gap-1.5 rounded-sm text-sm font-medium text-secondary-foreground hover:text-foreground"
                  >
                    All projects
                    <ArrowUpRight size={13} aria-hidden="true" />
                  </Link>
                </div>
                <DeploymentTable
                  deployments={overview.recent_deployments.map(
                    (item) => item.deployment,
                  )}
                  projectNames={Object.fromEntries(
                    overview.recent_deployments.map((item) => [
                      item.deployment.project_id,
                      item.project_name,
                    ]),
                  )}
                />
              </section>
            )}
          </>
        )
      )}
    </div>
  );
}
