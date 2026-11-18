package monitor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/notification/protocol"
)

func fixtureRuntime(t *testing.T) Runtime {
	t.Helper()
	no := false
	above, recover := 90.0, 80.0
	p := config.MonitorDeclaration{Interval: "5s", Timeout: "1s", StaleAfter: "3m", Local: &no, Notifications: config.MonitorNotifications{Enabled: &no}, Probes: map[string]config.MonitorProbe{"site": {Kind: "http", URL: "https://example.test/health", Thresholds: map[string]config.MonitorThreshold{"latency_ms": {Above: &above, RecoverBelow: &recover}}}}}
	if err := config.NormalizeMonitor(&p); err != nil {
		t.Fatal(err)
	}
	r := Runtime{Version: Version, Policy: p, HelperSHA256: strings.Repeat("a", 64)}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	return r
}
func fixtureObs(at time.Time, ok bool, latency float64) Observation {
	return Observation{Key: "probe/site", At: at, OK: ok, Reason: map[bool]string{true: "ok", false: "http_status"}[ok], Values: map[string]float64{"latency_ms": latency}}
}

func TestDurableDebounceHysteresisAndIndependentRecovery(t *testing.T) {
	r := fixtureRuntime(t)
	yes := true
	r.Policy.Notifications.Enabled = &yes
	r.Gateway = &Gateway{Root: "/private/gateway", Socket: "/private/gateway/api.sock", ManifestHash: strings.Repeat("a", 64), Route: r.Policy.Notifications.Route, Identity: protocol.Identity{Worker: "gateway", Recovery: "original"}}
	dir := filepath.Join(t.TempDir(), "state")
	s, err := Open(dir, true, r)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	cycle := func(ok bool, v float64) {
		t.Helper()
		at = at.Add(time.Minute)
		if err := s.Evaluate(r, at, []Observation{fixtureObs(at, ok, v)}); err != nil {
			t.Fatal(err)
		}
	}
	cycle(true, 100)
	cycle(true, 100)
	if s.State.Subjects["probe/site/latency_ms"].Incident != "" {
		t.Fatal("alert before breach count")
	}
	cycle(true, 100)
	incident := s.State.Subjects["probe/site/latency_ms"].Incident
	if incident == "" {
		t.Fatal("no threshold incident")
	}
	reservation := s.State.Reservation
	before, _ := json.Marshal(s.State.Outbox)
	s.Close()
	s, err = Open(dir, false, r)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	after, _ := json.Marshal(s.State.Outbox)
	if string(before) != string(after) || s.State.Reservation != reservation {
		t.Fatal("restart changed durable intent or identity")
	}
	cycle(true, 85)
	if s.State.Subjects["probe/site/latency_ms"].Incident != incident {
		t.Fatal("hysteresis cleared incident")
	}
	cycle(false, 0)
	cycle(false, 0)
	cycle(false, 0)
	availability := s.State.Subjects["probe/site"].Incident
	if availability == "" || s.State.Subjects["probe/site/latency_ms"].Incident != incident {
		t.Fatal("missing evidence cleared unrelated threshold incident")
	}
	cycle(true, 70)
	cycle(true, 70)
	if s.State.Subjects["probe/site/latency_ms"].Incident != "" || s.State.Subjects["probe/site"].Incident != "" {
		t.Fatal("recovery count not applied")
	}
	var failures, recoveries int
	for _, frame := range s.State.Outbox {
		if err := frame.Snapshot.Validate(); err != nil {
			t.Fatal(err)
		}
		for _, m := range frame.Messages {
			if err := m.Validate(); err != nil {
				t.Fatal(err)
			}
			switch m.Kind {
			case "failure":
				failures++
			case "recovery":
				recoveries++
			}
		}
	}
	if failures != 2 || recoveries != 2 {
		t.Fatalf("failure=%d recovery=%d", failures, recoveries)
	}
	if _, err := Open(dir, true, r); err == nil {
		t.Fatal("reinitialized existing state")
	}
}

func TestGapResetsCountersAndMissingNeverRecovers(t *testing.T) {
	r := fixtureRuntime(t)
	s, err := Open(filepath.Join(t.TempDir(), "state"), true, r)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	at := time.Now().UTC()
	for i := 0; i < 2; i++ {
		at = at.Add(time.Minute)
		if err = s.Evaluate(r, at, []Observation{fixtureObs(at, false, 0)}); err != nil {
			t.Fatal(err)
		}
	}
	at = at.Add(time.Hour)
	if err = s.Evaluate(r, at, []Observation{fixtureObs(at, false, 0)}); err != nil {
		t.Fatal(err)
	}
	if s.State.Subjects["probe/site"].Incident != "" {
		t.Fatal("gap counted as consecutive evidence")
	}
	for i := 0; i < 2; i++ {
		at = at.Add(time.Minute)
		if err = s.Evaluate(r, at, []Observation{fixtureObs(at, false, 0)}); err != nil {
			t.Fatal(err)
		}
	}
	incident := s.State.Subjects["probe/site"].Incident
	at = at.Add(time.Minute)
	if err = s.Evaluate(r, at, nil); err != nil {
		t.Fatal(err)
	}
	if incident == "" || s.State.Subjects["probe/site"].Incident != incident || s.State.Subjects["probe/site"].Condition != "unknown" {
		t.Fatal("missing observation manufactured recovery")
	}
	if !s.Status(at.Add(time.Hour)).Stale {
		t.Fatal("old samples appear fresh")
	}
	if err = s.Qualify(r, at); err == nil {
		t.Fatal("qualified unknown probe")
	}
}

