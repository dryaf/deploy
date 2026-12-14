# Read-only worker overview

Use the overview alongside your live tests to watch backup, monitoring and
notification workers on the Pi, together with the monitored application servers.
It is included in the matching `dist/pi-server-candidate/` kit. It needs no extra
web package, frontend build, database or provider credentials.

## Open the overview

On the Pi, as the same non-root user that runs the workers:

```sh
./deploy --servers /path/to/server.yaml workers web pi
```

Replace `pi` with the Pi's inventory alias. The command reads that inventory and
the current user's existing worker installations, including their configured XDG
paths. It refuses an inventory account different from the local account. The
header shows the actual local hostname as well as the selected alias.

Keep the command running. On your computer, open an SSH tunnel:

```sh
ssh -N -L 127.0.0.1:8787:127.0.0.1:8787 deploy@raspberrypi.local
```

Open **http://127.0.0.1:8787** in your browser. A browser running on the Pi can use
that address directly. Existing SSH authentication protects remote access; the
overview listens only on loopback and requires the displayed numeric address and
same port in the browser. If the port is occupied, use another port on both ends,
for example `workers web pi --listen 127.0.0.1:8788`, with an SSH tunnel using 8788
throughout. Public/LAN listen addresses are refused.

Stop the overview with Ctrl-C. Workers continue running independently. This
command does not install or enable a web service automatically.

## What the page shows

- Each worker's setup and activation state, observed service state, evidence
  time, pending delivery count when available, and its terminal status command.
- Pi/application-server uptime, CPU, memory and root-filesystem usage from stored
  monitoring observations, with a bounded CPU history graph.
- Probe and threshold subjects needing attention, including unknown/stale
  evidence. Monitoring must already be configured to observe a server or probe.
- Each database's last successful capture and whether it is overdue. The
  backup card distinguishes failed attempts from unfinished runs. Selecting a
  source does not enroll every database on that host.
- Notification gateway health and provider receipts, including ambiguous outcomes.
  Receipt inspection never lists or acknowledges a producer's consumer cursor.

Collection runs locally about every 15 seconds; `--refresh 5s` through `1m`
changes that interval. Browser refreshes read the cache and do not trigger worker
collection. Slow/unavailable components do not hide the other worker sections.
The page marks stale, missing, future-dated or disconnected evidence as unknown;
missing resource values are shown as dashes. Historical graphs stay historical.
Inspect the observation times rather than treating a connected page as proof that
every worker is healthy.

History is limited to the latest 1,000 stored samples within six hours and the
current monitoring revision. The page shows at most 256 active backup instances,
eight notification producers and 20 receipt rows. Receipt/queue inspection reads
bounded windows; if newer records exist or inspection is incomplete, the page
says so and does not claim a clear queue. Use the existing CLI for full inspection.

## Keep the live checks separate

The web surface accepts reads only. It cannot start a backup, send/retry an alert,
acknowledge a receipt, enroll a server, link Signal, change policy, qualify or
activate workers, restore data, or run recovery. It makes no SSH connections to
application servers and no provider requests. Worker collection and delivery
continue through their existing services.

The browser receives a deliberately limited projection. Private credential paths,
tokens, phone/ACI selectors, linking QR material, message bodies, arbitrary error
text and raw runtime configuration are excluded. No external scripts, fonts or
styles are loaded. The HTTP API serves the same view; it has no arbitrary path,
query, proxy or operation parameters.

A successful capture timestamp does not establish that the snapshot remains
available or that an application can restore it. A provider acceptance receipt
does not establish that you saw the message. Record those observations through
[guided setup](setup.md) and the [live checklist](../development/first-release-live.md).
