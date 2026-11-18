# First-release operator checklist

Run after the software checks on a disposable target. Live execution belongs to
the operator; all rows begin **pending**. Use the [release scope](../plans/first-release.md)
and retain candidate commit/tree, catalog/helper/image digests, architecture,
host prerequisites, timestamps, commands, observations and resulting identities.
Use the packaged CLI beside its `workers/catalog.json`, or point each worker
explicitly at that catalog through `artifacts.catalog`. Preload the matching
OCI backup image under the worker user as described in the candidate README.
Never include credentials in the evidence record.

Use the matching `dist/pi-server-candidate/` kit and its
[handoff](pi-server-handoff.md) for the complete Pi/server workflow. Keep its
operator, catalog, helpers, native Signal artifacts and backup images together.
The older frozen Telegram, Signal preview and operator-only setup kits remain
historical evidence; they lack the new monitoring/relink implementation. Record
both the operator executable and catalog/runtime digests with observations.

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
| FR-L02 | Configure the selected Telegram/Signal provider with private files; explicitly test and observe the intended destination, qualify and admit delivery | Pending |
| FR-L03 | Enroll a remote source, run a manual backup, verify its archive, qualify and activate the schedule; observe a scheduled backup | Pending |
| FR-L04 | Pull a snapshot with the source unavailable; restore an actual selected application into isolation and verify application data | Pending |
| FR-L05 | Observe source/provider failure, retained capture during delivery outage, delayed reporting, recovery and freshness without a false healthy result | Pending |
| FR-L06 | On the supported backup-only topology, apply a producer policy change alone; interrupt/resume, record fresh qualification and verify original archive/producer/reporting ownership | Conditional/pending; shared monitoring gateway contract changes are refused |
| FR-L07 | On the supported backup-only topology, disable/re-enable each shared activity switch separately; verify capture/report stop ordering, retained queue and history, fresh notification evidence, new manual backup and explicit capture activation | Conditional/pending; monitoring uses its retained-declaration `disable`/`activate` commands |
| FR-L08 | Interrupt/reboot at applicable lifecycle boundaries; resume the exact request, reject changed input and preserve uncertain outcomes | Pending |
| FR-L09 | For the supported Telegram recovery profile, follow specialist fixed-configuration recovery through restored reporting; verify historical accepted work is not resubmitted and missing proofs block activation | Conditional/pending; combined Signal/monitor disaster recovery is deferred |
| FR-L10 | Exercise safe stop and the documented applicable removal/disposition workflow; retained archive/identities/history remain inspectable | Pending |
| FR-L11 | If opting into Telegram read-command preview, verify actor/conversation isolation, disable/resume and saved results; mutation is outside the core gate | Conditional/pending |
| FR-L12 | If opting into Signal direct alerts, use the exact libsignal backend artifact; check native ARM64 loader/ABI and FFI self-test, private QR linking, self Note-to-Self visibility and a separate approved phone/ACI recipient, receive upkeep, outage/unknown send, restart/reboot without relinking, explicit same-account relink, interrupted initial-link repair and fresh session-bound qualification, plus measured CPU/RAM | Conditional/pending |
| FR-L13 | If opting into LEDs, observe fixed mappings, failure/recovery timing, output toggles, device permission and preservation of foreign clients | Conditional/pending |
| FR-L14 | Monitor the Pi and each application host; inspect CPU warmup, uptime/memory/disk and history; activate only after fresh samples; reboot and verify the real user service | Required/pending for Pi/server workflow |
| FR-L15 | Induce isolated host/HTTP/service/container failures and resource thresholds; observe debounce, reminders and independent recovery; disconnect SSH/provider, interrupt a sample and test stale evidence without false recovery; inspect status/history during collection and backlog delivery; fill a disposable outbox, observe unknown backpressure status, then restore delivery and verify original event identities drain | Required/pending for Pi/server workflow |
| FR-L16 | Edit a probe endpoint/criterion and history limits separately; collect new evidence, qualify/activate, confirm old incidents are retired and backup/gateway identities remain; lower a populated history byte limit and verify actual shrink; verify unsupported shared gateway changes are refused without gateway/backup effects; exercise low-space history and restricted-key negative controls | Required/pending for Pi/server workflow |
| FR-L17 | Retire a monitoring target, complete its revocation, remove its inventory alias and verify later apply/uninstall succeeds without that host; on a disposable installation interrupt uninstall after unit deletion, repeat it and confirm completion without reenrolling sources; preserve backup keys/archives, reject old revocation receipts after reinstall; test an independent worker heartbeat by powering off the Pi | Required/pending for Pi/server workflow; external heartbeat conditional |
| FR-L18 | Open the read-only overview through the SSH tunnel during setup, normal operation, source/provider failure and stopped workers; inspect fresh/stale/missing data, private-input exclusion and disconnected-browser behavior; verify capture/delivery/services continue independently and page refresh starts no jobs | Required/pending when using the overview |

Finish with unchanged apply/status/plan on all declared workers. Record failed and skipped
observations explicitly. Do not publish a core-qualified claim until all applicable
FR-L01–FR-L10 and FR-L14–FR-L17 rows pass, with FR-L12 when Signal is selected and FR-L18 when the overview is used. Preview qualification does not extend recovery/composition
support. The broader application deployment release checks remain separate.
