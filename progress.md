# Progress checkpoint

## Implemented: native libsignal direct-alert preview (2026-11-15)

Fresh Signal setup now selects a separate `deploy-signal-native` Go/CGO child,
using checksum-pinned signal-go bindings and Rust libsignal 0.96.4 for Linux
amd64/ARM64. Deploy's main module and CGO=0 helpers retain their existing build.
The owned Unix relay, executable/account pins, uncertainty fences and recipient
approvals remain in Deploy. Historical signal-cli pins stay distinct; existing
signal-cli account state is not imported or silently relinked.

The initial surface is fresh named-device linking, local public identity probes,
direct text alerts to recipient ACI UUIDs and receive/session/prekey maintenance.
Phone-number discovery, groups, attachments, history transfer and Signal commands
are outside this preview. Private native state has an exclusive child lock,
strict file checks and separately synced started/completed link markers. Interrupted
linking cannot automatically repeat. The local key seals the account blob, not
the whole SQLite database; all state remains credential material.

The separate build script verifies source and native-library checksums on download
and cache use, tests the SDK/adapter without a real Signal account, checks the
actual relay version-probe grammar, records dynamic dependencies and disables
the executable stack. Both binaries build; the verified ABI floor is glibc 2.39.
ARM64 FFI execution under emulation is diagnostic, not native Pi qualification.
The [transport design](docs/design/signal-native.md), worker guide, acceptance
gate, live checklist and persisted-format ledger describe this boundary.

Full regular regression passes, including the complete installer package
(2133.308s) and compiled worker CLI package (2933.867s). Focused
native/fresh-service/setup race tests, offline SDK/adapter race tests, six build
input-integrity tests, full-module/adapter vet and documentation/reference checks
also pass. Under Cortex-A72 emulation, all 57 FFI tests and all 11 top-level
adapter tests pass; no native Pi or real Signal qualification is claimed.
Results and diagnostic attempts are recorded in
[validation](docs/development/validation.md). Builds/logs are separate in
`dist/signal-native/`.
The frozen `dist/first-release-final/` Telegram candidate remains unchanged and
does not contain or qualify this new preview. Actual account linking, message
visibility, outage/reboot behavior and native Pi resources remain operator tests.

## Completed: critical-review fixes (2026-11-14)

All three review findings and one further actual runtime blocker are fixed:

- Setup reuses exact preloaded images with the missing-image pull policy. Real
  network-isolated Podman checks pass for both architectures and still reject a
  missing digest; the old policy's failure is retained as a regression control.
- Portable-kit verification reads OCI layers and requires the effective embedded
  executable to match the catalog helper. Replacements, compression, whiteouts
  and invalid helper paths are covered; both real mixed-build pairs are refused.
- Verify-only opens the existing lock read-only with shared locking, writes
  nothing and succeeds on both synthetic and actual read-only kits.
- Setup and capture use an explicit nonzero worker UID/GID with keep-id and a
  proc-only mask exception for the nested validator. All capabilities remain
  dropped; no new privileges, private namespaces and a read-only root remain
  enforced. Other containers receive no proc exception. The actual native amd64
  image passes isolated SQLite validation, SSH user lookup and host file ownership
  checks. Probe cgroups were disabled; actual manager/cgroup qualification remains
  pending.

Fresh full regular tests/vet and the audited core race gate passed on the frozen
Go source. Regular: 8041 passing test events and 83 recorded skips;
core package race: 3897 passes and 39 skips. All 41 compiled
CLI scenarios passed in both runs. The result audit now requires 15 core roots,
including setup and the actual Quadlet generator, plus all 55 installer/50 runtime
race cases and three uncached offline native-helper recovery fixtures. Valid Go
cache results were reused where applicable. Eight image-kit tests, twelve gate
audit tests and final documentation/reference checks passed.

The replacement candidate is `dist/first-release-final/` and
`dist/first-release-final.tar.gz`. Both static helpers and OCI images were rebuilt,
matched and loaded under their catalog digests in a fresh private store. Exact
source, patch, commands/results, diagnostic failures and checksums are recorded in
`dist/workspaces/first-release-review-fixes-evidence/` and the candidate.
The previous reviewed kit is retained as `dist/first-release-before-review-fixes/`.
An intermediate kit and deliberately stopped test runs before the validator fix
remain diagnostic; none are counted as final gate passes. A later concurrent
broad-race attempt failed LED-output and Signal-only preview workflows. Three
focused LED runs and one complete Signal run passed with diagnostic overlays,
but did not establish the original cause. The failures are retained separately;
no concurrent-stress pass or production fix for them is claimed. The final
mandatory race gate ran after the regular gate.

