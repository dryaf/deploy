package backup

import (
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/pem"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	notify "github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/safefs"
	"golang.org/x/crypto/ssh"
)

func rotationFingerprint(j workerLifecycleJournal) (string, error) {
	key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(j.PublicKey))
	if err != nil || key.Type() != ssh.KeyAlgoED25519 || string(ssh.MarshalAuthorizedKey(key)) != j.PublicKey {
		return "", fmt.Errorf("invalid prepared rotation key")
	}
	fp := ssh.FingerprintSHA256(key)
	if j.Previous == "" || fp == j.Previous {
		return "", fmt.Errorf("rotation requires a different source key")
	}
	return fp, nil
}

// Pin the public half before publishing .next. Only a preparing operation
// that has never exposed a candidate may generate a replacement after a crash.
func prepareRotationKey(dir *safefs.Directory, j *workerLifecycleJournal, replace bool) error {
	keys, err := safefs.Open(filepath.Dir(j.Source.KeyFile))
	if err != nil {
		return err
	}
	defer keys.Close()
	name := filepath.Base(j.Source.KeyFile)
	_, current, err := privateKeyPublic(keys, name)
	if err != nil {
		return err
	}
	key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(current))
	if err != nil {
		return err
	}
	if ssh.FingerprintSHA256(key) != j.Previous && (j.Stage != "prepared" || current != j.PublicKey) {
		return fmt.Errorf("worker key changed outside rotation")
	}
	_, candidate, err := privateKeyPublic(keys, name+".next")
	switch {
	case err == nil:
		if j.PublicKey == "" || j.PublicKey != candidate {
			return fmt.Errorf("unowned or changed rotation candidate; preserve the existing .next file for review")
		}
	case !os.IsNotExist(err):
		return err
	case j.Stage == "preparing":
		_, private, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		block, err := ssh.MarshalPrivateKey(private, "deploy backup worker rotation")
		if err != nil {
			return err
		}
		public, err := ssh.NewPublicKey(private.Public())
		if err != nil {
			return err
		}
		j.PublicKey = string(ssh.MarshalAuthorizedKey(public))
		if _, err = rotationFingerprint(*j); err != nil {
			return err
		}
		if err = dir.WriteJSON("lifecycle.json", *j, replace); err != nil {
			return err
		}
		return safefs.ReplaceFile(keys, name+".next", nil, pem.EncodeToMemory(block), 0600)
	case j.Stage != "prepared" || current != j.PublicKey:
		return fmt.Errorf("prepared private key unavailable")
	}
	_, err = rotationFingerprint(*j)
	return err
}

// Rotation requalifies the source restrictions. Preserve the active proof
// and its original date, allowing exactly the journaled key to change. The
// old and new bindings are both reproducible after setup.json is replaced.
func rotationQualification(s *backupState, setup WorkerSetupJournal, j workerLifecycleJournal, commit bool) error {
	if setup.Declaration == nil {
		return nil
	}
	var installation string
	if err := s.get("installation", &installation); err != nil {
		return err
	}
	if installation != "active" {
		return nil
	}
	var a declaredActivation
	if err := s.get("declared_activation", &a); err == sql.ErrNoRows {
		// Adopted installations may predate declarative activation.
		return nil
	} else if err != nil {
		return err
	}
	var proof WorkerQualification
	var recorded backupQualificationBindingRecord
	c := j.Installation
	desired := setup.Declaration.DesiredHash
	if setup.Activity != nil && setup.Activity.Setup == setup.RequestHash {
		desired = setup.Activity.DesiredHash
	}
	if !a.Complete || a.Version != 1 || a.Revision != setup.ActivationRevision || a.Desired != desired || a.Runtime != notify.Hash(c) ||
		notify.Hash(a.Units) != notify.Hash(workerPolicyActivationUnits(c, j.NotificationOwner != nil)) ||
		s.get("qualification", &proof) != nil || notify.Hash(proof) != a.Proof ||
		s.get("qualification_binding", &recorded) != nil || recorded.Version != 1 || recorded.Proof != a.Proof {
		return fmt.Errorf("rotation requires unchanged activation evidence")
	}
	alias := j.Source.Alias
	setup.SourceKeys = maps.Clone(setup.SourceKeys)
	if setup.SourceKeys[alias] == "" {
		return fmt.Errorf("rotation requires an enrolled source key")
	}
	// Use a single snapshot so only the key can differ between hashes.
	inputs, err := backupQualificationInputs(c)
	if err != nil {
		return err
	}
	setup.SourceKeys[alias] = j.Previous
	before := backupQualificationHash(setup, c, inputs)
	if !commit {
		if recorded.Binding != before {
			return fmt.Errorf("qualification inputs changed before source rotation")
		}
		return nil
	}
	fp, err := rotationFingerprint(j)
	if err != nil {
		return err
	}
	setup.SourceKeys[alias] = fp
	after := backupQualificationHash(setup, c, inputs)
	if recorded.Binding == after {
		return nil
	}
	if recorded.Binding != before {
		return fmt.Errorf("qualification inputs changed during source rotation")
	}
	recorded.Binding = after
	return s.put("qualification_binding", recorded)
}

// Older helpers finished rotation without updating the active binding.
// The setup inspection already verified the installed key and owned files.
// Only the latest complete journal can explain a single changed fingerprint.
func reconcileCompletedRotation(root *safefs.Directory, s *backupState, setup WorkerSetupJournal, c WorkerInstallation, owner *backupNotificationOwner) error {
	var j workerLifecycleJournal
	if root.ReadJSON(".local/state/deploy/backup-worker/lifecycle.json", &j) != nil ||
		j.Operation != "rotate-key" || j.Stage != "complete" || notify.Hash(j.Installation) != notify.Hash(c) ||
		!slices.Contains(c.Sources, j.Source) || notify.Hash(j.NotificationOwner) != notify.Hash(owner) ||
		(owner == nil && j.Schema != 1) || (owner != nil && j.Schema != 2) {
		return fmt.Errorf("activated qualification inputs changed; review credential rotation before reconciliation")
	}
	fp, err := rotationFingerprint(j)
	enrollment := setup.SourceEnrollments[j.Source.Alias]
	if err != nil || setup.SourceKeys[j.Source.Alias] != fp || enrollment.Fingerprint != fp ||
		enrollment.SourceID != j.Source.SourceID || enrollment.WorkerID != c.WorkerID {
		return fmt.Errorf("completed rotation differs from installed source enrollment")
	}
	return rotationQualification(s, setup, j, true)
}
