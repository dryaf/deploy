package monitor

import (
	"context"
	"fmt"
	"github.com/dryaf/deploy/internal/notification/protocol"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLostAuthorityNeverInitializesExistingMonitor(t *testing.T) {
	for _, name := range []string{"control.json", "reservation.json", "lease", "initialization.json"} {
		t.Run(name, func(t *testing.T) {
			r := fixtureRuntime(t)
			path := filepath.Join(t.TempDir(), "state")
			reserved, err := Reserve(path)
			if err != nil {
				t.Fatal(err)
			}
			if err = Initialize(path, r, reserved); err != nil {
				t.Fatal(err)
			}
			if err = os.Remove(filepath.Join(path, name)); err != nil {
				t.Fatal(err)
			}
			if s, e := Open(path, false, r); e == nil {
				s.Close()
				t.Fatal("opened after authority loss")
			}
			if s, e := Open(path, true, r); e == nil {
				s.Close()
				t.Fatal("reset existing state")
			}
			if e := Initialize(path, r, reserved); e == nil {
				t.Fatal("reinitialized damaged authority")
			}
			if _, e := os.Stat(filepath.Join(path, name)); !os.IsNotExist(e) {
				t.Fatal("recreated lost authority", e)
			}
		})
	}
}

func TestPolicyChangeRetiresOldIncidentWithoutFalseRecovery(t *testing.T) {
	r := fixtureRuntime(t)
	yes := true
	r.Policy.Notifications.Enabled = &yes
	r.Gateway = &Gateway{Root: "/private/gateway", Socket: "/private/gateway/api.sock", ManifestHash: r.HelperSHA256, Route: r.Policy.Notifications.Route, Identity: protocol.Identity{Worker: "gateway", Recovery: "original"}}
	path := filepath.Join(t.TempDir(), "state")
	s, err := Open(path, true, r)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Add(-time.Hour)
	for i := 0; i < 3; i++ {
		at = at.Add(time.Minute)
		if err = s.Evaluate(r, at, []Observation{fixtureObs(at, true, 100)}); err != nil {
			t.Fatal(err)
		}
	}
	incident := s.State.Subjects["probe/site/latency_ms"].Incident
	reservation := s.State.Reservation
	s.Close()
	next := r
	p := r.Policy.Probes["site"]
	p.URL = "https://replacement.test/health"
	next.Policy.Probes = maps.Clone(r.Policy.Probes)
	next.Policy.Probes["site"] = p
	if err = Update(context.Background(), path, r, next, at.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path, false, next)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.State.Reservation != reservation || s.State.Subjects["probe/site/latency_ms"].Condition != "retired" || s.State.Subjects["probe/site/latency_ms"].Incident != incident {
		t.Fatal("lost incident ownership")
	}
	if s.State.SubjectEpochs["probe/site/latency_ms"] == "" {
		t.Fatal("new endpoint reused old subject identity")
	}
	if err = s.Qualify(next, at.Add(2*time.Second)); err == nil {
		t.Fatal("qualified replacement without observations")
	}
	for i := 0; i < 2; i++ {
		at = at.Add(time.Minute)
		if err = s.Evaluate(next, at, []Observation{fixtureObs(at, true, 1)}); err != nil {
			t.Fatal(err)
		}
	}
	newKey := actualSubjectKey("probe/site/latency_ms", s.State.SubjectEpochs)
	if s.State.Subjects[newKey].Condition != "ok" || s.State.Subjects[newKey].Incident != "" {
		t.Fatal("replacement inherited incident")
	}
}

func TestHistoryPagePressureEvictsSamplesAndPreservesControl(t *testing.T) {
	r := fixtureRuntime(t)
	s, err := Open(filepath.Join(t.TempDir(), "state"), true, r)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	before := protocol.Hash(s.State)
	p := r.Policy.History
	p.MinFreeBytes = 1
	p.MaxSamples = 100000
	h, err := s.OpenHistory(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	var pages int
	if err = h.db.QueryRow("PRAGMA page_count").Scan(&pages); err != nil {
		t.Fatal(err)
	}
	if _, err = h.db.Exec(fmt.Sprintf("PRAGMA max_page_count=%d", pages+4)); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC()
	for i := 0; i < 100; i++ {
		at = at.Add(time.Second)
		o := fixtureObs(at, true, 100)
		o.ConfigRevision = r.Hash()
		if err = h.Append(context.Background(), at, []Observation{o}); err != nil {
			t.Fatal(err)
		}
	}
	samples, err := h.Query(context.Background(), "", time.Time{}, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) == 0 || len(samples) >= 100 {
		t.Fatal("did not bound samples under page pressure", len(samples))
	}
	if protocol.Hash(s.State) != before {
		t.Fatal("history pressure changed control state")
	}
	if samples[0].ConfigRevision != r.Hash() {
		t.Fatal("sample lost config revision")
	}
}
