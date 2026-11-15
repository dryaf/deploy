# Installs the deploy tool to ~/bin

BINARY_NAME=deploy
INSTALL_DIR=$(HOME)/bin
WORKER_BUNDLE_DIR?=dist/workers
FIRST_RELEASE_EVIDENCE?=dist/first-release-software-evidence
RACE_TEST_TIMEOUT?=90m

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
	go test -timeout=60m ./...
	go vet ./...

# Opt-in qualification after implementation; intentionally slower than test.
test-all: test
	# SQLite proof audits and crash/resume fixtures need more time under -race.
	# Match the bounded suite timeout in test-notification-worker-isolated.sh.
	go test -race -timeout=$(RACE_TEST_TIMEOUT) ./...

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
	./scripts/test-image-deploy-isolated.sh

.PHONY: test-deploy-vm-crash release-check

test-deploy-vm-crash:
	./scripts/test-deploy-vm-crash.sh

# General application publishing gate; worker core candidates use their separate
# software and operator-live contract below.
release-check: test-all test-image-deploy-isolated test-backup-worker-isolated test-notification-worker-isolated test-deploy-vm-crash

.PHONY: backup-artifacts backup-images test-backup-worker
backup-artifacts:
	./scripts/build-backup-artifacts.sh
backup-images: backup-artifacts
	./scripts/build-backup-images.sh
test-backup-worker:
	go test -race -run '^Test(Backup|ServerReference|ServerInventory|Inventory|InlineAndMixed|QuadletMetadata|SQLite|BoundedOutput|InstalledQuadletGenerator)' ./...

.PHONY: test-backup-worker-isolated
test-backup-worker-isolated:
	DEPLOY_TEST_BACKUP_WORKER=1 ./scripts/test-image-deploy-isolated.sh

.PHONY: test-notification-worker-isolated
test-notification-worker-isolated:
	./scripts/test-notification-worker-isolated.sh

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
first-release-software-check: docs-check backup-artifacts
	mkdir -p "$(FIRST_RELEASE_EVIDENCE)"
	go test -json -timeout=60m ./... > "$(FIRST_RELEASE_EVIDENCE)/regular.jsonl"
	python3 scripts/check-first-release-results.py "$(FIRST_RELEASE_EVIDENCE)/regular.jsonl"
	go vet ./...
	python3 scripts/test-first-release-race.py "$(FIRST_RELEASE_EVIDENCE)"
	go test -race -json -tags=notificationintegration -count=1 -timeout=15m -run '^Test(ManagedRecoveryNativeExecutable|ManagedRecoveredTelegramDeliveryNative|BackupRecoveryActivationNativeHelper)$$' ./internal/backup ./internal/notification/install > "$(FIRST_RELEASE_EVIDENCE)/recovery-native.jsonl"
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
