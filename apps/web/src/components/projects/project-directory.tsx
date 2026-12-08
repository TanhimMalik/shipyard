"use client";

import {
  ArrowRight,
  ExternalLink,
  FolderOpen,
  Plus,
  RefreshCw,
  Search,
} from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import { actionClass, secondaryClass } from "../deployments/presentation";
import { useProjectDirectory } from "./use-project-directory";

export function ProjectDirectory() {
  const directory = useProjectDirectory();
  const [search, setSearch] = useState("");
  const query = search.trim().toLocaleLowerCase();
  const filteredProjects = directory.projects.filter((project) =>
    [project.name, project.slug, project.git_url, project.branch].some(
      (value) => value.toLocaleLowerCase().includes(query),
    ),
  );
  const refreshing =
    directory.pending === "initial" || directory.pending === "refresh";
  const loadingMore = directory.pending === "more";
  const status = directory.pending
    ? loadingMore
      ? "Loading more projects."
      : "Loading projects."
    : directory.loaded
      ? "Projects loaded."
      : "";

  return (
    <section className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-3xl font-semibold tracking-tight">Projects</h1>
        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={directory.refresh}
            disabled={refreshing}
            className={secondaryClass}
          >
            <RefreshCw size={16} aria-hidden="true" />
            {refreshing && directory.loaded ? "Refreshing…" : "Refresh"}
          </button>
          <Link href="/projects/new" className={actionClass}>
            <Plus size={16} aria-hidden="true" />
            New project
          </Link>
        </div>
      </div>
      <p role="status" className="sr-only">
        {status}
      </p>

      {directory.loaded && directory.projects.length > 0 && (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <label htmlFor="project-search" className="sr-only">
            Search loaded projects
          </label>
          <div className="relative w-full sm:max-w-sm">
            <Search
              size={16}
              aria-hidden="true"
              className="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-muted-foreground"
            />
            <input
              id="project-search"
              type="search"
              value={search}
              onChange={(event) => setSearch(event.target.value)}
              placeholder="Search loaded projects"
              className="min-h-11 w-full rounded-lg border border-border-strong bg-card pr-3 pl-9 text-sm placeholder:text-muted-foreground"
            />
          </div>
          <p className="text-xs text-muted-foreground">
            {filteredProjects.length} of {directory.projects.length} loaded
            projects
            {directory.nextOffset !== null ? " · more available below" : ""}
          </p>
        </div>
      )}

      {!directory.loaded ? (
        directory.error ? (
          <div className="space-y-3 rounded-lg border border-border bg-card p-5">
            <div role={refreshing ? "status" : "alert"}>
              <h2 className="font-semibold">Couldn’t load projects</h2>
              <p className="mt-1 text-sm text-secondary-foreground">
                {refreshing ? "Trying again…" : directory.error}
              </p>
            </div>
            <button
              type="button"
              onClick={directory.refresh}
              disabled={refreshing}
              className={secondaryClass}
            >
              {refreshing ? "Trying again…" : "Retry"}
            </button>
          </div>
        ) : (
          <div
            aria-hidden="true"
            className="divide-y divide-border rounded-lg border border-border bg-card"
          >
            {[0, 1, 2].map((row) => (
              <div
                key={row}
                className="space-y-3 p-4 motion-safe:animate-pulse"
              >
                <div className="h-4 w-36 rounded bg-muted" />
                <div className="h-3 w-2/3 rounded bg-muted" />
              </div>
            ))}
          </div>
        )
      ) : (
        <>
          {directory.error && !refreshing ? (
            <p
              role="alert"
              className="rounded-lg border border-danger bg-card p-3 text-sm text-danger"
            >
              Couldn’t refresh projects. {directory.error}
            </p>
          ) : null}
          {directory.projects.length === 0 ? (
            <div className="rounded-lg border border-border bg-card px-5 py-12 text-center">
              <div className="mx-auto mb-4 flex size-11 items-center justify-center rounded-lg bg-success-subtle text-success-foreground">
                <FolderOpen size={22} aria-hidden="true" />
              </div>
              <h2 className="font-semibold">No projects yet</h2>
              <p className="mx-auto mt-2 max-w-sm text-sm leading-6 text-secondary-foreground">
                Create a project to save its Git repository and application
                settings.
              </p>
            </div>
          ) : filteredProjects.length === 0 ? (
            <div className="rounded-lg border border-border bg-card px-5 py-10 text-center">
              <h2 className="text-sm font-medium">No matching projects</h2>
              <p className="mt-2 text-sm text-muted-foreground">
                Try a different name, repository, or branch
                {directory.nextOffset !== null
                  ? ", or load more projects below"
                  : ""}
                .
              </p>
            </div>
          ) : (
            <ul
              aria-label="Projects"
              aria-busy={directory.pending !== null}
              className="divide-y divide-border rounded-lg border border-border bg-card"
            >
              {filteredProjects.map((project) => (
                <li
                  key={project.id}
                  className="grid min-w-0 gap-3 p-4 sm:gap-4 sm:p-5 @min-[34rem]:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)_minmax(0,0.85fr)] @min-[34rem]:items-center"
                >
                  <div className="flex min-w-0 items-center gap-3">
                    <span className="flex size-10 shrink-0 items-center justify-center rounded-lg bg-muted text-secondary-foreground">
                      <FolderOpen size={18} aria-hidden="true" />
                    </span>
                    <div className="min-w-0">
                      <Link
                        href={`/projects/${project.id}`}
                        className="group inline-flex max-w-full items-center gap-1.5 rounded-sm font-semibold [overflow-wrap:anywhere] underline-offset-4 hover:underline"
                      >
                        {project.name}
                        <ArrowRight
                          size={13}
                          aria-hidden="true"
                          className="shrink-0 text-muted-foreground group-hover:text-foreground"
                        />
                      </Link>
                      <p className="mt-1 font-mono text-xs break-all text-muted-foreground">
                        {project.slug}
                      </p>
                    </div>
                  </div>
                  <div className="min-w-0">
                    <p className="mb-1 text-xs text-secondary-foreground">
                      Repository
                    </p>
                    <a
                      href={project.git_url}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="inline-flex max-w-full items-start gap-1.5 rounded-sm text-sm underline underline-offset-4 hover:text-secondary-foreground"
                    >
                      <span className="min-w-0 break-all">
                        {project.git_url}
                      </span>
                      <ExternalLink
                        size={14}
                        aria-hidden="true"
                        className="mt-1 shrink-0"
                      />
                      <span className="sr-only"> (opens in a new tab)</span>
                    </a>
                  </div>
                  <dl className="flex min-w-0 flex-wrap gap-x-5 gap-y-2">
                    <div className="min-w-0 flex-1">
                      <dt className="mb-1 text-xs text-secondary-foreground">
                        Branch
                      </dt>
                      <dd className="font-mono text-sm break-all">
                        {project.branch}
                      </dd>
                    </div>
                    <div>
                      <dt className="mb-1 text-xs text-secondary-foreground">
                        Port
                      </dt>
                      <dd className="font-mono text-sm">{project.app_port}</dd>
                    </div>
                  </dl>
                </li>
              ))}
            </ul>
          )}
          {directory.nextOffset !== null ? (
            <div className="space-y-3">
              {directory.moreError ? (
                <p role="alert" className="text-sm text-danger">
                  Couldn’t load more projects. {directory.moreError}
                </p>
              ) : null}
              <button
                type="button"
                onClick={directory.loadMore}
                disabled={directory.pending !== null}
                className={secondaryClass}
              >
                {loadingMore ? "Loading more…" : "Load more"}
              </button>
            </div>
          ) : null}
        </>
      )}
    </section>
  );
}
