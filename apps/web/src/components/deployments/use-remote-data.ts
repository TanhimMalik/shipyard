"use client";

import { useCallback, useEffect, useState } from "react";

export function useRemoteData<T>(
  load: (signal: AbortSignal) => Promise<T>,
  interval = 0,
) {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [pending, setPending] = useState(true);
  const [revision, setRevision] = useState(0);
  const refresh = useCallback(() => {
    setPending(true);
    setRevision((n) => n + 1);
  }, []);
  useEffect(() => {
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    async function update() {
      try {
        const next = await load(controller.signal);
        if (!controller.signal.aborted) {
          setData(next);
          setError(null);
        }
      } catch (error) {
        if (!controller.signal.aborted)
          setError(
            error instanceof Error
              ? error.message
              : "Could not load data. Try again.",
          );
      } finally {
        if (!controller.signal.aborted) {
          setPending(false);
          if (interval > 0)
            timer = setTimeout(() => {
              void update();
            }, interval);
        }
      }
    }
    void update();
    return () => {
      controller.abort();
      clearTimeout(timer);
    };
  }, [load, interval, revision]);
  return { data, error, pending, refresh };
}
