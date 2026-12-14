package monitor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"crypto/sha256"
	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/safefs"
)

// Collector has no provider dependency. A cycle returns one observation for
// every configured probe, including explicit unknown/failure results.
type Collector struct {
	HTTP   *http.Client
	Remote func(context.Context, Remote) (AgentResponse, error)
	Now    func() time.Time
}

func (c Collector) Collect(ctx context.Context, r Runtime) []Observation {
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Remote == nil {
		c.Remote = collectSSH
	}
	limit := make(chan struct{}, r.Policy.Concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var all []Observation
	run := func(fn func(context.Context) []Observation) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case limit <- struct{}{}:
				defer func() { <-limit }()
			case <-ctx.Done():
				return
			}
			timeout, _ := time.ParseDuration(r.Policy.Timeout)
			child, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			v := fn(child)
			mu.Lock()
			all = append(all, v...)
			mu.Unlock()
		}()
	}
	for name, remote := range r.Remotes {
		run(func(child context.Context) []Observation {
			keys := []string{"host/" + name}
			for key, p := range r.Policy.Probes {
				if p.Server == name {
					keys = append(keys, "probe/"+key)
				}
			}
			response, err := c.Remote(child, remote)
			at := c.Now().UTC()
			reason := "unreachable"
			if child.Err() != nil {
				reason = "timeout"
			}
			if err == nil && response.Version == Version && response.PolicyHash == remote.PolicyHash && len(response.Observations) == len(keys) {
				seen := map[string]bool{}
				valid := true
				for _, o := range response.Observations {
					if o.Validate() != nil || seen[o.Key] {
						valid = false
					}
					seen[o.Key] = true
				}
				for _, key := range keys {
					if !seen[key] {
						valid = false
					}
				}
				if valid {
					for i := range response.Observations {
						response.Observations[i].At = at
					}
					return response.Observations
				}
				reason = "invalid_response"
			}
			var out []Observation
			for _, key := range keys {
				out = append(out, Observation{Key: key, At: at, Reason: reason})
			}
			return out
		})
	}
	if config.WorkerEnabled(r.Policy.Local) {
		run(func(context.Context) []Observation { return []Observation{hostObservation("local/host")} })
	}
	for name, p := range r.Policy.Probes {
		if p.Kind == "http" {
			run(func(child context.Context) []Observation {
				return []Observation{c.http(child, "probe/"+name, p, r.HeaderHashes[name])}
			})
		}
	}
	wg.Wait()
	for i := range all {
		all[i].ConfigRevision = r.Hash()
	}
	return all
}

func (c Collector) http(ctx context.Context, key string, p config.MonitorProbe, expected ...string) Observation {
	o := Observation{Key: key, At: c.Now().UTC(), Reason: "unreachable", Values: map[string]float64{}}
	req, err := http.NewRequestWithContext(ctx, p.Method, p.URL, nil)
	if err != nil {
		o.Reason = "invalid_response"
		return o
	}
	if p.HeadersFile != "" {
		data, err := readPrivate(p.HeadersFile, 16<<10)
		if err != nil {
			o.Reason = "permission"
			return o
		}
		if len(expected) > 0 && expected[0] != "" && fmt.Sprintf("%x", sha256.Sum256(data)) != expected[0] {
			o.Reason = "permission"
			return o
		}
		headers, err := parseHeaders(data)
		if err != nil {
			o.Reason = "invalid_response"
			return o
		}
		for name, value := range headers {
			req.Header.Set(name, value)
		}
	}
	client := http.Client{}
	if c.HTTP != nil {
		client = *c.HTTP
	}
	// Redirects are observations, never authority to send private headers to a
	// different destination. Response bodies are never read or persisted.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	start := time.Now()
	resp, err := client.Do(req)
	o.At = c.Now().UTC()
	o.Values["latency_ms"] = float64(time.Since(start)) / float64(time.Millisecond)
	if err != nil {
		if ctx.Err() != nil {
			o.Reason = "timeout"
		}
		return o
	}
	resp.Body.Close()
	o.Values["status_code"] = float64(resp.StatusCode)
	o.OK = resp.StatusCode >= p.StatusMin && resp.StatusCode <= p.StatusMax
	o.Reason = "ok"
	if !o.OK {
		o.Reason = "http_status"
	}
	return o
}

type boundedBuffer struct {
	bytes.Buffer
	Max int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.Max {
		return 0, fmt.Errorf("bounded output exceeded")
	}
	return b.Buffer.Write(p)
}

func collectSSH(ctx context.Context, r Remote) (AgentResponse, error) {
	var response AgentResponse
	if _, err := readPrivate(r.KeyFile, 16<<10); err != nil {
		return response, err
	}
	if _, err := readPrivate(r.KnownHostsFile, 1<<20); err != nil {
		return response, err
	}
	nonce, err := safefs.NewID("n")
	if err != nil {
		return response, err
	}
	body, _ := json.Marshal(AgentRequest{Version: Version, PolicyHash: r.PolicyHash, Nonce: nonce})
	args := []string{"-F", "/dev/null", "-T", "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes", "-o", "IdentityAgent=none", "-o", "StrictHostKeyChecking=yes", "-o", "GlobalKnownHostsFile=/dev/null", "-o", "UserKnownHostsFile=" + strconv.Quote(r.KnownHostsFile), "-o", "ConnectTimeout=5", "-o", "ConnectionAttempts=1", "-o", "ControlMaster=no", "-o", "ControlPath=none", "-o", "ClearAllForwardings=yes", "-o", "RequestTTY=no", "-o", "LogLevel=ERROR", "-i", r.KeyFile, "-p", strconv.Itoa(r.Port), "--", r.User + "@" + r.Host, "collect"}
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.Stdin = bytes.NewReader(body)
	out := &boundedBuffer{Max: 128 << 10}
	cmd.Stdout = out
	cmd.Stderr = io.Discard
	cmd.WaitDelay = time.Second
	if err = cmd.Run(); err != nil {
		return response, fmt.Errorf("monitor SSH observation failed")
	}
	if err = safefs.DecodeJSON(out.Bytes(), &response, 128<<10); err != nil {
		return response, err
	}
	if response.Nonce != nonce {
		return response, fmt.Errorf("monitor observation nonce differs")
	}
	return response, nil
}

// Heartbeat is independent of notification delivery. Only a completed monitor
// cycle pings the endpoint; failure is reported locally and never suppresses
// incidents. The URL is a private file and never appears in diagnostics.
func Heartbeat(ctx context.Context, file string) error {
	if file == "" {
		return nil
	}
	raw, err := readPrivate(file, 4096)
	if err != nil {
		return fmt.Errorf("heartbeat input unavailable")
	}
	u, err := url.Parse(strings.TrimSpace(string(raw)))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("heartbeat requires a private HTTPS URL")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return fmt.Errorf("heartbeat input invalid")
	}
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("heartbeat request failed")
	}
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("heartbeat rejected")
	}
	return nil
}
