#!/usr/bin/env python3
"""Build only the bundled rehearsal backend. The Go working tree stays unchanged."""
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

repo = Path(__file__).resolve().parents[3]
# Fail on upstream drift rather than accidentally building with the official identity.
changes = {
    'internal/secref/os_store.go': [
        ('const osKeyringService = "com.mistermorph"', 'const osKeyringService = "io.github.linhui0813byte.morphhui.backend"'),
        ('label := "MisterMorph"', 'label := "MorphHui"'),
    ],
    'internal/secref/os_store_darwin.go': [('label := "MisterMorph"', 'label := "MorphHui"')],
    'internal/updatecheck/updatecheck.go': [
        ('return ManifestURL(DefaultBaseURL, channel), nil',
         'return "", fmt.Errorf("MorphHui rehearsal: release checks disabled (%s)", channel)'),
    ],
}
with tempfile.TemporaryDirectory(prefix='morphhui-go-') as tmp:
    mapping = {}
    for name, edits in changes.items():
        src = repo / name
        code = src.read_text()
        for old, new in edits:
            if code.count(old) != 1:
                sys.exit(f'Cannot apply rehearsal overlay to {name}; review upstream changes')
            code = code.replace(old, new)
        dst = Path(tmp) / src.name
        dst.write_text(code)
        mapping[str(src)] = str(dst)
    overlay = Path(tmp) / 'overlay.json'
    overlay.write_text(json.dumps({'Replace': mapping}))
    subprocess.run(['go', 'build', '-overlay', overlay, '-mod=readonly', '-trimpath',
                    '-buildvcs=false', '-tags', 'noembedconsole', '-o', sys.argv[1], './cmd/mistermorph'],
                   cwd=repo, env=dict(os.environ, CGO_ENABLED='0', GOOS='darwin', GOPROXY='off',
                                      GOSUMDB='off', GOFLAGS='', GOWORK='off', GOTOOLCHAIN='local'), check=True)
