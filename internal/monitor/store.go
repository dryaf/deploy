package monitor

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/dryaf/deploy/internal/notification/client"
	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/notification/worker"
	"github.com/dryaf/deploy/internal/safefs"
)

type Reservation struct {
	Version    int               `json:"version"`
	Producer   protocol.Producer `json:"producer"`
	Generation string            `json:"generation"`
}

func (r Reservation) Validate() error {
	if r.Version != Version || r.Producer.ID != "monitor-worker" || !safefs.ValidID(r.Producer.Epoch, "n") || !safefs.ValidID(r.Generation, "n") {
		return fmt.Errorf("invalid monitor producer reservation")
	}
	return nil
}

type SubjectState struct {
	Condition  string    `json:"condition"`
	Reason     string    `json:"reason"`
	Breach     int       `json:"breach"`
	Good       int       `json:"good"`
	Incident   string    `json:"incident,omitempty"`
	Revision   uint64    `json:"revision"`
	LastAlert  time.Time `json:"last_alert,omitempty"`
	ObservedAt time.Time `json:"observed_at"`
	ValidUntil time.Time `json:"valid_until"`
}
type Frame struct {
	Snapshot    protocol.Snapshot          `json:"snapshot"`
	Transitions []protocol.FaultTransition `json:"transitions,omitempty"`
	Messages    []protocol.Message         `json:"messages,omitempty"`
}
type State struct {
	Backpressure    *Backpressure           `json:"backpressure,omitempty"`
	Version         int                     `json:"version"`
	Reservation     Reservation             `json:"reservation"`
	RuntimeHash     string                  `json:"runtime_hash"`
	Active          bool                    `json:"active"`
	QualifiedHash   string                  `json:"qualified_hash,omitempty"`
	LastCycle       time.Time               `json:"last_cycle"`
	Sequence        uint64                  `json:"sequence"`
	MessageSequence uint64                  `json:"message_sequence"`
	Basis           uint64                  `json:"basis"`
	Subjects        map[string]SubjectState `json:"subjects"`
	Revisions       map[string]uint64       `json:"revisions"`
	SubjectEpochs   map[string]string       `json:"subject_epochs"`
	Baseline        map[string]Observation  `json:"baseline"`
	Outbox          []Frame                 `json:"outbox"`
	Current         *Frame                  `json:"current,omitempty"`
	NeedsCatchup    bool                    `json:"needs_catchup,omitempty"`
	HistoryError    string                  `json:"history_error,omitempty"`
	DeliveryError   string                  `json:"delivery_error,omitempty"`
	HeartbeatError  string                  `json:"heartbeat_error,omitempty"`
	ReceiptCursor   *protocol.Cursor        `json:"receipt_cursor,omitempty"`
	Receipts        []protocol.Receipt      `json:"receipts,omitempty"`
}
type Store struct {
	dir      *safefs.Directory
	lease    *os.File
	State    State
	readOnly bool
}

// Open never initializes over missing/damaged state. init is an explicit,
// exclusive first operation; reservation.json survives a partial initialization.
func Open(path string, create bool, r Runtime) (s *Store, err error) {
	return openStore(path, create, false, r)
}

// OpenReadOnly reads the last atomically committed control snapshot without
// waiting for collection or delivery. It never creates state or takes the writer
// lease, and the returned store cannot publish changes or open writable history.
func OpenReadOnly(path string, r Runtime) (*Store, error) {
	return openStore(path, false, true, r)
}

