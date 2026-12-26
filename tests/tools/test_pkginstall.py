#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
"""maxpack send of a .pkg and maxpack pkginstall against a fake MaxPack for the console (its receive and install routes).

Usage: test_pkginstall.py <maxpack> <fixtures folder>
"""
import hashlib
import http.server
import json
import os
import subprocess
import sys
import threading
import urllib.parse

EXE, FX = sys.argv[1], sys.argv[2]
CODE = "482913"
failures = []


def check(name, cond, detail=""):
    print(("ok    " if cond else "FAIL  ") + name + ("" if cond else "  " + detail))
    if not cond:
        failures.append(name)


class Fake:
    def __init__(self):
        self.reset()

    def reset(self):
        self.files = {}          # name -> bytes
        self.partial = {}
        self.size = {}
        self.install_status = 200      # of POST /api/receive/install
        self.install_error = None      # (status, code) to refuse it with
        self.install_requests = []
        self.polls = 0
        self.fail_second = False
        self.stops = 0
        self.ok_sha = None
        self.finish_sha = None
        self.current = None


F = Fake()


class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def answer(self, status, obj):
        body = json.dumps(obj).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def handle_any(self, method):
        url = urllib.parse.urlparse(self.path)
        q = dict(urllib.parse.parse_qsl(url.query))
        n = int(self.headers.get("Content-Length") or 0)
        body = self.rfile.read(n) if n else b""
        if self.headers.get("X-MaxPack-Code") != CODE:
            return self.answer(401, {"error": "bad_code"})
        p = url.path
        if (method, p) == ("GET", "/api/receive/drives"):
            return self.answer(200, {"drives": [{"id": "internal", "free": 10**12, "total": 2 * 10**12, "fs": "ufs"}]})
        if (method, p) == ("POST", "/api/receive/start"):
            req = json.loads(body)
            if not req["name"].lower().endswith(".pkg"):
                return self.answer(400, {"error": "bad_name"})
            F.partial[req["name"]] = bytearray()
            F.size[req["name"]] = req["size"]
            self.name = req["name"]
            F.current = req["name"]
            return self.answer(200, {"id": "tok", "have": 0})
        if (method, p) == ("PUT", "/api/receive/data"):
            F.partial[F.current] += body
            return self.answer(200, {"have": len(F.partial[F.current])})
        if (method, p) == ("POST", "/api/receive/finish"):
            want = json.loads(body or b"{}").get("sha256")
            F.finish_sha = want
            F.ok_sha = want == hashlib.sha256(bytes(F.partial[F.current])).hexdigest()
            return self.answer(202, {})
        if (method, p) == ("GET", "/api/receive/status"):
            if F.ok_sha:
                F.files[F.current] = bytes(F.partial.pop(F.current))
            return self.answer(200, {"have": F.size[F.current], "size": F.size[F.current], "state": "done" if F.ok_sha else "failed",
                                     "verify": {"bytes": F.size[F.current], "total": F.size[F.current], "bad": []}, "error": None})
        if (method, p) == ("POST", "/api/receive/install"):
            req = json.loads(body)
            F.install_requests.append(req)
            if F.install_error:
                return self.answer(F.install_error[0], {"error": F.install_error[1], "detail": "the fake says so"})
            F.polls = 0
            return self.answer(202, self.state())
        if (method, p) == ("GET", "/api/receive/install"):
            F.polls += 1
            return self.answer(200, self.state())
        if (method, p) == ("POST", "/api/receive/install/stop"):
            F.stops += 1
            return self.answer(200, self.state())
        return self.answer(404, {"error": "not_found", "detail": "no such route"})

    def state(self):
        req = F.install_requests[-1]
        pk = []
        failed_titles = set()
        for i, it in enumerate(req["packages"]):
            if F.fail_second and i == 1:
                st, err = "failed", "the installer's error 0x80990001"
                failed_titles.add(it["title"])
            elif F.fail_second and i > 1 and it["title"] in failed_titles:
                st, err = "skipped", "an earlier package of its game did not install"
            else:
                st, err = ("done", None) if F.polls >= 1 else ("installing", None)
            pk.append({"name": it["name"], "state": st, "error": err, "done": 5, "total": 10, "copy": 50})
        return {"state": "done" if F.polls >= 1 else "running", "packages": pk}

    do_GET = do_POST = do_PUT = lambda self: self.handle_any(self.command)


