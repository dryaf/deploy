//go:build linux && backupintegration

package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/backup/protocol"
	"github.com/dryaf/deploy/internal/safefs"
	"github.com/dryaf/deploy/internal/testutil"
	"golang.org/x/sys/unix"
)

const vmStorageRoot = "/home/podman/deploy-vm-storage"

type vmStoragePlan struct {
	Identity ArchiveIdentity
	Baseline SnapshotReceipt
	Header   protocol.SnapshotHeader
}

func storageVMPlan(t *testing.T) vmStoragePlan {
	t.Helper()
	requireScheduleVM(t)
	d, err := safefs.Open(vmStorageRoot)
	testutil.Must(t, err)
	defer d.Close()
	var plan vmStoragePlan
	testutil.Must(t, d.ReadJSON("plan.json", &plan))
	return plan
}

func TestBackupVMStoragePrepare(t *testing.T) {
	requireScheduleVM(t)
	var parent, disk unix.Statfs_t
	testutil.Must(t, unix.Statfs(vmStorageRoot, &parent))
	testutil.Must(t, unix.Statfs(vmStorageRoot+"/disk", &disk))
	if parent.Fsid == disk.Fsid {
		t.Fatal("archive fixture requires a separate mounted filesystem")
	}
	a, s, _, header, data := archiveFixtureAt(t, vmStorageRoot+"/disk")
	receipt := publishSnapshotFixture(t, a, s, header, data)
	testutil.Must(t, a.updateControl(s, func(c *ArchiveControl) error {
		c.Pins[receipt.BackupID] = "manual/copied-disk-baseline"
		return nil
	}))
	d, err := safefs.Open(vmStorageRoot)
	testutil.Must(t, err)
	defer d.Close()
	testutil.Must(t, d.WriteJSON("plan.json", vmStoragePlan{a.identity, receipt, header}, false))
	t.Log("V+F real ext4/device-mapper storage; synthetic SQLite source, production archive")
}

// REC-06/REC-08: the driver copies a quiescent archive to another real ext4
// filesystem, then disconnects the original disk before explicit takeover.
func TestBackupVMCopiedFilesystemRecovery(t *testing.T) {
	plan := storageVMPlan(t)
	if _, err := os.Stat(vmStorageRoot + "/disk/archive"); !os.IsNotExist(err) {
		t.Fatal("original disk must be disconnected during takeover", err)
	}
	path := vmStorageRoot + "/copy/archive"
	a, err := openBackupArchive(path)
	testutil.Must(t, err)
	defer a.Close()
	filesystem, err := a.dir.FilesystemID()
	testutil.Must(t, err)
	if filesystem == plan.Identity.FilesystemID || a.identity != plan.Identity {
		t.Fatal("copy did not retain identity on a different filesystem")
	}
	statePath := vmStorageRoot + "/custom recovery state"
	testutil.Must(t, RunCLI([]string{"recover", "--local", "--archive", path, "--apply", "--state-dir", statePath}))
	recovered, err := openBackupState(statePath, false)
	testutil.Must(t, err)
	defer recovered.Close()
	var mode string
	testutil.Must(t, recovered.get("mode", &mode))
	if mode != "recovery" || a.identity.FilesystemID != plan.Identity.FilesystemID {
		t.Fatal("read-mode recovery silently adopted the new filesystem", mode)
	}
	if _, err := a.prune(recovered, ArchiveFilter{}, true, time.Now()); err == nil {
		t.Fatal("read-mode catalog acquired pruning authority")
	}
	old, err := openBackupState(vmStorageRoot+"/copy/state", false)
	testutil.Must(t, err)
	defer old.Close()
	if err := a.commitControl(old); err == nil {
		t.Fatal("copied old state silently acquired new filesystem authority")
	}
	c := WorkerInstallation{WorkerID: testutil.ID(t, "w"), ArchiveID: a.identity.ID, ConfigHash: strings.Repeat("c", 64)}
	for range 2 {
		testutil.Must(t, a.claimRecoveredWriter(recovered, c))
		if a.identity.FilesystemID != filesystem || a.identity.Epoch != plan.Identity.Epoch+1 || a.identity.WriterID != c.WorkerID {
			t.Fatal("explicit copied-disk takeover changed more than once", a.identity)
		}
	}
	if err := a.commitControl(old); err == nil {
		t.Fatal("stale copied writer regained authority")
	}
	control, err := a.checkpoint()
	testutil.Must(t, err)
	if control.Pins[plan.Baseline.BackupID] != "manual/copied-disk-baseline" {
		t.Fatal("filesystem takeover lost protection")
	}
	_, err = a.pull(plan.Baseline, vmStorageRoot+"/copy-old-restore", fixtureValidator)
	testutil.Must(t, err)
	if testutil.DatabaseValue(t, vmStorageRoot+"/copy-old-restore/database.db") != "archived" {
		t.Fatal("copied historical data differs")
	}
	data, err := os.ReadFile(vmStorageRoot + "/copy/fixture.db")
	testutil.Must(t, err)
	header := plan.Header
	header.Attempt.CaptureSequence += 2
	header.Attempt.ConfigHash = c.ConfigHash
	header.Attempt.RunID = testutil.ID(t, "r")
	header.Attempt.Nonce = testutil.ID(t, "n")
	next := publishSnapshotFixture(t, a, recovered, header, data)
	_, err = a.pull(next, vmStorageRoot+"/copy-new-restore", fixtureValidator)
	testutil.Must(t, err)
	if testutil.DatabaseValue(t, vmStorageRoot+"/copy-new-restore/database.db") != "archived" {
		t.Fatal("new writer could not restore exact data")
	}
	t.Log("REC-06 explicit takeover admits a different ext4 filesystem once, preserves pins and restores old/new SQLite through custom state paths (V+F)")
}

