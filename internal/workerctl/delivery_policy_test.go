package workerctl

import (
	"strings"
	"testing"

	"github.com/dryaf/deploy/internal/notification/install"
)

func TestDeliveryPolicyJournalCompatibility(t *testing.T) {
	// The coordinator records the requested edit. Different YAML edits can
	// share an installer operation but must resume their own backup update.
	cases := []struct {
		kind, child string
		change      install.DeliveryChange
	}{
		{"", "delivery-providers", ""},
		{"destination", "delivery-destination", "destination"},
		{"provider-enrollment", "delivery-provider-enrollment", "provider-enrollment"},
		{"routes", "delivery-routes", "routes"},
		{"limits", "delivery-limits", "limits"},
		{"producer", "delivery-producer", "producer"},
		{"derived-freshness", "delivery-derived-freshness", "producer"},
		{"report-route", "delivery-report-route", "producer"},
		{"declaration", "delivery-declaration", "declaration"},
		{"report-route-declaration", "delivery-report-route-declaration", "declaration"},
		{"command-provider", "command-provider", "command-provider"},
		{"command-destination", "command-destination", "command-destination"},
		{"command-limits", "command-limits", "command-limits"},
		{"command-routes", "command-routes", "command-routes"},
		{"command-freshness", "command-freshness", "command-freshness"},
		{"command-derived-freshness", "command-derived-freshness", "command-freshness"},
		{"command-producer", "command-producer", "command-producer"},
		{"command-report-route", "command-report-route", "command-producer"},
		{"command-declaration", "command-declaration", "command-declaration"},
		{"command-report-route-declaration", "command-report-route-declaration", "command-declaration"},
	}
	if len(cases) != len(deliveryPolicyByKind) {
		t.Fatal("missing coverage for a delivery journal")
	}
	for _, tc := range cases {
		name := "notification-" + tc.child
		step := deliveryProviderStep{intent: deliveryProviderIntent{Kind: tc.kind}}
		j := OperationJournal{Pins: OperationPins{Action: "apply"}, Children: []ChildReference{{Name: name}}}
		kind, ok := deliveryJournalKind(j)
		if !ok || kind != tc.kind || step.Name() != name || deliveryPolicyByKind[kind].change != tc.change {
			t.Errorf("journal %s resolved to %q and %q", name, kind, deliveryPolicyByKind[kind].change)
		}
		l := deliveryLifecycle("", tc.kind)
		commands := strings.HasPrefix(tc.child, "command-")
		declaration := strings.HasSuffix(tc.child, "-declaration")
		if (l.commandReceiver != nil) != commands || (l.nativeResume != nil) == commands || l.scope == nil || l.inputs == nil || l.scopeInspect == nil || deliveryDeclarationJournal(j) != declaration || commandDeliveryPolicyJournal(j) != (commands && !declaration) || commandDeclarationJournal(j) != (commands && declaration) {
			t.Errorf("wrong authority for %s", name)
		}
		j.Pins.Action = "remove"
		if deliveryProviderJournal(j) {
			t.Errorf("accepted wrong action for %s", name)
		}
	}
	j := OperationJournal{Pins: OperationPins{Action: "apply"}, Children: []ChildReference{{Name: "notification-delivery-new"}}}
	if deliveryProviderJournal(j) {
		t.Fatal("unknown journal accepted as credential rotation")
	}
}
