package backup

import (
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/dryaf/deploy/internal/backup/notification"
	deploysource "github.com/dryaf/deploy/internal/backup/source"
	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/process"
	"github.com/dryaf/deploy/internal/safefs"
	"github.com/dryaf/deploy/internal/ui"
)

const (
	workerFlags  = "local config state-dir"
	archiveFlags = workerFlags + " archive"
	sourceFlags  = archiveFlags + " source instance"
)

var runtimeWorkerFlags = map[string]string{
	"pin":               archiveFlags + " backup reason pin-label",
	"unpin":             archiveFlags + " backup reason pin-label",
	"run":               "local",
	"logs":              "local",
	"status":            workerFlags + " json",
	"pause":             workerFlags + " until",
	"resume":            workerFlags,
	"notify-test":       workerFlags + " channel",
	"__notify_test":     workerFlags + " channel",
	"__notify":          workerFlags,
	"__report":          workerFlags,
	"__health":          archiveFlags,
	"__run":             archiveFlags,
	"__maintenance":     archiveFlags,
	"activate":          workerFlags,
	"signal-link":       workerFlags + " operation new-link",
	"retire":            sourceFlags + " reason",
	"reactivate":        sourceFlags + " reason",
	"accept-generation": sourceFlags + " generation reason",
	"reconcile":         archiveFlags,
	"ack-clock":         workerFlags + " reason",
	"verify":            archiveFlags + " backup full",
	"prune":             sourceFlags + " apply list",
	"restore-check":     sourceFlags + " backup latest",
}

type workerOperation struct {
	name                                     string
	configFile, stateDir, archivePath        string
	source, instance, generation, backup     string
	pinLabel, reason, channel, linkOperation string
	local, jsonOutput, newLink               bool
	latest, apply, preview, full             bool
	expires                                  time.Time
}

func runWorkerOperation(args []string) error {
	op := workerOperation{name: args[0]}
	flags := flag.NewFlagSet("backup-worker "+op.name, flag.ContinueOnError)
	if err := op.parse(flags, args[1:]); err != nil {
		return err
	}
	if ui.DryRun {
		fmt.Printf("[DRY] backup-worker %s; runtime host checks remain unknown\n", op.name)
		return nil
	}
	if op.local {
		return op.runLocal()
	}
	server, err := config.SelectServer(ui.InventoryPath(""), flags.Arg(0))
	if err != nil {
		return err
	}
	return runWorkerCommand(workerAdminCommand(server, workerRemoteArgs(op.name, flags)), 25*time.Minute, 10*time.Second)
}

func runWorkerCommand(cmd *exec.Cmd, timeout, grace time.Duration) error {
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return process.Run(cmd, timeout, grace)
}

func workerRemoteArgs(operation string, flags *flag.FlagSet) []string {
	remote := []string{operation, "--local"}
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "local" {
			return
		}
		remote = append(remote, "--"+f.Name+"="+f.Value.String())
	})
	return remote
}

