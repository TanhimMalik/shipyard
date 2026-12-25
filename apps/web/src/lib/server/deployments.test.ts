import assert from "node:assert/strict";
import { test, type TestContext } from "node:test";
import { proxyDeployments } from "./deployments.ts";
import { proxyEventStream } from "./event-stream.ts";

const projectID = "10000000-0000-4000-8000-000000000001";
const deploymentID = "20000000-0000-4000-8000-000000000002";
const instanceID = "30000000-0000-4000-8000-000000000003";
const now = "2026-10-31T10:00:00Z";
const deployment = {
  id: deploymentID,
  project_id: projectID,
  git_url: "https://example.com/app.git",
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
  created_at: now,
  updated_at: now,
};
const event = {
  id: "12",
  deployment_id: deploymentID,
  kind: "DEPLOYMENT_CREATED",
  message: "Deployment queued.",
  metadata: {},
  created_at: now,
};

function configure(t: TestContext) {
  const names = [
    "VERCEL",
    "NODE_ENV",
    "SHIPYARD_API_URL",
    "SHIPYARD_APP_URL_TEMPLATE",
  ];
  const values = names.map((name) => process.env[name]);
  t.after(() =>
    names.forEach((name, i) => {
      const value = values[i];
      if (value === undefined) Reflect.deleteProperty(process.env, name);
      else Reflect.set(process.env, name, value);
    }),
  );
  Reflect.deleteProperty(process.env, "VERCEL");
  Reflect.set(process.env, "NODE_ENV", "production");
  Reflect.set(process.env, "SHIPYARD_API_URL", "http://127.0.0.1:8080");
  Reflect.deleteProperty(process.env, "SHIPYARD_APP_URL_TEMPLATE");
}
function request(path: string, init: RequestInit = {}) {
  return new Request(`http://127.0.0.1:3001/api/${path}`, {
    ...init,
    headers: {
      Host: "127.0.0.1:3001",
      ...Object.fromEntries(new Headers(init.headers)),
    },
  });
}
function upstreamSSE(value: string) {
  return new Response(value, {
    headers: { "Content-Type": "text/event-stream" },
  });
}

test("queueing forwards one bounded request and strips private response fields", async (t) => {
  configure(t);
  const mock = t.mock.method(
    globalThis,
    "fetch",
    async (url: URL, options: RequestInit) => {
      assert.equal(
        url.href,
        `http://127.0.0.1:8080/api/projects/${projectID}/deployments`,
      );
      assert.equal(options.method, "POST");
      assert.equal(options.body, "{}");
      assert.equal(options.redirect, "error");
      const headers = new Headers(options.headers);
      assert.equal(headers.get("Authorization"), null);
      assert.equal(headers.get("Cookie"), null);
      return Response.json(
        { ...deployment, claim_token: "private-token" },
        { status: 201 },
      );
    },
  );
  const response = await proxyDeployments(
    request(`projects/${projectID}/deployments`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        Origin: "http://127.0.0.1:3001",
        Authorization: "private-browser",
        Cookie: "private-cookie",
      },
      body: "{}",
    }),
    "history",
    projectID,
  );
  assert.equal(response.status, 201);
  assert.deepEqual(await response.json(), deployment);
  assert.equal(mock.mock.callCount(), 1);
  assert.equal(response.headers.get("Cache-Control"), "no-store");
});

test("nonlocal access, Vercel, and cross-origin mutations stop before fetch", async (t) => {
  configure(t);
  const mock = t.mock.method(globalThis, "fetch", async () => {
    throw new Error("must not fetch");
  });
  const foreign = request("overview", { headers: { Host: "evil.example" } });
  assert.equal((await proxyDeployments(foreign, "overview")).status, 403);
  Reflect.set(process.env, "VERCEL", "1");
  assert.equal(
    (await proxyDeployments(request("overview"), "overview")).status,
    503,
  );
  Reflect.deleteProperty(process.env, "VERCEL");
  const cross = request(`projects/${projectID}/deployments`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      Origin: "https://evil.example",
    },
    body: "{}",
  });
  assert.equal(
    (await proxyDeployments(cross, "history", projectID)).status,
    403,
  );
  assert.equal(mock.mock.callCount(), 0);
});

