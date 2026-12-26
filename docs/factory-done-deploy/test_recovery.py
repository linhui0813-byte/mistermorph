"""Exercise the trusted endpoints with separate stores and a disposable running server."""
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager
from dataclasses import replace
from pathlib import Path
import copy
import hashlib
import json
import os
import secrets
import sqlite3
import stat
import subprocess
import sys
import tempfile
import threading
import unittest
from unittest.mock import patch

import rollout as r

# Compile and execute exactly the bytes measured at boot. Never reopen the image on a probe.
LAUNCHER = """
import hashlib, hmac, json, secrets, sys
from pathlib import Path
image = Path(sys.argv[1]).read_bytes()
loaded = 'sha256:' + hashlib.sha256(image).hexdigest()
instance = secrets.token_hex(16)
key = bytes.fromhex(input())
launch = input()
exec(compile(image, '<fixture>', 'exec'))
"""
SERVICE = b"""
for line in sys.stdin:
    query = json.loads(line)
    ready = healthy and not Path(sys.argv[1] + '.unhealthy').exists()
    body = dict(query, instance=instance, digest=loaded, healthy=ready, launch=launch)
    raw = json.dumps(body, sort_keys=True, separators=(',', ':')).encode()
    tag = hmac.digest(key, b'running\\0' + raw, 'sha256').hex()
    print(json.dumps(dict(body=body, mac=tag)), flush=True)
"""
OLD = b'healthy = True\n# predecessor\n' + SERVICE
NEW = b'healthy = True\n# candidate\n' + SERVICE


def digest(data):
    return 'sha256:' + hashlib.sha256(data).hexdigest()


