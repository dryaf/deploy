//go:build linux && monitorintegration

package monitor

import (
	"context"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/config"
	"golang.org/x/sys/unix"
)

// This runs only after the disposable VM has proved actual counter warmup and
// reboot handling. Pressure changes real /proc observations, never their values.
func TestMonitorVMResourceThresholds(t *testing.T) {
	_ = vmMonitorRuntime(t) // Refuse pressure outside the owned isolated VM.
	initial := hostObservation("local/host")
	memoryBase := initial.Values["memory_percent"]
	if !initial.OK || memoryBase >= 60 {
		t.Fatal("VM not ready for bounded resource pressure", initial)
	}
	var total int64
	raw, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 1 && fields[0] == "MemTotal:" {
			value, e := strconv.ParseInt(fields[1], 10, 64)
			if e != nil {
				t.Fatal(e)
			}
			total = value * 1024
		}
	}
	if total < 1<<30 || total > 4<<30 {
		t.Fatal("resource fixture expects a dedicated 1–4 GiB guest", total)
	}
	var duty atomic.Int64
	done := make(chan struct{})
	var workers sync.WaitGroup
	previous := runtime.GOMAXPROCS(runtime.NumCPU())
	defer runtime.GOMAXPROCS(previous)
	for i := 0; i < runtime.NumCPU(); i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for {
				start := time.Now()
				until := start.Add(40 * time.Millisecond * time.Duration(duty.Load()) / 100)
				for time.Now().Before(until) {
				}
				delay := time.Until(start.Add(40 * time.Millisecond))
				if delay < 0 {
					delay = 0
				}
				select {
				case <-done:
					return
				case <-time.After(delay):
				}
			}
		}()
	}
	defer func() { close(done); workers.Wait() }()
	for _, series := range []string{"cpu_percent", "memory_percent"} {
		t.Run(series, func(t *testing.T) {
			r := vmMonitorRuntime(t)
			cpuHigh, cpuLow := 70.0, 20.0
			memoryHigh, memoryLow := memoryBase+15, memoryBase+7.5
			r.Policy.HostThresholds = map[string]config.MonitorThreshold{
				"cpu_percent":    {Above: &cpuHigh, RecoverBelow: &cpuLow, BreachCount: 2, RecoveryCount: 2, Severity: "critical"},
				"memory_percent": {Above: &memoryHigh, RecoverBelow: &memoryLow, BreachCount: 2, RecoveryCount: 2, Severity: "critical"},
			}
			if err := config.NormalizeMonitor(&r.Policy); err != nil {
				t.Fatal(err)
			}
			if err := r.Validate(); err != nil {
				t.Fatal(err)
			}
			root := vmMonitorRoot + "-" + series
			state, err := Open(root, true, r)
			if err != nil {
				t.Fatal(err)
			}
			state.Close()
			sample := func() State {
				t.Helper()
				time.Sleep(5100 * time.Millisecond)
				if err := Cycle(context.Background(), root, r, Collector{}); err != nil {
					t.Fatal(err)
				}
				store, err := Open(root, false, r)
				if err != nil {
					t.Fatal(err)
				}
				defer store.Close()
				return store.State
			}
			sample()
			sample() // CPU warmup is unknown; two measured samples establish health.
			healthy := sample()
			for key := range r.Policy.HostThresholds {
				if value := healthy.Subjects["local/host/"+key]; value.Condition != "ok" || value.Incident != "" {
					t.Fatal("unhealthy pressure baseline", key, value)
				}
			}
			key := "local/host/" + series
			other := "local/host/memory_percent"
			if series == "memory_percent" {
				other = "local/host/cpu_percent"
			}
			threshold := r.Policy.HostThresholds[series]
			var allocation []byte
			defer func() {
				duty.Store(0)
				if allocation != nil {
					_ = unix.Munmap(allocation)
				}
			}()
			if series == "cpu_percent" {
				duty.Store(90)
			} else {
				size := int(total/4) &^ 4095
				allocation, err = unix.Mmap(-1, 0, size, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_PRIVATE|unix.MAP_ANON)
				if err != nil {
					t.Fatal(err)
				}
				for offset := 0; offset < len(allocation); offset += 4096 {
					allocation[offset] = 1
				}
			}
			first := sample()
			if first.Subjects[key].Incident != "" || first.Baseline["local/host"].Values[series] <= *threshold.Above {
				t.Fatal("first real breach ignored debounce or pressure missing", first)
			}
			breached := sample()
			incident := breached.Subjects[key].Incident
			if incident == "" || breached.Subjects[key].Condition != "critical" || breached.Subjects[other].Condition != "ok" {
				t.Fatal("resource breach was not independent", breached)
			}
			if series == "cpu_percent" {
				duty.Store(45)
			} else {
				half := (len(allocation) / 2) &^ 4095
				if err := unix.Madvise(allocation[half:], unix.MADV_DONTNEED); err != nil {
					t.Fatal(err)
				}
			}
			for i := 0; i < 2; i++ {
				middle := sample()
				value := middle.Baseline["local/host"].Values[series]
				if value <= *threshold.RecoverBelow || value >= *threshold.Above || middle.Subjects[key].Incident != incident || middle.Subjects[key].Condition != "critical" {
					t.Fatal("dead-band pressure or retained incident incorrect", value, middle.Subjects[key])
				}
			}
			if series == "cpu_percent" {
				duty.Store(0)
			} else {
				if err := unix.Munmap(allocation); err != nil {
					t.Fatal(err)
				}
				allocation = nil
			}
			recovery := sample()
			if recovery.Subjects[key].Incident != incident || recovery.Baseline["local/host"].Values[series] >= *threshold.RecoverBelow {
				t.Fatal("first real recovery ignored debounce or pressure retained", recovery)
			}
			recovered := sample()
			if recovered.Subjects[key].Condition != "ok" || recovered.Subjects[key].Incident != "" || recovered.Subjects[other].Condition != "ok" || recovered.Reservation != healthy.Reservation {
				t.Fatal("recovery changed identity or cleared unrelated pressure", recovered)
			}
			t.Log("MON-06 real", series, "pressure/dead-band/recovery preserved debounce, subject identity and independent resource state")
		})
	}
}