func TestBackupVMDisconnectedHistoricalCopy(t *testing.T) {
	plan := storageVMPlan(t)
	a, err := openBackupArchive(vmStorageRoot + "/disk/archive")
	testutil.Must(t, err)
	defer a.Close()
	if a.identity != plan.Identity {
		t.Fatal("takeover on a different disk rewrote the disconnected original")
	}
	var stat unix.Statfs_t
	testutil.Must(t, unix.Statfs(vmStorageRoot+"/disk", &stat))
	if stat.Flags&unix.ST_RDONLY == 0 {
		t.Fatal("historical old disk must remain kernel read-only")
	}
	_, err = a.pull(plan.Baseline, vmStorageRoot+"/historical-disk-restore", fixtureValidator)
	testutil.Must(t, err)
	if testutil.DatabaseValue(t, vmStorageRoot+"/historical-disk-restore/database.db") != "archived" {
		t.Fatal("historical old disk lost data")
	}
	t.Log("REC-08 disconnected old disk retains its old epoch; explicit read-only fencing, not another disk's locks, prevents new writes (V+F)")
}

func TestBackupVMStorageIOFailure(t *testing.T) {
	_ = storageVMPlan(t)
	// The driver first proves EIO with an uncached read of the actual block
	// device and drops clean guest caches. No Go filesystem error is mocked.
	a, err := openBackupArchive(vmStorageRoot + "/disk/archive")
	if err == nil {
		a.Close()
		t.Fatal("unavailable archive acquired read authority")
	}
	if _, err = os.Stat(vmStorageRoot + "/failed-restore"); !os.IsNotExist(err) {
		t.Fatal("failed storage inspection published a restore", err)
	}
	t.Log("ARC-08 actual block-device EIO prevents archive authority")
}

