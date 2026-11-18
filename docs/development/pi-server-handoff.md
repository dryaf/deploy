# Pi/server candidate handoff

The matching development kit is `dist/pi-server-candidate/`, with archive
`dist/pi-server-candidate.tar.gz`. It contains the same Deploy helper as its
operator executable, matching offline backup images and separate pinned native
Signal binaries for Linux amd64 and ARM64. Earlier Telegram, Signal preview and
operator-only setup candidates remain frozen and lack the new monitoring/relink
workflow. This candidate is not live-qualified.

The current kit adds the read-only web overview for live tests. Its preceding
archive remains unchanged under `dist/workspaces/pi-server-before-web-20261118/`.

It also includes the updated README, minimal/annotated YAML examples and grouped
CLI help. The kit preceding that polish is retained unchanged under
`dist/workspaces/pi-server-before-doc-polish-20261118/`.

The current kit includes the 2026-11-18 critical-review fixes for saturated
outboxes, guarded message expiry, completed source retirement and history byte
limits, plus the second review's concurrent inspection, guided monitoring resume
and interrupted-uninstall recovery fixes. The kit preceding these three fixes is
retained unchanged under `dist/workspaces/pi-server-before-ux-fixes-20261118/`.
The older 2026-11-17 kit is held under
`dist/workspaces/pi-server-before-review-fixes-20261118/` with its original archive
checksum; use the rebuilt current kit for live qualification. Existing native
Signal binaries and frozen backup runtime layers are reused unchanged.

## Verify and preload

Check the archive checksum retained beside it before extracting. Inside the kit:

```sh
sha256sum --check SHA256SUMS
python3 verify-images.py workers --verify-only
```

Keep `deploy`, `deploy-linux-*` and `workers/` together. The launcher chooses the
operator's architecture; the catalog independently selects each target's helper.
On the Pi, check its installed OS with `getconf GNU_LIBC_VERSION` and run the
**ARM64 Signal executable listed in `workers/catalog.json`** with `--version`
and `self-test`. The native build requires glibc 2.39 or newer plus the recorded
C++/GCC libraries. These checks must execute on the Pi. Emulated tests establish
no native host or provider qualification.

Read `workers/images.json` for the ARM64 archive filename and exact image
reference. As the Pi's non-root worker user, run `podman load --input` with that
archive, then `podman image inspect` with the exact reference. Preload before
setup on an offline Pi. Both architecture images have distinct repository names.
An image tag or a different digest cannot substitute for the catalog reference.
Backup runtime packages reuse the frozen verified image layers; the new helper
is the only added layer. Signal runs separately on the host through its owned
relay, with no CGO dependency in the backup/monitoring helper.

## Start the supported workflow

Use [the complete inventory example](../../examples/workers/monitoring.yaml),
replace hostnames/users, and opt the selected application SQLite databases into
backups through their application declarations. Whole-server filesystem backup
is not implied by selecting a host.

```sh
./deploy --servers /path/to/server.yaml workers setup pi
```

For the live tests, start the [read-only web overview](../workers/web-overview.md)
as the Pi worker user in another terminal:

```sh
./deploy --servers /path/to/server.yaml workers web pi
```

Forward port 8787 over SSH from your computer and open `http://127.0.0.1:8787`.
The overview reads existing local evidence; it never initiates jobs or sends.

The private Signal recipient prompt defaults to `self` (Note to Self), with
international phone number or approved ACI alternatives. Link its private QR on
the existing primary phone. Account registration and signal-cli state import are
outside this workflow. The guide stages services, requires actual provider and
backup observations, asks for a manual backup and explicit schedule activation,
then collects real monitoring samples and offers monitoring activation.

Follow [guided setup](../workers/setup.md), [Signal](../workers/signal.md) and
[monitoring](../workers/monitoring.md). After relinking, repeat provider
qualification and apply, then apply monitoring to rebind the same gateway,
collect current samples, qualify and activate it explicitly. An interrupted
unknown operation stays retained; review the reported action instead of deleting
state or repeating a new link/send.

## Record live evidence

Complete the applicable [live checklist](first-release-live.md), including
FR-L12 for Signal and FR-L14–FR-L17 for monitoring. Check actual Pi reboot and
systemd/lingering, storage loss and low space, source/SSH denial, independent
probe failures/recovery, real message visibility, provider outage and an isolated
application restore. The Pi cannot send while powered off; use an independent
heartbeat service when off-machine detection is required.

Keep `SOURCE-INVENTORY.json`, `EVIDENCE.json`, artifact checksums and your dated
observations together. Software fixtures use synthetic providers and cannot
supply passing live observations. General monitor/Signal disaster recovery,
Signal commands/groups/attachments, anomaly detection, OTLP and arbitrary
configuration combinations remain outside the selected operating contract.
