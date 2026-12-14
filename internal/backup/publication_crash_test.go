//go:build linux

package backup

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/backup/protocol"
	"github.com/dryaf/deploy/internal/safefs"
	"github.com/dryaf/deploy/internal/testutil"
)

var publicationCrashPhases = []string{"payload-synced", "control-checkpoint", "receipt-synced", "bundle-renamed", "attempt-indexing", "catalog-committed"}

type publicationCrashPlan struct {
	Phase    string
	Baseline SnapshotReceipt
	Header   protocol.SnapshotHeader
}

func preparePublicationCrash(t *testing.T, root, phase string) {
	t.Helper()
	a, s, _, header, data := archiveFixtureAt(t, root)
	baseline := publishSnapshotFixture(t, a, s, header, data)
	testutil.Must(t, a.updateControl(s, func(c *ArchiveControl) error {
		c.Pins[baseline.BackupID] = "manual/crash-baseline"
		return nil
	}))
	header.Attempt.CaptureSequence++
	header.Attempt.RunID = testutil.ID(t, "r")
	header.Attempt.Nonce = testutil.ID(t, "n")
	header.SnapshotID = testutil.ID(t, "b")
	testutil.Must(t, a.updateControl(s, func(c *ArchiveControl) error {
		key := instanceKey(header.Attempt.SourceID, header.Attempt.Service)
		v := c.Instances[key]
		v.CaptureSequence = header.Attempt.CaptureSequence
		c.Instances[key] = v
		return nil
	}))
	d, err := safefs.Open(root)
	testutil.Must(t, err)
	defer d.Close()
	testutil.Must(t, d.WriteJSON("plan.json", publicationCrashPlan{phase, baseline, header}, false))
	a.observeBoundary = func(at string) {
		if at != phase {
			return
		}
		// Only signal after the actual production durable operation completed.
		testutil.Must(t, d.WriteJSON("ready.json", map[string]string{"phase": phase}, false))
		select {}
	}
	_, err = a.receive(s, header.Attempt, "source", 1<<20, func(file *os.File) (protocol.SnapshotHeader, error) {
		_, err := file.Write(data)
		return header, err
	}, fixtureValidator)
	t.Fatalf("publication did not stop at %s: %v", phase, err)
}

func recoverPublicationCrash(t *testing.T, root, phase string) {
	t.Helper()
	d, err := safefs.Open(root)
	testutil.Must(t, err)
	defer d.Close()
	var plan publicationCrashPlan
	testutil.Must(t, d.ReadJSON("plan.json", &plan))
	if plan.Phase != phase {
		t.Fatal("wrong interrupted scenario", plan.Phase, phase)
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
	// A real process death must release all outstanding publication locks.
	// Use the real SQLite validator in-process here. The separate container
	// suite verifies the production sandbox; this fixture isolates persistence.
	testutil.Must(t, a.reconcileWorkWith(s, fixtureValidator))
	control, err := a.checkpoint()
	testutil.Must(t, err)
	if control.Pins[plan.Baseline.BackupID] != "manual/crash-baseline" {
		t.Fatal("interruption lost baseline protection")
	}
	baseline, err := a.selectReceipt(plan.Baseline.BackupID, false, ArchiveFilter{})
	testutil.Must(t, err)
	_, err = a.pull(baseline, filepath.Join(root, "restored-baseline"), fixtureValidator)
	testutil.Must(t, err)
	if testutil.DatabaseValue(t, filepath.Join(root, "restored-baseline/database.db")) != "archived" {
		t.Fatal("baseline data lost")
	}
	list, err := a.scan(100)
	testutil.Must(t, err)
	want := 1
	if phase == "bundle-renamed" || phase == "attempt-indexing" || phase == "catalog-committed" {
		want = 2
	}
	if len(list.Entries) != want || list.Incoming != 0 || list.Trash != 0 {
		t.Fatal("wrong durable publication outcome", phase, list)
	}
	var indexed int
	testutil.Must(t, s.db.QueryRow("SELECT count(*) FROM bundles").Scan(&indexed))
	if indexed != want {
		t.Fatal("catalog differs from published bundles", indexed, want)
	}
	for _, receipt := range list.Entries {
		_, err = a.pull(receipt, filepath.Join(root, "verified-"+receipt.BackupID), fixtureValidator)
		testutil.Must(t, err)
	}
	// After an interrupted control reservation, latest must expose uncertainty,
	// never silently substitute the older baseline. A new capture clears it.
	if phase == "control-checkpoint" || phase == "receipt-synced" {
		if _, err = a.selectReceipt("", true, ArchiveFilter{Source: plan.Baseline.Header.Attempt.SourceID, Instance: plan.Baseline.Header.Attempt.Service}); err == nil {
			t.Fatal("incomplete latest publication silently fell back")
		}
	}
	data, err := os.ReadFile(filepath.Join(root, "fixture.db"))
	testutil.Must(t, err)
	header := plan.Header
	header.Attempt.CaptureSequence++
	header.Attempt.RunID = testutil.ID(t, "r")
	header.Attempt.Nonce = testutil.ID(t, "n")
	next := publishSnapshotFixture(t, a, s, header, data)
	_, err = a.pull(next, filepath.Join(root, "restored-after-recovery"), fixtureValidator)
	testutil.Must(t, err)
	if testutil.DatabaseValue(t, filepath.Join(root, "restored-after-recovery/database.db")) != "archived" {
		t.Fatal("new capture did not recover")
	}
}

func TestBackupPublicationCrashChild(t *testing.T) {
	root := os.Getenv("DEPLOY_BACKUP_PUBLICATION_CRASH")
	if root == "" {
		t.Skip("subprocess entry point")
	}
	preparePublicationCrash(t, root, os.Getenv("DEPLOY_BACKUP_PUBLICATION_PHASE"))
}

func TestBackupPublicationSIGKILL(t *testing.T) {
	for _, phase := range publicationCrashPhases {
		t.Run(phase, func(t *testing.T) {
			root := t.TempDir()
			runBackupCrashChild(t, "TestBackupPublicationCrashChild", root, phase)
			recoverPublicationCrash(t, root, phase)
		})
	}
}

func runBackupCrashChild(t *testing.T, entry, root, phase string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^"+entry+"$", "-test.timeout=2m")
	cmd.Env = append(os.Environ(), "DEPLOY_BACKUP_PUBLICATION_CRASH="+root, "DEPLOY_BACKUP_PUBLICATION_PHASE="+phase)
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	testutil.Must(t, cmd.Start())
	defer cmd.Process.Kill()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	for {
		raw, err := os.ReadFile(filepath.Join(root, "ready.json"))
		if err == nil {
			var ready map[string]string
			testutil.Must(t, json.Unmarshal(raw, &ready))
			if ready["phase"] != phase {
				t.Fatal("wrong checkpoint", ready)
			}
			testutil.Must(t, cmd.Process.Kill())
			if err := <-done; err == nil {
				t.Fatal("child was not killed")
			}
			break
		}
		select {
		case err := <-done:
			t.Fatalf("child exited before checkpoint: %v\n%s", err, output.String())
		case <-deadline.C:
			cmd.Process.Kill()
			<-done
			t.Fatalf("checkpoint deadline exceeded: %s", output.String())
		case <-time.After(10 * time.Millisecond):
		}
	}
}
