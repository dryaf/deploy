//go:build imageintegration

package deployment

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/config"
	deploytransport "github.com/dryaf/deploy/internal/transport"
)

// Exercise the configured production health command in real candidate containers
// for both release modes. The probe always reaches the actual application's HTTP
// listener; only its readiness predicate is deliberately delayed or flapping.
func verifyActualReadiness(t *testing.T, original config.Config, runner ReleaseRunner, probe string) {
	t.Helper()
	raw, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	var candidate config.Config
	if err = json.Unmarshal(raw, &candidate); err != nil {
		t.Fatal(err)
	}
	var target, service string
	changeEnv(&candidate, func(e *config.Environment) { target = e.Dir; service = e.Quadlet.ServiceName })
	deploy := func(c config.Config) error {
		n, e := config.Normalize(c, "prod")
		if e != nil {
			return e
		}
		if c.Deployment.Mode == config.ModeBinary {
			p, e := planBinaryRelease(n, "readiness", "")
			if e != nil {
				return e
			}
			return executeBinaryRelease(p, runner)
		}
		p, e := planImageRelease(n, "readiness", "")
		if e != nil {
			return e
		}
		return executeImageRelease(p, runner)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	configHome := os.Getenv("XDG_CONFIG_HOME")
	if configHome == "" {
		configHome = filepath.Join(home, ".config")
	}
	unit := filepath.Join(configHome, "containers/systemd", service+".container")
	before, err := os.ReadFile(unit)
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(target, "readiness-probe")
	if err = os.Mkdir(marker, 0700); err != nil {
		t.Fatal(err)
	}
	script := `n=$(cat /probe/count 2>/dev/null || echo 0); n=$((n+1)); echo "$n" > /probe/count; ` + probe + ` || exit 1; [ "$n" -ge 4 ]`
	changeEnv(&candidate, func(e *config.Environment) {
		e.Quadlet.Volumes = append(e.Quadlet.Volumes, marker+":/probe:rw")
		e.Quadlet.HealthCmd = "sh -c " + deploytransport.ShellQuote(script)
		e.Quadlet.HealthTimeout = "12s"
		e.Quadlet.HealthInterval = "200ms"
		e.Quadlet.HealthStableFor = "600ms"
		e.Quadlet.HealthSuccesses = 3
	})
	started := time.Now()
	if err = deploy(candidate); err != nil {
		counter, _ := os.ReadFile(filepath.Join(marker, "count"))
		t.Fatal("delayed actual readiness did not converge", err, "actual probe counter", string(counter))
	}
	if time.Since(started) < 600*time.Millisecond {
		t.Fatal("stable-health interval skipped")
	}
	count, err := os.ReadFile(filepath.Join(marker, "count"))
	if err != nil {
		t.Fatal(err)
	}
	value, err := strconv.Atoi(strings.TrimSpace(string(count)))
	if err != nil || value < 6 {
		t.Fatal("readiness did not require consecutive real observations", string(count), err)
	}
	good, err := os.ReadFile(unit)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(good, before) {
		t.Fatal("candidate health configuration was not installed")
	}
	// Use a separate, retained counter because rollback removes the failed
	// candidate container. This independent oracle proves alternating observations.
	flap := filepath.Join(target, "readiness-flap")
	if err = os.Mkdir(flap, 0700); err != nil {
		t.Fatal(err)
	}
	changeEnv(&candidate, func(e *config.Environment) {
		e.Quadlet.Volumes[len(e.Quadlet.Volumes)-1] = flap + ":/probe:rw"
		e.Quadlet.HealthCmd = "sh -c " + deploytransport.ShellQuote(`n=$(cat /probe/count 2>/dev/null || echo 0); n=$((n+1)); echo "$n" > /probe/count; `+probe+` || exit 1; [ "$((n%2))" -eq 0 ]`)
		e.Quadlet.HealthTimeout = "4s"
	})
	started = time.Now()
	err = deploy(candidate)
	if err == nil || !strings.Contains(err.Error(), "readiness") {
		t.Fatal("flapping health was committed or failed elsewhere", err)
	}
	if time.Since(started) > 45*time.Second {
		t.Fatal("readiness/rollback exceeded bounded deadline")
	}
	count, err = os.ReadFile(filepath.Join(flap, "count"))
	if err != nil {
		t.Fatal(err)
	}
	value, err = strconv.Atoi(strings.TrimSpace(string(count)))
	if err != nil || value < 4 {
		t.Fatal("insufficient alternating real probes", string(count), err)
	}
	after, err := os.ReadFile(unit)
	if err != nil || !bytes.Equal(after, good) {
		t.Fatal("failed readiness did not restore exact predecessor", err)
	}
	if _, err = runner.SSH(config.Environment{}, "podman exec "+deploytransport.ShellQuote("systemd-"+service)+" "+probe); err != nil {
		t.Fatal("rollback did not restore actual HTTP service", err)
	}
	if err = deploy(original); err != nil {
		t.Fatal("original configuration did not remain deployable", err)
	}
	t.Log("DEP-11", original.Deployment.Mode, "actual delayed and alternating HTTP readiness respects consecutive successes, stability, timeout and exact rollback")
}
