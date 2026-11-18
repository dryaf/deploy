package monitor

import (
	"encoding/json"
	"fmt"
	"time"
)

// Backpressure retains qualification eligibility from actual, debounced
// observations while new incident decisions wait for durable queue space.
// It grants no healthy status and never resolves an existing incident.
type Backpressure struct {
	Eligible map[string]time.Time `json:"eligible"`
}

type outboxCapacityError struct{ candidate State }

func (*outboxCapacityError) Error() string { return "monitor outbox capacity exhausted" }

func notificationExpiry(at time.Time, freshness time.Duration) time.Time {
	// Status freshness and guarded notification lifetime have different bounds.
	return at.Add(min(freshness, 5*time.Minute))
}

func (s *Store) recordBackpressure(candidate State) error {
	raw, err := json.Marshal(s.State)
	if err != nil {
		return err
	}
	var next State
	if err = json.Unmarshal(raw, &next); err != nil {
		return err
	}
	if candidate.Current == nil || !candidate.LastCycle.After(next.LastCycle) {
		return fmt.Errorf("backpressure requires current collected observations")
	}
	next.Backpressure = &Backpressure{Eligible: map[string]time.Time{}}
	next.Sequence, next.Basis = candidate.Sequence, candidate.Basis
	next.LastCycle, next.Baseline = candidate.LastCycle, candidate.Baseline
	next.NeedsCatchup = true
	current := Frame{Snapshot: candidate.Current.Snapshot}
	current.Snapshot.Subjects = nil
	for _, subject := range candidate.Current.Snapshot.Subjects {
		observed := candidate.Subjects[subject.Key]
		retained := next.Subjects[subject.Key]
		if observed.Condition == "retired" {
			current.Snapshot.Subjects = append(current.Snapshot.Subjects, subject)
			continue
		}
		if observed.Condition != "unknown" {
			next.Backpressure.Eligible[subject.Key] = observed.ValidUntil
		}
		// Retain incident/revision/last-alert ownership. Only observation counters
		// advance; any new message IDs in the uncommitted candidate are discarded.
		retained.Breach, retained.Good = observed.Breach, observed.Good
		retained.ObservedAt, retained.ValidUntil = observed.ObservedAt, observed.ValidUntil
		retained.Condition, retained.Reason = "unknown", "notification_backpressure"
		retained.Revision = next.Revisions[subject.Key]
		next.Subjects[subject.Key] = retained
		subject.Condition, subject.Reason, subject.FaultRevision = retained.Condition, retained.Reason, retained.Revision
		current.Snapshot.Subjects = append(current.Snapshot.Subjects, subject)
	}
	for _, transition := range candidate.Current.Transitions {
		if transition.Cause == "retired" {
			current.Transitions = append(current.Transitions, transition)
		}
	}
	next.Current = &current
	previous := s.State
	s.State = next
	if err = s.save(); err != nil {
		s.State = previous
	}
	return err
}
