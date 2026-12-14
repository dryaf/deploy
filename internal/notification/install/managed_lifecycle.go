package install

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/notification/worker"
	"github.com/dryaf/deploy/internal/safefs"
)

// managedInstaller coordinates files and a user manager. Its crash hook is only
// supplied by tests; every hook follows a durable boundary or external effect.
type managedInstaller struct {
	signalDeliveryProbe              managedCapabilityProbe
	commandProvidersProbe            managedCapabilityProbe
	commandRoutesProbe               managedCapabilityProbe
	commandProducerProbe             managedCapabilityProbe
	commandFreshnessProbe            managedCapabilityProbe
	commandLimitsProbe               managedCapabilityProbe
	commandPauseProbe                managedCapabilityProbe
	deliveryLimitsProbe              managedCapabilityProbe
	deliveryProvidersProbe           managedCapabilityProbe
	sharedActivityProbe              managedCapabilityProbe
	deliveryPauseProbe               managedCapabilityProbe
	bootstrapProvidersProbe          managedCapabilityProbe
	enrolledLimitsProbe              managedCapabilityProbe
	bootstrapLimitsProbe             managedCapabilityProbe
	bootstrapEnrollmentLEDProbe      managedCapabilityProbe
	bootstrapEnrollmentCommandsProbe managedCapabilityProbe
	bootstrapProbe                   managedCapabilityProbe
	commandRecoveryProbe             managedCapabilityProbe
	telegramHandoffProbe             managedCapabilityProbe
	commandPolicyProbe               managedCapabilityProbe
	commandProbe                     managedCapabilityProbe
	deliveryRecoveryProbe            managedCapabilityProbe
	deliveryProbe                    managedCapabilityProbe
	deliveryInspect                  func(context.Context, ManagedManifest, bool) error
	services                         managedServices
	signalProbe                      managedCapabilityProbe
	signalProfilesProbe              managedCapabilityProbe
	signalCheck                      func(context.Context, ManagedManifest) error
	probe                            func(context.Context, *safefs.Directory, string, string, bool) error
	nextRecoveryProbe                managedCapabilityProbe
	recoveryProbe                    managedCapabilityProbe
	helperProbe                      managedCapabilityProbe
	telegramProbe                    managedCapabilityProbe
	telegramTransport                http.RoundTripper
	ledEndpointProbe                 managedCapabilityProbe
	ledOutputProbe                   managedCapabilityProbe
	ledProbe                         managedCapabilityProbe
	ledDeliveryProbe                 managedCapabilityProbe
	ledAPI                           func(string) worker.LEDAPI
	fault                            func(string) error
}

func newManagedInstaller() managedInstaller {
	return managedInstaller{services: userManagedServices{}, probe: probeManagedBinary}
}
func (i managedInstaller) boundary(name string) error {
	if i.fault != nil {
		return i.fault(name)
	}
	return nil
}

func managedUnitDirectory(path string) (*safefs.Directory, error) {
	d, err := privateManagedDir(path, false)
	if err != nil {
		return nil, err
	}
	sub, e := d.Sub(managedUnit + ".d")
	if e == nil {
		sub.Close()
		d.Close()
		return nil, fmt.Errorf("remove unowned service drop-ins before installation")
	}
	if !os.IsNotExist(e) {
		d.Close()
		return nil, e
	}
	return d, nil
}

func managedUnitBytes(d *safefs.Directory) ([]byte, bool, error) {
	b, err := ownedManagedFile(d, managedUnit, 1<<20)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	return b, err == nil, err
}

func (i managedInstaller) prepare(ctx context.Context, operation string, spec ManagedSpec) (ManagedManifest, error) {
	return i.prepareExpected(ctx, operation, spec, "")
}

