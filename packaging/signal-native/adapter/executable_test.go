//go:build deploy_signal_native

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// This runs the production ELF/CGO executable against an SDK-created encrypted
// account with synthetic identity material. Only local identity probes are used;
// this is not account provisioning or live Signal qualification.
func TestNativeExecutableRetainedAccount(t *testing.T) {
	binary := os.Getenv("DEPLOY_NATIVE_EXECUTABLE")
	if !filepath.IsAbs(binary) {
		t.Fatal("native gate must provide the freshly built executable")
	}
	dir := linkedDir(t)
	run := func(t *testing.T) ([]byte, error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, "--config", dir, "--output=json", "listAccounts")
		out, err := cmd.CombinedOutput()
		if ctx.Err() != nil {
			t.Fatal("native identity probe exceeded deadline", ctx.Err())
		}
		return out, err
	}
	healthy := func(t *testing.T) {
		t.Helper()
		out, err := run(t)
		if err != nil || !json.Valid(out) || !bytes.Contains(out, []byte(fixtureACI)) || bytes.Contains(out, []byte("fixture-private-password")) {
			t.Fatalf("native retained identity: %v %s", err, out)
		}
	}
	healthy(t)
	t.Run("SIG-11-account-lease", func(t *testing.T) {
		lock, err := os.OpenFile(filepath.Join(dir, "libsignal-v1", "lock"), os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()
		if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Fatal(err)
		}
		out, err := run(t)
		if err == nil || len(out) > 256 || strings.Contains(string(out), "fixture-private-password") {
			t.Fatalf("concurrent native owner admitted or leaked private state: %v", err)
		}
		if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); err != nil {
			t.Fatal(err)
		}
		healthy(t)
	})
	for _, name := range []string{"signal.db", "store.key"} {
		t.Run("SIG-10-retained-"+name, func(t *testing.T) {
			path := filepath.Join(dir, "libsignal-v1", name)
			original, err := os.ReadFile(path)
			if err != nil || len(original) == 0 {
				t.Fatal("missing retained native input", err)
			}
			defer os.WriteFile(path, original, 0600)
			damaged := append([]byte(nil), original...)
			damaged[0] ^= 0xff
			if err = os.WriteFile(path, damaged, 0600); err != nil {
				t.Fatal(err)
			}
			for attempt := 0; attempt < 2; attempt++ {
				out, err := run(t)
				if err == nil || len(out) > 256 || bytes.Contains(out, []byte("fixture-private-password")) {
					t.Fatalf("damaged account admitted or leaked: %v", err)
				}
				retained, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(retained, damaged) {
					t.Fatal("refusal rewrote retained native evidence", err)
				}
			}
			if err = os.WriteFile(path, original, 0600); err != nil {
				t.Fatal(err)
			}
			healthy(t)
		})
	}
	t.Run("SIG-09-incomplete-link-does-not-relink", func(t *testing.T) {
		marker := filepath.Join(dir, "libsignal-v1", "link.complete")
		complete, err := os.ReadFile(marker)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.Remove(marker); err != nil {
			t.Fatal(err)
		}
		for attempt := 0; attempt < 2; attempt++ {
			out, err := run(t)
			if err == nil || len(out) > 256 || strings.Contains(string(out), "sgnl:") {
				t.Fatalf("incomplete link admitted or restarted: %v", err)
			}
			if _, err = os.Stat(marker); !os.IsNotExist(err) {
				t.Fatal("identity probe replaced the missing completion marker", err)
			}
		}
		if err = os.WriteFile(marker, complete, 0600); err != nil {
			t.Fatal(err)
		}
		healthy(t)
	})
	healthy(t)
}

// Export only synthetic SDK-created state into the build's disposable directory
// so the Deploy relay gate can execute the exact same native ELF against it.
func TestExportNativeRelayFixture(t *testing.T) {
	destination := os.Getenv("DEPLOY_NATIVE_ACCOUNT_FIXTURE")
	if !filepath.IsAbs(destination) {
		t.Fatal("build must provide a disposable native account fixture directory")
	}
	source := linkedDir(t)
	if err := os.CopyFS(destination, os.DirFS(source)); err != nil {
		t.Fatal(err)
	}
	if err := filepath.Walk(destination, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		mode := os.FileMode(0600)
		if info.IsDir() {
			mode = 0700
		}
		return os.Chmod(path, mode)
	}); err != nil {
		t.Fatal(err)
	}
}
