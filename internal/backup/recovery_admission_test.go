//go:build linux

package backup

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dryaf/deploy/internal/safefs"
	"github.com/dryaf/deploy/internal/testutil"
)

func TestBackupTakeoverRetryRevalidatesCatalog(t *testing.T) {
	for _, phase := range []string{"takeover-intent", "takeover-identity", "takeover-checkpoint"} {
		t.Run(phase, func(t *testing.T) {
			root := t.TempDir()
			runBackupCrashChild(t, "TestBackupTakeoverCrashChild", root, phase)
			dir, err := safefs.Open(root)
			testutil.Must(t, err)
			defer dir.Close()
			var plan takeoverCrashPlan
			testutil.Must(t, dir.ReadJSON("takeover-plan.json", &plan))
			a, err := openBackupArchive(filepath.Join(root, "archive"))
			testutil.Must(t, err)
			defer a.Close()
			state, err := openBackupState(filepath.Join(root, "recovered"), false)
			testutil.Must(t, err)
			defer state.Close()
			before := a.identity
			testutil.Must(t, preflightRecoveredCatalog(filepath.Join(root, "recovered"), filepath.Join(root, "archive"), plan.Config))
			_, err = state.db.Exec("DELETE FROM bundles")
			testutil.Must(t, err)
			if err = a.claimRecoveredWriter(state, plan.Config); err == nil || !strings.Contains(err.Error(), "lacks published bundles") {
				t.Fatal("accepted incomplete catalog", err)
			}
			var mode string
			testutil.Must(t, state.get("mode", &mode))
			if a.identity != before || mode != "recovery" {
				t.Fatal("advanced takeover after validation failed")
			}
		})
	}
}

func TestBackupTakeoverAdmission(t *testing.T) {
	for _, reason := range []string{"disabled", "shared", "incoming"} {
		t.Run(reason, func(t *testing.T) {
			a, s, _, header, data := archiveFixture(t)
			publishSnapshotFixture(t, a, s, header, data)
			path := filepath.Join(t.TempDir(), "state")
			archive := a.dir.File().Name()
			testutil.Must(t, RunCLI([]string{"recover", "--local", "--archive", archive, "--apply", "--state-dir", path}))
			before := a.identity
			config := WorkerInstallation{WorkerID: testutil.ID(t, "w"), ArchiveID: a.identity.ID, ConfigHash: strings.Repeat("b", 64)}
			want := mixedRecoveryReporting
			if reason == "incoming" {
				testutil.Must(t, os.Mkdir(filepath.Join(archive, ".incoming", "pending"), 0700))
				want = pendingRecoveryUploads
			} else {
				config.Policy.Notifications.Mode = reason
			}
			for _, candidate := range []WorkerInstallation{{Policy: config.Policy}, config} {
				if err := preflightRecoveredCatalog(path, archive, candidate); err == nil || err.Error() != want {
					t.Fatal("preflight", candidate.WorkerID, err)
				}
			}
			state, err := openBackupState(path, false)
			testutil.Must(t, err)
			defer state.Close()
			if err = a.claimRecoveredWriter(state, config); err == nil || err.Error() != want {
				t.Fatal("writer admission", err)
			}
			if a.identity != before {
				t.Fatal("archive identity changed")
			}
		})
	}
}

func TestBackupRecoveryInterruptedUpload(t *testing.T) {
	root := t.TempDir()
	runBackupCrashChild(t, "TestBackupPublicationCrashChild", root, "payload-synced")
	path := filepath.Join(root, "reconstructed")
	archive := filepath.Join(root, "archive")
	if err := RunCLI([]string{"recover", "--local", "--archive", archive, "--apply", "--state-dir", path}); err == nil {
		t.Fatal("accepted interrupted upload")
	}
	state, err := openBackupState(path, false)
	testutil.Must(t, err)
	defer state.Close()
	var report recoveryManifest
	testutil.Must(t, state.get("recovery_report", &report))
	var control ArchiveControl
	if report.Complete || report.Incoming == 0 || len(report.Diagnostics) == 0 || state.get("recovered_control", &control) == nil {
		t.Fatal("unexpected recovery evidence", report)
	}
}

