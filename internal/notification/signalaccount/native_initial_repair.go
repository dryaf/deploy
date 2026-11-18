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

const initialRepairFile = "deploy-initial-link-repair.json"

type InitialLinkRepair struct {
	Version      int    `json:"version"`
	Operation    string `json:"operation"`
	OriginalLink string `json:"original_link"`
	NativeHash   string `json:"native_hash"`
	SelectorHash string `json:"selector_hash"`
	Reason       string `json:"reason"`
	Phase        string `json:"phase"`
}

func ReadInitialLinkRepair(path string) (InitialLinkRepair, bool, error) {
	d, err := accountDirectory(path)
	if err != nil {
		return InitialLinkRepair{}, false, err
	}
	defer d.Close()
	return readInitialLinkRepair(d)
}
func readInitialLinkRepair(d *safefs.Directory) (InitialLinkRepair, bool, error) {
	var r InitialLinkRepair
	err := d.ReadJSON(initialRepairFile, &r)
	if os.IsNotExist(err) {
		return r, false, nil
	}
	if err != nil {
		return r, false, err
	}
	if r.Version != 1 || !safefs.ValidID(r.Operation, "n") || !safefs.ValidID(r.OriginalLink, "n") || !safefs.DigestPattern.MatchString(r.NativeHash) || !safefs.DigestPattern.MatchString(r.SelectorHash) || r.Reason == "" || len(r.Reason) > 512 {
		return r, false, fmt.Errorf("invalid initial Signal repair")
	}
	switch r.Phase {
	case "prepared", "started", "verified", "complete":
	default:
		return r, false, fmt.Errorf("invalid initial repair phase")
	}
	return r, true, nil
}

// RepairInitialNativeLink is only for a reviewed, interrupted first link with
// no installed account owner. Existing state is archived; the original link
// operation is resolved after the pinned adapter confirms the chosen account.
func RepairInitialNativeLink(ctx context.Context, path, selector, selectorHash, original string, native NativeCLI, request NativeRelinkRequest, out io.Writer) (InitialLinkRepair, error) {
	var result InitialLinkRepair
	if ValidateRecipientSelector(selector) != nil || selector == "self" || !safefs.ValidID(original, "n") || !safefs.ValidID(request.Operation, "n") || !request.ReviewedDevices || request.Reason == "" || len(request.Reason) > 512 || native.Version != NativeVersion || !safefs.DigestPattern.MatchString(selectorHash) {
		return result, fmt.Errorf("initial Signal repair requires exact pins and explicit linked-device review")
	}
	d, err := accountDirectory(path)
	if err != nil {
		return result, err
	}
	defer d.Close()
	if err = requireNoNativeService(d); err != nil {
		return result, err
	}
	if err = requireNoRecovery(d); err != nil {
		return result, err
	}
	operation, err := d.Lock("deploy-native-relink-operation.lock", true, true)
	if err != nil {
		return result, err
	}
	defer operation.Close()
	h, err := readHistory(d)
	if err != nil {
		return result, err
	}
	if h.Pending || len(h.Records) == 0 {
		return result, fmt.Errorf("initial link history is unfinished")
	}
	last := h.Records[len(h.Records)-1]
	if last.Intent.ID != original || last.Intent.Native == nil || last.Intent.Native.SHA256 != native.SHA256 || last.Intent.Native.Version != native.Version || (h.status().State != "uncertain" && h.status().State != "reviewed") {
		return result, fmt.Errorf("initial repair must match the uncertain native first-link operation")
	}
	current, present, err := readInitialLinkRepair(d)
	if err != nil {
		return result, err
	}
	if present && current.Operation == request.Operation {
		if current.NativeHash != native.SHA256 || current.SelectorHash != selectorHash || current.OriginalLink != original || current.Reason != request.Reason {
			return result, fmt.Errorf("initial Signal repair pins changed")
		}
		result = current
	} else {
		if present {
			if err = d.Mkdir("deploy-initial-repair-history"); err != nil {
				return result, err
			}
			if err = d.WriteJSON("deploy-initial-repair-history/"+current.Operation+".json", current, false); err != nil && !os.IsExist(err) {
				return result, err
			}
		}
		result = InitialLinkRepair{Version: 1, Operation: request.Operation, OriginalLink: original, NativeHash: native.SHA256, SelectorHash: selectorHash, Reason: request.Reason, Phase: "prepared"}
		if err = d.WriteJSON(initialRepairFile, result, true); err != nil {
			return result, err
		}
	}
	if result.Phase == "complete" {
		return result, nil
	}
	if result.Phase != "verified" {
		serviceLease, err := d.Lock("deploy-service-link.lock", true, true)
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
		result.Phase = "started"
		err = d.WriteJSON(initialRepairFile, result, true)
		if err == nil {
			cmd := exec.Command("/proc/self/fd/4", "--config", path, "-a", selector, "relink", "--name", "deploy-notification-worker", "--operation", request.Operation)
			cmd.ExtraFiles = []*os.File{account.File(), cli}
			cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + path, "LANG=C.UTF-8"}
			cmd.Stdout = &linkOutput{writer: out, remaining: 32 << 10}
			err = process.RunContext(ctx, cmd, 5*time.Minute, 5*time.Second)
		}
		cli.Close()
		account.Close()
		serviceLease.Close()
		if err != nil {
			return result, fmt.Errorf("initial Signal repair is unconfirmed; resume the same operation after device inspection")
		}
		result.Phase = "verified"
		if err = d.WriteJSON(initialRepairFile, result, true); err != nil {
			return result, err
		}
	}
	if h.status().State == "uncertain" {
		if _, err = Resolve(path, original, "operator reviewed linked devices; pinned native repair "+request.Operation+" verified the account"); err != nil {
			return result, err
		}
	}
	result.Phase = "complete"
	return result, d.WriteJSON(initialRepairFile, result, true)
}
