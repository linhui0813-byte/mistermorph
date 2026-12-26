import copy
from concurrent.futures import ThreadPoolExecutor
from dataclasses import replace
import json
from pathlib import Path
import sqlite3
import tempfile
import unittest
from unittest.mock import patch

import rollout as r


class Fixture(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.path = Path(temp.name) / 'journal'
        db = sqlite3.connect(self.path)
        db.executescript(Path('journal.sql').read_text())
        db.close()
        self.now = 100
        self.build = r.Build('demo/app', 'sha256:' + 'a'*64, ('FT277', 'FT276'),
                             ('east', 'west'), True, 'release-1')
        b = self.build
        self.items = dict.fromkeys(b.items, b)
        self.proofs = {i: r.Proof(b, i, True, True, 90, 150) for i in b.items}
        self.targets = {t: r.Reading(t, 'sha256:' + 'b'*64, 'compatible-predecessor',
                                     True, 99, '1') for t in b.targets}
        self.calls = []
        self.allowed = True
        self.entries = [dict(repo=b.repo, done_ids=list(b.items), rollouts={})]
        hook = patch.object(r, 'operator', self.lock)
        hook.start()
        self.addCleanup(hook.stop)

    def lock(self):
        return r.locked(self, self.path, lambda: self.now)

    def resolve(self, repo, item):
        return self.items.get(item)

    def proof(self, build, item):
        return self.proofs.get(item)

    def read(self, build, target):
        return self.targets.get(target)

    def supported(self, build):
        return True

    def permitted(self, build):
        return True

    def authorized(self, build, args):
        return self.allowed

    def deploy(self, build, op, readings):
        self.calls.append(op)
        raise ConnectionError()

    def view(self, item='FT277'):
        with self.lock() as gate:
            return gate.view(self.build.repo, item)

    def send(self, args, save=lambda: None):
        r.execute(self.entries, dict(action='deploy', args=args), save)

    def current(self, t, when=101):
        self.targets[t] = replace(self.targets[t], digest=self.build.digest,
                                  relation='same', observed=when)

    def test_shared(self):
        for changes in [dict(passed=False), dict(independent=False), dict(expires=99),
                        dict(checked=101), dict(build=replace(self.build, revision='other'))]:
            p = replace(self.proofs['FT276'], **changes)
            with patch.dict(self.proofs, FT276=p):
                for i in self.items:
                    self.assertEqual(self.view(i)['state'], 'blocked')
        del self.proofs['FT276']
        self.assertEqual(self.view()['reason'], 'FT276 has not passed')

    def test_projection_snapshot(self):
        with patch.object(self, 'read', wraps=self.read) as read:
            r.update(self.entries)
            self.assertEqual(read.call_count, 2)
        views = self.entries[0]['rollouts']
        self.assertEqual(views['FT276']['args']['token'], views['FT277']['args']['token'])

    def test_manifest(self):
        for b in [None, replace(self.build, complete=False), replace(self.build, targets=()),
                  replace(self.build, items=('FT277', 'FT277'))]:
            with patch.dict(self.items, FT277=b):
                self.assertEqual(self.view()['state'], 'blocked')
        self.assertEqual(self.view('FT99')['state'], 'blocked')
        self.items['FT99'] = r.Exempt(self.build.repo, 'FT99', 'Documentation only')
        self.assertEqual(self.view('FT99')['state'], 'none')
        with patch.object(r, 'operator', return_value=None):
            r.update(self.entries)
            self.assertEqual(self.entries[0]['rollouts'], {})
        self.supported = lambda b: False
        self.assertEqual(self.view()['state'], 'blocked')

    def test_targets(self):
        for changes in [dict(relation='newer'), dict(relation='unrelated'), dict(idle=False),
                        dict(observed=69), dict(observed=102), dict(target='unknown')]:
            with patch.dict(self.targets, east=replace(self.targets['east'], **changes)):
                self.assertEqual(self.view()['state'], 'blocked')
        self.current('east', 99)
        self.assertEqual(self.view()['state'], 'blocked')
        self.current('west', 99)
        self.assertEqual(self.view()['state'], 'none')
        del self.targets['west']
        self.assertEqual(self.view()['state'], 'blocked')

    def test_confirmation(self):
        args = self.view()['args']
        self.assertEqual(args['changes'], 'FT277, FT276')
        self.assertEqual(args['targets'], 'east, west')
        for k in args:
            with self.assertRaises((r.Block, StopIteration)):
                self.send(dict(args, **{k: 'forged'}))
        self.allowed = False
        with self.assertRaises(r.Block):
            self.send(args)
        self.allowed = True
        with patch.dict(self.proofs, FT276=replace(self.proofs['FT276'], expires=170)):
            with self.assertRaises(r.Block):
                self.send(args)
        self.targets['west'] = replace(self.targets['west'], generation='2')
        with self.assertRaises(r.Block):
            self.send(args)
        self.assertFalse(self.calls)

    def test_late_drift(self):
        self.send(self.view()['args'], lambda: setattr(self, 'allowed', False))
        self.assertFalse(self.calls)
        self.assertEqual(self.view()['state'], 'pending')

    def test_race_disconnect_recovery(self):
        requests = [self.view(i)['args'] for i in self.items]
        saved = []
        def click(args):
            self.send(args, lambda: saved.append(copy.deepcopy(self.entries)))
        with ThreadPoolExecutor(2) as pool:
            list(pool.map(click, requests))
        self.assertEqual(len(self.calls), 1)
        self.assertTrue(all(v['state'] == 'pending' for v in saved[0][0]['rollouts'].values()))
        self.now = 102
        self.current('east')
        self.assertEqual(self.view()['state'], 'pending')
        self.current('west', 99)
        self.assertEqual(self.view()['state'], 'pending')
        self.send(requests[0])
        self.assertEqual(len(self.calls), 1)
        self.current('west')
        r.update(self.entries)
        for v in self.entries[0]['rollouts'].values():
            self.assertEqual(v['state'], 'none')
            self.assertTrue(v['outcome'])
        self.items['FT277'] = replace(self.build, revision='release-2')
        self.assertEqual(self.view()['state'], 'blocked')

    def test_overlap(self):
        other = replace(self.build, items=('FT300',), targets=('west',),
                        digest='sha256:' + 'c'*64)
        self.items['FT300'] = other
        self.proofs['FT300'] = r.Proof(other, 'FT300', True, True, 90, 150)
        self.entries[0]['done_ids'].append('FT300')
        second = self.view('FT300')['args']
        self.send(self.view()['args'])
        self.assertEqual(self.view('FT300')['reason'], 'Target has unresolved deployment')
        with self.assertRaises(r.Block):
            self.send(second)
        self.assertEqual(len(self.calls), 1)

    def test_changed_digest_same_generation(self):
        args = self.view()['args']
        self.targets['east'] = replace(self.targets['east'], digest='sha256:' + 'd'*64)
        with self.assertRaises(r.Block):
            self.send(args)
        self.assertFalse(self.calls)

    def test_final_authorization_delay(self):
        self.proofs['FT276'] = replace(self.proofs['FT276'], expires=105)
        def delay(build, args):
            self.now = 105
            return True
        self.send(self.view()['args'], lambda: setattr(self, 'authorized', delay))
        self.assertFalse(self.calls)
        for t in self.targets:
            self.current(t, 106)
        self.now = 107
        self.proofs['FT276'] = replace(self.proofs['FT276'], expires=150)
        self.assertEqual(self.view()['state'], 'pending')

    def test_attempt_boundary_and_invalidation(self):
        args = self.view()['args']
        def disconnect(build, op, readings):
            self.now = 110
            for t in self.targets:
                self.current(t, 109)
            raise ConnectionError()
        self.deploy = disconnect
        self.send(args)
        for i in self.build.items:
            self.assertEqual(self.view(i)['state'], 'pending')
        self.now = 112
        for t in self.targets:
            self.current(t, 111)
        for i in self.build.items:
            self.assertEqual(self.view(i)['confirmed'], args['token'])
        self.targets['east'] = replace(self.targets['east'], digest='sha256:' + 'e'*64)
        for i in self.build.items:
            view = self.view(i)
            self.assertEqual(view['state'], 'blocked')
            self.assertNotIn('confirmed', view)
        self.current('east', 111)
        self.replace_build()
        for i in self.build.items:
            view = self.view(i)
            self.assertEqual(view['state'], 'ready')
            self.assertNotIn('outcome', view)
            self.assertNotEqual(view['args']['token'], args['token'])

    def replace_build(self):
        self.build = replace(self.build, revision='next', digest='sha256:' + 'f'*64)
        for i in self.build.items:
            self.items[i] = self.build
            self.proofs[i] = replace(self.proofs[i], build=self.build)
        for t in self.targets:
            self.targets[t] = replace(self.targets[t], relation='compatible-predecessor')

    def test_unresolved_new_manifest_already_running(self):
        self.send(self.view()['args'])
        self.replace_build()
        self.now = 102
        for t in self.targets:
            self.current(t)
        for i in self.build.items:
            self.assertEqual(self.view(i)['state'], 'pending')

    def test_pending_replacement(self):
        self.send(self.view()['args'])
        self.items['FT277'] = r.Exempt(self.build.repo, 'FT277', 'Changed')
        self.assertEqual(self.view()['state'], 'pending')


if __name__ == '__main__':
    unittest.main()
