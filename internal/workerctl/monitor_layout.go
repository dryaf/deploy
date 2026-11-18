package workerctl

import (
	"fmt"
	"path/filepath"

	"github.com/dryaf/deploy/internal/config"
)

func validateMonitorLayout(r ControlRequest, m ResolvedPaths) error {
	owned := []string{m.Config, m.State, m.Data, m.Installation, m.Control, m.Runtime, filepath.Join(m.UnitDirectory, monitorUnitName)}
	for _, denied := range m.DeniedPaths {
		for _, path := range owned {
			if within(path, denied) || within(denied, path) {
				return fmt.Errorf("monitor installation overlaps a declared denied path")
			}
		}
	}
	for kind, declared := range map[string]*config.WorkerPaths{"notification-worker": notificationPaths(r.Desired), "backup-worker": backupPaths(r.Desired)} {
		if declared == nil {
			continue
		}
		other, err := ResolvePaths(kind, *declared, r.Facts)
		if err != nil {
			return err
		}
		for _, a := range owned {
			for _, b := range []string{other.Config, other.State, other.Data, other.Installation, other.Control, other.Runtime} {
				if within(a, b) || within(b, a) {
					return fmt.Errorf("monitor installation overlaps another worker's owned paths")
				}
			}
		}
	}
	return nil
}
func notificationPaths(d config.DesiredWorkers) *config.WorkerPaths {
	if d.Notification == nil {
		return nil
	}
	return &d.Notification.Paths
}
func backupPaths(d config.DesiredWorkers) *config.WorkerPaths {
	if d.Backup == nil {
		return nil
	}
	return &d.Backup.Paths
}
