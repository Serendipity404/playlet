#!/usr/bin/env python3
"""Local-only playback checks, no third-party media or remote scripts."""

import argparse
import json
import mimetypes
import re
import sys
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from importlib import import_module
from pathlib import Path

base = Path(__file__).resolve().parents[1]
parser = argparse.ArgumentParser()
parser.add_argument(
    "--windows", action="store_true", help="Serve for an external WebView2 host"
)
parser.add_argument("--port", type=int, default=17342)
args = parser.parse_args()
page = b"""<!doctype html><meta charset=utf-8><title>Playlet playback check</title>
<video muted playsinline controls width=640></video><script src="/hls.min.js"></script><script>
const v=document.querySelector('video'), output=[];let last='';
const once=name=>new Promise((resolve,reject)=>{const timer=setTimeout(()=>reject(Error('timeout '+name+' '+v.error?.message+' '+last+' '+v.currentSrc)),20000);v.addEventListener(name,()=>{clearTimeout(timer);resolve()},{once:true})});
async function start(){
 let hls;
 for(const name of ['cloud-360.mp4','sea-360.m3u8','cloud-540.mp4']){
  v.pause(); if(hls)hls.destroy();v.removeAttribute('src');v.load();
  const ready=once('loadeddata');
  if(name.endsWith('m3u8')&&Hls.isSupported()){hls=new Hls({enableWorker:false});hls.on(Hls.Events.ERROR,(_,d)=>last=d.details+' '+d.reason);hls.attachMedia(v);hls.loadSource('/'+name)}else v.src='/'+name;
  const started=v.play();await ready;await started;await once('timeupdate');
  if(!v.videoWidth||v.readyState<2)throw Error('no frame');
  const seek=once('seeked'); v.currentTime=6;await seek;
  if(v.currentTime<5.7)throw Error('seek');
  output.push({name,width:v.videoWidth,height:v.videoHeight,position:v.currentTime,hlsJs:!!hls&&name.endsWith('m3u8')});
 }
}
start().catch(e=>output.push({error:String(e)})).finally(()=>fetch('/result',{method:'POST',body:JSON.stringify(output)}));
</script>"""
finished = threading.Event()
passed = threading.Event()


class Handler(BaseHTTPRequestHandler):
    def log_message(self, format, *args):
        pass

    def do_POST(self):
        if self.path != "/result":
            return self.send_error(404)
        length = self.headers.get("Content-Length", "")
        if not length.isdecimal():
            return self.send_error(400)
        try:
            output = json.loads(self.rfile.read(min(int(length), 8192)))
        except (ValueError, UnicodeDecodeError):
            return self.send_error(400)
        if (
            isinstance(output, list)
            and len(output) == 3
            and all(
                isinstance(item, dict) and "width" in item and "error" not in item
                for item in output
            )
        ):
            passed.set()
        print(json.dumps(output), flush=True)
        self.send_response(200)
        self.end_headers()
        finished.set()

    def do_GET(self):
        name = self.path[1:]
        if not re.fullmatch(r"[a-zA-Z0-9.\-]*", name):
            return self.send_error(400)
        file = (
            base
            / (
                "apps/desktop/node_modules/hls.js/dist"
                if name == "hls.min.js"
                else "native/sources/media"
            )
            / name
        )
        if name and not file.is_file():
            return self.send_error(404)
        data = file.read_bytes() if name else page
        size = len(data)
        byte_range = re.match(r"bytes=(\d+)-(\d*)", self.headers.get("Range", ""))
        self.send_response(206 if byte_range else 200)
        if byte_range:
            start, end = byte_range.groups()
            start = int(start)
            end = min(int(end or size - 1), size - 1)
            self.send_header("Content-Range", f"bytes {start}-{end}/{size}")
            data = data[start : end + 1]
        self.send_header(
            "Content-Type",
            {".ts": "video/mp2t", ".m3u8": "application/vnd.apple.mpegurl"}.get(
                file.suffix, mimetypes.guess_type(name)[0] or "text/html"
            ),
        )
        self.send_header("Content-Length", str(len(data)))
        self.send_header("Accept-Ranges", "bytes")
        self.end_headers()
        self.wfile.write(data)


server = ThreadingHTTPServer(("127.0.0.1", args.port), Handler)
url = f"http://127.0.0.1:{server.server_port}/"
print(url, flush=True)
threading.Thread(target=server.serve_forever, daemon=True).start()
if args.windows:
    if not finished.wait(120):
        sys.exit("Timeout waiting for WebView2")
else:
    try:
        gi = import_module("gi")
        gi.require_version("WebKit2", "4.1")
        gi.require_version("Gtk", "3.0")
        WebKit2 = import_module("gi.repository.WebKit2")
        Gtk = import_module("gi.repository.Gtk")
        GLib = import_module("gi.repository.GLib")
    except (ImportError, ValueError) as exc:
        sys.exit(
            f"Use system Python with PyGObject, Gtk 3 and WebKitGTK 4.1 installed: {exc}"
        )
    win = Gtk.Window()
    view = WebKit2.WebView()
    win.add(view)
    win.show_all()
    view.get_settings().set_media_playback_requires_user_gesture(False)
    view.load_uri(url)
    GLib.timeout_add(
        200, lambda: (Gtk.main_quit() or False) if finished.is_set() else True
    )
    GLib.timeout_add_seconds(90, Gtk.main_quit)
    Gtk.main()
    if not finished.is_set():
        sys.exit("Timeout waiting for WebKitGTK")
if not passed.is_set():
    sys.exit("Playback check failed")
