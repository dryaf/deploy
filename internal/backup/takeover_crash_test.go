//go:build linux

package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/safefs"
	"github.com/dryaf/deploy/internal/testutil"
)

var takeoverCrashPhases = []string{"takeover-intent", "takeover-identity", "takeover-checkpoint", "takeover-state", "takeover-writer"}

type takeoverCrashPlan struct {
	Phase    string
	Before   ArchiveIdentity
	Baseline SnapshotReceipt
	Config   WorkerInstallation
}

func prepareTakeoverCrash(t *testing.T, root, phase string) {
	t.Helper()
	a, old, _, header, data := archiveFixtureAt(t, root)
	baseline := publishSnapshotFixture(t, a, old, header, data)
	testutil.Must(t, a.updateControl(old, func(c *ArchiveControl) error {
		c.Pins[baseline.BackupID] = "manual/takeover-baseline"
		key := instanceKey(header.Attempt.SourceID, header.Attempt.Service)
		v := c.Instances[key]
		v.LastSuccess = time.Now().UTC()
		c.Instances[key] = v
		return nil
	}))
	path := filepath.Join(root, "recovered")
	testutil.Must(t, RunCLI([]string{"recover", "--local", "--archive", a.dir.File().Name(), "--apply", "--state-dir", path}))
	recovered, err := openBackupState(path, false)
	testutil.Must(t, err)
	defer recovered.Close()
	config := WorkerInstallation{WorkerID: testutil.ID(t, "w"), ArchiveID: a.identity.ID, ConfigHash: strings.Repeat("b", 64)}
	d, err := safefs.Open(root)
	testutil.Must(t, err)
	defer d.Close()
	testutil.Must(t, d.WriteJSON("takeover-plan.json", takeoverCrashPlan{phase, a.identity, baseline, config}, false))
	a.observeBoundary = func(at string) {
		if at == phase {
			testutil.Must(t, d.WriteJSON("ready.json", map[string]string{"phase": phase}, false))
			select {}
		}
	}
	err = a.claimRecoveredWriter(recovered, config)
	t.Fatalf("takeover did not stop at %s: %v", phase, err)
}

func recoverTakeoverCrash(t *testing.T, root, phase string) {
	t.Helper()
	d, err := safefs.Open(root)
	testutil.Must(t, err)
	defer d.Close()
	var plan takeoverCrashPlan
	testutil.Must(t, d.ReadJSON("takeover-plan.json", &plan))
	if plan.Phase != phase {
		t.Fatal("wrong takeover phase")
	}
	a, err := openBackupArchive(filepath.Join(root, "archive"))
	testutil.Must(t, err)
	defer a.Close()
	recovered, err := openBackupState(filepath.Join(root, "recovered"), false)
	testutil.Must(t, err)
	defer recovered.Close()
	for range 2 {
		testutil.Must(t, a.claimRecoveredWriter(recovered, plan.Config))
		if a.identity.WriterID != plan.Config.WorkerID || a.identity.Epoch != plan.Before.Epoch+1 || a.identity.ID != plan.Before.ID {
			t.Fatal("takeover advanced more than once or changed archive identity", a.identity)
		}
	}
	control, err := a.checkpoint()
	testutil.Must(t, err)
	if control.Pins[plan.Baseline.BackupID] != "manual/takeover-baseline" {
		t.Fatal("takeover lost pin")
	}
	for _, instance := range control.Instances {
		if !instance.LastSuccess.IsZero() {
			t.Fatal("historical success became fresh")
		}
	}
	old, err := openBackupState(filepath.Join(root, "state"), false)
	testutil.Must(t, err)
	defer old.Close()
	if err = a.commitControl(old); err == nil {
		t.Fatal("stale writer regained archive authority")
	}
	if _, err = a.prune(old, ArchiveFilter{}, true, time.Now().UTC()); err == nil {
		t.Fatal("stale writer pruned recovered archive")
	}
	_, err = a.pull(plan.Baseline, filepath.Join(root, "takeover-baseline"), fixtureValidator)
	testutil.Must(t, err)
	if testutil.DatabaseValue(t, filepath.Join(root, "takeover-baseline/database.db")) != "archived" {
		t.Fatal("takeover lost baseline bytes")
	}
	data, err := os.ReadFile(filepath.Join(root, "fixture.db"))
	testutil.Must(t, err)
	header := plan.Baseline.Header
	header.Attempt.ConfigHash = plan.Config.ConfigHash
	header.Attempt.CaptureSequence++
	header.Attempt.RunID = testutil.ID(t, "r")
	header.Attempt.Nonce = testutil.ID(t, "n")
	next := publishSnapshotFixture(t, a, recovered, header, data)
	_, err = a.pull(next, filepath.Join(root, "takeover-new"), fixtureValidator)
	testutil.Must(t, err)
	if testutil.DatabaseValue(t, filepath.Join(root, "takeover-new/database.db")) != "archived" {
		t.Fatal("new writer could not restore")
	}
}

func TestBackupTakeoverCrashChild(t *testing.T) {
	root := os.Getenv("DEPLOY_BACKUP_PUBLICATION_CRASH")
	if root == "" {
		t.Skip("subprocess entry point")
	}
	prepareTakeoverCrash(t, root, os.Getenv("DEPLOY_BACKUP_PUBLICATION_PHASE"))
}

func TestBackupTakeoverSIGKILL(t *testing.T) {
	for _, phase := range takeoverCrashPhases {
		t.Run(phase, func(t *testing.T) {
			root := t.TempDir()
			runBackupCrashChild(t, "TestBackupTakeoverCrashChild", root, phase)
			recoverTakeoverCrash(t, root, phase)
		})
	}
}
