package worker

import (
	"context"
	"fmt"
	"github.com/dryaf/deploy/internal/notification/protocol"
)

// A routing edit never retargets pending work. The caller must remain in
// verification, with all producer generations inactive and the queue settled.
func ValidateEnrolledRoutesChange(before, after Config) error {
	if err := before.Validate(); err != nil {
		return err
	}
	if err := after.Validate(); err != nil {
		return err
	}
	next := before
	next.Routes = after.Routes
	if protocol.Hash(next) != protocol.Hash(after) {
		return fmt.Errorf("change routes separately from providers, enrollment, budgets and timing")
	}
	return nil
}
func checkEnrolledPolicyCapacity(ctx context.Context, s *Store, after Config, version int) error {
	policy := DeliveryPolicy(version)
	var err error
	switch {
	case policy.RequiresCommandHistory():
		err = checkDisabledDeliveryCommandHead(s, "")
	case version == 13:
		err = checkVerificationCommandActivity(ctx, s, after)
	case version == 12:
		err = checkVerificationCommandState(ctx, s, after)
	case version == 11:
		err = checkInitialEnrolledCommandState(ctx, s, after)
	case version == 5 && s.config.Interaction != nil:
		err = requireEmptyCommandHistory(ctx, s)
	}
	if err != nil {
		return err
	}
	if err = checkLimitsCapacity(ctx, s, after, policy); err != nil {
		return err
	}
	if !needsSettledMessages(version, s.config, after) {
		return nil
	}
	var pending int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM messages WHERE state NOT IN ('provider_accepted','expired','superseded','cancelled')").Scan(&pending); err != nil {
		return err
	}
	if pending == 0 {
		return nil
	}
	switch {
	case policy.RequiresCommandHistory():
		return fmt.Errorf("settle pending messages before changing producer access policy; command requests/results remain retained")
	case policy.direct():
		return fmt.Errorf("settle pending messages before changing production routes or producer access policy")
	default:
		return fmt.Errorf("settle pending notification messages before changing shared routes or producer access policy")
	}
}

func needsSettledMessages(version int, before, after Config) bool {
	switch DeliveryPolicy(version) {
	case 3, 5, DeliveryProviders, DeliveryRoutes, CommandDeliveryRoutes:
		return true
	case CommandDeliveryProviders:
		// Changing only the token preserves the destination of queued work.
		return protocol.Hash(before.Routes) != protocol.Hash(after.Routes)
	case 4, DeliveryProducerPolicy, CommandDeliveryProducerPolicy:
		return producerPolicyNeedsSettledQueue(before, after)
	default:
		return false
	}
}

func PreflightEnrolledRoutes(ctx context.Context, state string, id protocol.Identity, before, after Config) error {
	return preflightEnrolledPolicy(ctx, state, id, before, after, 3)
}
func MigrateEnrolledRoutes(ctx context.Context, state string, id protocol.Identity, before, after Config, op string) (EnrolledLimitsReceipt, error) {
	return migrateEnrolledPolicy(ctx, state, id, before, after, op, 3, nil)
}
