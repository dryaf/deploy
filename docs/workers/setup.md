# Guided worker setup

Use this guide for a fresh backup, monitoring and notification workers. Run Deploy as your
normal account on the operator computer. The worker uses a non-root SSH account,
usually named `deploy`, on the Pi. The Pi still needs its one-time rootless
Podman/Quadlet, systemd user-manager and SSH preparation.
The guide supports an individual worker or the Pi backup/monitoring workers
sharing their local notification gateway. Two independent workers use their individual setup commands; the guide
refuses that combination before configuration or remote changes.

## Start with a small inventory

Save this as `server.yaml`, replacing the hostnames and users:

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

Use `providers: [telegram]` for Telegram alerts. With Signal, the private recipient prompt
defaults to `self` (Note to Self); international phone numbers or approved ACIs
are also accepted. The matching native artifact and an existing primary Signal
account are required. See [Signal setup](signal.md). Monitoring defaults to the
backup source aliases plus the Pi itself; see [server monitoring](monitoring.md).

Each selected application must opt its SQLite database into backups through
`database.backup.enabled: true` in its application declaration. Deploy the changed
application declaration to publish the managed backup metadata. Selecting `prod`
does not automatically back up its filesystem or every database on that host.

Use the supplied matching kit with the CLI beside `workers/catalog.json`.
Its `./deploy` launcher selects the right executable on an amd64 operator computer
or the ARM64 Pi. You can put the kit directory on your `PATH` to use `deploy`
as shown below; keep the kit together.
Verify and preload the Pi's exact backup image as described in the
[kit handoff](../development/pi-server-handoff.md). The operator executable
can be updated separately from the catalog's pinned worker helpers and images.

## Follow one command

```sh
deploy workers setup pi
```

The guide shows one step at a time. Press Enter to configure missing details,
check prerequisites or stage services. Credential questions default to private
hidden entry: press Enter at the file-choice prompt, then enter the value when
echo is disabled. Existing file references remain supported. Values stay out of
YAML and ordinary output.

The guide also asks about retention. Enter keeps all backups; a positive number
explicitly enables retention of recent backups per instance. For example, `48`
selects 48 recent backups, subject to the existing safety pins. Existing retention
settings remain unchanged. No cleanup policy is enabled silently.

After services are staged, the guide offers the real alert test, notification
qualification, a manual backup, result inspection, backup/restore qualification
and schedule activation, then monitoring observations/qualification/activation. These steps keep the existing lifecycle checks:

- Type `send` to request the test alert.
- Type `observe` to collect real monitoring samples at the configured interval.
- Type `backup` to request one manual backup, then inspect its actual completion.
- Type `activate` to enable the schedule after qualification and a recent
  successful backup.

Enter at one of these action prompts finishes for now. Qualification asks for
checks you actually performed and a local evidence file. Each check has a plain
language explanation. Pending observations stop the guide; they never become a
pass automatically. Unknown delivery outcomes stop the guide for review.

An evidence file can be an ordinary text file with your dated observations,
commands and results, or a captured log. One file may cover several checks. Keep
it with your live-test records and omit credentials/linking material. The wizard
records its checksum, not the file's contents.

Type `list` to jump to a displayed step, `status` to inspect current progress,
`resume` to invoke the existing retained-operation resume, or `done` to leave.
When monitoring is declared, `resume` uses the monitoring coordinator, which
also prepares its declared backup/notification dependencies in the required order.
Returning to the guide does not repeat a send or backup by itself. Keep the same
inventory when resuming an interrupted operation and follow its reported action.

## Useful commands

```sh
deploy workers check pi       # Read-only worker/source prerequisite report
deploy workers configure pi   # Private input prompts and retention choice
deploy workers status pi      # Current state of all declared workers
deploy workers setup pi --dry-run
```

`check --json` and `status --json` each produce one versioned result. A failed
prerequisite check exits nonzero. Checks inspect trusted SSH access, rootless
platform, systemd/lingering, worker/source tools, Quadlet, source SQLite
`-nofollow`, local private input files and matching artifacts. They do not install
packages, enable lingering, stage helpers, touch application databases or qualify
delivery. Setup still verifies storage, source opt-ins and container isolation;
Signal also needs its actual native loader/provider checks.

`--dry-run` is fully offline and does not prompt, use SSH or edit files. The setup
guide is interactive; automation keeps the individual worker commands. Initial
defaults remain hourly capture, UTC, derived freshness, home/XDG paths and no
automatic pruning. Delivery and backup schedules require their explicit checks.

Continue with [the worker reference](README.md) for individual commands and
supported updates. Complete [the live checklist](../development/first-release-live.md)
before claiming production qualification.

During those tests, open the [read-only web overview](web-overview.md) on the Pi
with `deploy workers web SERVER`. It watches existing evidence and offers no
setup, qualification, backup, send or recovery actions.
