package workerctl

import (
	"github.com/dryaf/deploy/internal/backup"
	"github.com/dryaf/deploy/internal/notification/install"
	"github.com/dryaf/deploy/internal/safefs"
)

func compileCommandDeliveryProducer(r ControlRequest, p ResolvedPaths, d *safefs.Directory, j OperationJournal, input install.RuntimeInput, raw []byte, reservation backup.ProducerReservation) (CompiledNotification, *notificationInputPins, *notificationInputPins, error) {
	compiled, b, a, err := compileDeliveryLimits(r, p, d, j, input, raw, reservation)
	if err != nil {
		return compiled, b, a, err
	}
	next := input
	next.Worker.Producers = compiled.Input.Worker.Producers
	compiled.Input = next
	updated, err := next.Bytes()
	if err != nil {
		return compiled, b, a, err
	}
	a.Runtime = inputDigest(updated)
	return compiled, b, a, nil
}