server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
threading.Thread(target=server.serve_forever, daemon=True).start()
ADDR = "127.0.0.1:%d" % server.server_address[1]


def run(*args):
    env = dict(os.environ)
    env["MAXPACK_SEND_CODE"] = CODE
    p = subprocess.run([EXE, *args], capture_output=True, text=True, env=env, timeout=120)
    return p.returncode, p.stdout, p.stderr


def events(text):
    return [json.loads(l) for l in text.splitlines() if l.startswith("{")]


# ---- send: a .pkg goes like an image, with its SHA-256, and only a PS5 package goes
pkg = os.path.join(FX, "basic.pkg")
size = os.path.getsize(pkg)
if size >= 1 << 20:
    rc, out, err = run("send", pkg, ADDR, "--json")
    check("send_pkg_ok", rc == 0, out + err)
    check("send_pkg_sha256", F.ok_sha and F.finish_sha == hashlib.sha256(open(pkg, "rb").read()).hexdigest())
    check("send_pkg_arrived_whole", F.files.get("basic.pkg") == open(pkg, "rb").read())
else:
    print("skip  send_pkg (the fixture is %d bytes, under the 1 MiB an image has to be)" % size)
rc, out, err = run("send", os.path.join(FX, "ps4.pkg"), ADDR, "--json")
check("send_ps4_pkg_refused", rc != 0, out + err)
rc, out, err = run("send", os.path.join(FX, "notpkg.pkg"), ADDR, "--json")
check("send_not_a_package_refused", rc != 0, out + err)
check("send_refusals_sent_nothing", "ps4.pkg" not in F.files and "notpkg.pkg" not in F.files)

# ---- pkginstall
F.reset()
rc, out, err = run("pkginstall", ADDR, "01-g.pkg@PPSA00001", "02-u.pkg@PPSA00001", "03-d.PKG", "--json")
check("install_ok", rc == 0, out + err)
req = F.install_requests[-1] if F.install_requests else {}
check("install_request_in_order", [p["name"] for p in req.get("packages", [])] == ["01-g.pkg", "02-u.pkg", "03-d.PKG"], str(req))
check("install_request_titles", [p["title"] for p in req.get("packages", [])] == ["PPSA00001", "PPSA00001", ""], str(req))
check("install_request_drive", req.get("drive") == "internal", str(req))
evs = events(out)
check("install_progress_events", any(e.get("event") == "progress" and e.get("phase") == "installing" for e in evs), out)
res = [e for e in evs if e.get("event") == "result"]
check("install_result", len(res) == 1 and res[0]["ok"] and [p["state"] for p in res[0]["packages"]] == ["done"] * 3, out)

F.reset()
F.fail_second = True
rc, out, err = run("pkginstall", ADDR, "--drive", "usb0", "a.pkg@PPSA1", "b.pkg@PPSA1", "c.pkg@PPSA1", "d.pkg@PPSA2", "--json")
res = [e for e in events(out) if e.get("event") == "result"]
check("install_failure_exit", rc == 1 and res and not res[0]["ok"] and res[0]["error"] == "install_failed", out + err)
check("install_failure_states", res and [p["state"] for p in res[0]["packages"]] == ["done", "failed", "skipped", "done"], out)
check("install_drive_given", F.install_requests[-1]["drive"] == "usb0")

for status, code, want in [(404, "not_found", "install_unsupported"), (409, "game_running", "game_running"), (409, "busy", "busy"),
                           (404, "missing", "missing")]:
    F.reset()
    F.install_error = (status, code)
    rc, out, err = run("pkginstall", ADDR, "a.pkg", "--json")
    res = [e for e in events(out) if e.get("event") == "result"]
    check("install_refused_" + want, rc != 0 and res and res[0]["error"] == want, out + err)

rc, out, err = run("pkginstall", ADDR, "a.p5z")
check("install_takes_only_pkg", rc != 0 and ".pkg" in err, out + err)
rc, out, err = run("pkginstall", ADDR)
check("install_needs_packages", rc != 0, out + err)
rc, out, err = run("pkginstall", ADDR, "a.pkg", "--code", "12")
check("install_code_checked", rc != 0, out + err)

server.shutdown()
print("%d failed" % len(failures) if failures else "all ok")
sys.exit(1 if failures else 0)
