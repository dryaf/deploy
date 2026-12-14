package workerctl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/monitor"
	"github.com/dryaf/deploy/internal/notification/install"
	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/safefs"
	"golang.org/x/sys/unix"
)

const monitorUnitName = "deploy-monitor-worker.service"

func monitorManager(ctx context.Context, args ...string) error {
	cmd := exec.CommandContext(ctx, "systemctl", append([]string{"--user"}, args...)...)
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("monitor user service operation failed")
	}
	return nil
}
func monitorExecArg(v string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, `$`, `$$`).Replace(v) + `"`
}
func monitorUnit(helper, runtime, state string) []byte {
	return []byte("[Unit]\nDescription=Deploy server monitoring\nAfter=network-online.target\nWants=network-online.target\n\n[Service]\nType=exec\nExecStart=" + monitorExecArg(helper) + " monitor-worker serve --local --config " + monitorExecArg(runtime) + " --state-dir " + monitorExecArg(state) + "\nRestart=on-failure\nRestartSec=10\nTimeoutStopSec=35\nUMask=0077\nNoNewPrivileges=yes\nPrivateTmp=yes\nProtectSystem=strict\nProtectHome=read-only\nReadWritePaths=" + monitorExecArg(state) + "\nRestrictAddressFamilies=AF_UNIX AF_INET AF_INET6\nMemoryMax=192M\nTasksMax=64\n\n[Install]\nWantedBy=default.target\n")
}

func inspectMonitorService(ctx context.Context, paths ResolvedPaths, prep monitorPreparation) (install.UserServiceObservation, error) {
	hash := prep.HelperHash
	if prep.Phase == "prepared" && prep.PriorHelperHash != "" {
		hash = prep.PriorHelperHash
	}
	helper := filepath.Join(paths.Installation, "artifacts", hash, "deploy")
	if err := VerifyArtifact(Artifact{File: helper, SHA256: hash}, runtime.GOARCH, true); err != nil {
		return install.UserServiceObservation{}, err
	}
	return install.InspectOwnedUserService(ctx, install.UserServiceSpec{Unit: monitorUnitName, Directory: paths.UnitDirectory, Executable: helper, Arguments: []string{helper, "monitor-worker", "serve", "--local", "--config", prep.Runtime, "--state-dir", paths.State}})
}

func stopOwnedMonitor(ctx context.Context, paths ResolvedPaths, prep monitorPreparation) error {
	if err := verifyMonitorUnit(paths, prep); err != nil {
		return err
	}
	if _, err := inspectMonitorService(ctx, paths, prep); err != nil {
		return err
	}
	if err := monitorManager(ctx, "disable", "--now", monitorUnitName); err != nil {
		return err
	}
	state, err := inspectMonitorService(ctx, paths, prep)
	if err != nil {
		return err
	}
	if state.Active || state.Enabled {
		return fmt.Errorf("monitor service did not stop and disable")
	}
	return nil
}

