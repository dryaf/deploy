#!/usr/bin/env python3
"""Three disposable Linux servers, real CLI/SSH/systemd/Podman/SQLite.

No production inventory or credentials are read. Run directories are retained as
evidence; --keep retains the containers for inspection. This is software E2E
evidence, never hardware/provider live qualification.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import platform
import shlex
import shutil
import signal
import socket
import subprocess
import sys
import tempfile
import time
import traceback
import urllib.request
from e2e.regressions import RegressionScenarios
from e2e.catalog import CatalogScenarios
from e2e.deployment import DeploymentScenarios
from e2e.monitoring import MonitoringScenarios
from e2e.reporting import ReportingScenarios
from e2e.browser import Browser
from e2e.endurance import EnduranceScenarios
from e2e.commands import CommandScenarios
from e2e.recovery_upgrade import RecoveryUpgradeScenarios
from e2e.capacity import CapacityScenarios

ROOT = Path(__file__).resolve().parents[1]

BASE_PHASES = ("prepare", "application", "administrator_ssh", "provider_diagnostic", "workers", "enrollment_and_activation")
FRESH_PHASES = BASE_PHASES[:4] + ("fresh_rootless_prerequisites",) + BASE_PHASES[4:]
FULL_PHASES = FRESH_PHASES + (
    "mixed_archive_generations",
    "host_prerequisite_refusals", "retained_state_schema", "declaration_boundaries", "source_network_partitions", "artifact_refusals", "missing_runtime_image", "lifecycle_lost_acknowledgements", "source_protocol", "inventory_classification", "alias_retargeting", "ssh_host_key_change", "release_updates", "registry_deployments",
    "sqlite_formats", "large_dataset_restore", "snapshot_limits", "unsafe_source_files", "source_discovery_race", "interrupted_transfers", "concurrent_sqlite",
    "capture_failures", "capture_resource_exhaustion", "monitor_boundaries", "monitoring_probes", "monitoring_disk_thresholds", "monitoring_history_limits", "monitoring_blocked_inspection", "monitoring_history_repair", "restore_and_failures", "archive_boundaries",
    "readonly_archive", "archive_write_faults", "archive_listing", "archive_authority_faults", "restore_destination_refusals", "restore_wire_failures", "restore_checker_adversaries", "restore_checker_images", "retention_reader", "retention_concurrency", "retention_uncertainty", "multiple_sources", "capacity_and_retention",
    "worker_restart", "independent_heartbeat", "foreign_unit_refusals", "restricted_monitor_access", "sandbox_contracts", "web_listener_refusals", "dashboard", "scheduled_captures", "scheduled_capture_overlap", "automatic_pause_expiry", "lifecycle", "replacement_worker")
PROFILES = {
    "full": FULL_PHASES,
    "freshrecovery": FRESH_PHASES + ("mixed_archive_generations",),
    "smoke": BASE_PHASES,
    "storage": BASE_PHASES + ("release_updates", "restore_and_failures", "archive_boundaries", "readonly_archive", "archive_write_faults", "archive_listing", "archive_authority_faults", "restore_destination_refusals", "restore_wire_failures"),
    "archive": BASE_PHASES + ("archive_listing", "archive_authority_faults", "restore_destination_refusals", "restore_wire_failures"),
    "retention": BASE_PHASES + ("retention_reader", "retention_concurrency", "retention_uncertainty"),
    "maintenance": BASE_PHASES + ("foreign_unit_refusals", "sandbox_contracts", "retention_reader", "scheduled_captures"),
    "security": BASE_PHASES + ("ssh_host_key_change", "foreign_unit_refusals", "restricted_monitor_access", "sandbox_contracts", "web_listener_refusals", "restore_destination_refusals"),
    "boundaries": BASE_PHASES + ("monitoring_probes", "archive_listing", "archive_authority_faults", "restore_destination_refusals", "restore_wire_failures", "foreign_unit_refusals", "retention_reader", "scheduled_captures"),
    "capture": BASE_PHASES + ("source_protocol", "release_updates", "sqlite_formats", "snapshot_limits", "unsafe_source_files", "source_discovery_race", "interrupted_transfers", "concurrent_sqlite", "capture_failures"),
    "browser": BASE_PHASES + ("multiple_sources", "web_listener_refusals", "dashboard"),
    "deployment": BASE_PHASES + ("release_updates", "registry_deployments"),
    "recoveryboundaries": BASE_PHASES + ("registry_deployments", "multiple_sources", "dashboard"),
    "installation": BASE_PHASES + ("missing_runtime_image", "parallel_instances"),
    "instances": BASE_PHASES + ("parallel_instances",),
    "monitoring": BASE_PHASES + ("monitor_boundaries", "monitoring_probes", "monitoring_disk_thresholds", "monitoring_history_limits", "monitoring_blocked_inspection", "monitoring_history_repair"),
    "schedule": BASE_PHASES + ("scheduled_captures", "scheduled_capture_overlap", "automatic_pause_expiry"),
    "custompaths": ("prepare", "application", "administrator_ssh", "custom_path_declaration", "provider_diagnostic", "workers", "enrollment_and_activation", "custom_paths_restart"),
    "network": BASE_PHASES + ("host_prerequisite_refusals", "retained_state_schema", "declaration_boundaries", "source_network_partitions"),
    "retirement": BASE_PHASES + ("restore_and_failures", "multiple_sources", "capacity_and_retention", "worker_restart", "lifecycle", "replacement_worker"),
    "resilience": BASE_PHASES + ("missing_runtime_image", "lifecycle_lost_acknowledgements", "monitoring_disk_thresholds", "monitoring_history_limits", "foreign_unit_refusals"),
    "restorecheckers": BASE_PHASES + ("restore_checker_adversaries",),
    "data": BASE_PHASES + ("sqlite_formats", "large_dataset_restore"),
    "capacity": BASE_PHASES + ("capacity_objectives",),
    "resources": BASE_PHASES + ("capture_resource_exhaustion",),
    "heartbeat": BASE_PHASES + ("independent_heartbeat",),
    "reporting": ("prepare", "application", "administrator_ssh", "provider_diagnostic", "reporting_workers", "gateway_peer_isolation", "shared_contract_refusals", "monitoring_policy_identity", "managed_reporting", "gateway_outage_backlog", "gateway_protocol_boundaries", "gateway_storage_unavailable", "managed_provider_faults", "gateway_sigkill_after_acceptance", "browser_receipt_window"),
    "receipts": ("prepare", "application", "administrator_ssh", "provider_diagnostic", "reporting_workers", "managed_reporting", "browser_receipt_window"),
    "commands": ("prepare", "application", "administrator_ssh", "provider_fixture", "command_workers", "command_provider_roundtrip", "command_provider_refusals", "command_mutation_replay", "interrupted_helper_upgrade", "command_withdraw_queued_authority"),
    "expansion": BASE_PHASES + ("inventory_classification", "restore_checker_images", "restore_wire_failures", "lifecycle_lost_acknowledgements"),
    "soak": ("prepare", "application", "administrator_ssh", "provider_diagnostic", "reporting_workers", "endurance"),
}


def source_digest(root=ROOT):
    paths = subprocess.check_output(["git", "ls-files", "--cached", "--others", "--exclude-standard", "-z"], cwd=root).split(b"\0")
    candidate = hashlib.sha256()
    for raw in sorted(set(paths) - {b""}):
        path = root / os.fsdecode(raw)
        # An unstaged deletion still appears in the index. The exported
        # source and the VM's fresh Git index contain only surviving paths.
        try:
            path.lstat()
        except FileNotFoundError:
            continue
        candidate.update(raw + b"\0")
        if path.is_symlink():
            candidate.update(os.fsencode(os.readlink(path)))
        elif path.is_file():
            with path.open("rb") as stream:
                candidate.update(hashlib.file_digest(stream, "sha256").digest())
        else:
            raise ValueError(f"Unsupported source entry: {path}")
    return candidate.hexdigest()


def exact_kit_identity(kit):
    """Bind the host build and the target import to the same distribution."""
    workers = kit / "workers"
    subprocess.run([sys.executable, ROOT / "scripts/package-worker-images.py", workers, "--verify-only"], check=True)
    inventory = json.loads((kit / "SOURCE-INVENTORY.json").read_text())
    catalog = (workers / "catalog.json").read_bytes()
    entry = json.loads(catalog)["linux"]["amd64"]
    images = json.loads((workers / "images.json").read_text())
    image = images["images"]["amd64"]
    if hashlib.sha256(catalog).hexdigest() != images["catalog_sha256"] or image["reference"] != entry["backup_image"]:
        raise ValueError("Kit catalog and image metadata disagree")
    with (kit / "deploy-linux-amd64").open("rb") as stream:
        if hashlib.file_digest(stream, "sha256").hexdigest() != entry["helper"]["sha256"]:
            raise ValueError("Packaged operator and helper differ")
    return {"source_sha256": inventory["source_sha256"], "operator_sha256": entry["helper"]["sha256"],
            "backup_image": image["reference"], "archive_sha256": image["sha256"],
            "catalog_sha256": images["catalog_sha256"], "architecture": "x86_64"}


def check_kit_identity(candidate, expected):
    for field, value in expected.items():
        if candidate.get(field) != value:
            raise ValueError("Candidate differs from the release kit: " + field)


class E2EInterrupted(BaseException):
    """Cancellation must bypass polling and subprocess EINTR retry handlers."""


class Scenario(RegressionScenarios, CatalogScenarios, DeploymentScenarios, MonitoringScenarios, ReportingScenarios, EnduranceScenarios, CommandScenarios, CapacityScenarios, RecoveryUpgradeScenarios):
    def __init__(self, args):
        self.args = args
        parent = ROOT / "dist" / "e2e"
        parent.mkdir(parents=True, exist_ok=True)
        # Nested rootless homes contain subordinate-UID files. Keep Go's ./...
        # package discovery out of generated evidence, including retained demos.
        module = parent / "go.mod"
        if not module.exists():
            module.write_text("module deploy-e2e-evidence\n")
        self.root = Path(tempfile.mkdtemp(prefix="worker-", dir=parent))
        # tempfile may emit underscores that OCI archive transports reject.
        self.name = "deploy-e2e-" + self.root.name.removeprefix("worker-").encode().hex()
        self.containers = []
        self.results = []
        self.completed_phases = []
        self.counter = 0
        self.network = False
        self.backup_tag = None
        self.started = time.monotonic()
        self.cleanup_results = []
        self.candidate = {"commit": subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip(),
                          "source_sha256": source_digest(), "architecture": platform.machine()}
        self.operator = "/home/podman/operator"
        self.userenv = ["--user", "1000:1000", "--env", "HOME=/home/podman", "--env", "XDG_RUNTIME_DIR=/run/user/1000", "--env", "DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus"]
        print(f"E2E evidence: {self.root}", flush=True)

    def command(self, argv, *, cwd=None, input=None, timeout=180, check=True):
        self.counter += 1
        log = self.root / f"{self.counter:03d}-{Path(str(argv[0])).name}.log"
        heading = "$ " + shlex.join([str(x) for x in argv]) + "\n"
        try:
            arguments = [str(x) for x in argv]
            with subprocess.Popen(arguments, cwd=cwd or ROOT,
                                  stdin=subprocess.PIPE if input is not None else None,
                                  text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT) as process:
                try:
                    output, _ = process.communicate(input=input, timeout=timeout)
                except E2EInterrupted:
                    # Killing a Podman client in the middle of namespace
                    # creation can leave its shared runtime inconsistent even
                    # after the run-owned containers have been removed. Let
                    # this one bounded operation settle, then report the
                    # interruption and clean up the owned realm normally.
                    try:
                        output, _ = process.communicate(timeout=30)
                    except subprocess.TimeoutExpired:
                        process.terminate()
                        try:
                            output, _ = process.communicate(timeout=5)
                        except subprocess.TimeoutExpired:
                            process.kill()
                            output, _ = process.communicate()
                    log.write_text(heading + (output or '') + '\nRunner interrupted; owned command settled before cleanup\n')
                    raise
                finally:
                    if process.poll() is None:
                        process.kill()
                        process.communicate()
                result = subprocess.CompletedProcess(arguments, process.returncode, output)
        except subprocess.TimeoutExpired as error:
            output = error.stdout or b""
            if isinstance(output, bytes):
                output = output.decode(errors="replace")
            log.write_text(heading + output + f"\nTimed out after {timeout}s\n")
            raise RuntimeError(f"Command timed out after {timeout}s; {log}") from error
        log.write_text(heading + result.stdout)
        if check and result.returncode:
            raise RuntimeError(f"Command failed ({result.returncode}); {log}\n{result.stdout[-8000:]}")
        return result

    def podman(self, *argv, **kwargs):
        return self.command(["podman", "--remote=false", *argv], **kwargs)

    def remote(self, role, *argv, root=False, **kwargs):
        return self.podman("exec", "-i", *( [] if root else self.userenv), self.name + "-" + role, *argv, **kwargs)

    def cli(self, *argv, **kwargs):
        if argv[:2] == ("monitor-worker", "apply"):
            # A live collector owns the short operation lease while sampling.
            # Retry only that explicit pre-mutation refusal with identical
            # inputs; every other failure retains normal command semantics.
            deadline = time.monotonic() + 30
            while True:
                result = self.remote("worker", self.operator + "/deploy", "--servers", self.operator + "/server.yaml", *argv,
                                     **{**kwargs, "check": False})
                if result.returncode and "validate request: monitor operation already running" in result.stdout:
                    if time.monotonic() >= deadline:
                        raise RuntimeError("monitor apply could not obtain its operation lease within 30s")
                    time.sleep(.25)
                    continue
                if result.returncode and kwargs.get("check", True):
                    raise RuntimeError("monitor apply failed: " + result.stdout)
                return result
        return self.remote("worker", self.operator + "/deploy", "--servers", self.operator + "/server.yaml", *argv, **kwargs)

    def data(self, *argv):
        return json.loads(self.cli("--json", *argv).stdout)

    def record(self, name, **details):
        self.results.append({"name": name, "status": "passed", "phase": getattr(self, "phase", None),
                             "elapsed_seconds": round(time.monotonic() - self.started, 3), **details})
        self.report("running")
        print("PASS " + name, flush=True)

    def report(self, status, error=None):
        self.last_status, self.last_error = status, error
        (self.root / "results.json").write_text(json.dumps({"version": 1, "status": status,
            "candidate": self.candidate, "cleanup": self.cleanup_results,
            "profile": self.args.profile, "selected_phases": list(PROFILES[self.args.profile]),
            "completed_phases": self.completed_phases,
            "omitted_phases": [phase for phase in FULL_PHASES if phase not in PROFILES[self.args.profile]],
            "scope": "local container E2E; no Pi, physical power-loss, or live provider qualification",
            "results": self.results, "error": error, "containers": self.containers,
            "network": self.name, "kept": self.args.keep,
            "todo_url": getattr(self, "url", None),
            "dashboard_url": getattr(self, "dashboard_url", None)}, indent=2) + "\n")

    def copy(self, path, role, target):
        self.podman("cp", path, self.name + "-" + role + ":" + target)

    def start_server(self, role):
        known = []
        home = self.root / (role + "-home")
        home.mkdir(mode=0o700)
        self.podman("unshare", "chown", "1000:1000", home)
        name = self.name + "-" + role
        # Register ownership before creation so interruption during podman run
        # cannot leave an unrecorded container.
        self.containers.append(name)
        self.podman("run", "-d", "--name", name, "--hostname", role,
                    "--image-volume=ignore",
                    "--privileged", "--cgroupns=private", "--systemd=always",
                    "--network", self.name, "--network-alias", role,
                    "--volume", str(home) + ":/home/podman:rw",
                    "--publish", "127.0.0.1::22", "--publish", "127.0.0.1::8080",
                    self.host_image)
        state = json.loads(self.podman("inspect", "--format", "{{json .State}}", name).stdout)
        if not state["Running"]:
            raise RuntimeError(f"Disposable systemd server {name} exited before bootstrap (exit {state['ExitCode']}). Inspect its logs and host process/inotify limits; stop older E2E demos before retrying.")
        self.remote(role, "/usr/local/bin/deploy-e2e-bootstrap", root=True)
        self.copy(self.root / "admin-key.pub", role, "/home/podman/.ssh/authorized_keys")
        self.remote(role, "chown", "1000:1000", "/home/podman/.ssh/authorized_keys", root=True)
        self.remote(role, "chmod", "600", "/home/podman/.ssh/authorized_keys", root=True)
        public = self.remote(role, "cat", "/etc/ssh/ssh_host_ed25519_key.pub", root=True).stdout.split()
        known.append(f"{role} {public[0]} {public[1]}")
        ssh_port = self.podman("port", name, "22/tcp").stdout.strip().split(":")[-1]
        http_port = self.podman("port", name, "8080/tcp").stdout.strip().split(":")[-1]
        self.ports[role] = {"ssh": int(ssh_port), "http": int(http_port)}
        known.append(f"[127.0.0.1]:{ssh_port} {public[0]} {public[1]}")
        if role == "worker":
            known.append(f"127.0.0.1 {public[0]} {public[1]}")
        return known

    def build_executable(self, package, output):
        prepared = getattr(self.args, 'prepared_inputs', None)
        if prepared:
            manifest = json.loads((prepared/'inputs.json').read_text())
            if manifest['source_sha256'] != self.candidate['source_sha256']:
                raise RuntimeError('Prepared executables belong to a different source candidate')
            source = prepared / output.name
            if hashlib.sha256(source.read_bytes()).hexdigest() != manifest['executables'][output.name]:
                raise RuntimeError('Prepared executable checksum mismatch: '+output.name)
            shutil.copy2(source, output)
        else:
            self.command(['env','CGO_ENABLED=0','go','build','-trimpath','-buildvcs=false','-ldflags=-buildid=',
                          '-o',output,package],timeout=300)

    def prepare_backup_image(self):
        if self.args.exact_kit:
            kit = self.args.exact_kit.resolve()
            expected = exact_kit_identity(kit)
            self.backup_image = expected["backup_image"]
            archive = "backup-amd64-" + self.backup_image.rsplit(":", 1)[1] + ".oci.tar"
            target = self.root / "backup.oci.tar"
            shutil.copyfile(kit / "workers" / archive, target)
            with target.open("rb") as stream:
                self.candidate["archive_sha256"] = hashlib.file_digest(stream, "sha256").hexdigest()
            self.candidate["catalog_sha256"] = expected["catalog_sha256"]
            check_kit_identity(dict(self.candidate, backup_image=self.backup_image), expected)
            return

        backup_tag = "localhost/" + self.name + "-backup:latest"
        self.backup_tag = backup_tag
        if self.args.kit:
            kit = self.args.kit.resolve()
            image = json.loads((kit / "workers/images.json").read_text())["images"]["amd64"]
            archive = kit / "workers" / image["file"]
            with archive.open("rb") as stream:
                archive_digest = hashlib.file_digest(stream, "sha256").hexdigest()
            if archive_digest != image["sha256"]:
                raise RuntimeError("Backup base archive checksum mismatch")
            self.podman("load", "--input", archive, timeout=300)
            (self.root / "Containerfile.backup").write_text(f"FROM {image['reference']}\nCOPY deploy /usr/local/bin/deploy\n")
            self.podman("build", "--timestamp", "0", "-t", backup_tag, "-f", self.root / "Containerfile.backup", self.root, timeout=300)
        else:
            # A fresh checkout needs no release bundle: use the production
            # runtime recipe and its committed Debian digest/snapshot lock.
            lock = json.loads((ROOT / "packaging/backup-worker/base.lock.json").read_text())
            context = self.root / "runtime-context"
            artifacts = context / "dist/backup-worker"
            artifacts.mkdir(parents=True)
            shutil.copy2(self.root / "deploy", artifacts / "deploy-linux-amd64")
            self.podman("build", "--timestamp", "0", "-t", backup_tag, "--build-arg", "TARGETARCH=amd64",
                        "--build-arg", "DEBIAN_IMAGE=" + lock["image"],
                        "--build-arg", "DEBIAN_SNAPSHOT=" + lock["snapshot"],
                        "-f", ROOT / "packaging/backup-worker/Containerfile", context, timeout=600)
        digest = self.podman("image", "inspect", "--format", "{{.Digest}}", backup_tag).stdout.strip()
        self.backup_image = backup_tag.split(":")[0] + "@" + digest
        self.podman("image", "inspect", self.backup_image)
        self.podman("save", "--format", "oci-archive", "--output", self.root / "backup.oci.tar", backup_tag, timeout=300)

    def prepare(self):
        if platform.system() != "Linux" or platform.machine() != "x86_64" or os.getuid() == 0:
            raise RuntimeError("This first E2E profile requires rootless amd64 Linux with systemd/cgroup v2.")
        if self.command(["stat", "-f", "-c", "%T", self.root]).stdout.strip() != "ext2/ext3":
            raise RuntimeError("The test run directory must be on ext4 for the real backup archive checks.")
        # Keep builds in the normal module, without changing the candidate kit.
        for package, output in [("./cmd/deploy", "deploy"), ("./examples/e2e-todo", "todo")]:
            self.build_executable(package, self.root / output)
        self.candidate["operator_sha256"] = hashlib.sha256((self.root / "deploy").read_bytes()).hexdigest()
        self.command(["ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", self.root / "admin-key"])
        self.host_image = 'localhost/deploy-e2e-host:local'
        if self.args.prepared_inputs:
            manifest = json.loads((self.args.prepared_inputs/'inputs.json').read_text())
            archive = self.args.prepared_inputs/'host-image.oci.tar'
            with archive.open('rb') as stream:
                if hashlib.file_digest(stream,'sha256').hexdigest()!=manifest['host_archive_sha256']:
                    raise RuntimeError('Prepared host image checksum mismatch')
            self.host_image = manifest['host_image']
            if self.podman('image','exists',self.host_image,check=False).returncode!=0:
                self.podman('load','--input',archive,timeout=300)
            assert self.podman('image','inspect',self.host_image,'--format','{{.Id}}').stdout.strip()==self.host_image
        else:
            self.podman("build", "-t", self.host_image, "-f", ROOT / "scripts/e2e/Containerfile", ROOT / "scripts/e2e", timeout=600)
        self.prepare_backup_image()
        self.network = True
        self.podman("network", "create", "--internal", self.name)
        known = []
        self.ports = {}
        for role in ["app", "app2", "worker"]:
            known.extend(self.start_server(role))
        (self.root / "known_hosts").write_text("\n".join(known) + "\n")
        operator = self.root / "operator"
        (operator / "workers").mkdir(parents=True)
        for name in ["deploy", "admin-key", "known_hosts"]:
            shutil.copy2(self.root / name, operator / name)
        shutil.copy2(self.root / "deploy", operator / "workers/deploy")
        catalog = {"version": 1, "release": self.name, "linux": {"amd64": {
            "helper": {"file": "deploy", "sha256": hashlib.sha256((self.root / "deploy").read_bytes()).hexdigest()},
            "backup_image": self.backup_image}}}
        (operator / "workers/catalog.json").write_text(json.dumps(catalog))
        self.inventory = {"version": 3, "servers": {
            "app": {"host": "app", "user": "podman", "ssh_key": self.operator + "/admin-key", "ssh_known_hosts": self.operator + "/known_hosts"},
            "app2": {"host": "app2", "user": "podman", "ssh_key": self.operator + "/admin-key", "ssh_known_hosts": self.operator + "/known_hosts"},
            "worker": {"host": "127.0.0.1", "user": "podman", "ssh_key": self.operator + "/admin-key", "ssh_known_hosts": self.operator + "/known_hosts",
                "backup_worker": {"sources": ["app"], "schedule": "hourly", "notifications": {"enabled": False},
                    "max_run_time": "30s", "max_snapshot_bytes": 64 << 20,
                    "timeouts": {"connect": "3s", "inventory": "10s", "snapshot": "15s", "transfer": "15s", "verify": "15s", "shutdown_grace": "3s"}},
                "monitor_worker": {"targets": ["app"], "interval": "5s", "timeout": "2s", "stale_after": "30s",
                    "failure_count": 2, "recovery_count": 2, "host_thresholds": {}, "notifications": {"enabled": False},
                    "probes": {"todo-http": {"kind": "http", "url": "http://app:8080/healthz"},
                               "todo-service": {"kind": "service", "server": "app", "unit": "todo-e2e.service"}}}}}}
        if self.args.profile in ("reporting", "receipts", "soak"):
            declaration = self.inventory["servers"]["worker"]
            declaration["backup_worker"]["notifications"] = {"worker": "worker", "route": "alerts"}
            declaration["monitor_worker"]["notifications"] = {"worker": "worker", "route": "alerts"}
            declaration["notification_worker"] = {"providers": {"telegram": {"token_file": self.operator + "/token", "chat_id_file": self.operator + "/chat"}}}
            if self.args.profile == "soak":
                declaration["backup_worker"]["retention"] = {"keep_last": 3}
        if {"scheduled_captures", "reporting_workers", "command_workers"} & set(PROFILES[self.args.profile]):
            self.build_executable(ROOT / 'scripts/e2e/fixture-admission.go', operator / 'fixture-admission')
            (operator / "e2e-id").write_text(self.name)
        (operator / "server.yaml").write_text(json.dumps(self.inventory, indent=2))
        self.copy(operator, "worker", self.operator)
        self.remote("worker", "chown", "-R", "1000:1000", self.operator, root=True)
        self.copy(self.root / "backup.oci.tar", "worker", "/tmp/backup.oci.tar")
        self.remote("worker", "podman", "load", "--input", "/tmp/backup.oci.tar", timeout=300)
        # OCI export can convert media types/compression and change the manifest
        # digest. Pin what the target actually imported, never the old build ID.
        imported = self.remote("worker", "podman", "image", "inspect", "--format", "{{.Digest}}",
                               self.backup_tag or self.backup_image).stdout.strip()
        if self.args.exact_kit and imported != self.backup_image.rsplit("@", 1)[1]:
            raise ValueError("Imported image digest differs from the release kit")
        self.backup_image = self.backup_image.rsplit("@", 1)[0] + "@" + imported
        self.candidate["backup_image"] = self.backup_image
        catalog["linux"]["amd64"]["backup_image"] = self.backup_image
        (operator / "workers/catalog.json").write_text(json.dumps(catalog))
        self.copy(operator / "workers/catalog.json", "worker", self.operator + "/workers/catalog.json")
        self.remote("worker", "chown", "1000:1000", self.operator + "/workers/catalog.json", root=True)
        self.remote("worker", "podman", "run", "--rm", "--pull=never", "--network=none", "--userns=keep-id", "--user=1000:1000", "--cap-drop=all", "--security-opt=no-new-privileges", "--security-opt=seccomp=unconfined", "--security-opt=unmask=/proc/*", "--read-only", "--tmpfs=/tmp:rw,size=128m", "--memory=512m", "--pids-limit=256", "--entrypoint=/usr/local/bin/deploy", self.backup_image, "__worker_selftest")
        self.cli("validate", "--server")
        self.cli("workers", "check", "worker")
        self.record("real SSH and rootless server prerequisites")

    def application(self):
        project = self.root / "project"
        project.mkdir()
        (project / ".fixture").mkdir()
        shutil.copy2(self.root / "todo", project / ".fixture/todo")
        for name in ["deploy.yaml", "Dockerfile.vps"]:
            shutil.copy2(ROOT / "examples/e2e-todo" / name, project / name)
        (project / ".gitignore").write_text(".fixture/\nbuild/\n.deploy/\n")
        self.copy(project, "worker", self.operator + "/project")
        self.remote("worker", "chown", "-R", "1000:1000", self.operator + "/project", root=True)
        self.remote("worker", "bash", "-c", "set -eu; cd /home/podman/operator/project; git init -q; git add .; git -c user.name=Deploy-E2E -c user.email=e2e@localhost commit -qm fixture; git tag v0.0.1; ../deploy --servers ../server.yaml release v0.0.1 test", timeout=300)
        self.check_application()

    def check_application(self):
        self.url = f"http://127.0.0.1:{self.ports['app']['http']}"
        health = self.http("/healthz")
        assert health["status"] == "ok", health
        todo = self.http("/api/todos", {"title": "Restore this exact task from the worker archive: " + self.name})
        self.http("/api/todos/" + str(todo["id"]), {"done": True}, method="PATCH")
        self.expected = self.http("/api/todos")
        (self.root / "expected-todos.json").write_text(json.dumps(self.expected))
        self.remote("app", "systemctl", "--user", "restart", "todo-e2e.service")
        self.poll(lambda: self.http("/api/todos") == self.expected, 30)
        self.record("public release CLI deploys the todo app; SQLite data survives restart")
        digest = self.remote("app", "podman", "image", "inspect", "--format", "{{.Digest}}", "localhost/todo-e2e:latest").stdout.strip()
        self.todo_image = "localhost/todo-e2e@" + digest
        self.remote("app", "podman", "save", "--format", "oci-archive", "--output", "/tmp/todo.oci.tar", "localhost/todo-e2e:latest")
        self.podman("cp", self.name + "-app:/tmp/todo.oci.tar", self.root / "todo.oci.tar")
        self.copy(self.root / "todo.oci.tar", "worker", "/tmp/todo.oci.tar")
        self.remote("worker", "podman", "load", "--input", "/tmp/todo.oci.tar")
        imported = self.remote("worker", "podman", "image", "inspect", "--format", "{{.Digest}}", "localhost/todo-e2e:latest").stdout.strip()
        self.todo_image = "localhost/todo-e2e@" + imported
        self.inventory["servers"]["worker"]["backup_worker"]["restore_checks"] = [{"source":"app", "instance":"todo-e2e", "image":self.todo_image, "command":["/todo", "--verify-restore"], "timeout":"30s"}]
        self.save_inventory()

    def save_inventory(self):
        path = self.root / "operator/server.yaml"
        path.write_text(json.dumps(self.inventory, indent=2))
        self.copy(path, "worker", self.operator + "/server.yaml")
        self.remote("worker", "chown", "1000:1000", self.operator + "/server.yaml", root=True)

    def http(self, path, data=None, method=None):
        request = urllib.request.Request(self.url + path, data=json.dumps(data).encode() if data is not None else None,
                                         headers={"Content-Type": "application/json"}, method=method)
        with urllib.request.urlopen(request, timeout=5) as response:
            raw = response.read()
            return json.loads(raw) if raw else None

    def poll(self, predicate, timeout=60):
        deadline = time.monotonic() + timeout
        last = None
        while time.monotonic() < deadline:
            try:
                if predicate():
                    return
            except Exception as error:
                last = error
            time.sleep(1)
        raise RuntimeError(f"Condition did not become true within {timeout}s; last error: {last}")

    def workers(self):
        self.cli("backup-worker", "apply", "worker", timeout=300)
        self.cli("monitor-worker", "apply", "worker", timeout=300)
        self.baseline = self.capture()[0]
        self.baseline_rows = list(self.expected)
        self.record("worker captures an enrolled SQLite database over restricted SSH", worker_id=self.runtime()["worker_id"], archive_id=self.runtime()["archive_id"])
        for _ in range(3):
            self.cli("monitor-worker", "run", "worker")
            time.sleep(5)
        self.cli("monitor-worker", "qualify", "worker")
        self.cli("monitor-worker", "activate", "worker")
        self.record("monitor collects real host, HTTP and service observations and activates")

    def restore_and_failures(self):
        listing = self.archive()
        assert listing["complete"] and len(listing["entries"]) >= 1, listing
        snapshot = self.baseline["backup_id"]
        # Heavy verification requires a fresh independent host observation even
        # while backup scheduling remains staged for manual hardware qualification.
        self.remote("worker", "systemctl", "--user", "start", "deploy-backup-health.service")
        until = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(time.time() + 3600))
        self.cli("backup-worker", "pause", "--until", until, "worker")
        try:
            before = self.backup_status()["run"]["id"]
            self.reject("backup-worker", "run", "worker")
            assert self.backup_status()["run"]["id"] == before
            self.cli("backup-worker", "verify", "--backup", snapshot, "--full", "worker")
            self.cli("backup-worker", "restore-check", "--source", "app", "--instance", "todo-e2e", "--backup", snapshot, "worker")
        finally:
            self.resume_maintenance()
        self.record("maintenance pause refuses capture; snapshot integrity and application restore checker pass negative controls")
        # Stop only the application. The source remains reachable for service probes.
        self.remote("app", "systemctl", "--user", "stop", "todo-e2e.service")
        def condition(wanted):
            status = self.data("monitor-worker", "status", "worker")["monitor"]["status"]
            subjects = status["subjects"]
            selected = [value for key, value in subjects.items() if key.startswith("probe/todo-")]
            return len(selected) == 2 and all(value["condition"] == wanted for value in selected)
        self.poll(lambda: condition("critical"), 60)
        self.record("HTTP and systemd probes independently detect application outage")
        self.remote("app", "systemctl", "--user", "start", "todo-e2e.service")
        self.poll(lambda: condition("ok"), 60)
        assert self.http("/api/todos") == self.expected
        self.record("monitor observes debounced recovery; application data is unchanged")
        # Pull without any source service: restoration must depend only on archive.
        self.remote("app", "systemctl", "stop", "sshd", root=True)
        destination = self.operator + "/restored"
        try:
            self.cli("backup-worker", "pull", "--archive", "/home/podman/.local/share/deploy/backup-worker/archive", "--backup", snapshot, "--output", destination, "worker")
        finally:
            self.remote("app", "systemctl", "start", "sshd", root=True)
        self.remote("worker", "podman", "run", "-d", "--name", "todo-restored", "--pull=never",
                    "--network=host", "--env", "LISTEN_ADDR=127.0.0.1:18081",
                    "--volume", destination + ":/restore:rw",
                    "--env", "DB_PATH=/restore/database.db", self.todo_image)
        def restored():
            result = self.remote("worker", "python3", "-c", "import urllib.request; print(urllib.request.urlopen('http://127.0.0.1:18081/api/todos', timeout=3).read().decode())")
            return json.loads(result.stdout) == self.baseline_rows
        self.poll(restored, 30)
        self.record("source-independent archive retrieval boots a restored app with the exact todo data")
        self.remote("worker", "podman", "rm", "-f", "todo-restored")

    def dashboard(self):
        with socket.socket() as listener:
            listener.bind(("127.0.0.1", 0))
            port = listener.getsockname()[1]
        address = f"127.0.0.1:{port}"
        url = "http://" + address
        self.remote("worker", "systemd-run", "--user", "--unit", "deploy-e2e-web", "--collect",
                    self.operator + "/deploy", "--servers", self.operator + "/server.yaml", "workers", "web", "worker", "--listen", address)
        def overview():
            result = self.remote("worker", "python3", "-c", f"import urllib.request; print(urllib.request.urlopen('{url}/api/overview', timeout=3).read().decode())")
            view = json.loads(result.stdout)
            if not view.get("backups") or len(view.get("servers", [])) != 2:
                return False
            assert len(view["workers"]) == 3, view
            assert not any(w["state"] == "declaration_changed" for w in view["workers"]), view
            assert not any(secret in result.stdout for secret in ["BEGIN OPENSSH PRIVATE KEY", "admin-key"])
            states = {w["name"]: w for w in view["workers"]}
            assert states["backup-worker"]["state"] == "qualification_or_setup_pending", states
            assert states["monitor-worker"]["state"] == "active", states
            assert states["notification-worker"]["state"] == "waiting_for_producers", states
            (self.root / "overview.json").write_text(json.dumps(view, indent=2))
            return True
        self.poll(overview, 30)
        response = self.remote("worker", "python3", "-c", f"import urllib.request, urllib.error\ntry:\n urllib.request.urlopen(urllib.request.Request('{url}/api/overview',data=b'{{}}',method='POST'))\nexcept urllib.error.HTTPError as e:\n assert e.code==405; print('mutation refused')\nelse:\n raise SystemExit('mutation unexpectedly accepted')")
        assert "mutation refused" in response.stdout
        self.record("read-only web overview projects real worker, server and capture observations")
        self.dashboard_boundaries(url)
        if self.args.keep or self.args.browser:
            # Preserve the port on both ends: the dashboard validates HTTP Host
            # and Origin against its exact loopback listener.
            self.command(["ssh", "-F", "/dev/null", "-f", "-N", "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes", "-o", "IdentityAgent=none", "-o", "StrictHostKeyChecking=yes", "-o", "ExitOnForwardFailure=yes", "-o", "UserKnownHostsFile=" + str(self.root / "known_hosts"), "-i", self.root / "admin-key", "-p", str(self.ports["worker"]["ssh"]), "-L", f"{address}:{address}", "podman@127.0.0.1"])
            with urllib.request.urlopen(url + "/api/overview", timeout=5) as response:
                assert len(json.load(response)["servers"]) == 2
            self.dashboard_url = url
            print("Worker dashboard: " + self.dashboard_url, flush=True)
        if self.args.browser:
            browser = Browser(self.args.browser, self.root)
            before_run = self.backup_status()["run"]["id"]
            try:
                browser.call("Page.navigate", {"url": url})
                browser.wait("document.getElementById('connection')?.textContent === 'View connected'")
                assert browser.evaluate("document.querySelectorAll('#workers > article').length") == 3
                assert browser.evaluate("document.querySelectorAll('#backups tr').length") == 2
                browser.evaluate("document.getElementById('refresh').click()")
                browser.wait("!document.getElementById('refresh').disabled")
                assert browser.evaluate("document.getElementById('connection').textContent") == "View connected"
                browser.call("Network.enable")
                browser.call("Network.setBlockedURLs", {"urls": ["*/api/overview"]})
                browser.evaluate("document.getElementById('refresh').click()")
                browser.wait("document.getElementById('connection').textContent === 'Disconnected'")
                assert browser.evaluate("document.querySelectorAll('#workers .badge.unknown').length") == 3
                browser.call("Network.setBlockedURLs", {"urls": []})
                browser.evaluate("document.getElementById('refresh').click()")
                browser.wait("document.getElementById('connection').textContent === 'View connected'")
                assert self.backup_status()["run"]["id"] == before_run, "browser inspection started a backup"
                self.browser_cached_clients(browser, url)
                self.browser_history_revision(browser)
                self.browser_catalog(browser)
                assert self.backup_status()["run"]["id"] == before_run, "browser edge cases started a backup"
                (self.root / "dashboard.html").write_text(browser.evaluate("document.documentElement.outerHTML"))
                self.record("Chromium renders real state, refreshes, loses stale green on disconnect and recovers without starting jobs")
            finally:
                browser.close()

    def provider_fixture(self):
        # All endpoint rewriting and certificate trust is inside this disposable
        # container. The production transport is unchanged and validates TLS.
        self.remote("worker", "mkdir", "-p", "/var/lib/deploy-e2e-provider", root=True)
        certificate_days = str(max(1, (self.args.soak_seconds + 86399)//86400 + 1)) if self.args.profile == "soak" else "1"
        self.remote("worker", "openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", certificate_days, "-subj", "/CN=api.telegram.org", "-addext", "subjectAltName=DNS:api.telegram.org,DNS:checks.e2e.test", "-keyout", "/var/lib/deploy-e2e-provider/key.pem", "-out", "/var/lib/deploy-e2e-provider/cert.pem", root=True)
        self.remote("worker", "cp", "/var/lib/deploy-e2e-provider/cert.pem", "/etc/pki/ca-trust/source/anchors/deploy-e2e.crt", root=True)
        self.remote("worker", "update-ca-trust", root=True)
        self.remote("worker", "python3", "-c", "from pathlib import Path\np=Path('/etc/hosts'); p.write_text(p.read_text()+'\\n127.0.0.1 api.telegram.org checks.e2e.test\\n')", root=True)
        self.copy(ROOT / "scripts/e2e/provider.py", "worker", "/var/lib/deploy-e2e-provider/server.py")
        # Retain the fixture endpoint across a whole worker-server restart.
        # This unit exists only in the disposable test host.
        provider_unit = "[Unit]\nDescription=Disposable E2E synthetic TLS provider\n[Service]\nExecStart=/usr/bin/python3 /var/lib/deploy-e2e-provider/server.py\n[Install]\nWantedBy=multi-user.target\n"
        self.remote("worker", "python3", "-c", "from pathlib import Path\nimport sys\nPath('/etc/systemd/system/deploy-e2e-provider.service').write_text(sys.argv[1])", provider_unit, root=True)
        self.remote("worker", "systemctl", "daemon-reload", root=True)
        self.remote("worker", "systemctl", "enable", "--now", "deploy-e2e-provider.service", root=True)
        self.remote("worker", "python3", "-c", "from pathlib import Path\nfor name,value in [('token','123456:e2eFixture'),('chat','7654321')]:\n p=Path('/home/podman/operator')/name; p.write_text(value); p.chmod(0o600)")
        self.poll(lambda: self.remote("worker", "python3", "-c", "import json,urllib.request\nr=urllib.request.Request('https://api.telegram.org/bot123456:e2eFixture/getMe',data=b'{}',headers={'Content-Type':'application/json'}); assert json.load(urllib.request.urlopen(r,timeout=3))['result']['id']==123456", root=True, check=False).returncode==0, 15)

    def provider_diagnostic(self):
        self.provider_fixture()
        self.inventory["servers"]["worker"]["notification_worker"] = {"providers": {"telegram": {"token_file": self.operator + "/token", "chat_id_file": self.operator + "/chat"}}}
        self.save_inventory()
        self.cli("notification-worker", "apply", "worker")
        self.cli("notification-worker", "test", "worker")
        def receipts():
            return self.remote("worker", "cat", "/var/lib/deploy-e2e-provider/receipts.jsonl", root=True).stdout.splitlines()
        first = receipts()
        assert len(first) == 1, first
        self.cli("notification-worker", "test", "worker")
        assert receipts() == first, "repeat diagnostic sent a duplicate"
        self.record("real notification transport reaches local TLS provider; repeated diagnostic does not resend", provider="synthetic Telegram endpoint; no live account or Signal delivery")

    def archive(self):
        result = self.cli("backup-worker", "list", "--archive", self.archive_path, "--json", "worker")
        return json.loads(result.stdout)

    def finish(self):
        self.candidate["verified_source_sha256"] = source_digest()
        if self.candidate["verified_source_sha256"] != self.candidate["source_sha256"]:
            raise RuntimeError("Source files changed during execution; rerun against one stable candidate")
        self.report("passed")
        if self.args.keep:
            print(f"Todo app: {self.url}\nContainers retained. Evidence and stop script: {self.root}", flush=True)

    def diagnostics(self):
        for role in ["app", "app2", "worker", "replacement"]:
            if self.name + "-" + role not in self.containers:
                continue
            try:
                self.podman("logs", "--tail", "80", self.name + "-" + role, check=False, timeout=15)
                self.remote(role, "journalctl", "--user", "--no-pager", "-n", "100", check=False, timeout=15)
            except Exception:
                pass  # A stopped container must not hide the original failure.

    def cleanup(self):
        if self.args.keep:
            commands = ["#!/bin/sh", "set -eu"]
            # Some rootless runtimes report a network-helper cleanup error after
            # successfully deleting the last container. Verify actual existence.
            for name in self.containers:
                remove = shlex.join(["podman", "--remote=false", "rm", "-f", "--ignore", name])
                exists = shlex.join(["podman", "--remote=false", "container", "exists", name])
                commands.append(remove + " || { if " + exists + "; then exit 1; fi; }")
            if self.network:
                commands.append(shlex.join(["podman", "--remote=false", "network", "rm", self.name]))
            if self.backup_tag:
                commands.append(shlex.join(["podman", "--remote=false", "image", "rm", self.backup_tag]))
            (self.root / "stop.sh").write_text("\n".join(commands) + "\n")
            (self.root / "stop.sh").chmod(0o700)
            control = ["podman", "--remote=false", "exec", "-i", *self.userenv,
                       self.name + "-worker", self.operator + "/deploy",
                       "--servers", self.operator + "/server.yaml"]
            (self.root / "control.sh").write_text("#!/bin/sh\nset -eu\nexec " + shlex.join(control) + ' "$@"\n')
            (self.root / "control.sh").chmod(0o700)
            return
        for name in reversed(self.containers):
            self.podman("rm", "-f", name, check=False)
            exists = self.podman("container", "exists", name, check=False)
            self.cleanup_results.append({"kind": "container", "name": name, "removed": exists.returncode == 1})
        if self.network:
            self.podman("network", "rm", self.name, check=False)
            exists = self.podman("network", "exists", self.name, check=False)
            self.cleanup_results.append({"kind": "network", "name": self.name, "removed": exists.returncode == 1})
        if self.backup_tag:
            self.podman("image", "rm", self.backup_tag, check=False)
        if any(not item["removed"] for item in self.cleanup_results):
            self.report("failed", {"phase": "cleanup", "previous_error": getattr(self, "last_error", None), "detail": "Run-owned resources remain or their removal could not be confirmed"})
            raise RuntimeError("E2E cleanup failed; inspect results.json")
        self.report(getattr(self, "last_status", "failed"), getattr(self, "last_error", None))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    kits = parser.add_mutually_exclusive_group()
    kits.add_argument("--kit", type=Path, help="overlay the checkout helper on a checksummed offline runtime image")
    kits.add_argument("--exact-kit", type=Path, help="require the packaged source, helper and unmodified amd64 image")
    parser.add_argument('--prepared-inputs',type=Path,help='checksummed same-source binaries and host image from prepare-worker-e2e.py; useful inside isolated VMs')
    parser.add_argument("--keep", action="store_true", help="retain only this run's containers for inspection")
    parser.add_argument("--browser", help="Chromium executable for browser rendering and refresh assertions")
    parser.add_argument("--profile", choices=tuple(PROFILES), default="full", help="select a declared subset with its prerequisites; release checks always use full")
    parser.add_argument("--soak-seconds", type=int, default=172800, help="soak duration; default 48 hours, short runs are explicitly labeled as driver validation")
    parser.add_argument('--dataset-mib', type=int, default=1024, help='capacity profile SQLite payload size; target requirements must be set explicitly')
    parser.add_argument('--capture-budget-seconds', type=int, default=300)
    parser.add_argument('--restore-budget-seconds', type=int, default=600)
    if sys.flags.optimize:
        parser.error("Python optimization disables test assertions; run without -O/PYTHONOPTIMIZE")
    args = parser.parse_args()
    if not 1 <= args.dataset_mib <= 524288 or not 30 <= args.capture_budget_seconds <= 3000 or not 30 <= args.restore_budget_seconds <= 3600:
        parser.error('capacity requires 1..524288 MiB, capture budget 30..3000s and restore budget 30..3600s')
    if args.profile == "soak" and (args.soak_seconds < 120 or not args.browser):
        parser.error("soak requires --browser and --soak-seconds >= 120")
    if args.profile in ('reporting', 'receipts') and not args.browser:
        parser.error(args.profile+" requires --browser for the receipt-window assertions")
    if args.browser and not shutil.which(args.browser):
        parser.error("Chromium executable not found: " + args.browser)
    scenario = Scenario(args)
    def interrupted(signum, _frame):
        raise E2EInterrupted("E2E runner interrupted by signal " + str(signum))
    signal.signal(signal.SIGTERM, interrupted)
    scenario.report("running")
    try:
        # Set the gateway declaration before enrolling backup/monitor workers.
        for phase in PROFILES[args.profile]:
            scenario.phase = phase
            getattr(scenario, phase)()
            scenario.completed_phases.append(phase)
            scenario.report("running")
        scenario.finish()
    except BaseException as error:
        detail = traceback.format_exc()
        (scenario.root / "failure.txt").write_text(detail)
        scenario.report("failed", {"phase": getattr(scenario, "phase", "initialization"), "detail": detail})
        scenario.diagnostics()
        print(f"E2E failed in {getattr(scenario, 'phase', 'initialization')}; see {scenario.root / 'failure.txt'}\n{error}", file=sys.stderr)
        return 1
    finally:
        scenario.cleanup()
    return 0


if __name__ == "__main__":
    sys.exit(main())
