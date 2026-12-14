package backup

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/dryaf/deploy/internal/backup/protocol"
	deploysource "github.com/dryaf/deploy/internal/backup/source"
	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/process"
	"github.com/dryaf/deploy/internal/safefs"
	"github.com/dryaf/deploy/internal/transport"
	"github.com/dryaf/deploy/internal/ui"
	"golang.org/x/crypto/ssh"
	"golang.org/x/sys/unix"
)

// Only send the selected administrator's endpoint. SSH credentials and trust
// files stay on the operator host.
type rotationEndpoint struct {
	Host string `json:"host"`
	User string `json:"user"`
	Port int    `json:"port"`
}

func (e *rotationEndpoint) matches(s deploysource.WorkerSource) bool {
	return e != nil && e.Host == s.Host && e.User == s.User && e.Port == s.Port
}

type workerLifecycleRequest struct {
	RemovalTargets []SetupSourceTarget                   `json:"removal_targets,omitempty"`
	Endpoint       *rotationEndpoint                     `json:"endpoint,omitempty"`
	DesiredHash    string                                `json:"desired_hash,omitempty"`
	Operation      string                                `json:"operation"`
	Source         string                                `json:"source,omitempty"`
	Results        []deploysource.SourceEnrollmentResult `json:"results,omitempty"`
}

type workerLifecycleJournal struct {
	NotificationOwner *backupNotificationOwner  `json:"notification_owner,omitempty"`
	Schema            int                       `json:"schema"`
	Operation         string                    `json:"operation"`
	Stage             string                    `json:"stage"`
	Installation      WorkerInstallation        `json:"installation"`
	Source            deploysource.WorkerSource `json:"source"`
	Previous          string                    `json:"previous"`
	PublicKey         string                    `json:"public_key"`
	EnabledUnits      []string                  `json:"enabled_units"`
}

func lifecycleRemote(server config.ServerConfig, request workerLifecycleRequest) (workerLifecycleJournal, error) {
	var result workerLifecycleJournal
	body, _ := json.Marshal(request)
	cmd := workerAdminCommand(server, []string{"__lifecycle"})
	cmd.Stdin = strings.NewReader(string(body))
	out, err := process.LimitedOutput(cmd, 5*time.Minute, safefs.MaxRecordBytes)
	if err != nil {
		return result, err
	}
	err = safefs.DecodeJSON(out, &result, safefs.MaxRecordBytes)
	return result, err
}

func lifecycleWorkerCLI(operation string, args []string) error {
	flags := flag.NewFlagSet("backup-worker "+operation, flag.ContinueOnError)
	source := flags.String("source", "", "Configured source alias for rotation")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 || operation == "rotate-key" && *source == "" {
		return fmt.Errorf("select a worker; rotate-key also requires --source")
	}
	inventory, err := config.ReadInventory(ui.InventoryPath(""))
	if err != nil {
		return err
	}
	worker, ok := inventory.Servers[flags.Arg(0)]
	if !ok || worker.BackupWorker == nil && (worker.Desired == nil || worker.Desired.Backup == nil) {
		return fmt.Errorf("unknown backup worker")
	}
	prepare := workerLifecycleRequest{Operation: operation + "-prepare", Source: *source}
	if operation == "rotate-key" {
		admin, exists := inventory.Servers[*source]
		if !exists {
			return fmt.Errorf("unknown source administrator alias")
		}
		prepare.Endpoint = &rotationEndpoint{Host: admin.Host, User: admin.User, Port: config.ServerEnvironment(admin).Port}
	} else {
		prepare.RemovalTargets = removalTargets(removalSources(worker, inventory.Servers))
	}
	if ui.DryRun {
		fmt.Printf("[DRY] %s worker %s; archives retained; no SSH or mutation.\n", operation, flags.Arg(0))
		return nil
	}
	journal, err := lifecycleRemote(worker, prepare)
	if err != nil {
		if operation == "rotate-key" {
			return fmt.Errorf("could not confirm rotation preparation; check worker helper compatibility, pending setup, backup timer state and the installed source host, user and SSH port: %w", err)
		}
		return err
	}
	if journal.Stage == "complete" && operation == "uninstall" {
		return nil
	}
	if operation == "uninstall" {
		if err = checkRemovalTargets(journal.Installation, prepare.RemovalTargets); err != nil {
			return err
		}
	}
	sources := journal.Installation.Sources
	if operation == "rotate-key" {
		if journal.Operation != operation || journal.Stage != "prepared" || journal.Source.Alias != *source || !prepare.Endpoint.matches(journal.Source) {
			return fmt.Errorf("prepared rotation differs from requested source")
		}
		if _, err = rotationFingerprint(journal); err != nil {
			return err
		}
		sources = []deploysource.WorkerSource{journal.Source}
	}
	var results []deploysource.SourceEnrollmentResult
	for _, src := range sources {
		admin, exists := inventory.Servers[src.Alias]
		if !exists || admin.Host != src.Host || admin.User != src.User {
			return fmt.Errorf("source administrator inventory changed; reconcile before lifecycle mutation")
		}
		request := deploysource.SourceEnrollmentRequest{Schema: 1, Operation: "revoke", WorkerID: journal.Installation.WorkerID, SourceID: src.SourceID}
		if operation == "rotate-key" {
			request.Operation = "rotate"
			request.PublicKey = journal.PublicKey
			request.Previous = journal.Previous
		}
		body, _ := json.Marshal(request)
		cmd := transport.WorkerAdminShell(admin, `exec "$HOME/.local/lib/deploy/backup-source/deploy" __source_admin`)
		cmd.Stdin = strings.NewReader(string(body))
		out, e := process.LimitedOutput(cmd, 2*time.Minute, protocol.MaxBackupHeader)
		if e != nil {
			return e
		}
		var result deploysource.SourceEnrollmentResult
		if e = protocol.StrictBackupJSON(out, &result); e != nil || result.SourceID != src.SourceID || result.WorkerID != journal.Installation.WorkerID {
			return fmt.Errorf("source lifecycle acknowledgement mismatch")
		}
		results = append(results, result)
	}
	_, err = lifecycleRemote(worker, workerLifecycleRequest{Operation: operation + "-finish", Source: *source, Results: results})
	return err
}

