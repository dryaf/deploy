# P0 paused at 06:11 Europe/Vienna on 2026-12-14

**Stopped at the user's request. Do not restart tests automatically.** The
test process and progress monitor were both stopped at 06:11:39. Hold
publication and preserve the uncommitted worktree based on `f0c8d46`.
The user requested isolated VMs and containers for the live rehearsal.
Physical hardware, real providers, publication and commits remain out of scope.

## December 14 checkpoint

**P0 remains open.** All seven exact-kit profiles, both isolated container
targets and all six VM targets passed. The full regular suite with its
coordinator audit and vet, and the full race suite with its three audits,
still need successful runs. The combined command exited 2.

- Frozen kit `K=dist/pi-server-p0-20261214` contains 1,717 source files.
  Source SHA-256 `f7688151ca26bce36cc3f32d887d999c1018787d32edcda81d620f9052635981`.
  The initial `.tar.gz` verified 1,744 files and both images after extraction.
  Its SHA-256 is `0dca16bd2fc8085fdcbff446ae5a6fc18d219364b448c22dafcecc8642396c9f`.
- Private evidence `R=dist/workspaces/p0-20261214/verify`. See `combined.log`,
  `retry.log`, `order.txt`, `frozen.log` and `initial-seal.log`. The initial
  `checks.json` and packaged `EVIDENCE.json` predate the long runs. Preserve
  the originals. Never share raw logs, fixture homes or keys.
- The source digest now omits unstaged deletions consistently with the VM
  export. Nine deleted paths had blocked packaging. The regression test
  verifies that deleting a file still changes the digest.

| December 14 evidence | Observed result |
| --- | --- |
| Build and offline probes | Both static helpers reproduced byte-for-byte. Both OCI archives loaded in a fresh store and rejected missing digests. Native amd64 SQLite/ownership probe passed with cgroups disabled. Both CLI preview matrices passed, ARM64 under emulation. |
| Seven profiles, 03:06–04:22 | 334 catalog variants across full, reporting, commands, instances, custompaths, 120-second soak and capacity. The 1 GiB capture took 11.081 s and source-independent restore with application verification took 4.312 s. Find each `results.json` via the seven `E2E evidence:` lines in `combined.log`. |
| Containers and VMs, 04:22–05:02 | Rootless recovery, calendar, user sandbox and image deployment passed. VM power cuts, missed schedule, storage faults, clock changes, 8,192-message backlog and concurrent/interrupted harness passed. Harness records are in `dist/e2e/vm-harness-ZJ7qQq8b/`. |
| Native and packaging checks | All 3 mandatory recovery tests, 9 image-kit tests, 14 release-auditor tests and all 59 native integration cases passed with zero native skips. See `software/recovery-native.jsonl` and `application/catalog-native-integration/results.json`. Offline Signal SDK, relay and executable contract passed. The amd64 rebuild matched the packaged binary. |

### Resume only when requested

1. The first regular and race commands failed during package discovery.
   Go encountered protected layers in `$R/load-store`. Both disposable image
   copies were removed and `go list ./...` found 36 packages again. The
   retry began at 05:59:40 and was interrupted during `regular-other` after
   11m55s (exit 137, 1,888 passed, 84 skipped, zero failures at interruption).
   `retry/regular-other.jsonl` is partial. Coordinator batches and the race
   retry never started. Do not count either attempt as a software pass.
2. **This checkpoint changes the working-tree digest.** Immediately before
   editing this file it matched `$K/source/progress.md`. To finish the same
   candidate, use a fresh, writable, isolated copy of `$K/source` outside
   the working checkout. Check every file against `$K/SOURCE-INVENTORY.json`
   and confirm the same source digest before and after the runs. Preserve
   the working copy of this file and the frozen kit. A new source candidate
   requires new matching evidence, including the seven profiles.
3. Use Go 1.27.2, local sockets and writable test locks. From the verified
   source copy, run the two outstanding targets sequentially with a **fresh**
   evidence path. The original `$R/retry.sh` refuses to reuse its output.

   ```sh
   export GOMAXPROCS=4 GOPROXY=off GOCACHE=/tmp/deploy-review-go-cache
   export DEPLOY_LED_FIXTURE=/home/sal/code/pi-status-led
   next=$(mktemp -d /home/sal/code/deploy/dist/workspaces/p0-20261214/resume-XXXXXXXX)
   set -o pipefail
   make -j1 first-release-regular first-release-full-race \
     FIRST_RELEASE_EVIDENCE="$next/software" 2>&1 | tee "$next/run.log"
   ```

   Expect hours. Keep the 30-second progress reports visible. Verify
   coordinator coverage, vet and the race, installer and runtime audits.
   Keep the interrupted combined attempt recorded separately. Reseal and
   reverify a separate archive with the actual results and outstanding
   physical checks before any release decision. The local packaging scripts
   use hardcoded paths, including the original archive destination.

## Consolidation on December 14

