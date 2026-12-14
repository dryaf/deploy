package backup

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/backup/source"
	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/notification/install"
	notify "github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/safefs"
	"github.com/dryaf/deploy/internal/testutil"
)

func activationProofFixture(t *testing.T, s *backupState, j WorkerSetupJournal, c WorkerInstallation, at time.Time) WorkerQualification {
	t.Helper()
	d := backupQualificationDraft{CreatedAt: at, Checks: map[string]backupQualificationObservation{}}
	for _, name := range workerQualificationChecks(c) {
		d.Checks[name] = backupQualificationObservation{Result: "passed", EvidenceHash: strings.Repeat("a", 64)}
	}
	proof := backupDraftProof(d, c)
	binding, err := backupQualificationBinding(j, c)
	testutil.Must(t, err)
	testutil.Must(t, s.put("qualification", proof))
	testutil.Must(t, s.put("qualification_binding", backupQualificationBindingRecord{1, binding, notify.Hash(proof)}))
	return proof
}

func TestDeclaredActivationRefreshesOnlyPendingEvidence(t *testing.T) {
	home, s, j := manualRunFixture(t)
	c, err := loadInstalledWorker(home)
	testutil.Must(t, err)
	ctx := context.Background()
	desired, helper := j.Declaration.DesiredHash, j.Declaration.HelperSHA256
	activationProofFixture(t, s, j, c, time.Now().UTC())
	run := WorkerRun{Complete: true, ConfigHash: c.ConfigHash, FinishedAt: time.Now().UTC()}
	testutil.Must(t, s.put("run", run))
	active := false
	failure := errors.New("manager interrupted")
	deps := activationDependencies{
		validate: func(c WorkerInstallation, s *backupState) ([]string, error) {
			return validateWorkerActivation(c, s, nil, func(source.WorkerSource, config.WorkerTimeouts) error { return nil })
		},
		unitsActive: func(context.Context, []string) (bool, error) { return active, nil },
		enable:      func(context.Context, []string) error { return failure },
	}
	activate := func() error { _, err := activateDeclaredWorker(ctx, home, desired, helper, deps); return err }
	if err = activate(); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	run.FinishedAt = time.Now().UTC().Add(-2 * time.Hour)
	testutil.Must(t, s.put("run", run))
	if err = activate(); err == nil || !strings.Contains(err.Error(), "recent successful") {
		t.Fatal("expired run accepted", err)
	}
	starts := 0
	refresh := func() error {
		_, err := requestDeclaredBackup(ctx, home, desired, helper, manualBackupDependencies{
			stopped: func(context.Context, string, backupActivityUnit) (bool, error) { return true, nil },
			start:   func(context.Context) error { starts++; return nil },
		})
		return err
	}
	testutil.Must(t, refresh())
	if starts != 1 || requireNoPendingDeclaredActivation(s) == nil {
		t.Fatal("refresh cleared activation or skipped run")
	}
	run.FinishedAt = time.Now().UTC()
	testutil.Must(t, s.put("run", run))
	if err = refresh(); err == nil || starts != 1 {
		t.Fatal("unnecessary repeat run", err)
	}
	deps.enable = func(context.Context, []string) error { active = true; return nil }
	testutil.Must(t, activate())
}

