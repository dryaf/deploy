package install

import "testing"

func TestPausedChangesPreserveReceiptAuthority(t *testing.T) {
	cases := []struct {
		kind, operation string
		version         int
		credentials     bool
	}{
		{"", "rotate-delivery-provider", 0, true},
		{"limits", "change-delivery-limits", 21, false},
		{"routes", "change-delivery-routes", 23, false},
		{"producer", "change-delivery-producer", 24, false},
		{"destination", "change-delivery-destination", 25, true},
		{"provider-enrollment", "change-delivery-provider-enrollment", 25, true},
		{"command-limits", "change-command-delivery-limits", 31, false},
		{"command-freshness", "change-command-delivery-freshness", 32, false},
		{"command-routes", "change-command-delivery-routes", 33, false},
		{"command-producer", "change-command-delivery-producer", 34, false},
		{"command-provider", "rotate-command-delivery-provider", 35, true},
		{"command-destination", "change-command-delivery-destination", 35, true},
	}
	if len(cases) != len(pausedChanges) {
		t.Fatal("missing paused change coverage")
	}
	for _, tc := range cases {
		if !isPausedRuntimeChange(tc.operation) || pausedRuntimeOperation(tc.kind) != tc.operation || int(pausedChanges[tc.kind].policy) != tc.version || commandPausedPolicy(tc.kind) != (tc.version >= 31) || changesDeliveryCredentials(tc.kind) != tc.credentials {
			t.Errorf("wrong paused operation or authority for %q", tc.kind)
		}
	}
	for _, k := range []string{"declaration", "command-declaration", "unknown"} {
		if pausedRuntimeOperation(k) != "" || isPausedRuntimeChange(k) {
			t.Errorf("unexpected migration for %q", k)
		}
	}
}
