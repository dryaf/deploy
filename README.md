# Deploy

Updated 2026-11-18.

Deploy Go applications and registry images to Linux hosts using rootless Podman
and systemd. Run backups, server monitoring and Telegram or native Signal alerts
on a Raspberry Pi, with a read-only web overview for your workers and servers.

- **[Get started](docs/getting-started.md)** — prepare hosts and follow guided setup.
- **[Worker examples](examples/workers/README.md)** — minimal setup and an annotated reference.
- **[Web overview](docs/workers/web-overview.md)** — watch the Pi and application servers during live tests.
- **[Application deployment](docs/applications.md)** — release and roll back applications.
- **[Documentation](docs/README.md)** — guides, configuration and administration.

## One Pi, a couple of application servers

Save this complete minimal inventory as `server.yaml`, replacing the hostnames
and users. Defaults supply hourly backups, UTC, home/XDG paths, host monitoring
and no automatic backup pruning. Guided setup asks for private Signal inputs and
a retention choice; you do not put tokens, phone numbers or runtime IDs here.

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

`monitor_worker: {}` monitors the Pi and the backup source hosts, with CPU,
memory and disk thresholds. Change `[signal]` to `[telegram]` for Telegram.
The [annotated reference](examples/workers/pi-server-reference.yaml) shows
explicit timing, history limits and optional application probes.

Each selected application's existing `deploy.yaml` must opt its SQLite database
into backups through `database.backup.enabled: true`. Deploy that application
change to publish its backup metadata. Selecting a host does not back up all its
files or databases. See the [application opt-in example](examples/backup-worker/deploy.yaml).

## Set up and observe

Use the [matching kit and host preparation guide](docs/development/pi-server-handoff.md).
Keep its executable and `workers/` catalog together and preload the exact backup
image as the Pi worker user. Then, on your operator computer:

```sh
deploy --servers server.yaml workers setup pi
```

The guide handles private inputs, prerequisites, staging, real alert checks, a
manual backup, recorded qualification and separate backup/monitor activation.
Signal uses a private linking QR and defaults to Note to Self. Installation alone
does not activate delivery or schedules; unknown outcomes require inspection.

On the Pi, as the worker user, watch the [read-only overview](docs/workers/web-overview.md):

```sh
./deploy --servers /path/to/server.yaml workers web pi
```

Use the documented SSH tunnel and open `http://127.0.0.1:8787`. Terminal commands
remain available for everyday inspection:

```sh
deploy workers status pi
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
