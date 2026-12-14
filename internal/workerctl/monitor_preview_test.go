package workerctl

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestMonitorPreviewByOperation(t *testing.T) {
	body := strings.Replace(backupOnlyInventory, "    backup_worker:", "    monitor_worker: {}\n    backup_worker:", 1)
	file, _ := setupFixture(t, body)
	inspector := &setupInspector{}
	var out bytes.Buffer
	c := CLI{Inspector: inspector, Out: &out, Controller: qualificationController(func(ControlRequest) (ControlResult, error) {
		t.Fatal("preview called controller")
		return ControlResult{}, nil
	})}
	for op, phrase := range map[string]string{
		"status": "read monitor service", "history": "stored monitoring samples", "plan": "compare", "configure": "settings",
		"run": "one monitoring cycle", "qualify": "record qualification", "activate": "enable continuous", "disable": "stop and disable",
		"uninstall": "revoke enrolled source keys", "apply": "stage the monitor service", "resume": "reconcile monitor identity",
	} {
		out.Reset()
		if err := c.Run(t.Context(), "monitor-worker", []string{op, "manager", "--dry-run"}, Options{Inventory: file}); err != nil {
			t.Fatal(op, err)
		}
		var result struct {
			Version   int
			Operation string
			Actions   []string
		}
		if err := json.Unmarshal(out.Bytes(), &result); err != nil || result.Version != 1 || result.Operation != op || !strings.Contains(strings.Join(result.Actions, " "), phrase) {
			t.Fatal(op, err, out.String())
		}
	}
	if updated, err := os.ReadFile(file); err != nil || string(updated) != body || len(inspector.calls) > 0 {
		t.Fatal(err, inspector.calls)
	}
	for _, op := range []string{"apply", "resume"} {
		if !strings.Contains(monitorActions(op, false)[0], "disable") {
			t.Fatalf("%s would disable monitoring", op)
		}
	}
}
