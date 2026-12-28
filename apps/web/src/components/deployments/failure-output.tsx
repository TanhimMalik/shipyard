"use client";

import { useCallback, useMemo } from "react";
import { getFailureOutput } from "../../lib/deployment-client.ts";
import { outputLines } from "../../lib/deployments.ts";
import { LoadError } from "./presentation";
import { TerminalOutput } from "./terminal-output";
import { useRemoteData } from "./use-remote-data";

export function FailureOutput({
  deploymentID,
  stage,
}: {
  deploymentID: string;
  stage: string | null;
}) {
  const load = useCallback(
    (signal: AbortSignal) => getFailureOutput(deploymentID, signal),
    [deploymentID],
  );
  const { data, error, pending, refresh } = useRemoteData(load);
  const output = data?.output;
  const lines = useMemo(
    () =>
      output
        ? outputLines(output).map((line, key) => ({ ...line, key }))
        : null,
    [output],
  );
  const title = stage === "BUILDING" ? "Build output" : "Container output";
  return (
    <section
      aria-labelledby="failure-output-heading"
      className="min-w-0 space-y-3"
    >
      <div className="flex flex-wrap items-baseline justify-between gap-3">
        <h2
          id="failure-output-heading"
          className="text-[1.0625rem] font-semibold"
        >
          {title}
        </h2>
        {lines && (
          <p className="text-[0.8125rem] text-muted-foreground">
            Saved when it failed. Long output keeps only the end.
          </p>
        )}
      </div>
      {error ? (
        <LoadError error={error} retry={refresh} />
      ) : lines ? (
        <TerminalOutput
          label={`${title} from the failed deployment`}
          lines={lines}
          empty=""
        />
      ) : (
        <p role="status" className="text-sm text-muted-foreground">
          {pending
            ? "Loading saved output…"
            : "No output was saved for this failure."}
        </p>
      )}
    </section>
  );
}
