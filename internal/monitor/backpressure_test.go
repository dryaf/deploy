package monitor

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/notification/worker"
)

type monitorTestTransport func(*http.Request) (*http.Response, error)

func (f monitorTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func backpressureRuntime(t *testing.T) Runtime {
	t.Helper()
	r := fixtureRuntime(t)
	yes := true
	r.Policy.Notifications.Enabled = &yes
	r.Policy.FailureCount, r.Policy.RecoveryCount = 1, 1
	r.Policy.RepeatAfter = "1s"
	p := r.Policy.Probes["site"]
	p.Thresholds = nil
	r.Policy.Probes["site"] = p
	r.Gateway = &Gateway{Root: "/private/gateway", Socket: "/private/gateway/api.sock", Identity: protocol.Identity{Worker: "gateway", Recovery: "original"}, ManifestHash: strings.Repeat("a", 64), Route: "alerts"}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	return r
}

func monitorGatewayFixture(t *testing.T, path string, r Runtime) (*worker.Store, Runtime) {
	t.Helper()
	reserved, err := Reserve(path)
	if err != nil {
		t.Fatal(err)
	}
	gd := t.TempDir()
	if err = os.Chmod(gd, 0700); err != nil {
		t.Fatal(err)
	}
	g, err := worker.Open(gd, worker.Config{Producers: []worker.Enrollment{{Producer: reserved.Producer, Routes: []string{"alerts"}, MaxSilenceSeconds: 180, MaxEvidenceSeconds: 86400, MaxMessages: 1000, PolicyHealth: true}}, Routes: map[string]worker.Route{"alerts": {Revision: "one", Primary: "signal"}}, MaxMessages: 1000, MaxPayloadBytes: 8 << 20, MaxDatabaseBytes: 32 << 20}, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { g.Close() })
	if err = g.Stage(reserved.Producer, reserved.Generation); err != nil {
		t.Fatal(err)
	}
	if err = g.Activate(reserved.Producer, reserved.Generation); err != nil {
		t.Fatal(err)
	}
	r.Gateway = &Gateway{Root: gd, Socket: filepath.Join(gd, "api.sock"), Identity: g.Identity(), ManifestHash: strings.Repeat("a", 64), Route: "alerts"}
	if err = Initialize(path, r, reserved); err != nil {
		t.Fatal(err)
	}
	return g, r
}

func startMonitorGateway(t *testing.T, g *worker.Store, socket string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- g.Serve(ctx, socket) }()
	t.Cleanup(func() { cancel(); <-done })
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(socket); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("gateway socket not ready")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestSaturatedOutboxRecoversAfterStaleGatewayOutageWithoutChangingIntents(t *testing.T) {
	for _, active := range []bool{false, true} {
		t.Run(fmt.Sprint("active=", active), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "monitor")
			g, r := monitorGatewayFixture(t, path, backpressureRuntime(t))
			s, err := Open(path, false, r)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC().Add(-15 * time.Second)
			at := now.Add(-11*time.Minute - 256*5*time.Second)
			for i := 0; i < 256; i++ {
				if err = s.Evaluate(r, at, []Observation{fixtureObs(at, false, 0)}); err != nil {
					t.Fatal(i, err)
				}
				at = at.Add(5 * time.Second)
			}
			if len(s.State.Outbox) != 256 {
				t.Fatal("fixture did not saturate")
			}
			original := s.State.Outbox
			hash := protocol.Hash(original)
			incident := s.State.Subjects["probe/site"].Incident
			s.State.Active = active
			if active {
				s.State.QualifiedHash = r.Hash()
			}
			if err = s.save(); err != nil {
				t.Fatal(err)
			}
			s.Close()
			collector := Collector{Now: func() time.Time { return now }, HTTP: &http.Client{Transport: monitorTestTransport(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
			})}}
			if err = Cycle(context.Background(), path, r, collector); err != nil {
				t.Fatal("capacity prevented collecting a fresh delivery barrier", err)
			}
			s, err = Open(path, false, r)
			if err != nil {
				t.Fatal(err)
			}
			if s.State.Backpressure == nil || protocol.Hash(s.State.Outbox) != hash || s.State.MessageSequence != 256 || s.State.Subjects["probe/site"].Incident != incident || s.State.Subjects["probe/site"].Condition != "unknown" {
				t.Fatal("backpressure changed queued identity, cleared a fault or claimed health")
			}
			if err = s.Qualify(r, now); err != nil {
				t.Fatal("actual debounced observations cannot qualify a paused full queue", err)
			}
			if err = s.Qualify(r, now.Add(4*time.Minute)); err == nil {
				t.Fatal("stale backpressure observations qualified")
			}
			s.State.Active = true // The paused case explicitly activates after qualification.
			if err = s.save(); err != nil {
				t.Fatal(err)
			}
			s.Close()
			startMonitorGateway(t, g, r.Gateway.Socket)
			now = now.Add(5 * time.Second)
			if err = Cycle(context.Background(), path, r, collector); err != nil {
				t.Fatal(err)
			}
			s, err = Open(path, false, r)
			if err != nil {
				t.Fatal(err)
			}
			if len(s.State.Outbox) != 0 || s.State.MessageSequence != 257 || s.State.Subjects["probe/site"].Incident != incident {
				t.Fatal("backlog did not drain with one unknown-health catch-up and retained incident", s.State.MessageSequence, s.State.DeliveryError)
			}
			for _, frame := range original {
				for _, message := range frame.Messages {
					job, e := g.Get(context.Background(), message.Producer, message.ID)
					if e != nil || protocol.Hash(job.Message) != protocol.Hash(message) {
						t.Fatal("immutable queued event was lost or edited", e)
					}
				}
			}
			s.Close()
			now = now.Add(5 * time.Second)
			if err = Cycle(context.Background(), path, r, collector); err != nil {
				t.Fatal(err)
			}
			s, err = Open(path, false, r)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if s.State.Backpressure != nil || s.State.Subjects["probe/site"].Incident != "" || s.State.MessageSequence != 258 || s.State.DeliveryError != "" {
				t.Fatal("normal current recovery did not resume after draining")
			}
		})
	}
}

