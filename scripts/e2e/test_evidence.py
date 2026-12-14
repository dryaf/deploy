"""Reject incomplete, stale or mismatched E2E release records."""
import copy
import hashlib
import importlib.util
import json
from pathlib import Path
import subprocess
import sys
import tempfile
from types import SimpleNamespace
import unittest

SCRIPT = Path(__file__).resolve().parents[1] / 'check-e2e-results.py'
sys.path.insert(0, str(SCRIPT.parent))
spec = importlib.util.spec_from_file_location('evidence', SCRIPT)
evidence = importlib.util.module_from_spec(spec)
spec.loader.exec_module(evidence)


class SourceDigestTests(unittest.TestCase):
    def test_unstaged_deletion_matches_export_and_changes_identity(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            subprocess.run(['git', 'init', '-q'], cwd=root, check=True)
            (root / 'keep').write_text('kept')
            removed = root / 'remove'
            removed.write_text('old')
            subprocess.run(['git', 'add', '.'], cwd=root, check=True)
            before = evidence.runner.source_digest(root)
            removed.unlink()
            after = evidence.runner.source_digest(root)
            self.assertNotEqual(before, after)
            subprocess.run(['git', 'add', '-u'], cwd=root, check=True)
            self.assertEqual(after, evidence.runner.source_digest(root))
            (root / 'new').write_text('untracked')
            self.assertNotEqual(after, evidence.runner.source_digest(root))


def record(profile):
    containers = ['fixture-app', 'fixture-app2', 'fixture-worker']
    if 'replacement_worker' in evidence.runner.PROFILES[profile]:
        containers.append('fixture-replacement')
    value = {
        'version': 1, 'status': 'passed', 'error': None, 'profile': profile,
        'selected_phases': list(evidence.runner.PROFILES[profile]),
        'completed_phases': list(evidence.runner.PROFILES[profile]),
        'kept': False, 'containers': containers, 'network': 'fixture',
        'cleanup': [{'kind': 'container', 'name': name, 'removed': True} for name in containers]
                   + [{'kind': 'network', 'name': 'fixture', 'removed': True}],
        'candidate': {'source_sha256': 'a' * 64, 'verified_source_sha256': 'a' * 64, 'operator_sha256': 'b' * 64,
                      'backup_image': 'localhost/fixture@sha256:' + 'c' * 64, 'architecture': 'x86_64'},
        'results': [],
    }
    for phase, key in sorted(evidence.required_assertions(profile, browser=True, multi_day=False)):
        row = dict(status='passed', phase=phase)
        if key.startswith('@'):
            row['name'] = key[1:]
        else:
            row['catalog_id'], row['variant'] = key.split('/', 1)
        if phase == 'endurance':
            row.update(requested_seconds=120, elapsed_seconds=120.5, cycles=2,
                       multi_day=False, resource_samples='endurance.jsonl')
        if phase == 'capacity_objectives':
            row.update(dataset_bytes=1<<30, snapshot_bytes=(1<<30)+4096, capture_seconds=30,
                       restore_and_application_seconds=45, capture_budget_seconds=300, restore_budget_seconds=600)
        value['results'].append(row)
    return value


class EvidenceTests(unittest.TestCase):
    def test_exact_kit_uses_packaged_archive_and_rejects_drift(self):
        helpers = importlib.util.spec_from_file_location('kit_tests', SCRIPT.with_name('test-worker-image-kit.py'))
        fixtures = importlib.util.module_from_spec(helpers)
        helpers.loader.exec_module(fixtures)
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            workers = root / 'workers'
            workers.mkdir()
            catalog = fixtures.ImageKitTests().bundle(workers)
            (root / 'SOURCE-INVENTORY.json').write_text(json.dumps({'source_sha256': 'a' * 64}))
            operator = root / 'deploy-linux-amd64'
            operator.write_bytes(fixtures.HELPER)
            scenario = SimpleNamespace(args=SimpleNamespace(exact_kit=root), root=root, candidate={
                'source_sha256': 'a' * 64, 'operator_sha256': hashlib.sha256(fixtures.HELPER).hexdigest(),
                'architecture': 'x86_64'})
            # No engine is available here. The exact path must only copy bytes.
            evidence.runner.Scenario.prepare_backup_image(scenario)
            archive, = workers.glob('backup-amd64-*.oci.tar')
            self.assertEqual((root / 'backup.oci.tar').read_bytes(), archive.read_bytes())
            self.assertEqual(scenario.backup_image, catalog['linux']['amd64']['backup_image'])
            expected = evidence.runner.exact_kit_identity(root)
            candidate = dict(scenario.candidate, backup_image=scenario.backup_image)
            evidence.runner.check_kit_identity(candidate, expected)
            saved = root / 'results.json'
            audit = [sys.executable, str(SCRIPT), '--exact-kit', str(root), str(saved)]
            report = record('full')
            report['candidate'].update(candidate)
            saved.write_text(json.dumps(report))
            subprocess.run(audit, check=True, capture_output=True)
            # A different image can still be well formed and digest-pinned.
            report['candidate']['backup_image'] = 'localhost/other@sha256:' + 'd' * 64
            saved.write_text(json.dumps(report))
            rejected = subprocess.run(audit, text=True, capture_output=True)
            self.assertNotEqual(rejected.returncode, 0)
            self.assertIn('backup_image', rejected.stderr)
            for field in expected:
                with self.subTest(field=field), self.assertRaisesRegex(ValueError, field):
                    evidence.runner.check_kit_identity(dict(candidate, **{field: 'different'}), expected)
            scenario.candidate['source_sha256'] = 'b' * 64
            with self.assertRaisesRegex(ValueError, 'source_sha256'):
                evidence.runner.Scenario.prepare_backup_image(scenario)
            operator.write_bytes(b'different operator')
            with self.assertRaisesRegex(ValueError, 'operator and helper differ'):
                evidence.runner.exact_kit_identity(root)

    def test_accepts_complete_profile(self):
        self.assertEqual(evidence.check(record('full'))[0], 'full')

    def test_requires_profile_containers_even_if_cleanup_matches(self):
        for profile in ('full', 'retirement', 'smoke'):
            with self.subTest(profile=profile):
                candidate = record(profile)
                missing = candidate['containers'].pop()
                candidate['cleanup'] = [r for r in candidate['cleanup'] if r['name'] != missing]
                with self.assertRaisesRegex(ValueError, 'disposable containers'):
                    evidence.check(candidate)

    def test_rejects_false_success_records(self):
        mutations = {
            'failed': lambda r: r.update(status='failed'),
            'error': lambda r: r.update(error='interrupted'),
            'retained': lambda r: r.update(kept=True),
            'skipped': lambda r: r['results'][0].update(status='skipped'),
            'missing-phase': lambda r: r['completed_phases'].pop(),
            'old-profile': lambda r: r['selected_phases'].pop(),
            'unknown-case': lambda r: r['results'][0].update(catalog_id='WEB-999'),
            'missing-variant': lambda r: r['results'][0].pop('variant'),
            'duplicate': lambda r: r['results'].append(copy.deepcopy(r['results'][0])),
            'missing-cleanup': lambda r: r['cleanup'].pop(),
            'failed-cleanup': lambda r: r['cleanup'][0].update(removed=False),
            'foreign-cleanup': lambda r: r['cleanup'][0].update(name='other-container'),
            'source-missing': lambda r: r['candidate'].pop('source_sha256'),
            'source-not-rechecked': lambda r: r['candidate'].pop('verified_source_sha256'),
            'source-drift': lambda r: r['candidate'].update(verified_source_sha256='d' * 64),
            'helper-missing': lambda r: r['candidate'].pop('operator_sha256'),
            'mutable-image': lambda r: r['candidate'].update(backup_image='localhost/fixture:latest'),
        }
        for name, mutate in mutations.items():
            with self.subTest(name=name):
                candidate = record('full')
                mutate(candidate)
                with self.assertRaises(ValueError):
                    evidence.check(candidate)

    def test_commands_require_exact_cases_and_phases(self):
        for change in ('missing', 'invented', 'misplaced', 'unrelated', 'missing-name'):
            with self.subTest(change=change):
                candidate = record('commands')
                rows = candidate['results']
                case = next(row for row in rows if row['phase'] == 'command_workers')
                if change == 'missing':
                    rows.remove(case)
                elif change == 'invented':
                    case['variant'] = 'nonexistent'
                elif change == 'misplaced':
                    case['phase'] = 'command_provider_roundtrip'
                elif change == 'unrelated':
                    rows.append(dict(status='passed', phase='command_workers',
                                     catalog_id='WEB-10', variant='width-360-keyboard-refresh'))
                else:
                    rows.remove(next(r for r in rows if r['phase'] == 'prepare'))
                with self.assertRaises(ValueError):
                    evidence.check(candidate)

    def test_all_profiles_have_known_assertions(self):
        for profile in evidence.runner.PROFILES:
            with self.subTest(profile=profile):
                evidence.check(record(profile))

    def test_release_requires_matching_candidates_and_browser(self):
        profiles = ('full', 'reporting', 'commands', 'instances', 'custompaths', 'soak', 'capacity')
        with tempfile.TemporaryDirectory() as directory:
            paths = [Path(directory) / (name+'.json') for name in profiles]

            def run(records):
                for path, content in zip(paths, records):
                    path.write_text(json.dumps(content))
                return subprocess.run([sys.executable, str(SCRIPT), '--release', *map(str, paths[:len(records)])],
                                      text=True, capture_output=True)

            records = [record(profile) for profile in profiles]
            records[1]['candidate']['backup_image'] = 'localhost/another-run@sha256:' + 'c' * 64
            result = run(records)
            self.assertEqual(result.returncode, 0, result.stderr)
            for omitted in range(len(records)):
                with self.subTest(missing=profiles[omitted]):
                    self.assertNotEqual(run(records[:omitted]+records[omitted+1:]).returncode, 0)
            duplicates = copy.deepcopy(records)
            duplicates[2] = copy.deepcopy(duplicates[1])
            self.assertNotEqual(run(duplicates).returncode, 0)
            for index, profile in enumerate(profiles):
                for field in ('source_sha256', 'operator_sha256', 'backup_image', 'architecture'):
                    with self.subTest(profile=profile, field=field):
                        changed = copy.deepcopy(records)
                        candidate = changed[index]['candidate']
                        candidate[field] = ('localhost/new@sha256:' + 'd' * 64 if field == 'backup_image'
                                            else 'arm64' if field == 'architecture' else 'd' * 64)
                        if field == 'source_sha256':
                            candidate['verified_source_sha256'] = candidate[field]
                        self.assertNotEqual(run(changed).returncode, 0)
            invented = copy.deepcopy(records)
            invented[2]['results'] = [dict(status='passed', phase='command_workers',
                                           catalog_id='WEB-10', variant='nonexistent')]
            self.assertNotEqual(run(invented).returncode, 0)
            records[0]['results'] = [
                r for r in records[0]['results'] if r['phase'] != 'dashboard'
                or ('catalog_id' not in r and not r['name'].startswith('Chromium'))
            ]
            evidence.check(records[0])  # A non-release run can omit Chromium.
            self.assertNotEqual(run(records).returncode, 0)

    def test_multi_day_observation_replaces_short_driver(self):
        candidate = record('soak')
        observation = next(r for r in candidate['results'] if r['phase'] == 'endurance')
        observation.update(variant='multi-day', requested_seconds=172800,
                           elapsed_seconds=172801, multi_day=True)
        evidence.check(candidate, release=True)

    def test_short_run_cannot_claim_endurance(self):
        for fields in ({'elapsed_seconds':119}, {'cycles':1}, {'multi_day':True},
                       {'variant':'multi-day'}, {'requested_seconds':172800}, {'resource_samples':''}):
            with self.subTest(fields=fields):
                candidate = record('soak')
                next(r for r in candidate['results'] if r['phase'] == 'endurance').update(fields)
                with self.assertRaises(ValueError):
                    evidence.check(candidate)

    def test_capacity_requires_size_and_completed_objectives(self):
        for fields in ({'dataset_bytes':32<<20}, {'snapshot_bytes':0}, {'capture_seconds':301}, {'restore_and_application_seconds':601}):
            with self.subTest(fields=fields):
                candidate = record('capacity')
                next(r for r in candidate['results'] if r['phase'] == 'capacity_objectives').update(fields)
                with self.assertRaises(ValueError):
                    evidence.check(candidate)


if __name__ == '__main__':
    unittest.main()
