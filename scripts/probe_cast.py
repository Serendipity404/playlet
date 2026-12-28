#!/usr/bin/env python3
"""Check an installed Playlet core against an isolated, simulated DLNA renderer."""

import ctypes
import html
import json
import secrets
import socket
import tempfile
import threading
from contextlib import closing
from http.client import HTTPConnection
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlsplit

IP = "192.168.155.2"
SERVICE = "urn:schemas-upnp-org:service:AVTransport:1"


class TestServer(ThreadingHTTPServer):
    media = ""
    state = "STOPPED"
    position = "00:00:00"


class Renderer(BaseHTTPRequestHandler):
    def log_message(self, format, *args):
        pass

    def reply(self, text):
        body = text.encode()
        self.send_response(200)
        self.send_header("Content-Type", "text/xml")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        self.reply(
            f"<root><device><friendlyName>Playlet test</friendlyName>"
            f"<serviceList><service><serviceType>{SERVICE}</serviceType>"
            "<controlURL>/control</controlURL></service></serviceList></device></root>"
        )

    def do_POST(self):
        action = self.headers["SOAPAction"].strip('"').split("#")[-1]
        assert isinstance(self.server, TestServer)
        body = self.rfile.read(min(16384, int(self.headers["Content-Length"]))).decode()
        fields = ""
        if action == "SetAVTransportURI":
            self.server.media = html.unescape(
                body.split("<CurrentURI>")[1].split("</CurrentURI>")[0]
            )
            self.server.position = "00:00:00"
        elif action in ("Play", "Pause", "Stop"):
            self.server.state = {
                "Play": "PLAYING",
                "Pause": "PAUSED_PLAYBACK",
                "Stop": "STOPPED",
            }[action]
        elif action == "Seek":
            self.server.position = body.split("<Target>")[1].split("</Target>")[0]
        elif action == "GetTransportInfo":
            fields = (
                f"<CurrentTransportState>{self.server.state}</CurrentTransportState>"
            )
        elif action == "GetPositionInfo":
            fields = f"<RelTime>{self.server.position}</RelTime><TrackDuration>00:00:12</TrackDuration>"
        else:
            return self.send_error(400)
        self.reply(
            '<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body>'
            f'<u:{action}Response xmlns:u="{SERVICE}">{fields}</u:{action}Response>'
            "</s:Body></s:Envelope>"
        )


def advertise(sock, port):
    while True:
        packet, addr = sock.recvfrom(2048)
        if packet.startswith(b"M-SEARCH ") and addr[0] == IP:
            sock.sendto(
                f"HTTP/1.1 200 OK\r\nLOCATION: http://{IP}:{port}/info\r\n\r\n".encode(),
                addr,
            )


def fetch(address, partial=False):
    url = urlsplit(address)
    assert url.scheme == "http" and url.hostname == IP and url.port
    with closing(HTTPConnection(IP, url.port, timeout=5)) as client:
        client.request(
            "GET", url.path, headers={"Range": "bytes=0-99"} if partial else {}
        )
        with client.getresponse() as response:
            assert response.status == (206 if partial else 200)
            return response.read()


def probe(directory, renderer):
    core = ctypes.CDLL("/usr/lib/Playlet/binaries/libplaylet.so")
    core.DuanjuRequest.argtypes = [ctypes.c_char_p]
    core.DuanjuRequest.restype = ctypes.c_void_p
    core.DuanjuFree.argtypes = [ctypes.c_void_p]
    core.DuanjuFree.restype = None
    session = ""

    def call(action, **fields):
        request = dict(action=action, session=session, **fields)
        ptr = core.DuanjuRequest(json.dumps(request).encode())
        try:
            result = json.loads(ctypes.string_at(ptr))
            if not result["ok"]:
                raise RuntimeError(result["error"])
            return result["data"]
        finally:
            core.DuanjuFree(ptr)

    def cast(command, **fields):
        return call("cast", command=command, **fields)

    call("initialize", root=directory)
    session = call("register", name="DLNA", password=secrets.token_urlsafe(16))[
        "session"
    ]
    drama = call("catalog", source="playlet", query="天光")["items"][0]
    chapters = call("detail", drama=drama)["chapters"]
    devices = cast("discover")["items"]
    assert len(devices) == 1 and devices[0]["name"] == "Playlet test"
    assert len(chapters) == 2
    for index, chapter in enumerate(chapters, 1):
        cast(
            "play",
            device=devices[0]["id"],
            drama=drama,
            chapter=chapter,
            index=index,
            quality=360,
        )
        assert cast("status")["state"] == "playing"
        assert renderer.media.startswith(f"http://{IP}:")
        if index == 1:
            header = fetch(renderer.media, partial=True)
            assert len(header) == 100 and b"ftyp" in header
        else:
            lines = fetch(renderer.media).decode().splitlines()
            parts = [s for s in lines if s and not s.startswith("#")]
            assert len(parts) == 6
            for part in parts:
                assert fetch(part).startswith(b"G")
        cast("pause")
        assert cast("status")["state"] == "paused"
        cast("seek", startMs=6000)
        assert cast("status")["positionMs"] == 6000
        cast("resume")
        assert cast("status")["state"] == "playing"
        cast("stop")
        assert renderer.state == "STOPPED"
        with socket.socket() as check:
            check.settimeout(2)
            assert (
                check.connect_ex((IP, int(renderer.media.split("/")[2].split(":")[1])))
                != 0
            )
        print(
            f"Episode {index} passed media, pause, seek, resume, stop and listener shutdown"
        )
    call("logout")


if __name__ == "__main__":
    if not __debug__ or {name for _, name in socket.if_nameindex()} != {
        "lo",
        "playletlink",
    }:
        raise SystemExit(
            "Run with assertions enabled in the isolated network from docs/release.md"
        )
    with TestServer((IP, 0), Renderer) as server, tempfile.TemporaryDirectory() as tmp:
        ssdp = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        ssdp.bind(("", 1900))
        group = socket.inet_aton("239.255.255.250") + socket.inet_aton(IP)
        ssdp.setsockopt(socket.IPPROTO_IP, socket.IP_ADD_MEMBERSHIP, group)
        threading.Thread(
            target=advertise, args=(ssdp, server.server_port), daemon=True
        ).start()
        threading.Thread(target=server.serve_forever, daemon=True).start()
        probe(tmp, server)
        server.shutdown()
