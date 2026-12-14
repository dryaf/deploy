//go:build linux

package backup

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/safefs"
	"github.com/dryaf/deploy/internal/testutil"
	"golang.org/x/sys/unix"
)

var pruneCrashPhases = []string{"prune-intent", "prune-trash", "prune-catalog", "prune-payload", "prune-finished"}

type pruneCrashPlan struct {
	Phase                    string
	Baseline, Target, Newest SnapshotReceipt
}

func preparePruneCrash(t *testing.T, root, phase string) {
	t.Helper()
	a, s, _, header, data := archiveFixtureAt(t, root)
	baseline := publishSnapshotFixture(t, a, s, header, data)
	header.Attempt.CaptureSequence++
	target := publishSnapshotFixture(t, a, s, header, data)
	header.Attempt.CaptureSequence++
	newest := publishSnapshotFixture(t, a, s, header, data)
	testutil.Must(t, a.updateControl(s, func(c *ArchiveControl) error {
		c.Pins[baseline.BackupID] = "manual/prune-baseline"
		c.Retention = &config.RetentionConfig{KeepLast: 1}
		key := instanceKey(header.Attempt.SourceID, header.Attempt.Service)
		v := c.Instances[key]
		v.Generation = header.Generation
		c.Instances[key] = v
		return nil
	}))
	canary, err := a.dir.Open("unrelated-canary", unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, 0600)
	testutil.Must(t, err)
	_, err = canary.Write([]byte("retain exact unrelated bytes"))
	testutil.Must(t, err)
	// The negative control must itself be durable before cutting VM power.
	testutil.Must(t, canary.Sync())
	testutil.Must(t, canary.Close())
	testutil.Must(t, a.dir.File().Sync())
	d, err := safefs.Open(root)
	testutil.Must(t, err)
	defer d.Close()
	testutil.Must(t, d.WriteJSON("prune-plan.json", pruneCrashPlan{phase, baseline, target, newest}, false))
	a.observeBoundary = func(at string) {
		if at == phase {
			testutil.Must(t, d.WriteJSON("ready.json", map[string]string{"phase": phase}, false))
			select {}
		}
	}
	_, err = a.prune(s, ArchiveFilter{}, true, time.Now().UTC())
	t.Fatalf("prune did not stop at %s: %v", phase, err)
}

func recoverPruneCrash(t *testing.T, root, phase string) {
	t.Helper()
	d, err := safefs.Open(root)
	testutil.Must(t, err)
	defer d.Close()
	var plan pruneCrashPlan
	testutil.Must(t, d.ReadJSON("prune-plan.json", &plan))
	if plan.Phase != phase {
		t.Fatal("wrong prune phase")
	}
	a, err := openBackupArchive(filepath.Join(root, "archive"))
	testutil.Must(t, err)
	defer a.Close()
	s, err := openBackupState(filepath.Join(root, "state"), false)
	testutil.Must(t, err)
	defer s.Close()
	writer, err := a.dir.Lock(".locks/writer.lock", true, false)
	testutil.Must(t, err)
	defer writer.Close()
	for range 2 {
		testutil.Must(t, a.reconcileWorkWith(s, fixtureValidator))
		_, err = a.prune(s, ArchiveFilter{}, true, time.Now().UTC())
		testutil.Must(t, err)
	}
	list, err := a.scan(100)
	testutil.Must(t, err)
	if !list.Complete || len(list.Entries) != 2 || list.Trash != 0 || list.Incoming != 0 {
		t.Fatal("prune did not converge", list)
	}
	if _, err = a.selectReceipt(plan.Target.BackupID, false, ArchiveFilter{}); err == nil {
		t.Fatal("eligible target survived completed prune")
	}
	for _, receipt := range []SnapshotReceipt{plan.Baseline, plan.Newest} {
		_, err = a.pull(receipt, filepath.Join(root, "prune-restore-"+receipt.BackupID), fixtureValidator)
		testutil.Must(t, err)
		if testutil.DatabaseValue(t, filepath.Join(root, "prune-restore-"+receipt.BackupID, "database.db")) != "archived" {
			t.Fatal("protected data lost")
		}
	}
	control, err := a.checkpoint()
	testutil.Must(t, err)
	if control.Pins[plan.Baseline.BackupID] != "manual/prune-baseline" {
		t.Fatal("prune lost pin")
	}
	canary, err := os.ReadFile(filepath.Join(root, "archive/unrelated-canary"))
	testutil.Must(t, err)
	if string(canary) != "retain exact unrelated bytes" {
		t.Fatal("prune modified unrelated data")
	}
	var count int
	testutil.Must(t, s.db.QueryRow("SELECT count(*) FROM bundles").Scan(&count))
	if count != 2 {
		t.Fatal("prune catalog differs from archive", count)
	}
}

func TestBackupPruneCrashChild(t *testing.T) {
	root := os.Getenv("DEPLOY_BACKUP_PUBLICATION_CRASH")
	if root == "" {
		t.Skip("subprocess entry point")
	}
	preparePruneCrash(t, root, os.Getenv("DEPLOY_BACKUP_PUBLICATION_PHASE"))
}

func TestBackupPruneSIGKILL(t *testing.T) {
	for _, phase := range pruneCrashPhases {
		t.Run(phase, func(t *testing.T) {
			root := t.TempDir()
			runBackupCrashChild(t, "TestBackupPruneCrashChild", root, phase)
			recoverPruneCrash(t, root, phase)
		})
	}
}
