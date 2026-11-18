package workerctl

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/dryaf/deploy/internal/config"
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
	v, err := parseWorkers(args, defaults)
	if err != nil {
		return err
	}
	inv, err := config.ReadInventory(v.Options.Inventory)
	if err != nil {
		return err
	}
	if inv.Version != 3 {
		return fmt.Errorf("workers setup tools require version: 3; use deploy server migrate --to-version 3 to review a migration")
	}
	server, ok := inv.Servers[v.Server]
	if !ok || server.Desired == nil || len(workerKinds(*server.Desired)) == 0 {
		return fmt.Errorf("declare backup_worker and/or notification_worker for %s in server.yaml; see examples/workers", v.Server)
	}
	if v.Options.DryRun {
		var plans []Plan
		for _, kind := range workerKinds(*server.Desired) {
			p, err := DeclarationPlan(inv, kind, v.Server, "plan")
			if err != nil {
				return err
			}
			p.Operation = v.Operation
			plans = append(plans, p)
		}
		if v.Options.JSON {
			return json.NewEncoder(c.Out).Encode(struct {
				Version int    `json:"version"`
				Plans   []Plan `json:"plans"`
			}{1, plans})
		}
		fmt.Fprintln(c.Out, "Offline setup preview; no prompts, SSH, file changes or provider messages.")
		for _, p := range plans {
			if err := PrintPlan(c.Out, p, false); err != nil {
				return err
			}
		}
		return nil
	}
	switch v.Operation {
	case "check":
		return c.checkWorkers(ctx, v, inv)
	case "status":
		if v.Options.JSON {
			results := map[string]json.RawMessage{}
			for _, kind := range workerKinds(*server.Desired) {
				var out bytes.Buffer
				child := c
				child.Out = &out
				if err := child.Run(ctx, kind, []string{"status", v.Server}, v.Options); err != nil {
					return err
				}
				if !json.Valid(out.Bytes()) {
					return fmt.Errorf("invalid worker status response")
				}
				results[kind] = append(json.RawMessage(nil), out.Bytes()...)
			}
			return json.NewEncoder(c.Out).Encode(struct {
				Version int                        `json:"version"`
				Workers map[string]json.RawMessage `json:"workers"`
			}{1, results})
		}
		for _, kind := range workerKinds(*server.Desired) {
			if err := c.Run(ctx, kind, []string{"status", v.Server}, v.Options); err != nil {
				return err
			}
		}
		return nil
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
	if _, err := fmt.Fprintf(c.Out, "Worker setup for %s\nPress Enter for the next step. Type list to choose a different step, status to inspect progress, resume after an interruption, or done to leave.\n", v.Server); err != nil {
		return err
	}
	next := 0
	if err := printSetupDefaults(c.Out, *server.Desired); err != nil {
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
			fmt.Fprintf(c.Out, "Guide finished. Check current results with deploy workers status %s.\n", v.Server)
			return nil
		}
		action := actions[next]
		if _, err := fmt.Fprintf(c.Out, "\nStep %d: %s\n", next+1, action.label); err != nil {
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
			fmt.Fprintf(c.Out, "Return with deploy workers setup %s. Inspect progress with deploy workers status %s.\n", v.Server, v.Server)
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
		if action.operation == "configure" {
			updated, err := config.ReadInventory(v.Options.Inventory)
			if err != nil {
				return err
			}
			if current := updated.Servers[v.Server].Desired; current != nil {
				if err := printSetupDefaults(c.Out, *current); err != nil {
					return err
				}
			}
		}
		next++
	}
}

func printWorkersHelp(out io.Writer) error {
	_, err := io.WriteString(out, `Usage: deploy workers <setup|check|configure|status|web> SERVER

  setup       Follow guided setup through explicit verification and activation
  check       Read-only prerequisite report for the worker and source servers
  configure   Fill missing private inputs and choose backup retention
  status      Inspect all declared workers using their existing status commands
  web         Read-only web overview on the worker host; loopback + SSH tunnel

Use --servers PATH for another inventory. Setup/check/configure/status support
--dry-run for an offline preview; check/status also support --json.
Setup is interactive and keeps qualification explicit. Web runs locally on the Pi;
use deploy workers web --help for its listen/refresh options.
Start with: deploy workers setup manager
On the Pi: deploy workers web manager (read-only, loopback; remote access through SSH forwarding)
`)
	return err
}

