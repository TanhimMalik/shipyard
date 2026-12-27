import { ArrowUpRight, GitBranch } from "lucide-react";
import Link from "next/link";
import type { Deployment } from "../../lib/deployments.ts";
import { StatusBadge, Timestamp } from "./presentation";

export function DeploymentTable({
  deployments,
  projectNames,
}: {
  deployments: Deployment[];
  projectNames?: Record<string, string>;
}) {
  if (deployments.length === 0)
    return (
      <div className="rounded-lg border border-border bg-card px-5 py-10 text-center">
        <h3 className="text-sm font-medium">No deployments yet</h3>
        <p className="mt-2 text-sm text-muted-foreground">
          {projectNames
            ? "Deploy a project to start seeing activity here."
            : "Deploy this project to start its history."}
        </p>
      </div>
    );
  return (
    <div className="overflow-x-auto rounded-lg border border-border bg-card">
      <table className="w-full text-left text-sm @max-xl:block">
        <thead className="border-b border-border bg-muted/40 text-xs text-muted-foreground @max-xl:sr-only">
          <tr>
            <th scope="col" className="px-4 py-3 font-medium">
              {projectNames ? "Project / deployment" : "Deployment"}
            </th>
            <th scope="col" className="px-4 py-3 font-medium">
              Status
            </th>
            <th scope="col" className="px-4 py-3 font-medium">
              Source
            </th>
            <th scope="col" className="px-4 py-3 font-medium">
              Created
            </th>
          </tr>
        </thead>
        <tbody className="divide-y divide-border @max-xl:block">
          {deployments.map((deployment) => (
            <tr
              key={deployment.id}
              className="hover:bg-muted/30 @max-xl:grid @max-xl:grid-cols-[minmax(0,1fr)_auto] @max-xl:items-center @max-xl:gap-x-3 @max-xl:gap-y-1.5 @max-xl:px-4 @max-xl:py-3"
            >
              <td className="px-4 py-3 @max-xl:flex @max-xl:flex-wrap @max-xl:items-baseline @max-xl:gap-x-2 @max-xl:p-0">
                <Link
                  href={`/deployments/${deployment.id}`}
                  className="group inline-flex items-center gap-1.5 rounded-sm font-medium [overflow-wrap:anywhere] underline-offset-4 hover:underline"
                >
                  {projectNames?.[deployment.project_id] ??
                    deployment.id.slice(0, 8)}
                  <ArrowUpRight
                    size={13}
                    className="shrink-0 text-muted-foreground group-hover:text-foreground"
                    aria-hidden="true"
                  />
                </Link>
                {projectNames && (
                  <p className="mt-1 font-mono text-xs text-muted-foreground @max-xl:mt-0">
                    {deployment.id.slice(0, 8)}
                  </p>
                )}
              </td>
              <td className="px-4 py-3 @max-xl:p-0 @max-xl:text-right">
                <StatusBadge status={deployment.status} />
              </td>
              <td className="max-w-64 px-4 py-3 @max-xl:flex @max-xl:items-center @max-xl:gap-2 @max-xl:p-0">
                <div className="flex min-w-0 items-center gap-1.5 text-muted-foreground">
                  <GitBranch
                    size={13}
                    className="shrink-0"
                    aria-hidden="true"
                  />
                  <span
                    className="truncate font-mono text-xs"
                    title={deployment.branch}
                  >
                    {deployment.branch}
                  </span>
                </div>
                <p className="mt-1 shrink-0 font-mono text-xs @max-xl:mt-0">
                  {deployment.commit_sha?.slice(0, 8) ?? "Commit not fetched"}
                </p>
              </td>
              <td className="px-4 py-3 text-xs whitespace-nowrap text-muted-foreground @max-xl:p-0 @max-xl:text-right">
                <Timestamp value={deployment.created_at} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
