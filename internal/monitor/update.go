package monitor

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/safefs"
)

// Update preserves incident identities and queued requests. Its caller has
// stopped the owned service; a changed policy never inherits qualification.
// Removed subjects get an explicit retirement, never a recovery notification.
func Update(ctx context.Context, path string, before, after Runtime, at time.Time) error {
	if err := after.Validate(); err != nil {
		return err
	}
	if (before.Gateway == nil) != (after.Gateway == nil) {
		return fmt.Errorf("monitor gateway connection requires an explicit reporting handoff")
	}
	if before.Gateway != nil && (before.Gateway.Identity != after.Gateway.Identity || before.Gateway.Root != after.Gateway.Root || before.Gateway.Route != after.Gateway.Route) {
		return fmt.Errorf("monitor gateway identity or route changed; reporting handoff required")
	}
	if s, err := Open(path, false, after); err == nil {
		s.Close()
		return nil
	}
	s, err := Open(path, false, before)
	if err != nil {
		return err
	}
	defer s.Close()
	if s.State.Active {
		return fmt.Errorf("stop monitoring before changing policy")
	}
	if !at.After(s.State.LastCycle) {
		return fmt.Errorf("monitor policy clock did not advance")
	}
	raw, _ := json.Marshal(s.State)
	var next State
	if err = json.Unmarshal(raw, &next); err != nil {
		return err
	}
	configured := map[string]bool{}
	priorPolicies, nextPolicies := subjectPolicies(before), subjectPolicies(after)
	for _, spec := range subjects(after.Policy) {
		prior, existed := priorPolicies[spec.Key]
		if existed && prior != nextPolicies[spec.Key] || !existed && (next.SubjectEpochs[spec.Key] != "" || next.Revisions[spec.Key] > 0) {
			epoch, e := safefs.NewID("n")
			if e != nil {
				return e
			}
			next.SubjectEpochs[spec.Key] = epoch
		}
		configured[actualSubjectKey(spec.Key, next.SubjectEpochs)] = true
	}
	retiring := false
	for key, state := range next.Subjects {
		if !configured[key] {
			state.Condition = "retired"
			state.Reason = "policy_removed"
			state.Breach = 0
			state.Good = 0
			state.ObservedAt = at
			stale, _ := time.ParseDuration(after.Policy.StaleAfter)
			state.ValidUntil = at.Add(stale)
			next.Subjects[key] = state
			retiring = true
		} else {
			state.Breach = 0
			state.Good = 0
			state.Condition = "unknown"
			state.Reason = "policy_changed"
			next.Subjects[key] = state
		}
	}
	union := map[string]bool{}
	for key := range configured {
		union[key] = true
	}
	for key := range next.Subjects {
		union[key] = true
	}
	if len(union) > 128 {
		return fmt.Errorf("monitor retirement exceeds the subject budget; retire subjects in a smaller update")
	}
	if retiring && after.Gateway != nil {
		next.Sequence++
		next.Basis++
		stale, _ := time.ParseDuration(after.Policy.StaleAfter)
		frame := Frame{Snapshot: protocol.Snapshot{Producer: next.Reservation.Producer, Sequence: next.Sequence, BasisRevision: next.Basis, ConfigRevision: after.Hash(), EvaluatedAt: at}}
		for _, key := range sortedStateKeys(next.Subjects) {
			state := next.Subjects[key]
			frame.Snapshot.Subjects = append(frame.Snapshot.Subjects, protocol.Subject{Key: key, Condition: state.Condition, Reason: state.Reason, ValidUntil: state.ValidUntil, FaultRevision: state.Revision})
			if state.Condition == "retired" && state.Revision > 0 {
				id, e := safefs.NewID("n")
				if e != nil {
					return e
				}
				frame.Transitions = append(frame.Transitions, protocol.FaultTransition{ID: id, Subject: key, FaultRevision: state.Revision, Cause: "retired", StatusSequence: next.Sequence, BasisRevision: next.Basis, ObservedAt: at, ValidUntil: at.Add(stale)})
			}
		}
		if err = frame.Snapshot.Validate(); err != nil {
			return err
		}
		next.Outbox = append(next.Outbox, frame)
		current := frame
		next.Current = &current
		if len(next.Outbox) > 256 {
			return fmt.Errorf("monitor outbox full; finish delivery before changing subjects")
		}
	} else if after.Gateway == nil {
		for key, state := range next.Subjects {
			if state.Condition == "retired" {
				delete(next.Subjects, key)
			}
		}
	}
	next.RuntimeHash = after.Hash()
	next.QualifiedHash = ""
	next.Backpressure = nil
	next.Baseline = map[string]Observation{}
	if after.Policy.History.MaxDatabaseBytes < before.Policy.History.MaxDatabaseBytes {
		file, e := s.dir.Open("history.db", os.O_RDONLY, 0)
		if e == nil {
			file.Close()
			h, e := s.OpenHistory(ctx, after.Policy.History)
			if e != nil {
				return e
			}
			if e = h.Close(); e != nil {
				return e
			}
		} else if !os.IsNotExist(e) {
			return e
		}
	}
	s.State = next
	return s.save()
}
