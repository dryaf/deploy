package workerctl

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/dryaf/deploy/internal/backup"
	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/monitor"
	"github.com/dryaf/deploy/internal/notification/install"
	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/notification/provider"
	"github.com/dryaf/deploy/internal/safefs"
	"golang.org/x/crypto/ssh"
)

func TestMonitorAgentEnrollmentUpdatesAndRevokesOnlyItsOwnKey(t *testing.T) {
	a := elfFixture(t, runtime.GOARCH)
	home := t.TempDir()
	epoch, _ := safefs.NewID("n")
	generation, _ := safefs.NewID("n")
	public, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}
	reservation := monitor.Reservation{Version: 1, Producer: protocol.Producer{ID: "monitor-worker", Epoch: epoch}, Generation: generation}
	policy := monitor.AgentPolicy{Version: 1, Target: "app", Probes: map[string]config.MonitorProbe{}}
	r := ControlRequest{Version: 1, Worker: "monitor-agent", Server: "app", Action: "apply", Facts: TargetFacts{Arch: runtime.GOARCH, Home: home}, HelperSHA256: a.SHA256, Monitor: &MonitorControlInput{Policy: &policy, Reservation: &reservation, PublicKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))}}
	sshdir := filepath.Join(home, ".ssh")
	if err = os.Mkdir(sshdir, 0700); err != nil {
		t.Fatal(err)
	}
	original := []byte("# operator key and comments remain intact\n")
	auth := filepath.Join(sshdir, "authorized_keys")
	if err = os.WriteFile(auth, original, 0600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	result, err := applyMonitorAgent(ctx, r, a.File)
	if err != nil || result.Monitor.PolicyHash != policy.Hash() {
		t.Fatal(result, err)
	}
	first, err := os.ReadFile(auth)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(first), "restrict,command=\"") || !strings.Contains(string(first), "monitor-agent serve --policy") || !strings.Contains(string(first), policy.Hash()) || !strings.HasPrefix(string(first), string(original)) {
		t.Fatal("missing restricted command or unrelated key lost")
	}
	if _, err = applyMonitorAgent(ctx, r, a.File); err != nil {
		t.Fatal("enrollment did not resume", err)
	}
	same, _ := os.ReadFile(auth)
	if string(same) != string(first) {
		t.Fatal("repeated enrollment duplicated key")
	}
	policy.Probes["database"] = config.MonitorProbe{Kind: "sqlite", Server: "app", Path: filepath.Join(home, "app.sqlite")}
	if _, err = applyMonitorAgent(ctx, r, a.File); err != nil {
		t.Fatal("policy update did not preserve key identity", err)
	}
	r.Action = "revoke"
	if _, err = applyMonitorAgent(ctx, r, a.File); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(auth)
	if string(after) != string(original) {
		t.Fatal("revocation changed unrelated administrator authorization", string(after))
	}
	if _, err = applyMonitorAgent(ctx, r, a.File); err != nil {
		t.Fatal("revocation did not resume", err)
	}
	// Explicit reinstall restores the same known restricted key and policy.
	r.Action = "apply"
	r.Monitor.GrantID, err = safefs.NewID("n")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = applyMonitorAgent(ctx, r, a.File); err != nil {
		t.Fatal("explicit re-enrollment failed", err)
	}
}

