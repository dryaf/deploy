package workerctl

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"

	"github.com/dryaf/deploy/internal/config"
	"golang.org/x/sys/unix"
)

// The short guide only proposes a next action. The existing worker operations
// still validate ownership, identities, evidence and activation independently.
type guideStep struct {
	phase, verb string
	action      setupAction
}

func nextGuideStep(d config.DesiredWorkers, lines []workerStatus) (guideStep, error) {
	kinds := workerKinds(d)
	if len(lines) == 0 || len(lines) != len(kinds) {
		return guideStep{}, fmt.Errorf("incomplete worker status. Run deploy status before continuing")
	}
	primary := setupPrimaryWorker(d)
	step := func(phase, verb, label, operation, kind string) (guideStep, error) {
		return guideStep{phase, verb, setupAction{label, operation, kind}}, nil
	}
	coordinators := setupCoordinators(d)
	coordinator := func(i int) string {
		if len(coordinators) == 1 {
			return coordinators[0]
		}
		return coordinators[i]
	}
	for i, line := range lines {
		if line.err != nil || line.kind != kinds[i] {
			return guideStep{}, fmt.Errorf("status unavailable for %s", kinds[i])
		}
		r := line.result
		switch r.Code {
		case "pending_removal", "policy_changed", "desired_changed", "source_migration_required", "adoption_required", "unsafe_path", "missing_manifest", "service_inactive":
			return guideStep{}, fmt.Errorf("%s needs review before continuing. %s", line.kind, line.result.Next)
		}
		switch r.State {
		case "not_installed", "uninstalled", "waiting_for_producers", "reserved", "needs_qualification", "needs_activation", "delivery_admitted", "reporting_connected", "commands_admitted", "commands_disabled", "qualification_required", "active_recorded", "inactive", "active":
		case "resumable":
			if r.Code != "pending_operation" && r.Code != "pending_activation" {
				return guideStep{}, fmt.Errorf("inspect the interrupted operation first. %s", line.result.Next)
			}
		default:
			return guideStep{}, fmt.Errorf("cannot safely choose a setup step for %s. %s", line.kind, line.result.Next)
		}
	}
	for i, line := range lines {
		if line.result.Code == "pending_operation" {
			return step("Services", "resume", "Continue the interrupted installation with this inventory", "resume", coordinator(i))
		}
	}
	for i, line := range lines {
		if line.result.State == "not_installed" || line.result.State == "uninstalled" {
			label := "Install the selected services and connect their hosts"
			if len(coordinators) > 1 {
				label = "Install " + coordinator(i) + " and connect the selected hosts"
			}
			return step("Services", "install", label, "apply", coordinator(i))
		}
	}
	// The monitor can remain reserved while the shared gateway is qualified.
	for _, line := range lines {
		r := line.result
		if r.State == "needs_qualification" {
			return step("Alerts", "send", "Send one test alert. If you have already tested delivery, type verify to record observations", "test", "notification-worker")
		}
		if r.State == "needs_activation" {
			return step("Alerts", "activate", "Enable verified delivery and finish connecting services", "apply", primary)
		}
		if r.State == "waiting_for_producers" && d.Backup == nil && d.Monitor == nil {
			return guideStep{}, fmt.Errorf("alerts are waiting for a producer. Add a backup or monitor worker before enabling delivery")
		}
		if r.State == "waiting_for_producers" || r.State == "reserved" {
			return step("Services", "resume", "Finish connecting the declared services", "resume", primary)
		}
		if b := r.Backup; b != nil && (r.State == "qualification_required" || r.Code == "pending_activation") {
			if b.SharedReportingPending {
				if d.Notification == nil {
					return guideStep{}, fmt.Errorf("shared backup reporting is incomplete. Check the original notification worker settings before continuing")
				}
				return step("Services", "resume", "Finish connecting backup reports to the verified notification worker", "resume", primary)
			}
			if !b.RecentSuccessfulBackup {
				return step("Backups", "backup", "No successful run confirmed within the past hour. Check for an existing run before starting a backup", "run", "backup-worker")
			}
			if len(b.PendingQualification) > 0 {
				return step("Backups", "verify", "Record your backup and restore checks", "qualify", "backup-worker")
			}
			return step("Backups", "activate", "Enable scheduled backups", "activate", "backup-worker")
		}
		if r.State == "inactive" && r.Monitor != nil && r.Monitor.Status != nil {
			status := r.Monitor.Status
			if status.Stale || len(status.Subjects) == 0 {
				return step("Monitoring", "observe", "Collect current monitoring samples", "run", "monitor-worker")
			}
			for _, subject := range status.Subjects {
				if subject.Condition == "unknown" {
					return step("Monitoring", "observe", "Collect missing monitoring samples", "run", "monitor-worker")
				}
			}
			if status.State.QualifiedHash == "" || status.State.QualifiedHash != status.State.RuntimeHash {
				return step("Monitoring", "verify", "Review the samples and verify monitoring readiness", "qualify", "monitor-worker")
			}
			return step("Monitoring", "activate", "Enable continuous monitoring", "activate", "monitor-worker")
		}
		switch r.State {
		case "active", "active_recorded", "delivery_admitted", "reporting_connected", "commands_admitted", "commands_disabled":
		default:
			return guideStep{}, fmt.Errorf("review %s before continuing. %s", line.kind, line.result.Next)
		}
	}
	return guideStep{}, nil
}

