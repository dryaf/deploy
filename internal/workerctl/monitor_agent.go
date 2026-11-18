package workerctl

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/dryaf/deploy/internal/monitor"
	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/safefs"
	"golang.org/x/crypto/ssh"
)

type monitorAgentReceipt struct {
	GrantID     string              `json:"grant_id,omitempty"`
	Version     int                 `json:"version"`
	Reservation monitor.Reservation `json:"reservation"`
	PublicKey   string              `json:"public_key"`
	PolicyHash  string              `json:"policy_hash"`
	HelperHash  string              `json:"helper_hash"`
	Line        string              `json:"line"`
	Revoked     bool                `json:"revoked,omitempty"`
}
type monitorAgentIntent struct {
	Before *monitorAgentReceipt `json:"before,omitempty"`
	After  monitorAgentReceipt  `json:"after"`
}

func applyMonitorAgent(ctx context.Context, r ControlRequest, executable string) (ControlResult, error) {
	out := ControlResult{Version: 1}
	if (r.Action != "apply" && r.Action != "revoke") || r.Monitor == nil || r.Monitor.Policy == nil || r.Monitor.Reservation == nil || len(r.Inputs) > 0 {
		return out, fmt.Errorf("invalid monitor source enrollment")
	}
	input := r.Monitor
	if input.GrantID != "" && !safefs.ValidID(input.GrantID, "n") || input.Revocation != nil {
		return out, fmt.Errorf("invalid monitoring key grant")
	}
	p := *input.Policy
	reservation := *input.Reservation
	if err := p.Validate(); err != nil {
		return out, err
	}
	if err := reservation.Validate(); err != nil {
		return out, err
	}
	if p.Target != r.Server {
		return out, fmt.Errorf("monitor source alias changed")
	}
	public, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(input.PublicKey))
	if err != nil || public.Type() != ssh.KeyAlgoED25519 || len(options) > 0 || len(bytes.TrimSpace(rest)) > 0 {
		return out, fmt.Errorf("monitor enrollment requires one bare Ed25519 key")
	}
	key := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(public)))
	root := filepath.Join(r.Facts.Home, ".local/lib/deploy/monitor-agent", reservation.Producer.Epoch, p.Target)
	d, err := safefs.EnsureOwnedDirectory(root)
	if err != nil {
		return out, err
	}
	defer d.Close()
	lease, err := d.Lock("operation.lock", true, true)
	if err != nil {
		return out, err
	}
	defer lease.Close()
	if r.Action == "revoke" {
		return revokeMonitorAgent(r, d, reservation, key)
	}
	helper := filepath.Join(root, "artifacts", r.HelperSHA256, "deploy")
	if err = publishSignalExecutable(helper, executable, r.HelperSHA256, r.Facts.Arch, true); err != nil {
		return out, err
	}
	policyFile := filepath.Join(root, "policies", p.Hash()+".json")
	raw, _ := json.Marshal(p)
	if err = publishPrivateInput(policyFile, raw); err != nil {
		return out, err
	}
	command := helper + " monitor-agent serve --policy " + policyFile
	if strings.ContainsAny(helper+policyFile, " \t\"\\\r\n;$`&|()<>") {
		return out, fmt.Errorf("unsupported monitor forced-command path")
	}
	marker := "deploy-monitor:" + reservation.Producer.Epoch + ":" + p.Target
	line := "restrict,command=\"" + command + "\" " + key + " " + marker
	next := monitorAgentReceipt{Version: 1, GrantID: input.GrantID, Reservation: reservation, PublicKey: key, PolicyHash: p.Hash(), HelperHash: r.HelperSHA256, Line: line}
	intent := monitorAgentIntent{After: next}
	var prior monitorAgentReceipt
	if e := d.ReadJSON("receipt.json", &prior); e == nil {
		if prior.Reservation != reservation || prior.PublicKey != key || prior.GrantID != input.GrantID && !prior.Revoked {
			return out, fmt.Errorf("monitor key/producer replacement requires explicit revocation")
		}
		if prior.Revoked && prior.GrantID == input.GrantID {
			return out, fmt.Errorf("finish the retained monitoring revocation before enrolling a fresh key grant")
		}
		intent.Before = &prior
	} else if !os.IsNotExist(e) {
		return out, e
	}
	intentName := "intent-" + protocol.Hash(intent) + ".json"
	var retained monitorAgentIntent
	if err = d.ReadJSON(intentName, &retained); os.IsNotExist(err) {
		if err = d.WriteJSON(intentName, intent, false); err != nil {
			return out, err
		}
	} else if err != nil {
		return out, err
	} else if protocol.Hash(retained) != protocol.Hash(intent) {
		return out, fmt.Errorf("monitor source enrollment intent changed")
	}
	sshDir, err := safefs.EnsureOwnedDirectory(filepath.Join(r.Facts.Home, ".ssh"))
	if err != nil {
		return out, err
	}
	defer sshDir.Close()
	authLease, err := sshDir.Lock("deploy-authorized-keys.lock", true, true)
	if err != nil {
		return out, err
	}
	defer authLease.Close()
	old, err := safefs.ReadFile(sshDir, "authorized_keys", 1<<20)
	if os.IsNotExist(err) {
		old = nil
	} else if err != nil {
		return out, err
	}
	var lines []string
	found := false
	for _, existing := range strings.Split(strings.TrimSuffix(string(old), "\n"), "\n") {
		if existing == "" {
			continue
		}
		pub, comment, _, _, parseErr := ssh.ParseAuthorizedKey([]byte(existing))
		matchesKey := parseErr == nil && bytes.Equal(pub.Marshal(), public.Marshal())
		if strings.Contains(existing, marker) || matchesKey {
			if found || comment != marker || existing != next.Line && (intent.Before == nil || existing != intent.Before.Line) {
				return out, fmt.Errorf("conflicting or unowned monitoring authorized key")
			}
			found = true
			continue
		}
		lines = append(lines, existing)
	}
	lines = append(lines, next.Line)
	body := []byte(strings.Join(lines, "\n") + "\n")
	if err = safefs.ReplaceFile(sshDir, "authorized_keys", old, body, 0600); err != nil {
		return out, err
	}
	if err = d.WriteJSON("receipt.json", next, true); err != nil {
		return out, err
	}
	out.State, out.Code = "enrolled", "ok"
	out.Monitor = &MonitorControlOutput{Reservation: reservation, PolicyHash: p.Hash()}
	return out, nil
}

