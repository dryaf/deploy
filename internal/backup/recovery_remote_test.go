//go:build linux

package backup

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dryaf/deploy/internal/testutil"
	"github.com/dryaf/deploy/internal/ui"
)

// Run the actual remote command through a local shell with a different HOME.
// The stand-in helper captures its argv without opening a network connection.
func TestBackupRecoveryRemoteDeclaration(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "worker home")
	helper := filepath.Join(home, ".local/lib/deploy/backup-worker/deploy")
	testutil.Must(t, os.MkdirAll(filepath.Dir(helper), 0700))
	testutil.Must(t, os.WriteFile(helper, []byte(`#!/bin/sh
printf '%s\n' "$@" > "$RECORDED_ARGS"
`), 0700))
	testutil.Must(t, os.WriteFile(filepath.Join(root, "ssh"), []byte(`#!/bin/sh
for last do :; done
HOME="$WORKER_HOME" exec /bin/sh -c "$last"
`), 0700))
	t.Setenv("WORKER_HOME", home)
	t.Setenv("PATH", root+":"+os.Getenv("PATH"))
	output := filepath.Join(root, "args")
	t.Setenv("RECORDED_ARGS", output)
	prior := ui.ServersFile
	defer func() { ui.ServersFile = prior }()
	ui.ServersFile = filepath.Join(root, "inventory.yaml")
	const inventory = `version: 3
servers:
  manager:
    host: manager.example
    user: worker
    backup_worker:
      sources: [app]
      schedule: daily
      notifications: {enabled: false}
  app:
    host: app.example
    user: deploy
`
	for _, tc := range []struct{ name, extra, xdg, override, want string }{
		{name: "default", want: home + "/.local/share/deploy/backup-worker/archive"},
		{name: "xdg", xdg: "/srv/worker data", want: "/srv/worker data/deploy/backup-worker/archive"},
		{name: "custom-data", extra: "      paths: {data: \"~/worker's data\"}\n", want: home + "/worker's data/archive"},
		{name: "mount", extra: "      storage: {mode: mount, path: /mnt/backup/history, require_mount: /mnt/backup}\n", want: "/mnt/backup/history"},
		{name: "explicit", override: "/mnt/other copy", want: "/mnt/other copy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_DATA_HOME", tc.xdg)
			body := strings.Replace(inventory, "  app:\n", tc.extra+"  app:\n", 1)
			testutil.Must(t, os.WriteFile(ui.ServersFile, []byte(body), 0600))
			args := []string{"recover", "--scan", "--timeout", "36h"}
			if tc.override != "" {
				args = append(args, "--archive", tc.override)
			}
			testutil.Must(t, RunCLI(append(args, "manager")))
			raw, err := os.ReadFile(output)
			testutil.Must(t, err)
			argv := strings.Split(strings.TrimSpace(string(raw)), "\n")
			want := []string{"backup-worker", "recover", "--local", "--scan", "--archive", tc.want}
			if !slices.Equal(argv, want) {
				t.Fatalf("unexpected remote arguments %q", argv)
			}
		})
	}
}
