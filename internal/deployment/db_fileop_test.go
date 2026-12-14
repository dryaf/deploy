package deployment

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestNamespaceDatabasePermissionChecks(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private data")
	const script = `
podman() {
 [[ $1 == unshare ]] || return 2
 shift
 # External test cannot see the namespace permissions on the affected host.
 if [[ $1 == test ]]; then return 1; fi
 "$@"
}
mkdir -m 700 -- "$1"
touch -- "$1/app.db"
db_fileop 65532 test -x "$1"
db_fileop 65532 test -r "$1/app.db"
if db_fileop 65532 test -r "$1/missing.db"; then exit 1; fi
db_fileop 0 test -r "$1/app.db"
`
	cmd := exec.Command("bash", "-ec", transactionCommonScript+"\n"+script, "--", dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("database permission checks: %v\n%s", err, out)
	}
}
