import type { Metadata } from "next";
import { ProjectHistory } from "../../../../components/deployments/project-history";

export const metadata: Metadata = { title: "Deployment history · Shipyard" };
export default async function HistoryPage({
  params,
}: {
  params: Promise<{ id: string }>;
}) {
  const { id } = await params;
  return <ProjectHistory id={id} />;
}
