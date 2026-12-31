"use client";

import { Pause, Play, RotateCw } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import {
  isLogEntry,
  outputLines,
  type LogEntry,
  type OutputLine,
} from "../../lib/deployments.ts";
import { secondaryClass } from "./presentation";
import { TerminalOutput } from "./terminal-output";

type Line = OutputLine & { key: string; stream: LogEntry["stream"] };
const maxLines = 1000,
  maxCharacters = 512 * 1024;
type LogPanelProps = { deploymentID: string; instanceID?: string };
export function LogPanel(props: LogPanelProps) {
  return (
    <LogPanelContent
      key={`${props.deploymentID}:${props.instanceID ?? "active"}`}
      {...props}
    />
  );
}
function LogPanelContent({ deploymentID, instanceID }: LogPanelProps) {
  const [lines, setLines] = useState<Line[]>([]);
  const [paused, setPaused] = useState(false);
  const [stopped, setStopped] = useState(false);
  const [revision, setRevision] = useState(0);
  const [status, setStatus] = useState("Connecting…");
  const [filter, setFilter] = useState("all");
  const [follow, setFollow] = useState(true);
  const connected = useRef(false);
  useEffect(() => {
    if (paused) return;
    const query = new URLSearchParams({ tail: "200", follow: "true" });
    if (instanceID) query.set("instance_id", instanceID);
    const source = new EventSource(
      `/api/deployments/${encodeURIComponent(deploymentID)}/logs?${query}`,
    );
    let finished = false,
      activeSession = false,
      session = 0,
      sequence = 0;
    let buffered: Line[] = [];
    let timer: ReturnType<typeof setTimeout> | undefined;
    const stop = (message: string) => {
      finished = true;
      source.close();
      setStatus(message);
      setStopped(true);
    };
    const lost = () => {
      // A stream that never opened may be for a removed container.
      if (!connected.current) {
        stop("Container logs are unavailable. Check the engine and reconnect.");
        return;
      }
      finished = true;
      source.close();
      setStatus("Connection lost. Trying to reconnect…");
      timer = setTimeout(() => setRevision((n) => n + 1), 5000);
    };
    source.addEventListener("log-session", (event) => {
      try {
        const data: unknown = JSON.parse((event as MessageEvent).data);
        if (
          typeof data !== "object" ||
          data === null ||
          !("instance_id" in data) ||
          typeof data.instance_id !== "string" ||
          data.instance_id.length !== 36
        )
          throw new Error("Invalid session");
        // Docker chunks can be grouped differently on replay. Start each bounded
        // session from its latest tail instead of appending duplicate output.
        buffered = [];
        session++;
        sequence = 0;
        setLines([]);
        activeSession = true;
        connected.current = true;
        setStatus("Following container output");
      } catch {
        stop("Could not read this log stream. Reconnect to try again.");
      }
    });
    source.addEventListener("log", (event) => {
      try {
        const entry: unknown = JSON.parse((event as MessageEvent).data);
        if (!activeSession || !isLogEntry(entry))
          throw new Error("Invalid log entry");
        for (const line of outputLines(entry.message))
          buffered.push({
            ...line,
            stream: entry.stream,
            key: `${session}:${sequence++}`,
          });
        let size = buffered.reduce((sum, line) => sum + line.text.length, 0);
        while (buffered.length > maxLines || size > maxCharacters) {
          const removed = buffered.shift();
          if (removed) size -= removed.text.length;
        }
        setLines([...buffered]);
      } catch {
        stop("Could not read this log stream. Reconnect to try again.");
      }
    });
    source.addEventListener("log-error", lost);
    source.addEventListener("done", (event) => {
      try {
        const data = JSON.parse((event as MessageEvent).data) as {
          reason?: string;
        };
        if (data.reason === "window_complete") {
          activeSession = false;
          setStatus("Reconnecting to container output…");
          return;
        }
        stop(
          data.reason === "limit"
            ? "Output limit reached. Reconnect for the latest output."
            : "Container output ended.",
        );
      } catch {
        stop("Log stream ended.");
      }
    });
    source.onerror = () => {
      if (finished) return;
      if (source.readyState === EventSource.CLOSED) lost();
      else setStatus("Reconnecting to container output…");
    };
    return () => {
      finished = true;
      clearTimeout(timer);
      source.close();
    };
  }, [deploymentID, instanceID, paused, revision]);
  const visible = useMemo(
    () => lines.filter((line) => filter === "all" || filter === line.stream),
    [lines, filter],
  );
  return (
    <section
      aria-labelledby="container-output-heading"
      className="min-w-0 space-y-3"
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2
          id="container-output-heading"
          className="text-[1.0625rem] font-semibold"
        >
          Container output
        </h2>
        <div className="flex flex-wrap items-center gap-2.5">
          <label className="sr-only" htmlFor="log-stream-filter">
            Output stream
          </label>
          <select
            id="log-stream-filter"
            value={filter}
            onChange={(event) => setFilter(event.target.value)}
            className="min-h-11 rounded-lg border border-border-strong bg-card px-3 text-sm font-medium"
          >
            <option value="all">All output</option>
            <option value="stdout">stdout</option>
            <option value="stderr">stderr</option>
          </select>
          {stopped ? (
            <button
              type="button"
              onClick={() => {
                setLines([]);
                setStatus("Connecting…");
                setStopped(false);
                setRevision((n) => n + 1);
              }}
              className={secondaryClass}
            >
              <RotateCw size={14} aria-hidden="true" />
              Reconnect
            </button>
          ) : (
            <button
              type="button"
              onClick={() => {
                setPaused((value) => !value);
                setStatus(paused ? "Connecting…" : "Paused");
              }}
              className={secondaryClass}
            >
              {paused ? (
                <Play size={14} aria-hidden="true" />
              ) : (
                <Pause size={14} aria-hidden="true" />
              )}
              {paused ? "Resume" : "Pause"}
            </button>
          )}
        </div>
      </div>
      <TerminalOutput
        label="Container output"
        lines={visible}
        follow={follow}
        empty="No output to show."
      />
      <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-1 text-sm">
        <label className="flex min-h-11 items-center gap-2 text-secondary-foreground">
          <input
            type="checkbox"
            checked={follow}
            onChange={(event) => setFollow(event.target.checked)}
            className="size-4.5 accent-primary"
          />
          Follow new lines
        </label>
        <p role="status" className="text-[0.8125rem] text-muted-foreground">
          {status}
        </p>
      </div>
    </section>
  );
}
