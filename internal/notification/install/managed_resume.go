package install

import (
	"bytes"
	"context"
	"fmt"
	"time"

	"github.com/dryaf/deploy/internal/notification/worker"
	"github.com/dryaf/deploy/internal/safefs"
	"golang.org/x/sys/unix"
)

// Recheck the journal, retained files and capabilities before any service
// changes. Completed operations also pass through these ownership checks.
func (i managedInstaller) resumeRuntime(ctx context.Context, d *safefs.Directory, j managedJournal) (Runtime, error) {
	m := j.Intent.After
	if err := checkManagedDirectoryPath(d, m.Root, true); err != nil {
		return Runtime{}, err
	}
	if err := j.validate(); err != nil {
		return Runtime{}, err
	}
	if err := validateManagedPointer(d, j, managedPhase(j.Phase) >= managedPhase("published")); err != nil {
		return Runtime{}, err
	}
	if sharedActivityOperation(j.Intent.Operation) {
		if err := i.probeSharedActivity(ctx, d, m); err != nil {
			return Runtime{}, err
		}
		if _, err := sharedActivityPredecessor(d, j); err != nil {
			return Runtime{}, err
		}
		if m.DeliveryOwnerHash != "" {
			if _, err := sharedActivityPause(d, j); err != nil {
				return Runtime{}, err
			}
		}
	}
	if err := i.stageSignalDeliveryIntent(ctx, d, j); err != nil {
		return Runtime{}, err
	}
	var c Runtime
	var err error
	// Before publication a renewal's receipt may not exist yet. Artifact
	// validation admits only this exact unfinished operation as that exception.
	if j.Intent.Operation == "renew-telegram" && managedPhase(j.Phase) < managedPhase("published") {
		c, err = verifyManagedArtifactsPendingTelegram(d, m, j.Intent.ID)
	} else {
		c, err = verifyManagedArtifacts(d, m)
	}
	if err != nil {
		return Runtime{}, err
	}
	if isPausedRuntimeChange(j.Intent.Operation) {
		if _, err = deliveryProviderPause(d, j, c); err != nil {
			return Runtime{}, err
		}
		if _, err = retainedDeliveryCredentials(d, j, c); err != nil {
			return Runtime{}, err
		}
		if err = i.probePausedRuntimeChange(ctx, d, m, j.Intent.DeliveryProvider.Kind); err != nil {
			return Runtime{}, err
		}
	}
	// Completed uninstall changes only Mode (proved by journal validation).
	// Its After artifacts already validate the identical retained installation;
	// revalidating Before as live would incorrectly require removed dependencies.
	if j.Intent.Before != nil && !(j.Intent.Operation == "uninstall" && j.Phase == "complete") {
		var successor *SignalVerificationReference
		if (j.Intent.Operation == "supervise-signal" || j.Intent.Operation == "adopt-recovery") && j.Intent.Before.SignalVerification != nil && j.Intent.Before.SignalVerification.ServiceRoot != "" {
			successor = &m.SignalVerification.SignalVerificationReference
		}
		if _, err = verifyManagedArtifactsPolicy(d, *j.Intent.Before, j.Intent.Operation == "migrate-schema", "", successor); err != nil {
			return Runtime{}, err
		}
	}
	if isManagedPolicyOperation(j.Intent.Operation) {
		if _, err = managedBootstrapLimitsPair(d, j, c); err != nil {
			return Runtime{}, err
		}
	}
	if m.Mode != "uninstalled" {
		if err = i.requireLEDMappingOutputCapability(ctx, d, m); err != nil {
			return Runtime{}, err
		}
		if err = i.requireEnrollmentCapabilities(ctx, d, m, c, j.Intent.Operation); err != nil {
			return Runtime{}, err
		}
		if err = i.requireEnrolledLimitsCapability(ctx, d, m, enrolledPolicyOperation(j.Intent.Operation)); err != nil {
			return Runtime{}, err
		}
		if err = i.requireBootstrapLimitsCapability(ctx, d, m, isManagedPolicyOperation(j.Intent.Operation)); err != nil {
			return Runtime{}, err
		}
	}
	if j.Intent.Operation == "enroll-bootstrap" {
		if _, err = managedBootstrapPair(d, j, c); err != nil {
			return Runtime{}, err
		}
	}
	if j.Intent.Operation == "migrate-led" {
		if _, err = managedLEDPair(d, j, c); err != nil {
			return Runtime{}, err
		}
	}
	return c, nil
}

