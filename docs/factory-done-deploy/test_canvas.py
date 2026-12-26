"""Run only patched local draw/deploy functions with real board rendering."""
import io
import os
import sys
import json
from pathlib import Path
import unittest
from unittest.mock import patch

root = Path.home() / 'plugin'
sys.path.insert(0, str(root / 'scripts'))
import canvas
from test_rollout import Fixture, r


class Canvas(Fixture):
    def test_action(self):
        action = json.loads(Path('action.json').read_text())
        self.assertTrue(action['confirm'])
        canvas.active_runs = lambda *a, **kw: ([], {})
        clone = root / 'fixture'
        done = clone / '.factory' / 'done'
        done.mkdir(parents=True)
        (done.parent / 'factory.toml').write_text('prefix = "ZZ"')
        for label in (*self.build.items, 'AB275', 'AB274', 'XY277'):
            (done / (label + '-example.md')).write_text('# Example\n')
        with patch.object(canvas.board, 'git', return_value=''), patch.object(
                canvas.board, 'moves', return_value={}):
            entry = canvas.draw('', self.build.repo, str(clone), '', '')
        self.assertNotIn('problem', entry, entry.get('problem'))
        self.assertIn('277', [d['id'] for d in entry['details']])
        self.assertIn('data-id="FT277"', entry['line'])
        self.assertEqual(len(entry['done_ids']), canvas.board.DONE_SHOWN)
        for label in entry['done_ids']:
            self.assertIn('data-id="' + label + '"', entry['line'])
        r.update([entry])
        args = entry['rollouts']['FT277']['args']
        self.assertEqual(args['item'], 'FT277')
        self.assertNotIn('277', entry['rollouts'])
        self.assertEqual(set(action['schema']['required']), set(args))
        (root / 'boards').mkdir()
        canvas.write_state(root, dict(repos=[entry]))
        message = json.dumps(dict(action=action['name'], args=args))
        with patch.dict(os.environ, MORPH_PLUGIN_DATA=str(root)), patch.object(
                sys, 'stdin', io.StringIO(message)):
            canvas.deploy()
        views = json.loads((root / canvas.STATE).read_text())['repos'][0]['rollouts']
        self.assertEqual(len(self.calls), 1)
        self.now = 102
        for t in self.targets:
            self.current(t)
        canvas.sync_status_locked('', str(root), {})
        updated = json.loads((root / canvas.STATE).read_text())['repos'][0]
        for i in self.build.items:
            self.assertEqual(updated['rollouts'][i]['confirmed'], args['token'])
        self.assertEqual([views[i]['state'] for i in self.build.items], ['pending']*2)


if __name__ == '__main__':
    unittest.main(defaultTest='Canvas.test_action')
