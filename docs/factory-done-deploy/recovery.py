"""Portable trusted host and one-server operator. No plugin entry point or default route."""
from contextlib import contextmanager
from copy import deepcopy
from dataclasses import asdict, dataclass
import fcntl
import hashlib
import hmac
import json
import math
import os
from pathlib import Path
import secrets
import stat
import tempfile
import time

import rollout as r
from rollout import Block, require


def sign(key, purpose, body):
    require(type(key) is bytes and len(key) >= 32, 'Missing trust pin')
    raw = json.dumps(body, sort_keys=True, separators=(',', ':'), allow_nan=False).encode()
    tag = hmac.digest(key, purpose.encode() + b'\0' + raw, 'sha256')
    return dict(body=body, mac=tag.hex())


def verify(key, purpose, message):
    body = deepcopy(message['body'])
    require(hmac.compare_digest(sign(key, purpose, body)['mac'], message['mac']),
            'Authentication failed')
    return body


def nonce():
    return secrets.token_hex(32)


def digest(data):
    return 'sha256:' + hashlib.sha256(data).hexdigest()


def pins(*keys):
    require(all(type(k) is bytes and len(k) >= 32 for k in keys)
            and len(set(keys)) == len(keys), 'Missing or reused key')


@contextmanager
def staged(path, data, mode):
    """Only the caller may publish the staged bytes, after its final checks."""
    f = tempfile.NamedTemporaryFile(dir=path.parent, delete=False)
    temp = Path(f.name)
    try:
        with f:
            f.write(data)
            f.flush()
            os.fchmod(f.fileno(), mode)
            os.fsync(f.fileno())
        # Close the writable descriptor before the supervisor executes this image.
        yield temp
    finally:
        temp.unlink(missing_ok=True)


def publish(temp, path):
    os.replace(temp, path)
    fd = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


class Journal:
    """A sealed snapshot, atomically replaced under a stable directory lock."""
    def __init__(self, root, key, role, target):
        require(role in ('host', 'operator') and r.name(target), 'Invalid journal scope')
        self.root = Path(root)
        self.path = self.root / 'state'
        self.key = key
        self.scope = 'journal/' + role + '/' + target

    def save(self, state):
        raw = json.dumps(sign(self.key, self.scope, state)).encode()
        with staged(self.path, raw, 0o600) as temp:
            publish(temp, self.path)

    @contextmanager
    def locked(self):
        fd = os.open(self.root, os.O_RDONLY | os.O_NOFOLLOW | os.O_DIRECTORY)
        try:
            fcntl.flock(fd, fcntl.LOCK_EX)
            for info in (os.fstat(fd), self.path.lstat()):
                require(info.st_uid == os.geteuid() and not info.st_mode & 0o077,
                        'Unprotected storage')
            require(stat.S_ISREG(self.path.lstat().st_mode), 'Invalid journal')
            yield verify(self.key, self.scope, json.loads(self.path.read_bytes()))
        finally:
            os.close(fd)


def provision(root, key, role, target):
    """Explicit first provisioning only. Runtime never initializes an empty store."""
    journal = Journal(root, key, role, target)
    journal.root.mkdir(mode=0o700)
    journal.save(dict(state='idle') if role == 'host' else {})


PENDING = 'Result not confirmed'
TERMINAL = ('applied', 'closed')


