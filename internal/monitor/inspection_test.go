package monitor

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type inspectionTransport func(*http.Request) (*http.Response, error)

func (f inspectionTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMonitorRuntimeValidationDoesNotNormalizeSharedPolicy(t *testing.T) {
	r := fixtureRuntime(t)
	p := r.Policy.Probes["site"]
	p.StatusMin = 0
	r.Policy.Probes["site"] = p
	before, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Validate(); err == nil {
		t.Fatal("accepted an unnormalized runtime")
	}
	after, err := json.Marshal(r)
	if err != nil || string(before) != string(after) {
		t.Fatal("validation mutated the caller's policy", err)
	}
}

func TestMonitorInspectionDuringCollectionPreservesWriterAndHistory(t *testing.T) {
	r := fixtureRuntime(t)
	path := filepath.Join(t.TempDir(), "state")
	s, err := Open(path, true, r)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	at := time.Now().UTC()
	response := func() (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: http.NoBody, Header: http.Header{}}, nil
	}
	client := &http.Client{Transport: inspectionTransport(func(*http.Request) (*http.Response, error) { return response() })}
	if err = Cycle(context.Background(), path, r, Collector{HTTP: client, Now: func() time.Time { return at }}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(path, "control.json"))
	if err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	done := make(chan error, 1)
	client = &http.Client{Transport: inspectionTransport(func(*http.Request) (*http.Response, error) {
		close(entered)
		<-release
		return response()
	})}
	next := at.Add(5 * time.Second)
	go func() {
		done <- Cycle(context.Background(), path, r, Collector{HTTP: client, Now: func() time.Time { return next }})
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("collection did not start")
	}
	view, err := OpenReadOnly(path, r)
	if err != nil {
		t.Fatal("status unavailable during collection", err)
	}
	defer view.Close()
	if !view.Status(at).State.LastCycle.Equal(at) {
		t.Fatal("inspection did not return the committed snapshot")
	}
	h, err := view.OpenHistory(context.Background(), r.Policy.History, true)
	if err != nil {
		t.Fatal("history unavailable during collection", err)
	}
	samples, err := h.Query(context.Background(), "", at.Add(-time.Second), 10)
	if err != nil || len(samples) != 1 {
		t.Fatal("committed history unavailable", samples, err)
	}
	if err = h.Close(); err != nil {
		t.Fatal(err)
	}
	if err = view.save(); err == nil {
		t.Fatal("inspection published control state")
	}
	if err = view.Evaluate(r, next, []Observation{fixtureObs(next, true, 0)}); err == nil {
		t.Fatal("inspection evaluated a writable cycle")
	}
	if err = view.Qualify(r, at); err == nil {
		t.Fatal("inspection qualified a policy")
	}
	if err = view.Flush(context.Background(), r); err == nil {
		t.Fatal("inspection entered notification delivery")
	}
	if writable, err := view.OpenHistory(context.Background(), r.Policy.History); err == nil {
		writable.Close()
		t.Fatal("inspection opened writable history")
	}
	if writer, err := Open(path, false, r); err == nil {
		writer.Close()
		t.Fatal("inspection removed writer exclusion")
	}
	after, err := os.ReadFile(filepath.Join(path, "control.json"))
	if err != nil || string(after) != string(before) {
		t.Fatal("inspection changed committed control state", err)
	}
	unblock()
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	if !view.State.LastCycle.Equal(at) {
		t.Fatal("snapshot mutated after the writer committed")
	}
	fresh, err := OpenReadOnly(path, r)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	if !fresh.State.LastCycle.Equal(next) {
		t.Fatal("new inspection did not see completed collection")
	}
}

func TestMonitorInspectionRefusesMissingAndDamagedAuthority(t *testing.T) {
	for _, name := range []string{"lease", "reservation.json", "initialized.json", "initialization.json", "control.json"} {
		for _, damage := range []bool{false, true} {
			t.Run(name+map[bool]string{false: "/missing", true: "/damaged"}[damage], func(t *testing.T) {
				r := fixtureRuntime(t)
				path := filepath.Join(t.TempDir(), "state")
				s, err := Open(path, true, r)
				if err != nil {
					t.Fatal(err)
				}
				s.Close()
				if damage {
					err = os.WriteFile(filepath.Join(path, name), []byte("invalid"), 0644)
					if name == "lease" {
						err = os.Chmod(filepath.Join(path, name), 0644)
					}
				} else {
					err = os.Remove(filepath.Join(path, name))
				}
				if err != nil {
					t.Fatal(err)
				}
				if view, err := OpenReadOnly(path, r); err == nil {
					view.Close()
					t.Fatal("inspection accepted missing/damaged authority")
				}
			})
		}
	}
}
