package workerctl

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/transport"
)

// RunWorkers is a human setup guide over the existing worker commands. It owns
// no installation journal and grants no additional admission or retry authority.
func (c CLI) RunWorkers(ctx context.Context, args []string, defaults Options) (err error) {
	if c.Out == nil {
		c.Out = io.Discard
	}
	if c.Err == nil {
		c.Err = io.Discard
	}
	tracked := &resultWriter{Writer: c.Out}
	c.Out = tracked
	asJSON := defaults.JSON
	for _, arg := range args {
		asJSON = asJSON || arg == "--json"
	}
	defer func() {
		if err != nil && asJSON && !tracked.wrote {
			code := "invalid_input"
			if ctx.Err() != nil {
				code = "cancelled"
			}
			if writeErr := json.NewEncoder(c.Out).Encode(ControlResult{Version: 1, State: "needs_action", Code: code, Next: err.Error()}); writeErr != nil {
				err = writeErr
			}
		}
	}()
	return c.runWorkers(ctx, args, defaults)
}

func (c CLI) runWorkers(ctx context.Context, args []string, defaults Options) error {
	if len(args) == 0 {
		return printWorkersHelp(c.Out)
	}
	if args[0] == "web" {
		return c.runWeb(ctx, args[1:], defaults)
	}
	for _, arg := range args {
		if arg == "--help" || arg == "-h" || len(args) == 1 && arg == "help" {
			return printWorkersHelp(c.Out)
		}
	}
	v, err := parseInvocation(args, defaults, true)
	if err != nil {
		return err
	}
	inv, err := config.ReadInventory(v.Options.Inventory)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w. Copy examples/workers/monitoring.yaml to server.yaml and edit the hosts, or select an existing inventory with --servers PATH", err)
		}
		return err
	}
	if inv.Version != 3 {
		return fmt.Errorf("workers setup tools require version: 3; use deploy server migrate --to-version 3 to review a migration")
	}
	v.Server, err = workerServer(inv, v.Server)
	if err != nil {
		return err
	}
	server := inv.Servers[v.Server]
	if v.Options.DryRun {
		return c.previewWorkers(v, inv)
	}
	switch v.Operation {
	case "check":
		return c.checkWorkers(ctx, v, inv)
	case "status":
		return c.printStatuses(ctx, inv, v, workerKinds(*server.Desired), true)
	case "configure":
		if v.Options.JSON || v.Options.NonInteractive {
			return fmt.Errorf("workers configure is interactive; use the individual worker configure command for JSON or unattended configuration")
		}
		return c.configureWorkers(ctx, v, inv)
	}
	if v.Options.JSON || v.Options.NonInteractive {
		return fmt.Errorf("workers setup is interactive; use workers check --json or the individual worker commands for automation")
	}
	if err := guidedSetupSupport(*server.Desired, v.Server); err != nil {
		return err
	}
	if c.Prompt == nil {
		c.Prompt = TerminalPrompt{Input: os.Stdin, Output: c.Err}
	}
	if _, err := fmt.Fprintf(c.Out, "Worker setup for %s (%s@%s)\n", v.Server, server.User, server.Host); err != nil {
		return err
	}
	next := 0
	if len(server.Desired.MissingInputs()) == 0 {
		next = 1 // Keep the list and step numbers stable when configuration is complete.
	}
	if err := printSetupDefaults(c.Out, v, *server.Desired); err != nil {
		return err
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		inv, err = config.ReadInventory(v.Options.Inventory)
		if err != nil {
			return err
		}
		d := inv.Servers[v.Server].Desired
		if d == nil || len(workerKinds(*d)) == 0 {
			return fmt.Errorf("worker declaration changed; review server.yaml before continuing")
		}
		if err := guidedSetupSupport(*d, v.Server); err != nil {
			return err
		}
		actions := setupActions(*d)
		if next >= len(actions) {
			fmt.Fprintf(c.Out, "Guide finished. Check current results with %s.\n", workersCommand(v, "status"))
			return nil
		}
		action := actions[next]
		if _, err := fmt.Fprintf(c.Out, "\nStep %d of %d: %s\n", next+1, len(actions), action.label); err != nil {
			return err
		}
		verb := ""
		switch action.operation {
		case "test":
			verb = "send"
		case "run":
			verb = "backup"
			if action.worker == "monitor-worker" {
				verb = "observe"
			}
		case "activate":
			verb = "activate"
		}
		question := "Continue [Enter], list, step number, status, resume, or done"
		if verb != "" {
			question = "Type " + verb + " to perform this step, list to choose another, or Enter to finish for now"
		}
		answer, err := c.Prompt.Ask(ctx, question, false)
		if err != nil {
			return err
		}
		answer = strings.ToLower(strings.TrimSpace(answer))
		if answer == "done" || answer == "0" || answer == "" && verb != "" {
			fmt.Fprintf(c.Out, "Return with %s. Inspect progress with %s.\n", workersCommand(v, "setup"), workersCommand(v, "status"))
			return nil
		}
		if answer == "list" {
			for i, item := range actions {
				if _, err := fmt.Fprintf(c.Out, "  %d. %s\n", i+1, item.label); err != nil {
					return err
				}
			}
			continue
		}
		if answer == "status" || answer == "resume" {
			selected := setupAction{label: "Inspect current progress", operation: "status"}
			if answer == "resume" {
				selected = setupAction{"Resume retained work", "resume", setupPrimaryWorker(*d)}
			}
			if err := c.runSetupAction(ctx, v, inv, selected); err != nil {
				return err
			}
			continue
		}
		if answer != "" && answer != verb {
			index, err := strconv.Atoi(answer)
			if err != nil || index < 1 || index > len(actions) {
				fmt.Fprintln(c.Err, "Press Enter for the displayed step, type list to see the steps, or done to leave.")
				continue
			}
			next = index - 1
			// Display the selected action before accepting any operation, especially
			// a provider send, backup request or schedule activation.
			continue
		}
		if err := c.runSetupAction(ctx, v, inv, action); err != nil {
			if errors.Is(err, errSetupObservationsPending) {
				fmt.Fprintln(c.Out, "Checks are still pending. Complete the real observations, then return to this guide and choose the qualification step again.")
				return nil
			}
			fmt.Fprintf(c.Err, "Setup stopped at %q. Follow the reported next action; use the same inventory when resuming.\n", action.label)
			return err
		}
		if action.operation == "configure" && needsSetupSummary(*d) {
			updated, err := config.ReadInventory(v.Options.Inventory)
			if err != nil {
				return err
			}
			if current := updated.Servers[v.Server].Desired; current != nil {
				if err := printSetupDefaults(c.Out, v, *current); err != nil {
					return err
				}
			}
		}
		next++
	}
}

