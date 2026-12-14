package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/quadlet"
	"github.com/dryaf/deploy/internal/workerctl"
	"gopkg.in/yaml.v3"
)

type initGuide struct {
	prompt  workerctl.Prompter
	out     io.Writer
	preview bool
}

func (g initGuide) ask(ctx context.Context, label, fallback string) (string, error) {
	if fallback != "" {
		label += " [" + fallback + "]"
	}
	answer, err := g.prompt.Ask(ctx, label, false)
	if err != nil {
		return "", err
	}
	if answer == "" {
		answer = fallback
	}
	return answer, nil
}

func initHost(address string) (map[string]any, error) {
	host, user := address, "deploy"
	if u, h, ok := strings.Cut(address, "@"); ok {
		user, host = u, h
	}
	if !config.HostPattern.MatchString(host) || !config.UserPattern.MatchString(user) || user == "root" {
		return nil, fmt.Errorf("enter a hostname or non-root user@host, for example deploy@pi.local")
	}
	s := map[string]any{"host": host}
	if user != "deploy" {
		s["user"] = user
	}
	return s, nil
}

// Keep valid answers in memory while the user corrects one field.
func (g initGuide) field(ctx context.Context, label, fallback string, validate func(string) error) (string, error) {
	for {
		answer, err := g.ask(ctx, label, fallback)
		if err != nil {
			return "", err
		}
		if err = validate(answer); err == nil {
			return answer, nil
		}
		if _, err = fmt.Fprintln(g.out, err); err != nil {
			return "", err
		}
	}
}

func (g initGuide) choice(ctx context.Context, label, fallback string, allowed ...string) (string, error) {
	answer, err := g.field(ctx, label, fallback, func(s string) error {
		if !slices.Contains(allowed, strings.ToLower(s)) {
			return fmt.Errorf("Choose %s.", strings.Join(allowed, ", "))
		}
		return nil
	})
	return strings.ToLower(answer), err
}

func (g initGuide) confirm(ctx context.Context, label, fallback string) (bool, error) {
	v, err := g.choice(ctx, label+" (yes/no)", fallback, "yes", "no", "y", "n")
	return v == "yes" || v == "y", err
}

type initGoal struct {
	app, monitor, backup, alerts, offerExtras bool
}

func (g initGuide) goal(ctx context.Context, hasApp, hasInventory bool) (initGoal, error) {
	if hasInventory {
		return initGoal{app: true}, nil
	}
	defaultChoice := "1"
	if hasApp {
		fmt.Fprintln(g.out, "Keeping deploy.yaml. Choose 2 for monitoring and optional backups, or enter roles such as backup,monitor.")
		defaultChoice = "2"
	} else {
		fmt.Fprintln(g.out, "What would you like to do?\n  1. Deploy a Go application\n  2. Set up monitoring and optional backups\n  3. Both")
	}
	var goal initGoal
	_, err := g.field(ctx, "Choice", defaultChoice, func(answer string) error {
		goal = initGoal{}
		switch strings.ToLower(answer) {
		case "1", "app":
			goal.app = true
		case "2", "workers":
			goal.monitor, goal.offerExtras = true, true
		case "3", "both":
			goal.app, goal.monitor, goal.offerExtras = true, true, true
		default:
			// Keep role lists accepted by earlier versions of the guide.
			for _, role := range strings.Split(strings.ToLower(answer), ",") {
				switch strings.TrimSpace(role) {
				case "app":
					goal.app = true
				case "backup":
					goal.backup = true
				case "monitor":
					goal.monitor = true
				case "alerts":
					goal.alerts = true
				default:
					return fmt.Errorf("Choose 1, 2 or 3, or enter roles such as backup,monitor.")
				}
			}
		}
		if hasApp && goal.app {
			return fmt.Errorf("Choose 2 to keep the current application.")
		}
		if goal.alerts && !goal.backup && !goal.monitor {
			return fmt.Errorf("Alerts need monitoring or backups. Choose 2 or enter monitor,alerts.")
		}
		return nil
	})
	return goal, err
}

type initInventory struct {
	Version int
	Servers map[string]map[string]any
}

func (g initGuide) hosts(ctx context.Context, goal initGoal) (initInventory, []string, error) {
	doc := initInventory{3, map[string]map[string]any{}}
	if goal.monitor || goal.backup {
		_, err := g.field(ctx, "Worker SSH host", "raspberrypi.local", func(address string) error {
			pi, err := initHost(address)
			doc.Servers["pi"] = pi
			return err
		})
		if err != nil {
			return doc, nil, err
		}
	}
	label := "Application SSH hosts, separated by commas (host or user@host)"
	if !goal.app && !goal.backup {
		label = "Application SSH hosts, separated by commas (Enter for this worker only)"
	}
	var sources []string
	_, err := g.field(ctx, label, "", func(line string) error {
		if line == "" {
			if goal.app || goal.backup {
				return fmt.Errorf("Enter at least one application host.")
			}
			return nil
		}
		var hosts []map[string]any
		for _, entry := range strings.Split(line, ",") {
			s, err := initHost(strings.TrimSpace(entry))
			if err != nil {
				return err
			}
			hosts = append(hosts, s)
		}
		for i, s := range hosts {
			name := "app" + strconv.Itoa(i+1)
			doc.Servers[name] = s
			sources = append(sources, name)
		}
		return nil
	})
	return doc, sources, err
}