func revokeMonitorAgent(r ControlRequest, d *safefs.Directory, reservation monitor.Reservation, key string) (ControlResult, error) {
	out := ControlResult{Version: 1, State: "revoked", Code: "ok", Monitor: &MonitorControlOutput{Reservation: reservation}}
	var receipt monitorAgentReceipt
	if err := d.ReadJSON("receipt.json", &receipt); err != nil {
		return out, err
	}
	if receipt.Reservation != reservation || receipt.PublicKey != key || receipt.GrantID != r.Monitor.GrantID {
		return out, fmt.Errorf("monitor source revocation identity changed")
	}
	name := "revoke-" + receipt.PolicyHash + "-" + receipt.HelperHash + ".json"
	if receipt.GrantID != "" {
		name = "revoke-" + receipt.PolicyHash + "-" + receipt.HelperHash + "-" + receipt.GrantID + ".json"
	}
	var intent monitorAgentReceipt
	if err := d.ReadJSON(name, &intent); os.IsNotExist(err) {
		intent = receipt
		intent.Revoked = false
		if err = d.WriteJSON(name, intent, false); err != nil {
			return out, err
		}
	} else if err != nil {
		return out, err
	}
	want := receipt
	want.Revoked = false
	if intent != want {
		return out, fmt.Errorf("monitor revocation intent changed")
	}
	sshDir, err := safefs.Open(filepath.Join(r.Facts.Home, ".ssh"))
	if err != nil {
		return out, err
	}
	defer sshDir.Close()
	lease, err := sshDir.Lock("deploy-authorized-keys.lock", true, false)
	if err != nil {
		return out, err
	}
	defer lease.Close()
	old, err := safefs.ReadFile(sshDir, "authorized_keys", 1<<20)
	if err != nil {
		return out, err
	}
	marker := "deploy-monitor:" + reservation.Producer.Epoch + ":" + r.Server
	var kept []string
	found := false
	for _, line := range strings.Split(strings.TrimSuffix(string(old), "\n"), "\n") {
		if line == "" {
			continue
		}
		if strings.Contains(line, marker) {
			if found || line != receipt.Line {
				return out, fmt.Errorf("monitor authorized key changed before revocation")
			}
			found = true
			continue
		}
		kept = append(kept, line)
	}
	if found {
		if err = safefs.ReplaceFile(sshDir, "authorized_keys", old, []byte(strings.Join(kept, "\n")+"\n"), 0600); err != nil {
			return out, err
		}
	}
	receipt.Revoked = true
	if err = d.WriteJSON("receipt.json", receipt, true); err != nil {
		return out, err
	}
	out.Monitor.Revocation = &monitorRevocation{Target: r.Server, Receipt: receipt}
	return out, nil
}
