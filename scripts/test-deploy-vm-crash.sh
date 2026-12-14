#!/usr/bin/env bash
# Builds a disposable bootable VM from the same pinned integration base.
set -euo pipefail
if [[ ${DEPLOY_TEST_VM_HARNESS:-0} == 1 && -z ${TMPDIR:-} ]]; then
 vm_work_root=$(cd -- "$(dirname -- "$0")/.." && pwd)/dist/e2e/vm-work
 mkdir -p "$vm_work_root"
 export TMPDIR="$vm_work_root"
fi
for tool in qemu-system-x86_64 qemu-img ssh; do command -v "$tool" >/dev/null; done
export DEPLOY_TEST_VM_CRASH=1
exec "$(dirname -- "$0")/test-image-deploy-isolated.sh"