ARM64 helper/tool smoke execution was emulated. Its nested validator failed at
namespace creation under emulation; that failed probe is retained, not a pass.
Native ARM64, live providers, actual systemd/cgroups, physical LEDs and real
application restore observations remain in the operator's
[live checklist](docs/development/first-release-live.md). Extended whole-module
preview race stress remains incomplete. No staging, commit, publication, fixture
cleanup or subagents.

## Completed: first-release software consolidation (2026-11-14)

The agreed implementation steps 1–6 are complete. The operator confirmed that
existing installations/snapshots are disposable fixtures and will perform live
qualification separately. The [first-release contract](docs/plans/first-release.md)
supersedes SC6 as the immediate priority; SC6/SC7/SC8 remain deferred backlog.

1. Core scope is backups plus Telegram on one shared host/UID, including explicit
   fixed-configuration recovery. Commands, direct Signal and fixed LEDs are
   optional previews; general recovered updates, identity expansion and arbitrary
   combinations are deferred.
2. The [compatibility ledger](docs/development/persisted-formats.md) records the
   fixture-only baseline. Existing readers/digests remain intact. New pilot
   coordinator journals separate format version 2 from explicit operation kinds.
3. Shared classification, typed operation selection, common predecessor validation
   and ordered phase execution retain explicit domain ownership and safety checks.
4. Producer policy and shared activity use that machinery. Staged edits use the
   full compiled producer validator. Equivalent declarations retain their gateway
   after independently applied backup-only policy, with exact canonical/private
   input/scope checks. Atomic journal replacement during startup uses bounded
   fresh-path JSON read retries with all file safety checks repeated; direct opens
   and locks are unchanged. Other families retain their existing adapters.
5. Full regular/vet and the audited core race matrix passed. All 41 compiled CLI
   scenarios passed in regular/race runs; required audits passed for 13 core,
   55 installer and 50 runtime roots. Three additional
   offline native-helper fixed-recovery fixtures passed under race and their
   required-result audit passed. Optional skipped environments remain recorded.
6. Static amd64/ARM64 helpers and pinned backup images are packaged in
   `dist/first-release-before-review-fixes/`, with a verified catalog and portable OCI archives.
   Both images contain the exact final helpers, passed offline smoke checks and
   loaded under their catalog identities in a new empty store. ARM64 smoke
   execution was emulated; it is not native Pi qualification.

Final regular package seconds: backup 220.121, installer 1815.443,
runtime 412.447, coordinator 2533.58.
Race seconds: full backup 2818.344 and coordinator 3431.192
(their valid caches were reused by the final scoped command); selected core
installer 1500.513 and runtime 242.568.
The original race attempt exceeded an eight-minute child-fixture budget; test
limits became 15 minutes/16 minutes. A subsequent run exposed an atomic journal
replacement/startup read race. Its deterministic regression fails without the
bounded read retry and passes with it; hardlinks, unsafe permissions, repeated
replacement and mutating opens remain rejected. The final regular/vet/core-race
gates and packaged binaries include this production fix. Earlier attempts are
retained as diagnostic evidence.

The extended whole-module race attempt was deliberately stopped in installer and
runtime preview/recovery stress; it did not pass. That matrix included deferred
command/Signal/LED work and exceeded the intended core maintenance cost. The
mandatory core gate instead runs full other packages plus the explicit 55/50
service lists; every required case must actually pass. No actual fixture failure
or data-race warning was ignored. Full regular coverage remains mandatory.

The permanent `make first-release-software-check` records JSON results and fails
if mandatory core cases/packages or native recovery cases are missing/skipped.
`make first-release-image-kit` requires core artifacts and preserves exact OCI
manifest/config/layer digests. Python corruption/gate-audit tests and final
local documentation/reference checks pass.

Evidence and exact commands/results are in
`dist/workspaces/first-release-consolidation-evidence/`. Its final manifest,
source inventory, implementation patch and candidate checksums identify the
reviewable source/artifacts. Superseded failures/timeouts remain diagnostic,
not passing evidence. The earlier `dist/first-release/` package is superseded.