func openStore(path string, create, readOnly bool, r Runtime) (s *Store, err error) {
	if err = r.Validate(); err != nil {
		return nil, err
	}
	if create {
		var created *safefs.Directory
		if created, err = safefs.EnsureOwnedDirectory(path); err != nil {
			return nil, err
		}
		created.Close()
	}
	d, err := safefs.Open(path)
	if err != nil {
		return nil, err
	}
	s = &Store{dir: d, readOnly: readOnly}
	opened := s
	defer func() {
		if err != nil {
			opened.Close()
		}
	}()
	info, err := d.File().Stat()
	if err != nil || info.Mode().Perm() != 0700 {
		return nil, fmt.Errorf("monitor state must be private")
	}
	if create {
		if err = emptyReservationDirectory(d); err != nil {
			return nil, err
		}
	}
	s.lease, err = openLease(d, create, readOnly)
	if err != nil {
		return nil, err
	}
	if create {
		if err = emptyReservationDirectory(d); err != nil {
			return nil, err
		}
		epoch, e := safefs.NewID("n")
		if e != nil {
			return nil, e
		}
		generation, e := safefs.NewID("n")
		if e != nil {
			return nil, e
		}
		reservation := Reservation{Version: Version, Producer: protocol.Producer{ID: "monitor-worker", Epoch: epoch}, Generation: generation}
		if err = d.WriteJSON("reservation.json", reservation, false); err != nil {
			return nil, err
		}
		s.State = State{Version: Version, Reservation: reservation, RuntimeHash: r.Hash(), Subjects: map[string]SubjectState{}, Revisions: map[string]uint64{}, SubjectEpochs: map[string]string{}, Baseline: map[string]Observation{}}
		if err = initialIntent(d, reservation, r.Hash()); err != nil {
			return nil, err
		}
		if err = s.save(); err != nil {
			return nil, err
		}
		if err = completeInitialization(d, reservation, r.Hash()); err != nil {
			return nil, err
		}
	} else {
		if err = d.ReadJSON("control.json", &s.State); err != nil {
			return nil, err
		}
		var reserved Reservation
		if err = d.ReadJSON("reservation.json", &reserved); err != nil {
			return nil, err
		}
		if err = checkInitialized(d, reserved); err != nil {
			return nil, err
		}
		if reserved != s.State.Reservation || reserved.Validate() != nil || s.State.Version != Version || s.State.RuntimeHash != r.Hash() || len(s.State.Subjects) > 128 || len(s.State.Outbox) > 256 || s.State.Subjects == nil || s.State.Baseline == nil {
			return nil, fmt.Errorf("monitor state/runtime changed; explicit update or recovery required")
		}
		if err = s.State.validate(); err != nil {
			return nil, err
		}
		for _, f := range s.State.Outbox {
			if f.Snapshot.Validate() != nil || f.Snapshot.Producer != reserved.Producer {
				return nil, fmt.Errorf("invalid monitor outbox")
			}
			for _, m := range f.Messages {
				if m.Validate() != nil || m.Producer != reserved.Producer || m.Generation != reserved.Generation {
					return nil, fmt.Errorf("invalid monitor message")
				}
			}
		}
	}
	return s, nil
}
func (s *Store) Close() {
	if s == nil {
		return
	}
	if s.lease != nil {
		s.lease.Close()
	}
	if s.dir != nil {
		s.dir.Close()
	}
}
func (s *Store) save() error {
	if err := s.requireWritable(); err != nil {
		return err
	}
	if err := s.State.validate(); err != nil {
		return err
	}
	return s.dir.WriteJSON("control.json", s.State, true)
}

func (s *Store) requireWritable() error {
	if s.readOnly {
		return fmt.Errorf("monitor snapshot is read-only")
	}
	return nil
}

