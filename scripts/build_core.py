#!/usr/bin/env python3
"""Build the pinned in-process Go library from the repository root."""
from pathlib import Path
import os, platform, shutil, subprocess, sys

ROOT = Path(__file__).resolve().parents[1]
DESKTOP = ROOT / 'apps/desktop/src-tauri/binaries'
JNI = ROOT / 'apps/android/android/app/src/main/jniLibs'
HOST = platform.system().lower()
GO = shutil.which('go') or str(Path.home() / '.cache/playlet/go/bin/go')

def build(target, channel='personal'):
    env = dict(os.environ, CGO_ENABLED='1', GOTOOLCHAIN='go1.26.10', GOARCH='amd64')
    flags = '-s -w -X playlet/service.Channel=' + channel
    if target.startswith('android'):
        arm = target == 'android'
        abi, tool = ('arm64-v8a', 'aarch64') if arm else ('x86_64', 'x86_64')
        sdk = Path(env.get('ANDROID_HOME') or env.get('ANDROID_SDK_ROOT') or Path.home()/'.cache/115android-sdk/android-sdk')
        ndk = Path(env.get('ANDROID_NDK_HOME') or sdk/'ndk/28.2.13676358')
        clang = ndk/'toolchains/llvm/prebuilt'/f'{HOST}-x86_64'/'bin'/f'{tool}-linux-android24-clang'
        env.update(GOOS='android', GOARCH='arm64' if arm else 'amd64', CC=str(clang)+('.cmd' if HOST=='windows' else ''))
        out = JNI/abi/'libplaylet.so'
    elif target == 'windows':
        env.update(GOOS='windows', CC='gcc' if HOST=='windows' else 'x86_64-w64-mingw32-gcc')
        out = DESKTOP/'playlet.dll'
    elif target == 'linux':
        env.update(GOOS='linux')
        out = DESKTOP/'libplaylet.so'
    else:
        raise SystemExit('Targets: linux windows android android-x64')
    out.parent.mkdir(parents=True, exist_ok=True)
    subprocess.run([GO, 'build', '-p', '4', '-trimpath', '-buildmode=c-shared','-ldflags=' + flags, '-o', str(out), './bridge'], cwd=ROOT/'native', env=env, check=True)
    print(out, channel, flush=True)

channel = 'personal'
args = sys.argv[1:]
if '--channel' in args:
    i = args.index('--channel')
    if i + 1 >= len(args):
        raise SystemExit('--channel requires personal or family')
    channel = args[i + 1]
    del args[i:i + 2]
if channel not in ('personal', 'family'):
    raise SystemExit('Channel must be personal or family')
subprocess.run([sys.executable, str(ROOT / 'scripts/sync_sources.py')], check=True)
for target in args or [HOST]:
    build(target, channel)
