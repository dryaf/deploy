package workerctl

import (
	"context"
	"fmt"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/safefs"
)

// TransitionKind describes an operation, independently of its serialization
// version or the installation's command/recovery authority.
type TransitionKind string

const (
	TransitionProducerPolicy TransitionKind = "producer-policy"
	// Route selection is planning-only. Keep existing route journals at v1.
	TransitionDeliveryRoutes        TransitionKind = "delivery-routes"
	TransitionSharedActivity        TransitionKind = "shared-activity"
	TransitionEquivalentDeclaration TransitionKind = "equivalent-declaration"
)

// SharedTransitionPlan is comparison evidence, not admission authority. Domain
// reviews must still prove ownership, capacity, private inputs and qualification.
type SharedTransitionPlan struct {
	Kind   TransitionKind
	Family string
}

func selectSharedTransition(before, after config.DesiredWorkers, changes []Change) SharedTransitionPlan {
	family := sharedConfigurationFamily(changes)
	if before.Backup != nil && after.Backup != nil && before.Backup.Freshness == after.Backup.Freshness {
		filtered := make([]Change, 0, len(changes))
		for _, c := range changes {
			if c.Field != "backup_worker.freshness" {
				filtered = append(filtered, c)
			}
		}
		family = sharedConfigurationFamily(filtered)
	}
	if before.Backup != nil && (after.Backup == nil || before.Backup.Notifications.Worker != after.Backup.Notifications.Worker) {
		family = "dependency"
	}
	// Activity removes derived dependency fields; the full domain validator below
	// still rejects activity combined with any independently changed setting.
	if sharedActivityChanged(before, after) {
		family = "activity"
	}
	p := SharedTransitionPlan{Family: family}
	switch family {
	case "routes":
		p.Kind = TransitionDeliveryRoutes
	case "producer":
		p.Kind = TransitionProducerPolicy
	case "activity":
		p.Kind = TransitionSharedActivity
	}
	return p
}

// Legacy operation names remain byte-for-byte unchanged. Only new pilot journals
// use the typed envelope; old journals are interpreted without being rewritten.
func legacyTransitionKind(j OperationJournal) TransitionKind {
	if len(j.Children) != 1 {
		return ""
	}
	switch j.Children[0].Name {
	case "notification-shared-activity":
		return TransitionSharedActivity
	case "notification-delivery-declaration", "notification-command-declaration":
		return TransitionEquivalentDeclaration
	case "notification-delivery-producer",
		"notification-command-producer",
		"notification-command-freshness", "notification-shared-producer", "notification-shared-freshness":
		return TransitionProducerPolicy
	}
	return ""
}

// readTransitionPredecessor checks the common lineage envelope. Domain readers
// add operation-specific ownership and allowed-change checks after this returns.
func readTransitionPredecessor(d *safefs.Directory, current OperationJournal) (OperationJournal, error) {
	var prior OperationJournal
	if err := validateOperationJournal(current); err != nil {
		return prior, err
	}
	if current.Pins.PreviousOperation == "" || !validDigest(current.Pins.Previous) {
		return prior, fmt.Errorf("transition predecessor reference missing")
	}
	if err := d.ReadJSON("history/"+current.Pins.PreviousOperation+".json", &prior); err != nil {
		return prior, err
	}
	if err := validateOperationJournal(prior); err != nil {
		return prior, err
	}
	if !prior.Complete || prior.ID != current.Pins.PreviousOperation || prior.Digest() != current.Pins.Previous || prior.Pins.Worker != current.Pins.Worker || prior.Pins.UID != current.Pins.UID || prior.Pins.Home != current.Pins.Home {
		return prior, fmt.Errorf("transition predecessor changed")
	}
	return prior, nil
}

// transitionPhase shares ordering/cancellation/checkpoint mechanics. The domain
// owns phase interpretation, idempotent inspection, effects and durable storage.
// No coordinator lock is carried across a human qualification wait.
type transitionPhase struct {
	Name       string
	Done       func() bool
	Apply      func(context.Context) error
	Checkpoint func() error
}

func runTransitionPhases(ctx context.Context, phases []transitionPhase) error {
	if len(phases) == 0 || len(phases) > 64 {
		return fmt.Errorf("bounded nonempty transition phases required")
	}
	seen := map[string]bool{}
	for _, phase := range phases {
		if !safeStepName(phase.Name) || seen[phase.Name] || phase.Apply == nil || phase.Checkpoint == nil {
			return fmt.Errorf("invalid transition phase plan")
		}
		seen[phase.Name] = true
	}
	for _, phase := range phases {
		if err := ctx.Err(); err != nil {
			return err
		}
		if phase.Done != nil && phase.Done() {
			continue
		}
		if err := phase.Apply(ctx); err != nil {
			return err
		}
		if err := phase.Checkpoint(); err != nil {
			return err
		}
	}
	return nil
}
