#!/usr/bin/env python3
"""Build the isolated CGO Signal backend from checksum-pinned inputs.

No provider calls. Cross builds require an explicit target C/C++ toolchain.
The SDK source overlay is intentional: its internal store/FFI APIs are pinned
together rather than presented as an independently stable public Go API.
"""
import argparse
import fcntl
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import shutil
import subprocess
import tarfile
import tempfile
import urllib.request

ROOT = Path(__file__).resolve().parent.parent


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def fetch(url, expected, cache, offline):
    path = cache / expected
    if path.exists():
        if not path.is_file() or path.is_symlink() or digest(path) != expected:
            raise RuntimeError("cached Signal build input failed checksum verification")
        return path
    if offline:
        raise RuntimeError(f"missing offline Signal input: {expected}")
    with tempfile.NamedTemporaryFile(dir=cache, delete=False) as output:
        partial = Path(output.name)
        try:
            with urllib.request.urlopen(url, timeout=120) as response:
                shutil.copyfileobj(response, output)
            output.close()
            if digest(partial) != expected:
                raise RuntimeError("downloaded Signal build input failed checksum verification")
            partial.replace(path)
        finally:
            partial.unlink(missing_ok=True)
    return path


def go_environment(offline, **options):
    env = dict(os.environ, GOWORK="off", **options)
    if offline:
        # Private modules can bypass GOPROXY. Toolchain selection can also
        # initiate downloads before compilation starts.
        env.update(GOPROXY="off", GOSUMDB="off", GONOPROXY="none",
                   GOVCS="*:off", GOTOOLCHAIN="local")
    return env


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    native = {"x86_64": "amd64", "aarch64": "arm64"}.get(platform.machine())
    parser.add_argument("--arch", choices=("amd64", "arm64"), default=native)
    parser.add_argument("--offline", action="store_true")
    parser.add_argument("--output-dir", type=Path, default=ROOT / "dist/signal-native",
                        help="artifact root; use a separate directory to preserve frozen candidates")
    parser.add_argument("--test", action="store_true", help="run offline SDK and adapter tests (native architecture only)")
    parser.add_argument("--race", action="store_true", help="instrument offline Go tests; requires --test")
    args = parser.parse_args()
    if platform.system() != "Linux" or args.arch is None:
        parser.error("a Linux amd64/arm64 build host is required")
    if args.arch != native and not os.environ.get("CC"):
        parser.error("cross builds require CC and a matching C/C++ sysroot")
    if args.test and args.arch != native:
        parser.error("execute tests on a native host; cross-build success is not runtime qualification")
    if args.race and not args.test:
        parser.error("--race requires --test")
    lock = json.loads((ROOT / "packaging/signal-native/upstream.lock.json").read_text())
    core_source = (ROOT / "internal/notification/signalaccount/native_version.go").read_text()
    core_version = re.search(r'const NativeVersion = "([^"]+)"', core_source)
    adapter_source = (ROOT / "packaging/signal-native/adapter/main.go").read_text()
    if (core_version is None or
            f'const version = "deploy-signal-native {core_version.group(1)}"' not in adapter_source or
            not core_version.group(1).startswith("libsignal-" + lock["libsignal_version"] + "-")):
        parser.error("core, adapter and locked libsignal backend versions differ")
    cache = Path(os.environ.get("SIGNAL_NATIVE_CACHE", ROOT / "dist/signal-native/cache")).resolve()
    cache.mkdir(parents=True, exist_ok=True)
    with (cache / "build.lock").open("a") as guard:
        fcntl.flock(guard, fcntl.LOCK_EX)
        source = fetch(lock["sdk_url"], lock["sdk_sha256"], cache, args.offline)
        library_lock = lock["linux"][args.arch]
        library = fetch(library_lock["url"], library_lock["sha256"], cache, args.offline)
        with tempfile.TemporaryDirectory(prefix="build-", dir=cache) as temporary:
            work = Path(temporary)
            with tarfile.open(source) as archive:
                archive.extractall(work, filter="data")
            sdk = work / ("signal-go-" + lock["sdk_revision"])
            overlay = ROOT / "packaging/signal-native/adapter"
            command = sdk / "cmd/deploy-signal-native"
            shutil.copytree(overlay, command)
            sdk_overlay = ROOT / "packaging/signal-native/sdk-overlay"
            for item in sorted(sdk_overlay.glob("*.go")):
                shutil.copyfile(item, sdk / "pkg/signal" / ("deploy_" + item.name))
            libdir = sdk / "internal/libsignal/lib"
            libdir.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(library, libdir / "libsignal_ffi.a")
            env = go_environment(args.offline, CGO_ENABLED="1", GOOS="linux", GOARCH=args.arch)
            # Avoid a HOME cache write, and keep the SDK's deps out of Deploy's
            # go.mod/go.sum. Existing operator cache overrides are respected.
            env.setdefault("GOCACHE", str(cache / "go-build"))
            env.setdefault("GOMODCACHE", str(cache / "go-mod"))
            env.setdefault("GOTOOLCHAIN", "local")
            env["CGO_LDFLAGS"] = env.get("CGO_LDFLAGS", "") + " -Wl,-z,noexecstack"
            built = work / "deploy-signal-native"
            subprocess.run(["go", "build", "-tags=deploy_signal_native", "-trimpath", "-buildvcs=false",
                            "-ldflags=-buildid=",
                            "-o", str(built), "./cmd/deploy-signal-native"], cwd=sdk, env=env, check=True)
            built.chmod(0o700)  # Match the managed relay's private staged executable.
            env["DEPLOY_NATIVE_EXECUTABLE"] = str(built)
            env["DEPLOY_NATIVE_ACCOUNT_FIXTURE"] = str(work / "offline-account")
            if args.test:
                subprocess.run(["go", "test", *(["-race"] if args.race else []), "-tags=deploy_signal_native", "-count=1", "-timeout=5m",
                                "./internal/libsignal", "./internal/cipher", "./internal/store/sqlstore",
                                "./internal/chat", "./internal/prekeymaint", "./pkg/signal",
                                "./cmd/deploy-signal-native"], cwd=sdk, env=env, check=True)
                subprocess.run(["go", "vet", "-tags=deploy_signal_native", "./cmd/deploy-signal-native"], cwd=sdk, env=env, check=True)
                # Test-only synthetic linking admission joins the actual ELF to
                # Deploy's production supervisor and relay. An empty network
                # namespace makes accidental provider contact impossible.
                relay_env = go_environment(args.offline, CGO_ENABLED="0",
                                           DEPLOY_NATIVE_ACCOUNT_FIXTURE=env["DEPLOY_NATIVE_ACCOUNT_FIXTURE"],
                                           DEPLOY_NATIVE_RELAY_FIXTURE=str(work / "offline-relay"),
                                           DEPLOY_SIGNAL_NATIVE_FIXTURE=str(built),
                                           DEPLOY_NATIVE_SUPERVISOR_FIXTURE=str(work / "deploy"))
                subprocess.run(["go", "build", "-o", str(work / "deploy"), "./cmd/deploy"], cwd=ROOT, env=relay_env, check=True)
                subprocess.run(["go", "test", "-tags=signalnativeintegration", "-count=1", "-run", "^TestPrepareNativeRelayFixture$",
                                "./internal/notification/signalaccount"], cwd=ROOT, env=relay_env, check=True)
                relay_env["CGO_ENABLED"] = "1" if args.race else "0"
                subprocess.run(["go", "test", *(["-race"] if args.race else []), "-tags=signalnativeintegration", "-c",
                                "-o", str(work / "relay.test"), "./internal/notification/relay"], cwd=ROOT, env=relay_env, check=True)
                subprocess.run(["unshare", "--user", "--map-current-user", "--net", str(work / "relay.test"),
                                "-test.v", "-test.run=^TestNativeLibsignalManagedRelay$", "-test.timeout=2m"], cwd=ROOT, env=relay_env, check=True)
            headers = subprocess.check_output(["readelf", "-lW", str(built)], text=True)
            stack = next((line for line in headers.splitlines() if "GNU_STACK" in line), "")
            if not stack or "RWE" in stack:
                raise RuntimeError("native Signal executable stack is not disabled")
            versions = subprocess.check_output(["readelf", "--version-info", str(built)], text=True)
            libc = sorted(set(re.findall(r"GLIBC_(\d+\.\d+)", versions)),
                          key=lambda value: tuple(map(int, value.split("."))))
            dynamic = subprocess.check_output(["readelf", "-d", str(built)], text=True)
            needed = re.findall(r"\(NEEDED\).*?\[(.*?)\]", dynamic)
            if args.arch == native:
                subprocess.run([str(built), "self-test"], check=True, env=env)
                reported = subprocess.check_output([str(built), "--config", str(work / "absent-account"), "--version"], text=True, env=env).strip()
                if reported != "deploy-signal-native " + core_version.group(1):
                    raise RuntimeError("real executable rejected the relay's version probe")
            target = args.output_dir.resolve() / ("linux-" + args.arch)
            target.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(sdk / "LICENSE", target / "LICENSE.signal-go")
            manifest = dict(lock, architecture=args.arch, executable_sha256=digest(built),
                            overlay={p.name: digest(p) for p in sorted(overlay.glob("*.go"))},
                            sdk_overlay={p.name: digest(p) for p in sorted(sdk_overlay.glob("*.go"))},
                            ffi_self_test_passed=args.arch == native, offline_sdk_tests_run=args.test, offline_elf_account_tests_run=args.test,
                            offline_managed_relay_tests_run=args.test,
                            go_race_tests_run=args.race,
                            required_glibc=libc[-1] if libc else None,
                            needed_shared_libraries=needed, executable_stack=False,
                            live_qualified=False)
            # The cache and output can be on different filesystems. Stage on
            # the destination filesystem to keep the final rename atomic.
            with tempfile.TemporaryDirectory(dir=target) as staging:
                staged = Path(staging) / built.name
                shutil.move(built, staged)
                staged.chmod(0o755)
                os.replace(staged, target / built.name)
            (target / "build.json").write_text(json.dumps(manifest, indent=2) + "\n")
            print(target / "deploy-signal-native")


if __name__ == "__main__":
    main()
