# Server monitoring

Start from the [complete Pi example](../../examples/workers/monitoring.yaml)
and declare monitoring on the Pi. With a backup worker, its source servers become
the default targets (an explicit `targets: []` selects no remote hosts); the Pi also monitors its own CPU, memory and root filesystem.

```yaml
version: 3
servers:
  app:
    host: app.example.net
    user: deploy
  pi:
    host: pi.example.net
    user: deploy
    backup_worker:
      sources: [app]
    monitor_worker: {}
    notification_worker:
      providers: [signal]
```

Keep the packaged `deploy` launcher, architecture binaries and `workers/`
directory together. Run `deploy workers setup pi` from that kit, using
`--servers /path/to/server.yaml` before `workers` if the inventory is elsewhere.
The guide configures private provider inputs, checks prerequisites, reserves real
backup/monitor identities, installs restricted source access and stages services.
Provider qualification, monitoring observations and production activation remain
separate steps. The operator performs the actual live observations.

The normal standalone commands are:

```sh
deploy monitor-worker plan pi --dry-run
deploy monitor-worker apply pi
deploy monitor-worker run pi
deploy monitor-worker status pi
deploy monitor-worker history pi --since 24h --limit 100
deploy monitor-worker qualify pi
deploy monitor-worker activate pi
```

First apply may stop at `qualification_required` while the gateway waits for
actual provider checks. Qualify/apply the notification worker, then apply
monitoring again. `run` collects one real sample. Consecutive samples must be
separated by the configured interval; CPU needs a counter baseline first. The
setup guide waits between its initial observations. Qualification requires
current evidence for every configured subject; it does not fabricate a healthy
server or replace the live release checklist.

`activate` enables the owned systemd user service. `disable` stops it and retains
state. `uninstall` stops it, revokes its restricted keys on source servers and
removes the unchanged owned unit; samples, incident/outbox state and audit
receipts remain. Keep source aliases and their original SSH host/user/port/home
in the inventory until their revocations have finished. For host replacement,
remove the old monitoring target and apply while its original inventory entry is
still reachable, then add the replacement under a new alias. Do not retarget an
enrolled alias to another host. Repeat an interrupted command with the same
declaration.

If uninstall stops after deleting its service file, repeat `uninstall`. The
retained removal phase resumes the manager reload and completion without
requiring the deleted service file or repeating completed source revocations.

The Pi records each completed source revocation before dropping the host from its
pending access list. After that apply succeeds, its inventory alias may be removed;
later apply/uninstall operations do not contact that retired host. An interrupted
completion resumes the same receipt. Explicit reinstall creates a new key grant,
so an older revocation cannot revoke the reinstalled access.

## Defaults

Samples run every 60 seconds with a 5-second probe timeout and concurrency 4.
Availability alerts require three failures; recovery requires two good samples.
CPU/memory/root-filesystem thresholds default to 90%, with recovery below
80%/85%/85%, respectively. Reminders default to six hours. Evidence expires after
three minutes. Missing evidence and a sampling gap cannot manufacture recovery.

The monitor records uptime, CPU counters/usage, available memory, load and disk
statistics. History retains at most seven days, 100,000 samples and a 64 MiB
database, subject to a 128 MiB free-space reserve. Count/size limits can shorten
the time window. Sample storage is separate from durable incident and notification
state. Storage pressure may evict old samples; it cannot discard alert intents.
Lowering the history byte limit evicts oldest samples and shrinks the database
before committing the new policy. Interrupted shrinking can discard samples, but
retains the previous policy and all incident/outbox authority; repeat apply.

The Pi reserves one independent `monitor-worker` producer. The gateway owns Signal
or Telegram credentials and provider delivery outcomes. Monitoring retains event
identities through lost replies, consumes receipts durably and forwards a current
summary after an older backlog. An accepted gateway submission is distinct from
provider delivery. Historical failures include their observation time.

At the frame or control-record byte limit, immutable queued events remain intact.
Collection and history continue, while new incident decisions wait for queue
space. Status explicitly reports `notification_backpressure` with unknown health;
it cannot clear an incident or manufacture a recovery. Qualification still needs
fresh, debounced observations for every subject, including CPU warmup. This also
allows an explicitly paused full queue to be qualified and activated again.
After the gateway returns, the queue drains with its original event identities,
then ordinary incident processing resumes. An independent success heartbeat
stays stopped during backpressure. Transient changes during that pause remain in
sample history rather than gaining new alert intents.

