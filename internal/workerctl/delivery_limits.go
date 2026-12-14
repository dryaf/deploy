package workerctl

import (
	"context"
	"fmt"
	"github.com/dryaf/deploy/internal/backup"
	"github.com/dryaf/deploy/internal/notification/install"
	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/safefs"
	"slices"
)

func compileDeliveryLimits(r ControlRequest, p ResolvedPaths, d *safefs.Directory, prior OperationJournal, input install.RuntimeInput, raw []byte, reservation backup.ProducerReservation) (CompiledNotification, *notificationInputPins, *notificationInputPins, error) {
	var zero CompiledNotification
	pins, _, err := retainedSharedProviderInputs(d, prior, prior.Pins.DesiredHash)
	if err != nil {
		return zero, nil, nil, err
	}
	if pins == nil {
		pins = &notificationInputPins{}
		if err = d.ReadJSON("notification-inputs.json", pins); err != nil {
			return zero, nil, nil, err
		}
	}
	before := *pins
	before.Runtime = inputDigest(raw)
	if err = verifyProviderRuntimeInputs(raw, before); err != nil {
		return zero, nil, nil, err
	}
	compiled, err := compileReservedNotification(retainedLEDDeclaration(r.Desired, input), r.Facts, p, input, reservation)
	if err != nil {
		return zero, nil, nil, err
	}
	retainsReportRoute := false
	for _, producer := range compiled.Input.Worker.Producers {
		if producer.Producer == reservation.Producer && slices.Contains(producer.Routes, r.Desired.Backup.Notifications.Route) {
			retainsReportRoute = true
		}
	}
	if !retainsReportRoute {
		return zero, nil, nil, fmt.Errorf("retain the active backup report route while changing producer policy")
	}
	preserveRuntimeRouteLabels(input, &compiled.Input)
	next, err := compiled.Input.Bytes()
	if err != nil {
		return zero, nil, nil, err
	}
	after := before
	after.Runtime = inputDigest(next)
	return compiled, &before, &after, nil
}

func reconcileDeliveryProducer(ctx context.Context, r ControlRequest, p ResolvedPaths, helper string, l deliveryProviderLifecycle) (ControlResult, bool, error) {
	l.kind = "producer"
	return reconcileDeliveryProviders(ctx, r, p, helper, l)
}

func deliveryDeclarationJournal(j OperationJournal) bool {
	return deliveryProviderJournal(j) && isDeliveryDeclaration(deliveryProviderKind(j))
}

func reviewDeliveryDeclarationRuntime(r ControlRequest, p ResolvedPaths, d *safefs.Directory, j OperationJournal) (bool, error) {
	return reviewPolicyDeclarationRuntime(r, p, d, j, "declaration")
}
func reviewPolicyDeclarationRuntime(r ControlRequest, p ResolvedPaths, d *safefs.Directory, j OperationJournal, kind string) (bool, error) {
	origin, err := deliveryPolicyRuntimeOrigin(d, j, kind)
	if err != nil {
		return false, err
	}
	raw, err := retainedEnrolledRuntime(d, p, origin)
	if err != nil {
		return false, err
	}
	var input install.RuntimeInput
	if err = safefs.DecodeJSON(raw, &input, maxControlFrame); err != nil {
		return false, err
	}
	var enrollment consumerEnrollmentIntent
	if err = d.ReadJSON("consumer-enrollment.json", &enrollment); err != nil {
		return false, err
	}
	compile := compileDeliveryLimits
	if isCommandDeliveryPolicy(kind) {
		compile = compileCommandDeliveryProducer
	}
	compiled, _, _, err := compile(r, p, d, j, input, raw, enrollment.Reservation)
	if err != nil {
		return false, err
	}
	before, err := input.Resolve()
	if err != nil {
		return false, err
	}
	after, err := compiled.Input.Resolve()
	if err != nil {
		return false, err
	}
	return protocol.Hash(before) == protocol.Hash(after), nil
}
