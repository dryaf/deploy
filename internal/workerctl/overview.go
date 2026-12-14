package workerctl

import (
	"context"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/dryaf/deploy/internal/backup"
	"github.com/dryaf/deploy/internal/config"
)

// StatusLine is a display projection. Installation state alone never proves
// current delivery, backup freshness or application health.
type StatusLine struct {
	Host          string                 `json:"host"`
	Component     string                 `json:"component"`
	State         string                 `json:"state"`
	Description   string                 `json:"description"`
	Code          string                 `json:"code,omitempty"`
	Next          string                 `json:"next,omitempty"`
	Detail        string                 `json:"detail,omitempty"`
	LastSuccess   *time.Time             `json:"last_successful_run,omitempty"`
	LatestAttempt *backup.RunObservation `json:"latest_attempt,omitempty"`
	NextScheduled *time.Time             `json:"next_scheduled_run,omitempty"`
	FreeBytes     *uint64                `json:"archive_free_bytes,omitempty"`
}

func (line StatusLine) Print(w io.Writer, verbose bool) {
	fmt.Fprintf(w, "  %-19s %s\n", line.Component, line.Description)
	if verbose {
		fmt.Fprintf(w, "    State %s", line.State)
		if line.Code != "" {
			fmt.Fprintf(w, " (%s)", line.Code)
		}
		fmt.Fprintln(w)
		if line.Detail != "" {
			fmt.Fprintln(w, "    "+line.Detail)
		}
	}
	if line.Next != "" {
		fmt.Fprintln(w, "    → "+line.Next)
	}
}

