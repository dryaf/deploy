# Signal preview candidate handoff

The latest local `dist/worker-setup-candidate/` and its `.tar.gz` add the guided
operator CLI to the pinned Linux amd64/ARM64 worker helpers, backup OCI archives,
catalog and Go/CGO Signal backend. The kit's `./deploy` launcher selects the
operator architecture automatically. This is a candidate for operator qualification.
The earlier `dist/signal-preview-candidate/` remains frozen; it supplies the same
runtime artifacts and predates the guide. The new operator source is under
`source/`; the exact runtime source/evidence is retained separately in
`runtime-source/` and `runtime-evidence/`.
The frozen `dist/first-release-final/` Telegram kit remains a separate artifact.

The new backup images retain the frozen kit's exact runtime layers and add the
new helper. Runtime packages were neither upgraded nor downloaded. The Signal
backend runs on the host through its owned relay, outside the backup image.
The kit includes build metadata, license, source snapshots and software evidence.
No credentials, installation state or synthetic qualification are included.

## Check the copied kit

Check the archive against its separately retained `.sha256` before extracting.
Inside the extracted candidate directory, run:

```sh
sha256sum --check SHA256SUMS
python3 verify-images.py workers --verify-only
```

The verifier checks the exact catalog, every declared helper/Signal/LED file,
both OCI manifests/layers and each image's effective embedded helper. It does
not execute artifacts, contact providers, load images or write qualification.
Checksums identify the supplied bytes; retain the original archive digest with
your test observations.

## Check native execution on the Pi

Copy the kit to the Pi. As its non-root worker user, run these offline checks
from the candidate directory:

```sh
uname -m
getconf GNU_LIBC_VERSION
./deploy-linux-arm64 --help
python3 - <<'PY'
import json
from pathlib import Path
import platform
import subprocess

assert platform.machine() == 'aarch64', 'This check is for the ARM64 worker host'
entry = json.loads(Path('workers/catalog.json').read_text())['linux']['arm64']
backend = str((Path('workers') / entry['signal']['file']).resolve())
subprocess.run([backend, '--version'], check=True)
subprocess.run([backend, 'self-test'], check=True)
PY
```

Expect `deploy-signal-native libsignal-0.96.4-v1` and a successful FFI self-test.
The backend needs glibc 2.39 or newer plus its C++ runtime dependencies. These
commands do not link an account or send a message. Record their actual results;
an emulated check or build manifest does not qualify the Pi.

## Preload and set up

As the same worker user on the Pi, load its exact backup image:

```sh
python3 - <<'PY'
import json
from pathlib import Path
import subprocess

entry = json.loads(Path('workers/images.json').read_text())['images']['arm64']
subprocess.run(['podman', 'load', '--input', str(Path('workers') / entry['file'])], check=True)
subprocess.run(['podman', 'image', 'inspect', entry['reference']], check=True)
PY
```

Keep the operator CLI beside `workers/`: use `./deploy` from the kit on either
supported architecture. The launcher selects `deploy-linux-amd64` or
`deploy-linux-arm64`; both discover the adjacent catalog
and select artifacts for the target host. An explicitly configured
`artifacts.catalog` must point to this candidate's catalog, not the frozen kit.

Run `./deploy workers setup manager` to follow the [guided setup](../workers/setup.md).
Follow [getting started](../getting-started.md) and the
[Signal worker guide](../workers/signal.md) for SSH/host prerequisites, private
inputs, fresh linking and explicit notification qualification. Direct Signal
destinations require recipient ACI UUIDs. Existing signal-cli state is not
imported. Use a fresh named linked device and private account directory.

Installation first stages verification services. Record actual observations,
qualify notification delivery, complete a manual backup, qualify backups and
explicitly activate the schedule. Do not substitute build results for these
steps. This worker backs up opted-in SQLite databases; it is not a full server
filesystem backup.

Complete the applicable rows of [the live checklist](first-release-live.md),
including FR-L12 for Signal, against this candidate's digests. Real provider
receipt, receive upkeep, outage/reboot behavior, native resources, user-manager
and application restore observations remain operator work. The software evidence
states which earlier full regression and focused race results are reused; this
packaging step does not claim a new full core or whole-module race gate.
