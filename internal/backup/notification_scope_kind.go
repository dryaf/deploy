package backup

import "github.com/dryaf/deploy/internal/config"

// The persisted Version field identifies the operation. Explicit numbers
// preserve the JSON bytes covered by existing setup and receipt hashes.
const (
	scopeVerificationLED             = 1
	scopeCommandActivity             = 2
	scopeCommandPolicy               = 3
	scopeCommandEnrollment           = 4
	scopeDeliveryLED                 = 5
	scopeVerificationLimits          = 6
	scopeVerificationFreshness       = 7
	scopeVerificationRoutes          = 8
	scopeVerificationProducer        = 9
	scopeVerificationProviders       = 10
	scopeVerificationCommands        = 11
	scopeVerificationCommandPolicy   = 12
	scopeVerificationCommandActivity = 13
	scopeDerivedFreshness            = 14
	scopeVerificationReportRoute     = 15
	scopeDeliveryProvider            = 16
	scopeDeliveryLimits              = 17
	scopeDeliveryProducer            = 18
	scopeDeliveryRoutes              = 19
	scopeDeliveryDestination         = 20
	scopeDeliveryEnrollment          = 21
	scopeDeliveryDeclaration         = 22
	scopeDeliveryFreshness           = 23
	scopeDeliveryReportRoute         = 24
	scopeCommandDerivedFreshness     = 25
)

func verificationOwnerScope(kind int) bool {
	return kind == scopeVerificationLED || kind >= scopeVerificationLimits && kind <= scopeVerificationReportRoute
}

func activeNotificationScope(kind int) bool {
	return kind >= scopeCommandActivity && kind <= scopeDeliveryLED || kind == scopeDeliveryDeclaration || reportPolicyScope(kind)
}

func validNotificationScope(kind int) bool {
	return verificationOwnerScope(kind) || activeNotificationScope(kind)
}

func reportPolicyScope(kind int) bool { return reportScopeValidator(kind) != nil }

// A report migration requires both its declaration check and the original
// credential/ownership proofs. Unknown variants get no implicit fallback.
func reportScopeValidator(kind int) func(config.DesiredWorkers, config.DesiredWorkers) error {
	switch kind {
	case scopeDeliveryProvider, scopeDeliveryDestination:
		return config.ValidateDeliveryProviderDeclaration
	case scopeDeliveryLimits:
		return config.ValidateDeliveryLimitsDeclaration
	case scopeDeliveryProducer:
		return config.ValidateDeliveryProducerDeclaration
	case scopeDeliveryRoutes:
		return config.ValidateDeliveryRoutesDeclaration
	case scopeDeliveryEnrollment:
		return config.ValidateDeliveryProviderEnrollmentDeclaration
	case scopeDeliveryFreshness:
		return config.ValidateDerivedFreshnessDeclaration
	case scopeDeliveryReportRoute:
		return config.ValidateDeliveryReportRouteDeclaration
	case scopeCommandDerivedFreshness:
		return config.ValidateCommandDerivedFreshnessDeclaration
	}
	return nil
}
