# Getting started

This guide sets up one Raspberry Pi with backup, monitoring and notification
workers for two application servers. The Pi is named `pi`; `app1` and `app2` are
ordinary inventory aliases. Replace the hostnames with yours.
For application releases, use the [application guide](applications.md).

## 1. Use the matching kit

Use the current [Pi/server kit](development/pi-server-handoff.md). Keep `deploy`,
`deploy-linux-*` and `workers/` together. The launcher selects your architecture;
Go/Rust builds are not needed on the Pi. Verify the archive and preload the exact
ARM64 backup image as the Pi worker user, following that handoff.

Put the kit directory on your operator computer's `PATH`, or use `./deploy`
where commands below say `deploy`.

Check `deploy --help` for **Everyday commands**. Older builds use the detailed
`deploy workers setup` guide instead of `deploy setup`. Check `deploy help workers`. If an older kit lists `SERVER` as required,
include `user: deploy` on each host and give the worker name in each command,
for example `deploy workers setup pi`. The current source shows `[SERVER]`.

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

Run `deploy init` in your terminal. For this two-server example, choose **2**
for workers. Accept the Pi hostname or change it. Enter both application hosts
separated by commas and use `user@host` for a different SSH login. Choose
backups if the hosts have databases opted in, accept hourly or select daily,
and choose Signal or Telegram if you want alerts. Leaving alerts off skips the
provider setup. Review and confirm the files. Skip the manual inventory below
if you generated one.

Choose **1** for a [standalone Go application](applications.md#compact-go-application)
or **3** to include workers. The wizard asks about backup permission when you
specify a SQLite file. Press Enter to leave permission off. You can also enter
specific roles such as `backup,monitor` at the first prompt.

In the compact format, set `database.backup: true` to opt in. In an existing
full `deploy.yaml`, merge the database settings into the correct environment.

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

## 3. Review or write `server.yaml`

Change the hostnames below. Version 3 uses SSH user `deploy` and port 22
by default. Override either per host, for example
`app1: {host: app1.example.net, user: alice, ssh_port: 2222}`.
Keep the inventory writable only by your account. From a source checkout,
use `install -m 600 examples/workers/monitoring.yaml server.yaml` for a new file.

```yaml
version: 3
servers:
  pi:
    host: raspberrypi.local
    notification_worker: {providers: [signal]}
    backup_worker: {sources: [app1, app2]}
    monitor_worker: {}
  app1: {host: app1.example.net}
  app2: {host: app2.example.net}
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
deploy validate --server
deploy setup --dry-run
```

## 4. Follow guided setup

On your operator computer:

```sh
deploy setup
```

Deploy selects the only host with workers. With several worker hosts, add the
name, for example `deploy setup pi`. Use `--servers PATH` for another file.
To set a backup limit, run `deploy workers configure` before setup. Otherwise
all backups are kept unless you already set a retention policy.

Setup checks host access and tools before asking for credentials, then reads installed progress. It
offers the next action for services, alerts, backups or monitoring. Type the
displayed word to proceed. Press Enter at an action prompt to stop. Return
with `deploy setup` using the same inventory. The [detailed guide](workers/setup.md)
remains available through `deploy workers setup` for manual navigation.

Type credentials directly at the hidden prompts, or type `file` to use an existing file.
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
deploy status
deploy notification-worker test pi
deploy backup
deploy monitor-worker status pi
deploy monitor-worker history pi --since 24h
```

### Check a backup and retrieve a copy

`deploy status` shows the most recent attempt separately from the last successful
run. A requested or unfinished run has no confirmed result yet. Use
`deploy status --verbose` for timestamps and the next scheduled run when the
timer reports one. Historical success times remain available across subsequent
attempts with the updated worker. Success cannot establish that an application
can restore the snapshot.

In a terminal, run `deploy restore`. Choose a number or use `n` for older entries.
Choose a new directory or accept `./restored`. Type `q` to cancel. Deploy verifies
the copy and leaves the running database alone. Use `--worker NAME` if several
workers hold backups. Without an interactive terminal, the command lists
snapshots. Scripts can use `deploy restore --json` and
`deploy restore BACKUP_ID --output NEW_DIRECTORY`.

## 6. Open the web overview during testing

On the Pi, as the worker user, with a copy of the same inventory:

```sh
./deploy --servers /path/to/server.yaml workers web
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
| Check applications and workers | `deploy status`, `deploy status --verbose` or `deploy status --json` |
| Review worker configuration changes | `deploy update` |
| Choose and download a snapshot | `deploy restore` |
| List available snapshots | `deploy restore --list` or `deploy restore --json` |
| Download a verified snapshot to a new directory | `deploy restore BACKUP_ID --output ./recovered` |
| Inspect prerequisites | `deploy workers check` |
| Preview supported changes | `deploy monitor-worker plan pi` |
| Continue an interrupted combined setup | `deploy setup` |
| Find backup operations | `deploy help backup-worker` |
| Find monitoring operations | `deploy help monitor-worker` |
| Find notification/Signal operations | `deploy help notification-worker` |
| Find local recovery/specialist forms | `deploy help advanced` |

Use `--servers PATH` to select your inventory. Resume with the same declaration;
unsupported combined changes cannot be forced through ordinary apply. Removing a
YAML block does not uninstall a worker. Follow the
[worker lifecycle reference](workers/README.md#disabling-and-removing-workers)
before changing activity, ownership or removal.
