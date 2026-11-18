package workerctl

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/process"
	"github.com/dryaf/deploy/internal/workerweb"
)

func (c CLI) runWeb(ctx context.Context, args []string, options Options) error {
	f := flag.NewFlagSet("workers web", flag.ContinueOnError)
	f.SetOutput(c.Err)
	listen := f.String("listen", "127.0.0.1:8787", "Loopback listen address")
	refresh := f.Duration("refresh", 15*time.Second, "Observation refresh interval (5s..1m)")
	f.Usage = func() {
		fmt.Fprint(c.Err, "Usage: deploy workers web SERVER [--servers PATH] [--listen 127.0.0.1:8787] [--refresh 15s]\nRun on the Pi as its non-root worker user; open through an SSH tunnel.\n\n")
		f.PrintDefaults()
	}
	f.StringVar(&options.Inventory, "servers", options.Inventory, "Server inventory on this worker host")
	// Match the short worker command's SERVER-first form.
	server := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		server, args = args[0], args[1:]
	}
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if server == "" && f.NArg() == 1 {
		server = f.Arg(0)
	} else if f.NArg() != 0 {
		return fmt.Errorf("usage: deploy workers web SERVER [--listen 127.0.0.1:8787] [--refresh 15s]")
	}
	if !config.ValidInventoryName(server) || options.JSON || options.DryRun {
		return fmt.Errorf("workers web requires a server alias and runs locally on its worker host; use workers status --json or --dry-run for terminal inspection")
	}
	if options.Inventory == "" {
		options.Inventory = "server.yaml"
	}
	facts, err := localWebFacts()
	if err != nil {
		return err
	}
	if _, _, err = webDeclaration(options.Inventory, server, facts); err != nil {
		return err
	}
	collect := func(ctx context.Context) (workerweb.Snapshot, error) {
		return collectLocalOverview(ctx, options.Inventory, server, facts)
	}
	return workerweb.Serve(ctx, *listen, *refresh, collect, c.Out)
}

func localWebFacts() (TargetFacts, error) {
	u, err := user.Current()
	if err != nil {
		return TargetFacts{}, err
	}
	if runtime.GOOS != "linux" || os.Getuid() <= 0 {
		return TargetFacts{}, fmt.Errorf("run the overview on the Linux worker host as its non-root worker user")
	}
	return TargetFacts{OS: "linux", Arch: runtime.GOARCH, UID: os.Getuid(), User: u.Username, Home: u.HomeDir, ConfigHome: os.Getenv("XDG_CONFIG_HOME"), StateHome: os.Getenv("XDG_STATE_HOME"), DataHome: os.Getenv("XDG_DATA_HOME")}, nil
}
func webDeclaration(file, name string, facts TargetFacts) (config.ServerInventory, config.DesiredWorkers, error) {
	inv, err := config.ReadInventory(file)
	if err != nil {
		return inv, config.DesiredWorkers{}, err
	}
	s, ok := inv.Servers[name]
	if inv.Version != 3 || !ok || s.Desired == nil || len(workerKinds(*s.Desired)) == 0 {
		return inv, config.DesiredWorkers{}, fmt.Errorf("declare workers on the selected version-3 server")
	}
	if s.User != facts.User {
		return inv, config.DesiredWorkers{}, fmt.Errorf("run workers web on the worker host as inventory user %s", s.User)
	}
	return inv, *s.Desired, nil
}

func collectLocalOverview(ctx context.Context, file, name string, facts TargetFacts) (workerweb.Snapshot, error) {
	_, d, err := webDeclaration(file, name, facts)
	if err != nil {
		return workerweb.Snapshot{}, err
	}
	host, _ := os.Hostname()
	view := workerweb.Snapshot{Name: name, Host: host, CollectedAt: time.Now().UTC(), Notes: []string{"A successful capture timestamp does not establish snapshot availability or a successful application restore."}}
	type section struct {
		worker    workerweb.Worker
		servers   []workerweb.Server
		incidents []workerweb.Incident
		backups   []workerweb.Backup
		delivery  []workerweb.Delivery
		notes     []string
	}
	results := make(chan section, 3)
	var wg sync.WaitGroup
	for _, kind := range workerKinds(d) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := workerweb.Worker{Name: kind, Condition: "unknown", State: "unavailable", Service: "unknown", Next: "deploy " + kind + " status " + name}
			s := section{worker: w}
			switch kind {
			case "backup-worker":
				s.worker, s.backups, s.notes = overviewBackup(ctx, name, d, facts, w)
			case "monitor-worker":
				s.worker, s.servers, s.incidents, s.notes = overviewMonitor(ctx, name, d, facts, w)
			case "notification-worker":
				s.worker, s.delivery, s.notes = overviewNotification(ctx, name, d, facts, w)
			}
			results <- s
		}()
	}
	wg.Wait()
	close(results)
	for s := range results {
		view.Workers = append(view.Workers, s.worker)
		view.Servers = append(view.Servers, s.servers...)
		view.Incidents = append(view.Incidents, s.incidents...)
		view.Backups = append(view.Backups, s.backups...)
		view.Delivery = append(view.Delivery, s.delivery...)
		view.Notes = append(view.Notes, s.notes...)
	}
	sort.Slice(view.Workers, func(i, j int) bool { return view.Workers[i].Name < view.Workers[j].Name })
	sort.Slice(view.Servers, func(i, j int) bool { return view.Servers[i].Name < view.Servers[j].Name })
	sort.Slice(view.Incidents, func(i, j int) bool { return view.Incidents[i].Subject < view.Incidents[j].Subject })
	sort.Slice(view.Delivery, func(i, j int) bool { return view.Delivery[i].At.After(view.Delivery[j].At) })
	if len(view.Delivery) > 20 {
		view.Delivery = view.Delivery[:20]
	}
	return view, nil
}

func webService(ctx context.Context, unit string) string {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "systemctl", "--user", "show", "--no-pager", "--property=LoadState,ActiveState", unit)
	raw, err := process.LimitedOutput(cmd, 3*time.Second, 4096)
	if err != nil {
		return "unknown"
	}
	values := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if ok {
			values[k] = v
		}
	}
	if values["LoadState"] != "loaded" {
		return "not_loaded"
	}
	switch values["ActiveState"] {
	case "active", "inactive", "failed", "activating", "deactivating":
		return values["ActiveState"]
	}
	return "unknown"
}

func overviewRank(condition string) int {
	switch condition {
	case "critical":
		return 5
	case "unknown":
		return 4
	case "warning":
		return 3
	case "paused":
		return 2
	case "ok":
		return 1
	}
	return 0
}
