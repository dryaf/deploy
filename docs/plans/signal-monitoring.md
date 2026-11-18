# Signal and server monitoring implementation

Requested 2026-11-17. The selected operating workflow is implemented and packaged. Earlier worker/Signal candidates remain
frozen and do not qualify the implementation below. The operator retains live
Pi, account, source, hardware and application restore tests.

The operating target is a few application servers and one rootless Pi running
backup, monitoring and one notification gateway. The monitor owns observations,
threshold decisions, incident state, history and its durable producer outbox.
The gateway owns messenger credentials, delivery uncertainty and LED arbitration.
Remote observations use separately enrolled, narrowly restricted read-only keys;
backup keys and administrator credentials are not reused by monitoring.

The operator selected the complete Pi/server operating workflow. Signal commands,
groups/attachments, anomaly detection and OTLP remain outside this task. Explicit
same-account relinking is included; general account/service replacement and
combined disaster-recovery migration are separate work.

## Implementation checkpoints

1. [x] Typed monitoring configuration, defaults, validation and policy scopes.
2. [x] Bounded HTTP and read-only host/service/container/SQLite-size observations;
   restricted remote helper/enrollment, timeouts, concurrency and trust checks.
3. [x] Durable incident/reminder/recovery decisions and outbox; bounded embedded
   history, storage guards, restart/staleness semantics and history/status queries.
4. [x] Real monitoring producer reservation and shared gateway enrollment alongside
   backup; original identities, receipts, queues and qualification stay explicit.
5. [x] Monitoring install/resume/status/plan/update/disable/activate/uninstall,
   systemd units, qualification and the combined setup guide.
6. [x] Signal recipient discovery and private linking QR, honest local transport status,
   explicit interruption/recovery/relink lifecycle and terminal diagnostics.
7. [x] Fault/crash/unknown-outcome and complete cross-component fixtures; core
   regressions, static builds, native SDK checks and architecture artifacts.
8. [x] Updated guides, acceptance/live gates, persisted-format ledger, roadmap,
   progress and a coherent candidate with exact source/evidence/checksums.

## Required behavior

No received message executes a command without explicit command enrollment.
No monitor recovery clears another probe's fault. Missing/stale/failed observation
is distinct from confirmed healthy. Private HTTP inputs, account data and linking
material stay out of ordinary output and sample history. Existing state cannot be
silently initialized, adopted or reset after damage. Sends retain uncertain
outcomes; notification submission retries retain identical event identities.

Monitoring never checkpoints or opens an application database for writes. WAL
size is a metric, not proof of a failed checkpoint. Sample retention/storage
limits cannot discard durable incident/outbox state. A powered-off Pi cannot send
its own alert; an optional independent heartbeat endpoint remains external.

Software checks do not manufacture live observations or remove activation gates.
Every implemented checkpoint must have concrete tests and documentation before it
is marked complete. Optional or unimplemented features remain identified as such.

## Evidence status

All regular tests complete, including all 43 compiled CLI workflows and an audit
of every current-source coordinator test. The bounded release race gate,
installer/runtime matrices, three native recovery checks, native amd64 SDK/FFI,
ARM64 offline emulated SDK/FFI, vet and docs/packaging checks pass. Final-source
coordinator regular/race follow-ups and both exact packaged monitoring workflows
under race pass, including failed discovery correction and the shared-contract
guard. Complete source, manifests and passing/diagnostic streams accompany
`dist/pi-server-candidate/`; see [the handoff](../development/pi-server-handoff.md).

Monolithic regular attempts hit their total package limit; all regular coverage
is audited from complete bounded invocations. Extended whole-package race and
repeated/mixed recovery stress attempts remain unpassed after deadlines and are
retained separately. No production timeout was enlarged. Actual Pi, provider,
source-impact and restore tests remain operator-owned and pending.

## Critical review follow-up (2026-11-18)

All four confirmed monitoring defects are fixed, with mandatory regressions for
saturated queues and immutable replay, separate message/status lifetimes, physical
history shrinking and durable source retirement. Both exact packaged operating
workflows include retirement followed by inventory removal and pass under race.
The rebuilt kit preserves the held previous candidate and reuses its unchanged
native Signal artifacts/runtime layers. See the current validation record for
which baseline checks were reused; real Pi/provider/restore observations remain
pending.
