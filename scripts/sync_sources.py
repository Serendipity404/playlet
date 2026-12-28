#!/usr/bin/env python3
"""Verify a signed public release, then stage the six embedded modules."""
from __future__ import annotations

import argparse
import base64
import hashlib
import json
import re
import subprocess
from pathlib import Path
from tempfile import TemporaryDirectory

ROOT = Path(__file__).resolve().parents[1]
SOURCE = ROOT / 'native' / 'source'
SNAPSHOT = SOURCE / 'bundled'
PUBLIC = {'guipian', 'hanxiaoquan', 'hongguo', 'ikanbot', 'sorani', 'taiquan'}


def read_object(data: bytes) -> dict:
    try:
        value = json.loads(data)
    except json.JSONDecodeError as exc:
        raise ValueError('目录或清单 JSON 无效') from exc
    if not isinstance(value, dict):
        raise ValueError('目录与清单须为 JSON 对象')
    return value


def verify_document(document: bytes, temp: Path) -> list[dict]:
    envelope = read_object(document)
    payload = base64.b64decode(envelope['payload'], validate=True)
    signature = base64.b64decode(envelope['signature'], validate=True)
    constant = re.search(r'OfficialPublicKeyBase64 = "([^"]+)"', (SOURCE / 'official.go').read_text())
    if not constant:
        raise ValueError('缺少官方公钥')
    key = base64.b64decode(constant[1], validate=True)
    if len(key) != 32 or len(signature) != 64:
        raise ValueError('签名或公钥长度不正确')
    (temp / 'key.der').write_bytes(bytes.fromhex('302a300506032b6570032100') + key)
    (temp / 'signature').write_bytes(signature)
    (temp / 'payload').write_bytes(payload)
    subprocess.run(['openssl', 'pkeyutl', '-verify', '-pubin', '-inkey', 'key.der',
                    '-keyform', 'DER', '-rawin', '-in', 'payload', '-sigfile', 'signature'],
                   cwd=temp, check=True, stdout=subprocess.DEVNULL)
    catalog = read_object(payload)
    entries = catalog['entries']
    if (catalog.get('schemaVersion') != 1 or catalog.get('apiVersion') != 1
            or catalog.get('channel') != 'public' or len(entries) != len(PUBLIC)
            or {entry['id'] for entry in entries} != PUBLIC):
        raise ValueError('公开目录版本、渠道或站源集合不匹配')
    return entries


def sync(repo: Path, check: bool) -> None:
    root = SNAPSHOT if check else repo / 'catalogs' / 'sources'
    document = (root / 'public.json' if check else repo / 'catalogs' / 'public.json').read_bytes()
    with TemporaryDirectory(dir=SOURCE, prefix='.sync-') as folder:
        temp = Path(folder)
        entries = verify_document(document, temp)
        stage = temp / 'snapshot'
        stage.mkdir()
        (stage / 'public.json').write_bytes(document)
        for entry in entries:
            name = entry['id']
            if entry.get('adult') is not False or entry['path'] != f'sources/{name}':
                raise ValueError(f'{name} 目录标记或路径无效')
            destination = stage / name
            destination.mkdir()
            for filename, field in [('manifest.json', 'manifestSha256'), ('main.js', 'sha256')]:
                data = (root / name / filename).read_bytes()
                if hashlib.sha256(data).hexdigest() != entry[field]:
                    raise ValueError(f'{name}/{filename} 校验失败')
                if filename == 'manifest.json':
                    manifest = read_object(data)
                    if (manifest.get('adult') is not False or manifest.get('id') != name
                            or manifest.get('version') != entry['version'] or manifest.get('apiVersion') != 1):
                        raise ValueError(f'{name} 清单与目录不一致')
                (destination / filename).write_bytes(data)
        if check:
            files = {path.relative_to(root) for path in root.rglob('*') if path.is_file()}
            expected = {path.relative_to(stage) for path in stage.rglob('*') if path.is_file()}
            if files != expected:
                raise ValueError('内置快照中存在未签名文件')
            return
        backup = temp / 'previous'
        if SNAPSHOT.exists():
            SNAPSHOT.rename(backup)
        try:
            stage.rename(SNAPSHOT)
        except OSError:
            if backup.exists():
                backup.rename(SNAPSHOT)
            raise


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--sources', type=Path, default=ROOT.parent / 'playlet-sources')
    parser.add_argument('--check', action='store_true', help='verify the committed snapshot offline')
    args = parser.parse_args()
    try:
        sync(args.sources.expanduser().resolve(), args.check)
    except (KeyError, ValueError, TypeError, OSError, subprocess.CalledProcessError) as error:
        raise SystemExit(f'公开站源校验失败，保留原快照。{error}') from error
    print('公开站源签名与文件校验通过，共 6 个')


if __name__ == '__main__':
    main()