func (op *workerOperation) parse(flags *flag.FlagSet, args []string) error {
	flags.BoolVar(&op.local, "local", false, "Execute on the enrolled worker host")
	flags.StringVar(&op.configFile, "config", "", "Installed runtime configuration")
	flags.StringVar(&op.stateDir, "state-dir", "", "Worker state directory")
	flags.StringVar(&op.archivePath, "archive", "", "Archive path")
	flags.BoolVar(&op.jsonOutput, "json", false, "Versioned JSON output")
	flags.StringVar(&op.channel, "channel", "", "Configured notification channel")
	until := flags.String("until", "", "Pause expiration as RFC3339")
	flags.StringVar(&op.pinLabel, "pin-label", "", "Exact manual or verification pin label")
	flags.StringVar(&op.generation, "generation", "", "Explicit reconciled generation")
	flags.StringVar(&op.source, "source", "", "Source alias or UUID")
	flags.StringVar(&op.instance, "instance", "", "Service name")
	flags.StringVar(&op.reason, "reason", "", "Required retirement reason")
	flags.BoolVar(&op.latest, "latest", false, "Select the latest snapshot for an explicit source and instance")
	flags.StringVar(&op.backup, "backup", "", "Explicit archive-wide backup ID")
	flags.BoolVar(&op.apply, "apply", false, "Apply the configured retention policy")
	flags.BoolVar(&op.preview, "list", false, "Preview retention candidates")
	flags.BoolVar(&op.full, "full", false, "Run full SQLite integrity checking")
	flags.StringVar(&op.linkOperation, "operation", "", "Exact Signal linking operation ID for retry or a deliberately new attempt")
	flags.BoolVar(&op.newLink, "new-link", false, "Start a new Signal link after completed maintenance; default resumes/reports the last operation")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if err := validateWorkerFlags(flags, op.name, runtimeWorkerFlags); err != nil {
		return err
	}
	if op.local && flags.NArg() != 0 {
		return fmt.Errorf("--local excludes a worker name")
	}
	if !op.local && flags.NArg() != 1 {
		return fmt.Errorf("select a worker or use --local")
	}
	if op.name == "pause" {
		expires, err := time.Parse(time.RFC3339, *until)
		if err != nil || !expires.After(time.Now()) || time.Until(expires) > 7*24*time.Hour {
			return fmt.Errorf("pause requires a future --until within seven days")
		}
		op.expires = expires
	}
	if op.name == "retire" && (op.source == "" || strings.TrimSpace(op.reason) == "") {
		return fmt.Errorf("retire requires --source and --reason; use --instance to retire one database")
	}
	if op.name == "prune" && (op.apply == op.preview || op.apply && (op.source == "" || op.instance == "")) {
		return fmt.Errorf("prune requires --list or --apply --source <source> --instance <service>")
	}
	if op.name == "verify" && op.backup == "" {
		return fmt.Errorf("verify requires --backup <id>")
	}
	if op.linkOperation != "" && (op.newLink || !safefs.ValidID(op.linkOperation, "n")) {
		return fmt.Errorf("Signal linking requires a valid --operation or --new-link, never both")
	}
	return nil
}

func (op workerOperation) runLocal() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if op.configFile == "" || op.stateDir == "" {
		paths, err := lookupInstalledBackupPaths(home)
		if err != nil {
			return err
		}
		op.configFile = cmp.Or(op.configFile, paths.Runtime)
		op.stateDir = cmp.Or(op.stateDir, paths.State)
	}
	if op.name == "signal-link" {
		lease, e := signalInstallationLease(home)
		if e != nil {
			return e
		}
		defer lease.Close()
	}
	c, err := loadWorkerInstallation(op.configFile)
	if err != nil {
		return fmt.Errorf("worker installation unavailable: %w", err)
	}
	op.archivePath = cmp.Or(op.archivePath, c.Policy.Storage.Path)
	if op.name == "logs" {
		return runWorkerCommand(exec.Command("journalctl", "--user", "--no-pager", "-n", "200", "-u", "deploy-backup.service", "-u", "deploy-backup-notifier.service", "-u", "deploy-backup-health.service", "-u", "deploy-backup-maintenance.service"), 30*time.Second, time.Second)
	}
	state, err := openBackupState(op.stateDir, false)
	if err != nil {
		if op.name == "__health" && notification.ValidateMonitoringChecks(c.Policy.Monitoring) == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 22*time.Second)
			defer cancel()
			_ = notification.Heartbeat(ctx, c.Policy.Monitoring.BackupPingURLFile, true)
			_ = notification.Heartbeat(ctx, c.Policy.Monitoring.DailyDeliveryPingURLFile, true)
		}
		return err
	}
	if op.name != "status" {
		if err := requireBackupActivityReady(state); err != nil {
			state.Close()
			return err
		}
	}
	if op.name == "run" {
		// Release the state before starting the service that opens it.
		state.Close()
		return runWorkerCommand(exec.Command("systemctl", "--user", "start", "--no-block", "deploy-backup.service"), 10*time.Second, time.Second)
	}
	defer state.Close()
	c = applyWorkerQualification(c, state)
	switch op.name {
	case "activate":
		return activateWorker(c, state)
	case "signal-link":
		lease, e := backupNotifierLease(state)
		if e != nil {
			return e
		}
		defer lease.Close()
		if err = requireLegacyNotificationOwner(state); err != nil {
			return err
		}
		return signalLinkWorker(home, op.configFile, op.stateDir, op.linkOperation, op.newLink)
	case "ack-clock":
		if strings.TrimSpace(op.reason) == "" {
			return fmt.Errorf("ack-clock requires --reason after checking the host clock")
		}
		if err = state.put("clock_suspect", false); err != nil {
			return err
		}
		return state.resolveIncident("clock", "worker", time.Now().UTC(), c.Policy.Notifications)
	case "__health":
		return recordWorkerHealth(c, op.archivePath, state)
	case "__report":
		return runSharedBackupReport(context.Background(), c, state)
	case "__notify":
		return runNotifier(context.Background(), c, state)
	case "status":
		return printWorkerStatus(c, state, op.jsonOutput)
	case "pause":
		if err = setWorkerPause(state, op.expires.UTC()); err != nil {
			return err
		}
		return state.observeIncident("maintenance", "worker", "backups intentionally paused until "+op.expires.Format(time.RFC3339), time.Now().UTC(), c.Policy.Notifications)
	case "resume":
		return consumeBackupCatchup(state, c, true, startBackupCatchup)
	case "notify-test", "__notify_test":
		return runWorkerNotificationTest(c, state, op.channel, op.name == "__notify_test")
	}
	return op.runArchive(c, state)
}