**Next: operator live tests** from
[the checklist](docs/development/first-release-live.md). No live provider, actual
user-manager, native ARM64, physical LED or real application restore observation
has been claimed. No staging, commit, publication, fixture cleanup or subagents.

## Previous work: shared configuration SC5 (step 54)

Both short worker commands now coordinate `notification_worker.enabled`,
`backup_worker.enabled` and `backup_worker.notifications.enabled` for the retained
local shared installation. Any disable fences and stops capture, health,
maintenance and report production before gateway delivery is paused. The gateway
service is removed only for its own disable. Queues, archive, source keys,
producer generations, original owner/cutover, receiver/command history, credential
exclusions and native Signal lifetime remain retained. LED cleanup affects only
owned output and keeps original permission, bindings, incidents and foreign clients.

A typed restoration anchor forces a new observation cycle, including a previously
qualified verification-only gateway. Existing delivery resumes after fresh
notification qualification; enabled command intake or an unadmitted enable request
must be disabled/applied separately before activity. Restoring reporting cannot
re-enable commands. Backup qualification binds the activity receipt, and capture
activation needs a new manual backup begun after restoration. Explicit uninstall,
missing activity history, changed full declarations and recovery do not supply
restoration authority. Recovered variants remain SC6/SC7.

Durable coordinator, setup-file and SQL phases retain exact stop/start/commit
retries. The full declaration stays pinned even when a disabled dependency drops
out of the notification fingerprint. Both workers inspect the canonical completed
receipt; no source enrollment, replacement handoff or legacy fallback occurs.

SC5 validation/evidence is under
`dist/workspaces/shared-configuration-sc5-evidence/`:

- Four compiled isolated CLI scenarios passed (271.021s): staged/delivering,
  owned Signal-only, Telegram read and mutation command histories. They exercise
  all three activity controls and both workers' apply/resume/status/plan, fresh
  terminal qualification, unchanged receiver/cutover and explicit intake restore.
- Final staged terminal qualification scenario passed (98.876s); this includes
  restoring a gateway before its first delivery admission.
- Complete final coordinator suite excluding `^TestWorkerCLI` passed (49.449s),
  including stop prerequisites without lingering/source tools/image, unbound
  delegation, complete-declaration retry pins and missing history refusal.
- Complete backup suite passed (206.657s). Affected installer/delivery/command/
  report-profile regression tests passed (19.791s); focused restoration-anchor,
  queued command, LED and qualification checks passed separately.
- Complete config/provider/relay suites passed (0.024s / 0.008s / 10.522s).
  Vet, generated field reference and whitespace checks passed.
- The initial sandbox-only broad run was stopped because its socket fixtures
  were blocked. It is retained as diagnostic evidence, not a passing regression.
  Replacement checks used the required local test capabilities and an isolated
  writable cache. SC5 did not rerun the entire installer suite; affected installer
  workflows and compiled service scenarios are the SC5 validation boundary.

Managed `ActivityRestoration` anchors and delivery-admission version 4 bind the
original pause through suspension/restoration. Backup activity version 2 retains
its file/SQL head, dependency inventory and restoration time; future recovery and
composition work must preserve these histories. No staging, commits, race run or
live/manual qualification were performed.

## Previous work: shared configuration SC4 (step 53)

Unrecovered Telegram-only command gateways support same-bot private token/chat
reference rotation and fixed alert destination changes after a separate
command-disable/apply. Same-destination rotations retain queued delivery;
destination changes require settled delivery messages. Receipts 35/40 and both
executable capability checks preserve the original receiver, reduced permissions,
cursor, queued commands, saved results/replies, reporting handoff and LED/foreign
client state. Fresh qualification resumes delivery; intake needs explicit re-enable.
Admitted profile removal, account/name changes, new bots and command audiences
retain their separate identity/admission/disposition requirements. The existing
command-free unused Telegram profile workflow beside owned Signal remains bounded.

Owned direct Signal gateways with the existing local backup support same-account
private references and recipient changes before activation and on unrecovered
command-free production owners. Production changes pause for fresh qualification;
changed destinations require settled delivery messages. The original account
bytes, link, native account/inbox, service/socket/unit, helper and native CLI remain.
Immutable recipient approvals select each send's exact destination. Gateway,
helper and native executable capability checks precede production effects.

Both workers retain original bootstrap and reporting proofs after repeated
updates. Private exclusions include original, staged and production reference
sets; staged native provider changes also retain a manifest-anchored credential
history. Missing current/historical approvals, changed files or damaged history
fail closed. Explicit service repair uses the original setup and retained selected
references; it cannot relink or replace an account.

