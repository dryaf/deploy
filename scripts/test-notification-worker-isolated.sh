#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
: "${DEPLOY_LED_FIXTURE:?Set DEPLOY_LED_FIXTURE to a clean offline pi-status-led checkout at the pinned commit}"
evidence=${DEPLOY_NATIVE_EVIDENCE:-dist/e2e/catalog-native-integration}
# The release targets already run the full untagged race suite.
if (( $# == 0 )); then
  # Retained SQLite proof audits and real crash/resume fixtures are substantially
  # slower under the race detector than ordinary tests. Bound the complete suite
  # explicitly instead of relying on Go's ten-minute package default.
  python3 scripts/test_progress.py go "$evidence/notifications-race.jsonl" -race -timeout=180m ./internal/notification/...
  python3 scripts/test_progress.py go "$evidence/backup-race.jsonl" -race -timeout=30m ./internal/backup -run '^Test(Backup(Shared|LEDRecovery|ReconciliationCLI|RecoveryHandoff|RecoveryActivation|Repeated|NextRecovery|MigrationCycle|SignalMigration|Cutover|LegacyResolution|LegacyRollback|Remigration)|Legacy(BackupSignal|SignalAdoption)|SharedReport)'
elif [[ $# != 1 || $1 != --fixtures-only ]]; then
  echo "Usage: $0 [--fixtures-only]" >&2
  exit 2
fi
# Discover the opt-in native cases, including fresh Signal and bootstrap paths.
# Each expected test must pass: skips and missing results fail this gate.
python3 scripts/test-worker-native.py "$evidence"

# The opt-in test owns a separate VFS store and builds only a local scratch
# fixture; no existing images/containers, live accounts or user units are used.
if [[ ${DEPLOY_PODMAN_FIXTURE:-0} == 1 ]]; then
  python3 scripts/test_progress.py go "$evidence/podman-signal.jsonl" -race -tags=notificationintegration -count=1 -timeout=8m \
    -run '^TestPodmanSignalHandoffIsolatedContainer$' ./internal/notification/install
fi
