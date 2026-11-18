# Fresh Signal from server.yaml

Native Signal direct alerts are supported by the Pi/server operating workflow.
Signal commands, groups/attachments, legacy takeover and general account/service
replacement remain deferred. See the
[first-release scope](../plans/first-release.md).

Examples and supporting files: [repository examples](../../examples/workers).
Run repository-relative commands from the repository root unless stated otherwise.

The short commands support a fresh linked Signal account for direct alerts, alone
or alongside Telegram. Coordinator adoption of an already owned native service is
covered in [import/adoption](import.md). Explicit same-account relinking is described below. Legacy account import and
interactive Signal commands remain outside this workflow. Start
with [signal.yaml](../../examples/workers/signal.yaml). Keep `status_leds.enabled` false for this workflow.

For the guided flow, use `deploy workers setup manager`. Signal prompts explain
the account selector and recipient choices before linking. The recipient defaults
to `self` (Note to Self); an international phone number or approved ACI is also
accepted. Inputs default to hidden entry and are validated before staging. See [guided setup](setup.md) for prerequisites and activation.

Fresh setup uses the separate Go/CGO `deploy-signal-native` executable, backed by
libsignal 0.96.4. Build it with `make test-signal-native` on the target architecture,
or use the documented cross build. See [native transport](../design/signal-native.md)
for pinned inputs, bundle assembly and ABI requirements (glibc 2.39 or newer for
the verified builds). Supply it in the worker bundle or declare its exact SHA256:

```yaml
notification_worker:
  providers:
    signal:
      account_file: ~/.config/private/signal-account
      recipient_file: ~/.config/private/signal-recipient
      # Optional target-native runtime override; otherwise use the bundle.
      # executable: ~/.local/bin/deploy-signal-native
      # executable_sha256: <exact SHA256>
```

The account file holds the existing Signal account's phone number or ACI selector.
Use `account_input` and `recipient_input` for private files on the operator's
computer. A recipient input accepts **self**, an international phone number, or
an approved ACI UUID. The configure wizard defaults to `self`.

Self resolves locally to the linked account and uses Signal's linked-device
Note-to-Self sync format. Phone discovery happens once during setup and must
return one exact match. If discovery fails before recipient/service publication,
correct the same private recipient input to `self` or an approved ACI and resume
with the same declaration and artifacts. Setup retains an immutable correction
receipt and reuses the linked device. Account, paths and other pins cannot change
through this correction. After recipient publication, destination changes require
a separately supported reviewed lifecycle.
The resolved ACI and original input pins are saved privately. Resume does not
rediscover or change the recipient. Existing target `recipient_file` references
must contain an approved **ACI UUID**. The runtime only accepts pinned ACIs.

Use owned mode-0600 files. Keep private values out of YAML and command arguments.
`deploy notification-worker configure manager` collects missing inputs. The
primary phone needs an existing Signal account; this worker links a device and
does not register an account. Groups, usernames and attachments are not supported.

The native artifact must match the target architecture. Native execution checks
its pinned version and linked public account identity before service ownership is
published. A dynamically linked artifact also needs its dependencies on the target.
Existing `signal-cli` account directories are not imported; use a fresh linked
device and account directory. Backend identity and state are never silently
converted. The old Telegram-only candidate remains a separate frozen artifact.

```sh
deploy notification-worker manager
deploy notification-worker resume manager
deploy notification-worker status manager
```

Fresh linking uses the controlling terminal for the private linking payload; it
shows a QR plus link URI privately and does not write them to ordinary output,
JSON, errors or operation journals.
Complete linking using Signal on your device. JSON and unattended runs can resume
an already linked operation but return `signal_link_required` before a new link.
Resume the same declaration in a terminal. An uncertain native linking outcome
requires review; retries never launch another link automatically.

Defaults place the account and inbox beside the gateway state and the service and
immutable artifacts beneath its data directory. Explicit `data` and `socket`
overrides resolve on the target. The socket must be inside its private service
directory and fit the Unix socket path limit. Target home/XDG values, owned paths,
credential contents and artifact digests are pinned in private operation records.

If a linking attempt has an uncertain outcome, inspect linked devices on your
phone and run the same short resume command in a terminal. The guided review
requires an explicit `yes` before inspecting that retained native account; it never
launches a second link automatically. If the original attempt cannot be completed, the explicit relink workflow below
can replace that uncertain device after phone-side review. JSON and unattended mode report the review requirement and do not
approve it. Status can inspect an interrupted account/service setup before the
gateway exists.

