package monitor

import (
	"fmt"

	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/safefs"
)

func (s State) validate() error {
	if s.SubjectEpochs == nil || len(s.SubjectEpochs) > 4096 {
		return fmt.Errorf("invalid monitor subject incarnation state")
	}
	for key, epoch := range s.SubjectEpochs {
		if !protocol.ValidToken(key) || !safefs.ValidID(epoch, "n") {
			return fmt.Errorf("invalid monitor subject incarnation")
		}
	}
	if s.Reservation.Validate() != nil || s.Version != Version || !safefs.DigestPattern.MatchString(s.RuntimeHash) || s.Subjects == nil || s.Baseline == nil || s.Revisions == nil || len(s.Subjects) > 128 || len(s.Baseline) > 21 || len(s.Revisions) > 4096 || len(s.Outbox) > 256 || len(s.Receipts) > 128 {
		return fmt.Errorf("invalid monitor control state")
	}
	if s.QualifiedHash != "" && s.QualifiedHash != s.RuntimeHash || s.Active && s.QualifiedHash != s.RuntimeHash {
		return fmt.Errorf("monitor qualification ownership changed")
	}
	if s.Sequence > 0 && (s.Current == nil || s.Current.Snapshot.Sequence != s.Sequence || s.Current.Snapshot.BasisRevision != s.Basis || s.Current.Snapshot.Producer != s.Reservation.Producer || s.Current.Snapshot.Validate() != nil) {
		return fmt.Errorf("invalid current monitor snapshot")
	}
	if s.Backpressure != nil {
		if s.Backpressure.Eligible == nil || len(s.Backpressure.Eligible) > 128 {
			return fmt.Errorf("invalid monitoring backpressure evidence")
		}
		for key, until := range s.Backpressure.Eligible {
			v, ok := s.Subjects[key]
			if !ok || v.Condition != "unknown" || v.Reason != "notification_backpressure" || until.IsZero() || !until.Equal(v.ValidUntil) {
				return fmt.Errorf("monitoring backpressure evidence changed")
			}
		}
	}
	for key, v := range s.Subjects {
		if !protocol.ValidToken(key) || v.Revision != s.Revisions[key] || v.Breach < 0 || v.Breach > 100 || v.Good < 0 || v.Good > 100 || v.ObservedAt.IsZero() || v.ValidUntil.IsZero() {
			return fmt.Errorf("invalid monitor subject state")
		}
		if v.Incident != "" && (!safefs.ValidID(v.Incident, "n") || !protocol.Sequence(v.Revision)) {
			return fmt.Errorf("invalid monitor incident")
		}
		switch v.Condition {
		case "unknown", "ok", "warning", "critical", "retired":
		default:
			return fmt.Errorf("invalid monitor condition")
		}
	}
	for key, rev := range s.Revisions {
		if !protocol.ValidToken(key) || !protocol.Sequence(rev) {
			return fmt.Errorf("invalid monitor revision tombstone")
		}
	}
	for key, v := range s.Baseline {
		if key != v.Key || v.Validate() != nil {
			return fmt.Errorf("invalid monitor baseline")
		}
	}
	var message uint64
	for _, f := range s.Outbox {
		if f.Snapshot.Validate() != nil || f.Snapshot.Producer != s.Reservation.Producer || f.Snapshot.Sequence > s.Sequence || f.Snapshot.BasisRevision > s.Basis || len(f.Messages) > 128 {
			return fmt.Errorf("invalid monitor outbox snapshot")
		}
		for _, m := range f.Messages {
			if m.Validate() != nil || m.Producer != s.Reservation.Producer || m.Generation != s.Reservation.Generation || m.Sequence <= message || m.Sequence > s.MessageSequence {
				return fmt.Errorf("invalid monitor outbox message")
			}
			message = m.Sequence
		}
	}
	return nil
}
