"use client";

import Link from "next/link";
import { useParams, usePathname } from "next/navigation";
import { useCallback, useEffect } from "react";
import { getDeployment } from "../../lib/deployment-client.ts";
import { getProject } from "../../lib/project-client.ts";
import { useRemoteData } from "../deployments/use-remote-data";

type Crumb = { label: string; href?: string };

const projects: Crumb = { label: "Projects", href: "/projects" };
const fixedPages: Record<string, Crumb[]> = {
  "/": [{ label: "Overview" }],
  "/projects": [{ label: "Projects" }],
  "/projects/new": [projects, { label: "New project" }],
};

export function ShellBreadcrumb() {
  const pathname = usePathname();
  const { id } = useParams<{ id?: string }>();
  if (id)
    return (
      <ProjectBreadcrumb key={id} id={id.toLowerCase()} pathname={pathname} />
    );
  return (
    <Breadcrumb
      crumbs={fixedPages[pathname] ?? [{ label: "Page not found" }]}
    />
  );
}

function ProjectBreadcrumb({ id, pathname }: { id: string; pathname: string }) {
  const isDeployment = pathname.startsWith("/deployments/");
  const load = useCallback(
    async (signal: AbortSignal) =>
      getProject(
        isDeployment ? (await getDeployment(id, signal)).project_id : id,
        signal,
      ),
    [id, isDeployment],
  );
  const { data: project } = useRemoteData(load, 10_000);
  const projectID = project?.id ?? (isDeployment ? null : id);
  const page = isDeployment
    ? id.slice(0, 8)
    : pathname.endsWith("/deployments")
      ? "Deployments"
      : pathname.endsWith("/logs")
        ? "Logs"
        : null;
  const title = project
    ? [page, project.name, "Shipyard"].filter(Boolean).join(" · ")
    : null;

  useEffect(() => {
    if (title) document.title = title;
  }, [title]);

  return (
    <Breadcrumb
      crumbs={[
        projects,
        {
          label: project?.name ?? "Project",
          href: page && projectID ? `/projects/${projectID}` : undefined,
        },
        ...(page ? [{ label: page }] : []),
      ]}
    />
  );
}

function Breadcrumb({ crumbs }: { crumbs: Crumb[] }) {
  const last = crumbs.length - 1;
  // Phones only have room for the current page and its parent.
  return (
    <nav aria-label="Breadcrumb" className="min-w-0">
      <ol className="flex items-center gap-2">
        {crumbs.map(({ label, href }, index) => (
          <li
            key={index}
            className={`flex items-center gap-2 ${index === 2 ? "shrink-0" : "min-w-0"} ${index < last - 1 ? "max-md:hidden" : ""}`}
          >
            {index > 0 && (
              <span
                aria-hidden="true"
                className={`text-muted-foreground ${index < last ? "max-md:hidden" : ""}`}
              >
                /
              </span>
            )}
            {href ? (
              <Link
                href={href}
                title={label}
                className="flex min-h-11 min-w-0 items-center text-muted-foreground hover:text-foreground"
              >
                <span className="truncate">{label}</span>
              </Link>
            ) : (
              <span
                aria-current={index === last ? "page" : undefined}
                title={label}
                className={`truncate ${index === last ? "font-medium" : "text-muted-foreground"}`}
              >
                {label}
              </span>
            )}
          </li>
        ))}
      </ol>
    </nav>
  );
}
