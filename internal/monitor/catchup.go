package monitor

import (
	"fmt"
	"time"

	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/safefs"
)

func (s *Store) queueCatchup(r Runtime, snapshot protocol.Snapshot) error {
	counts := map[string]int{}
	for _, subject := range snapshot.Subjects {
		counts[subject.Condition]++
	}
	id, err := safefs.NewID("n")
	if err != nil {
		return err
	}
	stale, _ := time.ParseDuration(r.Policy.StaleAfter)
	if !notificationExpiry(snapshot.EvaluatedAt, stale).After(time.Now()) {
		return fmt.Errorf("collect fresh monitoring evidence before queuing a catch-up report")
	}
	m := protocol.Message{Producer: s.State.Reservation.Producer, Generation: s.State.Reservation.Generation, Sequence: s.State.MessageSequence + 1, ID: id, Subject: "monitor", Kind: "report", Severity: "info", ObservedAt: snapshot.EvaluatedAt, ExpiresAt: notificationExpiry(snapshot.EvaluatedAt, stale), Route: r.Gateway.Route, ReportKey: "monitor-current", ReportType: "monitor-current", ReportRevision: snapshot.BasisRevision, BasisRevision: snapshot.BasisRevision, Text: fmt.Sprintf("Current monitoring after delivery backlog: %d healthy, %d warning, %d critical, %d unknown, %d retired. Evaluated %s.", counts["ok"], counts["warning"], counts["critical"], counts["unknown"], counts["retired"], snapshot.EvaluatedAt.Format(time.RFC3339))}
	if counts["critical"] > 0 {
		m.Severity = "critical"
	} else if counts["warning"] > 0 || counts["unknown"] > 0 {
		m.Severity = "warning"
	}
	if err = m.Validate(); err != nil {
		return err
	}
	s.State.MessageSequence++
	s.State.NeedsCatchup = false
	s.State.Outbox = append(s.State.Outbox, Frame{Snapshot: snapshot, Messages: []protocol.Message{m}})
	return s.save()
}
