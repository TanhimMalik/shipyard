"use client";

import { ArrowLeft } from "lucide-react";
import Link from "next/link";
import { useCallback, useEffect, useRef, useState } from "react";
import { listDeployments } from "../../lib/deployment-client.ts";
import { isUnfinished, type Deployment } from "../../lib/deployments.ts";
import { DeploymentTable } from "./deployment-table";
import { DeployButton } from "./deploy-button";
import { LoadError, Loading, secondaryClass } from "./presentation";
import { useRemoteData } from "./use-remote-data";

export function ProjectHistory({ id }: { id: string }) {
  return <HistoryContent key={id.toLowerCase()} id={id.toLowerCase()} />;
}
function HistoryContent({ id }: { id: string }) {
  const load = useCallback(
    (signal: AbortSignal) => listDeployments(id, 0, signal),
    [id],
  );
  const state = useRemoteData(load, 5000);
  const [older, setOlder] = useState<Deployment[]>([]);
  const [offset, setOffset] = useState<number | null | undefined>(undefined);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const request = useRef<AbortController | null>(null);
  useEffect(() => () => request.current?.abort(), []);
  const next = offset === undefined ? state.data?.next_offset : offset;
  async function more() {
    if (next === undefined || next === null || request.current) return;
    const controller = new AbortController();
    request.current = controller;
    setPending(true);
    setError(null);
    try {
      const page = await listDeployments(id, next, controller.signal);
      if (!controller.signal.aborted) {
        setOlder((items) => [
          ...new Map(
            [...items, ...page.deployments].map((item) => [item.id, item]),
          ).values(),
        ]);
        setOffset(page.next_offset);
      }
    } catch (error) {
      if (!controller.signal.aborted)
        setError(
          error instanceof Error ? error.message : "Could not load history.",
        );
    } finally {
      request.current = null;
      if (!controller.signal.aborted) setPending(false);
    }
  }
  const deployments = [
    ...new Map(
      [...(state.data?.deployments ?? []), ...older].map((item) => [
        item.id,
        item,
      ]),
    ).values(),
  ];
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
            Deployment history
          </h1>
          <p className="mt-2 text-sm text-muted-foreground">
            Every attempt keeps its source, readiness result, and outcome.
          </p>
        </div>
        {state.data && (
          <DeployButton
            projectID={id}
            disabled={state.data.deployments.some((item) =>
              isUnfinished(item.status),
            )}
          />
        )}
      </div>
      {state.error && <LoadError error={state.error} retry={state.refresh} />}
      {!state.data && !state.error ? (
        <Loading>Loading history…</Loading>
      ) : (
        state.data && <DeploymentTable deployments={deployments} />
      )}
      {error && (
        <p role="alert" className="text-sm text-danger">
          {error}
        </p>
      )}
      {next !== undefined && next !== null && (
        <button
          type="button"
          className={secondaryClass}
          disabled={pending}
          onClick={() => void more()}
        >
          {pending ? "Loading…" : "Load older deployments"}
        </button>
      )}
    </div>
  );
}
