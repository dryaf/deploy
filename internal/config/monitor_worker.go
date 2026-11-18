package config

import (
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"
)

// MonitorDeclaration contains operator policy. Producer/agent identities and
// messenger credentials are reserved by their owning lifecycle components.
type MonitorDeclaration struct {
	Enabled          *bool                       `yaml:"enabled,omitempty" json:"enabled"`
	Local            *bool                       `yaml:"local,omitempty" json:"local"`
	Targets          []string                    `yaml:"targets,omitempty" json:"targets"`
	Probes           map[string]MonitorProbe     `yaml:"probes,omitempty" json:"probes"`
	Interval         string                      `yaml:"interval,omitempty" json:"interval"`
	Timeout          string                      `yaml:"timeout,omitempty" json:"timeout"`
	StaleAfter       string                      `yaml:"stale_after,omitempty" json:"stale_after"`
	RepeatAfter      string                      `yaml:"repeat_after,omitempty" json:"repeat_after"`
	Concurrency      int                         `yaml:"concurrency,omitempty" json:"concurrency"`
	FailureCount     int                         `yaml:"failure_count,omitempty" json:"failure_count"`
	RecoveryCount    int                         `yaml:"recovery_count,omitempty" json:"recovery_count"`
	History          MonitorHistory              `yaml:"history,omitempty" json:"history"`
	HostThresholds   map[string]MonitorThreshold `yaml:"host_thresholds,omitempty" json:"host_thresholds"`
	Notifications    MonitorNotifications        `yaml:"notifications,omitempty" json:"notifications"`
	HeartbeatURLFile string                      `yaml:"heartbeat_url_file,omitempty" json:"heartbeat_url_file,omitempty"`
	Paths            WorkerPaths                 `yaml:"paths,omitempty" json:"paths"`
	Artifacts        WorkerArtifacts             `yaml:"artifacts,omitempty" json:"artifacts"`
}

type MonitorHistory struct {
	Retention        string `yaml:"retention,omitempty" json:"retention"`
	MaxSamples       int    `yaml:"max_samples,omitempty" json:"max_samples"`
	MaxDatabaseBytes int64  `yaml:"max_database_bytes,omitempty" json:"max_database_bytes"`
	MinFreeBytes     int64  `yaml:"min_free_bytes,omitempty" json:"min_free_bytes"`
}

type MonitorNotifications struct {
	Enabled *bool  `yaml:"enabled,omitempty" json:"enabled"`
	Worker  string `yaml:"worker,omitempty" json:"worker,omitempty"`
	Route   string `yaml:"route,omitempty" json:"route"`
}

type MonitorProbe struct {
	Kind         string                      `yaml:"kind" json:"kind"`
	Server       string                      `yaml:"server,omitempty" json:"server,omitempty"`
	URL          string                      `yaml:"url,omitempty" json:"url,omitempty"`
	Method       string                      `yaml:"method,omitempty" json:"method,omitempty"`
	StatusMin    int                         `yaml:"status_min,omitempty" json:"status_min,omitempty"`
	StatusMax    int                         `yaml:"status_max,omitempty" json:"status_max,omitempty"`
	HeadersFile  string                      `yaml:"headers_file,omitempty" json:"headers_file,omitempty"`
	HeadersInput string                      `yaml:"headers_input,omitempty" json:"headers_input,omitempty"`
	Path         string                      `yaml:"path,omitempty" json:"path,omitempty"`
	Unit         string                      `yaml:"unit,omitempty" json:"unit,omitempty"`
	Container    string                      `yaml:"container,omitempty" json:"container,omitempty"`
	Thresholds   map[string]MonitorThreshold `yaml:"thresholds,omitempty" json:"thresholds,omitempty"`
}

