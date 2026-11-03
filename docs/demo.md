# Local deployment demo

This runs the deployment engine and Traefik on the Linux Docker host, with
PostgreSQL in Compose and the Next.js UI on your computer. The engine and Traefik
use host networking because app ports bind to the Docker host's loopback address.
Use a dedicated Linux Docker Engine 28+; a normal bridge network is insufficient.
The setup also needs Docker Compose and the Buildx CLI plugin to build the engine
image. Stop any native Shipyard API before starting its containerized counterpart.

```mermaid
flowchart LR
  Browser --> Next[Next.js UI]
  Next --> Go[Go API and worker]
  Go --> Postgres[PostgreSQL]
  Git[Approved Git repository] --> Go
  Go --> Docker[Docker API and BuildKit]
  Docker --> App[Managed app container]
  Go --> Files[Traefik route files]
  Files --> Traefik
  Browser --> Traefik
  Traefik --> App
```

The demo builds the public [Traefik whoami](https://github.com/traefik/whoami)
repository. Its response includes the container hostname, so instance changes are
visible. A healthy replacement rebuilds the same source; the failed replacement
uses a deliberately incorrect app port. Neither case claims to change app code.

## Start the control plane

From the repository root, create the ignored password file as described in the
[README](../README.md#run-locally). Stop any native Shipyard API using port 8080
before starting this setup. Keep unrelated services running.

On macOS, choose the dedicated Colima Docker context first. The verified profile
uses `export DOCKER_CONTEXT=colima-shipyard`; use your own profile's context name
if different. These commands target that Linux VM, not native macOS.

```sh
export SHIPYARD_ALLOWED_REPOSITORIES='["https://github.com/traefik/whoami.git"]'
docker compose --env-file infrastructure/.env -f infrastructure/compose.yaml \
  --profile engine up -d --build --wait
```

On Linux, the API and Traefik are available at `127.0.0.1:8080` and
`127.0.0.1:8180`. These local HTTP listeners have no remote admin authentication;
keep them on loopback. The first image build downloads dependencies and can take
several minutes. Check startup with `curl -fsS http://127.0.0.1:8080/api/health`.

### macOS with Colima

Forward only the API and Traefik listeners through SSH. For that profile, keep
this command running in another terminal:

```sh
ssh -F "$HOME/.colima/_lima/colima-shipyard/ssh.config" \
  -o ControlMaster=no -o ControlPath=none -o ControlPersist=no \
  -o ExitOnForwardFailure=yes -N \
  -L 127.0.0.1:8080:127.0.0.1:8080 \
  -L 127.0.0.1:8180:127.0.0.1:8180 lima-colima-shipyard
```

For another profile, use its SSH configuration and host alias. Do not assume
Docker port forwarding reaches the VM's host-network listeners. A port conflict
should fail the tunnel; resolve the conflict before proceeding.

### Start the UI

From the repository root, with Node and pnpm installed:

```sh
pnpm install
SHIPYARD_API_URL=http://127.0.0.1:8080 \
  SHIPYARD_APP_URL_TEMPLATE='http://{project}.shipyard.localhost:8180/' \
  pnpm --filter @shipyard/web dev --port 3001
```

Open `http://127.0.0.1:3001`. If the application hostname does not resolve to
loopback, add the exact hostname to your hosts file; see [local routing](routing.md).

## Run the cases

1. Create a project with repository `https://github.com/traefik/whoami.git`,
   branch `master`, app port `80`, and readiness path `/health`.
2. Choose **Deploy**. Follow the saved events through checkout, BuildKit, startup,
   readiness, and activation. Open the application URL and note its hostname.
   Open the deployment logs to see the application's actual startup output.
3. Choose **Deploy** again. Refresh the same application URL while it builds.
   After activation, the hostname changes. The earlier release appears in history
   as `SUPERSEDED`; its old instance retires after the grace period.
4. Copy the project UUID from its page URL, then deliberately set the wrong port:

```sh
export SHIPYARD_DEMO_PROJECT='paste-the-project-uuid'
curl -fsS -X PATCH -H 'Content-Type: application/json' \
  --data '{"app_port":81}' \
  "http://127.0.0.1:8080/api/projects/$SHIPYARD_DEMO_PROJECT"
```

Choose **Deploy** and wait for readiness to fail. The healthy application keeps
the same URL and hostname; the failed attempt records its reason. Restore the
project before continuing:

```sh
curl -fsS -X PATCH -H 'Content-Type: application/json' \
  --data '{"app_port":80}' \
  "http://127.0.0.1:8080/api/projects/$SHIPYARD_DEMO_PROJECT"
curl -fsS "http://127.0.0.1:8080/api/projects/$SHIPYARD_DEMO_PROJECT/status"
```

For crash recovery, copy the full 64-character `active.container_id` from that
status response. Inspect that exact container before killing it:

```sh
export SHIPYARD_DEMO_CONTAINER='paste-the-full-active-container-id'
docker inspect --format '{{.Id}} {{json .Config.Labels}}' "$SHIPYARD_DEMO_CONTAINER"
```

Verify the full ID and the `io.shipyard.project_id`, `io.shipyard.deployment_id`,
and `io.shipyard.instance_id` labels match the active binding, and
`io.shipyard.managed` is `true`. Then run:

```sh
docker kill --signal KILL "$SHIPYARD_DEMO_CONTAINER"
```

The stable URL may briefly fail. The reconciler starts a fresh instance of the
desired release, checks readiness, and updates the route. Its hostname changes
again, with recovery events visible on the deployment. Recovery is serial and
can wait for an in-progress deployment; this is not whole-host fault tolerance.

## Verified locally

Verified on November 2, 2026 with Linux arm64 Docker 29.5.2 in Colima and whoami
commit `1ce75d01b6978863647da42557a707a479da3a51`. The upstream `master` branch can
change. All deployments below were triggered from the web UI.

| Case                    | Observed result                                                                       |
| ----------------------- | ------------------------------------------------------------------------------------- |
| Initial deployment      | Real Git checkout, BuildKit build, readiness, route, and Docker logs                  |
| Healthy redeploy        | New container; all 37 sampled app requests returned HTTP 200                          |
| Incorrect port 81       | Readiness failed; all 192 sampled requests still reached the healthy app              |
| Killed active container | Fresh instance routed to the same desired release; brief outage during recovery       |
| Engine restart          | Same route, container, and desired release; all 60 sampled requests returned HTTP 200 |

These samples describe this run, not a zero-downtime guarantee.

![Deployment and recovery events with real container output](images/deployment-recovered.jpg)

![A replacement rejected after failing readiness](images/failed-replacement.jpg)

## Record and stop

For a 60–90-second walkthrough, warm the initial build first. Show the successful
deployment, start a healthy replacement, show the failed port-81 attempt beside
the still-running app, then kill the verified active container and show recovery.
Trim waiting time transparently if needed; keep the real event and failure states.

Stop the UI and SSH tunnel with Ctrl-C. From the repository root, stop the control
plane, including the profiled services:

```sh
docker compose --env-file infrastructure/.env -f infrastructure/compose.yaml \
  --profile engine stop
```

Stop the engine before manually stopping managed apps, otherwise desired-state
recovery will restart them. SDK-created app containers, retained images, and
persistent volumes are separate from Compose services. There is no intentional
app-stop control yet. Inspect exact owned resources before manual cleanup; avoid
global prune.