func TestGuardedMonitorMessagesRespectFiveMinuteHorizonWithLongerStatusFreshness(t *testing.T) {
	path := filepath.Join(t.TempDir(), "monitor")
	r := backpressureRuntime(t)
	r.Policy.StaleAfter = "6m"
	g, r := monitorGatewayFixture(t, path, r)
	s, err := Open(path, false, r)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	at := time.Now().UTC().Add(-10 * time.Second)
	if err = s.Evaluate(r, at, []Observation{fixtureObs(at, false, 0)}); err != nil {
		t.Fatal(err)
	}
	at = at.Add(5 * time.Second)
	if err = s.Evaluate(r, at, []Observation{fixtureObs(at, true, 0)}); err != nil {
		t.Fatal(err)
	}
	if err = s.queueCatchup(r, s.State.Current.Snapshot); err != nil {
		t.Fatal(err)
	}
	guarded := 0
	for _, frame := range s.State.Outbox {
		for _, message := range frame.Messages {
			if protocol.Guarded(message.Kind) {
				guarded++
				if message.ExpiresAt.Sub(message.ObservedAt) != 5*time.Minute {
					t.Fatal("wrong guarded expiry")
				}
			}
			if _, err = g.Enqueue(context.Background(), message); err != nil {
				t.Fatal("valid monitor policy generated an unenqueueable message", err)
			}
		}
	}
	if guarded != 2 || s.State.Current.Snapshot.Subjects[0].ValidUntil.Sub(at) != 6*time.Minute {
		t.Fatal("status freshness was changed or recovery/report coverage missing")
	}
}

