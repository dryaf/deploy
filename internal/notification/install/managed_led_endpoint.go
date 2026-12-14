package install

import (
	"context"

	"github.com/dryaf/deploy/internal/safefs"
)

func (i managedInstaller) probeLEDEndpoint(ctx context.Context, d *safefs.Directory, m ManagedManifest, c Runtime) error {
	if c.LEDEndpoint == nil {
		return nil
	}
	return capabilityProbe("__managed-led-endpoint-probe", i.ledEndpointProbe).checkPair(ctx, d, m)
}
