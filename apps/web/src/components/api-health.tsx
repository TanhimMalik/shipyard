"use client";

import {
  CircleAlert,
  CircleCheck,
  LoaderCircle,
  RefreshCw,
} from "lucide-react";
import { useEffect, useState } from "react";

type HealthState = "checking" | "available" | "unavailable";

const states = {
  checking: {
    label: "Checking API",
    icon: LoaderCircle,
    iconClass: "animate-spin text-muted-foreground motion-reduce:animate-none",
  },
  available: {
    label: "API online",
    icon: CircleCheck,
    iconClass: "text-success",
  },
  unavailable: {
    label: "API unavailable",
    icon: CircleAlert,
    iconClass: "text-danger",
  },
};

export function ApiHealth() {
  const [health, setHealth] = useState<HealthState>("checking");
  const [attempt, setAttempt] = useState(0);
  const { label, icon: Icon, iconClass } = states[health];

  useEffect(() => {
    let active = true;
    const controller = new AbortController();
    const timeout = window.setTimeout(() => controller.abort(), 5000);

    async function check() {
      let available = false;

      try {
        const response = await fetch("/api/health", {
          cache: "no-store",
          signal: controller.signal,
        });
        if (response.status === 200) {
          const body: unknown = await response.json();
          available =
            typeof body === "object" &&
            body !== null &&
            "status" in body &&
            body.status === "ok";
        }
      } catch {
        available = false;
      } finally {
        window.clearTimeout(timeout);
      }

      if (active) {
        setHealth(available ? "available" : "unavailable");
      }
    }

    void check();
    return () => {
      active = false;
      window.clearTimeout(timeout);
      controller.abort();
    };
  }, [attempt]);

  return (
    <div className="flex items-center gap-1 rounded-lg border border-border bg-card pl-2.5 text-xs text-secondary-foreground sm:gap-2">
      <p
        role="status"
        aria-atomic="true"
        title={label}
        className="flex items-center gap-1.5"
      >
        <Icon size={14} className={iconClass} aria-hidden="true" />
        <span className="sr-only sm:not-sr-only">{label}</span>
      </p>
      <button
        type="button"
        aria-label="Check API again"
        title="Check API again"
        disabled={health === "checking"}
        onClick={() => {
          setHealth("checking");
          setAttempt((current) => current + 1);
        }}
        className="flex size-9 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground disabled:cursor-wait disabled:opacity-50"
      >
        <RefreshCw size={14} aria-hidden="true" />
      </button>
    </div>
  );
}
