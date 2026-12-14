package install

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/notification/worker"
	"github.com/dryaf/deploy/internal/safefs"
	"golang.org/x/sys/unix"
)

// Setup installs the original unversioned helper. An ordinary update keeps
// the previous one. Only these migrations publish a helper in the new release.
func replacesManagedHelper(operation string) bool {
	switch operation {
	case "enroll-bootstrap", "migrate-schema", "migrate-led", "adopt-recovery", "upgrade-helper", "adopt-signal", "supervise-signal", "migrate-signal-profiles":
		return true
	}
	return isManagedPolicyOperation(operation)
}

func validateManagedPreparation(operation string, spec ManagedSpec) error {
	if operation != "setup" && operation != "update" && !replacesManagedHelper(operation) {
		return fmt.Errorf("invalid preparation operation")
	}
	nextSignal := operation == "adopt-recovery" && spec.SignalVerification != nil
	if !nextSignal && (operation == "adopt-signal" || operation == "supervise-signal") != (spec.SignalVerification != nil) {
		return fmt.Errorf("adopt-signal and supervise-signal require signal_verification")
	}
	if len(spec.SignalConversations) != 0 && operation != "migrate-signal-profiles" {
		return fmt.Errorf("Signal conversation enrollment requires migrate-signal-profiles")
	}
	if err := spec.validate(); err != nil {
		return err
	}
	if (operation == "adopt-recovery") != (spec.RecoveryCommitHash != "") {
		return fmt.Errorf("only adopt-recovery requires recovery_commit_hash in its spec")
	}
	return nil
}

// A crash here can leave a private sibling, never a partial installation at root.
func stageManagedRoot(parent *safefs.Directory, root string) (string, error) {
	if f, err := parent.Sub(filepath.Base(root)); err == nil {
		f.Close()
		return "", fmt.Errorf("installation root already exists; use resume")
	} else if !os.IsNotExist(err) {
		return "", err
	}
	id, err := safefs.NewID("n")
	if err != nil {
		return "", err
	}
	staging := ".notification-" + id
	if err := unix.Mkdirat(int(parent.File().Fd()), staging, 0700); err != nil {
		return "", err
	}
	return staging, nil
}

func (spec ManagedSpec) signalTransition(operation string, before ManagedManifest, c Runtime, raw []byte) (SignalVerificationManifest, error) {
	if operation == "adopt-recovery" {
		return validateManagedNextSignalChange(before, c, raw, *spec.SignalVerification, spec.RecoveryCommitHash)
	}
	return validateManagedSignalTransition(operation, before, c, raw, *spec.SignalVerification)
}