type MonitorThreshold struct {
	Above         *float64 `yaml:"above,omitempty" json:"above,omitempty"`
	Below         *float64 `yaml:"below,omitempty" json:"below,omitempty"`
	RecoverBelow  *float64 `yaml:"recover_below,omitempty" json:"recover_below,omitempty"`
	RecoverAbove  *float64 `yaml:"recover_above,omitempty" json:"recover_above,omitempty"`
	BreachCount   int      `yaml:"breach_count,omitempty" json:"breach_count"`
	RecoveryCount int      `yaml:"recovery_count,omitempty" json:"recovery_count"`
	Severity      string   `yaml:"severity,omitempty" json:"severity"`
}

func normalizeMonitor(file string, m *MonitorDeclaration) error {
	fail := func(message string) error { return fmt.Errorf("monitor_worker: %s", message) }
	if m.Enabled == nil {
		yes := true
		m.Enabled = &yes
	}
	if m.Local == nil {
		yes := true
		m.Local = &yes
	}
	if m.Interval == "" {
		m.Interval = "60s"
	}
	interval, err := PositiveWorkerDuration(m.Interval, 24*time.Hour)
	if err != nil || interval < 5*time.Second {
		return fail("interval must be between 5s and 24h")
	}
	if m.Timeout == "" {
		m.Timeout = "5s"
	}
	timeout, err := PositiveWorkerDuration(m.Timeout, time.Minute)
	if err != nil || timeout >= interval {
		return fail("timeout must be positive, at most 1m and shorter than interval")
	}
	if m.StaleAfter == "" {
		m.StaleAfter = (3 * interval).String()
	}
	stale, err := PositiveWorkerDuration(m.StaleAfter, 7*24*time.Hour)
	if err != nil || stale <= interval+timeout {
		return fail("stale_after must cover the interval plus timeout")
	}
	if m.RepeatAfter == "" {
		m.RepeatAfter = "6h"
	}
	if _, err := PositiveWorkerDuration(m.RepeatAfter, 30*24*time.Hour); err != nil {
		return fail("invalid repeat_after")
	}
	if m.Concurrency == 0 {
		m.Concurrency = 4
	}
	if m.Concurrency < 1 || m.Concurrency > 16 {
		return fail("concurrency must be 1..16")
	}
	if m.FailureCount == 0 {
		m.FailureCount = 3
	}
	if m.RecoveryCount == 0 {
		m.RecoveryCount = 2
	}
	if m.FailureCount < 1 || m.FailureCount > 100 || m.RecoveryCount < 1 || m.RecoveryCount > 100 {
		return fail("failure_count and recovery_count must be 1..100")
	}
	if m.History.Retention == "" {
		m.History.Retention = "168h"
	}
	if _, err := PositiveWorkerDuration(m.History.Retention, 365*24*time.Hour); err != nil {
		return fail("invalid history.retention")
	}
	if m.History.MaxSamples == 0 {
		m.History.MaxSamples = 100000
	}
	if m.History.MaxDatabaseBytes == 0 {
		m.History.MaxDatabaseBytes = 64 << 20
	}
	if m.History.MinFreeBytes == 0 {
		m.History.MinFreeBytes = 128 << 20
	}
	if m.History.MaxSamples < 100 || m.History.MaxSamples > 10000000 || m.History.MaxDatabaseBytes < 4<<20 || m.History.MaxDatabaseBytes > 1<<30 || m.History.MinFreeBytes < 0 {
		return fail("invalid history storage limits")
	}
	if len(m.Targets) > 20 || len(m.Probes) > 64 {
		return fail("target/probe count exceeds the bounded 128-subject budget")
	}
	seen := map[string]bool{}
	for _, name := range m.Targets {
		if !ValidInventoryName(name) || seen[name] {
			return fail("targets must be distinct server aliases")
		}
		seen[name] = true
	}
	slices.Sort(m.Targets)
	if m.HostThresholds == nil {
		a, b, c, d, e, f := 90.0, 80.0, 90.0, 85.0, 90.0, 85.0
		m.HostThresholds = map[string]MonitorThreshold{"cpu_percent": {Above: &a, RecoverBelow: &b}, "memory_percent": {Above: &c, RecoverBelow: &d}, "disk_percent": {Above: &e, RecoverBelow: &f}}
	}
	for name, rule := range m.HostThresholds {
		if name != "cpu_percent" && name != "memory_percent" && name != "disk_percent" {
			return fail("unsupported host threshold series")
		}
		if err := normalizeMonitorThreshold(&rule, m.FailureCount, m.RecoveryCount); err != nil {
			return fail(err.Error())
		}
		m.HostThresholds[name] = rule
	}
	for name, p := range m.Probes {
		if len(p.Path) > 4096 || len(p.Unit) > 256 || len(p.Container) > 256 {
			return fail("probe path or target name exceeds limit")
		}
		if !ValidInventoryName(name) {
			return fail("probe names must be valid inventory names")
		}
		if p.Server != "" && !seen[p.Server] {
			return fail("remote probes must select a declared target server")
		}
		if p.Kind == "http" {
			u, err := url.Parse(p.URL)
			if len(p.URL) > 4096 || err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Fragment != "" {
				return fail("HTTP probes require an http(s) URL without userinfo or fragment")
			}
			if p.Server != "" || p.Path != "" || p.Unit != "" || p.Container != "" {
				return fail("HTTP probes run on the monitor host and cannot name remote operations")
			}
			if p.Method == "" {
				p.Method = "GET"
			}
			if p.Method != "GET" && p.Method != "HEAD" {
				return fail("HTTP probe methods are GET or HEAD")
			}
			if p.StatusMin == 0 {
				p.StatusMin = 200
			}
			if p.StatusMax == 0 {
				p.StatusMax = 299
			}
			if p.StatusMin < 100 || p.StatusMax > 599 || p.StatusMax < p.StatusMin {
				return fail("invalid expected HTTP status range")
			}
			if p.HeadersFile != "" && p.HeadersInput != "" {
				return fail("HTTP headers_file and headers_input are mutually exclusive")
			}
			if p.HeadersFile != "" && !TargetPath(p.HeadersFile) {
				return fail("headers_file must be a private target path")
			}
			if p.HeadersInput != "" {
				var err error
				p.HeadersInput, err = localInventoryPath(file, p.HeadersInput)
				if err != nil {
					return fail("invalid headers_input")
				}
			}
		} else {
			if p.Server == "" {
				return fail("remote probe requires server")
			}
			if p.URL != "" || p.Method != "" || p.HeadersFile != "" || p.HeadersInput != "" || p.StatusMin != 0 || p.StatusMax != 0 {
				return fail("HTTP fields cannot be used by remote probes")
			}
			switch p.Kind {
			case "disk", "file", "sqlite":
				if (p.Path == "/" && p.Kind != "disk") || (p.Path != "/" && !TargetPath(p.Path)) {
					return fail("remote observation requires an absolute or ~/path")
				}
				if p.Unit != "" || p.Container != "" {
					return fail("path observations cannot run service/container operations")
				}
			case "service":
				if !validMonitorUnit(p.Unit) || p.Path != "" || p.Container != "" {
					return fail("service probe requires one literal .service unit")
				}
			case "container":
				if !ValidInventoryName(p.Container) || p.Path != "" || p.Unit != "" {
					return fail("container probe requires one literal container name")
				}
			default:
				return fail("supported probes are http, disk, file, sqlite, service and container")
			}
		}
		if len(p.Thresholds) > 8 {
			return fail("at most eight threshold series per probe")
		}
		for series, rule := range p.Thresholds {
			if !MonitorSeries(p.Kind, series) {
				return fail("threshold series is unavailable for this probe kind")
			}
			if err := normalizeMonitorThreshold(&rule, m.FailureCount, m.RecoveryCount); err != nil {
				return fail(err.Error())
			}
			p.Thresholds[series] = rule
		}
		m.Probes[name] = p
	}
	hosts := len(m.Targets)
	if WorkerEnabled(m.Local) {
		hosts++
	}
	subjects := hosts * (1 + len(m.HostThresholds))
	for _, p := range m.Probes {
		subjects += 1 + len(p.Thresholds)
	}
	if subjects > 128 {
		return fail("target/probe thresholds exceed the bounded 128-subject budget")
	}
	jobs := len(m.Targets)
	if WorkerEnabled(m.Local) {
		jobs++
	}
	for _, p := range m.Probes {
		if p.Kind == "http" {
			jobs++
		}
	}
	if time.Duration((jobs+m.Concurrency-1)/m.Concurrency)*timeout+interval >= stale {
		return fail("stale_after must also cover the worst-case bounded collection time; increase concurrency/stale_after or reduce timeout/probes")
	}
	if m.Notifications.Route == "" {
		m.Notifications.Route = "alerts"
	}
	if !ValidInventoryName(m.Notifications.Route) {
		return fail("invalid notification route")
	}
	if m.HeartbeatURLFile != "" && !TargetPath(m.HeartbeatURLFile) {
		return fail("heartbeat_url_file must be a private target file")
	}
	if err := validateWorkerPaths(m.Paths); err != nil {
		return fail(err.Error())
	}
	if m.Artifacts.Image != "" || m.Artifacts.RelayImage != "" {
		return fail("monitoring uses a native helper; image and relay_image are not applicable")
	}
	return normalizeArtifacts(file, &m.Artifacts)
}