The [architecture review](docs/development/architecture-review-2026-12-14.md)
records the baseline and four implementation passes. Keep the existing
feature freeze and publication hold. The December 14 kit includes all four passes.

### Fourth pass

- Backup setup now separates admission, locked coordination, preparation
  and enrollment. All 24 runtime operations use one option list. A comparison
  with the previous pass confirmed the same allowed options for each command.
- Inventory validation still checks all hosts. Five worker examples and 80
  generated inventory variants produced the same 47 policy fingerprints
  and 38 validation errors as before.
- The sandbox blocked the local gateway socket and the first selection
  reached its 40-second limit. With local sockets enabled, the final backup
  selection passed 83 tests and 188 subtests in 25.1 seconds with no skips.
  See `dist/workspaces/architecture-20261214/fourth/final.jsonl`.
  The config and CLI packages, focused backup and config race tests,
  `go vet ./...`, `make docs-check` and `git diff --check` passed.

### Third pass

- Separated installer preflight, stopped worker migration, publication and
  service verification. Retained all seven journal phases and the check for
  operator edits between service stop and unit replacement.
- Mapped the 20 delivery journal names to their original installer changes
  and backup scopes. The worker shares preflight and migration checks across
  delivery policies. Direct token rotation, command history and LED evidence
  retain their separate requirements.
- The 54 selected worker tests, CLI package and focused race checks in the
  installer, worker and coordinator passed. Installer checks covered durable
  interruptions, authority drift, recovery, delivery, Signal, Telegram and
  LEDs. The combined Signal run reached 48 seconds. Splitting supervision,
  profiles and adoption into bounded groups passed all 11 tests.
- The final short coordinator run passed 271 tests with zero skips in
  53 seconds. It ran locally with Unix sockets enabled. See
  `dist/workspaces/architecture-20261214/third/final/worker-fast.jsonl`.
  `go vet ./...`, `make docs-check` and `git diff --check` passed.

### Second pass

- The CLI separates application, worker and internal commands. The installer
  checks the managed executable and recovery helper in one place. Their
  revisions can still differ.
- Shared verification updates read the journal once to select among eight
  candidates. All 13 intent versions retain their child names and gateway
  operations. The combined selection tests caught initial Telegram command
  enrollment being treated as credential rotation. Filling in account and
  bot name now follows the existing enrollment validator. Simultaneous
  credential changes remain rejected.
- The short worker target passed 270 tests with zero skips in 52 seconds,
  including interruption and retry scenarios. A local Unix socket required
  a repeat outside the sandbox. The successful log is
  `dist/workspaces/architecture-20261214/second/local/worker-fast.jsonl`.
  The CLI package, selected installer tests and focused race checks in all
  three changed packages passed. The first combined installer selection hit
  its 35-second limit. Each of its four groups passed separately, the
  slowest in 23.5 seconds. `go vet ./...`, `make docs-check` and
  `git diff --check` passed.

### First pass

- Monitor previews describe each operation. Status and guided setup use typed
  observations. An isolated three-role status probe sent one verified ARM64
  helper (38,735,452 bytes), down from three (116,206,356 bytes) for the same
  catalog. The backup error retained its code and hint while the other two
  roles stayed visible. The test used a local SSH stand-in. No Pi was contacted.
- The monitor reads the shared protocol receipt type. Delivery selection now
  recognizes route changes and shares journal inspection across candidate
  handlers. Installer checks and runtime admission inputs were consolidated.
  Backup keeps all 25 persisted scope numbers. Inventory validation still
  checks every host and reports the affected provider field path.
