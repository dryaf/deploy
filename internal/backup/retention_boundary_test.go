//go:build linux

package backup

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/testutil"
)

// RET-03: deterministic time at the production pruning boundary, with actual
// SQLite payload validation, file deletion and restoration. Source/time inputs
// are synthetic (F); no host clock or production timestamp override is used.
func TestBackupRetentionAgeBoundaryArchive(t *testing.T) {
	for _, delta := range []time.Duration{-time.Nanosecond, 0, time.Nanosecond} {
		t.Run(delta.String(), func(t *testing.T) {
			a, s, _, header, data := archiveFixture(t)
			pinned := publishSnapshotFixture(t, a, s, header, data)
			header.Attempt.CaptureSequence++
			target := publishSnapshotFixture(t, a, s, header, data)
			header.Attempt.CaptureSequence++
			newest := publishSnapshotFixture(t, a, s, header, data)
			testutil.Must(t, a.updateControl(s, func(c *ArchiveControl) error {
				c.Pins[pinned.BackupID] = "manual/age-boundary"
				c.Retention = &config.RetentionConfig{KeepLast: 1, MaxAge: "1h"}
				key := instanceKey(header.Attempt.SourceID, header.Attempt.Service)
				instance := c.Instances[key]
				instance.Generation = header.Generation
				c.Instances[key] = instance
				return nil
			}))
			now := target.ReceivedAt.Add(time.Hour + delta)
			preview, err := a.prune(s, ArchiveFilter{}, false, now)
			testutil.Must(t, err)
			for _, candidate := range preview.Candidates {
				if candidate.Receipt.BackupID == target.BackupID && candidate.Delete != (delta > 0) {
					t.Fatal("age boundary preview", candidate)
				}
			}
			_, err = a.prune(s, ArchiveFilter{}, true, now)
			testutil.Must(t, err)
			_, err = os.Stat(filepath.Join(a.dir.File().Name(), receiptPath(target)))
			if delta > 0 && !os.IsNotExist(err) || delta <= 0 && err != nil {
				t.Fatal("actual deletion disagrees with inclusive age protection", err)
			}
			retained := []SnapshotReceipt{pinned, newest}
			if delta <= 0 {
				retained = append(retained, target)
			}
			for _, receipt := range retained {
				destination := filepath.Join(t.TempDir(), "restore")
				_, err = a.pull(receipt, destination, fixtureValidator)
				testutil.Must(t, err)
				if testutil.DatabaseValue(t, filepath.Join(destination, "database.db")) != "archived" {
					t.Fatal("age pruning damaged protected data")
				}
			}
			listing, err := a.scan(100)
			testutil.Must(t, err)
			if !listing.Complete || len(listing.Entries) != len(retained) {
				t.Fatal("archive differs from expected retained set", listing)
			}
			var count int
			testutil.Must(t, s.db.QueryRow("SELECT count(*) FROM bundles").Scan(&count))
			if count != len(retained) {
				t.Fatal("catalog lost agreement with physical bundles", count)
			}
		})
	}
}
