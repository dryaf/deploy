package workerctl

import (
	"context"
	"errors"
	"os"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/notification/install"
	"github.com/dryaf/deploy/internal/safefs"
)

// Select the producer operation before invoking any reconciler. Other families
// retain their existing adapters; they cannot claim a producer edit by ordering.
func reconcileSelectedProducerPolicy(ctx context.Context, r ControlRequest, p ResolvedPaths, helper string) (ControlResult, bool, error) {
	out := ControlResult{Version: 1}
	d, err := safefs.Open(p.Control)
	if errors.Is(err, os.ErrNotExist) {
		return out, false, nil
	}
	if err != nil {
		return out, true, err
	}
	defer d.Close()
	var j OperationJournal
	if err = d.ReadJSON("operation.json", &j); errors.Is(err, os.ErrNotExist) {
		return out, false, nil
	}
	if err != nil {
		return out, true, err
	}
	if err = validateOperationJournal(j); err != nil {
		return out, true, err
	}
	// Pending or unchanged pilot operations keep their original operation kind.
	// The domain reconciler still checks every exact input and predecessor pin.
	if (legacyTransitionKind(j) == TransitionProducerPolicy || legacyTransitionKind(j) == TransitionEquivalentDeclaration) && (!j.Complete || j.Pins.DesiredHash == r.DesiredHash) {
		if deliveryProviderJournal(j) {
			return reconcileDeliveryProviders(ctx, r, p, helper, producerLifecycle(helper, deliveryProviderKind(j)))
		}
		if sharedLimitsJournal(j) {
			if sharedPolicyKind(j) == "freshness" {
				return reconcileSharedFreshness(ctx, r, p, helper, defaultSharedFreshness())
			}
			return reconcileSharedProducerPolicy(ctx, r, p, helper, defaultSharedProducerPolicy())
		}
	}
	if !j.Complete {
		return out, false, nil
	}
	before, err := readCommandDeclaration(d, j)
	if err != nil {
		return out, true, err
	}
	changes := PolicyChanges(notificationDiffPolicy(before), notificationDiffPolicy(r.Desired))
	if selectSharedTransition(before, r.Desired, changes).Kind != TransitionProducerPolicy {
		return out, false, nil
	}
	o, err := install.InspectRetainedInstallation(ctx, p.Installation)
	if err != nil {
		return out, true, err
	}
	if o.Unbound {
		return out, false, nil
	}
	if o.Manifest.Mode == "verification" && o.Manifest.DeliveryOwnerHash == "" {
		// Declaration shape alone cannot distinguish timing from quota/access
		// changes. The producer domain validates the complete compiled change;
		// only an already retained timing operation resumes its narrower adapter.
		return reconcileSharedProducerPolicy(ctx, r, p, helper, defaultSharedProducerPolicy())
	}
	kind := "producer"
	commands := admittedCommandHistory(j)
	if commands {
		kind = "command-producer"
		if validateDeliveryPolicyDeclaration(before, r.Desired, "command-freshness") == nil {
			kind = "command-freshness"
		}
	}
	declaration := "declaration"
	if commands {
		declaration = "command-declaration"
	}
	if kind != "command-freshness" && validateDeliveryPolicyDeclaration(before, r.Desired, declaration) == nil {
		same, e := reviewPolicyDeclarationRuntime(r, p, d, j, declaration)
		if e != nil {
			return out, true, e
		}
		if same {
			kind = declaration
		}
	}
	return reconcileDeliveryProviders(ctx, r, p, helper, producerLifecycle(helper, kind))
}

func producerLifecycle(helper, kind string) deliveryProviderLifecycle {
	switch kind {
	case "command-declaration":
		return defaultCommandDeliveryDeclaration(helper)
	case "command-producer":
		return defaultCommandDeliveryProducer(helper)
	case "command-freshness":
		return defaultCommandDeliveryFreshness(helper)
	case "declaration":
		return defaultDeliveryDeclaration(helper)
	default:
		return defaultDeliveryProducer(helper)
	}
}

// The same comparison is used by activity apply and read-only planning. Full
// declaration review remains mandatory because derived fields can disappear.
func activityTransitionSelected(before, after config.DesiredWorkers) bool {
	changes := PolicyChanges(notificationDiffPolicy(before), notificationDiffPolicy(after))
	return selectSharedTransition(before, after, changes).Kind == TransitionSharedActivity
}
