package backup

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/dryaf/deploy/internal/process"
)

// Rotation stops only this timer. A failed manager query must never be
// journaled as a disabled schedule, since the journal controls the restart.
func rotationTimerUnits() ([]string, error) {
	const timer = "deploy-backup.timer"
	cmd := exec.Command("systemctl", "--user", "is-enabled", timer)
	out := &process.Buffer{Limit: 1024}
	cmd.Stdout = out
	err := process.Run(cmd, 5*time.Second, time.Second)
	status := strings.TrimSpace(out.String())
	if err == nil && (status == "enabled" || status == "enabled-runtime") {
		return []string{timer}, nil
	}
	var exit *exec.ExitError
	if status == "disabled" && errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil, nil
	}
	return nil, fmt.Errorf("cannot confirm %s enablement before rotation", timer)
}

// Only ordinary host units can be enabled. Quadlet services are generated and
// are started through dependencies of these units.
var workerActivationUnits = []string{"deploy-backup.timer", "deploy-backup-notifier.timer", "deploy-backup-health.timer", "deploy-backup-notifier.path", "deploy-backup-maintenance.timer"}

func workerActivationUnitsFor(shared bool) []string {
	if shared {
		return []string{"deploy-backup.timer", "deploy-backup-health.timer", "deploy-backup-maintenance.timer", "deploy-backup-report.timer", "deploy-backup-report.path"}
	}
	return append([]string(nil), workerActivationUnits...)
}
func enabledWorkerUnits() []string { return enabledWorkerUnitsFor(false) }
func enabledWorkerUnitsFor(shared bool) []string {
	var enabled []string
	for _, unit := range workerActivationUnitsFor(shared) {
		out, err := process.LimitedOutput(exec.Command("systemctl", "--user", "is-enabled", unit), 5*time.Second, 1024)
		if err == nil && strings.TrimSpace(string(out)) == "enabled" {
			enabled = append(enabled, unit)
		}
	}
	return enabled
}

func stopWorkerUnits() error { return stopWorkerUnitsFor(false) }
func stopWorkerUnitsFor(shared bool) error {
	names := append([]string{}, workerActivationUnits...)
	if shared {
		names = append(names, "deploy-backup-report.timer", "deploy-backup-report.path", "deploy-backup-report.service")
	}
	names = append(names, "deploy-backup.service", "deploy-backup-notifier.service", "deploy-backup-health.service", "deploy-backup-maintenance.service", "deploy-backup-signal.service")
	for _, unit := range names {
		out, err := process.LimitedOutput(exec.Command("systemctl", "--user", "show", "--property=LoadState", "--value", unit), 5*time.Second, 1024)
		if err != nil {
			return err
		}
		if strings.TrimSpace(string(out)) == "not-found" {
			continue
		}
		if _, err = process.LimitedOutput(exec.Command("systemctl", "--user", "stop", unit), 2*time.Minute, 4096); err != nil {
			return err
		}
	}
	return nil
}
