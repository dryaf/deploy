# Deploy architecture and complexity review

14 December 2026 · Review baseline from the working tree based on `f0c8d46`

## Implementation follow-up

The findings and line numbers below describe the pre-change snapshot.
The first consolidation pass introduced [typed worker observations](../../internal/workerctl/worker_status.go),
operation-specific monitor previews and a [short coordinator test target](README.md#local-worker-feedback).
Repeating the local probe with the same ARM64 artifact reduced helper input
from three transfers to one, or 36.94 MiB per refresh. Each role still runs
in a separate process. The grouped transport gives each status process 45
seconds. It shares no installed files or state across refreshes. The simulated
backup failure retained its diagnostic and both other roles remained visible.

The [policy selector](../../internal/workerctl/transition_selection.go) now
recognizes route edits. Remaining delivery candidates share a validated journal
read until a domain review may have taken effects. The installer shares
enrollment capability checks, the runtime uses named admission inputs and the
[backup scope mapping](../../internal/backup/notification_scope_kind.go)
preserves the existing numbers. The monitor consumes the receipt page from
the protocol package. Inventory validation still covers the whole file, with
more specific provider diagnostics. The original measurements below remain
the baseline for future work.

### Second consolidation pass

The [CLI entry point](../../internal/cli/main.go) now routes application,
worker and helper commands separately. Worker options and cancellation are
set up once. Legacy worker commands still own their signal handling.
The [installer](../../internal/notification/install/managed_files.go) uses
one check at 33 call sites for the executable and recovery helper. It checks
the executable first and preserves separate helper revisions and hashes.

The [shared policy mapping](../../internal/workerctl/shared_policy.go) ties
each journal child to its intent versions, backup scope and gateway operation.
Eight verification candidates share one journal and declaration read during
selection. A retry takes its operation from the validated journal. Versions
3, 6 and 13 still record unchanged runtime input. The [installer mapping](../../internal/notification/install/bootstrap_limits.go)
keeps validation, preflight and locked migration together for each of the
eight enrolled gateway operations. The existing journal phases are unchanged.

Testing the ordered candidates together exposed a conflict between provider
changes and first command enrollment. When enabling commands adds only the
account and bot name to an existing Telegram provider, the initial enrollment
validator now determines eligibility. Changing credentials at the same time
still fails. Errors from the combined coordinator stage use the common
`reconcileSharedPolicy` prefix.

Relative to the first pass, the three packages have 382 fewer non-test Go
lines and 115 more test lines. Using the same syntax-tree measurements,
`Main` went from 502 to 72 lines and `reconcileSharedPolicy` from 230 to 185.

### Third consolidation pass

The [installer lifecycle](../../internal/notification/install/managed_lifecycle.go)
now delegates [preparation](../../internal/notification/install/managed_prepare.go)
and [resumption](../../internal/notification/install/managed_resume.go) to
separate functions. Preparation reuses the verified predecessor runtime for
preflight. The stopped worker migration checks its predecessor again under
the installation lock. Publication closes the store and releases the lock
before startup. A lost start reply still requires health verification against
the published revision.

| Function | Lines before → after | Branch sites before → after |
| --- | ---: | ---: |
| `prepareExpected` | 535 → 227 | 152 → 61 |
| `resumeLocked` | 525 → 85 | 169 → 23 |
| `validateDeliveryProviderIntent` | 79 → 42 | 23 → 11 |

These figures include code moved into smaller functions. Across the three
packages the net change was 538 fewer non-test Go lines and 137 additional
test lines compared with the second pass.

The [coordinator mapping](../../internal/workerctl/delivery_policy.go) groups
each of 20 journal names with its declaration validator, installer change
and backup scope. The [installer](../../internal/notification/install/delivery_limits.go)
has 12 operations that can change a paused runtime. Declaration-only reviews
cannot apply a change. Direct credential rotation skips worker migration.
The [worker](../../internal/notification/worker/delivery_policy.go) requires
the exact retained command history for command operations. Receipt numbers
and the extra LED evidence remain compatible with existing journals. Some
rejections of mixed command policy changes now share a diagnostic.

### Fourth consolidation pass

The [backup coordinator](../../internal/backup/worker_setup_host.go) checks
fresh recovery before acquiring the setup lock. It retains the lock through
the final reply. A retry checks the original request hash before applying
pending changes. [Producer reservation](../../internal/backup/setup_reservation.go)
now builds one response for fresh, changed and pending setup requests.
Notification migration keeps its earlier admission check and separate reply.

The [runtime commands](../../internal/backup/worker_operations.go) share a
list of allowed options for recognition and validation. Remote execution
forwards explicitly supplied options, including false values. Local execution
opens the archive only for commands that need it.

The [inventory parser](../../internal/config/worker_inventory.go) resolves
references after applying each host's defaults. It still validates the entire
inventory. Provider inputs, routes, command bindings, LEDs and permissions
have separate checks. An omitted monitor target list still inherits backup
sources. An explicitly empty list stays empty.

| Function | Lines before → after | Branch sites before → after |
| --- | ---: | ---: |
| `WorkerSetupCoordinator` | 461 → 80 | 137 → 21 |
| `runWorkerOperation` | 545 → 19 | 137 → 4 |
| `normalizeNotification` | 261 → 25 | 84 → 7 |
| `normalizeMonitor` | 221 → 135 | 69 → 36 |
| `normalizeWorker` | 196 → 115 | 60 → 31 |

These entry points delegate work to smaller functions. Including those
functions, the eight changed production files went from 1,025 to 964 branch
sites. The pass added 59 net production lines and 143 test lines.

## Decision

Keep one Go module and the existing operator executable. Keep the application
release path small. **Stop expanding the combinations of worker updates** until
the existing operations have a single place to decide which change is being
requested. The immediate user-facing fixes are smaller and can ship separately.

Deploy has inventory, remote inspection and desired state in common with
Ansible. Its value lies in a fixed set of operations with specific proofs of
success. A Go app can still be described by a name and a server. There is no
need for a general task language, plugins, an extra orchestrator or a new
persistent agent. The main source of growth is supporting many combinations of
previous installation, requested policy, delivery authority and interrupted step.

Use the [first-release scope](../plans/first-release.md) as the product boundary.
Prioritize a few rootless app hosts, one Pi, capture and restore, monitoring and
a shared gateway. Keep existing specialist operations available. Defer new
combinations of command permissions, provider changes, LED changes and recovered
installations. Every extra combination has to work after interruption as well.

| Priority | Finding | First useful change | Change risk |
| --- | --- | --- | --- |
| 1 | Monitor preview describes installation even for removal | Generate actions per operation and test offline | Low |
| 1 | Combined status loses actionable errors and can send 111 MiB of helpers | Return typed observations, then reuse one transfer per identical helper and host | Low for projection, medium for transport |
| 1 | Most coordinator test time goes into compiled workflows | Separate fast feedback from qualification and measure fixture phases | Low |
| 2 | Plan, apply and resume select policy changes in several places | Extend the existing typed selector to one additional family | Medium to high |
| 2 | Backup and gateway encode the same operations in different ways | Name the existing scope variants and isolate their decoding | Medium |
| 2 | Monitor imports the gateway runtime for a response type | Move the response to the protocol package | Low |
| 3 | Unrelated worker settings can block application release | Improve diagnostics first, decide validation scope explicitly | Low for diagnostics, high for semantics |

## Where the code lives

There are 29 internal packages in the local dependency graph of
`./cmd/deploy`. Three subtrees account for **91.2%** of the internal Go lines
in the review baseline.

| Directory under `internal/` | Go lines | Important distinction |
| --- | ---: | --- |
| `notification/` | 78,219 | Includes 37,864 in the runtime and 23,583 in the installer |
| `backup/` | 36,043 | Includes archive, restore, source helper and notification migrations |
| `workerctl/` | 24,612 | Local CLI, remote control, planning, recovery and web data collection |
| `config/` | 3,715 | Application and worker formats plus change validators |
| `deployment/` | 3,103 | Also embeds 1,505 lines across five shell files |
| `monitor/` | 2,569 | Installation code also lives in the coordinator |
| All other internal packages | 4,071 | Includes CLI, transport, filesystem, SQLite, Quadlet and web |
| **Total** | **152,332** | Counts physical lines including comments and blanks |

The baseline counts `internal/**/*.go` excluding `*_test.go`, `testutil/` and
`testdata/`. Tests alone add 130,046 Go lines under `internal/`. Scripts,
packaging and embedded assets are outside the baseline. Directory sizes indicate
where to read. They cannot establish how much code is removable or the full
cost of a feature.

### Boundaries worth keeping

- **Application release** goes through [local validation and locking](../../internal/deployment/deploy.go#L29),
  [ReleasePlan and ReleaseRunner](../../internal/deployment/release_plan.go#L21)
  and the [target transaction](../../internal/deployment/transaction_common.sh).
  The deployment package has seven direct internal imports and no worker
  dependency. Keep the preflight, reread under lock, staging, pinned image,
  readiness and rollback together. A rewrite of the target scripts has little
  leverage here and would require repeating crash qualification.
- **Backup** owns archive identity, retention, recovery fencing, setup reservation
  and the backup outbox. The gateway owns provider identity, its queue and
  delivery receipts. Keep independent evidence for a successful capture, an
  actual restore check and an observed alert. A running service proves none of
  those outcomes.
- **Monitoring** owns incidents and pending delivery. Its prunable history can
  disappear independently. [Receipt sync](../../internal/monitor/store.go#L442)
  validates identity and ordering and saves the cursor before acknowledgement.
  Keep that order. The [local web collector](../../internal/workerctl/web.go#L100)
  reads separate sections for the cached view. Keep browser requests away from
  SSH, enrollment and state changes.

## 1. Make previews describe the requested operation

**Reproduced.** With the inventory below, each of `status`, `history`, `disable`
and `uninstall` in `deploy monitor-worker OPERATION pi --dry-run` printed the same
five setup actions, including reserving keys and installing a service. The
operation field changed. The [early return](../../internal/workerctl/monitor.go#L155)
precedes remote inspection. This is misleading output. The probe observed no
remote change.

Give each supported operation a short offline description of its own effects
and unknowns. Keep the current JSON field names. Check every verb against a
fake executor that fails on any call. Include conflicting flags and the
`--` delimiter covered by [previewArgs](../../internal/cli/main.go#L30).

The broader issue is split ownership of execution. [Main](../../internal/cli/main.go#L64)
binds global UI flags, worker commands pass options, and
[RunCommandBudget](../../internal/process/command.go#L23) can report success when
it skipped a command while [RunContext](../../internal/process/process.go#L39)
executes directly. Move the preview decision to each command's plan boundary
as that command changes. Preserve existing guards until tests prove the full
preview path cannot launch a process or write files. Split dispatch by command
family before considering a new parser.

## 2. Stop calling the CLI to obtain worker state

[Everyday status](../../internal/cli/everyday.go#L148) collects applications and
worker hosts sequentially. [Overview](../../internal/workerctl/overview.go#L84)
shares one facts check per host, then calls `child.Run` for each role, captures
JSON and decodes it as `ControlResult`. The [status branch](../../internal/workerctl/cli.go#L355)
can emit either a plan or a control result. Decoding works because some fields
overlap. The [setup guide](../../internal/workerctl/guide.go#L22) then consumes
the private result hidden inside a display row. [Setup actions](../../internal/workerctl/workers.go#L415)
also parse CLI output for qualification and test delivery.

**Reproduced with a simulated remote error.** Direct backup status returned
`needs_action`, `operation_failed` and the supplied recovery hint. Aggregate
status replaced them with `unknown`, `unavailable` and a generic prerequisites
command. Both exited 1. The other roles remained visible. The
[CLI error handler](../../internal/workerctl/cli.go#L205) preserved the reply,
then Overview discarded it on the nonzero result.

**Measured at SSH stdin.** With three roles and an existing installation
requiring domain inspection, a single `deploy status --json` produced this trace.

| SSH operation on the same simulated Pi | Invocations | Helper bytes |
| --- | ---: | ---: |
| Host facts | 1 | 0 |
| Notification and backup path checks | 2 | 0 |
| Notification, backup and monitor status | 3 | 116,206,356 |
| **Total** | **6** | **110.82 MiB** |

All three helpers had the same digest and were 38,735,452 bytes each.
[Path checks](../../internal/workerctl/status.go#L117) can short-circuit missing
or unsafe installations. [Monitor status](../../internal/workerctl/monitor.go#L188)
uses the controller directly. The [SSH controller](../../internal/workerctl/control.go#L134)
reads the helper for each call and sends a script that writes a temporary file,
syncs it, checks the digest, executes it and cleans up. The
[guide refresh](../../internal/workerctl/guide.go#L155) repeats inspection between
steps. The measurement excludes metadata and SSH compression. It is conditional
on the selected artifacts and status path. No Pi latency was measured.

**Change in two independent steps**

1. Extract a typed status query inside `workerctl` that accepts a resolved
   inventory, role and inspector. Return the observation and error separately.
   Preserve plan-specific fields at the existing JSON boundary. Let the guide
   consume role-keyed observations directly and derive display rows separately.
   Keep the changed-inventory guard and recheck before mutation. Preserve
   approved domain codes and safe guidance on failure. Keep raw SSH errors,
   private values and untrusted text out of the overview. Failed observations
   must still stop setup and produce a failing exit code.
2. For a single refresh, group compatible read-only requests by SSH target,
   identity and exact helper digest. Transfer the verified helper once, run
   isolated status requests with separate limits and replies, then clean up.
   Keep the existing path for incompatible helpers. Preserve per-role checks,
   source bindings, cancellation and partial results. Avoid persistent caches,
   combined mutations and reuse across confirmation prompts. Test a stalled
   role and a different digest. One compatible transfer would save 77,470,904
   bytes in this fixture. Measure before adding parallelism.

Keep [partial failure and stale result tests](../../internal/workerctl/guide_test.go#L166).
Add a coded remote failure alongside the existing private raw error, both plan
and control responses, a transfer counter and a refresh after an inventory edit.

## 3. Separate fast feedback from release evidence

The [December 13 run](../../progress.md#previous-verification-before-the-december-14-rebuild) took about 4 h 27 min across
several suites. The first-release software check took 2 h 16 min, including
about 64 min of coordinator batches. The later application run was stopped
during the full race suite. These timings do not establish a deadlock or give
a duration for the new combined target.

Local evidence from `dist/workspaces/p0-20261212/resume-VycsPDBx/software/regular.jsonl`
shows where to focus. Count top-level `pass` events in `internal/workerctl`,
excluding names containing `/` and package-level events.

| Regular coordinator cases | Count | Sum of reported elapsed seconds |
| --- | ---: | ---: |
| `TestWorkerCLI*` | 43 | 6,678.25 |
| All other top-level tests | 264 | 49.06 |
| Total | 307 | 6,727.31 |

The CLI group accounts for 99.3% of the sum. Cases overlap in time. Adding the
durations overstates wall time. Within that group, 19 names containing
`Command` account for 3,562.46 seconds. This is a useful group for profiling.
The names alone cannot attribute the time to command handling.

The [regular runner](../../scripts/test-worker-regular.py#L23) already separates
these cases into groups of four with parallelism two. The
[backup CLI fixture](../../internal/workerctl/cli_backup_native_test.go#L149)
builds a helper, creates an isolated environment and exercises a long
[shared scenario](../../internal/workerctl/cli_backup_native_test.go#L385).
Go's build cache may absorb much of the build time. Measure setup, copying,
helper transfers, subprocess waits and actual scenario time independently.

- For local coordinator work, start with the focused tests below or
  `go test -timeout=3m -skip '^TestWorkerCLI' ./internal/workerctl`, then run
  the affected CLI case. Label this as partial feedback. The latter command
  is a proposed local shortcut, with no release credit.
- Add decision permutations to in-process tables. Retain the compiled tests
  for command grammar, process boundaries, recovery and end-to-end proofs.
  Only share immutable verified inputs if timings justify it. Keep fresh
  homes, journals, sockets and credentials per case.
- [release-check-all](../../Makefile#L113) already avoids repeating whole
  suites and reports progress. When an exact kit is supplied, check its
  source identity and required executables before the long suites. The
  [scenario identity checks](../../scripts/test-worker-e2e.py#L294) remain
  necessary when consuming the actual kit. Preserve the [audit of required
  passes](../../scripts/check-first-release-results.py#L213), coverage
  inventory, separate recovery budget and fresh race evidence. Compare time
  to first failure and wall time on the same host and source.

## 4. Select a policy change once

This is the highest-leverage structural change. Today a single policy edit
can involve all of the following decisions.

1. [Configuration validators](../../internal/config/delivery_provider_change.go#L11)
   check which declared fields may change together.
2. [Plan](../../internal/workerctl/planning.go#L60) and the
   [shared configuration planner](../../internal/workerctl/shared_configuration_plan.go#L70)
   classify differences and explain allowed next steps.
3. [Apply and resume](../../internal/workerctl/control.go#L463) try the producer
   selector, then eight delivery variants in a loop and six more calls to
   [reconcileDeliveryProviders](../../internal/workerctl/delivery_providers.go#L257)
   before other families. Each attempt can reopen the control directory,
   read and validate the same journal, and sometimes recompute declaration
   fingerprints. Fourteen is a static count of possible calls in that section.
   An earlier match or error stops the search.
4. The installer, backup scope and runtime separately establish whether the
   selected change is safe for the actual owner, inputs, receipts and state.

The maintenance hazard is dependence on the order in step 3. Adding a variant
can change which handler claims an existing edit. This review found no evidence
that two handlers actually mutated the same request.

**Proposed path** — read consistent comparison evidence, select one operation,
ask its owner for admission under lock, execute and checkpoint, then observe.
Planning and applying can share the pure selection step. Applying must obtain
fresh evidence. A plan alone cannot grant permission.

- Start with [selectSharedTransition](../../internal/workerctl/transition.go#L28)
  and the [producer pilot](../../internal/workerctl/transition_selection.go#L15).
  For an interrupted journal, keep the pinned operation and predecessor. For
  a fresh change, distinguish an equivalent declaration, a single supported
  family, a mixed edit and an unsupported change. Include effective defaults,
  installation mode and ownership evidence where needed.
- Pick one additional family such as delivery routes. Compare old and proposed
  **decisions** in fixture tests, without running effects twice. Cover unchanged
  declarations, one-field edits, multi-family edits, command mode, recovery,
  missing history and changed input hashes. Remove the corresponding ordered
  probes once results agree. Keep unrelated adapters intact.
- Use [runTransitionPhases](../../internal/workerctl/transition.go#L108) only
  where the same apply/checkpoint semantics already exist, as in
  [shared activity](../../internal/workerctl/shared_activity.go#L498) and
  [delivery policy](../../internal/workerctl/delivery_providers.go#L939).
  An effect may finish just before its checkpoint fails. Require a durable
  completion check or a proven safe retry. An uncertain external send or
  account link must remain uncertain until reconciled.

Success means a new case in the migrated family has one selection rule, invokes
one owning handler and passes plan/apply agreement, lost-reply, changed-input
and old-journal digest tests. A universal workflow engine would add another
representation of every domain's rules.

## 5. Reduce coupling at durable boundaries

### Backup and notification policy

`internal/backup` directly imports 21 internal packages, including nine
notification packages. `workerctl` imports 18, including all eleven notification
packages. The backup root covers both the live capture path and specialist
procedures such as [remigration after a legacy rollback](../../internal/backup/notification_remigration.go#L14).
Changing package names alone will leave the transaction dependencies intact.

The clearest example is [setupNotificationScope.validate](../../internal/backup/notification_scope.go#L48).
Values 1 through 25 of `Version` distinguish operations. For example, 24
selects a report route and 25 selects command-derived freshness. Numeric tests
also determine allowed activity and gateway changes in
[reconcileNotificationScopeReports](../../internal/backup/notification_scope.go#L440).
The [format ledger](persisted-formats.md) describes these as development
variants. There is no evidence of 25 published schemas.

Decode the number into a named internal kind once, keeping the exact serialized
integer. Test every mapping, invalid values and unchanged hashes. Group checks
by predecessor, permitted delta and required receipts. Let backup retain the
setup lock, reservation, archive and report lineage. Let the gateway verify
provider ownership and delivery eligibility. Isolate legacy CLI and migration
entry points after these boundaries are covered. Avoid moving archive writes
across a lock or changing a persisted format in the same patch.

### Installer and runtime

Across 3,937 Go function and method declarations with bodies, 53 span at
least 200 lines, 20 at least 300. Twelve have at least 100 branch sites.
The most useful targets combine multiple kinds of decision.

| Function | Lines | Branch sites | First extraction |
| --- | ---: | ---: | --- |
| [resumeLocked](../../internal/notification/install/managed_lifecycle.go#L856) | 558 | 181 | Operation-specific admission and capability checks |
| [prepareExpected](../../internal/notification/install/managed_lifecycle.go#L107) | 580 | 166 | Validate and derive the intended change before writing it |
| [Main](../../internal/cli/main.go#L64) | 502 | 151 | Family dispatch with explicit options and exit mapping |
| [WorkerSetupCoordinator](../../internal/backup/worker_setup_host.go#L130) | 461 | 137 | Frame decode, validation and timeout handling |
| [runWorkerOperation](../../internal/backup/worker_operations.go#L29) | 545 | 137 | Per-operation argument validation and local/remote dispatch |
| [openStoreWithPolicyTransitions](../../internal/notification/worker/store.go#L141) | 374 | 106 | Named admission inputs and explicit checks for legal combinations |

In the installer, retain the [seven durable phases](../../internal/notification/install/managed_lifecycle.go#L1415)
and their checkpoint order. Keep locks held across checks that depend on the
files being changed. Inject interruption before and after each durable write,
including publication and restart. In the runtime, four wrappers progressively
fill an eleven-argument store opener. Replace the internal positional chain
with named, validated inputs while keeping narrowly scoped public constructors.
Test recovery-only access, identity drift, missing enrollment and a failed open
that must release its handles. A single options bag allowing every state
combination would transfer the problem to callers.

### A small dependency removal

The only direct use of `notification/worker` by the monitor package is
[worker.ReceiptPage](../../internal/monitor/store.go#L450). Both fields of
[that response](../../internal/notification/worker/messages.go#L298) already
belong to `notification/protocol`. Move the response there and use a temporary
type alias if needed. Verify byte-identical JSON, cursor ordering and
save-before-ack behavior. Check `go list` for removal of the direct edge.
The combined executable will still contain the gateway.

## 6. Keep application release independent of optional workers

**Reproduced.** Using the inventory below and a `deploy.yaml` containing
`name: demo` and `server: app`, `deploy release --dry-run` produced a local
release plan. Changing only the provider on `pi` from `telegram` to `typo`
made the same command exit 1 with `providers: expected telegram or signal`.
The application has no backup configuration.

[Simple application loading](../../internal/config/simple.go#L73) validates
the selected inventory path and calls the [whole inventory parser](../../internal/config/worker_inventory.go#L31).
It can fail while decoding a worker, before resolving the app host. Strict
validation is a reasonable policy. The resulting dependency is a product
decision, including whether an unrelated error should block an urgent release.

First report the alias and full field path, and ensure the aggregate status
path reads one consistent inventory snapshot. If independent release is a goal,
split strict validation into common inventory structure and SSH identity, then
the policy required by the requested operation. A worker-specific custom YAML
decoder can fail during the initial decode, so moving a later validation loop
alone will not isolate the paths. Preserve duplicate and unknown field errors,
explicit inventory pinning, all referenced host checks, backup opt-in and full
cross-worker validation for setup and worker changes. Test both outcomes before
changing defaults. A separate inventory selected with `--servers` already
provides separation for projects configured to use it.

There is also a smaller usability issue. [Guided init](../../internal/cli/init.go#L354)
refuses to proceed once both files exist. A user who starts with just an app
and later adds a Pi hits this branch. Follow the [existing UX plan](../plans/ux-simplicity.md)
with a narrow, previewable edit for that case. Preserve unrelated YAML,
permissions and explicit backup consent. Refuse concurrent edits, validate
before writing and keep installation a separately confirmed step.

## Suggested delivery order

| Patch | Acceptance criterion |
| --- | --- |
| Correct monitor previews | Every verb has accurate actions. Offline previews do no work on the host. |
| Extract worker status and fix error projection | Direct and aggregate status preserve the same safe diagnostic. One failed role cannot advance the guide. |
| Move the receipt page and add fast test guidance | Monitor has no direct runtime import. Local and full verification have explicit scopes. |
| Reuse status transfers | The three-role fixture sends one matching helper. Mixed digests, cancellation and a failed role remain isolated. |
| Migrate one policy family | Plan and apply select the same operation on unchanged evidence. Resume preserves the predecessor and every old receipt hash. |
| Extract installer and backup decisions incrementally | Each patch removes a decision site and retains crash and ownership tests. |

Treat any change to inventory validation semantics as a separate decision.
Avoid combining the transport change, format changes and policy selection in
one release patch. Keep the publication hold and existing qualification plan.

## Evidence and limits

The local CLI was built from the working tree with Go 1.27.2 and
`CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags=-buildid= ./cmd/deploy`.
The Linux amd64 executable compared byte-for-byte equal to the December 13
kit executable. The kit supplied the ARM64 helper and catalog. Executable
equality gives no assurance that documentation, scripts or source inventory
match that kit.

The isolated status probe used this `server.yaml` without an application file.

```yaml
version: 3
servers:
  pi:
    host: pi.invalid
    notification_worker: {providers: [telegram]}
    backup_worker: {sources: [app]}
    monitor_worker: {}
  app: {host: app.invalid}
```

The only executable on the probe's PATH was an SSH substitute. It returned
Linux ARM64 facts for a rootless user, safe existing manifest and state paths
and a loaded service. It read and hashed each advertised helper from stdin
and returned a framed v1 reply per role. One run substituted a coded backup
error with a synthetic hint. No remote script was executed. This verifies
client behavior and byte counts up to SSH. It cannot verify target execution,
provider behavior or real network throughput.

The size analysis used Go syntax trees. Function length includes the
declaration and closing brace. Branch sites count `if`, `for`, `range`,
select clauses and non-default switch cases including nested closures.
This heuristic identifies places to inspect and omits boolean complexity.
No two function bodies of ten or more lines matched exactly after Go printer
normalization. Similar decisions expressed in different forms remain visible
only through flow review.

Eleven targeted tests passed locally. To repeat that selection from the
repository root, run

```sh
go test -count=1 -timeout=20s ./internal/workerctl \
  -run '^(TestTransitionSelectionSeparatesOperationFromAuthority|TestTransitionPhasesValidateBeforeEffectsAndResumeLostCheckpoint|TestTypedTransitionEnvelopeKeepsLegacyDigestAndRejectsWrongKind|TestWorkerOverviewPartialFailureAndStaleResults|TestWorkerOverviewBackupAttempt|TestQuickGuideDeclineOrEditedInventoryNeverMutates|TestQuickGuideUsesObservedProgress|TestWebLocalOverviewMissingWorkersRemainUnknownWithoutSideEffects)$'
go test -count=1 -timeout=20s ./internal/cli \
  -run '^(TestGuidedInitDefaultsAndOptIn|TestEverydayCommandsOffline)$'
go test -count=1 -timeout=20s ./internal/monitor \
  -run '^TestMonitorInspectionDuringCollectionPreservesWriterAndHistory$'
```

The review did not run the full release or race suites, VMs, real hosts,
physical devices, live providers or restore drills. Historical timings come
from an earlier source snapshot. The proposed savings beyond the measured
duplicate bytes require new measurements.
