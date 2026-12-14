#!/usr/bin/env bash
# Sourced only after the disposable VM image and private SSH keys are prepared.
vm_schedule_test() {
 local test_name=$1
 vm_ssh "env HOME=/home/podman XDG_RUNTIME_DIR=/run/user/1000 DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus DEPLOY_BACKUP_VM=isolated DEPLOY_VM_EXPECT_RUNS=${schedule_want:-0} /usr/local/bin/deploy-backup-vm.test -test.v -test.run '^$test_name\$' -test.timeout=3m"
}
vm_schedule_wait() {
 local attempt
 for attempt in {1..120}; do
  if vm_ssh "jq -e 'length == $schedule_want' /home/podman/deploy-vm-schedule/runs.json" >/dev/null 2>&1; then return 0; fi
  sleep 1
 done
 vm_ssh 'journalctl --user -u deploy-backup.service --no-pager -n 60' || true
 echo 'Scheduled capture deadline exceeded' >&2
 return 1
}
vm_rtc=2026-12-31T23:58:00
vm_start
vm_root_ssh "test -f /etc/deploy-e2e-vm-owned && date -u -s '2026-12-31 23:58:00'"
vm_schedule_test TestBackupSystemdCalendarIntegration
vm_schedule_test TestBackupVMSchedulePrepare
vm_root_ssh "test -f /etc/deploy-e2e-vm-owned && date -u -s '2027-01-01 00:02:00'"
schedule_want=1
vm_schedule_wait
vm_schedule_test TestBackupVMScheduleVerify
vm_power_cut
vm_rtc=2027-01-01T03:02:00
vm_start
schedule_want=2
vm_schedule_wait
vm_schedule_test TestBackupVMScheduleVerify
sleep 10
vm_schedule_test TestBackupVMScheduleVerify
vm_ssh 'env XDG_RUNTIME_DIR=/run/user/1000 DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus systemctl --user disable --now deploy-backup.timer'
echo 'PASS VM persistent production timer catches multiple missed hours once across power cut; exact SQLite restores and independent invocation/boot identities verified (V+F)'
