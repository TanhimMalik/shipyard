import {
  CircleCheck,
  CircleDashed,
  LoaderCircle,
  TriangleAlert,
} from "lucide-react";
import Link from "next/link";
import type { ProjectState } from "../../lib/project-state.ts";

export const stateIcons = {
  running: { icon: CircleCheck, className: "text-success" },
  busy: { icon: LoaderCircle, className: "text-info motion-safe:animate-spin" },
  attention: { icon: TriangleAlert, className: "text-warning" },
  idle: { icon: CircleDashed, className: "text-muted-foreground" },
};

export function StateSentence({ state }: { state: ProjectState }) {
  return (
    <>
      {state.before}
      {state.releaseID && (
        <>
          {" "}
          <Link
            href={`/deployments/${state.releaseID}`}
            className="rounded-sm font-mono text-[0.8125rem] underline underline-offset-4 hover:text-foreground"
          >
            {state.releaseID.slice(0, 8)}
          </Link>
        </>
      )}
      {state.after}
    </>
  );
}

export function StatusLine({
  state,
  commit,
  checked,
}: {
  state: ProjectState;
  commit?: string | null;
  checked?: string;
}) {
  const { icon: Icon, className } = stateIcons[state.kind];
  return (
    <section
      aria-label="Current status"
      className="flex flex-wrap items-center justify-between gap-x-12 gap-y-5 border-b border-border pb-6"
    >
      <div className="flex min-w-0 flex-[1_1_20rem] gap-3.5">
        <Icon
          size={26}
          className={`mt-1 shrink-0 ${className}`}
          aria-hidden="true"
        />
        <div className="min-w-0">
          <p
            role="status"
            className="text-[1.625rem] leading-9 font-semibold tracking-tight [overflow-wrap:anywhere]"
          >
            {state.title}
          </p>
          {state.before && (
            <p className="mt-1 text-[0.9375rem] text-secondary-foreground">
              <StateSentence state={state} />
            </p>
          )}
        </div>
      </div>
      {state.kind === "running" && (commit || checked) && (
        <dl className="flex flex-wrap gap-x-10 gap-y-3 text-sm">
          {commit && (
            <div>
              <dt className="text-[0.8125rem] text-muted-foreground">Commit</dt>
              <dd className="mt-0.5 font-mono text-[0.8125rem]">
                {commit.slice(0, 8)}
              </dd>
            </div>
          )}
          {checked && (
            <div>
              <dt className="text-[0.8125rem] text-muted-foreground">
                Container checked
              </dt>
              <dd className="mt-0.5 tabular-nums">{checked} ago</dd>
            </div>
          )}
        </dl>
      )}
    </section>
  );
}