// MonitorSeries is shared by declaration and runtime validation.
func MonitorSeries(kind, series string) bool {
	switch kind {
	case "host":
		return series == "cpu_percent" || series == "memory_percent" || series == "disk_percent"
	case "http":
		return series == "latency_ms" || series == "status_code"
	case "disk":
		return series == "disk_percent" || series == "free_bytes" || series == "inode_percent"
	case "file":
		return series == "size_bytes" || series == "age_seconds"
	case "sqlite":
		return series == "size_bytes" || series == "wal_bytes" || series == "age_seconds"
	case "service", "container":
		return series == "running" || series == "healthy"
	}
	return false
}

// NormalizeMonitor validates standalone runtime policy as well as inventory input.
func NormalizeMonitor(m *MonitorDeclaration) error { return normalizeMonitor("server.yaml", m) }

func validMonitorUnit(name string) bool {
	return strings.HasSuffix(name, ".service") && len(name) <= 255 && len(name) > len(".service") && !strings.ContainsAny(name, "/\\\x00\r\n \t$`*?[]") && !strings.HasPrefix(name, "-")
}

func normalizeMonitorThreshold(r *MonitorThreshold, failures, recoveries int) error {
	if (r.Above == nil) == (r.Below == nil) {
		return fmt.Errorf("threshold requires exactly one of above or below")
	}
	for _, v := range []*float64{r.Above, r.Below, r.RecoverAbove, r.RecoverBelow} {
		if v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0) || math.Abs(*v) > 1e18) {
			return fmt.Errorf("threshold values must be finite and bounded")
		}
	}
	if r.Above != nil {
		if r.RecoverAbove != nil {
			return fmt.Errorf("above threshold uses recover_below")
		}
		if r.RecoverBelow == nil {
			v := *r.Above
			r.RecoverBelow = &v
		}
		if *r.RecoverBelow > *r.Above {
			return fmt.Errorf("recover_below cannot exceed above")
		}
	} else {
		if r.RecoverBelow != nil {
			return fmt.Errorf("below threshold uses recover_above")
		}
		if r.RecoverAbove == nil {
			v := *r.Below
			r.RecoverAbove = &v
		}
		if *r.RecoverAbove < *r.Below {
			return fmt.Errorf("recover_above cannot be less than below")
		}
	}
	if r.BreachCount == 0 {
		r.BreachCount = failures
	}
	if r.RecoveryCount == 0 {
		r.RecoveryCount = recoveries
	}
	if r.BreachCount < 1 || r.BreachCount > 100 || r.RecoveryCount < 1 || r.RecoveryCount > 100 {
		return fmt.Errorf("threshold counts must be 1..100")
	}
	if r.Severity == "" {
		r.Severity = "warning"
	}
	if r.Severity != "warning" && r.Severity != "critical" {
		return fmt.Errorf("threshold severity must be warning or critical")
	}
	return nil
}