// Evaluate commits observations, counters, incident identities and all pending
// notification intents together. No externally visible send precedes the fsync.
func (s *Store) Evaluate(r Runtime, at time.Time, observations []Observation) error {
	if err := s.requireWritable(); err != nil {
		return err
	}
	if r.Hash() != s.State.RuntimeHash || at.IsZero() || (!s.State.LastCycle.IsZero() && !at.After(s.State.LastCycle)) {
		return fmt.Errorf("monitor policy or clock is not current")
	}
	interval, _ := time.ParseDuration(r.Policy.Interval)
	if !s.State.LastCycle.IsZero() && at.Sub(s.State.LastCycle) < interval {
		return fmt.Errorf("next monitoring sample is not due yet; wait for the configured interval")
	}
	// Work on an isolated copy: an invalid observation or failed publication
	// cannot leave in-memory state ahead of durable state.
	raw, _ := json.Marshal(s.State)
	var next State
	if err := json.Unmarshal(raw, &next); err != nil {
		return err
	}
	next.Backpressure = nil
	stale, _ := time.ParseDuration(r.Policy.StaleAfter)
	repeat, _ := time.ParseDuration(r.Policy.RepeatAfter)
	gap := !next.LastCycle.IsZero() && at.Sub(next.LastCycle) > stale
	byKey := map[string]Observation{}
	for _, obs := range observations {
		if err := obs.Validate(); err != nil {
			return err
		}
		if _, ok := byKey[obs.Key]; ok {
			return fmt.Errorf("duplicate observation")
		}
		if obs.At.After(at) || at.Sub(obs.At) > stale {
			return fmt.Errorf("observation time is outside the current cycle")
		}
		if obs.OK && obs.CPUTotal > 0 {
			before, ok := next.Baseline[obs.Key]
			if ok && !gap && before.BootID == obs.BootID && obs.CPUTotal > before.CPUTotal && obs.CPUIdle >= before.CPUIdle {
				total := obs.CPUTotal - before.CPUTotal
				idle := obs.CPUIdle - before.CPUIdle
				if idle <= total {
					if obs.Values == nil {
						obs.Values = map[string]float64{}
					}
					obs.Values["cpu_percent"] = 100 * float64(total-idle) / float64(total)
				}
			}
			next.Baseline[obs.Key] = obs
		}
		byKey[obs.Key] = obs
	}
	next.Sequence++
	next.Basis++
	if !protocol.Sequence(next.Sequence) || !protocol.Sequence(next.Basis) {
		return fmt.Errorf("monitor sequence exhausted")
	}
	f := Frame{Snapshot: protocol.Snapshot{Producer: next.Reservation.Producer, Sequence: next.Sequence, BasisRevision: next.Basis, ConfigRevision: next.RuntimeHash, EvaluatedAt: at}}
	configured := map[string]bool{}
	for _, spec := range subjects(r.Policy) {
		spec.Key = actualSubjectKey(spec.Key, next.SubjectEpochs)
		configured[spec.Key] = true
		state := next.Subjects[spec.Key]
		if state.Condition == "" {
			state.Condition = "unknown"
			state.Revision = next.Revisions[spec.Key]
		}
		if gap {
			state.Breach = 0
			state.Good = 0
		}
		obs, exists := byKey[spec.Probe]
		known := exists
		bad := false
		reason := "warming_up"
		failures, recoveries := r.Policy.FailureCount, r.Policy.RecoveryCount
		severity := "critical"
		if spec.Rule == nil {
			if exists {
				bad = !obs.OK
				reason = obs.Reason
			}
		} else {
			failures, recoveries = spec.Rule.BreachCount, spec.Rule.RecoveryCount
			severity = spec.Rule.Severity
			v, ok := obs.Values[spec.Series]
			known = exists && obs.OK && ok
			if known {
				reason = "threshold"
				if spec.Rule.Above != nil {
					if state.Incident != "" {
						bad = v > *spec.Rule.RecoverBelow
					} else {
						bad = v > *spec.Rule.Above
					}
				} else {
					if state.Incident != "" {
						bad = v < *spec.Rule.RecoverAbove
					} else {
						bad = v < *spec.Rule.Below
					}
				}
			}
		}
		kind := ""
		incident := state.Incident
		if !known {
			state.Breach = 0
			state.Good = 0
			state.Condition = "unknown"
			state.Reason = "missing_evidence"
		} else if bad {
			state.Good = 0
			state.Breach = min(state.Breach+1, failures)
			state.Reason = reason
			if state.Breach >= failures {
				state.Condition = severity
				if state.Incident == "" {
					id, err := safefs.NewID("n")
					if err != nil {
						return err
					}
					state.Incident = id
					incident = id
					state.Revision++
					next.Revisions[spec.Key] = state.Revision
					kind = "failure"
				} else if at.Sub(state.LastAlert) >= repeat {
					kind = "reminder"
				}
			} else {
				state.Condition = "unknown"
			}
		} else {
			state.Breach = 0
			state.Good = min(state.Good+1, recoveries)
			state.Reason = "ok"
			if state.Good >= recoveries {
				state.Condition = "ok"
				if state.Incident != "" {
					kind = "recovery"
					state.Incident = ""
					id, err := safefs.NewID("n")
					if err != nil {
						return err
					}
					f.Transitions = append(f.Transitions, protocol.FaultTransition{ID: id, Subject: spec.Key, FaultRevision: state.Revision, Cause: "resolved", StatusSequence: next.Sequence, BasisRevision: next.Basis, ObservedAt: at, ValidUntil: at.Add(stale)})
				}
			} else if state.Incident != "" {
				state.Condition = severity
			} else {
				state.Condition = "unknown"
			}
		}
		state.ObservedAt = at
		state.ValidUntil = at.Add(stale)
		if kind != "" {
			state.LastAlert = at
			if r.Gateway != nil {
				next.MessageSequence++
				id, err := safefs.NewID("n")
				if err != nil {
					return err
				}
				m := protocol.Message{Producer: next.Reservation.Producer, Generation: next.Reservation.Generation, Sequence: next.MessageSequence, ID: id, Subject: spec.Key, Kind: kind, Severity: severity, ObservedAt: at, Route: r.Gateway.Route, Text: fmt.Sprintf("Monitoring %s: %s (%s). Observed %s.", spec.Key, kind, state.Reason, at.Format(time.RFC3339)), Incidents: []protocol.Incident{{Subject: spec.Key, ID: incident, Revision: state.Revision}}}
				if kind != "failure" {
					m.ExpiresAt = notificationExpiry(at, stale)
				}
				if kind == "recovery" {
					m.Severity = "info"
					m.BasisRevision = next.Basis
				}
				if err = m.Validate(); err != nil {
					return err
				}
				f.Messages = append(f.Messages, m)
			}
		}
		if state.Condition == "ok" && state.Revision > 0 && kind != "recovery" {
			f.Transitions = append(f.Transitions, protocol.FaultTransition{ID: "monitor-resolve/" + protocol.Hash([]any{spec.Key, state.Revision, next.Sequence}), Subject: spec.Key, FaultRevision: state.Revision, Cause: "resolved", StatusSequence: next.Sequence, BasisRevision: next.Basis, ObservedAt: at, ValidUntil: at.Add(stale)})
		}
		next.Subjects[spec.Key] = state
		f.Snapshot.Subjects = append(f.Snapshot.Subjects, protocol.Subject{Key: spec.Key, Condition: state.Condition, Reason: state.Reason, ValidUntil: state.ValidUntil, FaultRevision: state.Revision})
	}
	for key := range next.Subjects {
		if !configured[key] {
			state := next.Subjects[key]
			if state.Condition != "retired" {
				return fmt.Errorf("removed subjects require explicit policy retirement")
			}
			f.Snapshot.Subjects = append(f.Snapshot.Subjects, protocol.Subject{Key: key, Condition: "retired", Reason: "policy_removed", ValidUntil: at.Add(stale), FaultRevision: state.Revision})
			if state.Revision > 0 {
				f.Transitions = append(f.Transitions, protocol.FaultTransition{ID: "monitor-retire/" + protocol.Hash([]any{key, state.Revision, next.Sequence}), Subject: key, FaultRevision: state.Revision, Cause: "retired", StatusSequence: next.Sequence, BasisRevision: next.Basis, ObservedAt: at, ValidUntil: at.Add(stale)})
			}
		}
	}
	if err := f.Snapshot.Validate(); err != nil {
		return err
	}
	current := f
	current.Messages = nil
	next.Current = &current
	if r.Gateway != nil {
		// Consecutive snapshots with no incident change may coalesce. A snapshot
		// supporting any message/transition remains immutable for replay.
		n := len(next.Outbox)
		if n > 0 && len(next.Outbox[n-1].Messages) == 0 {
			next.Outbox[n-1] = f
		} else {
			next.Outbox = append(next.Outbox, f)
		}
	}
	next.LastCycle = at
	if len(next.Outbox) > 256 {
		return &outboxCapacityError{candidate: next}
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		return err
	}
	// Leave room for current observations, delivery receipts and recovery state
	// even while immutable alert intents occupy the record budget.
	if len(next.Outbox) > 0 && len(encoded) > safefs.MaxRecordBytes-(2<<20) {
		return &outboxCapacityError{candidate: next}
	}
	previous := s.State
	s.State = next
	if err := s.save(); err != nil {
		s.State = previous
		return err
	}
	return nil
}

