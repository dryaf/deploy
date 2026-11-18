package workerctl

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/dryaf/deploy/internal/config"
)

// Setup observes at the configured cadence. Fast manual invocations cannot
// manufacture consecutive evidence or bypass the CPU counter warm-up.
func (c CLI) observeMonitoringSetup(ctx context.Context, v Invocation, inv config.ServerInventory) error {
	m := inv.Servers[v.Server].Desired.Monitor
	interval, err := time.ParseDuration(m.Interval)
	if err != nil {
		return err
	}
	attempts := max(3, m.FailureCount+1, m.RecoveryCount+1)
	if time.Duration(attempts-1)*interval > 10*time.Minute {
		return fmt.Errorf("initial evidence needs several configured intervals; run monitoring manually, then return to qualification")
	}
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			fmt.Fprintf(c.Out, "Waiting %s for the next monitoring sample (%d/%d). Ctrl-C keeps setup progress.\n", interval, attempt+1, attempts)
			timer := time.NewTimer(interval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
		// Starting the guide after a manual observation may leave one partial
		// interval. Inspect first and retain all existing progress.
		var captured bytes.Buffer
		child := c
		child.Out = &captured
		options := v.Options
		options.JSON = true
		if err = child.Run(ctx, "monitor-worker", []string{"status", v.Server}, options); err != nil {
			return err
		}
		var result ControlResult
		if err = json.Unmarshal(captured.Bytes(), &result); err != nil {
			return err
		}
		if result.Monitor != nil && result.Monitor.Status != nil {
			status := result.Monitor.Status
			ready := len(status.Subjects) > 0 && !status.Stale
			for _, subject := range status.Subjects {
				if subject.Condition == "unknown" {
					ready = false
				}
			}
			if ready {
				fmt.Fprintln(c.Out, "Every monitoring probe has current evidence. Review status and continue to qualification.")
				return nil
			}
			if elapsed := time.Since(status.State.LastCycle); !status.State.LastCycle.IsZero() && elapsed < interval {
				wait := interval - elapsed
				fmt.Fprintf(c.Out, "Next monitoring sample is due in %s.\n", wait.Round(time.Second))
				timer := time.NewTimer(wait)
				select {
				case <-ctx.Done():
					timer.Stop()
					return ctx.Err()
				case <-timer.C:
				}
			}
		}
		if err = c.Run(ctx, "monitor-worker", []string{"run", v.Server}, v.Options); err != nil {
			return err
		}
	}
	// Qualification performs the exact final current-subject check; readiness
	// is never inferred from a fixed number of subprocess invocations.
	return nil
}