func (c CLI) quickGuide(ctx context.Context, v Invocation, inv config.ServerInventory) error {
	server := inv.Servers[v.Server]
	if _, err := fmt.Fprintf(c.Out, "Setup for %s (%s@%s)\n", v.Server, server.User, server.Host); err != nil {
		return err
	}
	if err := printSetupDefaults(c.Out, v, *server.Desired); err != nil {
		return err
	}
	fmt.Fprintln(c.Out, "\nChecking hosts and existing services…")
	if len(server.Desired.MissingInputs()) > 0 {
		if err := c.checkPrerequisites(ctx, v, inv, true); err != nil {
			return err
		}
		if err := c.configure(ctx, "workers", v, inv); err != nil {
			return err
		}
		var err error
		inv, err = config.ReadInventory(v.Options.Inventory)
		if err != nil {
			return err
		}
		if inv.Servers[v.Server].Desired == nil {
			return fmt.Errorf("worker declaration changed. Restart setup")
		}
		if err = guidedSetupSupport(*inv.Servers[v.Server].Desired, v.Server); err != nil {
			return err
		}
	}
	d := *inv.Servers[v.Server].Desired
	if err := c.checkWorkers(ctx, v, inv); err != nil {
		return err
	}
	var last guideStep
	for {
		lines, statuses, err := c.overview(ctx, inv, v)
		for _, line := range lines {
			if _, writeErr := fmt.Fprintf(c.Out, "  %-16s %s\n", line.Component, line.Description); writeErr != nil {
				return writeErr
			}
		}
		if err != nil {
			return fmt.Errorf("could not inspect installed services. Run %s for details before retrying", workersCommand(v, "status"))
		}
		step, err := nextGuideStep(d, statuses)
		if err != nil {
			return err
		}
		if step.verb == "" {
			fmt.Fprintln(c.Out, "Setup complete. Check current health with", commandPrefix(v.Options), "status")
			return nil
		}
		if last.verb == "send" && step.verb == "send" {
			step = alertVerification()
		}
		if step == last {
			fmt.Fprintf(c.Out, "Still waiting for %s. Check %s before trying again.\n", step.phase, workersCommand(v, "status"))
			return nil
		}
		if _, err = fmt.Fprintf(c.Out, "\n%s · %s\n", step.phase, step.action.label); err != nil {
			return err
		}
		answer, err := c.Prompt.Ask(ctx, "Type "+step.verb+" to continue, or press Enter to finish for now", false)
		if err != nil {
			return err
		}
		answer = strings.ToLower(answer)
		if answer == "" || answer == "done" {
			fmt.Fprintln(c.Out, "To continue, run", commandPrefix(v.Options), "setup", v.Server)
			return nil
		}
		if step.verb == "send" && answer == "verify" {
			step = alertVerification()
		}
		if answer != step.verb {
			fmt.Fprintln(c.Err, "No action taken. Enter the displayed word to confirm.")
			continue
		}
		current, err := config.ReadInventory(v.Options.Inventory)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(inv, current) {
			return fmt.Errorf("the inventory changed. Run %s setup %s again to review the new settings", commandPrefix(v.Options), v.Server)
		}
		if err = c.runSetupAction(ctx, v, inv, step.action); err != nil {
			if errors.Is(err, errSetupObservationsPending) {
				fmt.Fprintln(c.Out, "Checks are pending. When ready, run", commandPrefix(v.Options), "setup", v.Server)
				return nil
			}
			return fmt.Errorf("%s stopped. Check %s before retrying: %w", step.phase, workersCommand(v, "status"), err)
		}
		last = step
	}
}