func TestMonitorRuleChangesDoNotChangeBackupOrGatewayPolicyScope(t *testing.T) {
	inv, err := config.ReadInventory(writeMonitorScopeFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	d := *inv.Servers["pi"].Desired
	beforeBackup, _ := backupDesired(d).Fingerprint()
	beforeGateway, _ := d.NotificationFingerprint()
	rule := d.Monitor.HostThresholds["cpu_percent"]
	value := 85.0
	rule.Above = &value
	d.Monitor.HostThresholds["cpu_percent"] = rule
	d.Monitor.History.Retention = "48h"
	afterBackup, _ := backupDesired(d).Fingerprint()
	afterGateway, _ := d.NotificationFingerprint()
	if beforeBackup != afterBackup || beforeGateway != afterGateway {
		t.Fatal("monitor-only edits staged another worker")
	}
}

func writeMonitorScopeFixture(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "server.yaml")
	body := `version: 3
servers:
  app:
    host: app.example.test
    user: deploy
  pi:
    host: pi.example.test
    user: deploy
    backup_worker:
      sources: [app]
    monitor_worker:
      targets: [app]
    notification_worker:
      providers: [telegram]
`
	if err := os.WriteFile(file, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestMonitorGatewayCompilerEnrollsBothRealConsumers(t *testing.T) {
	inv, err := config.ReadInventory(writeMonitorScopeFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	d := *inv.Servers["pi"].Desired
	facts := testFacts()
	facts.Home, err = os.MkdirTemp("", "mon-scope-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(facts.Home) })
	facts.ConfigHome = ""
	facts.StateHome = ""
	facts.DataHome = ""
	paths, err := ResolvePaths("notification-worker", d.Notification.Paths, facts)
	if err != nil {
		t.Fatal(err)
	}
	monitorPaths, err := ResolvePaths("monitor-worker", d.Monitor.Paths, facts)
	if err != nil {
		t.Fatal(err)
	}
	reservation, err := monitor.Reserve(monitorPaths.State)
	if err != nil {
		t.Fatal(err)
	}
	p := d.Notification.Providers["telegram"]
	p.TokenFile = filepath.Join(facts.Home, "token")
	p.ChatIDFile = filepath.Join(facts.Home, "chat")
	d.Notification.Providers["telegram"] = p
	profile := provider.Profile{Kind: "telegram", TokenFile: p.TokenFile, ChatFile: p.ChatIDFile, Destination: strings.Repeat("a", 64)}
	id, _ := safefs.NewID("w")
	epoch, _ := safefs.NewID("n")
	generation, _ := safefs.NewID("g")
	backupReservation := backup.ProducerReservation{Version: 1, Producer: protocol.Producer{ID: id, Epoch: epoch}, Generation: generation}
	bindings := NotificationBindings{Providers: map[string]provider.Profile{"telegram": profile}, Producers: map[string]ProducerBinding{"backup-worker": {Producer: backupReservation.Producer, Generation: generation}}}
	if _, err = CompileNotification(d, facts, paths, bindings); err == nil {
		t.Fatal("partial consumer reservation was admitted")
	}
	compiled, err := compileReservedNotification(d, facts, paths, install.RuntimeInput{Providers: bindings.Providers}, backupReservation)
	if err != nil {
		t.Fatal(err)
	}
	if len(compiled.Input.Worker.Producers) != 2 {
		t.Fatal("missing real shared consumer")
	}
	found := map[protocol.Producer]bool{}
	for _, enrollment := range compiled.Input.Worker.Producers {
		found[enrollment.Producer] = true
	}
	if !found[reservation.Producer] || !found[backupReservation.Producer] {
		t.Fatal("invented a consumer identity")
	}
	d.Backup = nil
	compiled, err = compileReservedNotification(d, facts, paths, install.RuntimeInput{Providers: bindings.Providers}, backup.ProducerReservation{})
	if err != nil || len(compiled.Input.Worker.Producers) != 1 || compiled.Input.Worker.Producers[0].Producer != reservation.Producer {
		t.Fatal("monitor-only enrollment lost identity", err)
	}
	d.Monitor.Interval, d.Monitor.StaleAfter = "60.1s", "180.5s"
	compiled, err = compileReservedNotification(d, facts, paths, install.RuntimeInput{Providers: bindings.Providers}, backup.ProducerReservation{})
	if err != nil || compiled.Input.Worker.Producers[0].MaxEvidenceSeconds != 181 || compiled.Input.Worker.Producers[0].MaxSilenceSeconds != 181 {
		t.Fatal("gateway enrollment rounded below valid monitor evidence", compiled.Input.Worker.Producers, err)
	}
}
