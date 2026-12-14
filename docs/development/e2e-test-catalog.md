# Deployment and worker E2E test catalog

This catalog defines the scenarios needed to assess application deployment,
backups, restores, monitoring, notifications and worker recovery as an integrated
system. It includes normal operation, refusal of unsafe operations, interruptions,
concurrency, upgrades and operational limits. The highest priorities are durable
data recovery, preventing duplicate effects, preserving ownership and reporting
uncertainty accurately.

This is a comprehensive planning baseline with 264 scenario families across 21
areas of the repository's current scope.
It is not a claim that every row is implemented or that a finite suite can exhaust
every failure combination. Each row is a scenario family: its listed variants
and applicable crash points must become individually identifiable test runs.
The [release contract](../plans/first-release.md) remains authoritative about
supported versus preview workflows. A refusal test does not turn a deferred
workflow into a supported feature.

## Catalog index

| Area | Cases |
| --- | --- |
| [Host and installation prerequisites](#host-and-installation-prerequisites) | ENV-01–10 |
| [Artifact packaging and compatibility](#artifact-packaging-and-compatibility) | PKG-01–10 |
| [Application deployment and rollback](#application-deployment-and-rollback) | DEP-01–20 |
| [Server inventory and operational commands](#server-inventory-and-operational-commands) | INV-01–08 |
| [Worker enrollment and lifecycle](#worker-enrollment-and-lifecycle) | ENR-01–12 |
| [SQLite capture and application consistency](#sqlite-capture-and-application-consistency) | CAP-01–16 |
| [SSH transfer and network failures](#ssh-transfer-and-network-failures) | TRN-01–10 |
| [Archive publication and storage faults](#archive-publication-and-storage-faults) | ARC-01–14 |
| [Retention and pruning](#retention-and-pruning) | RET-01–12 |
| [Retrieval and application restore](#retrieval-and-application-restore) | RST-01–12 |
| [Disaster recovery and writer fencing](#disaster-recovery-and-writer-fencing) | REC-01–14 |
| [Scheduling maintenance and time](#scheduling-maintenance-and-time) | SCH-01–10 |
| [Monitoring and incident state](#monitoring-and-incident-state) | MON-01–18 |
| [Shared notification delivery](#shared-notification-delivery) | NOT-01–16 |
| [Telegram provider boundaries](#telegram-provider-boundaries) | TEL-01–10 |
| [Native Signal and libsignal](#native-signal-and-libsignal) | SIG-01–20 |
| [Browser and read-only web service](#browser-and-read-only-web-service) | WEB-01–12 |
| [Security and isolation across components](#security-and-isolation-across-components) | SEC-01–12 |
| [Operational limits and endurance](#operational-limits-and-endurance) | OPS-01–10 |
| [Telegram commands and preview boundaries](#telegram-commands-and-preview-boundaries) | CMD-01–10 |
| [Optional LED output](#optional-led-output) | LED-01–08 |

Apply the [crash and retry matrix](#crash-and-retry-matrix) and
[cross scenario combinations](#cross-scenario-combinations) to these families.
Use the [test record requirements](#test-record-and-assertions) when attaching evidence.

## Priorities and execution profiles

| Priority | Meaning |
| --- | --- |
| P0 | Data loss, unauthorized access, duplicate external effects, false healthy status, or inability to recover. Required for the applicable supported workflow. |
| P1 | Important lifecycle, compatibility, scheduling and diagnostic behavior. Required before claiming that workflow is operationally complete. |
| P2 | Extended platform, scale, usability and endurance coverage. Promote to P0 or P1 when the deployment relies on it. |

| Profile | Real boundary exercised |
| --- | --- |
| C | Disposable servers with the actual CLI, SSH, systemd user managers, rootless Podman and application/database processes. |
| V | Disposable bootable VM, real reboot and persistent disk images; also suitable for isolated clock and block-device fault tests. |
| B | Real browser against the running read-only web service. |
| T | Production Telegram adapter communicating with a controlled HTTP/TLS provider endpoint. Provider behavior is synthetic. |
| N | Actual `deploy-signal-native` build, pinned SDK and libsignal FFI. Local SDK/service fixtures may replace the remote service; record the exact replacement boundary. |
| L | Dedicated live Telegram or Signal test account and destination, with provider and recipient observations. |
| H | Native target hardware and physical devices, including ARM64 Pi, storage and optional LEDs. |
| F | Explicitly synthetic qualification, manager or provider observations used in an isolated test realm. This is supporting integration evidence, not production qualification. |

Combinations are cumulative. `C+T` uses real worker services with a synthetic
Telegram endpoint. `C+N+L` uses the actual native Signal child and the live service.
`C/V` means run on both profiles where their failure boundaries differ.
For example, `C/V+N` requires native Signal in both container and VM variants.
Native SDK/FFI tests alone are integration prerequisites; they do not establish
the full worker-to-recipient path.

For activation paths, satisfy the real admission checks in the selected profile.
If an offline fixture supplies synthetic qualification, label the run `F`, keep
its identities isolated, and never reuse that evidence for production activation.
Do not add a production bypass merely to make an E2E test pass. Successful live
qualification is tested separately from offline execution after fixture admission.

## Coverage notation and current baseline

Live Telegram/Signal delivery and native ARM qualification remain manual by
operator decision. Offline provider, native SDK/FFI and service tests remain in
the automated scope. An implemented variant does not close a family containing
additional crash points or platform requirements.

Additional candidate evidence on 2026-11-22:

- The configurable capacity gate uses the operator-approved software baseline:
  1 GiB of SQLite payload, five-minute capture and ten-minute recovery objectives.
  The recovery deadline includes every BLOB hash, schema/index checks and actual
  restored application API usability with source SSH disabled. The combined
  release gate now requires this seventh profile; target-specific native
  hardware qualification remains separate.
  `dist/e2e/worker-r7jsgeo6/debug-1795387505324323249/results.json` passed:
  1,075,175,424 snapshot bytes, 10.592-second capture and 4.925-second recovery
  including application startup. Those are this software fixture's observations.
- The complete VM storage gate also passed copied-filesystem recovery: public
  read-mode reconstruction at a custom state path could not mutate, explicit
  takeover adopted the new ext4 filesystem exactly once, and pins plus old/new
  SQLite data survived. The disconnected original remained at its old epoch and
  was reconnected read-only, demonstrating that another disk's archive locks
  do not fence an independent old copy (`REC-06/REC-08`, `V+F`).
- `dist/e2e/catalog-monitor-backpressure/results.json`: a fresh VM filled the
  actual production outbox with 128 batches / 8,192 original messages, continued
  real HTTP collection while backpressured, and drained the immutable backlog
  through the real gateway before recovery. The complete test passed in 865.45
  seconds and the harness verified cleanup (`V+F`: admission is synthetic).
- `dist/e2e/worker-r7jsgeo6/debug-1795387005447480489/results.json`: three
  concurrent public pin/prune races preserved every acknowledged pin and exact
  SQLite data. Fresh installation refused unsupported SSH platform facts before
  bootstrap (`C+F`), then actual kernel OOM, task exhaustion and temporary-space
  exhaustion left recoverable state. Importing the exact missing runtime image
  resumed the same setup/worker identity and restored exact data.
- `dist/e2e/worker-r7jsgeo6/debug-1795386860261462949/results.json`: actual
  public SSH inventory bounded hung and malformed Podman read responses,
  reaped those processes, exposed incomplete discovery and preserved application
  activity. Only the failing read responses are synthetic (`C+F`).
- `dist/e2e/worker-r7jsgeo6/debug-1795387151262394365/results.json`: status,
  monitoring and archive inspection stayed bounded while a real 32 MiB source
  stream was backpressured and an independent file underwent repeated writes
  and fsync. Deployment completed during the blocked stream; both old and new
  snapshots restored their exact data and release identities.
- `TestTelegramUnicodePayloadAndAdmissionBound` passed with the race detector:
  the real dispatcher/TLS adapter preserved maximum-length Unicode and literal
  markup text, source identity and event reference. Oversized admission reached
  no HTTP handler (`T+F`, no live rendering claim).
- The real ownership-refusal profile verified symlink and hard-link unit
  substitutions for backup, monitor and notification workers. Its individual
  assertions passed; the diagnostic run correctly failed source stability while
  the catalog was being edited. It is not a clean release run.
- `dist/e2e/worker-m5qti8um/debug-1795386212412364044/results.json`: actual
  concurrent SQLite transactions stayed within the test's declared write-latency,
  CPU, RSS and WAL budgets during capture. These measurements qualify the small
  software fixture, not a target hardware workload or recovery objective.
- `dist/e2e/catalog-readiness/results.json`: real image and binary candidates
  passed delayed and alternating HTTP readiness, consecutive observations,
  stability deadlines and exact rollback. This exposed and fixed a real
  Quadlet bug: quoting the entire health command added literal backslashes to
  nested shell quotes. The complete deployment/Chromium/database integration
  passed in 147.51 seconds after enlarging its disposable VM disk; cleanup was
  verified. Both affected Go packages separately passed under the race detector.
- `dist/e2e/worker-a34odrex/debug-1795384610775467152/results.json`: the actual
  monitor retained CPU samples from two public policy revisions. The real
  overview and Chromium graph contained exactly the current revision's samples.
  Cached offline inspection, concurrent tabs, hostile text, stale/future
  evidence and keyboard/mobile checks also passed. The realm was removed.
- `dist/e2e/worker-hyzkowb1/debug-1795385073861734617/results.json`: 513 synthetic
  retained receipts/messages exceeded actual gateway inspection pagination.
  The real overview enforced its 20-row display bound, showed incomplete
  inspection, omitted a misleading clear-queue count and preserved every
  producer cursor across browser refreshes (`C+B+F`). The synthetic rows were
  removed before restoring producer services; the realm was then removed.
- `TestBackupRetentionAutomaticManualEquivalence`: automatic maintenance and
  explicit pruning passed the same protection/deletion decisions, repeated
  execution, exact SQLite restoration and retained consumed-capture evidence
  under the race detector. This is archive integration with synthetic source
  and qualification inputs (`F`), not a new full worker-server qualification.
- The complete normal Go suite passed all 28 tested packages. The current
  aggregate race run is separate: its relay read-only test could not allocate
  an inotify instance while container realms were running. A subsequent clean
  run of the entire relay package passed under the race detector (115 seconds).
  The aggregate resource failure remains a failed run.
- `dist/e2e/catalog-vm-harness/results.json`: two concurrent realms and actual
  SIGTERM at bootstrap and after enrollment passed under an independent guest
  kernel. Distinct resources, identical candidate inputs, cleanup and starting
  the next realm after cancellation were verified. The harness now settles and
  reaps an interrupted Podman operation before cleaning its owned resources.
- `dist/e2e/worker-sa_fim80/results.json`: the clean commands profile passed
  all 19 variants with source stability and verified container/network cleanup.
- `dist/e2e/worker-s_4j6xfi/debug-1795383028551517965/results.json`: real SSH
  agent and X11 channel requests were denied for both worker keys. Identical
  requests with the administrator key succeeded, proving key-specific
  restrictions. PTY, direct/reverse TCP, subsystem and cross-key checks also
  passed. The initial helper's host-key algorithm mismatch was corrected to use
  the fixture's pinned Ed25519 identity. The retained realm was then removed.
- `dist/e2e/catalog-vm-storage-full/results.json`: actual EIO and ENOSPC each
  passed all five publication boundaries. Kernel allocation probes establish
  full storage independently of application diagnostics. Restored capacity
  preserves prior data/pins, reconciles durable bundles and permits a new exact
  capture/restore. This supersedes the EIO-only matrix below.
- `dist/e2e/catalog-vm-resources/results.json`: real CPU and memory pressure
  independently passed initial debounce, retained incidents in the hysteresis
  band, and two-sample recovery. The same VM gate passed actual clock changes,
  CPU warmup and power-cut reboot. Cleanup was verified (`V+F`).
- `dist/e2e/catalog-native-relay/linux-amd64/build.json`: the actual pinned
  SDK/libsignal ELF passed beneath the production relay and child supervisor,
  including a private socket, exclusive account ownership, restart, bad pin
  refusal and an explicitly uncertain offline send. The test runs under an
  empty network namespace. SDK account data and linking admission are synthetic
  (`N+F`); this is neither live linking nor recipient-delivery evidence.
- `dist/e2e/worker-p92os8wf/debug-1795381398326603746/results.json`: successful
  HTTP from the wrong actual image was refused. Actual candidate and rollback
  process failures retained pending recovery and both images; repairing only the
  injected database fault allowed public recovery to restore exact old data.
  Direct TCP forwarding refusal also passed in `debug-1795381671520499086`.
  The retained realm was subsequently removed.
- `dist/e2e/catalog-vm-write-faults/results.json`: five actual device-mapper
  write-failure boundaries passed: payload sync, control checkpoint, receipt
  sync, bundle rename and catalog indexing. After restoring the device and
  checking its filesystem, exact historical data, protection pins, reconciled
  bundles and a new capture all restored (`V+F`). Cleanup was verified.
- `dist/e2e/catalog-vm-clock-monitor/results.json`: actual CPU baseline/warmup,
  wall-clock changes and power-cut reboot passed with production collection;
  no cross-boot or missing sample manufactured a CPU percentage (`V+F`).
- `dist/e2e/worker-p6e3s1ic/results.json`: two instances of the same application
  on one host passed independent deployment, capture and exact restoration;
  public prod stop/start/restart left test running, and scoped prod retention
  preserved every test snapshot. The retained realm was subsequently removed.
- `dist/e2e/worker-na6yu45k/debug-1795379684820636721/results.json`: expired
  maintenance pauses triggered exactly one restorable catch-up, including a
  worker restart. The preceding schedule run separately passed real timer
  overlap while a source snapshot remained blocked (`C+F`).
- The command replays in `worker-bsww6awr/debug-1795378738981701340` and
  `debug-1795379179496667761` passed eight actual TLS intake refusals,
  restart/replay idempotency, one audited acknowledgement, stale/foreign
  mutation refusal, and queued-authority withdrawal through public disable,
  permission narrowing and re-enable (`C+T+F`). The realm was removed.
- The actual pinned LED daemon passed simultaneous incidents, independent
  recovery and healthy-lease expiry while preserving a foreign daemon entry.
  `TestTelegramTLSCertificateRefusals` passed trusted, untrusted, wrong-host,
  expired and future certificates through both production send adapters;
  invalid certificates reached no HTTP handler. Both ran under the race detector.
- `dist/e2e/worker-p92os8wf/results.json` records passing reporting assertions,
  including actual gateway SIGKILL after provider observation and a second
  restart without resend. Its overall run correctly failed the source-stability
  check because other catalog files changed during execution. It is supporting
  variant evidence, not clean release evidence.

- `dist/e2e/catalog-vm-clock/results.json`: actual guest wall-clock rollback,
  forward jump, restored time and power-cut reboot retain clock uncertainty
  across fresh processes. No step fabricates healthy state or recovery messages
  (`V+F`: synthetic qualification, production clock and persisted evaluator).
- Repeated three-epoch command recovery passed under the race detector after
  removing redundant completed-publication proof walks: 993 seconds versus
  2195 seconds for the earlier successful run. Both independent immutable-proof
  reads and the unchanged ten-minute handoff deadline remain enforced. The
  proof/tampering regression selection also passed under the race detector.

- `dist/e2e/worker-c758lv4p/debug-1795377563656800410/results.json` passed
  gateway outage/backlog recovery, eleven real RPC replay/authority/time-boundary
  checks, read-only gateway storage/recovery and HTTP 500/401/truncated/lost-reply
  retention across actual restarts (`C+T+F`). The earlier reporting replay also
  passed induced incident/recovery delivery after binding its assertions to the
  exact incident identities instead of unrelated historical policy reports.
  This realm was removed; a clean combined candidate run is still required.

- `dist/e2e/catalog-vm-storage/results.json`: real guest device-mapper EIO,
  missing-mount preservation, replacement-filesystem identity separation and
  original-disk reconnection passed. Exact historical and subsequent SQLite
  captures restore after reconnection (`V+F`, no physical-device claim).
- `dist/e2e/catalog-vm-schedule/results.json` retains the integrated calendar,
  scheduled capture and power-cut catch-up log described below.
- Restore negative-control execution failures now retain their actual cause
  instead of being reported as successful acceptance of invalid input. Both
  absent/incompatible failure regressions failed before the fix and passed
  afterward under the race detector.

- `make test-deploy-vm-schedule` passed the integrated real VM gate: ten
  systemd calendar/DST boundary cases, a scheduled archive publication, a QEMU
  power cut and exactly one persistent catch-up after three missed hours. Both
  captures have distinct invocation/boot identities and restore exact SQLite
  contents (`V+F`: synthetic source, production timer and archive publication).
  The disposable VM, image and storage were removed afterward.
- `dist/e2e/worker-igrm4ox5/debug-1795376853491694806/results.json` passed
  inventory ownership classification/read-only inspection, scoped public
  stop/start/restart, mutable and missing restore-checker image refusals, six
  malformed SSH restore streams, two actual downloader SIGKILL cuts and three
  rotation acknowledgement-loss cuts. The initial run hit host inotify limits
  in user D-Bus startup; this retained replay is not a clean release run.
- The worker CLI race suite passed. A deterministic ownership concurrency
  regression failed before changing observational ownership checks to shared
  locks and passed afterward; mutations still require exclusive ownership.
  The actual SSH shared-policy scenario passed three consecutive race runs with
  that change. The earlier installation race suite hit a repeated recovery
  handoff-expiry failure; the optimized targeted run above passes, but no current
  aggregate race pass is claimed.

- `dist/e2e/worker-3u3l9r90/debug-1795374070421464711/results.json`: a real
  snapshot request was held after discovery while its source Quadlet was
  removed. The unchanged source helper refused export; the other source still
  captured, and restoring the binding allowed exact capture/restoration.
- `dist/e2e/worker-3u3l9r90/debug-1795373884508167597/results.json`: reader
  leases and unknown incoming/trash entries constrained pruning; corrected
  rotation fixtures preserved remotely committed grants; operator death after
  actual second-source enrollment resumed with the same journal, source ID and
  grants. Subsequent captures/restores kept both source identities separate.
- `dist/e2e/worker-3u3l9r90/debug-1795373650851199768/results.json`: actual
  gateway outage/producer restart retained immutable reports; recovery sent
  historical failures once, suppressed expired recovery and emitted a current
  summary with a durable receipt cursor. A separate TLS observer detected the
  stopped worker server and its recovery. Shared destination, freshness and
  consumer-activity changes were refused without changing manifests, grants or
  running service PIDs (`C+T+F`).
- `dist/e2e/worker-3u3l9r90/debug-1795373101929813827/results.json`: status
  and history remained bounded and did not modify control while the actual
  collector was suspended in an HTTP observation. Endpoint/criterion changes
  retired old incidents and created new subject identities without false
  recovery (`C+F` and `C+T+F`).
- `dist/e2e/worker-3u3l9r90/debug-1795372954972178300/results.json`: the
  endurance driver completed two real cycles and saved resource samples during
  a 120-second validation. This is explicitly short-driver evidence, not a
  multi-day result.
- `dist/e2e/worker-3u3l9r90/debug-1795372454837482652/results.json`: the
  actual gateway rejected a foreign Unix UID at both filesystem and socket-peer
  boundaries. Managed incident/recovery, rate limits, blocked credentials and
  ambiguous replies also passed across real gateway restarts (`C+T+F`).
- `dist/e2e/worker-3u3l9r90/debug-1795372756082845449/results.json`: the
  32 MiB restore and deployment-during-SSH-backpressure variants passed with
  independent BLOB digests and distinct old/new release identities. The following
  resource fixture expected systemd's `oom-kill` label but observed `signal/9`;
  this whole debug record is therefore failed, not a profile pass.
- `dist/e2e/worker-3u3l9r90/debug-1795372839950741526/results.json`: both
  actual memory and task exhaustion passed after requiring the kernel's
  hierarchical `oom_kill`/`max` counters rather than one systemd result label.
  Neither failed invocation published a backup; both recovered to exact
  capture/restoration after removing only their temporary limits (`C+F`).
- The automated `soak` profile defaults to 48 hours and records per-cycle
  service memory/CPU/tasks/FDs, restart counts and storage usage while exercising
  capture, restore, retention, monitor incident/recovery, synthetic-provider
  delivery and Chromium reads. Short driver validation is explicitly labeled
  and does not establish multi-day endurance.
- `dist/e2e/catalog-native-integration-current/results.json`: all 58 selected
  offline native integration cases passed under the race detector without skips.
  These include fixture peers (`F`); actual SDK/FFI and live delivery remain
  separate evidence boundaries.
- `dist/e2e/worker-xdsxppvr/debug-1795371316979372320/results.json`: fresh-worker
  missing-image recovery, three actual rotation acknowledgement-loss cuts,
  independent byte/inode threshold hysteresis, history count/free-space/time
  budgets, and foreign-unit refusals passed. This is retained debug evidence.
- `dist/e2e/worker-xdsxppvr/debug-1795371605068222727/results.json`: concurrent
  registry deployment locks, an independent simultaneous deployment, exact
  rollback, and eight actual sandboxed restore-checker variants passed.
  Invalid proof cannot grant recovery evidence; the valid checker cannot reach
  the application network, private host inputs or a writable container root.
- `dist/e2e/worker-xdsxppvr/debug-1795371838201247849/results.json`: scoped
  retention preview/deletion, pin restoration across restart, uninstall,
  replacement takeover, source retirement and retired-history pruning passed.
  The external debug replay's stop-script generation then failed on an omitted
  harness field; its owned realm was subsequently removed explicitly. A clean
  release-profile run is still required.
- `dist/e2e/worker-37uikz5k/results.json`: the expanded clean run passed through
  retention and user-manager restart, then failed because its foreign-unit
  fixture restored disk bytes without reloading systemd. The reset is corrected
  and the replay above passed. All containers/network from this failed clean run
  were removed; it is not release-pass evidence.
- The aggregate race run exceeded its 90-minute installation and notification
  worker package budgets; both are being rerun with a 180-minute test-runner
  budget and per-test
  JSON output. The original run also planned imports before the SSH quoting fix,
  so its transport build failed. Fresh affected-package checks and current
  `go vet ./...` passed; do not treat the failed aggregate as a full-suite pass.
- `dist/e2e/worker-xgwpjim1/debug-1795369552148837198/results.json`:
  six damaged archive streams over actual SSH were rejected without publication.
  Two additional cases killed the downloading CLI after the header or during the
  payload. Retry restored exact SQLite contents at the same destination while
  preserving abandoned private partials and unrelated files (`C+F`).
- `dist/e2e/worker-xgwpjim1/results.json`: an actual export reader lease and
  foreign incoming/trash entries prevented unsafe retention. Removing only the
  injected foreign entries allowed the same eligible prune to complete (`C+F`).
- `dist/e2e/worker-uc6zptq9/results.json`: custom backup and monitor paths with
  spaces passed setup, capture/collection, manager restart, relocation refusal,
  uninstall and historical restore. The realm was subsequently removed.
  OpenSSH option quoting was corrected for administrator, source and monitor
  trust-file paths; parser regressions failed before the fix and pass afterward.
- `dist/e2e/worker-iawabbkw/debug-1795367878051602450/results.json`: real browser
  edge cases and four simultaneous tabs passed, including cached reads with
  source SSH/provider offline and no capture/delivery side effects.
- `TestBackupRetentionAgeBoundaryArchive`: race-instrumented archive publication,
  pruning and restoration passed at three exact age-boundary times (`F` inputs).
- `dist/e2e/harness-n3ky06on/results.json`: actual SIGTERM during bootstrap and
  after enrollment records the failed phase and verifies container/network
  cleanup. The concurrency run `dist/e2e/harness-ecbmegle/results.json` failed on
  this host's 128-instance inotify quota; both child realms verified cleanup.
  The independent-kernel VM harness record above subsequently passed concurrency
  and cancellation without altering the host's inotify limits.

- `dist/e2e/worker-iawabbkw/results.json`: the network profile passed real
  packet-loss faults in both directions, DNS failure, repeated unsupported-state
  refusals and ten declaration-boundary cases. Subsequent prerequisite replay
  `debug-1795367721882129364/results.json` passed absent linger, stopped user
  manager and missing sandbox checks after correcting a false success in setup
  diagnostics. These are retained debug records, not a release-profile pass.
- `dist/e2e/worker-l7l_4zur/debug-1795366939022184713/results.json`: actual timer
  catch-up and automatic pause expiry passed, including expiry across a worker
  restart. The earlier full run had incorrectly placed expiry before activation;
  the phase order now activates the supervisor first.
- `dist/e2e/worker-l7l_4zur/debug-1795367253862885693/results.json`: replacement
  takeover, historical restore, source revocation and retired-alias refusal
  passed individually. That replay then failed on a status-envelope assertion;
  the corrected final capture was separately checked. A complete clean rerun
  remains required.

- `dist/e2e/worker-qs9l8hsy/results.json`: storage profile passed, including
  kernel read-only recovery and real staging block/inode exhaustion. Explicit
  nested storage mounts are synthetic fault injection (`C+F`); publication,
  state-commit exhaustion and VM power cuts remain separate variants.
- `dist/e2e/worker-rjexxhy0/results.json`: individual artifact, protocol, SQLite,
  unsafe-file, damaged-transfer and endpoint-refusal variants passed. The run
  itself failed on an ineffective storage fixture, corrected by the storage
  run above. It is not evidence of a full-profile pass.
- `dist/e2e/web-stqxtthz/results.json`: fourteen real-browser rendering cases
  passed against production assets with synthetic edge projections (`B+F`),
  including missing, malformed, future and expired evidence.
- `dist/e2e/worker-djt102aq/results.json`: real backup/monitor incident delivery,
  monitor recovery, simultaneous outages, continued capture during rate limits,
  and durable retry after a gateway service restart passed (`C+T+F`). This debug
  run retained its realm; its stop script subsequently removed it. A fresh
  cleanup-verified run is still required for release evidence.
- `dist/e2e/worker-qn5va266/results.json`: stable archive pagination, damaged or
  missing authority records, incomplete read-mode reconstruction, exact reads
  despite damaged checkpoints, and destination/path refusal variants passed.
  This debug realm was also removed with its stop script.
- `TestBackupPublicationSIGKILL`, `TestBackupTakeoverSIGKILL` and
  `TestBackupPruneSIGKILL`: sixteen real process-kill boundaries passed with the
  race detector, including exact SQLite restoration, retained pins, stale-writer
  refusal and repeated reconciliation. These are synthetic persistence fixtures
  (`F`). `dist/e2e/catalog-vm-passed/run.log` separately records a successful
  28-case VM power-cut matrix: twelve binary/image deployment boundaries and
  sixteen backup publication, takeover and pruning boundaries. The latter use
  synthetic persistence fixtures on a real rebooted ext4 disk (`V+F`). They do
  not establish durability of a physical drive's controller or power supply.
- `dist/e2e/worker-2te36a5p/debug-1795363397586646917/results.json`: seven
  registry deployment variants passed, including real OCI pulls, authentication
  and server errors, wrong architecture, mutable-tag rollback, inactive
  predecessor restoration and offline dry-run. The debug replay subsequently
  failed in a separate access fixture; it is not a complete release run.
- `dist/e2e/catalog-native/linux-amd64/build.json`: actual pinned SDK/race/FFI
  build passed. `TestNativeLibsignalExecutableContract` executes that artifact
  through the verified descriptor and checks version/FFI, pins, unsafe native
  state and unsupported grammar. It does not establish live account operation.

The tables below retain the original baseline; these execution records add
variant evidence without silently upgrading untested family requirements.

`make test-e2e-catalog` validates all 264 family IDs, scenario methods and
supporting file references and writes `dist/e2e/catalog-index.json`. The curated
[reference manifest](../../scripts/e2e/catalog-links.json) states synthetic
boundaries explicitly. The index also lists manual target/provider families.
Mapping a family is not proof that all its variants passed: in particular,
supporting Go fixtures do not close missing container/VM variants, and the
universal crash matrix below still requires checkpoint-by-checkpoint evidence.

Coverage here is anchored to the successful 27-scenario container run recorded on
2026-11-22 in `dist/e2e/worker-6wjrid4v/results.json` and its verification record.
Those local artifacts contain disposable credentials elsewhere in their run
directory and must not be committed or published wholesale.

| Mark | Meaning |
| --- | --- |
| `V:method` | The stated case is verified by the current container scenario method, within that run's environment. |
| `P:method` | That method covers part of this family; the additional variants still need E2E evidence. |
| `U` | The full stated E2E boundary is unverified in this baseline. Supporting unit, integration or historical tests may already exist. This does not mean no test exists. |

Methods are in the [core runner](../../scripts/test-worker-e2e.py) or its
[regression scenarios](../../scripts/e2e/regressions.py); browser transport is in
[browser.py](../../scripts/e2e/browser.py). Multiple catalog rows can map to one
scenario, and one scenario can contain multiple assertions. Do not interpret
row counts as independent executions or calculate a completion percentage by
averaging partial coverage.

The ordinary Go suite and focused race tests passed in that baseline. The full
race suite, separate tagged integration gates, VM gate, native Signal SDK/FFI
suite and live/hardware qualification need their own execution records. Passing
`go test ./...` does not include tests behind opt-in build tags or the separate
native Signal build.

## Implementation order

| Wave | Deliverable | Main case families |
| --- | --- | --- |
| 1 | Audit existing runnable gates and connect exact test names to this catalog; run the native libsignal suite and the existing isolated/VM profiles on the candidate. | PKG, DEP, REC, SIG |
| 2 | Complete real producer-to-gateway-to-provider incident delivery, scheduled capture and reboot catch-up; add transfer interruptions and actual write failures. | NOT-01 through NOT-06, SCH, TRN, ARC-05 through ARC-10 |
| 3 | Exercise restore and recovery combinations, retention/export races, ownership changes and interrupted lifecycle operations. | RET, RST, REC, ENR, SEC |
| 4 | Expand monitoring, native Signal runtime integration, browser edge states and operational limits. | MON, SIG, WEB, OPS |
| 5 | Qualify exact artifacts on native ARM64 and dedicated live accounts/devices. | L and H variants of core cases |
| Separate | Maintain preview command and historical compatibility coverage without expanding the supported release contract. | CMD and explicit legacy variants |

Prioritize the P0 cases within each wave. Existing real tests should be extended
or composed where possible; do not duplicate a reliable VM crash fixture merely
to move its assertions into the container runner.

## Host and installation prerequisites

| ID | Priority | Profile | Stimulus and required observation | Coverage |
| --- | --- | --- | --- | --- |
| ENV-01 | P0 | C+H | Install on a fresh supported AMD64 and native ARM64 host. Actual runtime self-tests, SSH access and user services work under the intended non-root UID. | P:prepare |
| ENV-02 | P0 | C/V | Remove systemd user-manager access, linger, cgroup delegation, user namespaces or subordinate UID/GID mappings, one at a time. Fail with a specific prerequisite error before partial enrollment. | U |
| ENV-03 | P0 | C | Supply an unknown or changed SSH host key. Refuse the connection without weakening verification or modifying remote state. | P:enrollment_and_activation |
| ENV-04 | P1 | C | Use non-default SSH ports and explicit administrator identities with an unrelated agent loaded. Only configured identities and trusted hosts are used. | U |
| ENV-05 | P0 | C | Use an unsupported architecture, OS or runtime version. Refuse before publishing ownership or enabling services. | U |
| ENV-06 | P1 | C | Exercise custom home/XDG/config/state/data/unit paths, including spaces. Generated units execute with the resolved target paths after restart. | U |
| ENV-07 | P0 | C | Prepopulate foreign units, drop-ins, paths or unsafe symlinks. Installation refuses to overwrite or silently adopt them. | U |
| ENV-08 | P0 | C | Interrupt staging after each host mutation, then retry unchanged inputs. Resume the retained operation without duplicate identities or grants. Changed inputs are refused. | U |
| ENV-09 | P1 | C/V | Reapply the same declaration and restart the user manager. Identities and archives remain stable; the manager restores only appropriately admitted services. | P:worker_restart |
| ENV-10 | P1 | C/V | Run installation with constrained memory, task count and free space. Bounded failures leave diagnostic evidence and a recoverable state. | U |

## Artifact packaging and compatibility

| ID | Priority | Profile | Stimulus and required observation | Coverage |
| --- | --- | --- | --- | --- |
| PKG-01 | P0 | C+H | Install the packaged operator, architecture helper and backup image. Catalog digests match executable bytes and the image's embedded helper. | P:prepare |
| PKG-02 | P0 | C | Corrupt a catalog, helper or OCI archive; substitute another architecture. Verification fails before upload, image execution or remote mutation. | U |
| PKG-03 | P0 | C | Preload the exact runtime image, block all registry access, then stage and capture. The installed pinned image works without an unexpected pull. | P:prepare |
| PKG-04 | P1 | C | Remove an image required by the offline kit. Report the missing immutable artifact; do not silently use a mutable tag or another image. | U |
| PKG-05 | P1 | C | Verify an intact kit from read-only media. Verification succeeds without modifying the kit; installation copies only to its intended destination. | U |
| PKG-06 | P0 | C | Upgrade a worker helper with retained state and pending work. Supported schema/history remains readable; executable identity and ownership advance consistently. | U |
| PKG-07 | P0 | C | Attempt an unsupported downgrade or unknown state schema. Refuse without rewriting history or creating an empty replacement database. | U |
| PKG-08 | P0 | C | Lose SSH during artifact upload or helper publication. Retry completes the same operation; partial executables are never activated. | U |
| PKG-09 | P0 | C+N | Substitute the native Signal binary or its pinned SDK/FFI inputs. Checksum/version/ABI checks fail; there is no fallback to upstream signal-cli. | U |
| PKG-10 | P1 | C+N+H | Run each native artifact on its target loader/libc/architecture, then execute the FFI self-test. Record actual execution, not just a successful cross build. | U |

## Application deployment and rollback

Apply the relevant cases to both binary projects and registry-image projects.
Database rewind is an explicit supported operation; arbitrary application
migrations must not be described as automatically reversible.

| ID | Priority | Profile | Stimulus and required observation | Coverage |
| --- | --- | --- | --- | --- |
| DEP-01 | P0 | C | Deploy a first binary release, create application data and restart the service. The application serves the same persistent data. | V:application |
| DEP-02 | P0 | C | Deploy a first registry-image release. The running image ID, recorded release, routing and mounted data match the selected candidate. | U |
| DEP-03 | P0 | C | Upgrade a running application after backup enrollment. Data survives and new backups record the new release identity. | V:release_updates |
| DEP-04 | P0 | C | Deploy an unhealthy candidate. Readiness actually fails after activation; rollback restores the predecessor and exact application data. | V:release_updates |
| DEP-05 | P0 | C | Fail the first deployment after activation. Remove only newly owned resources and leave no falsely committed release or running failed service. | U |
| DEP-06 | P0 | C | Fail deployment when the predecessor was inactive. Restore exact managed bytes and preserve its inactive state. | U |
| DEP-07 | P0 | C | Make both candidate activation and rollback fail. Report both failures and retain pending state and recovery material. Never report success. | U |
| DEP-08 | P0 | C | Fail registry authentication, pull, platform inspection or image validation. Existing activity and files remain unchanged. | U |
| DEP-09 | P0 | C | Move a registry tag after candidate resolution and again before rollback. Activate the resolved image and restore the retained predecessor without re-resolving the tag. | U |
| DEP-10 | P0 | C | Return HTTP success from the wrong container/image. Reject readiness despite the successful HTTP response. | U |
| DEP-11 | P1 | C | Exercise slow startup, flapping health, timeouts and required consecutive successes. Respect configured deadlines and stable-health requirements. | P:release_updates |
| DEP-12 | P0 | C | Supply invalid Quadlets, missing environment files or invalid networks. Candidate validation fails before stopping the predecessor. | U |
| DEP-13 | P0 | C | Release concurrently to the same user/service through different target paths. One owner holds the transaction; unrelated services can still deploy. | U |
| DEP-14 | P0 | C | Run plan/dry-run against existing and absent services. No upload, pull, restart, snapshot mutation or live filesystem change occurs. | U |
| DEP-15 | P0 | C/V | Interrupt upload, pending publication, activation, commit and pending removal. The next operation converges to one verified candidate or the exact predecessor. | U |
| DEP-16 | P0 | C/V | Exercise explicit pre-deploy database snapshot and rewind, including interrupted rewind. Verify schema and rows through the application; preserve unrelated files. | U |
| DEP-17 | P0 | C | Trigger a non-reversible migration without an admissible rewind contract. Refuse unsafe recovery or expose its limitation; do not claim data restoration from file rollback alone. | U |
| DEP-18 | P1 | C | Deploy an internal service with no router or host port. Service DNS works from its intended network and the endpoint remains unexposed externally. | U |
| DEP-19 | P0 | C | Prune releases/images while current, predecessor and pending transactions exist. Every image and file needed for execution or rollback remains usable. | U |
| DEP-20 | P1 | C | Update environment files, resource limits and network settings, then roll back. Restore exact managed configuration and preserve unrelated files and volumes. | U |

## Server inventory and operational commands

| ID | Priority | Profile | Stimulus and required observation | Coverage |
| --- | --- | --- | --- | --- |
| INV-01 | P0 | C | Discover marked, unmarked, stopped, absent and malformed services. Only valid explicit backup bindings become capture candidates. | U |
| INV-02 | P0 | C | Run status/list/history/log inspection during deployment and capture. Inspection does not mutate state, consume receipts or change service activity. | U |
| INV-03 | P0 | C | Deploy prod and test instances with similar names and separate data paths. Inventory, snapshots, restores and retention remain scoped to the correct instance. | U |
| INV-04 | P0 | C | Put identically named applications on two source hosts. Capture and restore preserve their independent source identities and contents. | V:multiple_sources |
| INV-05 | P0 | C | Alter metadata or replace an owned unit outside Deploy. Mutation refuses conflicting ownership; read-only inspection reports the mismatch. | U |
| INV-06 | P1 | C | Start, stop and restart a named owned application. Affect only the addressed instance and report the actual manager result. | P:application |
| INV-07 | P0 | C | Change an enrolled alias to another SSH host/account or reuse a retired identity. Refuse silent retargeting; require the documented replacement sequence. | U |
| INV-08 | P1 | C | Inspect many services with one hung or malformed source response. Bound work and expose incomplete discovery without declaring absent applications healthy. | U |

## Worker enrollment and lifecycle

| ID | Priority | Profile | Stimulus and required observation | Coverage |
| --- | --- | --- | --- | --- |
| ENR-01 | P0 | C | Stage backup, monitor and notification workers, then repeat apply. Preserve worker/archive identities, configuration and source grants. | V:enrollment_and_activation |
| ENR-02 | P0 | C | Try schedule activation without current qualification. Refuse and keep the backup timer inactive. | V:enrollment_and_activation |
| ENR-03 | P0 | C | Fail enrollment of one of several sources. Retain exact progress; retry does not regenerate completed source identities or falsely mark the setup complete. | U |
| ENR-04 | P0 | C | Add a second source. Existing identities and backups remain intact, and an unavailable source does not block a healthy source's capture. | V:multiple_sources |
| ENR-05 | P0 | C | Retire a source through the supported sequence, including lost acknowledgements. Revoke its grant once and retain history without claiming current coverage. | U |
| ENR-06 | P0 | C | Rotate a source key. New authentication succeeds, the old key fails and subsequent capture succeeds. | V:lifecycle |
| ENR-07 | P0 | C/V | Interrupt key rotation before/after private key, public sidecar, source grant and ownership-record changes. Retry safely; foreign files are preserved. | U |
| ENR-08 | P0 | C | Remove backup/monitor workers. Retained copies of revoked credentials fail authentication; owned scheduling stops and archives remain readable. | V:lifecycle |
| ENR-09 | P0 | C/V | Interrupt removal after each revocation, unit removal and manager reload. Retry completes without touching a subsequently reinstalled grant. | P:lifecycle |
| ENR-10 | P1 | C | Exercise supported disable/re-enable with queued work. Preserve identities and history; require the appropriate fresh qualification and explicit activation. | U |
| ENR-11 | P0 | C | Update one policy family while another worker is enrolled. Preserve unrelated policy hashes, original reporting ownership and service activity. | P:enrollment_and_activation |
| ENR-12 | P0 | C | Request unsupported multi-producer migration, general recovered update or unsupported reinstall. Refuse before stopping workers or changing authority. | U |

## SQLite capture and application consistency

| ID | Priority | Profile | Stimulus and required observation | Coverage |
| --- | --- | --- | --- | --- |
| CAP-01 | P0 | C | Manually capture an explicitly enrolled SQLite database over restricted SSH. A completed run publishes a readable snapshot with matching data. | V:restore_and_failures |
| CAP-02 | P0 | C | Continuously commit paired transactions to a WAL database during capture. Restored data contains complete transactions; application writes continue. | V:concurrent_sqlite |
| CAP-03 | P0 | C | Cover rollback-journal databases, an empty valid schema, multiple tables/indexes and BLOB values. Restore exact logical contents and pass integrity checks. | U |
| CAP-04 | P0 | C | Leave an uncommitted transaction open while interrupting a capture attempt. The next successful snapshot excludes uncommitted data. | V:capture_failures |
| CAP-05 | P0 | C | Run two captures simultaneously. Reject or report the second as busy without replacing the first run's identity. | V:capture_failures |
| CAP-06 | P0 | C | Hold the deployment lock during capture, then release it. Respect the lock, bounded retries and eventual safe capture. | P:capture_failures |
| CAP-07 | P0 | C | Slow the network after the source snapshot is materialized. Verify deployment locks are released before the long stream and another deployment can proceed safely. | U |
| CAP-08 | P0 | C | Redeploy or retire an instance between discovery and snapshot creation. Do not attach old bytes to a new generation or falsely report fresh coverage. | U |
| CAP-09 | P0 | C | Replace the database with a symlink, hard link, directory, non-SQLite file or path outside the approved binding. Refuse export and preserve existing archives. | U |
| CAP-10 | P0 | C | Capture an unmarked database or request an empty/unapproved source scope. Refuse without broadening source access. | U |
| CAP-11 | P0 | C | Use a locked, corrupt, disappearing or concurrently replaced database. Produce a bounded explicit failure and no successful publication. | U |
| CAP-12 | P0 | C | Exceed snapshot-byte, temporary-space or time limits. Stop boundedly, clean only owned temporary work and retain earlier good snapshots. | U |
| CAP-13 | P0 | C | Kill the actual capture worker while a run is unfinished. Locks become available and the next run restores correct committed data. | V:capture_failures |
| CAP-14 | P1 | C+H | Capture under representative application load. Measure write latency, CPU, RAM, WAL growth and temporary disk usage against declared budgets. | U |
| CAP-15 | P0 | C | Capture several instances and sources with one failing database. Successful scopes remain identifiable; the aggregate result truthfully reports partial failure. | P:multiple_sources |
| CAP-16 | P0 | C | Inspect capture sandbox access. The process lacks administrator/provider credentials, unauthorized host paths and unintended writable production mounts. | U |

## SSH transfer and network failures

| ID | Priority | Profile | Stimulus and required observation | Coverage |
| --- | --- | --- | --- | --- |
| TRN-01 | P0 | C | Stop source SSH before capture, then restore it. Record failure without losing history; a later capture succeeds. | V:capture_failures |
| TRN-02 | P0 | C | Drop SSH after the header, at several payload offsets and just before completion. Publish no incomplete snapshot and reconcile owned temporary data. | U |
| TRN-03 | P0 | C | Stall a connection with a slow trickle rather than closing it. Enforce total and idle budgets as specified; other sources continue. | U |
| TRN-04 | P0 | C | Return truncated, oversized, duplicate, malformed or wrong-version frames. Refuse them without unbounded allocation or execution of returned text. | U |
| TRN-05 | P0 | C | Mix a receipt/header from another source, instance, generation or attempt with the payload. Reject mismatched identity and checksum. | U |
| TRN-06 | P0 | C | Lose the reply after a durable source operation. Retry preserves the same operation identity and does not mislabel a second operation as the first. | U |
| TRN-07 | P0 | C | Change SSH host keys during an established workflow. Subsequent connections refuse until explicit trust repair; no automatic trust-on-first-use. | U |
| TRN-08 | P1 | C/V | Exercise DNS failure, unreachable route, refused port, high latency and packet loss. Distinguish source unavailability from successful empty inventory. | U |
| TRN-09 | P0 | C | Retry using obsolete worker/source credentials after rotation or retirement. Authentication fails and no alternate administrative identity is attempted. | P:lifecycle |
| TRN-10 | P0 | C | Partition the source and worker in both directions independently. Report only observed outcomes; recovery does not claim operations completed during uncertainty. | U |

## Archive publication and storage faults

| ID | Priority | Profile | Stimulus and required observation | Coverage |
| --- | --- | --- | --- | --- |
| ARC-01 | P0 | C | Inspect completed bundle bytes, receipt, checksum and SQLite contents. Published identity and data agree across CLI listing and restore. | V:restore_and_failures |
| ARC-02 | P0 | C | Corrupt one archived bundle. Pull refuses to publish a destination; an unrelated exact-ID snapshot remains readable. | V:archive_boundaries |
| ARC-03 | P0 | C | Remove the newest snapshot after proving latest selection works. Latest fails explicitly instead of silently returning an older snapshot. | V:archive_boundaries |
| ARC-04 | P0 | C | Set an impossible free-space requirement. Apply fails, preserves the installed policy, and a later run under the prior policy succeeds. | V:capacity_and_retention |
| ARC-05 | P0 | V | Exhaust actual data blocks during staging, publication and state commit separately. No false success or unbounded retry; existing backups remain readable. | U |
| ARC-06 | P0 | V | Exhaust inodes or a configured filesystem quota while byte capacity remains. Report the actual write failure and recover when capacity is restored. | U |
| ARC-07 | P0 | V | Inject write, fsync, rename and directory-sync errors at durable boundaries. Retained receipts/control never claim bytes that were not durably published. | U |
| ARC-08 | P0 | C/V | Make archive storage unavailable or read-only before and during capture. Do not write into the underlying mountpoint directory or falsely report success. | U |
| ARC-09 | P0 | V+H | Detach/reconnect a disposable archive disk; attach a different disk at the same path. Check identity, mount and filesystem before writes resume. | U |
| ARC-10 | P0 | V | Power-cut around payload sync, receipt publication, catalog update and control checkpoint. Recover to a complete valid bundle or explicit incomplete state. | U |
| ARC-11 | P0 | C | Leave owned and foreign entries in incoming/trash directories. Reconcile only proven owned entries; foreign files remain untouched and visible. | U |
| ARC-12 | P0 | C | Run two workers against the same physical archive through different paths. Filesystem leases prevent concurrent writers and conflicting pruning. | U |
| ARC-13 | P0 | C | Corrupt or remove archive identity/control/checkpoint files. Refuse mutation, preserve evidence and keep exact readable historical bundles accessible where supported. | U |
| ARC-14 | P1 | C | Exercise listing filters, pagination, limits and large histories. Return complete stable scopes or explicit incompleteness without duplicates or silent omissions. | U |

## Retention and pruning

| ID | Priority | Profile | Stimulus and required observation | Coverage |
| --- | --- | --- | --- | --- |
| RET-01 | P0 | C | Enforce keep-last per source/instance after several captures. Remove older unprotected snapshots and preserve the newest required snapshots. | V:capacity_and_retention |
| RET-02 | P0 | C | Prune with manual and application-recovery pins. Pinned snapshots remain readable after pruning and subsequent capture. | V:capacity_and_retention |
| RET-03 | P0 | C | Apply max-age at just-before, exact and just-after cutoff times. Use the declared time semantics without deleting protected snapshots. | U |
| RET-04 | P0 | C | Hold a real export/read lease while pruning. The active reader completes and its bundle is retained until safe to remove. | U |
| RET-05 | P0 | C/V | Interrupt mark/delete/finalize pruning phases. Retry neither deletes foreign data nor forgets protection evidence. | U |
| RET-06 | P0 | C | Create a new snapshot or pin concurrently with pruning. Prune uses current writer/control authority and does not delete newly protected data. | U |
| RET-07 | P0 | C | Make source inventory, archive health or verification evidence incomplete. Refuse unsafe automatic deletion rather than treating uncertainty as expired coverage. | U |
| RET-08 | P0 | C | Mix active, retired, historical-generation and unknown scopes. Preserve each scope according to its contract; aliases cannot merge retention authority. | U |
| RET-09 | P0 | C | Pressure the disk while only protected backups remain. Fail capture safely; do not waive pins merely to satisfy a free-space target. | U |
| RET-10 | P1 | C | Change retention policy through the supported update sequence. Preview identifies candidates; failed or interrupted apply preserves the authoritative prior policy. | U |
| RET-11 | P0 | C | Run prune from a stale writer, recovered read-mode catalog or wrong archive identity. Refuse every mutation. | U |
| RET-12 | P1 | C | Compare automatic maintenance pruning with an explicit manual prune using the same policy. Both honor the same protection and history rules. | U |

## Retrieval and application restore

| ID | Priority | Profile | Stimulus and required observation | Coverage |
| --- | --- | --- | --- | --- |
| RST-01 | P0 | C | Disable the source, pull an exact snapshot and boot an isolated restored application. Verify exact saved rows through its public API. | V:restore_and_failures |
| RST-02 | P0 | C | Pull into an existing destination. Refuse overwrite and preserve destination bytes. | V:archive_boundaries |
| RST-03 | P0 | C | Reject a corrupt download before publication. No apparently successful restore directory is left behind. | V:archive_boundaries |
| RST-04 | P0 | C | Interrupt local download at multiple offsets and publication boundaries. Retry safely; unrelated files and completed restore directories survive. | U |
| RST-05 | P0 | C | Restore from a read-only mounted archive while source and worker services are stopped. Exact reads require neither live source access nor a writable archive. | U |
| RST-06 | P0 | C | Run the declared application restore checker and negative controls. Wrong inputs, corruption, failed checks and malformed/no-op checker results cannot grant recovery evidence. | P:restore_and_failures |
| RST-07 | P0 | C | Make the checker image missing, mutable, wrong-architecture or inconsistent with its declared digest. Refuse qualification; no implicit substitute is run. | U |
| RST-08 | P0 | C | Try to access production networks, secrets or source paths from the checker. Its sandbox denies access and uses an independent writable copy of the snapshot. | U |
| RST-09 | P0 | C | Restore application data with schema migrations, constraints, indexes and large values. Verify application invariants, not only checksum and SQLite integrity. | U |
| RST-10 | P0 | C | Restore an old snapshot after an application upgrade. Use the explicitly supported application/checker version and expose incompatibility accurately. | U |
| RST-11 | P0 | C | Request the same instance name from different sources or generations. Restore the explicitly selected identity and never another source's newest snapshot. | P:multiple_sources |
| RST-12 | P1 | C+H | Restore the largest supported realistic dataset on the target. Measure recovery time, free-space requirement and usability against agreed recovery objectives. | U |

## Disaster recovery and writer fencing

| ID | Priority | Profile | Stimulus and required observation | Coverage |
| --- | --- | --- | --- | --- |
| REC-01 | P0 | C | Lose worker catalog state but retain the archive. Reconstruct historical records in a separate read-mode state directory without inventing current success. | V:archive_boundaries |
| REC-02 | P0 | C | Fence/uninstall the old worker, reconstruct on a fresh host and apply explicit recovery. Preserve archive identity, change writer identity/epoch and capture both sources. | V:replacement_worker |
| REC-03 | P0 | C | Omit the fencing acknowledgement. Refuse takeover before source grants or writer authority change. | V:replacement_worker |
| REC-04 | P0 | C | Retry a completed takeover with identical inputs. Do not create another writer or advance the epoch again. | V:replacement_worker |
| REC-05 | P0 | C | Use recovery flags against an existing ordinary installation. Refuse replacement of its setup request and preserve runtime state. | V:enrollment_and_activation |
| REC-06 | P0 | C/V | Recover a copied archive on a different filesystem or disk with custom state paths. Validate retained evidence and record the new filesystem only through explicit takeover. | U |
| REC-07 | P0 | C | Restart the old writer against the shared physical archive after takeover. Its stale epoch cannot capture, prune or overwrite control. | U |
| REC-08 | P0 | C+H | Keep an independent old disk copy disconnected during takeover. Verify the operator's old-host/service fencing and label the copy historical; do not claim archive locks remotely fence another disk. | U |
| REC-09 | P0 | C | Mix recovered catalog, control and payloads from different archives or generations. Refuse admission and preserve all conflicting evidence. | U |
| REC-10 | P0 | C | Recover with missing pins, damaged control, incomplete scan or unknown incoming files. Read-only inspection remains explicit; write/retention authority is not fabricated. | U |
| REC-11 | P0 | V | Interrupt each takeover journal, identity, checkpoint and catalog phase. Resume the same operation without a second epoch transition or abandoned source authority. | U |
| REC-12 | P0 | C | Read historical backups after takeover. Exact contents and recovery/manual pins survive the transition. | V:replacement_worker |
| REC-13 | P0 | C+T+F | Restore the supported fixed Telegram reporting profile with queued, accepted and ambiguous jobs. Preserve uncertainty, ownership and receipt cursors through reactivation. | U |
| REC-14 | P0 | C | Request general combined monitor/Signal restoration or unsupported recovered YAML migrations. Refuse safely and point to the supported recovery procedure. | U |

## Scheduling maintenance and time

| ID | Priority | Profile | Stimulus and required observation | Coverage |
| --- | --- | --- | --- | --- |
| SCH-01 | P0 | C+F | After explicit fixture admission, observe actual systemd timer-triggered captures. Each published result identifies its real invocation; no manual trigger substitutes for the timer. | U |
| SCH-02 | P0 | C+L+H | Complete applicable real qualification, activate and observe an actual scheduled backup on the candidate target. | U |
| SCH-03 | P0 | V+F | Reboot across a missed scheduled run. Persistent timer/catch-up behavior matches policy without overlapping writers or duplicate publication. | U |
| SCH-04 | P0 | C | Pause maintenance, request manual capture and inspect the run ID. Refuse the request without starting a new run. | V:restore_and_failures |
| SCH-05 | P0 | C | Explicitly resume maintenance. Clear the pause and complete the intended catch-up pass without re-enrolling the worker. | V:restore_and_failures |
| SCH-06 | P0 | C/V | Let a pause expire automatically, including across reboot and unavailable storage. Honor expiry, prevent overlap and report an unsuccessful catch-up truthfully. | U |
| SCH-07 | P1 | V+F | Cross hourly/daily boundaries, month/year changes and Europe/Vienna DST transitions. Match declared scheduling/reporting semantics without unintended duplicate effects. | U |
| SCH-08 | P0 | V | Step wall time forward/backward and suspend/resume the VM. Future timestamps do not become fresh evidence; leases and deadlines remain safe. | U |
| SCH-09 | P0 | C+F | Make a capture last longer than its schedule interval. Bound overlap/backlog behavior and retain the active run's identity. | U |
| SCH-10 | P1 | C/V | Restart maintenance/notifier/user-manager services during pending work. Resume durable work while unqualified backup timers remain disabled. | P:worker_restart |

## Monitoring and incident state

| ID | Priority | Profile | Stimulus and required observation | Coverage |
| --- | --- | --- | --- | --- |
| MON-01 | P0 | C | Enroll restricted remote monitoring, collect actual host/HTTP/service evidence, qualify and activate continuous collection. | V:workers |
| MON-02 | P0 | C | Produce isolated failures, sustained failures and consecutive recovery samples. Enforce debounce thresholds with correctly spaced real observations. | V:monitor_boundaries |
| MON-03 | P0 | C | Fail HTTP and service probes independently. One healthy probe must not clear another probe's incident. | P:monitor_boundaries |
| MON-04 | P0 | C | Stop collection long enough for evidence to expire, then resume. Status becomes stale/unknown and requires current observations to recover. | V:monitor_boundaries |
| MON-05 | P1 | C | Exercise CPU baseline/warmup, counter reset after reboot and uptime changes. Never compute a fabricated percentage from missing or negative deltas. | U |
| MON-06 | P0 | C/V | Breach CPU, memory, byte-capacity and inode thresholds independently. Enforce breach/recovery hysteresis and preserve subject identity. | U |
| MON-07 | P0 | C | Observe file size/age and SQLite DB/WAL size. Measurements are literal metadata reads and cause no database writes or checkpoints. | U |
| MON-08 | P0 | C | Observe stopped, missing and malformed user services and named rootless containers. Classification follows the probe contract without restarting anything. | U |
| MON-09 | P0 | C | Serve HTTP success, failure, redirect, slow response, invalid TLS and connection loss. Honor method/status/timeout settings; redirects are not followed. | U |
| MON-10 | P0 | C | Rotate authenticated HTTP probe headers through apply. Use the new pinned private inputs; tokens, URLs and response bodies stay out of history and alerts. | U |
| MON-11 | P0 | C | Request an unauthorized probe path, unit, container or command with a monitoring key. Restricted access denies it without borrowing backup/admin credentials. | U |
| MON-12 | P0 | C | Change an endpoint or threshold. Retire the old subject/incarnation; do not report the old endpoint as recovered because a new endpoint is healthy. | U |
| MON-13 | P0 | C+T+F | Lose gateway access before/after submission acknowledgement. Retain event identities, drain backlog and publish the current summary without duplicated incidents. | U |
| MON-14 | P0 | C+T+F | Fill the notification backlog while collection continues. Expose backpressure/unknown health; preserve immutable intents and avoid false recovery. | U |
| MON-15 | P0 | C | Hit history time/count/byte/free-space limits and shrink the policy. Evict only sample history; incident/outbox authority survives interruption. | U |
| MON-16 | P0 | C | Damage sample history and use the documented history-only repair. Retain control, identities and incidents; recollect and requalify before activation. | U |
| MON-17 | P0 | C | Read status/history while collection or delivery is blocked. Return the last committed snapshot with its original timestamp; do not acquire the writer's authority. | U |
| MON-18 | P0 | C/V+L | Stop/power off the worker while an independent heartbeat service is armed. The independent service detects the missing heartbeat within its configured budget. | U |

## Shared notification delivery

These cases use real backup and monitor producers wherever the profile includes
`C`. A direct diagnostic alone does not cover the incident pipeline. Assertions
must distinguish durable enqueue, attempted send, provider acceptance and
recipient visibility. An ambiguous external outcome cannot support a universal
exactly-once delivery claim.

| ID | Priority | Profile | Stimulus and required observation | Coverage |
| --- | --- | --- | --- | --- |
| NOT-01 | P0 | C+T+F | Cause a real backup failure. Follow its identity through producer state, gateway enqueue, send attempt and provider receipt; assert the correct source/incident is reported. | U |
| NOT-02 | P0 | C+T+F | Cause a debounced real monitor outage and recovery. Deliver the ordered outage/recovery events without turning a mere submission acknowledgement into delivery success. | U |
| NOT-03 | P0 | C+T+F | Fail backup and monitoring simultaneously. Keep independent producers, subjects, queues and receipts; recovery of one does not clear the other. | U |
| NOT-04 | P0 | C+T+F | Stop the gateway/provider for an extended period. Captures and observations continue within their own limits; queued reporting remains durable. | U |
| NOT-05 | P0 | C+T+F | Restore gateway/provider access. Drain eligible reports, suppress expired/stale recovery, and issue the current catch-up summary according to policy. | U |
| NOT-06 | P0 | C/V+T+F | Kill the producer or gateway before/after enqueue, grant, send and receipt commit. Retry only when the retained outcome permits it; ambiguous attempts remain explicit. | U |
| NOT-07 | P0 | C+T+F | Repeat a report ID with identical and changed content. Identical replay is idempotent; conflicting content cannot replace an existing attempt. | U |
| NOT-08 | P0 | C+T+F | Deliver old-generation, retired-source, future-basis or out-of-order reports. Preserve history while refusing unauthorized or misleading current effects. | U |
| NOT-09 | P1 | C+T+F | Exercise reminders, daily summaries and period boundaries after prolonged outage. Preserve exact batch membership, observation time and bounded catch-up behavior. | U |
| NOT-10 | P0 | C+T+F | Consume receipts across producer restarts, pagination and compaction. Cursor advancement is durable and cannot skip unsettled effects. | U |
| NOT-11 | P0 | C+T+F | Make the gateway state disk full or its database unavailable. No accepted enqueue/receipt is invented and producers expose uncertainty/backpressure. | U |
| NOT-12 | P0 | C+T+F | Change credentials/destination through an explicitly supported backup-only lifecycle. Retain old pending ownership, require fresh qualification and do not redirect old jobs silently. | U |
| NOT-13 | P0 | C | Attempt a shared delivery-contract change after monitoring enrollment. Refuse before stopping capture or changing gateway/producer authority. | U |
| NOT-14 | P0 | C+T+F | Disable and re-enable a supported gateway/producer combination. Verify documented stop order, retained jobs and separate requalification/activation. | U |
| NOT-15 | P0 | C+T+F | Configure both providers; fail one or make its send ambiguous. Preserve the route contract and provider isolation; do not invent automatic fallback. | U |
| NOT-16 | P0 | C+L | Observe real failure, reminder, catch-up and recovery messages on approved destinations. Verify text, scope and observation times against actual producer events. | U |

## Telegram provider boundaries

| ID | Priority | Profile | Stimulus and required observation | Coverage |
| --- | --- | --- | --- | --- |
| TEL-01 | P0 | C+T | Run an explicit diagnostic through the production transport and trusted TLS endpoint. Repeat it without a duplicate send. | V:provider_diagnostic |
| TEL-02 | P0 | C+T+F | Return HTTP 429 with a retry deadline, restart the gateway, then recover. No early retry; retained work retries only when eligible. | U |
| TEL-03 | P0 | C+T+F | Return transient server errors, then success. Persist retry state and stop sending after terminal acceptance. | U |
| TEL-04 | P0 | C+T+F | Reject credentials or destination access. Expose blocked delivery; do not spin, leak tokens or claim a healthy notification path. | U |
| TEL-05 | P0 | C+T+F | Accept a request but truncate/lose/delay the reply; kill before receipt commit. Retain ambiguity and do not automatically resend or switch providers. | U |
| TEL-06 | P0 | C+T | Use expired/untrusted/mismatched TLS certificates and malformed JSON. Reject unsafe responses; never disable TLS validation to recover. | U |
| TEL-07 | P1 | C+T+F | Send long, Unicode and formatting-sensitive incident text. Respect provider payload bounds without dropping source identity or misrepresenting truncated content. | U |
| TEL-08 | P0 | C+T+F | Rotate the token or chat configuration while work exists. Preserve the supported lifecycle's destination/attempt authority and require requalification. | U |
| TEL-09 | P0 | C+L | Use a dedicated real bot and approved chat. Confirm successful API interaction and actual receipt; test ordinary outage/recovery without deliberately flooding Telegram. | U |
| TEL-10 | P1 | C+L | Revoke bot/chat access and restore it through the supported procedure. Verify visible diagnostics and recovery without exposing private inputs. | U |

The [transport/restart integration test](../../internal/notification/worker/telegram_transport_integration_test.go)
already exercises the real adapter and durable store against local TLS for several
TEL-02 through TEL-05 outcomes. These rows remain `U` for the complete managed
worker-service boundary.

## Native Signal and libsignal

Fresh setup uses `deploy-signal-native`, Go/CGO and Rust libsignal. An orchestration
fixture named `signal-cli` may impersonate that native executable; its filename
is not proof that the actual backend ran. Upstream signal-cli, legacy account
stores and legacy relay profiles are separate compatibility subjects.

| ID | Priority | Profile | Stimulus and required observation | Coverage |
| --- | --- | --- | --- | --- |
| SIG-01 | P0 | N+H | Build and execute the pinned native artifact on AMD64 and ARM64. Verify version, loader dependencies and a real FFI key round trip. | U |
| SIG-02 | P0 | N | Run the actual SDK/adapter integration suite against its local fixtures. Verify provisioning, send/receive, persistence and error propagation across the FFI boundary. | U |
| SIG-03 | P0 | C+N | Stage the actual native child beneath the owned relay. Verify executable pins, process identity, account lease and private socket; a fake native executable is insufficient evidence. | U |
| SIG-04 | P0 | C+N+L | Link a fresh device from the private terminal QR/URI. Complete only after real account identity is stored; ordinary logs/JSON never expose linking material. | U |
| SIG-05 | P0 | C+N+L | Send to self and observe Note to Self on another linked device. Verify the native sync-message path rather than a generic successful send response. | U |
| SIG-06 | P0 | C+N+L | Resolve an approved phone number once during setup and send to its pinned ACI. Resume does not silently rediscover a different recipient. | U |
| SIG-07 | P0 | C+N+L | Use an explicit approved ACI. Verify actual recipient visibility and refusal of malformed or unsupported destination forms. | U |
| SIG-08 | P0 | C+N | Fail recipient discovery before publication, then apply the supported correction. Reuse the linked account and retain correction history instead of linking again. | U |
| SIG-09 | P0 | C/V+N | Interrupt linking before/after started marker, account persistence and completion marker. Unknown outcomes cannot automatically begin another link. | U |
| SIG-10 | P0 | C+N | Damage native database, key, markers or directory ownership; introduce foreign entries, symlinks or hard links. Refuse unsafe startup without creating replacement state. | U |
| SIG-11 | P0 | C+N | Start a second relay/native child or hold a descendant lease. Prevent concurrent account owners, including after parent death and restart. | U |
| SIG-12 | P0 | C+N+L | Stop and resume an intact service, then reboot its host. Reuse the existing linked session and account identity; no unsolicited relinking. | U |
| SIG-13 | P0 | C+N+L | Exercise bounded receive upkeep over time. Maintain protocol state while discarding message content and executing no inbound commands. | U |
| SIG-14 | P0 | N | Return definite device-list rejection and then success from a controlled service fixture. Verify the supported 409/410 repair behavior and bounded retries. | U |
| SIG-15 | P0 | C+N | Lose the send reply, time out, or kill the child after possible acceptance. Retain unknown outcome; no implicit replay at adapter, relay or gateway layer. | U |
| SIG-16 | P0 | C+N+L | Explicitly relink the same account after phone-side device review. Preserve outer ownership, archive old native state, pause delivery and require fresh session-bound qualification. | U |
| SIG-17 | P0 | C/V+N | Interrupt relink and initial-link repair at durable phases. Resume the same reviewed operation and reject changed account/artifact inputs. | U |
| SIG-18 | P0 | C+N | Present a legacy signal-cli store or historical backend pin to fresh setup. Refuse implicit import/conversion or fallback to a different backend. | U |
| SIG-19 | P1 | C+N+H | Soak native receive/send upkeep under target CPU/RAM/task limits. Confirm bounded child lifetimes, lease release and absence of persistent growth. | U |
| SIG-20 | P0 | C+N | Request unsupported registration, groups, attachments or Signal command intake. Refuse/ignore according to the documented interface without unintended sends or execution. | U |

Use [native Signal design and tests](../design/signal-native.md) and the
[operating workflow](../workers/signal.md) as the contract. `make test-signal-native`
is a separate test target; neither ordinary Go tests nor Telegram E2E implies
that it passed. Live network interoperability and recipient visibility remain
separate from its offline SDK fixtures.

## Browser and read-only web service

| ID | Priority | Profile | Stimulus and required observation | Coverage |
| --- | --- | --- | --- | --- |
| WEB-01 | P1 | C+B | Render real worker states and backup rows. Show staged backup, active monitoring and waiting notification state without conflating them. | V:dashboard |
| WEB-02 | P0 | C+B | Disconnect the API, refresh, then reconnect. Remove stale green/healthy presentation and recover without starting jobs. | V:dashboard |
| WEB-03 | P0 | C | Send mutation methods, foreign Host/Origin and unsupported query/path parameters. Refuse them and retain privacy headers. | V:dashboard_boundaries |
| WEB-04 | P0 | C | Attempt public/LAN binds and access outside the intended loopback/SSH tunnel. Refuse unsupported listeners; verified SSH tunneling remains usable. | U |
| WEB-05 | P0 | C+B | Refresh repeatedly with source SSH/provider access blocked. Browser inspection reads cached local state and triggers no remote collection, send or command. | P:dashboard |
| WEB-06 | P0 | C+B | Make one component slow, missing or corrupt. Preserve other sections and visibly label unavailable/stale/future evidence. | U |
| WEB-07 | P0 | C+B | Inspect receipts and paginate bounded views. Do not advance producer cursors or claim a clear queue when the view is incomplete. | U |
| WEB-08 | P0 | C+B | Inject hostile strings into permitted display fields. Render text without script execution or unsafe links; secrets and raw runtime/error bodies stay absent. | U |
| WEB-09 | P1 | C+B | Exercise empty installation, no samples, no backups, large histories and long names. Display honest empty/truncated states with usable navigation. | U |
| WEB-10 | P1 | C+B | Use desktop/mobile widths, keyboard navigation and zoom. Status labels, timestamps and controls remain readable and operable without relying solely on color. | U |
| WEB-11 | P0 | C+B | Change monitoring revisions and present old history. Graphs remain historical and do not merge incompatible subject incarnations. | U |
| WEB-12 | P1 | C+B | Use multiple tabs/clients and slow browser requests. Bound cache/render work and leave collection/delivery services unaffected. | U |

## Security and isolation across components

| ID | Priority | Profile | Stimulus and required observation | Coverage |
| --- | --- | --- | --- | --- |
| SEC-01 | P0 | C | Use a backup key for arbitrary commands, file reads or writes. Forced-command restrictions deny the attempts; no marker file appears. | P:enrollment_and_activation |
| SEC-02 | P0 | C | Attempt PTY, agent/X11 forwarding, port forwarding and alternate SSH subsystems using worker keys. Deny every unapproved capability. | U |
| SEC-03 | P0 | C | Try backup credentials for monitor operations and monitor credentials for snapshots. Enforce separate identities and operation policies. | U |
| SEC-04 | P0 | C | Inspect actual service/container credentials and mounts. Capture/monitor processes cannot obtain provider secrets, administrator keys or unrelated control sockets. | U |
| SEC-05 | P0 | C | Replace a private file after validation, including symlink/hard-link swaps. Retained ownership/digest checks prevent a time-of-check/time-of-use escape. | U |
| SEC-06 | P0 | C | Use shell metacharacters, traversal, newlines and unusual Unicode in names/paths/configuration. Refuse unsupported inputs or preserve literal semantics without shell execution. | U |
| SEC-07 | P0 | C+B | Exercise every error and diagnostic path with seeded canary secrets. No secrets reach logs, manifests, JSON, dashboard, test evidence or ordinary command arguments. | U |
| SEC-08 | P0 | C | Connect as another local UID or spoof a Unix socket/service owner. Refuse unauthorized gateway/relay/LED access and preserve current ownership. | U |
| SEC-09 | P0 | C/V | Replace, delete or replay lock/ownership/history records. Refuse automatic creation of new authority from lost or conflicting state. | U |
| SEC-10 | P0 | C | Run old binaries or stale credentials after upgrade, rotation, revocation and recovery. They cannot regain writer, source or delivery authority. | P:lifecycle |
| SEC-11 | P0 | C | Request access to an unenrolled source, instance, destination or producer. Reject the request even if the underlying account can reach it. | U |
| SEC-12 | P0 | C | Remove resources after a third party changes an owned file/unit. Preserve foreign modifications and report incomplete cleanup rather than deleting blindly. | U |

## Operational limits and endurance

| ID | Priority | Profile | Stimulus and required observation | Coverage |
| --- | --- | --- | --- | --- |
| OPS-01 | P1 | C+H | Run a representative multi-day workload with capture, monitoring, notifications and browser reads. Track memory, FDs, tasks, temporary files and disk growth. | U |
| OPS-02 | P1 | C | Reach configured source/instance/probe/queue/history bounds. Enforce limits predictably without starving healthy scopes or falsely reporting complete coverage. | U |
| OPS-03 | P0 | C/V | Trigger cgroup OOM, task exhaustion and forced child termination. Expose failure, release recoverable leases and never report unfinished work as successful. | U |
| OPS-04 | P1 | C | Saturate network and storage I/O while reading status/history. Inspection stays bounded and background work remains within configured deadlines. | U |
| OPS-05 | P0 | C/V | Repeat failure/recovery/rotation/restart cycles with queued work. State growth and retry counts remain bounded; identities and unresolved outcomes remain stable. | U |
| OPS-06 | P1 | C+H | Exercise large archives and datasets on the intended target. Record capture and restore objectives, not just command exit codes. | U |
| OPS-07 | P0 | C | Cancel the operator command during an ongoing remote operation. Preserve the distinction between local cancellation and unconfirmed remote completion. | U |
| OPS-08 | P1 | C/V | Restart the user manager and reboot the whole host under load. Distinguish process recovery from durable host recovery and verify actual resumed workloads. | P:worker_restart |
| OPS-09 | P1 | C | Run multiple E2E instances concurrently. Unique containers, networks, ports, archives and credentials prevent cross-run interference. | U |
| OPS-10 | P1 | C | Fail the harness during bootstrap and later phases. Record the exact failed phase; cleanup removes only that run's resources and skips are never recorded as passes. | U |

## Telegram commands and preview boundaries

These are preview or retained regression scenarios, not an expansion of the
supported core workflow. Use the exact command/audience profile under test.
Do not enable mutation commands or live sends merely to exercise a refusal case.

| ID | Priority | Profile | Stimulus and required observation | Coverage |
| --- | --- | --- | --- | --- |
| CMD-01 | P0 | C+T+F | Address two workers and similarly named subjects. Dispatch only to the authorized worker and exact incident/context. | U |
| CMD-02 | P0 | C+T+F | Forge chat, thread, sender, quoted context or callback data. Reject unauthorized scope without leaking private state. | U |
| CMD-03 | P0 | C+T+F | Replay a provider update, command or confirmation across restarts. Retain one durable effect identity and its original outcome. | U |
| CMD-04 | P0 | C+T+F | Change permissions or assumptions between preparation and confirmation. Refuse the stale action; pending work cannot keep withdrawn authority. | U |
| CMD-05 | P0 | C/V+T+F | Crash around admission, execution, commit and reply. Reconcile durable outcomes without repeating a potentially committed mutation. | U |
| CMD-06 | P0 | C+T+F | Restore old gateway state after a producer committed an effect. Recovered history cannot authorize that effect again. | U |
| CMD-07 | P0 | C+T+F | Disable/drain command intake while work is queued or in flight. Preserve receipts and enforce the documented boundary for remaining execution. | U |
| CMD-08 | P0 | C+T+F | Compact receipts, rename a supported alias or retire a conversation. Preserve context identity and audit history; stale references cannot redirect actions. | U |
| CMD-09 | P1 | C+T+F | Enforce command rate, size, concurrency and result bounds. Show explicit throttling/truncation without reordering durable effects. | U |
| CMD-10 | P0 | C+N | Present inbound Signal messages that resemble commands. Current native receive maintenance executes no commands. | U |

## Optional LED output

| ID | Priority | Profile | Stimulus and required observation | Coverage |
| --- | --- | --- | --- | --- |
| LED-01 | P0 | C+F | Drive the real gateway-to-daemon protocol with a controlled daemon. Only the pinned daemon, mapping and qualified ownership can change outputs. | U |
| LED-02 | P0 | C+H | Observe each supported initial mapping on the physical target. Actual output corresponds to the intended healthy, incident and unknown states. | U |
| LED-03 | P0 | C+H | Stop the producer/gateway or expire its liveness evidence. A stale success cannot leave a misleading healthy output indefinitely. | U |
| LED-04 | P0 | C+F | Recover one of several independent incidents. The remaining incident or uncertainty still controls the aggregate indication. | U |
| LED-05 | P0 | C/V+F | Interrupt output handoff, clear or recovery. Preserve evidence and refuse stale writers or unreviewed healthy clears. | U |
| LED-06 | P0 | C+H | Change permissions, unplug the device or replace the daemon. Report unavailable output; do not silently adopt new hardware or ownership. | U |
| LED-07 | P1 | C+H | Disable/re-enable a supported fixed output and restart the host. Respect retained configuration, qualification and daemon ownership. | U |
| LED-08 | P0 | C | Request deferred production remapping, device replacement or recovered mapping changes. Refuse without changing physical outputs or history. | U |

## Crash and retry matrix

Instantiate this matrix for deployment, enrollment, capture/publication, pruning,
restore publication, key rotation, takeover, notification delivery, native Signal
link/relink and supported configuration/activity changes. Map each checkpoint to
an actual durable record in the implementation; do not rely on an arbitrary
sleep to guess which phase is active.

| Checkpoint | Required outcome after restart and retry |
| --- | --- |
| Before intent is durable | No externally visible owned mutation is attributed to a committed operation. |
| After intent, before side effect | Resume the same operation ID and original inputs; changed inputs are refused. |
| During staging/transfer | Partial bytes remain unpublished; cleanup touches only proven owned work. |
| After durable side effect, before acknowledgement | Reconcile the retained result; do not blindly repeat the effect. |
| After external send, before durable receipt | Preserve unknown outcome unless the provider supplies definitive idempotency/receipt evidence. |
| During multi-file or multi-database transition | Detect incomplete state and converge using the journal; never guess a new owner. |
| After commit, before response or pending removal | An identical retry reports the original completion without a second effect. |
| During rollback or reconciliation | Preserve both original and recovery failures and the evidence needed to continue. |
| During cleanup or revocation | Retry completes only remaining owned work; newly installed or foreign resources survive. |

For every applicable checkpoint, run graceful termination, SIGKILL and actual VM
power-cut variants. A process kill does not prove power-loss durability. After
recovery, retry unchanged inputs, retry changed inputs, inspect read-only state,
and run a new normal operation to prove the installation remains usable.

## Cross scenario combinations

Use pairwise coverage for independent dimensions and explicitly test dangerous
three-way combinations. Enumerating every Cartesian product would be both
unbounded and misleading; unsupported combinations require refusal evidence.

| Dimension | Required variants |
| --- | --- |
| Architecture | AMD64; native ARM64; wrong-architecture refusal; cross-build plus separate native execution. |
| Installation | Fresh, repeated apply, staged, active, disabled, partial, removed, recovered and historical schema. |
| Application | Binary/image, initial/upgrade/rollback, active/inactive, prod/test, multiple instances and sources. |
| Database | WAL/rollback journal, empty valid schema, busy, large, corrupt, replaced and multi-table application data. |
| Storage | Home archive/supported mount, separate filesystem, read-only, missing, wrong identity, full blocks/inodes, injected I/O errors. |
| Network | Healthy, unreachable, refused, DNS failure, TLS/host-key failure, slow, partitioned and interrupted mid-stream. |
| Time | Current, stale, future, wall-clock step, DST, suspend/reboot and expired pause/qualification/lease. |
| Provider | Disabled, Telegram synthetic/live, native Signal fixture/live, both fixed providers, invalid credentials and ambiguous delivery. |
| Work | Empty queue, queued, in flight, accepted, ambiguous, expired, backpressured and compacted history. |
| Concurrency | Read/write, capture/deploy, capture/prune, export/prune, rotation/capture, policy update/delivery and old/new writer. |

Mandatory compound scenarios include:

1. Application upgrade + concurrent WAL writes + backup capture, followed by a real restore.
2. Source outage + provider outage + restart, followed by truthful catch-up and recovery reporting.
3. Export lease + retention pressure + process/VM interruption, followed by successful retrieval.
4. Key rotation + lost source acknowledgement + worker restart, with both old/new credential checks.
5. Takeover + stale old writer + protected historical snapshot, with exact restore and pruning refusal checks.
6. Provider acceptance + lost reply + gateway restart, without an automatic duplicate send.
7. Monitoring backpressure + incident transition + recovery-message expiry, followed by a current summary.
8. Native Signal relink + uncertain previous send + fresh qualification, preserving the prior attempt's uncertainty.
9. Helper upgrade + queued work + interrupted activation, with supported rollback or explicit pending state.
10. Reboot + missed schedule + maintenance pause, with only admissible catch-up work executed.

## Test record and assertions

Each executable case must retain the following, with private values redacted:

| Field | Required content |
| --- | --- |
| Identity | Catalog case/variant ID, exact test name, run ID and random seed. |
| Candidate | Commit plus dirty-tree/source digest where applicable; operator/helper/image/native backend digests. |
| Environment | Architecture, OS, kernel, systemd/Podman versions, filesystem and runtime resource limits. |
| Boundaries | Which services and processes are real; every fixture, synthetic observation and external dependency. |
| Preconditions | Initial policy, admission state, identities, queue/cursor positions, known data and expected refusal/success. |
| Stimulus | Public command/user flow, deterministic fault checkpoint, fault mechanism and timing. |
| Observations | Exit/result state, durable journal transition, actual service activity, snapshots/rows, receipts, network requests and retained authority. |
| Recovery | Unchanged retry, changed-input rejection where applicable, and successful subsequent normal operation. |
| Artifacts | Redacted logs, verification receipts, database assertions, browser DOM/screenshots when relevant and before/after identity records. |
| Outcome | Passed, failed, blocked, skipped or unverified; precise reason and cleanup result. |

Success requires an independent oracle. Compare restored rows with a known
dataset or independently recorded transactions, not just the receipt generated
by the same operation. Observe actual running image IDs, timer invocations and
SSH authentication. For negative cases, verify both the refusal reason and
unchanged protected state, then prove a neighboring valid operation still works.
A failure caused by invalid test setup must not pass as the intended refusal.

Use bounded polling on observable conditions instead of fixed sleeps. Inject
faults only after confirming the intended phase is in progress. Record seeded
random faults separately from deterministic regression cases. A retry that hides
a flaky failure must not erase the first failure record. Test cleanup must use
only run-owned resources and report remaining resources explicitly.

## Existing entry points and evidence to reuse

| Entry point | Scope and limitation |
| --- | --- |
| `make test-worker-e2e-browser E2E_BROWSER=/path/to/chromium` | Current real container/SSH/systemd/SQLite/browser path; synthetic Telegram diagnostic; no live Signal or production qualification. See [container suite](container-e2e.md). |
| `make test-image-deploy-isolated` | Existing real rootless application deployment integration. Review exact cases before marking catalog rows verified. |
| `make test-backup-worker-isolated` | Existing rootless backup recovery integration, including [`TestRootlessBackupRecoveryIntegration`](../../internal/backup/worker_integration_test.go). |
| `make test-notification-worker-isolated` | Tagged notification service/integration coverage; inspect fixture and provider boundaries per test. |
| `make test-deploy-vm-crash` | Actual VM interruption matrix for binary/image deployment plus backup publication, takeover and pruning. Backup persistence inputs are synthetic (`V+F`). |
| `make test-signal-native` | Separate real native SDK/FFI/adapter tests with local mocks; no live account or recipient proof. |
| `python3 scripts/build-signal-native.py --test --race` | Additional native adapter/SDK race verification; keep native artifact identity with the evidence. |
| `make first-release-software-check` | Audited regular/core race/fixed-recovery software gate. Its synthetic fixture evidence does not grant live qualification. |
| `make release-check` | Application release aggregate, including full regular/race tests, isolated profiles, VM crash and browser E2E. Merely adding a dependency does not enforce CI or prove it was executed. |
| [Operator live checklist](first-release-live.md) | Actual target, provider, storage, restore and optional Signal/LED qualification. |

Use the [historical acceptance criteria](acceptance.md) to locate existing
supporting tests, the [native Signal design](../design/signal-native.md) for the
active backend boundary, and the [first-release scope](../plans/first-release.md)
to keep preview features separate. Before closing a catalog family, attach exact
test names and passing variants to the candidate; preserve every remaining gap
inside that family rather than treating a nearby passing test as full coverage.
