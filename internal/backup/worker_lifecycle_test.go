//go:build linux

package backup

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	deploysource "github.com/dryaf/deploy/internal/backup/source"
	"github.com/dryaf/deploy/internal/safefs"
	"github.com/dryaf/deploy/internal/testutil"
	"github.com/dryaf/deploy/internal/ui"
	"golang.org/x/crypto/ssh"
)

func TestBackupRotationUpdatesOpenSSHPublicSidecar(t *testing.T) {
	key := func() ssh.PublicKey {
		public, _, err := ed25519.GenerateKey(rand.Reader)
		testutil.Must(t, err)
		out, err := ssh.NewPublicKey(public)
		testutil.Must(t, err)
		return out
	}
	old, next, foreign := key(), key(), key()
	for _, kind := range []string{"old", "missing", "already-rotated", "foreign", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			home := t.TempDir()
			keys, err := safefs.Open(home)
			testutil.Must(t, err)
			defer keys.Close()
			file := filepath.Join(home, "app.key.pub")
			switch kind {
			case "old":
				testutil.Must(t, os.WriteFile(file, ssh.MarshalAuthorizedKey(old), 0644))
			case "already-rotated":
				testutil.Must(t, os.WriteFile(file, ssh.MarshalAuthorizedKey(next), 0600))
			case "foreign":
				testutil.Must(t, os.WriteFile(file, ssh.MarshalAuthorizedKey(foreign), 0600))
			case "symlink":
				testutil.Must(t, os.WriteFile(filepath.Join(home, "foreign"), ssh.MarshalAuthorizedKey(foreign), 0600))
				testutil.Must(t, os.Symlink("foreign", file))
			}
			err = rotatePublicKey(keys, "app.key", ssh.FingerprintSHA256(old), string(ssh.MarshalAuthorizedKey(next)))
			if kind == "foreign" || kind == "symlink" {
				if err == nil {
					t.Fatal("foreign sidecar overwritten")
				}
				body, e := os.ReadFile(file)
				testutil.Must(t, e)
				if string(body) != string(ssh.MarshalAuthorizedKey(foreign)) {
					t.Fatal("foreign sidecar changed")
				}
				return
			}
			testutil.Must(t, err)
			testutil.Must(t, rotatePublicKey(keys, "app.key", ssh.FingerprintSHA256(old), string(ssh.MarshalAuthorizedKey(next))))
			body, err := os.ReadFile(file)
			testutil.Must(t, err)
			if string(body) != string(ssh.MarshalAuthorizedKey(next)) {
				t.Fatal("OpenSSH would offer the stale identity")
			}
		})
	}
}

func TestBackupKeyRotationRecognizesDeclaredInventory(t *testing.T) {
	file := filepath.Join(t.TempDir(), "server.yaml")
	beforeFile, beforeDry := ui.ServersFile, ui.DryRun
	ui.ServersFile, ui.DryRun = file, true
	t.Cleanup(func() { ui.ServersFile, ui.DryRun = beforeFile, beforeDry })
	body := "version: 3\nservers:\n  source: {host: source.internal, user: deploy}\n  worker:\n    host: worker.internal\n    user: deploy\n    backup_worker:\n      sources: [source]\n"
	testutil.Must(t, os.WriteFile(file, []byte(body), 0600))
	testutil.Must(t, lifecycleWorkerCLI("rotate-key", []string{"--source", "source", "worker"}))
	if err := lifecycleWorkerCLI("rotate-key", []string{"--source", "missing", "worker"}); err == nil {
		t.Fatal("unknown source administrator accepted")
	}
	if err := lifecycleWorkerCLI("rotate-key", []string{"--source", "source", "source"}); err == nil {
		t.Fatal("application-only server accepted as backup worker")
	}
}

func TestBackupKeyRotationPreflight(t *testing.T) {
	for _, change := range []string{"host", "user", "port", "missing-endpoint", "pending-update", "recovery"} {
		t.Run(change, func(t *testing.T) {
			home, original, _ := sourceExpansionFixture(t)
			root, dir, _, unlock := expansionRoots(t, home)
			var j WorkerSetupJournal
			testutil.Must(t, dir.ReadJSON("setup.json", &j))
			src := original.Sources[0]
			req := workerLifecycleRequest{Operation: "rotate-key-prepare", Source: src.Alias,
				Endpoint: &rotationEndpoint{Host: src.Host, User: src.User, Port: src.Port}}
			want := "source administrator inventory changed"
			switch change {
			case "host":
				req.Endpoint.Host = "moved.invalid"
			case "user":
				req.Endpoint.User += "2"
			case "port":
				req.Endpoint.Port++
			case "missing-endpoint":
				req.Endpoint = nil
			case "pending-update":
				original.Sources[0].Host = "moved.invalid"
				testutil.Must(t, beginWorkerSetupUpdate(root, dir, &j, original))
				want = "finish backup setup"
			case "recovery":
				j.RecoveryNeeded = true
				testutil.Must(t, dir.WriteJSON("setup.json", j, true))
				want = "finish backup setup"
			}
			unlock()
			// Even an accidentally admitted request must never reach real units.
			t.Setenv("PATH", t.TempDir())
			if err := workerLifecycle(home, req); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatal("rotation preflight", err)
			}
			if _, err := os.Stat(filepath.Join(dir.File().Name(), "lifecycle.json")); !os.IsNotExist(err) {
				t.Fatal("rotation journal created", err)
			}
			state, err := openInstalledBackupState(home, false)
			testutil.Must(t, err)
			defer state.Close()
			var mode string
			testutil.Must(t, state.get("mode", &mode))
			if mode != "writer" {
				t.Fatal("unexpected worker mode", mode)
			}
		})
	}
}

