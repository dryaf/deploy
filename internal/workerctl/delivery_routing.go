package workerctl

import (
	"github.com/dryaf/deploy/internal/backup"
	"github.com/dryaf/deploy/internal/notification/install"
	"github.com/dryaf/deploy/internal/safefs"
)

func reportRoutePolicy(kind string) bool {
	return kind == "report-route" || kind == "report-route-declaration" || kind == "command-report-route" || kind == "command-report-route-declaration"
}
func derivedFreshnessPolicy(kind string) bool {
	return kind == "derived-freshness" || kind == "command-derived-freshness"
}
func compileCommandDeliveryRoutes(r ControlRequest, p ResolvedPaths, d *safefs.Directory, j OperationJournal, input install.RuntimeInput, raw []byte, reservation backup.ProducerReservation) (CompiledNotification, *notificationInputPins, *notificationInputPins, error) {
	compiled, b, a, err := compileDeliveryLimits(r, p, d, j, input, raw, reservation)
	if err != nil {
		return compiled, b, a, err
	}
	next := input
	next.Worker.Routes = compiled.Input.Worker.Routes
	compiled.Input = next
	updated, err := next.Bytes()
	if err == nil {
		a.Runtime = inputDigest(updated)
	}
	return compiled, b, a, err
}