func (s *Store) syncReceipts(ctx context.Context, c client.Client, r Runtime) error {
	cursor := protocol.Cursor{Identity: r.Gateway.Identity, Producer: s.State.Reservation.Producer}
	if s.State.ReceiptCursor != nil {
		cursor = *s.State.ReceiptCursor
	}
	if cursor.Identity != r.Gateway.Identity || cursor.Producer != s.State.Reservation.Producer {
		return fmt.Errorf("monitor receipt identity changed; reconcile before continuing")
	}
	var page worker.ReceiptPage
	if _, err := c.Call(ctx, protocol.Request{Operation: "receipt.list", Producer: cursor.Producer, Cursor: &cursor, Limit: 128}, &page); err != nil {
		return err
	}
	if page.Cursor.Identity != cursor.Identity || page.Cursor.Producer != cursor.Producer || page.Cursor.Position < cursor.Position {
		return fmt.Errorf("monitor receipt cursor changed")
	}
	position := cursor.Position
	for _, receipt := range page.Receipts {
		if receipt.Position <= position || receipt.Position > page.Cursor.Position {
			return fmt.Errorf("monitor receipt order invalid")
		}
		position = receipt.Position
	}
	if position != page.Cursor.Position {
		return fmt.Errorf("monitor receipt page incomplete")
	}
	s.State.Receipts = append(s.State.Receipts, page.Receipts...)
	if len(s.State.Receipts) > 128 {
		s.State.Receipts = s.State.Receipts[len(s.State.Receipts)-128:]
	}
	s.State.ReceiptCursor = &page.Cursor
	if err := s.save(); err != nil {
		return err
	}
	_, err := c.Call(ctx, protocol.Request{Operation: "receipt.ack", Producer: cursor.Producer, Cursor: &page.Cursor}, nil)
	return err
}

