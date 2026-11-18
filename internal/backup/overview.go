package backup

import (
	"context"
	"database/sql"
	"sort"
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
	Run       *WorkerRun
	Truncated bool
}

func readSetupOverview(ctx context.Context, tx *sql.Tx, control ArchiveControl, freshness string) (*SetupOverview, error) {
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
	var run WorkerRun
	if err := backupEvaluationMeta(tx, "run", &run); err == nil {
		o.Run = &run
	} else if err != sql.ErrNoRows {
		return nil, err
	}
	return o, ctx.Err()
}
