#!/usr/bin/env bash
# Real elapsed time and HTTP collection; never reduce production queue limits.
vm_start
vm_ssh "env HOME=/home/podman DEPLOY_MONITOR_VM=isolated /usr/local/bin/deploy-monitor-vm.test -test.v -test.run '^TestMonitorVMActualBackpressure\$' -test.timeout=30m"
echo 'PASS actual VM monitor queue saturation, continued collection and immutable backlog recovery (V+F)'
