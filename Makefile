# Installs the deploy tool to ~/bin

BINARY_NAME=deploy
INSTALL_DIR=$(HOME)/bin
WORKER_BUNDLE_DIR?=dist/workers
FIRST_RELEASE_EVIDENCE?=dist/first-release-software-evidence
RACE_TEST_TIMEOUT?=180m
E2E_BROWSER?=chromium
E2E_RELEASE_KIT?=
E2E_EVIDENCE_DIR?=dist/e2e
DEPLOY_NATIVE_EVIDENCE?=$(E2E_EVIDENCE_DIR)/catalog-native-integration

.PHONY: all build install clean

all: build

build:
	# Canonical CLI entry point; the root main.go remains an install-compatible shim.
	go build -o $(BINARY_NAME) ./cmd/deploy

install: build
	mkdir -p $(INSTALL_DIR)
	mv $(BINARY_NAME) $(INSTALL_DIR)/$(BINARY_NAME)
	@echo "✅ Installed 'deploy' to $(INSTALL_DIR)"
	@echo "   Ensure $(INSTALL_DIR) is in your PATH."

clean:
	rm -f $(BINARY_NAME)

.PHONY: signal-native test-signal-native
# Separate CGO build: normal Deploy and backup helper builds retain CGO=0.
# ARM64 cross builds require CC and a matching target C/C++ sysroot.
signal-native:
	python3 scripts/build-signal-native.py

test-signal-native:
	python3 scripts/test-signal-native-build.py
	python3 scripts/build-signal-native.py --test
.PHONY: test test-all test-image-deploy-integration

# Default implementation loop: regular tests and static checks, without -race.
test:
	python3 scripts/test_progress.py go "$(E2E_EVIDENCE_DIR)/regular.jsonl" -timeout=60m ./...
	go vet ./...

# Partial local feedback only. Release checks retain the entire CLI matrix.
.PHONY: test-worker-fast
test-worker-fast:
	python3 scripts/test_progress.py go "$(E2E_EVIDENCE_DIR)/worker-fast.jsonl" -timeout=3m -skip '^TestWorkerCLI' ./internal/workerctl

# Opt-in qualification after implementation; intentionally slower than test.
test-all: test
	# SQLite proof audits and crash/resume fixtures need more time under -race.
	# Match the bounded suite timeout in test-notification-worker-isolated.sh.
	python3 scripts/test_progress.py go "$(E2E_EVIDENCE_DIR)/race.jsonl" -race -timeout=$(RACE_TEST_TIMEOUT) ./...

.PHONY: worker-reference
worker-reference:
	go run ./scripts/generate-worker-reference.go

.PHONY: docs-check
# Fast, offline documentation checks; no full suite or race tests.
docs-check:
	python3 scripts/check-doc-links.py
	go test ./internal/workerctl -run '^TestWorkerFieldInventoryMatchesPublicYAMLAndReference$$' -count=1

.PHONY: test-backup-foundations

# Local prerequisites only: this is not the ARM64/Signal/worker acceptance gate.
# These cases also run in the complete test and release-check targets.
test-backup-foundations:
	go test -race -run '^Test(ServerReference|ServerInventory|Inventory|InlineAndMixed|BackupWorkerPolicy|BackupBinding|QuadletMetadata|SQLite|BoundedOutput|InstalledQuadletGenerator)' ./...

# Run only inside a disposable rootless Podman/systemd Linux VM or test account.
# Explicit environment opt-in and a verified Gotenberg digest are required.
test-image-deploy-integration:
	@test "$(DEPLOY_IMAGE_INTEGRATION)" = isolated || (echo 'Set DEPLOY_IMAGE_INTEGRATION=isolated in a disposable test environment'; exit 1)
	@test -n "$(DEPLOY_TEST_GOTENBERG_IMAGE)" || (echo 'Set DEPLOY_TEST_GOTENBERG_IMAGE to a verified Chromium image with digest'; exit 1)
	go test -tags=imageintegration -run '^TestRootlessImageDeploymentIntegration$$' -v -timeout=10m ./internal/deployment

