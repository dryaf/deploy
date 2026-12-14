//go:build linux && backupintegration

package backup

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/backup/protocol"
	"github.com/dryaf/deploy/internal/process"
	"github.com/dryaf/deploy/internal/safefs"
	"github.com/dryaf/deploy/internal/testutil"
	"github.com/dryaf/deploy/internal/testutil/configfixture"
)

const vmScheduleRoot = "/home/podman/deploy-vm-schedule"

type vmSchedulePlan struct {
	Baseline SnapshotReceipt
	Header   protocol.SnapshotHeader
}
type vmScheduleRun struct {
	Invocation, Boot string
	Receipt          SnapshotReceipt
}

func requireScheduleVM(t *testing.T) {
	t.Helper()
	if os.Getenv("DEPLOY_BACKUP_VM") != "isolated" {
		t.Skip("requires disposable bootable VM")
	}
	if os.Getuid() != 1000 || os.Getenv("HOME") != "/home/podman" {
		t.Fatal("refusing non-disposable VM account")
	}
	if _, err := os.Stat("/etc/deploy-e2e-vm-owned"); err != nil {
		t.Fatal("VM ownership marker missing", err)
	}
}
func vmScheduleCtl(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.Command("systemctl", append([]string{"--user"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("systemctl %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}
func TestBackupVMSchedulePrepare(t *testing.T) {
	requireScheduleVM(t)
	testutil.Must(t, os.Mkdir(vmScheduleRoot, 0700))
	a, s, _, header, data := archiveFixtureAt(t, vmScheduleRoot)
	baseline := publishSnapshotFixture(t, a, s, header, data)
	root, err := safefs.Open(vmScheduleRoot)
	testutil.Must(t, err)
	defer root.Close()
	testutil.Must(t, root.WriteJSON("plan.json", vmSchedulePlan{baseline, header}, false))
	testutil.Must(t, root.WriteJSON("runs.json", []vmScheduleRun{}, false))
	policy := configfixture.WorkerPolicy(t)
	policy.Schedule = "hourly"
	policy.Timezone = "Europe/Vienna"
	paths := WorkerUnitPaths{Home: "/home/podman", Config: vmScheduleRoot + "/runtime.json", State: vmScheduleRoot + "/state", Archive: vmScheduleRoot + "/archive", Keys: vmScheduleRoot + "/keys", RelayState: vmScheduleRoot + "/relay", RelaySocket: vmScheduleRoot + "/socket"}
	image := "example.test/deploy@sha256:" + strings.Repeat("a", 64)
	units, err := renderWorkerUnits(WorkerInstallation{Policy: policy}, paths, image, image)
	testutil.Must(t, err)
	dir := "/home/podman/.config/systemd/user"
	testutil.Must(t, os.MkdirAll(dir, 0700))
	// Keep the production calendar, persistence and randomization byte-for-byte.
	// Only the source is synthetic: a real service invokes archive publication.
	writeUnit := func(name, body string) {
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		testutil.Must(t, err)
		_, err = f.WriteString(body)
		testutil.Must(t, err)
		testutil.Must(t, f.Sync())
		testutil.Must(t, f.Close())
	}
	writeUnit("deploy-backup.timer", units["deploy-backup.timer"])
	service := "[Unit]\nDescription=VM synthetic-source archive capture\n[Service]\nType=oneshot\nEnvironment=DEPLOY_BACKUP_VM=isolated\nExecStart=/usr/local/bin/deploy-backup-vm.test -test.run=^TestBackupVMScheduleCapture$ -test.v -test.timeout=2m\n"
	writeUnit("deploy-backup.service", service)
	vmScheduleCtl(t, "daemon-reload")
	vmScheduleCtl(t, "enable", "--now", "deploy-backup.timer")
	// Establish the fixture's unit configuration durably before testing a later
	// power cut. Production staging performs its own durable unit publication.
	for _, path := range []string{dir + "/timers.target.wants", dir, filepath.Dir(dir), filepath.Dir(filepath.Dir(dir))} {
		f, err := os.Open(path)
		testutil.Must(t, err)
		testutil.Must(t, f.Sync())
		testutil.Must(t, f.Close())
	}
	t.Log("V+F production calendar active; synthetic SQLite source, production archive publication")
}
func TestBackupVMScheduleCapture(t *testing.T) {
	requireScheduleVM(t)
	invocation := os.Getenv("INVOCATION_ID")
	if len(invocation) != 32 {
		t.Fatal("capture must be started by actual systemd timer/service")
	}
	root, err := safefs.Open(vmScheduleRoot)
	testutil.Must(t, err)
	defer root.Close()
	lease, err := root.Lock("capture.lock", true, true)
	testutil.Must(t, err)
	defer lease.Close()
	var plan vmSchedulePlan
	testutil.Must(t, root.ReadJSON("plan.json", &plan))
	var runs []vmScheduleRun
	testutil.Must(t, root.ReadJSON("runs.json", &runs))
	for _, run := range runs {
		if run.Invocation == invocation {
			t.Fatal("repeated invocation")
		}
	}
	a, err := openBackupArchive(vmScheduleRoot + "/archive")
	testutil.Must(t, err)
	defer a.Close()
	s, err := openBackupState(vmScheduleRoot+"/state", false)
	testutil.Must(t, err)
	defer s.Close()
	header := plan.Header
	header.Attempt.CaptureSequence += uint64(len(runs) + 1)
	header.Attempt.RunID = testutil.ID(t, "r")
	header.Attempt.Nonce = testutil.ID(t, "n")
	header.Attempt.RequestedAt = time.Now().UTC()
	header.SnapshotID = testutil.ID(t, "b")
	header.StartedAt = header.Attempt.RequestedAt
	header.FinishedAt = header.StartedAt
	data, err := os.ReadFile(vmScheduleRoot + "/fixture.db")
	testutil.Must(t, err)
	receipt := publishSnapshotFixture(t, a, s, header, data)
	boot, _, err := process.HostClock()
	testutil.Must(t, err)
	runs = append(runs, vmScheduleRun{invocation, boot, receipt})
	testutil.Must(t, root.WriteJSON("runs.json", runs, true))
	t.Log("actual timer capture", invocation, boot, receipt.BackupID)
}
func TestBackupVMScheduleVerify(t *testing.T) {
	requireScheduleVM(t)
	want, err := strconv.Atoi(os.Getenv("DEPLOY_VM_EXPECT_RUNS"))
	testutil.Must(t, err)
	root, err := safefs.Open(vmScheduleRoot)
	testutil.Must(t, err)
	defer root.Close()
	var runs []vmScheduleRun
	testutil.Must(t, root.ReadJSON("runs.json", &runs))
	if len(runs) != want {
		t.Fatalf("got %d invocations want %d", len(runs), want)
	}
	if want > 1 && runs[0].Boot == runs[len(runs)-1].Boot {
		t.Fatal("catch-up did not cross an actual kernel reboot")
	}
	a, err := openBackupArchive(vmScheduleRoot + "/archive")
	testutil.Must(t, err)
	defer a.Close()
	listing, err := a.scan(100)
	testutil.Must(t, err)
	if len(listing.Entries) != want+1 || listing.Incoming != 0 {
		t.Fatal("archive contains duplicate/incomplete scheduled publications", listing)
	}
	for _, entry := range listing.Entries {
		destination := filepath.Join(t.TempDir(), "restored")
		_, err = a.pull(entry, destination, fixtureValidator)
		testutil.Must(t, err)
		if testutil.DatabaseValue(t, filepath.Join(destination, "database.db")) != "archived" {
			t.Fatal("scheduled restore data changed")
		}
	}
	raw, _ := json.Marshal(runs)
	t.Log(string(raw))
}
