# Validation record

This page preserves the latest useful verification boundary from the retired
progress journals. It is not a continuously running test report. Current work is
tracked in the [roadmap](../roadmap.md).

## README, examples and grouped CLI help (2026-11-18)

The README and getting-started guide now share the supported Pi/two-server
Signal/backup/monitoring example and the web workflow. The worker example index
separates the minimal guided inventory from the annotated reference and optional
preview profiles. Documentation sample tests parse both example files and both
copyable inventories through the real configuration loader, checking defaults,
no implicit pruning and the real shared gateway relationship.

The root help groups tasks, worker help lists operations in workflow order, and
specialist forms remain available under `deploy help advanced`. Actual CLI tests
verify every help topic without an inventory or external commands. Web help now
exits successfully. The two named sample/CLI checks are mandatory in the updated
38-scenario core/race auditor.

Final CLI/config/web regular checks pass, together with CLI/config race checks
and combined setup/web help regression race (1.368s). Both exact rebuilt packaged
operating workflows pass regular (83.342s). Actual binary smoke checks exercise
all help topics, both YAML validations and both guided previews with
`PATH=/nonexistent`; no SSH/provider/external command is needed. Fourteen auditor
and nine packaging tests, module-wide vet and documentation/example links
pass. Matching helpers/operators and offline images are rebuilt; clean-store
loads, absent-digest refusal, the amd64 runtime/ownership probe (cgroups disabled)
and read-only/corrupted-artifact verification pass.

The preceding dashboard archive remains unchanged under
`dist/workspaces/pi-server-before-doc-polish-20261118/`, SHA256
`218bdf9b86974d9cd65053a77b46fcc0166bbbc8a519b6dfdabf43cab9b576fe`.

Evidence is under `dist/workspaces/docs-cli-polish-20261118/`. Exact current
artifacts and scoped checks versus retained baseline are in the kit's
`EVIDENCE.json`. Web assets and native Signal artifacts are unchanged; browser
and SDK/FFI evidence is reused. Real Pi/provider/source-impact/reboot/restore
qualification and prior unpassed extended stress remain separate.

## Read-only web overview (2026-11-18)

The matching kit includes the Pi-local read-only dashboard. Its UI and projection
reuse existing domain inspection and introduce no persisted worker format or web
configuration authority. Five additional regression scenarios are mandatory in
the core/race auditor. Evidence is under `dist/workspaces/worker-web-20261118/`;
the sealed kit's `EVIDENCE.json` distinguishes current checks and baseline reuse.

Actual Chromium DOM checks pass at desktop/mobile sizes: no horizontal page
overflow at 390px, no script interpretation of record text, no filled meter for
missing values, and no green current state from stale/future/disconnected evidence.
Viewport screenshots use synthetic fixtures only. A full-page screenshot showed
a headless compositor capture artifact; stable viewport captures were checked
instead. No browser result supplies real Pi/provider/restore qualification.

Final regular web/monitor/config/CLI tests pass, together with all coordinator
non-CLI tests (50.619s), backup overview/status race checks (1.182s), final web
HTTP/cache race checks (1.019s) and final web/setup/monitor controller race checks
(2.140s). The unchanged monitor package's race result was cached; earlier complete
monitor race evidence remains in the retained baseline. Module-wide vet, fourteen
auditor tests, packaging tests and documentation/reference checks pass.
Both rebuilt images load/resolve in a fresh offline store and refuse absent
digests. The native amd64 runtime/ownership probe passes with cgroups disabled;
read-only kit verification and corrupt ARM64 artifact refusal pass.

Both exact packaged operating workflows pass under race (186.736s), including
the real combined web projection while the monitor writer lease is held, unchanged
monitor control/receipt cursor, private-input exclusion, source retirement and
interrupted public uninstall recovery. The core/race audits require 36 named
scenarios; passing inputs combine retained baseline coverage with the current
scoped checks. Other old CLI and installer/runtime/native SDK matrices were not
freshly rerun for this addition.

| Overview candidate artifact | SHA256 / OCI manifest digest |
| --- | --- |
| amd64 helper/operator | `961a8010f63175216c2c1d4f92dff2b5a4b8219cb4891704ed6242eeec449f34` |
| amd64 backup image | `276b3eea65eed7c055be161861346fceb0613af383b99c2f1b3feb1fffc5d19b` |
| arm64 helper/operator | `ab8d3861d70adf1d2c44be45278185aa389e1cc0001e0ff630d5e4a292946fda` |
| arm64 backup image | `6c1db5ae45c5cf7864b7327bea61c7f8dc50798d418b287f07b84d56008599d4` |

The prior candidate is retained unchanged under
`dist/workspaces/pi-server-before-web-20261118/`, archive SHA256
`dde95ac5e359154b85475c2aed81a4e0d38d6efe049476f95dfcbea9c6e3bbe1`.
Native Signal artifacts and frozen backup runtime layers are reused unchanged.

## Second monitoring review fixes (2026-11-18)

Concurrent inspection, guided monitoring resume and interrupted public uninstall
are fixed. Runtime validation now leaves the caller's nested maps unchanged;
this was exposed by the new inspection race test. Its original failed stream is
retained as `monitor-validation-race-found.jsonl` in
`dist/workspaces/monitor-ux-fixes-20261118/`; it is not passing gate evidence.
Five new named regressions are mandatory, alongside the previous nine monitoring
review regressions. The kit's `EVIDENCE.json` identifies exact final source,
artifacts, passing follow-ups and retained baseline coverage. Real Pi/provider,
manager/cgroup/reboot/source-impact/restore tests remain operator gates. Previous
extended stress deadline failures remain unpassed.

Final-source monitor regular/race checks pass (3.542s / 47.993s), as do the
complete coordinator non-CLI regular suite (61.548s) and final monitoring/setup
controller race follow-up (2.311s). The complete coordinator non-CLI race run
passes (393.255s); it began before the immutable-validation correction, which is
covered by the final monitor/controller follow-ups. Module-wide vet, thirteen auditor tests, nine
image-kit tests and documentation/reference checks pass. Both exported images
load and resolve in a clean offline store; absent digests are refused. The native
amd64 runtime/ownership probe passes with cgroups disabled. The complete read-only
kit verifies without writes and rejects an altered ARM64 Signal artifact.

Both exact packaged operating CLI workflows pass under race (186.703s),
including public/local inspection while the writer lease is held, source-key
retirement, inventory-alias removal, injected manager-reload failure after unit
deletion, public uninstall recovery and repeated uninstall. The initial assertion
failure retained an old decoded map; `packaged-uninstall-assertion-found.jsonl`
retains that failed attempt, followed by the passing corrected fixture with all
original deadlines. The core/race auditor requires 31 named scenarios, including
all fourteen monitoring review regressions. Passing gate inputs combine the
retained baseline with these scoped follow-ups; old installer/runtime/native SDK
and the other old CLI cases were not freshly rerun for this fix.

| Current artifact | SHA256 / OCI manifest digest |
| --- | --- |
| amd64 helper/operator | `076e75488b26dff3ab44e503510c3b84e070d1d628ad8f77ac9d3c3758ac19c6` |
| ARM64 helper/operator | `9258cacc1a6dd8d29dd258a9d62e1cb2f2bf65220ac87e56d7b3dfe40af97351` |
| amd64 backup image | `a3189ee14bdf206ed102da456352df0bae41457828361591f6020f339841f0b7` |
| ARM64 backup image | `88c9f24c7a8fb6acd10db929cd754c3182e0d5dd9fd3de499a33d4d2c4047677` |

Native Signal artifacts and frozen backup runtime layers are reused unchanged.
The preceding candidate archive remains unchanged under
`dist/workspaces/pi-server-before-ux-fixes-20261118/`, SHA256
`59a71c008c7852be0a63f029daf7c255f42606d73265d90e31d9c5e689c8528b`.

## Critical monitoring review fixes (2026-11-18)

The four reproduced findings are fixed: saturated-outbox recovery, guarded expiry
versus status freshness, completed source retirement and physical history byte
limits. The rebuilt `dist/pi-server-candidate/` supersedes the held 2026-11-17 kit.
See [the handoff](pi-server-handoff.md) and `EVIDENCE.json` for exact current source,
artifact identities, baseline reuse and final checks.

Evidence: `dist/workspaces/monitor-review-fixes-20261118/`.

- `monitor-final-race.jsonl` / `monitor-config-cli-regular.jsonl`: all monitor
  regressions pass, including active/paused saturated queues, preserved replay
  identities, missing/stale qualification evidence, record-byte saturation,
  five-minute recovery/report horizons, expired recovery catch-up and populated
  SQLite shrink/cancellation. Monitor regular/race: 2.893s / 43.419s.
- `coordinator-final-regular.jsonl`: complete final-source non-CLI coordinator
  coverage passes (59.711s). `coordinator-race.jsonl` passes the full non-CLI race
  suite (344.969s); `monitor-controller-final-race.jsonl` covers final proof
  inspection and rounded fractional freshness bounds (1.793s).
- `operating-cli.jsonl`: both extended workflows pass regular (79.004s).
  `packaged-operating-cli-race.jsonl`: both exact final packaged workflows pass
  race (196.982s), including source retirement, removing its inventory alias,
  subsequent apply and repeated uninstall. Providers/managers remain fixtures.
- Nine named review regressions are mandatory in the updated core/race auditor.
  Thirteen auditor and nine packaging tests pass, together with full-module vet
  and documentation/reference checks. Gate evidence combines the retained
  passing baseline with scoped follow-ups; it does not claim a fresh rerun of all
  old CLI, installer/runtime or native SDK tests. Prior extended stress deadline
  failures remain unpassed.
- Matching static helpers/operators and offline images are rebuilt; native Signal
  artifacts and backup runtime layers remain byte-identical. Fresh-store offline
  loading, absent-digest refusal, the actual amd64 validator/sandbox/ownership
  probe, and read-only/corrupted-artifact verification pass. Probe cgroups remain
  disabled; native Pi and actual user-manager qualification are still pending.

| Artifact | SHA256 / OCI manifest digest |
| --- | --- |
| amd64 helper/operator | `cad5a5dfbcc697d12df79ef48d37ba43314728cb9a1d1005769b187f5657cec2` |
| ARM64 helper/operator | `87edd5394015f582979d9635d11e63806d073f799e98ea0da659aac0c997f9bd` |
| amd64 backup image | `01c9bb078222b3e15f73d7a6a0e323d90bb4d4d631f67b1843909d18cdc4a113` |
| ARM64 backup image | `093df4af1fc1ffa5e591835c38b677ab100dd582fc98624e5e8bcea432756d37` |

The previous archive remains unchanged under
`dist/workspaces/pi-server-before-review-fixes-20261118/` with SHA256
`abd5325fb77fee850a34007c4693e571c19e9c30eacaecb142729be22e78d4d5`.
All actual Pi/provider/production-source/reboot/restore observations remain
operator-owned through [the live checklist](first-release-live.md).

## Pi/server workflow verification (2026-11-17)

The selected [Signal/monitoring workflow](../plans/signal-monitoring.md) is
implemented and packaged in `dist/pi-server-candidate/` and its `.tar.gz`.
Follow [the handoff](pi-server-handoff.md) and retain the adjacent archive
checksum, internal `SHA256SUMS`, `SOURCE-INVENTORY.json` and `EVIDENCE.json`.
Earlier frozen candidates remain unchanged and do not contain this workflow.

Evidence under `dist/workspaces/signal-monitoring-evidence/` includes:

- Complete regular coverage, assembled from complete package/batch invocations.
  All 43 compiled CLI workflows pass; the current-source coordinator inventory
  audit requires every test to finish. The original monolithic attempts reached
  their total package limit and remain retained.
- Bounded release race: 17 mandatory results; installer/runtime race: 55/50 named
  cases; native fixed-profile recovery: all three required cases. The complete
  final-source coordinator follow-up passes regular/race (59.895s / 393.497s).
