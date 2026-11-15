# First release: scope and completion gate

Agreed 2026-11-14. This contract supersedes the requirement to finish every
ordinary-YAML matrix cell before the first release. The historical 84 criteria
and SC1–SC5 evidence remain useful regression coverage, not a release percentage.

The core release provides backup capture, retention, retrieval and restore with
Telegram alerts on Linux amd64 and ARM64. Automatic shared transport is limited
to one gateway and one backup worker on the same host and UID. Backup sources may
be remote. Installation stages services; notification qualification, a manual
backup, backup qualification and schedule activation remain explicit.

| Area | Core release contract | Preview or deferred work |
| --- | --- | --- |
| Backups | Fresh setup, manual and scheduled capture, retention, retrieval, restore, supported source changes and safe activity stop/resume | Retired identity reuse, new topologies |
| Notifications | Telegram alerts, fixed destinations, bounded existing policy/provider changes, explicit requalification | Gateway handoffs and additional producer types |
| Recovery | Explicit specialist recovery of a fixed supported Telegram configuration, restored archive access and reporting; preserve uncertainty and identity history | General post-recovery YAML policy changes (SC6/SC7) |
| Commands | Preserve existing receipts, outcomes and safety checks | Telegram read commands are optional preview; mutation, new authority/audiences and Signal commands are outside core acceptance |
| Signal | Preserve existing ownership and history | Fresh Go/CGO libsignal direct alerts to ACI recipients are optional preview with a separate build/live gate; takeover, relinking, interactive intake and service/account replacement are deferred |
| LEDs | Optional fixed initial mapping and qualified output toggles, conditional on separate physical qualification | Production remapping, device/daemon replacement and recovered mappings |
| Composition | One supported migration family per apply; invalid combinations fail before effects | General composition (SC8) |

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
| FR-S07 | Packaged artifact identity, source identity, test commands/results and unperformed checks are recorded; live checklist is ready |

`make first-release-software-check` records JSON results and requires actual passes
for the mandatory core CLI, interruption and ownership fixtures. Regular tests and
vet cover the full module. The core race matrix runs all remaining packages in
full, plus 55 named installer cases and 50 named runtime cases covering Telegram
lifecycle, queue ownership, qualification, policy/activity changes and fixed
recovery. The exact lists live in `scripts/check-first-release-results.py` and are
executed/audited by `scripts/test-first-release-race.py`. Every named case and its
package must pass; an empty selection cannot satisfy the gate.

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
Signal/LED preview qualification is separate and conditional on those features.

## Deferred-feature admission

SC6/SC7 need a demonstrated post-recovery maintenance task that fixed-profile
recovery cannot serve. Signal commands need a concrete command/audience use case.
Production LED replacement needs a demonstrated maintenance need beyond stopped
maintenance. Composition starts with specific recurring combinations and their
ordered tests, not every Cartesian product. Keep these in the backlog until their
operational value justifies implementation and ongoing regression cost.