func TestBackupRecoveryRequestIdentity(t *testing.T) {
	dir, err := safefs.Open(t.TempDir())
	testutil.Must(t, err)
	defer dir.Close()
	request := WorkerSetupRequest{Schema: 1, Operation: "apply", Recover: true, Fenced: true, Image: "original"}
	ordinary := request
	ordinary.Recover, ordinary.Fenced = false, false
	j := WorkerSetupJournal{Stage: "prepared", RequestHash: workerSetupRequestHash(request)}
	if setupJournalRequestHash(j, ordinary) == j.RequestHash {
		t.Fatal("pending recovery accepted ordinary apply")
	}
	legacy := j
	legacy.Stage = "complete"
	if setupJournalRequestHash(legacy, ordinary) != legacy.RequestHash {
		t.Fatal("legacy recovery would restage")
	}
	testutil.Must(t, dir.WriteJSON("setup.json", j, false))
	testutil.Must(t, commitWorkerSetupRequest(dir, &j, request))
	var stored WorkerSetupJournal
	testutil.Must(t, dir.ReadJSON("setup.json", &stored))
	if stored.Stage != "complete" || stored.RequestHash != workerSetupRequestHash(ordinary) || setupJournalRequestHash(stored, request) != stored.RequestHash {
		t.Fatal("reapply or lost acknowledgement would restage")
	}
	request.Image = "changed"
	if setupJournalRequestHash(stored, request) == stored.RequestHash {
		t.Fatal("accepted changed takeover request")
	}
	testutil.Must(t, commitWorkerSetupRequest(dir, &stored, ordinary))
	request.Image = "original"
	if setupJournalRequestHash(stored, request) == stored.RequestHash {
		t.Fatal("ordinary installation accepted takeover")
	}
}

func TestBackupRecoveryTimeout(t *testing.T) {
	for _, args := range [][]string{{"recover", "--scan", "--timeout", "0s", "worker"}, {"recover", "--scan", "--timeout", "-1s", "worker"}, {"recover", "--scan", "--local", "--timeout", "24h"}} {
		if err := RunCLI(args); err == nil || !strings.Contains(err.Error(), "--timeout") {
			t.Fatal(args, err)
		}
	}
}

// Exercise both checks independently, as though the damage happened between
// successful preflight and the exclusive claim.
func requireRecoveryRefusal(t *testing.T, a *backupArchive, state *backupState, config WorkerInstallation, reason string) {
	t.Helper()
	before := a.identity
	var checkpoint archiveCheckpoint
	testutil.Must(t, a.dir.ReadJSON("control/recovery.json", &checkpoint))
	for _, check := range []func() error{
		func() error { return preflightRecoveredCatalog(state.directory, a.dir.File().Name(), config) },
		func() error { return a.claimRecoveredWriter(state, config) },
	} {
		if err := check(); err == nil || !strings.Contains(err.Error(), reason) {
			t.Fatalf("want refusal containing %q, got %v", reason, err)
		}
	}
	var identity ArchiveIdentity
	var current archiveCheckpoint
	var mode string
	testutil.Must(t, a.dir.ReadJSON("archive.json", &identity))
	testutil.Must(t, a.dir.ReadJSON("control/recovery.json", &current))
	testutil.Must(t, state.get("mode", &mode))
	if identity != before || !reflect.DeepEqual(current, checkpoint) || mode != "recovery" {
		t.Fatal("refusal changed writer identity, checkpoint or state mode")
	}
}

func reconstructForTakeover(t *testing.T, a *backupArchive) (*backupState, WorkerInstallation) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "recovered")
	testutil.Must(t, RunCLI([]string{"recover", "--local", "--archive", a.dir.File().Name(), "--apply", "--state-dir", path}))
	state, err := openBackupState(path, false)
	testutil.Must(t, err)
	t.Cleanup(func() { state.Close() })
	return state, WorkerInstallation{WorkerID: testutil.ID(t, "w"), ArchiveID: a.identity.ID, ConfigHash: strings.Repeat("c", 64)}
}