- `packaged-runtime-cli.log`: both exact packaged monitoring workflows pass
  under race (141.445s), including failed phone discovery correction without a
  new link, private self setup, shared-contract refusal, actual fixture-host
  samples/history, explicit activation, relink/requalification and repeated
  source key revocation. Synthetic providers cannot supply live qualification.
- `native-race.log`, `arm64-emulated-results.json`, `native-abi.json`: native amd64
  SDK/adapter race and FFI pass; ARM64 cross builds and offline emulated SDK,
  adapter and FFI pass. Native artifacts require glibc 2.39+ and recorded runtime
  libraries. Emulation does not qualify a real Pi.
- `image-build.json`, `image-load.json`, `validator-runtime-profile.json`:
  matching helpers over frozen runtime layers, both platform images loaded into
  a new private store and resolved offline, missing digests refused; actual amd64
  SQLite validator/sandbox/SSH/ownership probe passes. Cgroups were disabled for
  this probe; it does not qualify an actual user manager or native ARM64.
- `portable-checks.json`: actual read-only kit verification does not mutate files;
  corrupted ARM64 Signal artifact is refused. Vet, docs/reference, nine image-kit,
  twelve gate-auditor and six native-build script tests pass.
- `final-software-inputs.json`, `final-setup-boundary-files.json`, final coverage
  and gate audits identify follow-ups and actual passing streams. The source
  snapshot includes immutable unpublished-recipient correction receipts and the
  explicit multi-producer gateway migration boundary. All previous candidate
  archive digests are independently rechecked.

| Artifact | SHA256 / OCI manifest digest |
| --- | --- |
| amd64 helper/operator | `e6e742d43c4e40c5cc6237103c1d00a86078116747aaa4d1aeb4be5ad367b0f4` |
| ARM64 helper/operator | `7404c2bedeb10aee8f78668c1f2d204512c5623a9438e6f28ca6e1535d29dcd8` |
| amd64 backup image | `3e334dcfb284cc6cf53407d4d64b673a110e67e8e3cd5bd2370022d9c0053371` |
| ARM64 backup image | `cc12cb2505de33bb25e7baaa05063ec3f4916e5145d3ddda62aa55df7953302f` |

Extended whole-package command/recovery race and repeated/mixed recovery stress
attempts hit deadlines and remain unpassed. Their original streams accompany the
bounded release gate; they are not relabeled as passing. A native recovery fixture
uses a five-minute context after its original two-minute attempt failed under
concurrent race load. Production deadlines are unchanged. The regular coverage
runner keeps every test and partitions long CLI work; the final scheduling
follow-up uses four fixtures after the other heavy suites finish.

Native Pi startup/ABI, real linking/discovery/relink/message visibility, actual
manager/cgroups/mount/reboot, source load, independent worker heartbeat and isolated
application restores remain with the operator through the
[live checklist](first-release-live.md). No production host or live provider was
contacted; no commit/publication or subagents.

## Guided operator setup: 2026-11-17

The [guided entry point](../workers/setup.md) adds combined setup/check/configure/
status to the operator CLI, reusing the existing worker lifecycle. It adds no new
persisted installation format. Missing-input questions default to hidden entry;
Signal ACI validation happens before staging that new destination. Retention
remains an explicit choice, and qualification is never inferred from setup.

Evidence is under `dist/workspaces/worker-ux-evidence/`:

- `regular-final.log`: all coordinator tests excluding `^TestWorkerCLI` pass (51.946s),
  together with the complete root CLI suite (1.014s). The new tests cover offline
  and unattended behavior, one-result JSON, aggregate read-only prerequisite
  checks, cancellation, private values, explicit send/run/activation, unknown
  outcomes, pending qualification, retention conflicts/read-only edits and the
  unchanged ordinary target-facts representation. The final guard rejects an
  independent worker pair before prompts, file edits or SSH.
- `native-cli.log`: the selected compiled native Telegram/shared-backup/Signal-only
  workflows pass (320.459s). The actual terminal guide inspects the native
  gateway's canonical status without restart or identity replacement. Test SSH,
  manager and providers are fixtures; no actual production host is used.
- `focused-race-final.log`: new guide/configuration/qualification cases and actual CLI
  dispatch pass with Go race instrumentation (1.359s / 2.655s).
- `packaged-runtime-cli.log`: a second actual CLI/terminal fixture passes against
  the exact previous packaged worker helper (33.910s). The retained overlay only
  selects that fixture executable; production code is unchanged. This verifies
  the operator update can retain existing runtime pins.
- `launcher-cli.log`: the kit's architecture launcher forwards arguments and
  supports symlink invocation. `vet.log`, `docs.log` and `image-kit-tests.log`
  record full-module vet, documentation/reference and nine packaging tests.
- `kit-preparation.json`: both new static operator builds and launcher, plus the
  byte-identical preceding preview catalog/runtime artifacts. The new kit keeps
  operator source separately from the exact original runtime source/evidence.

Candidate: `dist/worker-setup-candidate/` and `.tar.gz`; use its `./deploy` launcher.
The old Signal preview and frozen Telegram archives remain unchanged. Per-file
checksums, source identity and archive verification accompany the handoff. This
is scoped UX verification, not a rerun of the full module, all 41 compiled CLI
workflows, audited core race matrix or extended preview stress. Pi/provider,
actual manager/cgroup, resource, reboot and application restore checks remain
the operator's [live gate](first-release-live.md).

## Matching Signal preview candidate: 2026-11-17

`dist/signal-preview-candidate/` and its `.tar.gz` contain both architectures'
matching helpers, backup images and previously tested native Signal binaries.
The [handoff](signal-preview-handoff.md) provides offline checks and the operator's
remaining setup/live sequence. The earlier frozen Telegram kit is unchanged.

Images add the new helper to the exact frozen runtime layers; no runtime package
update or network build step occurred. Architecture-specific repository names
avoid a collision found when an initial shared-name archive import hid the other
architecture's reference. That attempt is diagnostic, not passing evidence.

| Artifact | SHA256 / OCI manifest digest |
| --- | --- |
| amd64 helper | `42ad0aee87402e3117ca9cc4413fd2c0c2b8786dc862b54589424ddd1d5d6890` |
| ARM64 helper | `0814f9f0d6fd6cf786201b625a0d3c69d39b2ac2800616599fb289815b943073` |
| amd64 backup image | `6ad1633aa68804e0bbf28f16beeb43085dcc25303c37bc74e3e21a27ed68fb9a` |
| ARM64 backup image | `8705a23d949ef216b1b0fd825328102dab418ffe1c3cd2aab3fc1e5033fb4a40` |

Evidence is under `dist/workspaces/signal-preview-candidate-evidence/`:

- `image-build.json` and `images-build.log`: exact parent/archive identities,
  offline build commands and final image identities.
- `image-load.json` and `image-checks.log`: both corrected archives load into a
  new private store and resolve with networking disabled under the installer's
  missing-image policy; absent digests are refused.
- `validator-runtime-profile.json`: the final native amd64 image passes the
  isolated SQLite validator, dropped-capability/no-new-privileges/read-only
  profile, SSH user lookup and unchanged host ownership checks. Cgroups were
  disabled for the probe; actual manager/cgroups and native Pi remain unqualified.
- `helper-equivalence.json`: reproducible builds omit build-ID notes, while all
  other allocated sections match the previously tested development executables.
- `image-kit-tests.log`: nine tests pass. The verifier now checks declared
  Signal/LED artifacts before export or verification, rejecting changed, missing,
  symlinked, nonregular, empty/oversized and escaping inputs. Existing image/layer,
  mixed-helper and read-only checks remain.
- `bundle-tests.log` and `docs.log`: bundle/native artifact and documentation/
  generated-reference checks pass. Real copied-kit read-only verification and
  artifact-corruption refusal are recorded with the handoff evidence.

Current Go/module/native source inputs match the earlier full regular and focused
race evidence. Only packaging verification and documentation changed in this
step; no new full regular, audited core-race or whole-module stress pass is claimed.
The kit's source inventory, included evidence and checksums identify the final
boundary. Native Signal artifacts retain the hashes recorded below. All live
provider, native ARM64/resource, reboot and application restore results remain
pending in [the live checklist](first-release-live.md).

## Native libsignal preview: 2026-11-15

Fresh Signal setup selects the isolated Go/CGO transport described in
[the native design](../design/signal-native.md). It pins signal-go revision
`bd22346d07782a5adaee8ffb79f54c043200532f` and matching prebuilt Rust libsignal
0.96.4 archives. Source/library checksums are mandatory, including cached inputs.
The ordinary Deploy module has no new dependency and both helper architectures
still build with CGO=0.

Both native binaries build with a non-executable stack and a measured glibc 2.39
floor. The final binaries pass the real relay's config-prefixed version probe and
an offline FFI key round trip; ARM64 execution used QEMU plus a target sysroot and
is diagnostic only. Build manifests retain executable/overlay digests and dynamic
dependencies. No real Signal account was linked and no live send was made.

| Artifact | SHA256 |
| --- | --- |
| `dist/signal-native/linux-amd64/deploy-signal-native` | `7808f923581a88c15b1f18aa4b6c5a60f9ef670f9600dab3996608bf157fb79d` |
| `dist/signal-native/linux-arm64/deploy-signal-native` | `5bccfd79e5dbbe843f4ccb658edd1859bc1d60454260e4a9f4f0bc2bc68a729d` |

Checks/logs under `dist/signal-native/`:

- `final-sdk-race-amd64.log`: offline SDK FFI, SQLite, mock chat/provisioning/send,
  prekey maintenance and adapter tests pass with Go race instrumentation; adapter
  vet also passes. Version/command grammar, concurrent leases, private files,
  symlink/hardlink damage, missing keys, foreign state versions, cancelled/wrong
  accounts, uncertain single sends and interrupted linking are covered.
- `core-focused-race.log`: account, relay, fresh installer and coordinator setup
  race cases pass, including ACI destination refusal before linking.
- `core-vet.log`: full ordinary-module vet passes. Both static helper builds,
  documentation links/reference consistency and final diff whitespace pass.
- `final-executable-probes.json` and `build-input-rejection-probes.json`: exact
  final binary hashes/FFI/version probes and offline refusal of missing, tampered
  or symlinked cached build inputs.
- `build-input-tests.log`: six offline build-input regressions pass; tampered
  downloads never become installable inputs and cached corruption is refused
  without replacement or network fallback. `make test-signal-native` includes them.
- `arm64-cortex-a72-ffi.log`: the SDK's complete FFI test binary passes under
  QEMU's Cortex-A72 CPU model, including prekey/session encryption/decryption,
  signatures and Kyber. The first manual invocation used the wrong working
  directory and could not find its backup fixture; that diagnostic is retained
  separately. This is emulated crypto coverage, not native Pi qualification.
- `arm64-cortex-a72-adapter.log`: the adapter's complete offline suite also passes
  under that CPU model, including SQLite persistence and interrupted linking.
- `core-regular.log`: full regular regression passes with the explicit 60-minute
  package budget, including the complete installer package (2133.308s) and
  compiled worker CLI package (2933.867s).

An initial focused run could not open local Unix sockets in the restricted
sandbox; the socket-enabled focused/race checks pass. An earlier standalone full
installer run hit Go's default cumulative 10-minute package timeout; its
`notification-tests.log` remains diagnostic and is not a pass. The final ordinary
suite uses the repository's explicit longer package budget.

The frozen `dist/first-release-final.tar.gz` still matches its original checksum.
It is the earlier Telegram candidate, not this new Signal preview. Development
helpers under `dist/signal-native/helpers/` do not constitute a rebuilt matching
backup image kit. Native Pi ABI/resource behavior and actual Signal linking,
recipient visibility, receive upkeep, outages and reboot remain in FR-L12.

## Critical-review fixes: 2026-11-14

The replacement candidate passed full regular/vet and the existing core race
matrix on frozen Go source. The audit now requires 15 core roots, including the
preloaded-image setup and real Quadlet generator regressions. All 55 installer,
50 runtime and three offline native-helper recovery cases passed their audits;
all 41 compiled CLI scenarios passed in regular and race runs. Valid Go cache
results were reused where applicable. Regular results: 8041 passing test
events/83 recorded skips; core package race: 3897 passes/39 skips.

