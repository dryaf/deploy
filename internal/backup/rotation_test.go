//go:build linux

package backup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/backup/source"
	"github.com/dryaf/deploy/internal/config"
	notify "github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/safefs"
	"github.com/dryaf/deploy/internal/testutil"
)

const lifecycleFile = ".local/state/deploy/backup-worker/lifecycle.json"

func declaredLifecycleFixture(t *testing.T) (*safefs.Directory, *backupState, WorkerSetupJournal, WorkerInstallation, workerLifecycleRequest) {
	t.Helper()
	home, _, _ := sourceExpansionFixture(t)
	root, err := safefs.Open(home)
	testutil.Must(t, err)
	t.Cleanup(func() { root.Close() })
	var setup WorkerSetupJournal
	testutil.Must(t, root.ReadJSON(backupSetupFile, &setup))
	c, err := loadInstalledWorker(home)
	testutil.Must(t, err)
	state, err := openInstalledBackupState(home, false)
	testutil.Must(t, err)
	t.Cleanup(func() { state.Close() })
	src := c.Sources[0]
	bin := t.TempDir()
	testutil.Must(t, os.WriteFile(filepath.Join(bin, "systemctl"), []byte(`#!/bin/sh
echo "$*" >> "$LIFECYCLE_LOG"
case "$*" in *is-enabled*) echo enabled;; *show*) echo loaded;; esac
`), 0700))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("LIFECYCLE_LOG", filepath.Join(bin, "calls"))
	return root, state, setup, c, workerLifecycleRequest{Operation: "rotate-key-prepare", Source: src.Alias, Endpoint: &rotationEndpoint{Host: src.Host, User: src.User, Port: src.Port}}
}