func parseWorkers(args []string, defaults Options) (Invocation, error) {
	// Reuse short-command option parsing while keeping setup/check outside the
	// legacy worker dispatch and its reserved server aliases.
	translated := append([]string(nil), args...)
	operation := ""
	for i := 0; i < len(translated); i++ {
		if translated[i] == "--servers" {
			i++
			continue
		}
		if strings.HasPrefix(translated[i], "-") {
			continue
		}
		operation = translated[i]
		switch operation {
		case "setup":
			translated[i] = "apply"
		case "check":
			translated[i] = "plan"
		case "configure", "status":
		default:
			return Invocation{}, fmt.Errorf("usage: deploy workers <setup|check|configure|status> SERVER")
		}
		break
	}
	v, err := Parse(translated, defaults)
	if err != nil || operation == "" || v.Server == "" || v.Options.TestProvider != "" {
		return v, fmt.Errorf("usage: deploy workers <setup|check|configure|status> SERVER [--servers PATH] [--dry-run]")
	}
	// Parse accepts a sole server word; this group always requires an operation.
	if (operation == "setup" && v.Operation != "apply") || (operation == "check" && v.Operation != "plan") || (operation == "configure" || operation == "status") && v.Operation != operation {
		return v, fmt.Errorf("workers operation requires a server alias")
	}
	v.Operation = operation
	return v, nil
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

func setupActions(d config.DesiredWorkers) []setupAction {
	a := []setupAction{{label: "Configure missing details and choose backup retention", operation: "configure"}, {label: "Check worker and source prerequisites (read-only)", operation: "check"}}
	primary := setupPrimaryWorker(d)
	a = append(a, setupAction{"Apply settings and stage services", "apply", primary})
	if d.Notification != nil && config.WorkerEnabled(d.Notification.Enabled) {
		a = append(a, setupAction{"Send one test alert to the configured primary destination", "test", "notification-worker"}, setupAction{"Record actual alert checks (qualification)", "qualify", "notification-worker"}, setupAction{"Apply recorded checks to enable eligible delivery", "apply", primary})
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
		return c.configureWorkers(ctx, v, inv)
	case "check":
		return c.checkWorkers(ctx, v, inv)
	case "status":
		return c.RunWorkers(ctx, []string{"status", v.Server}, v.Options)
	default:
		if _, err := fmt.Fprintf(c.Out, "\nRunning: deploy %s %s %s\n", action.worker, action.operation, v.Server); err != nil {
			return err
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
			if writeErr := printControlResult(c.Out, v.Server, action.worker, result); writeErr != nil {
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

func printSetupDefaults(out io.Writer, d config.DesiredWorkers) error {
	var text strings.Builder
	if m := d.Monitor; m != nil {
		fmt.Fprintf(&text, "\nMonitoring: %d hosts, %d additional probes, every %s; %s history\n", len(m.Targets), len(m.Probes), m.Interval, m.History.Retention)
	}
	if b := d.Backup; b != nil {
		fmt.Fprintf(&text, "\nBackups: %s, timezone %s, freshness %s\n", b.Schedule, b.Timezone, b.Freshness)
		if b.Storage.Path != "" {
			fmt.Fprintf(&text, "Archive: %s\n", b.Storage.Path)
		} else {
			fmt.Fprintln(&text, "Archive: the worker account's home/XDG data directory")
		}
		if b.Retention == nil {
			fmt.Fprintln(&text, "Retention: keep everything; automatic cleanup is off")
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
	for _, kind := range workerKinds(*inv.Servers[v.Server].Desired) {

		if edit.Mode&0200 == 0 && len(MissingForWorker(kind, *inv.Servers[v.Server].Desired)) == 0 {
			continue
		}
		if err := c.Run(ctx, kind, []string{"configure", v.Server}, v.Options); err != nil {
			return err
		}
		if edit.Mode&0200 == 0 {
			// A candidate needs an explicit save before another worker edit.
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
