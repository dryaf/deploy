package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dryaf/deploy/internal/backup"
	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/workerctl"
)

func TestGuidedInitDefaultsAndOptIn(t *testing.T) {
	for _, test := range []struct {
		name, input     string
		app, worker, db bool
	}{
		{"all", "3\n\nalice@app.test\nshop\n\ndata/app.db\nY\n\nsignal\nYES\n", true, true, true},
		{"app", "\napp.test\nshop\n\n\n\n", true, false, false},
		{"workers", "backup,monitor\npi.local\napp.test,second.test\ndaily\n\n", false, true, false},
		{"cancel", "monitor\n\n\nno\n", false, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			var out bytes.Buffer
			g := initGuide{prompt: workerctl.StreamPrompt{Input: bufio.NewReader(strings.NewReader(test.input))}, out: &out}
			if err := g.run(context.Background(), "server.yaml"); err != nil {
				t.Fatal(err, out.String())
			}
			_, err := os.Stat("deploy.yaml")
			if (err == nil) != test.app {
				t.Fatal("unexpected application file")
			}
			if !test.app && !test.worker {
				if _, err := os.Stat("server.yaml"); !os.IsNotExist(err) {
					t.Fatal("cancelled wizard wrote inventory")
				}
				return
			}
			inv, err := config.ReadInventory("server.yaml")
			if err != nil {
				t.Fatal(err)
			}
			pi, ok := inv.Servers["pi"]
			if ok != test.worker {
				t.Fatal("wrong roles")
			}
			if test.worker && (pi.Desired.Monitor == nil || pi.Desired.Backup == nil || pi.Desired.Backup.Retention != nil) {
				t.Fatal("worker defaults")
			}
			if test.app {
				cfg, err := config.Read("deploy.yaml", "")
				if err != nil {
					t.Fatal(err)
				}
				e := cfg.Environments["prod"]
				if !cfg.Simple || cfg.AppName != "shop" || e.Database.Backup.Enabled != test.db || e.Quadlet.Ports[0] != "127.0.0.1:8080:8080" {
					t.Fatal(cfg)
				}
				if test.db && e.Dir != "/home/alice/apps/shop-prod" {
					t.Fatal(e.Dir)
				}
			}
			info, err := os.Stat("server.yaml")
			if err != nil || info.Mode().Perm() != 0600 {
				t.Fatal("inventory mode", err)
			}
			if err := createConfig("server.yaml", []byte("overwrite")); err == nil {
				t.Fatal("existing inventory replaced")
			}
		})
	}
}

func TestGuidedInitRejectsAmbiguousDestinations(t *testing.T) {
	for _, tc := range []struct{ file, input, want string }{
		{"./deploy.yaml", "", "separate inventory"},
	} {
		t.Chdir(t.TempDir())
		var out bytes.Buffer
		g := initGuide{prompt: workerctl.StreamPrompt{Input: bufio.NewReader(strings.NewReader(tc.input))}, out: &out}
		if err := g.run(t.Context(), tc.file); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatal(err, out.String())
		}
		if files, err := os.ReadDir("."); err != nil || len(files) > 0 {
			t.Fatal(files, err)
		}
	}
}

