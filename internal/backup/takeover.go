package backup

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"reflect"
	"time"

	"github.com/dryaf/deploy/internal/safefs"
)

type archiveTakeover struct {
	Schema   int             `json:"schema"`
	Before   ArchiveIdentity `json:"before"`
	After    ArchiveIdentity `json:"after"`
	Previous ArchiveControl  `json:"previous"`
	Control  ArchiveControl  `json:"control"`
	At       time.Time       `json:"at"`
}

// Schema 1 stored both control records in the intent. Each can approach
// the managed file limit on its own. Schema 2 retains their exact digests
// and derives both records again from the recovered catalog on every retry.
type takeoverRecord struct {
	Schema         int             `json:"schema"`
	Before         ArchiveIdentity `json:"before"`
	After          ArchiveIdentity `json:"after"`
	PreviousSHA256 string          `json:"previous_sha256"`
	ControlSHA256  string          `json:"control_sha256"`
	At             time.Time       `json:"at"`
}

func (t archiveTakeover) record() (takeoverRecord, error) {
	var r takeoverRecord
	prev, err := json.Marshal(t.Previous)
	if err != nil {
		return r, err
	}
	next, err := json.Marshal(t.Control)
	if err != nil {
		return r, err
	}
	return takeoverRecord{2, t.Before, t.After, fmt.Sprintf("%x", sha256.Sum256(prev)), fmt.Sprintf("%x", sha256.Sum256(next)), t.At}, nil
}

func (a *backupArchive) readTakeover(path string) (takeoverRecord, error) {
	var r takeoverRecord
	err := a.dir.ReadJSON(path, &r)
	if err == nil || os.IsNotExist(err) {
		return r, err
	}
	var old archiveTakeover
	if a.dir.ReadJSON(path, &old) != nil || old.Schema != 1 {
		return r, err
	}
	return old.record()
}

func takeoverPath(workerID string) string {
	return "control/takeovers/" + workerID + ".json"
}

// Derive every successor field from the verified predecessor and the
// installation being staged. The retained intent is evidence, never authority
// to change pins, historical source identities or the retention policy.
func (a *backupArchive) expectedTakeover(before ArchiveIdentity, recovered ArchiveControl, c WorkerInstallation, at time.Time) (archiveTakeover, error) {
	if before.Schema != 1 || !before.Enrolled || before.ID != recovered.ArchiveID || before.WriterID != recovered.WriterID ||
		before.Epoch != recovered.Epoch || c.ArchiveID != before.ID || c.WorkerID == before.WriterID ||
		!safefs.ValidID(c.WorkerID, "w") || !safefs.DigestPattern.MatchString(c.ConfigHash) || at.IsZero() {
		return archiveTakeover{}, fmt.Errorf("invalid takeover predecessor or replacement")
	}
	filesystem, err := a.dir.FilesystemID()
	if err != nil {
		return archiveTakeover{}, err
	}
	next := before
	next.WriterID, next.FilesystemID = c.WorkerID, filesystem
	next.Epoch++
	control := recovered
	control.WriterID, control.Epoch = next.WriterID, next.Epoch
	control.Revision++
	if next.Epoch == 0 || control.Revision == 0 {
		return archiveTakeover{}, fmt.Errorf("takeover would overflow archive epoch or revision")
	}
	control.ConfigHash, control.Retention = c.ConfigHash, c.Policy.Retention
	control.Instances = maps.Clone(recovered.Instances)
	for key, value := range control.Instances {
		value.LastSuccess = time.Time{}
		control.Instances[key] = value
	}
	return archiveTakeover{1, before, next, recovered, control, at}, nil
}

