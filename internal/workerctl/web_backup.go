package workerctl

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/dryaf/deploy/internal/backup"
	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/workerweb"
)

func overviewBackup(ctx context.Context, name string, d config.DesiredWorkers, f TargetFacts, w workerweb.Worker) (workerweb.Worker, []workerweb.Backup, []string) {
	w.Service = webService(ctx, "deploy-backup.timer")
	o, err := backup.InspectOverview(ctx, f.Home)
	if err != nil {
		w.Detail = "Retained backup evidence is unavailable or busy. Check terminal status."
		return w, nil, nil
	}
	w.State = o.Stage
	w.ObservedAt = time.Now().UTC()
	w.ValidUntil = w.ObservedAt.Add(45 * time.Second)
	w.Detail = "Backup setup: " + strings.ReplaceAll(o.Installation, "-", " ") + ". Schedule: " + o.Schedule + " (" + o.Timezone + ")."
	if o.Stage != "complete" || o.Installation != "active" || len(o.PendingQualification) > 0 {
		w.State = "qualification_or_setup_pending"
		w.Condition = "paused"
	} else if w.Service == "active" {
		w.State = "schedule_active"
		w.Condition = "ok"
	}
	items := []workerweb.Backup{}
	notes := []string{}
	if o.Overview != nil {
		for _, i := range o.Overview.Instances {
			b := workerweb.Backup{Server: i.Alias, Application: i.Service, LastSuccess: i.LastSuccess, Condition: "unknown"}
			if !i.LastSuccess.IsZero() && !i.LastSuccess.After(w.ObservedAt) && o.Overview.Freshness > 0 {
				b.ValidUntil = i.LastSuccess.Add(o.Overview.Freshness)
				if b.ValidUntil.After(w.ObservedAt) {
					b.Condition = "ok"
				} else {
					b.Condition = "warning"
				}
			}
			items = append(items, b)
			if w.Condition == "ok" && b.Condition != "ok" {
				w.Condition = b.Condition
			}
		}
		if o.Overview.Run != nil {
			r := o.Overview.Run
			if r.Complete {
				w.Detail += " Last run: " + strconv.Itoa(r.Captured) + " captured, " + strconv.Itoa(len(r.Failures)) + " failed."
				if len(r.Failures) > 0 {
					w.Condition = "warning"
				}
			} else {
				w.Detail += " A backup run is unfinished; inspect its actual outcome."
				w.Condition = "unknown"
			}
		}
		if o.Overview.Truncated {
			notes = append(notes, "Only the first 256 active backup instances are shown.")
		}
	}
	if w.Condition == "ok" && len(items) == 0 {
		w.Condition = "unknown"
		w.Detail += " No active database capture evidence is available."
	}
	if !config.WorkerEnabled(d.Backup.Enabled) {
		w.Condition = "paused"
		w.State = "disabled_in_declaration"
	}
	declared := backupDesired(d)
	hash, _ := declared.Fingerprint()
	if o.DesiredHash != "" && o.DesiredHash != hash {
		w.Condition = "unknown"
		w.State = "declaration_changed"
		w.Detail += " Inventory policy differs from the retained installation."
	}
	return w, items, notes
}
