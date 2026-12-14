//go:build linux && signalnativeintegration

package relay

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/notification/signalaccount"
	"github.com/dryaf/deploy/internal/testutil"
)

// The driver launches this compiled test in a network namespace with no IP
// interfaces up. Linking/admission are synthetic; every runtime invocation uses
// the production supervisor and actual pinned SDK/libsignal ELF.
func TestNativeLibsignalManagedRelay(t *testing.T) {
	interfaces, err := net.Interfaces()
	testutil.Must(t, err)
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp != 0 {
			t.Fatal("requires an offline network namespace", iface.Name)
		}
	}
	root := os.Getenv("DEPLOY_NATIVE_RELAY_FIXTURE")
	if !filepath.IsAbs(root) {
		t.Fatal("disposable native relay fixture required")
	}
	raw, err := os.ReadFile(filepath.Join(root, "fixture.json"))
	testutil.Must(t, err)
	var fixture struct {
		Native  signalaccount.NativeCLI
		Binding signalaccount.NativeServiceBinding
	}
	testutil.Must(t, json.Unmarshal(raw, &fixture))
	accountPath := filepath.Join(root, "account")
	cli, err := os.Open(fixture.Native.Path)
	testutil.Must(t, err)
	defer cli.Close()
	helper, err := os.Open(os.Getenv("DEPLOY_NATIVE_SUPERVISOR_FIXTURE"))
	testutil.Must(t, err)
	defer helper.Close()
	short, err := os.MkdirTemp("", "native-relay-")
	testutil.Must(t, err)
	defer os.RemoveAll(short)
	accountFile, recipientFile := filepath.Join(short, "account"), filepath.Join(short, "recipient")
	testutil.Must(t, os.WriteFile(accountFile, []byte("+10000000000"), 0600))
	testutil.Must(t, os.WriteFile(recipientFile, []byte("22222222-2222-4222-8222-222222222222"), 0600))
	bootstrap, err := BootstrapFreshInbox(context.Background(), filepath.Join(root, "inbox"), testutil.ID(t, "n"), fixture.Binding.Account)
	testutil.Must(t, err)
	for attempt := 0; attempt < 2; attempt++ {
		func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			account, err := signalaccount.OpenNativeRuntime(accountPath, fixture.Binding, func() error { return ctx.Err() })
			testutil.Must(t, err)
			defer account.Close()
			if second, err := signalaccount.OpenNativeRuntime(accountPath, fixture.Binding, func() error { return nil }); err == nil {
				second.Close()
				t.Fatal("second account owner admitted")
			}
			inbox, err := OpenFreshSignalInbox(ctx, bootstrap, func(ctx context.Context) error { return ctx.Err() })
			testutil.Must(t, err)
			defer inbox.Close()
			config := Config{StateDir: accountPath, Socket: filepath.Join(short, "relay.sock"), AccountFile: accountFile, RecipientFile: recipientFile}
			command := func(ctx context.Context, lease *os.File, output io.Writer, args ...string) error {
				return RunPinnedCommand(ctx, helper, cli, lease, CommandRequest{Version: 1, CLIHash: fixture.Native.SHA256, State: accountPath, Args: args}, output)
			}
			done := make(chan error, 1)
			joined := false
			go func() {
				done <- RunFreshManaged(ctx, config, FreshExecution{Account: account, Inbox: inbox, Check: func(ctx context.Context) error { return ctx.Err() }, Health: func(context.Context) (any, error) {
					return map[string]bool{"synthetic_admission": true}, account.Check()
				}, Command: command})
			}()
			defer func() {
				cancel()
				if joined {
					return
				}
				select {
				case <-done:
				case <-time.After(10 * time.Second):
					t.Error("relay did not join native children")
				}
			}()
			transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", config.Socket)
			}}
			defer transport.CloseIdleConnections()
			client := &http.Client{Transport: transport, Timeout: 15 * time.Second}
			deadline := time.Now().Add(10 * time.Second)
			for {
				response, e := client.Get("http://localhost/health")
				if e == nil {
					response.Body.Close()
					if response.StatusCode == 200 {
						break
					}
				}
				select {
				case err := <-done:
					joined = true
					t.Fatal("native startup failed", err)
				default:
				}
				if time.Now().After(deadline) {
					t.Fatal("native relay startup deadline", e)
				}
				time.Sleep(20 * time.Millisecond)
			}
			info, err := os.Stat(config.Socket)
			testutil.Must(t, err)
			if info.Mode().Perm()&0077 != 0 {
				t.Fatal("relay socket is not private")
			}
			// Real libsignal cannot reach the provider. The relay must expose an
			// uncertain result, never successful delivery or command intake.
			body := fmt.Sprintf(`{"id":"offline-%d","message":"synthetic offline fixture","destination":%q}`, attempt, Destination("+10000000000", "22222222-2222-4222-8222-222222222222"))
			response, err := client.Post("http://localhost/send", "application/json", strings.NewReader(body))
			testutil.Must(t, err)
			result, err := io.ReadAll(response.Body)
			response.Body.Close()
			testutil.Must(t, err)
			if response.StatusCode != 502 || !strings.Contains(string(result), "outcome uncertain") || strings.Contains(string(result), "fixture-private-password") {
				t.Fatal("offline native send misreported", response.StatusCode, string(result))
			}
			if inbox.Cursor().Position != 0 {
				t.Fatal("native receive fabricated command intake")
			}
			lease, err := account.FileFor(accountPath)
			testutil.Must(t, err)
			if err := RunPinnedCommand(ctx, helper, cli, lease, CommandRequest{Version: 1, CLIHash: strings.Repeat("0", 64), State: accountPath, Args: []string{"--config", accountPath, "--version"}}, io.Discard); err == nil {
				t.Fatal("changed executable pin admitted")
			}
		}()
	}
	t.Log("SIG-03/11/15/20 actual native relay, supervisor, private socket, account ownership, restart and offline uncertainty passed (N+F; no live qualification)")
}