Setup uses the missing-image policy for exact preloads. Real network-isolated
Podman checks pass for both architectures while absent digests still fail. OCI
verification requires the effective embedded executable to match its catalog
helper; both real mixed-build pairs are refused. Read-only shared verification
succeeds without writing. Eight packaging tests and twelve gate-audit tests pass.

Actual image probing also found a nested-validator UID/proc defect. Setup/capture
now preserve the worker's nonzero UID/GID with keep-id and a proc-only mask
exception, retaining all dropped capabilities, no new privileges and a read-only
root. The native amd64 image passes isolated SQLite validation, SSH user lookup
and unchanged host file ownership. Other containers receive no proc exception.
Probe cgroups were disabled; the actual user manager and cgroups remain unqualified.

Both helpers/images were rebuilt, matched and loaded by catalog digest in a fresh
private store. ARM64 helper/tool execution was emulated; its nested validator
failed namespace creation and is diagnostic only. Native ARM64 validation remains
mandatory in [FR-L01](first-release-live.md). No live qualification is claimed.

Candidate: `dist/first-release-final/` and `dist/first-release-final.tar.gz`.
Evidence: `dist/workspaces/first-release-review-fixes-evidence/`, including the
frozen source, complete result logs/audits, retained failed probes, source/patch
inventory and artifact checksums. The implementation patch reconstructs every
inventoried source file from its recorded base. The previous reviewed candidate
is preserved in `dist/first-release-before-review-fixes/`; intermediate stopped
runs and the failed emulation probe are not passing gate evidence.
A concurrent broad-race attempt also failed LED-output and Signal-only preview
workflows; three focused LED and one complete focused Signal diagnostic run
passed without reproducing them. Their original cause remains unconfirmed. The
failed attempt is retained, and no concurrent-stress pass or production fix for
those intermittent failures is claimed. The final mandatory race gate ran after
the regular gate.

## Consolidation baseline: 2026-11-14

The [narrowed release scope](../plans/first-release.md) has completed its software
consolidation and packaging gate. [Live observations](first-release-live.md)
remain pending and will be performed by the operator.

| Check | Final result / boundary |
| --- | --- |
| Regular and vet | Full module passed, including all 41 compiled CLI scenarios; mandatory core result audit passed |
| Core race | Full other packages plus 55 installer/50 runtime cases passed; required-result audits reject missing/skipped cases; all 41 CLI scenarios passed |
| Extended race | Whole-module installer/runtime preview stress deliberately stopped; incomplete, not a pass |
| Fixed recovery | Three tagged native-helper fixtures passed under race, using synthetic managers/observations; required-result audit passed |
| Transition regressions | Durable phase retries, changed input, missing history/canonical drift, original ownership and separate qualification covered; the three continuation scenarios passed (361.169s) |
| Packaging | Both static helpers and pinned images built; exact helper hashes, OCI manifest/config/layer/archive hashes, empty-store loading and native/emulated image smoke checks passed |
| Documentation/tools | Local links/reference, image corruption checks and twelve gate-audit cases passed |
| External observations | Pending: live providers, actual rootless user manager/host, native ARM64, physical LEDs and real application restore |

The broad regular run exposed a staged producer classification and an equivalent
backup-only continuation failure; both were fixed and final regressions passed.
The expanded package budget is 60 minutes. The race fixture's old eight-minute
child limit was insufficient; test budgets changed to 15/16 minutes. A later run
exposed initial-service journal replacement between open and fstat. Bounded
fresh-path JSON read retries repeat all checks without changing direct opens/locks.
The deterministic regression covers replacement, hardlinks, permissions, bounded
failure and mutating-open rejection.
Full regular/vet and the audited core race matrix include that fix. The original
whole-module stress run was stopped in deferred installer/runtime preview tests;
it is not a passing race gate. Core profiles and exact commands are explicit in
`scripts/check-first-release-results.py` and `software-gate.json`.
Initial failures, restricted environments and superseded attempts are diagnostic
evidence, not passing gates.

Baseline candidate: `dist/first-release-before-review-fixes/`. Evidence:
`dist/workspaces/first-release-consolidation-evidence/`, including final JSON
results, skip inventory, software-gate record, source/artifact hashes and patch.
Earlier `dist/first-release/`, `dist/first-release-before-startup-fix/` and
`dist/first-release-before-json-read-fix/` candidates are superseded. Final
source/artifacts include the startup read fix.

## Original implementation baseline

The original implementation recorded 84/84 software criteria: deployment 10,
backup 43, notification 16 and interactive commands 15. See the
[acceptance criteria](acceptance.md) for the original contracts and evidence
families. This historical count excludes unperformed live observations and does
not measure the later YAML usability milestone.

Some specialist lifecycle APIs are implemented even though their short YAML
coordination remains unfinished. Do not infer short-command availability from
the original software count.

## Latest usability checkpoint: 2026-11-07

Initial Telegram read commands, coordinated receiver/admission setup and command
processing through the backup report timer were verified as follows:

| Check | Recorded result and scope |
| --- | --- |
| Full regular `make test` and vet | Passed on the integrated command code. Predates the final missing-bot-name prompt correction and extra coordinator process-death test. |
| Final focused tests | Passed after those additions: coordinator SIGKILL, guided input, enrollment and generated field reference. |
| Final actual CLI fixture | Passed in an offline namespace, covering missing-input behavior and real helper enrollment plus unchanged apply/resume/status/plan. No live provider admission was exercised. |
| Final repository vet | Passed after the final code additions. |
| Helper bundle | Static amd64/ARM64 helpers built. Backup/relay images and native Signal inputs were absent from this partial catalog. |
| Broad race gate | Deferred until usability implementation and regular checks are complete. No final usability race pass is claimed. |
| Live provider/hardware/host qualification | Pending; the operator will perform these checks separately. |

Original local logs (temporary paths, not portable repository artifacts):

```text
/tmp/deploy-usability-command-short-regular.log
/tmp/deploy-usability-command-final-focused.log
/tmp/deploy-usability-command-final-native.log
/tmp/deploy-usability-command-final-vet.log
/tmp/deploy-usability-command-final-bundle.log
```

Frozen local source checkpoint: `dist/checkpoints/usability-read-commands-20261107`
(1,295 files). Adjacent manifest SHA256:

```text
8244ea3613d27394f72833ad0ff56c819600550fe2a44d4c27bd99d93f42a5fa
```

The checkpoint includes the final prompt fix and process-death fixture. The full
regular run followed by the final focused/CLI/vet checks is the evidence scope;
a separate full run from the frozen copy is not claimed. Local checkpoints also
retain the old implementation journals. They are not required to read these docs
and should not be edited during new work.

## Ordinary YAML workflow step: initial incident commands

Regular focused receiver/coordinator tests cover read and mutation modes, lost
replies, SIGKILL at command coordination boundaries, helper compatibility, stale
incident revisions and idempotent scheduled execution. The actual compiled CLI
passed both enrollment modes in an offline namespace, including unchanged
apply/resume/status/plan and refusal to stage a receiver without qualification.
Logs: `/tmp/deploy-yaml-incident-focused.log` and
`/tmp/deploy-yaml-incident-native.log`. No live provider observation is implied.
Full regular `make test` (all packages and vet) passed; log:
`/tmp/deploy-yaml-incident-regular.log`. The final status wording correction was
checked separately with focused tests and both actual CLI enrollment fixtures
(`/tmp/deploy-yaml-incident-final-cli.log` and
`/tmp/deploy-yaml-incident-final-native.log`). Static amd64/ARM64 helper builds
also passed. The final usability race gate remains deferred.

## Ordinary YAML workflow step: command activity

Focused tests cover disable/re-enable in both modes, lost gateway/scope/continuation
replies, preserved receiver/results, changed-input rejection and missing receipt
refusal. Backup tests retain the original reporting handoff and direct-sender
fence. The actual compiled CLI passed disable → enable → disable in both modes,
including both workers' apply/resume/status/plan after each change.

The CLI fixtures use disposable homes, local sockets, a private network namespace
and synthetic qualification records. They exercise admission and coordination;
they do not qualify a live provider or a real systemd installation.

Logs: `/tmp/deploy-yaml-command-activity-focused.log`,
`/tmp/deploy-yaml-command-activity-native.log` and
`/tmp/deploy-yaml-command-activity-vet.log`. The integrated full `make test`
(all packages and vet) passed; log:
`/tmp/deploy-yaml-command-activity-regular.log`. Both static helper builds and
local bundle assembly also passed, preserving the existing LED artifacts.
The partial bundle still lacks backup/relay images and native Signal artifacts.
Race testing remains deferred until implementation is complete.

## Ordinary YAML workflow step: command permission reductions

Focused tests cover read-only review, effective policy inspection, rejected
expansion, lost replies at coordination boundaries and original reporting-history
preservation. The compiled CLI passed permission and subject reductions in both
read and mutation modes, subsequent enable/disable cycles, both workers' ordinary
commands, and rejection of restored broader grants without changing the outer
journal. These fixtures run offline with synthetic qualification, not live
provider observations.

Logs: `/tmp/deploy-yaml-command-policy-profile.log`,
`/tmp/deploy-yaml-command-policy-coordinator.log`,
`/tmp/deploy-yaml-command-policy-backup.log` and
`/tmp/deploy-yaml-command-policy-native.log`. The integrated full `make test` gate (all packages and vet) passed; log:
`/tmp/deploy-yaml-command-policy-regular.log`. Static amd64/ARM64 helpers and
local bundle assembly passed, preserving the LED artifacts. The bundle still
lacks backup/relay images and native Signal artifacts. Race testing remains
deferred.

## Ordinary YAML workflow steps: enrollment and supported mode changes

Focused coordinator tests cover alias changes and later permission reductions
across lost replies, mode changes within an original incident receiver, rejection
of a read-only receiver upgrade before retaining an operation, and unchanged
reporting/receiver authority. Installer tests verify read-only review, retirement,
zero remaining grants and refusal to redirect audiences, restore retired
conversations or replace the worker contract. Backup tests retain reporting
history through enrollment changes.

The compiled CLI passed alias changes, conversation retirement, subsequent
permission reductions and enable/disable cycles in both modes. Log:
`/tmp/deploy-yaml-command-enrollment-native.log`. The additional CLI mode-transition check passed, including read/mutation cycles
without restored permissions and refusal of an original read-only receiver
upgrade (`/tmp/deploy-yaml-command-enrollment-mode-native.log`). The first full regular run passed all other packages but failed during initial
command admission in the offline worker CLI fixture
(`/tmp/deploy-yaml-command-enrollment-regular.log`). The fixture had a five-second
stop limit despite the unit's 35-second budget and one non-atomic manager-state
write. Both are corrected; a deterministic six-second shutdown check passed
(`/tmp/deploy-yaml-manager-stop-budget.log`). The failed CLI scenario and shutdown regression passed on rerun in both
command modes (`/tmp/deploy-yaml-manager-permissions-native.log`). The full regular retry passed the command-permission scenario but failed the
separate native gateway CLI while applying a limit update, with a service-readiness
timeout (`/tmp/deploy-yaml-command-enrollment-regular-retry.log`). Runtime diagnostics
were added. Five consecutive focused reruns passed (171.750 seconds;
`/tmp/deploy-yaml-native-readiness.log`), so the failure has not reproduced and its
cause is not yet established. The later full regular run for the production LED
output step passed (see below). Focused logs:
`/tmp/deploy-yaml-command-enrollment-coordinator.log`,
`/tmp/deploy-yaml-command-enrollment-profile.log` and
`/tmp/deploy-yaml-command-enrollment-backup.log`. All CLI qualification data is
synthetic and confined to offline fixtures; no live observation is claimed.

## Ordinary YAML workflow step: source replacement under a new alias

