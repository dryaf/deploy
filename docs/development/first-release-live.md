# First-release operator checklist

Run after the software checks on a disposable target. Live execution belongs to
the operator; all rows begin **pending**. Use the [release scope](../plans/first-release.md)
and retain candidate commit/tree, catalog/helper/image digests, architecture,
host prerequisites, timestamps, commands, observations and resulting identities.
Use the packaged CLI beside its `workers/catalog.json`, or point each worker
explicitly at that catalog through `artifacts.catalog`. Preload the matching
OCI backup image under the worker user as described in the candidate README.
Never include credentials in the evidence record.

For FR-L01, require the actual setup image/SQLite/Bubblewrap self-test to pass.
Capture runs with keep-id and the worker's nonzero UID/GID, all capabilities
dropped, no new privileges and a read-only root. Its proc-only mask exception
allows Bubblewrap to create its own private proc mount; other containers retain
their normal masks. Verify the generated capture unit uses that same profile.
Software image probes do not establish user-manager, cgroup or native ARM64
qualification on the target.

| ID | Observation | Initial status |
| --- | --- | --- |
| FR-L01 | Install packaged helpers and exact backup image on fresh amd64 and native ARM64 targets; verify prerequisite errors and home/XDG paths | Pending |
| FR-L02 | Configure Telegram with private files; explicitly test and observe the intended destination, qualify and admit delivery | Pending |
| FR-L03 | Enroll a remote source, run a manual backup, verify its archive, qualify and activate the schedule; observe a scheduled backup | Pending |
| FR-L04 | Pull a snapshot with the source unavailable; restore an actual selected application into isolation and verify application data | Pending |
| FR-L05 | Observe source/provider failure, retained capture during delivery outage, delayed reporting, recovery and freshness without a false healthy result | Pending |
| FR-L06 | Apply a producer policy change alone; interrupt/resume, record fresh qualification and verify original archive/producer/reporting ownership | Pending |
| FR-L07 | Disable/re-enable each shared activity switch separately; verify capture/report stop ordering, retained queue and history, fresh notification evidence, new manual backup and explicit capture activation | Pending |
| FR-L08 | Interrupt/reboot at applicable lifecycle boundaries; resume the exact request, reject changed input and preserve uncertain outcomes | Pending |
| FR-L09 | Follow specialist fixed-configuration Telegram recovery through restored reporting; verify historical accepted work is not resubmitted and missing proofs block activation | Pending |
| FR-L10 | Exercise safe stop and the documented applicable removal/disposition workflow; retained archive/identities/history remain inspectable | Pending |
| FR-L11 | If opting into Telegram read-command preview, verify actor/conversation isolation, disable/resume and saved results; mutation is outside the core gate | Conditional/pending |
| FR-L12 | If opting into Signal direct alerts, use the exact libsignal backend artifact; check native ARM64 loader/ABI and FFI self-test, fresh linking, ACI recipient visibility, receive upkeep, outage, restart/reboot without relinking and measured CPU/RAM | Conditional/pending |
| FR-L13 | If opting into LEDs, observe fixed mappings, failure/recovery timing, output toggles, device permission and preservation of foreign clients | Conditional/pending |

Finish with unchanged apply/status/plan on both workers. Record failed and skipped
observations explicitly. Do not publish a core-qualified claim until all applicable
FR-L01–FR-L10 rows pass. Preview qualification does not extend recovery/composition
support. The broader application deployment release checks remain separate.
