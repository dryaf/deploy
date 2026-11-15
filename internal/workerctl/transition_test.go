package workerctl

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dryaf/deploy/internal/backup"
	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/notification/install"
	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/safefs"
	"github.com/dryaf/deploy/internal/testutil"
)

func TestEquivalentDeclarationContinuationRequiresAppliedBackupAndCanonicalEvidence(t *testing.T) {
	before := sharedPlanFixture(t)
	after := cloneSharedPlanPolicy(t, before)
	after.Backup.Schedule = "hourly"
	if before.Backup.Schedule == "hourly" {
		after.Backup.Schedule = "daily"
	}
	root := t.TempDir()
	d, err := safefs.Open(root)
	testutil.Must(t, err)
	defer d.Close()
	paths := ResolvedPaths{Installation: root + "/installation", State: root + "/state", Runtime: root + "/runtime"}
	scope, err := before.NotificationFingerprint()
	testutil.Must(t, err)
	helper := protocol.Hash("retained helper")
	r := ControlRequest{Worker: "notification-worker", DesiredScope: 1, DesiredHash: scope, Desired: after, HelperSHA256: helper, Facts: TargetFacts{Home: root, UID: os.Getuid()}}
	m := install.ManagedManifest{Mode: "delivery", Root: paths.Installation}
	j := OperationJournal{Version: 1, ID: testutil.ID(t, "n"), Complete: true,
		Pins:     OperationPins{Action: "apply", Worker: r.Worker, DesiredScope: 1, DesiredHash: scope, Home: root, UID: os.Getuid(), Artifacts: map[string]string{"helper": helper}, Installations: map[string]string{"notification-worker": paths.Installation, "state": paths.State, "runtime": paths.Runtime}},
		Children: []ChildReference{{Name: "notification-delivery-declaration", Operation: testutil.ID(t, "n"), Complete: true, Receipt: protocol.Hash(m)}}}
	actual := before
	inputs := 0
	l := deliveryProviderLifecycle{kind: "declaration", backupReview: func(context.Context, string) (backup.SetupObservation, *config.DesiredWorkers, error) {
		return backup.SetupObservation{Stage: "complete", SharedReportingConnected: true}, &actual, nil
	},
		inputs: func(context.Context, ControlRequest, ResolvedPaths, *safefs.Directory, OperationJournal) error {
			inputs++
			return nil
		},
		inspect: func(context.Context, string) (install.InstallationObservation, error) {
			return install.InstallationObservation{Phase: "complete", Manifest: m}, nil
		}}
	if _, _, err = continueEquivalentDeclaration(context.Background(), r, paths, d, j, before, l); err == nil || inputs != 0 {
		t.Fatal("unapplied backup was accepted", err)
	}
	actual = after
	m.Root += "-drift"
	if _, _, err = continueEquivalentDeclaration(context.Background(), r, paths, d, j, before, l); err == nil || !strings.Contains(err.Error(), "gateway changed") {
		t.Fatal("canonical drift accepted", err)
	}
	m.Root = paths.Installation
	if _, _, err = continueEquivalentDeclaration(context.Background(), r, paths, d, j, before, l); err == nil {
		t.Fatal("missing predecessor/intent evidence was adopted")
	}
	entries, err := os.ReadDir(root)
	testutil.Must(t, err)
	if len(entries) != 0 {
		t.Fatal("continuation wrote state while reviewing missing evidence")
	}
}

func TestTransitionSelectionSeparatesOperationFromAuthority(t *testing.T) {
	for _, state := range []string{"V0", "VU", "A0", "AD", "AE", "R0", "RD"} {
		t.Run(state, func(t *testing.T) {
			before := sharedPlanFixture(t)
			sharedPlanState(&before, state)
			after := cloneSharedPlanPolicy(t, before)
			p := after.Notification.Producers["backup-worker"]
			p.MaxMessages--
			after.Notification.Producers["backup-worker"] = p
			plan := selectSharedTransition(before, after, PolicyChanges(notificationDiffPolicy(before), notificationDiffPolicy(after)))
			if plan.Kind != TransitionProducerPolicy {
				t.Fatal(plan)
			}
			// Classification is shared; eligibility still depends on the retained
			// state and domain review (not this pure plan).
			after.Notification.Limits.MaxMessages++
			plan = selectSharedTransition(before, after, PolicyChanges(notificationDiffPolicy(before), notificationDiffPolicy(after)))
			if plan.Kind != "" || plan.Family != "mixed" {
				t.Fatal(plan)
			}
			after = cloneSharedPlanPolicy(t, before)
			off := false
			after.Backup.Notifications.Enabled = &off
			if !activityTransitionSelected(before, after) || config.ValidateSharedActivityDeclaration(before, after) != nil {
				t.Fatal("activity dependency projection lost")
			}
			after.Notification.Limits.MaxMessages++
			if config.ValidateSharedActivityDeclaration(before, after) == nil {
				t.Fatal("mixed activity gained admission")
			}
		})
	}
}