func WorkerHosts(inv config.ServerInventory) []string {
	var names []string
	for name, s := range inv.Servers {
		if s.Desired != nil && len(workerKinds(*s.Desired)) > 0 {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

func (c CLI) Overview(ctx context.Context, inv config.ServerInventory, server string, options Options) ([]StatusLine, error) {
	lines, _, err := c.overview(ctx, inv, Invocation{Server: server, Options: options})
	return lines, err
}

func (c CLI) overview(ctx context.Context, inv config.ServerInventory, v Invocation) ([]StatusLine, []workerStatus, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if v.Options.DryRun {
		return nil, nil, fmt.Errorf("live overview requires target inspection")
	}
	if v.Options.Inventory != "" {
		current, err := config.ReadInventory(v.Options.Inventory)
		if err != nil {
			return nil, nil, err
		}
		if !reflect.DeepEqual(inv, current) {
			return nil, nil, fmt.Errorf("inventory changed during status check")
		}
	}
	server := inv.Servers[v.Server]
	if server.Desired == nil {
		return nil, nil, fmt.Errorf("missing worker declaration")
	}
	statuses := c.workerStatuses(ctx, inv, v, workerKinds(*server.Desired))
	var lines []StatusLine
	var failure error
	for _, s := range statuses {
		if s.err != nil {
			failure = fmt.Errorf("some status checks failed. Review the suggested commands above")
		}
		lines = append(lines, describeWorker(v.Server, s.kind, server, s.observation(v), v.Options))
	}
	if err := ctx.Err(); err != nil {
		return lines, statuses, err
	}
	return lines, statuses, failure
}

func describeWorker(host, kind string, s config.ServerConfig, r ControlResult, options Options) StatusLine {
	label := map[string]string{"backup-worker": "Backups", "monitor-worker": "Monitoring", "notification-worker": "Notifications"}[kind]
	line := StatusLine{Host: host, Component: label, State: r.State, Code: r.Code, Description: strings.ReplaceAll(r.State, "_", " "), Next: r.Next}
	prefix := commandPrefix(options)
	setup := "Continue with " + prefix + " setup " + host
	line.Next = inventoryHint(line.Next, options)
	switch r.State {
	case "unknown":
		line.Description = "Could not read status"
		if r.Code == "host_unavailable" {
			line.Description = "Could not inspect " + s.User + "@" + s.Host
		}
	case "not_installed", "uninstalled":
		line.Description = "Not installed"
		line.Next = setup
	case "active_recorded":
		line.Description = "Schedule enabled, timer unverified"
		line.Next = ""
		if r.Backup != nil {
			switch r.Backup.TimerState {
			case "active":
				line.Description = "Schedule active"
			case "inactive", "failed", "not_loaded":
				line.Description = "Backup timer is not running"
				line.Next = "Inspect the timer with " + prefix + " backup-worker status " + host
			}
		}
	case "delivery_admitted", "commands_admitted", "reporting_connected":
		line.Description = "Alerts enabled"
		line.Next = ""
	case "needs_qualification", "qualification_required":
		line.Description = "Verification pending"
		line.Next = setup
	case "needs_activation":
		line.Description = "Ready for activation"
		line.Next = setup
	case "inactive":
		line.Description = "Not running"
		line.Next = setup
	case "active":
		line.Description = "Running"
	case "waiting_for_producers", "reserved":
		line.Description = "Waiting for service setup"
		if r.State == "waiting_for_producers" {
			line.Description = "Waiting for backup or monitoring setup"
		}
		line.Next = setup
	case "resumable":
		line.Description = "Setup interrupted"
	case "recovery_required":
		line.Description = "Recovery review required"
	}
	if r.Code == "desired_changed" || r.Code == "policy_changed" {
		line.Description = "Configuration changes detected"
		line.Next = "Review your changes with " + prefix + " update " + host + " --dry-run"
	}
	if kind == "notification-worker" && r.Code != "host_unavailable" {
		var names []string
		for provider := range s.Desired.Notification.Providers {
			names = append(names, provider)
		}
		sort.Strings(names)
		if len(names) > 0 {
			line.Description += " (" + strings.Join(names, ", ") + ")"
		}
	}
	if b := r.Backup; b != nil {
		line.LastSuccess, line.LatestAttempt, line.NextScheduled, line.FreeBytes = b.LastSuccessfulRun, b.LatestAttempt, b.NextScheduledRun, b.ArchiveFreeBytes
		line.Detail = fmt.Sprintf("Schedule %s %s, %d pending checks", b.Schedule, b.Timezone, len(b.PendingQualification))
		if a := b.LatestAttempt; a != nil && a.State != "succeeded" {
			line.Detail += ". " + attemptSummary(a)
			switch a.State {
			case "failed":
				line.Description += ". Last attempt failed " + elapsed(time.Since(a.At))
				if a.Reason != "" {
					line.Description += ". " + a.Reason
				}
			case "unfinished":
				line.Description += ". Started " + elapsed(time.Since(a.At)) + ", completion unconfirmed"
			default:
				line.Description += ". Latest attempt unconfirmed"
			}
			if r.State == "active_recorded" {
				line.Next = "Inspect the latest run with " + prefix + " backup-worker status " + host
			}
		}
		if b.LastSuccessfulRun != nil {
			age := time.Since(*b.LastSuccessfulRun)
			line.Description += ". Last successful run " + elapsed(age)
			line.Detail += ". Last success " + b.LastSuccessfulRun.Local().Format("2006-01-02 15:04 MST")
			if limit, e := time.ParseDuration(s.Desired.Backup.Freshness); e == nil && age > limit && r.State == "active_recorded" {
				line.Description += " (overdue)"
				line.Next = "Inspect the latest run with " + prefix + " backup-worker status " + host
			}
		} else if b.RecentSuccessfulBackup {
			line.Description += ", successful run within the last hour"
		} else if r.State == "active_recorded" {
			line.Description += ", last success unconfirmed"
			line.Next = "Inspect the latest run with " + prefix + " backup-worker status " + host
		}
		if b.NextScheduledRun != nil {
			line.Detail += ", next " + b.NextScheduledRun.Local().Format("2006-01-02 15:04 MST")
		}
		if b.ArchiveFreeBytes != nil {
			line.Description += fmt.Sprintf(", %.1f GiB free", float64(*b.ArchiveFreeBytes)/(1<<30))
		}
	}
	if m := r.Monitor; m != nil && m.Status != nil {
		status := m.Status
		total, ok := 0, 0
		for _, subject := range status.Subjects {
			if subject.Condition == "retired" {
				continue
			}
			total++
			if subject.Condition == "ok" {
				ok++
			}
		}
		line.Description += fmt.Sprintf(", %d/%d checks passing", ok, total)
		line.Detail = fmt.Sprintf("%d pending reports", status.PendingBatches)
		if status.Stale {
			line.Description += ", observations stale"
		}
		if r.State == "active" && (total == 0 || ok != total || status.Stale || status.State.HistoryError != "" || status.State.DeliveryError != "" || status.State.HeartbeatError != "" || status.State.Backpressure != nil) {
			line.Next = "Inspect failing checks with " + prefix + " monitor-worker status " + host
		}
	}
	return line
}

func elapsed(age time.Duration) string {
	switch {
	case age < -5*time.Second:
		return "has a future timestamp"
	case age < time.Minute:
		return "just now"
	case age < time.Hour:
		return fmt.Sprintf("%dm ago", int(age.Minutes()))
	case age < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(age.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(age.Hours()/24))
	}
}