The compiled CLI passed separate add-then-retire applies for standalone and
shared backups. It verifies worker/archive/producer identity, unchanged original
source authorization during addition, retained new-source authorization during
retirement, a lost revocation reply, refused endpoint retargeting while pending,
resume and unchanged apply. Log: `/tmp/deploy-yaml-source-replacement-native.log`.
The fixture stages configuration and synthetic source qualification; it does not
claim a real application backup/restore or provider observation.

## Ordinary YAML workflow step: production LED output

Qualified, unrecovered gateways with local shared backups support output-only
YAML toggles. Focused tests passed for active producer ownership, interleaved
commands, lost domain/scope/continuation replies, unchanged incidents and foreign
output, old-helper refusal and expired qualification refusal before an operation.
The native Signal coordinator check resumes the retained child without relinking
and refuses a damaged output intent before restart. Log:
`/tmp/deploy-yaml-delivery-led-focused.log`.

The actual compiled CLI passed delivery-only and command-enabled installations
(155.571 seconds), toggling output three times and exercising both workers'
apply/resume/status/plan and later command toggles. Log:
`/tmp/deploy-yaml-delivery-led-native.log`. Hardware/provider evidence was synthetic
inside a network-isolated fixture. No physical or live observation is claimed.
Documentation checks and vet passed on the step's source copy. The integrated
documentation check passed (257 links), and static amd64/ARM64 helpers rebuilt
with the existing LED artifact retained (`/tmp/deploy-yaml-delivery-led-bundle.log`).
The bundle still lacks backup/relay images and native Signal artifacts. Full
regular `make test` passed all packages and vet on the step's isolated source
copy (`/tmp/deploy-yaml-delivery-led-regular.log`; worker CLI 1050.186 seconds).
That copy predates combined source replacement and the guided LED wizard. Race
remains deferred.

## Ordinary YAML workflow step: combined source replacement

One YAML apply can add new aliases and explicitly retire old aliases. Focused
tests passed for standalone/shared publication and rollback, preserved old/new
keys, read-only reservation review, rejected retargeting and changed dispositions,
process death after intent/key/enrollment, and growing/shrinking/equal-size source
sets. Logs: `/tmp/deploy-yaml-source-combined-domain.log` and
`/tmp/deploy-yaml-source-combined-final-domain.log`.

The compiled CLI passed standalone and shared replacement (37.462 seconds),
including lost enrollment and revocation replies, refused retargeting, activation
fencing, resume, unchanged apply and both workers' status/plan paths. Log:
`/tmp/deploy-yaml-source-combined-native.log`. Source qualification was simulated
inside the offline fixture; application backup/restore checks remain separate.
Documentation checks and vet passed. Static amd64/ARM64 helpers rebuilt, retaining
the LED artifact (`/tmp/deploy-yaml-source-combined-bundle.log`). Backup/relay
images and native Signal artifacts remain absent from the bundle. Full regular
checks on this final source are pending; race remains deferred.

## Ordinary YAML workflow step: guided LED qualification

The short qualification wizard now records the observed LED daemon version and
SHA-256 digest of an operator-local configuration file. Only the digest is sent;
physical checks remain explicit observations. Deferred answers leave qualification
incomplete, retries preserve the original observation window, and changed retained
environment data is refused. Backup qualification rejects gateway-only metadata.

Focused installer, backup and wizard tests, documentation checks and vet passed
on the step's source copy. The compiled CLI passed the actual terminal wizard and
subsequent production LED toggles for delivery-only and command-enabled fixtures
(188.568 seconds; `/tmp/deploy-yaml-led-qualification-native.log`). Evidence in
these network-isolated fixtures is synthetic; no physical LED or provider check
is claimed. Integrated documentation checks and static amd64/ARM64 helper builds
passed, retaining the LED artifact. The bundle still lacks backup/relay images
and native Signal artifacts. Full regular `make test` on this integrated source
failed in two native gateway fixtures with `disk quota exceeded`; all other
packages passed (`/tmp/deploy-yaml-guided-led-regular.log`). Moving the task build
cache off `/tmp` freed about 21 GiB. Both affected fixtures then passed together
(65.776 seconds; `/tmp/deploy-yaml-guided-led-quota-retry.log`). This focused retry
is not a full-suite pass; the next integrated source still needs `make test`.
Race remains deferred.

## Ordinary YAML workflow steps: shared verification policy

Shared budget, producer timing, route and existing-producer policy changes are
integrated for local shared backups before delivery activation, without LED
policy or recovery. They preserve the original enrollment, backup/archive/source
identities, pending messages and observation timestamps. Route and access-policy
changes refuse pending messages; quota reductions refuse insufficient capacity.
Unchanged explicit defaults publish the declaration without restarting services.

Focused tests passed across worker state, installer, backup scope and coordinator
boundaries, including actual process death, lost replies, missing history, native
Signal child resume, old-helper refusal, and interleaved policy updates. Final
focused log: `/tmp/deploy-yaml-shared-producer-final-focused.log`. The compiled
CLI passed the two consolidated policy scenarios with and without Telegram
commands (317.774 seconds; `/tmp/deploy-yaml-shared-producer-native.log`). They
exercise repeated budgets, explicit defaults, timing, routes, quotas, requiredness
and context capabilities, then qualification, delivery/command admission and both
workers' ordinary commands. Earlier route-only scenarios also passed (259.347
seconds; `/tmp/deploy-yaml-shared-routes-native.log`).

Documentation checks and vet passed on the final source copy. Integrated
documentation checks passed (257 local links), and the static amd64/ARM64 helper
bundle rebuilt with the LED artifact retained
(`/tmp/deploy-yaml-shared-policy-bundle.log`). Backup/relay images and native
Signal artifacts remain absent. The CLI evidence is synthetic inside isolated offline fixtures; no live provider, hardware or
backup/restore qualification is claimed. Full regular `make test` failed in two CLI scenarios when the simulated service
manager read `/proc` during process exit (`ProcessLookupError`). All other
packages passed, including the installer (1278.535 seconds); vet did not run.
Log: `/tmp/deploy-yaml-shared-policy-regular.log`. The fixture now treats both
ENOENT and ESRCH as a stopped process. Both complete affected fixtures then passed (432.670 seconds;
`/tmp/deploy-yaml-shared-policy-fixture-retry.log`), including all their command
modes. A full pass is not claimed; the next integrated regular run remains
required. Race is deferred.

## Ordinary YAML workflow step: shared Telegram profiles

Before delivery activation, local shared installations can rotate direct Telegram
credential references or the fixed alert destination. The selected provider set,
Signal service, producer identity and original enrollment remain. Both old and
new private files stay pinned; pending messages block the change. Command-enabled,
production and recovered profile changes still require separate workflows.

Focused domain/installer/backup/coordinator tests passed, including lost replies,
process death, old-helper refusal, altered credential refusal and native Signal
child resume. Logs: `/tmp/deploy-yaml-shared-providers-final-focused.log` and
`/tmp/deploy-yaml-shared-providers-coordinator-regression.log`. Both compiled CLI
policy scenarios passed (407.808 seconds;
`/tmp/deploy-yaml-shared-providers-native.log`). The consolidated assertions then
passed again (333.663 seconds;
`/tmp/deploy-yaml-shared-policy-acceptance-native.log`): every policy group checks
both workers' apply/resume/status/plan; intermediate revisions retain status/plan
checks. Documentation checks and vet passed on the source copy. This does not
replace the full regular gate or any live qualification. Race remains deferred.

## Ordinary YAML workflow step: shared policy with LEDs

The shared verification policy workflow now preserves installed LED bindings,
endpoint and completed output history. It retains unresolved faults and other
clients' output. Disabled output stays disabled across policy edits; subsequent
output toggles and further policy edits retain the same enrollment. Qualification
still records actual observations of the revised configuration.

Focused worker, installer and coordinator checks passed for mapped history,
interruption/resume, damaged or missing authority, old-helper refusal, unchanged
output and private-file preservation. Logs:
`/tmp/deploy-yaml-shared-led-final-focused.log`,
`/tmp/deploy-yaml-shared-led-kinds.log`, and
`/tmp/deploy-yaml-shared-led-providers.log`. The compiled offline CLI passed a
mapped command-enabled gateway through budgets, timing, routes and producer-policy
changes, later qualification and command admission (155.404 seconds;
`/tmp/deploy-yaml-shared-led-native2.log`). The final disabled-output and subsequent
toggle/policy sequence also passed (158.723 seconds;
`/tmp/deploy-yaml-shared-led-native3.log`). Documentation checks and vet passed on
the source copy. Production/recovery migrations remain unfinished; no live LED or
provider qualification is claimed. Full regular checks remain pending and race is
deferred.

## Ordinary YAML workflow step: alternating LED mappings and policy

Before activation, shared installations can alternate completed LED mapping and
policy edits. Each change follows the exact retained history. Missing mappings,
unproved configuration gaps and unapplied backup policy changes are refused
before a new intent is retained. The YAML mapping path still requires enabled
output; production and recovered mapping workflows remain unfinished.

Focused worker, installer and coordinator checks passed, including alternating
histories, disabled output preservation, lost replies and missing authority
(`/tmp/deploy-yaml-led-sequences-final-focused.log`). The compiled offline CLI
passed mappings before and after budget, timing, routing and producer changes,
then qualification and command admission (200.868 seconds;
`/tmp/deploy-yaml-led-sequences-native2.log`). Documentation checks and final vet
passed. These checks do not replace the full regular gate or live qualification.
Race remains deferred.

## Integrated regular check through alternating LED/policy updates

Full regular `make test` passed on the integrated source through step 16,
including all packages and vet. The worker CLI package took 1455.808 seconds.
Log: `/tmp/deploy-yaml-led-sequences-regular.log`. This includes the corrected
simulated-manager process-reaping behavior. It predates the command updates below.
The amd64/ARM64 helper bundle and documentation checks passed; the bundle remains
partial without backup/relay images and native Signal artifacts. Race is deferred.

## Ordinary YAML workflow step: restoring original command permissions

Disabled Telegram intake can explicitly restore actors, rights and subject access
within the original receiver's admitted authority. Aliases and current audiences
remain unchanged; new authority and retired audiences are refused. Accepted
commands, saved results, reporting and receiver identity remain.

Focused domain, installer and coordinator tests passed, including process death,
exact resume, old-helper refusal and recovery after restored permissions. Logs:
`/tmp/deploy-yaml-command-grants-final-focused.log` and
`/tmp/deploy-yaml-command-grants-recovery.log`. The compiled offline CLI passed
read and mutation scenarios (255.825 seconds;
`/tmp/deploy-yaml-command-grants-native2.log`). The final capability check for
later transitions is covered by focused/recovery tests; that small addition
postdates the CLI run. Documentation, vet and the actual capability probe passed.
These checks do not replace the next integrated regular gate or live qualification.

## Ordinary YAML workflow step: commands on an existing verification gateway

A command-free Telegram gateway with an enrolled local backup can declare initial
commands before delivery activation, preserving the reservation, archive, source
keys and LED output history. Both workers publish the revised declaration;
qualification, receiver setup and intake admission remain separate.

Domain/installer/backup/coordinator tests passed for durable interruption, process
death, aliases, old-helper refusal and enabled/disabled LED output. Logs:
`/tmp/deploy-yaml-existing-commands-focused.log`,
`/tmp/deploy-yaml-existing-commands-domain3.log`,
`/tmp/deploy-yaml-existing-commands-install-scope.log` and
`/tmp/deploy-yaml-existing-commands-coordinator2.log`. The compiled offline CLI
passed command enrollment after budgets, further LED and policy changes, then
qualification/admission (217.973 seconds;
`/tmp/deploy-yaml-existing-commands-native.log`). The final foreign command-history
directory refusal is covered by focused domain checks and postdates that CLI
build. Documentation and vet passed. A broader backup subset needed local socket
permissions and passed when rerun in the authorized fixture environment
(`/tmp/deploy-yaml-existing-commands-backup-retry.log`). Full regular verification
of the newly integrated command changes remains pending. Race is deferred.

## Ordinary YAML workflow step: command policy before activation

