# Deploy

Updated 2026-12-12.

Deploy Go applications and registry images to Linux hosts using rootless Podman
and systemd. Run backups, server monitoring and Telegram or native Signal alerts
on a Raspberry Pi, with a read-only web overview for your workers and servers.

- **[Get started](docs/getting-started.md)** — prepare hosts and follow guided setup.
- **[Worker examples](examples/workers/README.md)** — minimal setup and an annotated reference.
- **[Web overview](docs/workers/web-overview.md)** — watch the Pi and application servers during live tests.
- **[Application deployment](docs/applications.md)** — release and roll back applications.
- **[Documentation](docs/README.md)** — guides, configuration and administration.

## Start here

Run `deploy init` in a terminal from your project directory. Choose what you
want to do or press Enter for **1**. Preview the files without saving with
`deploy init --dry-run`.

1. **Deploy a Go application.** Enter the SSH host and accept the suggested
   name and port. Leave the database blank for a stateless service. Run
   `deploy validate` and `deploy release --dry-run`. Review and commit the
   files before releasing. See [application defaults](docs/applications.md#compact-go-application).
2. **Set up workers.** Monitoring starts with the Pi and the hosts you select.
   Backups and alerts are optional. [Prepare your hosts and kit](docs/getting-started.md)
   before running `deploy setup`.
3. **Both.** Set up an application and monitoring together. If you choose
   SQLite backups, release the application with its backup permission before
   setting up workers.

| Task | Command |
| --- | --- |
| Preview setup offline | `deploy setup --dry-run` |
| Set up workers or continue where you left off | `deploy setup` |
| Check applications and workers | `deploy status` |
| Publish an application or follow its logs | `deploy release` or `deploy logs` |
| Request a backup and check completion | `deploy backup`, then `deploy status` |
| Choose a snapshot in a terminal | `deploy restore` |
| List snapshots without downloading | `deploy restore --list` |
| Download a verified copy to a new directory | `deploy restore BACKUP_ID --output ./recovered` |
| Review and apply worker settings | `deploy update` |

These commands require an operator build showing **Everyday commands** in
`deploy --help`. Older kits use the individual commands in the guides.

## One Pi, a couple of application servers

If you prefer editing YAML, save this as `server.yaml` and change the three hostnames. The default SSH
login is `deploy`. For a different account, add `user: alice` next to that
host. Keep tokens and phone numbers out of this file.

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

This configuration monitors CPU, memory and disk on all three hosts. It backs
up opted-in databases hourly in UTC and keeps every backup. To set a limit,
run `deploy workers configure` before setup. For Telegram, change `[signal]`
to `[telegram]`. See the [annotated reference](examples/workers/pi-server-reference.yaml)
for optional settings.

To include SQLite, set `database.backup: true` in the compact format or
`database.backup.enabled: true` on the selected environment in the full format. Deploy that application
change to publish its backup metadata. Selecting a host does not back up all its
files or databases. See the [application opt-in example](examples/backup-worker/deploy.yaml).

## Set up and observe

Use the [matching kit and host preparation guide](docs/development/pi-server-handoff.md).
Keep its executable and `workers/` catalog together and preload the exact backup
image as the Pi worker user. Then, on your operator computer:

```sh
deploy setup
```

Deploy selects the only host with workers. If there are several, choose one
by name, for example `deploy setup pi`. Preview the settings offline
with `deploy setup --dry-run`. Older kits that still show `SERVER`
as required in `deploy help workers` need the explicit name and a `user`
entry on each host.

The guide checks hosts before asking for private inputs. It offers the next
step based on the services you selected and the checks already completed.
Confirm tests and activation separately. Press Enter at an action prompt to
pause, then run `deploy setup` to continue. Signal uses a private linking QR
and defaults to Note to Self.

On the Pi, as the worker user, watch the [read-only overview](docs/workers/web-overview.md):

```sh
./deploy --servers /path/to/server.yaml workers web
```

Use the documented SSH tunnel and open `http://127.0.0.1:8787`. Terminal commands
remain available for everyday inspection:

```sh
deploy workers status
deploy monitor-worker history pi --since 24h
deploy --help
deploy help backup-worker
```

## Support and verification

The first-release scope covers the Pi/server workflow above with explicit
qualification and supported updates. General combined Signal/monitor disaster
recovery, Signal commands/groups/attachments, production LED replacement and
arbitrary configuration migrations remain deferred. Telegram commands and fixed
LEDs have their narrower preview scope. See [release scope](docs/plans/first-release.md)
and [roadmap](docs/roadmap.md).

Software checks and matching artifacts are recorded in
[validation](docs/development/validation.md). Real Pi/provider/reboot/source-impact
and application-restore qualification remain on the [live checklist](docs/development/first-release-live.md).

For development, use `make test` for regular tests and vet. The selected release
matrix is `make first-release-software-check`; `make test-all` also includes the
broader race/stress matrix. See [development](docs/development/README.md).