// Check the exact completed predecessor while holding operation.lock. Use
// the runtime verified together with the predecessor for read-only preflight.
func managedPredecessor(ctx context.Context, d *safefs.Directory, operation string, spec ManagedSpec, expected string, c Runtime, raw []byte) (*ManagedManifest, error) {
	nextSignal := operation == "adopt-recovery" && spec.SignalVerification != nil
	j, err := readManagedJournal(d)
	if err != nil {
		return nil, err
	}
	if j.Phase != "complete" {
		return nil, fmt.Errorf("unfinished operation; resume it before updating")
	}
	if err = validateManagedPointer(d, j, true); err != nil {
		return nil, err
	}
	b := j.Intent.After
	if operation != "adopt-recovery" {
		if err = refuseManagedRecoveryPreparation(d, b); err != nil {
			return nil, err
		}
	}
	if b.Mode == "delivery" {
		return nil, fmt.Errorf("deactivate delivery before changing the installation")
	}
	if b.DeliveryOwnerHash != "" && operation != "update" && operation != "upgrade-helper" && operation != "adopt-recovery" {
		return nil, fmt.Errorf("delivery-enrolled state requires an explicit future migration")
	}
	if b.RecoveryCommitHash != "" && (operation == "migrate-schema" || operation == "migrate-led") {
		return nil, fmt.Errorf("recovered runtime migration requires ancestor support")
	}
	if (operation == "adopt-recovery" || operation == "upgrade-helper") && b.Mode != "verification" {
		return nil, fmt.Errorf("helper upgrade/recovery adoption requires an installed verification service")
	}
	if protocol.Hash(b.FreshSignal) != protocol.Hash(spec.FreshSignal) {
		return nil, fmt.Errorf("fresh Signal ownership must remain explicit and unchanged")
	}
	if expected != "" && protocol.Hash(b) != expected {
		return nil, fmt.Errorf("installation changed while preparing rollback; review the current revision")
	}
	if b.Root != spec.Root || b.Paths.State != spec.State || b.UnitDirectory != spec.UnitDirectory || (!isManagedPolicyOperation(operation) && operation != "enroll-bootstrap" && operation != "migrate-led" && operation != "adopt-signal" && !nextSignal && b.ConfigHash != protocol.Hash(c)) {
		return nil, fmt.Errorf("update changes identity, configuration or schema; explicit migration required")
	}
	if operation == "migrate-schema" {
		if b.Schema != 9 || worker.StorageSchemaVersion() != 10 || b.Mode != "verification" {
			return nil, fmt.Errorf("only an installed verification schema 9 -> 10 migration is supported")
		}
	} else if b.Schema != worker.StorageSchemaVersion() {
		return nil, fmt.Errorf("schema change requires migrate-schema")
	}
	var successor *SignalVerificationReference
	if (operation == "supervise-signal" || nextSignal) && b.SignalVerification != nil && b.SignalVerification.ServiceRoot != "" {
		successor = spec.SignalVerification
	}
	previous, err := verifyManagedArtifactsPolicy(d, b, operation == "migrate-schema", "", successor)
	if err != nil {
		return nil, err
	}
	if operation == "adopt-recovery" && b.SignalVerification != nil && !nextSignal {
		return nil, fmt.Errorf("later Signal recovery requires the successor endpoint reference")
	}

	switch {
	case spec.SignalVerification != nil:
		_, err = spec.signalTransition(operation, b, c, raw)
	case isManagedPolicyOperation(operation):
		err = preflightManagedPolicy(ctx, b, previous, c, operation)
	case operation == "enroll-bootstrap":
		if err = validateManagedBootstrapChange(b, previous, c); err != nil {
			return nil, err
		}
		var outputOperation string
		var outputDisabled bool
		if b.LEDOutput != nil {
			outputOperation, outputDisabled = b.LEDOutput.Operation, b.LEDOutput.Disabled
		}

		err = worker.PreflightBootstrapEnrollment(ctx, b.Paths.State, b.Identity, previous.Worker, c.Worker, outputOperation, outputDisabled)
	case operation == "migrate-led":
		if b.Mode != "verification" {
			return nil, fmt.Errorf("LED migration requires an installed verification service")
		}
		if err = validateManagedLEDChange(previous, c); err != nil {
			return nil, err
		}
		err = worker.PreflightManagedLEDBindings(ctx, b.Paths.State, previous.Worker, c.Worker, b.Identity)
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func (i managedInstaller) unitBeforePreparation(ctx context.Context, units *safefs.Directory, before *ManagedManifest) ([]byte, error) {
	unit, present, err := managedUnitBytes(units)
	if err != nil {
		return nil, err
	}
	if before == nil || before.Mode == "uninstalled" {
		if present {
			return nil, fmt.Errorf("refusing to replace an unowned unit")
		}
		s, err := i.services.Inspect(ctx)
		if err != nil {
			return nil, err
		}
		if s.Load != "not-found" || s.Active != "inactive" || s.Fragment != "" || s.DropIns != "" {
			return nil, fmt.Errorf("service name is already owned in user manager")
		}
	} else {
		if !present || managedDigest(unit) != before.UnitHash {
			return nil, fmt.Errorf("installed unit changed")
		}
		if _, err = inspectManagedService(ctx, i.services, *before, false); err != nil {
			return nil, err
		}
	}
	return unit, nil
}

// Setup adopts only an existing inactive store. Update can stage artifacts
// while its runtime owns the store; resume verifies identity after stopping it.
func managedPreparationIdentity(ctx context.Context, spec ManagedSpec, c Runtime, before *ManagedManifest) (protocol.Identity, error) {
	if before != nil {
		if spec.RecoveryCommitHash == "" {
			return before.Identity, nil
		}
		review, err := worker.ReviewPublishedRecovery(ctx, spec.State, c.Worker, spec.RecoveryCommitHash)
		if err != nil {
			return protocol.Identity{}, err
		}
		if review.Before != before.Identity {
			return protocol.Identity{}, fmt.Errorf("publication does not recover this installation")
		}
		return review.After, nil
	}
	var identity protocol.Identity
	stateDir, err := privateManagedDir(spec.State, true)
	if err != nil {
		return protocol.Identity{}, err
	}
	err = stateDir.ReadJSON("identity.json", &identity)
	stateDir.Close()
	if err != nil {
		return protocol.Identity{}, err
	}
	var s *worker.Store
	if c.Bootstrap {
		s, err = worker.OpenBootstrapVerification(spec.State, c.Worker, identity, "")
	} else {
		s, err = worker.OpenManagedVerification(spec.State, c.Worker, identity)
	}
	if err != nil {
		return protocol.Identity{}, err
	}
	identity = s.Identity()
	err = s.RequireInactiveProducers()
	closeErr := s.Close()
	if err != nil {
		return protocol.Identity{}, err
	}
	return identity, closeErr
}

func newManagedRevision(spec ManagedSpec, c Runtime, raw []byte, identity protocol.Identity, before *ManagedManifest, replaceHelper bool) (ManagedManifest, error) {
	revision, err := safefs.NewID("n")
	if err != nil {
		return ManagedManifest{}, err
	}

	var id string
	if before == nil {
		id, err = safefs.NewID("n")
		if err != nil {
			return ManagedManifest{}, err
		}
	} else {
		id = before.Installation
	}
	m := ManagedManifest{
		FreshSignal: spec.FreshSignal, Version: managedVersion, Installation: id, Revision: revision,
		Root: spec.Root, UnitDirectory: spec.UnitDirectory, Identity: identity,
		Paths: ServicePaths{
			Executable: filepath.Join(spec.Root, "releases", revision, "deploy"),
			Config:     filepath.Join(spec.Root, "releases", revision, "runtime.json"),
			State:      spec.State, Socket: filepath.Join(spec.State, "api.sock"), DeniedPaths: spec.DeniedPaths,
		},
		RuntimeHash: managedDigest(raw), ConfigHash: protocol.Hash(c), BinaryHash: spec.BinarySHA256,
		HelperHash: spec.BinarySHA256, Schema: worker.StorageSchemaVersion(), Mode: "verification",
	}
	if before != nil {
		m.HelperHash = before.HelperHash
		m.HelperRevision = before.HelperRevision
		m.RecoveryCommitHash = before.RecoveryCommitHash
		m.TelegramRenewalID = before.TelegramRenewalID
		m.LEDOutput = before.LEDOutput
		m.SignalVerification = before.SignalVerification
		m.SignalProfiles = before.SignalProfiles
		m.DeliveryOwnerHash = before.DeliveryOwnerHash
		m.DeliveryOwnerConfigHash = before.DeliveryOwnerConfigHash
		m.ReportCredentialHistory = before.ReportCredentialHistory
		m.CommandHistoryHash = before.CommandHistoryHash
		m.DeliveryRecovery = before.DeliveryRecovery
	}
	if replaceHelper {
		m.HelperRevision = m.Revision
		m.HelperHash = m.BinaryHash
	}
	return m, nil
}

func writeManagedRelease(d *safefs.Directory, m ManagedManifest, binary, raw []byte, setup bool) error {
	if err := d.Capacity(int64(len(binary))*2 + 32<<20); err != nil {
		return err
	}
	if err := limitManagedHistory(d); err != nil {
		return err
	}
	if err := d.Mkdir("releases/" + m.Revision); err != nil {
		return err
	}
	release, err := d.Sub("releases/" + m.Revision)
	if err != nil {
		return err
	}
	err = frozenManagedFile(release, "deploy", binary, 0700)
	if err == nil {
		err = frozenManagedFile(release, "runtime.json", raw, 0600)
	}
	if err == nil && m.HelperRevision == m.Revision {
		err = frozenManagedFile(release, "recovery-helper", binary, 0700)
	}
	release.Close()
	if err != nil {
		return err
	}
	if setup {
		return frozenManagedFile(d, managedHelperName(m), binary, 0700)
	}
	return nil
}

// Keep the caller's distinction between failures that return the proposed
// manifest and failures that return no installation.
func (i managedInstaller) probePreparedRelease(ctx context.Context, d *safefs.Directory, m ManagedManifest, c Runtime, operation string) (ManagedManifest, error) {
	var zero ManagedManifest
	if err := i.probe(ctx, d, "releases/"+m.Revision+"/deploy", m.BinaryHash, m.HelperRevision != ""); err != nil {
		return zero, err
	}
	if err := i.probe(ctx, d, managedHelperName(m), m.HelperHash, m.HelperRevision != ""); err != nil {
		return zero, err
	}
	if operation == "migrate-led" {
		if err := i.probeLEDMapping(ctx, d, m); err != nil {
			return zero, err
		}
	}
	if err := i.probeRecovery(ctx, d, m); err != nil {
		return zero, err
	}
	if operation == "upgrade-helper" {
		if err := i.probeHelperUpgrade(ctx, d, m, c); err != nil {
			return zero, err
		}
	}
	if err := i.probeTelegramRenewal(ctx, d, m); err != nil {
		return zero, err
	}
	if c.Bootstrap || operation == "enroll-bootstrap" {
		if err := capabilityProbe("__managed-bootstrap-probe", i.bootstrapProbe).checkPair(ctx, d, m); err != nil {
			return m, err
		}
	}
	if err := i.requireEnrollmentCapabilities(ctx, d, m, c, operation); err != nil {
		return m, err
	}
	if err := i.requireEnrolledLimitsCapability(ctx, d, m, enrolledPolicyOperation(operation)); err != nil {
		return zero, err
	}
	if err := i.requireBootstrapLimitsCapability(ctx, d, m, isManagedPolicyOperation(operation)); err != nil {
		return m, err
	}
	if operation == "bootstrap-providers" || operation == "enrolled-providers" {
		if err := i.probeSignalDelivery(ctx, d, m, c); err != nil {
			return zero, err
		}
	}
	if err := i.probeLEDEndpoint(ctx, d, m, c); err != nil {
		return m, err
	}
	if err := i.requireLEDMappingOutputCapability(ctx, d, m); err != nil {
		return zero, err
	}
	if err := i.probeLEDOutput(ctx, d, m); err != nil {
		return m, err
	}
	if err := i.probeSignalAndDelivery(ctx, d, m); err != nil {
		return zero, err
	}
	return zero, i.checkSignalVerification(ctx, m)
}