class Boundary(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.host_key, self.worker_key, self.device_key, self.receipts, self.runtime = (
            secrets.token_bytes(32) for _ in range(5))
        self.inventory()
        self.image.write_bytes(OLD)
        self.image.chmod(0o750)
        self.requests, self.dialogs, self.displays, self.restarts = [], [], [], []
        self.send = self.exchange
        self.answer = True
        self.process = None
        self.addCleanup(self.stop)
        self.start('previous')
        self.api.provision(self.host_db, self.host_key, 'host', 'server')
        self.api.provision(self.worker_db, self.worker_key, 'operator', 'server')
        self.args = self.operator().view(self.build.repo, 'FT101')['args']

    def inventory(self):
        import recovery
        self.api = recovery
        self.image = self.root / 'server'
        self.host_db = self.root / 'host'
        self.worker_db = self.root / 'worker'
        self.now = 100
        self.build = r.Build('demo/app', digest(NEW), ('FT101', 'FT102'), ('server',), True, 'r2')
        self.evidence = {i: r.Proof(self.build, i, True, True, 90, 300) for i in self.build.items}
        self.reading = r.Reading('server', digest(OLD), 'compatible-predecessor', True, 99, 'g1')
        self.granted = self.allowed = True
        self.version = recovery.Grant('policy1', 500)
        self.enrolled = recovery.Grant('enrollment1', 500)

    def start(self, launch):
        self.stop()
        self.process = subprocess.Popen([sys.executable, '-I', '-u', '-c', LAUNCHER, str(self.image)],
                                        stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
        self.process.stdin.write(self.runtime.hex() + '\n' + launch + '\n')
        self.process.stdin.flush()

    def stop(self):
        if self.process is not None:
            self.process.stdin.close()
            self.process.wait(timeout=5)
            self.process.stdout.close()
            self.process = None

    def probe(self, query):
        self.process.stdin.write(json.dumps(query) + '\n')
        self.process.stdin.flush()
        return json.loads(self.process.stdout.readline())

    def restart(self, launch):
        self.restarts.append(launch)
        self.start(launch)

    def resolve(self, repo, item):
        return self.build

    def proof(self, build, item):
        return self.evidence[item]

    def read(self, build, target):
        return self.reading

    def supported(self, build):
        return True

    def permitted(self, build):
        return self.allowed

    def policy(self, build):
        return self.version

    def device(self, device):
        return self.enrolled if device == 'phone' else None

    def authorized(self, build, offer):
        return self.granted

    def prepare(self, build):
        return NEW

    def operator(self):
        server = self.api.Server('server', self.image, self.runtime, self.probe, self.restart)
        return self.api.Operator(self.worker_db, self.worker_key, self, server,
                                 {'phone': self.device_key}, self.receipts, lambda: self.now)

    def exchange(self, request):
        self.requests.append(copy.deepcopy(request))
        return self.operator().handle(request)

    def confirm(self, offer):
        self.dialogs.append(copy.deepcopy(offer))
        return self.answer

    def host(self):
        return self.api.Host(self.host_db, self.host_key, 'server', 'phone', self.device_key,
                             self.receipts, self.send, self.confirm, self.displays.append,
                             lambda: self.now)

    def pending(self):
        status = self.host().status()
        self.assertEqual(status['reason'], 'Result not confirmed')
        self.assertEqual(status['state'], 'pending')
        return status['offer']

    def submit(self):
        self.host().deploy(self.args)
        self.assertEqual(self.pending(), self.dialogs[-1])
        self.assertEqual(self.dialogs[-1]['args'], self.args)

    def record(self):
        with self.operator().locked() as records:
            return records[self.dialogs[-1]['attempt']]

    def test_lost_response_restart_no_cards_and_authenticated_recovery(self):
        self.image.chmod(0o755)
        def disconnect(request):
            if request['body']['action'] == 'submit':
                self.pending()  # already durable and visible before first network write
                self.assertEqual(self.displays[-1]['reason'], 'Result not confirmed')
                self.exchange(request)
                raise ConnectionError()
            return self.exchange(request)
        self.send = disconnect
        self.submit()
        self.host().deploy(dict(self.args, item='FT102'))
        self.assertEqual(len(self.dialogs), 1)
        self.assertEqual(len(self.requests), 2)
        self.operator().work()
        self.operator().work()
        self.assertEqual(self.image.read_bytes(), NEW)
        self.assertEqual(stat.S_IMODE(self.image.stat().st_mode), 0o755)
        self.assertEqual(len(self.restarts), 1)
        self.assertEqual(self.host().reconcile()['state'], 'applied')
        self.assertEqual(self.host().status()['state'], 'applied')

    def test_disk_swap_and_restart_ack_are_not_running_build(self):
        self.restart = self.restarts.append
        self.submit()
        self.operator().work()
        self.assertEqual(self.image.read_bytes(), NEW)
        self.assertEqual(len(self.restarts), 1)
        self.operator().work()
        self.host().reconcile()
        self.pending()
        self.assertEqual(len(self.restarts), 1)
        self.start(self.restarts[0])
        self.assertEqual(self.host().reconcile()['state'], 'applied')

    def test_correct_launch_wrong_loaded_bytes_and_unhealthy_candidate(self):
        self.restart = self.restarts.append
        self.submit()
        self.operator().work()
        launch = self.restarts[0]
        # A new instance with the expected launch ID loaded an older image. Put the
        # candidate back on disk after boot so a pathname-based probe would pass.
        self.image.write_bytes(OLD)
        self.start(launch)
        self.assertEqual(self.probe(dict(target='server', nonce='boot'))['body']['digest'],
                         digest(OLD))
        self.image.write_bytes(NEW)
        self.host().reconcile()
        self.pending()
        unhealthy = self.root / 'server.unhealthy'
        unhealthy.touch()
        self.start(launch)
        self.host().reconcile()
        self.pending()
        self.granted = False
        self.operator().work()
        self.assertEqual(self.image.read_bytes(), NEW)
        self.assertEqual(len(self.restarts), 1)
        unhealthy.unlink()
        self.assertEqual(self.host().reconcile()['state'], 'applied')

    def test_late_revocation_prevents_switch(self):
        self.submit()
        def revoke(build):
            with self.operator().locked():
                self.granted = False
            return NEW
        self.prepare = revoke
        self.operator().work()
        self.assertEqual(self.image.read_bytes(), OLD)
        self.assertFalse(self.restarts)
        self.assertEqual(self.host().reconcile()['state'], 'closed')


    def test_ft278_projection_and_tamper(self):
        self.assertIsNone(r.operator())
        with sqlite3.connect(':memory:') as db:
            db.executescript(Path('journal.sql').read_text())
            gate = r.Gate(self, db, lambda: self.now)
            self.assertEqual(self.args, gate.view(self.build.repo, 'FT101')['args'])
        for key in self.args:
            with self.subTest(key=key), self.assertRaises(r.Block):
                self.host().deploy(dict(self.args, **{key: 'tampered'}))
        for targets in [(), ('phone',), ('server', 'phone'), ('server', 'server')]:
            with patch.object(self, 'build', replace(self.build, targets=targets)):
                self.assertEqual(self.operator().view(self.build.repo, 'FT101')['state'], 'blocked')
        with patch.object(self, 'build', replace(self.build, complete=False)):
            with self.assertRaises(r.Block):
                self.host().deploy(self.args)
        self.assertFalse(self.dialogs)
        self.assertFalse(self.restarts)

    def test_projection_does_not_own_the_hold(self):
        entry = dict(repo=self.build.repo, done_ids=['FT101'])
        self.operator().project([entry])
        self.assertEqual(entry['rollouts']['FT101']['args'], self.args)
        self.submit()
        entry['done_ids'] = []
        self.operator().project([entry])
        self.assertEqual(entry['rollouts'], {})
        self.pending()
        self.operator().work()
        self.reading = replace(self.reading, digest=self.build.digest, relation='same', generation='g2')
        entry['done_ids'] = ['FT102']
        self.operator().project([entry])
        self.assertEqual(entry['rollouts']['FT102']['state'], 'none')
        self.pending()
        self.assertEqual(self.host().reconcile()['state'], 'applied')

    def test_quote_authentication_and_host_persistence_failure(self):
        host = self.host()
        host.receipts = secrets.token_bytes(32)
        with self.assertRaises(r.Block):
            host.deploy(self.args)
        self.assertFalse(self.dialogs)
        host = self.host()
        with patch.object(host.store, 'save', side_effect=OSError), self.assertRaises(OSError):
            host.deploy(self.args)
        self.assertTrue(all(req['body']['action'] == 'quote' for req in self.requests))
        self.assertEqual(host.status()['state'], 'idle')
        self.assertFalse(self.restarts)

    def test_cancel_is_pre_submit_only(self):
        self.answer = False
        self.assertEqual(self.host().deploy(self.args)['state'], 'idle')
        self.assertEqual([q['body']['action'] for q in self.requests], ['quote'])
        self.assertEqual(self.dialogs[0]['args']['changes'], 'FT101, FT102')
        self.answer = True
        self.submit()
        self.assertNotEqual(self.dialogs[0]['attempt'], self.dialogs[1]['attempt'])

    def test_lost_request_tombstone_fences_late_delivery(self):
        def lose(request):
            if request['body']['action'] == 'quote':
                return self.exchange(request)
            lost.append(request)
            raise TimeoutError()
        lost = []
        self.send = lose
        self.submit()
        self.host().reconcile()
        self.pending()
        self.send = self.exchange
        self.assertEqual(self.host().reconcile()['state'], 'closed')
        with self.assertRaises(r.Block):
            self.operator().handle(lost[0])
        self.operator().work()
        self.assertEqual(self.image.read_bytes(), OLD)
        self.assertFalse(self.restarts)

    def test_bad_and_stale_receipts(self):
        self.submit()
        self.operator().work()
        captured = []

        def lose(request):
            captured.append(self.exchange(request))
            raise TimeoutError()
        self.send = lose
        self.host().reconcile()
        self.assertEqual(captured[0]['body']['state'], 'applied')
        self.send = lambda req: captured[0]
        self.host().reconcile()
        self.pending()
        for field in ('attempt', 'targets', 'build', 'token', 'changes', 'device', 'state', 'mac'):
            def substitute(request):
                reply = self.exchange(request)
                body = reply['body']
                if field == 'mac':
                    reply['mac'] = '0' * 64
                    return reply
                if field == 'state':
                    body['state'] = 'unknown'
                elif field in body['offer']:
                    body['offer'][field] = 'other'
                else:
                    body['offer']['args'][field] = 'other'
                return self.api.sign(self.receipts, 'receipt', body)
            with self.subTest(field=field):
                self.send = substitute
                self.host().reconcile()
                self.pending()
        self.send = self.exchange
        self.assertEqual(self.host().reconcile()['state'], 'applied')

    def test_approval_replay_and_status_authentication(self):
        self.submit()
        approval = self.requests[-1]
        with self.assertRaises(r.Block):
            self.operator().handle(approval)
        self.host().reconcile()
        status = self.requests[-1]
        for envelope in [approval, status]:
            invalid = copy.deepcopy(envelope)
            invalid['body']['data']['args']['build'] = digest(OLD)
            with self.assertRaises(r.Block):
                self.operator().handle(invalid)
            with self.assertRaises(r.Block):
                self.operator().handle(self.api.sign(secrets.token_bytes(32), 'request',
                                                     envelope['body']))
        self.operator().work()
        with self.assertRaises(r.Block):
            self.operator().handle(approval)
        self.assertEqual(len(self.restarts), 1)

    def test_host_concurrency_and_competing_workers(self):
        sibling = self.operator().view(self.build.repo, 'FT102')['args']
        with ThreadPoolExecutor(2) as pool:
            list(pool.map(lambda args: self.host().deploy(args), [self.args, sibling]))
            self.assertEqual(len(self.dialogs), 1)
            self.assertEqual(len(self.requests), 2)
            self.assertEqual(self.operator().view(self.build.repo, 'FT102')['state'], 'pending')
            barrier = threading.Barrier(2)
            def prepare(build):
                barrier.wait(timeout=5)
                return NEW
            self.prepare = prepare
            list(pool.map(lambda _: self.operator().work(), range(2)))
        self.assertEqual(self.host().reconcile()['state'], 'applied')
        self.assertEqual(len(self.restarts), 1)

    def test_overlapping_independent_hosts(self):
        first, second = self.host(), self.host()
        other = self.root / 'other'
        self.api.provision(other, self.host_key, 'host', 'server')
        second.store = self.api.Journal(other, self.host_key, 'host', 'server')
        barrier = threading.Barrier(2)
        def confirm(offer):
            barrier.wait(timeout=5)
            return True
        first.confirm = second.confirm = confirm
        with ThreadPoolExecutor(2) as pool:
            replies = list(pool.map(lambda host: host.deploy(self.args), [first, second]))
        self.assertCountEqual([v['state'] for v in replies], ['pending', 'closed'])
        self.operator().work()
        self.assertEqual(len(self.restarts), 1)

    def test_drift_during_preparation(self):
        def change_proof(**fields):
            self.evidence['FT102'] = replace(self.evidence['FT102'], **fields)
        cases = {
            'device': lambda: setattr(self, 'enrolled', None),
            'changed enrollment': lambda: setattr(self, 'enrolled', self.api.Grant('v2', 500)),
            'access': lambda: setattr(self, 'allowed', False),
            'policy': lambda: setattr(self, 'version', self.api.Grant('v2', 500)),
            'independence': lambda: change_proof(independent=False),
            'proof replacement': lambda: change_proof(checked=95),
            'evidence expired': lambda: change_proof(expires=self.now),
            'generation': lambda: setattr(self, 'reading', replace(self.reading, generation='g2')),
            'instance': lambda: self.start('different'),
            'manifest': lambda: setattr(self, 'build', replace(self.build, revision='r3')),
        }
        for case, change in cases.items():
            with self.subTest(case=case):
                self.inventory()
                self.submit()
                def prepare(build):
                    with self.operator().locked():
                        change()
                    return NEW
                self.prepare = prepare
                self.operator().work()
                self.assertEqual(self.host().reconcile()['state'], 'closed')
                self.assertEqual(self.image.read_bytes(), OLD)
                self.assertFalse(self.restarts)

    def test_expiry_at_final_authorization(self):
        for kind in ('approval', 'policy', 'device', 'proof'):
            with self.subTest(kind=kind):
                self.inventory()
                if kind == 'policy':
                    self.version = replace(self.version, expires=110)
                if kind == 'device':
                    self.enrolled = replace(self.enrolled, expires=110)
                if kind == 'proof':
                    self.evidence['FT102'] = replace(self.evidence['FT102'], expires=110)
                args = self.operator().view(self.build.repo, 'FT101')['args']
                self.host().deploy(args)
                deadline = self.pending()['expires']
                self.assertEqual(deadline, 220 if kind == 'approval' else 110)
                def prepare(build):
                    self.now = deadline - 1
                    self.reading = replace(self.reading, observed=self.now)
                    def late(*_):
                        self.now = deadline
                        return True
                    self.authorized = late
                    return NEW
                self.prepare = prepare
                self.operator().work()
                del self.authorized
                self.assertEqual(self.host().reconcile()['state'], 'closed')
                self.assertEqual(self.image.read_bytes(), OLD)
                self.assertFalse(self.restarts)

    def test_final_fence_excludes_writers(self):
        waiting, acquired = threading.Event(), threading.Event()
        def revoke():
            waiting.set()
            with self.operator().locked():
                self.granted = False
                acquired.set()
        self.submit()
        with ThreadPoolExecutor(1) as pool:
            def prepare(build):
                def check(*_):
                    if not waiting.is_set():
                        pool.submit(revoke)
                    self.assertTrue(waiting.wait(timeout=2))
                    self.assertFalse(acquired.wait(timeout=0.05))
                    return self.granted
                self.authorized = check
                return NEW
            self.prepare = prepare
            self.operator().work()
        self.assertTrue(acquired.is_set())
        self.assertEqual(self.host().reconcile()['state'], 'applied')

    def test_expiry_after_switch_cannot_release_or_replay(self):
        self.submit()
        publish = self.api.publish
        def delayed(temp, path):
            publish(temp, path)
            if path == self.image:
                self.now = self.dialogs[0]['expires']
                self.reading = replace(self.reading, observed=self.now)
        with patch.object(self.api, 'publish', delayed), self.assertRaises(r.Block):
            self.operator().work()
        self.assertEqual(self.record()['phase'], 'published')
        self.assertNotIn('launch', self.record())
        self.operator().work()
        self.host().reconcile()
        self.pending()
        self.assertFalse(self.restarts)
        self.assertEqual(self.image.read_bytes(), NEW)

    def test_revocation_after_publication_never_requests_restart(self):
        self.submit()
        approval = self.requests[-1]
        self.authorized = lambda *_: self.image.read_bytes() == OLD
        with self.assertRaises(r.Block):
            self.operator().work()
        del self.authorized
        for _ in range(2):
            self.operator().work()
            self.host().reconcile()
            self.pending()
            self.assertEqual(self.record()['phase'], 'published')
            self.assertNotIn('launch', self.record())
        with self.assertRaises(r.Block):
            self.operator().handle(approval)
        self.assertFalse(self.restarts)
        self.assertEqual(self.image.read_bytes(), NEW)

    @contextmanager
    def unsafe(self, path, fault):
        original = path.lstat()
        if fault == 'owner':
            lstat = Path.lstat
            def wrong_owner(p):
                info = list(lstat(p))
                if p == path:
                    info[stat.ST_UID] += 1
                return os.stat_result(info)
            with patch.object(Path, 'lstat', wrong_owner):
                yield
        else:
            try:
                path.chmod(original.st_mode | fault)
                yield
            finally:
                if path.exists():
                    path.chmod(original.st_mode)

    def test_unprotected_install_paths_block_selection(self):
        for path in (self.image.parent, self.image):
            for fault in (0o020, 0o002, 'owner'):
                with self.subTest(path=path.name, fault=fault), self.unsafe(path, fault):
                    self.assertEqual(self.operator().view(self.build.repo, 'FT101')['state'], 'blocked')
        alias = self.root / 'alias'
        alias.symlink_to(self.image.parent, target_is_directory=True)
        with patch.object(self, 'image', alias / self.image.name):
            self.assertEqual(self.operator().view(self.build.repo, 'FT101')['state'], 'blocked')

    def test_install_path_rechecked_before_staging(self):
        for path in (self.image.parent, self.image):
            with self.subTest(path=path.name):
                self.submit()
                def prepare(build):
                    path.chmod(path.stat().st_mode | 0o020)
                    return NEW
                self.prepare = prepare
                mode = path.stat().st_mode
                try:
                    with patch.object(tempfile, 'NamedTemporaryFile',
                                      wraps=tempfile.NamedTemporaryFile) as create:
                        self.operator().work()
                    self.assertFalse(any(c.kwargs['dir'] == self.image.parent
                                         for c in create.call_args_list), 'Staged in unsafe path')
                finally:
                    path.chmod(mode)
                self.assertEqual(self.host().reconcile()['state'], 'closed')
                self.assertFalse(self.restarts)
                self.assertEqual(self.image.read_bytes(), OLD)

    def test_unprotected_staged_image_never_published(self):
        staged = self.api.staged
        for fault in (0o020, 0o002, 'owner', 'symlink', 'after digest'):
            @contextmanager
            def changed(path, data, mode):
                with staged(path, data, mode) as temp:
                    if path != self.image:
                        yield temp
                    elif fault == 'symlink':
                        candidate = self.root / 'candidate'
                        temp.rename(candidate)
                        temp.symlink_to(candidate)
                        yield temp
                    elif fault == 'after digest':
                        def allow(*_):
                            temp.chmod(mode | 0o020)
                            return True
                        with patch.object(self, 'authorized', allow):
                            yield temp
                    else:
                        with self.unsafe(temp, fault):
                            yield temp
            with self.subTest(fault=fault), patch.object(self.api, 'staged', changed):
                self.submit()
                self.operator().work()
                self.assertEqual(self.image.read_bytes(), OLD)
                self.assertFalse(self.restarts)
                self.assertEqual(self.host().reconcile()['state'], 'closed')

    def test_missing_and_corrupt_journals(self):
        self.submit()
        for path in [self.host_db / 'state', self.worker_db / 'state']:
            original = path.read_bytes()
            for bad in [None, b'{}', original.replace(b'FT101', b'FT999')]:
                path.unlink()
                if bad is not None:
                    path.write_bytes(bad)
                    path.chmod(0o600)
                self.assertIn(self.host().reconcile()['state'], ('unavailable', 'pending'))
                with self.assertRaises((OSError, KeyError, r.Block)):
                    if path.parent == self.host_db:
                        self.host().deploy(self.args)
                    else:
                        self.operator().work()
                self.assertEqual(path.exists(), bad is not None)
                path.write_bytes(original)
                path.chmod(0o600)
        self.pending()
        self.assertFalse(self.restarts)

    def test_invalid_artifact_is_never_switched(self):
        self.submit()
        self.prepare = lambda _: NEW + b'# corrupt'
        with self.assertRaises(r.Block):
            self.operator().work()
        self.pending()
        self.assertEqual(self.image.read_bytes(), OLD)
        self.assertFalse(self.restarts)

    def test_untrusted_running_readback(self):
        self.restart = self.restarts.append
        self.submit()
        self.operator().work()
        self.start('unrelated')
        self.host().reconcile()
        self.pending()
        self.start(self.restarts[0])
        real = self.probe
        stale = real(dict(target='server', nonce='old'))
        for field in ('nonce', 'mac', 'healthy', 'instance', 'target'):
            def wrong(query):
                if field == 'nonce':
                    return stale
                response = real(query)
                if field == 'mac':
                    response['mac'] = 'bad'
                    return response
                response['body'][field] = {'healthy': False, 'instance': self.dialogs[0]['instance'],
                                           'target': 'other'}[field]
                return self.api.sign(self.runtime, 'running', response['body'])
            with self.subTest(field=field), patch.object(self, 'probe', wrong):
                self.operator().work()
                self.host().reconcile()
                self.pending()
        self.assertEqual(self.host().reconcile()['state'], 'applied')
        self.assertEqual(len(self.restarts), 1)

    def crash(self, point):
        """Kill a separate worker. Its supervisor and serving process survive."""
        self.submit()
        with subprocess.Popen([sys.executable, __file__, 'worker', point], text=True,
                              stdin=subprocess.PIPE, stdout=subprocess.PIPE) as child:
            keys = [key.hex() for key in (self.worker_key, self.device_key, self.receipts, self.runtime)]
            print(json.dumps([str(self.root), keys]), file=child.stdin, flush=True)
            for line in child.stdout:
                method, data = json.loads(line)
                response = {'probe': self.probe, 'restart': self.restart}[method](data)
                print(json.dumps(response), file=child.stdin, flush=True)
            self.assertEqual(child.wait(timeout=5), 72)

    def test_before_rename_closes_once_and_requires_new_approval(self):
        self.crash('before_rename')
        approval = self.requests[-1]
        self.assertEqual(self.record()['phase'], 'switching')
        with patch.object(self, 'prepare', side_effect=AssertionError('Repeated preparation')):
            self.operator().work()
            self.operator().work()
        self.assertEqual(self.record()['phase'], 'closed')
        self.assertEqual(self.host().reconcile()['state'], 'closed')
        self.assertEqual(self.image.read_bytes(), OLD)
        self.assertFalse(self.restarts)
        with self.assertRaises(r.Block):
            self.operator().handle(approval)
        self.submit()
        self.assertNotEqual(self.dialogs[0]['attempt'], self.dialogs[1]['attempt'])
        self.operator().work()
        self.assertEqual(self.host().reconcile()['state'], 'applied')
        self.assertEqual(len(self.restarts), 1)

    def test_switching_requires_trusted_exact_predecessor(self):
        self.crash('switching')

        def blocked():
            self.operator().work()
            self.host().reconcile()
            self.pending()
            self.assertEqual(self.record()['phase'], 'switching')
            self.assertFalse(self.restarts)

        for path in (self.image.parent, self.image):
            for fault in (0o020, 0o002, 'owner'):
                with self.subTest(path=path.name, fault=fault), self.unsafe(path, fault):
                    blocked()
        self.image.chmod(0o100)
        blocked()
        self.image.unlink()
        blocked()
        self.image.mkdir()
        blocked()
        self.image.rmdir()
        saved = self.root / 'saved'
        saved.write_bytes(OLD)
        saved.chmod(0o750)
        self.image.symlink_to(saved)
        blocked()
        self.image.unlink()
        for data in (b'damaged', NEW):
            self.image.write_bytes(data)
            self.image.chmod(0o750)
            blocked()
            self.assertEqual(self.image.read_bytes(), data)

    def interrupt(self, point):
        self.crash(point)
        if point in ('switched', 'published', 'starting'):
            self.assertEqual(self.record()['phase'], 'switching' if point == 'switched' else point)
        self.granted = False
        self.enrolled = None
        self.operator().work()
        reply = self.host().reconcile()
        self.operator().work()
        if point in ('prepared', 'switching'):
            self.assertEqual(reply['state'], 'closed')
        elif point in ('restarted', 'verified', 'applied'):
            self.assertEqual(reply['state'], 'applied')
        else:
            self.pending()
            self.assertEqual(self.operator().view(self.build.repo, 'FT101')['state'], 'pending')
        expected = OLD if point in ('prepared', 'switching') else NEW
        self.assertEqual(self.image.read_bytes(), expected)
        self.assertEqual(len(self.restarts), int(point in ('restarted', 'verified', 'applied')))


def interrupt_case(point):
    return lambda self: self.interrupt(point)


for boundary in ('prepared', 'switching', 'switched', 'published', 'starting', 'restarted',
                 'verified', 'applied'):
    setattr(Boundary, 'test_worker_exit_' + boundary, interrupt_case(boundary))


def run_worker(point):
    def stop_at(step):
        if point == step:
            os._exit(72)

    def call(method, data):
        print(json.dumps([method, data]), flush=True)
        return json.loads(input())

    root, keys = json.loads(input())
    fixture = Boundary()
    fixture.root = Path(root)
    fixture.worker_key, fixture.device_key, fixture.receipts, fixture.runtime = map(bytes.fromhex, keys)
    fixture.inventory()
    fixture.probe = lambda query: call('probe', query)
    def restart(launch):
        call('restart', launch)
        stop_at('restarted')
    fixture.restart = restart
    worker = fixture.operator()
    rename = os.replace
    def replace_image(src, dst):
        if dst == fixture.image:
            stop_at('before_rename')
        rename(src, dst)
        if dst == fixture.image:
            stop_at('switched')
    os.replace = replace_image
    save = worker.store.save
    def checkpoint(records):
        phase = next(iter(records.values()))['phase']
        if phase == 'switching':
            stop_at('prepared')
        if phase == 'applied':
            stop_at('verified')
        save(records)
        stop_at(phase)
    worker.store.save = checkpoint
    worker.work()


def run_bridge():
    def event(kind, value):
        print(json.dumps(dict(event=kind, value=value)), flush=True)
        return json.loads(input())

    fixture = Boundary()
    fixture.setUp()
    def disconnect(request):
        response = fixture.exchange(request)
        if request['body']['action'] == 'submit':
            raise ConnectionError()
        return response
    fixture.send = disconnect
    try:
        for line in sys.stdin:
            request = json.loads(line)
            host = fixture.host()
            host.display = lambda view: event('display', view)
            host.confirm = lambda offer: event('confirm', offer)
            handle = {'selection': lambda: fixture.args, 'status': host.status,
                      'deploy': lambda: host.deploy(request['args']), 'reconcile': host.reconcile,
                      'work': fixture.operator().work}
            print(json.dumps(dict(event='result', value=handle[request['action']]())), flush=True)
    finally:
        fixture.doCleanups()


if __name__ == '__main__':
    if sys.argv[1:] and sys.argv[1] == 'worker':
        run_worker(sys.argv[2])
    elif sys.argv[1:] == ['bridge']:
        run_bridge()
    else:
        unittest.main()
