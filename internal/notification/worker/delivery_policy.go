package worker

import (
	"context"
	"fmt"

	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/safefs"
)

// DeliveryPolicy values are the persisted receipt versions before the
// optional LED output pin. Direct delivery has no separate timing operation.
type DeliveryPolicy int

const (
	DeliveryLimits                DeliveryPolicy = 21
	DeliveryRoutes                DeliveryPolicy = 23
	DeliveryProducerPolicy        DeliveryPolicy = 24
	DeliveryProviders             DeliveryPolicy = 25
	CommandDeliveryLimits         DeliveryPolicy = 31
	CommandDeliveryFreshness      DeliveryPolicy = 32
	CommandDeliveryRoutes         DeliveryPolicy = 33
	CommandDeliveryProducerPolicy DeliveryPolicy = 34
	CommandDeliveryProviders      DeliveryPolicy = 35
)

func (p DeliveryPolicy) direct() bool {
	switch p {
	case DeliveryLimits, DeliveryRoutes, DeliveryProducerPolicy, DeliveryProviders:
		return true
	}
	return false
}

func (p DeliveryPolicy) RequiresCommandHistory() bool {
	return p >= CommandDeliveryLimits && p <= CommandDeliveryProviders
}

func (p DeliveryPolicy) Validate(before, after Config) error {
	if !p.direct() && !p.RequiresCommandHistory() {
		return fmt.Errorf("unknown delivery policy %d", p)
	}
	return validateEnrolledPolicyChange(int(p), before, after)
}

func (p DeliveryPolicy) Preflight(ctx context.Context, state string, id protocol.Identity, before, after Config, commandHistory string) error {
	if p.direct() {
		if commandHistory != "" {
			return fmt.Errorf("unexpected command policy authority")
		}
		return preflightEnrolledPolicy(ctx, state, id, before, after, int(p))
	}
	if !p.RequiresCommandHistory() {
		return fmt.Errorf("unknown delivery policy %d", p)
	}
	if !safefs.DigestPattern.MatchString(commandHistory) {
		return fmt.Errorf("command policy changes require an exact command history pin")
	}
	if err := p.Validate(before, after); err != nil {
		return err
	}
	return inspectEnrolledPolicyState(ctx, state, id, before, func(s *Store) error {
		if err := checkDisabledDeliveryCommandHead(s, commandHistory); err != nil {
			return err
		}
		return checkEnrolledPolicyCapacity(ctx, s, after, int(p))
	})
}

// Migrate runs after the installer has stopped the service. Only command
// installations can supply a retained command head. It is rechecked under lock.
func (p DeliveryPolicy) Migrate(ctx context.Context, state string, id protocol.Identity, before, after Config, operation, commandHistory string) (EnrolledLimitsReceipt, error) {
	if p.RequiresCommandHistory() {
		return migrateEnrolledPolicy(ctx, state, id, before, after, operation, int(p), nil, commandHistory)
	}
	if !p.direct() {
		return EnrolledLimitsReceipt{}, fmt.Errorf("unknown delivery policy %d", p)
	}
	if commandHistory != "" {
		return EnrolledLimitsReceipt{}, fmt.Errorf("unexpected command policy authority")
	}
	return migrateEnrolledPolicy(ctx, state, id, before, after, operation, int(p), nil)
}

func checkDisabledDeliveryCommandHead(s *Store, expected string) error {
	if s.config.Interaction == nil {
		return fmt.Errorf("command policy migration lost enrollment")
	}
	head, err := s.commandSQLHead()
	if err != nil {
		return err
	}
	if head == nil || head.Mode != "drain" || head.Identity != s.identity || expected != "" && head.Hash != expected {
		return fmt.Errorf("disable commands and retain their exact authority before changing delivery policy")
	}
	return s.checkManagedCommandHistory(head.Hash)
}
