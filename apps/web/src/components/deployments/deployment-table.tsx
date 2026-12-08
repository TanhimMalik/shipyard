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
      <table className="w-full text-left text-sm">
        <thead className="border-b border-border bg-muted/40 text-xs text-muted-foreground">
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
        <tbody className="divide-y divide-border">
          {deployments.map((deployment) => (
            <tr key={deployment.id} className="hover:bg-muted/30">
              <td className="px-4 py-3">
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
                  <p className="mt-1 font-mono text-xs text-muted-foreground">
                    {deployment.id.slice(0, 8)}
                  </p>
                )}
              </td>
              <td className="px-4 py-3">
                <StatusBadge status={deployment.status} />
              </td>
              <td className="max-w-64 px-4 py-3">
                <div className="flex items-center gap-1.5 text-muted-foreground">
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
                <p className="mt-1 font-mono text-xs">
                  {deployment.commit_sha?.slice(0, 8) ?? "Commit not fetched"}
                </p>
              </td>
              <td className="px-4 py-3 text-xs whitespace-nowrap text-muted-foreground">
                <Timestamp value={deployment.created_at} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
