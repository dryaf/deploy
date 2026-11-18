package monitor

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/notification/worker"
)

func TestSharedGatewayLostReplyReplayAndIndependentBackupOwner(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	path := filepath.Join(t.TempDir(), "monitor")
	reservation, err := Reserve(path)
	if err != nil {
		t.Fatal(err)
	}
	backup := protocol.Producer{ID: "backup", Epoch: "independent-epoch"}
	config := worker.Config{Producers: []worker.Enrollment{{Producer: reservation.Producer, Required: true, Routes: []string{"alerts"}, MaxSilenceSeconds: 180, MaxEvidenceSeconds: 86400, MaxMessages: 100, PolicyHealth: true}, {Producer: backup, Routes: []string{"alerts"}, MaxSilenceSeconds: 180, MaxEvidenceSeconds: 86400, MaxMessages: 100}}, Routes: map[string]worker.Route{"alerts": {Revision: "one", Primary: "signal"}}, MaxMessages: 200, MaxPayloadBytes: 1 << 20, MaxDatabaseBytes: 16 << 20}
	gatewayDir := t.TempDir()
	if err = os.Chmod(gatewayDir, 0700); err != nil {
		t.Fatal(err)
	}
	gateway, err := worker.Open(gatewayDir, config, true)
	if err != nil {
		t.Fatal(err)
	}
	defer gateway.Close()
	for p, g := range map[protocol.Producer]string{reservation.Producer: reservation.Generation, backup: "backup-generation"} {
		if err = gateway.Stage(p, g); err != nil {
			t.Fatal(err)
		}
		if err = gateway.Activate(p, g); err != nil {
			t.Fatal(err)
		}
	}
	socket := filepath.Join(gatewayDir, "api.sock")
	done := make(chan error, 1)
	go func() { done <- gateway.Serve(ctx, socket) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err = os.Stat(socket); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("gateway socket not ready")
		}
		time.Sleep(time.Millisecond)
	}
	proxyPath := filepath.Join(gatewayDir, "proxy.sock")
	listener, err := net.Listen("unix", proxyPath)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var once sync.Once
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer client.Close()
				raw, err := bufio.NewReader(client).ReadBytes('\n')
				if err != nil {
					return
				}
				remote, err := net.Dial("unix", socket)
				if err != nil {
					return
				}
				defer remote.Close()
				if _, err = remote.Write(raw); err != nil {
					return
				}
				reply, err := bufio.NewReader(remote).ReadBytes('\n')
				if err != nil {
					return
				}
				var req protocol.Request
				json.Unmarshal(raw, &req)
				drop := false
				if req.Operation == "message.enqueue" {
					once.Do(func() { drop = true })
				}
				if !drop {
					client.Write(reply)
				}
			}()
		}
	}()
	r := fixtureRuntime(t)
	yes := true
	r.Policy.Notifications.Enabled = &yes
	r.Gateway = &Gateway{Root: gatewayDir, Socket: proxyPath, ManifestHash: strings.Repeat("a", 64), Route: "alerts", Identity: gateway.Identity()}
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
	if err = s.save(); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Add(-40 * time.Second)
	for i := 0; i < 3; i++ {
		at = at.Add(5 * time.Second)
		if err = s.Evaluate(r, at, []Observation{fixtureObs(at, true, 100)}); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.State.Outbox) == 0 {
		t.Fatal("missing durable incident")
	}
	id := s.State.Outbox[len(s.State.Outbox)-1].Messages[0].ID
	if err = s.Flush(ctx, r); err == nil {
		t.Fatal("lost reply treated as acceptance")
	}
	if len(s.State.Outbox) == 0 {
		t.Fatal("unknown submission removed")
	}
	if err = s.Flush(ctx, r); err != nil {
		t.Fatal(err)
	}
	if len(s.State.Outbox) != 0 || s.State.ReceiptCursor == nil {
		t.Fatal("missing acceptance/receipt acknowledgement")
	}
	job, err := gateway.Get(ctx, reservation.Producer, id)
	if err != nil {
		t.Fatal(err)
	}
	if job.Tries != 0 {
		t.Fatal("monitor performed provider delivery")
	}
	job, ready, err := gateway.Grant(ctx, reservation.Producer, id)
	if err != nil || !ready {
		t.Fatal("gateway did not own the queued delivery", err)
	}
	if err = gateway.Finish(ctx, job, worker.Result{Accepted: true}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		at = at.Add(5 * time.Second)
		if err = s.Evaluate(r, at, []Observation{fixtureObs(at, true, 70)}); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.Flush(ctx, r); err != nil {
		t.Fatal(err)
	}
	if len(s.State.Receipts) == 0 || s.State.ReceiptCursor.Position == 0 {
		t.Fatal("provider receipt was not durably consumed")
	}
	owner, err := gateway.OwnershipStatus(backup, "backup-generation")
	if err != nil || !owner.Active {
		t.Fatal("monitor changed backup ownership", err)
	}
}

func TestPolicyUpdatePreservesIncidentsAndRequiresNewQualification(t *testing.T) {
	r := fixtureRuntime(t)
	path := filepath.Join(t.TempDir(), "state")
	s, err := Open(path, true, r)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Add(-time.Minute)
	for i := 0; i < 3; i++ {
		at = at.Add(5 * time.Second)
		if err = s.Evaluate(r, at, []Observation{fixtureObs(at, false, 0)}); err != nil {
			t.Fatal(err)
		}
	}
	incident := s.State.Subjects["probe/site"].Incident
	reservation := s.State.Reservation
	s.State.QualifiedHash = r.Hash()
	if err = s.save(); err != nil {
		t.Fatal(err)
	}
	s.Close()
	raw, _ := json.Marshal(r)
	var after Runtime
	json.Unmarshal(raw, &after)
	after.Policy.History.Retention = "48h"
	if err = Update(context.Background(), path, r, after, at.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path, false, after)
	if err != nil {
		t.Fatal(err)
	}
	if s.State.Reservation != reservation || s.State.Subjects["probe/site"].Incident != incident || s.State.QualifiedHash != "" {
		t.Fatal("policy update reset identity/incident or reused qualification")
	}
	s.Close()
	// Lost response resumes exactly the completed policy transition.
	if err = Update(context.Background(), path, r, after, at.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
}
