package monitor

import (
	"fmt"
	"os"

	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/safefs"
)

type initialization struct {
	Version         int    `json:"version"`
	ReservationHash string `json:"reservation_hash"`
	RuntimeHash     string `json:"runtime_hash"`
}

func checkInitialized(d *safefs.Directory, r Reservation) error {
	var marker initialization
	if err := d.ReadJSON("initialized.json", &marker); err != nil {
		return err
	}
	if marker.Version != Version || marker.ReservationHash != protocol.Hash(r) || !safefs.DigestPattern.MatchString(marker.RuntimeHash) {
		return fmt.Errorf("monitor initialization authority changed")
	}
	var intent initialization
	if err := d.ReadJSON("initialization.json", &intent); err != nil {
		return err
	}
	if intent != marker {
		return fmt.Errorf("monitor initialization proof changed")
	}
	return nil
}

func initialIntent(d *safefs.Directory, r Reservation, runtimeHash string) error {
	var previous initialization
	err := d.ReadJSON("initialization.json", &previous)
	want := initialization{Version: Version, ReservationHash: protocol.Hash(r), RuntimeHash: runtimeHash}
	if err == nil {
		if previous != want {
			return fmt.Errorf("monitor initialization intent changed")
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return err
	}
	for _, name := range []string{"control.json", "initialized.json", "history.db"} {
		f, e := d.Open(name, os.O_RDONLY, 0)
		if e == nil {
			f.Close()
			return fmt.Errorf("monitor initialization intent missing from existing data")
		}
		if !os.IsNotExist(e) {
			return e
		}
	}
	return d.WriteJSON("initialization.json", want, false)
}

func completeInitialization(d *safefs.Directory, r Reservation, runtimeHash string) error {
	if err := checkInitialized(d, r); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	return d.WriteJSON("initialized.json", initialization{Version: Version, ReservationHash: protocol.Hash(r), RuntimeHash: runtimeHash}, false)
}

func emptyReservationDirectory(d *safefs.Directory) error {
	view, err := d.Sub(".")
	if err != nil {
		return err
	}
	defer view.Close()
	entries, err := view.File().ReadDir(-1)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Name() != "lease" && !safefs.IsJSONTemporary(entry.Name()) {
			return fmt.Errorf("monitor reservation requires empty owned state; existing or foreign data was found")
		}
	}
	return nil
}