Status freshness is independent of notification expiry. Recovery and catch-up
messages live at most five minutes, including when `stale_after` is longer. An
expired recovery still triggers a current catch-up report after delivery resumes.

## Application and storage probes

Add only the checks you need:

```yaml
monitor_worker:
  targets: [app]
  probes:
    website:
      kind: http
      url: https://app.example.net/health
      thresholds:
        latency_ms: {above: 1500, recover_below: 800}
    app-service:
      kind: service
      server: app
      unit: app.service
    app-container:
      kind: container
      server: app
      container: app
    database:
      kind: sqlite
      server: app
      path: ~/app/data/app.sqlite
      thresholds:
        wal_bytes: {above: 536870912, recover_below: 268435456}
```

HTTP runs from the Pi and defaults to GET with expected status 200–299. HEAD and
an explicit status range are supported. Redirects are observed without following
them. Response bodies and URLs do not enter sample history or alert text.
For authentication, use a mode-0600 `headers_input` file containing a JSON object
such as `{"Authorization":"Bearer ..."}`; `headers_file` names an existing private
file on the Pi. Inputs are checked and pinned during apply. Rotate the input and
apply monitoring again before requalification/activation.

Remote probes support disk usage/free space/inodes, file size/age, SQLite DB/WAL
size, systemd **user** services and named rootless Podman containers. They use
separately generated Ed25519 keys with a forced helper command and an exact
private policy. The runtime has strict host-key checking and no administrator or
backup key. A monitoring key cannot select arbitrary commands or paths.
SQLite observation uses file metadata; it never opens the application database
for writes or runs a checkpoint. WAL size alone is not a checkpoint diagnosis.

Apply a monitoring policy edit to stop the owned service and stage the revision.
Requalify and activate after collecting current evidence. Incident identities and
pending submissions survive updates. A changed endpoint or criterion retires its
old subject explicitly and starts a new incarnation; it does not report the old
server or endpoint as recovered. Unrelated monitoring edits do not change the
backup or gateway policy scope. Once monitoring shares a gateway, keep its
providers, destinations, routes, reporting interval/staleness, backup freshness
and consumer enablement fixed. Apply/resume rejects changes to that shared
contract before changing the gateway or stopping backup. Multi-producer gateway
migration requires separate coordinated work. Same-account Signal relinking and
fresh qualification remain supported with the original declaration. Use
`monitor-worker disable` to pause monitoring while retaining its declaration and
identity. Probe, threshold and history edits remain supported.

`history --probe probe/website --since 48h --limit 1000` filters stored samples.
`--json` provides structured status and observations. Sample configuration
revisions distinguish measurements taken under different policies.

Status and history remain readable during collection and backlog delivery. Status
shows the last atomically committed control snapshot, with its original timestamp
and freshness; an unfinished sample is not presented as new evidence. History is
read through a separate SQLite read transaction. Inspection does not acquire or
release the writer's lease, qualify a policy or change the control snapshot.

If status reports unavailable history, check storage space and permissions first.
For a damaged sample database, disable monitoring and stop manual monitoring
operations, then archive only `history.db` and its `-wal`, `-shm` and `-journal`
sidecars from the retained monitor state directory. The next manual `run` can
create fresh sample storage. Preserve every other state file: reservation,
initialization, control, incident and outbox authority must never be deleted to
repair history. Collect current samples and requalify before activating again.
Archived samples remain separate from incident and delivery history.

## Independent worker heartbeat

The Pi cannot send an alert while it is powered off. Set `heartbeat_url_file` to
a private file containing an independent HTTPS heartbeat endpoint if you need
off-machine detection. Only completed active cycles with working local history
and gateway submission ping it. Treat that endpoint as a worker-health signal;
provider delivery is reported separately by the gateway.

Actual Pi reboot, mount/cgroup behavior, network failure/recovery and provider
delivery belong to [the live checklist](../development/first-release-live.md).
General post-recovery policy migration, arbitrary worker compositions, Signal
commands/groups/attachments, anomaly detection and OpenTelemetry ingestion remain
outside this operating scope.