SC5 shared activity is integrated above. SC6/SC7 recovered variants, SC8 composition, new
command authority and Signal account/service lifetime work remain separate.
Race and live/manual qualification remain deferred. No staging or commits were made.

SC4 verification:

- Final focused provider/history checks passed (installer 23.525s):
  `/tmp/deploy-sc4-final-history-invariant.log`. They include missing current and
  historical native approvals and removed-anchor refusal before repair/status.
- Complete final config/provider/relay checks passed (0.034s / 0.010s / 9.453s):
  `/tmp/deploy-sc4-final-config-provider-relay.log`. Expanded Signal backup scope
  interruption checks passed (6.724s): `/tmp/deploy-sc4-signal-backup.log`.
- Complete coordinator suite passed (60.737s):
  `/tmp/deploy-sc4-coordinator-source-final.log`.
- Final compiled Telegram read/mutation command scenarios passed (196.926s):
  `/tmp/deploy-sc4-telegram-final-source.log`.
- Compiled native Signal-only/combined layouts passed (181.295s):
  `/tmp/deploy-sc4-native-shapes-final.log`. The final Signal-only scenario also
  verifies staged and repeated production updates, exact exclusions, stable native
  PID/start count, and unused Telegram addition/removal (300.828s):
  `/tmp/deploy-sc4-native-presence-final.log`.
- Complete installer regression suite passed (1487.687s):
  `/tmp/deploy-sc4-final-installer.log`. It began before the final missing-anchor
  invariant; the final focused installer checks and compiled CLI scenarios cover
  that invariant.
- Broad regular checks excluding `^TestWorkerCLI` passed all runtime packages,
  including worker 370.533s, backup 209.601s and installer 1524.754s. Its coordinator
  field-reference check ran before regeneration and reported stale documentation;
  the generated reference and complete final coordinator check above replace that
  result. Log: `/tmp/deploy-sc4-regular.log`.
- Final vet, generated field reference, 274 local documentation links and whitespace
  checks passed. Logs: `/tmp/deploy-sc4-vet-source-final.log` and
  `/tmp/deploy-sc4-docs-final.log`.
- Logs, documentation snapshots and a final changed-working-tree SHA-256 inventory
  are retained in `dist/workspaces/shared-configuration-sc4-evidence/`. The
  inventory includes pre-existing SC1–SC3 work; earlier evidence is unchanged.

This is scoped software validation, not the complete milestone `make test`/race
or live provider/hardware acceptance gate.

## Previous work: shared configuration SC3 (step 52)

SC3 adds disabled-command route edits, production backup report-route selection
for command-free and disabled-command gateways, and disabled-command derived
freshness. Both worker entry points converge. Route edits preserve the exact
interaction runtime and require settled delivery messages. Report selection
requires an applied route and settled frozen backup exports; explicit producers
must already allow it. Effective default permission changes pause for notification
qualification;
an explicitly allowed route retains runtime and qualification.

Backup scope 24 and a compact SQL reference retain the original handoff, owner
and pipeline binding while selecting the route for future exports. Frozen messages
and command replies keep their original audiences. Status and continued reporting
check the typed route history; missing SQL/file authority fails closed. Scope 25
publishes command-bearing derived freshness, with capture/report fences, both
backup runtime files and the archive checkpoint. Notification qualification and
backup capture qualification/activation remain separate. New route receipts 33/38
and executable capability checks retain receiver restrictions, saved results,
observations and LED/foreign-client state. Commands require explicit re-enable.

SC3 verification:

- Expanded config, worker, installer, backup and coordinator tests passed:
  `/tmp/deploy-sc3-focused4.log`.
- Complete backup/coordinator suites passed (204.537s / 63.771s):
  `/tmp/deploy-sc3-final-backup-coordinator.log`. Final history, missing SQL/file
  authority and alternating-policy checks also passed. The complete final backup
  rerun after the initialization-marker guard passed (173.508s):
  `/tmp/deploy-sc3-backup-final.log`.
- Command-free report selection passed (140.620s) in `/tmp/deploy-sc3-cli3.log`.
  The other scenarios in that diagnostic run had a test-ordering error; the
  corrected read/mutation routing scenarios passed (248.165s) in
  `/tmp/deploy-sc3-command-cli-final.log`.
