#!/usr/bin/env python3
"""Validate container evidence without mistaking a subset/demo for a release run.

This verifies execution records, not cryptographic attestation or completion of
every catalog family. --release requires service, custom-path and short endurance
profiles plus a real browser, from the same source/helper/image build.
"""
import argparse
import importlib.util
import json
from pathlib import Path
import re
import sys

ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location('worker_e2e', ROOT / 'scripts/test-worker-e2e.py')
runner = importlib.util.module_from_spec(spec)
spec.loader.exec_module(runner)
CATALOG = set(re.findall(r'^\| ([A-Z]+-\d+) \|', (ROOT / 'docs/development/e2e-test-catalog.md').read_text(), re.M))


# Each profile inherits the assertions of its selected phases. Legacy record()
# calls use @name, while case() calls have a stable catalog ID and variant.
EXPECTED = json.loads((ROOT / 'scripts/e2e/expected-assertions.json').read_text())


def required_assertions(profile, browser, multi_day):
    required = set()
    for phase in runner.PROFILES[profile]:
        assertions = EXPECTED[phase]
        if phase == 'dashboard' and browser:
            assertions = assertions + EXPECTED['dashboard_browser']
        if phase == 'endurance' and multi_day:
            assertions = ['OPS-01/multi-day']
        required.update((phase, key) for key in assertions)
    return required


def check(record, release=False):
    def require(condition, message):
        if not condition:
            raise ValueError(message)
    require(record.get('version') == 1 and record.get('status') == 'passed' and record.get('error') is None, 'run did not pass')
    profile = record.get('profile')
    require(profile in runner.PROFILES, 'unknown profile')
    phases = list(runner.PROFILES[profile])
    require(record.get('selected_phases') == phases and record.get('completed_phases') == phases, 'profile phases are missing or stale')
    require(not record.get('kept'), 'retained demo is not cleanup-verified evidence')
    results = record.get('results', [])
    require(bool(results) and all(r.get('status') == 'passed' for r in results), 'skipped or failed assertions')
    variants = set()
    observed = set()
    for row in results:
        phase = row.get('phase')
        require(phase in phases, 'assertion outside selected phases')
        if 'catalog_id' in row or 'variant' in row:
            identifier, variant = row.get('catalog_id'), row.get('variant')
            require(identifier in CATALOG and isinstance(variant, str) and variant, 'unknown catalog case or missing variant')
            require((identifier, variant) not in variants, 'duplicate catalog variant')
            variants.add((identifier, variant))
            key = identifier + '/' + variant
        else:
            key = '@' + row.get('name', '')
        require((phase, key) not in observed, 'duplicate assertion')
        observed.add((phase, key))
    browser = release or bool(record.get('dashboard_url')) or any(
        phase == 'dashboard' and key in EXPECTED['dashboard_browser'] for phase, key in observed)
    required = required_assertions(profile, browser, ('OPS-01', 'multi-day') in variants)
    require(not observed - required, f'unknown or misplaced assertions {sorted(observed - required)}')
    require(not required - observed, f'missing assertions {sorted(required - observed)}')
    if profile == 'soak':
        observations = [r for r in results if r.get('catalog_id') == 'OPS-01']
        require(len(observations) == 1, 'missing endurance observation')
        observation = observations[0]
        requested, elapsed = observation.get('requested_seconds', 0), observation.get('elapsed_seconds', 0)
        require(requested >= 120 and elapsed >= requested and observation.get('cycles', 0) >= 2,
                'endurance duration or cycle count incomplete')
        require(observation.get('resource_samples') == 'endurance.jsonl', 'missing resource sample reference')
        multi_day = requested >= 172800
        require(observation.get('multi_day') is multi_day and observation.get('variant') ==
                ('multi-day' if multi_day else 'short-driver-validation'), 'incorrect endurance qualification claim')
    if profile == 'capacity':
        observations = [r for r in results if r.get('catalog_id') in ('RST-12', 'OPS-06')]
        require(len(observations)==2 and {r['catalog_id'] for r in observations}=={'RST-12','OPS-06'}, 'missing capacity objectives')
        for observation in observations:
            require(observation.get('dataset_bytes',0) >= 1<<30, 'release capacity fixture must exercise at least 1 GiB')
            require(observation.get('snapshot_bytes',0) >= observation['dataset_bytes'], 'capacity snapshot is smaller than its payload')
            for actual, budget in (('capture_seconds','capture_budget_seconds'), ('restore_and_application_seconds','restore_budget_seconds')):
                require(0 < observation.get(actual,0) <= observation.get(budget,0), 'capacity objective was not met: '+actual)
    network = record.get('network')
    require(isinstance(network, str) and network, 'missing disposable network')
    roles = ['app', 'app2', 'worker']
    if 'replacement_worker' in phases:
        roles.append('replacement')
    names = {network + '-' + role for role in roles}
    containers = record.get('containers')
    require(isinstance(containers, list) and len(containers) == len(names)
            and all(isinstance(name, str) for name in containers) and set(containers) == names,
            'disposable containers differ from the selected profile')
    expected = {('container', name) for name in names}
    expected.add(('network', network))
    cleanup = record.get('cleanup', [])
    require(len(cleanup) == len(expected) and all(r.get('removed') is True for r in cleanup)
            and {(r.get('kind'), r.get('name')) for r in cleanup} == expected, 'cleanup was not completely verified')
    candidate = record.get('candidate', {})
    for field in ('source_sha256', 'operator_sha256'):
        require(bool(re.fullmatch('[a-f0-9]{64}', candidate.get(field, ''))), 'missing candidate ' + field)
    require(candidate.get('verified_source_sha256') == candidate['source_sha256'], 'candidate changed during execution or was not rechecked')
    require(bool(re.search(r'@sha256:[a-f0-9]{64}$', candidate.get('backup_image', ''))), 'runtime image is not pinned')
    return profile, candidate, variants


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--release', action='store_true')
    parser.add_argument('--exact-kit', type=Path, help='require each record to match this distribution')
    parser.add_argument('results', type=Path, nargs='+')
    args = parser.parse_args()
    expected = runner.exact_kit_identity(args.exact_kit.resolve()) if args.exact_kit else None
    runs = []
    for path in args.results:
        try:
            runs.append(check(json.loads(path.read_text()), release=args.release))
            if expected:
                runner.check_kit_identity(runs[-1][1], expected)
        except (ValueError, TypeError, KeyError, OSError) as error:
            parser.exit(1, str(path) + ': ' + str(error) + '\n')
    if args.release:
        if {r[0] for r in runs} != {'full', 'reporting', 'commands', 'instances', 'custompaths', 'soak', 'capacity'} or len(runs) != 7:
            parser.exit(1, 'release evidence requires exactly full, reporting, commands, instances, custompaths, soak and capacity profiles\n')
        for field in ('source_sha256', 'operator_sha256', 'backup_image', 'architecture'):
            # Runtime repositories include the run ID; compare immutable content.
            values = [r[1].get(field, '').rsplit('@', 1)[-1] if field == 'backup_image' else r[1].get(field) for r in runs]
            if not values[0] or any(value != values[0] for value in values[1:]):
                parser.exit(1, 'release profiles have different candidate ' + field + '\n')
    for profile, _, variants in runs:
        print(f'Validated {profile}: {len(variants)} catalog variants; this does not close unimplemented catalog families.')


if __name__ == '__main__':
    main()