Before any delivery/command admission, existing Telegram command declarations can
change actors, rights, scopes, aliases, conversations/topics and read/mutation
mode. The backup reservation, archive, original enrollment and disabled LED output
remain; old aliases stay reserved. Missing history and existing intake/ownership
are refused. Receiver review and admission use the revised policy.

Domain, installer, coordinator and backup scope tests passed across durable
boundaries, lost replies and process death. Logs:
`/tmp/deploy-yaml-verification-commands-focused.log` and
`/tmp/deploy-yaml-verification-commands-scope.log`. The compiled offline CLI passed
actor/alias/audience changes, read-to-mutation declaration updates, both workers'
ordinary commands, later LED/policy changes and final receiver admission
(222.981 seconds; `/tmp/deploy-yaml-verification-commands-native2.log`). The first
CLI attempt lacked its source-copy entry point; restoring that directory fixed
the build prerequisite. Documentation checks and vet passed. The final plan/help
wording and bounded two-fixture test concurrency postdate this CLI build. A full
regular run is still required for the integrated command changes; race and live
qualification remain deferred.

## Integrated regular check through command policy before activation

Full regular `make test` passed on the integrated source through step 19, including
all packages and vet. Log: `/tmp/deploy-yaml-command-policy-regular.log`. The worker
CLI package took 1090.859 seconds with at most two independent offline namespace
fixtures running concurrently, compared with 1455.808 seconds in the preceding
run. This is a measured run-to-run comparison, not a benchmark guarantee. The
amd64/ARM64 helper bundle and documentation checks also passed. The bundle still
lacks backup/relay images and native Signal artifacts; no race or live pass is claimed.

## Ordinary YAML workflow step: command activity before activation

A verification gateway can disable and later restore its exact unadmitted command
policy. Alias reservations, backup scope and LED history remain; neither direction
admits intake or a receiver. Permission edits and re-enable are separate changes.

Worker, installer, coordinator and backup checks passed for both directions,
process death, lost replies, changed-policy refusal and intervening budgets. Logs:
`/tmp/deploy-yaml-verification-activity-focused.log` and
`/tmp/deploy-yaml-verification-activity-scope.log`. The compiled offline CLI passed
both toggles, both workers' ordinary commands, further LED/policy changes and final
admission (323.809 seconds; `/tmp/deploy-yaml-verification-activity-native.log`).
Documentation checks and vet passed. Final plan wording postdates that CLI build.

## Ordinary YAML workflow step: notification-first command declarations

An unbound gateway can retain changed future command settings before any backup
producer is reserved. No service restart, runtime replacement or identity
reservation occurs. Interrupted declaration publication resumes; already reserved
backup dependencies and changed installed authority are refused before effects.

Focused declaration, reservation and preceding lifecycle tests passed. Logs:
`/tmp/deploy-yaml-command-drafts-focused3.log` and
`/tmp/deploy-yaml-command-drafts-reservation.log`. The compiled offline CLI passed
notification-first edits, later limit updates, backup enrollment, verification
command updates and final admission (316.314 seconds;
`/tmp/deploy-yaml-command-drafts-native.log`). Missing-declaration errors now
preserve their cause so interrupted publication can resume; that fix and the final
plan wording are covered by focused checks and postdate this CLI build.
Documentation checks and vet passed.

## Ordinary YAML workflow step: Telegram files with unadmitted commands

Before activation, Telegram token/reference and fixed alert destination changes
can retain configured command policy for the same bot. Alert and intake tokens
stay aligned. Disabled verification commands retain their account; old/new files,
producer identity and LED history remain. Pending input or admitted commands are
refused; this does not qualify a replacement bot or production migration.

Worker, installer and coordinator checks passed across durable boundaries,
including changed-bot refusal, divergent-token refusal and retained command input.
Logs: `/tmp/deploy-yaml-command-providers-focused.log`,
`/tmp/deploy-yaml-command-providers-identity.log` and
`/tmp/deploy-yaml-command-providers-final-coordinator.log`. The compiled offline CLI
passed credential changes with configured and disabled commands, restoration,
later LED/policy changes and final admission (331.535 seconds;
`/tmp/deploy-yaml-command-providers-native.log`). Documentation checks and vet passed;
final wording/comment changes postdate that CLI build. The next full regular gate
covers these newly integrated steps together. Race remains deferred until the
implementation milestone is complete; all live qualification remains operator work.

## Regular gate through ordinary YAML step 22

Full `make test` and vet passed after integrating steps 20–22. The installer
package took 1185.826 seconds, the worker package 368.654 seconds and workerctl
1072.736 seconds. Log: `/tmp/deploy-yaml-command-batch-regular.log`. Documentation
and diff checks passed. Matching static amd64/ARM64 helpers built successfully;
the development catalog remains partial because backup/relay images and native
Signal artifacts are not supplied. Bundle log:
`/tmp/deploy-yaml-command-batch-bundle.log`.

## Ordinary YAML steps 23–25: freshness, reporting route and destination

Derived backup freshness now coordinates the staged backup runtimes, archive
checkpoint and gateway deadline. Focused checks passed for exact resume at every
publication boundary, SIGKILL with the runtime fence retained, busy readers,
changed inputs, unrelated edits and unchanged retries. Coordinator tests cover
later policy, qualification and native-service continuations. Logs:
`/tmp/deploy-yaml-derived-freshness-final-focused.log`,
`/tmp/deploy-yaml-derived-freshness-domain2.log` and
`/tmp/deploy-yaml-derived-freshness-coordinator3.log`.

Shared report-route tests passed for default producer permission changes and
selection of an explicitly allowed route without restarting. Scope tests verify
both declaration publications and preserved source/runtime authority. Logs:
`/tmp/deploy-yaml-report-route-focused3.log` and
`/tmp/deploy-yaml-report-route-scope.log`. The compiled offline CLI passed both
freshness and report-route workflows through both short commands, later policy
changes and delivery admission (209.177 seconds;
`/tmp/deploy-yaml-report-route-native.log`). The earlier longer command/LED
scenario hit the existing bounded installation history after its freshness checks;
the new cases were moved to the shorter policy scenario without increasing the
production bound or removing the command scenario's prior coverage.

Standalone Telegram destination tests passed for pending/covered/reserved work
refusal, same-bot checks, pinned inputs, version downgrade refusal and publication
rollback. The real offline CLI passed the ordinary apply/resume/status/plan path
and refusal to activate without qualification (9.661 seconds). Logs:
`/tmp/deploy-yaml-backup-destination-regression.log`,
`/tmp/deploy-yaml-backup-destination-focused.log` and
`/tmp/deploy-yaml-backup-destination-native.log`. No provider sends are exercised.

Focused vet and documentation checks passed for these three steps; final reference
wording postdates the CLI builds. They are now integrated for the next full
regular gate. Race remains deferred until the implementation milestone is complete;
manual provider/hardware qualification remains operator work.

## Regular gate through ordinary YAML step 25

Full `make test` and vet passed after integrating steps 23–25. Workerctl took
1024.557 seconds; the unchanged installer package reused its passing cache.
Log: `/tmp/deploy-yaml-reporting-batch-regular.log`. Documentation/diff checks and
static amd64/ARM64 helper builds passed. The artifact catalog remains partial;
backup/relay images and native Signal artifacts are still absent. Build log:
`/tmp/deploy-yaml-reporting-batch-bundle.log`.

## Ordinary YAML steps 26–27: Signal startup and direct Telegram profiles

Fresh Signal bootstrap now accepts an explicit local backup-producer declaration
while withholding its identity and authority until reservation. Compiler and
coordinator tests passed for Signal-only/combined setup, later enrollment,
explicit route selection and refusal of unknown producers or incompatible policy.
Logs: `/tmp/deploy-yaml-signal-producer-compiler.log` and
`/tmp/deploy-yaml-signal-producer-focused.log`.

An owned Signal gateway can add/remove an unused direct Telegram profile before
activation. Installer and coordinator tests passed for interrupted publication,
repeated removal/re-addition, retained native ownership, unchanged backup
enrollment and subsequent policy edits. Rejection tests cover referenced profiles,
foreign authority, credential drift, invalid private files and incapable helpers.
Logs: `/tmp/deploy-yaml-profile-focused.log` (workerctl 5.565 seconds;
installer 52.185 seconds), `/tmp/deploy-yaml-profile-coordinator2.log` and
`/tmp/deploy-yaml-profile-installer.log`. These are offline domain/coordinator and
native-account fixtures; no live Signal or Telegram exchange was performed.
Documentation checks and focused vet passed. The integrated regular gate through
step 29 also passed; race remains deferred until the implementation milestone is complete.

## Ordinary YAML steps 28–29: delivery qualification renewal

Focused installer and coordinator tests passed for repeated pause/qualification/
activation cycles, active producers, retained queued messages, lost replies,
missing proof and refusal of old observations. The guided draft is bound to each
pause so identical configuration cannot reuse the previous cycle's report.
Owned native Signal fixtures also retain account/inbox records, resume the same
service explicitly and reject changed artifact pins. The wizard passes only the
selected native digest; it does not transfer credentials or relink accounts.
Final focused log: `/tmp/deploy-yaml-requalification-final29.log` (installer 3.136
seconds; workerctl 0.819 seconds). Documentation checks and focused vet passed:
`/tmp/deploy-yaml-requalification-docs29.log` and
`/tmp/deploy-yaml-requalification-vet29.log`.

The compiled offline CLI passed one renewal cycle in
`/tmp/deploy-yaml-requalification-native5.log` (218.174 seconds). That run predates
the repeated-draft fix; the final CLI fixture now exercises two cycles. The
integrated full `make test` and vet passed in
`/tmp/deploy-yaml-requalification-batch-regular.log` (workerctl 1071.787 seconds),
including the final two-cycle CLI fixture. Static amd64/ARM64 helper builds passed
in `/tmp/deploy-yaml-requalification-batch-bundle.log`; the catalog remains partial.
No live provider exchanges occurred. Race remains deferred.

## Ordinary YAML step 30: renewal after production LED output changes

Short qualification/apply now renews delivery after supported production LED
output toggles, retaining the original output permission, backup scope receipts,
reporting snapshot and other LED clients. Originally disabled output cannot gain
permission by renewal. Focused installer/backup/coordinator tests passed, including
repeated cycles, interrupted pauses, missing historical receipts and reversed
snapshot ancestry. Log: `/tmp/deploy-yaml-led-requalification-focused8.log`.

The actual compiled CLI passed three alternating output/renewal cycles and both
workers' apply/resume/status/plan in an offline namespace (161.362 seconds):
`/tmp/deploy-yaml-led-requalification-native4.log`. Final focused vet and
documentation checks passed. The integrated full `make test` and vet passed
in `/tmp/deploy-yaml-led-requalification-regular.log` (workerctl 1056.778 seconds). Static amd64/ARM64 helper builds also passed in
`/tmp/deploy-yaml-led-requalification-bundle.log`; the catalog still lacks the
backup/relay images, LED artifacts and native Signal inputs. No live LED or
provider observations were performed; race remains deferred.

## Ordinary YAML step 31: production Telegram credential references

The short apply/qualify/apply workflow rotates private file references for the
same bot and chat on an unrecovered Telegram-only shared gateway without command
history. It preserves active producers and queued messages, fences reporting
while expanding old/new credential exclusions, and retains the original reporting
handoff. Both declarations, service units and exact retries remain coordinated.
Signal, command, destination and recovered variants are still separate work.

Focused tests passed for interrupted pause/rotation/report publication, repeated
rotations, retained LED output states, input drift, changed audiences, old helper
refusal and read-only inspection. Credential-history pins survive deactivation,
a new specialist admission and specialist recovery; missing history cannot drop
old report exclusions. Logs: `/tmp/deploy-yaml-delivery-provider-final-focused.log`,
`/tmp/deploy-yaml-delivery-provider-final-domain.log`,
`/tmp/deploy-yaml-delivery-provider-led-coordinator2.log` and
`/tmp/deploy-yaml-delivery-provider-recovery-exclusions.log`. Final focused vet and
documentation checks passed.

