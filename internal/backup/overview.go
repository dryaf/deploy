package backup

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/dryaf/deploy/internal/safefs"
)

func InspectOverview(ctx context.Context, home string) (SetupObservation, error) {
	root, err := safefs.Open(home)
	if err != nil {
		return SetupObservation{}, err
	}
	defer root.Close()
	lease, err := root.Lock(".local/state/deploy/locks/backup-worker-setup.lock", false, false)
	if err != nil {
		return SetupObservation{}, err
	}
	defer lease.Close()
	return inspectSetupForReviewLocked(ctx, root, home, false, true)
}

// SetupOverview contains observation data only. It is attached privately to the
// existing setup inspection, so its ownership/identity checks and read-only SQL
// transaction remain the authority. It grants no snapshot availability or restore
// claim from a successful capture timestamp.
type SetupOverview struct {
	Instances []ExpectedInstance
	Freshness time.Duration
	Truncated bool
}

func readSetupOverview(ctx context.Context, control ArchiveControl, freshness string) (*SetupOverview, error) {
	o := &SetupOverview{}
	o.Freshness, _ = time.ParseDuration(freshness)
	keys := make([]string, 0, len(control.Instances))
	for key := range control.Instances {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		instance := control.Instances[key]
		if instance.Retired {
			continue
		}
		if len(o.Instances) == 256 {
			o.Truncated = true
			break
		}
		o.Instances = append(o.Instances, instance)
	}
	return o, ctx.Err()
}

// RunObservation excludes source IDs, paths and raw diagnostic text.
type RunObservation struct {
	State    string    `json:"state"`
	At       time.Time `json:"at"`
	Captured int       `json:"captured"`
	Failures int       `json:"failures"`
	Reason   string    `json:"reason,omitempty"`
}

func observeAttempt(r WorkerRun, now time.Time) *RunObservation {
	o := &RunObservation{State: "unfinished", At: r.StartedAt, Captured: r.Captured, Failures: len(r.Failures)}
	if r.StartedAt.After(now) {
		o.State = "unknown"
		o.Reason = "Check the worker clock"
		return o
	}
	if r.FinishedAt.IsZero() {
		return o
	}
	o.At = r.FinishedAt
	if r.FinishedAt.After(now) || r.FinishedAt.Before(r.StartedAt) {
		o.State = "unknown"
		o.Reason = "Check the worker clock"
		return o
	}
	if r.Complete && o.Failures == 0 {
		o.State = "succeeded"
		return o
	}
	o.State = "failed"
	o.Reason = "Capture or verification failed"
	for _, reason := range r.Failures {
		switch {
		case reason == "no active database snapshots completed":
			o.Reason = "No databases captured. Check the application backup opt-in and release it"
			return o
		case strings.HasPrefix(reason, "source inventory unavailable"):
			o.Reason = "Could not verify the source inventory"
		case strings.HasPrefix(reason, "snapshot validation failed"):
			if o.Reason == "Capture or verification failed" {
				o.Reason = "Snapshot validation failed"
			}
		}
	}
	return o
}