func privateKeyPublic(dir *safefs.Directory, name string) ([]byte, string, error) {
	body, err := safefs.ReadFile(dir, name, 8192)
	if err != nil {
		return nil, "", err
	}
	key, err := ssh.ParsePrivateKey(body)
	if err != nil || key.PublicKey().Type() != ssh.KeyAlgoED25519 {
		return nil, "", fmt.Errorf("invalid owned private key")
	}
	return body, string(ssh.MarshalAuthorizedKey(key.PublicKey())), nil
}

// OpenSSH reads the adjacent .pub file before loading a private identity. Keep
// that cache aligned with the journaled rotation, including retries after the
// private key was replaced but before source qualification completed.
func rotatePublicKey(keys *safefs.Directory, name, previous, public string) error {
	next, _, _, _, err := ssh.ParseAuthorizedKey([]byte(public))
	if err != nil {
		return err
	}
	old, err := safefs.ReadFile(keys, name+".pub", 8192)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err == nil {
		key, _, _, _, e := ssh.ParseAuthorizedKey(old)
		if e != nil || (ssh.FingerprintSHA256(key) != previous && ssh.FingerprintSHA256(key) != ssh.FingerprintSHA256(next)) {
			return fmt.Errorf("worker public key changed outside rotation")
		}
	}
	return safefs.ReplaceFile(keys, name+".pub", old, ssh.MarshalAuthorizedKey(next), 0600)
}

func runWorkerLifecycle() error {
	var request workerLifecycleRequest
	if err := safefs.ReadJSON(os.Stdin, &request, protocol.MaxBackupHeader); err != nil {
		return err
	}
	home, err := deploysource.TrustedSourceHome()
	if err != nil {
		return err
	}
	return workerLifecycle(home, request)
}

func workerLifecycle(home string, request workerLifecycleRequest) error {
	return workerLifecycleUsing(home, request, deploysource.QualifyRestrictedSource)
}