func recordWorkerHealth(c WorkerInstallation, archivePath string, state *backupState) error {
	probe := collectWorkerHealth(c, archivePath, state)
	var previous WorkerHealthProbe
	_ = state.get("health_probe", &previous)
	var suspect bool
	_ = state.get("clock_suspect", &suspect)
	if previous.BootID == probe.BootID && !previous.ObservedAt.IsZero() && absFloat(probe.ObservedAt.Sub(previous.ObservedAt).Seconds()-(probe.Uptime-previous.Uptime)) > 30 {
		suspect = true
		if err := state.put("clock_suspect", true); err != nil {
			return err
		}
	}
	if suspect {
		probe.Healthy = false
		probe.BackupHealthy = false
		probe.Diagnostics = append(probe.Diagnostics, "host clock changed; reconcile time and use ack-clock --reason")
		if err := state.observeIncident("clock", "worker", "UTC and monotonic observations diverged", probe.ObservedAt, c.Policy.Notifications); err != nil {
			return err
		}
	}

	if catchupErr := consumeBackupCatchup(state, c, false, startBackupCatchup); catchupErr != nil {
		probe.Healthy = false
		probe.BackupHealthy = false
		probe.Diagnostics = append(probe.Diagnostics, "catch-up pending: "+catchupErr.Error())
	}
	shared, err := recordSharedBackupHealthProbe(state, c, probe)
	if err != nil {
		return err
	}
	if shared {
		return state.wakeNotifier()
	}
	if err := state.put("health_probe", probe); err != nil {
		return err
	}
	if !probe.Healthy {
		return state.observeIncident("host-health", "worker", strings.Join(probe.Diagnostics, "; "), probe.ObservedAt, c.Policy.Notifications)
	}
	return state.resolveIncident("host-health", "worker", probe.ObservedAt, c.Policy.Notifications)

}

