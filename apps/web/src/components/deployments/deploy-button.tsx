"use client";

import { LoaderCircle, Rocket } from "lucide-react";
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { queueDeployment } from "../../lib/deployment-client.ts";
import { actionClass } from "./presentation";

export function DeployButton({
  projectID,
  disabled = false,
}: {
  projectID: string;
  disabled?: boolean;
}) {
  const router = useRouter();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const request = useRef<AbortController | null>(null);
  useEffect(() => () => request.current?.abort(), []);
  async function deploy() {
    if (request.current || disabled) return;
    const controller = new AbortController();
    request.current = controller;
    setPending(true);
    setError(null);
    try {
      const deployment = await queueDeployment(projectID, controller.signal);
      if (!controller.signal.aborted)
        router.push(`/deployments/${deployment.id}`);
    } catch (error) {
      if (!controller.signal.aborted)
        setError(
          error instanceof Error
            ? error.message
            : "Could not confirm deployment. Check history before trying again.",
        );
    } finally {
      if (!controller.signal.aborted) setPending(false);
      request.current = null;
    }
  }
  return (
    <div className="space-y-2">
      <button
        type="button"
        disabled={disabled}
        aria-disabled={pending}
        onClick={() => void deploy()}
        className={actionClass}
      >
        {pending ? (
          <LoaderCircle
            size={16}
            className="animate-spin motion-reduce:animate-none"
            aria-hidden="true"
          />
        ) : (
          <Rocket size={16} aria-hidden="true" />
        )}
        {pending ? "Queueing…" : disabled ? "Deployment in progress" : "Deploy"}
      </button>
      {error && (
        <p role="alert" className="max-w-sm text-sm text-danger">
          {error}
        </p>
      )}
    </div>
  );
}