func TestBackupKeyRotationSendsAdministratorEndpoint(t *testing.T) {
	dir := t.TempDir()
	record := filepath.Join(dir, "request.json")
	testutil.Must(t, os.WriteFile(filepath.Join(dir, "ssh"), []byte("#!/bin/sh\ncat > \"$ROTATION_REQUEST\"\nexit 1\n"), 0700))
	t.Setenv("ROTATION_REQUEST", record)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	beforeFile, beforeDry := ui.ServersFile, ui.DryRun
	ui.ServersFile, ui.DryRun = filepath.Join(dir, "server.yaml"), false
	t.Cleanup(func() { ui.ServersFile, ui.DryRun = beforeFile, beforeDry })
	for extra, port := range map[string]int{"": 22, ", ssh_port: 2222": 2222} {
		body := "version: 3\nservers:\n  app: {host: app.internal, user: deploy" + extra + "}\n  worker:\n    host: worker.internal\n    user: deploy\n    backup_worker:\n      sources: [app]\n"
		testutil.Must(t, os.WriteFile(ui.ServersFile, []byte(body), 0600))
		testutil.Must(t, os.WriteFile(record, nil, 0600))
		if err := lifecycleWorkerCLI("rotate-key", []string{"--source", "app", "worker"}); err == nil {
			t.Fatal("expected interrupted preparation")
		}
		raw, err := os.ReadFile(record)
		testutil.Must(t, err)
		var req workerLifecycleRequest
		testutil.Must(t, safefs.DecodeJSON(raw, &req, safefs.MaxRecordBytes))
		if req.Operation != "rotate-key-prepare" || req.Source != "app" || req.Endpoint == nil ||
			*req.Endpoint != (rotationEndpoint{Host: "app.internal", User: "deploy", Port: port}) {
			t.Fatal("incorrect source endpoint", string(raw))
		}
	}
}

func TestBackupUninstallAfterCompletedRotation(t *testing.T) {
	home := t.TempDir()
	setupRecoveryFixture(t, home)
	root, err := safefs.Open(home)
	testutil.Must(t, err)
	defer root.Close()
	_, _, c, _ := healthyWorkerFixture(t)
	body, err := json.Marshal(c)
	testutil.Must(t, err)
	testutil.Must(t, os.WriteFile(filepath.Join(home, recoveryFixtureConfig), body, 0600))
	var setup WorkerSetupJournal
	testutil.Must(t, root.ReadJSON(".local/state/deploy/backup-worker/setup.json", &setup))
	setup.Stage = "complete"
	setup.OwnedFiles[recoveryFixtureConfig] = fmtDigest(body)
	testutil.Must(t, root.WriteJSON(".local/state/deploy/backup-worker/setup.json", setup, true))
	testutil.Must(t, root.WriteJSON(".local/state/deploy/backup-worker/lifecycle.json", workerLifecycleJournal{Schema: 1, Operation: "rotate-key", Stage: "complete", Installation: c}, false))
	bin := t.TempDir()
	testutil.Must(t, os.WriteFile(filepath.Join(bin, "systemctl"), []byte("#!/bin/sh\ncase \"$*\" in *is-enabled*) echo enabled;; *show*) echo loaded;; esac\n"), 0700))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	prepare := workerLifecycleRequest{Operation: "uninstall-prepare", RemovalTargets: installedRemovalTargets(c)}
	// An interrupted rotation must still be finished before another operation.
	testutil.Must(t, root.WriteJSON(".local/state/deploy/backup-worker/lifecycle.json", workerLifecycleJournal{Schema: 1, Operation: "rotate-key", Stage: "prepared", Installation: c}, true))
	if err = workerLifecycle(home, prepare); err == nil || !strings.Contains(err.Error(), "requires completion") {
		t.Fatalf("unfinished rotation was overwritten: %v", err)
	}
	testutil.Must(t, root.WriteJSON(".local/state/deploy/backup-worker/lifecycle.json", workerLifecycleJournal{Schema: 1, Operation: "rotate-key", Stage: "complete", Installation: c}, true))
	testutil.Must(t, workerLifecycle(home, prepare))
	testutil.Must(t, workerLifecycle(home, prepare))
	var journal workerLifecycleJournal
	testutil.Must(t, root.ReadJSON(".local/state/deploy/backup-worker/lifecycle.json", &journal))
	if journal.Stage != "prepared" || journal.Operation != "uninstall" {
		t.Fatalf("uninstall did not prepare: %+v", journal)
	}
	finish := workerLifecycleRequest{Operation: "uninstall-finish"}
	if err = workerLifecycle(home, finish); err == nil || !strings.Contains(err.Error(), "revocation acknowledgement missing") {
		t.Fatalf("missing revocation accepted: %v", err)
	}
	for _, source := range c.Sources {
		finish.Results = append(finish.Results, deploysource.SourceEnrollmentResult{SourceID: source.SourceID, WorkerID: c.WorkerID})
	}
	testutil.Must(t, workerLifecycle(home, finish))
	// Completed uninstall retries work even after the runtime file was removed.
	testutil.Must(t, workerLifecycle(home, prepare))
	testutil.Must(t, workerLifecycle(home, finish))
	testutil.Must(t, root.ReadJSON(".local/state/deploy/backup-worker/lifecycle.json", &journal))
	if journal.Stage != "complete" {
		t.Fatal("uninstall not completed")
	}
	for name := range setup.OwnedFiles {
		if _, err = os.Stat(filepath.Join(home, name)); !os.IsNotExist(err) {
			t.Fatalf("owned file remains: %s: %v", name, err)
		}
	}
	archive, err := openBackupArchive(filepath.Join(home, "archive"))
	testutil.Must(t, err)
	archive.Close()
}