// expected pins the complete manifest reviewed by a retained-release rollback.
// The operation lease protects the check through durable intent publication.
func (i managedInstaller) prepareExpected(ctx context.Context, operation string, spec ManagedSpec, expected string) (ManagedManifest, error) {
	var zero ManagedManifest
	if err := validateManagedPreparation(operation, spec); err != nil {
		return zero, err
	}
	nextSignal := operation == "adopt-recovery" && spec.SignalVerification != nil
	units, err := managedUnitDirectory(spec.UnitDirectory)
	if err != nil {
		return zero, err
	}
	defer units.Close()
	raw, err := readManagedInput(spec.RuntimeFile, safefs.MaxRecordBytes)
	if err != nil {
		return zero, err
	}
	c, err := decodeRuntime(raw)
	if err != nil {
		return zero, err
	}
	if spec.FreshSignal != nil {
		var native FreshSignalManifest
		native, err = InspectFreshSignal(ctx, *spec.FreshSignal, false)
		if err == nil {
			err = validateFreshSignalGatewayManifestPolicy(native, spec.Root, spec.State, spec.UnitDirectory, c, operation != "bootstrap-providers" && operation != "enrolled-providers")
		}
		if err != nil {
			return zero, err
		}
	}
	if operation == "setup" {
		if err = verifyReplacementEnrollment(spec, c); err != nil {
			return zero, err
		}
	}
	binary, err := readManagedInput(spec.BinaryFile, maxManagedBinary)
	if err != nil {
		return zero, err
	}
	if managedDigest(binary) != spec.BinarySHA256 {
		return zero, fmt.Errorf("input executable does not match requested SHA256")
	}
	if err = checkManagedELF(binary); err != nil {
		return zero, err
	}
	var d *safefs.Directory
	var before *ManagedManifest
	var lock *safefs.Lock
	var parent *safefs.Directory
	var staging string
	if operation == "setup" {
		parent, err = privateManagedDir(filepath.Dir(spec.Root), false)
		if err != nil {
			return zero, err
		}
		defer parent.Close()
		staging, err = stageManagedRoot(parent, spec.Root)
		if err != nil {
			return zero, err
		}
		d, err = parent.Sub(staging)
		if err != nil {
			return zero, err
		}
	} else {
		d, err = privateManagedDir(spec.Root, true)
		if err != nil {
			return zero, err
		}
	}
	defer d.Close()
	lock, err = d.Lock("operation.lock", true, operation == "setup")
	if err != nil {
		return zero, err
	}
	defer lock.Close()
	if err = requireManagedNotRetired(d); err != nil {
		return zero, err
	}
	if operation == "setup" {
		lease, e := d.Lock("installation.lock", true, true)
		if e != nil {
			return zero, e
		}
		lease.Close()
	} else {
		before, err = managedPredecessor(ctx, d, operation, spec, expected, c, raw)
		if err != nil {
			return zero, err
		}
	}
	unit, err := i.unitBeforePreparation(ctx, units, before)
	if err != nil {
		return zero, err
	}
	identity, err := managedPreparationIdentity(ctx, spec, c, before)
	if err != nil {
		return zero, err
	}
	m, err := newManagedRevision(spec, c, raw, identity, before, replacesManagedHelper(operation))
	if err != nil {
		return zero, err
	}

	// The endpoint, profiles and journal belong to one operation.
	opid, err := safefs.NewID("n")
	if err != nil {
		return zero, err
	}
	var profileManifest signalProfilesManifest
	var profileRuntime []byte
	if operation == "migrate-signal-profiles" {
		if before == nil || before.SignalVerification == nil {
			return zero, fmt.Errorf("Signal profile migration requires an adopted endpoint")
		}
		endpoint, e := readManagedSignalBinding(d, *before)
		if e != nil {
			return zero, e
		}
		profileManifest, profileRuntime, err = prepareSignalProfilesEnrolled(*before, raw, endpoint, opid, spec.SignalConversations)
		if err != nil {
			return zero, err
		}
		m.SignalProfiles = &ManagedSignalProfiles{Operation: opid, Hash: protocol.Hash(profileManifest), Conversations: len(profileManifest.Conversations) != 0}
	}
	var signalEndpoint SignalVerificationManifest
	if spec.SignalVerification != nil {
		m.SignalVerification = &ManagedSignalBinding{SignalVerificationReference: *spec.SignalVerification, Operation: opid}
		// Recheck after inspecting the service and reviewing any recovery.
		signalEndpoint, err = spec.signalTransition(operation, *before, c, raw)
		if err != nil {
			return zero, err
		}
	}
	if m.SignalVerification != nil {
		p, e := inspectSignalVerificationPublication(m.SignalVerification.SignalVerificationReference)
		if e != nil {
			return zero, e
		}
		if managedDigest(raw) != p.NextGatewaySHA256 {
			return zero, fmt.Errorf("Signal verification configuration bytes changed")
		}
	}
	if operation == "adopt-recovery" {
		m.RecoveryCommitHash = spec.RecoveryCommitHash
		m.TelegramRenewalID = ""
		if before.DeliveryOwnerHash != "" {
			m.DeliveryRecovery = &worker.ManagedDeliveryRecovery{Version: 1, Owner: deliveryOwner(*before, c), Before: before.Identity, After: m.Identity, CommitHash: m.RecoveryCommitHash}
			if before.DeliveryRecovery != nil {
				m.DeliveryRecovery.Version = 2
			}
		}
	}
	if nextSignal && before.SignalProfiles != nil {
		profileManifest, profileRuntime, err = prepareNextSignalProfiles(d, *before, m, raw, signalEndpoint, opid)
		if err != nil {
			return zero, err
		}
		m.SignalProfiles = &ManagedSignalProfiles{Operation: opid, Hash: protocol.Hash(profileManifest), Conversations: before.SignalProfiles.Conversations}
	}
	if operation == "adopt-recovery" && before.CommandHistoryHash != "" {
		r, e := commandRecoveryBinding(*before, m)
		if e != nil {
			return zero, e
		}
		m.CommandHistoryHash = protocol.Hash(r)
	}
	body, err := renderManagedUnit(m)
	if err != nil {
		return zero, err
	}
	m.UnitHash = managedDigest([]byte(body))
	if err = m.validate(); err != nil {
		return zero, err
	}
	if err = writeManagedRelease(d, m, binary, raw, before == nil); err != nil {
		return zero, err
	}
	if failed, e := i.probePreparedRelease(ctx, d, m, c, operation); e != nil {
		return failed, e
	}
	if operation == "migrate-signal-profiles" || (nextSignal && before.SignalProfiles != nil) {
		profileRelease, e := d.Sub("releases/" + m.Revision)
		if e != nil {
			return zero, e
		}
		err = profileRelease.WriteJSON("signal-profiles.json", profileManifest, false)
		if err == nil {
			err = frozenManagedFile(profileRelease, "signal-runtime.json", profileRuntime, 0600)
		}
		profileRelease.Close()
		if err != nil {
			return zero, err
		}
		if err = i.boundary("signal-profiles-retained"); err != nil {
			return zero, err
		}
	}
	if spec.SignalVerification != nil {
		if err = d.Mkdir("operations/" + opid); err != nil {
			return zero, err
		}
		if err = d.WriteJSON("operations/"+opid+"/signal-endpoint.json", signalEndpoint, false); err != nil {
			return zero, err
		}
		if err = i.boundary("signal-endpoint-retained"); err != nil {
			return zero, err
		}
	}
	if before != nil && c.Providers["signal"].SignalDelivery != nil {
		if anchor := stagedProviderCredentialHistory(managedIntent{ID: opid, Operation: operation, Before: before, After: m}); anchor != nil {
			m.ReportCredentialHistory = anchor
		}
	}
	j := managedJournal{Intent: managedIntent{Version: managedVersion, ID: opid, Operation: operation, Before: before, After: m, BeforeUnit: string(unit), AfterUnit: body}, Phase: "prepared"}
	if err = writeManagedIntent(d, j); err != nil {
		return zero, err
	}
	if parent != nil {
		if err = parent.Rename(staging, parent, filepath.Base(spec.Root)); err != nil {
			return zero, err
		}
	}
	if err = i.boundary("prepared"); err != nil {
		return zero, err
	}
	return i.resumeLocked(ctx, d, j, lock)
}