func needsSetupSummary(d config.DesiredWorkers) bool {
	for _, field := range d.MissingInputs() {
		if credentialName(field) == field {
			return true
		}
	}
	return false
}

func printWorkersHelp(out io.Writer) error {
	_, err := io.WriteString(out, `Usage: deploy workers <setup|check|configure|status|web> [SERVER]

  setup       Follow guided setup through explicit verification and activation
  check       Read-only prerequisite report for the worker and source servers
  configure   Fill missing private inputs and choose backup retention
  status      Inspect all declared workers using their existing status commands
  web         Read-only web overview on the worker host; loopback + SSH tunnel

Omit SERVER when only one host has workers. Use --servers PATH for another inventory.
Setup/check/configure/status support
--dry-run for an offline preview; check/status also support --json.
Setup is interactive and keeps qualification explicit. Web runs locally on the Pi;
use deploy workers web --help for its listen/refresh options.
Start with: deploy workers setup
On the Pi: deploy workers web (read-only, loopback; remote access through SSH forwarding)
`)
	return err
}

// A host with several worker roles still counts as a single choice. Never
// silently substitute a different host for an explicitly supplied alias.
func workerServer(inv config.ServerInventory, requested string) (string, error) {
	return chooseHost(WorkerHosts(inv), requested, "worker")
}

func BackupHost(inv config.ServerInventory, requested string) (string, error) {
	var names []string
	for name, s := range inv.Servers {
		if s.BackupWorker != nil || s.Desired != nil && s.Desired.Backup != nil {
			names = append(names, name)
		}
	}
	return chooseHost(names, requested, "backup")
}

func chooseHost(names []string, requested, role string) (string, error) {
	for _, name := range names {
		if name == requested {
			return name, nil
		}
	}
	if len(names) == 0 {
		if role == "backup" {
			return "", fmt.Errorf("no backup worker found. Declare backup_worker.sources in the inventory first")
		}
		return "", fmt.Errorf("no worker host found. Add backup_worker, monitor_worker or notification_worker to a server in the inventory")
	}
	sort.Strings(names)
	if requested != "" {
		return "", fmt.Errorf("%q is not a %s host. Choose from %s", requested, role, strings.Join(names, ", "))
	}
	if len(names) > 1 {
		if role == "backup" {
			return "", fmt.Errorf("choose a backup host from %s. Use backup NAME or restore --worker NAME", strings.Join(names, ", "))
		}
		return "", fmt.Errorf("specify a %s host. Choose from %s", role, strings.Join(names, ", "))
	}
	return names[0], nil
}