test("invalid IDs, cursors, queue settings, and repeated parameters are rejected", async (t) => {
  configure(t);
  const mock = t.mock.method(globalThis, "fetch", async () => {
    throw new Error("must not fetch");
  });
  assert.equal(
    (await proxyDeployments(request("deployments/nope"), "deployment", "nope"))
      .status,
    400,
  );
  assert.equal(
    (
      await proxyDeployments(
        request(`deployments/${deploymentID}/events?after=9223372036854775808`),
        "events",
        deploymentID,
      )
    ).status,
    400,
  );
  assert.equal(
    (
      await proxyDeployments(
        request(`projects/${projectID}/deployments?limit=2&limit=3`),
        "history",
        projectID,
      )
    ).status,
    400,
  );
  assert.equal(
    (
      await proxyDeployments(
        request(`deployments/${deploymentID}/logs?container_id=anything`),
        "logs",
        deploymentID,
      )
    ).status,
    400,
  );
  const post = request(`projects/${projectID}/deployments`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: '{"git_url":"https://evil.example"}',
  });
  assert.equal(
    (await proxyDeployments(post, "history", projectID)).status,
    400,
  );
  assert.equal(mock.mock.callCount(), 0);
});

test("untrusted API origins and raw upstream errors do not escape the gateway", async (t) => {
  configure(t);
  const mock = t.mock.method(
    globalThis,
    "fetch",
    async () => new Response("private daemon diagnostic", { status: 500 }),
  );
  Reflect.set(process.env, "SHIPYARD_API_URL", "https://remote.example");
  assert.equal(
    (await proxyDeployments(request("overview"), "overview")).status,
    503,
  );
  assert.equal(mock.mock.callCount(), 0);
  Reflect.set(process.env, "SHIPYARD_API_URL", "http://127.0.0.1:8080");
  const response = await proxyDeployments(request("overview"), "overview");
  assert.equal(response.status, 503);
  assert.doesNotMatch(await response.text(), /private daemon/);
});

test("responses cannot substitute another deployment or return stale cursors", async (t) => {
  configure(t);
  const mock = t.mock.method(globalThis, "fetch", async () =>
    Response.json({ ...deployment, id: projectID }),
  );
  assert.equal(
    (
      await proxyDeployments(
        request(`deployments/${deploymentID}`),
        "deployment",
        deploymentID,
      )
    ).status,
    503,
  );
  mock.mock.mockImplementation(async () =>
    Response.json({ events: [event], next_after: "12" }),
  );
  assert.equal(
    (
      await proxyDeployments(
        request(`deployments/${deploymentID}/events?after=12`),
        "events",
        deploymentID,
      )
    ).status,
    503,
  );
});

test("application links require an explicit safe server template", async (t) => {
  configure(t);
  const active = {
    project_id: projectID,
    deployment_id: deploymentID,
    instance_id: instanceID,
    container_id: "a".repeat(64),
    host_port: 32100,
  };
  t.mock.method(globalThis, "fetch", async () =>
    Response.json({
      active,
      desired: null,
      instances: [],
      recovery: null,
      app_url: "https://upstream.invalid",
    }),
  );
  const get = () =>
    proxyDeployments(
      request(`projects/${projectID}/status`),
      "status",
      projectID,
    );
  assert.equal((await (await get()).json()).app_url, null);
  Reflect.set(
    process.env,
    "SHIPYARD_APP_URL_TEMPLATE",
    "http://{project}.shipyard.localhost:8180/",
  );
  assert.equal(
    (await (await get()).json()).app_url,
    `http://${projectID}.shipyard.localhost:8180/`,
  );
  Reflect.set(process.env, "SHIPYARD_APP_URL_TEMPLATE", "javascript:{project}");
  assert.equal((await (await get()).json()).app_url, null);
});