func limitManagedHistory(d *safefs.Directory) error { return limitManagedHistoryFor(d, false) }
func limitManagedHistoryFor(d *safefs.Directory, terminal bool) error {
	for _, name := range []string{"operations", "releases"} {
		items, err := d.Sub(name)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		names, err := items.File().Readdirnames(36)
		items.Close()
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if len(names) >= 32 && !(terminal && ((name == "releases" && len(names) == 32) || (name == "operations" && len(names) < 35))) {
			return fmt.Errorf("installation history limit reached; offline archival is required")
		}
	}
	return nil
}

func validateManagedPointer(d *safefs.Directory, j managedJournal, requireAfter bool) error {
	var current ManagedManifest
	err := d.ReadJSON("installation.json", &current)
	if previous := j.Intent.Supersedes; previous != nil && !requireAfter {
		if os.IsNotExist(err) && previous.Before == nil {
			return nil
		}
		if err != nil {
			return err
		}
		if protocol.Hash(current) == protocol.Hash(previous.After) || (previous.Before != nil && protocol.Hash(current) == protocol.Hash(*previous.Before)) {
			return nil
		}
	}
	if os.IsNotExist(err) && j.Intent.Before == nil && !requireAfter {
		return nil
	}
	if err != nil {
		return err
	}
	if protocol.Hash(current) == protocol.Hash(j.Intent.After) {
		return nil
	}
	if !requireAfter && j.Intent.Before != nil && protocol.Hash(current) == protocol.Hash(*j.Intent.Before) {
		return nil
	}
	return fmt.Errorf("installation pointer does not match operation")
}