- Existing producer/read and timing/mutation compiled CLI regressions passed
  (234.410s): `/tmp/deploy-sc3-cli-regression.log`.
- Final vet, documentation links, generated field inventory and whitespace
  checks passed.
- The broad regular run excluding `^TestWorkerCLI` finished: installer 1311.207s,
  worker 387.063s and coordinator 64.264s passed. Its earlier backup nil-declaration
  failure was fixed; the complete final backup and coordinator checks above
  replace that result. Log: `/tmp/deploy-sc3-regular.log`.
- Logs, this checkpoint and a final changed-working-tree SHA-256 inventory are
  retained in `dist/workspaces/shared-configuration-sc3-evidence/`. The inventory
  includes pre-existing step-50/SC1/SC2 work; historical evidence is unchanged.

CLI orchestration passed before the final missing-table guard; final backup tests
cover that guard. This is scoped validation, not the complete milestone
`make test`/race gate. Recovered and Signal command variants, provider replacement and
shared activity remain outside SC3. Race and live/manual qualification remain
deferred. No staging or commits were made.

## Completed: shared configuration SC2 (step 51)

Existing unrecovered Telegram-only gateways with admitted local backup commands
now support quota, requiredness, allowed routes, policy health, context capabilities
and explicit/default producer declarations while intake is disabled. Effective
updates pause delivery, advance both scopes and require notification qualification;
commands are re-enabled only by a later explicit YAML apply. Equivalent producer
declarations retain runtime bytes, activation, observations and qualification.

The implementation keeps the original producer and receiver, SQL command head,
reduced actor/subject permissions, queued commands, saved results/replies, original
reporting handoff, original observations and LED/foreign-client state. Quota
reductions must fit retained work; access changes require settled delivery messages.
Context policy cannot expand receiver authority. New typed receipts 34/39 and
executable capability checks protect effective updates. Retained command-aware
scope inspection supports declaration history, repeated updates, independent
renewal and later command activity. Exact retries pin both notification and full
backup declarations; completed declarations cannot replay over later edits.

SC2 verification passed:

- Focused config, worker, installer, coordinator and backup checks passed:
  `/tmp/deploy-sc2-final-focused.log`.
- Final dispatch checks passed (3.465s); the complete coordinator suite excluding
  `^TestWorkerCLI` passed (71.619s): `/tmp/deploy-sc2-dispatch-final.log` and
  `/tmp/deploy-sc2-workerctl-final.log`.
- Both compiled isolated SSH producer scenarios passed (274.401s):
  `/tmp/deploy-sc2-cli-pass.log`.
- Final `go vet ./...`, documentation links, generated field inventory and
  whitespace checks passed.
- All four existing read/mutation timing and budget compiled CLI regressions
  passed (374.330s): `/tmp/deploy-sc2-cli-regression.log`.
- Regular `go test -timeout=35m ./... -skip '^TestWorkerCLI'` and `go vet ./...`
  passed: `/tmp/deploy-sc2-regular.log` (installer 1166.924s, worker 426.271s,
  backup 209.852s, coordinator 54.648s). This run began before the final coordinator
  dispatch fix; the complete final coordinator suite and six CLI scenarios above
  verify that source separately.
- Logs, checkpoint and final changed-working-tree SHA-256 inventory are retained
  in `dist/workspaces/shared-configuration-sc2-evidence/`. The inventory includes
  existing step-50/SC1 work; their historical evidence remains unchanged.

Other compiled CLI scenarios were excluded from the regular run; this is not the
full milestone `make test`/race gate. Race and live/manual qualification remain
deferred. No staging or commits were made.

Recovered/Signal command migrations, new identities, provider changes, route
definitions, report-route selection and
derived backup freshness remain outside SC2. See the
[shared configuration plan](docs/plans/shared-configuration.md).

## Completed: shared configuration SC1

The [shared configuration matrix and plan](docs/plans/shared-configuration.md)
defines V0/VU/A0/AU/AD/AE/Q/R0/RD/RE states, current support and missing workflows,
queue/ownership/qualification prerequisites, preservation contracts and SC2–SC8
implementation dependencies. SC1 adds read-only planner guidance; it does not
implement the pending migrations or add runtime admission authority.

