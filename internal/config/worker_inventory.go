package config

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

var desiredToken = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,255}$`)

var desiredLEDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,63}$`)

var desiredLEDDevice = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

type inventoryV3 struct {
	Version int                 `yaml:"version"`
	Servers map[string]serverV3 `yaml:"servers"`
}
type serverV3 struct {
	Host           string      `yaml:"host"`
	User           string      `yaml:"user"`
	SSHPort        int         `yaml:"ssh_port,omitempty"`
	SSHKey         string      `yaml:"ssh_key,omitempty"`
	KnownHostsFile string      `yaml:"ssh_known_hosts,omitempty"`
	Stack          ServerStack `yaml:"stack,omitempty"`
	DesiredWorkers `yaml:",inline"`
}

func readInventoryV3(file string, data []byte, doc *yaml.Node) (ServerInventory, error) {
	inv := ServerInventory{Version: 3, Servers: map[string]ServerConfig{}}
	if err := validateDesiredNode(doc, "inventory"); err != nil {
		return inv, err
	}
	fields := yamlFields(doc, map[*yaml.Node]bool{})
	servers := yamlFields(fields["servers"], map[*yaml.Node]bool{})
	var raw inventoryV3
	if err := DecodeConfig(file, data, &raw); err != nil {
		// Custom YAML decoders lack the containing alias. Locate the exact
		// failed node without including any provider values in diagnostics.
		var field *providerFieldError
		if errors.As(err, &field) {
			for alias, server := range servers {
				n := yamlFields(server, map[*yaml.Node]bool{})["notification_worker"]
				providers := yamlFields(n, map[*yaml.Node]bool{})["providers"]
				if providers != nil && providers.Line == field.line && providers.Column == field.column && ValidInventoryName(alias) {
					return inv, fmt.Errorf("%s: servers.%s.notification_worker.%w", file, alias, field)
				}
			}
		}
		return inv, err
	}
	if raw.Version != 3 || len(raw.Servers) == 0 {
		return inv, fmt.Errorf("inventory requires version: 3 and nonempty servers")
	}
	names := slices.Sorted(maps.Keys(raw.Servers))
	for _, name := range names {
		s := raw.Servers[name]
		fail := func(err error) (ServerInventory, error) { return inv, fmt.Errorf("servers.%s: %w", name, err) }
		present := yamlFields(servers[name], map[*yaml.Node]bool{})
		if present["user"] == nil {
			s.User = "deploy"
		}
		if !ValidInventoryName(name) || !HostPattern.MatchString(s.Host) || !UserPattern.MatchString(s.User) {
			return fail(fmt.Errorf("invalid server name, host or SSH user (omit user to use deploy)"))
		}
		if s.SSHPort == 0 && present["ssh_port"] == nil {
			s.SSHPort = 22
		}
		if s.SSHPort < 1 || s.SSHPort > 65535 {
			return fail(fmt.Errorf("ssh_port must be between 1 and 65535"))
		}
		if err := validateSingleLines(reflect.ValueOf(s), "servers."+name); err != nil {
			return inv, err
		}
		if s.User == "root" && (s.Backup != nil || s.Notification != nil || s.Monitor != nil) {
			return fail(fmt.Errorf("workers require a rootless user"))
		}
		var err error
		s.SSHKey, err = localInventoryPath(file, s.SSHKey)
		if err != nil {
			return fail(err)
		}
		s.KnownHostsFile, err = localInventoryPath(file, s.KnownHostsFile)
		if err != nil {
			return fail(err)
		}
		if s.Notification != nil {
			if err = normalizeNotification(file, s.Notification); err != nil {
				return fail(fmt.Errorf("notification_worker: %w", err))
			}
		}
		if s.Monitor != nil {
			if yamlFields(present["monitor_worker"], map[*yaml.Node]bool{})["targets"] == nil && s.Backup != nil {
				s.Monitor.Targets = append([]string(nil), s.Backup.Sources...)
			}
			if err = normalizeMonitor(file, s.Monitor); err != nil {
				return fail(err)
			}
			n := &s.Monitor.Notifications
			if n.Worker == "" && s.Notification != nil {
				n.Worker = name
			}
			n.Enabled = cmp.Or(n.Enabled, new(n.Worker != ""))
		}
		if s.Backup != nil {
			if err = normalizeBackupDeclaration(file, s.Backup); err != nil {
				return fail(err)
			}
			n := &s.Backup.Notifications
			if n.Worker == "" && n.Primary == "" && s.Notification != nil {
				n.Worker = name
			}
			n.Enabled = cmp.Or(n.Enabled, new(n.Worker != "" || n.Primary != ""))
			if n.Worker != "" && n.Route == "" {
				n.Route = "alerts"
			}
		}
		desired := s.DesiredWorkers
		inv.Servers[name] = ServerConfig{Host: s.Host, User: s.User, SSHPort: s.SSHPort, SSHKey: s.SSHKey, KnownHostsFile: s.KnownHostsFile, Stack: s.Stack, Desired: &desired}
	}
	for _, name := range names {
		if err := validateWorkerReferences(inv, name); err != nil {
			return inv, err
		}
	}
	return inv, nil
}

