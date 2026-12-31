"use client";

import { useRemoteData } from "./deployments/use-remote-data";

async function checkHealth(signal: AbortSignal) {
  const response = await fetch("/api/health", {
    cache: "no-store",
    signal: AbortSignal.any([signal, AbortSignal.timeout(5000)]),
  });
  if (!response.ok) throw new Error("API unavailable");
  return true;
}

export function ApiHealth() {
  const { data: online, error } = useRemoteData(checkHealth, 10_000);
  const [label, dot] = error
    ? ["API unavailable", "bg-danger"]
    : online
      ? ["API online", "bg-success"]
      : ["Checking API", "bg-muted-foreground"];

  return (
    <p
      role="status"
      className="flex items-center gap-2 text-[0.8125rem] whitespace-nowrap text-muted-foreground"
    >
      <span aria-hidden="true" className={`size-2 rounded-full ${dot}`} />
      <span className={error ? "font-medium text-danger" : "max-sm:sr-only"}>
        {label}
      </span>
    </p>
  );
}
