package workerctl

import (
	"testing"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/notification/install"
)

func TestSharedPolicyPersistedVersions(t *testing.T) {
	for _, tc := range []struct {
		version int
		child   string
		gateway install.EnrolledPolicy
		noop    bool
	}{
		{1, "limits", "enrolled-limits", false},
		{2, "freshness", "enrolled-freshness", false},
		{3, "freshness", "enrolled-freshness", true},
		{4, "routes", "enrolled-routes", false},
		{5, "producer", "enrolled-producer", false},
		{6, "producer", "enrolled-producer", true},
		{7, "providers", "enrolled-providers", false},
		{8, "commands", "enrolled-commands", false},
		{9, "command-policy", "enrolled-command-policy", false},
		{10, "command-activity", "enrolled-command-activity", false},
		{11, "derived-freshness", "enrolled-freshness", false},
		{12, "report-route", "enrolled-producer", false},
		{13, "report-route", "enrolled-producer", true},
	} {
		step := notificationSharedLimitsStep{}
		step.version = tc.version
		name := "notification-shared-" + tc.child
		j := OperationJournal{Pins: OperationPins{Action: "apply"}, Children: []ChildReference{{Name: name}}}
		p, ok := journalSharedPolicy(j)
		if !ok || step.Name() != name || p.gateway != tc.gateway || p.scope == nil || sharedPolicyNoop(tc.version) != tc.noop {
			t.Errorf("version %d produced %q with gateway %q", tc.version, step.Name(), p.gateway)
		}
	}
	for _, version := range []int{-1, 0, 14} {
		if _, ok := sharedPolicyForVersion(version); ok || sharedPolicyNoop(version) {
			t.Errorf("accepted version %d", version)
		}
	}
	j := OperationJournal{Pins: OperationPins{Action: "apply"}, Children: []ChildReference{{Name: "notification-shared-unknown"}}}
	if sharedLimitsJournal(j) {
		t.Fatal("unknown child accepted as limits")
	}
}

func TestSharedPolicySelectionOrder(t *testing.T) {
	before := config.DesiredWorkers{Notification: &config.NotificationDeclaration{}}
	after := config.DesiredWorkers{Notification: &config.NotificationDeclaration{Routes: map[string]config.NotificationRoute{"a": {}}}}
	after.Notification.Commands.Enabled = true
	p, ok, err := selectSharedPolicy("", before, after, sharedVerificationOrder)
	if err != nil || !ok || p.kind != "routes" {
		t.Fatalf("expected routes before command enrollment, got %q, %v", p.kind, err)
	}
	if _, ok, err = selectSharedPolicy("", before, before, sharedVerificationOrder); ok || err != nil {
		t.Fatalf("unchanged declaration selected, %v", err)
	}
}

func TestSharedPolicyEnrollmentKeepsCredentials(t *testing.T) {
	before := config.DesiredWorkers{Notification: &config.NotificationDeclaration{Providers: config.ProviderDeclarations{"telegram": {TokenFile: "old"}}}}
	after := config.DesiredWorkers{Notification: &config.NotificationDeclaration{Providers: config.ProviderDeclarations{"telegram": {TokenFile: "old", Account: "123", BotName: "fixture_bot"}}}}
	after.Notification.Commands.Enabled = true
	if sharedPolicyChanged(before, after, "providers") || !sharedPolicyChanged(before, after, "commands") {
		t.Fatal("command identity treated as a provider change")
	}
	bot := after.Notification.Providers["telegram"]
	bot.TokenFile = "new"
	after.Notification.Providers["telegram"] = bot
	if !sharedPolicyChanged(before, after, "providers") || validateSharedPolicy(before, after, "", "providers") == nil {
		t.Fatal("mixed credential change accepted")
	}
}