func workerKinds(d config.DesiredWorkers) []string {
	var kinds []string
	if d.Notification != nil {
		kinds = append(kinds, "notification-worker")
	}
	if d.Backup != nil {
		kinds = append(kinds, "backup-worker")
	}
	if d.Monitor != nil {
		kinds = append(kinds, "monitor-worker")
	}
	return kinds
}

func guidedSetupSupport(d config.DesiredWorkers, server string) error {
	if m := d.Monitor; m != nil {
		if !config.WorkerEnabled(m.Enabled) {
			return fmt.Errorf("guided setup requires an enabled monitor declaration")
		}
		if d.Notification != nil && (!config.WorkerEnabled(m.Notifications.Enabled) || m.Notifications.Worker != server) {
			return fmt.Errorf("guided setup requires monitoring to share this host's notification worker")
		}
	}
	if d.Backup != nil && !config.WorkerEnabled(d.Backup.Enabled) || d.Notification != nil && !config.WorkerEnabled(d.Notification.Enabled) {
		return fmt.Errorf("guided setup requires enabled worker declarations; review enabled settings in server.yaml first")
	}
	if d.Backup != nil && d.Notification != nil && (!config.WorkerEnabled(d.Backup.Notifications.Enabled) || d.Backup.Notifications.Worker != server) {
		return fmt.Errorf("guided setup supports one worker or a backup sharing this host's notification worker; for independent workers use deploy notification-worker %s and deploy backup-worker %s separately", server, server)
	}
	return nil
}

type setupAction struct {
	label, operation, worker string
}

var errSetupObservationsPending = errors.New("setup observations remain pending")

func (c CLI) previewWorkers(v Invocation, inv config.ServerInventory) error {
	server := inv.Servers[v.Server]
	var plans []Plan
	for _, kind := range workerKinds(*server.Desired) {
		operation := v.Operation
		switch operation {
		case "quick", "setup":
			operation = "apply"
		case "check":
			operation = "plan"
		}
		p, err := DeclarationPlan(inv, kind, v.Server, operation)
		if err != nil {
			return err
		}
		p.Operation = v.Operation
		if v.Operation == "check" {
			p.Actions = []string{"check worker and source prerequisites without changing services"}
		}
		plans = append(plans, p)
	}
	if v.Options.JSON {
		return json.NewEncoder(c.Out).Encode(struct {
			Version int    `json:"version"`
			Plans   []Plan `json:"plans"`
		}{1, plans})
	}
	if v.Operation == "setup" || v.Operation == "quick" {
		return printSetupPreview(c.Out, v, server)
	}
	fmt.Fprintln(c.Out, "Offline preview. No connection or changes made.")
	for _, p := range plans {
		if err := PrintPlan(c.Out, p, false); err != nil {
			return err
		}
	}
	return nil
}

// Monitoring coordinates backup installation only through a shared alert
// worker. Without alerts, each worker owns its own installation.
func setupCoordinators(d config.DesiredWorkers) []string {
	if d.Notification == nil {
		return workerKinds(d)
	}
	return []string{setupPrimaryWorker(d)}
}

func setupActions(d config.DesiredWorkers) []setupAction {
	a := []setupAction{{label: "Fill in missing settings", operation: "configure"}, {label: "Check worker and source prerequisites (read-only)", operation: "check"}}
	for _, kind := range setupCoordinators(d) {
		a = append(a, setupAction{"Apply settings and stage " + kind, "apply", kind})
	}
	if d.Notification != nil && config.WorkerEnabled(d.Notification.Enabled) {
		a = append(a, setupAction{"Send one test alert to the configured primary destination", "test", "notification-worker"}, setupAction{"Record actual alert checks (qualification)", "qualify", "notification-worker"}, setupAction{"Apply recorded checks to enable eligible delivery", "apply", setupPrimaryWorker(d)})
	}
	if d.Backup != nil && config.WorkerEnabled(d.Backup.Enabled) {
		a = append(a, setupAction{"Start one manual backup", "run", "backup-worker"})
	}
	a = append(a, setupAction{label: "Show service progress and backup results", operation: "status"})
	if d.Backup != nil && config.WorkerEnabled(d.Backup.Enabled) {
		a = append(a, setupAction{"Record actual backup and restore checks (qualification)", "qualify", "backup-worker"}, setupAction{"Enable the backup schedule after all required checks", "activate", "backup-worker"})
	}
	if d.Monitor != nil && config.WorkerEnabled(d.Monitor.Enabled) {
		a = append(a, setupAction{"Collect monitoring observations (repeat until probes have current evidence)", "run", "monitor-worker"}, setupAction{"Review and qualify actual monitoring observations", "qualify", "monitor-worker"}, setupAction{"Enable continuous server monitoring", "activate", "monitor-worker"})
	}
	return a
}

