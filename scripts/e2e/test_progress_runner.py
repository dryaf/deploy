"""Small offline checks for progress, cancellation and release coverage."""
import contextlib
import io
import json
import os
from pathlib import Path
import runpy
import signal
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / 'scripts'))
import test_progress as runner


class ProgressTests(unittest.TestCase):
    def test_top_level_parallel_tests_and_skips(self):
        results = runner.GoResults()
        for name, action in [('A', 'run'), ('A', 'pause'), ('B', 'run'),
                             ('B/child', 'pass'), ('B', 'pass'), ('C', 'skip')]:
            results.feed(json.dumps(dict(Package='example/pkg', Test=name, Action=action)))
        self.assertEqual(results.summary(), '1 passed, 1 skipped, 0 failed')
        results.feed('{"Package":"example/pkg","Test":"A","Action":"cont"}')
        self.assertIn('1 active | pkg.A', results.summary())
        results.feed('{"Package":"example/pkg","Test":"A","Action":"fail","Elapsed":64}')
        self.assertEqual(results.summary(), '1 passed, 1 skipped, 1 failed')
        self.assertEqual(runner.duration(3661.9), '01:01:01')

    def test_silent_command_has_heartbeats_and_raw_log(self):
        start = b'{"Action":"run","Package":"example/pkg","Test":"TestQuiet"}\n'
        end = b'{"Action":"pass","Package":"example/pkg","Test":"TestQuiet","Elapsed":0.2}\n'
        program = f'import sys,time; print({start!r}.decode(),end="",flush=True); time.sleep(.2); sys.stdout.buffer.write({end!r})'
        with tempfile.TemporaryDirectory() as tmp, contextlib.redirect_stderr(io.StringIO()) as output:
            path = Path(tmp) / 'nested/quiet.jsonl'
            runner.run_go([sys.executable, '-c', program], path, interval=.02)
            self.assertEqual(path.read_bytes(), start + end)
            self.assertIn('quiet | running', output.getvalue())
            self.assertIn('1 active | pkg.TestQuiet', output.getvalue())
            self.assertIn('1 passed', output.getvalue())

    def test_compiler_failure_keeps_diagnostics_and_status(self):
        with tempfile.TemporaryDirectory() as tmp, contextlib.redirect_stderr(io.StringIO()):
            path = Path(tmp) / 'failure.jsonl'
            command = [sys.executable, '-c', 'import sys; sys.stderr.write("diagnostic"); sys.exit(7)']
            with self.assertRaises(SystemExit) as failure:
                runner.run_go(command, path)
            self.assertEqual(failure.exception.code, 7)
            self.assertEqual(path.read_bytes(), b'diagnostic')
            self.assertEqual(runner.run_go(command, path, check=False), 7)

    def test_stop_reaches_the_child(self):
        child = """
import os, signal, sys, time
def stopped(*args):
    print('stopped', flush=True)
    sys.exit(0)
signal.signal(signal.SIGTERM, stopped)
os.kill(os.getppid(), signal.SIGTERM)
time.sleep(5)
"""
        result = subprocess.run([sys.executable, runner.__file__, 'time', 'stop', sys.executable, '-c', child],
                                text=True, capture_output=True, timeout=8)
        self.assertEqual(result.returncode, 128 + signal.SIGTERM, result.stderr)
        self.assertEqual(result.stdout.strip(), 'stopped')
        self.assertIn('stop | stopped', result.stderr)


class ReleasePlanTests(unittest.TestCase):
    def plan(self, target):
        return subprocess.check_output(['make', '-n', target, 'E2E_RELEASE_KIT=offline-kit',
                                        'RACE_TEST_TIMEOUT=180m'], cwd=ROOT, text=True)

    def test_combined_gate_runs_shared_suites_once(self):
        combined = self.plan('release-check-all')
        self.assertEqual(combined.count('test-worker-regular.py'), 1)
        self.assertEqual(combined.count('go vet ./...'), 1)
        self.assertEqual(combined.count('-race -count=1 -timeout=180m ./...'), 1)
        self.assertNotIn('test-first-release-race.py', combined)
        for profile in ('race', 'installer', 'runtime', 'recovery'):
            self.assertEqual(combined.count('--profile ' + profile + '\n'), 1)
        self.assertIn('-timeout=15m', combined)
        core = self.plan('first-release-software-check')
        self.assertIn('test-first-release-race.py', core)
        self.assertNotIn('-timeout=180m ./...', core)
        application = self.plan('release-check')
        self.assertIn('-timeout=60m ./...', application)
        self.assertIn('-race -timeout=180m ./...', application)
        for plan in (combined, application):
            self.assertEqual(plan.count('test-notification-worker-isolated.sh --fixtures-only'), 1)
            self.assertIn('test-worker-release.py', plan)
            self.assertIn('--exact-kit "offline-kit"', plan)
            self.assertIn('DEPLOY_TEST_VM_HARNESS=1', plan)
            self.assertIn('test-monitor-backpressure-vm', plan)

    def test_shared_race_log_is_fresh_and_must_pass_all_three_audits(self):
        fixture = runpy.run_path(str(ROOT / 'scripts/test-first-release-results.py'))
        gate = fixture['gate']
        events = fixture['GateTests']().events()
        for profile in ('installer', 'runtime'):
            required, _ = gate.requirements(profile)
            events.extend(dict(Action='pass', Package=p, Test=name) for p, name in required)
        with tempfile.TemporaryDirectory() as tmp:
            tool = Path(tmp) / 'go'
            tool.write_text('#!/bin/sh\ncat "$EVENTS"\n')
            tool.chmod(0o755)
            data = Path(tmp) / 'events'
            env = dict(os.environ, PATH=tmp + os.pathsep + os.environ['PATH'], EVENTS=str(data))

            def audit():
                data.write_text(''.join(json.dumps(e) + '\n' for e in events))
                return subprocess.run(['make', 'first-release-full-race', 'FIRST_RELEASE_EVIDENCE=' + tmp],
                                      cwd=ROOT, env=env, text=True, capture_output=True, timeout=10)

            result = audit()
            self.assertEqual(result.returncode, 0, result.stderr)
            for profile in ('race', 'installer', 'runtime'):
                self.assertIn(profile + ' software gate:', result.stdout)
            missing = events.pop()['Test']
            result = audit()
            self.assertNotEqual(result.returncode, 0)
            self.assertIn(missing, result.stderr)

    def test_standalone_notification_selection_and_optional_podman(self):
        with tempfile.TemporaryDirectory() as tmp:
            # Record commands without starting any fixtures or touching a store.
            for name in ('python3', 'go'):
                tool = Path(tmp) / name
                tool.write_text('#!/bin/sh\necho "$@"\n')
                tool.chmod(0o755)
            env = dict(os.environ, PATH=tmp + os.pathsep + os.environ['PATH'],
                       DEPLOY_LED_FIXTURE=tmp, DEPLOY_PODMAN_FIXTURE='1')
            def commands(*args):
                return subprocess.check_output([ROOT / 'scripts/test-notification-worker-isolated.sh', *args],
                                               cwd=ROOT, env=env, text=True)
            full = commands()
            fixtures = commands('--fixtures-only')
            self.assertIn('./internal/notification/...', full)
            self.assertIn('./internal/backup -run', full)
            self.assertNotIn('./internal/notification/...', fixtures)
            self.assertNotIn('./internal/backup -run', fixtures)
            for log in (full, fixtures):
                self.assertEqual(log.count('test-worker-native.py'), 1)
                self.assertEqual(log.count('TestPodmanSignalHandoffIsolatedContainer'), 1)


if __name__ == '__main__':
    unittest.main()
