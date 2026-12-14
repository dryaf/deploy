//go:build linux && signalnativeintegration

package signalaccount

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/safefs"
)

// Linking and admission are explicitly synthetic. Runtime, executable pinning,
// account leases, encrypted SQLite, supervisor and relay are real in the next
// gate. This is test-only code and cannot grant production qualification.
func TestPrepareNativeRelayFixture(t *testing.T) {
	root := os.Getenv("DEPLOY_NATIVE_RELAY_FIXTURE")
	source := os.Getenv("DEPLOY_NATIVE_ACCOUNT_FIXTURE")
	binary := os.Getenv("DEPLOY_SIGNAL_NATIVE_FIXTURE")
	for _, path := range []string{root, source, binary} {
		if !filepath.IsAbs(path) {
			t.Fatal("absolute disposable fixture paths required")
		}
	}
	mustNativeFile(t, os.Mkdir(root, 0700))
	account := filepath.Join(root, "account")
	mustNativeFile(t, os.CopyFS(account, os.DirFS(source)))
	mustNativeFile(t, filepath.Walk(account, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		mode := os.FileMode(0600)
		if info.IsDir() {
			mode = 0700
		}
		return os.Chmod(path, mode)
	}))
	raw, err := os.ReadFile(binary)
	mustNativeFile(t, err)
	native := NativeCLI{Path: binary, SHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), Version: NativeVersion}
	f, err := native.open()
	mustNativeFile(t, err)
	f.Close()
	id, err := safefs.NewID("n")
	mustNativeFile(t, err)
	status, err := (linker{native: &native, now: time.Now, run: func(context.Context, *Lease, string, io.Writer) error { return nil }}).link(context.Background(), account, "offline-fixture", id, io.Discard)
	mustNativeFile(t, err)
	binding := NativeServiceBinding{Version: 1, ServiceRoot: filepath.Join(root, "service"), ServiceHash: strings.Repeat("b", 64), Account: "11111111-1111-4111-8111-111111111111", LinkOperation: status.Operation, LinkHash: status.RecordHash, CLISHA256: native.SHA256, CLIVersion: native.Version}
	mustNativeFile(t, BindNativeService(account, binding))
	raw, err = json.Marshal(struct {
		Native  NativeCLI
		Binding NativeServiceBinding
	}{native, binding})
	mustNativeFile(t, err)
	mustNativeFile(t, os.WriteFile(filepath.Join(root, "fixture.json"), raw, 0600))
}
