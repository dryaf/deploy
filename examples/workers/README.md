# Worker configuration examples

For one Pi with a few application servers, start with **[monitoring.yaml](monitoring.yaml)**.
It is a complete minimal `server.yaml` for guided Signal, backup and monitoring
setup. For a new inventory, run `install -m 600 examples/workers/monitoring.yaml server.yaml`
from the repository root. Replace the hostnames. SSH defaults to `deploy`. Add
`user` on hosts with a different login, then start setup.

```sh
deploy workers setup
```

The [Pi/server reference](pi-server-reference.yaml) makes timing, thresholds,
history and notification routing explicit. It also contains commented examples
for HTTP, service, container and SQLite metadata probes. Add only the checks that
exist in your applications. No web configuration block is required.

| Example | Purpose |
| --- | --- |
| [monitoring.yaml](monitoring.yaml) | Recommended minimal Pi + two application servers + Signal |
| [pi-server-reference.yaml](pi-server-reference.yaml) | Annotated supported Pi/server settings and optional probes |
| [telegram.yaml](telegram.yaml) | Minimal backup + Telegram, without monitoring |
| [backup-only.yaml](backup-only.yaml) | Standalone backup without a notification gateway |
| [signal.yaml](signal.yaml) | Direct Signal setup without monitoring |
| [signal-leds.yaml](signal-leds.yaml) | Optional fixed LED preview |
| [customized.yaml](customized.yaml) | Broader advanced/preview policy reference, including fallback and LEDs |
| [producer-policy.yaml](producer-policy.yaml) | Explicit producer-policy example |

The files use these conventions:

- `server.yaml` declares hosts and desired worker policy. Runtime identities,
  queues and receipts are generated state.
- Each application's existing `deploy.yaml` must separately enable SQLite backup
  opt-in. See [the application example](../backup-worker/deploy.yaml), replace its
  application/image settings, and deploy the opt-in change.
- Missing provider inputs are entered privately through guided setup. Examples
  do not contain real credentials, phone/ACI selectors or native account state.
- Home/XDG paths and the kit's adjacent artifact catalog work by default. Retention
  remains disabled until explicitly chosen; no cleanup policy is implied.

Prepare SSH/rootless host prerequisites and exact image preloads first. Follow
[getting started](../../docs/getting-started.md), [guided setup](../../docs/workers/setup.md)
and the [web overview](../../docs/workers/web-overview.md). Real provider visibility,
source impact, reboot and application restores remain your live observations.