func setupPrimaryWorker(d config.DesiredWorkers) string {
	primary := "notification-worker"
	if d.Backup != nil {
		primary = "backup-worker"
	}
	if d.Monitor != nil {
		primary = "monitor-worker"
	}
	return primary
}

func (c CLI) runSetupAction(ctx context.Context, v Invocation, inv config.ServerInventory, action setupAction) error {
	if action.worker == "monitor-worker" && action.operation == "run" {
		return c.observeMonitoringSetup(ctx, v, inv)
	}
	switch action.operation {
	case "configure":
		return c.configure(ctx, "workers", v, inv)
	case "check":
		return c.checkWorkers(ctx, v, inv)
	case "status":
		return c.RunWorkers(ctx, []string{"status", v.Server}, v.Options)
	default:
		if !c.everyday {
			if _, err := fmt.Fprintf(c.Out, "\nRunning: deploy %s %s %s\n", action.worker, action.operation, v.Server); err != nil {
				return err
			}
		}
		if action.operation == "qualify" || action.operation == "test" {
			// These operations do not start a link. Capture their structured result
			// so pending evidence/unknown delivery cannot advance the guide.
			var out bytes.Buffer
			child := c
			child.Out = &out
			options := v.Options
			options.JSON = true
			err := child.Run(ctx, action.worker, []string{action.operation, v.Server}, options)
			var result ControlResult
			if decodeErr := json.Unmarshal(out.Bytes(), &result); decodeErr != nil || result.Version != 1 {
				if err != nil {
					return err
				}
				return fmt.Errorf("setup result is unconfirmed; inspect worker status before continuing")
			}
			if writeErr := c.showResult(v, action.worker, result); writeErr != nil {
				return writeErr
			}
			if err != nil {
				return err
			}
			if action.operation == "test" && result.Code != "ok" {
				return fmt.Errorf("alert test outcome requires review; inspect the retained result before continuing")
			}
			if action.operation == "qualify" && action.worker == "monitor-worker" && result.State != "qualified" {
				return errSetupObservationsPending
			}
			if action.operation == "qualify" && action.worker != "monitor-worker" && (result.QualificationSession == nil || !result.QualificationSession.EvidenceComplete) {
				return errSetupObservationsPending
			}
			return nil
		}
		return c.Run(ctx, action.worker, []string{action.operation, v.Server}, v.Options)
	}
}

func commandPrefix(options Options) string { return CommandPrefix(options.Inventory) }

// CommandPrefix keeps suggested commands on the selected inventory.
func CommandPrefix(inventory string) string {
	command := "deploy"
	if inventory != "" && inventory != "server.yaml" {
		command += " --servers " + transport.ShellQuote(inventory)
	}
	return command
}

func workersCommand(v Invocation, operation string) string {
	return commandPrefix(v.Options) + " workers " + operation + " " + v.Server
}

func printSetupPreview(out io.Writer, v Invocation, s config.ServerConfig) error {
	if err := guidedSetupSupport(*s.Desired, v.Server); err != nil {
		return err
	}
	var text strings.Builder
	fmt.Fprintf(&text, "Offline setup preview for %s (%s@%s)\n", v.Server, s.User, s.Host)
	if err := printSetupDefaults(&text, v, *s.Desired); err != nil {
		return err
	}
	if missing := s.Desired.MissingInputs(); len(missing) > 0 {
		fmt.Fprintln(&text, "\nSetup will ask for")
		for _, field := range missing {
			fmt.Fprintln(&text, "  -", prerequisiteName(field))
		}
	}
	fmt.Fprintln(&text, "\nNo connections or changes made. Setup checks the hosts before staging services.")
	fmt.Fprintln(&text, "You confirm live tests and activation separately.")
	next := workersCommand(v, "setup")
	if v.Operation == "quick" {
		next = commandPrefix(v.Options) + " setup " + v.Server
	}
	fmt.Fprintln(&text, "To continue, run", next)
	_, err := io.WriteString(out, text.String())
	return err
}

