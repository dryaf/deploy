#!/usr/bin/env python3
"""Run the managed E2E profiles and enforce same-candidate, clean evidence."""
import argparse
from pathlib import Path
import subprocess
import sys

from test_progress import progress, process

ROOT = Path(__file__).resolve().parents[1]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--browser', required=True)
    kits = parser.add_mutually_exclusive_group()
    kits.add_argument('--kit', type=Path, help='overlay the current helper on an offline base image')
    kits.add_argument('--exact-kit', type=Path, help='test and audit the unchanged distribution')
    args = parser.parse_args()
    records = []
    profiles = ('full', 'reporting', 'commands', 'instances', 'custompaths', 'soak', 'capacity')
    for index, profile in enumerate(profiles, 1):
        command = [sys.executable, str(ROOT / 'scripts/test-worker-e2e.py'), '--profile', profile]
        if profile in ('full', 'reporting', 'soak'):
            command += ['--browser', args.browser]
        if profile == 'soak':
            command += ['--soak-seconds', '120']
        if args.kit:
            command += ['--kit', str(args.kit.resolve())]
        if args.exact_kit:
            command += ['--exact-kit', str(args.exact_kit.resolve())]
        evidence = None
        label = f'E2E {index}/{len(profiles)} {profile}'
        with progress(label), process(command, cwd=ROOT, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                      text=True, cleanup_timeout=180) as child:
            for line in child.stdout:
                print(line, end='', flush=True)
                if line.startswith('E2E evidence: '):
                    if evidence is not None:
                        raise RuntimeError('Multiple evidence roots reported for one profile')
                    evidence = Path(line.removeprefix('E2E evidence: ').strip()).resolve()
                    if evidence.parent != ROOT / 'dist/e2e' or not evidence.name.startswith('worker-'):
                        raise RuntimeError('Unexpected E2E evidence location')
            if child.wait() != 0:
                raise SystemExit(1)
        if evidence is None:
            raise RuntimeError('Profile completed without an evidence record')
        records.append(str(evidence / 'results.json'))
    audit = [sys.executable, str(ROOT / 'scripts/check-e2e-results.py'), '--release']
    if args.exact_kit:
        audit += ['--exact-kit', str(args.exact_kit.resolve())]
    return subprocess.run([*audit, *records], cwd=ROOT).returncode


if __name__ == '__main__':
    sys.exit(main())
