//go:build linux

package workerctl

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/monitor"
	"github.com/dryaf/deploy/internal/notification/install"
	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/notification/signalaccount"
	"github.com/dryaf/deploy/internal/testutil"
)

func TestWorkerCLIMonitoringThroughSSH(t *testing.T) {
	testWorkerCLIThroughSSHBackupGateway(t, "monitor")
}
func TestWorkerCLIMonitoringSignalThroughSSH(t *testing.T) {
	testWorkerCLIThroughSSHBackupGateway(t, "monitor-signal")
}

func monitorOperatingCLIManager(manager string) string {
	manager = strings.Replace(manager, "if 'daemon-reload' in sys.argv and not signal_call:", "if 'daemon-reload' in sys.argv and not signal_call and 'deploy-monitor-worker.service' not in sys.argv:", 1)
	manager = strings.Replace(manager, "path=root/", `monitor_call='deploy-monitor-worker.service' in sys.argv
if monitor_call and 'daemon-reload' in sys.argv and (root/'fail-monitor-uninstall-reload').exists() and not (root/'.config/systemd/user/deploy-monitor-worker.service').exists():
 (root/'fail-monitor-uninstall-reload').unlink()
 sys.exit(91)
if 'daemon-reload' in sys.argv and not monitor_call and 'deploy-notification-signal.service' not in sys.argv:
 subprocess.run([sys.argv[0],'--user','daemon-reload','deploy-monitor-worker.service'],check=True)
if 'disable' in sys.argv and '--now' in sys.argv and monitor_call:
 subprocess.run([sys.argv[0],'--user','stop','deploy-monitor-worker.service'],check=True)
 sys.argv.remove('--now')
path=root/`, 1)
	if strings.Contains(manager, "('signal-manager.json' if signal_call else 'manager.json')") {
		manager = strings.Replace(manager, "('signal-manager.json' if signal_call else 'manager.json')", "('monitor-manager.json' if monitor_call else 'signal-manager.json' if signal_call else 'manager.json')", 1)
		manager = strings.Replace(manager, "('deploy-notification-signal.service' if signal_call else 'deploy-notification-worker.service')", "('deploy-monitor-worker.service' if monitor_call else 'deploy-notification-signal.service' if signal_call else 'deploy-notification-worker.service')", 1)
	} else {
		manager = strings.Replace(manager, "path=root/'manager.json'", "path=root/('monitor-manager.json' if monitor_call else 'manager.json')", 1)
		manager = strings.Replace(manager, "unit=root/'.config/systemd/user/deploy-notification-worker.service'", "unit=root/'.config/systemd/user'/('deploy-monitor-worker.service' if monitor_call else 'deploy-notification-worker.service')", 1)
	}
	manager = strings.Replace(manager, "'deploy-notification-worker.service' in args", "('deploy-notification-worker.service' in args or monitor_call)", 1)
	manager = strings.Replace(manager, "assert argv[1:3]==['notification-worker','__managed-serve']", "assert argv[1:3]==['notification-worker','__managed-serve'] or argv[1:3]==['monitor-worker','serve']", 1)
	manager = strings.Replace(manager, "assert argv[1]=='notification-worker' and argv[2] in ('__managed-serve','__fresh-signal-serve')", "assert (argv[1]=='notification-worker' and argv[2] in ('__managed-serve','__fresh-signal-serve')) or argv[1:3]==['monitor-worker','serve']", 1)
	manager = strings.ReplaceAll(manager, "state['LoadedUnit']", "state.get('LoadedUnit','')")
	manager = strings.ReplaceAll(manager, "unit.read_text()==state.get('LoadedUnit','')", "(unit.read_text() if unit.exists() else '')==state.get('LoadedUnit','')")
	return manager
}
func monitorOperatingCLIBus(bus string) string {
	start := strings.Index(bus, "state=json.loads(")
	if start < 0 {
		return bus
	}
	end := start + strings.IndexByte(bus[start:], '\n')
	replacement := `state=json.loads(pathlib.Path('/tmp/wux/manager/'+('monitor-manager.json' if any('deploy_2dmonitor_2dworker' in a for a in sys.argv) else 'signal-manager.json' if any('deploy_2dnotification_2dsignal' in a for a in sys.argv) else 'manager.json')).read_text())`
	return bus[:start] + replacement + bus[end:]
}