func printSetupDefaults(out io.Writer, v Invocation, d config.DesiredWorkers) error {
	var text strings.Builder
	if n := d.Notification; n != nil && len(n.Providers) > 0 {
		var providers []string
		for name := range n.Providers {
			providers = append(providers, name)
		}
		sort.Strings(providers)
		fmt.Fprintln(&text, "Alerts:", strings.Join(providers, ", "))
	}
	if m := d.Monitor; m != nil {
		targets := m.Targets
		if config.WorkerEnabled(m.Local) {
			targets = append([]string{"this worker"}, targets...)
		}
		if len(targets) > 0 {
			fmt.Fprintf(&text, "Monitoring: %s every %s\n", strings.Join(targets, ", "), m.Interval)
		}
		if len(m.Probes) > 0 {
			fmt.Fprintf(&text, "Monitoring probes: %d\n", len(m.Probes))
		}
	}
	if b := d.Backup; b != nil {
		fmt.Fprintf(&text, "Backups: %s (%s)", b.Schedule, b.Timezone)
		if len(b.Sources) > 0 {
			fmt.Fprintf(&text, " from %s", strings.Join(b.Sources, ", "))
		}
		fmt.Fprintln(&text)
		if b.Storage.Path != "" {
			fmt.Fprintf(&text, "Archive: %s\n", b.Storage.Path)
		} else {
			fmt.Fprintln(&text, "Archive: the worker account's home/XDG data directory")
		}
		if b.Retention == nil {
			fmt.Fprintln(&text, "Retention: keep everything. To set a limit, run", workersCommand(v, "configure"))
		} else {
			fmt.Fprintf(&text, "Retention: protect the latest %d backups per instance", b.Retention.KeepLast)
			if b.Retention.MaxAge != "" {
				fmt.Fprintf(&text, "; maximum age %s", b.Retention.MaxAge)
			}
			fmt.Fprintln(&text)
		}
	}
	_, err := io.WriteString(out, text.String())
	return err
}

func (c CLI) configureWorkers(ctx context.Context, v Invocation, inv config.ServerInventory) error {
	if c.Prompt == nil {
		c.Prompt = TerminalPrompt{Input: os.Stdin, Output: c.Err}
	}
	edit, err := OpenInventoryEdit(v.Options.Inventory)
	if err != nil {
		return err
	}
	if len(inv.Servers[v.Server].Desired.MissingInputs()) != 0 {
		if err := c.configure(ctx, "workers", v, inv); err != nil {
			return err
		}
		if edit.Mode&0200 == 0 {
			// Keep stdout as one complete candidate for redirection.
			return nil
		}
	}
	if edit.Mode&0200 == 0 {
		fmt.Fprintln(c.Out, "All declaration inputs are present. The inventory is read-only; retention remains unchanged.")
		return nil
	}
	// Configure can emit a read-only candidate; never follow it with another edit.
	e, err := OpenInventoryEdit(v.Options.Inventory)
	if err != nil {
		return err
	}
	if e.Mode&0200 == 0 {
		return nil
	}
	current, err := config.ParseInventory(e.File, e.Original)
	if err != nil {
		return err
	}
	d := current.Servers[v.Server].Desired
	if d == nil {
		return fmt.Errorf("worker declaration changed; review server.yaml before continuing")
	}
	b := d.Backup
	if b == nil || b.Retention != nil {
		return nil
	}
	if _, err := fmt.Fprintln(c.Out, "Automatic backup cleanup is off. You can keep everything, or explicitly choose how many recent backups to retain per instance. Existing safety pins still protect needed backups."); err != nil {
		return err
	}
	for {
		answer, err := c.Prompt.Ask(ctx, "Backups to retain per instance (positive number, or all) [all]", false)
		if err != nil {
			return err
		}
		answer = strings.ToLower(strings.TrimSpace(answer))
		if answer == "" || answer == "all" {
			fmt.Fprintln(c.Out, "Keeping all backups. The free-space guard remains enabled.")
			return nil
		}
		count, err := strconv.Atoi(answer)
		if err != nil || count < 1 || count > 1000000 {
			fmt.Fprintln(c.Err, "Enter a number from 1 to 1000000, or all.")
			continue
		}
		if err := e.Set(v.Server, []string{"backup_worker", "retention", "keep_last"}, count); err != nil {
			return err
		}
		if err := e.Save(); err != nil {
			return err
		}
		fmt.Fprintf(c.Out, "Saved retention.keep_last: %d. It takes effect only after applying the supported backup policy change.\n", count)
		return nil
	}
}
