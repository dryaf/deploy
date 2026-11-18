package workerctl

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/dryaf/deploy/internal/notification/signalaccount"
	"github.com/dryaf/deploy/internal/safefs"
)

type signalRecipientResolution struct {
	Version      int    `json:"version"`
	SelectorHash string `json:"selector_hash"`
	Selector     []byte `json:"selector"`
	AccountHash  string `json:"account_hash"`
	NativeHash   string `json:"native_hash"`
	LinkHash     string `json:"link_hash"`
	ACI          string `json:"aci"`
}

func (s *signalSetupStep) inputRecipient() []byte {
	if s.recipientSelector != nil {
		return s.recipientSelector
	}
	return s.recipient
}

func (s *signalSetupStep) loadRecipientResolution() (bool, error) {
	if s.recipientSelector == nil {
		return true, nil
	}
	var v signalRecipientResolution
	if err := s.directory.ReadJSON("recipient-resolution.json", &v); os.IsNotExist(err) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if v.Version != 1 || v.SelectorHash != inputDigest(s.recipientSelector) || v.SelectorHash != inputDigest(v.Selector) || v.AccountHash != inputDigest(s.account) || v.NativeHash != s.request.SignalSHA256 || !safefs.DigestPattern.MatchString(v.LinkHash) || signalaccount.ValidateNativeRecipient(signalaccount.NativeVersion, v.ACI) != nil {
		return false, fmt.Errorf("Signal recipient resolution pins changed")
	}
	s.recipient = []byte(v.ACI + "\n")
	return true, nil
}

func (s *signalSetupStep) resolveRecipient(ctx context.Context, native signalaccount.NativeCLI, linked signalaccount.Status) error {
	if s.recipientSelector == nil {
		return nil
	}
	loaded, err := s.loadRecipientResolution()
	if err != nil {
		return err
	}
	if !loaded {
		aci, err := signalaccount.ResolveNativeRecipient(ctx, s.paths.Account, s.paths.AccountFile, strings.TrimSpace(string(s.recipientSelector)), native, linked.Operation, linked.RecordHash)
		if err != nil {
			return err
		}
		v := signalRecipientResolution{Version: 1, SelectorHash: inputDigest(s.recipientSelector), Selector: append([]byte(nil), s.recipientSelector...), AccountHash: inputDigest(s.account), NativeHash: s.request.SignalSHA256, LinkHash: linked.RecordHash, ACI: aci}
		if err = s.directory.WriteJSON("recipient-resolution.json", v, false); err != nil {
			return err
		}
		s.recipient = []byte(aci + "\n")
	} else {
		var v signalRecipientResolution
		if err = s.directory.ReadJSON("recipient-resolution.json", &v); err != nil {
			return err
		}
		if v.LinkHash != linked.RecordHash {
			return fmt.Errorf("Signal recipient resolution belongs to another link")
		}
	}
	return publishPrivateInput(s.paths.RecipientFile, s.recipient)
}

// The original selector remains an input pin; service and gateway policy pin
// its approved ACI bytes. Verify both when later lifecycle families inspect it.
func retainedSignalRecipient(d *safefs.Directory, pins signalSetupPins) (hash string, selector []byte, err error) {
	var resolution signalRecipientResolution
	if err = d.ReadJSON("recipient-resolution.json", &resolution); os.IsNotExist(err) {
		return pins.RecipientHash, nil, nil
	} else if err != nil {
		return "", nil, err
	}
	var saved signalSetupRecord
	if err = d.ReadJSON("service.json", &saved); err != nil {
		return "", nil, err
	}
	hash = inputDigest([]byte(resolution.ACI + "\n"))
	if resolution.Version != 1 || resolution.SelectorHash != pins.RecipientHash || resolution.SelectorHash != inputDigest(resolution.Selector) || resolution.AccountHash != pins.AccountHash || resolution.NativeHash != pins.CLIHash || resolution.LinkHash != saved.Spec.LinkHash || saved.Spec.RecipientSHA256 != hash || signalaccount.ValidateRecipientSelector(strings.TrimSpace(string(resolution.Selector))) != nil || signalaccount.ValidateNativeRecipient(signalaccount.NativeVersion, resolution.ACI) != nil {
		return "", nil, fmt.Errorf("Signal recipient resolution authority changed")
	}
	return hash, append([]byte(nil), resolution.Selector...), nil
}
