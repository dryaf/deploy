package worker

import (
	"context"
	"fmt"
	"github.com/dryaf/deploy/internal/notification/protocol"
)

// Timing policy changes retain the last observations and their timestamps. They
// alter evaluation thresholds, never fabricate a current heartbeat or evidence.
func ValidateEnrolledFreshnessChange(before, after Config) error {
	if err := before.Validate(); err != nil {
		return err
	}
	if err := after.Validate(); err != nil {
		return err
	}
	if len(before.Producers) != len(after.Producers) {
		return fmt.Errorf("freshness updates require unchanged enrollment")
	}
	next := before
	next.Producers = append([]Enrollment(nil), before.Producers...)
	for i := range next.Producers {
		next.Producers[i].MaxSilenceSeconds, next.Producers[i].MaxEvidenceSeconds = after.Producers[i].MaxSilenceSeconds, after.Producers[i].MaxEvidenceSeconds
	}
	if protocol.Hash(next) != protocol.Hash(after) {
		return fmt.Errorf("change heartbeat and evidence freshness separately from quotas, routes, identities and command policy")
	}
	return nil
}
func validateEnrolledPolicyChange(version int, before, after Config) error {
	policy := DeliveryPolicy(version)
	switch {
	case policy.RequiresCommandHistory():
		if before.Interaction == nil || after.Interaction == nil {
			return fmt.Errorf("command policy changes require retained enrollment")
		}
		version -= 30
	case policy.direct():
		if before.Interaction != nil || after.Interaction != nil {
			return fmt.Errorf("production limit migration excludes command policy")
		}
		version -= 20
	}
	switch version {
	case 1:
		return ValidateEnrolledLimitsChange(before, after)
	case 2:
		return ValidateEnrolledFreshnessChange(before, after)
	case 3, 5:
		return ValidateEnrolledRoutesChange(before, after)
	case 4:
		return ValidateEnrolledProducerPolicyChange(before, after)
	case 11:
		return ValidateEnrolledCommandsChange(before, after)
	case 12:
		return ValidateEnrolledCommandPolicyChange(before, after)
	case 13:
		return ValidateEnrolledCommandActivityChange(before, after)
	default:
		return fmt.Errorf("unknown enrolled policy version")
	}
}

func PreflightEnrolledFreshness(ctx context.Context, state string, id protocol.Identity, before, after Config) error {
	return preflightEnrolledPolicy(ctx, state, id, before, after, 2)
}
func MigrateEnrolledFreshness(ctx context.Context, state string, id protocol.Identity, before, after Config, op string) (EnrolledLimitsReceipt, error) {
	return migrateEnrolledPolicy(ctx, state, id, before, after, op, 2, nil)
}
