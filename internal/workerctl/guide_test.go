package workerctl

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/backup"
	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/monitor"
)

type installedGuideInspector struct{ setupInspector }

func TestQuickGuideFreshMonitor(t *testing.T) {
	paths := ResolvedPaths{Control: filepath.Join(t.TempDir(), "missing")}
	for _, action := range []string{"status", "plan"} {
		r, err := operateMonitorInstallation(t.Context(), ControlRequest{Action: action, Server: "pi"}, paths, "")
		if err != nil || r.State != "not_installed" {
			t.Fatal(action, r, err)
		}
	}
	if _, err := os.Stat(paths.Control); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("inspection created control directory", err)
	}
}

func (*installedGuideInspector) Status(context.Context, config.ServerConfig, string, ResolvedPaths) (TargetStatus, error) {
	return TargetStatus{Paths: []PathObservation{{Name: "manifest", Exists: true, Safe: true}, {Name: "state", Exists: true, Safe: true}}}, nil
}

func TestQuickGuideUsesObservedProgress(t *testing.T) {
	file, catalog := setupFixture(t, backupOnlyInventory)
	for _, test := range []struct {
		state, code, want string
		recent            bool
		pending           []string
		fail              bool
	}{
		{"qualification_required", "ok", "backup", false, nil, false},
		{"qualification_required", "ok", "verify", true, []string{"application_restore"}, false},
		{"qualification_required", "ok", "activate", true, nil, false},
		{"active_recorded", "ok", "", true, nil, false},
		{"resumable", "pending_operation", "resume", false, nil, false},
		{"resumable", "pending_removal", "", false, nil, true},
		{"needs_action", "policy_changed", "", false, nil, true},
		{"unknown", "unavailable", "", false, nil, true},
	} {
		t.Run(test.code+test.want, func(t *testing.T) {
			var out bytes.Buffer
			prompts := 0
			c := CLI{Out: &out, Err: &out, Inspector: &installedGuideInspector{}, Prompt: setupPrompt(func(_ context.Context, label string, secret bool) (string, error) {
				prompts++
				if test.want == "" || !strings.Contains(label, "Type "+test.want+" ") || secret {
					t.Fatal(label)
				}
				return "", nil
			}), Controller: qualificationController(func(r ControlRequest) (ControlResult, error) {
				if r.Action != "status" {
					t.Fatal("unconfirmed action", r.Action)
				}
				return ControlResult{Version: 1, State: test.state, Code: test.code, Backup: &backup.SetupObservation{RecentSuccessfulBackup: test.recent, PendingQualification: test.pending}}, nil
			})}
			err := c.RunShortcut(context.Background(), "setup", nil, Options{Inventory: file, Catalog: catalog})
			if (err != nil) != test.fail || (prompts == 1) != (test.want != "") {
				t.Fatal(err, out.String(), prompts)
			}
		})
	}
}

