//go:build notificationintegration

package install

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/notification/client"
	"github.com/dryaf/deploy/internal/notification/led"
	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/testutil/ledfixture"
)

func TestNativeManagedLEDDelivery(t *testing.T) {
	socket := ledfixture.Start(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	daemon := led.Client{Socket: socket, Budget: time.Second}
	foreign := led.State{ID: "other.application", LED: "green", Pattern: "blink-fast", Priority: 100, Persistent: true}
	if err := daemon.Set(ctx, foreign); err != nil {
		t.Fatal(err)
	}
	spec, i, f, _ := managedFixture(t)
	qualificationFixtureInputs(t, spec.RuntimeFile)
	c := rawManagedRuntime(t, spec.RuntimeFile)
	c.LEDSocket = socket
	writeRuntime(t, spec.RuntimeFile, c)
	spec.BinarySHA256 = managedDigest(buildSignalCommandFixture(t, "./cmd/deploy", spec.BinaryFile))
	native := &nativeDeliveryServices{executableManagedServices: &executableManagedServices{fakeManagedServices: f, root: spec.Root}, t: t}
	t.Cleanup(func() {
		if native.cmd != nil {
			_ = native.Stop(context.Background())
		}
	})
	i.services, i.probe = native, probeManagedBinary
	i.deliveryInspect = func(ctx context.Context, m ManagedManifest, stale bool) error {
		_, err := native.inspector(m).inspect(ctx, m, stale)
		return err
	}
	before, err := i.prepare(ctx, "setup", spec)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err = runQualificationCLI([]string{"qualification-template", "--local", "--root", spec.Root}, &out); err != nil {
		t.Fatal(err)
	}
	var report QualificationReport
	if err = json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	qualificationPass(&report)
	report.Environment.LEDVersion = ledfixture.Commit
	report.Environment.LEDConfigHash = protocol.Hash("offline mock hardware fixture")
	status, err := qualifyFixture(t, spec.Root, report)
	if err != nil {
		t.Fatal(err)
	}
	m, err := i.prepareDelivery(ctx, "activate-delivery", spec.Root, protocol.Hash(before), protocol.Hash(*status.Record), false)
	if err != nil {
		t.Fatal(err)
	}
	p := c.Worker.Producers[0].Producer
	request := ManagedProducerRequest{Root: spec.Root, ManifestHash: protocol.Hash(m), Producer: p, Generation: "one", Route: "ops"}
	if err = i.withManagedProducer(ctx, request, func(s ManagedProducerSession) error { return s.Activate() }); err != nil {
		t.Fatal(err)
	}
	api := client.Client{Socket: m.Paths.Socket, Identity: m.Identity}
	now := time.Now().UTC()
	snapshot := protocol.Snapshot{Producer: p, Sequence: 1, BasisRevision: 1, ConfigRevision: "native", EvaluatedAt: now, Subjects: []protocol.Subject{{Key: "first", Condition: "ok", Reason: "synthetic", ValidUntil: now.Add(time.Minute)}, {Key: "second", Condition: "ok", Reason: "synthetic", ValidUntil: now.Add(time.Minute)}}}
	if _, err = api.Call(ctx, protocol.Request{Operation: "status.replace", Producer: p, Snapshot: &snapshot}, nil); err != nil {
		t.Fatal(err)
	}
	await := func(healthy bool) {
		t.Helper()
		for deadline := time.Now().Add(12 * time.Second); ; {
			entries, err := daemon.List(ctx)
			if err != nil {
				t.Fatal(err)
			}
			found, foreignFound := false, false
			for _, e := range entries {
				if e.ID == foreign.ID {
					foreignFound = protocol.Hash(e.State) == protocol.Hash(foreign)
				}
				if strings.HasSuffix(e.ID, ".healthy") && e.TTL != nil && *e.TTL > 0 {
					found = true
				}
			}
			if !foreignFound {
				t.Fatal("managed LED changed foreign registry state")
			}
			if found == healthy {
				return
			}
			if time.Now().After(deadline) {
				raw, _ := os.ReadFile(spec.Root + "/../runtime-output")
				t.Fatal("LED lease did not follow managed admission", healthy, entries, string(raw))
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	await(true)
	// Exercise the real gateway process and pinned daemon with two independent
	// subjects. Recovering one must not clear the other's persistent fault.
	advance := func(conditions []string, validFor time.Duration) {
		t.Helper()
		now := time.Now().UTC()
		snapshot.Sequence++
		snapshot.BasisRevision++
		snapshot.EvaluatedAt = now
		snapshot.Subjects = nil
		for index, condition := range conditions {
			subject := protocol.Subject{Key: []string{"first", "second"}[index], Condition: condition, Reason: "synthetic", ValidUntil: now.Add(validFor)}
			snapshot.Subjects = append(snapshot.Subjects, subject)
		}
		if _, err := api.Call(ctx, protocol.Request{Operation: "status.replace", Producer: p, Snapshot: &snapshot}, nil); err != nil {
			t.Fatal(err)
		}
	}
	awaitCondition := func(condition string) {
		t.Helper()
		for deadline := time.Now().Add(12 * time.Second); ; {
			entries, err := daemon.List(ctx)
			if err != nil {
				t.Fatal(err)
			}
			found, healthy, foreignFound := false, false, false
			for _, entry := range entries {
				if entry.ID == foreign.ID {
					foreignFound = protocol.Hash(entry.State) == protocol.Hash(foreign)
				} else if entry.Message == "Notification state: "+condition && entry.Persistent {
					found = true
				}
				if strings.HasSuffix(entry.ID, ".healthy") {
					healthy = true
				}
			}
			if !foreignFound {
				t.Fatal("fault reconciliation changed foreign daemon state")
			}
			if found && !healthy {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("daemon did not retain %s without healthy output: %+v", condition, entries)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	advance([]string{"critical", "critical"}, time.Minute)
	awaitCondition("critical")
	advance([]string{"ok", "critical"}, time.Minute)
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		awaitCondition("critical")
		time.Sleep(100 * time.Millisecond)
	}
	advance([]string{"ok", "ok"}, 5*time.Second)
	await(true)
	// With no new producer status, elapsed real time must remove positive output
	// even though the gateway and daemon continue running.
	awaitCondition("unknown")
	advance([]string{"ok", "ok"}, time.Minute)
	await(true)
	request.Revoke = true
	if err = i.withManagedProducer(ctx, request, func(s ManagedProducerSession) error { return s.Revoke(ctx) }); err != nil {
		t.Fatal(err)
	}
	if _, err = i.prepareDelivery(ctx, "deactivate-delivery", spec.Root, protocol.Hash(m), "", false); err != nil {
		t.Fatal(err)
	}
	await(false)
}
