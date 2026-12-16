"""Check a Docker image and its exported build context without printing secrets."""
import json
import re
import subprocess
import sys
import tarfile
from pathlib import Path

image, context = sys.argv[1:]
expected = json.loads(subprocess.check_output(
    ['docker', 'image', 'inspect', image, '--format', '{{json .RootFS.Layers}}']
))
forbidden = re.compile(r'(^|/)(\.env(\.|$)|\.git(/|$)|harvest-lake/|migration-lake/|captures/|node_modules/|mig10api|staff-temp-passwords\.txt)|\.log$')
needles = [b'-----BEGIN PRIVATE KEY-----']
# Compare local values in memory only. Never pass .env to Docker.
if Path('.env').is_file():
    for line in Path('.env').read_bytes().splitlines():
        key, _, value = line.partition(b'=')
        value = value.strip().strip(b'"\'')
        if key.endswith((b'SECRET', b'PASSWORD', b'DATABASE_URL', b'TOKEN')) and len(value) >= 8:
            needles.append(value)


def check(name, data):
    if forbidden.search(name) or any(value in data for value in needles):
        raise SystemExit('Sensitive path or content in ' + name)


paths = [p for p in Path(context).rglob('*') if p.is_file()]
if not paths:
    raise SystemExit('Empty context')
for path in paths:
    check(str(path.relative_to(context)), path.read_bytes())

layers = files = 0
with subprocess.Popen(['docker', 'save', image], stdout=subprocess.PIPE) as process:
    with tarfile.open(fileobj=process.stdout, mode='r|*') as archive:
        for entry in archive:
            if not entry.isfile():
                continue
            stream = archive.extractfile(entry)
            try:
                layer = tarfile.open(fileobj=stream, mode='r|*')
            except tarfile.ReadError:
                continue  # OCI manifests and config. Check the layer count below.
            layers += 1
            with layer:
                for member in layer:
                    if member.isfile():
                        files += 1
                        check(member.name, layer.extractfile(member).read())
    process.stdout.read()
    if process.wait() or layers != len(expected) or not layers:
        raise SystemExit('Incomplete layer inspection')
print(f'Checked {len(paths)} context files, {layers} layers and {files} image files')
