package install

import (
	"context"
	"fmt"

	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/notification/worker"
	"github.com/dryaf/deploy/internal/safefs"
)

// These names are stored in the installer journal. Rotating direct
// credentials leaves the worker configuration and receipt chain untouched.
// Declaration-only reviews never create a paused operation.
var pausedChanges = map[string]struct {
	operation string
	policy    worker.DeliveryPolicy
}{
	"":                    {"rotate-delivery-provider", 0},
	"limits":              {"change-delivery-limits", worker.DeliveryLimits},
	"producer":            {"change-delivery-producer", worker.DeliveryProducerPolicy},
	"routes":              {"change-delivery-routes", worker.DeliveryRoutes},
	"destination":         {"change-delivery-destination", worker.DeliveryProviders},
	"provider-enrollment": {"change-delivery-provider-enrollment", worker.DeliveryProviders},
	"command-provider":    {"rotate-command-delivery-provider", worker.CommandDeliveryProviders},
	"command-destination": {"change-command-delivery-destination", worker.CommandDeliveryProviders},
	"command-routes":      {"change-command-delivery-routes", worker.CommandDeliveryRoutes},
	"command-producer":    {"change-command-delivery-producer", worker.CommandDeliveryProducerPolicy},
	"command-freshness":   {"change-command-delivery-freshness", worker.CommandDeliveryFreshness},
	"command-limits":      {"change-command-delivery-limits", worker.CommandDeliveryLimits},
}

func isPausedRuntimeChange(operation string) bool {
	for _, change := range pausedChanges {
		if change.operation == operation {
			return true
		}
	}
	return false
}

func pausedRuntimeOperation(kind string) string { return pausedChanges[kind].operation }

func commandPausedPolicy(kind string) bool {
	return kind == "command-declaration" || pausedChanges[kind].policy.RequiresCommandHistory()
}

func commandProviderKind(kind string) bool {
	return pausedChanges[kind].policy == worker.CommandDeliveryProviders
}

func changesDeliveryCredentials(kind string) bool {
	return kind == "" || commandProviderKind(kind) || pausedChanges[kind].policy == worker.DeliveryProviders
}

// DeliveryChange binds review, inspection and application to the same
// installer operation. The empty kind is a direct credential rotation.
type DeliveryChange string

func (change DeliveryChange) Commands() bool { return commandPausedPolicy(string(change)) }

func (change DeliveryChange) Declaration() bool {
	return change == "declaration" || change == "command-declaration"
}

func (change DeliveryChange) Validate(m ManagedManifest, before, after Runtime) error {
	return validatePausedRuntimeChange(m, before, after, string(change))
}

// Review checks capabilities before the coordinator pauses delivery. Returned
// paths describe exclusions and contain no secret values.
func (change DeliveryChange) Review(ctx context.Context, root, expected string, raw []byte) (DeliveryProviderReview, error) {
	return newManagedInstaller().reviewPausedRuntimeChange(ctx, root, expected, raw, string(change))
}

func (change DeliveryChange) Apply(ctx context.Context, spec ManagedSpec, expected string) (ManagedManifest, error) {
	return newManagedInstaller().changePausedRuntime(ctx, spec, expected, string(change))
}

// Inspect verifies only the exact pending or completed change.
func (change DeliveryChange) Inspect(ctx context.Context, spec ManagedSpec, expected string) (ManagedManifest, bool, error) {
	if pausedRuntimeOperation(string(change)) == "" {
		return ManagedManifest{}, false, fmt.Errorf("unknown paused runtime change")
	}
	return newManagedInstaller().inspectPausedRuntimeChange(ctx, spec, expected, string(change))
}

func pausedCommandOwner(m ManagedManifest, before, after Runtime) bool {
	return m.Mode == "verification" && m.DeliveryOwnerHash != "" && m.DeliveryActivation == nil &&
		m.RecoveryCommitHash == "" && m.Commands == nil && safefs.DigestPattern.MatchString(m.CommandHistoryHash) &&
		m.SignalVerification == nil && m.SignalProfiles == nil && !before.Bootstrap && !after.Bootstrap &&
		before.Telegram != nil && after.Telegram != nil && before.Signal == nil && after.Signal == nil &&
		before.Worker.Interaction != nil && after.Worker.Interaction != nil
}

