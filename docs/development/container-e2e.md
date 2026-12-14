# Container end-to-end tests

This scenario runs two disposable application servers and a worker server on the same
Linux computer, then creates a fourth server for replacement-worker recovery.
Each has its own SSH host keys, user systemd manager and rootless
Podman store. The operator runs inside the worker container and uses the public
Deploy CLI over SSH. No production inventory, SSH identity or provider account is
used. The [Go/SQLite todo app](../../examples/e2e-todo/README.md) provides visible,
editable data for the backup and restore assertions.

## Run

Requirements for this initial profile:

- Linux amd64, rootless Podman, cgroup v2 with systemd delegation, subordinate
  UID/GID mappings and sufficient disk space for nested container stores.
- An ext4 checkout/run directory, Go matching `go.mod`, Python 3.11 or later,
  OpenSSH client tools and cached or downloadable Go modules.
- Registry/package access for the initial image builds. Runtime tests use a
  private internal network and bind exposed ports only to host loopback.

```sh
make test-worker-e2e
# Include Chromium rendering/refresh checks (required by release-check):
make test-worker-e2e-browser E2E_BROWSER=/path/to/chromium
# Managed backup/monitor incidents through the controlled TLS provider:
make test-worker-e2e-reporting E2E_BROWSER=/path/to/chromium
# Full/browser, reporting, commands, instances, custom paths, short endurance and capacity
make test-worker-e2e-release E2E_BROWSER=/path/to/chromium
python3 scripts/test-worker-release.py --browser /path/to/chromium --exact-kit /path/to/distribution
# Retain all three servers, the todo app, and an SSH-tunneled worker dashboard:
make worker-e2e-demo
# Optionally reuse a compatible offline runtime kit:
python3 scripts/test-worker-e2e.py --kit /path/to/kit --keep
# Focused reruns include their setup prerequisites and report omitted phases:
python3 scripts/test-worker-e2e.py --profile storage --kit /path/to/kit
python3 scripts/test-worker-e2e.py --profile capture --kit /path/to/kit
python3 scripts/test-worker-e2e.py --profile deployment --kit /path/to/kit
python3 scripts/test-worker-e2e.py --profile monitoring --kit /path/to/kit
python3 scripts/test-worker-e2e.py --profile reporting --browser /path/to/chromium --kit /path/to/kit
python3 scripts/test-worker-e2e.py --profile receipts --browser /path/to/chromium --kit /path/to/kit
python3 scripts/test-worker-e2e.py --profile recoveryboundaries --browser /path/to/chromium --kit /path/to/kit
python3 scripts/test-worker-e2e.py --profile commands --kit /path/to/kit
python3 scripts/test-worker-e2e.py --profile instances --kit /path/to/kit
python3 scripts/test-worker-e2e.py --profile schedule --kit /path/to/kit
python3 scripts/test-worker-e2e.py --profile archive --kit /path/to/kit
python3 scripts/test-worker-e2e.py --profile boundaries --kit /path/to/kit
python3 scripts/test-worker-e2e.py --profile resilience --kit /path/to/kit
python3 scripts/test-worker-e2e.py --profile data --kit /path/to/kit
python3 scripts/test-worker-e2e.py --profile resources --kit /path/to/kit
python3 scripts/test-worker-e2e.py --profile heartbeat --kit /path/to/kit
python3 scripts/test-worker-e2e.py --profile restorecheckers --kit /path/to/kit
# Fast browser edge-state tests with synthetic API projections:
make test-worker-web-e2e
# Actual native executable, pinned SDK and Rust FFI; no live account:
make test-signal-native-e2e
# Native Go helpers and offline provider/manager/LED fixtures (F):
DEPLOY_LED_FIXTURE=/path/to/pinned/pi-status-led make test-worker-native-e2e
```

