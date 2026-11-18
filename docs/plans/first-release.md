# First release: scope and completion gate

Agreed 2026-11-14. This contract supersedes the requirement to finish every
ordinary-YAML matrix cell before the first release. The historical 84 criteria
and SC1–SC5 evidence remain useful regression coverage, not a release percentage.

The supported operating workflow is a few rootless application servers and one
64-bit Linux Pi running backup, server monitoring and one notification gateway
under the same UID. Telegram or native libsignal supplies direct alerts. Services
are staged first; provider observations, a successful manual backup, monitoring
observations and explicit activation remain separate gates. The operator performs
the real Pi/provider/production/restore tests after software delivery.

| Area | Supported operating contract | Preview or deferred work |
| --- | --- | --- |
| Backups | Fresh setup, manual/scheduled capture, retention, retrieval, restore, supported source changes and safe stop/resume | Retired identity reuse, new topologies |
| Monitoring | Pi and remote host uptime/CPU/memory/disk, HTTP and literal service/container/file/SQLite-size probes, bounded history, alerts/reminders/recovery, restricted source enrollment, update and removal | Anomaly detection, OTLP, general monitor-state disaster recovery |
| Web overview | Pi-local read-only worker/server view for live tests; stored metrics/history, capture freshness and provider receipt inspection; loopback/SSH access | Browser mutations, public/LAN hosting, additional authentication service, remote probes or orchestration through HTTP |
| Notifications | One shared gateway, independent real backup and monitor producers; fixed delivery contract once monitoring is enrolled; explicit requalification | Multi-producer provider/route/cadence/freshness/activity migrations, gateway handoffs, arbitrary producer additions and general composition; older bounded backup-only changes remain |
| Signal | Fresh native linking with private QR, self/phone/ACI setup, direct text alerts, receive maintenance and explicit same-account relink/initial-link repair | Signal commands, groups, attachments, registration, signal-cli state import and general account/service replacement |
| Recovery | Specialist fixed supported Telegram recovery and restored archives/reporting; preserve identity and uncertainty | General post-recovery YAML updates (SC6/SC7); restoring the combined monitor/Signal deployment |
| Commands | Existing receipts/outcomes/safety checks retained | Telegram read commands remain preview; mutation and new audiences outside this workflow |
| LEDs | Optional fixed initial mappings and qualified output toggles, with physical checks | Production remapping/device/daemon replacement and recovered mappings |
| Composition | Declare the supported worker set before first enrollment; edit one policy family per apply | Arbitrary combinations and all Cartesian transitions (SC8) |

Preview means implemented workflows with a narrower support promise, not
permission to bypass admission, uncertainty handling or ownership checks. Existing
users are not silently downgraded and no retained state is deleted. Unsupported
changes must explain the supported sequence. General application deployment keeps
its existing independent acceptance requirements.

## Software completion gate

| ID | Required evidence |
| --- | --- |
| FR-S01 | This scope, user entry points, roadmap and acceptance gate agree; deferred features do not block the core release |
| FR-S02 | Compatibility ledger records fixture-only history and exact candidate identity; no accidental historical digest changes |
| FR-S03 | Typed operation selection, explicit component ownership and common execution of producer policy/shared activity; existing domain checks remain |
| FR-S04 | Retried durable boundaries, lost replies, atomic journal read replacement, changed inputs, missing evidence, original owners and separately required qualification are tested |
| FR-S05 | Full regular tests/vet, the audited core race matrix, documentation/reference checks and both architecture builds pass on the final source |
| FR-S06 | Core artifact catalog includes verified helpers and pinned backup images for both architectures; each image's embedded executable matches its catalog helper; a preloaded exact image works without registry access, and verify-only accepts read-only kits without writing; optional providers do not become mandatory packaging dependencies |
| FR-S08 | Monitoring incident/unknown/stale behavior, durable replay, bounded history, policy incarnation changes, restricted source access, combined provider workflows and Signal session-bound relinking pass their software checks; native Signal artifacts have separate SDK/FFI and ABI evidence |
| FR-S09 | Web reads preserve domain authority and receipt cursors; browser requests read a cache; public listeners/mutating methods/foreign origins are refused; private inputs are excluded; desktop/mobile stale, unknown and disconnected views are checked |
| FR-S07 | Packaged artifact identity, source identity, test commands/results and unperformed checks are recorded; live checklist is ready |

`make first-release-software-check` records JSON results and requires actual passes
for the mandatory core CLI, interruption and ownership fixtures. Regular tests and vet cover the full module. The regular runner enumerates
every coordinator test and runs its compiled CLI cases in bounded batches;
a missing test fails the coverage audit, and preview cases remain included. The bounded core race matrix runs the base packages in full, backup tests
except repeated/mixed-recovery stress, all non-CLI coordinator tests, the mandatory
compiled operating-workflow CLI cases, plus the named installer/runtime cases covering Telegram
lifecycle, queue ownership, qualification, policy/activity changes and fixed
recovery. The exact lists live in `scripts/check-first-release-results.py` and are
executed/audited by `scripts/test-first-release-race.py`. That driver defaults
to four Go scheduler threads on large build hosts; an explicit `GOMAXPROCS`
overrides it. Production runtime deadlines are unchanged. Every named case and its
package must pass; an empty selection cannot satisfy the gate.

Command-preview CLI matrices and repeated/mixed-recovery stress remain in the
full regular suite and `make test-all`. Their whole-package race run exceeded
fixture/recovery deadlines during this work; those failures remain recorded and
are not claimed as passes of the supported operating workflow. No data race was
reported by those timeout attempts. This separation implements the agreed scope;
it does not remove their tests or change production deadlines.

Whole-module preview/extended recovery stress remains separate in `make test-all`;
`RACE_TEST_TIMEOUT` selects its budget. A stopped extended run is incomplete,
never a core pass. The core gate also runs the offline native-helper fixed-recovery
fixtures under race instrumentation. Missing namespace/ext4 prerequisites or skipped mandatory cases fail this gate;
optional skips remain recorded. `FIRST_RELEASE_EVIDENCE` selects the log directory.
`make first-release-bundle` is the strict core packaging gate;
`make first-release-image-kit` adds verified OCI archives for offline preloading. These do not claim
real manager/provider/hardware qualification. A helper-only bundle is useful for
development but cannot satisfy FR-S06. Registry-backed image references require
registry access; an air-gapped target must explicitly preload the kit
archives under the worker user.
Do not describe a catalog of registry references as a complete offline image kit.

## Operator live gate

The operator runs [the live checklist](../development/first-release-live.md) after
software work. Record each observation against the exact candidate artifacts.
No synthetic qualification record or passed build substitutes for a live result.
Publication requires the applicable live results as well as the software gate.
Signal and LED observations apply when selected; monitoring observations are required for the Pi/server workflow.

## Deferred-feature admission

SC6/SC7 need a demonstrated post-recovery maintenance task that fixed-profile
recovery cannot serve. Signal commands need a concrete command/audience use case.
Production LED replacement needs a demonstrated maintenance need beyond stopped
maintenance. Composition starts with specific recurring combinations and their
ordered tests, not every Cartesian product. Keep these in the backlog until their
operational value justifies implementation and ongoing regression cost.
