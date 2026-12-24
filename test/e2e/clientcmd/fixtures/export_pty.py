"""在隔离的 HOME 内通过真实终端输入验证导出。只输出断言，不回显配置或会话。"""
import errno
import fcntl
import json
import os
import pathlib
import pty
import select
import struct
import subprocess
import sys
import termios
import time

binary, host = sys.argv[1:]
home = pathlib.Path.home()
key = 'local-pty-fixture'
(home / '.aris').mkdir()
(home / '.aris/config.json').write_text(json.dumps({'host': host, 'apiKey': key}))
path = home / '.pi/agent/models.json'
path.parent.mkdir(parents=True)
provider = {'api': 'openai-responses', 'baseUrl': host + '/api/openai/v1', 'models': [{'id': 'local-only'}]}
path.write_text(json.dumps({'providers': {'aris-mass': provider}}))
backup = path.with_name('models.json.bak')
original = path.read_bytes()


def run(change, cancel=False):
    master, slave = pty.openpty()
    fcntl.ioctl(slave, termios.TIOCSWINSZ, struct.pack('HHHH', 24, 88, 0, 0))
    proc = subprocess.Popen([binary, 'model', 'export'], stdin=slave, stdout=slave, stderr=slave)
    os.close(slave)
    output = bytearray()
    offset = 0

    def expect(text):
        nonlocal offset
        deadline = time.monotonic() + 7
        while text.encode() not in output[offset:]:
            wait = deadline - time.monotonic()
            if wait <= 0 or not select.select([master], [], [], wait)[0]:
                raise AssertionError('timeout waiting for ' + text)
            try:
                chunk = os.read(master, 8192)
            except OSError as exc:
                if exc.errno != errno.EIO:
                    raise
                chunk = b''
            if not chunk:
                raise AssertionError('process ended before ' + text)
            output.extend(chunk)
            if key.encode() in output:
                raise AssertionError('credential in terminal output')
        offset = output.index(text.encode(), offset) + len(text.encode())

    def send(data):
        os.write(master, data)

    try:
        expect('Filter models')
        send(b'/upstream\r ')
        expect('1 selected')
        send(b'\r')
        expect('Choose a harness')
        send(b'\x1b[B\r')
        expect('Current')
        if change:
            send(b'\x1b[B\r')
            expect('local-only')
            expect('[y/N]')
            assert not backup.exists() and path.read_bytes() == original
            if cancel:
                send(b'\r')
                expect('Current')
                send(b'\x03')
                proc.wait(timeout=5)
                return
            send(b'y')
        else:
            send(b'\r')
        expect('configured with 1 model')
        expect('Backup:')
        assert proc.wait(timeout=5) == 0
    finally:
        if proc.poll() is None:
            proc.kill()
            proc.wait()
        os.close(master)


run(True, cancel=True)
assert path.read_bytes() == original and not backup.exists()
run(True)
assert backup.read_bytes() == original
assert json.loads(path.read_text())['providers']['aris-mass']['api'] == 'anthropic-messages'
run(False)
current = json.loads(path.read_text())['providers']['aris-mass']
assert current['api'] == 'anthropic-messages'
assert {m['id'] for m in current['models']} == {'demo', 'local-only'}
