package signalaccount

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/notification/provider"
	"github.com/dryaf/deploy/internal/process"
	"github.com/dryaf/deploy/internal/safefs"
)

var recipientPhone = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)

func ValidateRecipientSelector(value string) error {
	if value == "self" || recipientPhone.MatchString(value) || provider.ValidSignalAccount(value) {
		return nil
	}
	return fmt.Errorf("Signal recipient must be self, an international +country-code phone number, or an ACI UUID")
}

// ResolveNativeRecipient is a setup-only read under the account lease. Sends
// never perform discovery, adopt a changed identity or retry a submission.
func ResolveNativeRecipient(ctx context.Context, path, selectorFile, recipient string, native NativeCLI, operation, recordHash string) (string, error) {
	if err := ValidateRecipientSelector(recipient); err != nil {
		return "", err
	}
	if provider.ValidSignalAccount(recipient) {
		return recipient, nil
	}
	if native.Version != NativeVersion || !safefs.ValidID(operation, "n") || !safefs.DigestPattern.MatchString(recordHash) {
		return "", fmt.Errorf("native recipient discovery requires exact current linking evidence")
	}
	selector, err := provider.ReadSecret(selectorFile)
	if err != nil {
		return "", fmt.Errorf("private Signal account unavailable")
	}
	cli, err := native.open()
	if err != nil {
		return "", err
	}
	defer cli.Close()
	lease, err := AcquireRuntime(path)
	if err != nil {
		return "", err
	}
	defer lease.Close()
	h, err := readHistory(lease.dir)
	if err != nil {
		return "", err
	}
	if len(h.Records) == 0 || h.Pending {
		return "", fmt.Errorf("completed Signal linking required")
	}
	last := h.Records[len(h.Records)-1]
	if last.Intent.ID != operation || protocol.Hash(last) != recordHash || last.Intent.Native == nil || last.Intent.Native.SHA256 != native.SHA256 || last.Intent.Native.Version != native.Version {
		return "", fmt.Errorf("Signal recipient resolution link evidence changed")
	}
	cmd := exec.Command("/proc/self/fd/4", "--config", path, "-a", selector, "resolveRecipient", "--", recipient)
	cmd.ExtraFiles = []*os.File{lease.File(), cli}
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + path, "LANG=C.UTF-8"}
	var output process.Buffer
	output.Limit = 4096
	cmd.Stdout = &output
	if err = process.RunContext(ctx, cmd, 25*time.Second, time.Second); err != nil {
		return "", fmt.Errorf("Signal recipient lookup failed; try self or an approved ACI UUID")
	}
	var result struct {
		ACI string `json:"aci"`
	}
	if err = safefs.DecodeJSON(output.Bytes(), &result, 4096); err != nil || !provider.ValidSignalAccount(result.ACI) {
		return "", fmt.Errorf("Signal recipient lookup was unavailable or ambiguous")
	}
	return strings.ToLower(result.ACI), nil
}