func operateMonitorInstallation(ctx context.Context, r ControlRequest, paths ResolvedPaths, executable string) (ControlResult, error) {
	out := ControlResult{Version: 1, Code: "ok"}
	d, err := safefs.Open(paths.Control)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && (r.Action == "status" || r.Action == "plan") {
			out.State = "not_installed"
			out.Next = "run deploy monitor-worker apply " + r.Server + " to prepare monitoring"
			return out, nil
		}
		return out, err
	}
	defer d.Close()
	lease, err := d.Lock("operation.lock", r.Action != "status" && r.Action != "plan" && r.Action != "history", false)
	if err != nil {
		return out, err
	}
	defer lease.Close()
	var prep monitorPreparation
	if err = d.ReadJSON("installation.json", &prep); err != nil {
		return out, err
	}
	if prep.Version != 1 || prep.UID != r.Facts.UID || prep.Home != r.Facts.Home || prep.Reservation.Validate() != nil {
		return out, fmt.Errorf("monitor installation ownership changed")
	}
	if err = inspectMonitorRevocations(d, prep); err != nil {
		return out, err
	}
	out.Monitor = &MonitorControlOutput{Reservation: prep.Reservation, PublicKeys: prep.PublicKeys, KeyGrants: prep.KeyGrants}
	if r.Action == "revoke-complete" {
		if r.Monitor == nil || r.Monitor.Revocation == nil || len(r.Inputs) != 0 {
			return out, fmt.Errorf("monitoring revocation completion requires its source receipt")
		}
		if err = recordMonitorRevocation(d, &prep, *r.Monitor.Revocation); err != nil {
			return out, err
		}
		out.State = "revocation_recorded"
		return out, nil
	}
	if (r.Action == "disable" || r.Action == "uninstall") && prep.Phase == "uninstalled" {
		out.State = "uninstalled"
		return out, nil
	}
	if r.Action == "uninstall" && prep.Phase == "uninstalling" {
		units, e := safefs.Open(paths.UnitDirectory)
		if e != nil {
			return out, e
		}
		_, e = safefs.ReadFile(units, monitorUnitName, 32<<10)
		units.Close()
		if os.IsNotExist(e) {
			if err = monitorManager(ctx, "daemon-reload"); err != nil {
				return out, err
			}
			prep.Phase = "uninstalled"
			if err = d.WriteJSON("installation.json", prep, true); err != nil {
				return out, err
			}
			out.State = "uninstalled"
			return out, nil
		}
		if e != nil {
			return out, e
		}
	}
	if r.Action == "plan" {
		out.State = "up_to_date"
		if prep.DesiredHash != r.DesiredHash || prep.HelperHash != r.HelperSHA256 {
			out.State = "update_required"
			out.Next = "disable monitoring and review the retained policy before applying a revision"
		}
		return out, nil
	}
	if r.Action != "disable" && r.Action != "uninstall" && r.Action != "status" && (prep.DesiredHash != r.DesiredHash || prep.HelperHash != r.HelperSHA256) {
		return out, fmt.Errorf("monitor policy/artifact revision requires a reviewed update")
	}
	if r.Action == "apply" || r.Action == "resume" {
		if !r.Facts.UserManager || !r.Facts.Linger {
			return out, fmt.Errorf("monitoring requires a user manager and lingering")
		}
		if r.Monitor == nil || len(r.Monitor.Remotes) != len(r.Desired.Monitor.Targets) {
			return out, fmt.Errorf("monitor remote enrollment set missing")
		}
		runtimeInput, ready, err := compileMonitorRuntime(ctx, r, paths)
		if err != nil {
			return out, fmt.Errorf("compile monitor runtime: %w", err)
		}
		if !ready {
			out.State = "qualification_required"
			out.Code = "ok"
			out.Next = "qualify and apply the notification worker, then resume monitoring setup"
			return out, nil
		}
		if prep.Runtime != "" && prep.Phase == "installed" {
			previous, e := monitor.ReadRuntime(prep.Runtime)
			if e != nil {
				return out, e
			}
			if previous.Hash() != runtimeInput.Hash() {
				if e = stopOwnedMonitor(ctx, paths, prep); e != nil {
					return out, e
				}
				if e = monitor.SetActive(paths.State, previous, false); e != nil {
					return out, e
				}
				prep.PriorRuntime, prep.PriorUnitHash, prep.PriorHelperHash = prep.Runtime, prep.UnitHash, prep.HelperHash
				prep.Phase = "prepared"
				if e = d.WriteJSON("installation.json", prep, true); e != nil {
					return out, e
				}
			}
		}
		binary := filepath.Join(paths.Installation, "artifacts", r.HelperSHA256, "deploy")
		if err = publishSignalExecutable(binary, executable, r.HelperSHA256, r.Facts.Arch, true); err != nil {
			return out, fmt.Errorf("publish monitor helper: %w", err)
		}
		runtimeFile := filepath.Join(paths.Config, "revisions", runtimeInput.Hash()+".json")
		raw, err := json.Marshal(runtimeInput)
		if err != nil {
			return out, err
		}
		if err = publishPrivateInput(runtimeFile, raw); err != nil {
			return out, fmt.Errorf("publish monitor runtime: %w", err)
		}
		if prep.PriorRuntime != "" {
			before, e := monitor.ReadRuntime(prep.PriorRuntime)
			if e != nil {
				return out, e
			}
			if err = monitor.Update(ctx, paths.State, before, runtimeInput, time.Now().UTC()); err != nil {
				return out, err
			}
		} else if prep.Runtime != "" {
			state, e := monitor.Open(paths.State, false, runtimeInput)
			if e != nil {
				return out, e
			}
			state.Close()
		} else if err = monitor.Initialize(paths.State, runtimeInput, prep.Reservation); err != nil {
			return out, fmt.Errorf("initialize monitor state: %w", err)
		}
		unit := monitorUnit(binary, runtimeFile, paths.State)
		if prep.Runtime != "" && prep.PriorRuntime == "" && (prep.Runtime != runtimeFile || prep.UnitHash != inputDigest(unit)) {
			return out, fmt.Errorf("monitor installed runtime changed")
		}
		// Retain intent before publishing the unit. Interrupted publication may
		// resume only with these exact runtime and executable bytes.
		prep.Runtime = runtimeFile
		prep.UnitHash = inputDigest(unit)
		prep.Phase = "installing"
		if err = d.WriteJSON("installation.json", prep, true); err != nil {
			return out, err
		}
		units, err := safefs.EnsureOwnedDirectory(paths.UnitDirectory)
		if err != nil {
			return out, err
		}
		defer units.Close()
		old, e := safefs.ReadFile(units, monitorUnitName, 32<<10)
		if os.IsNotExist(e) {
			old = nil
		} else if e != nil {
			return out, e
		}
		if old != nil && string(old) != string(unit) && inputDigest(old) != prep.PriorUnitHash {
			return out, fmt.Errorf("monitor service file is unowned or changed")
		}
		if string(old) != string(unit) {
			if err = safefs.ReplaceFile(units, monitorUnitName, old, unit, 0600); err != nil {
				return out, err
			}
		}
		if err = monitorManager(ctx, "daemon-reload"); err != nil {
			return out, err
		}
		prep.Phase = "installed"
		if err = d.WriteJSON("installation.json", prep, true); err != nil {
			return out, err
		}
		out.State = "installed"
		out.Next = "run deploy monitor-worker run " + r.Server + " repeatedly for current probe evidence; qualify, then activate"
		return out, nil
	}
	if prep.Runtime == "" {
		out.State = "reserved"
		out.Next = "resume monitor setup to finish gateway enrollment and install probes"
		return out, nil
	}
	runtimeInput, err := monitor.ReadRuntime(prep.Runtime)
	if err != nil {
		return out, err
	}
	switch r.Action {
	case "status":
		s, err := monitor.OpenReadOnly(paths.State, runtimeInput)
		if err != nil {
			return out, err
		}
		defer s.Close()
		status := s.Status(time.Now().UTC())
		out.Monitor.Status = &status
		out.State = "inactive"
		if status.State.Active {
			out.State = "active"
			actual, e := inspectMonitorService(ctx, paths, prep)
			if e != nil {
				return out, e
			}
			if !actual.Active || !actual.Enabled {
				out.State = "needs_action"
				out.Code = "service_inactive"
				out.Next = "monitor activation is recorded but the service is inactive; inspect its journal and explicitly activate again"
			}
		}
		if prep.Phase == "uninstalled" {
			out.State = "uninstalled"
		}
		if prep.Phase == "uninstalling" {
			out.State = "uninstalling"
			out.Next = "repeat monitor-worker uninstall to finish the retained service removal"
		}
		if status.Stale {
			out.Code = "stale"
		}
		if prep.DesiredHash != r.DesiredHash {
			out.Code = "desired_changed"
		}
		return out, nil
	case "history":
		query := MonitorHistoryQuery{Since: "24h", Limit: 100}
		if r.Monitor != nil && r.Monitor.Query != nil {
			query = *r.Monitor.Query
		}
		duration, e := time.ParseDuration(query.Since)
		if e != nil || duration <= 0 || duration > 365*24*time.Hour {
			return out, fmt.Errorf("invalid monitoring history duration")
		}
		s, err := monitor.OpenReadOnly(paths.State, runtimeInput)
		if err != nil {
			return out, err
		}
		defer s.Close()
		h, err := s.OpenHistory(ctx, runtimeInput.Policy.History, true)
		if err != nil {
			return out, err
		}
		defer h.Close()
		out.Monitor.Samples, err = h.Query(ctx, query.Probe, time.Now().UTC().Add(-duration), query.Limit)
		out.State = "history"
		return out, err
	case "run":
		if err = verifyMonitorUnit(paths, prep); err != nil {
			return out, err
		}
		if err = monitor.Cycle(ctx, paths.State, runtimeInput, monitor.Collector{}); err != nil {
			return out, err
		}
		out.State = "observed"
		out.Next = "inspect status and history for actual probe results"
		return out, nil
	case "qualify":
		s, err := monitor.Open(paths.State, false, runtimeInput)
		if err != nil {
			return out, err
		}
		defer s.Close()
		if err = s.Qualify(runtimeInput, time.Now().UTC()); err != nil {
			return out, err
		}
		out.State = "qualified"
		out.Next = "activate monitoring explicitly after reviewing current probe results"
		return out, nil
	case "activate":
		if !r.Facts.Linger || !r.Facts.UserManager {
			return out, fmt.Errorf("monitor user manager and lingering required")
		}
		if err = verifyMonitorUnit(paths, prep); err != nil {
			return out, err
		}
		s, err := monitor.Open(paths.State, false, runtimeInput)
		if err != nil {
			return out, err
		}
		if s.State.QualifiedHash != runtimeInput.Hash() {
			s.Close()
			return out, fmt.Errorf("qualify the current monitor policy before activation")
		}
		if err = s.Qualify(runtimeInput, time.Now().UTC()); err != nil {
			s.Close()
			return out, err
		}
		s.Close()
		activate := func() error { return monitor.SetActive(paths.State, runtimeInput, true) }
		if runtimeInput.Gateway != nil {
			g := runtimeInput.Gateway
			req := install.ManagedProducerRequest{Root: g.Root, ManifestHash: g.ManifestHash, Producer: prep.Reservation.Producer, Generation: prep.Reservation.Generation, Route: g.Route}
			err = install.WithManagedProducer(ctx, req, func(session install.ManagedProducerSession) error {
				if err := session.Stage(); err != nil {
					return err
				}
				if err := session.Activate(); err != nil {
					return err
				}
				return activate()
			})
		} else {
			err = activate()
		}
		if err != nil {
			return out, err
		}
		if err = monitorManager(ctx, "enable", "--now", monitorUnitName); err != nil {
			return out, err
		}
		if state, e := inspectMonitorService(ctx, paths, prep); e != nil {
			return out, e
		} else if !state.Active || !state.Enabled {
			return out, fmt.Errorf("monitor activation is unconfirmed")
		}
		out.State = "active"
		out.Next = "monitoring is active; review status/history and your independent Pi heartbeat"
		return out, nil
	case "disable", "uninstall":
		if err = verifyMonitorUnit(paths, prep); err != nil {
			return out, err
		}
		if err = stopOwnedMonitor(ctx, paths, prep); err != nil {
			return out, err
		}
		if err = monitor.SetActive(paths.State, runtimeInput, false); err != nil {
			return out, err
		}
		out.State = "disabled"
		out.Next = "observations, incident identities, history and pending notifications are retained"
		if r.Action == "uninstall" {
			prep.Phase = "uninstalling"
			if err = d.WriteJSON("installation.json", prep, true); err != nil {
				return out, err
			}
			units, e := safefs.Open(paths.UnitDirectory)
			if e != nil {
				return out, e
			}
			defer units.Close()
			if err = unix.Unlinkat(int(units.File().Fd()), monitorUnitName, 0); err != nil {
				return out, err
			}
			if err = units.File().Sync(); err != nil {
				return out, err
			}
			if err = monitorManager(ctx, "daemon-reload"); err != nil {
				return out, err
			}
			prep.Phase = "uninstalled"
			if err = d.WriteJSON("installation.json", prep, true); err != nil {
				return out, err
			}
			out.State = "uninstalled"
			out.Next = "monitor service removed; retained restricted keys and state allow explicit reinstall or source key revocation"
		}
		return out, nil
	default:
		return out, fmt.Errorf("unsupported monitor lifecycle operation")
	}
}

