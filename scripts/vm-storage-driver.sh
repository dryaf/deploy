#!/usr/bin/env bash
# Sourced inside the disposable VM harness. Every device lives in that VM.
vm_storage_test() {
 vm_ssh "env HOME=/home/podman DEPLOY_BACKUP_VM=isolated DEPLOY_BACKUP_VM_PHASE='${2:-}' DEPLOY_BACKUP_VM_FAULT='${fault:-eio}' /usr/local/bin/deploy-backup-vm.test -test.v -test.run '^$1\$' -test.timeout=3m"
}
vm_start
vm_root_ssh 'bash -se' <<'PREPARE'
test -f /etc/deploy-e2e-vm-owned
root=/home/podman/deploy-vm-storage
test ! -e "$root"
install -d -m 700 -o 1000 -g 1000 "$root" "$root/disk"
printf 'underlying mountpoint remains untouched\n' > "$root/disk/underlying-marker"
chown 1000:1000 "$root/disk/underlying-marker"
for kind in original replacement; do
 truncate -s 2G "$root/$kind.img"
 mkfs.ext4 -q -F "$root/$kind.img"
 losetup --find --show "$root/$kind.img" > "$root/$kind.loop"
done
loop=$(cat "$root/original.loop")
sectors=$(blockdev --getsz "$loop")
printf '0 %s linear %s 0\n' "$sectors" "$loop" > "$root/linear.table"
printf '0 %s error\n' "$sectors" > "$root/error.table"
dmsetup create deploy-e2e-archive < "$root/linear.table"
mount /dev/mapper/deploy-e2e-archive "$root/disk"
chown 1000:1000 "$root/disk"
chmod 700 "$root/disk"
PREPARE
vm_storage_test TestBackupVMStoragePrepare
vm_root_ssh 'bash -se' <<'FAULT'
test -f /etc/deploy-e2e-vm-owned
root=/home/podman/deploy-vm-storage
sync -f "$root/disk"
dmsetup suspend --noflush deploy-e2e-archive
dmsetup load deploy-e2e-archive < "$root/error.table"
dmsetup resume deploy-e2e-archive
if dd if=/dev/mapper/deploy-e2e-archive of=/dev/null bs=4096 count=1 iflag=direct 2> "$root/eio-probe.log"; then
 echo 'fault device unexpectedly readable' >&2
 exit 1
fi
grep -q 'Input/output error' "$root/eio-probe.log"
# This is the dedicated guest kernel, not the operator's host kernel.
echo 3 > /proc/sys/vm/drop_caches
FAULT
vm_storage_test TestBackupVMStorageIOFailure
vm_root_ssh 'bash -se' <<'DETACH'
test -f /etc/deploy-e2e-vm-owned
root=/home/podman/deploy-vm-storage
dmsetup suspend --noflush deploy-e2e-archive
dmsetup load deploy-e2e-archive < "$root/linear.table"
dmsetup resume deploy-e2e-archive
umount "$root/disk"
DETACH
vm_storage_test TestBackupVMStorageMissingMount
vm_root_ssh 'test -f /etc/deploy-e2e-vm-owned && mount "$(cat /home/podman/deploy-vm-storage/replacement.loop)" /home/podman/deploy-vm-storage/disk && chown 1000:1000 /home/podman/deploy-vm-storage/disk && chmod 700 /home/podman/deploy-vm-storage/disk'
vm_storage_test TestBackupVMStorageWrongDisk
vm_root_ssh 'test -f /etc/deploy-e2e-vm-owned && umount /home/podman/deploy-vm-storage/disk && mount /dev/mapper/deploy-e2e-archive /home/podman/deploy-vm-storage/disk'
vm_storage_test TestBackupVMStorageReconnect
echo 'PASS VM block-device EIO, absent mount, wrong filesystem and original archive reconnection (V+F)'

vm_root_ssh 'bash -se' <<'COPY_RECOVERY'
test -f /etc/deploy-e2e-vm-owned
root=/home/podman/deploy-vm-storage
install -d -m 700 -o 1000 -g 1000 "$root/copy"
truncate -s 2G "$root/copy.img"
mkfs.ext4 -q -F "$root/copy.img"
losetup --find --show "$root/copy.img" > "$root/copy.loop"
mount "$(cat "$root/copy.loop")" "$root/copy"
chown 1000:1000 "$root/copy"
chmod 700 "$root/copy"
cp -a "$root/disk/archive" "$root/disk/state" "$root/disk/fixture.db" "$root/copy/"
sync -f "$root/copy"
umount "$root/disk"
COPY_RECOVERY
vm_storage_test TestBackupVMCopiedFilesystemRecovery
vm_root_ssh 'test -f /etc/deploy-e2e-vm-owned && mount -o ro /dev/mapper/deploy-e2e-archive /home/podman/deploy-vm-storage/disk'
vm_storage_test TestBackupVMDisconnectedHistoricalCopy
echo 'PASS explicit copied-filesystem takeover and separately fenced historical disk (V+F)'

for fault in eio space; do
for phase in payload-synced control-checkpoint receipt-synced bundle-renamed attempt-indexing; do
 vm_root_ssh "env PHASE=$phase FAULT=$fault bash -se" <<'WRITE_PREPARE'
