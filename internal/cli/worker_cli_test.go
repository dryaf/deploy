package cli

import (
	"bytes"
	binarypkg "encoding/binary"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDeclarativeWorkerCLIActualArguments(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "deploy")
	// Fixture binaries also build from exported source trees without Git metadata.
	build := exec.Command("go", "build", "-buildvcs=false", "-o", binary, "../../cmd/deploy")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	for _, args := range [][]string{{"--help"}, {"help"}, {"help", "workers"}, {"workers", "--help"}, {"workers"}, {"help", "backup-worker"}, {"help", "monitor-worker"}, {"help", "notification-worker"}, {"backup-worker", "--help"}, {"monitor-worker", "--help"}, {"notification-worker", "--help"}} {
		command := exec.Command(binary, args...)
		command.Env = append(os.Environ(), "PATH="+dir)
		output, err := command.CombinedOutput()
		if err != nil || !strings.Contains(string(output), "workers setup") {
			t.Fatal("help must expose guided setup without an inventory or SSH", args, string(output), err)
		}
	}
	for _, args := range [][]string{{"workers", "web", "--help"}, {"help", "advanced"}} {
		command := exec.Command(binary, args...)
		command.Env = append(os.Environ(), "PATH="+dir)
		output, err := command.CombinedOutput()
		if err != nil || len(output) == 0 {
			t.Fatal("specialist/web help must be offline and succeed", args, string(output), err)
		}
	}
	helpCommand := exec.Command(binary, "--help")
	helpCommand.Env = append(os.Environ(), "PATH="+dir)
	help, err := helpCommand.CombinedOutput()
	if err != nil || bytes.Count(help, []byte("\n")) > 21 || !strings.Contains(string(help), "Everyday commands:") || !strings.Contains(string(help), "help options") || !strings.Contains(string(help), "help advanced") || strings.Contains(string(help), "recovery-publication-prepare") {
		t.Fatal("root help must group tasks and defer specialist detail", string(help), err)
	}
	file := filepath.Join(dir, "server.yaml")
	sample, err := os.ReadFile("../../examples/workers/monitoring.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, sample, 0600); err != nil {
		t.Fatal(err)
	}
	preview := exec.Command(binary, "workers", "setup", "--dry-run")
	preview.Dir = dir
	preview.Env = append(os.Environ(), "PATH="+dir)
	previewOutput, err := preview.CombinedOutput()
	if err != nil || !bytes.Contains(previewOutput, []byte("deploy@raspberrypi.local")) || bytes.Count(previewOutput, []byte("Signal account")) != 1 {
		t.Fatal("quickstart preview", string(previewOutput), err)
	}
	body := `version: 3
servers:
  manager:
    host: example.test
    user: deploy
    notification_worker: {providers: [telegram]}
    backup_worker:
      sources: [source]
      notifications: {enabled: false}
  source:
    host: source.test
    user: deploy
  status:
    host: example.test
    user: deploy
    notification_worker: {providers: [signal]}
`
	if err := os.WriteFile(file, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"--servers", file, "--dry-run", "notification-worker", "manager", "--json"},
		{"notification-worker", "plan", "manager", "--dry-run", "--servers", file, "--json"},
		{"notification-worker", "qualify", "manager", "--dry-run", "--servers", file, "--json"},
		{"notification-worker", "test", "manager", "--provider", "telegram", "--dry-run", "--servers", file, "--json"},
		{"notification-worker", "--provider=telegram", "test", "manager", "--dry-run", "--servers", file, "--json"},
		{"notification-worker", "apply", "status", "--servers=" + file, "--json", "--dry-run"},
	} {
		command := exec.Command(binary, args...)
		// Any accidental SSH would fail: offline planning needs no external programs.
		command.Env = append(os.Environ(), "PATH="+dir)
		out, err := command.Output()
		if err != nil {
			t.Fatal(args, err)
		}
		var result struct {
			Version int      `json:"version"`
			State   string   `json:"state"`
			Missing []string `json:"missing"`
		}
		if err = json.Unmarshal(out, &result); err != nil || result.Version != 1 || result.State != "needs_input" || len(result.Missing) != 2 {
			t.Fatal(string(out), err)
		}
	}
	for _, op := range []string{"setup", "check", "configure", "status"} {
		command := exec.Command(binary, "workers", op, "manager", "--dry-run", "--servers", file, "--json")
		command.Env = append(os.Environ(), "PATH="+dir)
		output, err := command.Output()
		if err != nil {
			t.Fatal("workers dry-run", op, err)
		}
		var result struct {
			Version int
			Plans   []struct{ Worker, Operation string }
		}
		if err := json.Unmarshal(output, &result); err != nil || result.Version != 1 || len(result.Plans) != 2 {
			t.Fatal("workers must produce one offline result", string(output), err)
		}
		for _, plan := range result.Plans {
			if plan.Operation != op {
				t.Fatal("wrong worker guide operation", plan)
			}
		}
	}
	for _, op := range []string{"setup", "configure"} {
		command := exec.Command(binary, "workers", op, "manager", "--non-interactive", "--servers", file, "--json")
		command.Env = append(os.Environ(), "PATH="+dir)
		output, err := command.Output()
		if err == nil {
			t.Fatal("unattended guide accepted", op)
		}
		var result struct {
			Version     int
			State, Code string
		}
		if decodeErr := json.Unmarshal(output, &result); decodeErr != nil || result.Version != 1 || result.State != "needs_action" {
			t.Fatal("guide error must be one structured result without SSH", string(output), decodeErr)
		}
	}
	if runtime.GOOS == "linux" && (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64") {
		kit := filepath.Join(dir, "kit")
		if err := os.Mkdir(kit, 0700); err != nil {
			t.Fatal(err)
		}
		launcher, err := os.ReadFile("../../packaging/worker-cli/deploy")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(kit, "deploy"), launcher, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Link(binary, filepath.Join(kit, "deploy-linux-"+runtime.GOARCH)); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(dir, "deploy-link")
		if err := os.Symlink(filepath.Join(kit, "deploy"), link); err != nil {
			t.Fatal(err)
		}
		for _, entry := range []string{filepath.Join(kit, "deploy"), link} {
			command := exec.Command(entry, "workers", "setup", "manager", "--servers", file, "--dry-run", "--json")
			output, err := command.Output()
			var result struct {
				Version int
				Plans   []json.RawMessage
			}
			if err != nil || json.Unmarshal(output, &result) != nil || result.Version != 1 || len(result.Plans) != 2 {
				t.Fatal("kit launcher did not forward exact arguments through the target binary", string(output), err)
			}
		}
	}
	for _, op := range []string{"qualify", "activate", "run"} {
		command := exec.Command(binary, "backup-worker", op, "manager", "--dry-run", "--servers", file, "--json")
		command.Env = append(os.Environ(), "PATH="+dir)
		out, err := command.Output()
		if err != nil {
			t.Fatal(op, err)
		}
		var plan struct {
			Worker, Operation string
			Version           int
		}
		if err = json.Unmarshal(out, &plan); err != nil || plan.Version != 1 || plan.Worker != "backup-worker" || plan.Operation != op {
			t.Fatal(string(out), err)
		}
	}
	for _, kind := range []string{"backup-worker", "notification-worker"} {
		command := exec.Command(binary, "--servers", file, "--dry-run", kind, "source", "--json")
		command.Env = append(os.Environ(), "PATH="+dir)
		out, err := command.Output()
		if err != nil {
			t.Fatal("offline omission", err)
		}
		var result struct {
			Version int    `json:"version"`
			Omitted bool   `json:"omitted"`
			Code    string `json:"code"`
		}
		if err = json.Unmarshal(out, &result); err != nil || result.Version != 1 || !result.Omitted || result.Code != "declaration_omitted" {
			t.Fatal("omission preview", string(out), err)
		}
	}
	command := exec.Command(binary, "--servers", file, "--non-interactive", "notification-worker", "manager")
	output, err := command.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "token_file") || !strings.Contains(string(output), "chat_id_file") {
		t.Fatal("unattended command did not report missing fields", string(output), err)
	}
	command = exec.Command(binary, "--servers", file, "--non-interactive", "notification-worker", "qualify", "manager", "--json")
	command.Env = append(os.Environ(), "PATH="+dir)
	output, err = command.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "operator observations") {
		t.Fatal("unattended qualification prompted or ran SSH", string(output), err)
	}
	v2 := filepath.Join(dir, "server-v2.yaml")
	if err = os.WriteFile(v2, []byte("version: 2\nservers:\n  manager: {host: example.test, user: deploy}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"--servers", v2, "--dry-run", "backup-worker", "activate", "manager"},
		{"--servers", v2, "--dry-run", "backup-worker", "run", "manager"},
		{"--servers", file, "--dry-run", "backup-worker", "activate", "--config", "/private/runtime.json", "manager"},
	} {
		command = exec.Command(binary, args...)
		command.Env = append(os.Environ(), "PATH="+dir)
		output, err = command.CombinedOutput()
		if err != nil || !strings.Contains(string(output), "[DRY] backup-worker "+args[4]) {
			t.Fatal("legacy worker routing changed", string(output), err)
		}
	}
	probe, err := exec.Command(binary, "notification-worker", "__managed-bootstrap-probe").Output()
	if err != nil {
		t.Fatal("native bootstrap capability", err)
	}
	var capability struct {
		Bootstrap int `json:"bootstrap"`
	}
	if err = json.Unmarshal(probe, &capability); err != nil || capability.Bootstrap != 1 {
		t.Fatal("bootstrap capability missing", string(probe), err)
	}
	var request bytes.Buffer
	private := []byte(`{"version":1,"worker":"invalid","inputs":{"token":"Zml4dHVyZS1zZWNyZXQ="}}`)
	if err = binaryWriteFrame(&request, private); err != nil {
		t.Fatal(err)
	}
	control := exec.Command(binary, "__worker_control")
	control.Stdin = &request
	reply, err := control.Output()
	if err != nil {
		t.Fatal("native control response", err)
	}
	if len(reply) < 4 || int(binarypkg.BigEndian.Uint32(reply[:4])) != len(reply)-4 || bytes.Contains(reply, []byte("fixture-secret")) || bytes.Contains(reply, []byte("Zml4dHVyZS1zZWNyZXQ=")) {
		t.Fatal("invalid or unredacted native control response")
	}
	var failure struct {
		Version int    `json:"version"`
		Code    string `json:"code"`
	}
	if err = json.Unmarshal(reply[4:], &failure); err != nil || failure.Version != 1 || failure.Code != "operation_failed" {
		t.Fatal("control rejected request incorrectly", string(reply[4:]), err)
	}
	after, _ := os.ReadFile(file)
	if string(after) != body {
		t.Fatal("preview changed inventory")
	}
}

func binaryWriteFrame(b *bytes.Buffer, body []byte) error {
	if err := binarypkg.Write(b, binarypkg.BigEndian, uint32(len(body))); err != nil {
		return err
	}
	_, err := b.Write(body)
	return err
}
