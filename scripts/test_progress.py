#!/usr/bin/env python3
"""Show elapsed time during long checks. Keep Go JSONL logs usable by the audits."""
import argparse
from contextlib import contextmanager
import json
import os
from pathlib import Path
import signal
import subprocess
import sys
import threading
import time


def duration(seconds):
    minutes, seconds = divmod(int(seconds), 60)
    hours, minutes = divmod(minutes, 60)
    return f'{hours:02}:{minutes:02}:{seconds:02}'


def status(message):
    print(f'[{time.strftime("%H:%M:%S")}] {message}', file=sys.stderr, flush=True)


class GoResults:
    """Track top-level tests, excluding paused parallel tests and nested cases."""

    def __init__(self):
        self.active = {}
        self.counts = {'pass': 0, 'skip': 0, 'fail': 0}
        self.times = []
        self.packages = set()

    def feed(self, line):
        try:
            event = json.loads(line)
        except ValueError:
            return  # Keep compiler diagnostics in the raw log.
        package, name, action = (event.get(k) for k in ('Package', 'Test', 'Action'))
        if not name:
            if action == 'start':
                self.packages.add(package)
            elif action in ('pass', 'fail', 'skip'):
                self.packages.discard(package)
            return
        if '/' in name:
            return
        key = (package, name)
        if action in ('run', 'cont'):
            self.active[key] = time.monotonic()
        elif action == 'pause':
            self.active.pop(key, None)
        elif action in ('pass', 'fail', 'skip'):
            self.active.pop(key, None)
            self.counts[action] += 1
            if 'Elapsed' in event:
                self.times.append((event['Elapsed'], package, name))

    def summary(self, live=True):
        counts = self.counts
        text = f"{counts['pass']} passed, {counts['skip']} skipped, {counts['fail']} failed"
        active = self.active.copy()
        if not live and (active or self.packages):
            text += ' | unfinished events'
        elif active:
            (package, name), since = min(active.items(), key=lambda item: item[1])
            text += f' | {len(active)} active | {package.split("/")[-1]}.{name} for {duration(time.monotonic()-since)}'
        elif self.packages:
            text += f' | {len(self.packages)} packages in progress'
        return text

    def slowest(self, limit):
        for elapsed, package, name in sorted(self.times, reverse=True)[:limit]:
            status(f'{elapsed:9.2f}s  {package}.{name}')


@contextmanager
def progress(label, detail=None, interval=30):
    started = time.monotonic()
    stop = threading.Event()

    def report(state):
        extra = ' | ' + detail() if detail else ''
        status(f'{label} | {state} | {duration(time.monotonic()-started)}{extra}')

    def tick():
        while not stop.wait(interval):
            report('running')

    report('start')
    thread = threading.Thread(target=tick, daemon=True)
    thread.start()
    try:
        yield
    finally:
        stop.set()
        thread.join()
        report('finished' if sys.exc_info()[0] is None else 'stopped')


@contextmanager
def process(command, *, cleanup_timeout=None, **kwargs):
    # A stop sent to the wrapper alone must also reach its test processes.
    def terminate(signum, frame):
        raise SystemExit(128 + signum)

    previous = signal.signal(signal.SIGTERM, terminate)
    try:
        with subprocess.Popen(command, start_new_session=True, **kwargs) as child:
            try:
                yield child
            except BaseException:
                if child.poll() is None:
                    try:
                        if cleanup_timeout:
                            # The E2E runner lets any in-flight Podman mutation
                            # settle before removing the resources it owns.
                            child.terminate()
                        else:
                            os.killpg(child.pid, signal.SIGTERM)
                        child.communicate(timeout=cleanup_timeout or 30)
                    except subprocess.TimeoutExpired:
                        os.killpg(child.pid, signal.SIGKILL)
                    except ProcessLookupError:
                        pass
                raise
    finally:
        signal.signal(signal.SIGTERM, previous)


def run_go(command, path, *, env=None, cwd=None, interval=30, check=True):
    """Relay events unchanged and keep progress on the terminal, even during silence."""
    path.parent.mkdir(parents=True, exist_ok=True)
    results = GoResults()
    status(f'Log: {path}')
    with path.open('wb') as log, progress(path.stem, results.summary, interval):
        with process(command, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, env=env, cwd=cwd) as child:
            for line in child.stdout:
                log.write(line)
                log.flush()
                results.feed(line)
            code = child.wait()
        if code:
            status(f'FAILED (exit {code}) | see {path}')
            if check:
                raise SystemExit(code if code > 0 else 128 - code)
    results.slowest(3)
    return code


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    modes = parser.add_subparsers(dest='mode', required=True)
    go = modes.add_parser('go', help='run go test with JSON logging')
    go.add_argument('log', type=Path)
    go.add_argument('args', nargs=argparse.REMAINDER)
    timed = modes.add_parser('time', help='time a command with its usual output')
    timed.add_argument('label')
    timed.add_argument('command', nargs=argparse.REMAINDER)
    report = modes.add_parser('report', help='show slow tests in existing Go JSONL files')
    report.add_argument('logs', nargs='+', type=Path)
    args = parser.parse_args()
    if args.mode == 'go':
        run_go(['go', 'test', '-json', *args.args], args.log)
    elif args.mode == 'time':
        with progress(args.label), process(args.command) as child:
            code = child.wait()
            if code:
                raise SystemExit(code if code > 0 else 128 - code)
    else:
        for path in args.logs:
            results = GoResults()
            with path.open('rb') as log:
                for line in log:
                    results.feed(line)
            status(f'{path} | {results.summary(live=False)}')
            results.slowest(10)


if __name__ == '__main__':
    main()
