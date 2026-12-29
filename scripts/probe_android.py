#!/usr/bin/env python3
"""Build a separate Flutter media probe and run it on one authorized USB phone."""

import os
import re
import secrets
import shutil
import subprocess
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from typing import cast

ROOT = Path(__file__).resolve().parents[1]
SOURCE = ROOT / 'apps/android'
WORK = ROOT / '.build/android-probe'
MEDIA = ROOT / 'native/builtin/media'
ADB = '/mnt/d/Software/platform-tools/adb.exe'
DEVICE_PORT = 'tcp:38473'
ACTIVITY = 'app.playlet.playlet.MainActivity'


def build(package):
    work = WORK / 'app'
    work.mkdir(parents=True, exist_ok=True)
    for name in ('pubspec.yaml', 'pubspec.lock', 'analysis_options.yaml'):
        shutil.copyfile(SOURCE / name, work / name)
    (work / 'lib').mkdir(exist_ok=True)
    shutil.copyfile(SOURCE / 'lib/media_probe.dart', work / 'lib/media_probe.dart')
    android = work / 'android'
    shutil.copytree(SOURCE / 'android', android, dirs_exist_ok=True,
                    ignore=shutil.ignore_patterns('.gradle', '.kotlin', 'build', 'jniLibs',
                                                  'local.properties', 'GeneratedPluginRegistrant.java'))
    gradle = android / 'app/build.gradle.kts'
    original = 'applicationId = "app.playlet.playlet"'
    if gradle.read_text().count(original) != 1:
        raise RuntimeError('Unexpected application ID in Android template')
    gradle.write_text(gradle.read_text().replace(original, f'applicationId = "{package}"'))
    wrapper = android / 'gradlew'
    entry = 'org.gradle.wrapper.GradleWrapperMain'
    if entry not in wrapper.read_text():
        raise RuntimeError('Unexpected Gradle wrapper')
    wrapper.write_text(wrapper.read_text().replace(entry, entry + ' --offline'))
    env = dict(os.environ, FLUTTER_SUPPRESS_ANALYTICS='true', CI='true')
    with (WORK / 'build.log').open('w') as log:
        for args in (['flutter', 'pub', 'get', '--offline', '--enforce-lockfile'],
                     ['dart', 'analyze', 'lib/media_probe.dart'],
                     ['flutter', 'build', 'apk', '-t', 'lib/media_probe.dart', '--debug', '--no-pub']):
            subprocess.run(args, env=env, cwd=work, check=True, stdout=log, stderr=subprocess.STDOUT)
    return work / 'build/app/outputs/flutter-apk/app-debug.apk'


class ProbeServer(ThreadingHTTPServer):
    def __init__(self):
        super().__init__(('127.0.0.1', 0), Handler)
        self.served: set[str] = set()
        self.done = threading.Event()
        self.passed = False


class Handler(BaseHTTPRequestHandler):
    def log_message(self, format, *args):
        pass

    def do_GET(self):
        if not re.fullmatch(r'/(cloud-(360|540)\.mp4|sea-360(\.m3u8|\d+\.ts))', self.path):
            self.send_error(404)
            return
        file = MEDIA / self.path[1:]
        data = file.read_bytes()
        start, end = 0, len(data) - 1
        requested = self.headers.get('Range')
        if requested:
            match = re.fullmatch(r'bytes=(\d+)-(\d*)', requested)
            if not match:
                self.send_error(416)
                return
            start = int(match[1])
            end = min(int(match[2] or end), end)
            if start > end:
                self.send_error(416)
                return
        self.send_response(206 if requested else 200)
        if requested:
            self.send_header('Content-Range', f'bytes {start}-{end}/{len(data)}')
        self.send_header('Accept-Ranges', 'bytes')
        types = {'.mp4': 'video/mp4', '.m3u8': 'application/vnd.apple.mpegurl', '.ts': 'video/mp2t'}
        self.send_header('Content-Type', types[file.suffix])
        self.send_header('Content-Length', str(end - start + 1))
        self.end_headers()
        self.wfile.write(data[start:end + 1])
        cast(ProbeServer, self.server).served.add(file.name)

    def do_POST(self):
        if self.path != '/result':
            self.send_error(404)
            return
        size = int(self.headers.get('Content-Length', 0))
        if not 0 < size < 128:
            self.send_error(400)
            return
        line = self.rfile.read(size).decode('ascii')
        print(line, flush=True)
        self.send_response(204)
        self.end_headers()
        if line == 'pass' or line.startswith('fail '):
            server = cast(ProbeServer, self.server)
            server.passed = line == 'pass'
            server.done.set()


def adb(*args, allow_missing=False):
    result = subprocess.run([ADB, '-d', *args], capture_output=True, text=True, timeout=90)
    if result.returncode and not (allow_missing and result.returncode == 1 and not result.stdout):
        raise RuntimeError(f'adb {args[0]} failed')
    return result.stdout.strip()


def run(package, apk):
    if adb('get-state') != 'device':
        raise RuntimeError('Requires one authorized phone')
    if adb('shell', 'pm', 'path', package, allow_missing=True):
        raise RuntimeError('Probe package already exists')
    windows_apk = subprocess.check_output(['wslpath', '-w', apk], text=True).strip()
    with ProbeServer() as server:
        threading.Thread(target=server.serve_forever, daemon=True).start()
        adb('reverse', '--no-rebind', DEVICE_PORT, f'tcp:{server.server_port}')
        try:
            if 'Success' not in adb('install', '--streaming', windows_apk):
                raise RuntimeError('Installation failed')
            try:
                print('Probe installed', flush=True)
                if 'Error' in adb('shell', 'am', 'start', '-n', f'{package}/{ACTIVITY}'):
                    raise RuntimeError('Could not launch probe')
                if not server.done.wait(80):
                    raise RuntimeError('Timed out waiting for probe')
                print('Served:', ', '.join(sorted(server.served)))
                sources = {'cloud-360.mp4', 'cloud-540.mp4', 'sea-360.m3u8'}
                if not (server.passed and sources <= server.served and
                        any(name.endswith('.ts') for name in server.served)):
                    raise RuntimeError('Media checks failed')
            finally:
                if 'Success' not in adb('uninstall', package):
                    raise RuntimeError('Failed to uninstall temporary probe')
                print('Probe uninstalled', flush=True)
        finally:
            adb('reverse', '--remove', DEVICE_PORT)
            server.shutdown()
            print('Probe reverse removed', flush=True)


if __name__ == '__main__':
    package = 'app.playlet.playlet.probe' + secrets.token_hex(5)
    run(package, build(package))
