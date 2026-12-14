//go:build linux && backupintegration

package backup

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/dryaf/deploy/internal/safefs"
	"github.com/dryaf/deploy/internal/testutil"
	"github.com/dryaf/deploy/internal/ui"
)

// Run the production bootstrap and recovery binary with a local SSH stand-in.
// A fresh replacement must remain eligible for setup after reconstruction.
func TestBackupRecoveryRemoteFreshHost(t *testing.T) {
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skip("unsupported worker architecture")
	}
	base := t.TempDir()
	build := exec.Command("go", "build", "-o", filepath.Join(base, "deploy-linux-"+runtime.GOARCH), "./cmd/deploy")
	build.Dir = "../.."
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	a, s, _, header, data := archiveFixture(t)
	receipt := publishSnapshotFixture(t, a, s, header, data)
	home := filepath.Join(base, "fresh worker's home")
	state := filepath.Join(home, ".local/state/deploy/backup-worker/state")
	testutil.Must(t, os.MkdirAll(filepath.Dir(state), 0700))
	testutil.Must(t, os.WriteFile(filepath.Join(base, "ssh"), []byte(`#!/bin/sh
for last do :; done
HOME="$WORKER_HOME" TMPDIR="$WORKER_HOME" exec /bin/sh -c "$last"
`), 0700))
	t.Setenv("WORKER_HOME", home)
	t.Setenv("PATH", base+":"+os.Getenv("PATH"))
	prior := ui.ServersFile
	defer func() { ui.ServersFile = prior }()
	ui.ServersFile = filepath.Join(base, "servers.yaml")
	testutil.Must(t, os.WriteFile(ui.ServersFile, []byte(`version: 3
servers:
  replacement:
    host: replacement.example
    user: worker
    backup_worker:
      sources: [app]
      schedule: daily
      notifications: {enabled: false}
  app: {host: app.example, user: deploy}
`), 0600))
	t.Setenv("XDG_DATA_HOME", base)
	parent := filepath.Join(base, "deploy/backup-worker")
	testutil.Must(t, os.MkdirAll(parent, 0700))
	testutil.Must(t, os.Rename(a.dir.File().Name(), filepath.Join(parent, "archive")))
	for _, flags := range [][]string{{"--scan"}, {"--apply", "--state-dir", state}} {
		args := append([]string{"recover", "--artifacts", base}, flags...)
		testutil.Must(t, RunCLI(append(args, "replacement")))
	}
	root, err := safefs.Open(home)
	testutil.Must(t, err)
	defer root.Close()
	testutil.Must(t, checkDeclarativeReservation(root, true))
	leftovers, err := filepath.Glob(filepath.Join(home, "deploy-backup-bootstrap-*"))
	testutil.Must(t, err)
	if len(leftovers) != 0 {
		t.Fatal("temporary helper retained", leftovers)
	}
	t.Run("restore", func(t *testing.T) {
		// After setup, the everyday restore command uses the installed helper.
		helper := filepath.Join(home, ".local/lib/deploy/backup-worker/deploy")
		testutil.Must(t, os.MkdirAll(filepath.Dir(helper), 0700))
		testutil.Must(t, os.Rename(filepath.Join(base, "deploy-linux-"+runtime.GOARCH), helper))
		out, err := exec.Command(helper, "--servers", ui.ServersFile, "restore", "--json").CombinedOutput()
		if err != nil || !bytes.Contains(out, []byte(receipt.BackupID)) {
			t.Fatal(err, string(out))
		}
		// Exercise the interactive picker with an actual terminal and an
		// existing destination. The second answer must retry only the path.
		picker := exec.Command("python3", "-I", "-c", `import os,pty,subprocess,sys
master, slave=pty.openpty()
try:
    p=subprocess.Popen(sys.argv[1:],stdin=slave)
    os.write(master,b"9\n1\n.\n\n")
    sys.exit(p.wait(timeout=45))
finally:
    os.close(slave)
    os.close(master)
`, helper, "--servers", ui.ServersFile, "restore")
		picker.Dir = base
		if b, err := picker.CombinedOutput(); err != nil || !bytes.Contains(b, []byte(receipt.BackupID)) {
			t.Fatal(err, string(b))
		}
		if testutil.DatabaseValue(t, filepath.Join(base, "restored", "database.db")) != "archived" {
			t.Fatal("wrong interactive restore")
		}
		target := filepath.Join(base, "download")
		command := func() *exec.Cmd {
			return exec.Command(helper, "--servers", ui.ServersFile, "restore", receipt.BackupID, "--output", target)
		}
		if output, err := command().CombinedOutput(); err != nil {
			t.Fatal(err, string(output))
		}
		if testutil.DatabaseValue(t, filepath.Join(target, "database.db")) != "archived" {
			t.Fatal("wrong restored database")
		}
		if err := command().Run(); err == nil {
			t.Fatal("existing destination overwritten")
		}
	})
}
