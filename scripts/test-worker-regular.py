#!/usr/bin/env python3
"""Run all regular tests, partitioning the long coordinator CLI matrix.

Every discovered coordinator test must finish. No preview tests are omitted.
Provider, production-host and hardware qualification remain separate.
"""
import argparse
import json
import os
from pathlib import Path
import subprocess

PACKAGE = 'github.com/dryaf/deploy/internal/workerctl'


def execute(command, path, environment):
    print(json.dumps({'command': command, 'log': str(path)}), flush=True)
    with path.open('w') as log:
        result = subprocess.run(command, stdout=log, stderr=subprocess.STDOUT, env=environment)
    if result.returncode:
        raise SystemExit(result.returncode)


def coordinator(evidence, environment):
    discovered = subprocess.check_output(['go', 'test', '-list', '.', PACKAGE], text=True, env=environment)
    names = sorted(line for line in discovered.splitlines() if line.startswith(('Test', 'Example', 'Fuzz')))
    if not names or len(names) != len(set(names)):
        raise ValueError('coordinator test inventory is empty or ambiguous')
    (evidence / 'coordinator-test-inventory.json').write_text(json.dumps(names, indent=2) + '\n')
    cli = [name for name in names if name.startswith('TestWorkerCLI')]
    logs = []
    path = evidence / 'coordinator-regular-unit.jsonl'
    execute(['go', 'test', '-json', '-count=1', '-timeout=30m', '-skip', '^TestWorkerCLI', PACKAGE], path, environment)
    logs.append(path)
    for index in range(0, len(cli), 4):
        path = evidence / ('coordinator-regular-cli-%02d.jsonl' % (index // 4))
        pattern = '^(' + '|'.join(cli[index:index + 4]) + ')$'
        execute(['go', 'test', '-json', '-count=1', '-parallel=2', '-timeout=45m', '-run', pattern, PACKAGE], path, environment)
        logs.append(path)
    completed = {}
    target = evidence / 'coordinator-regular.jsonl'
    with target.open('w') as combined:
        for path in logs:
            for line in path.open():
                event = json.loads(line)
                name = event.get('Test', '')
                if event.get('Action') in ('pass', 'skip') and name in names:
                    completed[name] = event['Action']
                combined.write(line)
    missing = sorted(set(names) - set(completed))
    if missing:
        raise ValueError('coordinator suite incomplete: ' + ', '.join(missing))
    (evidence / 'coordinator-regular-coverage.json').write_text(json.dumps({
        'discovered': len(names), 'completed': completed, 'omitted': [],
        'all_named_tests_completed': True,
    }, indent=2) + '\n')
    return target


def run(evidence, coordinator_only):
    evidence.mkdir(parents=True, exist_ok=True)
    environment = dict(os.environ)
    environment.setdefault('GOMAXPROCS', '4')
    other = evidence / 'regular-other.jsonl'
    if not coordinator_only:
        packages = subprocess.check_output(['go', 'list', './...'], text=True, env=environment).splitlines()
        packages.remove(PACKAGE)
        execute(['go', 'test', '-json', '-count=1', '-timeout=90m', *packages], other, environment)
    combined = coordinator(evidence, environment)
    if not coordinator_only:
        with (evidence / 'regular.jsonl').open('w') as target:
            for path in (other, combined):
                with path.open() as part:
                    for line in part:
                        target.write(line)
    print('Full coordinator regular coverage passed; no tests omitted.', flush=True)


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('evidence', type=Path)
    parser.add_argument('--coordinator-only', action='store_true')
    arguments = parser.parse_args()
    run(arguments.evidence, arguments.coordinator_only)
