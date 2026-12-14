#!/usr/bin/env bash
set -euo pipefail
# This script is copied into disposable rootless outer containers only.
test -f /run/.containerenv
for attempt in {1..100}; do [[ -d /sys/fs/cgroup/init.scope ]] && break; sleep .1; done
echo $$ > /sys/fs/cgroup/init.scope/cgroup.procs
# The init cgroup exists before systemd necessarily opens its control socket.
# Wait for a real manager round trip before making the first configuration call.
manager_ready=0
for attempt in {1..100}; do
 if systemctl --system show-environment >/dev/null 2>&1; then manager_ready=1; break; fi
 sleep .1
done
[[ $manager_ready == 1 ]] || { echo 'System manager did not become available during bootstrap' >&2; exit 1; }
# Podman provides this isolated realm's DNS through /etc/resolv.conf. An
# optional resolved instance can intercept single-label aliases through NSS
# and refuse them even when that DNS server returns the correct address.
systemctl mask --now systemd-resolved.service
install -d -m 700 -o 1000 -g 1000 /home/podman/.ssh /home/podman/.config /home/podman/.config/containers /home/podman/.local /home/podman/.local/share /home/podman/.local/state
# Each server gets its own keys, even though both use one cached base image.
# The image may already have auto-started sshd with its build-time keys. Stop
# it before replacing them, so the daemon and the recorded trust agree even
# when multiple realms bootstrap concurrently.
systemctl stop sshd
rm -f /etc/ssh/ssh_host_*key /etc/ssh/ssh_host_*key.pub
ssh-keygen -A
printf '[storage]\ndriver="vfs"\n' > /home/podman/.config/containers/storage.conf
chown 1000:1000 /home/podman/.config/containers/storage.conf
mkdir -p /opt/deploy-e2e-helpers
mount -t tmpfs -o mode=0755,suid tmpfs /opt/deploy-e2e-helpers
cp /usr/bin/newuidmap /usr/bin/newgidmap /opt/deploy-e2e-helpers/
chmod 4755 /opt/deploy-e2e-helpers/newuidmap /opt/deploy-e2e-helpers/newgidmap
mount --bind /opt/deploy-e2e-helpers/newuidmap /usr/bin/newuidmap
mount --bind /opt/deploy-e2e-helpers/newgidmap /usr/bin/newgidmap
systemctl start systemd-logind
loginctl enable-linger podman
if ! systemctl start user@1000.service; then
 systemctl status user@1000.service --no-pager || true
 journalctl -u user@1000.service --no-pager -n 80 || true
 cat /proc/sys/fs/inotify/max_user_instances /proc/sys/fs/inotify/max_user_watches
 exit 1
fi
systemctl set-property user@1000.service CPUAccounting=yes MemoryAccounting=yes
systemctl restart user@1000.service
# systemctl can use the manager's private socket while the user D-Bus has
# failed. Managed command inspection needs both; expose that failure here.
if ! runuser -u podman -- env XDG_RUNTIME_DIR=/run/user/1000 DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus busctl --user list >/dev/null; then
 runuser -u podman -- env XDG_RUNTIME_DIR=/run/user/1000 journalctl --user -u dbus-broker.service -u dbus.socket --no-pager -n 40 || true
 exit 1
fi
systemctl start sshd
printf 'Disposable Deploy E2E host; never production qualification.\n' > /etc/deploy-e2e