The final compiled CLI passed two full rotations, qualification, audience-change
refusal and both workers' apply/resume/status/plan in an offline namespace
(69.882 seconds): `/tmp/deploy-yaml-delivery-provider-native5.log`. Earlier CLI
runs found and led to fixes for apply success reporting and validation of the
original reporting handoff against expanded report units. The integrated full
regular gate and vet passed in `/tmp/deploy-yaml-delivery-provider-regular.log`
(installer 1169.915 seconds, workerctl 1165.853 seconds). Fixtures do not qualify real providers or systemd;
race remains deferred until the implementation milestone is complete.

## Ordinary YAML steps 32–33: owned Signal and production limits

Production Telegram credential rotation now retains an unchanged owned native
Signal service. Production notification budget changes retain the original
immutable delivery owner, active generations, pending messages and report-service
restrictions. Both workers' declarations advance together; delivery resumes only
after fresh qualification. These paths cover unrecovered direct-alert gateways;
command-bearing/recovered changes and declaration-only budget no-ops remain open.

Focused tests passed for interrupted coordinator, store, installer and reporting
transitions, repeated budget changes, native service resume, Signal-only gateways,
LED output preservation and unresolved faults. Changed native artifacts/private
inputs, lost intents and undersized budgets are refused before their relevant
effects. Logs:

- `/tmp/deploy-yaml-signal-delivery-provider-final-focused.log`
- `/tmp/deploy-yaml-signal-delivery-provider-domain.log`
- `/tmp/deploy-yaml-production-limits-worker-led.log`
- `/tmp/deploy-yaml-production-limits-coordinator-final2.log`
- `/tmp/deploy-yaml-production-limits-signal-only.log`
- `/tmp/deploy-yaml-production-limits-coordinator2.log` (backup scope tests passed;
  coordinator fixture failures were corrected and passed in later logs)

The compiled offline CLI passed budget change → credential rotation → budget
change, qualification, and both workers' apply/resume/status/plan commands
(118.509 seconds): `/tmp/deploy-yaml-production-limits-native2.log`. This precedes
the final native-resume guard changes, which passed the focused coordinator tests.
Documentation checks passed. The full regular worker/configuration packages
passed in `/tmp/deploy-yaml-production-limits-worker-regular.log` (worker 307.628
seconds). Static amd64/ARM64 helpers built successfully in
`/tmp/deploy-yaml-production-policies-bundle.log`; the catalog still lacks the
backup/relay images, LED artifacts and native Signal inputs. The integrated regular suite in `/tmp/deploy-yaml-production-policies-regular.log`
passed the installer (1286.427 seconds) and worker (382.760 seconds), but failed
one CLI assertion that still expected production budgets to be unsupported.
That assertion now checks refusal of a mixed activity/budget edit; the combined
suite below verifies the correction. Vet did not run after that failed make target. No live provider or hardware observations were performed, and race
checks remain deferred until implementation is complete.

## Production producer, route and provider workflows (steps 34–37)

Integrated on 2026-11-07. Unrecovered command-free local shared gateways now support
producer policy, route changes, Telegram chat/bot changes, and unused Telegram
addition/removal beside unchanged owned Signal. Tests cover retained original
ownership and observations, queued-work preservation where allowed, settled-queue
requirements for access/destination changes, interrupted publication and retries,
reporting fences and credential exclusions, and enabled/disabled LED history.

Focused checks passed:

- Producer storage, coordinator, installer and reporting tests:
  `/tmp/deploy-yaml-production-producer-worker-final.log`,
  `/tmp/deploy-yaml-production-producer-coordination.log` and
  `/tmp/deploy-yaml-production-producer-route-guard.log`.
- Route storage, coordinator, installer and reporting tests:
  `/tmp/deploy-yaml-production-routes-worker-final.log` and
  `/tmp/deploy-yaml-production-routes-coordination.log`.
- Destination checks: `/tmp/deploy-yaml-production-destinations-worker-final.log`,
  `/tmp/deploy-yaml-production-destinations-coordination.log` (coordinator and
  reporting passed; its installer fixture was corrected), and
  `/tmp/deploy-yaml-production-destinations-domain.log` (corrected installer passed).
- Provider enrollment: `/tmp/deploy-yaml-production-provider-enrollment-coordination.log`
  (installer and coordinator passed; its backup fixture was corrected), and
  `/tmp/deploy-yaml-production-provider-enrollment-backup2.log` (corrected reporting
  fixture passed). This step has component coverage, not a dedicated compiled
  native-Signal CLI walkthrough.

Compiled offline CLI fixtures passed producer → credential → producer policy
(127.316 seconds), route addition → credential rotation → route removal
(136.379 seconds), and chat change → same-chat credential rotation → bot/chat
change (133.697 seconds). Logs:
`/tmp/deploy-yaml-production-producer-native.log`,
`/tmp/deploy-yaml-production-routes-native.log` and
`/tmp/deploy-yaml-production-destinations-native.log`. Each checks both workers'
apply/resume/status/plan and explicit fixture qualification. These runs precede
the final provider-enrollment dispatcher and the corrected mixed-edit assertion.

Documentation checks and focused vet passed for each step. The full integrated
`make test` plus vet passed through step 37 in
`/tmp/deploy-yaml-production-workflows-regular.log` (installer 1280.614s,
coordinator 1345.286s). It predates steps 38–39 below.
Static amd64/ARM64 helpers built successfully in
`/tmp/deploy-yaml-production-workflows-bundle.log`. The catalog remains partial: both
architectures lack backup/relay images and native Signal/LED artifacts.
Race checks remain deferred. No live provider, physical Pi or VM qualification
was performed.

## Ordinary YAML workflow steps 38–39: declarations and derived freshness

Equivalent explicit/derived producer defaults retain the running gateway and
qualification. Read-only review works with a live runtime lock and queued report,
and rejects missing owner records or effective edits presented as no-ops. The
compiled offline CLI passed repeated declaration changes and a subsequent real
budget change (`/tmp/deploy-yaml-production-declaration-native3.log`, 107.554s).
Focused storage/installer/coordinator/backup checks, documentation and vet passed;
logs use the `/tmp/deploy-yaml-production-declaration-` prefix.

Production derived freshness coordinates the default producer deadline, both
backup runtimes and archive checkpoint. Focused tests pass at each publication
boundary, preserve reporting ownership and stage capture; coordinator cases cover
unchanged native Signal and enabled/disabled LEDs. The actual CLI passed two
successive updates, one through each worker, followed by qualification and both
workers' ordinary commands (`/tmp/deploy-yaml-production-derived-freshness-native3.log`,
92.361s). Runtime projection is limited to completed, pinned freshness history;
unrelated edits are rejected. Final focused checks and vet passed in
`/tmp/deploy-yaml-production-derived-freshness-final-focused.log` and
`/tmp/deploy-yaml-production-derived-freshness-final-vet.log`.

The combined regular gate passed the backup and notification packages but failed
in the command-enrollment CLI fixture during initial worker readiness
(`/tmp/deploy-yaml-production-freshness-regular.log`, workerctl 1275.985s).
The failure preceded that scenario's configuration edits. Its focused rerun
passed both read and mutation enrollment scenarios in 404.827s
(`/tmp/deploy-yaml-command-enrollment-readiness-recheck.log`). The cause of the
initial readiness timeout remains unconfirmed; fixture failures now include the
worker's runtime log. The failed full gate is not claimed as passed. No race or live provider,
hardware or VM qualification is claimed. Further ordinary YAML work remains in
the roadmap, including backup policy updates following shared policy history.

## Ordinary YAML step 47: compatible command-bearing backup helper upgrades

The offline CLI passed read and mutation modes through an interrupted helper/image
upgrade, exact resume, command disable/re-enable, and a second helper upgrade.
Both workers passed apply/resume/status/plan after each change. Original receiver
and reporting records, pending requests and saved results remained retained.
`/tmp/deploy-yaml-command-helper-native-final.log` records 161.672 seconds.
Artifacts are synthetic compatible test executables, not release ABI qualification.

Focused helper review/publication/rollback checks passed (4.907s,
`/tmp/deploy-yaml-command-helper-backup-final2.log`), as did coordinator regressions
for complete declaration snapshots, applied-backup continuation and refusal of
unapplied or changed authority (`/tmp/deploy-yaml-command-helper-coordinator-final.log`).
Earlier CLI failures exposed notification-scope snapshot reuse and history cycles;
command operations now retain their complete declaration without replacing old
scope snapshots. Final focused vet and documentation checks passed in
`/tmp/deploy-yaml-command-helper-vet-final.log` and
`/tmp/deploy-yaml-command-helper-docs-final.log`.

The integrated regular gate remains pending. Race checks remain deferred until
implementation and regular checks are complete. No live qualification was run.

## Recording future results

Use [development and testing](README.md) for commands. Record the exact source,
command, outcome and skipped environments for a release checkpoint. Keep current
work in the roadmap and keep manual qualification separate. Replace superseded
status narratives instead of appending another competing progress ledger.


## Ordinary YAML step 40: backup updates after shared notification changes

Completed shared policy history now supports subsequent backup schedule, snapshot
budget and independent freshness changes. Immutable completion receipts retain the
original reporting handoff and source ownership; notification changes can follow
those completed backup changes. Missing receipts and unapplied backup edits are
refused before a new notification operation.

Focused backup/coordinator checks and vet passed
(`/tmp/deploy-yaml-shared-backup-continuation-focused3.log` and
`/tmp/deploy-yaml-shared-backup-continuation-final-vet.log`). The compiled CLI
sequence passed in 182.742s
(`/tmp/deploy-yaml-shared-backup-continuation-native4.log`): alternating freshness,
schedule and snapshot-budget changes, equivalent explicit producer defaults, and
an independent backup deadline change, with both workers' apply/resume/status/plan.
Documentation checks passed. These checks do not replace the next integrated
regular gate; race and live qualification remain deferred.


## Ordinary YAML step 41: retained source endpoint moves after shared changes

Typed source endpoint receipts preserve the original runtime and reporting handoff
after completed notification/backup changes. Projection checks the runtime as well
as the worker policy fingerprint, since changing an inventory endpoint leaves
that fingerprint unchanged. Missing history and unrecorded endpoint changes are
refused.

Focused backup checks passed in
`/tmp/deploy-yaml-shared-source-endpoints-focused.log`; vet and documentation
checks also passed. The compiled CLI passed in 224.141s
(`/tmp/deploy-yaml-shared-source-endpoints-native.log`), covering a lost inspection
reply, resume, both workers' ordinary commands and a later notification limit
change. The integrated regular gate through this step reached the 25-minute workerctl
package timeout (`/tmp/deploy-yaml-shared-history-regular.log`, 1500.085s).
No individual assertion failure preceded the timeout; the gate did not reach vet.
The expanded namespace-fixture suite now permits three concurrent fixtures
(previously two); the next regular gate must verify that scheduling change.
No live qualification or race result is claimed.


## Ordinary YAML steps 42–44: source lifecycle after shared policy changes

Typed source history now supports additions, retirement and combined replacement
after completed shared notification and backup changes. Enrollment survives local
rollback; retirement completion requires the retained remote acknowledgements.
Combined replacement keeps both intents after local publication and before remote
revocation completes. Original reporting ownership and source-key history remain.

Focused publication/rollback/history checks passed in
`/tmp/deploy-yaml-shared-source-addition-focused3.log` (4.511s),
`/tmp/deploy-yaml-shared-source-retirement-focused.log` (7.475s) and
`/tmp/deploy-yaml-shared-source-replacement-focused.log` (10.106s).
The compiled CLI passed each corresponding sequence:

- Addition and a later notification change, with the new source's enrollment reply
  lost: `/tmp/deploy-yaml-shared-source-addition-native2.log` (107.425s).
- Addition, retirement, lost revocation reply, resume and later notification
  changes: `/tmp/deploy-yaml-shared-source-retirement-native.log` (178.173s).
- Combined replacement, with both enrollment and revocation replies lost:
  `/tmp/deploy-yaml-shared-source-replacement-native.log` (109.625s).

