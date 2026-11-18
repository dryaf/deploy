// Package monitor owns server observations, incident decisions and a durable
// outbox. Provider credentials and delivery uncertainty belong to the gateway.
package monitor

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/safefs"
)

const Version = 1

type Remote struct {
	Host           string `json:"host"`
	Port           int    `json:"port"`
	User           string `json:"user"`
	KeyFile        string `json:"key_file"`
	KnownHostsFile string `json:"known_hosts_file"`
	PolicyHash     string `json:"policy_hash"`
}

type Gateway struct {
	Root         string            `json:"root"`
	ManifestHash string            `json:"manifest_hash"`
	Socket       string            `json:"socket"`
	Identity     protocol.Identity `json:"identity"`
	Route        string            `json:"route"`
}

type Runtime struct {
	Version      int                       `json:"version"`
	HelperSHA256 string                    `json:"helper_sha256"`
	Policy       config.MonitorDeclaration `json:"policy"`
	Remotes      map[string]Remote         `json:"remotes"`
	Gateway      *Gateway                  `json:"gateway,omitempty"`
	HeaderHashes map[string]string         `json:"header_hashes,omitempty"`
}

func (r Runtime) Hash() string { return protocol.Hash(r) }

func (r Runtime) Validate() error {
	if r.Version != Version || !safefs.DigestPattern.MatchString(r.HelperSHA256) {
		return fmt.Errorf("unsupported monitor runtime version")
	}
	// Normalization mutates nested maps. Validate an independent copy so
	// inspection cannot change a policy another collector is currently reading,
	// or turn an unnormalized runtime into an apparently valid one in place.
	raw, err := json.Marshal(r.Policy)
	if err != nil {
		return err
	}
	var p config.MonitorDeclaration
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	if err := config.NormalizeMonitor(&p); err != nil {
		return err
	}
	if protocol.Hash(p) != protocol.Hash(r.Policy) {
		return fmt.Errorf("monitor runtime must contain normalized policy")
	}
	if len(p.Targets)+len(p.Probes) == 0 && !config.WorkerEnabled(p.Local) {
		return fmt.Errorf("declare monitoring targets or probes")
	}
	if len(r.Remotes) != len(p.Targets) {
		return fmt.Errorf("monitor remote set differs from targets")
	}
	for _, name := range p.Targets {
		remote, ok := r.Remotes[name]
		if !ok || remote.Host == "" || strings.HasPrefix(remote.Host, "-") || strings.ContainsAny(remote.Host, "\x00\r\n \t/@") || remote.Port < 1 || remote.Port > 65535 || !config.UserPattern.MatchString(remote.User) || !config.WorkerAbsolutePath(remote.KeyFile) || !config.WorkerAbsolutePath(remote.KnownHostsFile) || !safefs.DigestPattern.MatchString(remote.PolicyHash) {
			return fmt.Errorf("invalid monitor target enrollment: %s", name)
		}
	}
	for _, probe := range p.Probes {
		if probe.HeadersInput != "" || strings.HasPrefix(probe.HeadersFile, "~/") || strings.HasPrefix(probe.Path, "~/") {
			return fmt.Errorf("monitor runtime contains unresolved paths or local inputs")
		}
	}
	for name, probe := range p.Probes {
		digest, present := r.HeaderHashes[name]
		if (probe.HeadersFile != "") != present || present && !safefs.DigestPattern.MatchString(digest) {
			return fmt.Errorf("HTTP header input must have an exact content pin")
		}
	}
	for name := range r.HeaderHashes {
		if _, ok := p.Probes[name]; !ok {
			return fmt.Errorf("unknown HTTP header input pin")
		}
	}
	if p.HeartbeatURLFile != "" && !filepath.IsAbs(p.HeartbeatURLFile) {
		return fmt.Errorf("unresolved heartbeat input")
	}
	if config.WorkerEnabled(p.Notifications.Enabled) {
		g := r.Gateway
		if g == nil || !g.Identity.Valid() || !config.WorkerAbsolutePath(g.Root) || !config.WorkerAbsolutePath(g.Socket) || !safefs.DigestPattern.MatchString(g.ManifestHash) || g.Route != p.Notifications.Route {
			return fmt.Errorf("monitor requires a pinned notification gateway")
		}
	} else if r.Gateway != nil {
		return fmt.Errorf("undeclared monitor gateway")
	}
	return nil
}

type Observation struct {
	ConfigRevision string             `json:"config_revision,omitempty"`
	Key            string             `json:"key"`
	At             time.Time          `json:"at"`
	OK             bool               `json:"ok"`
	Reason         string             `json:"reason"`
	Values         map[string]float64 `json:"values,omitempty"`
	BootID         string             `json:"boot_id,omitempty"`
	CPUTotal       uint64             `json:"cpu_total,omitempty"`
	CPUIdle        uint64             `json:"cpu_idle,omitempty"`
}

func (o Observation) Validate() error {
	if o.ConfigRevision != "" && !safefs.DigestPattern.MatchString(o.ConfigRevision) {
		return fmt.Errorf("invalid observation configuration revision")
	}
	if !protocol.ValidToken(o.Key) || o.At.IsZero() || len(o.Values) > 8 || len(o.BootID) > 64 {
		return fmt.Errorf("invalid monitor observation")
	}
	for name, v := range o.Values {
		if !config.ValidInventoryName(name) || math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 1e18 {
			return fmt.Errorf("invalid observation metric")
		}
	}
	// Probe output never includes a URL, remote command output or private input.
	switch o.Reason {
	case "ok", "unreachable", "timeout", "http_status", "missing", "not_running", "unhealthy", "invalid_response", "permission", "warming_up":
	default:
		return fmt.Errorf("invalid observation reason")
	}
	return nil
}

type subjectSpec struct {
	Key, Probe, Series string
	Rule               *config.MonitorThreshold
}

func subjects(p config.MonitorDeclaration) []subjectSpec {
	var out []subjectSpec
	add := func(key string, rules map[string]config.MonitorThreshold) {
		out = append(out, subjectSpec{Key: key, Probe: key})
		for series, rule := range rules {
			v := rule
			out = append(out, subjectSpec{Key: key + "/" + series, Probe: key, Series: series, Rule: &v})
		}
	}
	for _, name := range p.Targets {
		add("host/"+name, p.HostThresholds)
	}
	if config.WorkerEnabled(p.Local) {
		add("local/host", p.HostThresholds)
	}
	for name, probe := range p.Probes {
		add("probe/"+name, probe.Thresholds)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}
