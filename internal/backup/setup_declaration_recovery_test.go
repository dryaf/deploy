package backup

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/safefs"
	"github.com/dryaf/deploy/internal/testutil"
)

func TestDeclaredRecoveryReservationRequiresReconstructedState(t *testing.T) {
	for _, kind := range []string{"recovery", "custom-state", "ordinary-apply", "writer", "incomplete", "wrong-archive", "missing-control", "existing-runtime", "lost-journal"} {
		t.Run(kind, func(t *testing.T) {
			home := t.TempDir()
			paths := config.WorkerPaths{}
			if kind == "custom-state" {
				paths.State = "~/recovered/state"
			}
			layout, err := ResolveInstallationPaths(home, "", "", "", paths)
			testutil.Must(t, err)
			testutil.Must(t, os.MkdirAll(filepath.Dir(layout.State), 0700))
			state, err := openBackupState(layout.State, true)
			testutil.Must(t, err)
			mode := "recovery"
			if kind == "writer" {
				mode = "writer"
			}
			control := ArchiveControl{ArchiveID: testutil.ID(t, "a"), WriterID: testutil.ID(t, "w"), Epoch: 2}
			report := ArchiveListing{Schema: 1, ArchiveID: control.ArchiveID, Complete: kind != "incomplete"}
			if kind == "wrong-archive" {
				report.ArchiveID = testutil.ID(t, "a")
			}
			testutil.Must(t, state.put("mode", mode))
			testutil.Must(t, state.put("recovery_report", report))
			if kind != "missing-control" {
				testutil.Must(t, state.put("recovered_control", control))
			}
			testutil.Must(t, state.Close())
			if kind == "existing-runtime" {
				testutil.Must(t, os.MkdirAll(filepath.Dir(layout.Runtime), 0700))
				testutil.Must(t, os.WriteFile(layout.Runtime, []byte("foreign"), 0600))
			}
			if kind == "lost-journal" {
				lock := filepath.Join(home, ".local/state/deploy/locks/backup-worker-setup.lock")
				testutil.Must(t, os.MkdirAll(filepath.Dir(lock), 0700))
				testutil.Must(t, os.WriteFile(lock, nil, 0600))
			}
			root, err := safefs.Open(home)
			testutil.Must(t, err)
			defer root.Close()
			desired := config.DesiredWorkers{Backup: &config.BackupDeclaration{Paths: paths}}
			hash, err := desired.Fingerprint()
			testutil.Must(t, err)
			err = checkDeclarativeReservation(root, kind != "ordinary-apply", &SetupDeclaration{Version: 2, Home: home, Paths: &layout, Desired: &desired, DesiredHash: hash})
			allowed := kind == "recovery" || kind == "custom-state"
			if (err == nil) != allowed {
				t.Fatal("incorrect recovery admission", kind, err)
			}
			if kind == "existing-runtime" {
				body, e := os.ReadFile(layout.Runtime)
				testutil.Must(t, e)
				if string(body) != "foreign" {
					t.Fatal("foreign runtime changed")
				}
			}
		})
	}
}
