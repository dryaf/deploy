package config

import (
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strconv"

	"gopkg.in/yaml.v3"
)

// SimpleApplication is the single-environment static Go project format.
// Keeping it separate prevents typos in full configurations becoming defaults.
type SimpleApplication struct {
	Name      string          `yaml:"name"`
	Server    string          `yaml:"server"`
	Inventory string          `yaml:"inventory,omitempty"`
	Port      int             `yaml:"port,omitempty"`
	Arch      string          `yaml:"arch,omitempty"`
	Database  *SimpleDatabase `yaml:"database,omitempty"`
}

type SimpleDatabase struct {
	Source string `yaml:"source"`
	Backup bool   `yaml:"backup,omitempty"`
}

var simpleName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,61}$`)
var simpleDB = regexp.MustCompile(`^data/[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

func ValidSimpleName(name string) bool       { return simpleName.MatchString(name) }
func ValidSimpleDatabase(source string) bool { return simpleDB.MatchString(source) }

func (a SimpleApplication) Expand(inv ServerInventory) (Config, error) {
	var cfg Config
	if !ValidSimpleName(a.Name) {
		return cfg, fmt.Errorf("use a short application name with lowercase letters, digits and hyphens")
	}
	s, ok := inv.Servers[a.Server]
	if !ok || s.User == "root" {
		return cfg, fmt.Errorf("select a non-root server from the inventory for %q", a.Server)
	}
	if a.Port == 0 {
		a.Port = 8080
	}
	if a.Port < 1024 || a.Port > 65535 {
		return cfg, fmt.Errorf("choose a rootless application port between 1024 and 65535")
	}
	if a.Arch == "" {
		a.Arch = "amd64"
	}
	if a.Arch != "amd64" && a.Arch != "arm64" {
		return cfg, fmt.Errorf("choose amd64 or arm64 for arch")
	}
	port := strconv.Itoa(a.Port)
	service := a.Name + "-prod"
	empty := ""
	e := ServerEnvironment(s)
	e.Server = a.Server
	e.Dir = path.Join("/home", s.User, "apps", service)
	e.Quadlet = Quadlet{ServiceName: service, Image: "localhost/" + service + ":latest", AutoRestart: true, EnvFile: &empty, Ports: []string{"127.0.0.1:" + port + ":" + port}, EnvVars: []string{"PORT=" + port}, Dockerfile: "Dockerfile.vps"}
	if db := a.Database; db != nil {
		if !ValidSimpleDatabase(db.Source) {
			return cfg, fmt.Errorf("use a SQLite file directly under data/, for example data/app.db")
		}
		e.Database = DatabaseConfig{Driver: "sqlite", Source: db.Source, Backup: DatabaseBackupConfig{Enabled: db.Backup}}
		e.Quadlet.Volumes = []string{"./data:/data:Z"}
	}
	return Config{Simple: true, AppName: a.Name, BinaryName: "server", Build: BuildConfig{Arch: a.Arch, Dir: "."}, Deployment: DeploymentConfig{Mode: ModeBinary}, Environments: map[string]Environment{"prod": e}}, nil
}

func readSimple(file, inventory string, data []byte, doc *yaml.Node) (Config, error) {
	var a SimpleApplication
	if err := validateDesiredNode(doc, "application"); err != nil {
		return Config{}, err
	}
	if err := DecodeConfig(file, data, &a); err != nil {
		return Config{}, err
	}
	if fields := yamlFields(doc, map[*yaml.Node]bool{}); fields["port"] != nil && a.Port == 0 {
		return Config{}, fmt.Errorf("omit port to use 8080 or set a port between 1024 and 65535")
	}
	if inventory == "" {
		inventory = filepath.Join(filepath.Dir(file), "server.yaml")
	}
	// A wizard-generated project can share aliases with a different default
	// inventory. Never silently resolve those aliases on the wrong host.
	if a.Inventory != "" {
		expected := a.Inventory
		if !filepath.IsAbs(expected) {
			expected = filepath.Join(filepath.Dir(file), expected)
		}
		want, err := filepath.Abs(expected)
		if err != nil {
			return Config{}, err
		}
		actual, err := filepath.Abs(inventory)
		if err != nil {
			return Config{}, err
		}
		if want != actual {
			return Config{}, fmt.Errorf("this application uses %q. Select it with --servers before the command", a.Inventory)
		}
	}
	inv, err := ReadInventory(inventory)
	if err != nil {
		return Config{}, fmt.Errorf("read %s for the application server: %w", inventory, err)
	}
	return a.Expand(inv)
}
