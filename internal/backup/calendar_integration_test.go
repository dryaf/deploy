//go:build linux && backupintegration

package backup

import (
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/testutil"
	"github.com/dryaf/deploy/internal/testutil/configfixture"
)

// The independent oracle is systemd's installed calendar parser against the
// exact production-generated timer. Explicit UTC expectations catch matching
// errors in the producer's maintenance scheduler and unit generation alike.
func TestBackupSystemdCalendarIntegration(t *testing.T) {
	if _, err := exec.LookPath("systemd-analyze"); err != nil {
		t.Fatal("systemd calendar oracle required", err)
	}
	cases := []struct {
		name, schedule, base string
		want                 []string
	}{
		{"hourly-month", "hourly", "2026-04-30 23:30:00", []string{"2026-05-01 00:00:00", "2026-05-01 01:00:00", "2026-05-01 02:00:00"}},
		{"hourly-year", "hourly", "2026-12-31 23:30:00", []string{"2027-01-01 00:00:00", "2027-01-01 01:00:00", "2027-01-01 02:00:00"}},
		{"hourly-leap-day", "hourly", "2028-02-28 23:30:00", []string{"2028-02-29 00:00:00", "2028-02-29 01:00:00", "2028-02-29 02:00:00"}},
		{"hourly-spring", "hourly", "2026-03-29 00:30:00", []string{"2026-03-29 01:00:00", "2026-03-29 02:00:00", "2026-03-29 03:00:00"}},
		{"hourly-autumn", "hourly", "2026-10-25 00:30:00", []string{"2026-10-25 01:00:00", "2026-10-25 02:00:00", "2026-10-25 03:00:00"}},
		{"daily-spring", "daily", "2026-03-28 22:30:00", []string{"2026-03-28 23:00:00", "2026-03-29 22:00:00", "2026-03-30 22:00:00"}},
		{"daily-autumn", "daily", "2026-10-24 21:30:00", []string{"2026-10-24 22:00:00", "2026-10-25 23:00:00", "2026-10-26 23:00:00"}},
		{"daily-year", "daily", "2026-12-31 22:30:00", []string{"2026-12-31 23:00:00", "2027-01-01 23:00:00", "2027-01-02 23:00:00"}},
		{"weekly-spring", "weekly", "2026-03-22 22:30:00", []string{"2026-03-22 23:00:00", "2026-03-29 22:00:00", "2026-04-05 22:00:00"}},
		{"weekly-autumn", "weekly", "2026-10-18 21:30:00", []string{"2026-10-18 22:00:00", "2026-10-25 23:00:00", "2026-11-01 23:00:00"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			policy := configfixture.WorkerPolicy(t)
			policy.Schedule = tc.schedule
			policy.Timezone = "Europe/Vienna"
			paths := WorkerUnitPaths{Home: "/home/podman", Config: "/home/podman/config/runtime.json", State: "/home/podman/state", Archive: policy.Storage.Path, Keys: "/home/podman/keys", RelayState: "/home/podman/relay", RelaySocket: "/home/podman/socket"}
			image := "example.test/deploy@sha256:" + strings.Repeat("a", 64)
			units, err := renderWorkerUnits(WorkerInstallation{Policy: policy}, paths, image, image)
			testutil.Must(t, err)
			unit := units["deploy-backup.timer"]
			calendar := ""
			for _, line := range strings.Split(unit, "\n") {
				if value, ok := strings.CutPrefix(line, "OnCalendar="); ok {
					calendar = value
				}
			}
			if calendar == "" || !strings.Contains(unit, "Persistent=true\n") {
				t.Fatal("missing production calendar/persistence")
			}
			cmd := exec.Command("systemd-analyze", "calendar", "--base-time="+tc.base+" UTC", "--iterations=3", calendar)
			cmd.Env = append(os.Environ(), "TZ=UTC", "LC_ALL=C", "SYSTEMD_COLORS=0")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("systemd calendar: %v: %s", err, out)
			}
			re := regexp.MustCompile(`(?m)^\s*(?:Next elapse|Iteration #[0-9]+): [A-Za-z]{3} ([0-9-]+ [0-9:]+) UTC$`)
			got := []string{}
			for _, match := range re.FindAllStringSubmatch(string(out), -1) {
				got = append(got, match[1])
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("systemd calendar got %v want %v: %s", got, tc.want, out)
			}
			now, err := time.Parse("2006-01-02 15:04:05", tc.base)
			testutil.Must(t, err)
			for _, want := range tc.want {
				next, err := nextBackupOccurrence(policy, now)
				testutil.Must(t, err)
				if next.UTC().Format("2006-01-02 15:04:05") != want {
					t.Fatalf("maintenance scheduler got %v want %s", next, want)
				}
				now = next.Add(time.Second)
			}
		})
	}
}
