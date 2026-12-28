#!/usr/bin/env python3
"""Run the shared playback probe from WSL in a temporary Windows WebView2 host."""
import argparse
import json
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

SCRIPTS = Path(__file__).resolve().parent
POWERSHELL = ['powershell.exe', '-NoLogo', '-NoProfile', '-NonInteractive']


def run():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--port', default=17342, type=int)
    parser.add_argument('--sdk-dir', help='Windows directory containing the .NET Framework WebView2 assemblies')
    parser.add_argument('--loader-dir', help='Windows directory containing the x64 WebView2Loader.dll')
    args = parser.parse_args()
    temp = subprocess.check_output(POWERSHELL + ['-Command', '[IO.Path]::GetTempPath()'], text=True).strip()
    root = subprocess.check_output(['wslpath', '-u', temp], text=True).strip()
    with tempfile.TemporaryDirectory(prefix='PlayletClient-', dir=root) as folder:
        for filename in ('test_webview2.cs', 'test_webview2.ps1'):
            shutil.copyfile(SCRIPTS / filename, Path(folder) / filename)
        script = subprocess.check_output(['wslpath', '-w', folder + '/test_webview2.ps1'], text=True).strip()
        client = POWERSHELL + ['-ExecutionPolicy', 'RemoteSigned', '-File', script, '-Port', str(args.port)]
        if args.sdk_dir:
            client.extend(['-SdkDir', args.sdk_dir])
        if args.loader_dir:
            client.extend(['-LoaderDir', args.loader_dir])
        server = [sys.executable, SCRIPTS / 'media_probe.py', '--windows', '--port', str(args.port)]
        with subprocess.Popen(server, stdout=subprocess.PIPE, text=True) as probe:
            try:
                url = probe.stdout.readline().strip()
                if url != f'http://127.0.0.1:{args.port}/':
                    sys.exit('Local media probe failed to start')
                subprocess.run(client, check=True)
                report, _ = probe.communicate(timeout=10)
            finally:
                if probe.poll() is None:
                    probe.terminate()
    print(report.strip())
    results = json.loads(report)
    expected = [('cloud-360.mp4', 640, 360, False), ('sea-360.m3u8', 640, 360, True),
                ('cloud-540.mp4', 960, 540, False)]
    actual = [(r.get('name'), r.get('width'), r.get('height'), r.get('hlsJs')) for r in results]
    if probe.returncode or actual != expected or any(r.get('position', 0) < 5.7 for r in results):
        sys.exit('WebView2 playback check failed')


if __name__ == '__main__':
    run()
