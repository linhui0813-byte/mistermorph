"""Factory Done projection. The operator supplies all authority outside the canvas."""
from contextlib import contextmanager
import fcntl
from pathlib import Path
import sqlite3
from functools import lru_cache
from types import SimpleNamespace
from dataclasses import asdict, dataclass
import hashlib
import json
import math
import re
import time


@dataclass(frozen=True)
class Build:
    repo: str
    digest: str
    items: tuple
    targets: tuple
    complete: bool
    revision: str


@dataclass(frozen=True)
class Exempt:
    repo: str
    item: str
    reason: str


@dataclass(frozen=True)
class Proof:
    build: Build
    item: str
    passed: bool
    independent: bool
    checked: float
    expires: float


@dataclass(frozen=True)
class Reading:
    target: str
    digest: str
    relation: str  # same or compatible-predecessor, as attested by the inventory
    idle: bool
    observed: float
    generation: str


class Block(Exception):
    pass


def require(condition, reason):
    if not condition:
        raise Block(reason)


def name(value):
    return isinstance(value, str) and re.fullmatch(r'[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}', value)


def digest(value):
    return isinstance(value, str) and re.fullmatch(r'sha256:[0-9a-f]{64}', value)


def key(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True).encode()).hexdigest()


def validate(build, repo, item):
    require(type(build) is Build and build.repo == repo and build.complete is True
            and digest(build.digest) and name(build.revision), 'Incomplete build manifest')
    for group in (build.items, build.targets):
        require(type(group) is tuple and group and all(map(name, group))
                and len(set(group)) == len(group), 'Invalid build membership')
    require(item in build.items, 'Change missing from build')


def inspect(source, build, clock, after=0):
    proofs = []
    for item in build.items:
        require(source.resolve(build.repo, item) == build, 'Conflicting build for ' + item)
        p = source.proof(build, item)
        require(type(p) is Proof and p.build == build and p.item == item
                and p.independent is True and p.passed is True, item + ' has not passed')
        proofs.append(p)
    readings = [source.read(build, t) for t in build.targets]
    now = clock()
    for p in proofs:
        require(math.isfinite(p.expires) and 0 < p.checked <= now < p.expires,
                p.item + ' evidence expired')
    current = []
    for t, r in zip(build.targets, readings):
        require(type(r) is Reading and r.target == t and digest(r.digest)
                and name(r.generation), 'Unknown target ' + t)
        require(0 <= now - r.observed < 30 and r.observed > after, 'Stale reading for ' + t)
        require(r.idle is True, t + ' is busy')
        same = r.digest == build.digest
        require(r.relation == ('same' if same else 'compatible-predecessor'),
                t + ' is not a compatible upgrade')
        current.append(same)
    require(all(current) or not any(current), 'Partial installation')
    return all(current), proofs, readings


def check_freshness(proofs, readings, now):
    require(all(p.checked <= now < p.expires for p in proofs)
            and all(0 <= now - r.observed < 30 for r in readings), 'Preflight expired')


def summary(build):
    return dict(repo=build.repo, build=build.digest, changes=', '.join(build.items),
                targets=', '.join(build.targets))


def snapshot(build, item, proofs, readings):
    fields = summary(build)
    require(max(map(len, fields.values())) <= 600, 'Build too large to confirm')
    return dict(fields, item=item, token=key([key(asdict(build)), [asdict(p) for p in proofs],
                [(r.digest, r.generation) for r in readings]]))


def result(state, reason='', **extra):
    return dict(state=state, reason=reason, **extra)