func (i managedInstaller) verifyDeliveryBeforeStart(ctx context.Context, d *safefs.Directory, m ManagedManifest, c Runtime) error {
	if m.Mode != "delivery" {
		return nil
	}
	if err := checkDeliveryAdmission(d, m, c, time.Now().UTC()); err != nil {
		return err
	}
	return i.inspectDelivery(ctx, m, false)
}

func (i managedInstaller) checkInstalledService(ctx context.Context, m ManagedManifest) error {
	if _, err := inspectManagedService(ctx, i.services, m, false); err != nil {
		return err
	}
	return i.checkSignalVerification(ctx, m)
}

func (i managedInstaller) verifyCompletedInstallation(ctx context.Context, d *safefs.Directory, j managedJournal, c Runtime, unit []byte, present bool) error {
	m := j.Intent.After
	if err := i.verifyDeliveryBeforeStart(ctx, d, m, c); err != nil {
		return err
	}
	if j.Intent.Operation == "migrate-led" {
		if err := verifyManagedLEDCompletion(ctx, d, j, c); err != nil {
			return err
		}
	}
	if j.Intent.Operation == "migrate-schema" {
		if err := worker.VerifyManagedSchemaMigration(ctx, m.Paths.State, c.Worker, m.Identity, j.Intent.ID, j.Intent.Before.Schema); err != nil {
			return err
		}
	}
	if m.Mode == "uninstalled" {
		if present {
			return fmt.Errorf("uninstalled service reappeared")
		}

		state, err := inspectManagedService(ctx, i.services, m, true)
		if err == nil && state.Load != "not-found" {
			err = fmt.Errorf("uninstalled service remains loaded")
		}
		return err
	}
	if !present || !bytes.Equal(unit, []byte(j.Intent.AfterUnit)) {
		return fmt.Errorf("completed unit changed")
	}

	if err := i.checkInstalledService(ctx, m); err != nil {
		return err
	}
	return i.services.Verify(ctx, m)
}

// Schema migration and publication both check the recovery helper first.
func (i managedInstaller) probeStoppedExecutables(ctx context.Context, d *safefs.Directory, m ManagedManifest) error {
	if err := i.probe(ctx, d, managedHelperName(m), m.HelperHash, m.HelperRevision != ""); err != nil {
		return err
	}
	return i.probe(ctx, d, "releases/"+m.Revision+"/deploy", m.BinaryHash, m.HelperRevision != "")
}

// The worker is stopped and installation.lock is held. Re-read the exact
// predecessor here even when preflight succeeded before stopping the unit.
func (i managedInstaller) migrateStoppedWorker(ctx context.Context, d *safefs.Directory, j managedJournal, c Runtime) error {
	m := j.Intent.After
	op := j.Intent.Operation
	switch {
	case isPausedRuntimeChange(op):
		policy := pausedChanges[j.Intent.DeliveryProvider.Kind].policy
		if policy == 0 {
			return nil
		}
		previous, e := managedRuntime(d, *j.Intent.Before)
		if e != nil {
			return e
		}
		if _, err := policy.Migrate(ctx, m.Paths.State, m.Identity, previous.Worker, c.Worker, j.Intent.ID, m.CommandHistoryHash); err != nil {
			return err
		}
		return i.boundary("delivery-limits-migrated")
	case isManagedPolicyOperation(op):
		previous, e := managedBootstrapLimitsPair(d, j, c)
		if e != nil {
			return e
		}
		if err := migrateManagedPolicy(ctx, m, previous.Worker, c.Worker, op, j.Intent.ID); err != nil {
			return err
		}
		return i.boundary(op + "-migrated")
	case op == "enroll-bootstrap":
		if _, err := managedBootstrapPair(d, j, c); err != nil {
			return err
		}
		if _, err := worker.EnrollBootstrap(ctx, m.Paths.State, m.Identity, c.Worker, j.Intent.ID); err != nil {
			return err
		}
		return i.boundary("bootstrap-enrolled")
	case op == "migrate-schema":
		if err := i.probeStoppedExecutables(ctx, d, m); err != nil {
			return err
		}
		if err := worker.MigrateManagedSchema(ctx, m.Paths.State, c.Worker, m.Identity, j.Intent.ID, j.Intent.Before.Schema); err != nil {
			return err
		}
		return i.boundary("schema-migrated")
	case op == "migrate-led":
		if err := i.migrateLEDMapping(ctx, d, j, c); err != nil {
			return err
		}
		return i.boundary("led-migrated")
	case op == "set-led-output":
		if err := i.configureLEDOutput(ctx, d, j, c); err != nil {
			return err
		}
		return i.boundary("led-output-complete")
	case op == "upgrade-helper":
		return i.probeHelperUpgrade(ctx, d, m, c)
	}
	return nil
}

