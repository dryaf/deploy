package monitor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/notification/worker"
)

func TestOfflineBacklogPublishesFreshStatusAndCurrentSummary(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	path := filepath.Join(t.TempDir(), "monitor")
	reservation, err := Reserve(path)
	if err != nil {
		t.Fatal(err)
	}
	gd := t.TempDir()
	os.Chmod(gd, 0700)
	c := worker.Config{Producers: []worker.Enrollment{{Producer: reservation.Producer, Required: true, Routes: []string{"alerts"}, MaxSilenceSeconds: 180, MaxEvidenceSeconds: 86400, MaxMessages: 100, PolicyHealth: true}}, Routes: map[string]worker.Route{"alerts": {Revision: "one", Primary: "signal"}}, MaxMessages: 200, MaxPayloadBytes: 1 << 20, MaxDatabaseBytes: 16 << 20}
	g, err := worker.Open(gd, c, true)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	if err = g.Stage(reservation.Producer, reservation.Generation); err != nil {
		t.Fatal(err)
	}
	if err = g.Activate(reservation.Producer, reservation.Generation); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(gd, "api.sock")
	done := make(chan error, 1)
	go func() { done <- g.Serve(ctx, socket) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(time.Second)
	for {
		if _, err = os.Stat(socket); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("socket not ready")
		}
		time.Sleep(time.Millisecond)
	}
	r := fixtureRuntime(t)
	yes := true
	r.Policy.Notifications.Enabled = &yes
	r.Gateway = &Gateway{Root: gd, Socket: socket, Identity: g.Identity(), ManifestHash: strings.Repeat("a", 64), Route: "alerts"}
	if err = Initialize(path, r, reservation); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path, false, r)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.State.Active = true
	s.State.QualifiedHash = r.Hash()
	at := time.Now().UTC().Add(-10 * time.Minute)
	for i := 0; i < 3; i++ {
		at = at.Add(5 * time.Second)
		if err = s.Evaluate(r, at, []Observation{fixtureObs(at, false, 0)}); err != nil {
			t.Fatal(err)
		}
	}
	id := s.State.Outbox[len(s.State.Outbox)-1].Messages[0].ID
	for i := 0; i < 2; i++ {
		at = time.Now().UTC().Add(time.Duration(i-2) * 5 * time.Second)
		if err = s.Evaluate(r, at, []Observation{fixtureObs(at, true, 70)}); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.Flush(ctx, r); err != nil {
		t.Fatal(err)
	}
	if len(s.State.Outbox) != 0 || s.State.NeedsCatchup || s.State.MessageSequence != 3 {
		t.Fatal("backlog did not settle with one current summary", s.State.MessageSequence)
	}
	if _, err = g.Get(ctx, reservation.Producer, id); err != nil {
		t.Fatal("historical event identity lost", err)
	}
	h, err := g.Health(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if h.Condition != "ok" {
		t.Fatal("old backlog replaced current health", h.Condition)
	}
}