class Host:
    """Trusted native action handler. Only deploy's six FT278 fields come from a card."""
    def __init__(self, root, key, target, device, device_key, receipts, send, confirm, display,
                 clock=time.time):
        pins(key, device_key, receipts)
        require(r.name(device) and all(map(callable, (send, confirm, display))), 'Incomplete host')
        self.store = Journal(root, key, 'host', target)
        self.target, self.device = target, device
        self.device_key, self.receipts = device_key, receipts
        self.send, self.confirm, self.display, self.clock = send, confirm, display, clock

    def status(self):
        try:
            with self.store.locked() as view:
                require(view['state'] in ('idle', 'pending', *TERMINAL), 'Unknown state')
                return view
        except Exception:
            return dict(state='unavailable', reason=PENDING)

    def _call(self, action, data):
        body = dict(device=self.device, target=self.target, action=action, nonce=nonce(), data=data)
        request = sign(self.device_key, 'request', body)
        binding = r.key(body)
        started = time.monotonic()
        reply = verify(self.receipts, 'receipt', self.send(deepcopy(request)))
        require(reply['request'] == binding and time.monotonic() - started < 30,
                'Stale or unrelated receipt')
        return reply

    def deploy(self, args):
        args = deepcopy(args)
        with self.store.locked() as view:
            if view['state'] not in ('idle', *TERMINAL):
                return view
            reply = self._call('quote', args)
            offer = reply['offer']
            require(reply['state'] == 'offered' and offer['args'] == args
                    and args['targets'] == self.target and offer['device'] == self.device
                    and offer['expires'] > self.clock(), 'Invalid confirmation')
            if self.confirm(deepcopy(offer)) is not True:
                return view
            hold = dict(state='pending', reason=PENDING, offer=offer)
            self.store.save(hold)
        self.display(deepcopy(hold))
        return self._resolve('submit', offer)

    def reconcile(self):
        view = self.status()
        if view['state'] != 'pending':
            return view
        return self._resolve('status', view['offer'])

    def _resolve(self, action, offer):
        try:
            reply = self._call(action, offer)
            if reply['offer'] == offer and reply['state'] in TERMINAL:
                with self.store.locked() as view:
                    if view['state'] == 'pending' and view['offer'] == offer:
                        self.store.save(dict(state=reply['state'], offer=offer))
        except Exception:
            pass  # A failed exchange is never permission to forget or resubmit.
        view = self.status()
        self.display(deepcopy(view))
        return view


def protected_mode(path, kind):
    info = path.lstat()
    require(kind(info.st_mode) and info.st_uid == os.geteuid() and not info.st_mode & 0o022,
            'Unprotected image path')
    return stat.S_IMODE(info.st_mode)


def image_mode(path):
    """The operator lock and trusted ancestors keep these names stable."""
    protected_mode(path.parent, stat.S_ISDIR)
    mode = protected_mode(path, stat.S_ISREG)
    require(mode & stat.S_IRUSR, 'Unreadable image')
    return mode


class Server:
    """One fixed image and supervisor. The process authenticates its boot measurement."""
    def __init__(self, target, image, key, probe, restart):
        require(r.name(target) and Path(image).is_absolute()
                and callable(probe) and callable(restart), 'Missing route')
        self.target, self.image = target, Path(image)
        self.key, self.probe, self.restart = key, probe, restart

    def running(self, expected):
        query = dict(target=self.target, nonce=nonce())
        started = time.monotonic()
        live = verify(self.key, 'running', self.probe(query.copy()))
        require(time.monotonic() - started < 5 and live['nonce'] == query['nonce']
                and live['target'] == self.target and r.name(live['instance'])
                and live['digest'] == expected and live['healthy'] is True,
                'Unverified running build')
        return live

    def check_image(self, expected):
        mode = image_mode(self.image)
        require(digest(self.image.read_bytes()) == expected, 'Installed image changed')
        return mode


ACTIVE = ('queued', 'switching', 'published', 'starting')


@dataclass(frozen=True)
class Grant:
    revision: str
    expires: float


def grant(value, now):
    require(type(value) is Grant and r.name(value.revision)
            and math.isfinite(value.expires) and now < value.expires, 'Missing or expired grant')
    return asdict(value)


def active(records):
    held = []
    for record in records.values():
        phase = record['phase']
        require(phase in ('offered', *ACTIVE, *TERMINAL), 'Unknown phase')
        if phase in ACTIVE:
            held.append(record)
    require(len(held) <= 1, 'Conflicting attempts')
    return held[0] if held else None


