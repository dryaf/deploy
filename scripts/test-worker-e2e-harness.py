#!/usr/bin/env python3
"""Exercise real concurrent E2E realms and interrupted-harness cleanup (OPS-09/10)."""
import argparse
import importlib.util
import json
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import time

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / 'scripts'))
spec = importlib.util.spec_from_file_location('evidence', ROOT / 'scripts/check-e2e-results.py')
evidence = importlib.util.module_from_spec(spec)
spec.loader.exec_module(evidence)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--kit', type=Path)
    parser.add_argument('--prepared-inputs', type=Path)
    parser.add_argument('--mode', choices=('all', 'concurrency', 'interruptions'), default='all')
    args = parser.parse_args()
    if sys.flags.optimize:
        parser.error('Python optimization disables assertions')
    parent = ROOT / 'dist/e2e'
    parent.mkdir(parents=True, exist_ok=True)
    root = Path(tempfile.mkdtemp(prefix='harness-', dir=parent))
    print('Harness evidence: ' + str(root), flush=True)
    children, results = [], []

    def start(label, profile):
        log = root / (label + '.log')
        stream = log.open('w')
        command = [sys.executable, str(ROOT / 'scripts/test-worker-e2e.py'), '--profile', profile]
        if args.kit:
            command += ['--kit', str(args.kit.resolve())]
        if args.prepared_inputs:
            command += ['--prepared-inputs',str(args.prepared_inputs.resolve())]
        env = dict(os.environ)
        env.setdefault('GOMAXPROCS', '4')
        child = subprocess.Popen(command, cwd=ROOT, env=env, stdout=stream, stderr=subprocess.STDOUT)
        children.append((child, stream))
        return child, log

    def location(log):
        for line in log.read_text().splitlines():
            if line.startswith('E2E evidence: '):
                path = Path(line.removeprefix('E2E evidence: ')).resolve()
                assert path.parent == parent and path.name.startswith('worker-'), path
                return path
        return None

    def wait_until(check, deadline):
        while time.monotonic() < deadline:
            value = check()
            if value:
                return value
            time.sleep(.25)
        raise TimeoutError('Harness condition exceeded its deadline')

    def read(path):
        try:
            return json.loads((path / 'results.json').read_text())
        except (FileNotFoundError, json.JSONDecodeError):
            return None

    def cleanup_verified(record):
        expected = {('container', name) for name in record['containers']} | {('network', record['network'])}
        actual = {(item['kind'], item['name']) for item in record['cleanup'] if item['removed']}
        assert actual == expected and len(record['cleanup']) == len(expected), record['cleanup']
        for kind, name in expected:
            check = subprocess.run(['podman', '--remote=false', kind, 'exists', name], timeout=15)
            assert check.returncode == 1, (kind, name, check.returncode)

    status = 'failed'
    try:
        if args.mode in ('all', 'concurrency'):
            runs = [start('concurrent-' + str(i), 'smoke') for i in range(2)]
            wait_until(lambda: all(child.poll() is not None for child, _ in runs), time.monotonic() + 1200)
            records, directories = [], []
            for child, log in runs:
                assert child.returncode == 0, str(log)
                directory = location(log)
                record = read(directory)
                evidence.check(record)
                cleanup_verified(record)
                directories.append(directory)
                records.append(record)
            assert not set(records[0]['containers']) & set(records[1]['containers'])
            assert records[0]['network'] != records[1]['network']
            assert records[0]['todo_url'] != records[1]['todo_url']
            for key in ('source_sha256', 'operator_sha256', 'architecture'):
                assert records[0]['candidate'][key] == records[1]['candidate'][key], key
            rows = [json.loads((directory / 'expected-todos.json').read_text()) for directory in directories]
            assert rows[0] != rows[1], 'the independent application oracle needs distinct data'
            identities = [next(row for row in record['results'] if 'worker_id' in row) for record in records]
            for key in ('worker_id', 'archive_id'):
                assert identities[0][key] != identities[1][key], key
            results.append({'catalog_id': 'OPS-09', 'variant': 'concurrent-realms', 'profile': 'C', 'status': 'passed', 'records': [str(p / 'results.json') for p in directories]})
            print('PASS two concurrent realms preserve separate data, identities, ports and cleanup', flush=True)
        if args.mode in ('all', 'interruptions'):
            for label in ('bootstrap', 'enrolled'):
                child, log = start('interrupt-' + label, 'full')
                directory = wait_until(lambda: location(log), time.monotonic() + 30)
                def ready():
                    assert child.poll() is None, str(log)
                    record = read(directory)
                    if not record:
                        return False
                    if label == 'enrolled':
                        return 'workers' in record['completed_phases']
                    if not (directory / 'app-home').exists():
                        return False
                    probe = subprocess.run(['podman', '--remote=false', 'container', 'exists', record['network'] + '-app'], timeout=15)
                    return probe.returncode == 0
                wait_until(ready, time.monotonic() + 900)
                child.send_signal(signal.SIGTERM)
                child.wait(timeout=120)
                record = read(directory)
                assert child.returncode != 0 and record['status'] == 'failed', record
                assert record['error']['phase'] and 'E2EInterrupted' in record['error']['detail'], record['error']
                cleanup_verified(record)
                results.append({'catalog_id': 'OPS-10', 'variant': 'SIGTERM-' + label, 'profile': 'C', 'status': 'passed', 'record': str(directory / 'results.json')})
                print('PASS SIGTERM during ' + label + ' records failure and removes only the run-owned realm', flush=True)
        status = 'passed'
    finally:
        for child, stream in children:
            if child.poll() is None:
                child.send_signal(signal.SIGTERM)
                child.wait(timeout=120)
            stream.close()
        (root / 'results.json').write_text(json.dumps({'status': status, 'results': results}, indent=2) + '\n')
    return 0


if __name__ == '__main__':
    sys.exit(main())
