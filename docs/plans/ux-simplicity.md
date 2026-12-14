# Deploy UX implementation masterplan

Proposed 2026-12-12 · **7/10 review estimate → 9/10 target** · Implementation pending

Someone who can SSH into a Linux server should be able to publish a Go app
today, add a Pi and backups next month, and recover the app a year later.
They should be able to do that with the shipped kit, ordinary commands and
defaults, without learning the worker architecture or hand-editing YAML.

## Scope and priorities

Keep the feature freeze. Improve the paths through existing operations. Keep
the eight everyday commands, editable configuration, specialist commands and
script interfaces. Reuse the current validators, transactions and readiness
checks. Keep the web overview read-only.

The [first-release contract](first-release.md) governs supported transitions.
The [worker usability plan](worker-usability.md) covers the detailed worker
cases. This plan orders work across the whole user journey. It adds no new
providers, deployment engines, recovery modes or worker combinations.

| Order | Work | User-visible exit condition |
| --- | --- | --- |
| 1 | Preview safety | A preview can never silently execute a command. |
| 2 | Returning to a project | Add a Pi and backups to an app-only project without editing files by hand. |
| 3 | Host preparation | Get from trusted SSH access to a ready host with guided checks. |
| 4 | Target selection | Supply a target only when the choice matters. |
| 5 | Errors and resume | Resolve the most common failures from the terminal. |
| 6 | Recovery | Recover known data and demonstrate that the app can read it. |
| 7 | Maintenance | Understand the impact of a change and safely finish or resume it. |
| 8 | Distribution | Get the same supported workflow from the shipped kit and source. |
| 9 | Help | Find valid usage for any public command offline. |
| 10 | Documentation and retest | Complete ordinary journeys from the CLI and a short starting guide. |

Implement in that order. Include focused tests, help and guide changes with
each step. Steps 8–10 verify the whole product. Ship the preview fix on its
own as soon as it passes the applicable release checks. Use disposable
candidate directories for testing and keep previously recorded kits intact.

## Defaults to protect

| Journey | What the user supplies | What Deploy should handle |
| --- | --- | --- |
| First compact Go app | SSH destination and confirmation | Suggest a valid project name, `prod`, port 8080 and loopback access. Explain how to reach it. Skip worker questions. |
| First Pi | Pi and source hosts | Reuse known hosts, suggest monitoring, hide advanced paths and skip provider setup when alerts are off. |
| SQLite backup | Database and explicit permission | Reuse the host, suggest hourly capture and explain the pending release and activation steps. |
| Alerts | Provider, private setup and recipient approval | Ask only for that provider's inputs. Show whether a test was sent, observed and approved. |
| Routine release | A clean project with one environment | Select that environment, show the target and report the release outcome and any rollback. |

Test the compact defaults against a supported root Go package. Keep image,
custom build and multi-environment projects on the full format. Preserve their
settings and give users a clear path when the compact assumptions do not fit.

## Before the first change

- [ ] Record the source revision, local changes, candidate checksum, architecture
  and command help. Label results by build. The reviewed Pi candidate and
  source expose different command sets.
- [ ] Capture the failing preview case below using a compiled CLI and fake SSH.
  Save a baseline transcript for a fresh app, a returning project, a missing
  host prerequisite and a restore. Redact private data.
- [ ] Reuse the [end-to-end catalog](../development/e2e-test-catalog.md) and
  its fixtures. Add missing variants to existing families. Record elapsed
  time, prompts, mistakes, manual edits and points where a guide was needed.
  Run human baseline sessions where feasible without delaying the safety fix.
- [ ] Keep regression fixtures for a standalone Pi, a combined first run,
  monitoring without alerts, each supported alert provider, an image
  release and a failed release with rollback. Check that plain terminal
  output remains readable without color. Verify stale and disconnected
  states in both the CLI and the read-only overview.

## Implementation checklist

### 1. Make previews trustworthy

- [ ] Start in `internal/cli/main.go` and `internal/cli/everyday_test.go`.
  Reproduce `deploy restart prod --dry-run` reaching the SSH stand-in.
  Compare with `deploy --dry-run restart prod`. Check for attempts before
  and after each invocation, even when the process exits with an error.
- [ ] Audit every public dispatch branch, starting with service actions,
  database transfers, pruning and server operations. Validate argument counts
  and options before dispatch. Support both flag positions for previews.
  Reject unsupported forms, unknown flags and conflicting values before
  effects. Respect option values and the `--` delimiter.
- [ ] Test the compiled binary with recording stand-ins for SSH, transfers,
  builds and service calls. Compare files before and after. Cover aliases,
  hidden prompts, surplus arguments and a real execution path against fakes
  to prove the test detects effects.

**Pass when** every supported preview describes its target and intended action
offline, with zero writes or external actions. Unsupported previews fail
clearly. Run the same matrix on each candidate binary.

### 2. Let users return to `deploy init`