func TestTransitionPhasesValidateBeforeEffectsAndResumeLostCheckpoint(t *testing.T) {
	ctx := context.Background()
	effects, committed := 0, false
	lost := errors.New("checkpoint reply lost")
	phase := transitionPhase{Name: "apply", Done: func() bool { return committed }, Apply: func(context.Context) error { effects++; return nil }, Checkpoint: func() error { committed = true; return lost }}
	if err := runTransitionPhases(ctx, []transitionPhase{phase, phase}); err == nil || effects != 0 {
		t.Fatal("invalid plan caused effects", err, effects)
	}
	if err := runTransitionPhases(ctx, []transitionPhase{phase}); !errors.Is(err, lost) {
		t.Fatal(err)
	}
	if err := runTransitionPhases(ctx, []transitionPhase{phase}); err != nil || effects != 1 {
		t.Fatal("committed phase repeated", err, effects)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := runTransitionPhases(canceled, []transitionPhase{phase}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestTypedTransitionEnvelopeKeepsLegacyDigestAndRejectsWrongKind(t *testing.T) {
	dir := t.TempDir()
	testutil.Must(t, os.Chmod(dir, 0700))
	d, err := safefs.Open(dir)
	testutil.Must(t, err)
	defer d.Close()
	pins := OperationPins{Worker: "notification-worker", Action: "apply", DesiredHash: strings.Repeat("a", 64), UID: os.Getuid(), Home: dir}
	step := &journalStep{name: "notification-shared-activity"}
	// The existing journalStep fixture records canonical child evidence in memory.
	j, err := (JournalCoordinator{Directory: d, Kind: TransitionSharedActivity}).Apply(context.Background(), pins, []LifecycleStep{step})
	testutil.Must(t, err)
	if j.Version != 2 || j.Kind != TransitionSharedActivity {
		t.Fatal(j)
	}
	bad := j
	bad.Kind = TransitionProducerPolicy
	if validateOperationJournal(bad) == nil {
		t.Fatal("wrong operation kind accepted")
	}
	// Version 1 serialization must remain identical to its original five fields.
	legacy := j
	legacy.Version, legacy.Kind = 1, ""
	type oldJournal struct {
		Version  int              `json:"version"`
		ID       string           `json:"id"`
		Pins     OperationPins    `json:"pins"`
		Children []ChildReference `json:"children"`
		Complete bool             `json:"complete"`
	}
	want, _ := json.Marshal(oldJournal{legacy.Version, legacy.ID, legacy.Pins, legacy.Children, legacy.Complete})
	got, _ := legacy.Marshal()
	if string(got) != string(want) {
		t.Fatal("legacy digest representation changed")
	}
	testutil.Must(t, d.WriteJSON("operation.json", legacy, true))
	retried, err := (JournalCoordinator{Directory: d, Kind: TransitionSharedActivity}).Apply(context.Background(), pins, []LifecycleStep{step})
	testutil.Must(t, err)
	if !reflect.DeepEqual(retried, legacy) {
		t.Fatal("legacy resume rewrote envelope")
	}
	testutil.Must(t, d.Mkdir("history"))
	testutil.Must(t, d.WriteJSON("history/"+legacy.ID+".json", legacy, false))
	next := j
	next.Pins.PreviousOperation, next.Pins.Previous = legacy.ID, legacy.Digest()
	_, err = readTransitionPredecessor(d, next)
	testutil.Must(t, err)
	testutil.Must(t, os.Remove(filepath.Join(dir, "history", legacy.ID+".json")))
	if _, err = readTransitionPredecessor(d, next); err == nil {
		t.Fatal("missing predecessor adopted")
	}
}

func TestCoreBundleRequiresBackupImagesButNotPreviewProviders(t *testing.T) {
	c := bundleFixture(t)
	for arch, a := range c.Linux {
		a.Signal, a.LEDs, a.RelayImage = nil, nil, ""
		c.Linux[arch] = a
	}
	dir := filepath.Join(t.TempDir(), "core")
	if _, missing, err := AssembleCoreBundle(dir, c, true); err != nil || len(missing) != 0 {
		t.Fatal(missing, err)
	}
	old, err := os.ReadFile(filepath.Join(dir, "catalog.json"))
	testutil.Must(t, err)
	a := c.Linux["arm64"]
	a.BackupImage = ""
	c.Linux["arm64"] = a
	if _, missing, err := AssembleCoreBundle(dir, c, true); err == nil || !reflect.DeepEqual(missing, []string{"arm64.backup_image"}) {
		t.Fatal(missing, err)
	}
	now, err := os.ReadFile(filepath.Join(dir, "catalog.json"))
	testutil.Must(t, err)
	if string(now) != string(old) {
		t.Fatal("failed core build replaced catalog")
	}
	a.BackupImage = "registry.example.test/backup:latest"
	c.Linux["arm64"] = a
	if _, _, err := AssembleCoreBundle(dir, c, true); err == nil {
		t.Fatal("floating core image accepted")
	}
}
