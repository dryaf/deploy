//go:build deploy_signal_native

// This command is compiled as an explicit source overlay in the pinned
// signal-go module. Its internal store and FFI APIs are not a stable SDK.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	ossignal "os/signal"
	"regexp"
	"syscall"
	"time"

	"github.com/thehappydinoa/signal-go/internal/account"
	"github.com/thehappydinoa/signal-go/internal/libsignal"
	"github.com/thehappydinoa/signal-go/pkg/signal"
)

const version = "deploy-signal-native libsignal-0.96.4-v1"

var aciPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

var linkDevice = signal.Link

type clientSession interface {
	Events() <-chan signal.Event
	Done() <-chan struct{}
	Close() error
	Send(context.Context, string, string) (signal.Receipt, error)
}

var connect = func(ctx context.Context, state *nativeState) (clientSession, error) {
	return signal.Open(ctx, signal.OpenOptions{
		AccountStore: state.db, SignalStores: state.db.SignalStores(),
		GroupDistributionStore: state.db.GroupDistributionStore(),
		GroupEndorsementStore:  state.db.GroupEndorsementStore(),
	})
}

type invocation struct {
	dir, account, command, name, message, recipient string
}

// Accept only the grammar emitted by Deploy's managed relay. This is not a
// general signal-cli replacement and deliberately has no implicit linking.
func parse(args []string) (v invocation, err error) {
	bad := func() (invocation, error) { return invocation{}, errors.New("unsupported native Signal invocation") }
	if len(args) == 1 && (args[0] == "--version" || args[0] == "self-test") {
		v.command = args[0]
		return v, nil
	}
	if len(args) < 3 || args[0] != "--config" || args[1] == "" {
		return bad()
	}
	v.dir, args = args[1], args[2:]
	if len(args) >= 2 && args[0] == "-a" {
		v.account, args = args[1], args[2:]
		if v.account == "" {
			return bad()
		}
	}
	if len(args) == 1 && args[0] == "--version" && v.account == "" {
		v.command = "--version"
		return v, nil
	}
	if len(args) == 2 && args[0] == "--output=json" && args[1] == "listAccounts" && v.account == "" {
		v.command = "listAccounts"
		return v, nil
	}
	if len(args) == 3 && args[0] == "link" && args[1] == "--name" && v.account == "" && len(args[2]) > 0 && len(args[2]) <= 128 {
		v.command, v.name = "link", args[2]
		return v, nil
	}
	if v.account == "" {
		return bad()
	}
	if len(args) == 5 && args[0] == "send" && args[1] == "-m" && args[3] == "--" && len(args[2]) > 0 && len(args[2]) <= 15000 && aciPattern.MatchString(args[4]) {
		v.command, v.message, v.recipient = "send", args[2], args[4]
		return v, nil
	}
	want := []string{"receive", "--timeout", "1", "--max-messages", "32", "--ignore-attachments", "--ignore-stories", "--ignore-avatars", "--ignore-stickers"}
	if len(args) != len(want) {
		return bad()
	}
	for i := range want {
		if args[i] != want[i] {
			return bad()
		}
	}
	v.command = "receive"
	return v, nil
}

func main() {
	// SQLite sidecars and every new private file inherit a private mode.
	syscall.Umask(0077)
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, stop := ossignal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	v, err := parse(os.Args[1:])
	if err == nil {
		err = execute(ctx, v, os.Stdout)
	}
	if err != nil {
		// Upstream errors may include credentials, phone numbers or response
		// bodies. Keep all diagnostics bounded and free of provider payloads.
		fmt.Fprintln(os.Stderr, "native Signal operation failed; inspect retained local state before retrying")
		os.Exit(1)
	}
}

func execute(ctx context.Context, v invocation, out io.Writer) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if v.command == "--version" {
		_, err := fmt.Fprintln(out, version)
		return err
	}
	if v.command == "self-test" {
		key, err := libsignal.GeneratePrivateKey()
		if err != nil {
			return err
		}
		raw, err := key.Serialize()
		if err != nil {
			return err
		}
		copy, err := libsignal.DeserializePrivateKey(raw)
		if err != nil {
			return err
		}
		pub, err := copy.PublicKey()
		if err != nil {
			return err
		}
		encoded, err := pub.Serialize()
		if err != nil || len(encoded) != 33 {
			return errors.New("libsignal key round trip failed")
		}
		_, err = fmt.Fprintln(out, "libsignal FFI self-test passed (offline)")
		return err
	}
	timeout := 6 * time.Second
	if v.command == "link" {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	state, err := openState(v.dir, v.command == "link")
	if err != nil {
		return err
	}
	defer state.Close()
	if v.command == "link" {
		if err := state.startLink(); err != nil {
			return err
		}
		_, err = linkDevice(ctx, signal.LinkOptions{
			Store: state.db, SignalStores: state.db.SignalStores(), DeviceName: v.name,
			LinkAndSync: false,
			OnURL:       func(uri string) error { _, err := fmt.Fprintln(out, uri); return err },
		})
		if err != nil {
			return err
		}
		return state.completeLink()
	}
	if !state.complete {
		return errors.New("native linking is incomplete")
	}
	acct, err := state.db.LoadAccount()
	if err != nil {
		return err
	}
	if v.command == "listAccounts" {
		return json.NewEncoder(out).Encode([]struct {
			Number string `json:"number"`
			ACI    string `json:"aci"`
		}{{acct.Number, acct.ACI}})
	}
	if err := validateAccount(acct, v.account); err != nil {
		return err
	}
	client, err := connect(ctx, state)
	if err != nil {
		return err
	}
	// Drain events so session/prekey maintenance cannot block on unconsumed
	// messages. No messages are exposed as commands or retained as history.
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		for range client.Events() {
		}
	}()
	defer func() { _ = client.Close(); <-drained }()
	if v.command == "send" {
		_, err := client.Send(ctx, v.recipient, v.message)
		return err // Never retry an ambiguous send at this boundary.
	}
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-client.Done():
		return errors.New("Signal connection closed")
	case <-timer.C:
		return nil
	}
}

func validateAccount(a *account.Account, selector string) error {
	if a == nil || (a.Number != selector && a.ACI != selector) {
		return errors.New("Signal account selector mismatch")
	}
	return a.Validate()
}
