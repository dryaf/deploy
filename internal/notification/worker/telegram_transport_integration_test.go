package worker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/notification/provider"
)

// Redirect only the test transport to a private TLS listener. The production
// adapter still encodes requests, checks credentials, validates TLS, and parses
// provider responses; the real store owns durable attempts and retry decisions.
type localTelegramTransport struct {
	target    *url.URL
	transport http.RoundTripper
}

// TEL-07: the real dispatcher and TLS adapter preserve literal Unicode text,
// source identity and an event reference. Oversized input is refused before a
// provider request; this controlled endpoint does not prove live rendering.
func TestTelegramUnicodePayloadAndAdmissionBound(t *testing.T) {
	var calls atomic.Int32
	payloads := make(chan string, 1)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		if _, exists := body["parse_mode"]; exists {
			t.Error("literal incident text unexpectedly enables markup")
		}
		var delivered string
		if err := json.Unmarshal(body["text"], &delivered); err != nil {
			t.Error(err)
		}
		payloads <- delivered
		w.Write([]byte(`{"ok":true,"result":{"message_id":7}}`))
	}))
	defer server.Close()
	target, err := url.Parse(server.URL)
	must(t, err)
	dir := t.TempDir()
	token, chat := filepath.Join(dir, "token"), filepath.Join(dir, "chat")
	must(t, os.WriteFile(token, []byte("123:fixture"), 0600))
	must(t, os.WriteFile(chat, []byte("456"), 0600))
	transport := server.Client().Transport
	defer transport.(*http.Transport).CloseIdleConnections()
	adapter := provider.Adapter{Profiles: map[string]provider.Profile{"telegram": {Kind: "telegram", TokenFile: token, ChatFile: chat, Destination: provider.TelegramIdentity("123:fixture", "456")}}, Transport: localTelegramTransport{target, transport}}
	cfg := configuration()
	route := cfg.Routes["operations"]
	route.Primary, route.Fallback = "telegram", ""
	cfg.Routes["operations"] = route
	state := filepath.Join(dir, "state")
	must(t, os.Mkdir(state, 0700))
	s, err := Open(state, cfg, true)
	must(t, err)
	defer s.Close()
	now := time.Now().UTC()
	s.now = func() time.Time { return now }
	ctx := context.Background()
	must(t, s.Stage(producer, "generation-one"))
	must(t, s.Activate(producer, "generation-one"))
	must(t, s.Replace(ctx, snapshot(now, 1, 1)))
	message := report(now, "unicode-report", 1, 1, 1)
	prefix := "source=app instance=todo-e2e <script> & _*[]() 😀 日本語 e\u0301\n"
	message.Text = prefix + strings.Repeat("界", protocol.MaxText-utf8.RuneCountInString(prefix))
	tooLarge := message
	tooLarge.ID = "oversized-unicode-report"
	tooLarge.Text += "😀"
	if _, err := s.Enqueue(ctx, tooLarge); err == nil || calls.Load() != 0 {
		t.Fatal("oversized message admitted or sent", err, calls.Load())
	}
	_, err = s.Enqueue(ctx, message)
	must(t, err)
	sent, err := s.DispatchOne(ctx, producer, adapter)
	must(t, err)
	var delivered string
	select {
	case delivered = <-payloads:
	default:
		t.Fatal("no actual TLS payload observed")
	}
	if !sent || calls.Load() != 1 || !utf8.ValidString(delivered) || !strings.HasPrefix(delivered, message.Text+"\n[event ") || utf8.RuneCountInString(delivered) > protocol.MaxText+32 {
		t.Fatal("literal bounded message or identity was lost", sent, calls.Load(), utf8.RuneCountInString(delivered))
	}
	job, err := s.Get(ctx, producer, message.ID)
	must(t, err)
	if job.State != "provider_accepted" || job.Message.Text != message.Text {
		t.Fatal("immutable original message was altered", job.State)
	}
}

func (l localTelegramTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	u := *r.URL
	r.URL = &u
	r.URL.Scheme = l.target.Scheme
	r.URL.Host = l.target.Host
	return l.transport.RoundTrip(r)
}

