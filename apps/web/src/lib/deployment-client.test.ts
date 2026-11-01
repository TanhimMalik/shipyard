import assert from "node:assert/strict";
import { describe, test } from "node:test";
import {
  DeploymentRequestError,
  getDeployment,
  getProjectStatus,
  listDeployments,
  queueDeployment,
} from "./deployment-client.ts";
import {
  instanceState,
  isDeployment,
  isDeploymentEvent,
  isProjectStatus,
  isOverview,
  isRecovery,
  type Deployment,
} from "./deployments.ts";

const id = "b03d6a37-22cb-4c53-9328-2b4327caa221";
function fixture(): Deployment {
  return {
    id,
    project_id: id,
    git_url: "https://example.com/project.git",
    branch: "main",
    app_port: 8080,
    health_path: "/ready",
    status: "QUEUED",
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
    finished_at: null,
    created_at: "2026-10-31T10:00:00Z",
    updated_at: "2026-10-31T10:00:00Z",
  };
}

describe("deployment data", () => {
  test("rejects unrecognized stages, unsafe links, and invalid observed values", () => {
    assert.equal(isDeployment(fixture()), true);
    for (const change of [
      { status: "HEALTHY" },
      { git_url: "javascript:alert(1)" },
      { git_url: "https://secret@example.com/repo" },
      { app_port: 0 },
      { instance_id: "container-from-browser" },
      { readiness_passed: "true" },
      { created_at: "never" },
    ])
      assert.equal(isDeployment({ ...fixture(), ...change }), false);
    assert.equal(
      isProjectStatus({
        active: null,
        desired: null,
        instances: [],
        recovery: null,
        app_url: "javascript:alert(1)",
      }),
      false,
    );
  });
  test("rejects impossible overview counts and cross-release recovery identities", () => {
    const overview = {
      project_count: 1,
      observed_running_count: 1,
      unfinished_count: 2,
      attention_count: 0,
      recent_deployments: [],
    };
    assert.equal(isOverview(overview), true);
    assert.equal(isOverview({ ...overview, observed_running_count: 2 }), false);
    assert.equal(isOverview({ ...overview, attention_count: 2 }), false);
    const previousInstance = "b03d6a37-22cb-4c53-9328-2b4327caa222";
    const candidate = "b03d6a37-22cb-4c53-9328-2b4327caa223";
    const previous = {
      project_id: id,
      deployment_id: id,
      instance_id: previousInstance,
      container_id: "a".repeat(64),
      host_port: 32001,
    };
    const target = {
      ...previous,
      instance_id: candidate,
      container_id: "b".repeat(64),
      host_port: 32002,
    };
    const recovery = {
      id,
      project_id: id,
      deployment_id: id,
      instance_id: candidate,
      generation: 1,
      status: "ACTIVATING",
      previous,
      target,
      readiness_passed: true,
      readiness_attempts: 1,
      readiness_status_code: 200,
      readiness_checked_at: "2026-10-31T10:00:00Z",
      failure_reason: null,
      created_at: "2026-10-31T10:00:00Z",
      updated_at: "2026-10-31T10:00:00Z",
      finished_at: null,
    };
    assert.equal(isRecovery(recovery), true);
    assert.equal(isRecovery({ ...recovery, token: "private" }), false);
    assert.equal(
      isRecovery({
        ...recovery,
        previous: { ...previous, project_id: candidate },
      }),
      false,
    );
    assert.equal(
      isRecovery({
        ...recovery,
        target: { ...target, instance_id: previousInstance },
      }),
      false,
    );
  });
  test("keeps absent containers separate from their last running observation", () => {
    assert.equal(instanceState(), "Not observed");
    assert.equal(
      instanceState({
        id,
        deployment_id: id,
        container_id: "a".repeat(64),
        observed_status: "running",
        running: true,
        exit_code: 0,
        oom_killed: false,
        host_port: 32000,
        observed_at: "2026-10-31T10:00:00Z",
        created_at: "2026-10-31T10:00:00Z",
        updated_at: "2026-10-31T10:00:00Z",
        absent_at: "2026-10-31T10:01:00Z",
        retire_after: null,
      }),
      "Missing",
    );
  });
  test("handles large event IDs without converting them to unsafe JS numbers", () => {
    const event = {
      id: "9007199254740993",
      deployment_id: id,
      kind: "DEPLOYMENT_CREATED",
      message: "Deployment queued.",
      metadata: {},
      created_at: "2026-10-31T10:00:00Z",
    };
    assert.equal(isDeploymentEvent(event), true);
    assert.equal(isDeploymentEvent({ ...event, id: 9007199254740993 }), false);
    assert.equal(
      isDeploymentEvent({ ...event, id: "9223372036854775808" }),
      false,
    );
    assert.equal(
      isDeploymentEvent({ ...event, metadata: { value: "x".repeat(4096) } }),
      false,
    );
  });
});

