package worker

import (
	"context"
	"fmt"

	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/safefs"
)

// Declaration-only changes retain the exact config, owner and disabled command
// head. Reading this proof does not acquire a runtime lease or alter the store.
func PreflightCommandDeliveryDeclaration(ctx context.Context, state string, id protocol.Identity, c Config, commandHistory string) error {
	if c.Interaction == nil || !safefs.DigestPattern.MatchString(commandHistory) {
		return fmt.Errorf("command declaration requires its original enrollment and exact disabled head")
	}
	if err := c.Validate(); err != nil {
		return err
	}
	return inspectEnrolledPolicyState(ctx, state, id, c, func(s *Store) error {
		if err := checkDisabledDeliveryCommandHead(s, commandHistory); err != nil {
			return err
		}
		var owner ManagedDeliveryOwner
		if err := s.dir.ReadJSON(managedDeliveryOwnerFile, &owner); err != nil {
			return err
		}
		return checkManagedDeliveryOwnerRecord(s.dir, s.db, c, owner, protocol.Hash(owner), id)
	})
}