- [ ] In `internal/cli/init.go`, distinguish empty, app-only, inventory-only,
  combined and invalid projects. Read the selected inventory, including
  `--servers`. Show what is configured locally. Reserve claims about live
  health and activation for observed state.
- [ ] First deliver one complete path. Reopen a compact Go app with SQLite,
  add a Pi, select the existing host, ask permission for this database and
  offer defaults for the schedule. Ask about monitoring and alerts before
  first enrollment. Leave optional data access and external sends off.
- [ ] Show a concise diff for both files. Validate the pair with
  `internal/config` before saving. Preserve comments, custom settings,
  permissions and unrelated hosts. Detect concurrent edits. Stage changes
  and support rollback or explicit recovery if interrupted between writes.
  Decline, invalid input and preview leave both originals intact.
- [ ] Give the next command in order. Review and commit changed settings,
  release the app to publish backup permission, then run `deploy setup`.
  Reuse `internal/workerctl/guide.go` for checks, proof and activation.
  End with the first verified backup visible in `deploy status`.
- [ ] Extend the same flow to adding a host, connecting another app project
  to an existing inventory and supported settings changes. Check the installed
  worker combination before offering a migration. If eligibility is unknown,
  show how to check it. For unsupported transitions preserve the original
  configuration and explain the supported choices.

**Pass when** a returning user completes the app-to-Pi journey without manual
YAML edits. Reopening unchanged settings produces no diff, repeated enrollment
or credential prompts. Cover canceled, malformed, interrupted and custom
full-format projects as well as the compact default.

### 3. Guide host preparation

- [ ] Reuse worker preflight and `internal/deployment/server.go`. Check only
  the prerequisites for the selected roles. Group results by host and
  distinguish ready, missing, unreachable and unverified.
- [ ] Check SSH identity, account, Python, rootless Podman/Quadlet, user
  systemd, lingering, storage and matching offline artifacts as applicable.
  Check access from the machine that will actually use it.
- [ ] Offer supported repairs with an impact preview and consent. For
  administrator-owned tasks give one precise instruction and a recheck.
  Keep host trust, privileged changes, credentials, test sends and activation
  explicit. Check prerequisites before collecting private inputs.

**Pass when** a clean supported app server and Pi can be prepared from the
guide. Break one prerequisite at a time, retry after correction and verify
that completed work is skipped. A ready host needs no changes.

### 4. Use one target selection rule

- [ ] Consolidate selection in `internal/cli/main.go`, `everyday.go` and
  `internal/workerctl`. Honor explicit targets. For ordinary single-target
  tasks infer the only eligible choice. With none, explain setup. With
  several, offer a terminal choice or list exact commands in scripts.
- [ ] Keep aggregate `status`, release tag semantics and explicit identity
  checks for destructive operations. Show the resolved host and environment
  before a change. Never choose the first entry by file or map order.

**Pass when** zero, one, multiple and invalid targets behave predictably for
release, logs, service controls, database and worker operations. Test terminal,
redirected input, non-interactive and supported JSON paths. No script hangs.

### 5. Turn failures into next steps

- [ ] Give each failure a short explanation, the affected target, what
  changed, and one safe next action. Put diagnostics behind verbose output.
  Preserve exit status and versioned JSON contracts. Keep secrets out of all
  output and transcripts.
- [ ] Start with missing configuration, ambiguous target, SSH failure,
  missing prerequisites, missing backup permission, stale metadata, failed
  release, interrupted setup, unconfirmed delivery and stale backups.
  Distinguish requested, completed, failed and unknown outcomes.

**Pass when** each injected failure leads to a tested correction or safe
inspection. A lost reply never suggests blindly repeating a send, activation
or destructive operation. Retrying completed setup has no duplicate effects.

### 6. Guide recovery through an application read

- [ ] In `internal/cli/restore.go` and the recovery guides, separate three
  goals. Retrieve a verified copy, return an app to service, or replace a
  failed backup worker. Keep plain `deploy restore` safe and download-only.
- [ ] Show source, app, snapshot age, identity and destination. After retrieval,
  explain what passed and how to verify the app against the recovered copy.
  Keep worker snapshots and the separate `deploy db backup` receipt workflow
  distinct. Use the existing supported procedure for each.
- [ ] Rehearse on an isolated host with the original offline. Check a known
  saved record through the app. Document the stop point, rollback copy,
  explicit cutover decision and post-start checks. For worker replacement
  require proof that the old writer cannot resume before takeover.

**Pass when** the operator can prove the recovered app reads the expected
data. Exercise RST-01–04 and REC-02–04 from the catalog. Test corrupt data,
wrong identity, an occupied destination and interruption. REC-14 must explain
the limit on combined monitor/Signal recovery without changing state.

### 7. Simplify maintenance

- [ ] Clearly separate worker settings (`deploy update`), app releases,
  host updates and kit upgrades. For each, show affected hosts, downtime,
  retained state, required checks and how to resume or roll back.