func validatePausedRuntimeChange(m ManagedManifest, before, after Runtime, kind string) error {
	switch kind {
	case "":
		return ValidateDeliveryProviderRotation(m, before, after)
	case "command-provider", "command-destination":
		return validatePausedCommandDeliveryProviders(m, before, after, kind == "command-destination")
	case "command-declaration":
		if !pausedCommandOwner(m, before, after) || protocol.Hash(before) != protocol.Hash(after) {
			return fmt.Errorf("command declaration must retain the exact unrecovered paused-capable Telegram runtime and receiver")
		}
		return nil
	}
	policy := pausedChanges[kind].policy
	if policy.RequiresCommandHistory() {
		if !pausedCommandOwner(m, before, after) {
			return fmt.Errorf("command policy changes require an unrecovered paused Telegram command owner")
		}
	} else if (kind != "declaration" && policy == 0) || m.Mode != "verification" || m.DeliveryOwnerHash == "" ||
		m.DeliveryActivation != nil || m.RecoveryCommitHash != "" || m.Commands != nil || m.CommandHistoryHash != "" ||
		m.SignalVerification != nil || m.SignalProfiles != nil || before.Bootstrap || after.Bootstrap ||
		before.Telegram != nil || after.Telegram != nil || before.Signal != nil || after.Signal != nil ||
		before.Worker.Interaction != nil || after.Worker.Interaction != nil {
		return fmt.Errorf("production policy changes require an unrecovered paused direct-alert owner")
	}
	switch kind {
	case "declaration":
		if protocol.Hash(before) != protocol.Hash(after) {
			return fmt.Errorf("declaration continuation changed effective runtime")
		}
		return nil
	case "provider-enrollment":
		return validateDeliveryProviderPair(before, after, true)
	case "destination":
		return validateDeliveryDestinationPair(before, after)
	}
	if err := policy.Validate(before.Worker, after.Worker); err != nil {
		return err
	}
	want := before
	want.Worker = after.Worker
	if protocol.Hash(want) != protocol.Hash(after) || protocol.Hash(before) == protocol.Hash(after) {
		return fmt.Errorf("change only the selected notification policy")
	}
	return nil
}

func (i managedInstaller) probePausedRuntimeChange(ctx context.Context, d *safefs.Directory, m ManagedManifest, kind string) error {
	switch kind {
	case "command-provider", "command-destination":
		return capabilityProbe("__managed-command-providers-probe", i.commandProvidersProbe).checkPair(ctx, d, m)
	case "command-routes":
		return capabilityProbe("__managed-command-routes-probe", i.commandRoutesProbe).checkPair(ctx, d, m)
	case "command-producer", "command-declaration":
		return capabilityProbe("__managed-command-producer-probe", i.commandProducerProbe).checkPair(ctx, d, m)
	case "command-freshness":
		return capabilityProbe("__managed-command-freshness-probe", i.commandFreshnessProbe).checkPair(ctx, d, m)
	case "command-limits":
		return capabilityProbe("__managed-command-limits-probe", i.commandLimitsProbe).checkPair(ctx, d, m)
	case "":
		return i.probeDeliveryProviders(ctx, d, m)
	}
	if pausedRuntimeOperation(kind) == "" {
		return fmt.Errorf("unknown paused runtime capability")
	}
	return capabilityProbe("__managed-delivery-limits-probe", i.deliveryLimitsProbe).checkPair(ctx, d, m)
}

func preflightDeliveryPolicy(ctx context.Context, m ManagedManifest, before, after Runtime, kind string) error {
	switch kind {
	case "command-declaration":
		return worker.PreflightCommandDeliveryDeclaration(ctx, m.Paths.State, m.Identity, before.Worker, m.CommandHistoryHash)
	case "declaration":
		return worker.PreflightDeliveryDeclaration(ctx, m.Paths.State, m.Identity, before.Worker)
	}
	return pausedChanges[kind].policy.Preflight(ctx, m.Paths.State, m.Identity, before.Worker, after.Worker, m.CommandHistoryHash)
}
