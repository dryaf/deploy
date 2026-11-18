package workerctl

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dryaf/deploy/internal/backup"
	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/monitor"
	"github.com/dryaf/deploy/internal/safefs"
	"golang.org/x/crypto/ssh"
)

type MonitorControlInput struct {
	GrantID     string                        `json:"grant_id,omitempty"`
	Revocation  *monitorRevocation            `json:"revocation,omitempty"`
	Query       *MonitorHistoryQuery          `json:"query,omitempty"`
	Policy      *monitor.AgentPolicy          `json:"policy,omitempty"`
	Reservation *monitor.Reservation          `json:"reservation,omitempty"`
	PublicKey   string                        `json:"public_key,omitempty"`
	Remotes     map[string]MonitorRemoteInput `json:"remotes,omitempty"`
}
type MonitorHistoryQuery struct {
	Probe string `json:"probe,omitempty"`
	Since string `json:"since"`
	Limit int    `json:"limit"`
}
type MonitorRemoteInput struct {
	Host       string `json:"host"`
	User       string `json:"user"`
	Home       string `json:"home"`
	KnownHosts string `json:"known_hosts"`
	Port       int    `json:"port"`
	PolicyHash string `json:"policy_hash"`
}
type MonitorControlOutput struct {
	KeyGrants   map[string]string     `json:"key_grants,omitempty"`
	Revocation  *monitorRevocation    `json:"revocation,omitempty"`
	Reservation monitor.Reservation   `json:"reservation"`
	PublicKeys  map[string]string     `json:"public_keys,omitempty"`
	PolicyHash  string                `json:"policy_hash,omitempty"`
	Status      *monitor.Status       `json:"status,omitempty"`
	Samples     []monitor.Observation `json:"samples,omitempty"`
}
type monitorPreparation struct {
	Version         int                 `json:"version"`
	DesiredHash     string              `json:"desired_hash"`
	UID             int                 `json:"uid"`
	Home            string              `json:"home"`
	Paths           ResolvedPaths       `json:"paths"`
	Reservation     monitor.Reservation `json:"reservation"`
	PublicKeys      map[string]string   `json:"public_keys"`
	KeyGrants       map[string]string   `json:"key_grants,omitempty"`
	Revocations     map[string]string   `json:"revocations,omitempty"`
	HelperHash      string              `json:"helper_hash"`
	Runtime         string              `json:"runtime,omitempty"`
	PriorRuntime    string              `json:"prior_runtime,omitempty"`
	PriorHelperHash string              `json:"prior_helper_hash,omitempty"`
	PriorUnitHash   string              `json:"prior_unit_hash,omitempty"`
	UnitHash        string              `json:"unit_hash,omitempty"`
	Phase           string              `json:"phase"`
}

