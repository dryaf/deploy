#!/usr/bin/env python3
"""Index explicit catalog/test links without treating a reference as coverage.

The report distinguishes baseline method links, explicit scenario IDs and files
containing tagged Go integration tests. Unmapped families remain visible. This
does not promote synthetic fixtures to real-provider or hardware evidence.
"""
import argparse
import ast
import json
from pathlib import Path
import re

ROOT = Path(__file__).resolve().parents[1]
ID = re.compile(r'\b(?:ENV|PKG|DEP|INV|ENR|CAP|TRN|ARC|RET|RST|REC|SCH|MON|NOT|TEL|SIG|WEB|SEC|OPS|CMD|LED)-\d{2}\b')


def index():
    catalog = (ROOT/'docs/development/e2e-test-catalog.md').read_text()
    cases = {}
    for line in catalog.splitlines():
        cells = [c.strip() for c in line.split('|')]
        if len(cells) != 7 or not ID.fullmatch(cells[1]):
            continue
        identifier, priority, profile, requirement, baseline = cells[1:6]
        if identifier in cases:
            raise ValueError('Duplicate catalog family '+identifier)
        cases[identifier] = dict(priority=priority, required_profile=profile,
            requirement=requirement, baseline=baseline, references=[])
    if len(cases) != 264:
        raise ValueError('Catalog family count changed; review the index contract')
    methods = {}
    for path in [ROOT/'scripts/test-worker-e2e.py', *sorted((ROOT/'scripts/e2e').glob('*.py'))]:
        if path.name.startswith('test_'):
            continue
        source = path.read_text()
        tree = ast.parse(source)
        for node in tree.body:
            if not isinstance(node, ast.ClassDef):
                continue
            for method in node.body:
                if not isinstance(method, (ast.FunctionDef, ast.AsyncFunctionDef)):
                    continue
                reference = dict(file=str(path.relative_to(ROOT)), entrypoint=method.name, scope='scenario')
                methods[method.name] = reference
                # A scenario may select its identifier from a literal tuple.
                identifiers = {v.value for v in ast.walk(method) if isinstance(v, ast.Constant)
                               and isinstance(v.value, str) and ID.fullmatch(v.value)}
                for identifier in identifiers:
                    if identifier not in cases:
                        raise ValueError('Unknown scenario ID '+identifier+' in '+str(path))
                    cases[identifier]['references'].append(reference)
    for identifier, case in cases.items():
        match = re.fullmatch(r'[VP]:(\w+)', case['baseline'])
        if match:
            name = match.group(1)
            if name not in methods:
                raise ValueError('Missing baseline scenario '+name)
            if methods[name] not in case['references']:
                case['references'].append(methods[name])
    for path in sorted((ROOT/'internal').rglob('*test.go')):
        source = path.read_text()
        identifiers = set(ID.findall(source))
        if not identifiers:
            continue
        tests = re.findall(r'^func (Test\w+)\(t \*testing.T\)', source, re.M)
        if not tests:
            continue
        tags = source.splitlines()[0].removeprefix('//go:build ') if source.startswith('//go:build ') else ''
        for identifier in identifiers:
            if identifier not in cases:
                raise ValueError('Unknown Go test ID '+identifier+' in '+str(path))
            cases[identifier]['references'].append(dict(file=str(path.relative_to(ROOT)),
                entrypoints=tests, scope='test-file', build_constraint=tags))
    links = json.loads((ROOT/'scripts/e2e/catalog-links.json').read_text())
    if links['version'] != 1:
        raise ValueError('Unsupported catalog reference schema')
    for link in links['links']:
        if not link['boundary'] or not link['profile'] or not link['files']:
            raise ValueError('Reference must name its execution boundary')
        for filename in link['files']:
            path = ROOT / filename
            if not path.is_file() or not path.resolve().is_relative_to(ROOT):
                raise ValueError('Missing or unsafe catalog reference '+filename)
            source = path.read_text()
            reference = dict(file=filename, scope='supporting-file',
                             profile=link['profile'], boundary=link['boundary'])
            if filename.endswith('_test.go'):
                reference['entrypoints'] = re.findall(r'^func (Test\w+)\(t \*testing.T\)', source, re.M)
                if not reference['entrypoints']:
                    raise ValueError('Referenced file has no Go tests '+filename)
                reference['build_constraint'] = source.splitlines()[0].removeprefix('//go:build ') if source.startswith('//go:build ') else ''
            for identifier in link['families']:
                if identifier not in cases:
                    raise ValueError('Unknown linked family '+identifier)
                cases[identifier]['references'].append(reference)
    manual = {
        'RST-12': 'Largest realistic dataset and agreed recovery objectives on the intended physical target.',
        'SCH-02': 'Production qualification on the intended target; synthetic scheduled-run admission is separately automated under SCH-01/SCH-03.',
        'NOT-16': 'Approved live provider destinations and recipient observations.',
        'TEL-09': 'Dedicated live bot/chat and recipient observations.',
        'TEL-10': 'Operator-controlled live bot/chat revocation and restoration.',
        'SIG-19': 'Native target CPU/RAM/task-limit endurance, including physical ARM when deployed.',
        'OPS-06': 'Intended target storage and operator-defined capture/restore objectives.',
        'LED-02': 'Physical electrical/visible output on the selected device.',
    }
    for identifier, reason in manual.items():
        if identifier not in cases:
            raise ValueError('Unknown manual family '+identifier)
        cases[identifier]['manual_boundary'] = reason
    for identifier, case in cases.items():
        if re.search(r'\b[LH]\b', case['required_profile']):
            case.setdefault('manual_boundary', 'Live provider and/or physical target variants require manual execution; automated supporting variants remain separate.')
    return dict(version=1, interpretation='References locate tests; they do not establish complete family coverage or a passed execution.',
        manual_boundaries=['Live Telegram/Signal recipients and native ARM/hardware remain manual by operator decision.'],
        families=cases, unmapped=[identifier for identifier, case in cases.items() if not case['references'] and not case.get('manual_boundary')],
        manual_only=[identifier for identifier, case in cases.items() if not case['references'] and case.get('manual_boundary')])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--output', type=Path, help='write the reviewable JSON index; no evidence is fabricated')
    parser.add_argument('--require-mapped', action='store_true', help='reject missing references; this does not assert complete coverage or execution')
    args = parser.parse_args()
    report = index()
    if args.output:
        args.output.parent.mkdir(parents=True, exist_ok=True)
        args.output.write_text(json.dumps(report, indent=2)+'\n')
    print('Validated '+str(len(report['families']))+' catalog families and their explicit test references.')
    print('Families needing an explicit test mapping: '+' '.join(report['unmapped']))
    print('Manual-only families: '+' '.join(report['manual_only']))
    if args.require_mapped and report['unmapped']:
        raise SystemExit(1)


if __name__ == '__main__':
    main()
