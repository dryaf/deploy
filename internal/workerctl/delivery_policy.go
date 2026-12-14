package workerctl

import (
	"context"
	"fmt"
	"os"

	"github.com/dryaf/deploy/internal/backup"
	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/notification/install"
	"github.com/dryaf/deploy/internal/safefs"
)

type deliveryScopeChange func(context.Context, string, backup.VerificationNotificationScopeChange, []string, func(backup.ProducerReservation) (string, error)) (string, error)

// Coordinator intents distinguish changes that share an installer operation
// but have different YAML constraints or backup receipts. Keep the existing
// journal names explicit so a retry uses the same operation as its review.
var deliveryPolicyByKind = map[string]struct {
	child    string
	change   install.DeliveryChange
	validate func(config.DesiredWorkers, config.DesiredWorkers) error
	scope    deliveryScopeChange
}{
	"command-destination":              {"notification-command-destination", "command-destination", config.ValidateCommandDeliveryProviderDeclaration, backup.ReconcileDeliveryDestinationScope},
	"command-provider":                 {"notification-command-provider", "command-provider", config.ValidateCommandDeliveryProviderDeclaration, backup.ReconcileDeliveryProviderScope},
	"report-route-declaration":         {"notification-delivery-report-route-declaration", "declaration", config.ValidateDeliveryReportRouteDeclaration, backup.ReconcileDeliveryReportRouteScope},
	"report-route":                     {"notification-delivery-report-route", "producer", config.ValidateDeliveryReportRouteDeclaration, backup.ReconcileDeliveryReportRouteScope},
	"command-report-route-declaration": {"notification-command-report-route-declaration", "command-declaration", config.ValidateCommandDeliveryReportRouteDeclaration, backup.ReconcileDeliveryReportRouteScope},
	"command-report-route":             {"notification-command-report-route", "command-producer", config.ValidateCommandDeliveryReportRouteDeclaration, backup.ReconcileDeliveryReportRouteScope},
	"command-routes":                   {"notification-command-routes", "command-routes", config.ValidateCommandDeliveryRoutesDeclaration, backup.ReconcileDeliveryRoutesScope},
	"command-derived-freshness":        {"notification-command-derived-freshness", "command-freshness", config.ValidateCommandDerivedFreshnessDeclaration, backup.ReconcileCommandDerivedFreshnessScope},
	"derived-freshness":                {"notification-delivery-derived-freshness", "producer", config.ValidateDerivedFreshnessDeclaration, backup.ReconcileDeliveryDerivedFreshnessScope},
	"declaration":                      {"notification-delivery-declaration", "declaration", config.ValidateDeliveryDeclarationChange, backup.ReconcileDeliveryDeclarationScope},
	"provider-enrollment":              {"notification-delivery-provider-enrollment", "provider-enrollment", config.ValidateDeliveryProviderEnrollmentDeclaration, backup.ReconcileDeliveryProviderEnrollmentScope},
	"destination":                      {"notification-delivery-destination", "destination", config.ValidateDeliveryProviderDeclaration, backup.ReconcileDeliveryDestinationScope},
	"":                                 {"notification-delivery-providers", "", config.ValidateDeliveryProviderDeclaration, backup.ReconcileDeliveryProviderScope},
	"command-limits":                   {"notification-command-limits", "command-limits", config.ValidateDeliveryLimitsDeclaration, backup.ReconcileDeliveryLimitsScope},
	"limits":                           {"notification-delivery-limits", "limits", config.ValidateDeliveryLimitsDeclaration, backup.ReconcileDeliveryLimitsScope},
	"routes":                           {"notification-delivery-routes", "routes", config.ValidateDeliveryRoutesDeclaration, backup.ReconcileDeliveryRoutesScope},
	"command-freshness":                {"notification-command-freshness", "command-freshness", config.ValidateCommandDeliveryFreshnessDeclaration, backup.ReconcileDeliveryProducerScope},
	"command-producer":                 {"notification-command-producer", "command-producer", config.ValidateCommandDeliveryProducerDeclaration, backup.ReconcileDeliveryProducerScope},
	"command-declaration":              {"notification-command-declaration", "command-declaration", config.ValidateCommandDeliveryProducerDeclaration, backup.ReconcileDeliveryDeclarationScope},
	"producer":                         {"notification-delivery-producer", "producer", config.ValidateDeliveryProducerDeclaration, backup.ReconcileDeliveryProducerScope},
}

