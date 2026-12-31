import type { Metadata } from "next";
import Link from "next/link";
import { secondaryClass } from "../components/deployments/presentation";

export const metadata: Metadata = { title: "Page not found · Shipyard" };

export default function NotFound() {
  return (
    <div className="space-y-4">
      <h1 className="text-3xl font-semibold tracking-tight sm:text-[2.125rem]">
        Page not found
      </h1>
      <p className="text-[0.9375rem] text-secondary-foreground">
        Nothing in Shipyard has this address.
      </p>
      <Link href="/" className={secondaryClass}>
        Go to the overview
      </Link>
    </div>
  );
}
