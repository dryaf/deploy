package cli

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/deployment"
	"github.com/dryaf/deploy/internal/inventory"
	"github.com/dryaf/deploy/internal/ui"
	"github.com/dryaf/deploy/internal/workerctl"
	"golang.org/x/sys/unix"
)

func runApplicationCommand(command string, args []string) {
	switch command {
	case "ls":
		runInventory(args)
	case "validate":
		runValidate(args)
	case "init":
		runInit(args)
	case "release":
		for _, arg := range args {
			if strings.HasPrefix(arg, "-") {
				ui.LogFatal("Usage: deploy release [version] [env] [--dry-run]")
			}
		}
		switch len(args) {
		case 0:
			deployment.DoRelease("", onlyEnvironment())
		case 1:
			deployment.DoRelease("", args[0])
		case 2:
			deployment.DoRelease(args[0], args[1])
		default:
			ui.LogFatal("Usage: deploy release [version] <env>")
		}
	case "maintenance":
		if len(args) != 2 {
			ui.LogFatal("Usage: deploy maintenance <enable|disable> <env>")
		}
		switch args[0] {
		case "enable":
			deployment.DoMaintenanceEnable(args[1])
		case "disable":
			deployment.DoMaintenanceDisable(args[1])
		default:
			ui.LogFatal("Invalid maintenance action '%s'. Use 'enable' or 'disable'.", args[0])
		}
	case "server":
		runServer(args)
	case "logs":
		logsCmd := flag.NewFlagSet("logs", flag.ExitOnError)
		usePodman := logsCmd.Bool("podman", false, "Stream 'podman logs'")
		logsCmd.BoolVar(&ui.DryRun, "dry-run", ui.DryRun, "Preview without connecting")
		logsCmd.Parse(args)
		if logsCmd.NArg() > 1 {
			ui.LogFatal("Usage: deploy logs [--podman] [ENV]")
		}
		env := logsCmd.Arg(0)
		if logsCmd.NArg() == 0 {
			env = onlyEnvironment()
		}
		deployment.DoLogs(env, *usePodman)
	case "system-stats":
		if len(args) != 1 {
			ui.LogFatal("Usage: deploy system-stats <env>")
		}
		deployment.DoSystemStats(args[0])
	case "system-updates":
		if len(args) != 2 {
			ui.LogFatal("Usage: deploy system-updates <status|enable|disable> <env>")
		}
		deployment.DoSystemUpdates(args[1], args[0])
	case "stop", "start", "restart", "enable", "disable":
		if len(args) != 1 || strings.HasPrefix(args[0], "-") {
			ui.LogFatal("Usage: deploy %s <env>", command)
		}
		deployment.DoServiceAction(args[0], command)
	case "db":
		runDatabase(args)
	case "gen-auth":
		if len(args) != 2 {
			ui.LogFatal("Usage: deploy gen-auth <user> <password>")
		}
		deployment.DoGenAuth(args[0], args[1])
	case "rights":
		if len(args) != 2 {
			ui.LogFatal("Usage: deploy rights <env> <target>")
		}
		deployment.DoRights(args[0], args[1])
	case "prune":
		runPrune(args)
	default:
		printUsage()
		os.Exit(1)
	}
}

func onlyEnvironment() string {
	env, err := defaultEnvironment()
	if err != nil {
		backupFatal("%v", err)
	}
	return env
}