func (i managedInstaller) checkStoppedStore(ctx context.Context, d *safefs.Directory, j managedJournal, c Runtime, s *worker.Store) error {
	m := j.Intent.After
	if s.Identity() != m.Identity {
		return fmt.Errorf("worker identity changed; recovery required")
	}
	if j.Intent.Operation == "disable-commands" || isManagedCommandPolicyOperation(j.Intent.Operation) || (j.Intent.Operation == "deactivate-delivery" && m.CommandHistoryHash != "") {
		if err := s.WaitManagedCommandGrants(ctx); err != nil {
			return err
		}
		if err := i.boundary("command-grants-drained"); err != nil {
			return err
		}
	}
	// Output-only production changes preserve the exact runtime, producer
	// generations and delivery owner; they never transfer reporting authority.
	preservesDeliveryOutput := j.Intent.Operation == "set-led-output" && m.Mode == "delivery"
	preservesOwner := preservesManagedDeliveryOwner(j)
	if preservesOwner {
		if err := i.probeDeliveryPause(ctx, d, m); err != nil {
			return err
		}
		if err := requireDeliveryOwner(s, m, c); err != nil {
			return err
		}
	}
	if !preservesOwner && !preservesDeliveryOutput && j.Intent.Operation != "enable-commands" && j.Intent.Operation != "disable-commands" && !isManagedCommandPolicyOperation(j.Intent.Operation) {
		if err := s.RequireInactiveProducers(); err != nil {
			return err
		}
	}
	if j.Intent.Operation == "migrate-led" {
		if err := verifyManagedLEDCompletion(ctx, d, j, c); err != nil {
			return err
		}
	}
	return nil
}

// Retain the originally observed bytes and directory handle so a concurrent
// edit is detected even if the file appeared or disappeared during stop.
type managedUnitSnapshot struct {
	dir     *safefs.Directory
	body    []byte
	present bool
}

func (i managedInstaller) publishManagedUnit(ctx context.Context, d *safefs.Directory, j managedJournal, observed managedUnitSnapshot, state managedServiceState) error {
	m := j.Intent.After
	units := observed.dir
	after := []byte(j.Intent.AfterUnit)
	// Re-read after service/worker I/O so an operator edit is preserved.
	if err := checkManagedDirectoryPath(d, m.Root, true); err != nil {
		return err
	}
	if err := checkManagedDirectoryPath(units, m.UnitDirectory, false); err != nil {
		return err
	}
	current, exists, err := managedUnitBytes(units)
	if err != nil {
		return err
	}
	if exists != observed.present || !bytes.Equal(current, observed.body) {
		return fmt.Errorf("unit changed during operation")
	}
	if m.Mode == "uninstalled" {
		if !exists && state.UnitFile == "enabled" {
			return fmt.Errorf("enabled unit disappeared before disable could be confirmed")
		}
		if exists && state.Load != "not-found" {
			if err := i.services.Disable(ctx); err != nil {
				return err
			}
		}
		if err := i.boundary("disable-returned"); err != nil {
			return err
		}
		latest, stillExists, e := managedUnitBytes(units)
		if e != nil {
			return e
		}
		if stillExists != exists || !bytes.Equal(latest, current) {
			return fmt.Errorf("unit changed during disable")
		}
		if exists {
			if err := unix.Unlinkat(int(units.File().Fd()), managedUnit, 0); err != nil {
				return err
			}
			if err := units.File().Sync(); err != nil {
				return err
			}
		}
	} else if !bytes.Equal(current, after) {
		if err := safefs.ReplaceFile(units, managedUnit, current, after, 0600); err != nil {
			return err
		}
	}
	if err := i.boundary("unit-published"); err != nil {
		return err
	}
	if err := d.WriteJSON("installation.json", m, true); err != nil {
		return err
	}
	if err := i.boundary("manifest-published"); err != nil {
		return err
	}
	return nil
}

