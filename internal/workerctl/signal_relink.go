package workerctl

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/notification/install"
	"github.com/dryaf/deploy/internal/notification/signalaccount"
	"github.com/dryaf/deploy/internal/safefs"
)

func (c CLI) runSignalRelink(ctx context.Context, args []string, options Options) error {
	resume := args[0] == "relink-resume"
	parsed := append([]string(nil), args...)
	parsed[0] = "status"
	v, err := Parse(parsed, options)
	if err != nil {
		return err
	}
	if v.Options.DryRun {
		_, err = fmt.Fprintln(c.Out, "Review linked devices, pause gateway delivery, preserve old native state, link the same account privately, then require fresh qualification. No provider or host changes in this preview.")
		return err
	}
	if v.Options.JSON || v.Options.NonInteractive {
		return fmt.Errorf("Signal relinking requires a terminal for explicit linked-device review and private QR display")
	}
	inv, err := config.ReadInventory(v.Options.Inventory)
	if err != nil {
		return err
	}
	server, ok := inv.Servers[v.Server]
	if inv.Version != 3 || !ok || server.Desired == nil || server.Desired.Notification == nil {
		return fmt.Errorf("Signal relinking requires a declared notification worker")
	}
	if _, ok := server.Desired.Notification.Providers["signal"]; !ok {
		return fmt.Errorf("Signal provider is not declared")
	}
	if c.Inspector == nil {
		c.Inspector = SSHInspector{}
	}
	if c.Controller == nil {
		c.Controller = SSHController{}
	}
	if _, ok := c.Controller.(interactiveController); !ok {
		return fmt.Errorf("private Signal relink transport unavailable")
	}
	if c.LinkOutput == nil {
		tty, e := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
		if e != nil {
			return fmt.Errorf("Signal relinking needs a controlling terminal; delivery was not paused")
		}
		defer tty.Close()
		c.LinkOutput = tty
	}
	facts, err := c.Inspector.Inspect(ctx, server)
	if err != nil {
		return err
	}
	catalog := v.Options.Catalog
	if catalog == "" {
		catalog = DefaultCatalog()
	}
	a, err := ResolveArtifacts(server.Desired.Notification.Artifacts, facts.Arch, catalog)
	if err != nil {
		return err
	}
	hash, _ := server.Desired.NotificationFingerprint()
	r := ControlRequest{Version: 1, Worker: "notification-worker", Server: v.Server, Action: "signal-relink-status", Facts: facts, Desired: *server.Desired, DesiredScope: 1, DesiredHash: hash}
	selected := server.Desired.Notification.Providers["signal"]
	r.SignalSHA256 = selected.ExecutableSHA256
	if selected.Executable == "" {
		if a.Signal == nil {
			return fmt.Errorf("matching native Signal artifact required for relinking")
		}
		r.SignalSHA256 = a.Signal.SHA256
	}
	if !validDigest(r.SignalSHA256) {
		return fmt.Errorf("valid native Signal artifact pin required for relinking")
	}
	status, err := c.Controller.Apply(ctx, server, a.Helper, r)
	if err != nil {
		return err
	}
	var request signalaccount.NativeRelinkRequest
	if resume {
		if status.SignalRelink == nil {
			return fmt.Errorf("no retained Signal relink; use relink to start an explicit operation")
		}
		request = signalaccount.NativeRelinkRequest{Operation: status.SignalRelink.Operation, ReviewedDevices: true, Reason: status.SignalRelink.Reason}
	} else {
		if c.Prompt == nil {
			c.Prompt = TerminalPrompt{Input: os.Stdin, Output: c.Err}
		}
		answer, e := c.Prompt.Ask(ctx, "Review Signal > Settings > Linked devices and remove the old worker device (including any unconfirmed attempt). Delivery will pause and require fresh qualification. Type relink to create one replacement device", false)
		if e != nil {
			return e
		}
		if strings.TrimSpace(answer) != "relink" {
			return fmt.Errorf("Signal relinking deferred; no device was created")
		}
		operation, e := safefs.NewID("n")
		if e != nil {
			return e
		}
		request = signalaccount.NativeRelinkRequest{Operation: operation, ReviewedDevices: true, Reason: "operator reviewed linked devices and requested replacement of this worker session"}
	}
	// Beginning qualification pauses an admitted gateway through the existing
	// retained lifecycle. No observations are invented or marked passed here.
	if !resume && status.State != "initial_link" && (status.SignalRelink == nil || status.SignalRelink.Phase == "complete") {
		r.Action = "qualify-begin"
		if _, err = c.Controller.Apply(ctx, server, a.Helper, r); err != nil {
			return err
		}
	}
	r.Action = "signal-relink"
	r.NativeRelink = &request
	result, err := c.applyNotificationWithDisplay(ctx, server, a.Helper, r, v.Options)
	if result.State != "" {
		if writeErr := printControlResult(c.Out, v.Server, "notification-worker", result); writeErr != nil {
			return writeErr
		}
	}
	return err
}

