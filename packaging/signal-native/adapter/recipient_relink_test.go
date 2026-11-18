//go:build deploy_signal_native

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thehappydinoa/signal-go/pkg/signal"
)

type discoverySession struct {
	*fakeSession
	contacts []signal.DiscoveredContact
	lookups  int
}

func (s *discoverySession) DiscoverContacts(_ context.Context, numbers []string) (*signal.DiscoverResult, error) {
	s.lookups++
	if len(numbers) != 1 || numbers[0] != "+43123456789" {
		return nil, errors.New("unexpected discovery")
	}
	return &signal.DiscoverResult{Contacts: s.contacts}, nil
}

func TestRecipientResolutionSelfOfflineAndPhoneExactlyOnce(t *testing.T) {
	old := connect
	defer func() { connect = old }()
	connect = func(context.Context, *nativeState) (clientSession, error) {
		t.Fatal("self lookup opened network")
		return nil, nil
	}
	var out bytes.Buffer
	if err := execute(context.Background(), invocation{dir: linkedDir(t), command: "resolveRecipient", account: fixtureACI, recipient: "self"}, &out); err != nil || !strings.Contains(out.String(), fixtureACI) {
		t.Fatal(out.String(), err)
	}
	for _, contacts := range [][]signal.DiscoveredContact{{{E164: "+43123456789", ACI: recipientACI}}, {{E164: "+43123456789", ACI: recipientACI}, {E164: "+43123456789", ACI: fixtureACI}}, {{E164: "+43123456700", ACI: recipientACI}}, nil} {
		s := &discoverySession{fakeSession: &fakeSession{events: make(chan signal.Event), done: make(chan struct{})}, contacts: contacts}
		connect = func(context.Context, *nativeState) (clientSession, error) { return s, nil }
		out.Reset()
		err := execute(context.Background(), invocation{dir: linkedDir(t), command: "resolveRecipient", account: fixtureACI, recipient: "+43123456789"}, &out)
		want := len(contacts) == 1 && contacts[0].E164 == "+43123456789"
		if (err == nil) != want || s.lookups != 1 || s.calls != 0 || s.closed != 1 {
			t.Fatal(err, s.lookups, s.calls, s.closed)
		}
	}
}

func TestLinkQRUsesPrivateOutputAndFitsBound(t *testing.T) {
	var out bytes.Buffer
	uri := "sgnl://linkdevice?uuid=fixture&pub_key=private"
	if err := printLink(&out, uri); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), uri) || !strings.Contains(out.String(), "█") || out.Len() > 32<<10 {
		t.Fatal("missing or oversized private QR")
	}
}

func TestRelinkPreservesOldStateAndNeverRepeatsUnknownLink(t *testing.T) {
	old := linkDevice
	defer func() { linkDevice = old }()
	dir := linkedDir(t)
	before, err := os.ReadFile(filepath.Join(dir, "libsignal-v1/store.key"))
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	linkDevice = func(context.Context, signal.LinkOptions) (*signal.LinkedAccount, error) {
		calls++
		return nil, errors.New("lost provider reply")
	}
	v := invocation{dir: dir, account: fixtureACI, command: "relink", name: "deploy", operation: "n-" + strings.Repeat("a", 32)}
	if err = execute(context.Background(), v, io.Discard); err == nil {
		t.Fatal("unknown link accepted")
	}
	if err = execute(context.Background(), v, io.Discard); err == nil || calls != 1 {
		t.Fatal("unknown linking was repeated", err, calls)
	}
	archived, err := os.ReadFile(filepath.Join(dir, "deploy-native-archive-"+v.operation, "store.key"))
	if err != nil || !bytes.Equal(before, archived) {
		t.Fatal("old state not preserved", err)
	}
}

func TestRelinkRejectsWrongAccountAndResumesPersistedMatchingAccount(t *testing.T) {
	old := linkDevice
	defer func() { linkDevice = old }()
	for _, wrong := range []bool{false, true} {
		dir := linkedDir(t)
		calls := 0
		linkDevice = func(_ context.Context, o signal.LinkOptions) (*signal.LinkedAccount, error) {
			calls++
			a := fakeAccount()
			if wrong {
				a.ACI = recipientACI
			}
			if err := o.Store.SaveAccount(a); err != nil {
				return nil, err
			}
			return nil, errors.New("lost reply after durable account")
		}
		v := invocation{dir: dir, account: fixtureACI, command: "relink", name: "deploy", operation: "n-" + strings.Repeat("b", 32)}
		if err := execute(context.Background(), v, io.Discard); err == nil {
			t.Fatal("lost reply confirmed immediately")
		}
		err := execute(context.Background(), v, io.Discard)
		if (err != nil) != wrong || calls != 1 {
			t.Fatal("wrong account or repeated link", err, calls)
		}
	}
}

type noteSession struct {
	*fakeSession
	notes int
}

func (s *noteSession) SendNoteToSelf(_ context.Context, message string) (signal.Receipt, error) {
	s.notes++
	if message != "alert" {
		panic("message changed")
	}
	return signal.Receipt{}, s.outcome
}
func TestSelfSendUsesSyncTransportOnceEvenOnUnknownOutcome(t *testing.T) {
	old := connect
	defer func() { connect = old }()
	s := &noteSession{fakeSession: &fakeSession{events: make(chan signal.Event), done: make(chan struct{}), outcome: errors.New("lost reply")}}
	connect = func(context.Context, *nativeState) (clientSession, error) { return s, nil }
	if err := execute(context.Background(), invocation{dir: linkedDir(t), command: "send", account: fixtureACI, recipient: fixtureACI, message: "alert"}, io.Discard); err == nil || s.notes != 1 || s.calls != 0 || s.closed != 1 {
		t.Fatal("self submission was not bounded", err, s.notes, s.calls, s.closed)
	}
}