- [ ] Walk through adding a source, moving its endpoint, retiring it and
  removing a supported worker. Preview retained history, affected access,
  shared dependencies and irreversible effects. Keep retirement reasons
  and explicit approval. Stop before unsupported shared changes.

**Pass when** interruption and retry preserve identities, receipts and
unaffected services. A retired source stays retired. A user can tell what
remains available after removal and how to verify completion.

### 8. Verify the shipped experience

- [ ] Follow the [packaging checks](../development/README.md) to assemble
  the candidate. Verify it as a user would with the [handoff](../development/pi-server-handoff.md).
  Check the extracted launcher, both architecture binaries, matching helpers,
  images, native artifacts and bundled instructions. Verify checksums and
  test offline startup on each supported architecture.
- [ ] Run the same help, preview, default project and return-to-project
  scenarios against source and kit. Include an older kit with an actionable
  compatibility message in the guide. Record exact build identities.

**Pass when** a fresh install follows the published quick start without
translating commands. Hold a mismatched candidate and keep its evidence.

### 9. Complete offline help

- [ ] In `internal/cli/help.go`, cover every public command and command
  family, starting with `restart`, `validate` and `db`. Include one common
  example, defaults, required choices and preview support. Keep the top
  level short. Link specialist topics from the relevant command.

**Pass when** `deploy help COMMAND` and `deploy COMMAND --help` agree,
exit successfully outside a project and perform no network or file changes.
Check the public command list against the compiled CLI.

### 10. Reduce reading and retest

- [ ] Give the README and [getting started](../getting-started.md) two
  clear starting points, publishing an app and setting up a Pi. Include a
  return path for existing projects. Keep one recommended command per task,
  show success and link recovery at the point of failure.
- [ ] Move advanced choices to the appropriate reference. Exercise every
  quick-start example using the staged kit. Run the sessions below, fix
  recurring stalls and rerun affected journeys with fresh participants.

**Pass when** ordinary workflows meet the scorecard below. Keep specialist
runbooks available for infrequent, high-consequence operations.

## Measuring 9/10

The original scores are review estimates. Use the following proposed protocol
for comparable measurements. Keep user ratings, task outcomes and release
evidence separate.

| Dimension | Review | Target | Task to observe |
| --- | ---: | ---: | --- |
| Discoverability | 7.5 | 9 | Find how to publish an app and how to add a Pi later. |
| First-time setup | 6 | 9 | Install the kit, prepare a host and reach a working release. |
| Sensible defaults | 8 | 9.5 | Accept defaults and correctly identify exposure, backup access and alerts. |
| Everyday operation | 8.5 | 9.5 | Release again, inspect logs and confirm a requested backup finished. |
| Configuration simplicity | 6.5 | 9 | Add the Pi, a backup source, monitoring and optional alerts without hand-editing files. |
| Consistency | 6.5 | 9.5 | Preview a restart, change targets and predict which host will be affected. |
| Error recovery | 6 | 9 | Resume failed setup and prove a restored app can read saved data. |
| Long-term maintenance | 5.5 | 9 | Identify the right update, replace a backup worker and retire a source. |

1. Use disposable projects with known data and resettable hosts. Give tasks
   as goals without command hints. Include first-time self-hosters and
   returning operators. Collect at least ten attempts per task from distinct
   people, split long sessions across participants and report group counts.
2. Allow built-in help and the quick start. Allow the linked runbook for
   recovery and replacement. Record moderator help as an assisted attempt.
   Verify outcomes independently. Count abandonment as failure. For every
   attempt ask “How easy was this task?” from 1 (very difficult) to 10
   (effortless). Record missing responses and repeat incomplete samples.
3. Average ratings per task, then equally across tasks in each dimension,
   then equally across the eight dimensions. Report unrounded comparisons,
   completion counts and median active time alongside the overall score.
   The dimension targets average 9.1875. Require each target to pass so
   frequent easy tasks cannot conceal a poor recovery experience.
4. Require at least 90% unassisted success **per task**, zero manual YAML
   edits on successful default journeys and zero unsafe effects across all
   attempts. Any unintended write, wrong-target operation, secret disclosure,
   duplicate external action or false recovery success blocks sign-off.

Record each result with build, task, starting state, expected and observed
outcome, assistance, time, configuration edits, rating and follow-up issue.
Publish anonymized counts and unresolved failures with the candidate. A small
sample guides iteration. Report an unmeasured dimension as pending.

## Verification and handoff

For each step run the affected package tests and compiled CLI cases. Start
with `go test ./internal/cli -run 'TestEveryday|TestGuidedInit'` and extend
the selection as tests are added. Run `make docs-check` for guide changes.
Use the [development checks](../development/README.md) and catalog profiles
for isolated recovery, interruption, native and packaging tests.

Before delivery, record the [software gate](first-release.md#software-completion-gate)
results for the exact build. Track [live Pi, provider and restore checks](../development/first-release-live.md)
separately. Mark each checklist item complete only with linked evidence.
Passing software tests alone cannot establish the UX score or live readiness.
