package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func monitorInventory(t *testing.T, block string) (ServerInventory, error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "server.yaml")
	body := "version: 3\nservers:\n  app:\n    host: app.example.test\n    user: deploy\n  pi:\n    host: pi.example.test\n    user: deploy\n    monitor_worker:\n" + block
	if err := os.WriteFile(file, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return ReadInventory(file)
}

func TestMonitorDefaultsRequireOnlyTargetSelection(t *testing.T) {
	inv, err := monitorInventory(t, "      targets: [app]\n")
	if err != nil {
		t.Fatal(err)
	}
	m := inv.Servers["pi"].Desired.Monitor
	if m.Interval != "60s" || m.Timeout != "5s" || m.StaleAfter != "3m0s" || m.FailureCount != 3 || m.RecoveryCount != 2 || m.Concurrency != 4 || len(m.HostThresholds) != 3 || m.History.Retention != "168h" || WorkerEnabled(m.Notifications.Enabled) {
		t.Fatalf("unexpected defaults: %+v", m)
	}
}

func TestMonitorRejectsInvalidProbesAndAmbiguousRules(t *testing.T) {
	for name, extra := range map[string]string{
		"unknown-target":         "      targets: [missing]\n",
		"duplicate-target":       "      targets: [app, app]\n",
		"zero-failure":           "      targets: [app]\n      failure_count: 0\n",
		"unknown-series":         "      targets: [app]\n      probes:\n        web: {kind: http, url: 'https://example.test', thresholds: {cpu_percent: {above: 90}}}\n",
		"credentials-in-url":     "      probes:\n        web: {kind: http, url: 'https://secret:password@example.test'}\n",
		"shell-service":          "      targets: [app]\n      probes:\n        app-service: {kind: service, server: app, unit: '$(touch private).service'}\n",
		"sqlite-root":            "      targets: [app]\n      probes:\n        database: {kind: sqlite, server: app, path: /}\n",
		"two-triggers":           "      probes:\n        web: {kind: http, url: 'https://example.test', thresholds: {latency_ms: {above: 10, below: 20}}}\n",
		"reverse-hysteresis":     "      probes:\n        web: {kind: http, url: 'https://example.test', thresholds: {latency_ms: {above: 10, recover_below: 20}}}\n",
		"zero-concurrency":       "      targets: [app]\n      concurrency: 0\n",
		"unbudgeted-collection":  "      targets: [app]\n      concurrency: 1\n      interval: 6s\n      timeout: 5s\n      stale_after: 12s\n      probes:\n        web: {kind: http, url: 'https://example.test'}\n",
		"remote-http":            "      targets: [app]\n      probes:\n        web: {kind: http, server: app, url: 'https://example.test'}\n",
		"unused-container-image": "      targets: [app]\n      artifacts: {image: 'localhost/monitor@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'}\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := monitorInventory(t, extra); err == nil {
				t.Fatal("accepted invalid monitoring policy")
			}
		})
	}
}

func TestMonitorSubjectBudgetCountsEveryThreshold(t *testing.T) {
	var probes strings.Builder
	probes.WriteString("      probes:\n")
	for i := 0; i < 26; i++ {
		probes.WriteString("        probe" + strings.Repeat("x", i+1) + ": {kind: http, url: 'https://example.test', thresholds: {latency_ms: {above: 100}, status_code: {above: 500}}}\n")
	}
	// Explicit probe count and every actual threshold contribute to the budget.
	if _, err := monitorInventory(t, probes.String()); err != nil {
		t.Fatal(err)
	}
}

func TestMonitorFreshnessBudgetIncludesTheLocalHost(t *testing.T) {
	no, yes := false, true
	p := MonitorDeclaration{Local: &no, Targets: []string{"a", "b", "c", "d"}, Interval: "60s", Timeout: "5s", StaleAfter: "67s", Concurrency: 4}
	if err := NormalizeMonitor(&p); err != nil {
		t.Fatal(err)
	}
	p.Local = &yes
	if err := NormalizeMonitor(&p); err == nil {
		t.Fatal("allowed a collection budget that omits the local host")
	}
	p.StaleAfter = "71s"
	if err := NormalizeMonitor(&p); err != nil {
		t.Fatal(err)
	}
}
