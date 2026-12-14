//go:build linux

package backup

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dryaf/deploy/internal/safefs"
	"github.com/dryaf/deploy/internal/testutil"
)

func TestBackupRecoveryLargeCatalog(t *testing.T) {
	a, original, _, header, data := archiveFixture(t)
	r := publishSnapshotFixture(t, a, original, header, data)
	list, control, err := a.scanRecovery()
	testutil.Must(t, err)
	raw, err := json.Marshal(r)
	testutil.Must(t, err)
	// Generate enough distinct receipts to overflow a single meta row.
	for len(list.Entries)*len(raw) <= safefs.MaxRecordBytes {
		r.BackupID = testutil.ID(t, "b")
		r.Header.Attempt.CaptureSequence++
		r.PublicationSequence++
		list.Entries = append(list.Entries, r)
	}
	control.Revision = r.PublicationSequence
	state, err := openBackupState(filepath.Join(t.TempDir(), "catalog"), true)
	testutil.Must(t, err)
	defer state.Close()
	testutil.Must(t, state.importRecoveryCatalog(list, control))
	var count, size int
	testutil.Must(t, state.db.QueryRow("SELECT count(*) FROM bundles").Scan(&count))
	testutil.Must(t, state.db.QueryRow("SELECT length(value) FROM meta WHERE key='recovery_report'").Scan(&size))
	m, err := state.recoveryManifest()
	testutil.Must(t, err)
	if !m.Complete || m.Bundles != len(list.Entries) || count != m.Bundles || size > 1024 {
		t.Fatalf("unexpected manifest for %d rows (%d bytes): %+v", count, size, m)
	}
}

func TestBackupRecoveryImportRollback(t *testing.T) {
	a, original, _, header, data := archiveFixture(t)
	r := publishSnapshotFixture(t, a, original, header, data)
	state, err := openBackupState(filepath.Join(t.TempDir(), "catalog"), true)
	testutil.Must(t, err)
	defer state.Close()
	list := ArchiveListing{Schema: 1, ArchiveID: a.identity.ID, Complete: true, Entries: []SnapshotReceipt{r, r}}
	if err = state.importRecoveryCatalog(list, ArchiveControl{}); err == nil {
		t.Fatal("duplicate receipt accepted")
	}
	var rows int
	testutil.Must(t, state.db.QueryRow("SELECT (SELECT count(*) FROM meta) + (SELECT count(*) FROM bundles)").Scan(&rows))
	if rows != 0 {
		t.Fatal("partial recovery catalog committed")
	}
}

func TestBackupRecoveryManifestAdmission(t *testing.T) {
	for _, change := range []string{"legacy", "legacy-changed", "digest", "count", "verification", "schema"} {
		t.Run(change, func(t *testing.T) {
			a, original, _, header, data := archiveFixture(t)
			r := publishSnapshotFixture(t, a, original, header, data)
			recordVerificationFixture(t, a, original, r, "", "quick_check")
			state, c := reconstructForTakeover(t, a)
			m, err := state.recoveryManifest()
			testutil.Must(t, err)
			want := mixedRecoveryCatalog
			switch change {
			case "legacy", "legacy-changed":
				list, _, err := a.scanRecovery()
				testutil.Must(t, err)
				if change == "legacy-changed" {
					list.Entries[0].PublicationSequence++
				}
				testutil.Must(t, state.put("recovery_report", list))
				if change == "legacy" {
					testutil.Must(t, a.claimRecoveredWriter(state, c))
					return
				}
				requireRecoveryRefusal(t, a, state, c, want)
				return
			case "digest":
				m.BundleSHA256 = strings.Repeat("a", 64)
			case "count":
				m.Bundles++
			case "verification":
				m.VerificationSHA256 = strings.Repeat("b", 64)
				want = mixedRecoveryVerification
			case "schema":
				m.Schema++
			}
			testutil.Must(t, state.put("recovery_report", m))
			requireRecoveryRefusal(t, a, state, c, want)
		})
	}
}

func TestBackupTakeoverLargeCheckpoint(t *testing.T) {
	a, original, _, header, data := archiveFixture(t)
	r := publishSnapshotFixture(t, a, original, header, data)
	var labels []string
	for i := range 4500 {
		labels = append(labels, fmt.Sprintf("manual/%d-%s", i, strings.Repeat("a", 950)))
	}
	pins := strings.Join(labels, "\n")
	testutil.Must(t, a.updateControl(original, func(control *ArchiveControl) error {
		control.Pins[r.BackupID] = pins
		return nil
	}))
	state, c := reconstructForTakeover(t, a)
	testutil.Must(t, preflightRecoveredCatalog(state.directory, a.dir.File().Name(), c))
	testutil.Must(t, a.claimRecoveredWriter(state, c))
	testutil.Must(t, a.claimRecoveredWriter(state, c))
	info, err := os.Stat(filepath.Join(a.dir.File().Name(), takeoverPath(c.WorkerID)))
	testutil.Must(t, err)
	control, err := a.checkpoint()
	testutil.Must(t, err)
	if info.Size() > 2048 || control.Pins[r.BackupID] != pins || control.Epoch != 2 {
		t.Fatal("takeover did not retain a compact intent and the original pins")
	}
}