// A setup journal can exist before enrollment has even begun. Only a matching
// takeover intent permits the identity to be ahead of the checkpoint.
func (a *backupArchive) recoveryIntent(recovered ArchiveControl, c WorkerInstallation) (*archiveTakeover, error) {
	var current ArchiveIdentity
	if err := a.dir.ReadJSON("archive.json", &current); err != nil || current != a.identity ||
		current.ID != recovered.ArchiveID || c.ArchiveID != "" && c.ArchiveID != current.ID {
		return nil, fmt.Errorf("recovery archive mismatch")
	}
	if c.WorkerID != "" {
		if !safefs.ValidID(c.WorkerID, "w") {
			return nil, fmt.Errorf("invalid replacement worker identity")
		}
		retained, err := a.readTakeover(takeoverPath(c.WorkerID))
		if err == nil {
			expected, err := a.expectedTakeover(retained.Before, recovered, c, retained.At)
			if err != nil {
				return nil, err
			}
			record, err := expected.record()
			if err != nil || !reflect.DeepEqual(record, retained) || (current != expected.Before && current != expected.After) {
				return nil, fmt.Errorf("takeover intent conflicts with installation or newer writer")
			}
			checkpoint, err := a.readCheckpoint()
			if err != nil || !(reflect.DeepEqual(checkpoint, recovered) || current == expected.After && reflect.DeepEqual(checkpoint, expected.Control)) {
				return nil, fmt.Errorf("takeover checkpoint conflict")
			}
			return &expected, nil
		}
		if !os.IsNotExist(err) {
			return nil, err
		}
	}
	checkpoint, err := a.checkpoint()
	if err != nil || !reflect.DeepEqual(checkpoint, recovered) {
		return nil, fmt.Errorf(mixedRecoveryControl)
	}
	return nil, nil
}

// Explicit setup --recover --fenced is the authority for this transition. The
// exclusive archive lease drains every reader/writer before changing its epoch.
func (a *backupArchive) claimRecoveredWriter(state *backupState, c WorkerInstallation) error {
	var recovered ArchiveControl
	if err := state.get("recovered_control", &recovered); err != nil {
		return fmt.Errorf("recovery lacks complete control/pin evidence")
	}
	if recovered.ArchiveID != a.identity.ID || c.ArchiveID != a.identity.ID {
		return fmt.Errorf("recovery archive mismatch")
	}
	if a.maintenance != nil {
		a.maintenance.Close()
	}
	a.maintenance = nil
	exclusive, err := a.dir.Lock(".locks/maintenance.lock", true, false)
	if err != nil {
		return err
	}
	a.maintenance = exclusive
	if err := checkRecoveryReporting(recovered, c.Policy.Notifications.Mode); err != nil {
		return err
	}
	intent, err := a.checkRecoveryAdmission(state, recovered, c)
	if err != nil {
		return err
	}
	if intent == nil {
		next, err := a.expectedTakeover(a.identity, recovered, c, time.Now().UTC())
		if err != nil {
			return err
		}
		record, err := next.record()
		if err != nil {
			return err
		}
		// Check the successor before changing the archive identity. A new
		// retention policy can increase the size of the checkpoint.
		if err = checkControlSize(next.Control); err != nil {
			return err
		}
		if err = a.dir.Mkdir("control/takeovers"); err != nil {
			return err
		}
		if err = a.dir.WriteJSON(takeoverPath(c.WorkerID), record, false); err != nil {
			return err
		}
		intent = &next
	}
	a.boundary("takeover-intent")
	if err = a.dir.WriteJSON("archive.json", intent.After, true); err != nil {
		return err
	}
	a.identity = intent.After
	a.boundary("takeover-identity")
	body, _ := json.Marshal(intent.Control)
	if err = a.dir.WriteJSON("control/recovery.json", archiveCheckpoint{intent.Control, fmt.Sprintf("%x", sha256.Sum256(body))}, true); err != nil {
		return err
	}
	a.boundary("takeover-checkpoint")
	if err = state.putControl(intent.Control); err != nil {
		return err
	}
	a.boundary("takeover-state")
	if err = state.put("mode", "writer"); err != nil {
		return err
	}
	a.boundary("takeover-writer")
	return nil
}
