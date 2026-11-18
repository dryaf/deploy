#!/usr/bin/env python3
"""Offline image-kit identity and corruption checks; no container engine calls."""
import gzip
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile
import unittest

sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location('imagekit', Path(__file__).with_name('package-worker-images.py'))
kit = importlib.util.module_from_spec(spec)
spec.loader.exec_module(kit)
HELPER = b'fixture executable'
HELPER_PATH = 'usr/local/bin/deploy'


def hashed(raw):
    return hashlib.sha256(raw).hexdigest()


def layer_bytes(entries):
    out = io.BytesIO()
    with tarfile.open(fileobj=out, mode='w') as archive:
        for name, value in entries:
            member = tarfile.TarInfo(name)
            if isinstance(value, tarfile.TarInfo):
                member = value
                body = b''
            elif isinstance(value, tuple):
                member, body = value
                member.size = len(body)
            else:
                body = value
                member.size = len(body)
                member.mode = 0o755 if name == HELPER_PATH else 0o644
            archive.addfile(member, io.BytesIO(body))
    return out.getvalue()


class ImageKitTests(unittest.TestCase):
    def fixture(self, root, arch='arm64', corrupt=False, layers=None, compressed=False):
        raw_layers = layers if layers is not None else [layer_bytes([(HELPER_PATH, HELPER)])]
        blobs = [gzip.compress(raw) if compressed else raw for raw in raw_layers]
        config = json.dumps({'os': 'linux', 'architecture': arch,
                             'config': {'Entrypoint': ['/usr/local/bin/deploy']},
                             'rootfs': {'type': 'layers', 'diff_ids': ['sha256:' + hashed(raw) for raw in raw_layers]}}).encode()
        manifest = json.dumps({'schemaVersion': 2, 'config': {'digest': 'sha256:' + hashed(config)},
                               'layers': [{'digest': 'sha256:' + hashed(raw), 'size': len(raw)} for raw in blobs]}).encode()
        image = 'sha256:' + hashed(manifest)
        path = root / (arch + '.oci.tar')
        with tarfile.open(path, 'w') as archive:
            entries = {'oci-layout': b'{"imageLayoutVersion":"1.0.0"}',
                       'index.json': json.dumps({'schemaVersion': 2, 'manifests': [{'digest': image}]}).encode(),
                       'blobs/sha256/' + hashed(manifest): manifest,
                       'blobs/sha256/' + hashed(config): config}
            entries.update({'blobs/sha256/' + hashed(raw): b'X' + raw[1:] if corrupt else raw for raw in blobs})
            for name, raw in entries.items():
                item = tarfile.TarInfo(name)
                item.size = len(raw)
                archive.addfile(item, io.BytesIO(raw))
        return path, 'localhost/backup@' + image

    def bundle(self, root):
        catalog = {'version': 1, 'linux': {}}
        for arch in ('amd64', 'arm64'):
            path, reference = self.fixture(root, arch)
            path.rename(root / ('backup-' + arch + '-' + reference.rsplit(':', 1)[1] + '.oci.tar'))
            helper = 'helper-' + arch
            (root / helper).write_bytes(HELPER)
            catalog['linux'][arch] = {'backup_image': reference, 'helper': {'file': helper, 'sha256': hashed(HELPER)}}
        (root / 'catalog.json').write_text(json.dumps(catalog))
        (root / 'bundle.lock').touch()
        kit.package(root)
        return catalog

    def test_exact_platform_manifest_and_embedded_helper(self):
        with tempfile.TemporaryDirectory() as tmp:
            path, reference = self.fixture(Path(tmp))
            kit.verify_archive(path, reference, 'arm64', hashed(HELPER))
            for image, arch, helper, error in [
                (reference, 'amd64', hashed(HELPER), 'architecture'),
                ('localhost/backup@sha256:' + 'a' * 64, 'arm64', hashed(HELPER), 'identity'),
                (reference, 'arm64', hashed(b'other build'), 'image helper')]:
                with self.subTest(error=error), self.assertRaisesRegex(ValueError, error):
                    kit.verify_archive(path, image, arch, helper)

    def test_layer_corruption_is_not_blessed_by_new_outer_checksum(self):
        with tempfile.TemporaryDirectory() as tmp:
            path, reference = self.fixture(Path(tmp), corrupt=True)
            with self.assertRaisesRegex(ValueError, 'layer bytes'):
                kit.verify_archive(path, reference, 'arm64', hashed(HELPER))

    def test_symlink_archive_is_rejected(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            path, reference = self.fixture(root)
            link = root / 'link.tar'
            link.symlink_to(path)
            with self.assertRaisesRegex(ValueError, 'regular file'):
                kit.verify_archive(link, reference, 'arm64', hashed(HELPER))

    def test_upper_layers_and_compression_select_actual_helper(self):
        for compressed in (False, True):
            with self.subTest(compressed=compressed), tempfile.TemporaryDirectory() as tmp:
                layers = [layer_bytes([(HELPER_PATH, HELPER)]), layer_bytes([(HELPER_PATH, b'new build')])]
                path, reference = self.fixture(Path(tmp), layers=layers, compressed=compressed)
                kit.verify_archive(path, reference, 'arm64', hashed(b'new build'))
                with self.assertRaisesRegex(ValueError, 'image helper'):
                    kit.verify_archive(path, reference, 'arm64', hashed(HELPER))

    def test_whiteouts_links_and_permissions_reject_unusable_helper(self):
        link = tarfile.TarInfo(HELPER_PATH)
        link.type, link.linkname = tarfile.SYMTYPE, '/other/deploy'
        ancestor = tarfile.TarInfo('usr/local/bin')
        ancestor.type, ancestor.linkname = tarfile.SYMTYPE, '/other/bin'
        private_helper = tarfile.TarInfo(HELPER_PATH)
        private_helper.mode = 0o700
        private_parent = tarfile.TarInfo('usr/local/bin')
        private_parent.type, private_parent.mode = tarfile.DIRTYPE, 0o700
        cases = [[('usr/local/bin/.wh.deploy', b'')], [('usr/.wh.local', b'')],
                 [('usr/local/bin/.wh..wh..opq', b'')], [(HELPER_PATH, link)], [('usr/local/bin', ancestor)],
                 [(HELPER_PATH + '/child', b'cannot turn an executable into a directory')],
                 [(HELPER_PATH, (private_helper, HELPER))], [('usr/local/bin', private_parent)]]
        for upper in cases:
            with self.subTest(upper=upper), tempfile.TemporaryDirectory() as tmp:
                path, reference = self.fixture(Path(tmp), layers=[layer_bytes([(HELPER_PATH, HELPER)]), layer_bytes(upper)])
                with self.assertRaises(ValueError):
                    kit.verify_archive(path, reference, 'arm64', hashed(HELPER))

    def test_opaque_whiteout_does_not_delete_same_layer_replacement(self):
        with tempfile.TemporaryDirectory() as tmp:
            path, reference = self.fixture(Path(tmp), layers=[layer_bytes([(HELPER_PATH, b'old')]),
                layer_bytes([(HELPER_PATH, HELPER), ('usr/local/bin/.wh..wh..opq', b'')])])
            kit.verify_archive(path, reference, 'arm64', hashed(HELPER))

    def test_mixed_build_rejected_on_export_and_verification(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            catalog = self.bundle(root)
            before = (root / 'images.json').read_bytes()
            for arch in ('amd64', 'arm64'):
                (root / catalog['linux'][arch]['helper']['file']).write_bytes(b'new build')
                catalog['linux'][arch]['helper']['sha256'] = hashed(b'new build')
            (root / 'catalog.json').write_text(json.dumps(catalog))
            with self.assertRaisesRegex(ValueError, 'image helper'):
                kit.package(root)
            self.assertEqual(before, (root / 'images.json').read_bytes())
            metadata = json.loads(before)
            metadata['catalog_sha256'] = kit.digest(root / 'catalog.json')
            (root / 'images.json').write_text(json.dumps(metadata))
            with self.assertRaisesRegex(ValueError, 'image helper'):
                kit.package(root, verify_only=True)

    def test_optional_provider_artifacts_are_verified_on_export_and_verification(self):
        for name in ('signal', 'leds'):
            for damage in ('changed', 'missing', 'symlink', 'directory', 'empty', 'oversized', 'escape'):
                with self.subTest(name=name, damage=damage), tempfile.TemporaryDirectory() as tmp:
                    root = Path(tmp)
                    catalog = self.bundle(root)
                    artifact = root / name
                    artifact.write_bytes(b'optional runtime')
                    catalog['linux']['arm64'][name] = {'file': name, 'sha256': hashed(artifact.read_bytes())}
                    (root / 'catalog.json').write_text(json.dumps(catalog))
                    kit.package(root)
                    kit.package(root, verify_only=True)
                    before = (root / 'images.json').read_bytes()
                    if damage == 'changed':
                        artifact.write_bytes(b'changed runtime')
                    elif damage == 'missing':
                        artifact.unlink()
                    elif damage == 'symlink':
                        original = root / 'original'
                        artifact.rename(original)
                        artifact.symlink_to(original)
                    elif damage == 'directory':
                        artifact.unlink()
                        artifact.mkdir()
                    elif damage == 'empty':
                        artifact.write_bytes(b'')
                    elif damage == 'oversized':
                        with artifact.open('wb') as stream:
                            stream.truncate((512 << 20 if name == 'signal' else 8 << 20) + 1)
                    else:
                        catalog['linux']['arm64'][name]['file'] = '../' + name
                        (root / 'catalog.json').write_text(json.dumps(catalog))
                    for verify_only in (False, True):
                        with self.assertRaisesRegex(ValueError, name):
                            kit.package(root, verify_only=verify_only)
                    self.assertEqual(before, (root / 'images.json').read_bytes())

    @unittest.skipIf(os.geteuid() == 0, 'read-only permissions require an unprivileged user')
    def test_cli_verifies_read_only_kit_without_writing(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self.bundle(root)
            for file in root.iterdir():
                file.chmod(0o444)
            before = {p.name: (kit.digest(p), p.stat().st_mtime_ns) for p in root.iterdir()}
            root.chmod(0o555)
            try:
                result = subprocess.run([sys.executable, str(Path(kit.__file__).resolve()), str(root), '--verify-only'], capture_output=True, text=True)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(before, {p.name: (kit.digest(p), p.stat().st_mtime_ns) for p in root.iterdir()})
            finally:
                root.chmod(0o700)


if __name__ == '__main__':
    unittest.main()