The longer addition-after-endpoint sequence also passed in
`/tmp/deploy-yaml-shared-source-addition-native.log` (320.662s); its fixture was
subsequently split so the specific new-source reply loss is checked independently.
Documentation checks and vet passed for each step. These checks used disposable
offline fixtures, not real providers, source hosts or hardware.


## Ordinary YAML step 45: shared backup-image changes

Pinned image-only updates retain the backup helper, source helpers, endpoints,
archive and original reporting handoff. The producer reservation reviews the
future apply without writes and accepts the exact pending image on resume.
Mixed helper, source, policy, enablement and unpinned-image changes are refused.

Focused publication/rollback and source-history checks passed in
`/tmp/deploy-yaml-shared-backup-image-final-focused.log` (11.749s), with focused vet
in `/tmp/deploy-yaml-shared-backup-image-final-vet.log`. Read-only review and pending
reservation checks also passed. The compiled CLI passed after a lost source
inspection reply, retained the same image operation, and completed a subsequent
notification limit change (`/tmp/deploy-yaml-shared-backup-image-native4.log`,
160.866s). Documentation checks passed. The earlier fixture needed the archive
path and recovery supervisor that a completed real installation already owns;
those facts are now seeded before capturing its notification history.

The integrated regular gate through steps 42–45 completed in 1414.984s with one
failure: `TestWorkerCLICommandEnrollmentChangesThroughSSH` reached its eight-minute
namespace deadline while running both modes sequentially. No assertion failure
preceded that deadline; other packages passed. The regular gate did not reach vet
(`/tmp/deploy-yaml-shared-source-image-regular.log`). The two modes now run in
separate fixtures under the same three-fixture concurrency limit; each retains
all assertions and its eight-minute deadline. The next gate must verify this split.
The helper bundle build and documentation checks passed. Race and live
qualification remain deferred.


## Ordinary YAML step 46: command-free shared backup helper upgrades

A typed helper review and completion receipt retain the original artifact,
reporting handoff and source/producer identities. Local rollback restores the old
artifact while retaining the exact resumable upgrade. Changed retry YAML, retained
command authority and mixed source/policy edits are refused. A read-only reporting
view validates the new helper without admitting another cutover.

The regular backup package passed in 225.516s
(`/tmp/deploy-yaml-helper-backup-package.log`). Final focused tests also passed
(11.708s, `/tmp/deploy-yaml-helper-final-focused.log`), including replay after a lost
outer completion write, malformed snapshots and unchanged immutable receipts.
Vet and documentation checks passed. The compiled CLI passed after source
replacement, an image update, a lost helper-upgrade inspection reply, resume and
a later notification change (`/tmp/deploy-yaml-helper-native.log`, 277.185s).
The fixture uses distinct offline artifact bytes and a simulated container
self-test; it does not qualify real release compatibility or providers.
The integrated gate including this step remains pending.

## Integrated regular gate through step 47

`GOCACHE=dist/test-go-cache make test` passed, including vet, in
`/tmp/deploy-yaml-command-helper-regular.log`. The worker coordinator package
completed in 1479.220s. This verifies the split command-enrollment fixtures and
steps 42–47 together. The helper bundle build also passed in
`/tmp/deploy-yaml-command-helper-bundle.log`; its partial artifact catalog does
not constitute release or live qualification.

## Ordinary YAML step 48: renew delivery with disabled commands

The short qualification workflow now pauses and renews an unrecovered gateway
whose command intake has already been disabled. It preserves command permissions,
receiver ownership, pending requests and results. Fresh delivery qualification
leaves intake disabled until the user explicitly enables it in YAML and applies.

Installer interruption, permission-retention and LED checks passed. The final
compiled CLI fixtures passed for read mode (195.90s) and mutation mode (209.80s)
in `/tmp/deploy-yaml-command-requalification-native-final.log` (405.730s total).
They exercise repeated renewals, narrower permissions, explicit re-enable and
both workers' apply/resume/status/plan commands. Focused pending-operation checks
subsequently passed for the final backup-declaration guards and lost replies
(`/tmp/deploy-yaml-command-requalification-pending-final.log`, 0.350s).
Vet, documentation links and the generated field reference passed. These are
synthetic offline observations, not provider qualification. A full integrated
regular gate including step 48 remains to be run; race tests remain deferred.

## Step 48 follow-up: conversation-rotation fixture repair

A user-run full `make test` passed all other packages, including workerctl
(1460.027s), but failed `TestManagedConversationIsolationThroughCredentialRotation`
with `invalid JSON` during delivery reactivation. Vet was not reached.
The tiny `/bin/true` command fixture lacked the new command-pause capability mock;
its empty output was being parsed as capability JSON. The fixture now supplies
that mock. Production capability enforcement is unchanged.

The failing test, disabled-command renewal, retained permission reductions and
incapable-executable refusal tests passed three consecutive runs in 4.167s
(`/tmp/deploy-command-renewal-fixture-fix.log`). Package vet also passed
(`/tmp/deploy-command-renewal-fixture-vet.log`). A full post-fix regular gate
remains pending. No race or live checks were run for this repair.

## Ordinary YAML step 49: notification budgets with disabled commands

Limits-only changes on unrecovered Telegram gateways preserve disabled command
history, original receiver/reporting ownership, queued commands, saved results,
reply destinations and LED output disposition. Receipt versions 31/36 pin the
exact disabled command history and retained LED output where applicable. Both
installed executables must support this migration. Reduced budgets are checked
against retained message and storage usage before the delivery pause. Derived
producer message limits follow their global budget. Delivery is qualified again
and command intake remains disabled until explicitly enabled in YAML.

Focused coordinator, installer and storage checks passed in
`/tmp/deploy-yaml-command-limits-final-focused.log` (1.826s, 2.656s and 0.283s,
respectively). They cover repeated changes, lost pause/migration/scope/renewal
replies, changed retry declarations, lost receiver authority, read-only durable
receipts, permission/enrollment retention, saved results/replies, LED output and
foreign clients. SQLite read-only preflight may create coordination sidecars;
its durable database and ownership/history records remain unchanged.

Both compiled CLI modes passed in the resumed offline run
`/tmp/deploy-yaml-command-limits-native-resume.log` (307.491s total). Further
receiver rechecks and derived-budget handling were then covered by focused tests
and by the integrated regular gate against final source, which runs those CLI
scenarios again. They exercise two budget changes, narrower permissions, explicit
re-enable and both workers' apply/resume/status/plan commands.

`GOCACHE=dist/test-go-cache make test` passed after integration, including
`go vet ./...`, in `/tmp/deploy-yaml-step49-integrated-regular.log`. The worker
coordinator package reported 1942.693s. This gate also covers step 48 and the
conversation-rotation fixture repair. The regular package timeout is now 35
minutes to accommodate the expanded compiled SSH scenarios; successful tests
finish normally and caching remains enabled. Documentation/reference checks
passed. No race tests or live qualification were run.

Logs and the integrated-file hash inventory are retained in
`dist/workspaces/yaml-step49-evidence/`. Step 49's workspace is retained for
reference; its code has been integrated and must not be copied over the root
again. Work is paused after step 49.

## Ordinary YAML step 50: producer timing with disabled commands

An unrecovered Telegram gateway with admitted local backup commands can change
only heartbeat/evidence thresholds in an existing explicit backup producer
declaration, after disabling intake. Apply pauses delivery and updates both
workers' declaration scopes; qualify and apply again, then explicitly re-enable
commands when wanted. Read and mutation modes retain receiver authority,
permission restrictions, original observations, queued messages/commands,
saved results/replies, reporting/delivery ownership and LED disposition.
New declarations and other producer-policy, provider/audience, recovered and
Signal command variants remain outside this step.

Receipt versions 32/37 bind timing changes to their exact disabled command head,
same original delivery owner and completed LED output where present. Both
installed executables must advertise the new command-timing capability before
review permits a delivery pause. Policy-history capability 13 reads the new
receipt versions while retaining previous history formats.

Focused declaration, storage, installer and coordinator checks passed in
`/tmp/deploy-yaml-step50-focused.log` (0.004s, 0.678s, 6.016s and 3.449s).
The final installer and coordinator checks also passed after cleanup (7.555s
and 4.136s), in `/tmp/deploy-yaml-step50-installer-final.log` and
`/tmp/deploy-yaml-step50-coordinator-final.log`. Checks cover repeated timing
updates, exact interruption/resume at durable boundaries, changed retry inputs,
missing command/receiver authority, saved results/replies, original observations,
alternating completed budget changes, independent qualification renewals and
LED/foreign-client retention. Unrelated quotas, routes, identities, global
budgets and access-policy edits are refused before retaining an intent.

The four compiled isolated SSH scenarios for timing and existing budget changes,
in both read and mutation modes, passed in 341.860s. The final run is recorded in
`/tmp/deploy-yaml-step50-cli-final.log`; it exercises two updates, permission
narrowing, explicit re-enable, original receiver/reporting receipt retention and
both workers' apply/resume/status/plan commands. An earlier timing-only run also
passed in 156.556s. Fixtures provide offline software evidence, not live provider
or physical LED qualification.

The broader regular package run and `go vet ./...` passed in
`/tmp/deploy-yaml-step50-regular.log`. The command was
`GOCACHE=dist/test-go-cache go test -timeout=35m ./... -skip '^TestWorkerCLI'`,
followed by vet. Installer, worker and coordinator packages reported 979.800s,
376.312s and 42.728s respectively. The four relevant compiled CLI scenarios ran
separately as described above; this is
not the full `make test` gate. Documentation links, generated reference and
whitespace checks passed. Race tests and manual/live qualification remain deferred.

Step 50 is integrated. Logs, the completed checkpoint and a SHA-256 inventory
of changed source/docs are retained in `dist/workspaces/yaml-step50-evidence/`.
No old workspace integration script was applied; no commits or staging were done.

## Shared configuration SC1: migration matrix and read-only planning

The [shared configuration plan](../plans/shared-configuration.md) records the
remaining state/change matrix, prerequisites, retained authority, qualification,
SC2–SC8 dependencies and required-action outcomes. The planner now identifies
unsupported command-bearing, recovered, provider/destination and activity changes
before an apply is attempted. Existing pending-operation, canonical drift,
missing-snapshot, scope/helper/path and no-op behavior retains precedence.
Backup inspection directs gateway-relevant edits to notification planning because
it does not establish gateway command/recovery authority. No new migration or
admission is enabled, and no public JSON fields or YAML fields were added.

The focused planning run passed in 0.066s in `/tmp/deploy-sc1-planning.log`:
130 matrix cells across V0/VU/A0/AU/AD/AE/Q/R0/RD/RE, plus conditional prerequisite,
read-only file/input, private-value redaction, pending/drift/helper/snapshot,
no-op/unbound and backup-plan cases. Existing planning tests also passed.

`GOCACHE=dist/test-go-cache go test -timeout=12m ./internal/workerctl -skip '^TestWorkerCLI'`
passed in 42.850s in `/tmp/deploy-sc1-workerctl.log`.
`go vet ./internal/workerctl` passed in `/tmp/deploy-sc1-vet.log`.
The compiled isolated `TestWorkerCLICommandFreshnessReadThroughSSH` scenario passed
in 146.118s in `/tmp/deploy-sc1-cli.log`; it exercises two timing updates,
permission narrowing, explicit command re-enable and both workers' ordinary
apply/resume/status/plan with the new planner. This is offline software evidence.

Documentation links, generated field inventory and whitespace checks passed.
Logs, the completed checkpoint and an eight-file SC1 SHA-256 inventory are in
`dist/workspaces/shared-configuration-sc1-evidence/`. The step-50 inventory is
retained unchanged as historical evidence. No new full `make test`, race,
host/VM or live qualification gate is claimed for this planner-only change.
SC2–SC8 remain implementation work; SC1 does not increment ordinary YAML step 50.

## Shared configuration SC2: disabled-command producer policy