.PHONY: test-image-deploy-isolated

# Creates a separate rootless Podman store and a disposable systemd container.
test-image-deploy-isolated:
	python3 scripts/test_progress.py time "$@" ./scripts/test-image-deploy-isolated.sh

.PHONY: test-deploy-vm-crash test-deploy-vm-schedule test-deploy-vm-storage test-deploy-vm-clock release-check

test-deploy-vm-crash:
	python3 scripts/test_progress.py time "$@" ./scripts/test-deploy-vm-crash.sh

test-deploy-vm-schedule:
	DEPLOY_TEST_VM_SCHEDULE=1 python3 scripts/test_progress.py time "$@" ./scripts/test-deploy-vm-crash.sh

test-deploy-vm-storage:
	DEPLOY_TEST_VM_STORAGE=1 DEPLOY_TEST_VM_SCHEDULE=1 python3 scripts/test_progress.py time "$@" ./scripts/test-deploy-vm-crash.sh

test-deploy-vm-clock:
	DEPLOY_TEST_VM_CLOCK=1 DEPLOY_TEST_VM_SCHEDULE=1 python3 scripts/test_progress.py time "$@" ./scripts/test-deploy-vm-crash.sh

.PHONY: test-monitor-backpressure-vm
test-monitor-backpressure-vm:
	DEPLOY_TEST_VM_MONITOR_PRESSURE=1 DEPLOY_TEST_VM_SCHEDULE=1 python3 scripts/test_progress.py time "$@" ./scripts/test-deploy-vm-crash.sh

# Both application gates run every untagged package under -race. Only the
# additional tagged fixtures are needed from the notification script here.
RELEASE_INTEGRATIONS := test-image-deploy-isolated test-backup-worker-isolated \
	test-notification-fixtures test-deploy-vm-crash test-deploy-vm-schedule \
	test-deploy-vm-storage test-deploy-vm-clock test-monitor-backpressure-vm \
	test-signal-native-e2e test-worker-e2e-release \
	$(if $(E2E_RELEASE_KIT),test-worker-e2e-harness-vm,test-worker-e2e-harness)

release-check: test-e2e-catalog test-all $(RELEASE_INTEGRATIONS)

# When qualifying both scopes, audit the full race run for the core profiles
# in this same invocation. Never infer a pass from previously saved evidence.
.PHONY: release-check-all
release-check-all: test-e2e-catalog first-release-regular first-release-full-race first-release-recovery $(RELEASE_INTEGRATIONS)

.PHONY: test-e2e-catalog
test-e2e-catalog:
	python3 scripts/check-e2e-catalog.py --require-mapped --output "$(E2E_EVIDENCE_DIR)/catalog-index.json"

.PHONY: backup-artifacts backup-images test-backup-worker
backup-artifacts:
	./scripts/build-backup-artifacts.sh
backup-images: backup-artifacts
	./scripts/build-backup-images.sh
test-backup-worker:
	go test -race -run '^Test(Backup|ServerReference|ServerInventory|Inventory|InlineAndMixed|QuadletMetadata|SQLite|BoundedOutput|InstalledQuadletGenerator)' ./...

.PHONY: test-backup-worker-isolated
test-backup-worker-isolated:
	DEPLOY_TEST_BACKUP_WORKER=1 python3 scripts/test_progress.py time "$@" ./scripts/test-image-deploy-isolated.sh

.PHONY: test-worker-e2e test-worker-e2e-browser test-worker-e2e-reporting test-worker-e2e-release test-worker-web-e2e test-worker-native-e2e test-signal-native-e2e worker-e2e-demo
# Three disposable servers: release, SSH, SQLite, failure recovery and lifecycle.
test-worker-e2e:
	python3 scripts/test-worker-e2e.py

