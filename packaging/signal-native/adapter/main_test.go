//go:build deploy_signal_native

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/thehappydinoa/signal-go/internal/account"
	"github.com/thehappydinoa/signal-go/internal/prekeys"
	"github.com/thehappydinoa/signal-go/pkg/signal"
)

const fixtureACI = "11111111-1111-4111-8111-111111111111"
const recipientACI = "22222222-2222-4222-8222-222222222222"

func TestMain(m *testing.M) { syscall.Umask(0077); os.Exit(m.Run()) }

func accountDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestGrammarRejectsCommandsGroupsAndAmbiguousDestinations(t *testing.T) {
	good := []string{"--config", "/private", "-a", fixtureACI, "send", "-m", "alert", "--", recipientACI}
	if _, err := parse(good); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		nil, {"--config", "/private", "register"},
		{"--config", "/private", "link"},
		append(append([]string{}, good...), "other-recipient"),
		append(append([]string{}, good[:8]...), "+4312345"),
		append(append([]string{}, good[:8]...), "--group-id"),
		{"--config", "/private", "-a", fixtureACI, "--output=json", "receive"},
	} {
		if _, err := parse(args); err == nil {
			t.Fatalf("accepted unsupported grammar: %q", args)
		}
	}
}

func TestExactRelayProbeAndMaintenanceGrammar(t *testing.T) {
	for _, args := range [][]string{
		{"--version"},
		{"--config", "/private", "--version"},
		{"--config", "/private", "--output=json", "listAccounts"},
		{"--config", "/private", "link", "--name", "deploy"},
		{"--config", "/private", "-a", fixtureACI, "receive", "--timeout", "1", "--max-messages", "32", "--ignore-attachments", "--ignore-stories", "--ignore-avatars", "--ignore-stickers"},
	} {
		if _, err := parse(args); err != nil {
			t.Fatalf("rejected managed relay grammar: %q: %v", args, err)
		}
	}
}

func TestVersionAndFFIAreOffline(t *testing.T) {
	for _, cmd := range []string{"--version", "self-test"} {
		var output bytes.Buffer
		if err := execute(context.Background(), invocation{command: cmd}, &output); err != nil {
			t.Fatal(err)
		}
		if output.Len() == 0 {
			t.Fatal("missing bounded result")
		}
	}
}