test -f /etc/deploy-e2e-vm-owned
root=/home/podman/deploy-vm-write-fault/$FAULT-$PHASE
test ! -e "$root"
install -d -m 700 -o 1000 -g 1000 "$root" "$root/disk"
truncate -s 2G "$root/device.img"
mkfs.ext4 -q -F "$root/device.img"
loop=$(losetup --find --show "$root/device.img")
printf '%s\n' "$loop" > "$root/device.loop"
sectors=$(blockdev --getsz "$loop")
printf '0 %s linear %s 0\n' "$sectors" "$loop" > "$root/linear.table"
printf '0 %s error\n' "$sectors" > "$root/error.table"
dmsetup create deploy-e2e-write < "$root/linear.table"
mount /dev/mapper/deploy-e2e-write "$root/disk"
chown 1000:1000 "$root/disk"
chmod 700 "$root/disk"
WRITE_PREPARE
 vm_storage_test TestBackupVMWriteFailure "$phase" > "$test_root/write-$fault-$phase.log" 2>&1 & write_pid=$!
 write_ready=0
 for ((attempt=0;attempt<90;attempt++)); do
  if vm_ssh "test -f /home/podman/deploy-vm-write-fault/$fault-$phase/ready.json"; then write_ready=1; break; fi
  if ! kill -0 "$write_pid" 2>/dev/null; then cat "$test_root/write-$fault-$phase.log"; wait "$write_pid"; exit 1; fi
  sleep 1
 done
 [[ $write_ready == 1 ]] || { cat "$test_root/write-$fault-$phase.log"; echo "Write boundary not reached: $phase" >&2; exit 1; }
 vm_root_ssh "env PHASE=$phase FAULT=$fault bash -se" <<'WRITE_FAULT'
test -f /etc/deploy-e2e-vm-owned
root=/home/podman/deploy-vm-write-fault/$FAULT-$PHASE
# All preceding operations are durably complete before making further device
# requests fail. The child resumes the unchanged production publication code.
sync -f "$root/disk"
if [[ $FAULT == eio ]]; then
dmsetup suspend --noflush deploy-e2e-write
dmsetup load deploy-e2e-write < "$root/error.table"
dmsetup resume deploy-e2e-write
if dd if=/dev/mapper/deploy-e2e-write of=/dev/null bs=4096 count=1 iflag=direct 2> "$root/eio-probe.log"; then
 echo 'write-fault device unexpectedly readable' >&2
 exit 1
fi
grep -q 'Input/output error' "$root/eio-probe.log"
else
 # Allocate as the actual writer UID, including every remaining usable block.
 # The healthy root filesystem retains coordination and diagnostic capacity.
 runuser -u podman -- python3 - "$root/disk/full-device" <<'FILL'
import errno, os, sys
fd = os.open(sys.argv[1], os.O_CREAT | os.O_EXCL | os.O_RDWR, 0o600)
offset = 0
step = 64 * 1024 * 1024
while step >= 4096:
    try:
        os.posix_fallocate(fd, offset, step)
        offset += step
    except OSError as error:
        if error.errno != errno.ENOSPC:
            raise
        step //= 2
try:
    os.posix_fallocate(fd, offset, 4096)
except OSError as error:
    assert error.errno == errno.ENOSPC, error
else:
    raise AssertionError('writer still has an allocatable filesystem block')
os.fsync(fd)
os.close(fd)
assert offset > 1024 * 1024 * 1024, offset
print('Confirmed real ENOSPC after allocating', offset, 'bytes')
FILL
fi
touch "$root/fault-active"
WRITE_FAULT
 write_status=0
 wait "$write_pid" || write_status=$?
 cat "$test_root/write-$fault-$phase.log"
 (( write_status == 0 )) || exit "$write_status"
 vm_root_ssh "env PHASE=$phase FAULT=$fault bash -se" <<'WRITE_REPAIR'
test -f /etc/deploy-e2e-vm-owned
root=/home/podman/deploy-vm-write-fault/$FAULT-$PHASE
if [[ $FAULT == eio ]]; then
dmsetup suspend --noflush deploy-e2e-write
dmsetup load deploy-e2e-write < "$root/linear.table"
dmsetup resume deploy-e2e-write
umount "$root/disk"
# Real journal errors may abort ext4. Repair only this owned disposable device;
# exit 1 means errors corrected, any stronger result remains a test failure.
repair_status=0
e2fsck -p /dev/mapper/deploy-e2e-write > "$root/fsck.log" 2>&1 || repair_status=$?
(( repair_status <= 1 )) || { cat "$root/fsck.log"; exit "$repair_status"; }
mount /dev/mapper/deploy-e2e-write "$root/disk"
else
 rm "$root/disk/full-device"
 sync -f "$root/disk"
fi
WRITE_REPAIR
 vm_storage_test TestBackupVMWriteFailureRecovery "$phase"
 vm_root_ssh "env PHASE=$phase FAULT=$fault bash -se" <<'WRITE_CLEANUP'
test -f /etc/deploy-e2e-vm-owned
root=/home/podman/deploy-vm-write-fault/$FAULT-$PHASE
umount "$root/disk"
dmsetup remove deploy-e2e-write
losetup -d "$(cat "$root/device.loop")"
rm "$root/device.img"
WRITE_CLEANUP
 echo "PASS actual publication/state write failure and exact recovery: $fault/$phase (V+F)"
done
done
