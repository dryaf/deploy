#!/usr/bin/env python3
"""Run and audit the bounded worker-core race gate; no live services/providers."""
import argparse
import importlib.util
import json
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
    if only is None:
        packages = subprocess.check_output(['go', 'list', './...'], text=True).splitlines()
        for package in (gate.INSTALLER_PACKAGE, gate.RUNTIME_PACKAGE):
            if package not in packages:
                raise ValueError('core service package missing from module: ' + package)
            packages.remove(package)
        commands.append(('race', ['go', 'test', '-race', '-json', '-timeout=90m', *packages], 'race.jsonl'))
    for profile, tests, package in (('installer', gate.INSTALLER_CORE_TESTS, gate.INSTALLER_PACKAGE), ('runtime', gate.RUNTIME_CORE_TESTS, gate.RUNTIME_PACKAGE)):
        if only is not None and only != profile:
            continue
        pattern = '^(' + '|'.join(tests) + ')$'
        commands.append((profile, ['go', 'test', '-race', '-json', '-timeout=90m', '-run', pattern, package], profile + '-race.jsonl'))
    for profile, command, name in commands:
        print(json.dumps({'profile': profile, 'command': command, 'log': str(evidence / name)}), flush=True)
        with (evidence / name).open('w') as log:
            result = subprocess.run(command, stdout=log, stderr=subprocess.STDOUT)
        if result.returncode:
            raise SystemExit(result.returncode)
        with (evidence / name).open() as log:
            count = gate.audit(log, profile)
        print(f'{profile}: {count} mandatory results passed.', flush=True)


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('evidence', type=Path)
    group = parser.add_mutually_exclusive_group()
    group.add_argument('--installer-only', action='store_const', const='installer', dest='only')
    group.add_argument('--runtime-only', action='store_const', const='runtime', dest='only')
    args = parser.parse_args()
    run(args.evidence, args.only)