func monitorOperatingCLISSH(script string) string {
	return strings.Replace(script, "if is_source:\n", `if is_source:
 if command=='collect':
  import shlex,subprocess
  keyfile=args[args.index('-i')+1]
  public=' '.join(subprocess.check_output(['/usr/bin/ssh-keygen','-y','-f',keyfile],text=True).split()[:2])
  entries=[line for line in (home/'.ssh/authorized_keys').read_text().splitlines() if public in line and 'deploy-monitor:' in line]
  assert len(entries)==1 and entries[0].startswith('restrict,command="')
  forced=entries[0].split('command="',1)[1].split('"',1)[0]
  command='SSH_ORIGINAL_COMMAND=collect '+forced
`, 1)
}

func testMonitoringOperatingCLI(t *testing.T, root string, policy func(bool, string), write func(string, string), read func(*testing.T, string) []byte, run func(*testing.T, string, string, bool) map[string]any, signal bool) {
	ctx := context.Background()
	policy(true, "daily")
	body := string(read(t, "server.yaml"))
	body = strings.Replace(body, "    backup_worker:\n", "    monitor_worker:\n      targets: [source, retired]\n      interval: 5s\n      timeout: 1s\n      stale_after: 30s\n      host_thresholds: {}\n      history: {min_free_bytes: 1048576}\n      artifacts: {catalog: /tmp/wux/catalog.json}\n    backup_worker:\n", 1)
	sourceBlock := body[strings.LastIndex(body, "\n  source:"):]
	body += strings.Replace(sourceBlock, "\n  source:", "\n  retired:", 1)
	if signal {
		write("signal-account", "+10000000000")
		write("signal-recipient", "+43999999999") // fixture discovery fails after linking
		nativeHash := inputDigest(read(t, "signal-cli"))
		body = strings.Replace(body, "        telegram:\n          token_file: /tmp/wux/token\n          chat_id_file: /tmp/wux/chat\n", fmt.Sprintf("        signal: {account_input: /tmp/wux/signal-account, recipient_input: /tmp/wux/signal-recipient, executable: /tmp/wux/signal-cli, executable_sha256: %s}\n", nativeHash), 1)
	}
	write("server.yaml", body)
	if signal {
		inv, err := config.ReadInventory(root + "/server.yaml")
		testutil.Must(t, err)
		desired := *inv.Servers["manager"].Desired
		hash, _ := desired.NotificationFingerprint()
		facts, err := (SSHInspector{}).Inspect(ctx, inv.Servers["manager"])
		testutil.Must(t, err)
		paths, err := ResolvePaths("notification-worker", desired.Notification.Paths, facts)
		testutil.Must(t, err)
		request := ControlRequest{Version: 1, Worker: "notification-worker", Server: "manager", Action: "apply", Facts: facts, Desired: desired, DesiredScope: 1, DesiredHash: hash, HelperSHA256: inputDigest(read(t, "deploy")), SignalSHA256: desired.Notification.Providers["signal"].ExecutableSHA256, InteractiveLink: true, Inputs: map[string][]byte{"signal_account": read(t, "signal-account"), "signal_recipient": read(t, "signal-recipient")}}
		_, _, _, err = prepareDeclaredSignal(ctx, request, paths, root+"/deploy", "", io.Discard, defaultSignalSetupLifecycle())
		if err == nil {
			t.Fatal("unavailable phone discovery unexpectedly succeeded")
		}
		signalPaths, err := ResolveSignalPaths(desired.Notification.Providers["signal"], paths, facts.Home, request.SignalSHA256)
		testutil.Must(t, err)
		linked, err := signalaccount.Inspect(signalPaths.Account)
		testutil.Must(t, err)
		if !linked.RuntimeAllowed {
			t.Fatal("fixture did not retain its successful initial link")
		}
		write("signal-recipient", "self")
		request.Inputs["signal_recipient"] = read(t, "signal-recipient")
		manifest, _, _, err := prepareDeclaredSignal(ctx, request, paths, root+"/deploy", "", io.Discard, defaultSignalSetupLifecycle())
		testutil.Must(t, err)
		if manifest.Spec.LinkOperation != linked.Operation || manifest.Spec.LinkHash != linked.RecordHash {
			t.Fatal("recipient correction replaced the linked device")
		}
		checkRequest := request
		checkRequest.Action = "status"
		checkRequest.Inputs = nil
		checkRequest.InteractiveLink = false
		_, err = inspectNotificationControl(ctx, checkRequest, paths, install.InspectInstallation, install.InspectQualification)
		testutil.Must(t, err)
	}
	result := run(t, "monitor-worker", "apply", true)
	if result["state"] != "qualification_required" {
		t.Fatal("monitor bypassed notification qualification", result)
	}
	var journal OperationJournal
	testutil.Must(t, json.Unmarshal(read(t, "manager/.local/state/deploy/worker-control/notification-worker/operation.json"), &journal))
	gateway := journal.Pins.Installations["notification-worker"]
	observed, err := install.InspectInstallation(ctx, gateway)
	testutil.Must(t, err)
	if observed.Unbound {
		t.Fatal("combined setup did not enroll real consumers")
	}
	identity := observed.Manifest.Identity
	// A gateway contract edit must stop before changing either producer or
	// gateway authority; monitor-only history edits below remain supported.
	originalPolicy := string(read(t, "server.yaml"))
	write("server.yaml", strings.Replace(originalPolicy, "stale_after: 30s", "stale_after: 45s", 1))
	run(t, "notification-worker", "apply", false)
	write("server.yaml", originalPolicy)
	retained, err := install.InspectInstallation(ctx, gateway)
	testutil.Must(t, err)
	if protocol.Hash(retained.Manifest) != protocol.Hash(observed.Manifest) {
		t.Fatal("unsupported shared contract edit changed gateway authority")
	}
	sharedActivityCLIQualification(t, root, write, read)
	result = run(t, "monitor-worker", "apply", true)
	if result["state"] != "installed" {
		t.Fatal("monitor did not install after qualification", result)
	}
	defer func() {
		if _, err := os.Stat(root + "/manager/.config/systemd/user/" + monitorUnitName); err == nil {
			run(t, "monitor-worker", "disable", true)
		}
	}()
	for i := 0; i < 2; i++ {
		if i > 0 {
			time.Sleep(5 * time.Second)
		}
		run(t, "monitor-worker", "run", true)
	}
	result = run(t, "monitor-worker", "status", true)
	raw, _ := json.Marshal(result["monitor"])
	var current MonitorControlOutput
	testutil.Must(t, json.Unmarshal(raw, &current))
	if current.Status == nil || len(current.Status.Subjects) != 3 || current.Status.Stale {
		t.Fatal("missing actual local/source observations", result)
	}
	for _, subject := range current.Status.Subjects {
		if subject.Condition != "ok" {
			t.Fatal("probe did not produce current evidence", subject)
		}
	}
	reservation := current.Reservation
	// Both public and local inspection use the last committed snapshot while
	// another process owns the collection/delivery lease.
	func() {
		var prep monitorPreparation
		testutil.Must(t, json.Unmarshal(read(t, "manager/.local/state/deploy/worker-control/monitor-worker/installation.json"), &prep))
		runtimeInput, err := monitor.ReadRuntime(prep.Runtime)
		testutil.Must(t, err)
		writer, err := monitor.Open(prep.Paths.State, false, runtimeInput)
		testutil.Must(t, err)
		defer writer.Close()
		facts, err := localWebFacts()
		testutil.Must(t, err)
		before := read(t, "manager/.local/state/deploy/monitor-worker/state/control.json")
		view, err := collectLocalOverview(ctx, root+"/server.yaml", "manager", facts)
		testutil.Must(t, err)
		if len(view.Workers) != 3 || len(view.Servers) != 3 {
			t.Fatal("web overview lost worker/server sections", view)
		}
		if string(before) != string(read(t, "manager/.local/state/deploy/monitor-worker/state/control.json")) {
			t.Fatal("web overview changed monitor intent or receipt cursor")
		}
		projection, err := json.Marshal(view)
		testutil.Must(t, err)
		for _, private := range []string{"offline-backup-cli-token", root + "/token", root + "/signal-account", root + "/signal-recipient"} {
			if strings.Contains(string(projection), private) {
				t.Fatal("private worker input leaked into web overview")
			}
		}
		for _, operation := range []string{"status", "history"} {
			run(t, "monitor-worker", operation, true)
			cmd := exec.CommandContext(ctx, root+"/deploy", "monitor-worker", operation, "--local", "--config", prep.Runtime, "--state-dir", prep.Paths.State)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("local %s while collecting: %v\n%s", operation, err, out)
			}
		}
	}()
	run(t, "monitor-worker", "qualify", true)
	run(t, "monitor-worker", "activate", true)
	run(t, "monitor-worker", "history", true)
	observed, err = install.InspectInstallation(ctx, gateway)
	testutil.Must(t, err)
	if observed.Manifest.Identity != identity {
		t.Fatal("monitor activation replaced the gateway")
	}
	run(t, "monitor-worker", "disable", true)
	run(t, "monitor-worker", "activate", true)
	result = run(t, "monitor-worker", "status", true)
	raw, _ = json.Marshal(result["monitor"])
	testutil.Must(t, json.Unmarshal(raw, &current))
	if current.Reservation != reservation {
		t.Fatal("monitor stop/start replaced its producer")
	}
	if signal {
		testutil.Must(t, protocolCheckSignalRecipient(root))
		operator := CLI{Out: io.Discard, Err: io.Discard, LinkOutput: io.Discard, Prompt: setupPrompt(func(context.Context, string, bool) (string, error) { return "relink", nil })}
		testutil.Must(t, operator.runSignalRelink(ctx, []string{"relink", "manager"}, Options{Inventory: root + "/server.yaml", Catalog: root + "/catalog.json"}))
		testutil.Must(t, operator.runSignalRelink(ctx, []string{"relink-resume", "manager"}, Options{Inventory: root + "/server.yaml", Catalog: root + "/catalog.json"}))
		sharedActivityCLIQualification(t, root, write, read)
		run(t, "notification-worker", "apply", true)
		run(t, "monitor-worker", "apply", true) // rebind the newly qualified gateway first
	}
	// A history-only revision must retain the gateway and backup authority.
	backupBefore := read(t, "manager/.local/state/deploy/backup-worker/setup.json")
	declaration := string(read(t, "server.yaml"))
	declaration = strings.Replace(declaration, "history: {min_free_bytes: 1048576}", "history: {min_free_bytes: 1048576, max_samples: 10000}", 1)
	write("server.yaml", declaration)
	run(t, "monitor-worker", "apply", true)
	run(t, "monitor-worker", "qualify", false)
	if string(backupBefore) != string(read(t, "manager/.local/state/deploy/backup-worker/setup.json")) {
		t.Fatal("monitoring history edit rewrote backup setup")
	}
	observed, err = install.InspectInstallation(ctx, gateway)
	testutil.Must(t, err)
	if observed.Manifest.Identity != identity {
		t.Fatal("monitor update changed gateway")
	}
	// Complete retirement while the old alias is reachable, then remove that
	// inventory entry. Neither the next apply nor uninstall may require it.
	declaration = strings.Replace(declaration, "targets: [source, retired]", "targets: [source]", 1)
	write("server.yaml", declaration)
	run(t, "monitor-worker", "apply", true)
	var prep monitorPreparation
	testutil.Must(t, json.Unmarshal(read(t, "manager/.local/state/deploy/worker-control/monitor-worker/installation.json"), &prep))
	if prep.PublicKeys["retired"] != "" || prep.Revocations["retired"] == "" {
		t.Fatal("source retirement did not record completion on the Pi")
	}
	cut := strings.LastIndex(declaration, "\n  retired:")
	if cut < 0 {
		t.Fatal("retirement inventory fixture missing")
	}
	write("server.yaml", declaration[:cut]+"\n")
	run(t, "monitor-worker", "apply", true)
	write("manager/fail-monitor-uninstall-reload", "fail once after deleting the unit\n")
	run(t, "monitor-worker", "uninstall", false)
	// Decode into a fresh value: encoding/json merges existing maps, which
	// would retain the previous snapshot's now-revoked source keys.
	prep = monitorPreparation{}
	testutil.Must(t, json.Unmarshal(read(t, "manager/.local/state/deploy/worker-control/monitor-worker/installation.json"), &prep))
	if prep.Phase != "uninstalling" || len(prep.PublicKeys) != 0 {
		t.Fatalf("interrupted removal phase=%s pending keys=%v", prep.Phase, prep.PublicKeys)
	}
	if _, err = os.Stat(root + "/manager/.config/systemd/user/" + monitorUnitName); !os.IsNotExist(err) {
		t.Fatal("monitor unit not removed", err)
	}
	if strings.Contains(string(read(t, "app/.ssh/authorized_keys")), "deploy-monitor:") {
		t.Fatal("monitor source key not revoked")
	}
	run(t, "monitor-worker", "uninstall", true)
	run(t, "monitor-worker", "uninstall", true)
}

func protocolCheckSignalRecipient(root string) error {
	raw, err := os.ReadFile(root + "/manager/.config/deploy/secrets/notification-worker/signal-recipient")
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(raw)) != "11111111-1111-4111-8111-111111111111" {
		return fmt.Errorf("self recipient was not pinned to the linked account")
	}
	return nil
}