func TestDeclaredActivationRenewsExpiredQualification(t *testing.T) {
	home, s, j, c := declaredQualificationFixture(t)
	ctx := context.Background()
	desired, helper := j.Declaration.DesiredHash, j.Declaration.HelperSHA256
	original := activationProofFixture(t, s, j, c, time.Now().UTC().Add(-8*24*time.Hour))
	a := declaredActivation{Version: 1, Desired: desired, Runtime: notify.Hash(c), Proof: notify.Hash(original), Units: workerPolicyActivationUnits(c, false)}
	testutil.Must(t, s.put("declared_activation", a))
	qualify := func(action string, observation install.QualificationObservation) (install.QualificationSession, error) {
		return QualifyDeclaredWorker(ctx, home, desired, helper, action, observation)
	}
	for _, field := range []string{"runtime", "units", "proof", "desired"} {
		bad := a
		switch field {
		case "runtime":
			bad.Runtime = strings.Repeat("c", 64)
		case "units":
			bad.Units = nil
		case "proof":
			bad.Proof = strings.Repeat("a", 64)
		case "desired":
			bad.Desired = strings.Repeat("b", 64)
		}
		testutil.Must(t, s.put("declared_activation", bad))
		if _, err := qualify("begin", install.QualificationObservation{}); err == nil {
			t.Fatal("renewal accepted changed", field)
		}
	}
	testutil.Must(t, s.put("declared_activation", a))
	activate := func() error {
		_, err := activateDeclaredWorker(ctx, home, desired, helper, activationDependencies{
			unitsActive: func(context.Context, []string) (bool, error) { return true, nil },
		})
		return err
	}
	for i := range 2 {
		if activate() == nil {
			t.Fatal("stale or partial qualification activated worker")
		}
		draft, err := qualify("begin", install.QualificationObservation{})
		testutil.Must(t, err)
		_, err = qualify("observe", install.QualificationObservation{Session: draft.ID, Scope: "backup", ID: draft.Checks[i].ID, Result: "passed", EvidenceHash: strings.Repeat("d", 64)})
		testutil.Must(t, err)
		for range 2 {
			result, err := qualify("commit", install.QualificationObservation{Session: draft.ID})
			testutil.Must(t, err)
			if !result.Recorded || result.EvidenceComplete != (i == 1) {
				t.Fatal("commit replay changed qualification")
			}
		}
		if requireNoPendingDeclaredActivation(s) == nil {
			t.Fatal("renewal cleared pending activation")
		}
	}
	var saved declaredActivation
	testutil.Must(t, s.get("declared_activation_history/"+a.Proof, &saved))
	if notify.Hash(saved) != notify.Hash(a) {
		t.Fatal("lost original authority")
	}
	testutil.Must(t, activate())
	testutil.Must(t, requireNoPendingDeclaredActivation(s))
}

func TestDeclaredActivationAfterTrustOnlyUpdate(t *testing.T) {
	home, s, j, c := declaredQualificationFixture(t)
	d := j.Declaration
	starts := 0
	active := false
	activate := func() error {
		_, err := activateDeclaredWorker(context.Background(), home, d.DesiredHash, d.HelperSHA256, activationDependencies{
			validate: func(c WorkerInstallation, _ *backupState) ([]string, error) {
				return workerPolicyActivationUnits(c, false), nil
			},
			unitsActive: func(context.Context, []string) (bool, error) { return active, nil },
			enable:      func(context.Context, []string) error { active = true; starts++; return nil },
		})
		return err
	}
	activationProofFixture(t, s, j, c, time.Now().UTC())
	testutil.Must(t, activate())
	// Model a staged update that changes only the contents of known_hosts.
	// The declaration, trust file path, worker ID and runtime all remain equal.
	active = false
	testutil.Must(t, s.put("installation", "staged-awaiting-qualification"))
	if activate() == nil {
		t.Fatal("a changed installation marker alone must not replace a completed activation")
	}
	dir, err := safefs.Open(filepath.Join(home, ".local/state/deploy/backup-worker"))
	testutil.Must(t, err)
	defer dir.Close()
	j.Updating = true
	j.RequestHash = notify.Hash("updated source trust")
	testutil.Must(t, commitWorkerSetupRequest(dir, &j, WorkerSetupRequest{Declaration: d}))
	if err := activate(); err == nil || !strings.Contains(err.Error(), "qualification inputs") {
		t.Fatal("previous proof accepted after update", err)
	}
	activationProofFixture(t, s, j, c, time.Now().UTC())
	testutil.Must(t, activate())
	testutil.Must(t, activate())
	if starts != 2 {
		t.Fatal("expected one activation per committed installation", starts)
	}
}
