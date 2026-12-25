import { proxyDeployments } from "../../../../../lib/server/deployments.ts";

export const dynamic = "force-dynamic";
export const runtime = "nodejs";

export async function GET(
  request: Request,
  context: { params: Promise<{ id: string }> },
) {
  const { id } = await context.params;
  return proxyDeployments(request, "failure-output", id);
}