func deliveryJournalKind(j OperationJournal) (string, bool) {
	if j.Pins.Action == "apply" && len(j.Children) == 1 {
		for kind, p := range deliveryPolicyByKind {
			if p.child == j.Children[0].Name {
				return kind, true
			}
		}
	}
	return "", false
}

func deliveryProviderJournal(j OperationJournal) bool {
	_, ok := deliveryJournalKind(j)
	return ok
}

func deliveryProviderKind(j OperationJournal) string {
	kind, _ := deliveryJournalKind(j)
	return kind
}

func isCommandDeliveryPolicy(kind string) bool { return deliveryPolicyByKind[kind].change.Commands() }
func isDeliveryDeclaration(kind string) bool   { return deliveryPolicyByKind[kind].change.Declaration() }

func commandDeliveryPolicyJournal(j OperationJournal) bool {
	kind, ok := deliveryJournalKind(j)
	return ok && isCommandDeliveryPolicy(kind) && !isDeliveryDeclaration(kind)
}

func commandDeclarationJournal(j OperationJournal) bool {
	kind, ok := deliveryJournalKind(j)
	return ok && isCommandDeliveryPolicy(kind) && isDeliveryDeclaration(kind)
}

func validateDeliveryPolicyDeclaration(before, after config.DesiredWorkers, kind string) error {
	p, ok := deliveryPolicyByKind[kind]
	if !ok {
		return fmt.Errorf("unknown production policy change")
	}
	before, err := deliveryBackupBefore(before, after, kind)
	if err != nil {
		return err
	}
	return p.validate(before, after)
}

func deliveryLifecycle(helper, kind string) deliveryProviderLifecycle {
	p, ok := deliveryPolicyByKind[kind]
	if !ok {
		return deliveryProviderLifecycle{kind: kind}
	}
	l := deliveryProviderLifecycle{
		kind: kind, backupReview: backup.InspectSetupPolicy, inspect: install.InspectRetainedInstallation,
		review: p.change.Review, inspectPause: install.InspectDeliveryPause, pause: install.EnsureDeliveryPause,
		inspectRotate: p.change.Inspect, rotate: p.change.Apply, scope: p.scope, delivery: defaultNotificationDelivery(),
	}
	if p.change.Commands() {
		// Native repair must wait until command ownership and the new declaration
		// have been reviewed. The retained receiver supplies the authority check.
		l.inputs = func(_ context.Context, r ControlRequest, paths ResolvedPaths, d *safefs.Directory, _ OperationJournal) error {
			return verifyLEDOutputInputs(r, paths, d, r.Desired)
		}
		l.scopeInspect = backup.InspectRetainedCommandPolicyScope
		l.commandReceiver = func(ctx context.Context, d *safefs.Directory, j OperationJournal) error {
			_, err := retainedCommandReceiver(ctx, d, j, defaultNotificationCommands())
			return err
		}
	} else {
		l.inputs = verifyRequalificationInputs
		l.scopeInspect = backup.InspectRetainedDeliveryPolicyScope
		l.nativeResume = func(ctx context.Context, r ControlRequest, p ResolvedPaths) error {
			return resumeCompletedSignalChild(ctx, r, p, helper, os.Getenv("DEPLOY_CONTROL_SIGNAL_ARTIFACT"), defaultSignalSetupLifecycle())
		}
	}
	return l
}

// The domain review distinguishes a declaration-only edit from a changed
// runtime. Check it first, and check destination before credential rotation.
func deliveryPolicies(helper string) []deliveryProviderLifecycle {
	kinds := []string{
		"command-destination", "command-provider",
		"report-route-declaration", "report-route",
		"command-report-route-declaration", "command-report-route",
		"command-routes", "command-derived-freshness",
		"derived-freshness", "declaration",
		"provider-enrollment", "destination",
		"", "command-limits",
		"limits", "routes",
	}
	policies := make([]deliveryProviderLifecycle, len(kinds))
	for i, kind := range kinds {
		policies[i] = deliveryLifecycle(helper, kind)
	}
	return policies
}