func inventoryHint(hint string, options Options) string {
	prefix := commandPrefix(options)
	if prefix == "deploy" {
		return hint
	}
	// Scope the worker commands emitted by the remote helper to the operator's inventory.
	for _, kind := range []string{"notification-worker", "backup-worker", "monitor-worker", "workers"} {
		hint = strings.ReplaceAll(hint, "deploy "+kind+" ", prefix+" "+kind+" ")
	}
	return hint
}

// Use the specialist output for errors, unknown results and host instructions.
// An acknowledgement of a requested job is never a successful snapshot.
func (c CLI) showResult(v Invocation, kind string, r ControlResult) error {
	if c.everyday {
		r.Next = inventoryHint(r.Next, v.Options)
		if r.Code == "ok" && r.LEDPrerequisite == nil && r.LEDHostRemoval == nil && r.LEDOutput == nil && !r.LEDOutputPending {
			message := ""
			switch r.State {
			case "start_requested":
				message = "Backup requested. Check completion with " + commandPrefix(v.Options) + " status"
			case "running_or_busy":
				message = "The worker is busy. Check " + commandPrefix(v.Options) + " status before requesting another backup."
			case "qualification_recorded":
				message = "Verification results saved."
			case "qualified":
				message = "Checks passed."
			case "delivery_admitted":
				message = "Alerts enabled."
			case "waiting_for_producers":
				message = "Alerts are waiting for backup or monitoring setup."
			case "reporting_connected":
				message = "Backup reports connected."
			case "active":
				message = "Service activated."
			case "installed":
				message = "Service installed."
			case "unchanged":
				message = "Settings already match."
			}
			if message != "" {
				_, err := fmt.Fprintln(c.Out, message)
				return err
			}
		}
	}
	return printControlResult(c.Out, v.Server, kind, r)
}

func alertVerification() guideStep {
	return guideStep{"Alerts", "verify", setupAction{"Record the checks you performed", "qualify", "notification-worker"}}
}