func TestGuidedInitCorrectsAnswersAndPinsInventory(t *testing.T) {
	t.Chdir(t.TempDir())
	var out bytes.Buffer
	answers := "3\n\nbad input\none.test,two.test\npi\ntwo.test\nSHOP\nshop\n80\n8081\n../file\n\nno\nwrong\n\nmaybe\nY\n"
	g := initGuide{prompt: workerctl.StreamPrompt{Input: bufio.NewReader(strings.NewReader(answers))}, out: &out}
	if err := g.run(t.Context(), "hosts.yml"); err != nil {
		t.Fatal(err, out.String())
	}
	for _, want := range []string{"app2 (two.test)", "Choose a port", "deploy --servers 'hosts.yml' validate", "deploy --servers 'hosts.yml' setup"} {
		if !strings.Contains(out.String(), want) {
			t.Fatal(want, out.String())
		}
	}
	inv, err := config.ReadInventory("hosts.yml")
	if err != nil {
		t.Fatal(err)
	}
	d := inv.Servers["pi"].Desired
	if d.Monitor == nil || d.Backup != nil || d.Notification != nil {
		t.Fatal("unexpected workers", out.String())
	}
	cfg, err := config.Read("deploy.yaml", "hosts.yml")
	if err != nil || cfg.Environments["prod"].Host != "two.test" || cfg.Environments["prod"].Quadlet.Ports[0] != "127.0.0.1:8081:8081" {
		t.Fatal(cfg, err)
	}
	if err = os.WriteFile("server.yaml", []byte("version: 3\nservers:\n  app2: {host: other.test}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = config.Read("deploy.yaml", ""); err == nil || !strings.Contains(err.Error(), "hosts.yml") {
		t.Fatal("wrong inventory accepted", err)
	}
}

func TestGuidedInitPreviewAndOptionalWorkers(t *testing.T) {
	for _, input := range []string{"3\n\nhost.test\nshop\n\n\n\n", "2\n\n\n\n", "3\n\nhost.test\nshop\n\ndata/app.db\nn\nnone\n"} {
		t.Chdir(t.TempDir())
		var out bytes.Buffer
		g := initGuide{prompt: workerctl.StreamPrompt{Input: bufio.NewReader(strings.NewReader(input))}, out: &out, preview: true}
		if err := g.run(t.Context(), "server.yaml"); err != nil {
			t.Fatal(err, out.String())
		}
		if !strings.Contains(out.String(), "monitor_worker") || strings.Contains(out.String(), "notification_worker") || strings.Contains(out.String(), "backup_worker") {
			t.Fatal(out.String())
		}
		if files, err := os.ReadDir("."); err != nil || len(files) != 0 {
			t.Fatal(files, err)
		}
	}
}

func TestEverydayCommandsOffline(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "deploy")
	if out, err := exec.Command("go", "build", "-buildvcs=false", "-o", file, "../../cmd/deploy").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	t.Chdir(dir)
	write := func(name, body string) {
		if err := os.WriteFile(name, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("server.yaml", "version: 3\nservers:\n  pi: {host: pi.test, backup_worker: {sources: [app]}}\n  app: {host: app.test}\n")
	write("deploy.yaml", "name: shop\nserver: app\ndatabase: {source: data/app.db, backup: true}\n")
	run := func(success bool, args ...string) string {
		cmd := exec.Command(file, args...)
		cmd.Env = append(os.Environ(), "PATH="+dir)
		raw, err := cmd.CombinedOutput()
		if (err == nil) != success {
			t.Fatalf("%v: %s %v", args, raw, err)
		}
		return string(raw)
	}
	// Prove the recorder is live before trusting any negative checks.
	for _, name := range []string{"ssh", "rsync", "podman", "git", "go", "systemctl"} {
		write(name, "#!/bin/sh\necho $0 >> effects\nexit 1\n")
		if err := os.Chmod(name, 0700); err != nil {
			t.Fatal(err)
		}
	}
	run(false, "restart", "prod")
	if b, err := os.ReadFile("effects"); err != nil || !strings.Contains(string(b), "ssh") {
		t.Fatal("restart did not reach SSH recorder", err)
	}
	if err := os.Remove("effects"); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{
		"restart prod", "start prod", "stop prod", "enable prod", "disable prod",
		"maintenance enable prod", "maintenance disable prod", "system-stats prod",
		"system-updates enable prod", "system-updates disable prod", "system-updates status prod",
		"db pull prod", "db push prod", "db prune-local prod", "prune prod", "prune --history prod",
		"logs prod", "status prod", "ls app",
	} {
		args := strings.Fields(cmd)
		before := run(true, append([]string{"--dry-run"}, args...)...)
		after := run(true, append(args, "--dry-run")...)
		if before != after || !strings.Contains(before, "[DRY]") {
			t.Fatal(cmd, before, after)
		}
	}
	run(true, "restart", "--dry-run", "prod")
	run(true, "restart", "prod", "-dry-run=true")
	run(true, "--servers", "missing.yaml", "server", "init", "--dry-run")
	for _, cmd := range []string{
		"restart prod --dryrun", "start prod extra", "db push prod extra", "db backup prod extra",
		"rights prod user extra", "maintenance enable prod extra", "system-updates disable prod extra",
		"--dry-run restart prod --dry-run=false", "restart prod -- --dry-run",
		"restart prod --dry-run=invalid", "monitor-worker uninstall --local --dry-run",
		"--dry-run __worker_selftest", "--dry-run monitor-agent serve --policy bad",
		"backup-worker __recover_setup --dry-run", "notification-worker __managed-bootstrap-probe --dry-run",
		"restore --output --dry-run", "release --dryrun prod",
	} {
		run(false, strings.Fields(cmd)...)
	}
	for _, name := range []string{"effects", "missing.yaml", "data"} {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Fatal("unexpected preview effect", name, err)
		}
	}
	id := "b-" + strings.Repeat("a", 32)
	for _, name := range []string{"init", "release", "setup", "status", "logs", "backup", "restore", "update"} {
		body := run(true, "help", name)
		if !strings.Contains(body, "deploy "+name) || body != run(true, name, "--help") {
			t.Fatal(name, body)
		}
	}
	for _, cmd := range []string{"validate", "release --dry-run", "logs --dry-run", "setup --dry-run", "status --dry-run --verbose", "backup --dry-run", "update --dry-run", "restore --dry-run", "restore --worker pi " + id + " --output export --dry-run", "restore --list --dry-run", "restore " + id + " --output export --dry-run"} {
		if result := run(true, strings.Fields(cmd)...); result == "" {
			t.Fatal(cmd)
		}
	}
	var r overviewReport
	if err := json.Unmarshal([]byte(run(true, "status", "--json", "--dry-run")), &r); err != nil || len(r.Items) != 2 {
		t.Fatal(err, r)
	}
	run(false, "--non-interactive", "update")
	for _, name := range []string{"setup", "update"} {
		if !strings.Contains(run(false, name), "terminal") || !json.Valid([]byte(run(true, name, "--dry-run", "--json"))) {
			t.Fatal(name)
		}
	}
	run(false, "restore", id, "--output", ".")
	run(false, "restore", "bad-id", "--output", "here")
	if _, err := os.Stat("export"); !os.IsNotExist(err) {
		t.Fatal("dry run wrote output")
	}
	write("ssh", "#!/bin/sh\necho attempt >> attempts\nexit 1\n")
	if err := os.Chmod("ssh", 0700); err != nil {
		t.Fatal(err)
	}
	write("server.yaml", "version: 3\nservers:\n  pi: {host: pi.test, monitor_worker: {}, backup_worker: {sources: [app]}, notification_worker: {providers: [signal]}}\n  app: {host: app.test}\n")
	if body := run(false, "status"); strings.Count(body, "workers check pi") != 1 || !strings.Contains(body, "deploy@pi.test") {
		t.Fatal(body)
	}
	if b, err := os.ReadFile("attempts"); err != nil || strings.Count(string(b), "attempt") != 2 {
		t.Fatal("expected one SSH attempt per host", string(b), err)
	}
	if body := run(false, "status", "--verbose"); !strings.Contains(body, "Notifications") || !strings.Contains(body, "Monitoring") {
		t.Fatal(body)
	}
	// The application summary queries only service state. A failed host cannot
	// remove a different application's results from the report.
	write("server.yaml", "version: 3\nservers:\n  app: {host: app.test}\n")
	write("ssh", "#!/bin/sh\ncase \"$*\" in *shop-prod.service*) echo active;; *) exit 2;; esac\n")
	if err := os.Chmod("ssh", 0700); err != nil {
		t.Fatal(err)
	}
	if body := run(true, "status", "--json"); !json.Valid([]byte(body)) || !strings.Contains(body, "Running") {
		t.Fatal(body)
	}
	write("ssh", "#!/bin/sh\nexit 1\n")
	if body := run(false, "status"); !strings.Contains(body, "unavailable") {
		t.Fatal(body)
	}
	write("deploy.yaml", "app_name: shop\nenvironments: {prod: {}, staging: {}}\n")
	for _, action := range []string{"validate", "logs", "release"} {
		if !strings.Contains(run(false, action), "prod, staging") {
			t.Fatal(action)
		}
	}
}

func TestEverydayRestoreSelection(t *testing.T) {
	for _, tc := range []struct {
		name, answers, want string
		pages               int
	}{
		{"cancel", "q\n", "", 1},
		{"decline destination", "\nq\n", "", 1},
		{"older", "n\n0\n1\n.\ncopy\n", "older", 2},
		{"defaults", "\n\n", "recent", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			var out bytes.Buffer
			pages := 0
			chosen := ""
			g := restoreGuide{
				prompt: workerctl.StreamPrompt{Input: bufio.NewReader(strings.NewReader(tc.answers))},
				out:    &out,
				page: func(_ config.ServerConfig, cursor string) (backup.ArchiveListing, error) {
					pages++
					if cursor == "" {
						return backup.ArchiveListing{Entries: []backup.SnapshotReceipt{{BackupID: "recent"}}, NextCursor: "more"}, nil
					}
					if cursor != "more" {
						t.Fatal(cursor)
					}
					return backup.ArchiveListing{Entries: []backup.SnapshotReceipt{{BackupID: "older"}}}, nil
				},
				download: func(s config.ServerConfig, r backup.SnapshotReceipt, destination string, _ io.Writer) error {
					if chosen != "" || s.Host != "pi.test" || (r.BackupID == "older" && destination != "copy") || (r.BackupID == "recent" && destination != "./restored") {
						t.Fatal(r.BackupID, destination)
					}
					chosen = r.BackupID
					return nil
				},
			}
			err := g.run(t.Context(), "pi", config.ServerConfig{Host: "pi.test"})
			if err != nil || pages != tc.pages || chosen != tc.want {
				t.Fatal(err, pages, chosen, out.String())
			}
		})
	}
}
