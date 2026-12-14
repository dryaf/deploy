package source

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func testHostSigner(t *testing.T, key any) ssh.Signer {
	t.Helper()
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

func TestRestrictionHandshakeUsesPinnedHostKey(t *testing.T) {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pinned := testHostSigner(t, private)
	ecdsaKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	serverConfig := &ssh.ServerConfig{NoClientAuth: true}
	serverConfig.AddHostKey(testHostSigner(t, ecdsaKey))
	serverConfig.AddHostKey(pinned)
	done := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		server, _, _, err := ssh.NewServerConn(conn, serverConfig)
		if err == nil {
			server.Close()
		}
		done <- err
	}()
	path := filepath.Join(t.TempDir(), "known_hosts")
	// Hashed hostname at a non-default port exercises the same trust matching
	// used by real operator-generated known_hosts files.
	line := knownhosts.HashHostname(knownhosts.Normalize(listener.Addr().String())) + " " + string(ssh.MarshalAuthorizedKey(pinned.PublicKey()))
	if err := os.WriteFile(path, []byte(line), 0600); err != nil {
		t.Fatal(err)
	}
	callback, err := knownhosts.New(path)
	if err != nil {
		t.Fatal(err)
	}
	algorithms, err := pinnedHostKeyAlgorithms(path, listener.Addr().String(), listener.Addr(), callback)
	if err != nil || !slices.Equal(algorithms, []string{ssh.KeyAlgoED25519}) {
		t.Fatalf("algorithms = %v, error = %v", algorithms, err)
	}
	client, err := ssh.Dial("tcp", listener.Addr().String(), &ssh.ClientConfig{User: "fixture", HostKeyCallback: callback, HostKeyAlgorithms: algorithms, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	client.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	_, wrong, _ := ed25519.GenerateKey(rand.Reader)
	if callback(listener.Addr().String(), listener.Addr(), testHostSigner(t, wrong).PublicKey()) == nil {
		t.Fatal("unpinned replacement key accepted")
	}
}

func TestPinnedHostKeyAlgorithmsPreserveTrust(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	public := testHostSigner(t, key).PublicKey()
	line := knownhosts.Line([]string{"app:22"}, public) + "\n"
	remote := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 22}
	for _, tc := range []struct {
		name, contents, address string
		want                    []string
	}{
		{"RSA uses SHA2", line, "app:22", []string{ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSASHA512}},
		{"wrong host", line, "other:22", nil},
		{"revoked", line + "@revoked " + line, "app:22", nil},
		{"CA permits certificate keys", "@cert-authority " + line, "app:22", []string{ssh.CertAlgoRSASHA256v01, ssh.CertAlgoRSASHA512v01, ssh.CertAlgoECDSA256v01, ssh.CertAlgoECDSA384v01, ssh.CertAlgoECDSA521v01, ssh.CertAlgoED25519v01}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "known_hosts")
			if err := os.WriteFile(path, []byte(tc.contents), 0600); err != nil {
				t.Fatal(err)
			}
			callback, err := knownhosts.New(path)
			if err != nil {
				t.Fatal(err)
			}
			got, err := pinnedHostKeyAlgorithms(path, tc.address, remote, callback)
			if !slices.Equal(got, tc.want) || (err != nil) != (tc.want == nil) {
				t.Fatalf("algorithms = %v, error = %v; want %v", got, err, tc.want)
			}
		})
	}
}
