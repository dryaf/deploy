package backup

import (
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"

	"github.com/dryaf/deploy/internal/safefs"
	"golang.org/x/sys/unix"
)

const (
	missingRecoveryPin        = "pinned backup is missing from the recovery catalog"
	invalidRecoveryLocks      = "archive lock files are missing, unsafe or busy; recovery cannot proceed"
	invalidRecoveryTrash      = "archive contains unresolved trash; preserve and investigate deletion evidence before recovery"
	mixedRecoveryVerification = "reconstructed verification history conflicts with current archive"
	pendingRecoveryUploads    = "archive contains unresolved incoming bundles; preserve and investigate them before recovery"
	mixedRecoveryReporting    = "reporting policy differs from retained archive control"
	mixedRecoveryControl      = "recovered control differs from current archive checkpoint"
	mixedRecoveryCatalog      = "reconstructed catalog conflicts with current archive"
)

func validateRecoveryBundle(file *os.File, receipt SnapshotReceipt, control ArchiveControl) error {
	if receipt.PublicationSequence > control.Revision || receipt.WriterEpoch > control.Epoch ||
		(receipt.WriterEpoch == control.Epoch && receipt.WriterID != control.WriterID) {
		return fmt.Errorf("bundle conflicts with recovery checkpoint")
	}
	digest, err := safefs.DigestFile(file)
	if err != nil || digest != receipt.Header.SHA256 {
		return fmt.Errorf("recovery payload checksum mismatch")
	}
	return nil
}

func (a *backupArchive) scanRecovery() (ArchiveListing, ArchiveControl, error) {
	// Publication takes the control lock before the index lock.
	lease, err := a.dir.Lock(".locks/control.lock", false, false)
	if err != nil {
		return ArchiveListing{}, ArchiveControl{}, err
	}
	defer lease.Close()
	control, err := a.checkpoint()
	if err != nil {
		list, scanErr := a.scan(100000)
		list.Complete = false
		list.Diagnostics = append(list.Diagnostics, "recovery control/pins unavailable; writes and retention remain disabled")
		return list, ArchiveControl{}, scanErr
	}
	list, err := a.scanBundles(100000, &control)
	if err == nil {
		if problem := a.checkRecoveryWork(list, control); problem != nil {
			list.Complete = false
			list.Diagnostics = append(list.Diagnostics, problem.Error())
		}
	}
	return list, control, err
}

// Use existing locks only. A scan must never repair missing evidence on a
// detached archive. The index and maintenance locks are acquired by the scan
// and archive open respectively.
func (a *backupArchive) checkRecoveryWork(list ArchiveListing, control ArchiveControl) error {
	if list.Incoming != 0 {
		// Reconstruction cannot prove ownership of interrupted uploads.
		return errors.New(pendingRecoveryUploads)
	}
	writer, err := a.dir.Lock(".locks/writer.lock", true, false)
	if err != nil {
		return errors.New(invalidRecoveryLocks)
	}
	defer writer.Close()
	published := make(map[string]bool, len(list.Entries))
	for _, receipt := range list.Entries {
		lease, err := a.dir.Lock(".locks/"+receipt.BackupID+".lock", false, false)
		if err != nil {
			return errors.New(invalidRecoveryLocks)
		}
		lease.Close()
		published[receipt.BackupID] = true
		if status, ok := list.Verification[receipt.BackupID]; ok && status.Last.SHA256 != receipt.Header.SHA256 {
			return errors.New(mixedRecoveryVerification)
		}
	}
	// Managed pins need their original receipts to advance or be released.
	// Keep unrelated historical labels intact.
	for id, labels := range control.Pins {
		if published[id] {
			continue
		}
		for label := range strings.SplitSeq(labels, "\n") {
			if strings.HasPrefix(label, "full-integrity/") || strings.HasPrefix(label, "application/") || strings.HasPrefix(label, "manual/") {
				return fmt.Errorf("%s: %s", missingRecoveryPin, id)
			}
		}
	}
	if list.Trash == 0 {
		return nil
	}
	trash, err := a.dir.Sub(".trash")
	if err != nil {
		return err
	}
	defer trash.Close()
	entries, err := trash.File().ReadDir(1001)
	if err != nil && err != io.EOF || len(entries) != list.Trash || len(entries) > 1000 {
		return errors.New(invalidRecoveryTrash)
	}
	for _, entry := range entries {
		id := entry.Name()
		if !entry.IsDir() || !safefs.ValidID(id, "b") || published[id] {
			return errors.New(invalidRecoveryTrash)
		}
		if err := a.checkRecoveryTrashEntry(trash, id, control); err != nil {
			return err
		}
	}
	return nil
}