func TestBackupControlRejectsOversizeBeforeLocalCommit(t *testing.T) {
	a, s, _, header, data := archiveFixture(t)
	r := publishSnapshotFixture(t, a, s, header, data)
	// Leave enough room for one more label locally, but not for the SHA-256 envelope.
	testutil.Must(t, a.updateControl(s, func(c *ArchiveControl) error {
		c.Pins[r.BackupID] = "manual/base"
		raw, err := json.Marshal(c)
		if err != nil {
			return err
		}
		labels := []string{c.Pins[r.BackupID]}
		for left := safefs.MaxRecordBytes - len(raw) - 512; left >= 32; {
			size := min(left, 1000)
			label := fmt.Sprintf("manual/%d-", left)
			labels = append(labels, label+strings.Repeat("x", size-len(label)-2))
			left -= size
		}
		c.Pins[r.BackupID] = strings.Join(labels, "\n")
		return nil
	}))
	before, err := a.checkpoint()
	testutil.Must(t, err)
	err = a.updateControl(s, func(c *ArchiveControl) error {
		raw, e := json.Marshal(c)
		if e != nil {
			return e
		}
		c.Pins[r.BackupID] += "\nmanual/" + strings.Repeat("z", safefs.MaxRecordBytes-len(raw)-32-9)
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "checkpoint exceeds") {
		t.Fatal("oversize checkpoint accepted", err)
	}
	var local ArchiveControl
	testutil.Must(t, s.get("control", &local))
	if local.Revision != before.Revision || local.Pins[r.BackupID] != before.Pins[r.BackupID] {
		t.Fatal("local control advanced after failed checkpoint")
	}
	testutil.Must(t, a.updateControl(s, func(c *ArchiveControl) error {
		delete(c.Pins, r.BackupID)
		return nil
	}))
}

func TestBackupTakeoverCompleteVerificationHistory(t *testing.T) {
	for _, change := range []string{"earlier-failure", "application-missing", "application-changed", "unchanged", "schema-2"} {
		t.Run(change, func(t *testing.T) {
			a, s, _, header, data := archiveFixture(t)
			r := publishSnapshotFixture(t, a, s, header, data)
			recordVerificationFixture(t, a, s, r, "integrity", "")
			var failed BackupVerificationStatus
			testutil.Must(t, s.get("verification/"+r.BackupID, &failed))
			recordVerificationFixture(t, a, s, r, "", "integrity_check")
			app := ApplicationVerification{Schema: 1, ID: testutil.ID(t, "n"), ArchiveID: a.identity.ID, BackupID: r.BackupID, SnapshotSHA256: r.Header.SHA256, Capture: r.Header.Attempt, Result: "passed"}
			app.ContractSHA256 = restoreCheckContract(app.Checker)
			appPath := "control/verification/" + app.ID + ".json"
			testutil.Must(t, a.dir.WriteJSON(appPath, app, false))
			state, c := reconstructForTakeover(t, a)
			manifest, err := state.recoveryManifest()
			testutil.Must(t, err)
			if manifest.Schema != 3 || manifest.HistorySHA256 == "" {
				t.Fatal("missing full verification history digest")
			}
			switch change {
			case "earlier-failure":
				testutil.Must(t, os.Remove(filepath.Join(a.dir.File().Name(), "control/verification", failed.Last.ID+".json")))
			case "application-missing":
				testutil.Must(t, os.Remove(filepath.Join(a.dir.File().Name(), appPath)))
			case "application-changed":
				app.Result = "validation-failed"
				testutil.Must(t, a.dir.WriteJSON(appPath, app, true))
			case "schema-2", "unchanged":
				if change == "schema-2" {
					manifest.Schema, manifest.HistorySHA256 = 2, ""
					testutil.Must(t, state.put("recovery_report", manifest))
				}
				testutil.Must(t, preflightRecoveredCatalog(state.directory, a.dir.File().Name(), c))
				testutil.Must(t, a.claimRecoveredWriter(state, c))
				return
			}
			requireRecoveryRefusal(t, a, state, c, mixedRecoveryVerification)
		})
	}
}