test-worker-e2e-browser:
	python3 scripts/test-worker-e2e.py --browser "$(E2E_BROWSER)"

test-worker-e2e-reporting:
	python3 scripts/test-worker-e2e.py --profile reporting --browser "$(E2E_BROWSER)"

.PHONY: test-worker-e2e-commands test-worker-e2e-instances
test-worker-e2e-commands:
	python3 scripts/test-worker-e2e.py --profile commands

test-worker-e2e-instances:
	python3 scripts/test-worker-e2e.py --profile instances

# Opt-in: default duration is 48 hours. Short duration overrides validate only
# the driver and are explicitly labeled as such in the evidence.
.PHONY: test-worker-e2e-soak
E2E_SOAK_SECONDS ?= 172800
test-worker-e2e-soak:
	python3 scripts/test-worker-e2e.py --profile soak --browser "$(E2E_BROWSER)" --soak-seconds "$(E2E_SOAK_SECONDS)"

.PHONY: test-worker-e2e-capacity
E2E_DATASET_MIB ?= 1024
E2E_CAPTURE_BUDGET_SECONDS ?= 300
E2E_RESTORE_BUDGET_SECONDS ?= 600
test-worker-e2e-capacity:
	python3 scripts/test-worker-e2e.py --profile capacity --dataset-mib "$(E2E_DATASET_MIB)" --capture-budget-seconds "$(E2E_CAPTURE_BUDGET_SECONDS)" --restore-budget-seconds "$(E2E_RESTORE_BUDGET_SECONDS)"

test-worker-e2e-release:
	python3 scripts/test-worker-release.py --browser "$(E2E_BROWSER)" $(if $(E2E_RELEASE_KIT),--exact-kit "$(E2E_RELEASE_KIT)")

test-worker-web-e2e:
	python3 scripts/test-worker-web-e2e.py --browser "$(E2E_BROWSER)"

# Actual native helpers with offline fixture peers; skipped cases fail the gate.
test-worker-native-e2e:
	python3 scripts/test-worker-native.py "$(DEPLOY_NATIVE_EVIDENCE)"

# Separate SDK/FFI build plus actual descriptor-executed native contract tests.
# Uses synthetic state only; never links an account or sends to a live provider.
test-signal-native-e2e: export GOPROXY = off
test-signal-native-e2e: export GOSUMDB = off
test-signal-native-e2e: export GONOPROXY = none
test-signal-native-e2e: export GOVCS = *:off
test-signal-native-e2e: export GOTOOLCHAIN = local
test-signal-native-e2e:
	python3 scripts/test_progress.py time "$@" python3 scripts/build-signal-native.py --offline --test --race --output-dir "$(E2E_EVIDENCE_DIR)/catalog-native"
	DEPLOY_SIGNAL_NATIVE_FIXTURE="$(abspath $(E2E_EVIDENCE_DIR))/catalog-native/linux-$$(go env GOARCH)/deploy-signal-native" python3 scripts/test_progress.py go "$(E2E_EVIDENCE_DIR)/signal-contract.jsonl" -tags=signalnativeintegration -race -count=1 -timeout=5m -run '^TestNativeLibsignalExecutableContract$$' ./internal/notification/signalaccount

worker-e2e-demo:
	python3 scripts/test-worker-e2e.py --keep

.PHONY: test-notification-worker-isolated test-notification-fixtures
test-notification-fixtures:
	DEPLOY_NATIVE_EVIDENCE="$(DEPLOY_NATIVE_EVIDENCE)" ./scripts/test-notification-worker-isolated.sh --fixtures-only

test-notification-worker-isolated:
	DEPLOY_NATIVE_EVIDENCE="$(DEPLOY_NATIVE_EVIDENCE)" ./scripts/test-notification-worker-isolated.sh

.PHONY: test-signal-cli-offline
test-signal-cli-offline:
	./scripts/test-signal-cli-offline.sh

.PHONY: worker-bundle
# Local catalog and static helpers; optional provider/LED artifacts are explicit.
worker-bundle:
	./scripts/build-worker-bundle.sh