func printWorkerStatus(c WorkerInstallation, state *backupState, jsonOutput bool) error {
	report := struct {
		Schema       int                `json:"schema"`
		Installation WorkerInstallation `json:"installation"`
		Run          WorkerRun          `json:"run"`
		Control      ArchiveControl     `json:"control"`
		Host         WorkerHealthProbe  `json:"host"`
		Pending      int                `json:"pending_notifications"`
		Delivery     deliveryOutage     `json:"delivery"`
		Incidents    int                `json:"open_incidents"`
		PausedUntil  time.Time          `json:"paused_until"`
	}{Schema: 1, Installation: c}
	if err := state.get("control", &report.Control); err != nil {
		return err
	}
	_ = state.get("run", &report.Run)
	_ = state.get("health_probe", &report.Host)
	_ = state.get("paused_until", &report.PausedUntil)
	_ = state.get("delivery_outage", &report.Delivery)
	if err := state.db.QueryRow("SELECT count(*) FROM outbox WHERE accepted IS NULL AND covered_by IS NULL").Scan(&report.Pending); err != nil {
		return err
	}
	if err := state.db.QueryRow("SELECT count(*) FROM incidents WHERE resolved IS NULL").Scan(&report.Incidents); err != nil {
		return err
	}
	if jsonOutput {
		return json.NewEncoder(os.Stdout).Encode(report)
	}
	fmt.Printf("Worker %s; archive %s; revision %d\n", c.WorkerID, c.ArchiveID, report.Control.Revision)
	fmt.Printf("Latest run complete: %t; captures: %d; open incidents: %d; pending notifications: %d\n", report.Run.Complete, report.Run.Captured, report.Incidents, report.Pending)
	fmt.Printf("Fresh host evidence: %t; host checks healthy: %t\n", report.Host.Fresh(time.Now()), report.Host.Healthy)
	for _, name := range c.Policy.Sources {
		fmt.Println("Source: " + name)
	}
	for _, gate := range workerQualificationGates(c, false) {
		if !c.Qualification[gate] {
			fmt.Println("Qualification pending: " + gate)
		}
	}
	return nil

}

func runWorkerNotificationTest(c WorkerInstallation, state *backupState, channel string, direct bool) error {
	if err := requireBackupReporting(state, c); err != nil {
		return err
	}
	if direct {
		lease, err := backupNotifierLease(state)
		if err != nil {
			return err
		}
		defer lease.Close()
	}
	if err := requireLegacyNotificationOwner(state); err != nil {
		return err
	}
	channel = cmp.Or(channel, c.Policy.Notifications.Primary)
	if channel != c.Policy.Notifications.Primary && channel != c.Policy.Notifications.Fallback {
		if direct {
			return fmt.Errorf("channel is not configured in delivery policy")
		}
		return fmt.Errorf("channel is not configured")
	}
	if !direct {
		return runWorkerCommand(exec.Command("systemctl", "--user", "start", "deploy-backup-test-"+channel+".service"), 40*time.Second, 5*time.Second)

	}
	id, err := safefs.NewID("n")
	if err != nil {
		return err
	}
	event := notification.NotificationEvent{ID: id, Kind: "test", Message: "deploy backup-worker delivery test " + id}
	attempt, err := notification.Send(context.Background(), channel, c.Policy.Notifications, event)
	_ = state.put("notification_test/"+channel, attempt)
	if err != nil {
		return err
	}
	fmt.Println("Provider accepted test " + id + "; confirm receipt at the configured destination before qualification.")
	return nil
}