// Resolve references only after all hosts have their default accounts and routes.
func validateWorkerReferences(inv ServerInventory, name string) error {
	s := inv.Servers[name]
	if m := s.Desired.Monitor; m != nil {
		for _, alias := range m.Targets {
			target, exists := inv.Servers[alias]
			if !exists || target.User == "root" {
				return fmt.Errorf("servers.%s.monitor_worker.targets: select existing rootless server aliases", name)
			}
		}
		if m.Notifications.Worker != "" {
			if m.Notifications.Worker != name || s.Desired.Notification == nil {
				return fmt.Errorf("servers.%s.monitor_worker.notifications.worker: select this host's notification worker", name)
			}
			if len(s.Desired.Notification.Routes) > 0 {
				if _, exists := s.Desired.Notification.Routes[m.Notifications.Route]; !exists {
					return fmt.Errorf("servers.%s.monitor_worker.notifications.route: unknown route", name)
				}
			}
		}
	}
	b := s.Desired.Backup
	if b == nil {
		return nil
	}
	seen := map[string]bool{}
	for _, alias := range b.Sources {
		source, ok := inv.Servers[alias]
		if !ok {
			return fmt.Errorf("servers.%s.backup_worker.sources: unknown source %s", name, alias)
		}
		account := serverAccount(source)
		if source.User == "root" || seen[account] || account == serverAccount(s) {
			return fmt.Errorf("servers.%s.backup_worker.sources: sources require distinct rootless SSH accounts", name)
		}
		seen[account] = true
	}
	n := b.Notifications
	if n.Worker != "" {
		target, ok := inv.Servers[n.Worker]
		if !ok || target.Desired == nil || target.Desired.Notification == nil {
			return fmt.Errorf("servers.%s.backup_worker.notifications.worker: referenced worker is absent", name)
		}
		if n.Worker != name {
			return fmt.Errorf("servers.%s.backup_worker.notifications.worker: cross-server notification transport is not supported", name)
		}
		if len(target.Desired.Notification.Routes) > 0 {
			if _, ok := target.Desired.Notification.Routes[n.Route]; !ok {
				return fmt.Errorf("servers.%s.backup_worker.notifications.route: unknown route", name)
			}
		}
		if producer, explicit := target.Desired.Notification.Producers["backup-worker"]; explicit && WorkerEnabled(b.Enabled) && WorkerEnabled(n.Enabled) {
			if !slices.Contains(producer.Routes, n.Route) {
				return fmt.Errorf("servers.%s.backup_worker.notifications.route: not allowed by notification_worker.producers.backup-worker.routes", name)
			}
		}
	}
	return nil
}

