#!/usr/bin/env bash
# Package the exact upstream hosted release resources from a completed pinned GN build.
set -euo pipefail

if [[ $# != 2 ]]; then
    echo "Usage: $0 DEVTOOLS_FRONTEND_CHECKOUT OUTPUT.tar.gz" >&2
    exit 2
fi

python3 - "$@" <<'PY'
import gzip
import hashlib
import io
import json
import os
from pathlib import Path, PurePosixPath
import re
import subprocess
import sys
import tarfile
import tempfile

frontend = '40da9a2f224cd64c35cc55d804891e70885339ba'
engine = '320e043c27115e490236803d38a3bac84239eff5'
bootstrap = '5155865cca5e79641f6f1c731279a428e2aa1b63'
inspector = 'e5ae9e7c4a5b1c29dd0576c42cbb17eebd6a2dab7a6e08438f8c424a71b9752a'
source, output = map(lambda value: Path(value).resolve(), sys.argv[1:])
generated = source / 'out/Hosted/gen'


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def revision(checkout):
    return subprocess.check_output(['git', '-C', checkout, 'rev-parse', 'HEAD'], text=True).strip()


def digest(data):
    return hashlib.sha256(data).hexdigest()


def read_file(directory, name):
    path = directory / name
    require(path.is_file() and path.resolve() == path, f'Missing or nonregular bundle input: {name}')
    return path.read_bytes()


require(revision(source) == frontend, 'Unexpected DevTools revision')
require(revision(source.parent / 'depot_tools') == bootstrap, 'Unexpected bootstrap depot_tools revision')
deps = read_file(source, 'DEPS')
require(digest(deps) == '4a588aa493581cf0a97a5c09ec0707c7f5a15ea6a2f034bc93e1a5d321ddbb15',
        'Unexpected DevTools DEPS contents')
expected = json.loads(read_file(generated, 'expected_grd_files.json'))
built = json.loads(read_file(generated, 'input_grd_files.json'))
require(len(set(expected)) == len(expected) and sorted(expected) == sorted(built),
        'Generated DevTools resources differ from the declared GRD resources')
require(digest(read_file(generated, 'expected_grd_files.json')) ==
        'b1e9f88c5d56ad449d603a604b9f993310627a1157856dd0307b0f624d24e077',
        'Unexpected pinned bundled resource inventory')
require(digest(read_file(generated, 'front_end/inspector.html')) == inspector, 'Unexpected inspector.html')

files = {}
for name in expected:
    relative = PurePosixPath(name)
    require(relative.parts[0] == 'front_end' and '..' not in relative.parts and str(relative) == name,
            f'Unexpected resource path: {name}')
    files[name] = read_file(generated, name)

# Chromium's generator checks the upstream inventory. Preserve its third-party
# records and named notices, including nested projects bundled into one JS file.
third_party = source / 'front_end/third_party'
require((generated / 'assert_grd.stamp').is_file(), 'Missing upstream GRD verification')
require((generated / 'assert_third_party_readmes.stamp').is_file(), 'Missing upstream license metadata check')
files['licenses/LICENSE'] = read_file(source, 'LICENSE')
for readme in sorted(third_party.rglob('README.chromium')):
    name = readme.relative_to(third_party).as_posix()
    directory = str(PurePosixPath(name).parent)
    data = read_file(third_party, name)
    license_file = re.search(r'^License File: (.+)$', data.decode(), re.MULTILINE)
    require(license_file is not None, f'No license recorded for {directory}')
    relative = PurePosixPath(license_file[1])
    require(not relative.is_absolute() and '..' not in relative.parts, f'Invalid license path: {relative}')
    for entry in [name, f'{directory}/{relative}']:
        files[f'licenses/third_party/{entry}'] = read_file(third_party, entry)

manifest = {
    'chromium_revision': engine,
    'chromium_version': '159.0.8154.112',
    'devtools_revision': frontend,
    'depot_tools_revision': bootstrap,
    'devtools_deps_sha256': digest(deps),
    'files': {name: digest(data) for name, data in files.items()},
}
files['manifest.json'] = (json.dumps(manifest, sort_keys=True, indent=2) + '\n').encode()
with tempfile.NamedTemporaryFile(dir=output.parent, prefix='.browser-devtools-', delete=False) as temporary:
    path = Path(temporary.name)
    try:
        with gzip.GzipFile(filename='', fileobj=temporary, mode='wb', mtime=0) as compressed:
            with tarfile.open(fileobj=compressed, mode='w|', format=tarfile.USTAR_FORMAT) as archive:
                for name, data in sorted(files.items()):
                    info = tarfile.TarInfo(name)
                    info.size = len(data)
                    info.mode = 0o644
                    archive.addfile(info, io.BytesIO(data))
        temporary.flush()
        os.replace(path, output)
    finally:
        path.unlink(missing_ok=True)
print(f'{digest(output.read_bytes())}  {output.name}')
PY
