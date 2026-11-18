package monitor

import (
	"fmt"
	"os"

	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/safefs"
)

// Reserve runs before gateway enrollment. It grants neither service execution
// nor notification ownership. Only the same durable reservation may resume.
func Reserve(path string) (Reservation, error) {
	d, err := safefs.EnsureOwnedDirectory(path)
	if err != nil {
		return Reservation{}, err
	}
	defer d.Close()
	info, err := d.File().Stat()
	if err != nil || info.Mode().Perm() != 0700 {
		return Reservation{}, fmt.Errorf("monitor state must be owned and private")
	}
	var existing Reservation
	newReservation := false
	if e := d.ReadJSON("reservation.json", &existing); os.IsNotExist(e) {
		if err = emptyReservationDirectory(d); err != nil {
			return Reservation{}, err
		}
		newReservation = true
	} else if e != nil {
		return Reservation{}, e
	}
	lease, err := lockDirectory(d, newReservation)
	if err != nil {
		return Reservation{}, err
	}
	defer lease.Close()
	var r Reservation
	if err = d.ReadJSON("reservation.json", &r); err == nil {
		return r, r.Validate()
	} else if !os.IsNotExist(err) {
		return r, err
	}
	if err = emptyReservationDirectory(d); err != nil {
		return r, err
	}
	if existing, e := d.Open("control.json", os.O_RDONLY, 0); !os.IsNotExist(e) {
		if existing != nil {
			existing.Close()
		}
		return r, fmt.Errorf("monitor reservation lost; recovery required")
	}
	epoch, err := safefs.NewID("n")
	if err != nil {
		return r, err
	}
	generation, err := safefs.NewID("n")
	if err != nil {
		return r, err
	}
	r = Reservation{Version: Version, Producer: protocol.Producer{ID: "monitor-worker", Epoch: epoch}, Generation: generation}
	return r, d.WriteJSON("reservation.json", r, false)
}

func ReadReservation(path string) (Reservation, error) {
	var r Reservation
	d, err := safefs.Open(path)
	if err != nil {
		return r, err
	}
	defer d.Close()
	if err = d.ReadJSON("reservation.json", &r); err != nil {
		return r, err
	}
	return r, r.Validate()
}

func Initialize(path string, r Runtime, expected Reservation) error {
	if err := r.Validate(); err != nil {
		return err
	}
	if err := expected.Validate(); err != nil {
		return err
	}
	d, err := safefs.Open(path)
	if err != nil {
		return err
	}
	defer d.Close()
	lease, err := lockDirectory(d, false)
	if err != nil {
		return err
	}
	defer lease.Close()
	var actual Reservation
	if err = d.ReadJSON("reservation.json", &actual); err != nil {
		return err
	}
	if actual != expected {
		return fmt.Errorf("monitor reservation changed")
	}
	var state State
	if err = d.ReadJSON("control.json", &state); err == nil {
		if state.Reservation != expected || state.RuntimeHash != r.Hash() {
			return fmt.Errorf("monitor state requires explicit update")
		}
		if err = state.validate(); err != nil {
			return err
		}
		var intent initialization
		if e := d.ReadJSON("initialization.json", &intent); e != nil {
			return e
		}
		if intent.Version != Version || intent.ReservationHash != protocol.Hash(expected) || !safefs.DigestPattern.MatchString(intent.RuntimeHash) {
			return fmt.Errorf("monitor initialization intent changed")
		}
		return completeInitialization(d, expected, intent.RuntimeHash)
	} else if !os.IsNotExist(err) {
		return err
	}
	if err = checkInitialized(d, expected); err == nil {
		return fmt.Errorf("monitor control state lost; recovery required")
	} else if !os.IsNotExist(err) {
		return err
	}
	if err = initialIntent(d, expected, r.Hash()); err != nil {
		return err
	}
	state = State{Version: Version, Reservation: expected, RuntimeHash: r.Hash(), Subjects: map[string]SubjectState{}, Revisions: map[string]uint64{}, SubjectEpochs: map[string]string{}, Baseline: map[string]Observation{}}
	if err = d.WriteJSON("control.json", state, false); err != nil {
		return err
	}
	return completeInitialization(d, expected, r.Hash())
}
