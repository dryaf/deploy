package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/dryaf/deploy/internal/backup"
	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/process"
	"github.com/dryaf/deploy/internal/safefs"
	"github.com/dryaf/deploy/internal/transport"
	"github.com/dryaf/deploy/internal/ui"
	"github.com/dryaf/deploy/internal/workerctl"
	"golang.org/x/sys/unix"
)

func defaultEnvironment() (string, error) {
	cfg, err := config.Read("deploy.yaml", ui.ServersFile)
	if err != nil {
		if _, statErr := os.Stat("deploy.yaml"); errors.Is(statErr, os.ErrNotExist) {
			return "", fmt.Errorf("missing deploy.yaml. Run deploy init in your project directory")
		}
		return "", fmt.Errorf("check deploy.yaml and its server references: %w", err)
	}
	var names []string
	for k := range cfg.Environments {
		names = append(names, k)
	}
	if len(names) == 1 {
		return names[0], nil
	}
	if len(names) == 0 {
		return "", fmt.Errorf("declare an environment in deploy.yaml first")
	}
	sort.Strings(names)
	return "", fmt.Errorf("specify an environment. Choose from %s", strings.Join(names, ", "))
}

func restore(args []string) error {
	f := flag.NewFlagSet("restore", flag.ContinueOnError)
	host := f.String("worker", "", "Worker name when several hosts store backups")
	output := f.String("output", "", "New directory for the verified snapshot")
	list := f.Bool("list", false, "List available snapshots")
	f.BoolVar(&ui.NonInteractive, "non-interactive", ui.NonInteractive, "List snapshots without prompts")
	f.BoolVar(&ui.JSON, "json", ui.JSON, "Return the snapshot list as JSON")
	f.BoolVar(&ui.DryRun, "dry-run", ui.DryRun, "Preview without SSH or writing files")
	f.StringVar(&ui.ServersFile, "servers", ui.ServersFile, "Path to the inventory")
	f.Usage = func() {
		fmt.Fprintln(f.Output(), "Usage: deploy restore [BACKUP_ID --output NEW_DIRECTORY] [--worker SERVER]\nWithout an ID, choose a snapshot in a terminal. Use --list to list only.")
	}
	// Go's flag parser stops at the first positional argument. Accept the
	// same options on either side of the single snapshot ID.
	id := ""
	for len(args) > 0 {
		if err := f.Parse(args); err != nil {
			return err
		}
		if f.NArg() == 0 {
			break
		}
		if id != "" {
			return fmt.Errorf("select one backup ID and a new --output directory")
		}
		id, args = f.Arg(0), f.Args()[1:]
	}
	operation := []string{"list"}
	if id != "" {
		if *list || ui.JSON || !safefs.ValidID(id, "b") || *output == "" {
			return fmt.Errorf("run %s restore --list, then %s restore BACKUP_ID --output NEW_DIRECTORY", workerctl.CommandPrefix(ui.InventoryPath("")), workerctl.CommandPrefix(ui.InventoryPath("")))
		}
		if _, err := os.Lstat(*output); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("choose a new --output directory. No files have been replaced")
		}
		operation = []string{"pull", "--backup", id, "--output", *output}
	} else if *output != "" {
		return fmt.Errorf("supply the backup ID before --output")
	} else if ui.JSON {
		operation = append(operation, "--json")
	}
	inv, err := config.ReadInventory(ui.InventoryPath(""))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("missing %s. Select an inventory with --servers PATH or run deploy init", ui.InventoryPath(""))
		}
		return err
	}
	server, err := workerctl.BackupHost(inv, *host)
	if err != nil {
		return err
	}
	if id == "" && !*list && !ui.JSON && !ui.DryRun && !ui.NonInteractive {
		if _, err := unix.IoctlGetTermios(int(os.Stdin.Fd()), unix.TCGETS); err == nil {
			g := restoreGuide{prompt: workerctl.TerminalPrompt{Input: os.Stdin, Output: os.Stderr}, out: os.Stdout, page: backup.RestorePage, download: backup.RestoreSnapshot}
			return g.run(context.Background(), server, inv.Servers[server])
		}
	}
	return backup.RunCLI(append(operation, server))
}

type overviewReport struct {
	Version int                    `json:"version"`
	Items   []workerctl.StatusLine `json:"items"`
}

func appHost(e config.Environment) string {
	if e.Server != "" {
		return e.Server
	}
	return e.Host
}

