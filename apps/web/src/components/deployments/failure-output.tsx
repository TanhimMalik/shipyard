"use client";

import { useCallback, useEffect, useRef } from "react";
import { getFailureOutput } from "../../lib/deployment-client.ts";
import { withoutTerminalCodes } from "../../lib/deployments.ts";
import { LoadError } from "./presentation";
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
  const pre = useRef<HTMLPreElement | null>(null);
  const output = data?.output;
  useEffect(() => {
    // The error is normally at the end of the output.
    if (pre.current) pre.current.scrollTop = pre.current.scrollHeight;
  }, [output]);
  const title = stage === "BUILDING" ? "Build output" : "Container output";
  if (error) return <LoadError error={error} retry={refresh} />;
  return (
    <section
      aria-labelledby="failure-output-heading"
      className="overflow-hidden rounded-lg border border-border bg-card"
    >
      <h2
        id="failure-output-heading"
        className="border-b border-border px-4 py-3 text-sm font-medium"
      >
        {title}
      </h2>
      {output ? (
        <>
          <pre
            ref={pre}
            tabIndex={0}
            aria-label={`${title} from the failed deployment`}
            className="max-h-96 overflow-auto bg-terminal p-4 font-mono text-xs leading-6 break-words whitespace-pre-wrap text-terminal-foreground"
          >
            {withoutTerminalCodes(output)}
          </pre>
          <p className="border-t border-border px-4 py-2 text-xs text-muted-foreground">
            Saved when the deployment failed. Long output keeps only the end.
          </p>
        </>
      ) : (
        <p role="status" className="px-4 py-4 text-sm text-muted-foreground">
          {pending
            ? "Loading saved output…"
            : "No output was saved for this failure."}
        </p>
      )}
    </section>
  );
}