- Use [the fast worker target](docs/development/README.md#local-worker-feedback)
  for partial feedback. The local run passed 267 coordinator tests with zero
  skips in about one minute. It intentionally excludes compiled
  `TestWorkerCLI*` cases. The log is
  `dist/workspaces/architecture-20261214/worker-fast.jsonl`.
- Focused tests passed for backup interruption, route changes, managed delivery,
  gateway admission and recovery, CLI previews and the local SSH bootstrap.
  Focused race checks passed in seven packages. Full configuration and
  notification protocol tests, `go vet ./...`, `make docs-check` and
  `git diff --check` passed. Tests that need Unix sockets used a local run
  outside the restricted sandbox.

At the end of consolidation the full compiled CLI matrix, full race and
release suites, live services, restore drills and hardware checks were pending.
See the [December 14 checkpoint](#december-14-checkpoint) for subsequent results.
Before release, exercise the new grouped status timeout on the Pi and repeat
the delivery-route CLI and interruption scenarios on the new candidate.
Keep validation of unrelated worker policy strict until its scope is decided.
Returning to guided init with two existing files remains in the UX plan.

## Previous verification before the December 14 rebuild

The user stopped the application release check at 00:34 Europe/Vienna.
Do not restart long tests automatically. The local timing and runner changes
below postdate the frozen December 13 kit. Preserve that kit and its logs.
Before the next exact-kit run, snapshot the updated source and assemble a new
distribution. The old archive's embedded evidence still lists pending checks.

The previous session took about 4 h 27 min. Its private evidence is in
`dist/workspaces/p0-20261212/resume-VycsPDBx/`. See `checks.json` and
`STOPPED.md` there.

| Stage | Elapsed | Result on the December 13 source |
| --- | --- | --- |
| Two Signal regression tests | 29 min | Both passed under race instrumentation |
| Native fixtures | 51 min | All 59 passed without skips. Repeated Signal recovery took 27 min 29 s. |
| First-release software check | 2 h 16 min | Regular suite, vet, core race, installer, runtime and native recovery audits passed. The coordinator batches took 64 min. |
| Application release check | 50 min | Regular tests and vet passed. The user stopped the full race suite. Isolated, VM and seven exact-kit profiles had yet to run. |

Use the [combined release check](docs/development/README.md#release-verification)
when both gates are needed. `make release-check-all` shares the full regular
suite, vet and one full race run. The separate 15-minute recovery check and
the native fixture suite retain their own budgets. The runner reports elapsed
time every 30 seconds. Inspect the plan with `make -n release-check-all`.
Keep stderr visible during a run. Check the latest stage before waiting
again and keep the user informed during long tests.

Short checks passed, including 48 Python tests, docs, catalog references and
the field inventory Go test with and without race instrumentation. The runner
tests simulate missing results, a silent child and cancellation. Evidence
is in `dist/workspaces/test-timing-mG6G2fzp/`. The full combined run has
not been timed or qualified yet.

To review the previous timings without starting tests, run

```sh
R=dist/workspaces/p0-20261212/resume-VycsPDBx
python3 scripts/test_progress.py report "$R/software/regular.jsonl" \
  "$R/software/race.jsonl" "$R/native/internal-notification-install.jsonl"
```

## December 13 verification setup (historical)

The new candidate is `dist/pi-server-p0-20261213`. Keep the December 12
candidate and its logs intact. The source digest includes this file. After
the snapshot, record outcomes in the ignored evidence directory and check
the final archive against the frozen tree before sharing anything.

```sh
R=dist/workspaces/p0-20261212/resume-VycsPDBx
K=dist/pi-server-p0-20261213
export GOMAXPROCS=4 DEPLOY_LED_FIXTURE=/home/sal/code/pi-status-led
export GOCACHE=/tmp/deploy-review-go-cache GOPROXY=off
export E2E_BROWSER=/home/sal/.cache/ms-playwright/chromium-1155/chrome-linux/chrome
```

- `$R/fixture.log` covers the two Signal regressions interrupted at the pause.
  Require both tests to finish. The full native run also requires zero skips.
- `$R/quick.log` records 444 documentation links, the public field contract,
  264 catalog mappings and 41 Python tests. Both static helpers rebuilt
  byte-for-byte, so their verified OCI archives can be reused.
- The previous `--kit` run added a helper layer. Use `--exact-kit "$K"`
  for the seven profiles to import the packaged image unchanged and audit
  each record against the source, operator, catalog, archive and image.
  Keep the concurrency and interruption harness on the independent VM kernel.
- `$R/checks.json` and the sealed distribution's `EVIDENCE.json` record the
  gate outcomes. Missing or pending results do not count as passes. Check
  for running jobs before retrying and keep each attempt in a new directory.
  Run the heavy suites sequentially with the original deadlines.

```sh
make first-release-software-check FIRST_RELEASE_EVIDENCE="$R/software"
make release-check E2E_RELEASE_KIT="$K" E2E_EVIDENCE_DIR="$R/application"
```

For a separate profile run use
`python3 scripts/test-worker-release.py --browser "$E2E_BROWSER" --exact-kit "$K"`.
The 120-second soak checks the driver only. The physical recovery drill and
live checklist remain separate even after a software pass.

## Release priorities

### P0 — Release blockers

- [x] Fix unsafe dry runs and verify both flag positions.
- [x] Build and verify the frozen December 14 distribution for both architectures.
- [x] Complete the requested VM/container rehearsal, including application recovery.
- [ ] Pass the software release checks against that exact build.
- [ ] Reseal and verify a distribution with the final evidence.
- [ ] Complete the applicable [live qualification checklist](docs/development/first-release-live.md).
- [ ] Demonstrate backup and application recovery on real hardware.

The last two items remain outside the VM/container scope. See the
[December 14 checkpoint](#december-14-checkpoint) for the current evidence.

### P1 — Before public availability

- [ ] Complete the ten phases of the [UX masterplan](docs/plans/ux-simplicity.md)
  toward the 9/10 target. Reuse verified P0 work where it meets the plan's criteria.
- [ ] Simplify host preparation and guide users through changes to existing
  projects without requiring manual YAML edits for common workflows.
- [ ] Verify upgrades and recovery from interrupted operations.
- [ ] Have someone unfamiliar with Deploy complete installation independently.

### P2 — After release

Keep the feature freeze in place through release. Revisit these items in
the [roadmap](docs/roadmap.md) afterward.

- [ ] Extend monitoring capabilities.
- [ ] Add advanced configuration options.
- [ ] Evaluate additional integrations.
- [ ] Consider further performance optimizations beyond demonstrated release needs.

## Historical checkpoint at 01:51 Europe/Vienna on December 13

The three remaining jobs were interrupted at this pause. Results below
describe the earlier tree. See the current verification section above for
the resumed work.

### What changed

- Fixed trailing `--dry-run` on service actions and other positional commands.
  The original compiled CLI reached the SSH recorder on `restart prod --dry-run`.
  The fixed CLI handles both flag positions, rejects conflicting flags and
  unexpected extra operands, and avoids live access during pruning previews.
  Use `--list` for exact retention inventory. See `internal/cli/main.go`,
  `internal/deployment/ops.go`, `internal/deployment/deploy.go`,
  **untracked** `internal/cli/everyday_test.go`, and `docs/applications.md`.
- Built a separate Linux amd64/ARM64 kit, including launchers, matching
  helpers, offline backup images, Signal executables, source and checksums.
  The previous `dist/pi-server-candidate/` was left untouched.
- Updated only the simulated service manager in
  `internal/notification/install/signal_service_integration_test.go` after
  the initial kit build. A verifier may exit when it sees `remove.json`
  before the manager calls Stop. The fixture retained its old PID and
  inspection failed on a missing `/proc/PID/stat`. It now consumes confirmed
  child exits, clears stale state and checks the inactive state on inspection.
  Production identity checks and deadlines were preserved. **Verification
  of this last test change was interrupted.**

## Local evidence and results

Evidence root `P=dist/workspaces/p0-20261212` is ignored by Git. It contains
the logs below, build scripts, `git-at-pause.txt`, `CHANGES.patch`,
`SOURCE-INVENTORY.json` and the preceding `progress-before-pause.md`.
Keep raw evidence private. Some disposable test directories can contain keys.

| Check | Result at pause | Evidence under P |
| --- | --- | --- |
| CLI normal and race tests, docs, vet, integration-tag vet | Passed. The negative control proved a real restart reached fake SSH. | `before.log`, `cli.log`, `cli-race.log`, `local-gate.log`, `vet.log`, `vet-native.log` |
| Image kit and release auditor tests | 9 and 14 passed | `kit-tests.log`, `audit-tests.log` |
| Offline kit | Both helpers reproduced byte-for-byte, both images loaded in clean storage, absent digests refused. Native amd64 runtime probe passed with cgroups disabled. CLI previews passed on amd64 and emulated ARM64. Both Signal binaries matched offline rebuilds. | `reproduction.json`, `image-load.json`, `validator-runtime-profile.json`, `offline-cli.json`, `signal.log` |
| Seven end-to-end release profiles | All passed on the same initial source and operator, 334 variants. Included a short soak, not a 48-hour run. The 1 GiB SQLite drill took 15.265 s to capture and 6.104 s to restore and verify via the app. | `e2e.log` lists the seven `dist/e2e/worker-*/results.json` paths. Capacity run `worker-gch9rfbe`. |
| Local recovery and VM checks | Source-independent app recovery, image deployment, backup recovery, 12 power-loss scenarios, schedule, storage, clock and harness interruption/concurrency passed. User-bus refusal and two queue drain deadline failures passed on a sequential rerun with original limits, including all 8,192 messages. | `isolated.log`, `harness-vm.log`, `pressure-retry.log`, `isolated-serial.log` |
| First-release gate | Regular suite passed all 38 mandatory results and all coordinator batches. Base race stage passed. Stopped in backup race. Remaining race and native recovery stages pending. | `local-gate.log`, `local/regular.jsonl`, `local/base-race.jsonl`, `local/backup-race.jsonl`. Earlier `software/` run hit sandbox socket/lock restrictions. |
| Full application race suite | Interrupted, no aggregate pass. Backup, CLI, deployment and monitor packages had passed. | `race-all.log` |
| Native fixtures | First run had three Signal failures. Both delivery tests passed on retry. Repeated recovery and verifier replacement exposed the stale PID. Reproduced recovery separately before the fixture change. Post-fix run stopped during installer tests. | `native/`, `native-retry/`, `recovery.log`, `native-fixed/` |

The interrupt generated terminal failures in `local/backup-race.jsonl` and
`native-fixed/internal-notification-install.jsonl` at 01:51:27. Treat them as
incomplete. The verification runs need local loopback, Unix sockets and writable
test locks. Use the existing isolated test environments and run heavy suites
sequentially to reduce contention. Leave host limits unchanged.

### Original resume instructions from the pause

1. **Verify the fixture fix first.** From the repository root, use Go 1.27.2
   and a fresh evidence directory. The pinned LED checkout was available at
   `/home/sal/code/pi-status-led`. The previous Go cache was in
   `/tmp/deploy-review-go-cache` and may disappear on reboot.

   ```sh
   export GOMAXPROCS=4 DEPLOY_LED_FIXTURE=/home/sal/code/pi-status-led
   P=dist/workspaces/p0-20261212
   R=$(mktemp -d "$P/resume-XXXXXXXX")
   go test -race -tags=notificationintegration -count=1 -timeout=90m \
     -run '^Test(NativeManagedSignalRepeatedRecovery|SignalServiceNativeExecutable)$' \
     ./internal/notification/install
   python3 scripts/test-worker-native.py "$R/native"
   ```

2. Freeze the final source before collecting matching build evidence. Rerun
   `make first-release-software-check FIRST_RELEASE_EVIDENCE="$R/software"`
   and the outstanding [application release checks](docs/development/README.md#release-verification),
   including the full race suite. Preserve old logs and use fresh output
   paths. The combined `make release-check` has no recorded pass for this tree.
3. **Rebuild and reseal before sharing.** The verified 1,727-file archive
   `dist/pi-server-p0-20261212.tar.gz` has SHA-256
   `1e14b48df9554ec455ca35efa6f2ae1a86456d8b20f5aa165c58e8c7f1b9c80d`.
   It contains the earlier source (`bc16a0f7…`). The directory
   `dist/pi-server-p0-20261212/` was refreshed after the fixture fix
   (`e6256455…`). Both production executables were byte-identical.
   **The directory's checksums and evidence are stale.** This checkpoint
   also changes the source digest because the catalog hashes `progress.md`.
   Use `$P/snapshot.py`, `$P/smoke.py` and `$P/seal.py` as local references.
   They hardcode the staging path. Preserve the prior candidate and update
   `checks.json` only from actual results. Rebuild images for any changed
   helper. Verify extracted checksums and both images. Repeat the seven
   profiles on the frozen source using `scripts/test-worker-release.py`
   with `--kit` and `--browser /home/sal/.cache/ms-playwright/chromium-1155/chrome-linux/chrome`.
4. Keep [live qualification](docs/development/first-release-live.md) pending
   unless the user changes the scope. Local testing cannot qualify a physical
   Pi, real delivery, or production backup and recovery.

---

# Historical E2E catalog progress — paused 2026-11-23

The user requested a break and this new checkpoint, to continue the next evening.
Work is **paused, not complete**. Do not restart tests until the user resumes.

## Objective and agreed scope

Implement the complete catalog in `docs/development/e2e-test-catalog.md` (264
families across 21 areas), including deployments, workers, backup/capture,
restore, recovery, retention, monitoring, notifications and operational faults.

User decisions:

- Live Telegram/Signal accounts and native ARM/hardware cases remain manual.
- Use configurable **1 GiB** software data, **300-second capture** and
  **600-second restore** budgets. These defaults were explicitly approved.
- Preserve existing work; no commit, reset, deployment or external messaging was
  requested. There are many preexisting changes in this worktree.

A reference for every catalog family does **not** establish full E2E coverage.
Synthetic admissions, mocks, actual containers/VMs, native FFI and manual target
qualification must remain distinguished. Do not claim all possible behavior is
proven. The 48-hour endurance runner is implemented but has not run for 48 hours.

## Safe state at the pause

- Seven-profile release run was deliberately interrupted during its first
  `full` profile. Record: `dist/e2e/worker-05h8zh2z/results.json`.
  **104 assertions passed**, 24 phases completed; cancellation occurred in
  `interrupted_transfers`. Record correctly says failed/interrupted, not passed.
  All three run-owned containers and its network were removed and verified.
  Other six profiles were not started by this invocation.
- The aggregate race run was deliberately stopped in the final package,
  `internal/notification/install`. It had run about 140 minutes. Final package
  outcomes: 26 passed, relay failed earlier from host inotify exhaustion, install
  interrupted by this pause, eight packages had no tests. This is NOT an
  aggregate pass. Relay independently passed its entire race suite afterward.
- The separate prerequisite VM was stopped; its disposable 32 GiB disk,
  bootstrap store and runtime directory were removed. The prototype had reached
  baseline enrollment, **not** the new prerequisite faults. No result is claimed
  for those faults.
- Prior diagnostic realms and completed VMs were already cleaned up. No new
  host kernel limits were changed. Never use a global Podman reset.
- Root source was frozen during the interrupted release attempt. Updating this
  file changes its source digest; a future final release run must use the final
  frozen source. Do not edit source or this file during that run.

Persistent handoff directory: `dist/e2e/pause-2026-11-23/` (ignored local evidence).
It contains:

- `logs/`: copies of `/tmp/deploy-catalog-*.log`, `*.jsonl`, and replay helper;
- `prerequisite-prototype/`: the three scratch files described below;
- `deploy-prerequisites-method.txt`: just the new, unverified scenario method;
- `deploy-prerequisites-paused-records.tar`: partial VM evidence;
- `previous-progress.md`: the complete previous November 18 checkpoint;
- `git-status.txt` and `tracked-changes.patch`: snapshot aids, not a replacement
  for the worktree (the patch excludes untracked files);
- aggregate package-outcome JSON summaries.

Run directories can contain disposable private keys or tokens. Keep evidence
local; do not commit/publish directories wholesale. `/tmp` may disappear after
reboot; use the persistent copies. No changes were committed.

## Implemented in the latest work

### Catalog and release evidence

- `scripts/check-e2e-catalog.py` validates all 264 IDs, methods and Go supporting
  references; `scripts/e2e/catalog-links.json` records explicit profile limits.
  `make test-e2e-catalog` writes `dist/e2e/catalog-index.json`.
- All families now have a supporting reference or manual boundary. Manual-only
  IDs in the index: SCH-02, NOT-16, TEL-09, TEL-10, SIG-19, LED-02. This count is
  a navigation aid, not a completion percentage.
- Release driver/checker now require seven matching, cleanup-verified profiles:
  full, reporting, commands, instances, custompaths, 120-second soak, capacity.
- Python evidence tests now include capacity size/budget rejection and actual
  cancellation cleanup. Six tests passed.
- Release Make dependencies include native offline integration and actual VM
  monitor backpressure, alongside existing deployment/storage/time gates.

### New actual software boundary cases

- ENV-07: actual backup/monitor/notification unit symlinks and hardlinks refuse
  ownership adoption; preserve original bytes and existing runtime.
- ENV-05: real SSH platform inspection with explicitly injected unsupported OS,
  32-bit/unsupported architecture and root UID refuses before bootstrap.
- ENV-10: fresh setup under actual OOM, task-limit and tmpfs ENOSPC faults,
  followed by exact unchanged-intent recovery.
- INV-08: malformed and stalled actual Podman inventory responses give bounded,
  explicit partial inventory while retaining usable known-service information.
- RET-06: protection added before busy-prune retry; three independent public
  pin/prune races, with exact restoration of acknowledged protected snapshots.
- RET-12: automatic maintenance and manual pruning agree; pin, exact restore
  and repeated maintenance checks.
- ARC-12: actual archive bind-mount alias cannot acquire a second writer while
  an actual capture is blocked. Existing committed backup remains restorable.
- OPS-04: status/monitor/archive inspection stays bounded during a backpressured
  real 32 MiB SSH snapshot stream plus repeated real fdatasync writes.
- CAP-14: actual concurrent SQLite writer latency, CPU/RSS/WAL observations.
- TEL-07: production dispatcher/Telegram adapter over local TLS preserves
  Unicode, emoji, combining characters and literal markup; oversized input is
  rejected before any HTTP request. Race test passed.
- DEP-17: actual application drops its table then fails candidate startup.
  Default rollback refuses to pretend data was restored; explicit documented
  snapshot restoration allows predecessor recovery with exact rows.
- PKG-08: three actual ELF truncation offsets during SSH helper staging, plus
  lost committed source acknowledgements and unchanged-intent resume.
- WEB-07: actual RPC/browser pagination with 513 explicitly synthetic receipts
  exposes an incomplete window, avoids false queue-clear and preserves cursors.
- WEB-11: real monitor policy revision history exposed through browser.

### 1 GiB capacity/RTO gate

New `scripts/e2e/capacity.py`, `capacity` runner profile and
`make test-worker-e2e-capacity`:

- Deterministic 1 MiB BLOB rows and real index in the actual application's SQLite.
- Real capture, source SSH stopped, exact pull and independent checks of every
  BLOB, schema/index and integrity; boots the actual restored application image.
- Enforces dataset and capture/restore budgets; checks free space first.
- Cleans the fixture, restores policy and proves ordinary capture still works.
- Config knobs: `E2E_DATASET_MIB`, `E2E_CAPTURE_BUDGET_SECONDS`,
  `E2E_RESTORE_BUDGET_SECONDS` (defaults 1024/300/600).
- Passed diagnostic record:
  `dist/e2e/worker-r7jsgeo6/debug-1795387505324323249/results.json`.
  Payload 1,073,741,824 bytes; snapshot 1,075,175,424 bytes;
  capture 10.592 seconds; restore plus application startup 4.925 seconds.
  This is software fixture performance, not target hardware qualification.

### Real VM storage and monitoring

- `internal/backup/storage_vm_integration_test.go` and
  `scripts/vm-storage-driver.sh`: real archive copy to a different ext4 disk,
  custom recovery-state directory, explicit takeover advances epoch exactly
  once, preserves pins, rejects old writer, exact old/new restore. Original disk
  reconnected kernel-read-only remains historical; no false remote-fencing claim.
- Full fresh storage VM passed copied-disk cases plus missing/wrong/reconnected
  disk and all ten EIO/ENOSPC publication boundaries:
  `dist/e2e/catalog-vm-copied-disk/{results.json,run.log}`.
- `internal/monitor/backpressure_vm_integration_test.go`: 64 real HTTP probes,
  production 6 MiB outbox, 128 batches/8192 original messages; saturation stays
  explicit and blocks false recovery, actual Unix gateway drains exact original
  reports, then fresh recovery. Only admission is synthetic.
  Fresh full pass 865.45 seconds:
  `dist/e2e/catalog-monitor-backpressure/{results.json,run.log}`.

### Production fix found by tests

`internal/quadlet/templates.go`: HealthCmd now uses literal command text so
inner quotes do not acquire literal backslashes. Actual regression in
`internal/deployment/readiness_integration_test.go`: delayed readiness and
alternating flapping health must respect stable readiness or roll back exactly,
for both binary and image deployment.

Real VM deployment/Chromium/database suite passed (147.51 seconds):
`dist/e2e/catalog-readiness/{results.json,run.log}`.
Affected quadlet/deployment packages separately passed race tests after the fix.

## Verification already obtained

Logs mentioned here are also copied to `dist/e2e/pause-2026-11-23/logs/`.

| Gate | Result / evidence |
| --- | --- |
| Ordinary full Go suite | 28 tested packages passed; `deploy-catalog-full-normal-current.jsonl` |
| Aggregate Go race | 26 package passes; relay infrastructure failure and install cancelled at user pause; do not report green |
| Entire relay race retry | Passed 115.116s; `deploy-catalog-relay-race-current.jsonl` |
| Quadlet + deployment race after fix | Passed; `deploy-catalog-readiness-packages.log` |
| Tagged Go vet | Passed; `deploy-catalog-vet-final.log` |
| Python evidence tests | Six passed; `deploy-catalog-python-current.log` |
| Docs | Passed 429 links in 55 files plus public-field contract; `deploy-catalog-docs-current.log` |
| Catalog index | All 264 references/manual boundaries validate, no unmapped family |
| Native offline integration | 58 selected integration cases passed; `dist/e2e/catalog-native-integration-current/results.json` |
| Actual libsignal SDK/FFI artifact | `dist/e2e/catalog-native-relay/linux-amd64/build.json`; native contract race and actual isolated relay tests passed |
| Actual LED daemon | Multiincident/expiry passed race; `deploy-catalog-led-multiincident-2.log` |
| Telegram TLS matrices | Both adapters passed race; `deploy-catalog-telegram-tls.log` |
| Telegram Unicode/bound | Passed race; `deploy-catalog-telegram-unicode.log` |
| VM power cuts | 28 boundaries passed; `dist/e2e/catalog-vm-passed/run.log` |
| VM schedule/DST/reboot | Passed; `dist/e2e/catalog-vm-schedule/` |
| VM CPU/RAM/time | Passed; `dist/e2e/catalog-vm-resources/` |
| Independent-kernel harness | Concurrent realms + interrupted bootstrap/enrollment cleanup passed; `dist/e2e/catalog-vm-harness/` |
| Commands profile | Clean 19-variant pass; `dist/e2e/worker-sa_fim80/results.json` |
| Seven-profile final gate | Interrupted at user pause; must rerun after final changes |

Additional successful diagnostic records in removed realm `worker-r7jsgeo6`:

- `debug-1795386860261462949`: partial inventory failures.
- `debug-1795386930292107737`: pin-before-prune retry passed; later unrelated
  replay-label collision was corrected.
- `debug-1795387005447480489`: real pin/prune concurrency, platform and resource
  boundaries passed after repeatable unique restore labels were fixed.
- `debug-1795387151262394365`: real I/O-pressure inspection and stream/deployment.
- `debug-1795387346909345004`: archive alias writer exclusion and capture kill.
- `debug-1795387505324323249`: 1 GiB capacity/restore budgets.

Some historical/debug runs intentionally failed overall because source changed
mid-run or a later fixture failed. Their successful assertions are supporting
variant evidence only. Do not present them as clean release runs.

Signal uses the pinned libsignal implementation for the native gate. Names and
historical compatibility tests containing `signal-cli` do not prove that the
current native gate runs signal-cli. Live provider behavior remains manual.

## Unfinished prototype: actual Linux prerequisite variants

Original scratch copy: `/tmp/deploy-catalog-prerequisite-audit`.
Its `.git` is a symlink to the root repo for **read-only** source enumeration.
Never run git mutations there. The VM guest initializes its own separate git.
The scratch copy was used to avoid changing the frozen release candidate.

Persistent prototype files are in the handoff directory. They are **not merged
into root source** and **not validated**. The new method is
`CatalogScenarios.kernel_prerequisite_refusals`; scratch runner adds a
`prerequisites` profile; scratch VM driver runs that profile instead of the
concurrent harness.

Intended cases on fresh app2, with exact runtime image preloaded:

1. Remove only podman/1000 subordinate UID mappings; actual public apply refuses.
2. Same for subordinate GID mappings. `podman system migrate` removes cached
   user namespace before each test and repair.
3. Owned sshd drop-in `RestrictNamespaces=~user`; actual SSH `unshare` must fail,
   then public setup refuses. Restore drop-in and sshd afterward.
4. Actual `user@1000.service` `Delegate=no`, restart manager; setup must refuse.
5. Repair all prerequisites, resume retained setup identity, real capture and
   exact restore, then uninstall the extra worker.

Important audit issue: catalog ENV-02 asks for specific preflight refusal before
partial enrollment. `workerHostPreflight` in
`internal/backup/worker_setup_host.go` checks cgroup v2, linger, manager, tools and
storage, but not subordinate maps, userns or delegation. A later actual Podman
self-test may safely leave resumable setup and source grants. The draft accepts
that recoverable staging, so it does **not yet satisfy the stronger catalog
wording**. Determine actual behavior, then fix any real product gap rather than
weakening the oracle. Also verify `Delegate=no` really removes usable delegation;
residual ownership or existing namespace state must not make the fault vacuous.
Cgroup-v2 absence itself was considered but not added to this prototype.

The paused VM had reached baseline worker capture only. Its host log is
`logs/deploy-catalog-prerequisites-vm.log`; partial guest records are archived.
Do not assume any of the five new cases passed.

## Remaining catalog work to audit honestly

- ENV-02 prototype above, including specific preflight behavior.
- ENV-08: full fresh-enrollment host-mutation interruption matrix. Existing Go
  SIGKILL tests and real lost-ack scenarios do not cover every fresh mutation.
- PKG-06: actual container helper upgrade with queued work and interrupted
  activation. Strong existing CLI/SSH fixture in
  `internal/workerctl/cli_command_helper_test.go::testSharedCommandHelperCLI`
  preserves completed/pending command ledgers across two actual ELF changes,
  but its manager/image qualification is synthetic. Proposed actual variant:
  append a harmless ELF trailer, build a matching OCI helper layer, use public
  `artifacts.helper/helper_sha256/image`, retain real queued reports/commands,
  interrupt source acknowledgement, resume and assert identities/results and
  eventual exact delivery. No new implementation written yet.
- REC-09: mixed recovered catalog/control/payloads from genuinely different
  archives or generations. Existing foreign-checkpoint and stale-control tests
  are partial. Proposed actual test uses independently enrolled app2 archive
  and main archive, detached copies, public recovery refusal, unchanged bytes
  and exact unaffected historical restore. No new implementation written yet.
- NOT-09: prolonged-outage reminder/daily-period matrix still relies on synthetic
  clock variants; check requirements against actual scheduler/VM evidence.
- Universal graceful-stop/SIGKILL/VM checkpoint matrix is not complete merely
  because 28 real VM boundaries and many fixture crashes passed.
- Review every supporting-file-only mapping for required profile/variant gaps;
  do not use `--require-mapped` as a coverage completion gate.
- Final same-source seven-profile release gate, remaining install race suite,
  and any checks required by subsequent changes.
- Manual live providers/native ARM/hardware and full-duration endurance remain
  explicit, never silently counted as automated passes.

## Resume procedure

1. Read this file, current worktree status, catalog and handoff evidence. Preserve
   unrelated edits. No subagents unless user or applicable instructions request
   delegation; current instructions prohibit proactive agent spawning.
2. Work on the unfinished prototype/gaps before freezing source again. Preserve
   only intended prototype changes when merging; the saved full files are older
   snapshots and must not overwrite intervening root edits wholesale.
3. Run host realms sequentially: overlapping host systemd containers exhausted
   the host per-user inotify allowance (fsnotify EMFILE). Use an independent VM
   kernel for concurrency tests; never raise developer host kernel limits.
4. After implementation, run appropriate targeted checks, docs and catalog
   checks. Finish documentation/progress edits before the final evidence run.
5. Freeze source, run seven-profile gate and inspect all cleanup/source/artifact
   identities. A new source edit invalidates the source-equality check.

Useful commands (not started during the pause):

```bash
make test-e2e-catalog
make docs-check
python3 -m unittest discover -s scripts/e2e -p 'test_*.py'

# Final sequential seven-profile run; do not edit source while running.
python3 scripts/test-worker-release.py \
  --browser /snap/bin/chromium --kit dist/first-release-final

# Independently finish the cancelled final race package.
GOMAXPROCS=4 DEPLOY_LED_FIXTURE=/home/sal/code/pi-status-led \
  go test -race -json -count=1 -timeout=180m ./internal/notification/install

# Configurable capacity gate, using the approved defaults.
make test-worker-e2e-capacity
```

For the scratch prerequisite VM (reconstruct scratch from current source and
apply the intended prototype first; kit exists in the root repo):

```bash
DEPLOY_TEST_VM_HARNESS=1 DEPLOY_TEST_VM_SCHEDULE=1 \
DEPLOY_E2E_VM_KIT=/home/sal/code/deploy/dist/first-release-final \
TMPDIR=/home/sal/code/deploy/dist/e2e/vm-work \
  bash scripts/test-deploy-vm-crash.sh
```

That command must run from the intentionally modified scratch tree to select
its prerequisite driver. The ordinary root HARNESS driver tests concurrency.
The previous attempt used KEEP_FAILED_ENVIRONMENT for diagnosis; it was fully
removed at this pause. No need to retain a large VM disk unless debugging.

Some tools need approved unsandboxed execution for Go cache, rootless Podman,
QEMU and loopback access. Prior authorized runs used escalation. Do not expose
secret file contents or send any messages externally.
