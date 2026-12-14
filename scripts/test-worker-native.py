#!/usr/bin/env python3
"""Run offline native notification integration cases without duplicating regular tests.

The production Go helpers execute in private fixtures. Manager/provider/native
Signal peers may be synthetic; this is F evidence, not live Signal/libsignal
qualification. Use test-signal-native-e2e for the pinned SDK/FFI executable gate.
"""
import argparse
import json
import os
from pathlib import Path
import re
import sys
import time

from test_progress import run_go

ROOT = Path(__file__).resolve().parents[1]
# These are subprocess entry points or require an actual user manager/isolated
# rootless container. Their parent cases or separate isolated gate execute them.
SEPARATE = {'TestNotificationUserSandboxProbe', 'TestNotificationRealUserSandbox',
            'TestRuntimeLEDRecoveryCrashChild', 'TestPodmanSignalHandoffIsolatedContainer'}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('evidence', type=Path)
    args = parser.parse_args()
    if not os.environ.get('DEPLOY_LED_FIXTURE'):
        parser.error('DEPLOY_LED_FIXTURE must point to the clean pinned offline LED checkout')
    args.evidence.mkdir(parents=True, exist_ok=True)
    environment = dict(os.environ)
    environment.setdefault('GOMAXPROCS', '4')
    results = []
    for package in ('internal/backup', 'internal/notification/led', 'internal/notification/ledartifact',
                    'internal/notification/worker', 'internal/notification/install'):
        names = set()
        for path in (ROOT / package).glob('*integration_test.go'):
            source = path.read_text()
            if ('notificationintegration' in source.split('\n', 1)[0]
                    or path.name == 'telegram_transport_integration_test.go'
                    or package == 'internal/notification/ledartifact'):
                names.update(re.findall(r'^func (Test\w+)\(t \*testing.T\)', source, re.M))
        names -= SEPARATE
        if not names:
            raise RuntimeError('No integration cases selected for ' + package)
        logfile = args.evidence / (package.replace('/', '-') + '.jsonl')
        command = ['go', 'test', '-race', '-json', '-tags=notificationintegration', '-count=1', '-timeout=90m',
                   '-run', '^(' + '|'.join(sorted(names)) + ')$', './' + package]
        started = time.monotonic()
        print('Running ' + package + ': ' + str(len(names)) + ' native integration cases', flush=True)
        code = run_go(command, logfile, cwd=ROOT, env=environment, check=False)
        outcomes, skipped = {}, []
        for line in logfile.read_text().splitlines():
            try:
                event = json.loads(line)
            except ValueError:
                continue
            if event.get('Action') == 'skip':
                skipped.append(event.get('Test', event.get('Package')))
            if event.get('Test') in names and event.get('Action') in ('pass', 'fail', 'skip'):
                outcomes[event['Test']] = event['Action']
        passed = code == 0 and not skipped and set(outcomes) == names and all(v == 'pass' for v in outcomes.values())
        results.append({'package': package, 'profile': 'F', 'passed': passed, 'exit_code': code,
                        'elapsed_seconds': round(time.monotonic() - started, 3), 'expected': sorted(names),
                        'outcomes': outcomes, 'skipped': skipped, 'log': str(logfile)})
        (args.evidence / 'results.json').write_text(json.dumps({'passed': all(r['passed'] for r in results),
                    'complete': package == 'internal/notification/install', 'separate': sorted(SEPARATE), 'results': results}, indent=2))
        if not passed:
            print('Native integration failed or skipped cases; inspect ' + str(logfile), file=sys.stderr)
            return 1
        print('PASS ' + package, flush=True)
    return 0


if __name__ == '__main__':
    sys.exit(main())
