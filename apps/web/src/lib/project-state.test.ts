import assert from "node:assert/strict";
import { describe, test } from "node:test";
import {
  failureSummary,
  type Deployment,
  type ProjectStatus,
  type Recovery,
  type RuntimeInstance,
} from "./deployments.ts";
import { elapsed, overallState, projectState } from "./project-state.ts";

const now = Date.parse("2026-12-27T18:00:00Z");
const ago = (seconds: number) => new Date(now - seconds * 1000).toISOString();
const id = "e0490669-4540-4345-a622-1e3a7a35c534";
const route = {
  project_id: id,
  deployment_id: id,
  instance_id: id,
  container_id: "a".repeat(64),
  host_port: 32768,
};

function deployment(change: Partial<Deployment> = {}): Deployment {
  return {
    id,
    project_id: id,
    git_url: "https://example.com/project.git",
    branch: "main",
    app_port: 81,
    health_path: "/health",
    status: "RUNNING",
    commit_sha: null,
    image_reference: null,
    image_id: null,
    instance_id: null,
    readiness_passed: null,
    readiness_attempts: null,
    readiness_status_code: null,
    readiness_checked_at: null,
    failure_stage: null,
    failure_reason: null,
    started_at: null,
    finished_at: ago(18 * 86_400 + 60),
    created_at: ago(18 * 86_400 + 80),
    updated_at: ago(60),
    ...change,
  };
}

function project(
  instance: Partial<RuntimeInstance> = {},
  change: Partial<ProjectStatus> = {},
): ProjectStatus {
  return {
    active: route,
    desired: {
      project_id: id,
      deployment_id: id,
      running: true,
      instance_count: 1,
      generation: 1,
      retry_after: null,
      updated_at: ago(60),
    },
    instances: [
      {
        id,
        deployment_id: id,
        container_id: route.container_id,
        observed_status: "running",
        running: true,
        exit_code: 0,
        oom_killed: false,
        host_port: 32768,
        observed_at: ago(4),
        created_at: ago(60),
        updated_at: ago(4),
        absent_at: null,
        retire_after: null,
        ...instance,
      },
    ],
    recovery: null,
    app_url: null,
    ...change,
  };
}

function recovery(change: Partial<Recovery>): Recovery {
  return {
    id,
    project_id: id,
    deployment_id: id,
    instance_id: id,
    generation: 1,
    status: "STARTING",
    previous: route,
    target: null,
    readiness_passed: null,
    readiness_attempts: null,
    readiness_status_code: null,
    readiness_checked_at: null,
    failure_reason: null,
    created_at: ago(5),
    updated_at: ago(5),
    finished_at: null,
    ...change,
  };
}

const stopped = { running: false, observed_status: "exited", exit_code: 1 };

function read(status: ProjectStatus, deployments = [deployment()]) {
  const { kind, title, before, releaseID, after } = projectState(
    status,
    deployments,
    now,
  );
  return [
    kind,
    title,
    `${before}${releaseID ? ` ${releaseID.slice(0, 8)}` : ""}${after}`,
  ];
}

