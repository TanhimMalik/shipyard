"use client";

import { useEffect, useRef } from "react";
import type { OutputLine } from "../../lib/deployments.ts";

const clock = new Intl.DateTimeFormat(undefined, { timeStyle: "medium" });
const day = new Intl.DateTimeFormat(undefined, { dateStyle: "medium" });

export function TerminalOutput({
  label,
  lines,
  follow = true,
  empty,
}: {
  label: string;
  lines: (OutputLine & { key: string | number })[];
  follow?: boolean;
  empty: string;
}) {
  const output = useRef<HTMLDivElement | null>(null);
  useEffect(() => {
    if (follow && output.current)
      output.current.scrollTop = output.current.scrollHeight;
  }, [lines, follow]);
  const rows = lines.map(({ key, time, text }) => {
    const date = time ? new Date(time) : null;
    return { key, text, date, day: date && day.format(date) };
  });
  return (
    <div
      ref={output}
      role="region"
      aria-label={label}
      tabIndex={0}
      className="max-h-96 min-h-42 overflow-auto rounded-lg border border-border bg-terminal px-4 py-3.5 font-mono text-[0.8125rem] leading-[1.7] text-terminal-foreground sm:px-5"
    >
      {rows.length === 0 && <p className="text-gray-400">{empty}</p>}
      {rows.map((row, index) => (
        <div key={row.key}>
          {row.day && row.day !== rows[index - 1]?.day && (
            <p className="text-gray-400 select-none">{row.day}</p>
          )}
          <div className="flex gap-4">
            {row.date && (
              <time
                dateTime={row.date.toISOString()}
                className="shrink-0 text-gray-400 select-none"
              >
                {clock.format(row.date)}
              </time>
            )}
            <span className="min-w-0 [overflow-wrap:anywhere] whitespace-pre-wrap">
              {row.text || " "}
            </span>
          </div>
        </div>
      ))}
    </div>
  );
}
