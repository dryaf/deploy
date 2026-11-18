package workerctl

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/monitor"
	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/safefs"
	"golang.org/x/crypto/ssh"
)

func TestMonitorSourceRetirementAcknowledgesDurablyAndFencesOldGrantReplay(t *testing.T) {
	ctx := context.Background()
	helper := elfFixture(t, runtime.GOARCH)
	home := t.TempDir()
	epoch, _ := safefs.NewID("n")
	generation, _ := safefs.NewID("n")
	grant, _ := safefs.NewID("n")
	public, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}
	pub := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	reservation := monitor.Reservation{Version: 1, Producer: protocol.Producer{ID: "monitor-worker", Epoch: epoch}, Generation: generation}
	policy := monitor.AgentPolicy{Version: 1, Target: "retired", Probes: map[string]config.MonitorProbe{}}
	r := ControlRequest{Version: 1, Worker: "monitor-agent", Server: "retired", Action: "apply", Facts: TargetFacts{Arch: runtime.GOARCH, Home: home}, HelperSHA256: helper.SHA256, Monitor: &MonitorControlInput{Policy: &policy, Reservation: &reservation, PublicKey: pub, GrantID: grant}}
	if _, err = applyMonitorAgent(ctx, r, helper.File); err != nil {
		t.Fatal(err)
	}
	auth := filepath.Join(home, ".ssh", "authorized_keys")
	enrolled, err := os.ReadFile(auth)
	if err != nil {
		t.Fatal(err)
	}
	r.Action = "revoke"
	revoked, err := applyMonitorAgent(ctx, r, helper.File)
	if err != nil || revoked.Monitor.Revocation == nil {
		t.Fatal("source did not return a durable revocation", err)
	}
	r.Action = "apply"
	if _, err = applyMonitorAgent(ctx, r, helper.File); err == nil {
		t.Fatal("reused a revoked grant before the Pi had recorded its completion")
	}
	r.Action = "revoke"
	pd, err := safefs.EnsureOwnedDirectory(filepath.Join(t.TempDir(), "pi"))
	if err != nil {
		t.Fatal(err)
	}
	defer pd.Close()
	prep := monitorPreparation{Version: 1, Reservation: reservation, PublicKeys: map[string]string{"retired": pub}, KeyGrants: map[string]string{"retired": grant}}
	if err = pd.WriteJSON("installation.json", prep, false); err != nil {
		t.Fatal(err)
	}
	if err = recordMonitorRevocation(pd, &prep, *revoked.Monitor.Revocation); err != nil {
		t.Fatal(err)
	}
	// Lose the Pi acknowledgement, inspect its durable state, then replay the
	// same source receipt without recreating or removing a different grant.
	if err = pd.ReadJSON("installation.json", &prep); err != nil {
		t.Fatal(err)
	}
	if err = recordMonitorRevocation(pd, &prep, *revoked.Monitor.Revocation); err != nil {
		t.Fatal("lost completion acknowledgement did not resume", err)
	}
	if len(prep.PublicKeys) != 0 || len(prep.KeyGrants) != 0 || len(prep.Revocations) != 1 {
		t.Fatal("completed revocation remains pending")
	}
	newGrant, _ := safefs.NewID("n")
	r.Action, r.Monitor.GrantID = "apply", newGrant
	if _, err = applyMonitorAgent(ctx, r, helper.File); err != nil {
		t.Fatal("explicit reinstall did not establish a fresh grant", err)
	}
	prep.PublicKeys["retired"], prep.KeyGrants["retired"] = pub, newGrant
	if err = pd.WriteJSON("installation.json", prep, true); err != nil {
		t.Fatal(err)
	}
	before := protocol.Hash(prep)
	if err = recordMonitorRevocation(pd, &prep, *revoked.Monitor.Revocation); err == nil || protocol.Hash(prep) != before {
		t.Fatal("an old receipt removed the reinstalled grant")
	}
	r.Action, r.Monitor.GrantID = "revoke", grant
	if _, err = applyMonitorAgent(ctx, r, helper.File); err == nil {
		t.Fatal("stale revocation removed the reinstalled source key")
	}
	actual, err := os.ReadFile(auth)
	if err != nil || !bytes.Equal(actual, enrolled) {
		t.Fatal("stale source revocation changed authorization", err)
	}
	r.Monitor.GrantID = newGrant
	second, err := applyMonitorAgent(ctx, r, helper.File)
	if err != nil {
		t.Fatal(err)
	}
	if err = recordMonitorRevocation(pd, &prep, *second.Monitor.Revocation); err != nil {
		t.Fatal(err)
	}
	if protocol.Hash(*revoked.Monitor.Revocation) == protocol.Hash(*second.Monitor.Revocation) {
		t.Fatal("two grants share a revocation identity")
	}
	files, err := filepath.Glob(filepath.Join(pd.File().Name(), "revocations", "*.json"))
	if err != nil || len(files) != 2 {
		t.Fatal("revocation history was overwritten", files, err)
	}
	if err = os.Remove(filepath.Join(pd.File().Name(), "revocations", prep.Revocations["retired"]+".json")); err != nil {
		t.Fatal(err)
	}
	if err = recordMonitorRevocation(pd, &prep, *second.Monitor.Revocation); err == nil {
		t.Fatal("recreated lost completed revocation authority")
	}
	if err = inspectMonitorRevocations(pd, prep); err == nil {
		t.Fatal("lost revocation proof did not block lifecycle inspection")
	}
}

func TestMonitorApplyAndUninstallNoLongerRequireCompletedRetiredHost(t *testing.T) {
	file, catalog := setupFixture(t, `version: 3
servers:
  pi:
    host: pi.example.test
    user: deploy
    monitor_worker: {targets: []}
`)
	// PublicKeys contains active/pending grants only. Completed receipts stay
	// in the Pi's revocation archive and require no SSH to the retired host.
	var out bytes.Buffer
	inspector := &setupInspector{}
	var actions []string
	c := CLI{Out: &out, Inspector: inspector, Controller: qualificationController(func(r ControlRequest) (ControlResult, error) {
		if r.Server != "pi" || r.Worker != "monitor-worker" {
			t.Fatal("contacted a retired source", r.Server, r.Worker)
		}
		actions = append(actions, r.Action)
		state := map[string]string{"prepare": "reserved", "apply": "installed", "status": "disabled", "disable": "disabled", "uninstall": "uninstalled"}[r.Action]
		if state == "" {
			t.Fatal("unexpected control action", r.Action)
		}
		return ControlResult{Version: 1, Code: "ok", State: state, Monitor: &MonitorControlOutput{PublicKeys: map[string]string{}}}, nil
	})}
	for _, operation := range []string{"apply", "uninstall"} {
		if err := c.Run(context.Background(), "monitor-worker", []string{operation, "pi"}, Options{Inventory: file, Catalog: catalog}); err != nil {
			t.Fatal(operation, err)
		}
	}
	if strings.Join(actions, ",") != "prepare,apply,status,disable,uninstall" || len(inspector.calls) != 2 {
		t.Fatal("unexpected retired-source work", actions, inspector.calls)
	}
}
