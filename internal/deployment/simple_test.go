package deployment

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dryaf/deploy/internal/config"
)

func TestSimpleApplicationPayload(t *testing.T) {
	t.Chdir(t.TempDir())
	write := func(name, body string) {
		if err := os.WriteFile(name, []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write("server.yaml", "version: 3\nservers:\n  web: {host: app.test}\n")
	write("deploy.yaml", "name: shop\nserver: web\narch: arm64\ndatabase: {source: data/app.db, backup: true}\n")
	write("Dockerfile.vps", "unrelated local input")
	write(".env", "private")
	write("server", "demo")
	cfg, err := config.Read("deploy.yaml", "")
	if err != nil {
		t.Fatal(err)
	}
	n, err := config.Normalize(cfg, "prod")
	if err != nil {
		t.Fatal(err)
	}
	p, err := planBinaryRelease(n, "v1", "commit")
	if err != nil {
		t.Fatal(err)
	}
	if n.EnvFile != "" || n.Config.Build.Arch != "arm64" || len(selectedArtifacts(n)) > 0 || !strings.Contains(p.Quadlet, "127.0.0.1:8080:8080") || !strings.Contains(p.Quadlet, "/home/deploy/apps/shop-prod/data:/data:Z") {
		t.Fatal(p.Quadlet)
	}
	payload, err := captureRelease(p, "server")
	if err != nil {
		t.Fatal(err)
	}
	defer payload.Close()
	dir := filepath.Join(payload.Dir, "artifacts")
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "Dockerfile.vps"))
	if err != nil || !strings.Contains(string(raw), "COPY server /server") {
		t.Fatal(string(raw), err)
	}
	info, err := os.Stat(payload.Binary)
	if err != nil || info.Mode().Perm()&0100 == 0 {
		t.Fatal("non-executable binary", err)
	}
	if err := os.Chmod("server", 0600); err != nil {
		t.Fatal(err)
	}
	if invalid, err := captureRelease(p, "server"); err == nil {
		invalid.Close()
		t.Fatal("non-executable package accepted")
	}
	for _, body := range []string{"port: 0", "port: 65536", "server: other", "environment: prod", "environments: {}", "database: {source: ../app.db}", "database: {source: data/a.db, backup: {enabled: true}}", "arch: unknown", "port: 8888\n---\nport: 9999"} {
		write("deploy.yaml", "name: shop\nserver: web\n"+body+"\n")
		if _, err := config.Read("deploy.yaml", ""); err == nil {
			t.Fatal("unexpectedly accepted", body)
		}
	}
}
