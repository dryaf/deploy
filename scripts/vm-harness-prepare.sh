#!/usr/bin/env bash
# Sourced before exporting the disposable VM; no host settings are changed.
: "${DEPLOY_E2E_VM_KIT:?Set DEPLOY_E2E_VM_KIT to a checksummed offline worker image kit}"
python3 "$repo_dir/scripts/prepare-worker-e2e.py" "$test_root/e2e-inputs"
python3 - "$repo_dir" "$test_root" "$DEPLOY_E2E_VM_KIT" <<'PY'
import hashlib,importlib.util,json,os,shutil,subprocess,sys,tarfile
from pathlib import Path
repo,temporary,kit=map(Path,sys.argv[1:]);kit=kit.resolve()
sys.path.insert(0,str(repo/'scripts'))
spec=importlib.util.spec_from_file_location('runner',repo/'scripts/test-worker-e2e.py')
runner=importlib.util.module_from_spec(spec);spec.loader.exec_module(runner)
manifest=json.loads((temporary/'e2e-inputs/inputs.json').read_text())
paths=subprocess.check_output(['git','ls-files','--cached','--others','--exclude-standard','-z'],cwd=repo).split(b'\0')
with tarfile.open(temporary/'e2e-source.tar','w') as archive:
 for raw in sorted(set(paths)-{b''}):
  name=os.fsdecode(raw);path=repo/name
  if path.exists() or path.is_symlink():archive.add(path,arcname=name,recursive=False)
assert runner.source_digest()==manifest['source_sha256'],'source changed while packaging VM test inputs'
catalog=json.loads((kit/'workers/images.json').read_text());image=catalog['images']['amd64']
relative=Path(image['file']);assert not relative.is_absolute() and '..' not in relative.parts
original=kit/'workers'/relative
with original.open('rb') as stream:assert hashlib.file_digest(stream,'sha256').hexdigest()==image['sha256']
destination=temporary/'e2e-inputs/kit/workers';destination.mkdir(parents=True)
(destination/relative).parent.mkdir(parents=True,exist_ok=True)
shutil.copy2(original,destination/relative)
(destination/'images.json').write_text(json.dumps({'version':catalog.get('version',1),'images':{'amd64':image}}))
PY
container_tool cp "$test_root/e2e-inputs" "$container_name:/home/podman/e2e-inputs"
container_tool cp "$test_root/e2e-source.tar" "$container_name:/home/podman/e2e-source.tar"
container_tool exec "$container_name" bash -c '
set -euo pipefail
mkdir -m 700 /home/podman/e2e-repo
tar -xf /home/podman/e2e-source.tar -C /home/podman/e2e-repo
rm /home/podman/e2e-source.tar
chown -R 1000:1000 /home/podman/e2e-inputs /home/podman/e2e-repo
'
