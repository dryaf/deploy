package workerctl

import (
	"fmt"
	"io"
)

// PrintWorkerHelp is an offline operator entry point. It does not load an
// inventory, resolve artifacts, inspect accounts or contact any host/provider.
func PrintWorkerHelp(out io.Writer, kind string) error {
	_, err := fmt.Fprintf(out, "Usage: deploy %s [COMMAND] SERVER [--servers PATH] [--dry-run] [--json]\n\n", kind)
	if err != nil {
		return err
	}
	var body string
	switch kind {
	case "backup-worker":
		body = `Prepare:
  configure    Fill missing inputs and choose retention
  plan         Preview changes against retained ownership
  apply        Stage the backup worker and its declared local notification dependency
  resume       Continue an interrupted operation using the same inventory

Verify and run:
  run          Request one manual backup; inspect its actual completion
  status       Inspect setup, qualification and current backup state
  qualify      Record actual backup, storage, delivery and restore observations
  activate     Enable the schedule after qualification and a successful manual backup

Maintain:
  import       Read-only review of an existing installation
  adopt        Explicitly adopt a supported existing installation
  uninstall    Remove owned services/access; retain archives and audit history
  apply --recover --fenced
               Take over a reconstructed archive with notifications disabled;
               requires the former writer to be fenced first

Omitting COMMAND means apply. Read the supported stop/update sequence before
changing activity or shared policy. Snapshot list/pull/restore and specialist
recovery forms are documented in docs/administration/backup-worker.md.
`
	case "monitor-worker":
		body = `Prepare:
  configure    Fill missing monitoring inputs
  plan         Preview the declared monitoring setup
  apply        Enroll restricted probes and stage the inactive worker
  resume       Continue staging with the same inventory

Observe and activate:
  run          Collect one sample; respect the configured interval
  status       Inspect current subjects, freshness and pending delivery
  history      Read samples; options: --since 24h --limit 100 --probe KEY
  qualify      Require actual current evidence for every configured subject
  activate     Explicitly enable continuous monitoring after qualification

Maintain:
  disable      Stop monitoring while retaining samples and incident/delivery state
  uninstall    Revoke source access and remove the owned service; retain audit state

Omitting COMMAND means apply. CPU needs a baseline and observations at the
configured interval. Guide: docs/workers/monitoring.md.
`
	case "notification-worker":
		body = `Prepare:
  configure    Enter provider/destination inputs privately
  plan         Preview supported changes
  apply        Stage services; admit delivery only after valid qualification
  resume       Continue an interrupted operation with the same inventory

Verify:
  status       Inspect setup, ownership and qualification
  test         Request one explicit alert; optional: --provider signal|telegram
  qualify      Record actual provider and destination observations
  apply        Apply the recorded checks to enable eligible delivery

Maintain:
  relink       Reviewed same-account Signal relink; requires fresh qualification
  relink-resume  Inspect/continue the retained Signal relink without a new attempt
  import       Read-only review of existing ownership
  adopt        Explicit supported adoption
  uninstall    Remove through the supported ownership-aware removal sequence

Omitting COMMAND means apply. Provider acceptance does not prove phone visibility.
Signal linking stays in the private terminal flow. Guide: docs/workers/signal.md.
`
	default:
		return fmt.Errorf("unknown worker help topic")
	}
	_, err = io.WriteString(out, body+"\nFor combined setup: deploy workers setup [SERVER]\nFor a read-only Pi web view: deploy workers web [SERVER]\nLocal recovery/specialist commands: deploy help advanced\n")
	return err
}