func (i managedInstaller) resume(ctx context.Context, root string) (ManagedManifest, error) {
	var zero ManagedManifest
	d, err := privateManagedDir(root, true)
	if err != nil {
		return zero, err
	}
	defer d.Close()
	lock, err := d.Lock("operation.lock", true, false)
	if err != nil {
		return zero, err
	}
	defer lock.Close()
	j, err := readManagedJournal(d)
	if err != nil {
		return zero, err
	}
	if j.Intent.After.Root != root {
		return zero, fmt.Errorf("installation root moved")
	}
	return i.resumeLocked(ctx, d, j, lock)
}

func (i managedInstaller) uninstall(ctx context.Context, root string) (ManagedManifest, error) {
	return i.uninstallExpected(ctx, root, "")
}

func (i managedInstaller) uninstallExpected(ctx context.Context, root, expected string) (ManagedManifest, error) {
	var zero ManagedManifest
	d, err := privateManagedDir(root, true)
	if err != nil {
		return zero, err
	}
	defer d.Close()
	lock, err := d.Lock("operation.lock", true, false)
	if err != nil {
		return zero, err
	}
	defer lock.Close()
	j, err := readManagedJournal(d)
	if err != nil {
		return zero, err
	}
	if j.Intent.After.Root != root {
		return zero, fmt.Errorf("installation root moved")
	}
	if expected != "" && protocol.Hash(j.Intent.After) != expected {
		if j.Intent.Operation != "uninstall" || j.Intent.Before == nil || protocol.Hash(*j.Intent.Before) != expected {
			return zero, fmt.Errorf("installation changed before uninstall")
		}
	}
	interrupted := j.Phase != "complete"
	if interrupted && (isManagedPolicyOperation(j.Intent.Operation) || j.Intent.Operation == "set-led-output" || j.Intent.Operation == "enroll-bootstrap" || j.Intent.Operation == "migrate-schema" || j.Intent.Operation == "migrate-led" || j.Intent.Operation == "adopt-recovery" || j.Intent.Operation == "renew-telegram" || j.Intent.Operation == "upgrade-helper" || j.Intent.Operation == "adopt-signal" || j.Intent.Operation == "supervise-signal" || j.Intent.Operation == "migrate-signal-profiles") {
		return zero, fmt.Errorf("resume the pending migration before uninstalling")
	}
	if interrupted && j.Intent.Operation == "uninstall" {
		return i.resumeLocked(ctx, d, j, nil)
	}
	if err = validateManagedPointer(d, j, managedPhase(j.Phase) >= managedPhase("published")); err != nil {
		return zero, err
	}
	b := j.Intent.After
	if b.Mode == "delivery" {
		return zero, fmt.Errorf("deactivate delivery before uninstalling")
	}
	if b.Mode == "uninstalled" {
		return i.resumeLocked(ctx, d, j, nil)
	}
	c, err := verifyManagedArtifacts(d, b)
	if err != nil {
		return zero, err
	}
	if c.Bootstrap && c.LEDSocket != "" && (b.LEDOutput == nil || !b.LEDOutput.Disabled) {
		return zero, fmt.Errorf("disable owned LED output before removing the unbound gateway")
	}
	units, err := managedUnitDirectory(b.UnitDirectory)
	if err != nil {
		return zero, err
	}
	defer units.Close()
	unit, present, err := managedUnitBytes(units)
	if err != nil {
		return zero, err
	}
	if interrupted {
		if present && string(unit) != j.Intent.BeforeUnit && string(unit) != j.Intent.AfterUnit {
			return zero, fmt.Errorf("interrupted managed unit changed")
		}
	} else if !present || managedDigest(unit) != b.UnitHash {
		return zero, fmt.Errorf("managed unit changed")
	}
	if _, err = inspectManagedService(ctx, i.services, b, interrupted); err != nil {
		return zero, err
	}
	after := b
	after.Mode = "uninstalled"
	id, err := safefs.NewID("n")
	if err != nil {
		return zero, err
	}
	var previous *managedIntent
	if interrupted {
		p := j.Intent
		previous = &p
	}
	j = managedJournal{Intent: managedIntent{Version: managedVersion, ID: id, Operation: "uninstall", Before: &b, After: after, BeforeUnit: string(unit), Supersedes: previous}, Phase: "prepared"}
	if err = limitManagedHistoryFor(d, true); err != nil {
		return zero, err
	}
	if err = writeManagedIntent(d, j); err != nil {
		return zero, err
	}
	if err = i.boundary("prepared"); err != nil {
		return zero, err
	}
	return i.resumeLocked(ctx, d, j, nil)
}

