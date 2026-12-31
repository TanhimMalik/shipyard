"use client";

import { Plus } from "lucide-react";
import Link from "next/link";
import { getOverview, getProjectSummary } from "../../lib/deployment-client.ts";
import { listProjects } from "../../lib/project-client.ts";
import { isHealthy, overallState } from "../../lib/project-state.ts";
import type { Project } from "../../lib/projects.ts";
import { ProjectRow } from "../projects/project-row";
import { StatusLine } from "../projects/status-line";
import { DeploymentTable } from "./deployment-table";
import {
  actionClass,
  LoadError,
  Loading,
  secondaryClass,
} from "./presentation";
import { useRemoteData } from "./use-remote-data";

async function listAllProjects(signal: AbortSignal) {
  const projects: Project[] = [];
  let offset: number | null = 0;
  while (offset !== null) {
    const page = await listProjects(offset, signal);
    projects.push(...page.projects);
    offset = page.next_offset;
  }
  return projects;
}

async function load(signal: AbortSignal) {
  const [overview, projects] = await Promise.all([
    getOverview(signal),
    listAllProjects(signal),
  ]);
  return {
    recent: overview.recent_deployments,
    projects: await Promise.all(
      projects.map(async (project) => ({
        project,
        name: project.name,
        summary: await getProjectSummary(project.id, signal).catch(() => null),
      })),
    ),
  };
}

export function Overview() {
  const { data, error, refresh } = useRemoteData(load, 5000);
  const others = data?.projects.filter(({ summary }) => !isHealthy(summary));
  return (
    <div className="space-y-8">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <h1 className="text-3xl font-semibold tracking-tight sm:text-[2.125rem]">
          Overview
        </h1>
        <div className="flex flex-wrap items-center gap-2.5">
          <Link href="/projects" className={secondaryClass}>
            All projects
          </Link>
          <Link href="/projects/new" className={actionClass}>
            <Plus size={16} aria-hidden="true" />
            New project
          </Link>
        </div>
      </div>
      {error ? (
        <LoadError error={error} retry={refresh} />
      ) : !data ? (
        <Loading>Loading overview…</Loading>
      ) : (
        <div>
          <StatusLine state={overallState(data.projects)} />
          {others && others.length > 0 && (
            <ul aria-label="Projects not running normally">
              {others.map(({ project, summary }) => (
                <ProjectRow
                  key={project.id}
                  project={project}
                  summary={summary}
                />
              ))}
            </ul>
          )}
        </div>
      )}
      {data && data.recent.length > 0 && (
        <section
          className="space-y-3.5"
          aria-labelledby="recent-deployments-heading"
        >
          <h2
            id="recent-deployments-heading"
            className="text-[1.0625rem] font-semibold"
          >
            Recent deployments
          </h2>
          <DeploymentTable
            deployments={data.recent.map((item) => item.deployment)}
            projectNames={Object.fromEntries(
              data.recent.map((item) => [
                item.deployment.project_id,
                item.project_name,
              ]),
            )}
          />
        </section>
      )}
    </div>
  );
}