SC2 implements ordinary YAML step 51 for existing unrecovered Telegram-only
command gateways. Effective producer policy uses typed receipts 34/39 and fresh
notification qualification; equivalent explicit/default declarations retain exact
runtime bytes and delivery activation. Both helpers prove capability before a
pause. Retained command-aware backup scope inspection preserves declaration and
command-activity ancestry across repeated updates and independent renewal.

Focused config, worker, installer, coordinator and backup tests passed in
`/tmp/deploy-sc2-final-focused.log` (0.003s, 1.181s, 8.061s, 5.044s, 0.188s).
Coverage includes both intake modes, quota capacity, settled delivery queues,
queued commands, saved results/replies, reduced receiver permissions, scoped
context access, LED output and foreign clients, exact retries, missing/corrupt
pins, original observations and reporting ownership. The completed-declaration
retry check passed in `/tmp/deploy-sc2-retry-final.log` (0.047s).

Both compiled isolated SSH producer scenarios passed in 274.401s, in
`/tmp/deploy-sc2-cli-pass.log`. They exercise equivalent declarations in both
directions, quota/access/default changes with qualification, narrowed permissions,
explicit re-enable, original receiver/reporting receipt preservation and both
workers' apply/resume/status/plan. The final dispatch checks passed in 3.465s
(`/tmp/deploy-sc2-dispatch-final.log`); the complete coordinator suite excluding
`^TestWorkerCLI` passed in 71.619s (`/tmp/deploy-sc2-workerctl-final.log`). Final
`go vet ./...` passed (`/tmp/deploy-sc2-vet-final.log`). Documentation links,
generated field inventory and whitespace checks passed.

All four existing read/mutation timing and budget compiled CLI regressions passed
in 374.330s (`/tmp/deploy-sc2-cli-regression.log`). The regular
`go test -timeout=35m ./... -skip '^TestWorkerCLI'` run and chained `go vet ./...`
passed (`/tmp/deploy-sc2-regular.log`): installer 1166.924s, worker 426.271s,
backup 209.852s and coordinator 54.648s. It began before the final coordinator
dispatch fix; the complete final coordinator suite, six relevant compiled CLI
scenarios and final vet above cover that source separately. Other compiled CLI
scenarios were excluded; this is not the full milestone `make test` gate.
Earlier CLI attempts exposed retained scope ancestry, completed-declaration retry
and staged-handler dispatch issues; they are diagnostic failures, not passing
evidence. Fixture qualification remains offline software evidence. Race and live/manual qualification remain deferred.

SC2 is complete. Logs, the final checkpoint and a SHA-256 inventory of final
changed-working-tree Go/docs files are retained in
`dist/workspaces/shared-configuration-sc2-evidence/`. That inventory includes
pre-existing step-50/SC1 changes; their historical inventories remain unchanged.
No staging or commits were made.

## Shared configuration SC3: routing, report selection and derived freshness

SC3 implements ordinary YAML step 52 for unrecovered shared gateways. Telegram-only
command gateways can disable intake and apply route definitions or derived backup
freshness. Production report-route selection supports command-free and disabled-
command gateways through either worker. Existing explicit permission retains the
exact gateway runtime and qualification; effective default permission changes
require settled delivery messages and fresh notification qualification. Frozen
backup exports must settle before selection. Original handoff/owner/binding and
receiver authority remain immutable; only future exports select the new route.

Backup scope 24 and a compact SQL reference retain report-route authority, with a
permanent initialization marker so lost records/tables cannot fall back to an old
audience. Scope 25 coordinates derived freshness with capture/report fences, both
runtime files and the archive checkpoint. Notification renewal does not activate
backup capture or command intake. Route receipts 33/38 retain queued commands,
saved replies, original observations and LED/foreign-client disposition.

Focused config, worker, installer, backup and coordinator checks passed in
`/tmp/deploy-sc3-focused4.log` (0.004s, 2.054s, 16.272s, 6.035s, 14.293s).
Final history/compatibility checks passed in `/tmp/deploy-sc3-history.log` (4.613s /
14.000s). Complete backup and coordinator suites passed in
`/tmp/deploy-sc3-final-backup-coordinator.log` (204.537s / 63.771s). Later focused
checks cover missing SQL rows/tables and scope files, plus alternating routing,
derived freshness, budgets and producer policy:
`/tmp/deploy-sc3-missing-authority-final.log` (4.048s) and
`/tmp/deploy-sc3-alternating-history.log` (0.291s). The complete final backup rerun
after the initialization-marker guard passed in 173.508s:
`/tmp/deploy-sc3-backup-final.log`.

Compiled isolated SSH scenarios passed:

- Command-free explicit/default report selection, both entry points, repeated
  effective changes and unchanged original handoff: 140.620s outer / 136.380s
  fixture. This scenario passed in `/tmp/deploy-sc3-cli3.log`; that mixed run's
  command scenarios failed because the test attempted command re-enable through
  the backup worker before applying the notification toggle.
- Final command routing in read and mutation modes: 248.165s,
  `/tmp/deploy-sc3-command-cli-final.log`. They exercise both entry points,
  route definitions, repeated report selection, derived freshness, reduced
  permissions, notification qualification, explicit command re-enable, retained
  receiver/handoff and refusal to activate unqualified backup capture.
- Existing producer/read and timing/mutation CLI regressions: 234.410s,
  `/tmp/deploy-sc3-cli-regression.log`.

The CLI runs preceded the last missing-table initialization-marker guard; the
final focused and full backup checks cover that guard. Final `go vet ./...`, docs
links, generated field inventory and whitespace checks passed. These fixtures
are offline software evidence, not live qualification.

The broad regular run excluding `^TestWorkerCLI` began before final corrections.
Its early backup failure exposed a nil declaration in an older shared-setup
fixture; the compatibility fix and final complete backup/coordinator runs above
replace that package result. Earlier CLI failures exposed status/history route
assumptions and a missing delivery dispatch case; their logs are diagnostic
failures. All other broad packages passed, including installer 1311.207s,
worker 387.063s and coordinator 64.264s (`/tmp/deploy-sc3-regular.log`). The
corrected complete backup run above passed on final guard code. No full final-
source milestone `make test`/race gate is claimed. Race and live/manual
qualification remain deferred.

SC3 is complete. Logs, the final checkpoint and changed-working-tree SHA-256
inventory are retained in `dist/workspaces/shared-configuration-sc3-evidence/`.
That inventory includes pre-existing step-50/SC1/SC2 edits; their historical
inventories remain unchanged. No staging or commits were made.


## Shared configuration SC4: provider references and destinations

SC4 implements ordinary YAML step 53. Disabled Telegram-only command owners can
rotate same-bot references or change fixed alert destinations without changing
receiver/cursor/reply authority. Owned direct Signal gateways can select private
references and recipients while retaining their account/link/inbox/service and
artifacts. Command profile retirement, metadata/new command authority, native
intake, account/service replacement and recovered variants retain separate
admission/lifecycle dependencies.

The worker tests cover queued ordinary delivery for same-destination rotations,
settled-message refusal for changed destinations, exact disabled command heads,
queued commands, saved results/replies, cursor and original owner retention.
Installer cases exercise publication interruptions, LED/foreign-client retention,
helper refusal before effects, Signal same-account enforcement, immutable approval
publication and historical approval loss. Coordinator cases cover repeated
read/mutation updates, original receiver/permission restrictions, changed old/new
files and exact graph retries. Backup scope tests retain reporting fences,
private exclusions and original handoff through lost replies.

Compiled offline CLI scenarios run real helpers, private APIs, SQLite and service
processes in isolated mount/network namespaces. Read and mutation Telegram command
scenarios rotate tokens, change an alert chat, narrow permissions, qualify and
explicitly re-enable intake. Native Signal uses a synthetic executable that
emulates link/account/version/send operations without provider traffic. It covers
shared staged updates, repeated production reference/recipient changes, actual
relay sends to approved destinations, Signal-only and combined layouts, unused
Telegram profile addition/removal after native updates, fresh qualification and both workers'
apply/resume/status/plan. Original native and reporting receipts remain unchanged.
These are software orchestration checks; they do not supply live qualification.

Final logs and the working-tree source inventory are recorded in the checkpoint.
The broad regular run began before the last staged-history guard; the final
installer/coordinator runs and compiled CLI rerun cover that guard. Race, full
milestone acceptance and live provider/hardware observations remain deferred.


SC4 final results (2026-11-08, 22:19 Europe/Vienna):

- Focused final installer history/invariant checks: 23.525s; complete installer
  regression: 1487.687s. The full installer run began before the last missing-anchor
  invariant; the focused final cases and compiled workflows exercise that guard.
- Final complete coordinator: 60.737s. Config/provider/relay: 0.034s / 0.010s /
  9.453s. Expanded Signal backup scope interruption cases: 6.724s.
- Compiled final Telegram read/mutation provider scenarios: 196.926s. Native
  Signal-only/combined layouts: 181.295s; final Signal-only workflow including
  unused Telegram addition/removal, exact retained exclusions and stable native
  process: 300.828s.
- Broad regular run excluding `^TestWorkerCLI`: all runtime packages passed,
  including worker 370.533s, backup 209.601s and installer 1524.754s. Its earlier
  stale generated-reference failure is superseded by regeneration, the complete
  final coordinator suite and the final documentation check.
- Final vet, field inventory/reference, 274 local links and whitespace passed.

The checkpoint lists exact logs. Final copies and source inventory are retained
under `dist/workspaces/shared-configuration-sc4-evidence/`; existing SC1–SC3
snapshots and `dist/checkpoints/` remain unchanged. No staging or commits were made.


## Shared configuration SC5: worker and reporting activity

SC5 implements ordinary YAML step 54. Either worker coordinates the local shared
activity controls. A disable fences capture and report production before gateway
pause/removal. Restoration starts verification and requires new notification
observations before delivery/report triggers resume; capture qualification, a new
manual backup and explicit activation remain separate. Command intake, receiver,
producer identity, reporting handoff, archive/source keys, credential exclusions,
native Signal lifetime and LED permission/history remain retained.

The coordinator pins the full declaration as well as its notification scope.
Installer restoration anchors also invalidate a previously qualified verification
manifest without a delivery owner. File/SQL and service stop/start interruptions
resume exact phases. Corrupt or missing histories, changed retry policy, active
command enable requests, additional producers and recovered authority fail closed.
The gateway can stop without source access, a new image or lingering; restoration
retains normal activation prerequisites. Actually unbound gateways retain their
separate lifecycle.

Validation completed 2026-11-09, 00:32 Europe/Vienna. Evidence is retained under
`dist/workspaces/shared-configuration-sc5-evidence/`:

| Evidence | Result |
| --- | --- |
| `final-cli.log` | Four compiled isolated scenarios passed, 271.021s: staged/delivery, owned Signal-only, Telegram read and mutation; all activity controls, both workers' apply/resume/status/plan, retained cutover/receiver, explicit intake restore |
| `staged-terminal-cli-final.log` | Staged restoration through actual terminal qualification and first delivery, then repeated activity cycles; passed, 98.876s |
| `coordinator-final.log` | Complete coordinator suite excluding `^TestWorkerCLI`; passed, 49.449s; includes no-linger stop prerequisites and unbound delegation |
| `backup-final.log` | Complete backup suite; passed, 206.657s |
| `installer-final.log` | Affected installer, managed delivery, pause/renewal, command, provider/history and report-profile regression; passed, 19.791s |
| `anchors-and-reference-final.log` | Focused restoration, queue/command preservation, LED permission/foreign clients, qualification and field-reference checks; passed |
| `config-provider-relay-final.log` | Complete config/provider/relay checks; passed, 0.024s / 0.008s / 10.522s |
| `vet.log` | Vet passed for config, backup, installer and coordinator |

The initial restricted-sandbox runs could not exercise Unix sockets or the
operator cache. They are retained as diagnostics; `regression.log` was stopped
and is not passing evidence. Replacement regressions used local socket-capable
execution and an isolated writable cache. The entire installer suite was not
rerun for SC5; the affected workflows and compiled service scenarios define this
validation boundary. All evidence and provider observations are synthetic; no
live/manual qualification or race run was performed. SC6–SC8 remain separate.
