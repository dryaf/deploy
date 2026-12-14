package workerctl

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/workerweb"
)

func TestWebLocalOverviewMissingWorkersRemainUnknownWithoutSideEffects(t *testing.T) {
	file, _ := setupFixture(t, "version: 3\nservers:\n  pi:\n    host: pi.test\n    user: deploy\n    monitor_worker: {targets: [app]}\n    backup_worker: {sources: [app]}\n    notification_worker: {providers: [telegram]}\n  app: {host: app.test, user: deploy}\n")
	facts := testFacts()
	facts.Home = t.TempDir()
	facts.ConfigHome = ""
	facts.StateHome = ""
	facts.DataHome = ""
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "systemctl"), []byte("#!/bin/sh\nprintf 'LoadState=not-found\\nActiveState=inactive\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	before, err := os.ReadDir(facts.Home)
	if err != nil {
		t.Fatal(err)
	}
	name, _, err := webDeclaration(file, "", facts)
	if err != nil || name != "pi" {
		t.Fatal("single web host", name, err)
	}
	v, err := collectLocalOverview(context.Background(), file, name, facts)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Workers) != 3 || len(v.Servers) != 2 {
		t.Fatal("lost independent sections", v)
	}
	for _, w := range v.Workers {
		if w.Condition != "unknown" {
			t.Fatal("missing worker became healthy", w)
		}
	}
	for _, s := range v.Servers {
		if s.Condition != "unknown" || s.CPU != nil || s.Memory != nil {
			t.Fatal("fabricated host observation", s)
		}
	}
	after, err := os.ReadDir(facts.Home)
	if err != nil || len(before) != len(after) {
		t.Fatal("overview created managed state", err)
	}
	raw, _ := json.Marshal(v)
	for _, secret := range []string{facts.Home, "token_file", "recipient_input", "private_key"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("private data in browser projection", secret)
		}
	}
	wrong := facts
	wrong.User = "another"
	if _, _, err = webDeclaration(file, "pi", wrong); err == nil {
		t.Fatal("accepted another local account")
	}
	var _ workerweb.Snapshot = v
}

func TestWebTimerOnlyReportsAnObservedFutureRun(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	for _, tc := range []struct {
		state, stamp string
		want         bool
	}{
		{"active", "Tue 2099-12-01 14:30:00 UTC", true},
		{"inactive", "Tue 2099-12-01 14:30:00 UTC", false},
		{"active", "n/a", false},
		{"active", "Tue 2000-12-05 14:30:00 UTC", false},
	} {
		script := "#!/bin/sh\nprintf 'LoadState=loaded\\nActiveState=" + tc.state + "\\nNextElapseUSecRealtime=" + tc.stamp + "\\n'\n"
		if err := os.WriteFile(filepath.Join(dir, "systemctl"), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		state, next := serviceStatus(t.Context(), "deploy-backup.timer")
		if state != tc.state || (next != nil) != tc.want || next != nil && !next.After(time.Now()) {
			t.Fatal(tc, state, next)
		}
	}
}