class Operator:
    def __init__(self, root, key, source, server, devices, receipts, clock=time.time):
        require(type(server) is Server and devices and all(map(r.name, devices)), 'Missing route')
        pins(key, server.key, receipts, *devices.values())
        for method in ('resolve', 'read', 'proof', 'policy', 'device', 'supported',
                       'permitted', 'authorized', 'prepare'):
            require(callable(getattr(source, method, None)), 'Missing authority')
        self.store = Journal(root, key, 'operator', server.target)
        self.source, self.server, self.clock = source, server, clock
        self.devices, self.receipts = devices, receipts

    def locked(self):
        # All authorization, evidence, policy, supervisor and target writers share this fence.
        return self.store.locked()

    def _snapshot(self, repo, item, switched=False, projection=False):
        s = self.source
        require(type(repo) is str and len(repo.split('/')) == 2 and all(map(r.name, repo.split('/')))
                and r.name(item), 'Invalid selection')
        b = s.resolve(repo, item)
        r.validate(b, repo, item)
        require(b.targets == (self.server.target,), 'Expected one pinned server')
        same, proofs, readings = r.inspect(s, b, self.clock)
        require((projection or not same) and s.supported(b) is True and s.permitted(b) is True,
                'No permitted upgrade')
        args = r.snapshot(b, item, proofs, readings)
        predecessor = readings[0].digest
        live = self.server.running(predecessor)
        self.server.check_image(b.digest if switched else predecessor)
        policy = grant(s.policy(b), self.clock())
        r.check_freshness(proofs, readings, self.clock())
        fields = dict(args=args, revision=b.revision, policy=policy, predecessor=predecessor,
                      generation=readings[0].generation, instance=live['instance'])
        return b, fields, proofs, readings

    def view(self, repo, item):
        """Projection only. The old Gate's submit and installed-image confirmation are bypassed."""
        try:
            with self.locked() as records:
                if active(records):
                    return r.result('pending', PENDING, outcome=True)
                b, fields, proofs, readings = self._snapshot(repo, item, projection=True)
                until = min([p.expires for p in proofs] + [readings[0].observed + 30,
                                                          fields['policy']['expires']])
                evidence = ' · '.join(f'{p.item} passed at {p.checked}' for p in proofs)
                if readings[0].digest == b.digest:
                    return r.result('none', until=until, evidence=evidence)
                return r.result('ready', args=fields['args'], until=until, evidence=evidence)
        except Exception:
            return r.result('blocked', 'Deployment unavailable')

    def project(self, entries):
        """Populate FT278 views from trusted inventory. No attempt state comes from entries."""
        for entry in entries:
            entry['rollouts'] = {
                item: (r.result('blocked', 'Refresh required') if entry.get('note')
                       else self.view(entry['repo'], item))
                for item in entry.get('done_ids', [])
            }

    def _request(self, envelope):
        device = envelope['body']['device']
        require(r.name(device) and device in self.devices, 'Unknown device')
        body = verify(self.devices[device], 'request', envelope)
        require(body['target'] == self.server.target and r.name(body['nonce']), 'Wrong route')
        return body

    def _authorize(self, record, switched=False):
        started = time.monotonic()
        offer = record['offer']
        request = self._request(record['approval'])
        require(request['action'] == 'submit' and request['data'] == offer
                and request['device'] == offer['device'], 'Approval mismatch')
        args = offer['args']
        b, current, proofs, readings = self._snapshot(args['repo'], args['item'], switched)
        enrollment = grant(self.source.device(offer['device']), self.clock())
        require(dict(current, device=offer['device'], enrollment=enrollment, attempt=offer['attempt'],
                     expires=offer['expires']) == offer, 'Changed snapshot')
        require(self.source.authorized(b, deepcopy(offer)) is True, 'Revoked')
        now = self.clock()
        r.check_freshness(proofs, readings, now)
        require(now < offer['expires'] and time.monotonic() - started < 5, 'Approval expired')
        return b

    def handle(self, envelope):
        """Authenticated request/response boundary. Never runs preparation or a restart."""
        envelope = deepcopy(envelope)
        with self.locked() as records:
            body = self._request(envelope)
            device, action, data = body['device'], body['action'], body['data']
            held = active(records)
            if action == 'quote':
                require(not held, 'Unavailable')
                enrollment = grant(self.source.device(device), self.clock())
                _, fields, proofs, _ = self._snapshot(data['repo'], data['item'])
                require(fields['args'] == data, 'Changed selection')
                attempt = nonce()
                require(attempt not in records, 'Attempt collision')
                expires = min(self.clock() + 120, enrollment['expires'], fields['policy']['expires'],
                              *(p.expires for p in proofs))
                offer = dict(fields, device=device, enrollment=enrollment,
                             attempt=attempt, expires=expires)
                record = records[attempt] = dict(phase='offered', offer=offer)
                self.store.save(records)
            else:
                record = records[data['attempt']]
                offer = record['offer']
                require(offer == data and offer['device'] == device, 'Wrong attempt')
                if action == 'submit':
                    require(record['phase'] == 'offered', 'Consumed approval')
                    record['approval'] = envelope
                    try:
                        require(not held, 'Server busy')
                        self._authorize(record)
                        record['phase'] = 'queued'
                    except Block:
                        record['phase'] = 'closed'
                    self.store.save(records)
                elif action == 'status':
                    if record['phase'] == 'offered':
                        # Linearize lost-request closure against a delayed submit, forever.
                        record['phase'] = 'closed'
                        self.store.save(records)
                    elif record['phase'] == 'starting':
                        self._observe(records, record)
                else:
                    raise Block('Unknown action')
            reply = dict(request=r.key(body), offer=offer, state=record['phase'])
            return sign(self.receipts, 'receipt', reply)

    def _observe(self, records, record):
        offer = record['offer']
        expected = offer['args']['build']
        try:
            self.server.check_image(expected)
            live = self.server.running(expected)
            require(live['instance'] != offer['instance'] and live['launch'] == record['launch'],
                    'Wrong running instance')
        except Exception:
            return
        record.update(phase='applied', observation=live)
        self.store.save(records)

    def _close(self, records, record):
        record['phase'] = 'closed'
        self.store.save(records)

    def work(self):
        """Explicit worker tick. Only queued preparation is repeatable."""
        with self.locked() as records:
            record = active(records)
            if not record:
                return
            if record['phase'] == 'starting':
                self._observe(records, record)
                return
            if record['phase'] == 'published':
                return  # No restart intent. Never resume on the consumed approval.
            offer = record['offer']
            if record['phase'] == 'switching':
                try:
                    self.server.check_image(offer['predecessor'])
                except (Block, OSError):
                    return  # Replacement cannot be ruled out.
                return self._close(records, record)
            try:
                build = self._authorize(record)
            except Block:
                return self._close(records, record)

        data = self.source.prepare(build)
        require(type(data) is bytes and digest(data) == build.digest, 'Wrong artifact')
        with self.locked() as records:
            record = active(records)
            if not record or record['offer'] != offer or record['phase'] != 'queued':
                return
            try:
                mode = self.server.check_image(offer['predecessor'])
            except Block:
                return self._close(records, record)
            with staged(self.server.image, data, mode) as temp:
                record['phase'] = 'switching'
                self.store.save(records)
                try:
                    require(image_mode(temp) == mode and digest(temp.read_bytes()) == build.digest,
                            'Staged image changed')
                    self._authorize(record)
                    require(image_mode(self.server.image) == image_mode(temp) == mode,
                            'Image permissions changed')
                except Block:
                    return self._close(records, record)  # Publication has not begun.
                publish(temp, self.server.image)
            record['phase'] = 'published'
            self.store.save(records)
            self._authorize(record, switched=True)
            record.update(phase='starting', launch=nonce())
            self.store.save(records)
            self.server.restart(record['launch'])
            self._observe(records, record)
