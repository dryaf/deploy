# Native Signal transport

Fresh Signal direct-alert setup uses `deploy-signal-native`, a separate Go
executable using Rust libsignal through CGO. The backup/gateway helper keeps its
existing CGO=0 build. Signal has its own native/provider live gate within the supported Pi workflow.

Deploy owns the private Unix HTTP relay, account lease, executable digest,
link-attempt journal, service identity, recipient approval and delivery outbox.
The native child owns Signal provisioning, cryptography, protocol sessions,
prekeys and its SQLite store. No Rust or CGO package enters Deploy's Go module.

## Build boundary

Use Python 3.12 or newer, Go 1.26, a Linux C/C++ compiler and binutils (`readelf`). Cross compilation
also needs the target's libc/C++ development sysroot.

`packaging/signal-native/upstream.lock.json` pins the signal-go source revision,
source archive checksum and matching libsignal 0.96.4 archives for Linux amd64 and
ARM64. The archives are prebuilt by the Go binding project; they are not an
independent local Rust source-build verification. Mandatory checksum checks apply
to downloads and cache hits. There is no unverified fallback or automatic upgrade.

The small command in `packaging/signal-native/adapter/` is an explicit source
overlay compiled inside the pinned SDK. This allows access to its internal SQLite
and FFI APIs without pretending they are a stable public interface. Updates must
review the SDK, its header and its matching static library together. Dependencies
and caches remain separate from Deploy's `go.mod` and `go.sum`.

```sh
make test-signal-native
# Native build on a 64-bit Pi:
make signal-native
# Cross build with an installed ARM64 C/C++ sysroot:
CC=aarch64-linux-gnu-gcc python3 scripts/build-signal-native.py --arch arm64
```

Outputs are `dist/signal-native/linux-<arch>/deploy-signal-native`, `build.json`
and `LICENSE.signal-go`. `--offline` requires cached inputs and Go modules;
`SIGNAL_NATIVE_CACHE` selects the private build cache. The output includes a
statically linked Rust library but still depends on the target's dynamic libc and
C++ runtime. The verified builds require **glibc 2.39 or newer**, `libstdc++` and
`libgcc_s`; build success does not establish compatibility with an older Pi OS.
The executable stack is disabled. `self-test` performs an offline FFI key round
trip; it does not contact Signal or prove messaging interoperability.

The operator selected the latest 64-bit Raspberry Pi OS. As checked on 2026-11-15,
the [current images](https://www.raspberrypi.com/software/operating-systems/) use
Debian 13/Trixie, whose [libc6 package](https://packages.debian.org/trixie/libc6)
is glibc 2.41. This clears the measured library-version floor on paper; the
installed OS and exact executable still need the native FR-L12 loader check.

Use the two binaries as `WORKER_SIGNAL_AMD64` and `WORKER_SIGNAL_ARM64` inputs to
the normal worker-bundle assembly, or select the target executable and its exact
SHA256 in YAML. The core Telegram release does not require these inputs.
The separate [preview candidate handoff](../development/pi-server-handoff.md)
describes the prepared matching kit and offline checks before operator tests.

## Supported protocol surface

The child accepts only the exact bounded grammar emitted by Deploy's existing
relay: version probe, fresh named-device linking, reviewed per-operation relinking,
setup-only recipient resolution, local public account inspection, direct text
send and receive maintenance. It is not a general signal-cli command
implementation. Its identity is `deploy-signal-native libsignal-0.96.4-v1`.

Runtime destinations are pinned **ACI UUIDs**. Setup additionally accepts self
(local ACI resolution) and exact international-phone discovery. A reviewed relink
preserves the original account/service identity. Groups, attachments, account
registration, history transfer and interactive commands are not exposed.
The reviewed SDK overlay supplies the proper SyncMessage.Sent Note-to-Self
format, excludes the current device and follows only explicit 409/410 device-list
rejections. Its source hashes are recorded separately in build.json. Linking uses an existing primary device; the link URI
goes only to Deploy's private terminal writer. Receive maintenance drains events
for session/prekey upkeep and discards message content. It cannot execute commands.
It runs in bounded child windows under the relay's existing account admission.

The SDK may retry a send after a definite device-list rejection (409/410). The
adapter does not retry an ambiguous send. The gateway's durable attempt record
continues to retain unknown outcomes after timeouts, lost replies or child failure.
Service health proves local ownership/admission, not a successful connection to
Signal or a human-visible alert.

## State and interruption rules

Native state lives under `libsignal-v1/` inside the account directory. The outer
Deploy account lease remains held by the service and inherited by supervised
children. An additional native store lock serializes child access. Directories
are owned 0700, files 0600; symlinks, hard-linked files, foreign entries and missing
keys beside an existing database are refused. SQLite paths are anchored to an
open directory descriptor.

A generated local key seals the SDK's account blob. This is **not full database
encryption**: protocol/session tables contain sensitive material, and the local
key is stored alongside the database. Protect the whole account directory as a
credential, separately from backup archives and source keys.

Before provisioning, `link.started` is written and synced once. A failed or
interrupted attempt cannot automatically link again. Completion requires stored
account state and a separate synced completion marker. Deploy's independent
link journal still fences uncertain outcomes and controls operator review. Partial
registration without complete local state remains a manual linked-device cleanup
case; the adapter does not silently replace the device.

Old `signal-cli` directories are not imported. Historical preview version pins
remain explicitly distinct in existing readers/fixtures; fresh setup selects the
native backend. There is no implicit service/account migration. Explicit reviewed same-account
relinking archives old native state, fences unknown attempts and binds fresh
qualification to the completed session. See [operator recovery](../workers/signal.md#replace-a-broken-linked-device-session).

## Qualification

Offline verification covers FFI calls, SDK mock provisioning/messaging/receive,
SQLite persistence, adapter invocation limits, state damage, exclusive leases,
interrupted linking and a single send after uncertain replies. Core integration
fixtures verify version and executable pins, account identity, private relay
delivery and retained ownership. They use synthetic providers.

The operator must qualify the exact ARM64 executable on the real Pi: loader/ABI,
linking, direct receipt visibility, receive upkeep, provider outage, service
restart, reboot and measured CPU/RAM. Emulation is diagnostic only. See
[FR-L12](../development/first-release-live.md). The frozen Telegram candidate
predates this transport change; it is not libsignal qualification evidence.

Upstream sources: [official libsignal](https://github.com/signalapp/libsignal),
[pinned Go bindings and client](https://github.com/thehappydinoa/signal-go/tree/bd22346d07782a5adaee8ffb79f54c043200532f).