func normalizeBackupDeclaration(file string, b *BackupDeclaration) error {
	b.Enabled = cmp.Or(b.Enabled, new(true))
	if b.Freshness == "" {
		switch b.Schedule {
		case "daily":
			b.Freshness = "26h"
		case "weekly":
			b.Freshness = "170h"
		}
	}
	b.Timezone = cmp.Or(b.Timezone, "UTC")
	if b.Storage.Mode == "" {
		b.Storage.Mode = "home"
		if b.Storage.RequireMount != "" {
			b.Storage.Mode = "mount"
		}
	}
	if b.Storage.Mode != "home" && b.Storage.Mode != "mount" {
		return fmt.Errorf("backup_worker.storage.mode: expected home or mount")
	}
	if b.Storage.Mode == "home" && b.Storage.RequireMount != "" {
		return fmt.Errorf("backup_worker.storage: home mode cannot require a mount")
	}
	if b.Storage.Mode == "mount" {
		if b.Storage.Path == "" || !WorkerAbsolutePath(b.Storage.RequireMount) || !WorkerAbsolutePath(b.Storage.Path) {
			return fmt.Errorf("backup_worker.storage: mount mode requires absolute path and require_mount")
		}
		if b.Storage.Path != b.Storage.RequireMount && !strings.HasPrefix(b.Storage.Path, b.Storage.RequireMount+"/") {
			return fmt.Errorf("backup_worker.storage.path: must be inside require_mount")
		}
	}
	if b.Storage.Path != "" && !TargetPath(b.Storage.Path) {
		return fmt.Errorf("backup_worker.storage.path: invalid target path")
	}
	n := b.Notifications
	if n.Worker != "" && n.hasLegacyProvider() {
		return fmt.Errorf("backup_worker.notifications: shared worker and legacy providers are mutually exclusive")
	}
	if n.Route != "" && !desiredToken.MatchString(n.Route) || n.Worker != "" && !ValidInventoryName(n.Worker) {
		return fmt.Errorf("backup_worker.notifications: invalid worker or route name")
	}
	if len(b.RetireSources) > 128 {
		return fmt.Errorf("backup_worker.retire_sources: at most 128 retained dispositions")
	}
	for alias, reason := range b.RetireSources {
		if !ValidInventoryName(alias) || strings.TrimSpace(reason) == "" || len(reason) > 1024 || strings.ContainsAny(reason, "\x00\r\n") {
			return fmt.Errorf("backup_worker.retire_sources: expected source alias and a bounded single-line reason")
		}
		if slices.Contains(b.Sources, alias) {
			return fmt.Errorf("backup_worker.retire_sources: a retired source cannot remain in sources")
		}
	}
	// Reuse schedule, retention, capture, source and timing validation. Runtime
	// path and provider admission remain stricter than this desired declaration.
	c, err := normalizeWorker(BackupWorkerConfig{Sources: b.Sources, Storage: WorkerStorage{Path: b.Storage.Path, RequireMount: b.Storage.RequireMount, MinFreeBytes: b.Storage.MinFreeBytes}, Schedule: b.Schedule, Timezone: b.Timezone, Freshness: b.Freshness, MaxRunTime: b.MaxRunTime, MaxSnapshotBytes: b.MaxSnapshotBytes, Timeouts: b.Timeouts, Retention: b.Retention, Notifications: b.Notifications.WorkerNotifications, Monitoring: b.Monitoring, RestoreChecks: b.RestoreChecks}, true)
	if err != nil {
		return err
	}
	b.Schedule = c.Schedule
	b.Timezone = c.Timezone
	b.Freshness = c.Freshness
	b.MaxRunTime = c.MaxRunTime
	b.MaxSnapshotBytes = c.MaxSnapshotBytes
	b.Timeouts = c.Timeouts
	b.Retention = c.Retention
	b.Notifications.WorkerNotifications = c.Notifications
	b.Storage.MinFreeBytes = c.Storage.MinFreeBytes
	b.RestoreChecks = c.RestoreChecks
	slices.Sort(b.Sources)
	if err = validateWorkerPaths(b.Paths); err != nil {
		return err
	}
	return normalizeArtifacts(file, &b.Artifacts)
}

