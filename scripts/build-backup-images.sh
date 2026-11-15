#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
BACKUP_DEBIAN_IMAGE=${BACKUP_DEBIAN_IMAGE:-$(python3 -c 'import json; print(json.load(open("packaging/backup-worker/base.lock.json"))["image"])')}
BACKUP_DEBIAN_SNAPSHOT=${BACKUP_DEBIAN_SNAPSHOT:-$(python3 -c 'import json; print(json.load(open("packaging/backup-worker/base.lock.json"))["snapshot"])')}
: "${BACKUP_IMAGE_NAME:?Set the local manifest name to build}"
[[ "$BACKUP_DEBIAN_IMAGE" =~ @sha256:[a-f0-9]{64}$ ]] || exit 1
[[ "$BACKUP_DEBIAN_SNAPSHOT" =~ ^[0-9]{8}T[0-9]{6}Z$ ]] || exit 1
read -r -a backup_arches <<< "${BACKUP_ARCHITECTURES:-amd64 arm64}"
(( ${#backup_arches[@]} > 0 )) || exit 1
for arch in "${backup_arches[@]}"; do
 [[ "$arch" == amd64 || "$arch" == arm64 ]] || { echo 'BACKUP_ARCHITECTURES accepts amd64 and arm64 only' >&2; exit 1; }
done
(cd dist/backup-worker && sha256sum --check SHA256SUMS)
context=$(mktemp -d "${TMPDIR:-/tmp}/deploy-backup-image.XXXXXXXX")
trap 'rm -rf -- "$context"' EXIT
mkdir -p "$context/dist/backup-worker"
cp dist/backup-worker/deploy-linux-amd64 dist/backup-worker/deploy-linux-arm64 "$context/dist/backup-worker/"
for arch in "${backup_arches[@]}"; do
 podman build --platform="linux/$arch" --build-arg TARGETARCH="$arch" --build-arg DEBIAN_IMAGE="$BACKUP_DEBIAN_IMAGE" --build-arg DEBIAN_SNAPSHOT="$BACKUP_DEBIAN_SNAPSHOT" --manifest "$BACKUP_IMAGE_NAME" --tag "$BACKUP_IMAGE_NAME-$arch" -f packaging/backup-worker/Containerfile "$context"
done
printf '%s\n' 'Local manifest built. Run the qualification/release gates before an explicit registry push.'