func (op workerOperation) runArchive(c WorkerInstallation, state *backupState) error {
	archive, err := openBackupArchive(op.archivePath)
	if err != nil {
		return err
	}
	defer archive.Close()
	if op.name == "verify" || op.name == "restore-check" || op.name == "prune" && op.apply {
		writer, e := archive.dir.Lock(".locks/writer.lock", true, false)
		if e != nil {
			return e
		}
		defer writer.Close()
		if err := maintenanceAdmission(c, state, 25*time.Minute, time.Now()); err != nil {
			return err
		}
	}
	switch op.name {
	case "pin", "unpin":
		return op.changePin(archive, state)
	case "__maintenance":
		return runScheduledMaintenance(context.Background(), c, state, archive)
	case "__run":
		return runBackupPass(context.Background(), c, state, archive)
	case "accept-generation":
		return op.acceptGeneration(archive, state, c)
	case "reactivate":
		return op.reactivate(archive, state)
	case "retire":
		return op.retire(archive, state)
	case "restore-check":
		if op.source == "" || op.instance == "" || (op.backup != "") == op.latest {
			return fmt.Errorf("restore-check requires --source, --instance and exactly one of --backup or --latest")
		}
		var check *config.WorkerRestoreCheck
		for _, candidate := range c.Policy.RestoreChecks {
			if candidate.Source == op.source && candidate.Instance == op.instance {
				check = &candidate
				break
			}
		}
		if check == nil {
			return fmt.Errorf("no worker-configured restore checker for this scope")
		}
		receipt, err := archive.selectReceipt(op.backup, op.latest, ArchiveFilter{Source: op.source, Instance: op.instance})
		if err != nil {
			return err
		}
		record, err := archive.restoreCheck(state, receipt, *check)
		_ = json.NewEncoder(os.Stdout).Encode(record)
		return err
	case "verify":
		receipt, err := archive.selectReceipt(op.backup, false, ArchiveFilter{})
		if err != nil {
			return err
		}
		record, err := archive.verify(state, receipt, op.full)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(record)
	case "reconcile":
		writer, err := archive.dir.Lock(".locks/writer.lock", true, false)
		if err != nil {
			return err
		}
		defer writer.Close()
		return archive.reconcileWork(state)
	case "prune":
		result, err := archive.prune(state, ArchiveFilter{Source: op.source, Instance: op.instance}, op.apply, time.Now().UTC())
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	}
	return fmt.Errorf("unsupported worker operation")
}

func (op workerOperation) changePin(archive *backupArchive, state *backupState) error {
	if !safefs.ValidID(op.backup, "b") || strings.TrimSpace(op.reason) == "" || op.pinLabel == "" || len(op.pinLabel) > 1024 || strings.ContainsAny(op.pinLabel, "\r\n") {
		return fmt.Errorf("pin/unpin requires --backup --pin-label and --reason")
	}
	if op.name == "pin" && !strings.HasPrefix(op.pinLabel, "manual/") {
		return fmt.Errorf("operator pin labels must start with manual/")
	}
	receipt, e := archive.selectReceipt(op.backup, false, ArchiveFilter{})
	if e != nil {
		return e
	}
	dir, lease, e := archive.openBundle(receipt)
	if e != nil {
		return e
	}
	defer dir.Close()
	defer lease.Close()
	return archive.updateControl(state, func(control *ArchiveControl) error {
		labels := strings.Split(control.Pins[op.backup], "\n")
		found := slices.Contains(labels, op.pinLabel)
		if op.name == "unpin" && !found {
			return fmt.Errorf("pin label is not present")
		}
		labels = slices.DeleteFunc(labels, func(label string) bool { return label == "" || op.name == "unpin" && label == op.pinLabel })
		if op.name == "pin" && !found {
			labels = append(labels, op.pinLabel)
		}
		id, e := safefs.NewID("n")
		if e != nil {
			return e
		}
		if e = archive.dir.Mkdir("control/pin-changes"); e != nil {
			return e
		}
		intent := struct {
			Schema    int    `json:"schema"`
			Backup    string `json:"backup"`
			Operation string `json:"operation"`
			Label     string `json:"label"`
			Reason    string `json:"reason"`
			Revision  uint64 `json:"proposed_revision"`
		}{1, op.backup, op.name, op.pinLabel, op.reason, control.Revision + 1}
		if e = archive.dir.WriteJSON("control/pin-changes/"+id+".json", intent, false); e != nil {
			return e
		}
		if len(labels) == 0 {
			delete(control.Pins, op.backup)
		} else {
			control.Pins[op.backup] = strings.Join(labels, "\n")
		}
		return nil
	})
}