func (i managedInstaller) resumeLocked(ctx context.Context, d *safefs.Directory, j managedJournal, operationLease *safefs.Lock) (ManagedManifest, error) {
	m := j.Intent.After
	c, err := i.resumeRuntime(ctx, d, j)
	if err != nil {
		return m, err
	}
	units, err := managedUnitDirectory(m.UnitDirectory)
	if err != nil {
		return m, err
	}
	defer units.Close()
	unit, present, err := managedUnitBytes(units)
	if err != nil {
		return m, err
	}
	before := []byte(j.Intent.BeforeUnit)
	after := []byte(j.Intent.AfterUnit)
	if present && !bytes.Equal(unit, before) && !bytes.Equal(unit, after) {
		return m, fmt.Errorf("foreign unit content; refusing lifecycle operation")
	}
	if !present && len(before) > 0 && m.Mode != "uninstalled" {
		return m, fmt.Errorf("installed unit is missing")
	}
	if j.Phase == "complete" {
		return m, i.verifyCompletedInstallation(ctx, d, j, c, unit, present)
	}
	if err = i.probeLEDEndpoint(ctx, d, m, c); err != nil {
		return m, err
	}
	if err = i.probeLEDOutput(ctx, d, m); err != nil {
		return m, err
	}
	if err = i.probeSignalAndDelivery(ctx, d, m); err != nil {
		return m, err
	}
	if m.DeliveryOwnerHash != "" && !sharedActivityOperation(j.Intent.Operation) {
		if err = i.inspectDeliveryTransition(ctx, j); err != nil {
			return m, err
		}
	}
	if m.Mode != "uninstalled" {
		if err = i.checkSignalVerification(ctx, m); err != nil {
			return m, err
		}
	}
	state, err := inspectManagedService(ctx, i.services, m, true)
	if err != nil {
		return m, err
	}
	// A policy transition has already committed its database and published its
	// exact runtime before reloaded. A lost start acknowledgement may leave that
	// revision running. Verify it through the normal health/identity checks before
	// recording completion, rather than stopping and starting it a second time.
	if (isManagedPolicyOperation(j.Intent.Operation) || isPausedRuntimeChange(j.Intent.Operation)) && managedPhase(j.Phase) >= managedPhase("reloaded") && m.Mode == "verification" && present && bytes.Equal(unit, after) && state.Load == "loaded" && state.Active == "active" && state.UnitFile == "enabled" {
		if err = i.services.Verify(ctx, m); err != nil {
			return m, err
		}
		if err = i.advance(d, &j, "started"); err != nil {
			return m, err
		}
		return m, i.advance(d, &j, "complete")
	}
	// Only stop a unit that the manifest pins. An initial cached not-found unit
	// has no service to stop. Stop completion is verified before taking leases.
	if state.Load != "not-found" {
		if err = i.services.Stop(ctx); err != nil {
			return m, err
		}
	}
	if err = i.boundary("stop-returned"); err != nil {
		return m, err
	}
	state, err = inspectManagedService(ctx, i.services, m, true)
	if err != nil {
		return m, err
	}
	if state.Active != "inactive" && state.Active != "failed" {
		return m, fmt.Errorf("managed service has not stopped")
	}
	observed := managedUnitSnapshot{dir: units, body: unit, present: present}
	if err = i.publishWhileStopped(ctx, d, &j, c, observed, state, operationLease); err != nil {
		return m, err
	}
	return m, i.finishManagedService(ctx, d, j, c)
}

