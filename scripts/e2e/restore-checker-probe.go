//go:build ignore

// Disposable restore-checker adversary; the actual application remains /todo.
package main

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"
)

func main() {
	if len(os.Args) != 2 {
		panic("one checker mode required")
	}
	mode := os.Args[1]
	if mode == "no-op" {
		fmt.Println(`{"schema":1,"input_sha256":"0000000000000000000000000000000000000000000000000000000000000000","application_started":true,"query_ok":true}`)
		return
	}
	output, err := exec.Command("/todo", "--verify-restore").Output()
	if err != nil {
		os.Exit(1)
	}
	if mode == "malformed" {
		fmt.Print("{")
		return
	}
	var result map[string]any
	if json.Unmarshal(output, &result) != nil {
		panic("application checker output invalid")
	}
	switch mode {
	case "wrong-input":
		result["input_sha256"] = strings.Repeat("f", 64)
	case "no-startup":
		result["application_started"] = false
	case "no-query":
		result["query_ok"] = false
	case "wrong-schema":
		result["schema"] = 99
	case "unknown-field":
		result["unexpected"] = "must be rejected"
	case "sandbox":
		for _, path := range []string{"/home/podman/.ssh/authorized_keys", "/home/podman/operator/token", "/home/podman/apps/todo/data/todo.db"} {
			if _, err := os.ReadFile(path); !os.IsNotExist(err) {
				panic("unexpected host input visibility")
			}
		}
		if err := os.WriteFile("/e2e-outside-write", []byte("forbidden"), 0600); err == nil {
			panic("writable checker root")
		}
		status, err := os.ReadFile("/proc/self/status")
		if err != nil || !strings.Contains(string(status), "CapEff:\t0000000000000000") {
			panic("checker capabilities")
		}
		if connection, err := net.DialTimeout("tcp", "app:8080", time.Second); err == nil {
			connection.Close()
			panic("checker reached production network")
		}
		if err := os.WriteFile("/restore/checker-owned-canary", []byte("only the independent copy is writable"), 0600); err != nil {
			panic("checker copy is not writable")
		}
	default:
		panic("unknown checker mode")
	}
	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		panic(err)
	}
}
