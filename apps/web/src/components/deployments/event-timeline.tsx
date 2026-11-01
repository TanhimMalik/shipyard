"use client";

import { Activity, CircleCheck, CircleX } from "lucide-react";
import { useEffect, useState } from "react";
import { listEvents } from "../../lib/deployment-client.ts";
import {
  isDeploymentEvent,
  type DeploymentEvent,
} from "../../lib/deployments.ts";
import { Loading, secondaryClass, Timestamp } from "./presentation";

export function EventTimeline({ deploymentID }: { deploymentID: string }) {
  const [events, setEvents] = useState<DeploymentEvent[]>([]);
  const [connection, setConnection] = useState("Loading events…");
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    let source: EventSource | undefined;
    let stopped = false;
    const saved = new Map<string, DeploymentEvent>();
    const append = (incoming: DeploymentEvent[]) => {
      for (const event of incoming) saved.set(event.id, event);
      const ordered = [...saved.values()].sort((a, b) =>
        BigInt(a.id) < BigInt(b.id) ? -1 : 1,
      );
      while (ordered.length > 1000) {
        const removed = ordered.shift();
        if (removed) saved.delete(removed.id);
      }
      if (!stopped) setEvents(ordered);
    };
    async function start() {
      try {
        let after = "0";
        for (let batch = 0; batch < 10; batch++) {
          const page = await listEvents(deploymentID, after, controller.signal);
          append(page.events);
          const last = page.events.at(-1)?.id;
          if (last) after = last;
          if (!page.next_after) break;
          if (
            BigInt(page.next_after) <= BigInt(after) &&
            page.next_after !== last
          )
            throw new Error("Invalid event cursor");
          after = page.next_after;
        }
        if (stopped) return;
        source = new EventSource(
          `/api/deployments/${encodeURIComponent(deploymentID)}/stream?after=${after}`,
        );
        source.onopen = () => {
          if (!stopped) setConnection("Live events");
        };
        source.addEventListener("deployment-event", (event) => {
          try {
            const next: unknown = JSON.parse((event as MessageEvent).data);
            if (!isDeploymentEvent(next) || next.deployment_id !== deploymentID)
              throw new Error("Invalid event");
            append([next]);
          } catch {
            source?.close();
            if (!stopped)
              setConnection("Could not read events. Reconnect to try again.");
          }
        });
        source.addEventListener("done", () => {
          if (!stopped) setConnection("Reconnecting to events…");
        });
        source.addEventListener("stream-error", () => {
          source?.close();
          if (!stopped)
            setConnection("Events are unavailable. Reconnect to try again.");
        });
        source.onerror = () => {
          if (!stopped)
            setConnection(
              source?.readyState === EventSource.CLOSED
                ? "Events are unavailable. Reconnect to try again."
                : "Reconnecting to events…",
            );
        };
      } catch {
        if (!stopped)
          setConnection("Events are unavailable. Reconnect to try again.");
      }
    }
    void start();
    return () => {
      stopped = true;
      controller.abort();
      source?.close();
    };
  }, [deploymentID, revision]);
  return (
    <section
      className="rounded-lg border border-border bg-card"
      aria-labelledby="deployment-events-heading"
    >
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border px-4 py-3">
        <div>
          <h2 id="deployment-events-heading" className="text-sm font-medium">
            Deployment timeline
          </h2>
          <p role="status" className="mt-1 text-xs text-muted-foreground">
            {connection}
          </p>
        </div>
        <button
          type="button"
          className={secondaryClass}
          onClick={() => {
            setConnection("Loading events…");
            setRevision((n) => n + 1);
          }}
        >
          Reconnect
        </button>
      </div>
      {events.length ? (
        <ol className="divide-y divide-border">
          {events.map((event) => {
            const failed = event.kind.includes("FAILED"),
              complete = /COMPLETED|PASSED|ACTIVATED|RECOVERED/.test(
                event.kind,
              );
            const Icon = failed ? CircleX : complete ? CircleCheck : Activity;
            return (
              <li key={event.id} className="flex items-start gap-3 px-4 py-3">
                <Icon
                  size={16}
                  className={`mt-0.5 shrink-0 ${failed ? "text-danger" : complete ? "text-success" : "text-muted-foreground"}`}
                  aria-hidden="true"
                />
                <div className="min-w-0 flex-1">
                  <p className="text-sm break-words">{event.message}</p>
                  <p className="mt-1 font-mono text-[11px] break-all text-muted-foreground">
                    {event.kind.toLowerCase().replaceAll("_", " ")}
                  </p>
                </div>
                <span className="shrink-0 text-right text-xs text-muted-foreground">
                  <Timestamp value={event.created_at} />
                </span>
              </li>
            );
          })}
        </ol>
      ) : connection === "Loading events…" ? (
        <div className="px-4">
          <Loading>Loading timeline…</Loading>
        </div>
      ) : (
        <p className="px-4 py-8 text-sm text-muted-foreground">
          No recorded events yet. Historical deployments may only have a
          saved-state snapshot.
        </p>
      )}
      <p className="border-t border-border px-4 py-2 text-xs text-muted-foreground">
        Persisted deployment actions. Container output is shown separately.
      </p>
    </section>
  );
}
