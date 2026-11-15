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
| `internal/backup/notification` | Notification providers, heartbeat and Signal relay |
| `internal/backup/helper` | Installed helper artifacts |
| `internal/safefs`, `internal/sqlite` | Filesystem/lock ownership and bounded SQLite snapshots |
| `internal/process`, `internal/transport`, `internal/ui` | Process execution, SSH/rsync and CLI output/options |
| `internal/testutil` | Shared test fixtures |

Archive control, worker state and the notification outbox stay in one package
because their transactions and locking rules are coordinated. Tests live beside
the code they exercise and are grouped by feature. Embedded shell/Python assets
live in the package that embeds them.

`make build` builds `./cmd/deploy`. `make test` runs every package's regular tests
and vet checks. `make test-all` runs those checks and then the race suite. Race
checking is deliberately opt-in during development, not an every-iteration gate.
`RACE_TEST_TIMEOUT` overrides the extended race budget (default 90 minutes).
Preview command/Signal/recovery stress can exceed that budget; it remains separate
from the explicit first-release core matrix.
Regular tests have a 60-minute package limit for the retained-history/crash fixtures
and the compiled SSH workflow scenarios;
this is an upper bound, not a forced wait, and normal Go test caching remains
enabled. The isolated integration scripts build their tagged
test binaries from `internal/deployment` or `internal/backup`.

## Release verification

`make release-check` depends on `test-all` and requires the normal/race/vet suite,
both isolated rootless
Podman suites (image deployment and backup worker recovery), and the VM interruption
matrix. `make test-backup-worker-isolated` runs the backup suite separately.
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
