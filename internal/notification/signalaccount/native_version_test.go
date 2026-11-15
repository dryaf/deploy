package signalaccount

import "testing"

func TestNativeBackendVersionsRemainDistinct(t *testing.T) {
	if !SupportedNativeVersion(NativeVersion) || NativeVersionOutput(NativeVersion) != "deploy-signal-native libsignal-0.96.4-v1" {
		t.Fatal("native libsignal backend is not explicitly identified")
	}
	if !SupportedNativeVersion("0.14.9") || NativeVersionOutput("0.14.9") != "signal-cli 0.14.9" {
		t.Fatal("retained preview evidence reinterpreted")
	}
	for _, version := range []string{"", "0.96.4", "libsignal-0.97.2-v1", "signal-cli 0.14.9"} {
		if SupportedNativeVersion(version) || NativeVersionOutput(version) != "" {
			t.Fatal("unreviewed backend admitted")
		}
	}
}

func TestNativeRecipientMustBeACI(t *testing.T) {
	if err := ValidateNativeRecipient(NativeVersion, "22222222-2222-4222-8222-222222222222"); err != nil {
		t.Fatal(err)
	}
	for _, recipient := range []string{"", "+4312345", "group:abc", "22222222-2222-4222-8222-222222222222\n"} {
		if err := ValidateNativeRecipient(NativeVersion, recipient); err == nil {
			t.Fatal("unsupported destination admitted")
		}
	}
}