func TestStateLeasePermissionsAndInterruptedLink(t *testing.T) {
	dir := accountDir(t)
	s, err := openState(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := openState(dir, true); err == nil {
		t.Fatal("concurrent account admitted")
	}
	if err := s.startLink(); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = openState(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.startLink(); err == nil {
		t.Fatal("interrupted link repeated")
	}
	for _, name := range []string{"store.key", "signal.db", "link.started", "lock"} {
		info, err := os.Stat(filepath.Join(dir, "libsignal-v1", name))
		if err != nil || !private(info, false) {
			t.Fatalf("unsafe state %s: %v", name, err)
		}
	}
}

func TestMissingStateDoesNotCreateAccount(t *testing.T) {
	dir := accountDir(t)
	if _, err := openState(dir, false); err == nil {
		t.Fatal("missing state admitted")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatal("identity probe created native state")
	}
}

func TestStateRefusesForeignSymlinkHardlinkAndMissingKey(t *testing.T) {
	for _, damage := range []string{"foreign", "symlink-dir", "symlink-key", "hardlink-key", "missing-key", "bad-mode", "unknown"} {
		t.Run(damage, func(t *testing.T) {
			dir := accountDir(t)
			if damage == "foreign" {
				if err := os.WriteFile(filepath.Join(dir, "accounts.json"), []byte("{}"), 0600); err != nil {
					t.Fatal(err)
				}
			} else if damage == "symlink-dir" {
				if err := os.Symlink(accountDir(t), filepath.Join(dir, "libsignal-v1")); err != nil {
					t.Fatal(err)
				}
			} else {
				s, err := openState(dir, true)
				if err != nil {
					t.Fatal(err)
				}
				s.Close()
				key := filepath.Join(dir, "libsignal-v1", "store.key")
				var e error
				switch damage {
				case "symlink-key":
					e = os.Rename(key, key+".saved")
					if e == nil {
						e = os.Symlink(key+".saved", key)
					}
				case "hardlink-key":
					e = os.Link(key, filepath.Join(accountDir(t), "copy"))
				case "missing-key":
					e = os.Remove(key)
				case "bad-mode":
					e = os.Chmod(key, 0644)
				case "unknown":
					e = os.WriteFile(filepath.Join(dir, "libsignal-v1", "foreign"), nil, 0600)
				}
				if e != nil {
					t.Fatal(e)
				}
			}
			if s, err := openState(dir, true); err == nil {
				s.Close()
				t.Fatal("unsafe state admitted")
			}
		})
	}
}

func fakeAccount() *account.Account {
	identity := account.Identity{PublicKey: bytes.Repeat([]byte{1}, 33), PrivateKey: bytes.Repeat([]byte{2}, 32), RegistrationID: 3,
		SignedPreKey:          prekeys.SignedPreKey{PublicKey: make([]byte, 33), Signature: make([]byte, 64)},
		LastResortKyberPreKey: prekeys.LastResortKyberPreKey{PublicKey: make([]byte, 1568), Signature: make([]byte, 64)}}
	return &account.Account{ACI: fixtureACI, PNI: recipientACI, Number: "+10000000000", DeviceID: 2, Password: "fixture-private-password", ACIIdentity: identity, PNIIdentity: identity}
}

func linkedDir(t *testing.T) string {
	t.Helper()
	dir := accountDir(t)
	s, err := openState(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.startLink(); err != nil {
		t.Fatal(err)
	}
	if err := s.db.SaveAccount(fakeAccount()); err != nil {
		t.Fatal(err)
	}
	if err := s.completeLink(); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestIdentityProbeIsLocalAndIncompleteLinkNeverConnects(t *testing.T) {
	old := connect
	defer func() { connect = old }()
	connect = func(context.Context, *nativeState) (clientSession, error) {
		t.Fatal("identity probe made a network connection")
		return nil, nil
	}
	dir := linkedDir(t)
	var output bytes.Buffer
	if err := execute(context.Background(), invocation{dir: dir, command: "listAccounts"}, &output); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), fixtureACI) || strings.Contains(output.String(), "password") {
		t.Fatal("incorrect public identity response")
	}
	if err := os.Remove(filepath.Join(dir, "libsignal-v1", "link.complete")); err != nil {
		t.Fatal(err)
	}
	if err := execute(context.Background(), invocation{dir: dir, command: "send", account: fixtureACI}, io.Discard); err == nil {
		t.Fatal("incomplete account used")
	}
}

type fakeSession struct {
	events        chan signal.Event
	done          chan struct{}
	calls, closed int
	outcome       error
}

func (f *fakeSession) Events() <-chan signal.Event { return f.events }
func (f *fakeSession) Done() <-chan struct{}       { return f.done }
func (f *fakeSession) Close() error                { f.closed++; close(f.events); return nil }
func (f *fakeSession) Send(_ context.Context, recipient, message string) (signal.Receipt, error) {
	f.calls++
	if recipient != recipientACI || message != "alert" {
		panic("destination changed")
	}
	return signal.Receipt{}, f.outcome
}

func TestSendOnceAndDrainOnSuccessOrUncertainOutcome(t *testing.T) {
	old := connect
	defer func() { connect = old }()
	for _, outcome := range []error{nil, errors.New("lost provider reply")} {
		dir := linkedDir(t)
		f := &fakeSession{events: make(chan signal.Event), done: make(chan struct{}), outcome: outcome}
		connect = func(context.Context, *nativeState) (clientSession, error) { return f, nil }
		err := execute(context.Background(), invocation{dir: dir, command: "send", account: fixtureACI, recipient: recipientACI, message: "alert"}, io.Discard)
		if !errors.Is(err, outcome) || f.calls != 1 || f.closed != 1 {
			t.Fatalf("send boundary changed: err=%v sends=%d closes=%d", err, f.calls, f.closed)
		}
	}
}

func TestFailedLinkCannotRunAgain(t *testing.T) {
	old := linkDevice
	defer func() { linkDevice = old }()
	calls := 0
	linkDevice = func(context.Context, signal.LinkOptions) (*signal.LinkedAccount, error) {
		calls++
		return nil, errors.New("registration reply lost")
	}
	v := invocation{dir: accountDir(t), command: "link", name: "fixture"}
	for range 2 {
		if err := execute(context.Background(), v, io.Discard); err == nil {
			t.Fatal("failed link succeeded")
		}
	}
	if calls != 1 {
		t.Fatal("ambiguous link automatically retried")
	}
}

func TestWrongAccountAndCancelledOperationNeverConnect(t *testing.T) {
	old := connect
	defer func() { connect = old }()
	connect = func(context.Context, *nativeState) (clientSession, error) {
		t.Fatal("rejected account reached Signal network")
		return nil, nil
	}
	v := invocation{dir: linkedDir(t), command: "send", account: recipientACI, recipient: recipientACI, message: "alert"}
	if err := execute(context.Background(), v, io.Discard); err == nil {
		t.Fatal("wrong account admitted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := execute(ctx, invocation{dir: accountDir(t), command: "link", name: "fixture"}, io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestForeignStateVersionRefusedBeforeOpeningSQLite(t *testing.T) {
	dir := accountDir(t)
	s, err := openState(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	path := filepath.Join(dir, "libsignal-v1", "signal.db")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "libsignal-v1", "link.started"), []byte("foreign-future-backend\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if s, err := openState(dir, true); err == nil {
		s.Close()
		t.Fatal("foreign state version admitted")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(before) != sha256.Sum256(after) {
		t.Fatal("version refusal modified SQLite state")
	}
}