func verifyMonitorUnit(paths ResolvedPaths, prep monitorPreparation) error {
	d, err := safefs.Open(paths.UnitDirectory)
	if err != nil {
		return err
	}
	defer d.Close()
	body, err := safefs.ReadFile(d, monitorUnitName, 32<<10)
	if err != nil {
		return err
	}
	if inputDigest(body) != prep.UnitHash {
		return fmt.Errorf("monitor service ownership changed")
	}
	return nil
}

func compileMonitorRuntime(ctx context.Context, r ControlRequest, paths ResolvedPaths) (monitor.Runtime, bool, error) {
	// Deep-copy maps: resolving target paths cannot mutate the desired pins.
	raw, _ := json.Marshal(r.Desired.Monitor)
	var policy config.MonitorDeclaration
	if err := json.Unmarshal(raw, &policy); err != nil {
		return monitor.Runtime{}, false, err
	}
	out := monitor.Runtime{Version: monitor.Version, HelperSHA256: r.HelperSHA256, Policy: policy, Remotes: map[string]monitor.Remote{}, HeaderHashes: map[string]string{}}
	for _, alias := range policy.Targets {
		remote, ok := r.Monitor.Remotes[alias]
		if !ok {
			return out, false, fmt.Errorf("missing restricted remote enrollment")
		}
		known := filepath.Join(paths.Config, "ssh", alias+"-"+inputDigest([]byte(remote.KnownHosts))+".known_hosts")
		if err := publishPrivateInput(known, []byte(remote.KnownHosts)); err != nil {
			return out, false, err
		}
		out.Remotes[alias] = monitor.Remote{Host: remote.Host, Port: remote.Port, User: remote.User, KeyFile: filepath.Join(paths.Config, "ssh", alias+".key"), KnownHostsFile: known, PolicyHash: remote.PolicyHash}
	}
	for name, p := range out.Policy.Probes {
		if p.HeadersInput != "" {
			body := r.Inputs["headers/"+name]
			if err := monitor.ValidateHeaders(body); err != nil {
				return out, false, err
			}
			path := filepath.Join(paths.Config, "headers", name+"-"+inputDigest(body)+".json")
			if err := publishPrivateInput(path, body); err != nil {
				return out, false, err
			}
			p.HeadersInput = ""
			p.HeadersFile = path
		}
		if p.HeadersFile != "" {
			v, err := ResolveTargetPath(p.HeadersFile, r.Facts.Home)
			if err != nil {
				return out, false, err
			}
			p.HeadersFile = v
			body, err := ReadCredentialInput(v)
			if err != nil {
				return out, false, err
			}
			if err = monitor.ValidateHeaders(body); err != nil {
				return out, false, err
			}
			out.HeaderHashes[name] = inputDigest(body)
		}
		if p.Path != "" && p.Path != "/" {
			v, err := ResolveTargetPath(p.Path, r.Monitor.Remotes[p.Server].Home)
			if err != nil {
				return out, false, err
			}
			p.Path = v
		}
		out.Policy.Probes[name] = p
	}
	if policy.HeartbeatURLFile != "" {
		v, err := ResolveTargetPath(policy.HeartbeatURLFile, r.Facts.Home)
		if err != nil {
			return out, false, err
		}
		out.Policy.HeartbeatURLFile = v
	}
	if config.WorkerEnabled(policy.Notifications.Enabled) {
		if r.Desired.Notification == nil || policy.Notifications.Worker != r.Server {
			return out, false, fmt.Errorf("monitor requires its declared same-host gateway")
		}
		gp, err := ResolvePaths("notification-worker", r.Desired.Notification.Paths, r.Facts)
		if err != nil {
			return out, false, err
		}
		observed, err := install.InspectInstallation(ctx, gp.Installation)
		if err != nil {
			return out, false, err
		}
		if observed.Phase != "complete" || observed.Unbound || observed.Manifest.Mode != "delivery" {
			return out, false, nil
		}
		out.Gateway = &monitor.Gateway{Root: gp.Installation, ManifestHash: protocol.Hash(observed.Manifest), Identity: observed.Manifest.Identity, Socket: observed.Manifest.Paths.Socket, Route: policy.Notifications.Route}
	}
	return out, true, out.Validate()
}