func (a *backupArchive) checkRecoveryTrashEntry(trash *safefs.Directory, id string, control ArchiveControl) error {
	lease, err := a.dir.Lock(".locks/"+id+".lock", true, false)
	if err != nil {
		return errors.New(invalidRecoveryLocks)
	}
	defer lease.Close()
	intent, err := a.checkTrashIntent(id, control)
	if err != nil {
		return errors.New(invalidRecoveryTrash)
	}
	dir, err := trash.Sub(id)
	if err != nil {
		return errors.New(invalidRecoveryTrash)
	}
	defer dir.Close()
	// A crash can leave either file already unlinked. Verify every survivor
	// against the durable intent before allowing normal reconciliation.
	files, err := dir.File().ReadDir(3)
	if err != nil && err != io.EOF || len(files) > 2 {
		return errors.New(invalidRecoveryTrash)
	}
	for _, file := range files {
		switch file.Name() {
		case "receipt.json":
			var receipt SnapshotReceipt
			if dir.ReadJSON(file.Name(), &receipt) != nil || !reflect.DeepEqual(receipt, intent.Receipt) {
				return errors.New(invalidRecoveryTrash)
			}
		case "database.db":
			payload, err := dir.Open(file.Name(), unix.O_RDONLY|unix.O_NONBLOCK, 0)
			if err != nil {
				return errors.New(invalidRecoveryTrash)
			}
			err = validateRecoveryBundle(payload, intent.Receipt, control)
			payload.Close()
			if err != nil {
				return errors.New(invalidRecoveryTrash)
			}
		default:
			return errors.New(invalidRecoveryTrash)
		}
	}
	return nil
}

func checkRecoveryReporting(control ArchiveControl, mode string) error {
	if control.ReportingDisabled != (mode == "disabled") || control.SharedRequired != (mode == "shared") {
		return errors.New(mixedRecoveryReporting)
	}
	return nil
}

func preflightRecoveredCatalog(statePath, archivePath string, candidate WorkerInstallation) error {
	state, err := openBackupState(statePath, false)
	if err != nil {
		return err
	}
	defer state.Close()
	var recovered ArchiveControl
	if err := state.get("recovered_control", &recovered); err != nil {
		return err
	}
	if err := checkRecoveryReporting(recovered, candidate.Policy.Notifications.Mode); err != nil {
		return err
	}
	archive, err := openBackupArchive(archivePath)
	if err != nil {
		return err
	}
	defer archive.Close()
	_, err = archive.checkRecoveryAdmission(state, recovered, candidate)
	return err
}

// Observe the checkpoint, evidence and published bundles under one control
// lease before enrollment, then repeat under the exclusive maintenance lease.
func (a *backupArchive) checkRecoveryAdmission(state *backupState, recovered ArchiveControl, candidate WorkerInstallation) (*archiveTakeover, error) {
	lease, err := a.dir.Lock(".locks/control.lock", false, false)
	if err != nil {
		return nil, errors.New(invalidRecoveryLocks)
	}
	defer lease.Close()
	intent, err := a.recoveryIntent(recovered, candidate)
	if err != nil {
		return nil, err
	}
	if err := a.checkRecoveryCatalog(state, recovered); err != nil {
		return nil, err
	}
	return intent, nil
}

func (a *backupArchive) checkRecoveryCatalog(state *backupState, control ArchiveControl) error {
	list, err := a.scanBundles(100000, &control)
	if err != nil {
		return err
	}
	if err := a.checkRecoveryWork(list, control); err != nil {
		return err
	}
	report, err := state.recoveryManifest()
	if err != nil || !report.Complete || !list.Complete || report.Incoming != 0 {
		return errors.New(mixedRecoveryCatalog)
	}
	current, err := newRecoveryManifest(list)
	if err != nil {
		return err
	}
	if report.Schema == 2 {
		// Schema 1 and 2 reconstructions only retained the reduced statuses.
		current.Schema, current.HistorySHA256 = 2, ""
	}
	if report.Verifications != current.Verifications || report.VerificationSHA256 != current.VerificationSHA256 || report.HistorySHA256 != current.HistorySHA256 {
		return errors.New(mixedRecoveryVerification)
	}
	if !reflect.DeepEqual(report, current) {
		return errors.New(mixedRecoveryCatalog)
	}
	var count int
	if err := state.db.QueryRow("SELECT count(*) FROM meta WHERE key GLOB 'verification/*'").Scan(&count); err != nil {
		return err
	}
	if count != len(list.Verification) {
		return errors.New(mixedRecoveryVerification)
	}
	for id, expected := range list.Verification {
		var stored BackupVerificationStatus
		if err := state.get("verification/"+id, &stored); err != nil || !reflect.DeepEqual(stored, expected) {
			return errors.New(mixedRecoveryVerification)
		}
	}
	rows, err := state.db.Query("SELECT id,path,record FROM bundles")
	if err != nil {
		return err
	}
	defer rows.Close()
	expected := make(map[string]SnapshotReceipt, len(list.Entries))
	for _, receipt := range list.Entries {
		expected[receipt.BackupID] = receipt
	}
	for rows.Next() {
		var id, path, raw string
		var receipt SnapshotReceipt
		if err := rows.Scan(&id, &path, &raw); err != nil {
			return err
		}
		want, ok := expected[id]
		if !ok || path != receiptPath(want) || safefs.DecodeJSON([]byte(raw), &receipt, safefs.MaxRecordBytes) != nil || !reflect.DeepEqual(receipt, want) {
			return fmt.Errorf("reconstructed bundle conflicts with current archive")
		}
		delete(expected, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(expected) != 0 {
		return fmt.Errorf("reconstructed catalog lacks published bundles")
	}
	return nil
}
