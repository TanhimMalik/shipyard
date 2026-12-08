"use client";

import { ChevronRight } from "lucide-react";
import { usePathname } from "next/navigation";
import { BrandMark } from "../brand-mark";

export function ShellBreadcrumb() {
  const pathname = usePathname();
  const label = pathname.startsWith("/deployments/")
    ? "Deployment"
    : pathname.endsWith("/deployments")
      ? "Deployment history"
      : pathname.endsWith("/logs")
        ? "Container logs"
        : pathname === "/projects/new"
          ? "New project"
          : pathname.startsWith("/projects/")
            ? "Project"
            : pathname === "/projects"
              ? "Projects"
              : "Overview";

  return (
    <div className="flex min-w-0 items-center gap-2">
      <BrandMark className="size-7 shrink-0 md:hidden" />
      <span className="sr-only text-muted-foreground md:not-sr-only">
        Shipyard
      </span>
      <ChevronRight
        size={14}
        className="hidden shrink-0 text-muted-foreground md:block"
        aria-hidden="true"
      />
      <span className="truncate font-medium" title={label}>
        {label}
      </span>
    </div>
  );
}