Notification `plan` now distinguishes unsupported producer, routing/freshness,
provider/destination, shared activity and recovered changes. Implemented limits
and explicit timing updates with active commands explain the separate disable/apply
prerequisite. Missing migrations explain that disabling alone is insufficient.
Backup planning directs gateway-relevant edits to notification planning because
backup inspection does not establish command/recovery authority. Existing pending,
drift, scope, helper and path checks retain precedence; no-op and unbound planning
keep their previous behavior. Public JSON fields are unchanged.

SC1 verification passed:

- 130 state/change matrix cases plus conditional, read-only, redaction, no-op,
  pending/drift/helper and backup-plan checks: `/tmp/deploy-sc1-planning.log`
  (focused package run: 0.066s).
- Coordinator regular tests excluding `^TestWorkerCLI`: 42.850s,
  `/tmp/deploy-sc1-workerctl.log`; `go vet ./internal/workerctl` passed.
- Compiled isolated read-mode SSH timing workflow: 146.118s,
  `/tmp/deploy-sc1-cli.log`, including both workers' apply/resume/status/plan.
- Documentation links, generated field inventory and whitespace checks passed.
- Logs, checkpoint and SC1 file SHA-256 inventory are retained in
  `dist/workspaces/shared-configuration-sc1-evidence/`.

These are SC1 checks, not a new full `make test`/race gate. The original step-50
source/evidence inventory remains unchanged. Race and live/manual qualification
remain deferred.

## Completed: step 50 (historical verification)

An unrecovered Telegram gateway with admitted local backup commands can change
heartbeat/evidence thresholds in an existing explicit
`notification_worker.producers.backup-worker` declaration:

1. Disable command intake in YAML and apply.
2. Change only `max_silence_seconds` / `max_evidence_seconds`, plan and apply.
3. Qualify the revised notification runtime and apply to resume delivery.
4. Explicitly enable commands and apply when wanted.

The implementation retains the original receiver and permission restrictions,
reporting/delivery ownership, original observations, queued messages and commands,
saved results/replies and LED disposition. Separate typed history pins the exact
command authority. Both installed helpers must support timing migration before
review permits a delivery pause. New producer declarations, other producer policy,
provider/audience changes, recovered gateways and Signal command intake remain
outside this step. Budget changes and timing changes remain separate operations.

## Step-50 verification

Focused declaration, storage, installer and coordinator tests pass, including
read/mutation modes, repeated changes, interruption/resume, changed retry inputs,
lost receiver authority, saved replies, original observations, alternating budget
changes, qualification renewals and LED/foreign-client retention.

- Focused log: `/tmp/deploy-yaml-step50-focused.log`.
- Compiled isolated SSH timing and budget scenarios passed in read and mutation
  modes (341.860s): `/tmp/deploy-yaml-step50-cli-final.log`.
- Documentation links and the generated public-field reference passed.
- `GOCACHE=dist/test-go-cache go test -timeout=35m ./... -skip '^TestWorkerCLI'`
  and `go vet ./...` passed: `/tmp/deploy-yaml-step50-regular.log`.
  The four relevant compiled CLI scenarios ran separately. Other compiled CLI
  scenarios were excluded from this run; this is not the full `make test` gate.
- Final installer/coordinator checks passed after cleanup (7.555s / 4.136s).
- Whitespace checks passed. Logs, this checkpoint and a SHA-256 source inventory
  are retained in `dist/workspaces/yaml-step50-evidence/`.
- Race tests and live/manual qualification remain deferred.

## Next work

SC1–SC5 are complete. The approved [first-release consolidation](docs/plans/first-release.md)
software work is complete. The next action is the operator live checklist.
SC6–SC8 remain deferred implementation work rather than prerequisites for the
core first release.
Step 49 is already integrated: do not reapply its integration script or copy its old workspace over
the root. Preserve existing work and `dist/checkpoints/`; no reset, cleanup,
staging or commit is authorized by this checkpoint. No subagents were used.

Remaining work includes recovered policy continuation and composition; provider identity/account lifetime changes; retired source identity reuse; command enrollment on
activated gateways and new authority/audiences; recovered/legacy qualification;
Signal intake and adoption/relinking; production LED mapping/device replacement;
helper and worker lifecycle changes; public-field acceptance and release/onboarding
work. Application local image builds/signing/SSH transfer, explicit private
networking, and uptime/telemetry are planned separately in the roadmap.

The user will perform live provider, Raspberry Pi/ARM64/LED and other host/hardware
qualification manually after implementation. Do not request live credentials or
count fixture evidence as live qualification. No current usability completion
percentage is asserted; the historical 84/84 software score is a different milestone.
