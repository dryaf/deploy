package config

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"testing"
	"time"
)

func TestPiServerDocumentationSamplesMatchSupportedDefaults(t *testing.T) {
	cases := map[string]string{"monitoring": "../../examples/workers/monitoring.yaml", "pi-server-reference": "../../examples/workers/pi-server-reference.yaml"}
	for _, doc := range []string{"README.md", "docs/getting-started.md"} {
		raw, err := os.ReadFile(filepath.Join("../..", doc))
		if err != nil {
			t.Fatal(err)
		}
		match := regexp.MustCompile("(?s)```yaml\\n(version: 3\\n.*?)```").FindSubmatch(raw)
		if len(match) != 2 {
			t.Fatal("no complete inventory in", doc)
		}
		file := filepath.Join(t.TempDir(), "server.yaml")
		if err = os.WriteFile(file, match[1], 0600); err != nil {
			t.Fatal(err)
		}
		cases[doc] = file
	}
	for name, file := range cases {
		t.Run(name, func(t *testing.T) {
			inv, err := ReadInventory(file)
			if err != nil {
				t.Fatal(err)
			}
			if inv.Version != 3 || len(inv.Servers) != 3 || inv.Servers["app1"].User != "deploy" || inv.Servers["app2"].User != "deploy" {
				t.Fatal("example does not declare the documented topology")
			}
			d := inv.Servers["pi"].Desired
			if d == nil || d.Backup == nil || d.Notification == nil || d.Monitor == nil {
				t.Fatal("incomplete worker example")
			}
			if d.Backup.Schedule != "hourly" || d.Backup.Timezone != "UTC" || d.Backup.Freshness != "2h" || d.Backup.Retention != nil {
				t.Fatal("example changes documented defaults or silently enables pruning", d.Backup)
			}
			if !reflect.DeepEqual(d.Backup.Sources, []string{"app1", "app2"}) || !reflect.DeepEqual(d.Monitor.Targets, []string{"app1", "app2"}) || !WorkerEnabled(d.Monitor.Local) {
				t.Fatal("monitor/source defaults disagree")
			}
			if d.Backup.Notifications.Worker != "pi" || d.Monitor.Notifications.Worker != "pi" || d.Backup.Notifications.Route != "alerts" || d.Monitor.Notifications.Route != "alerts" {
				t.Fatal("workers do not share the declared gateway")
			}
			if _, ok := d.Notification.Providers["signal"]; !ok || len(d.Notification.Providers) != 1 {
				t.Fatal("wrong default provider")
			}
			stale, err := time.ParseDuration(d.Monitor.StaleAfter)
			if err != nil || stale != 3*time.Minute || d.Monitor.Interval != "60s" || d.Monitor.Timeout != "5s" || d.Monitor.FailureCount != 3 || d.Monitor.RecoveryCount != 2 || len(d.Monitor.Probes) != 0 {
				t.Fatal("monitor defaults differ or placeholder probes are active", err)
			}
			if d.Monitor.History.Retention != "168h" || d.Monitor.History.MaxDatabaseBytes != 64<<20 || d.Monitor.History.MinFreeBytes != 128<<20 {
				t.Fatal("history defaults differ")
			}
		})
	}
}