func TestQuickGuideInstallsBothWorkersWithoutAlerts(t *testing.T) {
	body := strings.Replace(backupOnlyInventory, "    backup_worker:", "    monitor_worker: {}\n    backup_worker:", 1)
	inv, err := config.ParseInventory("server.yaml", []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	d := *inv.Servers["manager"].Desired
	lines := []workerStatus{{kind: "backup-worker", result: ControlResult{State: "not_installed"}}, {kind: "monitor-worker", result: ControlResult{State: "not_installed"}}}
	for i, kind := range []string{"backup-worker", "monitor-worker"} {
		step, err := nextGuideStep(d, lines)
		if err != nil || step.verb != "install" || step.action.worker != kind || setupActions(d)[2+i].worker != kind {
			t.Fatal(step, err)
		}
		lines[i].result = ControlResult{State: "qualification_required", Backup: &backup.SetupObservation{}}
	}
}

func TestQuickGuideSelectsSharedPhases(t *testing.T) {
	inv, err := config.ParseInventory("server.yaml", []byte(strings.Replace(cliInventory, "    backup_worker:", "    monitor_worker: {}\n    backup_worker:", 1)))
	if err != nil {
		t.Fatal(err)
	}
	s := inv.Servers["manager"]
	lines := []workerStatus{{kind: "notification-worker", result: ControlResult{State: "needs_qualification"}}, {kind: "backup-worker", result: ControlResult{State: "qualification_required", Backup: &backup.SetupObservation{}}}, {kind: "monitor-worker", result: ControlResult{State: "reserved"}}}
	assert := func(verb, kind string) {
		t.Helper()
		step, err := nextGuideStep(*s.Desired, lines)
		if err != nil || step.verb != verb || step.action.worker != kind {
			t.Fatal(step, err)
		}
	}
	assert("send", "notification-worker")
	lines[0].result.State = "needs_activation"
	assert("activate", "monitor-worker")
	lines[0].result.State = "delivery_admitted"
	lines[1].result.Backup.SharedReportingPending = true
	assert("resume", "monitor-worker")
	lines[1].result.Backup.SharedReportingPending = false
	assert("backup", "backup-worker")
	lines[1].result.State = "active_recorded"
	assert("resume", "monitor-worker")
	st := &monitor.Status{Stale: true}
	lines[2].result = ControlResult{State: "inactive", Code: "stale", Monitor: &MonitorControlOutput{Status: st}}
	assert("observe", "monitor-worker")
	st.Stale = false
	st.Subjects = map[string]monitor.SubjectState{"host": {Condition: "ok"}}
	assert("verify", "monitor-worker")
	st.State.RuntimeHash = "current"
	st.State.QualifiedHash = "current"
	assert("activate", "monitor-worker")
	lines[2].result.State = "active"
	lines[2].result.Code = "ok"
	assert("", "")
	lines[0].result.State = "delivery_unknown"
	if _, err := nextGuideStep(*s.Desired, lines); err == nil {
		t.Fatal("unknown delivery advanced setup")
	}
}

func TestQuickGuideDeclineOrEditedInventoryNeverMutates(t *testing.T) {
	for _, command := range []string{"setup", "update"} {
		for _, change := range []bool{false, true} {
			file, catalog := setupFixture(t, backupOnlyInventory)
			var out bytes.Buffer
			asked := false
			c := CLI{Out: &out, Err: &out, Inspector: &setupInspector{}, Prompt: setupPrompt(func(_ context.Context, label string, _ bool) (string, error) {
				asked = true
				if !change {
					return "", nil
				}
				if err := os.WriteFile(file, []byte(strings.Replace(backupOnlyInventory, "example.com", "changed.test", 1)), 0600); err != nil {
					t.Fatal(err)
				}
				if command == "setup" {
					return "install", nil
				}
				return "update", nil
			}), Controller: qualificationController(func(r ControlRequest) (ControlResult, error) {
				t.Fatal("unexpected mutation", r.Action)
				return ControlResult{}, nil
			})}
			err := c.RunShortcut(context.Background(), command, nil, Options{Inventory: file, Catalog: catalog})
			if (err != nil) != change || !asked {
				t.Fatal(command, err, out.String())
			}
		}
	}
}

func TestWorkerOverviewPartialFailureAndStaleResults(t *testing.T) {
	inv, err := config.ParseInventory("server.yaml", []byte(cliInventory))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(-4 * time.Hour)
	free := uint64(2 << 30)
	c := CLI{Inspector: &installedGuideInspector{}, Controller: qualificationController(func(r ControlRequest) (ControlResult, error) {
		if r.Worker == "notification-worker" {
			return ControlResult{}, errors.New("private upstream error")
		}
		return ControlResult{Version: 1, State: "active_recorded", Code: "ok", Backup: &backup.SetupObservation{LastSuccessfulRun: &now, ArchiveFreeBytes: &free}}, nil
	})}
	file, catalog := setupFixture(t, cliInventory)
	lines, err := c.Overview(context.Background(), inv, "manager", Options{Inventory: file, Catalog: catalog})
	if err == nil || len(lines) != 2 || lines[0].State != "unknown" || !strings.Contains(lines[1].Description, "overdue") || !strings.Contains(lines[1].Description, "2.0 GiB") || strings.Contains(lines[0].Next, "private") {
		t.Fatal(err, lines)
	}
}

func TestWorkersUnreachableMonitorDoesNotRecommendInstallingTools(t *testing.T) {
	body := strings.Replace(backupOnlyInventory, "    backup_worker:", "    monitor_worker: {}\n    backup_worker:", 1)
	file, catalog := setupFixture(t, body)
	var out bytes.Buffer
	c := CLI{Inspector: &setupInspector{fail: map[string]bool{"raspberrypi.local": true}}, Out: &out}
	if err := c.RunWorkers(t.Context(), []string{"check"}, Options{Inventory: file, Catalog: catalog}); err == nil || !strings.Contains(out.String(), "Could not inspect") || strings.Contains(out.String(), "Install systemctl") || strings.Contains(out.String(), "Install busctl") {
		t.Fatal(err, out.String())
	}
}

func TestWorkerOverviewBackupAttempt(t *testing.T) {
	at := time.Now().UTC().Add(-time.Hour)
	next := time.Now().UTC().Add(time.Hour)
	b := &backup.SetupObservation{LastSuccessfulRun: &at, LatestAttempt: &backup.RunObservation{At: at.Add(time.Minute), State: "failed", Reason: "Check the source"}, TimerState: "active", NextScheduledRun: &next}
	inv, err := config.ParseInventory("server.yaml", []byte(backupOnlyInventory))
	if err != nil {
		t.Fatal(err)
	}
	line := describeWorker("manager", "backup-worker", inv.Servers["manager"], ControlResult{State: "active_recorded", Backup: b}, Options{})
	for _, want := range []string{"failed", "Check the source", "Last successful", "next "} {
		if !strings.Contains(line.Description+line.Detail, want) {
			t.Fatal(line)
		}
	}
}

func TestQuickGuideChecksHostsBeforeCredentials(t *testing.T) {
	file, catalog := setupFixture(t, cliInventory)
	c := CLI{Inspector: &setupInspector{fail: map[string]bool{"example.com": true, "raspberrypi.local": true}}, Prompt: setupPrompt(func(context.Context, string, bool) (string, error) {
		t.Fatal("asked before prerequisite checks")
		return "", nil
	})}
	before, _ := os.ReadFile(file)
	err := c.RunShortcut(t.Context(), "setup", nil, Options{Inventory: file, Catalog: catalog})
	after, _ := os.ReadFile(file)
	if err == nil || !strings.Contains(err.Error(), "prerequisite") || !bytes.Equal(before, after) {
		t.Fatal(err)
	}
}

func TestQuickGuideBackupAcknowledgementIsNotSuccess(t *testing.T) {
	for _, state := range []string{"start_requested", "running_or_busy"} {
		var out bytes.Buffer
		c := CLI{Out: &out, everyday: true}
		v := Invocation{Server: "pi", Options: Options{Inventory: "custom hosts.yaml"}}
		if err := c.showResult(v, "backup-worker", ControlResult{State: state, Code: "ok"}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "deploy --servers 'custom hosts.yaml' status") || strings.Contains(out.String(), "success") {
			t.Fatal(out.String())
		}
	}
}
