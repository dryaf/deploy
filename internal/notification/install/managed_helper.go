package install

import (
	"context"

	"github.com/dryaf/deploy/internal/safefs"
)

// A helper upgrade is explicit: ordinary executable updates and rollbacks keep
// the retained helper. The new helper must understand its own durable intent.
func (i managedInstaller) probeHelperUpgrade(ctx context.Context, d *safefs.Directory, m ManagedManifest, c Runtime) error {
	if err := capabilityProbe("__managed-helper-upgrade-probe", i.helperProbe).checkPair(ctx, d, m); err != nil {
		return err
	}
	if c.Telegram != nil {
		// Probe future renewal support before adopting either executable, even
		// when the first renewal has not yet assigned its audit pin.
		return i.requireTelegramRenewalCapability(ctx, d, m)
	}
	return nil
}