func (c CLI) runMonitor(ctx context.Context, args []string, options Options) error {
	if len(args) == 0 || len(args) == 1 && (args[0] == "help" || args[0] == "--help") {
		_, err := fmt.Fprintln(c.Out, "deploy monitor-worker [apply|plan|status|resume|run|history|qualify|activate|disable|uninstall] SERVER [--json] [--dry-run]\nDeclare monitor_worker.targets: [app1, app2] on the Pi; HTTP probes are optional. Remote access uses separate read-only forced-command keys.")
		return err
	}
	// Keep monitoring operations independent of specialist backup/notification
	// legacy grammars, while retaining their common inventory/output options.
	parseArgs := append([]string(nil), args...)
	query := MonitorHistoryQuery{Since: "24h", Limit: 100}
	var filtered []string
	for i := 0; i < len(parseArgs); i++ {
		arg := parseArgs[i]
		if arg == "--probe" || arg == "--since" || arg == "--limit" {
			if len(args) == 0 || args[0] != "history" || i+1 >= len(parseArgs) {
				return fmt.Errorf("history query options require a value and the history operation")
			}
			i++
			value := parseArgs[i]
			switch arg {
			case "--probe":
				query.Probe = value
			case "--since":
				query.Since = value
			case "--limit":
				n, e := strconv.Atoi(value)
				if e != nil {
					return fmt.Errorf("history limit must be 1..1000")
				}
				query.Limit = n
			}
			continue
		}
		filtered = append(filtered, arg)
	}
	parseArgs = filtered
	operation := "apply"
	if len(parseArgs) > 0 {
		switch parseArgs[0] {
		case "history", "disable":
			operation = parseArgs[0]
			parseArgs[0] = "status"
		}
	}
	v, err := Parse(parseArgs, options)
	if err != nil {
		return err
	}
	if operation == "apply" {
		operation = v.Operation
	}
	v.Operation = operation
	if operation == "history" {
		duration, e := time.ParseDuration(query.Since)
		if e != nil || duration <= 0 || duration > 365*24*time.Hour || query.Limit < 1 || query.Limit > 1000 {
			return fmt.Errorf("history requires since up to 365 days and limit 1..1000")
		}
	}
	switch operation {
	case "apply", "resume", "plan", "status", "configure", "run", "history", "qualify", "activate", "disable", "uninstall":
	default:
		return fmt.Errorf("unsupported monitoring operation")
	}
	inv, err := config.ReadInventory(v.Options.Inventory)
	if err != nil {
		return err
	}
	server, ok := inv.Servers[v.Server]
	if inv.Version != 3 || !ok || server.Desired == nil || server.Desired.Monitor == nil {
		return fmt.Errorf("declare monitor_worker on a version-3 server")
	}
	d := *server.Desired
	m := d.Monitor
	if c.Out == nil {
		c.Out = io.Discard
	}
	if c.Err == nil {
		c.Err = io.Discard
	}
	if v.Options.DryRun {
		return json.NewEncoder(c.Out).Encode(struct {
			Version                   int `json:"version"`
			Server, Worker, Operation string
			Targets                   []string
			ProbeCount                int
			Actions                   []string
		}{1, v.Server, "monitor-worker", operation, m.Targets, len(m.Probes), []string{"reserve independent monitor identity and restricted SSH keys", "enroll only declared read-only source operations", "enroll real notification consumer alongside backup", "install inactive monitor service", "collect actual observations, qualify and explicitly activate"}})
	}
	if operation == "configure" {
		return c.configure(ctx, "monitor-worker", v, inv)
	}
	if c.Inspector == nil {
		c.Inspector = SSHInspector{}
	}
	if c.Controller == nil {
		c.Controller = SSHController{}
	}
	privateInputs := map[string][]byte{}
	if (operation == "apply" || operation == "resume") && config.WorkerEnabled(m.Enabled) {
		for name, p := range m.Probes {
			if p.HeadersInput != "" {
				body, e := ReadCredentialInput(p.HeadersInput)
				if e != nil {
					return e
				}
				if e = monitor.ValidateHeaders(body); e != nil {
					return e
				}
				privateInputs["headers/"+name] = body
			}
		}
	}
	facts, err := c.Inspector.Inspect(ctx, server)
	if err != nil {
		return err
	}
	catalog := v.Options.Catalog
	if catalog == "" {
		catalog = DefaultCatalog()
	}
	a, err := ResolveArtifacts(m.Artifacts, facts.Arch, catalog)
	if err != nil {
		return err
	}
	hash, _ := d.Fingerprint()
	workerHelper := a.Helper
	request := ControlRequest{Version: 1, Worker: "monitor-worker", Server: v.Server, Action: operation, Facts: facts, Desired: d, DesiredHash: hash, Inputs: privateInputs}
	if operation == "history" {
		request.Monitor = &MonitorControlInput{Query: &query}
	}
	apply := func(req ControlRequest) (ControlResult, error) { return c.Controller.Apply(ctx, server, a.Helper, req) }
	printResult := func(r ControlResult) error {
		if v.Options.JSON {
			return json.NewEncoder(c.Out).Encode(r)
		}
		if r.Monitor != nil && r.State == "history" {
			for _, sample := range r.Monitor.Samples {
				fmt.Fprintf(c.Out, "%s  %s  %s", sample.At.Format(time.RFC3339), sample.Key, sample.Reason)
				keys := make([]string, 0, len(sample.Values))
				for key := range sample.Values {
					keys = append(keys, key)
				}
				slices.Sort(keys)
				for _, key := range keys {
					fmt.Fprintf(c.Out, "  %s=%.2f", key, sample.Values[key])
				}
				fmt.Fprintln(c.Out)
			}
			return nil
		}
		if r.Monitor != nil && r.Monitor.Status != nil {
			status := r.Monitor.Status
			fmt.Fprintf(c.Out, "Monitoring on %s: %s; last cycle %s; pending batches %d\n", v.Server, r.State, status.State.LastCycle.Format(time.RFC3339), status.PendingBatches)
			for _, key := range sortedMonitorSubjects(status.Subjects) {
				s := status.Subjects[key]
				fmt.Fprintf(c.Out, "  %s: %s (%s)\n", key, s.Condition, s.Reason)
			}
			for _, problem := range []string{status.State.HistoryError, status.State.DeliveryError, status.State.HeartbeatError} {
				if problem != "" {
					fmt.Fprintf(c.Out, "  Attention: %s\n", problem)
				}
			}
		}
		return printControlResult(c.Out, v.Server, "monitor-worker", r)
	}
	if operation == "uninstall" {
		return c.uninstallMonitor(ctx, v, inv, facts, a.Helper, request)
	}
	if operation != "apply" && operation != "resume" {
		result, e := apply(request)
		if e != nil {
			return e
		}
		return printResult(result)
	}
	if !config.WorkerEnabled(m.Enabled) {
		request.Action = "disable"
		result, e := apply(request)
		if e != nil {
			return e
		}
		return printResult(result)
	}
	if len(m.Targets)+len(m.Probes) == 0 && !config.WorkerEnabled(m.Local) {
		return fmt.Errorf("declare monitoring targets or probes")
	}
	if !facts.UserManager || !facts.Linger {
		return fmt.Errorf("monitoring requires a systemd user manager and lingering on the worker")
	}
	for _, tool := range []string{"ssh", "systemctl", "busctl"} {
		if !facts.Tools[tool] {
			return fmt.Errorf("monitoring requires %s on the worker", tool)
		}
	}
	// Inspect and verify every target/helper/host key before mutation.
	type source struct {
		config   config.ServerConfig
		facts    TargetFacts
		artifact Artifact
		policy   monitor.AgentPolicy
		known    string
	}
	sources := map[string]source{}
	trust := c.SourceTrust
	if trust == nil {
		trust = backup.VerifiedSetupKnownHosts
	}
	for _, alias := range m.Targets {
		s := inv.Servers[alias]
		f, e := c.Inspector.Inspect(ctx, s)
		if e != nil {
			return e
		}
		art, e := ResolveArtifacts(m.Artifacts, f.Arch, catalog)
		if e != nil {
			return e
		}
		if e = VerifyArtifact(art.Helper, f.Arch, true); e != nil {
			return e
		}
		known, e := trust(ctx, s)
		if e != nil {
			return e
		}
		policy := monitor.AgentPolicy{Version: monitor.Version, Target: alias, ConfigHome: f.ConfigHome, DataHome: f.DataHome, Probes: map[string]config.MonitorProbe{}}
		for name, p := range m.Probes {
			if p.Server == alias {
				if p.Path != "" && p.Path != "/" {
					p.Path, e = ResolveTargetPath(p.Path, f.Home)
					if e != nil {
						return e
					}
				}
				policy.Probes[name] = p
			}
		}
		if e = policy.Validate(); e != nil {
			return e
		}
		sources[alias] = source{s, f, art.Helper, policy, known}
	}
	request.Action = "prepare"
	prepared, err := apply(request)
	if err != nil {
		return err
	}
	if prepared.Monitor == nil {
		return fmt.Errorf("monitor reservation missing from response")
	}
	// A target removed by a policy update keeps its inventory alias until its
	// old restricted key has been revoked. No key is silently orphaned.
	for alias, public := range prepared.Monitor.PublicKeys {
		if _, keep := sources[alias]; keep {
			continue
		}
		s, ok := inv.Servers[alias]
		if !ok {
			return fmt.Errorf("retain source alias %s until monitoring access has been revoked", alias)
		}
		f, e := c.Inspector.Inspect(ctx, s)
		if e != nil {
			return e
		}
		a, e := ResolveArtifacts(m.Artifacts, f.Arch, catalog)
		if e != nil {
			return e
		}
		policy := monitor.AgentPolicy{Version: monitor.Version, Target: alias}
		revoke := ControlRequest{Version: 1, Worker: "monitor-agent", Server: alias, Action: "revoke", Facts: f, DesiredHash: hash, Monitor: &MonitorControlInput{Policy: &policy, Reservation: &prepared.Monitor.Reservation, PublicKey: public, GrantID: prepared.Monitor.KeyGrants[alias]}}
		receipt, e := c.Controller.Apply(ctx, s, a.Helper, revoke)
		if e != nil {
			return e
		}
		if e = c.completeMonitorRevocation(ctx, server, workerHelper, request, receipt); e != nil {
			return e
		}
	}
	remotes := map[string]MonitorRemoteInput{}
	for alias, s := range sources {
		pub := prepared.Monitor.PublicKeys[alias]
		if pub == "" {
			return fmt.Errorf("monitor target key missing")
		}
		sourceRequest := ControlRequest{Version: 1, Worker: "monitor-agent", Server: alias, Action: "apply", Facts: s.facts, DesiredHash: hash, Monitor: &MonitorControlInput{Policy: &s.policy, Reservation: &prepared.Monitor.Reservation, PublicKey: pub, GrantID: prepared.Monitor.KeyGrants[alias]}}
		result, e := c.Controller.Apply(ctx, s.config, s.artifact, sourceRequest)
		if e != nil {
			return e
		}
		if result.Monitor == nil || result.Monitor.PolicyHash != s.policy.Hash() {
			return fmt.Errorf("source observation policy receipt differs")
		}
		port := s.config.SSHPort
		if port == 0 {
			port = 22
		}
		remotes[alias] = MonitorRemoteInput{Host: s.config.Host, User: s.config.User, Home: s.facts.Home, Port: port, KnownHosts: s.known, PolicyHash: s.policy.Hash()}
	}
	// The monitor reservation exists before backup's reservation/enrollment.
	// Bootstrap cannot accidentally freeze an incomplete consumer set.
	if config.WorkerEnabled(m.Notifications.Enabled) {
		child := c
		child.Out = c.Err
		kind := "notification-worker"
		if d.Backup != nil && config.WorkerEnabled(d.Backup.Enabled) && d.Backup.Notifications.Worker == v.Server {
			kind = "backup-worker"
		}
		if err = child.Run(ctx, kind, []string{"apply", v.Server}, v.Options); err != nil {
			return fmt.Errorf("apply %s dependency: %w", kind, err)
		}
	}
	request.Action = "apply"
	request.Monitor = &MonitorControlInput{Remotes: remotes}
	// Private local inputs travel through stdin; generated paths are resolved
	// on the target and never printed in the operator result.
	result, err := apply(request)
	if err != nil {
		return err
	}
	return printResult(result)
}