func (s *Store) Flush(ctx context.Context, r Runtime) error {
	if err := s.requireWritable(); err != nil {
		return err
	}
	if r.Gateway == nil || len(s.State.Outbox) == 0 {
		return nil
	}
	if !s.State.Active {
		return fmt.Errorf("monitor notification producer is not activated")
	}
	c := client.Client{Socket: r.Gateway.Socket, Identity: r.Gateway.Identity}
	var owner protocol.OwnershipStatus
	if _, err := c.Call(ctx, protocol.Request{Version: protocol.Version, Operation: "producer.ownership", Expected: r.Gateway.Identity, Producer: s.State.Reservation.Producer, Generation: s.State.Reservation.Generation}, &owner); err != nil {
		return err
	}
	if !owner.Active || owner.State != "active" || owner.Producer != s.State.Reservation.Producer || owner.Generation != s.State.Reservation.Generation {
		return fmt.Errorf("monitor producer ownership changed")
	}
	if s.State.Current == nil {
		return fmt.Errorf("collect current monitoring evidence before delivery")
	}
	current := *s.State.Current
	stale, _ := time.ParseDuration(r.Policy.StaleAfter)
	if time.Since(current.Snapshot.EvaluatedAt) > stale {
		return fmt.Errorf("collect fresh monitoring evidence before forwarding backlog")
	}
	base := protocol.Request{Version: protocol.Version, Expected: r.Gateway.Identity, Producer: s.State.Reservation.Producer}
	var receipt json.RawMessage
	req := base
	req.Operation = "status.replace"
	req.Snapshot = &current.Snapshot
	if _, err := c.Call(ctx, req, &receipt); err != nil {
		return err
	}
	for start := 0; start < len(current.Transitions); start += 32 {
		end := min(start+32, len(current.Transitions))
		batch := protocol.TransitionBatch{Producer: base.Producer, Records: current.Transitions[start:end]}
		req = base
		req.Operation = "fault-transition.enqueue"
		req.Transitions = &batch
		if _, err := c.Call(ctx, req, &receipt); err != nil {
			return err
		}
	}
	for {
		if time.Since(current.Snapshot.EvaluatedAt) > stale {
			return fmt.Errorf("collect fresh monitoring evidence before continuing backlog delivery")
		}
		if len(s.State.Outbox) == 0 {
			if !s.State.NeedsCatchup {
				break
			}
			if err := s.queueCatchup(r, current.Snapshot); err != nil {
				return err
			}
		}
		f := s.State.Outbox[0]
		if current.Snapshot.EvaluatedAt.Sub(f.Snapshot.EvaluatedAt) > stale {
			s.State.NeedsCatchup = true
		}
		for _, m := range f.Messages {
			if !m.ExpiresAt.IsZero() && !m.ExpiresAt.After(current.Snapshot.EvaluatedAt) {
				s.State.NeedsCatchup = true
			}
			req = base
			req.Operation = "message.enqueue"
			req.Message = &m
			if _, err := c.Call(ctx, req, &receipt); err != nil {
				return err
			}
		}
		// A crash before this durable removal replays byte-identical requests.
		s.State.Outbox = s.State.Outbox[1:]
		for _, subject := range f.Snapshot.Subjects {
			if subject.Condition == "retired" {
				if state, ok := s.State.Subjects[subject.Key]; ok && state.Condition == "retired" {
					delete(s.State.Subjects, subject.Key)
				}
			}
		}
		if err := s.save(); err != nil {
			return err
		}
	}
	return s.syncReceipts(ctx, c, r)
}

