//go:build linux && backupintegration

package backup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/backup/protocol"
	"github.com/dryaf/deploy/internal/safefs"
	"github.com/dryaf/deploy/internal/testutil"
)

func storageWriteVMRealm(t *testing.T) (string, string) {
	t.Helper()
	requireScheduleVM(t)
	phase := os.Getenv("DEPLOY_BACKUP_VM_PHASE")
	fault := os.Getenv("DEPLOY_BACKUP_VM_FAULT")
	if !slices.Contains([]string{"eio", "space"}, fault) {
		t.Fatal("unsupported storage fault", fault)
	}
	if !slices.Contains([]string{"payload-synced", "control-checkpoint", "receipt-synced", "bundle-renamed", "attempt-indexing"}, phase) {
		t.Fatal("unsupported write-fault boundary", phase)
	}
	return "/home/podman/deploy-vm-write-fault/" + fault + "-" + phase, phase
}

func TestBackupVMWriteFailure(t *testing.T) {
	root, phase := storageWriteVMRealm(t)
	a, s, _, header, data := archiveFixtureAt(t, root+"/disk")
	baseline := publishSnapshotFixture(t, a, s, header, data)
	testutil.Must(t, a.updateControl(s, func(c *ArchiveControl) error {
		c.Pins[baseline.BackupID] = "manual/io-fault-baseline"
		return nil
	}))
	header.Attempt.CaptureSequence++
	header.Attempt.RunID = testutil.ID(t, "r")
	header.Attempt.Nonce = testutil.ID(t, "n")
	header.SnapshotID = testutil.ID(t, "b")
	testutil.Must(t, a.updateControl(s, func(c *ArchiveControl) error {
		key := instanceKey(header.Attempt.SourceID, header.Attempt.Service)
		value := c.Instances[key]
		value.CaptureSequence = header.Attempt.CaptureSequence
		c.Instances[key] = value
		return nil
	}))
	d, err := safefs.Open(root)
	testutil.Must(t, err)
	defer d.Close()
	testutil.Must(t, d.WriteJSON("plan.json", publicationCrashPlan{phase, baseline, header}, false))
	reached := false
	a.observeBoundary = func(at string) {
		if at != phase || reached {
			return
		}
		reached = true
		// This directory is on the guest's healthy root disk. The driver swaps
		// only the separate archive/state device to the kernel's error target.
		testutil.Must(t, d.WriteJSON("ready.json", map[string]string{"phase": phase}, false))
		deadline := time.Now().Add(time.Minute)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(root + "/fault-active"); err == nil {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("driver did not inject the real device failure")
	}
	_, err = a.receive(s, header.Attempt, "source", 1<<20, func(file *os.File) (protocol.SnapshotHeader, error) {
		_, err := file.Write(data)
		return header, err
	}, fixtureValidator)
	if !reached || (err == nil && os.Getenv("DEPLOY_BACKUP_VM_FAULT") == "eio") {
		t.Fatal("write failure did not prevent a successful receive", reached, err)
	}
	// Existing allocated blocks may permit a durable operation on a full disk.
	// Recovery must verify any claimed success, not manufacture an error merely
	// because an unrelated allocation was refused by the filesystem.
	outcome := map[string]string{"phase": phase, "outcome": "complete"}
	if err != nil {
		outcome["outcome"], outcome["error"] = "failed", err.Error()
	}
	testutil.Must(t, d.WriteJSON("failure.json", outcome, false))
	t.Log("ARC-05/07 actual storage fault at", phase, outcome)
}

func TestBackupVMWriteFailureRecovery(t *testing.T) {
	root, phase := storageWriteVMRealm(t)
	raw, err := os.ReadFile(root + "/plan.json")
	testutil.Must(t, err)
	var plan publicationCrashPlan
	testutil.Must(t, json.Unmarshal(raw, &plan))
	if plan.Phase != phase {
		t.Fatal("wrong fault plan")
	}
	raw, err = os.ReadFile(root + "/failure.json")
	testutil.Must(t, err)
	var failure map[string]string
	testutil.Must(t, json.Unmarshal(raw, &failure))
	if failure["phase"] != phase || (failure["outcome"] != "complete" && (failure["outcome"] != "failed" || failure["error"] == "")) {
		t.Fatal("missing actual write outcome", failure)
	}
	a, err := openBackupArchive(root + "/disk/archive")
	testutil.Must(t, err)
	defer a.Close()
	s, err := openBackupState(root+"/disk/state", false)
	testutil.Must(t, err)
	defer s.Close()
	writer, err := a.dir.Lock(".locks/writer.lock", true, false)
	testutil.Must(t, err)
	defer writer.Close()
	testutil.Must(t, a.reconcileWorkWith(s, fixtureValidator))
	control, err := a.checkpoint()
	testutil.Must(t, err)
	if control.Pins[plan.Baseline.BackupID] != "manual/io-fault-baseline" {
		t.Fatal("I/O failure lost preexisting protection")
	}
	baseline, err := a.selectReceipt(plan.Baseline.BackupID, false, ArchiveFilter{})
	testutil.Must(t, err)
	_, err = a.pull(baseline, root+"/baseline-restored", fixtureValidator)
	testutil.Must(t, err)
	if testutil.DatabaseValue(t, root+"/baseline-restored/database.db") != "archived" {
		t.Fatal("durable baseline changed after device repair")
	}
	listing, err := a.scan(100)
	testutil.Must(t, err)
	if len(listing.Entries) < 1 || len(listing.Entries) > 2 || listing.Incoming != 0 || listing.Trash != 0 {
		t.Fatal("unexpected reconciled publication", listing)
	}
	if (phase == "bundle-renamed" || phase == "attempt-indexing") && len(listing.Entries) != 2 {
		t.Fatal("durably renamed bundle lost during catalog I/O failure")
	}
	if failure["outcome"] == "complete" {
		claimed, err := a.selectReceipt(plan.Header.SnapshotID, false, ArchiveFilter{})
		testutil.Must(t, err)
		if claimed.Header.Attempt != plan.Header.Attempt || len(listing.Entries) != 2 {
			t.Fatal("successful publication did not survive full-filesystem recovery", claimed)
		}
	}
	for _, receipt := range listing.Entries {
		destination := filepath.Join(root, "verified-"+receipt.BackupID)
		_, err := a.pull(receipt, destination, fixtureValidator)
		testutil.Must(t, err)
		if testutil.DatabaseValue(t, destination+"/database.db") != "archived" {
			t.Fatal("reconciliation accepted incomplete payload bytes")
		}
	}
	var indexed int
	testutil.Must(t, s.db.QueryRow("SELECT count(*) FROM bundles").Scan(&indexed))
	if indexed != len(listing.Entries) {
		t.Fatal("catalog differs from durable bundles", indexed, len(listing.Entries))
	}
	data, err := os.ReadFile(root + "/disk/fixture.db")
	testutil.Must(t, err)
	header := plan.Header
	header.Attempt.CaptureSequence++
	header.Attempt.RunID = testutil.ID(t, "r")
	header.Attempt.Nonce = testutil.ID(t, "n")
	header.SnapshotID = testutil.ID(t, "b")
	next := publishSnapshotFixture(t, a, s, header, data)
	_, err = a.pull(next, root+"/new-restored", fixtureValidator)
	testutil.Must(t, err)
	if testutil.DatabaseValue(t, root+"/new-restored/database.db") != "archived" {
		t.Fatal("capture did not recover after device repair")
	}
	t.Log("ARC-07 exact baseline, pins, complete bundles and subsequent capture survived", phase)
}