func runInventory(args []string) {
	lsCmd := flag.NewFlagSet("ls", flag.ExitOnError)
	jsonOutput := lsCmd.Bool("json", false, "Versioned JSON inventory")
	managed := lsCmd.Bool("managed", false, "Show managed entries and all diagnostics")
	lsCmd.Parse(args)
	if lsCmd.NArg() > 1 {
		ui.LogFatal("Usage: deploy ls [--json] [--managed] [server]")
	}
	var remote *config.Environment
	if lsCmd.NArg() == 1 {
		s, err := config.SelectServer(ui.InventoryPath(""), lsCmd.Arg(0))
		if err != nil {
			ui.LogFatal("Inventory: %v", err)
		}
		e := config.ServerEnvironment(s)
		remote = &e
	}
	if ui.DryRun {
		fmt.Println("[DRY] Read Quadlet sources, ownership evidence, systemd and Podman state; no remote operations performed")
		return
	}
	inv, err := inventory.Collect(remote)
	if err == nil {
		err = inventory.Print(os.Stdout, inv, *managed, *jsonOutput)
	}
	if err != nil {
		ui.LogFatal("Inventory: %v", err)
	}
	if !inv.Complete {
		os.Exit(1)
	}
}

func runValidate(args []string) {
	validateCmd := flag.NewFlagSet("validate", flag.ExitOnError)
	server := validateCmd.Bool("server", false, "Validate server.yaml")
	validateCmd.Parse(args)
	if (*server && validateCmd.NArg() != 0) || validateCmd.NArg() > 1 {
		ui.LogFatal("Usage: deploy validate [ENV] | deploy validate --server")
	}
	env := validateCmd.Arg(0)
	if !*server && validateCmd.NArg() == 0 {
		env = onlyEnvironment()
	}
	if err := deployment.ValidateConfiguration(env, *server); err != nil {
		ui.LogFatal("Validation: %v", err)
	}
	ui.LogSuccess("Configuration valid.")
}

func runInit(args []string) {
	initCmd := flag.NewFlagSet("init", flag.ExitOnError)
	mode := initCmd.String("mode", "", "Write the full binary or image template")
	guided := initCmd.Bool("guided", false, "Guide setup of application and worker files")
	initCmd.BoolVar(&ui.DryRun, "dry-run", ui.DryRun, "Preview without writing files")
	initCmd.StringVar(&ui.ServersFile, "servers", ui.ServersFile, "Path to the inventory")
	initCmd.Parse(args)
	if initCmd.NArg() != 0 || *guided && *mode != "" {
		ui.LogFatal("Usage: deploy init [--guided | --mode=binary|image]")
	}
	_, terminalErr := unix.IoctlGetTermios(int(os.Stdin.Fd()), unix.TCGETS)
	if *mode == "" && (*guided || terminalErr == nil && !ui.NonInteractive && !ui.JSON) {
		if ui.DryRun && terminalErr != nil {
			fmt.Println("[DRY] Run deploy init --dry-run in a terminal to preview the files. No files written.")
			return
		}
		if ui.NonInteractive || ui.JSON {
			backupFatal("Guided init needs a terminal. Use --mode=binary or --mode=image for a template.")
		}
		g := initGuide{prompt: workerctl.TerminalPrompt{Input: os.Stdin, Output: os.Stderr}, out: os.Stdout, preview: ui.DryRun}
		if err := g.run(context.Background(), ui.InventoryPath("")); err != nil {
			backupFatal("Init: %v", err)
		}
		return
	}
	if *mode == "" {
		*mode = "binary"
	}
	deployment.DoInitMode(config.DeploymentMode(*mode))
}

