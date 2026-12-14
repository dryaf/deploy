//go:build linux && monitorintegration

package monitor

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/notification/worker"
	"github.com/dryaf/deploy/internal/testutil"
)

// Actual HTTP observations and elapsed sampling intervals fill the production
// queue. The gateway is unavailable until saturation; no queue or clock is seeded.
// Only enrollment/admission is synthetic, in this explicitly owned guest (V+F).
func TestMonitorVMActualBackpressure(t *testing.T) {
	r := vmMonitorRuntime(t)
	var healthy atomic.Bool
	healthy.Store(true)
	var requests atomic.Int64
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if !healthy.Load() {
			w.WriteHeader(503)
		}
	}))
	defer endpoint.Close()
	r.Policy.HostThresholds = map[string]config.MonitorThreshold{}
	r.Policy.Interval, r.Policy.Timeout, r.Policy.StaleAfter, r.Policy.RepeatAfter = "5s", "2s", "30m", "1s"
	r.Policy.FailureCount, r.Policy.RecoveryCount = 1, 2
	r.Policy.Concurrency = 8
	r.Policy.Probes = map[string]config.MonitorProbe{}
	for i := 0; i < 64; i++ {
		r.Policy.Probes[fmt.Sprintf("backpressure-subject-%02d", i)] = config.MonitorProbe{Kind: "http", URL: endpoint.URL}
	}
	yes := true
	r.Policy.Notifications.Enabled = &yes
	testutil.Must(t, config.NormalizeMonitor(&r.Policy))
	root := "/home/podman/deploy-monitor-vm-backpressure"
	testutil.Must(t, os.Mkdir(root, 0700))
	path := filepath.Join(root, "monitor")
	reservation, err := Reserve(path)
	testutil.Must(t, err)
	gatewayPath := filepath.Join(root, "gateway")
	testutil.Must(t, os.Mkdir(gatewayPath, 0700))
	g, err := worker.Open(gatewayPath, worker.Config{Producers: []worker.Enrollment{{Producer: reservation.Producer, Routes: []string{"alerts"}, MaxSilenceSeconds: 1800, MaxEvidenceSeconds: 86400, MaxMessages: 10000, PolicyHealth: true}}, Routes: map[string]worker.Route{"alerts": {Revision: "one", Primary: "telegram"}}, MaxMessages: 10000, MaxPayloadBytes: 64 << 20, MaxDatabaseBytes: 256 << 20}, true)
	testutil.Must(t, err)
	t.Cleanup(func() { g.Close() })
	testutil.Must(t, g.Stage(reservation.Producer, reservation.Generation))
	testutil.Must(t, g.Activate(reservation.Producer, reservation.Generation))
	r.Gateway = &Gateway{Root: gatewayPath, Socket: filepath.Join(gatewayPath, "api.sock"), Identity: g.Identity(), ManifestHash: strings.Repeat("a", 64), Route: "alerts"}
	testutil.Must(t, r.Validate())
	testutil.Must(t, Initialize(path, r, reservation))
	sample := func() State {
		t.Helper()
		time.Sleep(5100 * time.Millisecond)
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		testutil.Must(t, Cycle(ctx, path, r, Collector{}))
		s, err := Open(path, false, r)
		testutil.Must(t, err)
		defer s.Close()
		return s.State
	}
	sample()
	sample()
	qualified, err := Open(path, false, r)
	testutil.Must(t, err)
	testutil.Must(t, qualified.Qualify(r, time.Now().UTC()))
	qualified.Close()
	testutil.Must(t, SetActive(path, r, true))
	healthy.Store(false)
	started := time.Now()
	var full State
	for i := 0; i < 260; i++ {
		full = sample()
		if full.Backpressure != nil {
			break
		}
		if i%12 == 0 {
			t.Log("actual saturation samples", i+1, "retained batches", len(full.Outbox), "elapsed", time.Since(started))
		}
	}
	if full.Backpressure == nil || len(full.Outbox) < 2 || requests.Load() < 128 {
		t.Fatal("real observations did not exhaust production outbox")
	}
	t.Log("production outbox saturated", len(full.Outbox), "batches", full.MessageSequence, "messages", time.Since(started))
	immutable := protocol.Hash(full.Outbox)
	key := "probe/backpressure-subject-00"
	incident := full.Subjects[key].Incident
	if incident == "" || full.Subjects[key].Condition != "unknown" {
		t.Fatal("saturation lost incident or claimed certainty", full.Subjects[key])
	}
	beforeRequests := requests.Load()
	healthy.Store(true)
	for i := 0; i < 2; i++ {
		state := sample()
		// Byte saturation can still leave room for a message-free snapshot
		// during the first recovery debounce observation. That is safe: every
		// retained message remains identical and the incident remains critical.
		// The second observation needs actual recovery-message space and must
		// retain explicit uncertainty when those messages cannot be committed.
		if len(state.Outbox) < len(full.Outbox) || protocol.Hash(state.Outbox[:len(full.Outbox)]) != immutable || state.Subjects[key].Incident != incident || state.Subjects[key].Condition == "ok" || !state.LastCycle.After(full.LastCycle) || state.MessageSequence != full.MessageSequence {
			t.Fatal("healthy observations changed queued intent or cleared unresolved saturation")
		}
		if i == 1 && (state.Backpressure == nil || state.Subjects[key].Condition != "unknown") {
			t.Fatal("failed recovery publication did not retain explicit uncertainty")
		}
	}
	if requests.Load() < beforeRequests+128 {
		t.Fatal("backpressure stopped actual collection")
	}
	// The same persisted monitor state is reopened on every sample. Starting the
	// real Unix gateway drains original immutable messages, without a provider send.
	t.Log("starting gateway after immutable backlog and continued collection checks")
	startMonitorGateway(t, g, r.Gateway.Socket)
	drained := sample()
	if len(drained.Outbox) != 0 || drained.NeedsCatchup || drained.Reservation != reservation {
		t.Fatal("real gateway did not drain immutable backlog", len(drained.Outbox), drained.DeliveryError)
	}
	for _, frame := range full.Outbox {
		for _, message := range frame.Messages {
			job, err := g.Get(context.Background(), reservation.Producer, message.ID)
			testutil.Must(t, err)
			if protocol.Hash(job.Message) != protocol.Hash(message) {
				t.Fatal("gateway changed retained message", message.ID)
			}
		}
	}
	recovered := sample()
	if recovered.Backpressure != nil || recovered.Subjects[key].Incident != "" || recovered.Subjects[key].Condition != "ok" || recovered.DeliveryError != "" {
		t.Fatal("fresh observations did not recover after backlog drain", recovered.Subjects[key], recovered.DeliveryError)
	}
	t.Log("MON-14/OPS-02 real 64-probe collection filled and drained production outbox; immutable intents, identity and explicit uncertainty survived", len(full.Outbox), "batches", time.Since(started))
}
