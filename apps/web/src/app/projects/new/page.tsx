import type { Metadata } from "next";
import { CreateProjectForm } from "../../../components/projects/create-project-form";

export const metadata: Metadata = { title: "New project · Shipyard" };

export default function NewProjectPage() {
  return (
    <div className="max-w-3xl space-y-6">
      <div>
        <h1 className="text-3xl font-semibold tracking-tight sm:text-[2.125rem]">
          New project
        </h1>
        <p className="mt-2 text-sm text-muted-foreground">
          Add a Git repository with a Dockerfile and tell Shipyard where your
          application listens.
        </p>
      </div>
      <CreateProjectForm />
    </div>
  );
}