func appObservation(ctx context.Context, n config.NormalizedConfig, prefix string) (workerctl.StatusLine, error) {
	e := n.Env
	host := appHost(e)
	row := workerctl.StatusLine{Host: host, Component: n.Config.AppName + " / " + e.Name, State: "unknown", Description: "Service state unavailable", Next: "Check SSH and run " + prefix + " status " + e.Name}
	target := config.ServerConfig{Host: e.Host, User: e.User, SSHKey: e.SSHKey, SSHPort: e.Port, KnownHostsFile: e.KnownHostsFile}
	cmd := transport.WorkerAdminShell(target, "systemctl --user show --property=ActiveState --value "+transport.ShellQuote(e.Quadlet.ServiceName+".service"))
	var buf process.Buffer
	buf.Limit = 128
	cmd.Stdout = &buf
	if err := process.RunContext(ctx, cmd, 20*time.Second, time.Second); err != nil {
		return row, err
	}
	state := strings.TrimSpace(string(buf.Bytes()))
	switch state {
	case "active":
		row.Description = "Running"
		row.Next = ""
	case "failed", "inactive", "activating", "deactivating", "reloading":
		row.Description = "Service " + state
		row.Next = "Check " + prefix + " logs " + e.Name
	default:
		return row, fmt.Errorf("unknown application service state")
	}
	row.State = state
	row.Detail = e.Quadlet.ServiceName + ".service on " + e.User + "@" + e.Host
	return row, nil
}

func status(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("status", flag.ContinueOnError)
	verbose := f.Bool("verbose", ui.Verbose, "Include service and worker details")
	asJSON := f.Bool("json", ui.JSON, "Print structured status")
	dry := f.Bool("dry-run", ui.DryRun, "Show configured targets offline")
	file := f.String("servers", ui.InventoryPath(""), "Path to the inventory")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return fmt.Errorf("usage: deploy status [--verbose | --json] [--dry-run]")
	}
	report := overviewReport{Version: 1}
	var apps []config.NormalizedConfig
	inv, err := config.ReadInventory(*file)
	if err != nil && (!errors.Is(err, os.ErrNotExist) || *file != "server.yaml") {
		return err
	}
	cfg, err := config.Read("deploy.yaml", *file)
	if err != nil {
		if _, statErr := os.Stat("deploy.yaml"); !errors.Is(statErr, os.ErrNotExist) {
			return err
		}
	} else {
		var names []string
		for name := range cfg.Environments {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			n, err := config.Normalize(cfg, name)
			if err != nil {
				return err
			}
			apps = append(apps, n)
		}
	}
	var failed bool
	for _, n := range apps {
		if *dry {
			report.Items = append(report.Items, workerctl.StatusLine{Host: appHost(n.Env), Component: n.Config.AppName + " / " + n.Env.Name, State: "offline", Description: "Would check " + n.Env.Quadlet.ServiceName + ".service"})
			continue
		}
		row, err := appObservation(ctx, n, workerctl.CommandPrefix(*file))
		failed = failed || err != nil
		report.Items = append(report.Items, row)
	}
	for _, host := range workerctl.WorkerHosts(inv) {
		if *dry {
			report.Items = append(report.Items, workerctl.StatusLine{Host: host, Component: "Workers", State: "offline", Description: "Would inspect " + inv.Servers[host].Host})
			continue
		}
		lines, err := (workerctl.CLI{Err: os.Stderr}).Overview(ctx, inv, host, workerctl.Options{Inventory: *file, NonInteractive: true})
		failed = failed || err != nil
		report.Items = append(report.Items, lines...)
	}
	if len(report.Items) == 0 {
		return fmt.Errorf("no application or workers found. Run deploy init in your project directory")
	}
	if *asJSON {
		if err := json.NewEncoder(out).Encode(report); err != nil {
			return err
		}
	} else {
		host := ""
		reported := map[string]bool{}
		for _, line := range report.Items {
			if !*verbose && line.Code == "host_unavailable" {
				if reported[line.Host] {
					continue
				}
				reported[line.Host] = true
				line.Component = "Workers"
			}
			if host != line.Host {
				host = line.Host
				fmt.Fprintln(out, host)
			}
			line.Print(out, *verbose)
		}
	}
	if failed {
		return fmt.Errorf("some checks were unavailable. See the suggested actions in the report")
	}
	return nil
}
