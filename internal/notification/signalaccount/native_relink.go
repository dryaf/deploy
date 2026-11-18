package signalaccount

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/dryaf/deploy/internal/process"
	"github.com/dryaf/deploy/internal/safefs"
)

const nativeRelinkControl = "deploy-native-relink-control.json"

type NativeRelinkRequest struct {
	Operation       string `json:"operation"`
	ReviewedDevices bool   `json:"reviewed_devices"`
	Reason          string `json:"reason"`
}
type NativeRelinkStatus struct {
	Version   int                  `json:"version"`
	Operation string               `json:"operation"`
	Binding   NativeServiceBinding `json:"binding"`
	Phase     string               `json:"phase"`
	Reason    string               `json:"reason"`
}

func readNativeRelink(d *safefs.Directory) (NativeRelinkStatus, bool, error) {
	var r NativeRelinkStatus
	err := d.ReadJSON(nativeRelinkControl, &r)
	if os.IsNotExist(err) {
		return r, false, nil
	}
	if err != nil {
		return r, false, err
	}
	if r.Version != 1 || !safefs.ValidID(r.Operation, "n") || r.Binding.validate(d.File().Name()) != nil || len(r.Reason) == 0 || len(r.Reason) > 512 {
		return r, false, fmt.Errorf("invalid native Signal relink control")
	}
	switch r.Phase {
	case "prepared", "stopped", "started", "verified", "complete":
	default:
		return r, false, fmt.Errorf("invalid native Signal relink phase")
	}
	return r, true, nil
}

func requireNativeRelinkComplete(d *safefs.Directory) error {
	if initial, present, err := readInitialLinkRepair(d); err != nil {
		return err
	} else if present && initial.Phase != "complete" {
		return fmt.Errorf("initial native Signal repair requires explicit resume")
	}
	r, present, err := readNativeRelink(d)
	if err != nil {
		return err
	}
	// Prepared records precede stopping the unchanged service. No account work
	// is allowed until the stopped fence is durable; keeping its old runtime
	// available here avoids racing a manager inspection against auto-restart.
	if present && r.Phase != "complete" && r.Phase != "prepared" {
		return fmt.Errorf("native Signal relinking requires explicit resume or device review")
	}
	if present {
		var owner nativeOwnerIntent
		var claimed bool
		if claimed, err = readRecord(d, nativeOwnerFile, &owner); err != nil {
			return err
		}
		if !claimed || !owner.Complete || owner.Binding != r.Binding {
			return fmt.Errorf("native Signal relink ownership proof changed")
		}
	}
	return nil
}

func InspectNativeRelink(path string) (NativeRelinkStatus, bool, error) {
	d, err := accountDirectory(path)
	if err != nil {
		return NativeRelinkStatus{}, false, err
	}
	defer d.Close()
	return readNativeRelink(d)
}

// RelinkNative replaces only the linked device session, retaining the account
// ACI, gateway identity, destination and first-install ownership receipt. The
// caller has already paused gateway delivery for fresh qualification. Native
// account state is archived by the adapter and uncertain linking is not retried.
func RelinkNative(ctx context.Context, path string, b NativeServiceBinding, native NativeCLI, request NativeRelinkRequest, svc Service, out io.Writer) (NativeRelinkStatus, error) {
	var result NativeRelinkStatus
	if !safefs.ValidID(request.Operation, "n") || !request.ReviewedDevices || len(request.Reason) == 0 || len(request.Reason) > 512 || b.validate(path) != nil || native.Version != NativeVersion || native.SHA256 != b.CLISHA256 || svc == nil || out == nil {
		return result, fmt.Errorf("native relink requires exact ownership and explicit linked-device review")
	}
	if err := InspectNativeService(path, b); err != nil {
		return result, err
	}
	d, err := accountDirectory(path)
	if err != nil {
		return result, err
	}
	defer d.Close()
	operation, err := d.Lock("deploy-native-relink-operation.lock", true, true)
	if err != nil {
		return result, err
	}
	defer operation.Close()
	current, present, err := readNativeRelink(d)
	if err != nil {
		return result, err
	}
	if present && current.Binding != b {
		return result, fmt.Errorf("native relink service ownership changed")
	}
	if present && current.Operation == request.Operation {
		if current.Reason != request.Reason {
			return result, fmt.Errorf("native relink reason changed")
		}
		result = current
	} else {
		if present {
			if err = d.Mkdir("deploy-native-relink-history"); err != nil {
				return result, err
			}
			if err = d.WriteJSON("deploy-native-relink-history/"+current.Operation+".json", current, false); err != nil && !os.IsExist(err) {
				return result, err
			}
		}
		result = NativeRelinkStatus{Version: 1, Operation: request.Operation, Binding: b, Phase: "prepared", Reason: request.Reason}
		if err = d.WriteJSON(nativeRelinkControl, result, true); err != nil {
			return result, err
		}
	}
	advance := func(phase string) error { result.Phase = phase; return d.WriteJSON(nativeRelinkControl, result, true) }
	state, err := svc.Inspect(ctx)
	if err != nil || state.Binding != b.ServiceHash {
		return result, fmt.Errorf("native relink service changed")
	}
	if result.Phase == "complete" {
		if !state.Active {
			err = svc.Start(ctx)
		}
		return result, err
	}
	if err = svc.Stop(ctx); err != nil {
		return result, err
	}
	state, err = svc.Inspect(ctx)
	if err != nil || state.Active || state.Binding != b.ServiceHash {
		return result, fmt.Errorf("native Signal service did not stop")
	}
	serviceLease, err := d.Lock("deploy-service-link.lock", true, false)
	if err != nil {
		return result, err
	}
	account, err := acquire(path)
	if err != nil {
		serviceLease.Close()
		return result, err
	}
	cli, err := native.open()
	if err != nil {
		account.Close()
		serviceLease.Close()
		return result, err
	}
	if result.Phase == "prepared" {
		if err = advance("stopped"); err != nil {
			cli.Close()
			account.Close()
			serviceLease.Close()
			return result, err
		}
	}
	if result.Phase != "verified" {
		if err = advance("started"); err == nil {
			cmd := exec.Command("/proc/self/fd/4", "--config", path, "-a", b.Account, "relink", "--name", "deploy-notification-worker", "--operation", request.Operation)
			cmd.ExtraFiles = []*os.File{account.File(), cli}
			cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + path, "LANG=C.UTF-8"}
			cmd.Stdout = &linkOutput{writer: out, remaining: 32 << 10}
			err = process.RunContext(ctx, cmd, 5*time.Minute, 5*time.Second)
		}
		if err == nil {
			err = advance("verified")
		}
	}
	cli.Close()
	account.Close()
	serviceLease.Close()
	if err != nil {
		return result, fmt.Errorf("native Signal relink outcome needs review; resume the same operation without creating another device")
	}
	// The native adapter has verified the replacement account against b.Account.
	// Publish runtime admission before restarting the unchanged owned service.
	if err = advance("complete"); err != nil {
		return result, err
	}
	if err = svc.Start(ctx); err != nil {
		return result, err
	}
	state, err = svc.Inspect(ctx)
	if err != nil || !state.Active || state.Binding != b.ServiceHash {
		return result, fmt.Errorf("native Signal service restart is unconfirmed")
	}
	return result, nil
}
