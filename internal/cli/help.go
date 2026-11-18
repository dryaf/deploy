package cli

import (
	"fmt"
	"os"

	"github.com/dryaf/deploy/internal/workerctl"
)

func printUsage() {
	fmt.Print(`Usage: deploy [--servers PATH] [--dry-run] COMMAND [args]

Start with your Pi workers:
  workers setup SERVER             Guided setup, qualification and activation
  workers check SERVER             Read-only host/source prerequisite report
  workers configure SERVER         Private input prompts and retention choice
  workers status SERVER            Inspect all declared workers
  workers web SERVER               Read-only web overview; run on the worker host

Individual workers:
  backup-worker COMMAND SERVER     Backups, retrieval and supported lifecycle
  monitor-worker COMMAND SERVER    Server metrics, probes, history and alerts
  notification-worker COMMAND SERVER  Telegram/Signal alerts and qualification
  help backup-worker               Backup commands in operating order
  help monitor-worker              Monitoring commands in operating order
  help notification-worker         Notification commands and Signal relinking

Applications:
  init [--mode=binary|image]        Generate deploy.yaml
  validate ENV                     Validate application configuration
  release [TAG] ENV                Deploy an application release
  status [ENV]                     Inspect application health
  logs ENV                         Stream application logs
  start|stop|restart ENV           Control an application service
  enable|disable ENV               Control application startup at boot
  db pull|push|backup|restore-check ...  Application database operations
  prune ENV                        Clean unused images/build cache

Servers and inventory:
  ls [--json] [--managed] [SERVER]  Inspect local or named-server resources
  validate --server                Validate server.yaml without connecting
  server init|provision|migrate ...  Server inventory and host preparation

Help and specialist tools:
  help workers                     Combined setup/status/web command guide
  help advanced                    Local recovery, imports and specialist tools
  --help                           This overview and global options

Example: deploy --servers server.yaml workers setup pi
Guide: docs/getting-started.md  |  Examples: examples/workers/
`)
}

func workerHelp(kind string, args []string) bool {
	if len(args) != 0 && (len(args) != 1 || args[0] != "--help" && args[0] != "-h" && args[0] != "help") {
		return false
	}
	if err := workerctl.PrintWorkerHelp(os.Stdout, kind); err != nil {
		backupFatal("Help: %v", err)
	}
	return true
}

func printAdvancedUsage() {
	fmt.Println("Specialist tools: explicit local paths, retained evidence and supported recovery profiles.")
	fmt.Println("Use the administration guides before changing ownership or restoring state.")
	fmt.Println("  backup-worker <setup|update|status|run|list|pull|recover|verify|prune|restore-check|recovery-notifications|recovery-handoff|recovery-led-evidence|recovery-led-clear> …")
	fmt.Println("  notification-worker <init|serve|status|notify-test> --local …")
	fmt.Println("  notification-worker <snapshot|snapshot-verify|recovery-prepare|recovery-status|recovery-checkpoint|recovery-checkpoint-verify|recovery-publication-prepare|recovery-publication-verify|recovery-publish|recovery-review|recovery-decide> --local …")
	fmt.Println("  notification-worker <setup|update> --local --spec <file> (native verification only)")
	fmt.Println("  notification-worker <resume|uninstall|installation-status> --local --root <path>")
	fmt.Println("  notification-worker <qualification-template|qualification-status> --local --root <path>")
	fmt.Println("  notification-worker qualify --local --root <path> --report <file> (records evidence; no activation)")
	fmt.Println("  notification-worker signal-link-status --local --state-dir <account-path>")
	fmt.Println("  notification-worker signal-link-resolve --local --state-dir <account-path> --operation <id> --accept-account-state --reason <text>")
	fmt.Println("  notification-worker <queue-inspect|receipts-inspect> --local …")
	fmt.Println("  notification-worker receipts-compact --local --config <file> --state-dir <path> --producer <id> [--apply]")
	fmt.Println("  notification-worker rollback --local --root <path> --from-revision <id> (same-schema executable only)")
	fmt.Println("  notification-worker <message-review|message-decide|message-decision-status> --local … (stopped worker)")
	fmt.Println("  ls [--json] [--managed] [server] Read local or named-server inventory")
	fmt.Println("  validate <env>|--server  Validate configuration locally")
	fmt.Println("  init [--mode=image]      Generate deploy.yaml")
	fmt.Println("  release [tag] <env>      Deploy to env. If tag omitted, auto-detects or prompts.")
	fmt.Println("  status [env]             Show detailed system health. If env omitted, shows all.")
	fmt.Println("  maintenance <ac> <env>   Manage maintenance page (ac: enable|disable)")
	fmt.Println("  system-updates <ac> <env> Manage unattended upgrades (status|enable|disable)")
	fmt.Println("  start <env>              Start service")
	fmt.Println("  stop <env>               Stop service")
	fmt.Println("  restart <env>            Restart service")
	fmt.Println("  enable <env>             Enable service at boot")
	fmt.Println("  disable <env>            Disable service at boot")
	fmt.Println("  prune <env>              Clean up unused images/builder cache")
	fmt.Println("  server <init|provision|migrate> [name] Manage server inventories/infrastructure")
	fmt.Println("  logs <env>               Stream logs")
	fmt.Println("  db pull <env>            Sync DB (Remote -> Local)")
	fmt.Println("  db push <env>            Overwrite Remote DB (Service MUST be stopped first)")
	fmt.Println("  db backup <env>          Create and verify an off-host snapshot")
	fmt.Println("  db restore-check <env> <id> Verify off-host backup with application check")
	fmt.Println("  gen-auth <u?> <p?>       Generate Basic Auth string")
	fmt.Println("  rights <env> <target>    Manual permission fix (target: 'user' or 'container')")
	fmt.Println("Guides: docs/administration/README.md and docs/workers/README.md")
}