// RunShortcut accepts only the ordinary worker operations exposed at the top
// level. No specialist flags, unattended updates or implicit destructive actions.
func (c CLI) RunShortcut(ctx context.Context, command string, args []string, options Options) error {
	c.everyday = true
	if c.Out == nil {
		c.Out = os.Stdout
	}
	if c.Err == nil {
		c.Err = os.Stderr
	}
	v, err := parseInvocation(append([]string{"setup"}, args...), options, true)
	if err != nil {
		return err
	}
	inv, err := config.ReadInventory(v.Options.Inventory)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("missing %s. Run %s init to create an inventory or use --servers PATH", v.Options.Inventory, commandPrefix(v.Options))
		}
		return fmt.Errorf("check %s: %w", v.Options.Inventory, err)
	}
	if inv.Version != 3 {
		return fmt.Errorf("these shortcuts use version 3. Preview migration with %s server migrate --to-version 3", commandPrefix(v.Options))
	}
	if command == "setup" && v.Server == "" && len(WorkerHosts(inv)) == 0 {
		return fmt.Errorf("no workers configured. For an application, check %s validate and %s release --dry-run. To set up workers, add them to %s", commandPrefix(v.Options), commandPrefix(v.Options), v.Options.Inventory)
	}
	if command == "backup" {
		v.Server, err = BackupHost(inv, v.Server)
	} else {
		v.Server, err = workerServer(inv, v.Server)
	}
	if err != nil {
		return err
	}
	d := *inv.Servers[v.Server].Desired
	if (command == "setup" || command == "update") && !v.Options.DryRun {
		if v.Options.NonInteractive || v.Options.JSON {
			return fmt.Errorf("%s requires confirmation in a terminal. Preview with %s %s %s --dry-run", command, commandPrefix(v.Options), command, v.Server)
		}
		if c.Prompt == nil {
			if _, err := unix.IoctlGetTermios(int(os.Stdin.Fd()), unix.TCGETS); err != nil {
				return fmt.Errorf("run %s %s %s in a terminal to confirm actions, or add --dry-run for a preview", commandPrefix(v.Options), command, v.Server)
			}
			c.Prompt = TerminalPrompt{Input: os.Stdin, Output: c.Err}
		}
	}
	switch command {
	case "setup":
		if v.Options.DryRun {
			if !v.Options.JSON {
				v.Operation = "quick"
			}
			return c.previewWorkers(v, inv)
		}
		if err := guidedSetupSupport(d, v.Server); err != nil {
			return err
		}
		return c.quickGuide(ctx, v, inv)
	case "backup":
		if d.Backup == nil {
			return fmt.Errorf("%s has no backup worker. Declare backup_worker.sources in the inventory first", v.Server)
		}
		if !config.WorkerEnabled(d.Backup.Enabled) {
			return fmt.Errorf("backups are disabled on %s. Review backup_worker.enabled in %s", v.Server, v.Options.Inventory)
		}
		if v.Options.DryRun && !v.Options.JSON {
			_, err := fmt.Fprintf(c.Out, "Would request one manual backup on %s for %s. No connection made.\n", v.Server, strings.Join(d.Backup.Sources, ", "))
			return err
		}
		return c.Run(ctx, "backup-worker", []string{"run", v.Server}, v.Options)
	case "update":
		if err := guidedSetupSupport(d, v.Server); err != nil {
			return err
		}
		if v.Options.DryRun && !v.Options.JSON {
			fmt.Fprintln(c.Out, "Offline worker settings for", v.Server)
			if err := printSetupDefaults(c.Out, v, d); err != nil {
				return err
			}
			_, err := fmt.Fprintln(c.Out, "Run", commandPrefix(v.Options), "update", v.Server, "to compare installed settings before confirming changes.")
			return err
		}
		if v.Options.DryRun {
			v.Operation = "update"
			return c.previewWorkers(v, inv)
		}
		if len(d.MissingInputs()) > 0 {
			return fmt.Errorf("complete missing settings with %s before updating", workersCommand(v, "configure"))
		}
		for _, kind := range workerKinds(d) {
			if err := c.Run(ctx, kind, []string{"plan", v.Server}, v.Options); err != nil {
				return err
			}
		}
		answer, err := c.Prompt.Ask(ctx, "Type update to apply these worker settings, or press Enter to cancel", false)
		if err != nil {
			return err
		}
		if answer != "update" {
			fmt.Fprintln(c.Out, "No changes applied.")
			return nil
		}
		current, err := config.ReadInventory(v.Options.Inventory)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(inv, current) {
			return fmt.Errorf("inventory changed after the plan. Run %s update %s again to review it", commandPrefix(v.Options), v.Server)
		}
		for _, kind := range setupCoordinators(d) {
			if err := c.Run(ctx, kind, []string{"apply", v.Server}, v.Options); err != nil {
				return err
			}
		}
		return nil
	}
	return fmt.Errorf("unknown shortcut %q", command)
}
