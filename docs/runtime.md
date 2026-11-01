# Runtime recovery

Shipyard keeps the desired release, its current route, and Docker observations
separate from deployment attempt history. Completing a deployment sets that
project's desired release to one running instance. A failed replacement leaves
the previous desired release unchanged.

The worker checks managed applications every five seconds between deployment
jobs. A long checkout or build delays that check; V1 uses one serial worker. A
stopped, missing, or port-changed active container causes a durable recovery
attempt with a fresh instance ID, using the saved image and exact commit. The
worker does not fetch or rebuild the repository during recovery.

The new instance must pass direct HTTP readiness and the same verified Traefik
switch as a deployment. Recovery updates the current route and runtime identity
without changing the original deployment's completion time, readiness result, or
initial instance. Later deployments snapshot this recovered binding, so a failed
switch restores the correct current instance.

## Interrupted work

Recovery holds the worker's database lease and the local route coordinator.
Before any Docker creation, PostgreSQL records the recovery and planned instance.
The first observed full Docker ID is pinned. Taking an interrupted recovery
rotates its private claim token after waiting for the previous route writer.

An interruption before activation restores the saved route and cleans the
candidate. A published activation is verified and completed, or restored before
candidate cleanup. Unknown Docker, database, route, or proxy outcomes preserve
unfinished work and stop the worker for inspection. Restart after restoring the
dependency to resolve that saved work. A lost confirmation response never causes
a blind rollback.

Known application failures preserve the desired release and wait 30 seconds
before another recovery attempt. A missing saved image needs operator attention;
Shipyard retains the release record and does not silently rebuild another commit.

## Retirement

A successful deployment or recovery schedules the previous instances for
retirement after five seconds. Before stopping anything, the worker verifies the
current active container and its ready proxy route. If the route is not ready,
retirement waits for another pass.

The worker checks current and pending references, stops the exact owned container
with SIGTERM, removes it without force, and records verified absence. Partial
cleanup is retryable. Pinned Docker IDs and past observations remain available
after removal. Images and BuildKit cache are retained in this version.

These checks are observations at a point in time. A single host cannot survive
machine failure, and the short retirement grace does not guarantee completion of
every long-lived connection. Intentional stop controls are not exposed yet.
