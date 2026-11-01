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
import { ApiHealth } from "../api-health";
import { DeploymentTable } from "./deployment-table";
import { actionClass, LoadError, Loading } from "./presentation";
import { useRemoteData } from "./use-remote-data";

export function Overview() {
  const load = useCallback((signal: AbortSignal) => getOverview(signal), []);
  const state = useRemoteData(load, 5000);
  const overview = state.data;
  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">Overview</h1>
          <p className="mt-2 text-sm text-muted-foreground">
            Your projects, deployments, and latest runtime observations.
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          <ApiHealth />
          <Link href="/projects/new" className={actionClass}>
            <Plus size={15} aria-hidden="true" />
            New project
          </Link>
        </div>
      </div>
      {state.error && <LoadError error={state.error} retry={state.refresh} />}
      {!overview && !state.error ? (
        <Loading>Loading overview…</Loading>
      ) : (
        overview && (
          <>
            <dl className="grid grid-cols-2 gap-3 lg:grid-cols-4">
              {[
                {
                  label: "Projects",
                  value: overview.project_count,
                  icon: FolderOpen,
                },
                {
                  label: "Observed running",
                  value: overview.observed_running_count,
                  icon: Activity,
                },
                {
                  label: "Operations in progress",
                  value: overview.unfinished_count,
                  icon: GitPullRequest,
                },
                {
                  label: "Needs attention",
                  value: overview.attention_count,
                  icon: TriangleAlert,
                },
              ].map(({ label, value, icon: Icon }) => (
                <div
                  key={label}
                  className="rounded-lg border border-border bg-card p-4"
                >
                  <dt className="flex items-center gap-2 text-xs text-muted-foreground">
                    <Icon size={14} className="shrink-0" aria-hidden="true" />
                    {label}
                  </dt>
                  <dd className="mt-3 font-mono text-2xl font-medium tabular-nums">
                    {value}
                  </dd>
                </div>
              ))}
            </dl>
            <p className="-mt-3 text-xs text-muted-foreground">
              Running counts reflect recorded Docker state, not continuous HTTP
              health.
            </p>
            {overview.project_count === 0 ? (
              <section className="rounded-lg border border-dashed border-border-strong bg-card px-6 py-12">
                <FolderOpen
                  size={28}
                  aria-hidden="true"
                  className="mb-4 text-muted-foreground"
                />
                <h2 className="text-base font-medium">
                  Deploy your first project
                </h2>
                <p className="mt-2 max-w-lg text-sm leading-6 text-muted-foreground">
                  Add a Dockerfile repository and its application settings.
                  Shipyard records each deployment from source checkout through
                  route activation.
                </p>
                <Link
                  href="/projects/new"
                  className="mt-5 inline-flex min-h-10 items-center gap-2 rounded-sm text-sm font-medium text-primary hover:underline"
                >
                  Create a project
                  <ArrowUpRight size={15} aria-hidden="true" />
                </Link>
              </section>
            ) : (
              <section className="space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <h2 className="text-base font-medium">Recent deployments</h2>
                  <Link
                    href="/projects"
                    className="inline-flex min-h-10 items-center gap-1.5 rounded-sm text-xs text-muted-foreground hover:text-foreground"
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
