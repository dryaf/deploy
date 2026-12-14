# Development and testing

## Documentation checks

Run `make docs-check` after editing or moving documentation. It checks local links
and headings and verifies the generated worker configuration reference. It does
not contact external sites or run race tests. Use `make worker-reference` to
refresh the generated field table after changing public configuration fields.

Keep user guides under `docs/`, configuration assets under `examples/`, and the
root README as a short entry point. Track unfinished work in
[the roadmap](../roadmap.md). Retire completed plans after preserving any lasting
contracts in the design/reference docs; keep active plans only while needed.

## Code layout

The [architecture and complexity review](architecture-review-2026-12-14.md)
traces the application and worker paths, records local measurements and
prioritizes possible simplifications.

The repository uses one Go module. `cmd/deploy` is the canonical executable entry
point; root `main.go` forwards to the same CLI so existing `go build .` and
`go install github.com/dryaf/deploy` commands continue to work.

| Directory | Responsibility |
| --- | --- |
| `internal/cli` | Command parsing and dispatch |
| `internal/config` | Strict configuration, server inventory resolution, backup policy |
| `internal/deployment` | Application/server operations, database operations, retention, embedded transaction scripts |
| `internal/quadlet`, `internal/inventory` | Unit rendering/metadata and discovery |
| `internal/backup` | Archive, worker lifecycle, state transactions, outbox, recovery and restore |
| `internal/backup/source` | Restricted source helper, capture and source enrollment |
| `internal/backup/protocol` | Snapshot framing and wire types |
| `internal/backup/notification` | Backup-specific delivery, heartbeat and legacy Signal support |
| `internal/backup/helper` | Installed helper artifacts |
| `internal/workerctl` | Operator commands, plans, SSH control, setup and coordination across workers |
| `internal/notification` | Shared gateway, installation, delivery queue, providers, Signal, commands and LEDs |
| `internal/monitor` | Observations, incidents, history and alert submission |
| `internal/workerweb` | Read-only HTTP view of cached worker observations |
| `internal/safefs`, `internal/sqlite` | Filesystem/lock ownership and bounded SQLite snapshots |
| `internal/process`, `internal/transport`, `internal/ui` | Process execution, SSH/rsync and CLI output/options |
| `internal/testutil` | Shared test fixtures |

Archive control, backup worker state and the backup outbox share transactions
and locking rules. The shared notification gateway owns its own store and
delivery receipts in `internal/notification/worker`. Tests live beside
the code they exercise and are grouped by feature. Embedded shell/Python assets
live in the package that embeds them.

## Local worker feedback

Run `make test-worker-fast` while changing the coordinator. It runs the
`internal/workerctl` package with a three-minute test budget, omits the
compiled `TestWorkerCLI*` matrix and reports progress every 30 seconds.
The default log is `dist/e2e/worker-fast.jsonl`. A focused transport test
still builds a small local helper. Some tests need a writable user cache
and local Unix sockets.

Run the relevant domain tests alongside this target. For example, when
changing receipt handling, include `go test ./internal/notification/protocol`
and the monitor gateway tests. The fast target provides partial feedback
only. Release verification continues to discover and audit the full regular
matrix independently.

`make build` builds `./cmd/deploy`. `make test` runs every package's regular tests
and vet checks. `make test-all` runs those checks and then the race suite. Race
checking is deliberately opt-in during development, not an every-iteration gate.
`RACE_TEST_TIMEOUT` overrides the extended race budget (default 180 minutes).
Preview command/Signal/recovery stress can exceed that budget; it remains separate
from the explicit first-release core matrix.
Regular tests have a 60-minute package limit for the retained-history/crash fixtures
and the compiled SSH workflow scenarios;
this is an upper bound, not a forced wait, and normal Go test caching remains
enabled. The isolated integration scripts build their tagged
test binaries from `internal/deployment` or `internal/backup`.

## Release verification

When both the application and first-release worker checks are needed, run
`make release-check-all` once. The combined target runs the full regular suite
with the coordinator inventory and batches, runs vet once, then audits one
unfiltered, uncached race run for the core, installer and runtime requirements.
It retains the separate 15-minute native recovery check, packaging tests and
all application integration stages. A failed or interrupted full race run
cannot satisfy the combined gate. Use `make first-release-software-check` for
the bounded worker gate alone.

```sh
# Select a fresh log directory. Use the pinned offline LED checkout.
mkdir -p dist/e2e
run=$(mktemp -d dist/e2e/release-XXXXXXXX)
DEPLOY_LED_FIXTURE=/path/to/pi-status-led make release-check-all \
  FIRST_RELEASE_EVIDENCE="$run/software" E2E_EVIDENCE_DIR="$run/application" \
  E2E_BROWSER=/path/to/chromium E2E_RELEASE_KIT=/path/to/current-distribution
```

