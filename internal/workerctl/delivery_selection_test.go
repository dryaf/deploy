package workerctl

import (
	"testing"

	"github.com/dryaf/deploy/internal/config"
)

func TestDeliveryRouteSelectionMatchesPlan(t *testing.T) {
	for _, mode := range []string{"A0", "AD", "AE", "V0", "R0"} {
		t.Run(mode, func(t *testing.T) {
			before := sharedPlanFixture(t)
			j, _ := sharedPlanState(&before, mode)
			after := cloneSharedPlanPolicy(t, before)
			after.Notification.Routes["audit"] = config.NotificationRoute{Primary: "signal"}
			selectChange := func() SharedTransitionPlan {
				return selectSharedTransition(before, after, PolicyChanges(notificationDiffPolicy(before), notificationDiffPolicy(after)))
			}
			if plan := selectChange(); plan.Kind != TransitionDeliveryRoutes || plan.Family != "routes" {
				t.Fatal(plan)
			}
			for _, l := range deliveryPolicies("helper") {
				if !deliveryPolicyCandidate(j, l.kind) || !deliveryPolicyChanged(l.kind, before, after) {
					continue
				}
				if l.kind != "routes" && l.kind != "command-routes" && l.kind != "declaration" {
					t.Errorf("unrelated lifecycle %q selected", l.kind)
				}
			}
			after.Notification.Limits.MaxMessages++
			if plan := selectChange(); plan.Kind != "" || plan.Family != "mixed" {
				t.Fatal(plan)
			}
		})
	}
	for _, name := range []string{"notification-command-routes", "notification-delivery-routes"} {
		if legacyTransitionKind(OperationJournal{Children: []ChildReference{{Name: name}}}) != "" {
			t.Fatal("route journal format changed")
		}
	}
}
