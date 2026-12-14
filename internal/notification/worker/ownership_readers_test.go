package worker

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/safefs"
)

func TestOwnershipObservationsShareReadLease(t *testing.T) {
	s, _, _ := fixture(t)
	before := readOwner(t, s)
	lockName := "owner-" + safefs.LockName(producer.ID) + ".lock"
	reader, err := s.dir.Lock(lockName, false, false)
	must(t, err)
	defer reader.Close()
	requests := []protocol.Request{
		{Version: protocol.Version, Operation: "system.status", Expected: s.Identity()},
		{Version: protocol.Version, Operation: "producer.ownership", Expected: s.Identity(), Producer: producer, Generation: "generation-one"},
	}
	for _, request := range requests {
		reply := s.Handle(context.Background(), request)
		if !reply.OK {
			t.Fatalf("concurrent reader rejected %s: %s", request.Operation, reply.Error)
		}
		if request.Operation == "producer.ownership" {
			var got protocol.OwnershipStatus
			must(t, json.Unmarshal(reply.Result, &got))
			if !got.Active || got.State != "active" {
				t.Fatal(got)
			}
		}
	}
	if err = s.Stage(producer, "must-wait"); err == nil {
		t.Fatal("ownership mutation bypassed held read lease")
	}
	if !sameOwnership(before, readOwner(t, s)) {
		t.Fatal("inspection changed ownership")
	}
	reader.Close()
	writer, err := s.dir.Lock(lockName, true, false)
	must(t, err)
	defer writer.Close()
	for _, request := range requests {
		if s.Handle(context.Background(), request).OK {
			t.Fatal("observation bypassed exclusive ownership transition")
		}
	}
	writer.Close()
	must(t, s.Stage(producer, "after-readers"))
	for _, request := range requests {
		if !s.Handle(context.Background(), request).OK {
			t.Fatal("observation failed after transition lease released")
		}
	}
}