type Status struct {
	PendingBatches int                     `json:"pending_batches"`
	State          State                   `json:"state"`
	Stale          bool                    `json:"stale"`
	Subjects       map[string]SubjectState `json:"subjects"`
}

func (s *Store) Status(at time.Time) Status {
	out := Status{State: s.State, Stale: s.State.LastCycle.IsZero(), PendingBatches: len(s.State.Outbox), Subjects: map[string]SubjectState{}}
	for key, v := range s.State.Subjects {
		if !v.ValidUntil.After(at) {
			v.Condition = "unknown"
			v.Reason = "stale"
			out.Stale = true
		}
		out.Subjects[key] = v
	}
	out.State.Outbox = nil
	out.State.Baseline = nil
	out.State.Subjects = nil
	return out
}

func SetActive(path string, r Runtime, active bool) error {
	s, err := Open(path, false, r)
	if err != nil {
		return err
	}
	defer s.Close()
	s.State.Active = active
	return s.save()
}

func (s *Store) Qualify(r Runtime, at time.Time) error {
	if err := s.requireWritable(); err != nil {
		return err
	}
	if s.State.LastCycle.IsZero() {
		return fmt.Errorf("run an actual monitoring cycle before qualification")
	}
	for _, spec := range subjects(r.Policy) {
		v, ok := s.State.Subjects[actualSubjectKey(spec.Key, s.State.SubjectEpochs)]
		eligible := v.Condition != "unknown"
		if s.State.Backpressure != nil && v.Condition == "unknown" {
			eligible = s.State.Backpressure.Eligible[actualSubjectKey(spec.Key, s.State.SubjectEpochs)].After(at)
		}
		if !ok || !eligible || v.Condition == "retired" || !v.ValidUntil.After(at) {
			return fmt.Errorf("collect current evidence for every configured monitor subject before qualification")
		}
	}
	for key, v := range s.Status(at).Subjects {
		if s.State.Subjects[key].Condition == "retired" {
			continue
		}
		if v.Condition == "unknown" && (s.State.Backpressure == nil || !s.State.Backpressure.Eligible[key].After(at)) {
			return fmt.Errorf("all probes need current evidence before qualification")
		}
	}
	s.State.QualifiedHash = r.Hash()
	return s.save()
}

func sortedStateKeys(m map[string]SubjectState) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