describe("project state", () => {
  test("reports a running release and how long it has been live", () => {
    assert.deepEqual(read(project()), [
      "running",
      "Running",
      "Release e0490669 has been live for 18 days.",
    ]);
    assert.equal(read(project(), [])[2], "Release e0490669 is live.");
  });

  test("reports a deployment in progress and what stays live", () => {
    const next = deployment({
      id: "91c18eef-d614-4428-a9ab-2fc7b91c1270",
      status: "BUILDING",
      finished_at: null,
    });
    const empty = project({}, { active: null, desired: null, instances: [] });
    assert.deepEqual(read(project(), [next, deployment()]), [
      "busy",
      "Deploying",
      "Building 91c18eef. The current release stays live until it is ready.",
    ]);
    assert.equal(
      read(project(stopped), [next, deployment()])[2],
      "Building 91c18eef. The current release is not running.",
    );
    assert.equal(read(empty, [next])[2], "Building 91c18eef.");
  });

  test("separates a new project from one that never deployed successfully", () => {
    const empty = project({}, { active: null, desired: null, instances: [] });
    assert.deepEqual(read(empty, []), [
      "idle",
      "Not deployed yet",
      "Deploy this project to give it an address.",
    ]);
    assert.equal(
      read(empty, [deployment({ status: "FAILED" })])[2],
      "No deployment has succeeded yet. The list below shows why.",
    );
  });

  test("explains a recovery in progress", () => {
    for (const [instance, reason] of [
      [stopped, "The container stopped with exit code 1. "],
      [{ ...stopped, oom_killed: true }, "The container ran out of memory. "],
      [{ absent_at: ago(3) }, "The container is missing. "],
      [{}, ""],
    ] as const)
      assert.deepEqual(read(project(instance, { recovery: recovery({}) })), [
        "busy",
        "Recovering",
        `${reason}Shipyard is starting a new copy of e0490669.`,
      ]);
  });

  test("explains a failed recovery and the next attempt", () => {
    const failed = recovery({
      status: "FAILED",
      failure_reason: "Recovery container startup failed.",
    });
    const waiting = (retryAfter: string) =>
      project(stopped, {
        desired: { ...project().desired!, retry_after: retryAfter },
        recovery: failed,
      });
    const reason =
      "Release e0490669 is down. The container stopped with exit code 1. Recovery container startup failed.";
    assert.deepEqual(read(waiting(ago(-20))), [
      "attention",
      "Not running",
      `${reason} Shipyard tries again in 20 seconds.`,
    ]);
    assert.equal(
      read(waiting(ago(5)))[2],
      `${reason} Shipyard will try again soon.`,
    );
  });

  test("does not promise a retry that is not scheduled", () => {
    assert.equal(
      read(project({ observed_status: "paused" }))[2],
      "Release e0490669 is down. The container is paused.",
    );
  });

  test("does not call a release running from an old or missing check", () => {
    assert.equal(read(project({ observed_at: ago(9 * 60) }))[1], "Running");
    assert.deepEqual(read(project({ observed_at: ago(3 * 3600) })), [
      "attention",
      "Status unknown",
      "Shipyard has not checked release e0490669 for 3 hours.",
    ]);
    assert.equal(
      read(project({ observed_at: null, running: null }))[2],
      "Shipyard has not checked release e0490669 yet.",
    );
    assert.equal(
      read(
        project({ observed_at: ago(3 * 3600), absent_at: ago(3 * 3600) }),
      )[1],
      "Not running",
    );
  });
});

test("elapsed uses the largest whole unit", () => {
  for (const [seconds, expected] of [
    [-30, "1 second"],
    [59, "59 seconds"],
    [60, "1 minute"],
    [7199, "1 hour"],
    [172_800, "2 days"],
  ] as const)
    assert.equal(elapsed(ago(seconds), now), expected);
});

test("failure summary is specific only about a missed readiness deadline", () => {
  const deadline = {
    failure_reason:
      "Application did not become ready before the readiness deadline.",
  };
  for (const [change, expected] of [
    [
      { ...deadline, readiness_status_code: 0 },
      "Last check: no answer on port 81.",
    ],
    [
      { ...deadline, readiness_status_code: 404 },
      "Last check: /health returned 404.",
    ],
    [deadline, deadline.failure_reason],
    [
      {
        failure_reason: "Application stopped before readiness completed.",
        readiness_status_code: 0,
      },
      "Application stopped before readiness completed.",
    ],
  ] as const)
    assert.equal(failureSummary(deployment(change)), expected);
});

test("overall state leads with the worst project and names it when alone", () => {
  const failed = deployment({ status: "FAILED" });
  const item = (
    name: string,
    status: ProjectStatus,
    deployments = [deployment()],
  ) => ({
    name,
    summary: {
      state: projectState(status, deployments, now),
      latest: deployments[0],
    },
  });
  const none = project({}, { active: null, instances: [] });
  const live = item("Live", project());
  const down = item("Down", project(stopped));
  const failing = item("Failing", project(), [failed, deployment()]);
  const recovering = item(
    "Recovering",
    project(stopped, { recovery: recovery({}) }),
  );
  const queued = item("Queued", none, [deployment({ status: "QUEUED" })]);
  const empty = item("Empty", none, []);
  const unread = { name: "Unread", summary: null };
  const half = "1 of 2 projects is running normally.";
  for (const [projects, ...expected] of [
    [
      [],
      "idle",
      "No projects yet",
      "Add a Git repository with a Dockerfile to deploy your first app.",
    ],
    [[live], "running", "Everything is running", "1 project is live."],
    [[live, live], "running", "Everything is running", "2 projects are live."],
    [[live, down], "attention", "Down needs attention", half],
    [[live, failing], "attention", "Failing needs attention", half],
    [[live, unread], "attention", "Unread needs attention", half],
    [
      [down, failing, recovering, empty],
      "attention",
      "2 projects need attention",
      "",
    ],
    [
      [live, live, recovering, empty],
      "busy",
      "Recovering is recovering",
      "2 of 4 projects are running normally.",
    ],
    [[queued], "busy", "Queued is deploying", ""],
    [
      [queued, recovering],
      "busy",
      "2 projects are deploying or recovering",
      "",
    ],
    [[live, empty], "idle", "Empty is not deployed yet", half],
  ] as const) {
    const { kind, title, before } = overallState([...projects]);
    assert.deepEqual([kind, title, before], expected);
  }
});
