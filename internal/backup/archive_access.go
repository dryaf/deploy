package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/dryaf/deploy/internal/backup/protocol"
	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/process"
	"github.com/dryaf/deploy/internal/safefs"
	"github.com/dryaf/deploy/internal/transport"
	"golang.org/x/sys/unix"
)

const archiveWireMagic = "DPLAR001"

type archiveExportHeader struct {
	Protocol int    `json:"protocol"`
	Role     string `json:"role"`
	Nonce    string `json:"nonce"`
	Receipt  []byte `json:"receipt"`
}

func (a *backupArchive) export(receipt SnapshotReceipt, nonce string, w io.Writer) error {
	if !safefs.ValidID(nonce, "n") {
		return fmt.Errorf("invalid archive request nonce")
	}
	dir, lock, err := a.openBundle(receipt)
	if err != nil {
		return err
	}
	defer dir.Close()
	defer lock.Close()
	if err = a.downloadVerificationSafe(receipt); err != nil {
		return err
	}
	file, err := dir.Open("database.db", unix.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer file.Close()
	rf, err := dir.Open("receipt.json", unix.O_RDONLY, 0)
	if err != nil {
		return err
	}
	raw, err := io.ReadAll(io.LimitReader(rf, protocol.MaxBackupHeader+1))
	rf.Close()
	if err != nil {
		return err
	}
	data, err := json.Marshal(archiveExportHeader{1, "archive-export", nonce, raw})
	if err != nil {
		return err
	}
	if _, err = io.WriteString(w, archiveWireMagic); err != nil {
		return err
	}
	if err = protocol.WriteBackupFrame(w, data); err != nil {
		return err
	}
	hash := sha256.New()
	if _, err = io.CopyN(io.MultiWriter(w, hash), file, receipt.Header.Size); err != nil {
		return err
	}
	digest := fmt.Sprintf("%x", hash.Sum(nil))
	if digest != receipt.Header.SHA256 {
		return fmt.Errorf("stored snapshot checksum mismatch")
	}
	footer, _ := json.Marshal(protocol.SnapshotFooter{Complete: true, HeaderSHA256: fmt.Sprintf("%x", sha256.Sum256(data)), SHA256: digest})
	return protocol.WriteBackupFrame(w, footer)
}

func readArchiveTransferHeader(r io.Reader, nonce string) (SnapshotReceipt, []byte, []byte, error) {
	var receipt SnapshotReceipt
	magic := make([]byte, len(archiveWireMagic))
	if _, err := io.ReadFull(r, magic); err != nil {
		return receipt, nil, nil, err
	}
	if string(magic) != archiveWireMagic {
		return receipt, nil, nil, fmt.Errorf("invalid archive protocol magic")
	}
	data, err := protocol.ReadBackupFrame(r)
	if err != nil {
		return receipt, nil, nil, err
	}
	var h archiveExportHeader
	if err = protocol.StrictBackupJSON(data, &h); err != nil {
		return receipt, nil, nil, err
	}
	if h.Protocol != 1 || h.Role != "archive-export" || h.Nonce != nonce {
		return receipt, nil, nil, fmt.Errorf("archive response identity mismatch")
	}
	if err = protocol.StrictBackupJSON(h.Receipt, &receipt); err != nil {
		return receipt, nil, nil, err
	}
	if err = validateReceipt(receipt, receipt.ArchiveID); err != nil {
		return receipt, nil, nil, err
	}
	return receipt, h.Receipt, data, nil
}

func readArchiveTransferBody(r io.Reader, w io.Writer, receipt SnapshotReceipt, header []byte) error {
	hash := sha256.New()
	if _, err := io.CopyN(io.MultiWriter(w, hash), r, receipt.Header.Size); err != nil {
		return err
	}
	digest := fmt.Sprintf("%x", hash.Sum(nil))
	if digest != receipt.Header.SHA256 {
		return fmt.Errorf("archive transfer checksum mismatch")
	}
	data, err := protocol.ReadBackupFrame(r)
	if err != nil {
		return err
	}
	var footer protocol.SnapshotFooter
	if err = protocol.StrictBackupJSON(data, &footer); err != nil {
		return err
	}
	if !footer.Complete || footer.SHA256 != digest || footer.HeaderSHA256 != fmt.Sprintf("%x", sha256.Sum256(header)) {
		return fmt.Errorf("incomplete archive transfer")
	}
	var trailing [1]byte
	if n, err := r.Read(trailing[:]); n != 0 || err != io.EOF {
		return fmt.Errorf("unexpected archive stream suffix")
	}
	return nil
}

func workerAdminCommand(server config.ServerConfig, args []string) *exec.Cmd {
	return workerAdminCommandWithArchive(server, args, nil)
}

// Use the target's home and XDG environment, just as declarative setup does.
// Only the fixed variable references are shell expressions. Inventory paths
// (including spaces and quotes) remain literal arguments.
func declaredArchiveArgument(backup *config.BackupDeclaration) string {
	path := backup.Storage.Path
	if path == "" {
		if backup.Paths.Data == "" {
			return `"${XDG_DATA_HOME:-$HOME/.local/share}/deploy/backup-worker/archive"`
		}
		path = filepath.Join(backup.Paths.Data, "archive")
	}
	if strings.HasPrefix(path, "~/") {
		return `"$HOME"/` + transport.ShellQuote(strings.TrimPrefix(path, "~/"))
	}
	return transport.ShellQuote(path)
}

func workerAdminCommandWithArchive(server config.ServerConfig, args []string, declared *config.BackupDeclaration) *exec.Cmd {
	helper := `"$HOME/.local/lib/deploy/backup-worker/deploy"`
	if server.Desired != nil && server.Desired.Backup != nil {
		if directory := server.Desired.Backup.Paths.Installation; directory != "" {
			if strings.HasPrefix(directory, "~/") {
				helper = `"$HOME"/` + transport.ShellQuote(filepath.Join(strings.TrimPrefix(directory, "~/"), "deploy"))
			} else {
				helper = transport.ShellQuote(filepath.Join(directory, "deploy"))
			}
		}
	}
	return transport.WorkerAdminShell(server, "exec "+helper+" "+workerArchiveArguments(args, declared))
}

func workerArchiveArguments(args []string, declared *config.BackupDeclaration) string {
	command := "backup-worker"
	for _, arg := range args {
		command += " " + transport.ShellQuote(arg)
	}
	if declared != nil {
		command += " --archive " + declaredArchiveArgument(declared)
	}
	return command
}

func temporaryRecoveryCommand(server config.ServerConfig, artifact string, args []string, declared *config.BackupDeclaration) (*exec.Cmd, error) {
	if len(args) < 2 || args[0] != "recover" || args[1] != "--local" {
		return nil, fmt.Errorf("temporary archive helper requires local recovery")
	}
	cmd, binary, err := temporaryHelperCommand(server, artifact, workerArchiveArguments(args, declared))
	if err != nil {
		return nil, err
	}
	cmd.Stdin = bytes.NewReader(binary)
	return cmd, nil
}

// RestorePage reads a bounded page using the existing read-only worker list
// protocol. Validate remote data before presenting any choices.
func RestorePage(server config.ServerConfig, cursor string) (ArchiveListing, error) {
	const pageSize = 10
	args := []string{"list", "--local", "--json", "--limit", fmt.Sprint(pageSize)}
	if cursor != "" {
		args = append(args, "--cursor", cursor)
	}
	var declared *config.BackupDeclaration
	if server.BackupWorker != nil && server.BackupWorker.Storage.Path != "" {
		args = append(args, "--archive", server.BackupWorker.Storage.Path)
	} else if server.Desired != nil && server.Desired.Backup != nil {
		declared = server.Desired.Backup
	} else {
		return ArchiveListing{}, fmt.Errorf("configure the backup archive path first")
	}
	cmd := workerAdminCommandWithArchive(server, args, declared)
	const limit = 4 << 20
	raw, err := process.LimitedOutput(cmd, 2*time.Minute, limit)
	if err != nil {
		return ArchiveListing{}, fmt.Errorf("could not list snapshots. Check SSH and the backup worker with deploy status")
	}
	var list ArchiveListing
	if err = safefs.DecodeJSON(raw, &list, limit); err != nil || list.Schema != 1 || !safefs.ValidID(list.ArchiveID, "a") || !list.Complete || len(list.Entries) > pageSize || len(list.NextCursor) > 4096 || (list.NextCursor != "" && (len(list.Entries) == 0 || list.NextCursor == cursor || strings.ContainsAny(list.NextCursor, "\x00\r\n"))) {
		return ArchiveListing{}, fmt.Errorf("incomplete or invalid snapshot listing. Inspect the archive before retrying")
	}
	for _, r := range list.Entries {
		if err := validateReceipt(r, list.ArchiveID); err != nil {
			return ArchiveListing{}, err
		}
	}
	return list, nil
}

// RestoreSnapshot pins the chosen worker, source, service and generation while
// the user reviews the selection. The transfer still verifies the exact ID.
func RestoreSnapshot(server config.ServerConfig, r SnapshotReceipt, output string, out io.Writer) error {
	if err := validateReceipt(r, r.ArchiveID); err != nil {
		return err
	}
	archive := ""
	if server.BackupWorker != nil {
		archive = server.BackupWorker.Storage.Path
	}
	filter := ArchiveFilter{Source: r.Header.Attempt.SourceID, Instance: r.Header.Attempt.Service, Generation: r.Header.Generation}
	destination, err := pullRemoteArchive(server, archive, r.BackupID, false, filter, output)
	if err != nil {
		return err
	}
	printDownloadedBackup(out, destination)
	return nil
}

func pullRemoteArchive(server config.ServerConfig, archive, id string, latest bool, filter ArchiveFilter, output string) (string, error) {
	nonce, err := safefs.NewID("n")
	if err != nil {
		return "", err
	}
	args := []string{"__export", "--local", "--nonce", nonce}
	var declared *config.BackupDeclaration
	if archive != "" {
		args = append(args, "--archive", archive)
	} else if server.Desired != nil && server.Desired.Backup != nil {
		declared = server.Desired.Backup
	} else {
		return "", fmt.Errorf("archive path is required")
	}
	if latest {
		args = append(args, "--latest")
	} else {
		args = append(args, "--backup", id)
	}
	if filter.Source != "" {
		args = append(args, "--source", filter.Source)
	}
	if filter.Instance != "" {
		args = append(args, "--instance", filter.Instance)
	}
	if filter.Generation != "" {
		args = append(args, "--generation", filter.Generation)
	}
	cmd := workerAdminCommandWithArchive(server, args, declared)
	stdout, pipeWriter, err := os.Pipe()
	if err != nil {
		return "", err
	}
	defer stdout.Close()
	var stderr process.Buffer
	stderr.Limit = 4096
	cmd.Stderr = &stderr
	cmd.Stdout = pipeWriter
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	var runErr error
	go func() {
		defer close(done)
		defer pipeWriter.Close()
		runErr = process.RunContext(ctx, cmd, 20*time.Minute, 10*time.Second)
	}()
	defer func() { cancel(); <-done }()
	receipt, raw, header, err := readArchiveTransferHeader(stdout, nonce)
	if err != nil {
		return "", err
	}
	if id != "" && receipt.BackupID != id {
		return "", fmt.Errorf("worker exported a different backup")
	}
	if safefs.ValidID(filter.Source, "s") && receipt.Header.Attempt.SourceID != filter.Source {
		return "", fmt.Errorf("worker exported a different source")
	}
	if filter.Instance != "" && receipt.Header.Attempt.Service != filter.Instance {
		return "", fmt.Errorf("worker exported a different instance")
	}
	if filter.Generation != "" && receipt.Header.Generation != filter.Generation {
		return "", fmt.Errorf("worker exported a different generation")
	}
	return publishLocalPull(receipt, raw, output, func(file *os.File) error {
		if err := readArchiveTransferBody(stdout, file, receipt, header); err != nil {
			return err
		}
		<-done
		return runErr
	}, func(file *os.File) (protocol.SnapshotValidation, error) {
		return isolatedSnapshotValidation(file, false, 5*time.Minute)
	})
}
