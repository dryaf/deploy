package workerctl

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dryaf/deploy/internal/backup"
	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/notification/install"
	"github.com/dryaf/deploy/internal/safefs"
)

func TestBackupQualificationControlKeepsExactPinsAndSeparateActivation(t *testing.T) {
	file := filepath.Join(t.TempDir(), "server.yaml")
	if err := os.WriteFile(file, []byte(backupOnlyInventory), 0600); err != nil {
		t.Fatal(err)
	}
	inv, err := config.ReadInventory(file)
	if err != nil {
		t.Fatal(err)
	}
	p, err := DeclarationPlan(inv, "backup-worker", "manager", "qualify")
	if err != nil {
		t.Fatal(err)
	}
	r := ControlRequest{Version: 1, Worker: "backup-worker", Server: "manager", Action: "qualify-begin", Desired: *inv.Servers["manager"].Desired, DesiredHash: p.DesiredHash, HelperSHA256: strings.Repeat("a", 64), Facts: TargetFacts{OS: "linux", Arch: "arm64", UID: 1000, User: "deploy", Home: "/home/deploy", Linger: true}}
	id, _ := safefs.NewID("n")
	calls := 0
	qualify := func(_ context.Context, home, desired, helper, action string, o install.QualificationObservation) (install.QualificationSession, error) {
		calls++
		if home != r.Facts.Home || desired != r.DesiredHash || helper != r.HelperSHA256 || action != "begin" || o != (install.QualificationObservation{}) {
			t.Fatal("changed backup qualification binding")
		}
		return install.QualificationSession{ID: id, Recorded: true, EvidenceComplete: true}, nil
	}
	activated := 0
	activate := func(_ context.Context, home, desired, helper string) (backup.ActivationResult, error) {
		activated++
		if home != r.Facts.Home || desired != r.DesiredHash || helper != r.HelperSHA256 {
			t.Fatal("changed activation binding")
		}
		return backup.ActivationResult{State: "active", Unchanged: true}, nil
	}
	result, err := operateBackupControl(context.Background(), r, qualify, activate)
	if err != nil || result.State != "qualification_recorded" || calls != 1 || activated != 0 || !strings.Contains(result.Next, "activate manager") {
		t.Fatal(result, err)
	}
	r.Action = "activate"
	result, err = operateBackupControl(context.Background(), r, qualify, activate)
	if err != nil || result.State != "unchanged" || calls != 1 || activated != 1 {
		t.Fatal(result, err)
	}
	r.Facts.Linger = false
	if _, err = operateBackupControl(context.Background(), r, qualify, activate); err == nil || activated != 1 {
		t.Fatal("activated without lingering")
	}
}

func TestBackupGuidedOfflineCommands(t *testing.T) {
	file := filepath.Join(t.TempDir(), "server.yaml")
	if err := os.WriteFile(file, []byte(backupOnlyInventory), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	c := CLI{Out: &out}
	for _, op := range []string{"qualify", "activate"} {
		out.Reset()
		if err := c.Run(context.Background(), "backup-worker", []string{op, "manager", "--dry-run", "--json", "--servers", file}, Options{}); err != nil {
			t.Fatal(op, err)
		}
		if !strings.Contains(out.String(), `"operation":"`+op+`"`) {
			t.Fatal(out.String())
		}
	}
	if err := c.Run(context.Background(), "backup-worker", []string{"qualify", "manager", "--non-interactive", "--servers", file}, Options{}); err == nil || !strings.Contains(err.Error(), "operator observations") {
		t.Fatal(err)
	}
	if Matches([]string{"activate", "--local"}) || !Matches([]string{"activate", "manager"}) {
		t.Fatal("activation routing lost specialist or short form")
	}
}

func TestBackupActivationWithMonitorUsesBackupPolicyScope(t *testing.T) {
	file := filepath.Join(t.TempDir(), "server.yaml")
	body := strings.Replace(backupOnlyInventory, "  source: {host: example.com, user: app}", `
    monitor_worker:
      targets: [source]
      notifications: {enabled: false}
      probes:
        website: {kind: http, url: "http://app.internal/healthz"}
  source: {host: example.com, user: app}`, 1)
	if err := os.WriteFile(file, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	inv, err := config.ReadInventory(file)
	if err != nil {
		t.Fatal(err)
	}
	p, err := DeclarationPlan(inv, "backup-worker", "manager", "activate")
	if err != nil {
		t.Fatal(err)
	}
	p.Artifacts = &ResolvedArtifacts{Helper: Artifact{File: "/fixture/deploy", SHA256: strings.Repeat("a", 64)}}
	calls := 0
	cli := CLI{Out: &bytes.Buffer{}, Controller: qualificationController(func(r ControlRequest) (ControlResult, error) {
		calls++
		hash, err := declarationFingerprint(r.Desired, r.DesiredScope)
		if err != nil || hash != r.DesiredHash || r.DesiredHash != p.DesiredHash {
			t.Fatal("activation request fails target policy validation", hash, r.DesiredHash, err)
		}
		if r.Desired.Monitor == nil || len(r.Desired.Monitor.Probes) != 0 {
			t.Fatal("backup activation retained monitor-owned probes")
		}
		return ControlResult{Version: 1, Code: "ok", State: "active"}, nil
	})}
	if err := cli.activateBackup(context.Background(), Invocation{Server: "manager"}, inv, testFacts(), p); err != nil || calls != 1 {
		t.Fatal(err, calls)
	}
}
