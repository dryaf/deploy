"""Cancellation must not kill an SDK client halfway through owned mutation."""
import subprocess
import sys
import tempfile
from pathlib import Path
import unittest

ROOT = Path(__file__).resolve().parents[2]


class CancellationTests(unittest.TestCase):
    def test_interrupted_command_finishes_owned_mutation_and_reaps_child(self):
        with tempfile.TemporaryDirectory() as temporary:
            driver = r'''
import importlib.util,os,signal,sys
from pathlib import Path
sys.path.insert(0,sys.argv[1]+'/scripts')
spec=importlib.util.spec_from_file_location('runner',sys.argv[1]+'/scripts/test-worker-e2e.py')
runner=importlib.util.module_from_spec(spec);spec.loader.exec_module(runner)
scenario=runner.Scenario.__new__(runner.Scenario)
scenario.root=Path(sys.argv[2]);scenario.counter=0
def cancel(signum,frame):raise runner.E2EInterrupted('fixture SIGTERM')
signal.signal(signal.SIGTERM,cancel)
child="""
import os,signal,sys,time
from pathlib import Path
root=Path(sys.argv[1]);(root/'child.pid').write_text(str(os.getpid()))
os.kill(os.getppid(),signal.SIGTERM)
time.sleep(.2)
(root/'operation-committed').write_text('owned mutation completed')
print('owned transaction finished',flush=True)
"""
try:scenario.command([sys.executable,'-c',child,str(scenario.root)],timeout=5)
except runner.E2EInterrupted:pass
else:raise AssertionError('cancellation was reported as successful command completion')
assert (scenario.root/'operation-committed').read_text()=='owned mutation completed'
pid=int((scenario.root/'child.pid').read_text())
try:os.waitpid(pid,os.WNOHANG)
except ChildProcessError:pass
else:raise AssertionError('interrupted command left an unreaped child')
logs=list(scenario.root.glob('*.log'));assert len(logs)==1
assert 'owned transaction finished' in logs[0].read_text()
'''
            result = subprocess.run([sys.executable, '-c', driver, str(ROOT), temporary],
                                    text=True, capture_output=True, timeout=10)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)


if __name__ == '__main__':
    unittest.main()
