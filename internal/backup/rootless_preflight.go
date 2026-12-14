package backup

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"
	"time"

	"github.com/dryaf/deploy/internal/process"
)

const (
	missingSubUID      = "worker requires subordinate UID mappings"
	missingSubGID      = "worker requires subordinate GID mappings"
	noUserNamespace    = "worker requires permission to create user namespaces"
	unusablePodmanMaps = "worker requires usable rootless Podman UID and GID mappings"
	noDelegation       = "worker requires cgroup delegation to the systemd user manager"
)

// getsubids also honors non-file subordinate ID backends. On older shadow
// installations the allocations are stored directly in /etc/sub{uid,gid}.
func hasSubordinateIDs(account *user.User, group bool) bool {
	args := []string{account.Username}
	name := "/etc/subuid"
	if group {
		args = []string{"-g", account.Username}
		name = "/etc/subgid"
	}
	if tool, err := exec.LookPath("getsubids"); err == nil {
		out, err := process.LimitedOutput(exec.Command(tool, args...), 5*time.Second, 64<<10)
		if err != nil {
			return false
		}
		for _, line := range strings.Split(string(out), "\n") {
			fields := strings.Fields(line)
			if len(fields) == 4 && validSubordinateRange(fields[2], fields[3]) {
				return true
			}
		}
		return false
	}
	data, err := os.ReadFile(name)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Split(line, ":")
		if len(fields) == 3 && (fields[0] == account.Username || fields[0] == account.Uid) && validSubordinateRange(fields[1], fields[2]) {
			return true
		}
	}
	return false
}

func validSubordinateRange(start, length string) bool {
	first, e1 := strconv.ParseUint(start, 10, 32)
	count, e2 := strconv.ParseUint(length, 10, 32)
	return e1 == nil && e2 == nil && count > 0 && first+count <= 1<<32-1
}

func checkRootlessPrerequisites() error {
	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil {
		return err
	}
	if !hasSubordinateIDs(account, false) {
		return errors.New(missingSubUID)
	}
	if !hasSubordinateIDs(account, true) {
		return errors.New(missingSubGID)
	}
	if _, err := process.LimitedOutput(exec.Command("unshare", "--user", "--map-current-user", "true"), 5*time.Second, 4096); err != nil {
		return errors.New(noUserNamespace)
	}
	unit := fmt.Sprintf("user@%d.service", os.Getuid())
	out, err := process.LimitedOutput(exec.Command("systemctl", "show", unit, "--property=Delegate", "--value"), 5*time.Second, 4096)
	if err != nil || strings.TrimSpace(string(out)) != "yes" {
		return errors.New(noDelegation)
	}
	// A stale pause namespace or a broken newuidmap/newgidmap installation
	// can leave configured ranges unusable by the actual Podman account.
	const checkMaps = `{ count[FILENAME] += $3 } END { exit !(count[ARGV[1]] > 1 && count[ARGV[2]] > 1) }`
	if _, err := process.LimitedOutput(exec.Command("podman", "unshare", "awk", checkMaps, "/proc/self/uid_map", "/proc/self/gid_map"), 15*time.Second, 4096); err != nil {
		return errors.New(unusablePodmanMaps)
	}
	return nil
}