class Gate:
    """Use only inside the operator's global deployment lock, including projection."""
    def __init__(self, source, db, clock=time.time):
        self.source, self.db, self.clock = source, db, clock

    def view(self, repo, item, submit=None, publish=None):
        info = {}
        try:
            return self.decide(repo, item, info, submit, publish)
        except Block as err:
            return result('blocked', str(err), **info)
        except Exception:
            return result('blocked', 'Rollout data unavailable', **info)

    def decide(self, repo, item, info, submit, publish):
        s = self.source
        require(type(item) is str and name(item), 'Unknown change')
        rows = self.db.execute('SELECT id, manifest, attempted, confirmed, token FROM intents').fetchall()
        waiting = set()
        prior = set()
        for op, raw, _, confirmed, _ in rows:
            old = json.loads(raw)
            if not confirmed:
                waiting.update(old['targets'])
                if old['repo'] == repo and item in old['items']:
                    prior.add(op)
                    info.update(outcome=True, evidence='Unresolved build ' + old['digest'])
        try:
            b = s.resolve(repo, item)
        except Exception:
            if prior:
                return result('pending', 'Result not confirmed', **info)
            raise
        if prior and (type(b) is not Build or prior != {key(asdict(b))}):
            return result('pending', 'Result not confirmed', **info)
        if type(b) is Exempt:
            require((b.repo, b.item) == (repo, item) and b.reason.strip(), 'Missing decision')
            return result('none', evidence=b.reason)
        validate(b, repo, item)
        op = key(asdict(b))
        info.update(evidence=' · '.join(summary(b).values()))
        previous = next((row for row in rows if row[0] == op), None)
        if previous:
            info['outcome'] = True
            if previous[2] is None:
                return result('pending', 'Result not confirmed', **info)
        try:
            same, proofs, readings = inspect(s, b, self.clock, previous[2] if previous else 0)
        except Exception:
            if previous and not previous[3]:
                return result('pending', 'Result not confirmed', **info)
            raise
        info['evidence'] += ' | ' + ', '.join(f'{p.item} passed at {p.checked}' for p in proofs)
        info['evidence'] += ' | ' + ', '.join(f'{r.target} {r.digest} at {r.observed}' for r in readings)
        if previous:
            if not same:
                return result('pending', 'Result not confirmed', **info)
            info['confirmed'] = previous[4]
            with self.db:
                self.db.execute('UPDATE intents SET confirmed=1 WHERE id=? AND confirmed=0', (op,))
        require(previous or waiting.isdisjoint(b.targets), 'Target has unresolved deployment')
        info['until'] = min([p.expires for p in proofs] + [r.observed + 30 for r in readings])
        if same:
            return result('none', **info)
        args = snapshot(b, item, proofs, readings)
        require(s.supported(b) is True, 'No deployment adapter')
        require(s.permitted(b) is True, 'Deployment not authorized')
        if submit is None:
            return result('ready', args=args, **info)
        require(args == submit, 'Build or targets changed')
        require(s.authorized(b, args.copy()) is True, 'Owner authorization required')
        check_freshness(proofs, readings, self.clock())
        with self.db:
            self.db.execute('INSERT INTO intents VALUES (?, ?, NULL, ?, 0)',
                            (op, json.dumps(asdict(b)), args['token']))
        publish()
        try:
            # Publication and durable writes can stall. Check the exact snapshot again.
            same, fresh, live = inspect(s, b, self.clock)
            if (not same and fresh == proofs and s.supported(b) is True
                    and s.permitted(b) is True and s.authorized(b, args.copy()) is True
                    and [(r.digest, r.generation) for r in live] ==
                        [(r.digest, r.generation) for r in readings]):
                check_freshness(fresh, live, self.clock())
                try:
                    s.deploy(b, op, tuple(live))
                finally:
                    # Even a lost response needs observations newer than this attempt.
                    with self.db:
                        self.db.execute('UPDATE intents SET attempted=? WHERE id=?',
                                        (self.clock(), op))
        except Exception:
            pass  # Even a transport error may have occurred after acceptance.
        return result('pending', 'Result not confirmed', outcome=True)


def operator():
    # Explicit integration point. Never discover adapters from plugin data or a board.
    return None


def project(entries, gate):
    # Reuse one inventory and evidence snapshot across all siblings in this projection.
    snapshot = SimpleNamespace(**{
        method: lru_cache(maxsize=None)(getattr(gate.source, method))
        for method in ('resolve', 'proof', 'read', 'permitted', 'supported')
    })
    gate = Gate(snapshot, gate.db, gate.clock)
    for entry in entries:
        views = {}
        for item in entry.get('done_ids', []):
            view = gate.view(entry['repo'], item)
            if entry.get('note') and view['state'] == 'ready':
                view = result('blocked', 'Refresh required')
            views[item] = view
        entry['rollouts'] = views


def update(entries):
    try:
        provider = operator()
        if provider:
            with provider as gate:
                project(entries, gate)
            return
    except Exception:
        pass
    for entry in entries:
        old = entry.get('rollouts', {})
        entry['rollouts'] = {
            item: result('pending', 'Result not confirmed', outcome=True)
            for item, view in old.items() if view.get('outcome')
        }


def execute(entries, message, save):
    args = message['args']
    require(message['action'] == 'deploy' and type(args) is dict, 'Invalid request')
    repo, item = args['repo'], args['item']
    entry = next(e for e in entries if e['repo'] == repo)
    require(item in entry.get('done_ids', []) and not entry.get('note'), 'Refresh required')
    with operator() as gate:
        def publish():
            for change in entry['done_ids']:
                if change in args['changes'].split(', '):
                    entry['rollouts'][change] = result('pending', 'Result not confirmed',
                                                        outcome=True, evidence=args['build'])
            save()

        decision = gate.view(repo, item, args, publish)
        project(entries, gate)
        save()
        require(decision['state'] == 'pending', decision['reason'] or 'Refresh required')


@contextmanager
def locked(source, journal, clock=time.time):
    """One operator-owned lock covers every target, including overlapping manifests."""
    path = Path(journal).resolve(strict=True)
    with path.with_name(path.name + '.lock').open('a') as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        db = sqlite3.connect(path.as_uri() + '?mode=rw', uri=True)
        try:
            db.execute('PRAGMA synchronous=FULL')
            yield Gate(source, db, clock)
        finally:
            db.close()