func TestBackupVMStorageMissingMount(t *testing.T) {
	_ = storageVMPlan(t)
	marker := vmStorageRoot + "/disk/underlying-marker"
	before, err := os.ReadFile(marker)
	testutil.Must(t, err)
	a, err := openBackupArchive(vmStorageRoot + "/disk/archive")
	if err == nil {
		a.Close()
		t.Fatal("absent archive mount acquired authority")
	}
	after, err := os.ReadFile(marker)
	testutil.Must(t, err)
	if string(before) != string(after) {
		t.Fatal("inspection changed the underlying mountpoint")
	}
	entries, err := os.ReadDir(vmStorageRoot + "/disk")
	testutil.Must(t, err)
	if len(entries) != 1 || entries[0].Name() != "underlying-marker" {
		t.Fatal("inspection initialized state in the underlying mountpoint")
	}
	t.Log("ARC-08 missing mount remains absent; underlying bytes unchanged")
}

func TestBackupVMStorageWrongDisk(t *testing.T) {
	plan := storageVMPlan(t)
	// The substituted filesystem contains another legitimately enrolled archive
	// at the same path, so checking only directory existence is insufficient.
	a, s, _, header, data := archiveFixtureAt(t, vmStorageRoot+"/disk")
	receipt := publishSnapshotFixture(t, a, s, header, data)
	if a.identity.ID == plan.Identity.ID || a.identity.FilesystemID == plan.Identity.FilesystemID {
		t.Fatal("wrong-disk fixture did not change archive/filesystem identity")
	}
	if _, err := a.selectReceipt(plan.Baseline.BackupID, false, ArchiveFilter{}); err == nil {
		t.Fatal("old exact identity silently selected data from another disk")
	}
	if _, err := a.pull(plan.Baseline, filepath.Join(vmStorageRoot, "wrong-disk-restore"), fixtureValidator); err == nil {
		t.Fatal("foreign receipt restored from replacement disk")
	}
	got, err := a.selectReceipt(receipt.BackupID, false, ArchiveFilter{})
	testutil.Must(t, err)
	if got.BackupID != receipt.BackupID || got.ArchiveID != a.identity.ID {
		t.Fatal("refusal changed the independent replacement archive")
	}
	if _, err = os.Stat(vmStorageRoot + "/wrong-disk-restore"); !os.IsNotExist(err) {
		t.Fatal("foreign receipt published a restore directory", err)
	}
	t.Log("ARC-09 replacement filesystem retains its independent archive identity")
}

func TestBackupVMStorageReconnect(t *testing.T) {
	plan := storageVMPlan(t)
	a, err := openBackupArchive(vmStorageRoot + "/disk/archive")
	testutil.Must(t, err)
	defer a.Close()
	if a.identity != plan.Identity {
		t.Fatal("reconnected disk changed archive/writer/filesystem identity")
	}
	s, err := openBackupState(vmStorageRoot+"/disk/state", false)
	testutil.Must(t, err)
	defer s.Close()
	writer, err := a.dir.Lock(".locks/writer.lock", true, false)
	testutil.Must(t, err)
	defer writer.Close()
	testutil.Must(t, a.reconcileWorkWith(s, fixtureValidator))
	receipt, err := a.selectReceipt(plan.Baseline.BackupID, false, ArchiveFilter{})
	testutil.Must(t, err)
	destination := filepath.Join(vmStorageRoot, "restored-original")
	_, err = a.pull(receipt, destination, fixtureValidator)
	testutil.Must(t, err)
	if testutil.DatabaseValue(t, destination+"/database.db") != "archived" {
		t.Fatal("original disk data did not survive disconnect/reconnect")
	}
	data, err := os.ReadFile(vmStorageRoot + "/disk/fixture.db")
	testutil.Must(t, err)
	header := plan.Header
	header.Attempt.CaptureSequence++
	header.Attempt.RunID = testutil.ID(t, "r")
	header.Attempt.Nonce = testutil.ID(t, "n")
	next := publishSnapshotFixture(t, a, s, header, data)
	_, err = a.pull(next, filepath.Join(vmStorageRoot, "restored-new"), fixtureValidator)
	testutil.Must(t, err)
	if testutil.DatabaseValue(t, vmStorageRoot+"/restored-new/database.db") != "archived" {
		t.Fatal("new capture after storage recovery did not restore")
	}
	t.Log("ARC-09 original identity and exact historical/new SQLite survive disk reconnection")
}
