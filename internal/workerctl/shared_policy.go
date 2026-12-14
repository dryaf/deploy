package workerctl

import (
	"context"
	"fmt"
	"reflect"

	"github.com/dryaf/deploy/internal/backup"
	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/notification/install"
	"github.com/dryaf/deploy/internal/notification/worker"
)

// The coordinator's intent versions are persisted independently of worker
// receipts. A nonzero noop version records an unchanged effective runtime.
type sharedPolicy struct {
	kind          string
	version, noop int
	gateway       install.EnrolledPolicy
	scope         func(context.Context, string, backup.VerificationNotificationScopeChange, func(backup.ProducerReservation) (string, error)) (string, error)
}

var sharedPolicies = [...]sharedPolicy{
	{"", 1, 0, install.EnrolledLimits, backup.ReconcileVerificationLimitsScope},
	{"freshness", 2, 3, install.EnrolledFreshness, backup.ReconcileVerificationFreshnessScope},
	{"routes", 4, 0, install.EnrolledRoutes, backup.ReconcileVerificationRoutesScope},
	{"producer", 5, 6, install.EnrolledProducerPolicy, backup.ReconcileVerificationProducerPolicyScope},
	{"providers", 7, 0, install.EnrolledProviders, backup.ReconcileVerificationProvidersScope},
	{"commands", 8, 0, install.EnrolledCommands, backup.ReconcileVerificationCommandsScope},
	{"command-policy", 9, 0, install.EnrolledCommandPolicy, backup.ReconcileVerificationCommandPolicyScope},
	{"command-activity", 10, 0, install.EnrolledCommandActivity, backup.ReconcileVerificationCommandActivityScope},
	{"derived-freshness", 11, 0, install.EnrolledFreshness, backup.ReconcileVerificationDerivedFreshnessScope},
	{"report-route", 12, 13, install.EnrolledProducerPolicy, backup.ReconcileVerificationReportRouteScope},
}

func (p sharedPolicy) name() string {
	if p.kind == "" {
		return "notification-shared-limits"
	}
	return "notification-shared-" + p.kind
}

func sharedPolicyForVersion(version int) (sharedPolicy, bool) {
	for _, p := range sharedPolicies {
		if version == p.version || version != 0 && version == p.noop {
			return p, true
		}
	}
	return sharedPolicy{}, false
}

func sharedPolicyNoop(version int) bool {
	p, ok := sharedPolicyForVersion(version)
	return ok && p.noop == version
}

func journalSharedPolicy(j OperationJournal) (sharedPolicy, bool) {
	if j.Pins.Action == "apply" && len(j.Children) == 1 {
		for _, p := range sharedPolicies {
			if p.name() == j.Children[0].Name {
				return p, true
			}
		}
	}
	return sharedPolicy{}, false
}

func sharedLimitsJournal(j OperationJournal) bool {
	_, ok := journalSharedPolicy(j)
	return ok
}

func sharedPolicyKind(j OperationJournal) string {
	p, _ := journalSharedPolicy(j)
	return p.kind
}

func (p sharedPolicy) lifecycle() notificationRemappingLifecycle {
	l := defaultNotificationRemapping()
	l.migrate = p.gateway.Migrate
	l.scope = p.scope
	return l
}

// Producer and freshness changes have a separate selector because the same
// declaration can target either a verification or a delivery installation.
var sharedVerificationOrder = []string{
	"providers", "routes", "command-activity", "command-policy", "commands", "report-route", "derived-freshness", "",
}

func sharedPolicyForKind(kind string) (sharedPolicy, bool) {
	for _, p := range sharedPolicies {
		if p.kind == kind {
			return p, true
		}
	}
	return sharedPolicy{}, false
}

func selectSharedPolicy(state string, before, after config.DesiredWorkers, kinds []string) (sharedPolicy, bool, error) {
	for _, kind := range kinds {
		p, ok := sharedPolicyForKind(kind)
		if !ok {
			return sharedPolicy{}, false, fmt.Errorf("unknown shared policy %q", kind)
		}
		if !sharedPolicyChanged(before, after, kind) {
			continue
		}
		if kind == "command-activity" && !before.Notification.Commands.Enabled {
			retained, err := worker.VerificationCommandsRetained(state)
			if err != nil {
				return sharedPolicy{}, false, err
			}
			if !retained {
				continue
			}
		}
		return p, true, nil
	}
	return sharedPolicy{}, false, nil
}

func sharedPolicyChanged(before, after config.DesiredWorkers, kind string) bool {
	b, a := before.Notification, after.Notification
	if b == nil || a == nil {
		return false
	}
	switch kind {
	case "report-route":
		return before.Backup != nil && after.Backup != nil && before.Backup.Notifications.Route != after.Backup.Notifications.Route
	case "derived-freshness":
		return before.Backup != nil && after.Backup != nil && before.Backup.Freshness != after.Backup.Freshness
	case "command-activity":
		return b.Commands.Enabled != a.Commands.Enabled
	case "command-policy":
		return b.Commands.Enabled && a.Commands.Enabled && !reflect.DeepEqual(b.Commands, a.Commands)
	case "commands":
		return !b.Commands.Enabled && a.Commands.Enabled
	case "providers":
		// Initial command enrollment may fill in the existing Telegram account
		// and bot name. Its validator also rules out any credential changes.
		return !reflect.DeepEqual(b.Providers, a.Providers) && config.ValidateInitialCommandDeclaration(before, after) != nil
	case "routes":
		return !reflect.DeepEqual(b.Routes, a.Routes)
	case "freshness", "producer":
		return !reflect.DeepEqual(b.Producers, a.Producers)
	case "":
		return b.Limits != a.Limits
	}
	return false
}