func TestBackupTakeoverRejectsChangedSuccessor(t *testing.T) {
	for _, damage := range []string{"pin", "epoch", "filesystem", "retired-source", "previous-digest", "control-digest", "legacy"} {
		t.Run(damage, func(t *testing.T) {
			root := t.TempDir()
			runBackupCrashChild(t, "TestBackupTakeoverCrashChild", root, "takeover-intent")
			dir, err := safefs.Open(root)
			testutil.Must(t, err)
			defer dir.Close()
			var plan takeoverCrashPlan
			testutil.Must(t, dir.ReadJSON("takeover-plan.json", &plan))
			a, err := openBackupArchive(filepath.Join(root, "archive"))
			testutil.Must(t, err)
			defer a.Close()
			state, err := openBackupState(filepath.Join(root, "recovered"), false)
			testutil.Must(t, err)
			defer state.Close()
			path := takeoverPath(plan.Config.WorkerID)
			var intent takeoverRecord
			testutil.Must(t, a.dir.ReadJSON(path, &intent))
			switch damage {
			case "pin", "retired-source", "legacy":
				var recovered ArchiveControl
				testutil.Must(t, state.get("recovered_control", &recovered))
				old, err := a.expectedTakeover(intent.Before, recovered, plan.Config, intent.At)
				testutil.Must(t, err)
				old.Control.Pins = maps.Clone(old.Control.Pins)
				old.Control.RetiredSources = maps.Clone(old.Control.RetiredSources)
				if damage == "pin" {
					delete(old.Control.Pins, plan.Baseline.BackupID)
				} else if damage == "retired-source" {
					old.Control.RetiredSources[plan.Baseline.Header.Attempt.SourceID] = "other"
				}
				testutil.Must(t, a.dir.WriteJSON(path, old, true))
				if damage == "legacy" {
					testutil.Must(t, a.claimRecoveredWriter(state, plan.Config))
				} else {
					requireRecoveryRefusal(t, a, state, plan.Config, "takeover intent conflicts")
				}
				return
			case "epoch":
				intent.After.Epoch++
			case "filesystem":
				intent.After.FilesystemID = "other"
			case "previous-digest":
				intent.PreviousSHA256 = strings.Repeat("a", 64)
			case "control-digest":
				intent.ControlSHA256 = strings.Repeat("b", 64)
			}
			testutil.Must(t, a.dir.WriteJSON(path, intent, true))
			requireRecoveryRefusal(t, a, state, plan.Config, "takeover intent conflicts")
		})
	}
}

func TestBackupTakeoverBeforeIntentRequiresOriginalCheckpoint(t *testing.T) {
	a, old, _, header, data := archiveFixture(t)
	r := publishSnapshotFixture(t, a, old, header, data)
	state, c := reconstructForTakeover(t, a)
	// A partial enrollment has a durable setup identity but no final config hash.
	partial := c
	partial.ConfigHash = ""
	testutil.Must(t, preflightRecoveredCatalog(state.directory, a.dir.File().Name(), partial))
	testutil.Must(t, a.updateControl(old, func(control *ArchiveControl) error {
		control.Pins[r.BackupID] = "manual/new"
		return nil
	}))
	if err := preflightRecoveredCatalog(state.directory, a.dir.File().Name(), partial); err == nil || err.Error() != mixedRecoveryControl {
		t.Fatal(err)
	}
	requireRecoveryRefusal(t, a, state, c, mixedRecoveryControl)
}

func TestBackupTakeoverVerificationHistory(t *testing.T) {
	for _, change := range []string{"lost", "regressed", "conflict", "local", "unchanged"} {
		t.Run(change, func(t *testing.T) {
			a, s, _, header, data := archiveFixture(t)
			r := publishSnapshotFixture(t, a, s, header, data)
			recordVerificationFixture(t, a, s, r, "", "quick_check")
			recordVerificationFixture(t, a, s, r, "integrity", "")
			state, c := reconstructForTakeover(t, a)
			var status BackupVerificationStatus
			testutil.Must(t, state.get("verification/"+r.BackupID, &status))
			if a.downloadVerificationSafe(r) == nil {
				t.Fatal("missing integrity refusal")
			}
			relative := "control/verification/" + status.Last.ID + ".json"
			switch change {
			case "lost":
				path := filepath.Join(a.dir.File().Name(), "control/verification")
				testutil.Must(t, os.Rename(path, path+"-old"))
				testutil.Must(t, os.Mkdir(path, 0700))
			case "regressed":
				testutil.Must(t, os.Rename(filepath.Join(a.dir.File().Name(), relative), filepath.Join(a.dir.File().Name(), "lost-record")))
			case "conflict":
				status.Last.ErrorKind = "execution"
				testutil.Must(t, a.dir.WriteJSON(relative, status.Last, true))
			case "local":
				_, err := state.db.Exec("DELETE FROM meta WHERE key=?", "verification/"+r.BackupID)
				testutil.Must(t, err)
			case "unchanged":
				testutil.Must(t, preflightRecoveredCatalog(state.directory, a.dir.File().Name(), c))
				testutil.Must(t, a.claimRecoveredWriter(state, c))
				if a.downloadVerificationSafe(r) == nil {
					t.Fatal("takeover cleared known integrity failure")
				}
				return
			}
			requireRecoveryRefusal(t, a, state, c, mixedRecoveryVerification)
		})
	}
}