func (g initGuide) workers(ctx context.Context, goal initGoal, doc initInventory, sources []string, app *config.SimpleApplication) error {
	pi := doc.Servers["pi"]
	if pi == nil {
		return nil
	}
	enable := goal.backup && app == nil
	if app != nil && app.Database != nil && (goal.offerExtras || goal.backup) {
		yes, err := g.confirm(ctx, "Allow backups of "+app.Database.Source+" on "+app.Server+"?", "no")
		if err != nil {
			return err
		}
		app.Database.Backup = yes
		enable = yes
	}
	offerExisting := goal.backup || goal.offerExtras && (app == nil || len(sources) > 1)
	if !enable && len(sources) > 0 && offerExisting {
		yes, err := g.confirm(ctx, "Back up databases already opted in on these hosts?", "no")
		if err != nil {
			return err
		}
		enable = yes
	}
	if enable {
		schedule, err := g.choice(ctx, "Backup schedule (hourly or daily)", "hourly", "hourly", "daily")
		if err != nil {
			return err
		}
		b := map[string]any{"sources": sources}
		if schedule != "hourly" {
			b["schedule"] = schedule
		}
		pi["backup_worker"] = b
	}
	if goal.monitor {
		m := map[string]any{}
		if !enable && len(sources) > 0 {
			m["targets"] = sources
		}
		pi["monitor_worker"] = m
	}
	if !goal.monitor && !enable {
		delete(doc.Servers, "pi")
		fmt.Fprintln(g.out, "No backups selected. Skipping worker setup.")
		return nil
	}
	if goal.offerExtras || goal.alerts {
		fallback := "none"
		if goal.alerts {
			fallback = "signal"
		}
		provider, err := g.choice(ctx, "Alerts (none, signal or telegram)", fallback, "none", "signal", "telegram")
		if err != nil {
			return err
		}
		if provider != "none" {
			pi["notification_worker"] = map[string]any{"providers": []string{provider}}
		}
	}
	return nil
}