func runServer(args []string) {
	if len(args) < 1 {
		ui.LogFatal("Usage: deploy server <init|provision|migrate> [name]")
	}
	switch args[0] {
	case "init":
		if len(args) != 1 {
			ui.LogFatal("Usage: deploy server init")
		}
		deployment.DoServerInit()
	case "provision":
		if len(args) > 2 {
			ui.LogFatal("Usage: deploy server provision [server]")
		}
		name := ""
		if len(args) == 2 {
			name = args[1]
		}
		cfg, err := config.SelectServer(ui.InventoryPath(""), name)
		if err == nil {
			err = deployment.ProvisionServer(cfg, deployment.CommandRunner{})
		}
		if err != nil {
			ui.LogFatal("Server provisioning: %v", err)
		}
		if !ui.DryRun {
			ui.LogSuccess("Server provisioning complete.")
		}
	case "migrate":
		if len(args) == 3 && args[1] == "--to-version" && args[2] == "3" || len(args) == 2 && args[1] == "--to-version=3" {
			if err := config.Version3Candidate(ui.InventoryPath(""), os.Stdout); err != nil {
				ui.LogFatal("Server migration: %v", err)
			}
			return
		}
		if len(args) != 2 {
			ui.LogFatal("Usage: deploy server migrate <name> (writes v2 YAML to stdout)")
		}
		if err := config.MigrateServer(ui.InventoryPath(""), args[1], os.Stdout); err != nil {
			ui.LogFatal("Server migration: %v", err)
		}
	default:
		ui.LogFatal("Invalid server command: %s", args[0])
	}
}

func runDatabase(args []string) {
	if len(args) < 2 {
		ui.LogFatal("Usage: deploy db <pull|push> <env>")
	}
	if (args[0] == "pull" || args[0] == "push" || args[0] == "backup") && len(args) != 2 {
		ui.LogFatal("Usage: deploy db %s <env>", args[0])
	}
	switch args[0] {
	case "pull":
		deployment.DoDBPull(args[1])
	case "push":
		deployment.DoDBPush(args[1])
	case "prune-local":
		pruneCmd := flag.NewFlagSet("db prune-local", flag.ExitOnError)
		list := pruneCmd.Bool("list", false, "Preview local database backup cleanup")
		pruneCmd.Parse(args[1:])
		if pruneCmd.NArg() != 1 {
			ui.LogFatal("Usage: deploy db prune-local [--list] <env>")
		}
		_, e := deployment.LoadEnv(pruneCmd.Arg(0))
		if ui.DryRun {
			fmt.Printf("[DRY] Review local database retention for %s. Use --list to inspect candidates.\n", e.Name)
			return
		}
		if err := deployment.PruneLocalDatabase(e, *list); err != nil {
			ui.LogFatal("Local backup prune: %v", err)
		}
	case "backup":
		_, e := deployment.LoadEnv(args[1])
		id, err := deployment.BackupOffHost(e)
		if err != nil {
			ui.LogFatal("Off-host backup: %v", err)
		}
		if !ui.DryRun {
			ui.LogSuccess("Verified off-host backup: %s", id)
		}
	case "restore-check":
		if len(args) != 3 {
			ui.LogFatal("Invalid db action: %s", args[0])
			return
		}
		_, e := deployment.LoadEnv(args[1])
		if err := deployment.VerifyOffHostRestore(e, args[2]); err != nil {
			ui.LogFatal("Restore check: %v", err)
		}
		if !ui.DryRun {
			ui.LogSuccess("SQLite integrity and application restore check passed.")
		}
	default:
		ui.LogFatal("Invalid db action: %s", args[0])
	}
}

func runPrune(args []string) {
	pruneCmd := flag.NewFlagSet("prune", flag.ExitOnError)
	history := pruneCmd.Bool("history", false, "Prune configured release and database backup history")
	list := pruneCmd.Bool("list", false, "Preview history cleanup")
	pruneCmd.Parse(args)
	if pruneCmd.NArg() != 1 || (*list && !*history) {
		ui.LogFatal("Usage: deploy prune [--history [--list]] <env>")
	}
	if *history {
		cfg, e := deployment.LoadEnv(pruneCmd.Arg(0))
		n, err := config.Normalize(cfg, e.Name)
		if err == nil && ui.DryRun {
			fmt.Printf("[DRY] Review history retention for %s. Use --list to inspect remote candidates.\n", e.Name)
			return
		}
		if err == nil {
			err = deployment.PruneHistory(n, *list)
		}
		if err != nil {
			ui.LogFatal("History prune: %v", err)
		}
	} else {
		deployment.DoPrune(pruneCmd.Arg(0))
	}
}
