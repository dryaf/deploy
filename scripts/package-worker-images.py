#!/usr/bin/env python3
"""Export exact local core images beside a catalog, or verify the portable kit.

No pulls, pushes, image loads, remote installation or provider requests occur.
"""
import argparse
import fcntl
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import re
import shutil
import stat
import subprocess
import tarfile
import tempfile


def digest(path):
    h = hashlib.sha256()
    with path.open('rb') as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b''):
            h.update(block)
    return h.hexdigest()


def verify_artifact(directory, artifact, name, limit):
    path = Path(artifact['file'])
    if path.name != str(path) or not re.fullmatch(r'[a-f0-9]{64}', artifact['sha256']):
        raise ValueError(name + ' must be a digest-pinned bundle-local file')
    file = directory / path
    if file.is_symlink() or not file.is_file() or not 0 < file.stat().st_size <= limit:
        raise ValueError('bundle ' + name + ' must be a bounded regular file')
    if digest(file) != artifact['sha256']:
        raise ValueError('bundle ' + name + ' changed')


def read_json(path):
    if path.is_symlink() or not path.is_file() or path.stat().st_size > 1024 * 1024:
        raise ValueError('metadata must be a bounded regular file')
    return json.loads(path.read_text())


def archive_json(archive, name):
    member = archive.getmember(name)
    if not member.isfile() or member.size > 1024 * 1024:
        raise ValueError('invalid OCI metadata')
    return archive.extractfile(member).read()


def image_helper_digest(archive, layers):
    """Read the fixed core helper path without executing or extracting an image.

    Whiteouts remove lower-layer contents before the same layer's additions.
    The core image contract uses a regular executable and directory ancestors;
    links at that path are rejected rather than interpreted as another program.
    """
    helper = 'usr/local/bin/deploy'
    ancestors = {'.', 'usr', 'usr/local', 'usr/local/bin'}
    current = None
    for layer in layers:
        removed, supplied = False, None
        seen = set()
        with archive.extractfile('blobs/sha256/' + layer['digest'].split(':')[1]) as stream:
            try:
                with tarfile.open(fileobj=stream, mode='r|*') as contents:
                    for member in contents:
                        path = PurePosixPath(member.name)
                        if path.is_absolute() or '..' in path.parts:
                            raise ValueError('unsafe OCI layer path')
                        if PurePosixPath(helper) in path.parents:
                            raise ValueError('core image helper cannot be a directory')
                        name = str(path)
                        parent = str(path.parent)
                        whiteout = path.name.startswith('.wh.')
                        affects_helper = (name == helper or name in ancestors or
                                          whiteout and parent in ancestors)
                        if not affects_helper:
                            continue
                        if name in seen:
                            raise ValueError('duplicate core helper layer path')
                        seen.add(name)
                        if whiteout:
                            deleted = str(path.parent / path.name[4:])
                            if path.name == '.wh..wh..opq' or deleted == helper or deleted in ancestors:
                                removed = True
                        elif name in ancestors:
                            if not member.isdir() or not member.mode & 0o001:
                                raise ValueError('core helper ancestors must be searchable directories')
                        elif name == helper:
                            if not member.isfile() or member.size <= 0 or member.size > 512 << 20 or member.mode & 0o005 != 0o005:
                                raise ValueError('core image helper must be a bounded regular file readable and executable by the non-root worker')
                            h = hashlib.sha256()
                            with contents.extractfile(member) as body:
                                for block in iter(lambda: body.read(1024 * 1024), b''):
                                    h.update(block)
                            supplied = h.hexdigest()
            except tarfile.TarError as error:
                raise ValueError('unsupported or invalid OCI layer archive') from error
        if removed:
            current = None
        if supplied is not None:
            current = supplied
    return current


def verify_archive(path, reference, arch, helper_sha256):
    if path.is_symlink() or not path.is_file():
        raise ValueError('image archive must be a regular file')
    with tarfile.open(path, 'r:') as archive:
        if json.loads(archive_json(archive, 'oci-layout')).get('imageLayoutVersion') != '1.0.0':
            raise ValueError('unsupported OCI image layout')
        index = json.loads(archive_json(archive, 'index.json'))
        if index.get('schemaVersion') != 2:
            raise ValueError('unsupported OCI index schema')
        manifests = index.get('manifests', [])
        if len(manifests) != 1:
            raise ValueError('core archive must contain one exact platform image')
        manifest_digest = manifests[0]['digest']
        if manifest_digest != reference.rsplit('@', 1)[1]:
            raise ValueError('OCI manifest differs from catalog image identity')
        raw = archive_json(archive, 'blobs/sha256/' + manifest_digest.split(':')[1])
        if 'sha256:' + hashlib.sha256(raw).hexdigest() != manifest_digest:
            raise ValueError('OCI manifest bytes changed')
        manifest = json.loads(raw)
        config_digest = manifest['config']['digest']
        if not re.fullmatch(r'sha256:[a-f0-9]{64}', config_digest):
            raise ValueError('invalid image config digest')
        raw = archive_json(archive, 'blobs/sha256/' + config_digest.split(':')[1])
        if 'sha256:' + hashlib.sha256(raw).hexdigest() != config_digest:
            raise ValueError('OCI config bytes changed')
        config = json.loads(raw)
        if config.get('os') != 'linux' or config.get('architecture') != arch:
            raise ValueError('OCI image architecture differs from catalog')
        if config.get('config', {}).get('Entrypoint') != ['/usr/local/bin/deploy']:
            raise ValueError('core image entrypoint differs from the catalog helper')
        for layer in manifest.get('layers', []):
            value = layer['digest']
            if not re.fullmatch(r'sha256:[a-f0-9]{64}', value):
                raise ValueError('invalid OCI layer digest')
            member = archive.getmember('blobs/sha256/' + value.split(':')[1])
            if not member.isfile() or member.size != layer['size']:
                raise ValueError('OCI layer size changed')
            h = hashlib.sha256()
            with archive.extractfile(member) as stream:
                for block in iter(lambda: stream.read(1024 * 1024), b''):
                    h.update(block)
            if 'sha256:' + h.hexdigest() != value:
                raise ValueError('OCI layer bytes changed')
        if image_helper_digest(archive, manifest.get('layers', [])) != helper_sha256:
            raise ValueError('image helper differs from catalog helper; rebuild matching images and helpers')


