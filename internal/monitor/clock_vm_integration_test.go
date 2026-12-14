//go:build linux && monitorintegration

package monitor

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/config"
)

const vmMonitorRoot = "/home/podman/deploy-monitor-vm-clock"

func vmMonitorRuntime(t *testing.T) Runtime {
	t.Helper()
	if os.Getenv("DEPLOY_MONITOR_VM") != "isolated" {
		t.Fatal("requires the disposable VM driver")
	}
	if _, err := os.Stat("/etc/deploy-e2e-vm-owned"); err != nil {
		t.Fatal(err)
	}
	r := fixtureRuntime(t)
	yes := true
	r.Policy.Local = &yes
	r.Policy.Probes = map[string]config.MonitorProbe{}
	above, recover := 100.0, 99.0
	r.Policy.HostThresholds = map[string]config.MonitorThreshold{"cpu_percent": {Above: &above, RecoverBelow: &recover, BreachCount: 1, RecoveryCount: 1}}
	if err := config.NormalizeMonitor(&r.Policy); err != nil {
		t.Fatal(err)
	}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	return r
}

func vmMonitorCycle(t *testing.T, r Runtime) State {
	t.Helper()
	if err := Cycle(context.Background(), vmMonitorRoot, r, Collector{}); err != nil {
		t.Fatal(err)
	}
	s, err := Open(vmMonitorRoot, false, r)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	return s.State
}

func TestMonitorVMCPUBaselinePrepare(t *testing.T) {
	r := vmMonitorRuntime(t)
	s, err := Open(vmMonitorRoot, true, r)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	first := vmMonitorCycle(t, r)
	baseline := first.Baseline["local/host"]
	if !baseline.OK || baseline.BootID == "" || baseline.CPUTotal == 0 {
		t.Fatal("actual host counters unavailable", baseline)
	}
	if _, ok := baseline.Values["cpu_percent"]; ok {
		t.Fatal("first sample fabricated CPU usage")
	}
	if first.Subjects["local/host/cpu_percent"].Condition != "unknown" {
		t.Fatal("first sample did not expose warmup")
	}
	time.Sleep(5100 * time.Millisecond)
	second := vmMonitorCycle(t, r)
	measured, ok := second.Baseline["local/host"].Values["cpu_percent"]
	if !ok || measured < 0 || measured > 100 || second.Subjects["local/host/cpu_percent"].Condition != "ok" {
		t.Fatal("second actual sample did not establish bounded CPU usage", second)
	}
	t.Log("MON-05 real /proc first-sample warmup and subsequent CPU baseline passed")
}

func TestMonitorVMCPUBaselineReboot(t *testing.T) {
	r := vmMonitorRuntime(t)
	s, err := Open(vmMonitorRoot, false, r)
	if err != nil {
		t.Fatal(err)
	}
	previous := s.State
	s.Close()
	// The driver really powers off QEMU and boots the same persistent disk.
	current := hostObservation("local/host")
	if !current.OK || current.BootID == previous.Baseline["local/host"].BootID {
		t.Fatal("VM did not reboot")
	}
	first := vmMonitorCycle(t, r)
	if first.Reservation != previous.Reservation || first.Sequence != previous.Sequence+1 {
		t.Fatal("reboot replaced monitoring authority")
	}
	if _, ok := first.Baseline["local/host"].Values["cpu_percent"]; ok {
		t.Fatal("reboot computed a cross-boot CPU delta")
	}
	if first.Subjects["local/host/cpu_percent"].Condition != "unknown" {
		t.Fatal("first reboot sample falsely healthy")
	}
	time.Sleep(5100 * time.Millisecond)
	second := vmMonitorCycle(t, r)
	value, ok := second.Baseline["local/host"].Values["cpu_percent"]
	if !ok || value < 0 || value > 100 || second.Subjects["local/host/cpu_percent"].Condition != "ok" {
		t.Fatal("new boot did not establish independent CPU baseline")
	}
	t.Log("MON-05 actual reboot retained identity, invalidated old counters and established a fresh bounded CPU delta")
}
