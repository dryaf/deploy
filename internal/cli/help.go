package cli

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/dryaf/deploy/internal/workerctl"
)

func printUsage() {
	fmt.Print(`Deploy applications, backups and monitoring
Usage: deploy [--servers PATH] [--dry-run] COMMAND [args]

Everyday commands:
  init                 Create settings in your project
  release [ENV]        Publish an application
  setup [SERVER]       Set up workers or continue setup
  status               Check applications and workers
  logs [ENV]           Follow application logs
  backup [SERVER]      Request a backup
  restore              Choose a snapshot and download a verified copy
  update [SERVER]      Review and apply worker settings

Omit ENV or SERVER when there is only one choice.
Use --dry-run to preview changes and status --verbose for details.

  help COMMAND         Usage and options
  help workers         Detailed workers setup, checks and web overview
  help advanced        Application, server and specialist commands
  help options         All global flags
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
	fmt.Print(`Applications and servers:
  init --mode=binary|image         Create a full application template
  validate [ENV]                   Check application settings
  validate --server                Check the server inventory
  server init|provision|migrate    Prepare servers and inventories
  help backup-worker               Manage and recover backups
  help monitor-worker              Inspect probes, history and alerts
  help notification-worker         Manage alerts and Signal linking

Specialist tools
`)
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

	fmt.Println("  logs <env>               Stream logs")
	fmt.Println("  db pull <env>            Sync DB (Remote -> Local)")
	fmt.Println("  db push <env>            Overwrite Remote DB (Service MUST be stopped first)")
	fmt.Println("  db backup <env>          Create and verify an off-host snapshot")
	fmt.Println("  db restore-check <env> <id> Verify off-host backup with application check")
	fmt.Println("  gen-auth <u?> <p?>       Generate Basic Auth string")
	fmt.Println("  rights <env> <target>    Manual permission fix (target: 'user' or 'container')")
	fmt.Println("Guides: docs/administration/README.md and docs/workers/README.md")
}

func printEverydayHelp(command string) bool {
	switch command {
	case "init":
		fmt.Println("deploy init [--guided | --mode=binary|image] [--dry-run]\nChoose an application, workers, or both. Preview the files with --dry-run in a terminal. Use --mode for a full application template.")
	case "release":
		fmt.Println("deploy release [ENV] [--dry-run]\ndeploy release TAG ENV [--dry-run]\nPublish an application. Omit ENV when there is only one environment.")
	case "status":
		fmt.Println("deploy status [--verbose | --json] [--dry-run]\ndeploy status ENV\nCheck all applications and workers, or select an environment for detailed diagnostics.")
	case "logs":
		fmt.Println("deploy logs [--podman] [--dry-run] [ENV]\nFollow the application logs. Omit ENV when there is only one environment.")
	case "setup":
		fmt.Println("deploy setup [SERVER] [--dry-run]\nCheck hosts and existing progress. Confirm each installation, test and activation separately. Press Enter to leave an action pending.")
	case "backup":
		fmt.Println("deploy backup [SERVER] [--dry-run] [--json]\nRequest one backup on the selected worker. Inspect completion with deploy status.")
	case "restore":
		fmt.Println("deploy restore [--worker SERVER] [--list | --json]\ndeploy restore BACKUP_ID --output NEW_DIRECTORY [--worker SERVER] [--dry-run]\nChoose a snapshot in a terminal or use --list to list only. The running database stays untouched.")
	case "update":
		fmt.Println("deploy update [SERVER] [--dry-run]\nReview worker settings. Type update to apply. Use deploy release to publish an application.")
	default:
		return false
	}
	return true
}

func showHelp(args []string) {
	if len(args) == 0 {
		printUsage()
		return
	}
	if len(args) != 1 {
		backupFatal("Usage: deploy help [COMMAND|advanced]")
	}
	if printEverydayHelp(args[0]) {
		return
	}
	switch args[0] {
	case "options":
		flag.CommandLine.SetOutput(os.Stdout)
		flag.PrintDefaults()
	case "advanced":
		printAdvancedUsage()
	case "workers":
		if err := (workerctl.CLI{Out: os.Stdout, Err: os.Stderr}).RunWorkers(context.Background(), nil, workerctl.Options{}); err != nil {
			backupFatal("Help: %v", err)
		}
	case "backup-worker", "monitor-worker", "notification-worker":
		workerHelp(args[0], nil)
	default:
		backupFatal("Unknown help topic %q; run deploy --help", args[0])
	}
}