.PHONY: first-release-software-check first-release-bundle first-release-image-kit
# Worker core software only. Live provider/host/hardware observations are a
# separate operator gate; application publishing still requires release-check.
.PHONY: first-release-regular first-release-core-race first-release-full-race first-release-recovery
first-release-software-check: first-release-regular first-release-core-race first-release-recovery

first-release-regular: docs-check backup-artifacts
	mkdir -p "$(FIRST_RELEASE_EVIDENCE)"
	python3 scripts/test-worker-regular.py "$(FIRST_RELEASE_EVIDENCE)"
	python3 scripts/check-first-release-results.py "$(FIRST_RELEASE_EVIDENCE)/regular.jsonl"
	go vet ./...

first-release-core-race:
	python3 scripts/test-first-release-race.py "$(FIRST_RELEASE_EVIDENCE)"

first-release-full-race: export GOMAXPROCS ?= 4
first-release-full-race:
	python3 scripts/test_progress.py go "$(FIRST_RELEASE_EVIDENCE)/race.jsonl" -race -count=1 -timeout=$(RACE_TEST_TIMEOUT) ./...
	python3 scripts/check-first-release-results.py "$(FIRST_RELEASE_EVIDENCE)/race.jsonl" --profile race
	python3 scripts/check-first-release-results.py "$(FIRST_RELEASE_EVIDENCE)/race.jsonl" --profile installer
	python3 scripts/check-first-release-results.py "$(FIRST_RELEASE_EVIDENCE)/race.jsonl" --profile runtime

# Keep the separate 15-minute recovery budget even with the full native suite.
first-release-recovery:
	python3 scripts/test_progress.py go "$(FIRST_RELEASE_EVIDENCE)/recovery-native.jsonl" -race -tags=notificationintegration -count=1 -timeout=15m -run '^Test(ManagedRecoveryNativeExecutable|ManagedRecoveredTelegramDeliveryNative|BackupRecoveryActivationNativeHelper)$$' ./internal/backup ./internal/notification/install
	python3 scripts/check-first-release-results.py "$(FIRST_RELEASE_EVIDENCE)/recovery-native.jsonl" --profile recovery
	python3 scripts/test-worker-image-kit.py
	python3 scripts/test-first-release-results.py

# WORKER_BACKUP_IMAGE_AMD64/ARM64 must identify the verified immutable images.
# Optional preview artifacts are validated if provided, never mandatory here.
first-release-bundle:
	WORKER_BUNDLE_DIR="$(WORKER_BUNDLE_DIR)" WORKER_BUNDLE_PROFILE=core WORKER_BUNDLE_COMPLETE=1 ./scripts/build-worker-bundle.sh

# Requires the exact catalog image instances already present in local Podman.
# Exports archives beside the catalog; never pulls, pushes or loads an image.
first-release-image-kit: first-release-bundle
	python3 scripts/package-worker-images.py "$(WORKER_BUNDLE_DIR)"
	python3 scripts/package-worker-images.py "$(WORKER_BUNDLE_DIR)" --verify-only

.PHONY: test-worker-e2e-harness test-worker-e2e-harness-vm
# These gates own nested systemd realms; keep the release prerequisites serial.
.NOTPARALLEL: release-check release-check-all first-release-software-check
test-worker-e2e-harness:
	python3 scripts/test_progress.py time "$@" python3 scripts/test-worker-e2e-harness.py

# The VM uses its own kernel and does not change host inotify/cgroup limits.
test-worker-e2e-harness-vm: export DEPLOY_E2E_VM_KIT ?= $(E2E_RELEASE_KIT)
test-worker-e2e-harness-vm:
	DEPLOY_TEST_VM_HARNESS=1 DEPLOY_TEST_VM_SCHEDULE=1 python3 scripts/test_progress.py time "$@" ./scripts/test-deploy-vm-crash.sh
