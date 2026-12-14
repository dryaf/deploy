package workerctl

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/monitor"
)

type prerequisiteInspector interface {
	CheckPrerequisites(context.Context, config.ServerConfig) (TargetFacts, error)
}

type SetupCheck struct {
	Server string `json:"server"`
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Help   string `json:"help,omitempty"`
}

type SetupReport struct {
	Version int          `json:"version"`
	Server  string       `json:"server"`
	State   string       `json:"state"`
	Checks  []SetupCheck `json:"checks"`
	Next    string       `json:"next"`
}

// checkWorkers never invokes a controller, stages a helper or reads application
// databases. Source opt-ins, storage and isolation remain installer checks.
func (c CLI) checkWorkers(ctx context.Context, v Invocation, inv config.ServerInventory) error {
	return c.checkPrerequisites(ctx, v, inv, false)
}

func (c CLI) checkPrerequisites(ctx context.Context, v Invocation, inv config.ServerInventory, beforeInputs bool) error {
	r := SetupReport{Version: 1, Server: v.Server, State: "checks_passed", Next: "Basic checks passed. Setup still verifies private target files, storage, source opt-ins and container isolation. Live qualification remains separate."}
	seen := map[string]bool{}
	add := func(server, name string, passed bool, help string) {
		if seen[server+"\x00"+name] {
			return
		}
		seen[server+"\x00"+name] = true
		if passed {
			help = ""
		} else {
			r.State = "needs_action"
		}
		r.Checks = append(r.Checks, SetupCheck{server, name, passed, help})
	}
	inspector := c.Inspector
	if inspector == nil {
		inspector = SSHInspector{}
	}
	// A source can also be a monitoring target. Inspect it once per pass.
	type observation struct {
		facts TargetFacts
		err   error
	}
	observations := map[string]observation{}
	inspect := func(alias string) (TargetFacts, error) {
		if prev, ok := observations[alias]; ok {
			return prev.facts, prev.err
		}
		server := inv.Servers[alias]
		var o observation
		if i, ok := inspector.(prerequisiteInspector); ok {
			o.facts, o.err = i.CheckPrerequisites(ctx, server)
		} else {
			o.facts, o.err = inspector.Inspect(ctx, server)
		}
		observations[alias] = o
		return o.facts, o.err
	}
	catalog := v.Options.Catalog
	if catalog == "" {
		catalog = DefaultCatalog()
	}
	d := inv.Servers[v.Server].Desired
	if d.Notification != nil {
		if _, signal := d.Notification.Providers["signal"]; signal {
			r.Next += " Signal's native executable and library dependencies must also load on the worker."
		}
	}
	if n := d.Notification; n != nil && config.WorkerEnabled(n.Enabled) {
		for _, name := range []string{"telegram", "signal"} {
			p, ok := n.Providers[name]
			if !ok {
				continue
			}
			for _, input := range []struct{ field, file string }{{name + ".token_file", p.TokenInput}, {name + ".chat_id_file", p.ChatIDInput}, {name + ".account_file", p.AccountInput}, {name + ".recipient_file", p.RecipientInput}} {
				if input.file == "" {
					continue
				}
				raw, err := ReadCredentialInput(input.file)
				if err == nil {
					err = validateConfigurationValue(input.field, string(raw))
				}
				add(v.Server, credentialName(input.field)+" private input", err == nil, "Use an owned mode-0600 input file. Signal recipient inputs accept self, an international phone number, or a valid ACI UUID; configure prompts explain the required value.")
			}
		}
	}
	kinds := workerKinds(*d)
	var plans []Plan
	for _, kind := range kinds {
		p, err := DeclarationPlan(inv, kind, v.Server, "plan")
		if err != nil {
			return err
		}
		for _, field := range p.Missing {
			if beforeInputs {
				continue
			}
			add(v.Server, "Input: "+prerequisiteName(field), false, "Run "+workersCommand(v, "configure")+" to supply missing details privately.")
		}
		plans = append(plans, p)
	}
	var facts TargetFacts
	var inspected, reachable bool
	for _, p := range plans {
		kind := p.Worker
		var err error
		if !inspected {
			facts, err = inspect(v.Server)
			inspected = true
			reachable = err == nil
			add(v.Server, "SSH login and Python 3", err == nil, "Could not inspect "+inv.Servers[v.Server].Host+". Check SSH access and Python 3. Other host checks were skipped.")
			if err != nil {
				break
			}
		}
		p, err = ResolvePlan(p, inv.Servers[v.Server], facts, catalog)
		if err != nil {
			add(v.Server, kind+" paths and platform", false, err.Error())
			continue
		}
		for _, field := range p.Missing {
			if strings.HasPrefix(field, "target.") || strings.Contains(field, ".artifacts.") {
				add(v.Server, prerequisiteName(field), false, prerequisiteHelp(field, facts))
			}
		}
		needsImage := kind == "backup-worker" && config.WorkerEnabled(d.Backup.Enabled)
		add(v.Server, kind+" artifact inputs", p.Artifacts != nil && (!needsImage || p.Artifacts.Image != ""), "Use the packaged CLI beside its matching workers/ directory, or set artifacts.catalog to that catalog.")
		if kind == "notification-worker" && p.Artifacts != nil {
			if signal, ok := d.Notification.Providers["signal"]; ok {
				if signal.Executable == "" {
					err = fmt.Errorf("matching Signal artifact missing")
					if p.Artifacts.Signal != nil {
						err = VerifySignalArtifact(*p.Artifacts.Signal, facts.Arch)
					}
					add(v.Server, "Signal artifact for "+facts.Arch, err == nil, "Use the native Signal preview kit, which includes the separate libsignal executable.")
				}
			}
		}
	}
	if reachable && facts.Home != "" {
		add(v.Server, "Rootless Linux amd64/ARM64 account", facts.OS == "linux" && facts.UID > 0 && (facts.Arch == "amd64" || facts.Arch == "arm64"), "Use a non-root deploy account on 64-bit Linux.")
		add(v.Server, prerequisiteName("target.user_manager"), facts.UserManager, prerequisiteHelp("target.user_manager", facts))
		if d.Backup != nil && config.WorkerEnabled(d.Backup.Enabled) || d.Notification != nil && config.WorkerEnabled(d.Notification.Enabled) || d.Monitor != nil && config.WorkerEnabled(d.Monitor.Enabled) {
			add(v.Server, prerequisiteName("target.linger"), facts.Linger, prerequisiteHelp("target.linger", facts))
		}
		if d.Backup != nil && config.WorkerEnabled(d.Backup.Enabled) {
			// Setup checks describe capture prerequisites even when ResolvePlan
			// permits a shared activity stop with fewer tools. Reporting being
			// disabled must not make an enabled backup worker look installable
			// without its sandbox or transport executables.
			for _, name := range []string{"loginctl", "python3", "cgroup_v2", "quadlet", "podman", "ssh", "ssh-keygen", "bwrap"} {
				add(v.Server, name, facts.Tools[name], prerequisiteHelp("target.tools."+name, facts))
			}
		}
	}
	if m := d.Monitor; m != nil && config.WorkerEnabled(m.Enabled) {
		for name, p := range m.Probes {
			if p.HeadersInput != "" {
				raw, e := ReadCredentialInput(p.HeadersInput)
				if e == nil {
					e = monitor.ValidateHeaders(raw)
				}
				add(v.Server, "Private HTTP headers for "+name, e == nil, "Use an owned mode-0600 JSON object of HTTP headers.")
			}
		}
		if reachable {
			for _, tool := range []string{"ssh", "systemctl", "busctl"} {
				add(v.Server, tool, facts.Tools[tool], prerequisiteHelp("target.tools."+tool, facts))
			}
		}
		for _, alias := range m.Targets {
			f, e := inspect(alias)
			add(alias, "SSH login and Python 3", e == nil, "Verify trusted rootless SSH access and Python 3.")
			if e != nil {
				continue
			}
			add(alias, "Rootless Linux amd64/ARM64 account", f.OS == "linux" && f.UID > 0 && (f.Arch == "amd64" || f.Arch == "arm64"), "Use a non-root 64-bit Linux account.")
			for _, p := range m.Probes {
				if p.Server == alias {
					tool := ""
					if p.Kind == "service" {
						tool = "systemctl"
					}
					if p.Kind == "container" {
						tool = "podman"
					}
					if tool != "" {
						add(alias, tool, f.Tools[tool], prerequisiteHelp("target.tools."+tool, f))
						add(alias, "systemd user manager", f.UserManager, prerequisiteHelp("target.user_manager", f))
					}
				}
			}
			_, e = ResolveArtifacts(m.Artifacts, f.Arch, catalog)
			add(alias, "Matching monitoring helper", e == nil, "Include the target architecture's static helper in the worker catalog.")
		}
	}

	if d.Backup != nil && config.WorkerEnabled(d.Backup.Enabled) {
		for _, alias := range d.Backup.Sources {
			if err := ctx.Err(); err != nil {
				return err
			}
			f, err := inspect(alias)
			add(alias, "SSH login and Python 3", err == nil, "Verify trusted SSH access and install Python 3 on this source.")
			if err != nil {
				continue
			}
			add(alias, "Rootless Linux amd64/ARM64 account", f.OS == "linux" && f.UID > 0 && (f.Arch == "amd64" || f.Arch == "arm64"), "Use the application's non-root Linux account.")
			add(alias, "systemd user manager", f.UserManager, prerequisiteHelp("target.user_manager", f))
			for _, name := range []string{"systemctl", "podman", "sqlite3", "prlimit", "timeout", "python3", "quadlet", "sqlite_nofollow"} {
				add(alias, name, f.Tools[name], prerequisiteHelp("target.tools."+name, f))
			}
			_, err = ResolveArtifacts(config.WorkerArtifacts{}, f.Arch, catalog)
			add(alias, "Matching source helper", err == nil, "Include the source architecture's static helper in the worker catalog.")
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.State != "checks_passed" {
		r.Next = "Resolve the listed items, then repeat " + workersCommand(v, "check")
	}
	if v.Operation == "setup" {
		if beforeInputs {
			r.Next = "Resolve these items, then run " + commandPrefix(v.Options) + " setup " + v.Server
		}
		// In the guide, surface only failures. The standalone check still
		// lists every inspected prerequisite.
		total := len(r.Checks)
		failed := r.Checks[:0]
		for _, check := range r.Checks {
			if !check.Passed {
				failed = append(failed, check)
			}
		}
		if len(failed) == 0 {
			if beforeInputs {
				return nil
			}
			_, err := fmt.Fprintf(c.Out, "All %d prerequisite checks passed.\n", total)
			return err
		}
		r.Checks = failed
	}
	if err := printSetupReport(c.Out, r, v.Options.JSON); err != nil {
		return err
	}
	if r.State != "checks_passed" {
		return fmt.Errorf("prerequisite_check_failed: resolve the listed setup items")
	}
	return nil
}

func prerequisiteHelp(field string, f TargetFacts) string {
	switch field {
	case "target.linger":
		return fmt.Sprintf("An administrator must run sudo loginctl enable-linger %d on this host, then log in again as the worker user.", f.UID)
	case "target.user_manager":
		return "Log in as the non-root account and check systemctl --user status. A working systemd user session is required."
	case "target.tools.cgroup_v2":
		return "Use a host booted with cgroup v2; /sys/fs/cgroup/cgroup.controllers must exist."
	case "target.tools.quadlet":
		return "Install Podman with its Quadlet systemd generator."
	case "target.tools.sqlite_nofollow":
		return "Install sqlite3 with -nofollow support; the check uses only an in-memory database."
	}
	if strings.HasPrefix(field, "target.tools.") {
		return "Install " + strings.TrimPrefix(field, "target.tools.") + " and make it available in this account's SSH PATH."
	}
	return "Review the matching worker configuration and release catalog."
}

func prerequisiteName(field string) string {
	switch field {
	case "backup_worker.sources":
		return "Backup source servers"
	case "monitor_worker.targets":
		return "Servers to monitor"
	case "notification_worker.providers.telegram.bot_name":
		return "Telegram bot username"
	case "notification_worker.providers":
		return "Notification provider"
	case "notification_worker.routes.alerts.primary":
		return "Primary notification provider"
	case "target.user_manager":
		return "systemd user manager"
	case "target.linger":
		return "Background services after logout (lingering)"
	case "target.supported_status_led":
		return "Supported Pi status LEDs"
	case "backup_worker.artifacts.image":
		return "Pinned backup image"
	default:
		return credentialName(strings.TrimPrefix(field, "target.tools."))
	}
}

func printSetupReport(out io.Writer, r SetupReport, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(out).Encode(r)
	}
	var text strings.Builder
	fmt.Fprintf(&text, "Setup checks for %s\n", r.Server)
	for _, check := range r.Checks {
		mark := "OK"
		if !check.Passed {
			mark = "FIX"
		}
		fmt.Fprintf(&text, "  [%s] %s: %s\n", mark, check.Server, check.Name)
		if check.Help != "" {
			fmt.Fprintf(&text, "        %s\n", check.Help)
		}
	}
	fmt.Fprintf(&text, "\n%s\n", r.Next)
	_, err := io.WriteString(out, text.String())
	return err
}
