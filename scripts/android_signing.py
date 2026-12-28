#!/usr/bin/env python3
"""Create a private Playlet signing identity once, outside the source tree."""

import os
import secrets
import subprocess
import tempfile
from pathlib import Path


def main():
    directory = Path(os.environ.get('PLAYLET_SIGNING_DIR', Path.home() / '.config/playlet')).resolve()
    directory.mkdir(parents=True, exist_ok=True, mode=0o700)
    store = directory / 'playlet.p12'
    properties = directory / 'key.properties'
    if store.is_file() and properties.is_file():
        print('Reusing the existing Playlet signing identity.')
        return
    if store.exists() or properties.exists():
        raise SystemExit('Incomplete signing identity. Restore both files from your backup.')
    os.umask(0o077)
    password = secrets.token_urlsafe(36)
    with tempfile.TemporaryDirectory(dir=directory) as tmp:
        pending = Path(tmp) / 'playlet.p12'
        subprocess.run(['keytool', '-genkeypair', '-keystore', str(pending), '-storetype', 'PKCS12',
                        '-alias', 'playlet', '-keyalg', 'RSA', '-keysize', '3072', '-validity', '10000',
                        '-dname', 'CN=Playlet Personal', '-storepass:env', 'PLAYLET_LOCAL_PASSWORD'],
                       env=dict(os.environ, PLAYLET_LOCAL_PASSWORD=password), check=True)
        with properties.open('x') as f:
            f.write('storePassword=' + password + '\n')
        pending.rename(store)
    print('Back up both private files in', directory)


if __name__ == '__main__':
    main()