test("SSE forwards validated events while stripping private fields and headers", async () => {
  const value = `retry: 2000\n\nid: 12\nevent: deployment-event\ndata: ${JSON.stringify({ ...event, private_token: "secret" })}\n\n`;
  const response = proxyEventStream(
    upstreamSSE(value),
    "stream",
    deploymentID,
    new AbortController().signal,
  );
  const text = await response.text();
  assert.match(text, /id: 12\nevent: deployment-event/);
  assert.doesNotMatch(text, /private_token|secret/);
  assert.equal(response.headers.get("Content-Type"), "text/event-stream");
});

test("SSE malformed, oversized, wrong-deployment and truncated frames become safe errors", async () => {
  for (const value of [
    `id: 12\nevent: deployment-event\ndata: ${JSON.stringify({ ...event, deployment_id: projectID })}\n\n`,
    'event: private-error\ndata: {"error":"private diagnostic"}\n\n',
    "data: " + "x".repeat(512 * 1024 + 1),
    "event: log\ndata: {",
  ]) {
    const response = proxyEventStream(
      upstreamSSE(value),
      "stream",
      deploymentID,
      new AbortController().signal,
    );
    const text = await response.text();
    assert.match(text, /event: stream-error/);
    assert.doesNotMatch(text, /private diagnostic/);
  }
});

test("canceling the browser stream cancels the upstream reader", async () => {
  let canceled = false;
  const body = new ReadableStream<Uint8Array>({
    cancel() {
      canceled = true;
    },
  });
  const response = proxyEventStream(
    new Response(body, { headers: { "Content-Type": "text/event-stream" } }),
    "logs",
    deploymentID,
    new AbortController().signal,
  );
  await response.body!.cancel();
  assert.equal(canceled, true);
});

test("HEAD cannot allocate live backend sessions", async (t) => {
  configure(t);
  const mock = t.mock.method(globalThis, "fetch", async () => {
    throw new Error("must not fetch");
  });
  for (const resource of ["stream", "logs"] as const) {
    const response = await proxyDeployments(
      request(`deployments/${deploymentID}/${resource}`, { method: "HEAD" }),
      resource,
      deploymentID,
    );
    assert.equal(response.status, 405);
  }
  assert.equal(mock.mock.callCount(), 0);
});

test("SSE control frames and reordered events cannot advance the resume cursor", async () => {
  const eventFrame = (id: string) =>
    `id: ${id}\nevent: deployment-event\ndata: ${JSON.stringify({ ...event, id })}\n\n`;
  for (const frame of [
    'id: 999\nevent: done\ndata: {"reason":"window_complete"}\n\n',
    eventFrame("11"),
    eventFrame("12") + eventFrame("11"),
  ]) {
    const response = proxyEventStream(
      upstreamSSE(frame),
      "stream",
      deploymentID,
      new AbortController().signal,
      "11",
    );
    const body = await response.text();
    assert.match(body, /event: stream-error/);
    assert.doesNotMatch(body, /id: 999/);
  }
});

test("failure output passes through only its bounded text", async (t) => {
  configure(t);
  let upstream: unknown = { output: "ERROR: exit code: 1", claim_token: "x" };
  t.mock.method(globalThis, "fetch", async (url: URL) => {
    assert.equal(
      url.href,
      `http://127.0.0.1:8080/api/deployments/${deploymentID}/failure-output`,
    );
    return Response.json(upstream);
  });
  const load = () =>
    proxyDeployments(
      request(`deployments/${deploymentID}/failure-output`),
      "failure-output",
      deploymentID,
    );
  assert.deepEqual(await (await load()).json(), {
    output: "ERROR: exit code: 1",
  });
  upstream = { output: null };
  assert.deepEqual(await (await load()).json(), { output: null });
  for (upstream of [{}, { output: 1 }, { output: "x".repeat(65537) }])
    assert.equal((await load()).status, 503);
});