func (g initGuide) application(ctx context.Context, hosts map[string]string, suggested, inventory string) (*config.SimpleApplication, error) {
	var names []string
	for alias := range hosts {
		names = append(names, alias)
	}
	sort.Strings(names)
	if len(names) == 0 {
		return nil, fmt.Errorf("add a non-root application host to %s first", inventory)
	}
	app := &config.SimpleApplication{Server: names[0]}
	if filepath.Clean(inventory) != "server.yaml" {
		app.Inventory = inventory
	}
	if len(names) > 1 {
		for i, name := range names {
			fmt.Fprintf(g.out, "  %d. %s (%s)\n", i+1, name, hosts[name])
		}
		_, err := g.field(ctx, "Application server (number, name or hostname)", names[0], func(value string) error {
			if slices.Contains(names, value) {
				app.Server = value
				return nil
			}
			if i, e := strconv.Atoi(value); e == nil && i > 0 && i <= len(names) {
				app.Server = names[i-1]
				return nil
			}
			var match string
			for alias, host := range hosts {
				if host == value {
					if match != "" {
						return fmt.Errorf("Several servers use this host. Choose by number.")
					}
					match = alias
				}
			}
			if match == "" {
				return fmt.Errorf("Choose an application server from %s.", strings.Join(names, ", "))
			}
			app.Server = match
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	var err error
	if !config.ValidSimpleName(suggested) {
		suggested = "my-app"
	}
	app.Name, err = g.field(ctx, "Go application name", suggested, func(name string) error {
		if !config.ValidSimpleName(name) {
			return fmt.Errorf("Use a short name with lowercase letters, digits and hyphens.")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	_, err = g.field(ctx, "Local HTTP port on the server", "8080", func(value string) error {
		port, err := strconv.Atoi(value)
		if err != nil || port < 1024 || port > 65535 {
			return fmt.Errorf("Choose a port between 1024 and 65535.")
		}
		if port != 8080 {
			app.Port = port
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	db, err := g.field(ctx, "SQLite file (e.g. data/app.db, Enter for none)", "", func(file string) error {
		if file != "" && !config.ValidSimpleDatabase(file) {
			return fmt.Errorf("Enter a path directly under data/, for example data/app.db.")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if db != "" {
		app.Database = &config.SimpleDatabase{Source: db}
	}
	return app, nil
}

func (g initGuide) run(ctx context.Context, inventory string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	inventoryPath, err := filepath.Abs(inventory)
	if err != nil {
		return err
	}
	if inventoryPath == filepath.Join(cwd, "deploy.yaml") {
		return fmt.Errorf("choose a separate inventory with --servers PATH. deploy.yaml holds the application settings")
	}
	prefix := workerctl.CommandPrefix(inventory)
	_, appErr := os.Lstat("deploy.yaml")
	_, invErr := os.Lstat(inventory)
	for _, e := range []error{appErr, invErr} {
		if e != nil && !errors.Is(e, os.ErrNotExist) {
			return e
		}
	}
	if appErr == nil && invErr == nil {
		return fmt.Errorf("deploy.yaml and %s already exist. Run %s status to inspect them", inventory, prefix)
	}
	goal, err := g.goal(ctx, appErr == nil, invErr == nil)
	if err != nil {
		return err
	}
	var inv config.ServerInventory
	var doc initInventory
	var sources []string
	hosts := map[string]string{}
	if invErr == nil {
		inv, err = config.ReadInventory(inventory)
		if err != nil {
			return err
		}
		for alias, s := range inv.Servers {
			if s.User != "root" && (s.Desired == nil || s.Desired.Backup == nil && s.Desired.Notification == nil && s.Desired.Monitor == nil) {
				hosts[alias] = s.Host
			}
		}
	} else {
		doc, sources, err = g.hosts(ctx, goal)
		if err != nil {
			return err
		}
		for _, name := range sources {
			hosts[name] = doc.Servers[name]["host"].(string)
		}
	}
	var app *config.SimpleApplication
	if goal.app {
		name := strings.ReplaceAll(strings.ToLower(filepath.Base(cwd)), " ", "-")
		app, err = g.application(ctx, hosts, name, inventory)
		if err != nil {
			return err
		}
	}
	type initFile struct {
		name string
		body []byte
	}
	var files []initFile
	if invErr != nil {
		if err = g.workers(ctx, goal, doc, sources, app); err != nil {
			return err
		}
		raw, err := yaml.Marshal(doc)
		if err != nil {
			return err
		}
		inv, err = config.ParseInventory(inventory, raw)
		if err != nil {
			return err
		}
		files = append(files, initFile{inventory, raw})
	}
	if app != nil {
		if invErr == nil && app.Database != nil {
			for _, s := range inv.Servers {
				if s.Desired != nil && s.Desired.Backup != nil && config.WorkerEnabled(s.Desired.Backup.Enabled) && slices.Contains(s.Desired.Backup.Sources, app.Server) {
					app.Database.Backup, err = g.confirm(ctx, "Allow backups of "+app.Database.Source+"?", "no")
					if err != nil {
						return err
					}
					break
				}
			}
		}
		cfg, err := app.Expand(inv)
		if err != nil {
			return err
		}
		n, err := config.Normalize(cfg, "prod")
		if err != nil {
			return err
		}
		if _, err = quadlet.Render(n, ""); err != nil {
			return err
		}
		raw, err := yaml.Marshal(app)
		if err != nil {
			return err
		}
		e := cfg.Environments["prod"]
		port := app.Port
		if port == 0 {
			port = 8080
		}
		fmt.Fprintf(g.out, "\nApplication target %s (%s@%s). HTTP will be published on 127.0.0.1:%d on that server.\n", app.Server, e.User, e.Host, port)
		files = append(files, initFile{"deploy.yaml", raw})
	}
	for _, file := range files {
		if _, err = fmt.Fprintf(g.out, "\n%s\n%s", file.name, file.body); err != nil {
			return err
		}
	}
	if g.preview {
		fmt.Fprintln(g.out, "Preview only. Nothing saved.")
		return nil
	}
	answer, err := g.confirm(ctx, "Create these files? No hosts will be changed", "yes")
	if err != nil {
		return err
	}
	if !answer {
		fmt.Fprintln(g.out, "Nothing saved.")
		return nil
	}
	for _, file := range files {
		if err = ctx.Err(); err != nil {
			return err
		}
		if err = createConfig(file.name, file.body); err != nil {
			return fmt.Errorf("could not create %s. Existing files are preserved: %w", file.name, err)
		}
		fmt.Fprintln(g.out, "Created", file.name)
	}
	if goal.app {
		fmt.Fprintf(g.out, "Review the application with %s validate. Commit your configuration before running %s release.\n", prefix, prefix)
	}
	if doc.Servers["pi"] != nil {
		if doc.Servers["pi"]["backup_worker"] != nil {
			fmt.Fprintln(g.out, "Release any new database backup permissions before setup.")
		}
		fmt.Fprintf(g.out, "When the hosts are ready, run %s setup --dry-run, then %s setup.\n", prefix, prefix)
	}
	return nil
}

// Publish a complete file exclusively, including when another process creates
// the destination while the user is reviewing the preview.
func createConfig(name string, body []byte) error {
	f, err := os.CreateTemp(filepath.Dir(name), ".deploy-init-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(body)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Link(f.Name(), name)
}
