# Persisted format compatibility ledger

Audit updated: 2026-11-17. The operator confirmed that development builds have created
**only disposable fixtures**; there are no retained installations or snapshots to
preserve. Local Git has no release tags and the existing bundle/validation records
describe development artifacts. This is not evidence of a published release.

All existing formats below are therefore development formats, with **no permanent
compatibility promise**. Keep their readers while migrating the execution code so
historical interruption fixtures remain useful. Do not delete fixture evidence or
rewrite hashed receipts as part of this change. Before the first published
release, record its commit/tree, artifact digests and emitted format inventory;
that establishes the first supported compatibility baseline.

| Family | Current development representations | Authority and owner | Disposition |
| --- | --- | --- | --- |
| Server inventory | YAML version 3 plus older inventory parsing; versioned defaults | `internal/config`; effective declaration | Retain parser/default behavior during consolidation |
| Coordinator | Journal version 1; typed pilot envelope version 2 with independent operation kind | `internal/workerctl/journal.go`; pinned inputs, child IDs and predecessor hashes | Read v1 without rewriting; write v2 for the two pilot families |
| Shared policy intents | Shared-limits variant numbers and delivery-provider version 1 with `kind` | `internal/workerctl/shared_policy.go`, `shared_limits.go`, `delivery_policy.go`, `delivery_providers.go` | Legacy execution adapters for existing formats |
| Enrolled worker receipts | Base versions 1–5, 11–13, 21, 23–25 and 31–35. LED output evidence adds 5. | `internal/notification/worker/enrolled_limits.go`, `delivery_policy.go` | Preserve owner and command history pins. Versions 22 and 27 remain invalid. |
| Backup notification scope | Variant values 1–25 in `Version`, receipt version 1 | `internal/backup/notification_scope.go`; allowed change and archive/report lineage | Development operation variants; no claim of 25 shipped formats |
| Backup activity | Standalone v1, shared v2 with restoration time and shared pins | `internal/backup/activity_api.go`; setup plus SQL fence | Retain explicit standalone/shared validation |
| Managed installation | Manifest/intent version 1; separate storage schema and optional authority references | `internal/notification/install/managed_types.go` | Preserve hash representation, validate domain references |
| Delivery admission | Versions 1–4, including pause/provider/activity anchors | `internal/notification/install/managed_delivery.go` | Retain exact original qualification/owner proof |
| Command admissions/history | Admission versions 1–4 plus receiver/outcome/provider ledgers | Installation, notification runtime and backup command ledger | Keep all authority/uncertainty checks, even for previews |
| Databases | Backup state schema 1; notification schema 10 with explicit managed migration | Backup and notification stores | Database schema is distinct from operation kind |
| Recovery/snapshots | Typed checkpoint, publication, handoff, provider and command recovery records | Domain recovery implementations | Fixed-profile recovery remains required; no receipt normalization |
| Catalog and helper control | Catalog/control version 1; explicit helper capability probes | `internal/workerctl`, installed helpers | Existing catalog encoding retained; core completeness is a separate packaging policy |
| Monitor authority | Version-1 reservation, immutable initialization intent/proof, atomic control state, subject revision/incarnation tombstones, contiguous message sequence and durable latest snapshot/outbox | `internal/monitor`; incident/queue identity is independent of history | Fresh supported enrollment only; missing authority fails closed; policy updates preserve incidents/intent and require fresh observations |
| Monitor backpressure | Optional fresh qualification-eligibility timestamps and observation counters in the control record; current snapshot remains unknown while queued intent is full | `internal/monitor`; no new incident or message identity is admitted during backpressure | Preserve recorded incident/message identities; retain byte headroom for observations/receipts; no healthy claim or inferred recovery |
| Monitor samples | Private SQLite schema 1, separately capped/pruned; samples include runtime revision | `internal/monitor/history.go`; expendable metrics | Never used to recover incident/outbox authority; read queries cannot initialize absent history |
| Monitor enrollment/install | Source before/after receipt intents, forced-key receipts and version-1 target preparation/runtime revisions | `internal/workerctl/monitor*.go`; source owns authorized key, Pi owns producer and service | Preserve old receipts, source revocations and immutable artifacts across updates; no auto-adoption/reset |
| Monitor access retirement | Per-enrollment key grant, immutable source revocation receipt, Pi completion archive and latest per-alias receipt hash | Source and Pi coordinators; active/pending key map excludes completed revocations | Persist proof before dropping the pending key; same receipt resumes after lost reply; a new grant fences old receipts on reinstall; missing completed proof blocks lifecycle operations |
| Signal recipient resolution | Private version-1 original selector bytes/hash, account/native/link pins and resolved ACI | Signal child setup coordinator | Resolve once during setup; runtime remains ACI-only; no automatic contact rediscovery on resume |
| Unpublished Signal recipient correction | Immutable before/after setup pins keyed by their receipt hash, written before replacing the current input pins | Signal child setup coordinator under its operation lock | Only before any recipient resolution/file, inbox or service exists; all account/artifact/path/operation pins remain fixed; retries retain the same linked device |
| Signal relink | Version-1 outer review/session control and per-operation child journal; archived previous native directory | Account/service owner and native child; expected original account identity | Explicit reviewed operation; started unknown attempt is not repeated; completed session invalidates old qualification |
| Native Signal account | `libsignal-v1/`, SDK SQLite schema 1, private key and separate started/completed link markers; backend pin `libsignal-0.96.4-v1` | Separate `deploy-signal-native` child; outer account/link/service authority remains in Deploy | Fresh native enrollment and explicit reviewed same-account relink only; never import signal-cli state or normalize historical receipts |

This is a family-level ledger, not a claim that every nested record has one
schema. The source inventory/evidence manifest identifies the exact candidate.
Future changes must classify format, defaults, wire and operation-kind changes
separately. Unsupported helper pairs fail capability review before effects.

## Rule for retained evidence

Once a release creates non-disposable installations or snapshots, keep readers
for their required formats or implement an explicit append-only migration. A
legacy reader verifies the original digest representation before returning a
typed internal view. Re-serializing an old record with new fields is not a safe
way to migrate its hash. Missing authority remains an error, not an adoption path.
