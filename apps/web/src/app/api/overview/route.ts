import { proxyDeployments } from "../../../lib/server/deployments.ts";

export const dynamic = "force-dynamic";
export const runtime = "nodejs";

export function GET(request: Request) {
  return proxyDeployments(request, "overview");
}
