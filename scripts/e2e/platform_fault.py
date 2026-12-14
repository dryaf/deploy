#!/usr/bin/env python3
"""Change only disposable SSH inspection facts; refuse any attempted mutation."""
import json
import os
from pathlib import Path
import subprocess
import sys

root = Path('/home/podman/e2e-platform-fault')
original = os.environ['SSH_ORIGINAL_COMMAND']
if 'u=pwd.getpwuid(os.getuid())' not in original:
    # An invalid platform must never reach bootstrap or a manager mutation.
    (root/'unexpected-command').write_text('unexpected command after platform inspection')
    sys.exit(93)
result = subprocess.run(['bash', '-c', original], capture_output=True, timeout=20)
assert result.returncode == 0
facts = json.loads(result.stdout)
field, value = json.loads((root/'mode').read_text())
facts[field] = value
(root/'entered').write_text(field)
print(json.dumps(facts))