func TestInvalidCycleIsAtomicAndPolicyCannotDrift(t *testing.T) {
	r := fixtureRuntime(t)
	dir := filepath.Join(t.TempDir(), "state")
	s, err := Open(dir, true, r)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC()
	before, _ := json.Marshal(s.State)
	o := fixtureObs(at, true, 1)
	if err = s.Evaluate(r, at, []Observation{o, o}); err == nil {
		t.Fatal("duplicate observations accepted")
	}
	after, _ := json.Marshal(s.State)
	if string(before) != string(after) {
		t.Fatal("failed evaluation changed state")
	}
	s.Close()
	r.Policy.Interval = "2m"
	if s, err = Open(dir, false, r); err == nil {
		s.Close()
		t.Fatal("silently adopted changed policy")
	}
	if err = os.Remove(filepath.Join(dir, "control.json")); err != nil {
		t.Fatal(err)
	}
	if s, err = Open(dir, true, r); err == nil {
		s.Close()
		t.Fatal("reset partial installation")
	}
}

func TestHTTPPrivateHeadersNoRedirectOrPayloadLeak(t *testing.T) {
	var leaked bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked = true }))
	defer other.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer private" {
			t.Error("private header absent")
		}
		http.Redirect(w, r, other.URL+"/secret", 302)
	}))
	defer server.Close()
	file := filepath.Join(t.TempDir(), "headers")
	if err := os.WriteFile(file, []byte(`{"Authorization":"Bearer private"}`), 0600); err != nil {
		t.Fatal(err)
	}
	c := Collector{Now: time.Now}
	o := c.http(context.Background(), "probe/site", config.MonitorProbe{URL: server.URL + "?token=private", Method: "GET", StatusMin: 200, StatusMax: 299, HeadersFile: file})
	if o.OK || o.Reason != "http_status" || leaked {
		t.Fatalf("unsafe redirect observation: %+v", o)
	}
	raw, _ := json.Marshal(o)
	if strings.Contains(string(raw), "private") || strings.Contains(string(raw), server.URL) {
		t.Fatal("private material in observation")
	}
}

func TestSQLiteObservationDoesNotModifyApplicationFiles(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "app.sqlite")
	if err := os.WriteFile(db, []byte("database bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(db+"-wal", []byte("wal"), 0600); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(db)
	walBefore, _ := os.ReadFile(db + "-wal")
	values, err := fileValues(db, true, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if values["wal_bytes"] != 3 {
		t.Fatal(values)
	}
	after, _ := os.ReadFile(db)
	walAfter, _ := os.ReadFile(db + "-wal")
	if string(before) != string(after) || string(walBefore) != string(walAfter) {
		t.Fatal("modified application database")
	}
	link := filepath.Join(dir, "link")
	if err = os.Symlink(db, link); err != nil {
		t.Fatal(err)
	}
	if _, err = fileValues(link, true, time.Now()); err == nil {
		t.Fatal("followed application symlink")
	}
}

func TestHistoryRetentionAndCapacityIndependentOfControl(t *testing.T) {
	r := fixtureRuntime(t)
	s, err := Open(filepath.Join(t.TempDir(), "state"), true, r)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p := r.Policy.History
	p.MaxSamples = 100
	p.MinFreeBytes = 1
	h, err := s.OpenHistory(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	at := time.Now().UTC()
	for i := 0; i < 105; i++ {
		at = at.Add(time.Minute)
		if err = h.Append(context.Background(), at, []Observation{fixtureObs(at, true, 1)}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := h.Query(context.Background(), "probe/site", time.Time{}, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 100 {
		t.Fatalf("retained %d", len(got))
	}
	reservation := s.State.Reservation
	h.policy.MinFreeBytes = 1 << 62
	if err = h.Append(context.Background(), at, []Observation{fixtureObs(at, true, 1)}); err == nil {
		t.Fatal("ignored storage reserve")
	}
	if s.State.Reservation != reservation {
		t.Fatal("history failure changed producer identity")
	}
}

func TestAgentRejectsPolicyMismatchAndArbitraryCommands(t *testing.T) {
	p := AgentPolicy{Version: Version, Target: "app", Probes: map[string]config.MonitorProbe{}}
	file := filepath.Join(t.TempDir(), "agent.json")
	raw, _ := json.Marshal(p)
	if err := os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSH_ORIGINAL_COMMAND", "rm -rf /")
	if err := ServeAgent(context.Background(), file, strings.NewReader(`{}`), os.Stderr); err == nil {
		t.Fatal("accepted arbitrary command")
	}
	t.Setenv("SSH_ORIGINAL_COMMAND", "collect")
	req := AgentRequest{Version: Version, PolicyHash: strings.Repeat("a", 64), Nonce: "n-" + strings.Repeat("1", 32)}
	body, _ := json.Marshal(req)
	if err := ServeAgent(context.Background(), file, strings.NewReader(string(body)), os.Stderr); err == nil {
		t.Fatal("accepted changed policy")
	}
}
