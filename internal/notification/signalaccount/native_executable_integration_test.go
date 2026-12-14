//go:build linux && signalnativeintegration

package signalaccount

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The artifact is produced by build-signal-native.py, not a CLI impersonator.
// No command here links, resolves a phone number, receives or sends a message.
// Executing through the validated descriptor also exercises the relay's actual
// native loader/FFI contract independently of the SDK's in-process unit tests.
// PKG-10: native execution is required; an ARM cross-build alone cannot pass.
func TestNativeLibsignalExecutableContract(t *testing.T) {
	path := os.Getenv("DEPLOY_SIGNAL_NATIVE_FIXTURE")
	if path == "" {
		t.Fatal("set DEPLOY_SIGNAL_NATIVE_FIXTURE to an actual build-signal-native.py artifact")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(path), "build.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		SHA256       string `json:"executable_sha256"`
		FFI          bool   `json:"ffi_self_test_passed"`
		Tests        bool   `json:"offline_sdk_tests_run"`
		AccountTests bool   `json:"offline_elf_account_tests_run"`
	}
	if json.Unmarshal(raw, &manifest) != nil || !manifest.FFI || !manifest.Tests || !manifest.AccountTests {
		t.Fatal("artifact requires its native FFI, SDK and executable account test evidence")
	}
	native := NativeCLI{Path: path, SHA256: manifest.SHA256, Version: NativeVersion}
	file, err := native.open()
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	run := func(t *testing.T, args ...string) (string, error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "/proc/self/fd/3", args...)
		cmd.ExtraFiles = []*os.File{file}
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + t.TempDir(), "LANG=C.UTF-8"}
		out, err := cmd.CombinedOutput()
		if ctx.Err() != nil {
			t.Fatal("native command exceeded deadline", ctx.Err())
		}
		return string(out), err
	}
	t.Run("SIG-01-real-ffi-and-relay-version", func(t *testing.T) {
		for _, args := range [][]string{{"--version"}, {"--config", filepath.Join(t.TempDir(), "absent"), "--version"}} {
			out, err := run(t, args...)
			if err != nil || strings.TrimSpace(out) != NativeVersionOutput(NativeVersion) {
				t.Fatal("actual native version probe failed", err, out)
			}
		}
		if out, err := run(t, "self-test"); err != nil || !strings.Contains(out, "libsignal FFI self-test passed") {
			t.Fatal("actual FFI failed", err, out)
		}
	})
	t.Run("PKG-09-digest-mismatch", func(t *testing.T) {
		changed := native
		changed.SHA256 = strings.Repeat("0", 64)
		if f, err := changed.open(); err == nil {
			f.Close()
			t.Fatal("changed native artifact was accepted")
		}
	})
	const canary = "E2E_PRIVATE_CANARY_telephone_token_message"
	for _, kind := range []string{"absent-state", "foreign-backend", "symlink", "hardlink", "unsafe-mode", "missing-key", "corrupt-key", "unknown-entry", "future-state-version", "busy-account"} {
		t.Run("SIG-10-"+kind, func(t *testing.T) {
			account := filepath.Join(t.TempDir(), "account")
			mustNativeFile(t, os.Mkdir(account, 0700))
			state := filepath.Join(account, "libsignal-v1")
			if kind != "absent-state" {
				mustNativeFile(t, os.Mkdir(state, 0700))
				mustNativeFile(t, os.WriteFile(filepath.Join(state, "lock"), nil, 0600))
			}
			switch kind {
			case "foreign-backend":
				mustNativeFile(t, os.WriteFile(filepath.Join(account, "data"), []byte(canary), 0600))
			case "symlink":
				mustNativeFile(t, os.Symlink(filepath.Join(state, "lock"), filepath.Join(state, "store.key")))
			case "hardlink":
				mustNativeFile(t, os.Link(filepath.Join(state, "lock"), filepath.Join(state, "store.key")))
			case "unsafe-mode":
				mustNativeFile(t, os.Chmod(state, 0755))
			case "missing-key":
				mustNativeFile(t, os.WriteFile(filepath.Join(state, "signal.db"), []byte(canary), 0600))
			case "corrupt-key":
				mustNativeFile(t, os.WriteFile(filepath.Join(state, "store.key"), []byte(canary), 0600))
			case "unknown-entry":
				mustNativeFile(t, os.WriteFile(filepath.Join(state, "unexpected"), []byte(canary), 0600))
			case "future-state-version":
				mustNativeFile(t, os.WriteFile(filepath.Join(state, "link.started"), []byte("deploy-signal-native future-version\n"), 0600))
			case "busy-account":
				lock, err := os.OpenFile(filepath.Join(state, "lock"), os.O_RDWR, 0)
				mustNativeFile(t, err)
				defer lock.Close()
				mustNativeFile(t, syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
			}
			before := nativeTree(t, account)
			out, err := run(t, "--config", account, "--output=json", "listAccounts")
			if err == nil || strings.Contains(out, canary) || len(out) > 256 {
				t.Fatal("unsafe state accepted or private diagnostics exposed", err, out)
			}
			if !reflect.DeepEqual(before, nativeTree(t, account)) {
				t.Fatal("refused account probe changed retained state")
			}
		})
	}
	t.Run("SIG-20-unsupported-grammar", func(t *testing.T) {
		account := t.TempDir()
		for _, args := range [][]string{
			{"register"}, {"send", "-m", canary, "--", "+15555550123"},
			{"send", "-m", canary, "--group", "group"}, {"send", "--attachment", canary},
			{"receive"}, {"receive", "--commands"}, {"resolveRecipient", "--", "group"},
		} {
			before := nativeTree(t, account)
			full := append([]string{"--config", account, "-a", "11111111-1111-4111-8111-111111111111"}, args...)
			out, err := run(t, full...)
			if err == nil || strings.Contains(out, canary) || !reflect.DeepEqual(before, nativeTree(t, account)) {
				t.Fatal("unsupported invocation accepted or changed state", args[0], err)
			}
		}
	})
}

func mustNativeFile(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func nativeTree(t *testing.T, root string) map[string]string {
	t.Helper()
	result := map[string]string{}
	mustNativeFile(t, filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		value := info.Mode().String()
		if info.Mode().IsRegular() {
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			value += fmt.Sprintf("/%x", sha256.Sum256(body))
		} else if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			value += "/" + target
		}
		result[path] = value
		return nil
	}))
	return result
}
