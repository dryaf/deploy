//go:build linux && backupintegration

package backup

import (
	"context"
	"os"
	"testing"
	"time"

	notify "github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/process"
	"github.com/dryaf/deploy/internal/safefs"
	"github.com/dryaf/deploy/internal/testutil"
)

const vmClockRoot = "/home/podman/deploy-vm-clock"

type vmClockPlan struct {
	Runtime  WorkerInstallation
	Snapshot notify.Snapshot
	Boot     string
	Uptime   float64
}

func TestBackupVMClockPrepare(t *testing.T) {
	requireScheduleVM(t)
	testutil.Must(t, os.Mkdir(vmClockRoot, 0700))
	f := newBackupEvaluationFixture(t)
	boot, uptime, err := process.HostClock()
	testutil.Must(t, err)
	f.clock = backupEvaluationClock{time.Now().UTC(), boot, uptime}
	f.refreshProbe(t)
	evaluation, _, err := evaluateAndFreezeBackupNotifications(context.Background(), f.state, f.config, time.Now())
	testutil.Must(t, err)
	if evaluation.Snapshot.Subjects[0].Condition != "ok" {
		t.Fatal("initial real-clock observation is not healthy", evaluation)
	}
	testutil.Must(t, f.state.Close())
	testutil.Must(t, os.Rename(f.state.directory, vmClockRoot+"/state"))
	d, err := safefs.Open(vmClockRoot)
	testutil.Must(t, err)
	defer d.Close()
	testutil.Must(t, d.WriteJSON("plan.json", vmClockPlan{f.config, evaluation.Snapshot, boot, uptime}, false))
	t.Log("V+F actual guest wall/boot/uptime observations; synthetic initial producer qualification")
}

func TestBackupVMClockObserve(t *testing.T) {
	requireScheduleVM(t)
	phase := os.Getenv("DEPLOY_VM_CLOCK_PHASE")
	if phase != "backward" && phase != "forward" && phase != "restored" && phase != "reboot" {
		t.Fatal("unknown clock scenario")
	}
	d, err := safefs.Open(vmClockRoot)
	testutil.Must(t, err)
	defer d.Close()
	var plan vmClockPlan
	testutil.Must(t, d.ReadJSON("plan.json", &plan))
	boot, uptime, err := process.HostClock()
	testutil.Must(t, err)
	now := time.Now().UTC()
	if phase == "reboot" {
		if boot == plan.Boot {
			t.Fatal("reboot case did not change the actual kernel boot identity")
		}
	} else if boot != plan.Boot || uptime < plan.Uptime {
		t.Fatal("wall-clock-only case unexpectedly changed boot/uptime")
	}
	if phase == "backward" && !now.Before(plan.Snapshot.EvaluatedAt.Add(-30*time.Minute)) {
		t.Fatal("actual guest wall clock did not move backward")
	}
	if phase == "forward" && !now.After(plan.Snapshot.EvaluatedAt.Add(30*time.Minute)) {
		t.Fatal("actual guest wall clock did not move forward")
	}
	s, err := openBackupState(vmClockRoot+"/state", false)
	testutil.Must(t, err)
	defer s.Close()
	evaluation, messages, err := evaluateAndFreezeBackupNotifications(context.Background(), s, plan.Runtime, now)
	testutil.Must(t, err)
	if evaluation.Snapshot.Subjects[0].Condition == "ok" || evaluation.Snapshot.Sequence <= plan.Snapshot.Sequence {
		t.Fatal("old evidence claimed health after a real clock discontinuity", phase, evaluation)
	}
	for _, message := range messages {
		if message.Kind == "recovery" {
			t.Fatal("clock discontinuity manufactured a recovery notification")
		}
	}
	var suspect bool
	testutil.Must(t, s.get("clock_suspect", &suspect))
	if !suspect {
		t.Fatal("process restart or clock restoration cleared retained clock uncertainty")
	}
	testutil.Must(t, d.WriteJSON(phase+".json", struct {
		Phase    string
		Boot     string
		Uptime   float64
		Snapshot notify.Snapshot
	}{phase, boot, uptime, evaluation.Snapshot}, false))
	t.Log("SCH-08", phase, "new process retains uncertainty; no stale health or fabricated recovery", boot, uptime)
}