def package(directory, verify_only=False):
    catalog = read_json(directory / 'catalog.json')
    if catalog.get('version') != 1 or set(catalog.get('linux', {})) != {'amd64', 'arm64'}:
        raise ValueError('core kit requires a version-1 catalog for amd64 and arm64')
    # Verify all declared executables/archives before exporting any image.
    for arch, entry in catalog['linux'].items():
        image = entry.get('backup_image', '')
        if not re.fullmatch(r'[^\s@]+@sha256:[a-f0-9]{64}', image):
            raise ValueError('core kit requires pinned backup images')
        verify_artifact(directory, entry['helper'], 'helper', 128 << 20)
        for name, limit in (('signal', 512 << 20), ('leds', 8 << 20)):
            if name in entry:
                verify_artifact(directory, entry[name], name, limit)
    result = {'version': 1, 'catalog_sha256': digest(directory / 'catalog.json'), 'images': {}}
    existing = read_json(directory / 'images.json') if verify_only else None
    if existing and (existing.get('version') != 1 or existing.get('catalog_sha256') != result['catalog_sha256'] or set(existing.get('images', {})) != {'amd64', 'arm64'}):
        raise ValueError('image kit does not match the exact catalog')
    for arch in ('amd64', 'arm64'):
        reference = catalog['linux'][arch]['backup_image']
        name = 'backup-' + arch + '-' + reference.rsplit(':', 1)[1] + '.oci.tar'
        path = directory / name
        if verify_only:
            entry = existing['images'][arch]
            if entry.get('file') != name or entry.get('reference') != reference or entry.get('sha256') != digest(path):
                raise ValueError('image archive identity/checksum changed')
        elif not path.exists():
            if shutil.which('skopeo') is None:
                raise ValueError('image kit export requires Skopeo to preserve manifest digests')
            info = json.loads(subprocess.check_output(['podman', 'image', 'inspect', reference]))[0]
            if info.get('Os') != 'linux' or info.get('Architecture') != arch or info.get('Digest') != reference.rsplit('@', 1)[1]:
                raise ValueError('local image does not match the requested platform/digest')
            fd, temporary = tempfile.mkstemp(prefix='.image-', suffix='.oci.tar', dir=directory)
            os.close(fd)
            try:
                store = json.loads(subprocess.check_output(['podman', 'info', '--format', '{{json .Store}}']))
                fields = [store['graphDriverName'], store['graphRoot'], store['runRoot']]
                if any(any(c in value for c in '[]+\n') for value in fields):
                    raise ValueError('unsupported container storage path')
                source = 'containers-storage:[' + fields[0] + '@' + fields[1] + '+' + fields[2] + ']' + reference
                destination = 'oci-archive:' + temporary + ':' + reference.split('@')[0]
                subprocess.run(['podman', 'unshare', 'skopeo', 'copy', '--preserve-digests', source, destination], check=True)
                verify_archive(Path(temporary), reference, arch, catalog['linux'][arch]['helper']['sha256'])
                os.chmod(temporary, 0o644)
                with open(temporary, 'rb') as stream:
                    os.fsync(stream.fileno())
                os.link(temporary, path)  # Never replace an existing immutable archive.
            finally:
                os.unlink(temporary)
        verify_archive(path, reference, arch, catalog['linux'][arch]['helper']['sha256'])
        result['images'][arch] = {'file': name, 'reference': reference, 'sha256': digest(path)}
    if not verify_only:
        fd, temporary = tempfile.mkstemp(prefix='.images-', dir=directory)
        try:
            with os.fdopen(fd, 'w') as stream:
                json.dump(result, stream, indent=2, sort_keys=True)
                stream.write('\n')
                stream.flush()
                os.fsync(stream.fileno())
            os.chmod(temporary, 0o644)
            os.replace(temporary, directory / 'images.json')
            fd = os.open(directory, os.O_RDONLY | os.O_DIRECTORY)
            try:
                os.fsync(fd)
            finally:
                os.close(fd)
        finally:
            if os.path.exists(temporary):
                os.unlink(temporary)
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('bundle', type=Path)
    parser.add_argument('--verify-only', action='store_true')
    args = parser.parse_args()
    # Coordinate with Go bundle publication and other exporters.
    flags = os.O_RDONLY if args.verify_only else os.O_RDWR | os.O_CREAT
    fd = os.open(args.bundle / 'bundle.lock', flags | os.O_NOFOLLOW | os.O_NONBLOCK, 0o600)
    try:
        info = os.fstat(fd)
        if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1:
            raise ValueError('bundle lock must be a regular file without hardlinks')
        fcntl.flock(fd, fcntl.LOCK_SH if args.verify_only else fcntl.LOCK_EX)
        package(args.bundle, args.verify_only)
    finally:
        os.close(fd)
    print('Core image kit verified.' if args.verify_only else 'Core image kit exported; live qualification remains separate.')


if __name__ == '__main__':
    main()
