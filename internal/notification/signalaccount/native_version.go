package signalaccount

import (
	"fmt"

	"github.com/dryaf/deploy/internal/notification/provider"
)

// NativeVersion identifies Deploy's bounded Go/libsignal transport. The full
// identifier is retained in link and service receipts, alongside the ELF hash.
const NativeVersion = "libsignal-0.96.4-v1"

// SupportedNativeVersion retains the old preview's explicitly distinct pins.
// It never grants authority to reinterpret or migrate another backend's state.
func SupportedNativeVersion(version string) bool {
	return version == NativeVersion || version == "0.14.9"
}

func NativeVersionOutput(version string) string {
	switch version {
	case NativeVersion:
		return "deploy-signal-native " + NativeVersion
	case "0.14.9":
		return "signal-cli 0.14.9"
	default:
		return ""
	}
}

// ValidateNativeRecipient prevents unsupported destinations from reaching a
// send boundary, where an ordinary local rejection would look uncertain.
func ValidateNativeRecipient(version, recipient string) error {
	if !SupportedNativeVersion(version) || version == NativeVersion && !provider.ValidSignalAccount(recipient) {
		return fmt.Errorf("native libsignal direct alerts require a recipient ACI UUID")
	}
	return nil
}
