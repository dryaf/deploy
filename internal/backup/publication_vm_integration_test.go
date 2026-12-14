//go:build linux && backupintegration

package backup

import (
	"os"
	"slices"
	"testing"

	"github.com/dryaf/deploy/internal/testutil"
)

func publicationVMRealm(t *testing.T) (string, string) {
	t.Helper()
	if os.Getenv("DEPLOY_BACKUP_VM") != "isolated" {
		t.Skip("requires the disposable bootable VM harness")
	}
	home, err := os.UserHomeDir()
	testutil.Must(t, err)
	phase := os.Getenv("DEPLOY_BACKUP_VM_PHASE")
	if home != "/home/podman" || os.Getuid() != 1000 || (!slices.Contains(publicationCrashPhases, phase) && !slices.Contains(takeoverCrashPhases, phase) && !slices.Contains(pruneCrashPhases, phase)) {
		t.Fatal("refusing non-disposable VM realm")
	}
	return home + "/deploy-backup-vm-" + phase, phase
}

func TestBackupVMPublicationPrepare(t *testing.T) {
	root, phase := publicationVMRealm(t)
	testutil.Must(t, os.Mkdir(root, 0700))
	if slices.Contains(takeoverCrashPhases, phase) {
		prepareTakeoverCrash(t, root, phase)
	} else if slices.Contains(pruneCrashPhases, phase) {
		preparePruneCrash(t, root, phase)
	} else {
		preparePublicationCrash(t, root, phase)
	}
}

func TestBackupVMPublicationRecover(t *testing.T) {
	root, phase := publicationVMRealm(t)
	if slices.Contains(takeoverCrashPhases, phase) {
		recoverTakeoverCrash(t, root, phase)
	} else if slices.Contains(pruneCrashPhases, phase) {
		recoverPruneCrash(t, root, phase)
	} else {
		recoverPublicationCrash(t, root, phase)
	}
	t.Log("VM power-cut recovery validated the retained authority, pins and exact SQLite data at", phase)
}
