package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/dryaf/deploy/internal/deployment"
	"github.com/dryaf/deploy/internal/ui"
)

// Go flag parsing stops at a positional argument. Resolve preview intent
// before dispatch so no subcommand can mistake the flag for an operand or
// silently ignore it. Never let a later false value turn a preview into a run.
func previewArgs(raw []string) ([]string, bool, error) {
	args := make([]string, 0, len(raw))
	var enabled, disabled, literal bool
	for _, arg := range raw {
		name, value, explicit := strings.Cut(arg, "=")
		if name != "--dry-run" && name != "-dry-run" {
			if arg == "--" {
				literal = true
			}
			args = append(args, arg)
			continue
		}
		if literal {
			return nil, false, fmt.Errorf("place --dry-run before the -- delimiter")
		}
		if explicit {
			on, err := strconv.ParseBool(value)
			if err != nil {
				return nil, false, fmt.Errorf("invalid --dry-run value")
			}
			if !on {
				disabled = true
				args = append(args, arg)
				continue
			}
		}
		enabled = true
	}
	if enabled && disabled {
		return nil, false, fmt.Errorf("conflicting --dry-run values")
	}
	return args, enabled, nil
}

func Main() {
	flag.BoolVar(&ui.DryRun, "dry-run", false, "Print commands without executing")
	flag.BoolVar(&ui.Verbose, "v", false, "Verbose output")
	flag.BoolVar(&ui.Verbose, "verbose", false, "Show details")
	flag.StringVar(&ui.ServersFile, "servers", "", "Server inventory path (default: server.yaml beside deploy.yaml)")
	flag.BoolVar(&ui.NonInteractive, "non-interactive", false, "Never prompt for worker configuration")
	flag.BoolVar(&ui.JSON, "json", false, "Versioned structured worker output")
	flag.Usage = printUsage
	raw, preview, err := previewArgs(os.Args[1:])
	if err != nil {
		backupFatal("%v", err)
	}
	ui.DryRun = preview
	flag.CommandLine.Parse(raw)

	if flag.NArg() == 0 {
		printUsage()
		os.Exit(1)
	}

	command, args := flag.Arg(0), flag.Args()[1:]
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") && printEverydayHelp(command) {
		return
	}
	role := command == "backup-worker" || command == "notification-worker" || command == "monitor-worker"
	internal := strings.HasPrefix(command, "__")
	if ui.DryRun {
		switch command {
		case "monitor-agent", "source-serve", "gen-auth":
			backupFatal("%s does not support --dry-run", command)
		}
		if internal || role && len(args) > 0 && strings.HasPrefix(args[0], "__") {
			backupFatal("internal commands do not support --dry-run")
		}
	}
	if internal || command == "monitor-agent" || command == "source-serve" {
		runHelperCommand(command, args)
		return
	}
	if role {
		if !workerHelp(command, args) {
			runWorkerCommand(command, args)
		}
		return
	}
	switch command {
	case "help":
		showHelp(args)
	case "setup", "backup", "update", "workers", "led-host":
		runWorkerCommand(command, args)
	case "restore":
		if err := restore(args); err != nil && !errors.Is(err, flag.ErrHelp) {
			backupFatal("Restore: %v", err)
		}
	case "status":
		if len(args) == 1 && !strings.HasPrefix(args[0], "-") {
			if ui.DryRun {
				fmt.Println("[DRY] Inspect application", args[0])
				return
			}
			deployment.DoStatus(args[0])
			return
		}
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer cancel()
		if err := status(ctx, args, os.Stdout); err != nil && !errors.Is(err, flag.ErrHelp) {
			backupFatal("Status: %v", err)
		}
	default:
		runApplicationCommand(command, args)
	}
}

func backupFatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
