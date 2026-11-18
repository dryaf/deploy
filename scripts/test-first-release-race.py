#!/usr/bin/env python3
"""Run and audit the bounded worker-core race gate; no live services/providers."""
import argparse
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import sys

sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location('gate', Path(__file__).with_name('check-first-release-results.py'))
gate = importlib.util.module_from_spec(spec)
spec.loader.exec_module(gate)


def run(evidence, only=None):
    evidence.mkdir(parents=True, exist_ok=True)
    commands = []
    if only is None or only == 'packages':
        packages = subprocess.check_output(['go', 'list', './...'], text=True).splitlines()
        for package in (gate.INSTALLER_PACKAGE, gate.RUNTIME_PACKAGE, gate.PACKAGE,
                        'github.com/dryaf/deploy/internal/backup'):
            if package not in packages:
                raise ValueError('core package missing from module: ' + package)
            packages.remove(package)
        stages = [
            ('base-race.jsonl', ['go', 'test', '-race', '-json', '-timeout=90m', *packages]),
            ('backup-race.jsonl', ['go', 'test', '-race', '-json', '-timeout=90m',
                '-skip', '^TestBackup(RepeatedRecoveryActivation|RepeatedInteractiveRecoveryActivation|MigrationCyclesAcrossRepeatedRecovery)$',
                'github.com/dryaf/deploy/internal/backup']),
            ('coordinator-race.jsonl', ['go', 'test', '-race', '-json', '-timeout=90m',
                '-skip', '^TestWorkerCLI', gate.PACKAGE]),
            ('core-cli-race.jsonl', ['go', 'test', '-race', '-json', '-timeout=90m',
                '-run', '^(' + '|'.join(name for name in gate.REQUIRED if name.startswith('TestWorkerCLI')) + ')$',
                gate.PACKAGE]),
        ]
        for filename, command in stages:
            print(json.dumps({'profile': 'race-part', 'command': command, 'log': str(evidence / filename)}), flush=True)
            with (evidence / filename).open('w') as log:
                environment = dict(os.environ)
                environment.setdefault('GOMAXPROCS', '4')
                result = subprocess.run(command, stdout=log, stderr=subprocess.STDOUT, env=environment)
            if result.returncode:
                raise SystemExit(result.returncode)
        with (evidence / 'race.jsonl').open('w') as combined:
            for filename, _ in stages:
                with (evidence / filename).open() as part:
                    for line in part:
                        combined.write(line)
        with (evidence / 'race.jsonl').open() as log:
            count = gate.audit(log, 'race')
        print(f'race: {count} mandatory results passed.', flush=True)
    for profile, tests, package in (('installer', gate.INSTALLER_CORE_TESTS, gate.INSTALLER_PACKAGE), ('runtime', gate.RUNTIME_CORE_TESTS, gate.RUNTIME_PACKAGE)):
        if only is not None and only != profile:
            continue
        pattern = '^(' + '|'.join(tests) + ')$'
        commands.append((profile, ['go', 'test', '-race', '-json', '-timeout=90m', '-run', pattern, package], profile + '-race.jsonl'))
    for profile, command, name in commands:
        print(json.dumps({'profile': profile, 'command': command, 'log': str(evidence / name)}), flush=True)
        with (evidence / name).open('w') as log:
            # Avoid hundreds of race-instrumented scheduler threads competing
            # with the SQL/crash fixtures on large build hosts. Explicit caller
            # choices are retained; four matches the intended Pi target.
            environment = dict(os.environ)
            environment.setdefault('GOMAXPROCS', '4')
            result = subprocess.run(command, stdout=log, stderr=subprocess.STDOUT, env=environment)
        if result.returncode:
            raise SystemExit(result.returncode)
        with (evidence / name).open() as log:
            count = gate.audit(log, profile)
        print(f'{profile}: {count} mandatory results passed.', flush=True)


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('evidence', type=Path)
    group = parser.add_mutually_exclusive_group()
    group.add_argument('--packages-only', action='store_const', const='packages', dest='only')
    group.add_argument('--installer-only', action='store_const', const='installer', dest='only')
    group.add_argument('--runtime-only', action='store_const', const='runtime', dest='only')
    args = parser.parse_args()
    run(args.evidence, args.only)
