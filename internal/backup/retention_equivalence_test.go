//go:build linux

package backup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/testutil"
)

// RET-12: identical policy and protection decisions through the maintenance
// entry point and explicit operator pruning. Real archive publication, SQLite
// validation and filesystem deletion; enrollment/source observations are F.
func TestBackupRetentionAutomaticManualEquivalence(t *testing.T) {
	for _, pinned := range []bool{false, true} {
		for _, automatic := range []bool{false, true} {
			name := map[bool]string{false: "manual", true: "automatic"}[automatic] + map[bool]string{false: "/unprotected", true: "/pinned"}[pinned]
			t.Run(name, func(t *testing.T) {
				a, s, c, old, newest := automaticRetentionFixture(t)
				if pinned {
					testutil.Must(t, a.updateControl(s, func(control *ArchiveControl) error {
						control.Pins[old.BackupID] = "manual/equivalence"
						return nil
					}))
				}
				now := time.Now().UTC()
				filter := ArchiveFilter{Source: newest.Header.Attempt.SourceID, Instance: newest.Header.Attempt.Service, Generation: newest.Header.Generation}
				preview, err := a.prune(s, filter, false, now)
				testutil.Must(t, err)
				eligible := map[string]bool{}
				for _, row := range preview.Candidates {
					eligible[row.Receipt.BackupID] = row.Delete
				}
				if eligible[old.BackupID] == pinned || eligible[newest.BackupID] {
					t.Fatal("manual preview violated pin/newest protection", eligible)
				}
				for repeat := 0; repeat < 2; repeat++ {
					if automatic {
						err = runScheduledMaintenance(context.Background(), c, s, a)
					} else {
						_, err = a.prune(s, filter, true, now)
					}
					testutil.Must(t, err)
					requireBundle(t, a, old, pinned)
					requireBundle(t, a, newest, true)
				}
				for _, receipt := range []SnapshotReceipt{old, newest} {
					if eligible[receipt.BackupID] {
						continue
					}
					dest := filepath.Join(t.TempDir(), "restored")
					_, err = a.pull(receipt, dest, fixtureValidator)
					testutil.Must(t, err)
					if testutil.DatabaseValue(t, filepath.Join(dest, "database.db")) != "archived" {
						t.Fatal("pruning damaged protected application data")
					}
				}
				listing, err := a.scan(100)
				testutil.Must(t, err)
				want := 1
				if pinned {
					want++
				}
				if !listing.Complete || len(listing.Entries) != want {
					t.Fatal("physical archive disagrees with preview", listing)
				}
				var control ArchiveControl
				testutil.Must(t, s.get("control", &control))
				if pinned && control.Pins[old.BackupID] != "manual/equivalence" {
					t.Fatal("pruning changed protection evidence")
				}
				if automatic && control.RetentionPasses[latestSnapshotKey(newest)].BackupID != newest.BackupID {
					t.Fatal("automatic maintenance did not retain its consumed capture")
				}
				if _, err = os.Stat(filepath.Join(a.dir.File().Name(), receiptPath(newest), "receipt.json")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