// Both resources must be released before starting the service, including
// on a retry after publication. Close the store before releasing its lease.
func (i managedInstaller) publishWhileStopped(ctx context.Context, d *safefs.Directory, j *managedJournal, c Runtime, observed managedUnitSnapshot, state managedServiceState, operationLease *safefs.Lock) (err error) {
	m := j.Intent.After
	lease, err := d.Lock("installation.lock", true, false)
	if err != nil {
		return err
	}
	defer lease.Close()
	if err := i.migrateStoppedWorker(ctx, d, *j, c); err != nil {
		return err
	}
	if err := i.adoptRecovery(ctx, d, *j, c); err != nil {
		return err
	}
	if err := i.probeTelegramRenewal(ctx, d, m); err != nil {
		return err
	}
	if err := i.renewTelegram(ctx, d, *j, c, lease, operationLease); err != nil {
		return err
	}
	if err := i.deliveryState(ctx, d, *j, c); err != nil {
		return err
	}
	if err := i.commandState(ctx, d, *j, c); err != nil {
		return err
	}
	s, err := openManagedStore(m, c)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := s.Close(); err == nil {
			err = closeErr
		}
	}()
	if err := i.checkStoppedStore(ctx, d, *j, c, s); err != nil {
		return err
	}
	if err := i.advance(d, j, "stopped"); err != nil {
		return err
	}
	if err := i.probeStoppedExecutables(ctx, d, m); err != nil {
		return err
	}
	if err := i.advance(d, j, "files"); err != nil {
		return err
	}
	if m.Mode == "delivery" {
		if err := checkDeliveryAdmission(d, m, c, time.Now().UTC()); err != nil {
			return err
		}
	}
	if m.SignalVerification != nil {
		if _, err := readManagedSignalBinding(d, m); err != nil {
			return err
		}
		if m.Mode != "uninstalled" {
			if err := i.checkSignalVerification(ctx, m); err != nil {
				return err
			}
		}
	}
	if err := i.publishManagedUnit(ctx, d, *j, observed, state); err != nil {
		return err
	}
	if err := i.advance(d, j, "published"); err != nil {
		return err
	}
	if err := i.services.Reload(ctx); err != nil {
		return err
	}
	if err := i.boundary("reload-returned"); err != nil {
		return err
	}
	return i.advance(d, j, "reloaded")
}

func (i managedInstaller) finishManagedService(ctx context.Context, d *safefs.Directory, j managedJournal, c Runtime) error {
	m := j.Intent.After
	if m.Mode == "uninstalled" {
		st, e := inspectManagedService(ctx, i.services, m, true)
		if e != nil {
			return e
		}
		if st.Load != "not-found" {
			return fmt.Errorf("removed unit remains loaded")
		}
		if err := i.advance(d, &j, "started"); err != nil {
			return err
		}
	} else {
		if err := i.verifyDeliveryBeforeStart(ctx, d, m, c); err != nil {
			return err
		}
		if err := i.checkInstalledService(ctx, m); err != nil {
			return err
		}
		if err := i.services.EnableStart(ctx); err != nil {
			return err
		}
		if err := i.boundary("start-returned"); err != nil {
			return err
		}
		if err := i.advance(d, &j, "started"); err != nil {
			return err
		}
		if err := i.checkInstalledService(ctx, m); err != nil {
			return err
		}
		if err := i.services.Verify(ctx, m); err != nil {
			return err
		}
	}
	return i.advance(d, &j, "complete")
}
