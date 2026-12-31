"use client";

import { CircleDashed, CircleX } from "lucide-react";
import Link from "next/link";
import { useCallback } from "react";
import { getProjectSummary } from "../../lib/deployment-client.ts";
import { failureSummary } from "../../lib/deployments.ts";
import type { ProjectSummary } from "../../lib/project-state.ts";
import type { Project } from "../../lib/projects.ts";
import { deploymentLabel, RepositoryLink } from "../deployments/presentation";
import { useRemoteData } from "../deployments/use-remote-data";
import { stateIcons, StateSentence } from "./status-line";

export function LiveProjectRow({
  project,
  hidden,
}: {
  project: Project;
  hidden: boolean;
}) {
  // Depends on the project object so refreshing the list also refreshes the row.
  const load = useCallback(
    (signal: AbortSignal) => getProjectSummary(project.id, signal),
    [project],
  );
  const { data, error } = useRemoteData(load, 10_000);
  return (
    <ProjectRow
      project={project}
      summary={error ? null : data}
      loading={!data && !error}
      hidden={hidden}
    />
  );
}

export function ProjectRow({
  project,
  summary,
  loading = false,
  hidden = false,
}: {
  project: Project;
  summary: ProjectSummary | null;
  loading?: boolean;
  hidden?: boolean;
}) {
  const state = summary?.state;
  const failed = summary?.latest?.status === "FAILED" ? summary.latest : null;
  const { icon: Icon, className } = state
    ? stateIcons[state.kind]
    : { icon: CircleDashed, className: "text-muted-foreground" };
  return (
    <li
      hidden={hidden}
      className="border-b border-border py-5 @min-[40rem]:flex @min-[40rem]:justify-between @min-[40rem]:gap-10"
    >
      <div className="flex min-w-0 gap-3.5">
        <Icon
          size={20}
          className={`mx-[3px] mt-0.5 shrink-0 ${className}`}
          aria-hidden="true"
        />
        <div className="min-w-0">
          <Link
            href={`/projects/${project.id}`}
            className="rounded-sm text-[1.0625rem] font-semibold [overflow-wrap:anywhere] underline-offset-4 hover:underline"
          >
            {project.name}
          </Link>
          <p className="mt-1 text-[0.9375rem] text-secondary-foreground">
            {state ? (
              <>
                <span className="font-medium text-foreground">
                  {state.title}.
                </span>{" "}
                {!(state.kind === "idle" && failed) && (
                  <StateSentence state={state} />
                )}
              </>
            ) : loading ? (
              "Checking status…"
            ) : (
              "Status unavailable. Still trying to read it."
            )}
          </p>
          {failed && (
            <p className="mt-1 flex gap-1.5 text-[0.9375rem] text-secondary-foreground">
              <CircleX
                size={16}
                className="mt-1 shrink-0 text-danger"
                aria-hidden="true"
              />
              <span className="min-w-0 [overflow-wrap:anywhere]">
                <Link
                  href={`/deployments/${failed.id}`}
                  className="rounded-sm text-danger underline underline-offset-4"
                >
                  Latest deployment {deploymentLabel(failed).toLowerCase()}
                </Link>
                . {failureSummary(failed)}
              </span>
            </p>
          )}
        </div>
      </div>
      <div className="mt-3 pl-10 text-sm [overflow-wrap:anywhere] @min-[40rem]:mt-0 @min-[40rem]:w-60 @min-[40rem]:shrink-0 @min-[40rem]:pl-0">
        <RepositoryLink url={project.git_url} />
        <p className="mt-1 text-[0.8125rem] text-muted-foreground">
          Branch <span className="font-mono">{project.branch}</span>
        </p>
      </div>
    </li>
  );
}
