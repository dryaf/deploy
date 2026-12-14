package cli

import (
	"context"
	"os"
	"os/signal"
	"slices"
	"syscall"

	"github.com/dryaf/deploy/internal/backup"
	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/monitor"
	notificationinstall "github.com/dryaf/deploy/internal/notification/install"
	"github.com/dryaf/deploy/internal/ui"
	"github.com/dryaf/deploy/internal/workerctl"
)

func runWorkerCommand(command string, args []string) {
	options := workerctl.Options{Inventory: ui.InventoryPath(""), DryRun: ui.DryRun, JSON: ui.JSON, NonInteractive: ui.NonInteractive}
	// Legacy workers manage their own signals and command-line parsing.
	if (command == "backup-worker" || command == "notification-worker") && !usesWorkerController(args, options) {
		run, label := backup.RunCLI, "Backup worker"
		if command == "notification-worker" {
			run, label = notificationinstall.RunCLI, "Notification worker"
		}
		if err := run(args); err != nil {
			backupFatal("%s: %v", label, err)
		}
		return
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	controller := workerctl.CLI{Out: os.Stdout, Err: os.Stderr}
	label := command
	var err error
	switch command {
	case "setup", "backup", "update":
		err = controller.RunShortcut(ctx, command, args, options)
	case "workers":
		label = "Worker setup"
		err = controller.RunWorkers(ctx, args, options)
	case "led-host":
		if ui.DryRun {
			backupFatal("use led-host review for read-only prerequisite inspection")
		}
		label = "LED host prerequisite"
		err = workerctl.RunLEDHostCLI(ctx, args, os.Stdout)
	case "monitor-worker":
		label = "Monitoring"
		if slices.Contains(args, "--local") {
			if ui.DryRun {
				backupFatal("local monitoring operations do not support --dry-run")
			}
			err = monitor.RunLocal(ctx, args, os.Stdout)
		} else {
			err = controller.Run(ctx, command, args, options)
		}
	case "backup-worker", "notification-worker":
		label = "Worker"
		err = controller.Run(ctx, command, args, options)
	}
	if err != nil {
		backupFatal("%s: %v", label, err)
	}
}

func usesWorkerController(args []string, options workerctl.Options) bool {
	if !workerctl.Matches(args) {
		return false
	}
	// Only existing lifecycle operations can fall back to older inventories.
	// Let the controller report parse and inventory errors.
	call, err := workerctl.Parse(args, options)
	if err != nil {
		return true
	}
	switch call.Operation {
	case "status", "uninstall", "resume", "activate", "run":
		inv, err := config.ReadInventory(call.Options.Inventory)
		return err != nil || inv.Version == 3
	}
	return true
}
