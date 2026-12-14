//go:build ignore

// Send real SSH channel requests, including a positive administrator control.
// OpenSSH's CLI does not wait for an agent-forwarding refusal acknowledgement.
package main

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strconv"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

type target struct {
	Host  string `json:"host"`
	Port  int    `json:"port"`
	User  string `json:"user"`
	Key   string `json:"key_file"`
	Known string `json:"known_hosts_file"`
}

func main() {
	if len(os.Args) != 4 {
		panic("monitor, backup and administrator transport required")
	}
	for index, name := range []string{"monitor", "backup", "administrator"} {
		var cfg target
		must(json.Unmarshal([]byte(os.Args[index+1]), &cfg))
		raw, err := os.ReadFile(cfg.Key)
		must(err)
		key, err := ssh.ParsePrivateKey(raw)
		must(err)
		trust, err := knownhosts.New(cfg.Known)
		must(err)
		address := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
		for _, request := range []string{"auth-agent-req@openssh.com", "x11-req"} {
			conn, err := net.DialTimeout("tcp", address, 3*time.Second)
			must(err)
			must(conn.SetDeadline(time.Now().Add(8 * time.Second)))
			clientConn, channels, requests, err := ssh.NewClientConn(conn, address, &ssh.ClientConfig{User: cfg.User, Auth: []ssh.AuthMethod{ssh.PublicKeys(key)}, HostKeyCallback: trust, HostKeyAlgorithms: []string{ssh.KeyAlgoED25519}, Timeout: 3 * time.Second})
			must(err)
			client := ssh.NewClient(clientConn, channels, requests)
			session, err := client.NewSession()
			must(err)
			var payload []byte
			if request == "x11-req" {
				payload = ssh.Marshal(struct {
					Single   bool
					Protocol string
					Cookie   string
					Screen   uint32
				}{false, "MIT-MAGIC-COOKIE-1", "00000000000000000000000000000000", 0})
			}
			accepted, err := session.SendRequest(request, true, payload)
			must(err)
			session.Close()
			client.Close()
			if accepted != (name == "administrator") {
				panic(fmt.Sprintf("%s %s accepted=%v", name, request, accepted))
			}
			kind := "agent"
			if request == "x11-req" {
				kind = "x11"
			}
			if name != "administrator" {
				fmt.Println(name + "-no-" + kind + "-forwarding")
			}
		}
	}
}
func must(err error) {
	if err != nil {
		panic(err)
	}
}
