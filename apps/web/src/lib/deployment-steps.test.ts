import assert from "node:assert/strict";
import { test } from "node:test";
import { deploymentSteps, duration } from "./deployment-steps.ts";
import {
  outputLines,
  type Deployment,
  type DeploymentEvent,
} from "./deployments.ts";

const id = "e0490669-4540-4345-a622-1e3a7a35c534";
const start = Date.parse("2026-12-09T05:26:51Z");
const at = (ms: number) => new Date(start + ms).toISOString();

function deployment(change: Partial<Deployment>): Deployment {
  return {
    id,
    project_id: id,
    git_url: "https://example.com/project.git",
    branch: "main",
    app_port: 80,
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
    finished_at: null,
    created_at: at(0),
    updated_at: at(0),
    ...change,
  };
}

const events = (
  [
    ["DEPLOYMENT_CREATED", 0],
    ["SOURCE_FETCH_STARTED", 400],
    ["SOURCE_FETCH_COMPLETED", 800],
    ["BUILD_STARTED", 800],
    ["BUILD_COMPLETED", 20_200],
    ["INSTANCE_STARTING", 20_200],
    ["INSTANCE_STARTED", 20_300],
    ["HEALTH_CHECK_STARTED", 20_300],
    ["HEALTH_CHECK_PASSED", 20_310],
    ["ACTIVATION_STARTED", 20_310],
    ["ROUTE_ACTIVATED", 20_550],
  ] as const
).map(([kind, ms], index): DeploymentEvent => ({
  id: String(index + 1),
  deployment_id: id,
  kind,
  message: kind,
  metadata: {},
  created_at: at(ms),
}));

const read = (
  change: Partial<Deployment>,
  recorded: DeploymentEvent[],
  now = start + 90_000,
) =>
  deploymentSteps(deployment(change), recorded, now).map(({ state, ms }) => [
    state,
    ms,
  ]);

test("steps time a finished deployment", () => {
  assert.deepEqual(read({ finished_at: at(20_550) }, events), [
    ["done", 400],
    ["done", 400],
    ["done", 19_400],
    ["done", 100],
    ["done", 10],
    ["done", 240],
  ]);
});

test("steps stop at the one that failed", () => {
  assert.deepEqual(
    read(
      {
        status: "FAILED",
        failure_stage: "HEALTH_CHECKING",
        finished_at: at(50_300),
      },
      events.slice(0, 8),
    ).slice(3),
    [
      ["done", 100],
      ["failed", 30_000],
      ["waiting", null],
    ],
  );
});

test("the current step keeps counting", () => {
  assert.deepEqual(
    read({ status: "BUILDING" }, events.slice(0, 4), start + 5800).slice(1, 4),
    [
      ["done", 400],
      ["current", 5000],
      ["waiting", null],
    ],
  );
  assert.deepEqual(
    read({ status: "QUEUED" }, events.slice(0, 1), start - 50)[0],
    ["current", 0],
  );
});

test("steps without recorded events have no times", () => {
  for (const step of read({ finished_at: at(20_550) }, []))
    assert.deepEqual(step, ["done", null]);
  assert.deepEqual(
    read({ status: "STARTING" }, events.slice(0, 4))[2],
    ["done", null],
    "the build's end has not arrived yet",
  );
});

test("duration keeps short steps readable", () => {
  for (const [ms, expected] of [
    [0, "<0.1s"],
    [49, "<0.1s"],
    [50, "0.1s"],
    [20_550, "20.6s"],
    [59_949, "59.9s"],
    [59_960, "1m 0s"],
    [125_000, "2m 5s"],
  ] as const)
    assert.equal(duration(ms), expected);
});

test("output lines separate Docker's timestamp from the text", () => {
  assert.deepEqual(
    outputLines(
      "2026-12-09T05:27:11.838712279Z 2026/12/09 05:27:11 Starting\r\n2026-12-09T05:27:12Z \u001b[31m  indented\u001b[0m\n2026-12-09T05:27:13.1Z\n",
    ),
    [
      { time: "2026-12-09T05:27:11Z", text: "2026/12/09 05:27:11 Starting" },
      { time: "2026-12-09T05:27:12Z", text: "  indented" },
      { time: "2026-12-09T05:27:13Z", text: "" },
    ],
  );
  assert.deepEqual(outputLines("#5 [2/3] RUN make\n\n#5 ERROR"), [
    { time: null, text: "#5 [2/3] RUN make" },
    { time: null, text: "" },
    { time: null, text: "#5 ERROR" },
  ]);
});
