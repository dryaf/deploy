# Guided worker setup

Use this guide to set up backups, monitoring and notifications. Run Deploy as your
normal account on the operator computer. The worker uses a non-root SSH account,
usually named `deploy`, on the Pi. The Pi still needs its one-time rootless
Podman/Quadlet, systemd user-manager and SSH preparation.
For a new inventory, run `deploy init` and choose **2**. The guide supports
monitoring and backups separately or together. If you choose alerts, both
services must share the same local notification worker. Use individual worker
commands for independent notification configurations.

## Start with a small inventory

Save this as `server.yaml` and replace the hostnames. SSH uses `deploy` by
default. Set `user` on any host with a different login.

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

## Continue automatically

Run `deploy setup` to inspect installed progress. The CLI asks for missing
settings after checking host access and tools. It offers the next required action. Press Enter at
an action prompt to pause. Run the same command later. Progress comes from
worker records, so you can switch operator computers if the inventory, private
input files and artifacts are available there.

Use `install` or `resume` to stage services. For alerts, choose `send` to test
delivery or `verify` to record checks you already performed. If delivery is
uncertain, inspect it before requesting another test. A manual `backup` request
may take time. Check completion with `deploy status` before requesting another.
Monitoring uses `observe` to collect fresh samples. Verification and activation
remain separate. Each activation requires typing `activate`.

To review settings after editing YAML, use `deploy update --dry-run` offline.
Run `deploy update` for the installed plan, then type `update` to apply the
supported worker changes. This uses the existing worker lifecycle and does
not upgrade the CLI itself.

## Detailed setup guide

```sh
deploy workers setup
```

With one worker host, Deploy selects it automatically. If there are several,
supply a name, for example `deploy workers setup pi`. This also works for
`check`, `configure`, `status` and `web`. Add `--dry-run` to setup to preview
the selected account, host, settings and missing inputs offline.

Setup skips configuration when all required inputs are present. Type private
values directly at the hidden prompts. For Signal, press Enter at the recipient
prompt to send to yourself. To use an existing file, type `file` and then
`local:PATH` for a file on your computer or an absolute or `~/` path on the
worker. YAML stores only file references.

Setup keeps all backups by default and respects existing retention settings.
For an optional limit, run `deploy workers configure` before setup and enter
a positive number such as `48` to keep that many recent backups per instance.
Safety pins can retain additional backups.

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
commands and results, or a captured log. One file may cover several checks.
After choosing a file, press Enter at the next evidence prompt to reuse it
within the same session. Enter at the result prompt leaves the check pending.
Keep evidence with your live-test records and omit credentials and linking material. The wizard
records its checksum, not the file's contents.

Type `list` to jump to a displayed step, `status` to inspect current progress,
`resume` to invoke the existing retained-operation resume, or `done` to leave.
When monitoring is declared, `resume` uses the monitoring coordinator, which
also prepares its declared backup/notification dependencies in the required order.
Returning to the guide does not repeat a send or backup by itself. Keep the same
inventory when resuming an interrupted operation and follow its reported action.

## Useful commands

```sh
deploy workers check       # Read-only worker/source prerequisite report
deploy workers configure   # Private input prompts and retention choice
deploy workers status      # Current state of all declared workers
deploy workers setup --dry-run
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
