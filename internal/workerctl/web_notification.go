package workerctl

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/notification/client"
	"github.com/dryaf/deploy/internal/notification/install"
	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/notification/worker"
	"github.com/dryaf/deploy/internal/workerweb"
)

func overviewNotification(ctx context.Context, name string, d config.DesiredWorkers, f TargetFacts, w workerweb.Worker) (workerweb.Worker, []workerweb.Delivery, []string) {
	paths, err := ResolvePaths("notification-worker", d.Notification.Paths, f)
	if err != nil {
		return w, nil, nil
	}
	w.Service = webService(ctx, "deploy-notification-worker.service")
	hash, _ := d.NotificationFingerprint()
	result, err := inspectNotificationControl(ctx, ControlRequest{Version: 1, Worker: "notification-worker", Server: name, Action: "status", Facts: f, Desired: d, DesiredHash: hash}, paths, install.InspectRetainedInstallation, install.InspectQualification)
	if err != nil {
		w.Detail = "Notification ownership or qualification is unavailable or busy. Check terminal status."
		return w, nil, nil
	}
	w.State = result.State
	w.Detail = "Providers: "
	providers := []string{}
	for p := range d.Notification.Providers {
		providers = append(providers, p)
	}
	sort.Strings(providers)
	w.Detail += strings.Join(providers, ", ") + ". Confirm actual message visibility separately."
	observed, err := install.InspectRetainedInstallation(ctx, paths.Installation)
	if err != nil || observed.Phase != "complete" {
		return w, nil, nil
	}
	r, err := install.ReadPinnedRuntime(observed.Manifest.Paths.Config, observed.Manifest.RuntimeHash)
	if err != nil {
		return w, nil, nil
	}
	api := client.Client{Socket: observed.Manifest.Paths.Socket, Identity: observed.Manifest.Identity}
	var health worker.Health
	if _, err = api.Call(ctx, protocol.Request{Operation: "system.status"}, &health); err != nil {
		w.Detail += " Gateway status is unavailable."
		return w, nil, nil
	}
	w.ObservedAt = time.Now().UTC()
	w.ValidUntil = health.ValidUntil
	w.Condition = health.Condition
	if result.State != "delivery_admitted" && result.State != "commands_admitted" {
		w.Condition = "paused"
	}
	if w.Service != "active" {
		w.Condition = "unknown"
	}
	deliveries := []workerweb.Delivery{}
	notes := []string{}
	pending := 0
	incomplete := false
	for i, enrollment := range r.Worker.Producers {
		if i == 8 {
			incomplete = true
			notes = append(notes, "Only eight notification producers are inspected in this overview.")
			break
		}
		label := enrollment.Producer.ID
		if enrollment.Producer.ID == "monitor-worker" {
			label = "monitoring"
		} else {
			label = "backups"
		}
		var after int64
		for page := 0; page < 4; page++ {
			var inspected worker.ReceiptInspection
			if _, err = api.Call(ctx, protocol.Request{Operation: "inspection.receipts", Producer: enrollment.Producer, After: after, Limit: 128}, &inspected); err != nil {
				notes = append(notes, "Delivery receipt inspection is unavailable; no successful delivery is assumed.")
				break
			}
			for _, receipt := range inspected.Receipts {
				deliveries = append(deliveries, workerweb.Delivery{Producer: label, Provider: receipt.Provider, State: receipt.State, At: receipt.At})
			}
			if !inspected.More {
				break
			}
			after = inspected.Next
			if page == 3 {
				notes = append(notes, "Delivery receipts show a bounded inspected window; newer receipts exist. Use terminal receipt inspection for the complete history.")
			}
		}
		after = 0
		for page := 0; page < 4; page++ {
			var inspected worker.QueueInspection
			if _, err = api.Call(ctx, protocol.Request{Operation: "inspection.queue", Producer: enrollment.Producer, After: after, Limit: 128}, &inspected); err != nil {
				incomplete = true
				break
			}
			for _, job := range inspected.Jobs {
				switch job.State {
				case "queued", "sending", "waiting_status", "retry_wait", "fenced", "blocked", "ambiguous":
					pending++
					if job.State == "ambiguous" && w.Condition == "ok" {
						w.Condition = "warning"
						w.Detail += " An uncertain delivery requires terminal review."
					}
				}
			}
			if !inspected.More {
				break
			}
			after = inspected.Next
			if page == 3 {
				incomplete = true
			}
		}
	}
	if incomplete {
		notes = append(notes, "Notification queue inspection is incomplete; a clear queue is not established.")
		if w.Condition == "ok" {
			w.Condition = "unknown"
		}
		w.Detail += " Queue inspection is incomplete."
	} else {
		w.Pending = &pending
	}
	return w, deliveries, notes
}