func TestTelegramDispatcherTransportAndRestart(t *testing.T) {
	for _, tc := range []struct {
		name        string
		status      int
		body, state string
		retry       bool
	}{
		{"rate-limit", 429, `{"ok":false,"parameters":{"retry_after":30}}`, "retry_wait", true},
		{"server-failure", 500, `{"ok":false}`, "retry_wait", true},
		{"unauthorized", 401, `{"ok":false}`, "blocked", false},
		{"truncated-reply", 200, `{"ok":`, "ambiguous", false},
		{"lost-reply", 0, "", "ambiguous", false},
		{"response-timeout", 200, `{"ok":true}`, "ambiguous", false},
		{"accepted-before-crash", 200, `{"ok":true}`, "ambiguous", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				var body struct {
					Chat string `json:"chat_id"`
					Text string `json:"text"`
				}
				if r.Method != "POST" || r.URL.Path != "/bot123:fixture/sendMessage" || json.NewDecoder(r.Body).Decode(&body) != nil || body.Chat != "456" || body.Text == "" {
					t.Error("invalid outbound Telegram request")
					w.WriteHeader(400)
					return
				}
				if n == 1 {
					if tc.name == "response-timeout" {
						select {
						case <-r.Context().Done():
						case <-time.After(2 * time.Second):
						}
						return
					}
					if tc.status == 0 {
						conn, _, err := w.(http.Hijacker).Hijack()
						if err != nil {
							t.Error(err)
							return
						}
						conn.Close()
						return
					}
					w.WriteHeader(tc.status)
					w.Write([]byte(tc.body))
					return
				}
				w.Write([]byte(`{"ok":true,"result":{"message_id":2}}`))
			}))
			defer server.Close()
			target, err := url.Parse(server.URL)
			must(t, err)
			dir := t.TempDir()
			token, chat := filepath.Join(dir, "token"), filepath.Join(dir, "chat")
			must(t, os.WriteFile(token, []byte("123:fixture"), 0600))
			must(t, os.WriteFile(chat, []byte("456"), 0600))
			transport := server.Client().Transport
			defer transport.(*http.Transport).CloseIdleConnections()
			adapter := provider.Adapter{Profiles: map[string]provider.Profile{"telegram": {Kind: "telegram", TokenFile: token, ChatFile: chat, Destination: provider.TelegramIdentity("123:fixture", "456")}}, Transport: localTelegramTransport{target, transport}}
			cfg := configuration()
			route := cfg.Routes["operations"]
			route.Primary = "telegram"
			route.Fallback = ""
			cfg.Routes["operations"] = route
			state := filepath.Join(dir, "state")
			must(t, os.Mkdir(state, 0700))
			s, err := Open(state, cfg, true)
			must(t, err)
			defer func() { s.Close() }()
			now := time.Now().UTC()
			s.now = func() time.Time { return now }
			ctx := context.Background()
			must(t, s.Stage(producer, "generation-one"))
			must(t, s.Activate(producer, "generation-one"))
			must(t, s.Replace(ctx, snapshot(now, 1, 1)))
			message := report(now, "transport-report", 1, 1, 1)
			_, err = s.Enqueue(ctx, message)
			must(t, err)
			if tc.name == "accepted-before-crash" {
				j, ok, err := s.Grant(ctx, producer, message.ID)
				must(t, err)
				if !ok {
					t.Fatal("not granted")
				}
				if !adapter.Send(ctx, j.Provider, j.Message).Accepted {
					t.Fatal("provider did not accept")
				}
				// Deliberately omit Finish: this is the exact durable state left when
				// the process dies after acceptance but before saving its receipt.
			} else {
				sendCtx := ctx
				cancel := func() {}
				if tc.name == "response-timeout" {
					sendCtx, cancel = context.WithTimeout(ctx, 200*time.Millisecond)
				}
				sent, err := s.DispatchOne(sendCtx, producer, adapter)
				cancel()
				must(t, err)
				if !sent {
					t.Fatal("no dispatch")
				}
			}
			must(t, s.Close())
			s, err = Open(state, cfg, false)
			must(t, err)
			s.now = func() time.Time { return now }
			job, err := s.Get(ctx, producer, message.ID)
			must(t, err)
			if job.State != tc.state || calls.Load() != 1 {
				t.Fatal(job.State, calls.Load())
			}
			// Replaying the producer's enqueue cannot reset an attempt or its deadline.
			_, err = s.Enqueue(ctx, message)
			must(t, err)
			must(t, s.Replace(ctx, snapshot(now, 2, 1)))
			sent, err := s.DispatchOne(ctx, producer, adapter)
			must(t, err)
			if sent || calls.Load() != 1 {
				t.Fatal("premature or unsafe replay", calls.Load())
			}
			now = now.Add(time.Minute)
			must(t, s.Replace(ctx, snapshot(now, 3, 1)))
			sent, err = s.DispatchOne(ctx, producer, adapter)
			must(t, err)
			if sent != tc.retry {
				t.Fatal("wrong retry decision", sent)
			}
			job, err = s.Get(ctx, producer, message.ID)
			must(t, err)
			if tc.retry && (job.State != "provider_accepted" || calls.Load() != 2) {
				t.Fatal(job.State, calls.Load())
			}
			if !tc.retry && (job.State != tc.state || calls.Load() != 1) {
				t.Fatal("replayed unsafe delivery", job.State, calls.Load())
			}
			sent, err = s.DispatchOne(ctx, producer, adapter)
			must(t, err)
			if sent {
				t.Fatal("terminal message resent")
			}
		})
	}
}
