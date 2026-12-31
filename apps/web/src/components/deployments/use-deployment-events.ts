"use client";

import { useCallback, useEffect, useState } from "react";
import { listEvents } from "../../lib/deployment-client.ts";
import {
  isDeploymentEvent,
  type DeploymentEvent,
} from "../../lib/deployments.ts";

export function useDeploymentEvents(deploymentID: string, online: boolean) {
  const [events, setEvents] = useState<DeploymentEvent[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [revision, setRevision] = useState(0);
  const reconnect = useCallback(() => {
    setError(null);
    setRevision((n) => n + 1);
  }, []);
  useEffect(() => {
    if (!online) return;
    const controller = new AbortController();
    let source: EventSource | undefined;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let saved: DeploymentEvent[] = [];
    let after = "0";
    const append = (incoming: DeploymentEvent[]) => {
      for (const event of incoming) {
        if (BigInt(event.id) <= BigInt(after)) continue;
        after = event.id;
        saved = [...saved, event];
        // The first events time the steps, so drop the oldest recoveries.
        if (saved.length > 1000) saved.splice(20, 1);
      }
      setEvents(saved);
    };
    const retry = (message: string) => {
      source?.close();
      if (controller.signal.aborted) return;
      setError(message);
      timer = setTimeout(() => setRevision((n) => n + 1), 5000);
    };
    const stop = () => retry("Updates to these steps have stopped.");
    async function start() {
      try {
        for (let batch = 0; batch < 10; batch++) {
          const page = await listEvents(deploymentID, after, controller.signal);
          if (controller.signal.aborted) return;
          append(page.events);
          if (!page.next_after || page.events.length === 0) break;
        }
      } catch {
        retry("Could not load the step times.");
        return;
      }
      setError(null);
      source = new EventSource(
        `/api/deployments/${encodeURIComponent(deploymentID)}/stream?after=${after}`,
      );
      source.addEventListener("deployment-event", (event) => {
        try {
          const next: unknown = JSON.parse((event as MessageEvent).data);
          if (!isDeploymentEvent(next) || next.deployment_id !== deploymentID)
            throw new Error("Invalid event");
          append([next]);
        } catch {
          stop();
        }
      });
      source.addEventListener("stream-error", stop);
      source.onerror = () => {
        if (source?.readyState === EventSource.CLOSED) stop();
      };
    }
    void start();
    return () => {
      controller.abort();
      clearTimeout(timer);
      source?.close();
    };
  }, [deploymentID, online, revision]);
  return { events, error, reconnect };
}