The first install starts verification services, without production delivery or a
test send. Declaring a local backup consumer enrolls its real producer through
`deploy backup-worker manager`; the dependency uses the same linking workflow.
Record actual observations with `deploy notification-worker qualify manager`,
then reapply to admit qualified shared delivery. Backup qualification and schedule
activation remain separate.

```sh
deploy notification-worker test manager
# Explicitly check the other YAML-configured destination, if present:
deploy notification-worker test manager --provider signal
deploy notification-worker uninstall manager
```

The default test selects the sole provider or the `alerts` route's declared
primary. `--provider telegram` or `--provider signal` selects that configured fixed
destination for this diagnostic only; it does not change YAML routing or supply
credentials. There is no automatic fallback. The command records one attempt per
provider and installed revision, verifies the Signal socket's owning process, and retains an
unknown outcome after a lost reply. Provider acceptance does not establish
recipient visibility or production qualification.
Selecting the primary explicitly returns its existing default-test record, so it
cannot repeat an earlier uncertain send. The other provider has a separate record.

Uninstall currently requires an unbound gateway. It removes the gateway service
before its Signal service, resumes interrupted removal, and retains the account,
inbox, credentials and history. It keeps the native ownership fence. Reinstall,
removal of a gateway with enrolled producers requires its dedicated lifecycle; deleting retained state is not a supported shortcut.

## Resume an intact stopped service

If the installed native Signal service stops, run:

```sh
deploy notification-worker resume manager
```

Explicit resume checks the original account, inbox, executable digests, unit and
completion records, and requires the owned unit to remain enabled and loaded. It
also checks that the native account lease is free before starting the service.
The original link and installation receipts stay unchanged; a separate bounded
restart journal records the operation. A lost reply resumes that journal without
starting an already healthy process again. This works after gateway helper or
policy-scope changes while retaining the native child's original pins.

Ordinary apply and status do not restart a stopped service. Disabled or changed
units, missing history, busy accounts and removed installations need their own
review; resume does not recreate state or relink an account. The installed helper
must advertise restart support before any restart intent is written. This does
not implement legacy-account adoption, service replacement or account recovery.

## Replace a broken linked-device session

Use the same inventory, original account, native artifact and service ownership:

```sh
deploy notification-worker relink manager
# After interruption, reconcile that exact operation:
deploy notification-worker relink-resume manager
```

The terminal prompt asks you to review **Signal → Settings → Linked devices** and
remove the old worker device, including any unconfirmed attempt. Type `relink`
only after that review. Deploy pauses production delivery through its existing
qualification lifecycle, stops the owned account service, archives the previous
native database/key directory and displays one private replacement QR. Link the
same primary account. A different ACI is rejected.

The original gateway, producer, service, account identity, inbox, queues and
unknown-send history remain. An interrupted attempt resumes its retained operation;
if the provider outcome is unknown, it cannot silently create another device.
Review/remove that attempt on the phone before explicitly starting a new `relink`.
Missing ownership files are a recovery error; deleting state is not a shortcut.
An interrupted first link can use the same reviewed repair before gateway setup
has finished; resume normal setup afterward.

After completion, perform fresh provider observations, then run:

```sh
deploy notification-worker qualify manager
deploy notification-worker apply manager
deploy monitor-worker apply manager   # if declared; rebind the same gateway
```

The new session invalidates old notification qualification. Monitoring remains
staged after its rebind: collect fresh samples, qualify and explicitly activate it.
JSON/unattended mode cannot authorize a new device or display linking material.
Relinking repairs a same-account session; full disaster recovery or importing a
signal-cli account directory remains separate.

## Telegram updates alongside Signal

Before any producer reservation or enrollment, you can select new Telegram token
or chat files in YAML and run `deploy notification-worker manager`. Keep the old
files and leave the Signal declaration and artifact unchanged. This retains the
native account, link, inbox, service receipt and running process while updating
the gateway's Telegram policy. See [credential updates](README.md) for the file
reference rules and explicit diagnostics.

Interrupted updates resume with the same YAML and `deploy notification-worker
resume manager`. Both old/new Telegram inputs and the retained native authority
are checked before completion. A missing provider intent or native receipt must
be restored; retry does not recreate it or relink Signal. An independently stopped
native service may use its existing explicit restart lifecycle after those checks.
Changing the Signal account itself or its service/artifact lifetime still
requires the remaining migration work.

Owned direct Signal gateways with an enrolled local backup can change private
references and recipients through the [shared provider workflow](README.md#owned-signal-recipient-and-reference-changes).
Keep the same account bytes, native service, inbox, socket and executables, and
retain old files. Production changes pause for fresh qualification; immutable
recipient approvals and reporting exclusions retain the original authority.
Command intake, recovered variants and account/service replacement stay separate.
