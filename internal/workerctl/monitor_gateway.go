package workerctl

import (
	"errors"
	"fmt"
	"os"

	"github.com/dryaf/deploy/internal/safefs"
)

// The initial monitor release supports a stable shared delivery contract.
// Existing backup-only migrations cannot fence the monitor's retained outbox.
// Refuse those changes before any producer is stopped or gateway is changed.
func requireStableMonitorGateway(r ControlRequest, paths ResolvedPaths) error {
	d, err := safefs.Open(paths.Control)
	if errors.Is(err, os.ErrNotExist) {
		return nil // Bootstrap separately verifies the absence of owned state.
	}
	if err != nil {
		return err
	}
	defer d.Close()
	var journal OperationJournal
	if err = d.ReadJSON("operation.json", &journal); errors.Is(err, os.ErrNotExist) {
		return nil // An initial Signal child may precede the gateway journal.
	} else if err != nil {
		return err
	}
	lease, err := d.Lock("operation.lock", false, false)
	if err != nil {
		return err
	}
	defer lease.Close()
	if err = d.ReadJSON("operation.json", &journal); err != nil {
		return err
	}
	if err = validateOperationJournal(journal); err != nil {
		return err
	}
	next, err := r.Desired.NotificationFingerprint()
	if err != nil {
		return err
	}
	if journal.Pins.DesiredScope == 1 && journal.Pins.DesiredHash == next {
		return nil
	}
	before, err := readCommandDeclaration(d, journal)
	if err != nil {
		return err
	}
	if scope := before.NotificationScope(); scope.Monitor != nil && scope.Monitor.Worker == r.Server {
		previous, err := before.NotificationFingerprint()
		if err != nil {
			return err
		}
		if previous != next {
			return fmt.Errorf("monitoring shares this gateway: keep its providers, routes, reporting cadence, freshness and consumer activity unchanged; multi-producer gateway migration requires a separate coordinated lifecycle")
		}
	}
	return nil
}
