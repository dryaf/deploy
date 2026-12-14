package backup

import "testing"

func TestNotificationScopeCompatibility(t *testing.T) {
	// Fixture numbers are independent of declaration order in production.
	for i, kind := range []int{scopeVerificationLED, scopeCommandActivity, scopeCommandPolicy, scopeCommandEnrollment, scopeDeliveryLED, scopeVerificationLimits, scopeVerificationFreshness, scopeVerificationRoutes, scopeVerificationProducer, scopeVerificationProviders, scopeVerificationCommands, scopeVerificationCommandPolicy, scopeVerificationCommandActivity, scopeDerivedFreshness, scopeVerificationReportRoute, scopeDeliveryProvider, scopeDeliveryLimits, scopeDeliveryProducer, scopeDeliveryRoutes, scopeDeliveryDestination, scopeDeliveryEnrollment, scopeDeliveryDeclaration, scopeDeliveryFreshness, scopeDeliveryReportRoute, scopeCommandDerivedFreshness} {
		want := i + 1
		report := want >= 16 && want != 22
		verification := want == 1 || want >= 6 && want <= 15
		if kind != want || !validNotificationScope(kind) || reportPolicyScope(kind) != report || verificationOwnerScope(kind) != verification || activeNotificationScope(kind) == verification || freshnessScope(kind) != (want == 14 || want == 23 || want == 25) || reportRouteScope(kind) != (want == 15 || want == 24) {
			t.Fatalf("scope %d changed identity or authority (got %d)", want, kind)
		}
	}
	for _, invalid := range []int{-1, 0, 26, 100} {
		if validNotificationScope(invalid) || reportPolicyScope(invalid) {
			t.Fatal("unexpected scope", invalid)
		}
	}
}
