package workerctl

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dryaf/deploy/internal/notification/signalaccount"
)

func TestSignalSelfAndPhoneSetupPinResolvedRecipientAcrossResume(t *testing.T) {
	for _, selector := range []string{"self", "+43123456789"} {
		t.Run(selector, func(t *testing.T) {
			s, op, starts := signalSetupFixture(t)
			s.recipientSelector = []byte(selector)
			s.recipient = []byte(selector)
			var private bytes.Buffer
			s.display = &private
			if err := s.Run(context.Background(), op); err != nil {
				t.Fatal(err)
			}
			if *starts != 1 || string(s.recipient) != "11111111-1111-4111-8111-111111111111\n" {
				t.Fatal("recipient was not resolved before service enrollment")
			}
			var pins signalSetupPins
			if err := s.directory.ReadJSON("inputs.json", &pins); err != nil {
				t.Fatal(err)
			}
			if pins.RecipientHash != inputDigest([]byte(selector)) {
				t.Fatal("input pin changed to discovery output")
			}
			var receipt signalRecipientResolution
			if err := s.directory.ReadJSON("recipient-resolution.json", &receipt); err != nil {
				t.Fatal(err)
			}
			if receipt.ACI != "11111111-1111-4111-8111-111111111111" || receipt.SelectorHash != pins.RecipientHash {
				t.Fatal("missing pinned recipient identity")
			}
			s.recipient = []byte(selector)
			if _, done, err := s.Inspect(context.Background(), op); err != nil || !done {
				t.Fatal("resume lost resolved identity", done, err)
			}
			if *starts != 1 {
				t.Fatal("restarted service during read-only resolution")
			}
			if err := s.Run(context.Background(), op); err != nil {
				t.Fatal(err)
			}
			rawCount, err := os.ReadFile(filepath.Join(s.paths.Account, "fixture-link-count"))
			if err != nil || string(rawCount) != "1" {
				t.Fatal("same setup repeated native linking", err)
			}
			raw, err := os.ReadFile(s.paths.RecipientFile)
			if err != nil || string(raw) != string(s.recipient) {
				t.Fatal("runtime destination was not canonical", err)
			}
		})
	}
}

func TestSignalRecipientResolutionCannotAdoptChangedSelector(t *testing.T) {
	s, op, _ := signalSetupFixture(t)
	s.recipientSelector = []byte("self")
	s.recipient = []byte("self")
	var private bytes.Buffer
	s.display = &private
	if err := s.Run(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	s.recipientSelector = []byte("+43123456789")
	if _, err := s.loadRecipientResolution(); err == nil {
		t.Fatal("silently reused another selector's recipient identity")
	}
	for _, value := range []string{"self", "+43123456789", "11111111-1111-4111-8111-111111111111"} {
		if err := signalaccount.ValidateRecipientSelector(value); err != nil {
			t.Fatal(err)
		}
	}
	for _, value := range []string{"username.123", "+43", strings.Repeat("a", 4097), "self\n"} {
		if err := signalaccount.ValidateRecipientSelector(value); err == nil {
			t.Fatal("accepted invalid recipient selector")
		}
	}
}

func TestSignalFailedDiscoveryCanCorrectOnlyUnpublishedRecipient(t *testing.T) {
	for _, replacement := range []string{"self", "22222222-2222-4222-8222-222222222222"} {
		t.Run(replacement, func(t *testing.T) {
			s, op, starts := signalSetupFixture(t)
			s.recipientSelector, s.recipient = []byte("+43123456789"), []byte("+43123456789")
			ctx := context.Background()
			if err := s.Run(ctx, op); err != errSignalLinkRequired {
				t.Fatal(err)
			}
			failure := filepath.Join(s.paths.Account, "fixture-discovery-fail")
			if err := os.WriteFile(failure, nil, 0600); err != nil {
				t.Fatal(err)
			}
			var private bytes.Buffer
			s.display = &private
			if err := s.Run(ctx, op); err == nil || *starts != 0 {
				t.Fatal("failed discovery published service", err)
			}
			var before signalSetupPins
			if err := s.directory.ReadJSON("inputs.json", &before); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(failure); err != nil {
				t.Fatal(err)
			}
			s.recipient = []byte(replacement)
			s.recipientSelector = nil
			if replacement == "self" {
				s.recipientSelector = []byte(replacement)
			}
			if _, done, err := s.Inspect(ctx, op); err != nil || done {
				t.Fatal("correction inspection failed", done, err)
			}
			if _, err := s.pin(op, true); err != nil {
				t.Fatal(err)
			}
			// A crash after the immutable intent but before updating the current
			// pin must resume the same correction without repeating the link.
			if err := s.directory.WriteJSON("inputs.json", before, true); err != nil {
				t.Fatal(err)
			}
			if err := s.Run(ctx, op); err != nil || *starts != 1 {
				t.Fatal("recipient correction failed", err)
			}
			count, err := os.ReadFile(filepath.Join(s.paths.Account, "fixture-link-count"))
			if err != nil || string(count) != "1" {
				t.Fatal("recipient correction repeated native linking", err)
			}
			receipts, err := filepath.Glob(filepath.Join(s.paths.Control, "recipient-revision-*.json"))
			if err != nil || len(receipts) != 1 {
				t.Fatal("correction audit missing or duplicated", err)
			}
			s.recipientSelector, s.recipient = []byte("+43987654321"), []byte("+43987654321")
			if _, err := s.pin(op, true); err == nil {
				t.Fatal("changed published recipient")
			}
		})
	}
}

func TestSignalUnpublishedRecipientCorrectionRetainsAllOtherPins(t *testing.T) {
	s, op, _ := signalSetupFixture(t)
	if _, err := s.pin(op, true); err != nil {
		t.Fatal(err)
	}
	s.recipient = []byte("11111111-1111-4111-8111-111111111111")
	s.account = []byte("+19999999999")
	if _, err := s.pin(op, true); err == nil {
		t.Fatal("recipient correction changed account authority")
	}
}
