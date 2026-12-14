package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func checkPriorSignalUnit(t *testing.T, path string, validate func(string) error) {
	t.Helper()
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	legacy := strings.Replace(string(current), "\nLockPersonality=true", "\nRestrictSUIDSGID=true\nLockPersonality=true", 1)
	if legacy == string(current) || strings.Contains(string(current), "RestrictSUIDSGID") {
		t.Fatal("unexpected installed Signal template")
	}
	if err := validate(managedDigest([]byte(legacy))); err != nil {
		t.Fatal("prior Signal template rejected", err)
	}
	if err := validate(managedDigest([]byte(legacy + "RestartSec=20\n"))); err == nil {
		t.Fatal("modified Signal template accepted")
	}
}

func TestNotificationVerificationUnitPathsAndSystemd(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home %percent $literal")
	p := ServicePaths{Executable: filepath.Join(home, "bin/deploy"), Config: filepath.Join(home, "config/runtime.json"), State: filepath.Join(home, "state")}
	p.Socket = filepath.Join(p.State, "api.sock")
	p.DeniedPaths = []string{filepath.Join(home, "archive"), filepath.Join(home, "source-keys")}
	if err := os.MkdirAll(filepath.Dir(p.Executable), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Executable, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	unit, err := RenderVerificationService(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{"serve --local --verification", "RestrictAddressFamilies=AF_UNIX\n", "UMask=0077", "KillMode=control-group", "NoNewPrivileges=true", "CapabilityBoundingSet=\n", "AmbientCapabilities=\n", "PrivateUsers=true", "PrivateDevices=true", "InaccessiblePaths=-%t/podman -%t/docker.sock", "ReadWritePaths=" + systemdPath(p.State)} {
		if !strings.Contains(unit, fragment) {
			t.Fatal("missing restriction", fragment, unit)
		}
	}
	if strings.Contains(unit, "RestrictSUIDSGID=true") {
		t.Fatal("service sandbox blocks the required openat2 syscall")
	}
	for _, path := range p.DeniedPaths {
		if !strings.Contains(unit, "InaccessiblePaths="+systemdPath("-"+path)) {
			t.Fatal("missing source exclusion")
		}
	}
	if strings.Contains(unit, "AF_INET") || !strings.Contains(unit, "$$literal") || !strings.Contains(unit, "%%percent") {
		t.Fatal("unexpected permissions or expansions", unit)
	}
	analyzer, err := exec.LookPath("systemd-analyze")
	if err != nil {
		t.Skip("systemd analyzer unavailable")
	}
	path := filepath.Join(root, "deploy-notification-worker.service")
	if err := os.WriteFile(path, []byte(unit), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(analyzer, "--user", "verify", "--man=no", path)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("invalid native verification unit: %v\n%s", err, output)
	}
}

func TestNotificationVerificationUnitRejectsWritableRuntimeAndInjection(t *testing.T) {
	base := ServicePaths{Executable: "/private/bin/deploy", Config: "/private/config/runtime.json", State: "/private/state", Socket: "/private/state/api.sock"}
	for _, change := range []func(*ServicePaths){
		func(p *ServicePaths) { p.State = "/" },
		func(p *ServicePaths) { p.Executable = p.State + "/deploy" },
		func(p *ServicePaths) { p.Config = p.State + "/runtime.json" },
		func(p *ServicePaths) { p.Socket = "/private/other/api.sock" },
		func(p *ServicePaths) { p.Socket = p.State },
		func(p *ServicePaths) { p.Config = "/private/../runtime.json" },
		func(p *ServicePaths) { p.Config = "/private/config\nExecStart=/bin/false" },
		func(p *ServicePaths) { p.Config = p.Executable },
		func(p *ServicePaths) { p.DeniedPaths = []string{"/private"} },
		func(p *ServicePaths) { p.DeniedPaths = []string{p.State + "/api.sock"} },
		func(p *ServicePaths) { p.DeniedPaths = []string{"/private/archive\nOther=value"} },
	} {
		p := base
		change(&p)
		if _, err := RenderVerificationService(p); err == nil {
			t.Fatal("unsafe service paths accepted", p)
		}
	}
}
