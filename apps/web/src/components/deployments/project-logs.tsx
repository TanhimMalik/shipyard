"use client";

import { ArrowLeft } from "lucide-react";
import Link from "next/link";
import { useCallback, useState } from "react";
import { getProjectStatus } from "../../lib/deployment-client.ts";
import { instanceState } from "../../lib/deployments.ts";
import { LogPanel } from "./log-panel";
import { LoadError, Loading } from "./presentation";
import { useRemoteData } from "./use-remote-data";

export function ProjectLogs({ id }: { id: string }) {
  return <LogsContent key={id.toLowerCase()} id={id.toLowerCase()} />;
}
function LogsContent({ id }: { id: string }) {
  const load = useCallback(
    (signal: AbortSignal) => getProjectStatus(id, signal),
    [id],
  );
  const state = useRemoteData(load, 5000);
  const [selected, setSelected] = useState("");
  const status = state.data;
  const instance =
    status?.instances.find(
      (item) => item.id === (selected || status.active?.instance_id),
    ) ?? status?.instances[0];
  return (
    <div className="space-y-6">
      <Link
        href={`/projects/${id}`}
        className="inline-flex min-h-10 items-center gap-2 rounded-sm text-sm text-secondary-foreground hover:text-foreground"
      >
        <ArrowLeft size={15} aria-hidden="true" />
        Back to project
      </Link>
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">
            Container logs
          </h1>
          <p className="mt-2 text-sm text-muted-foreground">
            Read stdout and stderr directly from a managed container.
          </p>
        </div>
        {status && status.instances.length > 0 && (
          <div className="space-y-1">
            <label
              htmlFor="log-instance"
              className="block text-xs text-muted-foreground"
            >
              Instance
            </label>
            <select
              id="log-instance"
              value={instance?.id ?? ""}
              onChange={(event) => setSelected(event.target.value)}
              className="min-h-10 max-w-full rounded-lg border border-border-strong bg-card px-3 text-xs"
            >
              {status.instances.map((item) => (
                <option key={item.id} value={item.id}>
                  {item.id.slice(0, 8)} · {instanceState(item)}
                  {item.id === status.active?.instance_id ? " · active" : ""}
                </option>
              ))}
            </select>
          </div>
        )}
      </div>
      {state.error && <LoadError error={state.error} retry={state.refresh} />}
      {!status && !state.error ? (
        <Loading>Loading container instances…</Loading>
      ) : instance ? (
        <LogPanel
          key={instance.id}
          deploymentID={instance.deployment_id}
          instanceID={instance.id}
        />
      ) : (
        status && (
          <div className="rounded-lg border border-dashed border-border-strong bg-card px-5 py-10">
            <h2 className="text-sm font-medium">No container output yet</h2>
            <p className="mt-2 text-sm text-muted-foreground">
              Deploy this project to start a managed container. Build failures
              are recorded in the deployment timeline.
            </p>
          </div>
        )
      )}
      <p className="text-xs leading-5 text-muted-foreground">
        Removed containers no longer have Docker logs. Deployment events remain
        available in history.
      </p>
    </div>
  );
}
