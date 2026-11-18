package install

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/notification/signalaccount"
	"github.com/dryaf/deploy/internal/safefs"
	"github.com/dryaf/deploy/internal/testutil"
)

func TestNativeSignalSessionChangeInvalidatesPriorQualification(t *testing.T) {
	spec, installer, _, native := freshSignalGatewayFixture(t, false)
	m, err := installer.ensureVerification(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	d, err := safefs.Open(spec.Root)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := managedRuntime(d, m)
	d.Close()
	if err != nil {
		t.Fatal(err)
	}
	before, err := qualificationBinding(m, runtime)
	if err != nil {
		t.Fatal(err)
	}
	account, err := safefs.Open(native.Spec.AccountState)
	if err != nil {
		t.Fatal(err)
	}
	defer account.Close()
	op := testutil.ID(t, "n")
	status := signalaccount.NativeRelinkStatus{Version: 1, Operation: op, Binding: native.binding(), Phase: "started", Reason: "operator reviewed linked devices"}
	if err = account.WriteJSON("deploy-native-relink-control.json", status, false); err != nil {
		t.Fatal(err)
	}
	if _, err = qualificationBinding(m, runtime); err == nil {
		t.Fatal("uncertain replacement reused qualification")
	}
	status.Phase = "complete"
	if err = account.WriteJSON("deploy-native-relink-control.json", status, true); err != nil {
		t.Fatal(err)
	}
	after, err := qualificationBinding(m, runtime)
	if err != nil {
		t.Fatal(err)
	}
	if protocol.Hash(before) == protocol.Hash(after) || after.Inputs["provider/signal/native_session"] != protocol.Hash(status) {
		t.Fatal("replacement session did not invalidate old observations")
	}
	if after.Manifest.Identity != before.Manifest.Identity || after.Manifest.FreshSignal.Root != filepath.Clean(native.Spec.Root) {
		t.Fatal("session renewal changed gateway/service identity")
	}
}
