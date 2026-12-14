package provider

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/notification/interaction"
	"github.com/dryaf/deploy/internal/notification/protocol"
)

type telegramTLSFixture struct {
	target    *url.URL
	transport *http.Transport
}

func (f telegramTLSFixture) RoundTrip(request *http.Request) (*http.Response, error) {
	copy := request.Clone(request.Context())
	endpoint := *request.URL
	endpoint.Scheme, endpoint.Host = f.target.Scheme, f.target.Host
	copy.URL = &endpoint
	return f.transport.RoundTrip(copy)
}

// TEL-06: use the production adapters and a real TLS handshake, including
// independently trusted certificates whose name or validity is still wrong.
func TestTelegramTLSCertificateRefusals(t *testing.T) {
	for _, variant := range []string{"valid", "untrusted", "wrong-host", "expired", "not-yet-valid"} {
		t.Run(variant, func(t *testing.T) {
			key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			certificate := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "api.telegram.org"}, DNSNames: []string{"api.telegram.org"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
			switch variant {
			case "wrong-host":
				certificate.DNSNames = []string{"other.invalid"}
			case "expired":
				certificate.NotBefore = now.Add(-2 * time.Hour)
				certificate.NotAfter = now.Add(-time.Hour)
			case "not-yet-valid":
				certificate.NotBefore = now.Add(time.Hour)
				certificate.NotAfter = now.Add(2 * time.Hour)
			}
			der, err := x509.CreateCertificate(rand.Reader, certificate, certificate, &key.PublicKey, key)
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := x509.ParseCertificate(der)
			if err != nil {
				t.Fatal(err)
			}
			roots := x509.NewCertPool()
			if variant != "untrusted" {
				roots.AddCert(parsed)
			}
			var received atomic.Int32
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				received.Add(1)
				if r.URL.Path != "/bot123:fixture/sendMessage" {
					t.Errorf("unexpected provider path: %s", r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, `{"ok":true,"result":{"message_id":1,"chat":{"id":456},"from":{"id":123,"is_bot":true}}}`)
			}))
			server.Config.ErrorLog = log.New(io.Discard, "", 0)
			server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12}
			server.StartTLS()
			defer server.Close()
			target, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: "api.telegram.org", MinVersion: tls.VersionTLS12}, TLSHandshakeTimeout: time.Second}
			defer transport.CloseIdleConnections()
			fixture := telegramTLSFixture{target, transport}
			root := t.TempDir()
			token, chat := filepath.Join(root, "token"), filepath.Join(root, "chat")
			for path, value := range map[string]string{token: "123:fixture", chat: "456"} {
				if err := os.WriteFile(path, []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			adapter := Adapter{Profiles: map[string]Profile{"telegram": {Kind: "telegram", TokenFile: token, ChatFile: chat, Destination: TelegramIdentity("123:fixture", "456")}}, Transport: fixture}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			result := adapter.Send(ctx, "telegram", protocol.Message{ID: "tls-fixture", Text: "Synthetic TLS boundary"})
			reply := (ConversationAdapter{TelegramAccount: "123", TelegramTokenFile: token, Transport: fixture}).SendReply(ctx, interaction.Destination{Provider: "telegram", Account: "123", NativeID: "456"}, "Synthetic command reply")
			if variant == "valid" {
				if !result.Accepted || !reply.Accepted || received.Load() != 2 {
					t.Fatalf("valid certificate failed: %+v %+v requests=%d", result, reply, received.Load())
				}
			} else if result.Accepted || reply.Accepted || !result.Ambiguous || !reply.Ambiguous || received.Load() != 0 {
				t.Fatalf("unsafe TLS sent application data or granted acceptance: %+v %+v requests=%d", result, reply, received.Load())
			}
		})
	}
}