func normalizeNotification(file string, n *NotificationDeclaration) error {
	if n.Artifacts.Image != "" || n.Artifacts.RelayImage != "" {
		return fmt.Errorf("artifacts: image and relay_image belong to backup_worker; notification-worker uses native helper/provider artifacts")
	}
	n.Enabled = cmp.Or(n.Enabled, new(true))
	if err := normalizeProviders(file, n.Providers); err != nil {
		return err
	}
	if err := normalizeNotificationRoutes(n); err != nil {
		return err
	}
	if err := normalizeCommandBindings(&n.Commands, n.Providers); err != nil {
		return err
	}
	if err := normalizeStatusLEDs(file, &n.StatusLEDs); err != nil {
		return err
	}
	if err := normalizeCommandPermissions(n.Commands.Permissions); err != nil {
		return err
	}
	if err := validateWorkerPaths(n.Paths); err != nil {
		return err
	}
	return normalizeArtifacts(file, &n.Artifacts)
}

func normalizeProviders(file string, providers ProviderDeclarations) error {
	for name, p := range providers {
		if name == "telegram" && (p.AccountFile != "" || p.RecipientFile != "" || p.AccountInput != "" || p.RecipientInput != "" || p.Socket != "" || p.Data != "" || p.Executable != "") {
			return fmt.Errorf("providers.telegram: Signal fields are not allowed")
		}
		if name == "signal" && (p.TokenFile != "" || p.ChatIDFile != "" || p.TokenInput != "" || p.ChatIDInput != "" || p.BotName != "") {
			return fmt.Errorf("providers.signal: Telegram fields are not allowed")
		}
		if err := validateDesiredPaths(reflect.ValueOf(p), "providers."+name); err != nil {
			return err
		}
		for _, v := range []string{p.Data, p.Executable} {
			if v != "" && !TargetPath(v) {
				return fmt.Errorf("providers.%s: invalid target path", name)
			}
		}
		if (p.Executable == "") != (p.ExecutableSHA256 == "") || p.ExecutableSHA256 != "" && !digestString(p.ExecutableSHA256) {
			return fmt.Errorf("providers.%s.executable requires exact executable_sha256", name)
		}
		for _, pair := range [][2]*string{{&p.TokenFile, &p.TokenInput}, {&p.ChatIDFile, &p.ChatIDInput}, {&p.AccountFile, &p.AccountInput}, {&p.RecipientFile, &p.RecipientInput}} {
			if *pair[0] != "" && *pair[1] != "" {
				return fmt.Errorf("providers.%s: target reference and operator-local input are mutually exclusive", name)
			}
			if *pair[1] != "" {
				v, err := localInventoryPath(file, *pair[1])
				if err != nil {
					return err
				}
				*pair[1] = v
			}
		}
		providers[name] = p
	}
	return nil
}

func normalizeNotificationRoutes(n *NotificationDeclaration) error {
	if len(n.Providers) == 1 && len(n.Routes) == 0 {
		for name := range n.Providers {
			n.Routes = map[string]NotificationRoute{"alerts": {Primary: name}}
		}
	}
	if len(n.Routes) > 128 || len(n.Producers) > 128 {
		return fmt.Errorf("at most 128 routes and producers are supported")
	}
	for name, r := range n.Routes {
		_, primary := n.Providers[r.Primary]
		_, fallback := n.Providers[r.Fallback]
		if !desiredToken.MatchString(name) || !primary || r.Fallback != "" && (!fallback || r.Fallback == r.Primary) {
			return fmt.Errorf("routes.%s: primary/fallback must name distinct configured providers", name)
		}
	}
	l := &n.Limits
	l.MaxMessages = cmp.Or(l.MaxMessages, 10000)
	l.MaxPayloadBytes = cmp.Or(l.MaxPayloadBytes, 64<<20)
	l.MaxDatabaseBytes = cmp.Or(l.MaxDatabaseBytes, 512<<20)
	l.MinFreeBytes = cmp.Or(l.MinFreeBytes, 128<<20)
	l.ReceiptAuditDays = cmp.Or(l.ReceiptAuditDays, 90)
	if l.MaxMessages < 1 || l.MaxMessages > 10000 || l.MaxPayloadBytes < 1024 || l.MaxPayloadBytes > 64<<20 || l.MaxDatabaseBytes < 1<<20 || l.MinFreeBytes < 0 || l.ReceiptAuditDays < 90 || l.ReceiptAuditDays > 3650 {
		return fmt.Errorf("limits: invalid storage or audit limits")
	}
	for name, p := range n.Producers {
		if !ValidInventoryName(name) {
			return fmt.Errorf("producers: invalid name")
		}
		p.Required = cmp.Or(p.Required, new(true))
		p.MaxSilenceSeconds = cmp.Or(p.MaxSilenceSeconds, 120)
		p.MaxEvidenceSeconds = cmp.Or(p.MaxEvidenceSeconds, 7200)
		p.MaxMessages = cmp.Or(p.MaxMessages, 1000)
		if len(p.Routes) == 0 && n.Routes["alerts"].Primary != "" {
			p.Routes = []string{"alerts"}
		}
		if p.MaxSilenceSeconds < 10 || p.MaxSilenceSeconds > 86400 || p.MaxEvidenceSeconds < 1 || p.MaxEvidenceSeconds > 31*86400 || p.MaxMessages < 1 || p.MaxMessages > 10000 {
			return fmt.Errorf("producers.%s: invalid liveness or quota", name)
		}
		if p.InteractiveContext != (len(p.ContextKinds) > 0) || len(p.ContextKinds) > 16 {
			return fmt.Errorf("producers.%s: context kinds require interactive_context", name)
		}
		seen := map[string]bool{}
		for _, r := range p.Routes {
			if _, ok := n.Routes[r]; !ok || seen[r] {
				return fmt.Errorf("producers.%s.routes: unknown or duplicate route", name)
			}
			seen[r] = true
		}
		if !sortDistinctTokens(p.ContextKinds) {
			return fmt.Errorf("producers.%s.context_kinds: invalid or duplicate kind", name)
		}
		slices.Sort(p.Routes)
		n.Producers[name] = p
	}
	return nil
}