func managedPhase(p string) int {
	return map[string]int{"prepared": 1, "stopped": 2, "files": 3, "published": 4, "reloaded": 5, "started": 6, "complete": 7}[p]
}
func (i managedInstaller) advance(d *safefs.Directory, j *managedJournal, phase string) error {
	if managedPhase(j.Phase) >= managedPhase(phase) {
		return nil
	}
	j.Phase = phase
	if err := d.WriteJSON("lifecycle.json", j, true); err != nil {
		return err
	}
	return i.boundary(phase)
}

// Preparation and resume must probe the same capabilities under the installation lock.
func (i managedInstaller) requireEnrollmentCapabilities(ctx context.Context, d *safefs.Directory, m ManagedManifest, c Runtime, operation string) error {
	enrolling := operation == "enroll-bootstrap"
	if err := i.requireBootstrapEnrollmentLEDCapability(ctx, d, m, enrolling && m.LEDOutput != nil); err != nil {
		return err
	}
	if err := i.requireBootstrapEnrollmentCommandsCapability(ctx, d, m, enrolling && c.Worker.Interaction != nil); err != nil {
		return err
	}
	return i.requireBootstrapProvidersCapability(ctx, d, m, operation)
}

func (i managedInstaller) probeSignalAndDelivery(ctx context.Context, d *safefs.Directory, m ManagedManifest) error {
	if err := i.probeSignalVerification(ctx, d, m); err != nil {
		return err
	}
	if err := i.probeSignalProfiles(ctx, d, m); err != nil {
		return err
	}
	return i.probeDelivery(ctx, d, m)
}
