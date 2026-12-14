package cli

import (
	"context"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/dryaf/deploy/internal/backup"
	"github.com/dryaf/deploy/internal/backup/source"
	"github.com/dryaf/deploy/internal/monitor"
	"github.com/dryaf/deploy/internal/ui"
	"github.com/dryaf/deploy/internal/workerctl"
)

// Helper entry points have their own argument and input frame contracts.
func runHelperCommand(command string, args []string) {
	switch command {
	case "monitor-agent":
		if len(args) != 3 || args[0] != "serve" || args[1] != "--policy" || args[2] == "" {
			backupFatal("invalid monitor agent invocation")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := monitor.ServeAgent(ctx, args[2], os.Stdin, os.Stdout); err != nil {
			backupFatal("Monitor agent request rejected")
		}
	case "__worker_control", "__worker_control_stream":
		if len(args) != 0 || ui.DryRun {
			backupFatal("invalid worker control invocation")
		}
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer cancel()
		ctx, deadline := context.WithTimeout(ctx, 15*time.Minute)
		defer deadline()
		watchdog := time.AfterFunc(15*time.Minute, func() { os.Stdin.Close() })
		defer watchdog.Stop()
		handler := workerctl.ControlMain
		if command == "__worker_control_stream" {
			handler = workerctl.ControlMainStream
		}
		if err := handler(ctx, os.Stdin, os.Stdout); err != nil {
			backupFatal("Worker control response failed")
		}
	case "__worker_setup":
		if err := backup.WorkerSetupCoordinator(); err != nil {
			_ = backup.SendSetupFrame(backup.WorkerSetupResponse{Schema: 1, Error: err.Error()})
			backupFatal("Worker setup: %v", err)
		}
	case "__worker_selftest":
		if err := backup.WorkerSelfTest(); err != nil {
			backupFatal("Worker qualification: %v", err)
		}
	case "__source_admin":
		if err := source.Admin(); err != nil {
			backupFatal("Source enrollment: %v", err)
		}
	case "source-serve":
		if len(args) != 4 || args[0] != "--worker-id" || args[2] != "--key-id" {
			backupFatal("invalid source dispatcher invocation")
		}
		if err := source.Serve(args[1], args[3]); err != nil {
			backupFatal("Source: %v", err)
		}
	case "__source_session":
		if len(args) != 2 {
			backupFatal("invalid source session")
		}
		if err := source.Session(args[0], args[1]); err != nil {
			backupFatal("Source: %v", err)
		}
	case "__source_job":
		if len(args) != 2 {
			backupFatal("invalid source capture job")
		}
		if err := source.CaptureJob(args[0], args[1]); err != nil {
			backupFatal("Source job: %v", err)
		}
	case "__source_capture":
		if len(args) != 3 {
			backupFatal("invalid source capture")
		}
		size, err := strconv.ParseInt(args[2], 10, 64)
		if err == nil {
			err = source.Capture(args[0], args[1], size)
		}
		if err != nil {
			backupFatal("Capture: %v", err)
		}
	case "__backup_validate":
		if len(args) > 1 || (len(args) == 1 && args[0] != "--full") {
			backupFatal("invalid validator invocation")
		}
		if err := backup.InternalBackupValidate(len(args) == 1); err != nil {
			backupFatal("%v", err)
		}
	default:
		printUsage()
		os.Exit(1)
	}
}
