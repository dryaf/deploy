#!/usr/bin/env python3
"""Exercise actual SSH keys and forced commands without printing private bytes."""
import json
import struct
import subprocess
import sys

monitor, backup = map(json.loads, sys.argv[1:])


def request(key, command, payload, options=()):
    argv = ['ssh', '-F', '/dev/null', '-o', 'BatchMode=yes', '-o', 'IdentitiesOnly=yes',
            '-o', 'IdentityAgent=none', '-o', 'StrictHostKeyChecking=yes',
            '-o', 'GlobalKnownHostsFile=/dev/null', '-o', 'ConnectTimeout=3',
            '-o', 'UserKnownHostsFile=' + json.dumps(monitor['known_hosts_file']), '-i', key,
            '-p', str(monitor['port']), *options, monitor['user'] + '@' + monitor['host'], *command]
    return subprocess.run(argv, input=payload, capture_output=True, timeout=10)


valid = {'version': 1, 'policy_hash': monitor['policy_hash'], 'nonce': 'n-' + 'a' * 32}
payload = json.dumps(valid).encode()


def healthy():
    result = request(monitor['key_file'], ['collect'], payload)
    assert result.returncode == 0, result.stderr
    response = json.loads(result.stdout)
    assert response['policy_hash'] == valid['policy_hash'] and response['nonce'] == valid['nonce']
    assert response['observations']


healthy()
for name, change in (
        ('foreign-path', {'path': '/home/podman/.ssh/authorized_keys'}),
        ('foreign-unit', {'unit': 'sshd.service'}),
        ('foreign-container', {'container': 'unapproved'}),
        ('foreign-command', {'command': 'touch /home/podman/monitor-key-escaped'}),
        ('wrong-policy', {'policy_hash': 'f' * 64}),
        ('wrong-version', {'version': 99})):
    result = request(monitor['key_file'], ['collect'], json.dumps(valid | change).encode())
    assert result.returncode != 0 and not result.stdout, name
    assert b'Permission denied (publickey)' not in result.stderr, name
    healthy()
    print(name)

for command in ('id', 'cat /home/podman/.ssh/authorized_keys', 'collect; touch /home/podman/monitor-key-escaped'):
    result = request(monitor['key_file'], [command], payload)
    assert result.returncode != 0 and b'Monitor agent request rejected' in result.stderr, (command, result.returncode, result.stdout, result.stderr)
    healthy()
print('monitor-command-grammar')

result = request(backup['key_file'], ['collect'], payload)
assert result.returncode != 0 and b'does not accept commands' in result.stderr, (result.returncode, result.stdout, result.stderr)
print('backup-key-cannot-monitor')
body = b'{"protocol":1,"operation":"capabilities"}'
result = request(monitor['key_file'], [], struct.pack('>I', len(body)) + body)
assert result.returncode != 0 and b'Monitor agent request rejected' in result.stderr
print('monitor-key-cannot-backup')

for kind, key, command, body in (
        ('monitor', monitor['key_file'], ['collect'], payload),
        ('backup', backup['key_file'], [], struct.pack('>I', len(body)) + body)):
    result = request(key, command, body, ['-tt'])
    assert b'PTY allocation request failed' in result.stderr, (kind, result.stderr)
    print(kind + '-no-pty')
    result = request(key, [], b'', ['-N', '-o', 'ExitOnForwardFailure=yes', '-R', '0:127.0.0.1:22'])
    assert result.returncode != 0 and b'remote port forwarding failed' in result.stderr, (kind, result.stderr)
    print(kind + '-no-port-forward')
    result = request(key, [], b'', ['-W', '127.0.0.1:22'])
    assert result.returncode != 0 and b'administratively prohibited' in result.stderr, (kind, result.stderr)
    print(kind + '-no-direct-tcp-forward')
    result = request(key, ['sftp'], b'', ['-s'])
    assert result.returncode != 0 and not result.stdout and b'Permission denied (publickey)' not in result.stderr, (kind, result.stdout, result.stderr)
    print(kind + '-no-sftp')
healthy()