func requireNoLifecycleMutation(t *testing.T, root *safefs.Directory, s *backupState) {
	t.Helper()
	var mode string
	testutil.Must(t, s.get("mode", &mode))
	var l workerLifecycleJournal
	if mode != "writer" || !os.IsNotExist(root.ReadJSON(lifecycleFile, &l)) {
		t.Fatal("preflight changed worker or journal")
	}
	calls, err := os.ReadFile(os.Getenv("LIFECYCLE_LOG"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if strings.Contains(string(calls), " stop ") || strings.Contains(string(calls), " disable ") {
		t.Fatal("preflight stopped units")
	}
}

func TestBackupUninstallEndpointPreflight(t *testing.T) {
	for _, change := range []string{"host", "user", "port", "missing"} {
		t.Run(change, func(t *testing.T) {
			root, s, setup, c, _ := declaredLifecycleFixture(t)
			admins := map[string]config.ServerConfig{}
			for _, src := range c.Sources {
				admins[src.Alias] = config.ServerConfig{Host: src.Host, User: src.User, SSHPort: src.Port}
			}
			alias := c.Sources[len(c.Sources)-1].Alias
			admin := admins[alias]
			switch change {
			case "host":
				admin.Host = "changed.invalid"
			case "user":
				admin.User += "2"
			case "port":
				admin.SSHPort++
			}
			admins[alias] = admin
			if change == "missing" {
				delete(admins, alias)
			}
			_, err := uninstallWorkerUsing(context.Background(), admins, setup.Declaration.DesiredHash, func(req workerLifecycleRequest) (workerLifecycleJournal, error) {
				return workerLifecycleJournal{}, workerLifecycle(root.File().Name(), req)
			}, nil)
			if err == nil || !strings.Contains(err.Error(), "inventory differs") {
				t.Fatal("expected endpoint refusal", err)
			}
			requireNoLifecycleMutation(t, root, s)
		})
	}
}

func TestBackupRotationRejectsUnownedCandidate(t *testing.T) {
	root, s, _, c, req := declaredLifecycleFixture(t)
	name := c.Sources[0].KeyFile
	raw, err := os.ReadFile(name)
	testutil.Must(t, err)
	testutil.Must(t, os.WriteFile(name+".next", raw, 0600))
	err = workerLifecycle(root.File().Name(), req)
	if err == nil || !strings.Contains(err.Error(), "candidate") {
		t.Fatal("orphaned candidate accepted", err)
	}
	requireNoLifecycleMutation(t, root, s)
	after, err := os.ReadFile(name + ".next")
	testutil.Must(t, err)
	if string(after) != string(raw) {
		t.Fatal("orphaned key was overwritten")
	}
}

func TestBackupRotationRequiresKnownTimerState(t *testing.T) {
	for _, status := range []string{"unavailable", "unknown", "disabled", "enabled-runtime"} {
		t.Run(status, func(t *testing.T) {
			root, state, _, c, req := declaredLifecycleFixture(t)
			bin := filepath.Dir(os.Getenv("LIFECYCLE_LOG"))
			t.Setenv("TIMER_STATE", status)
			testutil.Must(t, os.WriteFile(filepath.Join(bin, "systemctl"), []byte(`#!/bin/sh
echo "$*" >> "$LIFECYCLE_LOG"
if [ "$2" = is-enabled ]; then
  case "$TIMER_STATE" in
    unavailable) echo "Bus error" >&2; exit 1;;
    disabled) echo disabled; exit 1;;
    *) echo "$TIMER_STATE";;
  esac
fi
`), 0700))
			err := workerLifecycle(root.File().Name(), req)
			if status == "unavailable" || status == "unknown" {
				if err == nil || !strings.Contains(err.Error(), "enablement") {
					t.Fatal("expected timer inspection refusal", err)
				}
				requireNoLifecycleMutation(t, root, state)
				if _, err := os.Stat(c.Sources[0].KeyFile + ".next"); !os.IsNotExist(err) {
					t.Fatal("rotation candidate published before timer inspection")
				}
				return
			}
			testutil.Must(t, err)
			var j workerLifecycleJournal
			testutil.Must(t, root.ReadJSON(lifecycleFile, &j))
			if (len(j.EnabledUnits) != 0) != (status == "enabled-runtime") {
				t.Fatal("incorrect timer restart decision", j.EnabledUnits)
			}
		})
	}
}

func TestBackupRotationRetryChecksCandidate(t *testing.T) {
	root, _, _, c, req := declaredLifecycleFixture(t)
	home := root.File().Name()
	testutil.Must(t, workerLifecycle(home, req))
	var journal workerLifecycleJournal
	testutil.Must(t, root.ReadJSON(lifecycleFile, &journal))
	if _, err := rotationFingerprint(journal); err != nil {
		t.Fatal(err)
	}
	// Simulate a crash after the private file was written.
	journal.Stage = "preparing"
	testutil.Must(t, root.WriteJSON(lifecycleFile, journal, true))
	testutil.Must(t, workerLifecycle(home, req))
	var retry workerLifecycleJournal
	testutil.Must(t, root.ReadJSON(lifecycleFile, &retry))
	if retry.PublicKey != journal.PublicKey || retry.Stage != "prepared" {
		t.Fatal("retry replaced pinned candidate")
	}
	name := c.Sources[0].KeyFile
	raw, err := os.ReadFile(name)
	testutil.Must(t, err)
	testutil.Must(t, os.WriteFile(name+".next", raw, 0600))
	if workerLifecycle(home, req) == nil {
		t.Fatal("accepted changed candidate")
	}
	keys, err := safefs.Open(filepath.Dir(name))
	testutil.Must(t, err)
	defer keys.Close()
	_, retry.PublicKey, err = privateKeyPublic(keys, filepath.Base(name))
	testutil.Must(t, err)
	testutil.Must(t, root.WriteJSON(lifecycleFile, retry, true))
	if workerLifecycle(home, req) == nil {
		t.Fatal("accepted identical candidate fingerprint")
	}
}

func TestBackupRotationPreservesActiveQualification(t *testing.T) {
	root, s, j, c, req := declaredLifecycleFixture(t)
	home := root.File().Name()
	proof := activationProofFixture(t, s, j, c, time.Now().UTC().Add(-time.Hour))
	activate := func() error {
		_, err := activateDeclaredWorker(context.Background(), home, j.Declaration.DesiredHash, j.Declaration.HelperSHA256, activationDependencies{
			validate: func(c WorkerInstallation, s *backupState) ([]string, error) {
				return workerPolicyActivationUnits(c, false), nil
			},
			unitsActive: func(context.Context, []string) (bool, error) { return true, nil },
		})
		return err
	}
	testutil.Must(t, activate())
	var before backupQualificationBindingRecord
	testutil.Must(t, s.get("qualification_binding", &before))
	changed := before
	changed.Binding = strings.Repeat("b", 64)
	testutil.Must(t, s.put("qualification_binding", changed))
	if workerLifecycle(home, req) == nil {
		t.Fatal("accepted unrelated qualification drift")
	}
	requireNoLifecycleMutation(t, root, s)
	testutil.Must(t, s.put("qualification_binding", before))
	testutil.Must(t, workerLifecycle(home, req))
	var journal workerLifecycleJournal
	testutil.Must(t, root.ReadJSON(lifecycleFile, &journal))
	fp, err := rotationFingerprint(journal)
	testutil.Must(t, err)
	req.Operation = "rotate-key-finish"
	req.Results = []source.SourceEnrollmentResult{{Schema: 1, SourceID: journal.Source.SourceID, WorkerID: c.WorkerID, Fingerprint: fp}}
	finish := func() error {
		return workerLifecycleUsing(home, req, func(source.WorkerSource, config.WorkerTimeouts) error { return nil })
	}
	testutil.Must(t, finish())
	testutil.Must(t, activate())
	// A completed rotation by an older helper leaves the old binding.
	// Its journal may explain that one change, never unrelated drift.
	testutil.Must(t, s.put("qualification_binding", changed))
	if activate() == nil {
		t.Fatal("completed rotation masked unrelated drift")
	}
	testutil.Must(t, s.put("qualification_binding", before))
	testutil.Must(t, activate())
	var repaired backupQualificationBindingRecord
	testutil.Must(t, s.get("qualification_binding", &repaired))
	if repaired.Binding == before.Binding || repaired.Proof != before.Proof {
		t.Fatal("completed rotation was not reconciled")
	}
	// Resume on both sides of the binding update after setup.json changed.
	testutil.Must(t, root.WriteJSON(lifecycleFile, journal, true))
	testutil.Must(t, s.put("qualification_binding", before))
	testutil.Must(t, finish())
	testutil.Must(t, root.WriteJSON(lifecycleFile, journal, true))
	testutil.Must(t, finish())
	testutil.Must(t, activate())
	var after backupQualificationBindingRecord
	var retained WorkerQualification
	testutil.Must(t, s.get("qualification_binding", &after))
	testutil.Must(t, s.get("qualification", &retained))
	if before.Binding == after.Binding || before.Proof != after.Proof || notify.Hash(retained) != notify.Hash(proof) {
		t.Fatal("rotation lost or renewed qualification evidence")
	}
}
