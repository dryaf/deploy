#!/usr/bin/env python3
import importlib.util
import json
from pathlib import Path
import sys
import unittest

sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location('gate', Path(__file__).with_name('check-first-release-results.py'))
gate = importlib.util.module_from_spec(spec)
spec.loader.exec_module(gate)


class GateTests(unittest.TestCase):
    def events(self):
        return [{'Action': 'pass', 'Package': package, 'Test': name}
                for package, name in gate.CORE_REQUIRED] + [
                    {'Action': 'output', 'Package': gate.PACKAGE, 'Test': name,
                     'Output': f'    --- PASS: {name}/{child} (1.0s)\n'}
                    for name, child in gate.INNER_CASES.items()
                ] + [{'Action': 'pass', 'Package': package} for package in gate.REQUIRED_PACKAGES]

    def test_complete_results(self):
        self.assertEqual(gate.audit(map(json.dumps, self.events())), len(gate.CORE_REQUIRED))

    def test_missing_filesystem_regression_fails(self):
        events = [event for event in self.events()
                  if event.get('Test') != 'TestReadOpenRetriesAtomicReplacementWithoutAcceptingUnsafeFiles']
        with self.assertRaisesRegex(ValueError, 'TestReadOpenRetriesAtomicReplacement'):
            gate.audit(map(json.dumps, events))

    def test_monitor_review_regressions_cannot_be_skipped(self):
        selected = [(package, name) for package, name in gate.CORE_REQUIRED
                    if package.endswith('/monitor') or name.startswith('TestMonitor')
                    or name == 'TestWorkersGuideResumesMonitoringCoordinator']
        self.assertEqual(len(selected), 14)
        for package, name in selected:
            with self.subTest(name=name):
                events = self.events()
                for event in events:
                    if event.get('Package') == package and event.get('Test') == name:
                        event['Action'] = 'skip'
                with self.assertRaisesRegex(ValueError, 'missing/skipped'):
                    gate.audit(map(json.dumps, events))

    def test_skipped_or_missing_core_fixture_fails(self):
        for action in ('skip', 'run'):
            events = self.events()
            events[0]['Action'] = action
            with self.assertRaisesRegex(ValueError, 'missing/skipped'):
                gate.audit(map(json.dumps, events))

    def test_web_overview_regressions_cannot_be_skipped(self):
        selected = [(package, name) for package, name in gate.CORE_REQUIRED if name.startswith('TestWeb')]
        self.assertEqual(len(selected), 5)
        for package, name in selected:
            with self.subTest(name=name):
                events = self.events()
                for event in events:
                    if event.get('Package') == package and event.get('Test') == name:
                        event['Action'] = 'skip'
                with self.assertRaisesRegex(ValueError, 'missing/skipped'):
                    gate.audit(map(json.dumps, events))

    def test_unrelated_package_failure_and_truncated_run_fail(self):
        events = self.events() + [{'Action': 'fail', 'Package': 'other/package'}]
        with self.assertRaisesRegex(ValueError, 'other/package'):
            gate.audit(map(json.dumps, events))
        truncated = [event for event in self.events()
                     if event.get('Test') or event.get('Package') != gate.PACKAGE]
        with self.assertRaisesRegex(ValueError, 'completed coordinator'):
            gate.audit(map(json.dumps, truncated))
        with self.assertRaisesRegex(ValueError, 'unfinished package'):
            gate.audit(map(json.dumps, self.events() + [{'Action': 'start', 'Package': 'still/running'}]))

    def test_empty_namespace_selection_cannot_pass(self):
        events = [event for event in self.events() if event['Action'] != 'output']
        with self.assertRaisesRegex(ValueError, 'missing/skipped'):
            gate.audit(map(json.dumps, events))

    def test_coordinator_only_log_is_not_the_core_package_gate(self):
        events = [event for event in self.events() if event['Package'] == gate.PACKAGE]
        with self.assertRaisesRegex(ValueError, 'internal/backup'):
            gate.audit(map(json.dumps, events))

    def test_recovery_profile_requires_native_cases(self):
        events = [{'Action': 'pass', 'Package': package, 'Test': name}
                  for package, name in gate.RECOVERY_REQUIRED]
        events += [{'Action': 'pass', 'Package': package} for package in {package for package, _ in gate.RECOVERY_REQUIRED}]
        self.assertEqual(gate.audit(map(json.dumps, events), 'recovery'), 3)
        events[0]['Action'] = 'skip'
        with self.assertRaisesRegex(ValueError, 'missing/skipped'):
            gate.audit(map(json.dumps, events), 'recovery')

    def test_race_profile_requires_all_other_core_packages(self):
        events = [event for event in self.events() if event['Package'] not in (gate.INSTALLER_PACKAGE, gate.RUNTIME_PACKAGE)]
        self.assertEqual(gate.audit(map(json.dumps, events), 'race'), len(gate.CORE_REQUIRED))
        with self.assertRaisesRegex(ValueError, 'notification/install'):
            gate.audit(map(json.dumps, events))
        events.append({'Action': 'fail', 'Package': gate.INSTALLER_PACKAGE})
        with self.assertRaisesRegex(ValueError, 'failed:'):
            gate.audit(map(json.dumps, events), 'race')

    def test_installer_profile_requires_every_named_core_case(self):
        events = [{'Action': 'pass', 'Package': gate.INSTALLER_PACKAGE, 'Test': name}
                  for name in gate.INSTALLER_CORE_TESTS]
        events.append({'Action': 'pass', 'Package': gate.INSTALLER_PACKAGE})
        self.assertEqual(gate.audit(map(json.dumps, events), 'installer'), len(gate.INSTALLER_CORE_TESTS))
        events[0]['Action'] = 'skip'
        with self.assertRaisesRegex(ValueError, 'missing/skipped'):
            gate.audit(map(json.dumps, events), 'installer')
        with self.assertRaisesRegex(ValueError, 'missing/skipped'):
            gate.audit(map(json.dumps, []), 'installer')

    def test_runtime_profile_requires_every_named_core_case(self):
        events = [{'Action': 'pass', 'Package': gate.RUNTIME_PACKAGE, 'Test': name}
                  for name in gate.RUNTIME_CORE_TESTS]
        events.append({'Action': 'pass', 'Package': gate.RUNTIME_PACKAGE})
        self.assertEqual(gate.audit(map(json.dumps, events), 'runtime'), len(gate.RUNTIME_CORE_TESTS))
        events[0]['Action'] = 'skip'
        with self.assertRaisesRegex(ValueError, 'missing/skipped'):
            gate.audit(map(json.dumps, events), 'runtime')
        with self.assertRaisesRegex(ValueError, 'missing/skipped'):
            gate.audit(map(json.dumps, []), 'runtime')

    def test_installer_profile_is_explicit_and_excludes_deferred_stress(self):
        self.assertEqual(len(gate.INSTALLER_CORE_TESTS), len(set(gate.INSTALLER_CORE_TESTS)))
        for name in ('TestManagedRepeatedCommandRecovery', 'TestManagedSignalRepeatedRecovery'):
            self.assertNotIn(name, gate.INSTALLER_CORE_TESTS)
        for name in ('TestManagedRepeatedRecoveryLifecycle', 'TestSharedActivityServiceResumesWithoutChangingQueuedAuthority', 'TestManagedEnrolledProducerPolicyDurableBoundaries'):
            self.assertIn(name, gate.INSTALLER_CORE_TESTS)

    def test_unknown_profile_is_rejected(self):
        with self.assertRaisesRegex(ValueError, 'unknown'):
            gate.audit(map(json.dumps, self.events()), 'unknown')


if __name__ == '__main__':
    unittest.main()