func normalizeCommandBindings(commands *CommandDeclaration, providers ProviderDeclarations) error {
	commands.Mode = cmp.Or(commands.Mode, "read")
	if commands.Mode != "read" && commands.Mode != "mutation" {
		return fmt.Errorf("commands.mode: expected read or mutation")
	}
	for name, c := range commands.Conversations {
		if !desiredToken.MatchString(name) || !desiredToken.MatchString(c.Account) || c.NativeID == "" {
			return fmt.Errorf("commands.conversations.%s: account and native_id required", name)
		}
		if _, ok := providers[c.Provider]; !ok {
			return fmt.Errorf("commands.conversations.%s: unknown provider", name)
		}
	}
	if commands.Enabled {
		accounts := map[string]string{}
		for _, conversation := range commands.Conversations {
			if old := accounts[conversation.Provider]; old != "" && old != conversation.Account {
				return fmt.Errorf("commands.conversations: one account per provider is supported")
			}
			accounts[conversation.Provider] = conversation.Account
		}
		for name, account := range accounts {
			p := providers[name]
			if p.Account != "" && p.Account != account {
				return fmt.Errorf("providers.%s.account differs from command conversations", name)
			}
			p.Account = account
			providers[name] = p
		}
	}
	for name, p := range providers {
		if p.Conversation == "" {
			continue
		}
		conversation, ok := commands.Conversations[p.Conversation]
		if !commands.Enabled || !ok || conversation.Provider != name || conversation.Account != p.Account {
			return fmt.Errorf("providers.%s.conversation requires a matching enabled command conversation", name)
		}
		if name == "telegram" && (p.ChatIDFile != "" || p.ChatIDInput != "") || name == "signal" && (p.RecipientFile != "" || p.RecipientInput != "") {
			return fmt.Errorf("providers.%s.conversation excludes fixed recipient references", name)
		}
	}
	for alias, producer := range commands.Workers {
		if !desiredToken.MatchString(alias) || !ValidInventoryName(producer) {
			return fmt.Errorf("commands.workers: invalid alias or producer")
		}
	}
	for _, p := range commands.Permissions {
		if p.Actor == "" || len(p.Permissions) == 0 {
			return fmt.Errorf("commands.permissions: actor and permissions required")
		}
		if _, ok := commands.Conversations[p.Conversation]; !ok {
			return fmt.Errorf("commands.permissions: unknown conversation")
		}
		if _, ok := commands.Workers[p.Worker]; !ok {
			return fmt.Errorf("commands.permissions: unknown worker alias")
		}
	}
	return nil
}