func TestBackupTakeoverMissingLocks(t *testing.T) {
	for _, name := range []string{"writer", "bundle", "control"} {
		t.Run(name, func(t *testing.T) {
			a, s, _, header, data := archiveFixture(t)
			r := publishSnapshotFixture(t, a, s, header, data)
			state, c := reconstructForTakeover(t, a)
			if name == "bundle" {
				name = r.BackupID
			}
			path := filepath.Join(a.dir.File().Name(), ".locks", name+".lock")
			testutil.Must(t, os.Rename(path, path+".missing"))
			list, _, err := a.scanRecovery()
			if err == nil && list.Complete {
				t.Fatal("scan accepted missing lock")
			}
			requireRecoveryRefusal(t, a, state, c, invalidRecoveryLocks)
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("recovery created missing lock")
			}
		})
	}
}

func TestBackupTakeoverInterruptedPrune(t *testing.T) {
	for _, phase := range []string{"prune-trash", "prune-payload"} {
		t.Run(phase, func(t *testing.T) {
			root := t.TempDir()
			runBackupCrashChild(t, "TestBackupPruneCrashChild", root, phase)
			dir, err := safefs.Open(root)
			testutil.Must(t, err)
			defer dir.Close()
			var plan pruneCrashPlan
			testutil.Must(t, dir.ReadJSON("prune-plan.json", &plan))
			a, err := openBackupArchive(filepath.Join(root, "archive"))
			testutil.Must(t, err)
			t.Cleanup(func() {
				if a != nil {
					a.Close()
				}
			})
			state, c := reconstructForTakeover(t, a)
			intent := filepath.Join(root, "archive", "control/deletions", plan.Target.BackupID+".json")
			testutil.Must(t, os.Rename(intent, intent+".missing"))
			list, _, err := a.scanRecovery()
			testutil.Must(t, err)
			if list.Complete || list.Trash != 1 {
				t.Fatal("scan accepted unverifiable trash")
			}
			requireRecoveryRefusal(t, a, state, c, invalidRecoveryTrash)
			// A refused exclusive claim retains its lease until setup exits.
			testutil.Must(t, a.Close())
			testutil.Must(t, os.Rename(intent+".missing", intent))
			a, err = openBackupArchive(filepath.Join(root, "archive"))
			testutil.Must(t, err)
			testutil.Must(t, preflightRecoveredCatalog(state.directory, a.dir.File().Name(), c))
			testutil.Must(t, a.claimRecoveredWriter(state, c))
			testutil.Must(t, a.reconcileWorkWith(state, fixtureValidator))
			list, err = a.scan(100)
			testutil.Must(t, err)
			if !list.Complete || list.Trash != 0 || len(list.Entries) != 2 {
				t.Fatal("valid deletion did not reconcile")
			}
		})
	}
}

func TestBackupRecoveryMissingPin(t *testing.T) {
	for _, kind := range []string{"full-integrity", "application", "manual"} {
		t.Run(kind, func(t *testing.T) {
			a, original, _, header, data := archiveFixture(t)
			pinned := publishSnapshotFixture(t, a, original, header, data)
			header.Attempt.CaptureSequence++
			publishSnapshotFixture(t, a, original, header, data)
			label := kind + "/" + instanceKey(header.Attempt.SourceID, header.Attempt.Service) + "/" + header.Generation
			if kind == "application" {
				label += "/" + strings.Repeat("a", 64)
			}
			testutil.Must(t, a.updateControl(original, func(control *ArchiveControl) error {
				control.Pins[pinned.BackupID] = "historical\n" + label
				return nil
			}))
			state, c := reconstructForTakeover(t, a)
			root := a.dir.File().Name()
			testutil.Must(t, preflightRecoveredCatalog(state.directory, root, c))
			testutil.Must(t, os.Rename(filepath.Join(root, receiptPath(pinned)), filepath.Join(root, "lost")))
			list, _, err := a.scanRecovery()
			testutil.Must(t, err)
			if list.Complete || len(list.Entries) != 1 || !strings.Contains(strings.Join(list.Diagnostics, " "), missingRecoveryPin) {
				t.Fatal("did not diagnose missing pin", list.Diagnostics)
			}
			// Simulate an older reconstruction that marked only the surviving
			// files complete. Both admission checks must still reject the pin.
			list.Complete, list.Diagnostics = true, nil
			testutil.Must(t, state.put("recovery_report", list))
			_, err = state.db.Exec("DELETE FROM bundles WHERE id=?", pinned.BackupID)
			testutil.Must(t, err)
			requireRecoveryRefusal(t, a, state, c, missingRecoveryPin)
		})
	}
}
