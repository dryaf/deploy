package workerweb

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

//go:embed assets/*
var assets embed.FS

type Collector func(context.Context) (Snapshot, error)

// Serve is deliberately loopback-only. Remote browsers use an SSH tunnel, with
// the worker user's existing authentication. No actions or arbitrary paths are
// accepted by HTTP. Browser requests read a cache, never triggering collection.
func Serve(ctx context.Context, listen string, refresh time.Duration, collect Collector, out io.Writer) error {
	if out == nil {
		out = io.Discard
	}
	address, err := netip.ParseAddrPort(listen)
	if err != nil || !address.Addr().IsLoopback() || address.Addr().Is4In6() {
		return fmt.Errorf("web overview requires a literal loopback address, for example 127.0.0.1:8787")
	}
	if refresh < 5*time.Second || refresh > time.Minute || refresh%time.Second != 0 || collect == nil {
		return fmt.Errorf("web refresh must be a whole number of seconds between 5s and 1m")
	}
	listener, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	defer listener.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	view := &overview{snapshot: Snapshot{Version: 1, RefreshSeconds: int(refresh / time.Second), Error: "Reading the first worker observations…"}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if ctx.Err() != nil {
				return
			}
			child, stop := context.WithTimeout(ctx, 12*time.Second)
			snapshot, err := collect(child)
			stop()
			if err != nil {
				// Do not expose private errors or retain old green data after a
				// failed inventory read. No successful observation is fabricated.
				snapshot = Snapshot{Error: "Worker observations unavailable. Check the inventory and terminal status."}
			}
			snapshot.Version = 1
			snapshot.RefreshSeconds = int(refresh / time.Second)
			view.mu.Lock()
			view.snapshot = snapshot
			view.mu.Unlock()
			timer := time.NewTimer(refresh)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}()
	server := &http.Server{Handler: view.handler(listener.Addr().String()), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	shutdown := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = server.Shutdown(stop)
		case <-shutdown:
		}
	}()
	fmt.Fprintf(out, "Read-only worker overview: http://%s\nKeep this process running; open this address on the Pi or forward the same port with SSH.\n", listener.Addr())
	err = server.Serve(listener)
	close(shutdown)
	cancel()
	<-done
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}

type overview struct {
	mu       sync.RWMutex
	snapshot Snapshot
}

func (v *overview) handler(authority string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
		if r.Host != authority || r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+authority {
			http.Error(w, "Use the displayed loopback address or a tunnel using the same port.", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Read-only overview", http.StatusMethodNotAllowed)
			return
		}
		if r.URL.RawQuery != "" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/api/overview" {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			if r.Method == http.MethodHead {
				return
			}
			v.mu.RLock()
			defer v.mu.RUnlock()
			_ = json.NewEncoder(w).Encode(v.snapshot)
			return
		}
		file, content := "", ""
		switch r.URL.Path {
		case "/":
			file = "index.html"
			content = "text/html; charset=utf-8"
		case "/app.css":
			file = "app.css"
			content = "text/css; charset=utf-8"
		case "/app.js":
			file = "app.js"
			content = "text/javascript; charset=utf-8"
		default:
			http.NotFound(w, r)
			return
		}
		body, err := assets.ReadFile("assets/" + file)
		if err != nil {
			http.Error(w, "Overview unavailable", 500)
			return
		}
		w.Header().Set("Content-Type", content)
		if r.Method != http.MethodHead {
			_, _ = io.Copy(w, strings.NewReader(string(body)))
		}
	})
}