func sortedMonitorSubjects(m map[string]monitor.SubjectState) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func applyMonitorControl(ctx context.Context, r ControlRequest) (ControlResult, error) {
	out := ControlResult{Version: 1}
	if r.Version != 1 || !config.ValidInventoryName(r.Server) || !validDigest(r.HelperSHA256) || !validDigest(r.DesiredHash) || r.SignalSHA256 != "" || r.InteractiveLink || r.Observation != nil || r.DesiredScope != 0 || r.NativeRelink != nil || r.SignalReview != "" || r.DiagnosticProvider != "" || len(r.SourceTargets) > 0 || r.LEDSHA256 != "" {
		return out, fmt.Errorf("invalid monitor control request")
	}
	u, err := user.Current()
	if err != nil {
		return out, err
	}
	uid, _ := strconv.Atoi(u.Uid)
	if uid <= 0 || uid != os.Getuid() || uid != r.Facts.UID || u.Username != r.Facts.User || u.HomeDir != r.Facts.Home || runtime.GOOS != r.Facts.OS || runtime.GOARCH != r.Facts.Arch {
		return out, fmt.Errorf("monitor target identity changed")
	}
	for name, value := range map[string]string{"XDG_CONFIG_HOME": r.Facts.ConfigHome, "XDG_STATE_HOME": r.Facts.StateHome, "XDG_DATA_HOME": r.Facts.DataHome} {
		if os.Getenv(name) != value {
			return out, fmt.Errorf("monitor target XDG paths changed")
		}
	}
	executable, err := os.Executable()
	if err != nil {
		return out, err
	}
	if err = VerifyArtifact(Artifact{File: executable, SHA256: r.HelperSHA256}, r.Facts.Arch, true); err != nil {
		return out, err
	}
	if r.Worker == "monitor-agent" {
		return applyMonitorAgent(ctx, r, executable)
	}
	if r.Desired.Monitor == nil {
		return out, fmt.Errorf("monitor declaration missing")
	}
	hash, _ := r.Desired.Fingerprint()
	if hash != r.DesiredHash {
		return out, fmt.Errorf("monitor desired policy changed")
	}
	paths, err := ResolvePaths("monitor-worker", r.Desired.Monitor.Paths, r.Facts)
	if err != nil {
		return out, err
	}
	if err = validateMonitorLayout(r, paths); err != nil {
		return out, err
	}
	if r.Action == "prepare" {
		reserved, err := monitor.Reserve(paths.State)
		if err != nil {
			return out, err
		}
		dir, err := safefs.EnsureOwnedDirectory(paths.Control)
		if err != nil {
			return out, err
		}
		defer dir.Close()
		lease, err := dir.Lock("operation.lock", true, true)
		if err != nil {
			return out, err
		}
		defer lease.Close()
		var prep monitorPreparation
		if err = dir.ReadJSON("installation.json", &prep); err == nil {
			if prep.UID != uid || prep.Home != r.Facts.Home || prep.Reservation != reserved || protocolHashPaths(prep.Paths) != protocolHashPaths(paths) {
				return out, fmt.Errorf("monitor installation pins changed; review policy update")
			}
			if err = inspectMonitorRevocations(dir, prep); err != nil {
				return out, err
			}
			if prep.DesiredHash != hash || prep.HelperHash != r.HelperSHA256 {
				if prep.Runtime != "" {
					if err = verifyMonitorUnit(paths, prep); err != nil {
						return out, err
					}
					if err = stopOwnedMonitor(ctx, paths, prep); err != nil {
						return out, err
					}
					oldRuntime, e := monitor.ReadRuntime(prep.Runtime)
					if e != nil {
						return out, e
					}
					if e = monitor.SetActive(paths.State, oldRuntime, false); e != nil {
						return out, e
					}
					prep.PriorRuntime, prep.PriorUnitHash, prep.PriorHelperHash = prep.Runtime, prep.UnitHash, prep.HelperHash
				}
				prep.DesiredHash, prep.HelperHash, prep.Phase = hash, r.HelperSHA256, "prepared"
			}
		} else if os.IsNotExist(err) {
			prep = monitorPreparation{Version: 1, DesiredHash: hash, UID: uid, Home: r.Facts.Home, Paths: paths, Reservation: reserved, HelperHash: r.HelperSHA256, PublicKeys: map[string]string{}, Phase: "prepared"}
		} else {
			return out, err
		}
		if prep.KeyGrants == nil {
			prep.KeyGrants = map[string]string{}
		}
		for _, alias := range r.Desired.Monitor.Targets {
			pub, e := ensureMonitorKey(paths, alias, prep.PublicKeys[alias])
			if e != nil {
				return out, e
			}
			if old := prep.PublicKeys[alias]; old != "" && old != pub {
				return out, fmt.Errorf("monitor key changed")
			}
			if prep.PublicKeys[alias] == "" {
				grant, e := safefs.NewID("n")
				if e != nil {
					return out, e
				}
				prep.KeyGrants[alias] = grant
			}
			prep.PublicKeys[alias] = pub
		}
		if err = dir.WriteJSON("installation.json", prep, true); err != nil {
			return out, err
		}
		out.State, out.Code = "reserved", "ok"
		out.Monitor = &MonitorControlOutput{Reservation: reserved, PublicKeys: prep.PublicKeys, KeyGrants: prep.KeyGrants}
		return out, nil
	}
	return operateMonitorInstallation(ctx, r, paths, executable)
}

func ensureMonitorKey(paths ResolvedPaths, alias, expected string) (string, error) {
	d, err := safefs.EnsureOwnedDirectory(filepath.Join(paths.Config, "ssh"))
	if err != nil {
		return "", err
	}
	defer d.Close()
	name := alias + ".key"
	raw, err := safefs.ReadFile(d, name, 16<<10)
	if os.IsNotExist(err) {
		if expected != "" {
			return "", fmt.Errorf("monitor private key is missing; explicit source key recovery required")
		}
		_, key, e := ed25519.GenerateKey(rand.Reader)
		if e != nil {
			return "", e
		}
		block, e := ssh.MarshalPrivateKey(key, "deploy monitor")
		if e != nil {
			return "", e
		}
		raw = pem.EncodeToMemory(block)
		if e = publishPrivateInput(filepath.Join(paths.Config, "ssh", name), raw); e != nil {
			return "", e
		}
	} else if err != nil {
		return "", err
	}
	signer, err := ssh.ParsePrivateKey(raw)
	if err != nil {
		return "", fmt.Errorf("monitor private key invalid")
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))), nil
}

func protocolHashPaths(p ResolvedPaths) string { raw, _ := json.Marshal(p); return inputDigest(raw) }
