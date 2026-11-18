package install

import (
	"context"
	"fmt"
	"io"

	"github.com/dryaf/deploy/internal/notification/signalaccount"
)

type freshSignalRelinkService struct {
	manifest FreshSignalManifest
	manager  userFreshSignalManager
}

func (s freshSignalRelinkService) Inspect(ctx context.Context) (signalaccount.ServiceState, error) {
	state, err := s.manager.Inspect(ctx, s.manifest)
	return signalaccount.ServiceState{Binding: s.manifest.ManifestHash, Active: state.Active}, err
}
func (s freshSignalRelinkService) Stop(ctx context.Context) error { return s.manager.Stop(ctx) }
func (s freshSignalRelinkService) Start(ctx context.Context) error {
	if err := s.manager.Start(ctx); err != nil {
		return err
	}
	return s.manager.Verify(ctx, s.manifest)
}

// RelinkFreshSignal preserves the enrolled inbox and immutable service files.
// It cannot change an account, recipient, executable or gateway identity.
func RelinkFreshSignal(ctx context.Context, ref FreshSignalReference, request signalaccount.NativeRelinkRequest, out io.Writer) (signalaccount.NativeRelinkStatus, error) {
	var status signalaccount.NativeRelinkStatus
	m, err := InspectFreshSignal(ctx, ref, false)
	if err != nil {
		return status, err
	}
	// Shared service ownership excludes removal/replacement while permitting
	// the paused gateway to inspect the unchanged service during maintenance.
	d, err := privateManagedDir(ref.Root, true)
	if err != nil {
		return status, err
	}
	operation, err := d.Lock("operation.lock", false, false)
	if err != nil {
		d.Close()
		return status, err
	}
	defer d.Close()
	defer operation.Close()
	actual, err := readFreshSignal(d, "ready.json")
	if err != nil || actual.ManifestHash != m.ManifestHash {
		return status, fmt.Errorf("Signal relink service changed")
	}
	if err = checkFreshSignalFiles(d, m, false); err != nil {
		return status, err
	}
	native := signalaccount.NativeCLI{Path: m.Spec.CLIFile, SHA256: m.Spec.CLISHA256, Version: m.Spec.CLIVersion}
	return signalaccount.RelinkNative(ctx, m.Spec.AccountState, m.binding(), native, request, freshSignalRelinkService{manifest: m}, out)
}

func InspectFreshSignalRelink(ctx context.Context, ref FreshSignalReference) (signalaccount.NativeRelinkStatus, bool, error) {
	m, err := InspectFreshSignal(ctx, ref, false)
	if err != nil {
		return signalaccount.NativeRelinkStatus{}, false, err
	}
	status, present, err := signalaccount.InspectNativeRelink(m.Spec.AccountState)
	if err == nil && present && status.Binding != m.binding() {
		return status, true, fmt.Errorf("Signal relink proof belongs to another service or account")
	}
	return status, present, err
}
