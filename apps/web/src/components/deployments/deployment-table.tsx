import Link from "next/link";
import type { Deployment } from "../../lib/deployments.ts";
import { DeploymentResult, Timestamp } from "./presentation";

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
  // On phones each row starts with the project, or with the result when every
  // row belongs to the same project.
  const identityOrder = projectNames ? "@max-xl:order-1" : "@max-xl:order-3";
  return (
    <div className="@container">
      <table className="w-full text-left text-sm @max-xl:block">
        <thead className="text-[0.8125rem] text-muted-foreground @max-xl:sr-only">
          <tr>
            <th scope="col" className="pr-3 pb-2.5 font-medium">
              {projectNames ? "Project" : "Deployment"}
            </th>
            <th scope="col" className="pr-3 pb-2.5 font-medium">
              Result
            </th>
            <th scope="col" className="pr-3 pb-2.5 font-medium">
              Commit
            </th>
            <th scope="col" className="pr-3 pb-2.5 font-medium">
              Started
            </th>
            <th scope="col" className="pb-2.5 text-right font-medium">
              Took
            </th>
          </tr>
        </thead>
        <tbody className="divide-y divide-border border-y border-border @max-xl:block">
          {deployments.map((deployment) => {
            const shortID = deployment.id.slice(0, 8);
            return (
              <tr
                key={deployment.id}
                className="align-top @max-xl:grid @max-xl:grid-cols-[minmax(0,1fr)_auto] @max-xl:gap-x-3 @max-xl:gap-y-1 @max-xl:py-3"
              >
                <td
                  className={`py-3 pr-3 @max-xl:p-0 ${identityOrder} ${projectNames ? "" : "@max-xl:pl-6"}`}
                >
                  <Link
                    href={`/deployments/${deployment.id}`}
                    className={`rounded-sm font-medium [overflow-wrap:anywhere] underline underline-offset-4 hover:text-secondary-foreground ${projectNames ? "" : "font-mono text-[0.8125rem]"}`}
                  >
                    {projectNames?.[deployment.project_id] ?? shortID}
                  </Link>
                  {projectNames && (
                    <span className="mt-1 block font-mono text-[0.8125rem] text-muted-foreground @max-xl:ml-2 @max-xl:inline">
                      {shortID}
                    </span>
                  )}
                </td>
                <td className="py-3 pr-3 @max-xl:order-2 @max-xl:p-0">
                  <DeploymentResult deployment={deployment} />
                </td>
                <td className="py-3 pr-3 font-mono text-[0.8125rem] text-secondary-foreground @max-xl:hidden">
                  {deployment.commit_sha?.slice(0, 8) ?? "Not fetched"}
                </td>
                <td
                  className={`py-3 pr-3 whitespace-nowrap text-secondary-foreground @max-xl:p-0 @max-xl:text-right @max-xl:text-[0.8125rem] ${identityOrder}`}
                >
                  <Timestamp value={deployment.created_at} />
                </td>
                <td className="py-3 text-right whitespace-nowrap tabular-nums @max-xl:order-2 @max-xl:p-0">
                  {deployment.finished_at ? (
                    duration(deployment.created_at, deployment.finished_at)
                  ) : (
                    <span className="text-muted-foreground">Not finished</span>
                  )}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

function duration(from: string, to: string) {
  const seconds = (new Date(to).getTime() - new Date(from).getTime()) / 1000;
  return seconds < 60
    ? `${seconds.toFixed(1)}s`
    : `${Math.floor(seconds / 60)}m ${Math.floor(seconds % 60)}s`;
}
