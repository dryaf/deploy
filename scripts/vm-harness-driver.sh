#!/usr/bin/env bash
# Run real concurrent nested realms under an independent VM kernel. This avoids
# consuming or changing the developer host's per-user inotify allowance.
vm_start
vm_ssh 'cd /home/podman/e2e-repo && git init -q && git add -f . && git -c user.name=Deploy-E2E -c user.email=e2e@localhost commit -qm isolated-candidate'
vm_ssh 'cd /home/podman/e2e-repo && env HOME=/home/podman XDG_RUNTIME_DIR=/run/user/1000 DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus python3 scripts/test-worker-e2e-harness.py --prepared-inputs /home/podman/e2e-inputs --kit /home/podman/e2e-inputs/kit' > "$test_root/e2e-harness.log" 2>&1 & harness_pid=$!
# Keep a bounded workflow and a visible progress stream while preserving the
# full child records from the VM before its disposable disk is removed.
for ((attempt=0;attempt<240;attempt++)); do
 if ! kill -0 "$harness_pid" 2>/dev/null; then break; fi
 if (( attempt % 6 == 0 )); then tail -4 "$test_root/e2e-harness.log"; fi
 sleep 10
done
if kill -0 "$harness_pid" 2>/dev/null; then
 kill -TERM "$harness_pid" 2>/dev/null || true
 echo 'VM harness exceeded 40-minute budget' >&2
 exit 1
fi
harness_status=0
wait "$harness_pid" || harness_status=$?
cat "$test_root/e2e-harness.log"
mkdir -p "$repo_dir/dist/e2e"
harness_evidence=$(mktemp -d "$repo_dir/dist/e2e/vm-harness-XXXXXXXX")
vm_ssh 'cd /home/podman/e2e-repo && tar -cf - --exclude="*-home" --exclude="*.oci.tar" --exclude="deploy" --exclude="todo" --exclude="fixture-admission" dist/e2e' > "$harness_evidence/records.tar"
cp "$test_root/e2e-harness.log" "$harness_evidence/run.log"
printf 'VM harness evidence: %s\n' "$harness_evidence"
(( harness_status == 0 )) || exit "$harness_status"
echo 'PASS independent-kernel concurrent realms and interrupted-harness cleanup (V+C)'
