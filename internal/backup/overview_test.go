package backup

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWebBackupOverviewPreservesAuthorityAndHidesPrivateInputs(t *testing.T) {
	home, state, _ := setupObservationFixture(t)
	var control ArchiveControl
	if err := state.get("control", &control); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Add(-time.Minute)
	control.Instances["test"] = ExpectedInstance{Alias: "app", Service: "database", SourceID: "private-source", Generation: "one", LastSuccess: at}
	control.Revision++
	if err := state.put("control", control); err != nil {
		t.Fatal(err)
	}
	a, err := openBackupArchive(filepath.Join(home, "archive"))
	if err != nil {
		t.Fatal(err)
	}
	if err = a.commitControl(state); err != nil {
		t.Fatal(err)
	}
	a.Close()
	before, err := os.ReadFile(filepath.Join(home, ".local/state/deploy/backup-worker/setup.json"))
	if err != nil {
		t.Fatal(err)
	}
	var old string
	if err = state.db.QueryRow("SELECT value FROM meta WHERE key='control'").Scan(&old); err != nil {
		t.Fatal(err)
	}
	o, err := InspectOverview(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	if o.Overview == nil || len(o.Overview.Instances) != 1 || !o.Overview.Instances[0].LastSuccess.Equal(at) || o.Overview.Freshness <= 0 {
		t.Fatal("missing capture projection", o.Overview)
	}
	raw, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	var public map[string]any
	if err = json.Unmarshal(raw, &public); err != nil {
		t.Fatal(err)
	}
	if _, present := public["Overview"]; present {
		t.Fatal("private projection became ordinary status output")
	}
	after, err := os.ReadFile(filepath.Join(home, ".local/state/deploy/backup-worker/setup.json"))
	if err != nil || string(before) != string(after) {
		t.Fatal("inspection changed journal", err)
	}
	var current string
	if err = state.db.QueryRow("SELECT value FROM meta WHERE key='control'").Scan(&current); err != nil || current != old {
		t.Fatal("inspection changed backup control", err)
	}
	if err = os.Remove(filepath.Join(home, ".local/state/deploy/backup-worker/state/worker.db")); err != nil {
		t.Fatal(err)
	}
	if _, err = InspectOverview(context.Background(), home); err == nil {
		t.Fatal("inspection recreated missing authority")
	}
}