func (op workerOperation) acceptGeneration(archive *backupArchive, state *backupState, c WorkerInstallation) error {
	if op.source == "" || op.instance == "" || !safefs.ValidID(op.generation, "g") || strings.TrimSpace(op.reason) == "" {
		return fmt.Errorf("accept-generation requires --source --instance --generation --reason")
	}
	var matched *deploysource.WorkerSource
	for _, candidate := range c.Sources {
		if candidate.SourceID == op.source || candidate.Alias == op.source {
			matched = &candidate
		}
	}
	if matched == nil {
		return fmt.Errorf("source is not configured")
	}
	var discovered deploysource.SourceInventory
	if err := deploysource.QueryRestrictedSource(context.Background(), *matched, c.Policy.Timeouts, "inventory", &discovered); err != nil {
		return err
	}
	if !discovered.Complete || discovered.SourceID != matched.SourceID {
		return fmt.Errorf("source discovery is incomplete")
	}
	for _, item := range discovered.Instances {
		if item.Metadata.Service == op.instance && item.Eligible && item.Generation == op.generation {
			return archive.updateControl(state, func(control *ArchiveControl) error {
				key := instanceKey(matched.SourceID, op.instance)
				value, ok := control.Instances[key]
				if !ok || value.Retired || control.RetiredSources[value.SourceID] != "" {
					return fmt.Errorf("instance is unknown or retired")
				}
				value.Generation = item.Generation
				value.BindingHash = item.BindingHash
				value.LastSuccess = time.Time{}
				control.Instances[key] = value
				return nil
			})
		}
	}
	return fmt.Errorf("source does not prove the requested generation")
}

func (op workerOperation) reactivate(archive *backupArchive, state *backupState) error {
	if !safefs.ValidID(op.source, "s") || strings.TrimSpace(op.reason) == "" {
		return fmt.Errorf("reactivate requires an explicit --source UUID and --reason")
	}
	return archive.updateControl(state, func(control *ArchiveControl) error {
		found := false
		for key, value := range control.Instances {
			if value.SourceID == op.source && (op.instance == "" || value.Service == op.instance) {
				value.Retired = false
				value.RetirementReason = ""
				value.LastSuccess = time.Time{}
				control.Instances[key] = value
				found = true
			}
		}
		if !found {
			return fmt.Errorf("no matching retired instance")
		}
		if op.instance == "" {
			delete(control.RetiredSources, op.source)
		} else if control.RetiredSources[op.source] != "" {
			return fmt.Errorf("reactivate the retired source first")
		}
		return nil
	})
}

func (op workerOperation) retire(archive *backupArchive, state *backupState) error {
	// Exclude in-flight delivery before committing retirement and replacing
	// obsolete queued alerts. A busy notifier requires retrying the command.
	lease, err := backupNotifierLease(state)
	if err != nil {
		return err
	}
	defer lease.Close()
	err = archive.updateControl(state, func(control *ArchiveControl) error {
		matches := map[string]bool{}
		for _, value := range control.Instances {
			if value.SourceID == op.source || value.Alias == op.source {
				matches[value.SourceID] = true
			}
		}
		if len(matches) > 1 {
			return fmt.Errorf("ambiguous source alias; select its UUID")
		}
		found := false
		for key, value := range control.Instances {
			if (value.SourceID == op.source || value.Alias == op.source) && (op.instance == "" || value.Service == op.instance) {
				value.Retired = true
				value.RetirementReason = op.reason
				control.Instances[key] = value
				found = true
				if op.instance == "" {
					control.RetiredSources[value.SourceID] = op.reason
				}
			}
		}
		if !found {
			return fmt.Errorf("no enrolled instance matches retirement selector")
		}
		return nil
	})
	if err != nil {
		return err
	}
	return state.reconcileRetiredIncidents(time.Now().UTC())
}

func validateWorkerFlags(flags *flag.FlagSet, operation string, operations map[string]string) error {
	names, ok := operations[operation]
	if !ok {
		return fmt.Errorf("unsupported backup-worker operation %q", operation)
	}
	allowed := strings.Fields(names)
	var err error
	flags.Visit(func(f *flag.Flag) {
		if err == nil && !slices.Contains(allowed, f.Name) {
			err = fmt.Errorf("--%s does not apply to %s", f.Name, operation)
		}
	})
	return err
}
