package backup

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"github.com/dryaf/deploy/internal/safefs"
)

// The catalog already stores each receipt and verification separately. Bind
// those rows to the scan without putting the entire archive in one meta row.
type recoveryManifest struct {
	Schema             int      `json:"schema"`
	ArchiveID          string   `json:"archive_id"`
	Complete           bool     `json:"complete"`
	Incoming           int      `json:"incoming"`
	Trash              int      `json:"trash"`
	Diagnostics        []string `json:"diagnostics,omitempty"`
	Bundles            int      `json:"bundles"`
	BundleSHA256       string   `json:"bundle_sha256"`
	Verifications      int      `json:"verifications"`
	VerificationSHA256 string   `json:"verification_sha256"`
	HistorySHA256      string   `json:"history_sha256,omitempty"`
}

func newRecoveryManifest(list ArchiveListing) (recoveryManifest, error) {
	m := recoveryManifest{Schema: 2, ArchiveID: list.ArchiveID, Complete: list.Complete,
		Incoming: list.Incoming, Trash: list.Trash, Bundles: len(list.Entries), Verifications: len(list.Verification)}
	if list.verificationHistorySHA256 != "" {
		m.Schema = 3
		m.HistorySHA256 = list.verificationHistorySHA256
	}
	// Keep a small sample for offline diagnosis. The CLI prints the full scan.
	for _, diagnostic := range list.Diagnostics[:min(16, len(list.Diagnostics))] {
		m.Diagnostics = append(m.Diagnostics, diagnostic[:min(4096, len(diagnostic))])
	}
	// Hash one newline-delimited JSON record at a time. scanBundles orders
	// receipts deterministically, including ties on capture sequence.
	h := sha256.New()
	enc := json.NewEncoder(h)
	for i := range list.Entries {
		if err := enc.Encode(&list.Entries[i]); err != nil {
			return recoveryManifest{}, err
		}
	}
	m.BundleSHA256 = hex.EncodeToString(h.Sum(nil))
	h.Reset()
	for _, id := range slices.Sorted(maps.Keys(list.Verification)) {
		if err := enc.Encode(id); err != nil {
			return recoveryManifest{}, err
		}
		if err := enc.Encode(list.Verification[id]); err != nil {
			return recoveryManifest{}, err
		}
	}
	m.VerificationSHA256 = hex.EncodeToString(h.Sum(nil))
	return m, nil
}

func (s *backupState) recoveryManifest() (recoveryManifest, error) {
	var m recoveryManifest
	if err := s.get("recovery_report", &m); err == nil {
		historyValid := m.Schema == 2 && m.HistorySHA256 == "" || m.Schema == 3 && safefs.DigestPattern.MatchString(m.HistorySHA256)
		if !historyValid || !safefs.DigestPattern.MatchString(m.BundleSHA256) || !safefs.DigestPattern.MatchString(m.VerificationSHA256) {
			return recoveryManifest{}, errors.New(mixedRecoveryCatalog)
		}
		return m, nil
	}
	// Older reconstructions retained the entire schema-1 scan. Convert on
	// read so a takeover retry never rewrites its original evidence.
	var legacy ArchiveListing
	if err := s.get("recovery_report", &legacy); err != nil || legacy.Schema != 1 {
		return recoveryManifest{}, errors.New(mixedRecoveryCatalog)
	}
	return newRecoveryManifest(legacy)
}

func (s *backupState) importRecoveryCatalog(list ArchiveListing, control ArchiveControl) error {
	m, err := newRecoveryManifest(list)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = putStateMeta(tx, "mode", "recovery"); err != nil {
		return err
	}
	for _, receipt := range list.Entries {
		data, err := json.Marshal(receipt)
		if err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT INTO bundles(id,path,record) VALUES(?,?,?)", receipt.BackupID, receiptPath(receipt), string(data)); err != nil {
			return err
		}
	}
	// Import exactly the verification snapshot observed under the scan lease.
	for id, status := range list.Verification {
		if err = putStateMeta(tx, "verification/"+id, status); err != nil {
			return err
		}
	}
	if err = putStateMeta(tx, "recovery_report", m); err != nil {
		return err
	}
	if list.Complete {
		if err = putStateMeta(tx, "recovered_control", control); err != nil {
			return err
		}
	}
	return tx.Commit()
}
