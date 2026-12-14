#!/usr/bin/env bash
# Only the dedicated VM's clock is changed. Every observation is a fresh process.
vm_clock_test() {
 vm_ssh "env HOME=/home/podman TMPDIR=/home/podman/deploy-clock-tmp DEPLOY_BACKUP_VM=isolated DEPLOY_VM_CLOCK_PHASE=${clock_phase:-prepare} /usr/local/bin/deploy-backup-vm.test -test.v -test.run '^$1\$' -test.timeout=3m"
}
vm_rtc=2027-01-02T00:00:00
vm_start
vm_ssh 'mkdir -m 700 /home/podman/deploy-clock-tmp'
vm_clock_test TestBackupVMClockPrepare
clock_baseline=$(vm_root_ssh 'test -f /etc/deploy-e2e-vm-owned && date +%s')
for clock_phase in backward forward restored; do
 case "$clock_phase" in
  backward) clock_target=$((clock_baseline-3600));;
  forward) clock_target=$((clock_baseline+3600));;
  restored) clock_target=$((clock_baseline+60));;
 esac
 vm_root_ssh "test -f /etc/deploy-e2e-vm-owned && date -u -s @$clock_target"
 vm_clock_test TestBackupVMClockObserve
done
vm_ssh "env HOME=/home/podman DEPLOY_MONITOR_VM=isolated /usr/local/bin/deploy-monitor-vm.test -test.v -test.run '^TestMonitorVMCPUBaselinePrepare\$' -test.timeout=2m"
vm_power_cut
vm_rtc=2027-01-02T00:02:00
vm_start
clock_phase=reboot
vm_clock_test TestBackupVMClockObserve
vm_ssh "env HOME=/home/podman DEPLOY_MONITOR_VM=isolated /usr/local/bin/deploy-monitor-vm.test -test.v -test.run '^TestMonitorVMCPUBaselineReboot\$' -test.timeout=2m"
vm_ssh "env HOME=/home/podman DEPLOY_MONITOR_VM=isolated /usr/local/bin/deploy-monitor-vm.test -test.v -test.run '^TestMonitorVMResourceThresholds\$' -test.timeout=3m"
echo 'PASS actual VM wall-clock rollback, forward step, restoration and reboot preserve notification uncertainty (V+F)'
