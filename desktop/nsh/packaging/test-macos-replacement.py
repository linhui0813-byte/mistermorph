#!/usr/bin/env python3
"""Rehearse replacing a local .app; uses two package builds and an isolated home, no source data."""
import os
import json
import plistlib
import shutil
import signal
import subprocess
import tempfile
import time
from pathlib import Path

root = Path(__file__).resolve().parents[1]
artifact = root / 'target/rehearsal/MorphHui.app'
policy = '(version 1)(allow default)(deny network-outbound (remote ip "*:*"))(allow network-outbound (remote ip "localhost:*"))'
with tempfile.TemporaryDirectory(prefix='morphhui-install-test-') as tmp:
    d = Path(tmp).resolve()
    home = d / 'home'; home.mkdir(mode=0o700)
    apps = d / 'Applications'; apps.mkdir()
    active = apps / artifact.name
    name = 'io.github.linhui0813byte.morphhui'
    profile = home / 'Library/Application Support' / name / 'desktop'
    log = home / 'Library/Caches' / name / 'desktop/logs/desktop.log'
    kv = profile / 'kv.json'; identity = profile / 'backend-home/.morph/instance_id'
    for number in (1, 2):
        subprocess.run([root / 'packaging/package-macos-rehearsal.sh'], env={**os.environ, 'MORPHHUI_REHEARSAL_BUILD':str(number)}, stdout=subprocess.DEVNULL, check=True)
        plist = plistlib.loads((artifact/'Contents/Info.plist').read_bytes())
        assert (plist['CFBundleIdentifier'],plist['CFBundleVersion']) == (name,str(number))
        # The old and new bundle stay on the same filesystem. Never address the user's /Applications.
        shutil.copytree(artifact, apps/'incoming.app')
        if active.exists(): active.rename(apps/'previous.app')
        (apps/'incoming.app').rename(active)
        subprocess.run(['codesign','--verify','--strict','--deep',active],check=True)
        if number == 2: assert json.loads(kv.read_text())['quail-language'] == 'en' and identity.read_bytes() == original_id
        start = log.stat().st_size if log.exists() else 0
        cmd = ['/usr/bin/sandbox-exec','-p',policy,active/'Contents/MacOS/MorphHui']
        p = subprocess.Popen(cmd,cwd=home,env={'HOME':str(home),'CFFIXED_USER_HOME':str(home),'TMPDIR':str(home),'PATH':'/usr/bin:/bin:/usr/sbin:/sbin'},stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
        try:
            for _ in range(240):
                if p.poll() is not None: raise RuntimeError('rehearsal app exited early')
                if log.exists() and b'desktop_startup_frontend_ready' in log.read_bytes()[start:]: break
                time.sleep(.125)
            else: raise RuntimeError('frontend did not become ready')
            assert identity.is_file() and identity.read_bytes().strip()
            if number == 1: original_id = identity.read_bytes()
            else: assert json.loads(kv.read_text())['quail-language'] == 'en' and identity.read_bytes() == original_id
        finally:
            child = subprocess.run(['pgrep','-P',str(p.pid)],capture_output=True).stdout.split()
            p.terminate()
            try: p.wait(timeout=5)
            except subprocess.TimeoutExpired: p.kill(); p.wait(timeout=5)
            for pid in child:
                try: os.kill(int(pid),signal.SIGTERM)
                except ProcessLookupError: pass
        if number == 1:
            # Plant only a synthetic non-secret setting, after shutdown; no real login is used.
            obj=json.loads(kv.read_text()) if kv.exists() else {}; obj['quail-language']='en'; kv.write_text(json.dumps(obj))
    print('PASS: two ad-hoc-signed Mac bundle builds launched at the same private install path; isolated backend identity and seeded language preference survived replacement.')