Omit `E2E_RELEASE_KIT` to build the runtime from the checkout. For a packaged
run, rebuild the distribution after any source change, including documentation.
Both application targets run the native notification fixtures and the optional
`DEPLOY_PODMAN_FIXTURE=1` case. Their full race run covers the untagged
notification and backup cases. The standalone
`make test-notification-worker-isolated` still runs its own race selections.

The Python 3 progress runner prints a timestamp, stage and elapsed time every
30 seconds to stderr, even while a test is silent. Go summaries count top-level
tests, show the longest currently active test and list the three slowest tests
on completion. The seven E2E profiles show their position and elapsed time.
Go JSONL files retain the original events for audits. For `make test-all`
the default files are `dist/e2e/regular.jsonl` and `dist/e2e/race.jsonl`.
To find the ten slowest tests per file without running tests again, use

```sh
python3 scripts/test_progress.py report "$run/software/regular.jsonl" "$run/software/race.jsonl"
```

Parallel tests overlap, so their times do not add up to elapsed wall time.
Use the release audits to determine whether a run passed.

Use the [E2E test catalog](e2e-test-catalog.md) to plan coverage across deployment,
backup and restore, recovery, monitoring, providers and operational failures.
It assigns priorities and execution profiles, distinguishes verified coverage
from gaps, and defines crash/retry combinations and evidence requirements.

For a local application-server plus worker workflow, run `make test-worker-e2e`
or `make worker-e2e-demo` to keep the servers and dashboard available. See
[container end-to-end tests](container-e2e.md) for prerequisites, scope and cleanup.

`make release-check` depends on `test-all` and requires the normal/race/vet suite,
both isolated rootless
Podman suites (image deployment and backup worker recovery), the VM interruption
matrix, and the three-server E2E suite with Chromium (`E2E_BROWSER` selects its
executable). `make test-backup-worker-isolated` runs the backup suite separately.
For a complete Pi/server distribution, set `E2E_RELEASE_KIT` to its directory
to [check the packaged image and helper](container-e2e.md#run) in all seven
profiles and run the concurrency harness in a disposable VM. Set
`E2E_EVIDENCE_DIR` to a fresh directory for the catalog index, native fixture
logs and Signal build. Container and VM records retain their unique paths in
`dist/e2e/`.
There is no checked-in CI workflow; CI and branch/release protections must be
configured separately to enforce this gate before publishing.

`make test-deploy-vm-crash` builds a disposable bootable VM from the pinned integration
base, using a temporary disk and generated credentials. It power-cuts and reboots
both deployment modes after pending publication, database snapshot, candidate
activation, database-rewind journaling, commit and pending removal, then verifies
files, database contents, application responses and deployment identity. QEMU uses
KVM when available and otherwise uses software emulation. This test requires the
QEMU tools and enough temporary storage; it never boots or modifies a user's VM or
accesses production configuration.

See [worker transition architecture](../design/worker-transitions.md) for operation
selection, authority ownership and durable phase execution.

## First-release gate

The narrowed worker release uses [the first-release scope](../plans/first-release.md),
[compatibility ledger](persisted-formats.md) and [operator checklist](first-release-live.md).
Run `make first-release-software-check` for full regular tests/vet, the core race
matrix, docs and static helpers. Its JSON audit rejects missing/skipped mandatory
core CLI and interruption fixtures. Race covers other packages in full and the
explicit 55 installer/50 runtime case lists in `scripts/check-first-release-results.py`.
`scripts/test-first-release-race.py` runs and audits those selections; optional
skips remain visible. The tagged native-helper
fixed-recovery fixtures also run with synthetic managers and observations. Use `FIRST_RELEASE_EVIDENCE`
to select the log directory. Run `make first-release-bundle` with pinned core image inputs for strict
packaging, and `make first-release-image-kit` to export locally available image
instances for explicit offline preloading. General application publishing still requires `make release-check`;
the worker gate does not weaken that independent contract. All live provider,
host and hardware observations remain the operator's responsibility.

Signal preview has an additional isolated CGO build: `make test-signal-native`
(or `python3 scripts/build-signal-native.py --test --race`). It tests the pinned
SDK and adapter against local mocks, outside the ordinary Deploy module. See
[native Signal](../design/signal-native.md) for architecture builds, ABI/state
rules and the separate operator qualification. Core Telegram packaging does not
require the native Signal artifact.