By default the runner builds the backup runtime using the production Containerfile
and committed Debian digest/snapshot lock. A release bundle is not required. With
`--kit`, its `workers/images.json` and referenced amd64 image archive must exist;
the runner verifies the archive checksum and overlays the current checkout's
helper without modifying the kit. See [first-release verification](README.md#first-release-gate)
for image-kit creation.

Use `--exact-kit` for a Pi/server distribution with `SOURCE-INVENTORY.json`,
`deploy-linux-amd64` and a complete `workers/` directory. The runner compares
the checkout digest and rebuilt operator with the distribution, verifies both
platform archives and imports the original amd64 archive directly into the
disposable worker. Each profile must report the packaged image digest.
To recheck saved records, run `python3 scripts/check-e2e-results.py --release
--exact-kit /path/to/distribution` followed by all seven results paths.

Set `E2E_RELEASE_KIT=/path/to/distribution` on `make release-check` to use
this mode and run the separate concurrency and interruption harness inside
its own VM. The VM harness still uses the kit as a base for its test image.

The outer containers use `--privileged` within the invoking user's rootless
namespace to support nested Podman and systemd. Run this on a development/test
machine. The fixture's generated administrator key is only installed in these
containers; workers receive their own restricted source credentials.

Every run prints a private `dist/e2e/worker-*` directory containing command logs,
`results.json`, generated configuration and data. A failed assertion exits nonzero and writes its phase and traceback to
`failure.txt` and `results.json`. Python optimization (`-O`/`PYTHONOPTIMIZE`) is
refused because it disables assertions.
Results identify the selected and omitted phases, source-tree digest, helper
digest, imported runtime image, and each new catalog variant. Cleanup checks
that the run's containers and network are absent; cleanup failure fails the run.
The runner rechecks source bytes at completion; edits during execution invalidate
the run instead of mixing evidence from different candidates.
A focused profile's success is not a complete catalog pass.
`python3 scripts/check-e2e-results.py RESULTS.json` rejects missing phases, skips,
unverified cleanup and missing, misplaced or unknown assertions. Cleanup evidence
must cover the network and its app, app2 and worker containers. Profiles with
the `replacement_worker` phase must also account for the replacement container.
Each profile
requires the assertions of its selected phases. Update the
[phase manifest](../../scripts/e2e/expected-assertions.json) when changing a
case, using `ID/variant` for catalog cases and `@name` for named checks.
Add `--release` and supply the
full/browser, reporting, commands, instances, custompaths, soak and capacity records to require all profiles from the same
candidate. This record check does not claim completion of every catalog family.
`test-worker-release.py` runs all seven profiles sequentially and invokes that check
on their exact output records; `release-check` uses this combined gate. It also
requires the separate offline native Signal SDK/FFI executable gate.
Runtime overlay builds use a fixed timestamp so identical helper/base inputs
produce comparable image digests across the profiles.
The release soak lasts 120 seconds and validates the endurance driver; the
separate default 48-hour soak remains the multi-day workload gate.

The capacity profile defaults to the operator-approved 1 GiB SQLite fixture,
five-minute capture budget and ten-minute recovery budget. Run it separately
with `make test-worker-e2e-capacity`; override `E2E_DATASET_MIB`,
`E2E_CAPTURE_BUDGET_SECONDS` and `E2E_RESTORE_BUDGET_SECONDS` for the intended
workload. It checks available space before generating data, compares every
independently generated BLOB, preserves schema/indexes and boots the restored
application while source SSH is unavailable. Recovery time includes validation
and application usability. The software gate is separate from native ARM/storage
qualification; a passing small fixture cannot establish a larger recovery goal.
Without `--keep`, source revocation, idempotent uninstall and replacement-worker
takeover are also tested, then containers and the network are removed. With
`--keep`, uninstall and takeover are explicitly marked skipped so the demo remains usable; the run
prints loopback URLs and writes `stop.sh` in that directory. Run that script when
finished. Evidence and filesystem data remain for inspection. Do not commit or
share the generated directory: it includes disposable private keys and databases.

The retained demo also provides `control.sh`, which runs Deploy with its isolated
inventory and credentials. Add tasks in the browser, then use these commands
(replace the example run directory with the path printed by your run):

```sh
dist/e2e/worker-EXAMPLE/control.sh backup-worker run worker
dist/e2e/worker-EXAMPLE/control.sh backup-worker status worker
dist/e2e/worker-EXAMPLE/control.sh monitor-worker status worker
dist/e2e/worker-EXAMPLE/stop.sh
```

If an outer systemd container exits immediately, stop older retained demos and
check the host's process/inotify limits. A busy desktop with many open development
tools can exhaust inotify instances before a new user manager starts. The runner
does not alter host-wide kernel limits.

`make test-worker-e2e-harness` exercises two concurrent realms and SIGTERM during
bootstrap and after enrollment. On hosts with limited inotify capacity, run the
same gate under a separate kernel:

```sh
DEPLOY_E2E_VM_KIT=/path/to/kit make test-worker-e2e-harness-vm
```

This requires QEMU and the existing VM prerequisites. It verifies a same-source
bundle of executables and images, runs the actual harness inside an 8 GiB guest,
and retains its execution records under `dist/e2e/vm-harness-*`. Large VM files
use the workspace filesystem; small namespace handles remain under `/tmp`.
The assembly container does not start an unnecessary host-side systemd manager.
Guest services still use real systemd, SSH, cgroups and nested rootless Podman.
Neither mode changes host kernel limits. Keep concurrent realm tests separate
from host tests that need scarce inotify instances.

`make test-deploy-vm-storage` exercises actual device errors and full-filesystem
errors at five archive publication boundaries, then verifies recovery and exact
restoration. `make test-deploy-vm-clock` includes actual CPU/memory pressure and
hysteresis, alongside clock changes and reboot counter warmup. These operations
affect only disposable guest filesystems, resources and clocks.

The native Signal build's `--test` gate also runs its actual SDK/libsignal ELF
beneath the production relay and child supervisor. It requires `unshare` with
user/network namespace support; its empty network namespace prevents provider
contact. Account provisioning and runtime admission use explicit synthetic
fixtures. The artifact manifest records this offline managed-relay check
separately from live qualification.

## Coverage and limits

The [E2E test catalog](e2e-test-catalog.md) maps current coverage to the broader
test plan, including storage faults, disaster recovery, native libsignal and
live-provider checks. Its proposed cases are not all implemented by this runner.

The suite checks these cross-server contracts with the public CLI and real
SSH, systemd, rootless Podman and SQLite:

- First release, upgrade after enrollment, unhealthy-release rollback and the
  release identity recorded in each backup.
- Idempotent worker apply; unchanged worker/archive identities; rejection of
  schedule activation without qualification and capture during maintenance.
- Consistent snapshots while committed WAL transactions continue; a killed
  capture and a rejected overlapping run; successful capture after recovery.
- Source SSH outage, preserved existing backups, and successful reconnection.
- Failure/recovery debounce, independently failing service/HTTP probes, stale
  observations and resumed collection.
- Full verification, the application's restore checker and negative controls,
  source-independent download, and a restored app serving the exact saved rows.
- Corrupt bundle rejection without publishing a destination, refusal to overwrite
  a destination, exact-ID reads despite unrelated damage, missing-newest refusal,
  and reconstruction of historical state from a detached archive.
- Source expansion with identically named applications; source identity and row
  isolation; continued capture from a healthy source while the other is offline.
- Capacity preflight failure, retention, manual/recovery pins, and newest snapshots.
- User-manager restart, retained archive/identity, restored monitoring and inactive
  unqualified backup timers.
- Restricted-key command denial, host-key rejection, key rotation, and real
  source revocation on uninstall using retained copies of the revoked keys.
- Replacement-worker recovery after fencing the former writer: reconstructed
  archive identity, a new writer and epoch, both sources captured, exact old
  snapshot restored, and idempotent setup retry.
- Dashboard state, static assets, mutation rejection, Host/Origin restrictions and
  privacy headers. The browser target also opens the actual page in an isolated
  Chromium profile, checks rendered rows, clicks Refresh, and checks disconnected
  and reconnected states without starting a backup.

`make release-check` includes the seven-profile `test-worker-e2e-release` gate;
set `E2E_BROWSER` when
Chromium is not on PATH. `make test-worker-e2e` runs the server scenarios without
the browser dependency. Neither target silently skips failed prerequisites.
Browser diagnostics and the rendered DOM are retained with the command logs.

A synthetic Telegram HTTPS endpoint receives a diagnostic through the real
notification transport, using a test CA installed only inside the worker
container. Repeating the same diagnostic must not send a second message. This
tests transport and diagnostic idempotency, not real Telegram or Signal delivery.
The declared backup and monitor policies do not send live alerts.

Monitoring is qualified from actual collected samples and activated. Backup
scheduling remains staged through the dashboard checks. The separate scheduling
phase uses the test-only [admission helper](../../scripts/e2e/fixture-admission.go)
and a backdated timer stamp to exercise actual persistent systemd timer catch-up.
The reporting profile uses the same isolated helper for gateway admission before
driving real managed producer services. These runs are explicitly `F` evidence:
their synthetic qualification says nothing about production storage durability
or live provider receipt. The helper is not part of any deploy artifact.
The Fedora fixture omits its distribution-wide service debugging drop-in to
match Deploy's existing requirement for units without foreign drop-ins.

The regular Go suite also runs `TestTelegramDispatcherTransportAndRestart`, which
joins the durable notification store and production Telegram adapter to a real
local TLS endpoint. It checks HTTP 429/500 retry deadlines across reopening,
authorization rejection, truncated/lost replies, and acceptance followed by a
crash before recording the receipt. Ambiguous outcomes must not resend
implicitly. This fixture does not fabricate managed installation qualification.

The existing isolated integration and VM crash suites remain necessary. This
container suite does not establish physical power-loss durability, ARM support,
USB disk behavior, home-network reachability, or live Telegram/Signal receipt.
Full managed incident delivery and backup scheduling use the explicit reporting
and schedule profiles above. Their synthetic admissions never replace operator
qualification. Keep hardware and live
provider checks in the [manual Pi/server checklist](first-release-live.md).

The backup crash matrix has sixteen separately identified publication, takeover
and pruning boundaries. `TestBackupPublicationSIGKILL`,
`TestBackupTakeoverSIGKILL` and `TestBackupPruneSIGKILL` terminate actual child
processes after durable operations, then reopen state and check exact SQLite
contents, pins, writer fencing and idempotent reconciliation. The VM driver runs
the same cases with real QEMU process termination and reboot of its ext4 disk.
These are `F` persistence fixtures: they use production archive operations and
the real SQLite validator in-process, with a synthetic source snapshot and an
instance-local boundary observer. They do not replace the SSH/capture sandbox
tests or establish physical device durability. The normal application never
installs a boundary observer; there is no CLI or environment switch for one.

The native helper runner records each expected test and rejects skips or missing
results. Its native Signal service peers are offline fixtures; the pinned
libsignal SDK/FFI executable has its separate gate above. Neither gate establishes
live Signal delivery.

The `network` profile exercises kernel packet loss in both directions, DNS failure,
unsupported retained state schemas and rejected declaration limits. The
`custompaths` profile installs, captures, restarts and removes the worker with
spaces in its explicit config/runtime/state/data/helper paths. The `retirement`
profile exercises replacement-worker takeover, source retirement and alias reuse
refusal. Focused profiles remain separate from clean combined release evidence.

`make test-worker-e2e-harness` runs two independent three-server smoke profiles
concurrently and injects SIGTERM into bootstrap and enrolled full-profile runs.
It checks distinct application data, identities, ports, resource names and actual
cleanup. The concurrency gate requires enough host inotify instances for six
nested systemd servers; it fails instead of changing host quotas or reporting a
skip as success. Use `--mode interruptions` to run the cancellation cases alone.

The isolated backup gate also runs the actual notification user-service sandbox
probe inside its disposable target. Development-host sandbox qualification is
separate: a local `CAPABILITIES` or namespace refusal must remain an explicit
failed host qualification, even when the disposable target passes.

The `data` profile restores a deterministic 32 MiB SQLite dataset and compares
every BLOB against an independently generated digest, along with indexes,
constraints and application rows. It also holds the actual SSH source stream
under backpressure while the public release command deploys another version.
The old stream and the next capture must retain their respective release IDs.
Capture and restoration timings are recorded; these are local measurements,
not target-hardware recovery objectives.

The `resources` profile constrains the actual capture unit's memory and task
budget inside the disposable worker. It requires kernel exhaustion counters,
an explicit failed invocation, unchanged archives, and a successful capture and
exact restoration after removing only the fixture's temporary limits.

`make test-worker-e2e-soak E2E_BROWSER=chromium` runs a 48-hour workload with
real capture/restoration, monitor incidents/recovery, managed Telegram transport
to the synthetic TLS provider, retention and Chromium reads. Each cycle saves
service memory, CPU, task/FD counts, restart counts, and state/archive/temporary
file usage to `endurance.jsonl`. Missing resource accounting fails the run.
The run enforces explicit fixture budgets (512 MiB per service/storage category,
256 tasks, 1,024 FDs and fewer than 20 archive entries), and rejects unexpected
service restarts. These budgets are test workload limits, not product capacity
guarantees. `E2E_SOAK_SECONDS=120` exercises the driver; its evidence is explicitly
marked `short-driver-validation` and cannot establish multi-day endurance.

The `heartbeat` profile arms an independent TLS observer on the second source
server, stops the entire worker server and checks missing-heartbeat detection
and recovery. The observer is a controlled fixture (`C+F`), not a live external
heartbeat provider or a physical power-cut test. The reporting profile also
covers a gateway outage across producer restart, immutable pending reports,
historical failure delivery, expired recovery suppression, current catch-up
summaries and receipt-cursor persistence. Its policy-change cases verify new
monitor subject identities and refusal of unsupported shared gateway changes.

The VM gates extend the process-crash suite with independent kernel boundaries:

```sh
make test-deploy-vm-schedule
make test-deploy-vm-storage
make test-deploy-vm-clock
make test-monitor-backpressure-vm
```

Scheduling uses the generated production timer, actual guest clock and power-cut
reboot, with a synthetic SQLite source and production archive publication.
Storage uses guest device-mapper errors, separate ext4 filesystems, unmounts and
reconnection. The clock gate changes only the disposable VM's clock and evaluates
persisted notification evidence in fresh processes across rollback, forward
steps, restoration and reboot. These `V+F` cases do not qualify physical hardware
or live provider delivery. Each gate removes its VM disk and container store.

The monitor backpressure VM gate fills the production outbox through real timed
HTTP observations, with the gateway unavailable. It checks retained message
bytes, continued collection, incident uncertainty and recovery through the actual
Unix gateway. It does not lower queue limits or seed a full queue. Allow up to
30 minutes for this gate.

The deployment integration gate includes slow and alternating health commands
for both binary and image releases. The full browser flow compares graphs with
real stored samples across a policy revision. The reporting profile additionally
uses explicitly synthetic retained records to exceed gateway receipt/queue
pagination and verifies the bounded display and unchanged producer cursors.

The command profile connects the actual Telegram intake adapter to the controlled
TLS endpoint, then checks the managed gateway, backup command receiver, retained
result and outgoing reply. Foreign actor/chat/thread, forwarded/sender-chat,
forged reply context, future-dated and oversized updates are refused. Restart
checks retain the update cursor and original durable command/result/reply IDs.
