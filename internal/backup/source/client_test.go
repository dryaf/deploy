package source

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRestrictedSourceTrustPathUsesOpenSSHQuoting(t *testing.T) {
	known := filepath.Join(t.TempDir(), `known hosts"file`)
	cmd := restrictedSourceCommand(WorkerSource{Host: "fixture.invalid", User: "fixture", Port: 22, KnownHosts: known}, time.Second)
	args := append([]string{"-G"}, cmd.Args[1:]...)
	out, err := exec.Command(cmd.Path, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("OpenSSH rejected a literal trust path: %v: %s", err, out)
	}
	if !strings.Contains(string(out), "\nuserknownhostsfile "+known+"\n") {
		t.Fatal("OpenSSH changed restricted source trust path", string(out))
	}
}
