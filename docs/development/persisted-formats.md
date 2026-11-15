# Persisted format compatibility ledger

Audit date: 2026-11-14. The operator confirmed that development builds have created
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
| Shared policy intents | Shared-limits variant numbers and delivery-provider version 1 with `kind` | `internal/workerctl/shared_limits.go`, `delivery_providers.go` | Legacy execution adapters; not separate released schemas |
| Backup notification scope | Variant values 1–25 in `Version`, receipt version 1 | `internal/backup/notification_scope.go`; allowed change and archive/report lineage | Development operation variants; no claim of 25 shipped formats |
| Backup activity | Standalone v1, shared v2 with restoration time and shared pins | `internal/backup/activity_api.go`; setup plus SQL fence | Retain explicit standalone/shared validation |
| Managed installation | Manifest/intent version 1; separate storage schema and optional authority references | `internal/notification/install/managed_types.go` | Preserve hash representation, validate domain references |
| Delivery admission | Versions 1–4, including pause/provider/activity anchors | `internal/notification/install/managed_delivery.go` | Retain exact original qualification/owner proof |
| Command admissions/history | Admission versions 1–4 plus receiver/outcome/provider ledgers | Installation, notification runtime and backup command ledger | Keep all authority/uncertainty checks, even for previews |
| Databases | Backup state schema 1; notification schema 10 with explicit managed migration | Backup and notification stores | Database schema is distinct from operation kind |
| Recovery/snapshots | Typed checkpoint, publication, handoff, provider and command recovery records | Domain recovery implementations | Fixed-profile recovery remains required; no receipt normalization |
| Catalog and helper control | Catalog/control version 1; explicit helper capability probes | `internal/workerctl`, installed helpers | Existing catalog encoding retained; core completeness is a separate packaging policy |
| Native Signal account | `libsignal-v1/`, SDK SQLite schema 1, private key and separate started/completed link markers; backend pin `libsignal-0.96.4-v1` | Separate `deploy-signal-native` child; outer account/link/service authority remains in Deploy | Fresh preview only; never import signal-cli state or normalize historical receipts |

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
