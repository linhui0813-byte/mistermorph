#!/usr/bin/env python3
"""Actual signed bundle, disposable HOME, loopback only. No settings or Keychain tests."""
import http.client
import os
from pathlib import Path
import re
import signal
import subprocess
import tempfile
import time

app = Path(__file__).resolve().parents[1] / 'target/rehearsal/MorphHui.app'
exe = app / 'Contents/MacOS/MorphHui'
policy = '(version 1)(allow default)(deny network-outbound (remote ip "*:*"))(allow network-outbound (remote ip "localhost:*"))'
cmd = ['/usr/bin/sandbox-exec', '-p', policy, str(exe)]
with tempfile.TemporaryDirectory(prefix='morphhui-smoke-') as tmp:
    home = Path(tmp).resolve()
    cache = home / 'Library/Caches/io.github.linhui0813byte.morphhui/desktop'
    support = home / 'Library/Application Support/io.github.linhui0813byte.morphhui/desktop'
    env = {'HOME': str(home), 'CFFIXED_USER_HOME': str(home), 'TMPDIR': str(home), 'PATH': '/usr/bin:/bin:/usr/sbin:/sbin',
           'MISTERMORPH_DESKTOP_BACKEND_BIN': '/nonexistent/morph', 'MISTER_MORPH_FILE_STATE_DIR': str(home/'wrong-state')}
    for flag in ['--check-update', '--config=/nonexistent/rehearsal']:
        result = subprocess.run(cmd + [flag], env=env, cwd=home, capture_output=True, timeout=10)
        assert result.returncode != 0 and b'MorphHui' in result.stderr, flag
    log = cache/'logs/desktop.log'
    assert not log.exists(), 'CLI refusal came after initialization'
    with (home/'stderr').open('wb') as out:
        p = subprocess.Popen(cmd, env=env, cwd=home, stdout=out, stderr=out, start_new_session=True)
        try:
            for _ in range(240):
                if p.poll() is not None:
                    raise RuntimeError(f'shell exited early ({p.returncode})')
                text = log.read_text(errors='replace') if log.exists() else ''
                if 'desktop_startup_frontend_ready' in text:
                    break
                time.sleep(0.125)
            else:
                raise RuntimeError('frontend did not become ready in 30 seconds')
            assert 'desktop_startup_backend_ready' in text and 'desktop_window app_error' not in text
            port = int(re.search(r'morphhui-backend console serve --console-listen 127\.0\.0\.1:(\d+)', text)[1])
            con = http.client.HTTPConnection('127.0.0.1', port, timeout=2)
            con.request('GET', '/health'); reply = con.getresponse(); assert reply.status == 200; con.close()
            assert (support/'backend-home/.morph').is_dir()
            assert not (home/'wrong-state').exists() and not (home/'.morph').exists()
            print('PASS: CLI refusals; native frontend and bundled backend ready; loopback health 200; isolated state root')
        finally:
            # Signal individual test-owned PIDs: group signalling may be denied on macOS.
            children = subprocess.run(['/usr/bin/pgrep', '-P', str(p.pid)], capture_output=True).stdout.split()
            try:
                p.terminate()
                p.wait(timeout=4)
            except subprocess.TimeoutExpired:
                p.kill(); p.wait(timeout=4)
            for child in children:
                try: os.kill(int(child), signal.SIGTERM)
                except ProcessLookupError: pass
