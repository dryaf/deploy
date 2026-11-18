# Getting started

This guide sets up one Raspberry Pi with backup, monitoring and notification
workers for two application servers. The Pi is named `pi`; `app1` and `app2` are
ordinary inventory aliases. Replace the hostnames/users with yours.
For application releases, use the [application guide](applications.md).

## 1. Use the matching kit

Use the current [Pi/server kit](development/pi-server-handoff.md). Keep `deploy`,
`deploy-linux-*` and `workers/` together. The launcher selects your architecture;
Go/Rust builds are not needed on the Pi. Verify the archive and preload the exact
ARM64 backup image as the Pi worker user, following that handoff.

Put the kit directory on your operator computer's `PATH`, or use `./deploy`
where commands below say `deploy`.

For development from source instead, `make install` installs the operator in
`~/bin` using the Go version required by the repository. `make worker-bundle`
produces a partial development bundle, not the matching offline Pi kit. Follow
[artifact bundles](workers/README.md#local-artifact-bundles) when building your own.

## 2. Prepare hosts and application opt-ins

On the Pi, use a non-root SSH account, usually `deploy`, with Python 3,
rootless Podman/Quadlet, a working systemd user manager and lingering enabled.
Prepare trusted SSH access and source tools as described in
[host preparation](administration/backup-worker.md#prepare-artifacts-and-hosts).
Home backup storage uses a qualified local ext4 filesystem; an external disk is
optional. See [paths and storage](workers/paths.md) for overrides.

Each application must opt its SQLite database into backup in its **existing**
`deploy.yaml`. Merge the database settings into the correct environment:

```yaml
environments:
  prod:
    server: app1
    database:
      driver: sqlite
      source: data/app.db
      backup:
        enabled: true
```

Deploy that application change to publish its managed backup metadata. Repeat for
selected applications on `app2`. This snippet is an addition to your application
configuration; the [full application example](../examples/backup-worker/deploy.yaml)
shows its surrounding structure. Selecting a source host does not opt all its
files or databases into backup.

## 3. Write `server.yaml`

This is the complete minimal inventory for the guided Pi/server workflow:

```yaml
version: 3
servers:
  pi:
    host: raspberrypi.local
    user: deploy
    notification_worker:
      providers: [signal]
    backup_worker:
      sources: [app1, app2]
    monitor_worker: {}
  app1:
    host: app1.example.net
    user: deploy
  app2:
    host: app2.example.net
    user: deploy
```

Defaults provide hourly backups, UTC, derived freshness, home/XDG directories and
no automatic pruning. Monitoring includes the Pi and its backup sources, with
CPU/memory/disk thresholds and bounded history. Application HTTP/service/container
checks are optional additions, not inferred from selecting a host.

For Telegram, change `[signal]` to `[telegram]` before setup. Missing private
provider inputs are requested by the wizard. The matching native Signal artifact
is included in the Pi/server kit; an existing primary Signal account is required.

Copy [monitoring.yaml](../examples/workers/monitoring.yaml), or use the
[annotated Pi/server reference](../examples/workers/pi-server-reference.yaml) for
explicit timing, history and optional probes. The [example index](../examples/workers/README.md)
explains which files are minimal, advanced or previews.

Validate and preview without SSH, prompts or worker changes:

```sh
deploy --servers server.yaml validate --server
deploy --servers server.yaml workers setup pi --dry-run
```

## 4. Follow guided setup

On your operator computer:

```sh
deploy --servers server.yaml workers setup pi
```

The [guide](workers/setup.md) walks through private inputs, a retention choice,
prerequisite checks, staged services, an alert test, recorded qualification, a
manual backup, backup schedule activation, monitoring observations and monitoring
activation. Type `list`, `status`, `resume` or `done` to navigate. Sensitive actions
require typing `send`, `backup`, `observe` or `activate` explicitly.

Credential prompts default to hidden entry and also support private file inputs.
YAML stores references, never secret values. Signal displays its linking QR in the
private terminal flow and defaults the recipient to `self` (Note to Self).
See [Signal setup](workers/signal.md) for phone/ACI recipients and reviewed relinking.

Installation stages verification. Production delivery and schedules require
actual observations and explicit admission; a started request is not a successful
backup or confirmed delivery. Check status before retrying an uncertain operation.

## 5. Keep the live observations

The guide asks for checks you actually performed and a local evidence file; it
records that file's checksum. Observe the intended message destination, inspect a
completed manual backup and restore an actual application into isolation. Follow
[the live checklist](development/first-release-live.md), including Pi reboot,
storage/SSH/provider failure and recovery. Fixtures cannot supply those results.

The individual commands remain available when returning to a step:

```sh
deploy workers status pi
deploy notification-worker test pi
deploy backup-worker run pi
deploy monitor-worker status pi
deploy monitor-worker history pi --since 24h
```

## 6. Open the web overview during testing

On the Pi, as the worker user, with a copy of the same inventory:

```sh
./deploy --servers /path/to/server.yaml workers web pi
```

On your computer, keep an SSH tunnel open:

```sh
ssh -N -L 127.0.0.1:8787:127.0.0.1:8787 deploy@raspberrypi.local
```

Open **http://127.0.0.1:8787**. The [read-only view](workers/web-overview.md) shows
existing worker/server evidence, backup freshness and delivery receipts. It can
be started before activation; missing or stale observations stay unknown. Stop
it with Ctrl-C; the workers continue independently.

## Everyday operation and help

| Task | Command |
| --- | --- |
| Inspect all declared workers | `deploy workers status pi` |
| Inspect prerequisites | `deploy workers check pi` |
| Preview supported changes | `deploy monitor-worker plan pi` |
| Continue an interrupted combined setup | `deploy workers setup pi`, then `resume` |
| Find backup operations | `deploy help backup-worker` |
| Find monitoring operations | `deploy help monitor-worker` |
| Find notification/Signal operations | `deploy help notification-worker` |
| Find local recovery/specialist forms | `deploy help advanced` |

Use `--servers PATH` to select your inventory. Resume with the same declaration;
unsupported combined changes cannot be forced through ordinary apply. Removing a
YAML block does not uninstall a worker. Follow the
[worker lifecycle reference](workers/README.md#disabling-and-removing-workers)
before changing activity, ownership or removal.
