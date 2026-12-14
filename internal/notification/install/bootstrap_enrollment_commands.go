package install

import (
	"context"

	"github.com/dryaf/deploy/internal/notification/worker"
	"github.com/dryaf/deploy/internal/safefs"
)

func (i managedInstaller) requireBootstrapEnrollmentCommandsCapability(ctx context.Context, d *safefs.Directory, m ManagedManifest, required bool) error {
	present, err := worker.BootstrapEnrollmentCommandsRequired(m.Paths.State)
	if err != nil {
		return err
	}
	if !required && !present {
		return nil
	}
	return capabilityProbe("__managed-bootstrap-enrollment-commands-probe", i.bootstrapEnrollmentCommandsProbe).checkPair(ctx, d, m)
}