func workerLifecycleUsing(home string, request workerLifecycleRequest, qualify func(deploysource.WorkerSource, config.WorkerTimeouts) error) error {
	operation, stage, ok := strings.Cut(request.Operation, "-")
	if operation == "rotate" {
		operation = "rotate-key"
		stage = strings.TrimPrefix(request.Operation, "rotate-key-")
	}
	if !ok || (operation != "rotate-key" && operation != "uninstall") || (stage != "prepare" && stage != "finish") {
		return fmt.Errorf("unsupported lifecycle operation")
	}
	root, err := safefs.Open(home)
	if err != nil {
		return err
	}
	defer root.Close()
	coordinator, err := root.Lock(".local/state/deploy/locks/backup-worker-setup.lock", true, false)
	if err != nil {
		return err
	}
	defer coordinator.Close()
	dir, err := root.Sub(".local/state/deploy/backup-worker")
	if err != nil {
		return err
	}
	defer dir.Close()
	var setup WorkerSetupJournal
	if err = dir.ReadJSON("setup.json", &setup); err != nil {
		return err
	}
	if setup.SourceExpansion != nil || setup.SourceRetirement != nil || setup.NotificationScope != nil {
		return fmt.Errorf("finish the retained source expansion before changing source access or uninstalling")
	}
	if request.DesiredHash != "" {
		if !safefs.DigestPattern.MatchString(request.DesiredHash) {
			return fmt.Errorf("invalid declared removal pin")
		}
		desired := ""
		if setup.Declaration != nil {
			desired = setup.Declaration.DesiredHash
		}
		if setup.Activity != nil && setup.Activity.Setup == setup.RequestHash {
			if setup.Activity.validate() != nil || !setup.Activity.Complete {
				return fmt.Errorf("finish backup activity before removal")
			}
			desired = setup.Activity.DesiredHash
		}
		if operation != "uninstall" || setup.Declaration == nil || desired != request.DesiredHash || setup.Declaration.Home != home || setup.Declaration.UID != os.Getuid() || setup.Updating || setup.RecoveryNeeded || (setup.Stage != "complete" && setup.Stage != "uninstalled") {
			return fmt.Errorf("uninstall requires the unchanged completed declaration")
		}
	}
	var journal workerLifecycleJournal
	readErr := dir.ReadJSON("lifecycle.json", &journal)
	if readErr != nil && !os.IsNotExist(readErr) {
		return readErr
	}
	if readErr == nil && journal.Stage != "complete" && (journal.Operation != operation || operation == "rotate-key" && journal.Source.Alias != request.Source) {
		return fmt.Errorf("another lifecycle operation requires completion")
	}
	starting := stage == "prepare" && (os.IsNotExist(readErr) || journal.Stage == "complete" && (operation == "rotate-key" || journal.Operation != operation))
	if starting {
		if operation == "rotate-key" && (setup.Stage != "complete" || !setup.StateInitialized || setup.Updating || setup.RecoveryNeeded) {
			return fmt.Errorf("finish backup setup or recovery before rotating a source key")
		}
		if setup.Activity != nil {
			observed, e := inspectSetupLocked(context.Background(), root, home)
			if e != nil {
				return e
			}
			if observed.Stage != "complete" || !setup.Activity.Complete || setup.Activity.Disabled && operation != "uninstall" {
				return fmt.Errorf("finish or re-enable backup activity before this lifecycle")
			}
		}
		c, e := loadInstalledWorker(home)
		if e != nil {
			return e
		}
		if e = requireSettledDeclaredActivation(home); e != nil {
			return e
		}
		ownerState, e := openInstalledBackupState(home, false)
		if e != nil {
			return e
		}
		owner, e := currentSharedBackupOwner(ownerState)
		ownerState.Close()
		if e != nil {
			return e
		}
		if owner != nil && (owner.Binding.Producer.ID != c.WorkerID || owner.Binding.Archive != c.ArchiveID) {
			return fmt.Errorf("lifecycle configuration differs from shared notification owner")
		}
		if request.DesiredHash != "" && operation == "uninstall" && (owner != nil || c.Policy.Notifications.Mode == "shared") {
			return fmt.Errorf("shared backup removal requires producer retirement through the domain workflow before removing services")
		}
		journal = workerLifecycleJournal{Schema: 1, Operation: operation, Stage: "preparing", Installation: c, NotificationOwner: owner}
		if owner != nil {
			journal.Schema = 2
		}
		if operation == "rotate-key" {
			for _, src := range c.Sources {
				if src.Alias == request.Source {
					journal.Source = src
				}
			}
			if journal.Source.Alias == "" {
				return fmt.Errorf("unknown source alias")
			}
			keys, e := safefs.Open(filepath.Dir(journal.Source.KeyFile))
			if e != nil {
				return e
			}
			_, public, e := privateKeyPublic(keys, filepath.Base(journal.Source.KeyFile))
			keys.Close()
			if e != nil {
				return e
			}
			key, _, _, _, e := ssh.ParseAuthorizedKey([]byte(public))
			if e != nil {
				return e
			}
			journal.Previous = ssh.FingerprintSHA256(key)
			if err := verifySetupSourceKeys(root, setup); err != nil {
				return err
			}
			if pin := setup.SourceEnrollments[request.Source].Fingerprint; pin != "" && pin != journal.Previous {
				return fmt.Errorf("worker key differs from retained enrollment")
			}
		}
	}
	// Check both a new preparation and a retry against the worker's pinned
	// endpoint while holding the setup lease, before journaling or suspension.
	if operation == "rotate-key" && stage == "prepare" && !request.Endpoint.matches(journal.Source) {
		return fmt.Errorf("source administrator inventory changed; reconcile before rotating a source key")
	}
	if operation == "uninstall" && stage == "prepare" && journal.Stage != "complete" {
		if err = checkRemovalTargets(journal.Installation, request.RemovalTargets); err != nil {
			return err
		}
	}
	if ((journal.Schema != 1 || journal.NotificationOwner != nil) && (journal.Schema != 2 || journal.NotificationOwner == nil)) || journal.Operation != operation {
		return fmt.Errorf("lifecycle journal does not match request")
	}
	if journal.Stage == "complete" {
		return json.NewEncoder(os.Stdout).Encode(journal)
	}
	if request.DesiredHash != "" && operation == "uninstall" && (journal.NotificationOwner != nil || journal.Installation.Policy.Notifications.Mode == "shared") {
		return fmt.Errorf("shared backup removal requires producer retirement through the domain workflow")
	}
	state, err := openInstalledBackupState(home, false)
	if err != nil {
		return err
	}
	defer state.Close()
	owner, err := currentSharedBackupOwner(state)
	if err != nil {
		return err
	}
	if (owner == nil) != (journal.NotificationOwner == nil) || owner != nil && *owner != *journal.NotificationOwner {
		return fmt.Errorf("notification ownership changed during worker lifecycle")
	}
	if starting {
		if operation == "rotate-key" {
			if err = rotationQualification(state, setup, journal, false); err != nil {
				return err
			}
			journal.EnabledUnits, err = rotationTimerUnits()
			if err != nil {
				return err
			}
		} else {
			journal.EnabledUnits = enabledWorkerUnitsFor(journal.NotificationOwner != nil)
			if err = dir.WriteJSON("lifecycle.json", journal, !os.IsNotExist(readErr)); err != nil {
				return err
			}
		}
	}
	if operation == "rotate-key" {
		if journal.Stage != "prepared" && (stage != "prepare" || journal.Stage != "preparing") {
			return fmt.Errorf("lifecycle preparation is incomplete")
		}
		if err = prepareRotationKey(dir, &journal, !os.IsNotExist(readErr)); err != nil {
			return err
		}
	}
	if err = state.put("mode", "maintenance"); err != nil {
		return err
	}
	if operation == "uninstall" {
		// A retry may follow removal of the already-disabled supervisor unit.
		layout, _, e := installedBackupPaths(root)
		if e != nil {
			return e
		}
		if _, e := readBackupOwnedFile(root, layout.OwnedPath(filepath.Join(layout.UnitDirectory, recoveryTimer)), 8<<20); e == nil {
			if _, err = process.LimitedOutput(exec.Command("systemctl", "--user", "disable", "--now", recoveryTimer), 15*time.Second, 4096); err != nil {
				return err
			}
		} else if !os.IsNotExist(e) {
			return e
		}
		if err = stopWorkerUnitsFor(journal.NotificationOwner != nil); err != nil {
			return err
		}
	} else {
		if _, err = process.LimitedOutput(exec.Command("systemctl", "--user", "stop", "deploy-backup.timer", "deploy-backup.service"), 2*time.Minute, 4096); err != nil {
			return err
		}
	}
	if stage == "prepare" {
		journal.Stage = "prepared"
		if err = dir.WriteJSON("lifecycle.json", journal, true); err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(journal)
	}
	if journal.Stage != "prepared" {
		return fmt.Errorf("lifecycle preparation is incomplete")
	}
	if operation == "rotate-key" {
		fingerprint, e := rotationFingerprint(journal)
		if e != nil {
			return e
		}
		if len(request.Results) != 1 || request.Results[0].SourceID != journal.Source.SourceID || request.Results[0].WorkerID != journal.Installation.WorkerID || request.Results[0].Fingerprint != fingerprint {
			return fmt.Errorf("rotation acknowledgement differs from prepared key")
		}
		keys, e := safefs.Open(filepath.Dir(journal.Source.KeyFile))
		if e != nil {
			return e
		}
		defer keys.Close()
		name := filepath.Base(journal.Source.KeyFile)
		current, currentPublic, e := privateKeyPublic(keys, name)
		if e != nil {
			return e
		}
		currentKey, _, _, _, e := ssh.ParseAuthorizedKey([]byte(currentPublic))
		if e != nil {
			return e
		}
		currentFingerprint := ssh.FingerprintSHA256(currentKey)
		if currentFingerprint != fingerprint {
			if currentFingerprint != journal.Previous {
				return fmt.Errorf("worker key changed outside rotation")
			}
			next, public, e := privateKeyPublic(keys, name+".next")
			if e != nil || public != journal.PublicKey {
				return fmt.Errorf("prepared private key unavailable")
			}
			if e = safefs.ReplaceFile(keys, name, current, next, 0600); e != nil {
				return e
			}
		}
		if err = rotatePublicKey(keys, name, journal.Previous, journal.PublicKey); err != nil {
			return err
		}
		if err = qualify(journal.Source, journal.Installation.Policy.Timeouts); err != nil {
			return err
		}
		if err = unix.Unlinkat(int(keys.File().Fd()), name+".next", 0); err != nil && err != unix.ENOENT {
			return err
		}
		if err = keys.File().Sync(); err != nil {
			return err
		}
		var setup WorkerSetupJournal
		if err = dir.ReadJSON("setup.json", &setup); err != nil {
			return err
		}
		if setup.SourceEnrollments == nil {
			return fmt.Errorf("setup source enrollment history is missing")
		}
		setup.SourceEnrollments[journal.Source.Alias] = request.Results[0]
		if setup.Declaration != nil {
			if setup.SourceKeys == nil {
				setup.SourceKeys = map[string]string{}
			}
			setup.SourceKeys[journal.Source.Alias] = fingerprint
		}
		if setup.OwnedFiles == nil {
			setup.OwnedFiles = map[string]string{}
		}
		layout, e := declarationPaths(home, setup.Declaration)
		if e != nil {
			return e
		}
		if journal.Source.KeyFile != filepath.Join(layout.Keys(), journal.Source.Alias+".key") {
			return fmt.Errorf("rotated key differs from the installed source path")
		}
		relative := layout.OwnedPath(journal.Source.KeyFile)
		keyBytes, e := safefs.ReadFile(keys, name, 8192)
		if e != nil {
			return e
		}
		setup.OwnedFiles[relative] = sharedSetupDigest(keyBytes)
		publicBytes, e := safefs.ReadFile(keys, name+".pub", 8192)
		if e != nil {
			return e
		}
		setup.OwnedFiles[relative+".pub"] = sharedSetupDigest(publicBytes)
		if err = dir.WriteJSON("setup.json", setup, true); err != nil {
			return err
		}
		if err = rotationQualification(state, setup, journal, true); err != nil {
			return err
		}
		if err = state.put("mode", "writer"); err != nil {
			return err
		}
		for _, unit := range journal.EnabledUnits {
			if unit == "deploy-backup.timer" {
				if _, err = process.LimitedOutput(exec.Command("systemctl", "--user", "start", unit), 10*time.Second, 4096); err != nil {
					return err
				}
			}
		}
	} else {
		for _, source := range journal.Installation.Sources {
			found := false
			for _, result := range request.Results {
				found = found || result.SourceID == source.SourceID && result.WorkerID == journal.Installation.WorkerID && result.Fingerprint == ""
			}
			if !found {
				return fmt.Errorf("source revocation acknowledgement missing")
			}
		}
		var setup WorkerSetupJournal
		if err = dir.ReadJSON("setup.json", &setup); err != nil {
			return err
		}
		// Validate the complete ownership set before deleting anything. Interrupted
		// removals may be absent, but a changed or foreign file is always preserved.
		for name, hash := range setup.OwnedFiles {
			body, e := readBackupOwnedFile(root, name, 8<<20)
			if os.IsNotExist(e) {
				continue
			}
			if e != nil || fmt.Sprintf("%x", sha256.Sum256(body)) != hash {
				return fmt.Errorf("uninstall found changed owned file: %s", name)
			}
		}
		for _, unit := range journal.EnabledUnits {
			if _, err = process.LimitedOutput(exec.Command("systemctl", "--user", "disable", unit), 10*time.Second, 4096); err != nil {
				return err
			}
		}
		for name := range setup.OwnedFiles {
			parent, e := openBackupOwnedParent(root, name)
			if e != nil {
				return e
			}
			e = unix.Unlinkat(int(parent.File().Fd()), filepath.Base(name), 0)
			if e == nil {
				e = parent.File().Sync()
			}
			parent.Close()
			if e != nil && e != unix.ENOENT {
				return e
			}
		}
		setup.Stage = "uninstalled"
		if err = dir.WriteJSON("setup.json", setup, true); err != nil {
			return err
		}
		if _, err = process.LimitedOutput(exec.Command("systemctl", "--user", "daemon-reload"), 10*time.Second, 4096); err != nil {
			return err
		}
		if err = state.put("mode", "read"); err != nil {
			return err
		}
		if err = state.put("installation", "uninstalled-archive-retained"); err != nil {
			return err
		}
	}
	journal.Stage = "complete"
	if err = dir.WriteJSON("lifecycle.json", journal, true); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(journal)
}
