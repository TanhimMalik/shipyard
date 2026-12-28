# Local UI

The overview shows project counts, recent deployments, and recorded runtime
observations. A running count requires a recent Docker observation; it is not a
continuous HTTP health check. Recovery and deployment attempts both count as
operations in progress.

The project list and each project's page sum up its state in one line, such as
**Running**, **Recovering**, or **Not running**. The line reports the last
container check, not HTTP health. It reads **Status unknown** when that check is
more than ten minutes old. The list also says when a project's latest deployment
failed, and why.

Create a project from an approved HTTPS Dockerfile repository, then choose
**Deploy** on its page. The request queues one immutable settings snapshot and
opens the deployment detail. The worker must be enabled to process it. The
deployment page leads with the result: the step it failed at and why, or how long
it has been live. If the live release's container is down, the page says so.

## Events and logs

Deployment events persist in PostgreSQL with their state changes. The deployment
page uses them to time each step and to list recoveries, and reconnects its live
stream using the last event cursor. Deployments older than event recording show
their steps without times.

Container output comes directly from Docker stdout/stderr, with Docker timestamps
shown in local time.
Each stream pins a persisted instance and full container ID. Streams last up to
30 seconds and have output limits; the viewer keeps bounded recent output and
supports pause, filtering, and reconnect. Removing a container also removes its
Docker logs. Durable deployment events remain available afterward. Logs are
unavailable when the deployment engine is disabled.

When a build or container fails, the worker saves the end of its output in
PostgreSQL before cleanup: up to 64 KiB, and at most the last 200 lines for a
container. The failed deployment's page shows it in place of live logs. Saved
output includes anything the build or application printed, so avoid printing
secrets. Failures without output, such as an entrypoint Docker cannot start,
show only the recorded reason.

## Application links

Set this server-only variable for the Next.js process to show application links:

```sh
SHIPYARD_APP_URL_TEMPLATE='http://{project}.shipyard.localhost:8180/'
```

Match the port to the actual Traefik listener. `{project}` becomes the project's
UUID. Local hostnames resolve on the browser's machine, so this form is intended
for local use. A configured link identifies the route; it does not promise that
the application is healthy at the moment it is opened.

Management routes require local request and API origins. The gateway checks
mutation origins and does not forward browser credentials to Go. These routes
remain disabled on Vercel until protected remote admin access is implemented.
