package workerctl

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/monitor"
	"github.com/dryaf/deploy/internal/safefs"
)

func TestWorkersGuideResumesMonitoringCoordinator(t *testing.T) {
	for _, shared := range []bool{false, true} {
		t.Run(map[bool]string{false: "monitor-only", true: "shared"}[shared], func(t *testing.T) {
			body := "version: 3\nservers:\n  pi:\n    host: pi.test\n    user: deploy\n    monitor_worker:\n      notifications: {enabled: false}\n"
			if shared {
				body = "version: 3\nservers:\n  pi:\n    host: pi.test\n    user: deploy\n    monitor_worker: {}\n    backup_worker: {sources: [app]}\n    notification_worker: {providers: [telegram]}\n  app: {host: app.test, user: deploy}\n"
			}
			file, catalog := setupFixture(t, body)
			var out bytes.Buffer
			inv, err := config.ReadInventory(file)
			if err != nil {
				t.Fatal(err)
			}
			actions := setupActions(*inv.Servers["pi"].Desired)
			if actions[2].worker != "monitor-worker" {
				t.Fatal("wrong initial coordinator")
			}
			// Stop at the real coordinator's prepare request: no send, link,
			// backup or activation may be manufactured by the resume shortcut.
			stop := context.Canceled
			calls := 0
			c := CLI{Out: &out, Err: &out, Inspector: &setupInspector{}, SourceTrust: func(context.Context, config.ServerConfig) (string, error) {
				return "app.test ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIE1o5vtv5sZUX5Z9IvXcwumzuSWNjhtcj32NX4qOF1bi\n", nil
			}, Prompt: StreamPrompt{Input: bufio.NewReader(strings.NewReader("resume\ndone\n"))}, Controller: qualificationController(func(r ControlRequest) (ControlResult, error) {
				calls++
				if r.Worker != "monitor-worker" || r.Action != "prepare" {
					t.Fatalf("wrong resumed coordinator: %s %s", r.Worker, r.Action)
				}
				return ControlResult{}, stop
			})}
			err = c.RunWorkers(context.Background(), []string{"setup", "pi"}, Options{Inventory: file, Catalog: catalog})
			if err != stop || calls != 1 || !strings.Contains(out.String(), "deploy monitor-worker resume pi") {
				t.Fatalf("resume did not reach monitoring: calls=%d err=%v\n%s", calls, err, out.String())
			}
		})
	}
}

func TestMonitorInterruptedUninstallResumesThroughCoordinator(t *testing.T) {
	file, _ := setupFixture(t, "version: 3\nservers:\n  pi:\n    host: pi.test\n    user: deploy\n    monitor_worker:\n      notifications: {enabled: false}\n")
	inv, err := config.ReadInventory(file)
	if err != nil {
		t.Fatal(err)
	}
	facts := testFacts()
	facts.Home = t.TempDir()
	facts.ConfigHome = ""
	facts.StateHome = ""
	facts.DataHome = ""
	paths, err := ResolvePaths("monitor-worker", inv.Servers["pi"].Desired.Monitor.Paths, facts)
	if err != nil {
		t.Fatal(err)
	}
	runtimeInput := monitor.Runtime{Version: 1, HelperSHA256: strings.Repeat("a", 64), Policy: *inv.Servers["pi"].Desired.Monitor}
	s, err := monitor.Open(paths.State, true, runtimeInput)
	if err != nil {
		t.Fatal(err)
	}
	reservation := s.State.Reservation
	s.Close()
	control, err := safefs.EnsureOwnedDirectory(paths.Control)
	if err != nil {
		t.Fatal(err)
	}
	defer control.Close()
	lease, err := control.Lock("operation.lock", true, true)
	if err != nil {
		t.Fatal(err)
	}
	lease.Close()
	runtimePath := filepath.Join(paths.Control, "runtime.json")
	raw, _ := json.Marshal(runtimeInput)
	if err = os.WriteFile(runtimePath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	prep := monitorPreparation{Version: 1, UID: facts.UID, Home: facts.Home, Reservation: reservation, Phase: "uninstalling", Runtime: runtimePath, PublicKeys: map[string]string{}}
	if err = control.WriteJSON("installation.json", prep, false); err != nil {
		t.Fatal(err)
	}
	units, err := safefs.EnsureOwnedDirectory(paths.UnitDirectory)
	if err != nil {
		t.Fatal(err)
	}
	units.Close()
	bin := t.TempDir()
	log := filepath.Join(bin, "calls")
	fail := filepath.Join(bin, "fail")
	if err = os.WriteFile(fail, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(bin, "systemctl"), []byte("#!/bin/sh\n[ \"$*\" = '--user daemon-reload' ] || exit 9\nprintf '%s\\n' \"$*\" >> \"$MONITOR_TEST_MANAGER_LOG\"\n[ ! -e \"$MONITOR_TEST_MANAGER_FAIL\" ]\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("MONITOR_TEST_MANAGER_LOG", log)
	t.Setenv("MONITOR_TEST_MANAGER_FAIL", fail)
	var actions []string
	var out bytes.Buffer
	c := CLI{Out: &out, Controller: qualificationController(func(r ControlRequest) (ControlResult, error) {
		actions = append(actions, r.Action)
		return operateMonitorInstallation(context.Background(), r, paths, "")
	})}
	r := ControlRequest{Version: 1, Worker: "monitor-worker", Server: "pi", Facts: facts, Desired: *inv.Servers["pi"].Desired}
	// A second reload failure keeps the retained removal intent retryable.
	if err = c.uninstallMonitor(context.Background(), Invocation{Server: "pi"}, inv, facts, Artifact{}, r); err == nil {
		t.Fatal("ignored reload failure")
	}
	if err = control.ReadJSON("installation.json", &prep); err != nil || prep.Phase != "uninstalling" {
		t.Fatal("lost removal intent", err)
	}
	if err = os.Remove(fail); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = c.uninstallMonitor(context.Background(), Invocation{Server: "pi"}, inv, facts, Artifact{}, r); err != nil {
			t.Fatal("public uninstall did not finish/repeat", err)
		}
	}
	if strings.Join(actions, ",") != "status,uninstall,status,uninstall,status,uninstall" {
		t.Fatal("re-disabled deleted service", actions)
	}
	if err = control.ReadJSON("installation.json", &prep); err != nil || prep.Phase != "uninstalled" {
		t.Fatal("did not commit completion", err)
	}
	if raw, err = os.ReadFile(log); err != nil || strings.Count(string(raw), "daemon-reload") != 2 {
		t.Fatal("unexpected manager operations", string(raw), err)
	}
	if _, err = os.Stat(filepath.Join(paths.UnitDirectory, monitorUnitName)); !os.IsNotExist(err) {
		t.Fatal("recreated removed service", err)
	}
	state, err := monitor.OpenReadOnly(paths.State, runtimeInput)
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close()
	if state.State.Reservation != reservation || state.State.Active {
		t.Fatal("changed retained identity or activation")
	}
}