func operateDeclaredSignalRelink(ctx context.Context, r ControlRequest, display io.Writer) (ControlResult, error) {
	out := ControlResult{Version: 1, Code: "ok"}
	if r.Desired.Notification == nil || r.Desired.Notification.Commands.Enabled {
		return out, fmt.Errorf("native alert relinking requires command intake disabled")
	}
	paths, err := ResolvePaths("notification-worker", r.Desired.Notification.Paths, r.Facts)
	if err != nil {
		return out, err
	}
	// Relinking must remain inspectable while its old account service is stopped.
	observed, err := install.InspectRetainedInstallation(ctx, paths.Installation)
	if err != nil {
		if os.IsNotExist(err) {
			return operateInitialSignalRepair(ctx, r, paths, display)
		}
		return out, err
	}
	if observed.Phase != "complete" || observed.Manifest.FreshSignal == nil {
		return out, fmt.Errorf("finish the retained native Signal service before relinking")
	}
	if r.Action == "signal-relink-status" {
		status, present, err := install.InspectFreshSignalRelink(ctx, *observed.Manifest.FreshSignal)
		if err != nil {
			return out, err
		}
		out.State = "linked"
		if present {
			out.SignalRelink = &status
			out.State = status.Phase
		}
		return out, nil
	}
	if observed.Manifest.Mode != "verification" || r.NativeRelink == nil || display == nil {
		return out, fmt.Errorf("pause delivery for qualification and supply an explicit private relink operation")
	}
	status, err := install.RelinkFreshSignal(ctx, *observed.Manifest.FreshSignal, *r.NativeRelink, display)
	out.SignalRelink = &status
	out.State = status.Phase
	if err != nil {
		out.Code = "signal_relink_pending"
		out.Next = "inspect linked devices, then run deploy notification-worker relink-resume " + r.Server + " to reconcile the same operation; relink starts a new device only after explicit review"
		return out, err
	}
	out.State = "relinked"
	out.Next = "record fresh Signal observations with deploy notification-worker qualify " + r.Server + ", then apply; existing queues and unknown delivery outcomes are retained"
	return out, nil
}

func operateInitialSignalRepair(ctx context.Context, r ControlRequest, paths ResolvedPaths, display io.Writer) (ControlResult, error) {
	out := ControlResult{Version: 1, State: "initial_link", Code: "ok"}
	d, err := safefs.Open(filepath.Join(paths.Control, "signal"))
	if err != nil {
		return out, err
	}
	defer d.Close()
	lease, err := d.Lock("operation.lock", true, false)
	if err != nil {
		return out, err
	}
	defer lease.Close()
	var journal OperationJournal
	if err = d.ReadJSON("operation.json", &journal); err != nil {
		return out, err
	}
	if validateOperationJournal(journal) != nil || journal.Complete || journal.Pins.DesiredHash != r.DesiredHash || journal.Pins.UID != r.Facts.UID || journal.Pins.Home != r.Facts.Home || journal.Pins.Artifacts["helper"] != r.HelperSHA256 || len(journal.Children) != 1 || journal.Children[0].Name != "signal-service" {
		return out, fmt.Errorf("initial Signal repair requires the exact interrupted setup")
	}
	p, ok := r.Desired.Notification.Providers["signal"]
	if !ok {
		return out, fmt.Errorf("Signal provider declaration missing")
	}
	resolved, err := ResolveSignalPaths(p, paths, r.Facts.Home, journal.Pins.Artifacts["signal"])
	if err != nil {
		return out, err
	}
	var pins signalSetupPins
	if err = d.ReadJSON("inputs.json", &pins); err != nil {
		return out, err
	}
	if pins.Paths != resolved || pins.Operation != journal.Children[0].Operation || pins.CLIHash != journal.Pins.Artifacts["signal"] {
		return out, fmt.Errorf("initial repair input authority changed")
	}
	current, present, err := signalaccount.ReadInitialLinkRepair(resolved.Account)
	if err != nil {
		return out, err
	}
	if r.Action == "signal-relink-status" {
		if present {
			out.SignalRelink = &signalaccount.NativeRelinkStatus{Version: 1, Operation: current.Operation, Phase: current.Phase, Reason: current.Reason}
		}
		return out, nil
	}
	if r.NativeRelink == nil || display == nil {
		return out, fmt.Errorf("initial Signal repair requires explicit device review and private display")
	}
	selector, err := ReadCredentialInput(resolved.AccountFile)
	if err != nil || inputDigest(selector) != pins.AccountHash {
		return out, fmt.Errorf("initial Signal account input changed")
	}
	native := signalaccount.NativeCLI{Path: resolved.Executable, SHA256: pins.CLIHash, Version: signalaccount.NativeVersion}
	repaired, err := signalaccount.RepairInitialNativeLink(ctx, resolved.Account, strings.TrimSpace(string(selector)), pins.AccountHash, pins.Operation, native, *r.NativeRelink, display)
	out.SignalRelink = &signalaccount.NativeRelinkStatus{Version: 1, Operation: repaired.Operation, Phase: repaired.Phase, Reason: repaired.Reason}
	if err != nil {
		out.Code = "signal_relink_pending"
		out.Next = "review linked devices and run deploy notification-worker relink-resume " + r.Server + " to reconcile this same operation"
		return out, err
	}
	out.State = "repaired"
	out.Next = "run deploy notification-worker resume " + r.Server + " to finish the original setup; provider tests and qualification remain separate"
	return out, nil
}
