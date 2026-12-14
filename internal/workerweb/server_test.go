package workerweb

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestWebOverviewReadOnlySurfaceAndOriginBoundary(t *testing.T) {
	v := overview{snapshot: Snapshot{Version: 1, Name: "pi", CollectedAt: time.Now(), Workers: []Worker{{Name: "monitor-worker", Condition: "unknown", Detail: "<script>not markup</script>"}}}}
	h := v.handler("127.0.0.1:8787")
	for _, tc := range []struct {
		method, path, host, origin string
		code                       int
	}{
		{"GET", "/", "127.0.0.1:8787", "", 200}, {"GET", "/api/overview", "127.0.0.1:8787", "", 200}, {"HEAD", "/api/overview", "127.0.0.1:8787", "", 200},
		{"GET", "/app.css", "127.0.0.1:8787", "", 200}, {"GET", "/app.js", "127.0.0.1:8787", "", 200}, {"POST", "/api/overview", "127.0.0.1:8787", "", 405}, {"DELETE", "/", "127.0.0.1:8787", "", 405},
		{"GET", "/api/overview?path=/private", "127.0.0.1:8787", "", 404}, {"GET", "/backup/run", "127.0.0.1:8787", "", 404}, {"GET", "/api/overview", "attacker.test", "", 403}, {"GET", "/api/overview", "127.0.0.1:8787", "https://attacker.test", 403},
	} {
		t.Run(tc.method+tc.path+tc.host+tc.origin, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, "http://"+tc.host+tc.path, nil)
			r.Host = tc.host
			r.Header.Set("Origin", tc.origin)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.code {
				t.Fatal(w.Code, w.Body.String())
			}
			if w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
				t.Fatal("missing privacy headers")
			}
			if tc.method == "HEAD" && w.Body.Len() != 0 {
				t.Fatal("HEAD exposed body")
			}
		})
	}
	r := httptest.NewRequest("GET", "http://127.0.0.1:8787/api/overview", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if strings.Contains(w.Body.String(), "<script>") {
		t.Fatal("JSON did not escape markup")
	}
	var got Snapshot
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Workers[0].Condition != "unknown" {
		t.Fatal("unknown state changed", err)
	}
}

type addressWriter struct{ address chan string }

func (w addressWriter) Write(p []byte) (int, error) {
	s := string(p)
	if start := strings.Index(s, "http://"); start >= 0 {
		w.address <- strings.Fields(s[start:])[0]
	}
	return len(p), nil
}

func TestWebOverviewRequestsOnlyReadCachedEvidence(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	address := make(chan string, 1)
	ready := make(chan struct{})
	var calls atomic.Int32
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, "127.0.0.1:0", 5*time.Second, func(context.Context) (Snapshot, error) {
			if calls.Add(1) == 1 {
				close(ready)
			}
			return Snapshot{Name: "pi", CollectedAt: time.Now().UTC()}, nil
		}, addressWriter{address})
	}()
	var url string
	select {
	case url = <-address:
	case err := <-done:
		t.Fatalf("listener failed: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("listener not ready")
	}
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("initial collection did not finish")
	}
	client := &http.Client{Timeout: time.Second}
	for i := 0; i < 20; i++ {
		response, err := client.Get(url + "/api/overview")
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, response.Body)
		response.Body.Close()
		if response.StatusCode != 200 {
			t.Fatal(response.StatusCode)
		}
	}
	if calls.Load() != 1 {
		t.Fatal("browser requests triggered collection", calls.Load())
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop")
	}
}

func TestWebOverviewRefusesPublicListenersAndPrivateErrors(t *testing.T) {
	for _, address := range []string{"0.0.0.0:8787", "[::]:8787", "192.168.1.4:8787", "localhost:8787", "[::ffff:127.0.0.1]:8787"} {
		if err := Serve(context.Background(), address, 15*time.Second, func(context.Context) (Snapshot, error) {
			t.Fatal("collected before rejecting listener")
			return Snapshot{}, nil
		}, io.Discard); err == nil {
			t.Fatal("accepted public/ambiguous listener", address)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	address := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, "127.0.0.1:0", 5*time.Second, func(context.Context) (Snapshot, error) { return Snapshot{}, fmt.Errorf("private-token /home/secret") }, addressWriter{address})
	}()
	var url string
	select {
	case url = <-address:
	case err := <-done:
		t.Fatalf("listener failed: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("listener not ready")
	}
	client := &http.Client{Timeout: time.Second}
	response, err := client.Get(url + "/api/overview")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || strings.Contains(string(raw), "private-token") || strings.Contains(string(raw), "/home/secret") {
		t.Fatal("leaked collector error", string(raw), err)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop")
	}
}
