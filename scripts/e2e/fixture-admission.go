//go:build ignore

// Test-only admission for disposable container scenarios. This is built by the
// E2E harness, never linked into or packaged with deploy. The resulting reports
// contain explicitly synthetic evidence and cannot qualify a real installation.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/dryaf/deploy/internal/backup"
	"github.com/dryaf/deploy/internal/notification/install"
	"github.com/dryaf/deploy/internal/notification/protocol"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	marker, err := os.ReadFile("/etc/deploy-e2e")
	if err != nil || !strings.Contains(string(marker), "Disposable Deploy E2E host; never production qualification.") || os.Getuid() != 1000 || os.Getenv("HOME") != "/home/podman" || len(os.Args) != 3 || !strings.HasPrefix(os.Args[2], "deploy-e2e-") {
		return fmt.Errorf("synthetic admission requires the isolated E2E host and run identity")
	}
	identity, err := os.ReadFile("/home/podman/operator/e2e-id")
	if err != nil || string(identity) != os.Args[2] {
		return fmt.Errorf("fixture run identity mismatch")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	evidence := protocol.Hash("SYNTHETIC OFFLINE ADMISSION ONLY / " + os.Args[2])
	var session install.QualificationSession
	if os.Args[1] == "notification" {
		root := "/home/podman/.local/share/deploy/notification-worker/installation"
		observed, err := install.InspectInstallation(ctx, root)
		if err != nil {
			return err
		}
		manifest := protocol.Hash(observed.Manifest)
		session, err = install.BeginQualification(ctx, root, manifest)
		if err != nil {
			return err
		}
		for _, check := range session.Checks {
			if _, err = install.ObserveQualification(ctx, root, manifest, install.QualificationObservation{Session: session.ID, Scope: check.Scope, ID: check.ID, Result: "passed", EvidenceHash: evidence}); err != nil {
				return err
			}
		}
		session, err = install.CommitQualification(ctx, root, manifest, session.ID)
		if err != nil {
			return err
		}
	} else if os.Args[1] == "backup" {
		const home = "/home/podman"
		body, err := os.ReadFile(home + "/.local/state/deploy/backup-worker/setup.json")
		if err != nil {
			return err
		}
		var j backup.WorkerSetupJournal
		if err = json.Unmarshal(body, &j); err != nil || j.Declaration == nil {
			return fmt.Errorf("completed declared backup fixture required")
		}
		call := func(action string, observation install.QualificationObservation) (install.QualificationSession, error) {
			return backup.QualifyDeclaredWorker(ctx, home, j.Declaration.DesiredHash, j.Declaration.HelperSHA256, action, observation)
		}
		session, err = call("begin", install.QualificationObservation{})
		if err != nil {
			return err
		}
		for _, check := range session.Checks {
			if _, err = call("observe", install.QualificationObservation{Session: session.ID, Scope: check.Scope, ID: check.ID, Result: "passed", EvidenceHash: evidence}); err != nil {
				return err
			}
		}
		session, err = call("commit", install.QualificationObservation{Session: session.ID})
		if err != nil {
			return err
		}
	} else {
		return fmt.Errorf("unknown fixture admission scope")
	}
	if !session.EvidenceComplete {
		return fmt.Errorf("synthetic fixture admission remained incomplete")
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"profile": "F", "synthetic": true, "run": os.Args[2], "session": session})
}
