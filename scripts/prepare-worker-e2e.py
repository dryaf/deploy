#!/usr/bin/env python3
"""Package same-source executables and the disposable host image for VM E2E.

This is a test input bundle, not a production qualification or release artifact.
The VM runner rechecks source identity and every executable/image checksum.
"""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[1]
spec=importlib.util.spec_from_file_location('runner',ROOT/'scripts/test-worker-e2e.py')
runner=importlib.util.module_from_spec(spec);spec.loader.exec_module(runner)


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('output',type=Path)
    args=parser.parse_args()
    output=args.output.resolve()
    output.mkdir(mode=0o700,parents=True,exist_ok=True)
    if any(output.iterdir()):
        parser.error('output must be empty to avoid mixing candidate inputs')
    source=runner.source_digest()
    manifest={'version':1,'source_sha256':source,'executables':{}}
    environment=dict(os.environ,CGO_ENABLED='0')
    for name,package in (('deploy','./cmd/deploy'),('todo','./examples/e2e-todo'),
                         ('fixture-admission','./scripts/e2e/fixture-admission.go'),
                         ('ssh-capabilities','./scripts/e2e/ssh-capabilities.go'),
                         ('restore-checker-probe','./scripts/e2e/restore-checker-probe.go')):
        path=output/name
        subprocess.run(['go','build','-trimpath','-buildvcs=false','-ldflags=-buildid=','-o',str(path),package],
                       cwd=ROOT,env=environment,check=True,timeout=300)
        manifest['executables'][name]=hashlib.sha256(path.read_bytes()).hexdigest()
    tag='localhost/deploy-e2e-host:local'
    subprocess.run(['podman','--remote=false','build','-t',tag,'-f',str(ROOT/'scripts/e2e/Containerfile'),str(ROOT/'scripts/e2e')],check=True,timeout=600)
    manifest['host_image']=subprocess.check_output(['podman','--remote=false','image','inspect',tag,'--format','{{.Id}}'],text=True).strip()
    archive=output/'host-image.oci.tar'
    subprocess.run(['podman','--remote=false','save','--format','oci-archive','--output',str(archive),manifest['host_image']],check=True,timeout=300)
    with archive.open('rb') as stream:
        manifest['host_archive_sha256']=hashlib.file_digest(stream,'sha256').hexdigest()
    if runner.source_digest()!=source:
        raise RuntimeError('source changed while preparing test inputs')
    (output/'inputs.json').write_text(json.dumps(manifest,indent=2)+'\n')
    print('Prepared E2E inputs: '+str(output))


if __name__=='__main__':
    main()
