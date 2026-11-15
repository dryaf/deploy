# Worker configuration transitions

The first-release consolidation builds on `JournalCoordinator`. Its pilot
families are producer policy (including equivalent declarations and timing-only
variants) and shared activity. Other families keep existing adapters and domain
receipts; this is an incremental migration, not a replacement recovery protocol.

## Selection and persisted representation

`selectSharedTransition` is the pure comparison used by shared planning and the
pilot apply paths. It selects an operation family; it does not grant admission.
The full declaration validator rejects mixed activity edits even when disabling a
dependency removes derived scope fields. The producer dispatcher selects staged,
effective, equivalent-declaration or command-aware execution before calling its
reconciler. New staged edits use the full compiled producer validator: YAML
declaration shape cannot safely distinguish timing from quota/access changes.
Completed equivalent declarations verify independently applied backup-only policy
and the exact canonical gateway without attempting consumer enrollment.
Pending/unchanged operations retain their original variant; domain
review checks exact retry pins and historical authority.

New pilot coordinator journals use format version 2 and a separate `kind`:
`producer-policy`, `shared-activity` or `equivalent-declaration`. Format version 1 has no kind; its adapter
maps retained child names to a typed operation without rewriting serialized bytes.
Nested legacy intents keep their original representation. New operation semantics
must not be introduced by assigning another serialization version number.

`readTransitionPredecessor` verifies the shared lineage envelope: valid current
journal, explicit predecessor ID/hash, completed predecessor and unchanged worker,
UID and home. Domain readers add allowed-change, declaration, installation,
archive, receiver, credential and service checks. A predecessor lookup is not a
substitute for those checks. Missing evidence fails closed.

## Authority ownership

| Component | Authoritative responsibility |
| --- | --- |
| Coordinator (`internal/workerctl`) | Select and pin the operation, order domain calls, retain predecessor/child references, expose progress |
| Backup (`internal/backup`) | Archive/source identity, capture/report fences, runtime publication, SQL/setup agreement, qualification and activation |
| Notification installation/runtime | Gateway identity, delivery admission, provider and command receiver ownership, queue and notification qualification |
| LED integration | Owned clients, bindings, original output permission and device-facing effects |

The coordinator does not infer authority from desired YAML or replace domain
receipts with a successful generic step. Preview features retain their exact
permission and uncertainty checks.

## Execution and interruption

`runTransitionPhases` validates the complete ordered phase list before invoking
an effect, checks cancellation between phases and checkpoints only after a phase
returns successfully. Each domain supplies idempotent inspection/application and
its existing durable checkpoint; the runner does not invent a second source of
truth or roll back external outcomes.

Preparation writes the outer journal before child effects and retains exact
private input/runtime intent. Producer execution remains inside the backup scope
fence, then uses the shared runner to stop/pause, apply and verify. Shared activity
remains inside the backup capture/report fence and uses ordered LED-off, pause,
service, qualification and LED-restoration phases. A qualification wait keeps the
operation pending and releases invocation locks. Re-entry must inspect retained
domain outcomes before repeating an effect.

The coordinator commits only after `LifecycleStep.Inspect` returns the canonical
completion receipt. Lost replies, completed checkpoints and changed retry inputs
are handled by the retained journals; no generic compensating action pretends to
undo a provider send, command effect, backup publication or admission.

The installer may advance its lifecycle journal while the new service reads it.
If atomic replacement unlinks an inode between open and fstat, bounded JSON
reads make at most three attempts at the current path, repeating openat2 and all
file checks. No unlinked inode is accepted. Direct opens, including lock
acquisition, retain their original inode semantics. Hardlinks and unsafe
permissions remain rejected; sustained replacement fails closed.

## Extension rule

Add a domain validator, typed operation registration and fixed ordered steps.
Keep capacity, settled-queue, credential identity, authority and qualification
checks explicit. Do not add general graph composition for the first release.
Existing non-pilot adapters can migrate separately when changed; do not use this
refactor to expand SC6/SC7/SC8 or to reset development fixtures silently.
