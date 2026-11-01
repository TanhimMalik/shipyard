import type { Metadata } from "next";
import { ProjectLogs } from "../../../../components/deployments/project-logs";

export const metadata: Metadata = { title: "Container logs · Shipyard" };
export default async function LogsPage({
  params,
}: {
  params: Promise<{ id: string }>;
}) {
  const { id } = await params;
  return <ProjectLogs id={id} />;
}