describe("deployment browser client", { concurrency: false }, () => {
  test("queues exactly one same-origin request using project settings", async (t) => {
    const mock = t.mock.method(
      globalThis,
      "fetch",
      async (path: RequestInfo | URL, options?: RequestInit) => {
        assert.equal(String(path), `/api/projects/${id}/deployments`);
        assert.equal(options?.method, "POST");
        assert.equal(options?.body, "{}");
        assert.equal(options?.cache, "no-store");
        return Response.json(fixture(), { status: 201 });
      },
    );
    assert.deepEqual(await queueDeployment(id), fixture());
    assert.equal(mock.mock.callCount(), 1);
  });
  test("does not retry a deployment with an uncertain network result", async (t) => {
    const mock = t.mock.method(globalThis, "fetch", async () => {
      throw new Error("private backend detail");
    });
    await assert.rejects(
      queueDeployment(id),
      (error) =>
        error instanceof DeploymentRequestError &&
        error.status === 503 &&
        error.message ===
          "Could not confirm deployment. Check history before trying again.",
    );
    assert.equal(mock.mock.callCount(), 1);
  });
  test("rejects an invalid queue acknowledgement without suggesting a blind retry", async (t) => {
    t.mock.method(globalThis, "fetch", async () =>
      Response.json({ id }, { status: 201 }),
    );
    await assert.rejects(
      queueDeployment(id),
      /Check history before trying again/,
    );
  });
  test("preserves a bounded public conflict response", async (t) => {
    t.mock.method(globalThis, "fetch", async () =>
      Response.json(
        { error: "This project has an operation in progress." },
        { status: 409 },
      ),
    );
    await assert.rejects(
      queueDeployment(id),
      (error) =>
        error instanceof DeploymentRequestError &&
        error.status === 409 &&
        error.message === "This project has an operation in progress.",
    );
  });
  test("rejects oversized responses while consuming the body", async (t) => {
    let canceled = false;
    t.mock.method(
      globalThis,
      "fetch",
      async () =>
        new Response(
          new ReadableStream({
            start(controller) {
              controller.enqueue(new Uint8Array(2 * 1024 * 1024 + 1));
            },
            cancel() {
              canceled = true;
            },
          }),
        ),
    );
    await assert.rejects(
      getDeployment(id),
      /Deployment service is unavailable/,
    );
    assert.equal(canceled, true);
  });
  test("cancels a stalled response body when its caller leaves", async (t) => {
    const controller = new AbortController();
    let entered: (() => void) | undefined;
    const reading = new Promise<void>((resolve) => {
      entered = resolve;
    });
    let canceled = false;
    t.mock.method(
      globalThis,
      "fetch",
      async () =>
        new Response(
          new ReadableStream({
            pull() {
              entered?.();
            },
            cancel() {
              canceled = true;
            },
          }),
        ),
    );
    const pending = getProjectStatus(id, controller.signal);
    await reading;
    controller.abort();
    await assert.rejects(pending, /Deployment service is unavailable/);
    assert.equal(canceled, true);
  });
  test("encodes identifiers and rejects malformed history pagination", async (t) => {
    const mock = t.mock.method(
      globalThis,
      "fetch",
      async (path: RequestInfo | URL) => {
        assert.equal(
          String(path),
          `/api/projects/${encodeURIComponent(id + "/bad")}/deployments?limit=20&offset=20`,
        );
        return Response.json({ deployments: [fixture()], next_offset: "40" });
      },
    );
    await assert.rejects(
      listDeployments(id + "/bad", 20),
      /Deployment service is unavailable/,
    );
    assert.equal(mock.mock.callCount(), 1);
  });
});