func TestExpiredRecoveryStillQueuesCurrentCatchupWithinLongerFreshnessWindow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "monitor")
	r := backpressureRuntime(t)
	r.Policy.StaleAfter = "6m"
	g, r := monitorGatewayFixture(t, path, r)
	startMonitorGateway(t, g, r.Gateway.Socket)
	s, err := Open(path, false, r)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.State.Active, s.State.QualifiedHash = true, r.Hash()
	now := time.Now().UTC()
	at := now.Add(-5*time.Minute - 30*time.Second)
	if err = s.Evaluate(r, at, []Observation{fixtureObs(at, false, 0)}); err != nil {
		t.Fatal(err)
	}
	at = at.Add(5 * time.Second)
	if err = s.Evaluate(r, at, []Observation{fixtureObs(at, true, 0)}); err != nil {
		t.Fatal(err)
	}
	if err = s.Evaluate(r, now, []Observation{fixtureObs(now, true, 0)}); err != nil {
		t.Fatal(err)
	}
	if err = s.Flush(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	if s.State.MessageSequence != 3 || len(s.State.Outbox) != 0 || s.State.NeedsCatchup {
		t.Fatal("expired recovery silently lost the current catch-up", s.State.MessageSequence)
	}
}

func TestBackpressureCannotQualifyMissingObservations(t *testing.T) {
	r := backpressureRuntime(t)
	s, err := Open(filepath.Join(t.TempDir(), "monitor"), true, r)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	at := time.Now().UTC()
	if err = s.Evaluate(r, at, []Observation{fixtureObs(at, false, 0)}); err != nil {
		t.Fatal(err)
	}
	at = at.Add(5 * time.Second)
	if err = s.Evaluate(r, at, nil); err != nil {
		t.Fatal(err)
	}
	if err = s.recordBackpressure(s.State); err == nil {
		t.Fatal("accepted an observation that did not advance")
	}
	// Capture a candidate without committing it, as the capacity branch does.
	next := s.State
	next.Sequence++
	next.Basis++
	next.LastCycle = at.Add(5 * time.Second)
	frame := *next.Current
	frame.Snapshot.Sequence, frame.Snapshot.BasisRevision = next.Sequence, next.Basis
	frame.Snapshot.EvaluatedAt = next.LastCycle
	next.Current = &frame
	if err = s.recordBackpressure(next); err != nil {
		t.Fatal(err)
	}
	if err = s.Qualify(r, next.LastCycle); err == nil {
		t.Fatal("missing observations became qualification evidence under backpressure")
	}
}

func TestBackpressureReservesRecordSpaceForFreshEvidence(t *testing.T) {
	r := backpressureRuntime(t)
	path := filepath.Join(t.TempDir(), "monitor")
	s, err := Open(path, true, r)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Add(-5 * time.Second)
	if err = s.Evaluate(r, at, []Observation{fixtureObs(at, false, 0)}); err != nil {
		t.Fatal(err)
	}
	template := s.State.Outbox[0]
	message := template.Messages[0]
	s.State.Outbox = nil
	for i := 0; i < 460; i++ {
		if i%128 == 0 {
			s.State.Outbox = append(s.State.Outbox, Frame{Snapshot: template.Snapshot})
		}
		m := message
		m.Sequence, m.ID, m.Text = uint64(i+1), fmt.Sprintf("retained-%d", i), strings.Repeat("😀", protocol.MaxText)
		last := len(s.State.Outbox) - 1
		s.State.Outbox[last].Messages = append(s.State.Outbox[last].Messages, m)
	}
	s.State.MessageSequence = 460
	if err = s.save(); err != nil {
		t.Fatal(err)
	}
	hash := protocol.Hash(s.State.Outbox)
	s.Close()
	collector := Collector{HTTP: &http.Client{Transport: monitorTestTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 503, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
	})}}
	if err = Cycle(context.Background(), path, r, collector); err != nil {
		t.Fatal("record budget prevented preserving current observations", err)
	}
	s, err = Open(path, false, r)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.State.Backpressure == nil || s.State.MessageSequence != 460 || protocol.Hash(s.State.Outbox) != hash {
		t.Fatal("byte-budget backpressure lost immutable intent")
	}
	if err = s.Qualify(r, time.Now().UTC()); err != nil {
		t.Fatal("actual known-failure observations could not qualify the pending backlog", err)
	}
}
