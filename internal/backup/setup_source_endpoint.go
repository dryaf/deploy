package backup

import (
	"fmt"
	"reflect"

	"github.com/dryaf/deploy/internal/backup/source"
	"github.com/dryaf/deploy/internal/safefs"
)

// Caller holds the setup lease. This is not a general cancel operation: only
// the exact predecessor can discard an endpoint inspection that has published
// no files, revoked no grant and started no installation/recovery transaction.
func abandonUnpublishedEndpointInspection(root, state *safefs.Directory, j *WorkerSetupJournal, request WorkerSetupRequest) error {
	if !j.EndpointInspectionOnly || !j.Updating || j.Stage != "prepared" || j.RecoveryNeeded || j.PreviousRequestHash != workerSetupRequestHash(request) || j.PreviousDeclaration == nil || !reflect.DeepEqual(j.PreviousDeclaration, request.Declaration) ||
		len(j.Files) != 0 || j.BeforeInstallation != "" || j.BeforeHelper != nil || j.CandidateHelper != "" || j.BeforeControl != nil || j.BeforeMinFreeBytes != nil || len(j.EnabledUnits) != 0 ||
		j.Shared != nil || j.Producer != nil || j.SharedPolicyUpdate != nil || j.SharedPolicyExpansion != nil || j.NotificationScope != nil || j.SourceExpansion != nil || j.SourceRetirement != nil || j.TelegramRotation != nil {
		return fmt.Errorf("endpoint update has durable effects; resume its exact pending declaration")
	}
	installed, err := loadInstalledWorker(root.File().Name())
	if err != nil {
		return err
	}
	if installed.WorkerID != j.WorkerID || installed.ArchiveID != j.ArchiveID || installed.Image != request.Image || installed.RelayImage != request.RelayImage || !reflect.DeepEqual(installed.Policy, request.Policy) || sourceEndpointsDiffer(installed, request) || len(installed.Sources) != len(request.Sources) {
		return fmt.Errorf("endpoint predecessor no longer matches the installed worker")
	}
	previous := *j
	previous.Declaration, previous.PreviousDeclaration = j.PreviousDeclaration, nil
	previous.RequestHash, previous.PreviousRequestHash = j.PreviousRequestHash, ""
	previous.Stage, previous.Updating, previous.EndpointInspectionOnly = "complete", false, false
	paths, err := declarationPaths(root.File().Name(), previous.Declaration)
	if err != nil {
		return err
	}
	if _, _, err = inspectSetupSourcePins(root, previous, installed, paths); err != nil {
		return err
	}
	for path, hash := range previous.OwnedFiles {
		body, err := readBackupOwnedFile(root, path, 8<<20)
		if err != nil || sharedSetupDigest(body) != hash {
			return fmt.Errorf("endpoint predecessor file changed: %s", path)
		}
	}
	// No newly created files may be hidden by discarding this intent.
	if previous.StateInitializing || !previous.StateInitialized {
		return fmt.Errorf("endpoint predecessor state is incomplete")
	}
	if err = state.WriteJSON("setup.json", previous, true); err != nil {
		return err
	}
	*j = previous
	return nil
}

func validateSourceEndpointMove(before WorkerInstallation, previous *SetupDeclaration, request WorkerSetupRequest) error {
	d := request.Declaration
	if d == nil || previous == nil || len(before.Sources) != len(request.Sources) || !reflect.DeepEqual(before.Policy, request.Policy) || before.Image != request.Image || before.RelayImage != request.RelayImage || previous.HelperSHA256 != d.HelperSHA256 || !safefs.DigestPattern.MatchString(d.HelperSHA256) || !reflect.DeepEqual(previous.Sources, d.Sources) {
		return fmt.Errorf("move source endpoints separately from source sets, policy and artifact changes")
	}
	for _, old := range before.Sources {
		if !safefs.ValidID(old.SourceID, "s") || !safefs.DigestPattern.MatchString(previous.Sources[old.Alias]) {
			return fmt.Errorf("source endpoint move requires retained source identity and helper pins")
		}
	}
	return nil
}

// Existing sources with unchanged artifacts need no enrollment mutation. This
// also applies to retries after a source receipt was recorded. Their source ID,
// key and helper must all still exist at the selected endpoint. An actual helper
// upgrade continues through the original enrollment/install transaction.
func readOnlySetupSources(j WorkerSetupJournal) map[string]source.SourceEnrollmentResult {
	if j.Declaration == nil {
		return nil
	}
	previous := j.Declaration
	if j.Updating && j.PreviousDeclaration != nil {
		previous = j.PreviousDeclaration
	}
	var result map[string]source.SourceEnrollmentResult
	for alias, enrollment := range j.SourceEnrollments {
		if previous.Sources[alias] != "" && previous.Sources[alias] == j.Declaration.Sources[alias] {
			if result == nil {
				result = map[string]source.SourceEnrollmentResult{}
			}
			result[alias] = enrollment
		}
	}
	return result
}

func sourceEndpointsDiffer(before WorkerInstallation, request WorkerSetupRequest) bool {
	for _, old := range before.Sources {
		for _, next := range request.Sources {
			if old.Alias == next.Alias && (old.Host != next.Host || old.User != next.User || old.Port != next.Port) {
				return true
			}
		}
	}
	return false
}