func normalizeStatusLEDs(file string, leds *LEDDeclaration) error {
	leds.Daemon.Mode = cmp.Or(leds.Daemon.Mode, "managed")
	if leds.Daemon.Mode != "managed" && leds.Daemon.Mode != "existing" {
		return fmt.Errorf("status_leds.daemon.mode: expected managed or existing")
	}
	if leds.Socket != "" && !TargetPath(leds.Socket) {
		return fmt.Errorf("status_leds.socket: invalid target path")
	}
	if leds.Enabled && leds.Daemon.Mode == "existing" && leds.Socket == "" {
		return fmt.Errorf("status_leds.socket: required for existing daemon")
	}
	daemon := &leds.Daemon
	if daemon.Device != "" && (!desiredLEDDevice.MatchString(daemon.Device) || daemon.Mode == "existing") {
		return fmt.Errorf("status_leds.daemon.device: select a discovered device in managed mode")
	}
	if daemon.Mode == "existing" && (daemon.Artifact != "" || daemon.SHA256 != "") {
		return fmt.Errorf("status_leds.daemon: existing mode does not install an artifact")
	}
	if (daemon.Artifact == "") != (daemon.SHA256 == "") || daemon.SHA256 != "" && !digestString(daemon.SHA256) {
		return fmt.Errorf("status_leds.daemon.artifact requires exact sha256")
	}
	if daemon.Artifact != "" {
		var err error
		daemon.Artifact, err = localInventoryPath(file, daemon.Artifact)
		if err != nil {
			return err
		}
	}
	for name, b := range leds.Bindings {
		if !ValidInventoryName(name) || !ValidInventoryName(b.Producer) || len(b.Subjects) == 0 || (b.LED != "green" && b.LED != "power") || b.LED == "power" && !leds.PowerLED {
			return fmt.Errorf("status_leds.bindings.%s: invalid producer, subjects or LED (power requires power_led)", name)
		}
		for _, s := range b.Subjects {
			if !(s == "*" && len(b.Subjects) == 1) && !desiredToken.MatchString(s) {
				return fmt.Errorf("status_leds.bindings.%s: invalid subject", name)
			}
		}
	}
	bands := map[string][2]int{"baseline": {0, 9}, "ok": {10, 39}, "paused": {40, 59}, "warning": {60, 79}, "unknown": {80, 89}, "critical": {90, 100}}
	for name, b := range leds.Bindings {
		if len(b.Subjects) > 128 {
			return fmt.Errorf("status_leds.bindings.%s: too many subjects", name)
		}
		seen := map[string]bool{}
		for _, subject := range b.Subjects {
			if seen[subject] {
				return fmt.Errorf("status_leds.bindings.%s: duplicate subject", name)
			}
			seen[subject] = true
		}
		for condition, style := range b.Styles {
			band, ok := bands[condition]
			if !ok || !desiredLEDPattern.MatchString(style.Pattern) || style.Priority < band[0] || style.Priority > band[1] {
				return fmt.Errorf("status_leds.bindings.%s.styles: invalid condition, pattern or priority band", name)
			}
		}
	}
	if len(leds.Bindings) > 32 {
		return fmt.Errorf("status_leds.bindings: at most 32 mappings")
	}
	return nil
}

func normalizeCommandPermissions(permissions []PermissionDeclaration) error {
	for _, p := range permissions {
		hasSubjects := len(p.Scope.Subjects) > 0
		if p.Scope.WholeWorker == hasSubjects || len(p.Scope.Subjects) > 128 {
			return fmt.Errorf("commands.permissions: explicit whole_worker or subject scope required")
		}
		if !sortDistinctTokens(p.Scope.Subjects) {
			return fmt.Errorf("commands.permissions.scope: invalid or duplicate subject")
		}
		if !sortDistinctTokens(p.Permissions) {
			return fmt.Errorf("commands.permissions: invalid or duplicate permission")
		}
	}
	return nil
}

func sortDistinctTokens(values []string) bool {
	slices.Sort(values)
	for i, v := range values {
		if !desiredToken.MatchString(v) || i > 0 && v == values[i-1] {
			return false
		}
	}
	return true
}
