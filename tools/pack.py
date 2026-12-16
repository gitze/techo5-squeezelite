#!/usr/bin/env python3
"""pack.py OUT.tar.gz [SERVER [NAME]] — the folder of an installed add-on, to install by hand from bin/.

The device installs add-ons only from the signed catalog. Unpack this as root into /data/techo5-addons:
no catalog, no signature and no consent card; whoever unpacks it agrees to what installed.json says.
SERVER and NAME are used until others are saved in the add-on's settings.
"""
import hashlib, io, json, os, sys, tarfile, time

UID = 30900  # in the add-on range; catalog installs after it get higher ids
if not 2 <= len(sys.argv) <= 4:
    sys.exit(__doc__)
out, extra = sys.argv[1], sys.argv[2:]
here = os.path.dirname(os.path.abspath(__file__))
read = lambda f: open(os.path.join(here, '..', 'bin', f), 'rb').read()
manifest = json.loads(read('addon.json'))
args = [a for flag, value in zip(('-server', '-name'), extra) for a in (flag, value)]
if args:
    manifest['args'] = args
program, name = read('player'), manifest['command'][0]
now = time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime())
record = {
    'id': manifest['id'], 'version': manifest['version'], 'name': 'Squeezelite (by hand)', 'author': 'local build',
    'arch': 'arm', 'uid': UID, 'enabled': True,
    'agreed': {'ports': manifest.get('ports', []), 'root': False, 'capabilities': manifest['capabilities'],
               'files': [{'name': 'player', 'sha256': hashlib.sha256(program).hexdigest()}]},
    'agreed_at': now, 'installed_at': now, 'disk_mb': 5,
}
with tarfile.open(out, 'w:gz') as tar:
    def add(path, data=None, mode=0o755):
        info = tarfile.TarInfo(manifest['id'] + '/' + path if path else manifest['id'])
        info.mode, info.mtime = mode, int(time.time())
        if data is None:
            info.type = tarfile.DIRTYPE
            tar.addfile(info)
        else:
            info.size = len(data)
            tar.addfile(info, io.BytesIO(data))
    add('')
    add('bin')
    add('bin/' + name, read('techo5-squeezelite-arm'))
    add('bin/player', program, 0o644)
    add('addon.json', json.dumps(manifest, indent=2).encode(), 0o644)
    add('installed.json', json.dumps(record, indent=2).encode(), 0o644)
    add('uid', str(UID).encode(), 0o644)
