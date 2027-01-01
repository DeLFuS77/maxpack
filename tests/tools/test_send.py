#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
"""maxpack send against a fake MaxPack for the console (its receive routes, as docs/guide.md gives them).

Usage: test_send.py <maxpack> <fixtures folder> <temporary folder>
"""
import hashlib
import http.server
import importlib.util
import json
import os
import shutil
import socket
import subprocess
import sys
import threading
import time
import urllib.parse

EXE, FX, TMP = sys.argv[1], sys.argv[2], sys.argv[3]
CODE = "482913"
failures = []


def check(name, cond, detail=""):
    print(("ok    " if cond else "FAIL  ") + name + ("" if cond else "  " + detail))
    if not cond:
        failures.append(name)


class Console:
    """What the fake console keeps: its drives, the files it received and how it should answer."""

    def __init__(self):
        self.lock = threading.Lock()
        self.reset()

    def reset(self):
        self.receive_on = True
        self.code = CODE
        self.drives = [{"id": "internal", "free": 600 * 10**9, "total": 825 * 10**9, "fs": "ufs"},
                       {"id": "usb0", "free": 1500 * 10**9, "total": 2000 * 10**9, "fs": "exfat"}]
        self.partial = {}      # (drive, name) -> bytearray: <name>.maxpack-recv
        self.done = {}         # (drive, name) -> bytes: <name>, verified
        self.token = None
        self.key = None
        self.size = 0
        self.state = None
        self.verify_bad = None  # a list of bad items: the verify fails with them
        self.verify_polls = 0
        self.cancel_during_verify = False
        self.refuse_start = None   # (status, code) or (status, code, {more fields})
        self.refuse_resume = None  # the same, only for a start that resumes a paused receive
        self.cut_puts = 0          # PUTs cut short after half their body, with no answer
        self.forget_on_cut = False  # and the console forgets the token, as when its payload starts again
        self.offset_once = None    # the first PUT is answered 409 offset with this have
        self.slow_put = 0.0
        self.requests = []         # (method, path, the code it carried)
        self.put_offsets = []
        self.cancelled = False
        # contract v2: a receive paused (its token kept), and what the PC sees of it
        self.pause_after = None    # after this many PUTs taken the receive pauses, for pause_reason
        self.pause_reason = "idle"
        self.pause_again = 0       # it pauses again this many times after each resume (a write error that stays)
        self.pause_in_verify = None  # the verify pauses for this reason
        self.puts_taken = 0
        self.starts = 0
        self.forget_once = False   # the next PUT finds its token unknown (404), as after a restart
        self.cut_status = 0        # status requests cut with no answer, every other one
        self.status_seen = 0
        self.stuck = False         # PUT answers 200 with the same have and keeps nothing
        self.verify_stuck = False  # the verify never moves
        self.hostile = False       # strings with control characters, and a long list of what failed
        # contract v3: discard deletes a .maxpack-recv with no start
        self.discard_fails = False  # the delete fails (500 delete_failed)
        self.discarded = []        # (drive, name) of each discard asked
        self.no_discard = False    # a console of before v3: no discard route (404 no_route)
        # contract v3.1: the PC says it left; a discard while a request came in the last seconds waits for them
        self.left = 0              # leave requests taken (on a receive at work)
        self.leaves = []           # the token of each leave asked
        self.quiet_until = 0.0     # discard of a receive at work: busy with retry_after until this time
        # contract v4: an .exfat name, and its finish carries the file's SHA-256 (False: a console of 1.1.0)
        self.v4 = False
        # an .ffpkg name, taken as an .exfat one (False: a console of 1.2.0, which knows no .ffpkg)
        self.v5_ffpkg = False
        # .ffpfs and .ffpfsc names, taken as .exfat ones (False: a console of 1.3.0, which knows no PFS image)
        self.v6_pfs = False
        self.finish_bodies = []    # (name, content type, body) of each finish
        # what the console says of a receive that failed (its status' error): set, the verify fails with it, and
        # with verify_bad as what it lists (none: its check found no item wrong); verify_null, its status has no verify
        self.verify_error = None
        self.verify_null = False
        # the console hashes a second time (after a mismatch or a read retry): its verify.bytes goes back, and the
        # second pass stays below the first's mark for longer than the stall
        self.second_pass = False
        self.verify_began = 0.0
        # two sends of the same name and size share one receive: another PC's finish was taken first, the console
        # verifies that one ("" when it echoes no SHA-256: a console of 1.7.3, or a .p5z), and this PC's finish is
        # answered 409 state (or 409 sha_mismatch, with mismatch, when its SHA-256 is another); cut_finish: the
        # finish gets no answer at all
        self.other_finish = None
        self.mismatch = False
        self.cut_finish = False
        self.state_once = False    # the first finish is answered 409 state while still receiving (its writer busy)
        self.echo_sha = False      # a console that says the SHA-256 it verifies in its status
        self.status_sha = None
        # the console forgets the token at the finish (its payload started again) with the file whole and named
        # already, as done_file; a newer console says the size (and, exists_sha, the SHA-256) of what is there
        self.forget_at_finish = None
        self.exists_size = False
        self.exists_sha = False
        self.touch = None          # a file whose mtime moves on at the first PUT (the file changes while it is sent)

    def have(self):
        return len(self.partial.get(self.key, b""))


C = Console()


def ok_name(name):
    ok = name.endswith(".p5z") or (C.v4 and name.endswith(".exfat")) or (C.v5_ffpkg and name.endswith(".ffpkg")) \
        or (C.v6_pfs and name.endswith((".ffpfs", ".ffpfsc")))
    return ok and "/" not in name and "\\" not in name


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

    def refuse(self, status, code, **more):
        self.answer(status, dict({"error": code, "detail": "the fake console says " + code}, **more))

    def status_body(self, verify):
        # a console that says the SHA-256 it verifies: it verifies as the plain one does, three polls
        C.verify_polls += 1
        verify["bytes"] = min(C.size, C.verify_polls * C.size // 3)
        if C.state == "verifying" and C.verify_polls >= 3:
            C.state = "done"
            C.done[C.key] = bytes(C.partial.pop(C.key))
        return {"have": C.size if C.state == "done" else C.have(), "size": C.size, "state": C.state, "verify": verify,
                "error": None, "sha256": C.status_sha}

    def handle_any(self, method):
        url = urllib.parse.urlparse(self.path)
        q = dict(urllib.parse.parse_qsl(url.query))
        n = int(self.headers.get("Content-Length") or 0)
        with C.lock:
            C.requests.append((method, url.path, self.headers.get("X-MaxPack-Code")))
            if not C.receive_on:
                self.rfile.read(n)
                return self.refuse(403, "receive_off")
            if self.headers.get("X-MaxPack-Code") != C.code:
                self.rfile.read(n)
                return self.refuse(401, "bad_code")
            if (method, url.path) == ("GET", "/api/receive/drives"):
                if C.hostile:
                    return self.answer(200, {"drives": [{"id": "internal", "free": 1, "total": 2, "fs": "ufs\x1b[31m\x07"},
                                                        {"id": "usb\x1b]0;x\x07", "free": 1, "total": 2, "fs": "e" * 5000}]})
                return self.answer(200, {"drives": C.drives})
            if (method, url.path) == ("POST", "/api/receive/start"):
                req = json.loads(self.rfile.read(n) or b"{}")
                if C.refuse_start:
                    return self.refuse(*C.refuse_start[:2], **(C.refuse_start[2] if len(C.refuse_start) > 2 else {}))
                if C.refuse_resume and C.state == "paused":
                    more = dict(C.refuse_resume[2]) if len(C.refuse_resume) > 2 else {}
                    if more.get("have") == "here":
                        more["have"] = C.have()
                    return self.refuse(*C.refuse_resume[:2], **more)
                name, size, drive = req.get("name", ""), req.get("size", -1), req.get("drive", "")
                if drive not in [d["id"] for d in C.drives]:
                    return self.refuse(404, "no_drive")
                if not ok_name(name):
                    return self.refuse(400, "bad_name")
                if (drive, name) in C.done:
                    more = {}
                    if C.exists_size:
                        more["size"] = len(C.done[(drive, name)])
                    if C.exists_sha:
                        more["sha256"] = hashlib.sha256(C.done[(drive, name)]).hexdigest()
                    return self.refuse(409, "exists", **more)
                key = (drive, name)
                if key in C.partial and C.size != size:   # a .maxpack-recv of another size: started again
                    C.partial[key] = bytearray()
                C.partial.setdefault(key, bytearray())
                C.starts += 1
                if C.state == "paused" and C.pause_again > 0:
                    C.pause_again -= 1
                    C.pause_after = C.puts_taken + 1
                C.key, C.size, C.state = key, size, "receiving"
                C.token = "t%d" % len(C.requests)
                return self.answer(200, {"id": C.token, "have": C.have()})
            if (method, url.path) == ("POST", "/api/receive/discard"):
                req = json.loads(self.rfile.read(n) or b"{}")
                if C.no_discard:
                    return self.refuse(404, "no_route")
                name, drive = req.get("name", ""), req.get("drive") or "internal"
                C.discarded.append((drive, name))
                if drive not in [d["id"] for d in C.drives]:
                    return self.refuse(404, "no_drive")
                if not ok_name(name):
                    return self.refuse(400, "bad_name")
                key = (drive, name)
                if C.key == key and C.state == "verifying":
                    return self.refuse(409, "busy")
                if C.key == key and C.state == "receiving":
                    left = C.quiet_until - time.time()
                    if left > 0:   # a request came a moment ago: it may still be at work
                        return self.refuse(409, "busy", retry_after=max(1, int(left + 0.999)))
                    C.state = "paused"   # no request for a while: paused first, then as a paused one
                if key not in C.partial:
                    return self.answer(200, {"deleted": False})
                if C.discard_fails:
                    return self.refuse(500, "delete_failed")
                had = len(C.partial.pop(key))
                if C.key == key:   # a paused receive of it ends: its token is forgotten
                    C.token, C.state = None, None
                return self.answer(200, {"deleted": True, "bytes": had})
            if (method, url.path) == ("POST", "/api/receive/leave"):
                self.rfile.read(n)
                C.leaves.append(q.get("id"))
                if q.get("id") != C.token or C.token is None:
                    return self.refuse(404, "unknown_id")
                if C.state == "receiving":
                    C.state, C.pause_reason = "paused", "left"
                    C.left += 1
                return self.answer(200, {"have": C.have()})
            if q.get("id") != C.token or C.token is None:
                self.rfile.read(n)
                return self.refuse(404, "unknown_id")
            if (method, url.path) == ("PUT", "/api/receive/data"):
                off = int(q.get("offset", "-1"))
                C.put_offsets.append(off)
                if C.forget_once:
                    C.forget_once = False
                    self.rfile.read(n)
                    C.token = None
                    return self.refuse(404, "unknown_id")
                if C.state == "paused":
                    self.rfile.read(n)
                    return self.refuse(409, "paused", reason=C.pause_reason, have=C.have())
                if C.stuck:
                    self.rfile.read(n)
                    return self.answer(200, {"have": C.have()})
                if C.cut_puts > 0:
                    C.cut_puts -= 1
                    if C.forget_on_cut:
                        C.token = None
                    self.rfile.read(n // 2)
                    self.close_connection = True
                    self.connection.shutdown(socket.SHUT_RDWR)
                    return None
                body = self.rfile.read(n)
                if C.touch:
                    t = os.stat(C.touch).st_mtime + 100
                    os.utime(C.touch, (t, t))
                    C.touch = None
                if C.offset_once is not None:
                    have, C.offset_once = C.offset_once, None
                    del C.partial[C.key][have:]
                    return self.refuse(409, "offset", have=C.have())
                if off != C.have():
                    return self.refuse(409, "offset", have=C.have())
                if off + len(body) > C.size:
                    return self.refuse(400, "past_size")
                if C.slow_put:
                    time.sleep(C.slow_put)
                C.partial[C.key] += body
                C.puts_taken += 1
                if C.pause_after is not None and C.puts_taken >= C.pause_after:
                    C.pause_after, C.state = None, "paused"
                return self.answer(200, {"have": C.have()})
            if (method, url.path) == ("POST", "/api/receive/finish"):
                body = self.rfile.read(n)
                C.finish_bodies.append((C.key[1] if C.key else None, self.headers.get("Content-Type"), body))
                if C.state == "paused":
                    return self.refuse(409, "paused", reason=C.pause_reason, have=C.have())
                if C.have() != C.size:
                    return self.refuse(409, "not_complete")
                if C.state_once:
                    C.state_once = False
                    return self.refuse(409, "state")
                try:
                    sent = json.loads(body or b"{}").get("sha256")
                except ValueError:
                    sent = None
                if C.other_finish is not None:
                    C.state, C.verify_polls, C.verify_began = "verifying", 0, time.time()
                    C.status_sha = C.other_finish or None
                    if C.cut_finish:
                        self.close_connection = True
                        self.connection.shutdown(socket.SHUT_RDWR)
                        return None
                    if C.mismatch and C.other_finish and sent != C.other_finish:
                        return self.refuse(409, "sha_mismatch")
                    return self.refuse(409, "state", **({"sha256": C.other_finish} if C.other_finish else {}))
                if C.forget_at_finish is not None:
                    C.partial.pop(C.key, None)
                    C.done[C.key] = C.forget_at_finish
                    C.token, C.state = None, None
                    return self.refuse(404, "unknown_id")
                if C.echo_sha and isinstance(sent, str):
                    C.status_sha = sent
                if (C.v4 and C.key[1].endswith(".exfat")) or (C.v5_ffpkg and C.key[1].endswith(".ffpkg")) \
                        or (C.v6_pfs and C.key[1].endswith((".ffpfs", ".ffpfsc"))):
                    try:
                        want = json.loads(body or b"{}").get("sha256")
                    except ValueError:
                        want = None
                    if not isinstance(want, str) or len(want) != 64:
                        return self.refuse(400, "bad_sha256")
                    found = hashlib.sha256(bytes(C.partial[C.key])).hexdigest()
                    if want != found:
                        C.verify_bad = [{"path": C.key[1], "why": "sha256", "expected": want, "found": found}]
                        C.verify_error = ("the whole file's SHA-256 is not the one the PC sent (expected %s, found %s)"
                                          % (want, found))
                C.state, C.verify_polls, C.verify_began = "verifying", 0, time.time()
                self.send_response(202)
                self.send_header("Content-Length", "0")
                self.end_headers()
                return None
            if (method, url.path) == ("GET", "/api/receive/status"):
                C.status_seen += 1
                if C.cut_status > 0 and C.status_seen % 2 == 0:
                    C.cut_status -= 1
                    self.close_connection = True
                    self.connection.shutdown(socket.SHUT_RDWR)
                    return None
                verify = {"bytes": 0, "total": C.size, "bad": []}
                if C.status_sha and C.state in ("verifying", "done", "failed"):
                    return self.answer(200, self.status_body(verify))
                if C.state == "paused":
                    return self.answer(200, {"have": C.have(), "size": C.size, "state": "paused", "reason": C.pause_reason,
                                             "verify": verify})
                if C.state == "verifying" and C.pause_in_verify:
                    C.state, C.pause_reason, C.pause_in_verify = "paused", C.pause_in_verify, None
                    return self.answer(200, {"have": C.have(), "size": C.size, "state": "paused", "reason": C.pause_reason,
                                             "verify": verify})
                if C.state == "verifying" and C.second_pass:
                    t = time.time() - C.verify_began
                    if t < 1.2:     # the first pass, up to 90 % (seen by two polls at least)
                        verify["bytes"] = C.size * 9 // 10
                    elif t < 5.2:   # the second, from 0, never past 80 % in the 4 s it takes
                        verify["bytes"] = int(C.size * 0.8 * (t - 1.2) / 4)
                    else:
                        C.state = "done"
                        C.done[C.key] = bytes(C.partial.pop(C.key))
                        verify["bytes"] = C.size
                    return self.answer(200, {"have": C.size if C.state == "done" else C.have(), "size": C.size,
                                             "state": C.state, "verify": verify, "error": None})
                if C.state == "verifying" and C.verify_stuck:
                    return self.answer(200, {"have": C.have(), "size": C.size, "state": "verifying", "verify": verify})
                if C.state == "verifying":
                    C.verify_polls += 1
                    verify["bytes"] = min(C.size, C.verify_polls * C.size // 3)
                    if C.cancel_during_verify:
                        C.state = "cancelled"
                        del C.partial[C.key]
                    elif C.verify_polls >= 3 and (C.verify_bad or C.verify_error):
                        C.state = "failed"
                    elif C.verify_polls >= 3:
                        C.state = "done"
                        C.done[C.key] = bytes(C.partial.pop(C.key))
                if C.state == "failed":
                    bad = C.verify_bad or []
                    verify = None if C.verify_null else {"bytes": C.size, "total": C.size, "nbad": len(bad), "bad": bad}
                if C.state == "done":
                    verify["bytes"] = C.size
                return self.answer(200, {"have": C.size if C.state == "done" else C.have(), "size": C.size,
                                         "state": C.state, "verify": verify,
                                         "error": C.verify_error if C.state == "failed" else None})
            if (method, url.path) == ("POST", "/api/receive/cancel"):
                self.rfile.read(n)
                C.partial.pop(C.key, None)
                C.state, C.cancelled = "cancelled", True
                return self.answer(200, {"ok": True})
            self.rfile.read(n)
            return self.refuse(404, "no_route")

    def do_GET(self):
        self.handle_any("GET")

    def do_POST(self):
        self.handle_any("POST")

    def do_PUT(self):
        self.handle_any("PUT")


server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
threading.Thread(target=server.serve_forever, daemon=True).start()
ADDR = "127.0.0.1:%d" % server.server_address[1]


def run(*args, env=None, stdin=None):
    e = dict(os.environ)
    e.pop("MAXPACK_SEND_CODE", None)
    e.update(env or {})
    p = subprocess.run([EXE, *args], stdout=subprocess.PIPE, stderr=subprocess.PIPE, env=e,
                       input=stdin, timeout=120)
    return p.returncode, p.stdout.decode("utf-8", "replace"), p.stderr.decode("utf-8", "replace")


def events(text):
    out = []
    for line in text.splitlines():
        if line.strip():
            try:
                out.append(json.loads(line))
            except ValueError:
                out.append({"event": "not_json", "line": line})
    return out


def result(evs):
    return evs[-1] if evs and evs[-1].get("event") == "result" else {}


def no_code_shown(*texts):
    return all(CODE not in t for t in texts)


# a .p5z to send
os.makedirs(TMP, exist_ok=True)
P5Z = os.path.join(TMP, "Test Game [PPSA10001].p5z")
NAME = os.path.basename(P5Z)
if os.path.exists(P5Z):
    os.remove(P5Z)
rc, _, err = run("pack", os.path.join(FX, "basic.exfat"), "--p5z", "-o", P5Z, "--threads", "2")
check("pack", rc == 0, err[-300:])
DATA = open(P5Z, "rb").read()
SIZE = len(DATA)
check("p5z_is_several_chunks", SIZE > 4 * 65536, str(SIZE))
SMALL = ["--chunk", "65536", "--retry-wait", "20"]

# ---- the drives ----------------------------------------------------------------------------------
C.reset()
rc, so, err = run("send", "--drives", ADDR, "--code", CODE, "--json")
d = json.loads(so or "{}")
check("drives_json", rc == 0 and [x["id"] for x in d.get("drives", [])] == ["internal", "usb0"]
      and d["drives"][1]["free"] == 1500 * 10**9 and d["drives"][1]["total"] == 2000 * 10**9
      and d["drives"][1]["fs"] == "exfat", so + err)
rc, so, err = run("send", "--drives", ADDR, "--code", CODE)
check("drives_text", rc == 0 and "internal" in so and "usb0" in so and "1500.00 GB free of 2000.00 GB" in so
      and no_code_shown(so, err), so + err)
check("drives_carry_the_code", all(r[2] == CODE for r in C.requests), str(C.requests))

# ---- a whole send --------------------------------------------------------------------------------
# maxpack send tells its progress at most every 100 ms (and at the end): the console takes each PUT in no
# less than 40 ms here, so the 32 PUTs of 64 KiB last more than 1.2 s and more than four lines must come,
# however fast the machine is
C.reset()
C.slow_put = 0.04
rc, so, err = run("send", P5Z, ADDR, "--code", CODE, "--drive", "usb0", "--json", *SMALL)
evs = events(so)
res = result(evs)
sending = [e for e in evs if e.get("event") == "progress" and e.get("phase") == "sending"]
verifying = [e for e in evs if e.get("event") == "progress" and e.get("phase") == "verifying"]
check("send_done", rc == 0 and res.get("ok") is True and C.done.get(("usb0", NAME)) == DATA and not C.partial,
      "rc=%d %s %s" % (rc, so[-400:], err[-400:]))
check("send_result_fields", res.get("name") == NAME and res.get("drive") == "usb0" and res.get("size") == SIZE
      and res.get("resumed_from") == 0 and res.get("sent") == SIZE and res.get("retries") == 0, str(res))
check("send_progress", len(sending) >= 4 and sending[0]["done"] < SIZE and sending[-1]["done"] == SIZE and sending[-1]["total"] == SIZE
      and all(a["done"] <= b["done"] for a, b in zip(sending, sending[1:]))
      and all("rate" in e and "eta" in e for e in sending), str(sending[-3:]))
check("send_console_verify_progress", len(verifying) >= 1 and all(e["total"] == SIZE for e in verifying),
      str(verifying))
check("send_started_event", any(e.get("event") == "started" and e.get("drive") == "usb0" and e.get("have") == 0
                                for e in evs), so[:400])
check("send_lines_are_json", all(e.get("event") != "not_json" for e in evs), so[-400:])
check("send_carries_the_code", C.requests and all(r[2] == CODE for r in C.requests), str(C.requests[:3]))
check("send_never_shows_the_code", no_code_shown(so, err), so[-200:] + err[-200:])
check("send_offsets_in_order", C.put_offsets == list(range(0, SIZE, 65536)), str(C.put_offsets[:6]))
# text: the time left and the speed, and what it ended with
C.reset()
rc, so, err = run("send", P5Z, ADDR, "--code", CODE, *SMALL)
check("send_text_default_drive", rc == 0 and C.done.get(("internal", NAME)) == DATA, so + err[-400:])
check("send_text_says", "MB/s" in err and "left" in err and "Sent and verified" in so, so + err[-400:])
# the code from the environment, out of the command line
C.reset()
rc, so, err = run("send", P5Z, ADDR, *SMALL, env={"MAXPACK_SEND_CODE": CODE})
check("send_code_from_env", rc == 0 and C.done.get(("internal", NAME)) == DATA, err[-300:])

# ---- going on where it was -----------------------------------------------------------------------
C.reset()
C.partial[("internal", NAME)] = bytearray(DATA[:100000])
C.size = SIZE
rc, so, err = run("send", P5Z, ADDR, "--code", CODE, "--json", *SMALL)
res = result(events(so))
check("send_resumes", rc == 0 and C.put_offsets[:1] == [100000] and res.get("resumed_from") == 100000
      and res.get("sent") == SIZE - 100000 and C.done.get(("internal", NAME)) == DATA, str(C.put_offsets[:3]) + err[-300:])
# a connection cut in the middle of a PUT: it asks where the console is and goes on from there
C.reset()
C.cut_puts = 2
rc, so, err = run("send", P5Z, ADDR, "--code", CODE, "--json", *SMALL)
evs = events(so)
res = result(evs)
retries = [e for e in evs if e.get("event") == "retry"]
check("send_after_a_cut", rc == 0 and C.done.get(("internal", NAME)) == DATA and res.get("retries") == 2
      and len(retries) == 2 and retries[0].get("have") == 0 and retries[0].get("attempt") == 1, so[-500:] + err[-300:])
# the console started again meanwhile and no longer knows the receive: started again, from what it has
C.reset()
C.cut_puts = 1
C.forget_on_cut = True
C.partial[("internal", NAME)] = bytearray(DATA[:2 * 65536])
C.size = SIZE
rc, so, err = run("send", P5Z, ADDR, "--code", CODE, *SMALL)
starts = [r for r in C.requests if r[1] == "/api/receive/start"]
check("send_after_a_restart", rc == 0 and len(starts) == 2 and C.done.get(("internal", NAME)) == DATA
      and C.put_offsets[:2] == [2 * 65536, 2 * 65536], str(C.put_offsets[:3]) + err[-300:])
# the console says it has other bytes than the PC thought (409 offset): from what it has
C.reset()
C.partial[("internal", NAME)] = bytearray(DATA[:3 * 65536])
C.size = SIZE
C.offset_once = 65536
rc, so, err = run("send", P5Z, ADDR, "--code", CODE, *SMALL)
check("send_offset_409", rc == 0 and C.put_offsets[:3] == [3 * 65536, 65536, 2 * 65536]
      and C.done.get(("internal", NAME)) == DATA, str(C.put_offsets[:4]) + err[-300:])

# ---- what the console refuses: a message and an exit code each ---------------------------------
def refused(name, code, exit_code, setup, *extra, words=""):
    C.reset()
    setup()
    rc, so, err = run("send", P5Z, ADDR, "--code", CODE, "--json", *SMALL, *extra)
    res = result(events(so))
    check("refused_" + name, rc == exit_code and res.get("ok") is False and res.get("error") == code
          and words in err and no_code_shown(so, err), "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
    return res


refused("receive_off", "receive_off", 4, lambda: setattr(C, "receive_on", False), words="Receive games from the PC")
refused("bad_code", "bad_code", 5, lambda: setattr(C, "code", "111111"), words="pairing code")
refused("locked", "locked", 6, lambda: setattr(C, "refuse_start", (429, "locked")), words="wrong codes")
refused("exists", "exists", 7, lambda: C.done.update({("internal", NAME): DATA}), words="already")
refused("busy", "busy", 8, lambda: setattr(C, "refuse_start", (409, "busy")), words="busy")
refused("no_space", "no_space", 9, lambda: setattr(C, "refuse_start", (507, "no_space")), words="space")
refused("fat32", "fat32", 10, lambda: setattr(C, "refuse_start", (400, "fat32")), words="FAT32")
refused("bad_name_console", "bad_name", 11, lambda: setattr(C, "refuse_start", (400, "bad_name")), words="name")
refused("no_drive", "no_drive", 12, lambda: None, "--drive", "usb9", words="usb9")
check("no_drive_never_starts", not any(r[1] == "/api/receive/start" for r in C.requests), str(C.requests))
bad = [{"kind": "volume", "volume": 0, "path": "ampr_zstd-000.pak", "why": "sha256",
        "expected": "aa" * 32, "found": "bb" * 32}]
res = refused("verify_failed", "verify_failed", 13, lambda: setattr(C, "verify_bad", bad), words="ampr_zstd-000.pak")
check("verify_failed_lists", res.get("bad") == [{"path": "ampr_zstd-000.pak", "volume": 0, "why": "sha256",
                                                 "expected": "aa" * 32, "found": "bb" * 32}], str(res))
check("verify_failed_keeps_it", C.partial.get(("internal", NAME)) == bytearray(DATA) and not C.done)
refused("console_cancelled", "console_cancelled", 14, lambda: setattr(C, "cancel_during_verify", True),
        words="cancelled on the console")
# a name the console would not take: said before anything is sent
odd = os.path.join(TMP, "renamed.bin")
shutil.copyfile(P5Z, odd)
C.reset()
rc, so, err = run("send", odd, ADDR, "--code", CODE, "--json", *SMALL)
check("bad_name_here", rc == 11 and result(events(so)).get("error") == "bad_name" and not C.requests, err[-300:])
# not a .p5z
junk = os.path.join(TMP, "junk.p5z")
open(junk, "wb").write(b"not a p5z" * 100)
C.reset()
rc, so, err = run("send", junk, ADDR, "--code", CODE, "--json", *SMALL)
check("not_a_p5z", rc == 1 and result(events(so)).get("error") == "invalid" and not C.requests, err[-300:])
# nobody there
lone = socket.socket()
lone.bind(("127.0.0.1", 0))
free_port = lone.getsockname()[1]
lone.close()
t0 = time.time()
rc, so, err = run("send", P5Z, "127.0.0.1:%d" % free_port, "--code", CODE, "--json", "--retries", "2",
                  "--retry-wait", "20")
check("unreachable", rc == 3 and result(events(so)).get("error") == "unreachable" and time.time() - t0 < 30,
      "rc=%d %s %s" % (rc, so[-300:], err[-300:]))

# ---- cancelled here: the console deletes what it got --------------------------------------------
C.reset()
C.slow_put = 0.2
err_file = open(os.path.join(TMP, "cancel.err"), "w+b")
p = subprocess.Popen([EXE, "send", P5Z, ADDR, "--code", CODE, "--json", "--control", "stdin", "--delete-on-cancel", *SMALL],
                     stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=err_file)
lines = []
reader = threading.Thread(target=lambda: lines.extend(iter(p.stdout.readline, b"")), daemon=True)
reader.start()
deadline = time.time() + 30
while time.time() < deadline and not any(b'"sending"' in l for l in lines) and p.poll() is None:
    time.sleep(0.05)
try:
    p.stdin.write(b"cancel\n")
    p.stdin.flush()
except OSError:
    pass
try:
    p.wait(timeout=60)
except subprocess.TimeoutExpired:
    p.kill()
    p.wait()
reader.join(timeout=10)
err_file.seek(0)
err = err_file.read().decode("utf-8", "replace")
err_file.close()
rest = b"".join(lines).decode("utf-8", "replace")
res = result(events(rest))
check("cancelled_here", p.returncode == 130 and res.get("error") == "cancelled" and C.cancelled
      and ("internal", NAME) not in C.partial and not C.done, "rc=%s %s %s" % (p.returncode, rest[-300:], err[-300:]))

# ---- contract v2: paused receives, 404, stop and keep, timeouts, a hostile console ---------------
# paused while idle: the PC starts it again and goes on from what the console has
C.reset()
C.pause_after = 3
rc, so, err = run("send", P5Z, ADDR, "--code", CODE, *SMALL)
check("v2_paused_idle_resumes", rc == 0 and C.done.get(("internal", NAME)) == DATA and C.starts == 2, "rc=%d starts=%d %s" % (rc, C.starts, err[-300:]))
# v3.1: a receive paused because a PC said it left is taken as idle: started again
C.reset()
C.pause_after, C.pause_reason = 3, "left"
rc, so, err = run("send", P5Z, ADDR, "--code", CODE, *SMALL)
check("v31_paused_left_resumes", rc == 0 and C.done.get(("internal", NAME)) == DATA and C.starts == 2, "rc=%d starts=%d %s" % (rc, C.starts, err[-300:]))
# a write error that stays: counted against the tries, then said
C.reset()
C.pause_after, C.pause_reason, C.pause_again = 2, "write_error", 50
rc, so, err = run("send", P5Z, ADDR, "--code", CODE, "--json", "--retries", "3", *SMALL)
res = result(events(so))
check("v2_write_error_gives_up", rc == 17 and res.get("error") == "write_error" and 3 <= C.starts <= 6 and not C.cancelled,
      "rc=%d starts=%d %s %s" % (rc, C.starts, so[-200:], err[-300:]))
# stopped on the console: the PC stops, keeps what arrived and never starts it again
C.reset()
C.pause_after, C.pause_reason = 3, "stopped"
rc, so, err = run("send", P5Z, ADDR, "--code", CODE, "--json", *SMALL)
res = result(events(so))
check("v2_stopped_on_the_console", rc == 15 and res.get("error") == "console_stopped" and C.starts == 1 and not C.cancelled
      and len(C.partial.get(("internal", NAME), b"")) == 3 * 65536 and "stopped on the console" in err, "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
C.reset()
C.pause_in_verify = "stopped"
rc, so, err = run("send", P5Z, ADDR, "--code", CODE, *SMALL)
check("v2_stopped_during_verify", rc == 15 and C.starts == 1 and not C.done, "rc=%d starts=%d %s" % (rc, C.starts, err[-300:]))
C.reset()
C.pause_in_verify = "idle"
rc, so, err = run("send", P5Z, ADDR, "--code", CODE, *SMALL)
check("v2_paused_in_verify_resumes", rc == 0 and C.starts == 2 and C.done.get(("internal", NAME)) == DATA, "rc=%d starts=%d %s" % (rc, C.starts, err[-300:]))
# a token the console no longer knows on a PUT (it started again): started again, from what it has
C.reset()
C.partial[("internal", NAME)] = bytearray(DATA[:65536])
C.size = SIZE
C.forget_once = True
rc, so, err = run("send", P5Z, ADDR, "--code", CODE, *SMALL)
check("v2_404_on_put_starts_again", rc == 0 and C.starts == 2 and C.done.get(("internal", NAME)) == DATA, "rc=%d %s" % (rc, err[-300:]))
# any answer resets the tries: more broken connections than --retries, never two in a row, still arrives
C.reset()
C.cut_status = 6
C.verify_bad = None
rc, so, err = run("send", P5Z, ADDR, "--code", CODE, "--retries", "2", *SMALL)
check("v2_answers_reset_the_tries", rc == 0 and C.done.get(("internal", NAME)) == DATA, "rc=%d %s" % (rc, err[-300:]))
# a console that answers without taking anything: said, not a loop
C.reset()
C.stuck = True
t0 = time.time()
rc, so, err = run("send", P5Z, ADDR, "--code", CODE, "--json", *SMALL)
check("v2_no_progress_is_an_error", rc == 1 and result(events(so)).get("error") == "console_error" and time.time() - t0 < 30, "rc=%d %s" % (rc, err[-300:]))
# every end after the receive began that is not a whole send tells the console the PC left (v3.1), once
check("v31_an_error_says_it_left", C.leaves == [C.token], str(C.leaves))
# a receive that does not move for --stall seconds: stopped, kept
C.reset()
C.verify_stuck = True
t0 = time.time()
rc, so, err = run("send", P5Z, ADDR, "--code", CODE, "--json", "--stall", "2", *SMALL)
check("v2_stalled", rc == 16 and result(events(so)).get("error") == "stalled" and result(events(so)).get("slept") is False
      and "nothing moved" in err and not C.cancelled and time.time() - t0 < 30,
      "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
check("v31_a_stall_says_it_left", len(C.leaves) == 1, str(C.leaves))
# the console's verify goes back (it hashes a second time) and the second pass outlasts the stall below the first
# pass's mark: it moves all the while, so it is no stall
C.reset()
C.second_pass = True
rc, so, err = run("send", P5Z, ADDR, "--code", CODE, "--json", "--stall", "2", *SMALL)
check("verify_second_pass_is_no_stall", rc == 0 and C.done.get(("internal", NAME)) == DATA,
      "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
# the .p5z cannot be read here any more halfway (a USB disk pulled out): the console is told the PC left
C.reset()
C.slow_put = 0.2
cut = os.path.join(TMP, "Cut Game [PPSA10003].p5z")
shutil.copyfile(P5Z, cut)
err_file = open(os.path.join(TMP, "cut.err"), "w+b")
proc = subprocess.Popen([EXE, "send", cut, ADDR, "--code", CODE, "--json", *SMALL], stdin=subprocess.DEVNULL,
                        stdout=subprocess.PIPE, stderr=err_file)
got = []
reader = threading.Thread(target=lambda: got.extend(iter(proc.stdout.readline, b"")), daemon=True)
reader.start()
deadline = time.time() + 30
while time.time() < deadline and not any(b'"sending"' in line for line in got) and proc.poll() is None:
    time.sleep(0.02)
with open(cut, "r+b") as f:
    f.truncate(SIZE // 3)
try:
    proc.wait(timeout=60)
except subprocess.TimeoutExpired:
    proc.kill()
    proc.wait()
reader.join(timeout=10)
err_file.close()
res = result(events(b"".join(got).decode("utf-8", "replace")))
check("v31_unreadable_here_says_it_left", proc.returncode == 1 and res.get("error") == "io" and len(C.leaves) == 1,
      "rc=%s %s %s" % (proc.returncode, res, C.leaves))
# the PC slept while it sent: its clock jumped past the stall between two looks. Said so, not that nothing moved
# on the console (the process stopped for 5 s stands for the sleep: from inside it, the clock jumps the same)


def hold_process(proc, on):
    if os.name == "nt":
        import ctypes
        call = ctypes.windll.ntdll.NtSuspendProcess if on else ctypes.windll.ntdll.NtResumeProcess
        call(ctypes.c_void_p(int(proc._handle)))
    else:
        import signal
        os.kill(proc.pid, signal.SIGSTOP if on else signal.SIGCONT)


C.reset()
C.verify_stuck = True
err_file = open(os.path.join(TMP, "slept.err"), "w+b")
proc = subprocess.Popen([EXE, "send", P5Z, ADDR, "--code", CODE, "--json", "--stall", "3", *SMALL],
                        stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=err_file)
got = []
reader = threading.Thread(target=lambda: got.extend(iter(proc.stdout.readline, b"")), daemon=True)
reader.start()
deadline = time.time() + 30
while time.time() < deadline and not any(b'"verifying"' in line for line in got) and proc.poll() is None:
    time.sleep(0.02)
held = proc.poll() is None
if held:
    hold_process(proc, True)
    time.sleep(5)
    hold_process(proc, False)
try:
    proc.wait(timeout=60)
except subprocess.TimeoutExpired:
    proc.kill()
    proc.wait()
reader.join(timeout=10)
err_file.seek(0)
err = err_file.read().decode("utf-8", "replace")
err_file.close()
res = result(events(b"".join(got).decode("utf-8", "replace")))
check("pc_slept", held and proc.returncode == 16 and res.get("error") == "stalled" and res.get("slept") is True and res.get("kept") is True
      and "slept" in err and "nothing moved" not in err, "rc=%s %s %s" % (proc.returncode, res, err[-300:]))
# a console never reached: "no answer" after 2 tries, the connect waiting 5 s at most
t0 = time.time()
rc, so, err = run("send", P5Z, "10.255.255.1:9", "--code", CODE, "--json")
check("v2_never_reached_is_quick", rc == 3 and result(events(so)).get("error") == "unreachable" and time.time() - t0 < 25,
      "rc=%d %.1f s %s" % (rc, time.time() - t0, err[-300:]))
# what the console says is printed without its control characters, and its list of what failed is capped
C.reset()
C.hostile = True
rc, so, err = run("send", "--drives", ADDR, "--code", CODE)
d_rc, d_so, d_err = run("send", "--drives", ADDR, "--code", CODE, "--json")
d = json.loads(d_so or "{}")
check("v2_hostile_drives_cleaned", rc == 0 and "\x1b" not in so + err and "\x07" not in so + err and "\x1b" not in d_so
      and all(len(x["fs"]) <= 1024 for x in d.get("drives", [])), repr(so[:300]))
C.reset()
C.verify_bad = [{"path": "ampr_zstd-%03d.pak\x1b[2J" % i, "why": "sha256\x07", "expected": "aa" * 32, "found": "bb" * 32} for i in range(100)]
rc, so, err = run("send", P5Z, ADDR, "--code", CODE, "--json", *SMALL)
res = result(events(so))
check("v2_hostile_bad_capped", rc == 13 and len(res.get("bad", [])) == 64 and "\x1b" not in err and "\x07" not in err
      and all("\x1b" not in b["path"] for b in res.get("bad", [])), "rc=%d %d %r" % (rc, len(res.get("bad", [])), err[-200:]))

# ---- stop and keep, and deleting what arrived ---------------------------------------------------
def send_and_stop(extra, close_only=False):
    """Starts a send that the console takes slowly, stops it after its first progress line (the line "cancel", or
    its input closed as when the window goes away) and gives its exit code and its JSON lines."""
    C.reset()
    C.slow_put = 0.2
    err_file = open(os.path.join(TMP, "stop.err"), "w+b")
    proc = subprocess.Popen([EXE, "send", P5Z, ADDR, "--code", CODE, "--json", "--control", "stdin", *SMALL, *extra],
                            stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=err_file)
    got = []
    reader = threading.Thread(target=lambda: got.extend(iter(proc.stdout.readline, b"")), daemon=True)
    reader.start()
    deadline = time.time() + 30
    while time.time() < deadline and not any(b'"sending"' in line for line in got) and proc.poll() is None:
        time.sleep(0.05)
    try:
        if not close_only:
            proc.stdin.write(b"cancel\n")
            proc.stdin.flush()
        proc.stdin.close()
    except OSError:
        pass
    try:
        proc.wait(timeout=60)
    except subprocess.TimeoutExpired:
        proc.kill()
        proc.wait()
    reader.join(timeout=10)
    err_file.close()
    return proc.returncode, result(events(b"".join(got).decode("utf-8", "replace")))


rc, res = send_and_stop([])
check("v31_stop_says_it_left", C.left == 1 and len(C.leaves) == 1, "left=%d %s" % (C.left, C.leaves))
check("stop_keeps_by_default", rc == 130 and res.get("error") == "cancelled" and res.get("kept") is True and not C.cancelled
      and 0 < len(C.partial.get(("internal", NAME), b"")) < SIZE, "rc=%s %s" % (rc, res))
rc, res = send_and_stop(["--delete-on-cancel"])
check("delete_on_cancel", rc == 130 and res.get("kept") is False and C.cancelled and ("internal", NAME) not in C.partial, "rc=%s %s" % (rc, res))
check("v31_delete_on_cancel_does_not_leave", not C.leaves, str(C.leaves))
rc, res = send_and_stop(["--delete-on-cancel"], close_only=True)
check("v31_closed_input_says_it_left", C.left == 1, "left=%d" % C.left)
check("closed_input_keeps_even_with_delete_on_cancel", rc == 130 and res.get("kept") is True and not C.cancelled
      and ("internal", NAME) in C.partial, "rc=%s %s" % (rc, res))
# stopped before the console ever answered: nothing arrived, so nothing is "kept"
proc = subprocess.Popen([EXE, "send", P5Z, "10.255.255.1:9", "--code", CODE, "--json", "--control", "stdin"],
                        stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
out, _ = proc.communicate(b"cancel\n", timeout=60)
res = result(events(out.decode("utf-8", "replace")))
check("stopped_before_anything_arrived", proc.returncode == 130 and res.get("kept") is False, "rc=%s %s" % (proc.returncode, res))
# Delete what arrived on the console (contract v3): one request of its own, never a start, so a full drive does
# not refuse it
C.reset()
C.partial[("internal", NAME)] = bytearray(DATA[:5 * 65536])
C.size = SIZE
C.drives[0]["free"] = 0
rc, so, err = run("send", "--discard", P5Z, ADDR, "--code", CODE, "--json")
d = json.loads(so or "{}")
check("discard_deletes_what_arrived", rc == 0 and ("internal", NAME) not in C.partial and d.get("ok") is True
      and d.get("deleted") is True and d.get("had") == 5 * 65536 and C.discarded == [("internal", NAME)], "rc=%d %s %s" % (rc, so, err[-300:]))
check("discard_never_starts", not any(r[1] in ("/api/receive/start", "/api/receive/cancel") for r in C.requests), str(C.requests))
C.reset()
C.partial[("usb0", NAME)] = bytearray(DATA[:65536])
rc, so, err = run("send", "--discard", P5Z, ADDR, "--code", CODE, "--drive", "usb0")
check("discard_text_says_what_went", rc == 0 and "Deleted" in so and ("usb0", NAME) not in C.partial, "rc=%d %s %s" % (rc, so, err[-300:]))
# nothing of it there: said so, not "deleted"
C.reset()
rc, so, err = run("send", "--discard", P5Z, ADDR, "--code", CODE)
check("discard_nothing_there", rc == 0 and "nothing of it is on the console" in so.lower() and "Deleted" not in so, "rc=%d %s %s" % (rc, so, err[-300:]))
rc, so, err = run("send", "--discard", P5Z, ADDR, "--code", CODE, "--json")
d = json.loads(so or "{}")
check("discard_nothing_there_json", rc == 0 and d.get("ok") is True and d.get("deleted") is False and d.get("had") == 0, "rc=%d %s" % (rc, so))
# the .p5z whole on the console is never what a discard deletes
C.reset()
C.done[("internal", NAME)] = DATA
rc, so, err = run("send", "--discard", P5Z, ADDR, "--code", CODE)
check("discard_of_one_there_whole", rc == 0 and ("internal", NAME) in C.done and "nothing of it is on the console" in so.lower(), "rc=%d %s %s" % (rc, so, err[-300:]))
# a receive of it at work: refused (busy); a paused one is ended
C.reset()
C.partial[("internal", NAME)] = bytearray(DATA[:65536])
C.key, C.size, C.state, C.token = ("internal", NAME), SIZE, "verifying", "t1"
t0 = time.time()
rc, so, err = run("send", "--discard", P5Z, ADDR, "--code", CODE, "--json")
check("discard_while_verifying_is_busy_at_once", rc == 8 and json.loads(so or "{}").get("error") == "busy" and ("internal", NAME) in C.partial
      and time.time() - t0 < 10, "rc=%d %s %s" % (rc, so, err[-300:]))
# v3.1: a receive that got a request a moment ago (a PC that could not say it left): the console says when to try
# again, and the PC waits and tries again, saying the console is letting go of it
C.reset()
C.partial[("internal", NAME)] = bytearray(DATA[:65536])
C.key, C.size, C.state, C.token = ("internal", NAME), SIZE, "receiving", "t1"
C.quiet_until = time.time() + 2.5
rc, so, err = run("send", "--discard", P5Z, ADDR, "--code", CODE)
check("v31_discard_waits_for_the_console", rc == 0 and ("internal", NAME) not in C.partial and len(C.discarded) >= 2
      and "letting go" in err, "rc=%d %d %s %s" % (rc, len(C.discarded), so, err[-300:]))
C.reset()
C.partial[("internal", NAME)] = bytearray(DATA[:65536])
C.key, C.size, C.state, C.token = ("internal", NAME), SIZE, "receiving", "t1"
C.quiet_until = time.time() + 1.5
rc, so, err = run("send", "--discard", P5Z, ADDR, "--code", CODE, "--json")
lines = [json.loads(l) for l in so.splitlines() if l.strip()]
check("v31_discard_waits_json", rc == 0 and any(l.get("event") == "waiting" and l.get("seconds", 0) >= 1 for l in lines)
      and lines[-1].get("ok") is True and lines[-1].get("deleted") is True, "rc=%d %s" % (rc, so))
C.state = "paused"
rc, so, err = run("send", "--discard", P5Z, ADDR, "--code", CODE)
check("discard_ends_a_paused_receive", rc == 0 and ("internal", NAME) not in C.partial and C.token is None, "rc=%d %s" % (rc, err[-300:]))
# the console could not delete it: said, with what it said
C.reset()
C.partial[("internal", NAME)] = bytearray(DATA[:65536])
C.discard_fails = True
rc, so, err = run("send", "--discard", P5Z, ADDR, "--code", CODE, "--json")
d = json.loads(so or "{}")
check("discard_delete_failed", rc == 18 and d.get("error") == "delete_failed" and "could not delete" in err
      and d.get("detail") == "the fake console says delete_failed", "rc=%d %s %s" % (rc, so, err[-300:]))
# a console of before v3, with no discard route: said so, with a code of its own
C.reset()
C.no_discard = True
rc, so, err = run("send", "--discard", P5Z, ADDR, "--code", CODE, "--json")
check("discard_unsupported", rc == 1 and json.loads(so or "{}").get("error") == "discard_unsupported" and "update" in err.lower(),
      "rc=%d %s %s" % (rc, so, err[-300:]))
# only the name goes: what the PC has of it need not be there any more
gone = os.path.join(TMP, "Gone Game [PPSA10002].p5z")
C.reset()
C.partial[("internal", os.path.basename(gone))] = bytearray(b"x" * 1000)
rc, so, err = run("send", "--discard", gone, ADDR, "--code", CODE)
check("discard_by_name", rc == 0 and not C.partial, "rc=%d %s %s" % (rc, so, err[-300:]))

# ---- a drive that has no room: what arrived of it before is said, to be deleted (contract v3) ----
res = refused("no_space_with_what_arrived", "no_space", 9,
              lambda: setattr(C, "refuse_start", (507, "no_space", {"have": 3 * 65536, "need": 5 * 10**9})), words="arrived")
check("no_space_keeps_what_arrived", res.get("kept") is True and res.get("have") == 3 * 65536, str(res))
res = refused("no_space_nothing_arrived", "no_space", 9, lambda: setattr(C, "refuse_start", (507, "no_space", {"have": 0, "need": 10})))
check("no_space_nothing_kept", res.get("kept") is False and res.get("have") == 0, str(res))
# an earlier copy, bigger than this .p5z (the game made smaller since), takes the room: said, and kept to delete
res = refused("no_space_earlier_copy", "no_space", 9,
              lambda: setattr(C, "refuse_start", (507, "no_space", {"have": SIZE * 3, "need": 10})), words="earlier copy")
check("no_space_earlier_copy_kept", res.get("kept") is True and res.get("have") == SIZE * 3, str(res))
# a write error (the drive filled up), and its resume refused for space: what arrived stays, and is said


def full_on_resume():
    C.pause_after, C.pause_reason = 2, "write_error"
    C.refuse_resume = (507, "no_space", {"have": "here", "need": 10**6})


res = refused("no_space_on_resume", "no_space", 9, full_on_resume, words="arrived")
check("no_space_on_resume_keeps", res.get("kept") is True and res.get("have") == 2 * 65536 and C.starts == 1, str(res))

# ---- an .exfat (contract v4): finish carries the SHA-256 of the whole file ------------------------
EXF = os.path.join(TMP, "Test Game [PPSA10002].exfat")
EXNAME = os.path.basename(EXF)
if os.path.exists(EXF):
    os.remove(EXF)
rc, _, err = run("pack", os.path.join(FX, "basic.exfat"), "--exfat", "-o", EXF, "--threads", "2")
check("pack_exfat", rc == 0, err[-300:])
IMG = open(EXF, "rb").read()
ISIZE = len(IMG)
IHASH = hashlib.sha256(IMG).hexdigest()
MIB = 1048576
BIG = ["--chunk", str(MIB), "--retry-wait", "20"]
check("image_is_several_chunks", ISIZE > 8 * MIB, str(ISIZE))


def hashes():
    return [json.loads(b[2])["sha256"] for b in C.finish_bodies]


C.reset()
C.v4 = True
rc, so, err = run("send", EXF, ADDR, "--code", CODE, "--json", *BIG)
res = result(events(so))
check("send_exfat_whole", rc == 0 and res.get("ok") is True and C.done.get(("internal", EXNAME)) == IMG
      and [b[2] for b in C.finish_bodies] == [b'{"sha256":"%s"}' % IHASH.encode()]
      and C.finish_bodies[0][1] == "application/json", "rc=%d %s %s %s" % (rc, so[-300:], err[-300:], C.finish_bodies))
check("send_exfat_whole_no_hashing_event", not any(e.get("phase") == "hashing" for e in events(so)), so[:300])

C.reset()
C.v4 = True
C.partial[("internal", EXNAME)] = bytearray(IMG[:3 * MIB])
C.size = ISIZE
rc, so, err = run("send", EXF, ADDR, "--code", CODE, "--json", *BIG)
evs = events(so)
check("send_exfat_resume", rc == 0 and C.put_offsets[:1] == [3 * MIB] and C.done.get(("internal", EXNAME)) == IMG
      and hashes() == [IHASH]
      and any(e.get("event") == "progress" and e.get("phase") == "hashing" for e in evs),
      "rc=%d %s %s %s" % (rc, C.put_offsets[:3], so[-300:], err[-300:]))

C.reset()
C.v4 = True
C.partial[("internal", EXNAME)] = bytearray(IMG[:2 * MIB])
C.size = ISIZE
C.offset_once = MIB
rc, so, err = run("send", EXF, ADDR, "--code", CODE, *BIG)
check("send_exfat_offset_back", rc == 0 and C.put_offsets[:3] == [2 * MIB, MIB, 2 * MIB]
      and C.done.get(("internal", EXNAME)) == IMG and hashes() == [IHASH],
      "rc=%d %s %s" % (rc, C.put_offsets[:4], err[-300:]))

# a console of 1.1.0 knows no .exfat: it says bad_name, which here is exfat_unsupported
C.reset()
rc, so, err = run("send", EXF, ADDR, "--code", CODE, "--json", *BIG)
res = result(events(so))
check("send_exfat_old_console", rc == 19 and res.get("error") == "exfat_unsupported"
      and "update MaxPack for the console" in err, "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
C.reset()
rc, so, err = run("send", "--discard", EXF, ADDR, "--code", CODE)
check("discard_exfat_old_console", rc == 19 and "update MaxPack for the console" in err, "rc=%d %s" % (rc, err[-300:]))

# a .p5z finish has no body, v4 or not
C.reset()
C.v4 = True
rc, so, err = run("send", P5Z, ADDR, "--code", CODE, *SMALL)
check("send_p5z_no_body", rc == 0 and [b[2] for b in C.finish_bodies] == [b""],
      "rc=%d %s %s" % (rc, C.finish_bodies, err[-300:]))

# what is not an image is refused here, before any request
junk = os.path.join(TMP, "x.exfat")
open(junk, "wb").write(os.urandom(2 * MIB))
C.reset()
C.v4 = True
rc, so, err = run("send", junk, ADDR, "--code", CODE, "--json")
check("send_exfat_not_an_image", rc == 1 and result(events(so)).get("error") == "invalid" and not C.requests,
      "rc=%d %s %s" % (rc, so[-300:], err[-300:]))

# an image from another tool goes too (it carries no maxpack.sums, and needs none)
other = os.path.join(TMP, "Other [PPSA01234].exfat")
shutil.copyfile(os.path.join(FX, "basic.exfat"), other)
C.reset()
C.v4 = True
rc, so, err = run("send", other, ADDR, "--code", CODE, *BIG)
check("send_third_party_image", rc == 0 and ("internal", os.path.basename(other)) in C.done,
      "rc=%d %s" % (rc, err[-300:]))

# the bytes the console has are not those the PC hashed (what it kept was not this file's): its hash check fails
C.reset()
C.v4 = True
C.partial[("internal", EXNAME)] = bytearray(b"\x01" + IMG[1:3 * MIB])
C.size = ISIZE
rc, so, err = run("send", EXF, ADDR, "--code", CODE, "--json", *BIG)
res = result(events(so))
check("send_exfat_hash_differs", rc == 13 and res.get("error") == "verify_failed" and hashes() == [IHASH]
      and [x["why"] for x in res.get("bad", [])] == ["sha256"] and res["bad"][0]["expected"] == IHASH,
      "rc=%d %s %s" % (rc, so[-400:], err[-300:]))
# what did not match is listed, in the words of a damaged send, and the console's own words go in the detail
check("send_exfat_hash_differs_words", "it arrived damaged: 1 of its" in res.get("message", "")
      and res.get("detail", "").startswith("the whole file's SHA-256 is not the one the PC sent (expected " + IHASH),
      str(res))

# the console's check of an .exfat failed with nothing listed: an image that is no game it can play, a file of
# another length than the one sent, or one it could not read back now (whose words say whether a send again goes
# on): the console's words are what is said, not a damaged send, with the same code and exit code
NOT_GAME = "it is not a game image MaxPack can play: its sce_sys/param.json has no valid title id"
UNREAD = ("it arrived whole but could not be read back now: Input/output error (os error 5); sent again, it goes on "
          "from what arrived and is checked again")
LENGTH = "the file that arrived is 4194304 bytes, not %d: it is not what the PC sent" % ISIZE
for what, error, null in [("not_a_game", NOT_GAME, False), ("unread", UNREAD, False), ("length", LENGTH, True)]:
    C.reset()
    C.v4 = True
    C.verify_error, C.verify_null = error, null
    rc, so, err = run("send", EXF, ADDR, "--code", CODE, "--json", *BIG)
    res = result(events(so))
    check("send_exfat_failed_" + what, rc == 13 and res.get("error") == "verify_failed" and res.get("bad") == []
          and res.get("message") == error + "; the console keeps it as " + EXNAME + ".maxpack-recv"
          and res.get("detail") == error and ("error: " + error) in err and "arrived damaged" not in err
          and C.partial.get(("internal", EXNAME)) == bytearray(IMG), "rc=%d %s %s" % (rc, res, err[-400:]))

# a .p5z keeps the words of a damaged send, whatever the console says with them
C.reset()
C.v4 = True
C.verify_error = "the fake console could not verify it"
rc, so, err = run("send", P5Z, ADDR, "--code", CODE, "--json", *SMALL)
res = result(events(so))
check("send_p5z_failed_words", rc == 13 and res.get("error") == "verify_failed"
      and res.get("message", "").startswith("it arrived damaged: 0 of its") and res.get("detail") == ""
      and C.verify_error not in err, "rc=%d %s %s" % (rc, res, err[-400:]))

# ---- an .ffpkg: sent as an .exfat (contract v4), by a console that takes them ---------------------
FFP = os.path.join(TMP, "Test Game [PPSA01234].ffpkg")
FFNAME = os.path.basename(FFP)
if os.path.exists(FFP):
    os.remove(FFP)
rc, _, err = run("pack", os.path.join(FX, "basic.exfat"), "--ffpkg", "-o", FFP, "--threads", "2")
check("pack_ffpkg", rc == 0, err[-300:])
FIMG = open(FFP, "rb").read() if rc == 0 else b""
FHASH = hashlib.sha256(FIMG).hexdigest()
check("ffpkg_is_several_chunks", len(FIMG) > 4 * MIB, str(len(FIMG)))

C.reset()
C.v4 = C.v5_ffpkg = True
rc, so, err = run("send", FFP, ADDR, "--code", CODE, "--json", *BIG)
res = result(events(so))
check("send_ffpkg_whole", rc == 0 and res.get("ok") is True and C.done.get(("internal", FFNAME)) == FIMG
      and [b[2] for b in C.finish_bodies] == [b'{"sha256":"%s"}' % FHASH.encode()]
      and C.finish_bodies[0][1] == "application/json", "rc=%d %s %s %s" % (rc, so[-300:], err[-300:], C.finish_bodies))

C.reset()
C.v4 = C.v5_ffpkg = True
C.partial[("internal", FFNAME)] = bytearray(FIMG[:3 * MIB])
C.size = len(FIMG)
rc, so, err = run("send", FFP, ADDR, "--code", CODE, "--json", *BIG)
evs = events(so)
check("send_ffpkg_resume", rc == 0 and C.put_offsets[:1] == [3 * MIB] and C.done.get(("internal", FFNAME)) == FIMG
      and hashes() == [FHASH]
      and any(e.get("event") == "progress" and e.get("phase") == "hashing" for e in evs),
      "rc=%d %s %s %s" % (rc, C.put_offsets[:3], so[-300:], err[-300:]))

# a console of 1.2.0 takes .exfat images but no .ffpkg: it says bad_name, which here is ffpkg_unsupported
C.reset()
C.v4 = True
rc, so, err = run("send", FFP, ADDR, "--code", CODE, "--json", *BIG)
res = result(events(so))
check("send_ffpkg_old_console", rc == 20 and res.get("error") == "ffpkg_unsupported"
      and "update MaxPack for the console" in err, "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
C.reset()
C.v4 = True
rc, so, err = run("send", "--discard", FFP, ADDR, "--code", CODE)
check("discard_ffpkg_old_console", rc == 20 and "update MaxPack for the console" in err, "rc=%d %s" % (rc, err[-300:]))

# what is not a UFS2 image is refused here, before any request
junk = os.path.join(TMP, "x.ffpkg")
open(junk, "wb").write(os.urandom(2 * MIB))
C.reset()
C.v4 = C.v5_ffpkg = True
rc, so, err = run("send", junk, ADDR, "--code", CODE, "--json")
check("send_ffpkg_not_an_image", rc == 1 and result(events(so)).get("error") == "invalid" and not C.requests,
      "rc=%d %s %s" % (rc, so[-300:], err[-300:]))


def load_tool(name):
    spec = importlib.util.spec_from_file_location(name, os.path.join(os.path.dirname(os.path.abspath(__file__)),
                                                                     name + ".py"))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


make_exfat, make_ufs2, make_pfs = load_tool("make_exfat"), load_tool("make_ufs2"), load_tool("make_pfs")
BASIC = [(p, d) for p, d, _ in make_exfat.basic_files()]
PAD = ("pad.bin", bytes(range(256)) * 4096)   # 1 MiB, so that size is not what refuses it

# a UFS2 image of at least 1 MiB without the game's eboot.bin: refused here, before any request
nogame = os.path.join(TMP, "No Game [PPSA01234].ffpkg")
img, _ = make_ufs2.build([f for f in BASIC if f[0] != "eboot.bin"] + [PAD], bsize=65536, fsize=65536)
open(nogame, "wb").write(img)
C.reset()
C.v4 = C.v5_ffpkg = True
rc, so, err = run("send", nogame, ADDR, "--code", CODE, "--json")
check("send_ffpkg_no_game", len(img) >= MIB and rc == 1 and result(events(so)).get("error") == "invalid"
      and "eboot.bin" in err and not C.requests, "rc=%d %d %s %s" % (rc, len(img), so[-300:], err[-300:]))

# an image from another tool goes too (it carries no maxpack.sums, and needs none)
other = os.path.join(TMP, "Other [PPSA01234].ffpkg")
img, _ = make_ufs2.build(BASIC + [PAD], bsize=65536, fsize=65536)
open(other, "wb").write(img)
C.reset()
C.v4 = C.v5_ffpkg = True
rc, so, err = run("send", other, ADDR, "--code", CODE, *BIG)
check("send_third_party_ffpkg", rc == 0 and C.done.get(("internal", os.path.basename(other))) == img,
      "rc=%d %s" % (rc, err[-300:]))

# ---- an .ffpfs and an .ffpfsc: sent as an .exfat (contract v4), by a console that takes them -----
# pfsgame.exfat's game with 4 MiB that do not compress, so that each image is several chunks
PFS_GAME = os.path.join(TMP, "pfsbig.exfat")
NOISE = b"".join(hashlib.sha256(i.to_bytes(4, "little")).digest() for i in range(4 * MIB // 32))
open(PFS_GAME, "wb").write(make_exfat.build(make_exfat.pfs_files() + [("noise.bin", NOISE, None)])[0])
PFS = {}
for ext in ("ffpfs", "ffpfsc"):
    path = os.path.join(TMP, "Test Game [PPSA01234]." + ext)
    if os.path.exists(path):
        os.remove(path)
    rc, _, err = run("pack", PFS_GAME, "--" + ext, "-o", path, "--threads", "2")
    check("pack_" + ext, rc == 0, err[-300:])
    PFS[ext] = (path, os.path.basename(path), open(path, "rb").read() if rc == 0 else b"")
    check(ext + "_is_several_chunks", len(PFS[ext][2]) > 4 * MIB, str(len(PFS[ext][2])))


def all_on():
    C.reset()
    C.v4 = C.v5_ffpkg = C.v6_pfs = True


for ext in ("ffpfs", "ffpfsc"):
    path, name, data = PFS[ext]
    all_on()
    rc, so, err = run("send", path, ADDR, "--code", CODE, "--json", *BIG)
    res = result(events(so))
    check("send_%s_whole" % ext, rc == 0 and res.get("ok") is True and C.done.get(("internal", name)) == data
          and [b[2] for b in C.finish_bodies] == [b'{"sha256":"%s"}' % hashlib.sha256(data).hexdigest().encode()]
          and C.finish_bodies[0][1] == "application/json", "rc=%d %s %s %s" % (rc, so[-300:], err[-300:],
                                                                                C.finish_bodies))

path, name, data = PFS["ffpfsc"]
all_on()
C.partial[("internal", name)] = bytearray(data[:3 * MIB])
C.size = len(data)
rc, so, err = run("send", path, ADDR, "--code", CODE, "--json", *BIG)
evs = events(so)
check("send_ffpfsc_resume", rc == 0 and C.put_offsets[:1] == [3 * MIB] and C.done.get(("internal", name)) == data
      and hashes() == [hashlib.sha256(data).hexdigest()]
      and any(e.get("event") == "progress" and e.get("phase") == "hashing" for e in evs),
      "rc=%d %s %s %s" % (rc, C.put_offsets[:3], so[-300:], err[-300:]))

# a console of 1.3.0 takes .exfat and .ffpkg images but no PFS image: it says bad_name, which here is
# ffpfs_unsupported or ffpfsc_unsupported
for ext, want in (("ffpfs", 21), ("ffpfsc", 22)):
    C.reset()
    C.v4 = C.v5_ffpkg = True
    rc, so, err = run("send", PFS[ext][0], ADDR, "--code", CODE, "--json", *BIG)
    res = result(events(so))
    check("send_%s_old_console" % ext, rc == want and res.get("error") == ext + "_unsupported"
          and "update MaxPack for the console" in err, "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
    C.reset()
    C.v4 = C.v5_ffpkg = True
    rc, so, err = run("send", "--discard", PFS[ext][0], ADDR, "--code", CODE)
    check("discard_%s_old_console" % ext, rc == want and "update MaxPack for the console" in err,
          "rc=%d %s" % (rc, err[-300:]))

# what is not a PFS image is refused here, before any request
for ext in ("ffpfs", "ffpfsc"):
    junk = os.path.join(TMP, "x." + ext)
    open(junk, "wb").write(os.urandom(2 * MIB))
    all_on()
    rc, so, err = run("send", junk, ADDR, "--code", CODE, "--json")
    check("send_pfs_not_an_image_" + ext, rc == 1 and result(events(so)).get("error") == "invalid" and not C.requests,
          "rc=%d %s %s" % (rc, so[-300:], err[-300:]))

# an image named as the other kind (a .ffpfsc renamed .ffpfs, a .ffpfs renamed .ffpfsc) is refused here too
for ext, other_ext in (("ffpfsc", "ffpfs"), ("ffpfs", "ffpfsc")):
    renamed = os.path.join(TMP, "Renamed [PPSA01234]." + other_ext)
    open(renamed, "wb").write(PFS[ext][2])
    all_on()
    rc, so, err = run("send", renamed, ADDR, "--code", CODE, "--json")
    check("send_%s_renamed_%s" % (ext, other_ext), len(PFS[ext][2]) > MIB and rc == 1
          and result(events(so)).get("error") == "invalid" and "is not a PFS" in err and not C.requests,
          "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
    os.remove(renamed)

# a .ffpfsc from another tool goes too: a container holding a UFS2 image, stored as is (no maxpack.sums)
other = os.path.join(TMP, "Other [PPSA01234].ffpfsc")
inner, _ = make_ufs2.build(BASIC + [PAD], bsize=65536, fsize=65536)
img, _ = make_pfs.build_single("Other.ffpkg", inner, compress=False)
open(other, "wb").write(img)
all_on()
rc, so, err = run("send", other, ADDR, "--code", CODE, *BIG)
check("send_foreign_ffpfsc", len(img) > MIB and rc == 0 and C.done.get(("internal", os.path.basename(other))) == img,
      "rc=%d %s" % (rc, err[-300:]))

# a container in a container: the console mounts one level only, so it is refused here, before any request
nested = os.path.join(TMP, "Nested [PPSA01234].ffpfsc")
open(nested, "wb").write(make_pfs.build_single("Other.ffpfsc", img, compress=False)[0])
all_on()
rc, so, err = run("send", nested, ADDR, "--code", CODE, "--json")
check("send_nested_ffpfsc", rc == 1 and result(events(so)).get("error") == "invalid" and not C.requests,
      "rc=%d %s %s" % (rc, so[-300:], err[-300:]))

# ---- a send ends as sent only when the console has this very file ------------------------------
def send_with(path, setup, size_args=None):
    C.reset()
    setup()
    rc, so, err = run("send", path, ADDR, "--code", CODE, "--json", *(size_args or SMALL))
    return rc, result(events(so)), err


finishes = lambda: [r for r in C.requests if r[1] == "/api/receive/finish"]
OTHER = "cd" * 32
# another send of the same name and size shares the receive, and its finish was taken first: the verify is not of
# this PC's file, so it is never said as sent (busy), whether the console says whose SHA-256 it verifies or not
for what, path, args, setup in [
        ("p5z", P5Z, SMALL, lambda: setattr(C, "other_finish", "")),
        ("exfat_no_echo", EXF, BIG, lambda: (setattr(C, "v4", True), setattr(C, "other_finish", ""))),
        ("exfat_other_sha", EXF, BIG, lambda: (setattr(C, "v4", True), setattr(C, "other_finish", OTHER))),
        ("exfat_sha_mismatch", EXF, BIG, lambda: (setattr(C, "v4", True), setattr(C, "other_finish", OTHER),
                                                  setattr(C, "mismatch", True)))]:
    rc, res, err = send_with(path, setup, args)
    check("shared_receive_" + what, rc == 8 and res.get("error") == "busy" and "another send" in err,
          "rc=%d %s %s" % (rc, res, err[-300:]))
# the console says it verifies this PC's SHA-256 (its own finish, taken twice): it waits for that verify
rc, res, err = send_with(EXF, lambda: (setattr(C, "v4", True), setattr(C, "other_finish", IHASH)), BIG)
check("shared_receive_own_sha", rc == 0 and res.get("ok") is True, "rc=%d %s %s" % (rc, res, err[-300:]))
# the answer to the finish was lost and the console verifies another SHA-256: not this file
rc, res, err = send_with(EXF, lambda: (setattr(C, "v4", True), setattr(C, "other_finish", OTHER),
                                       setattr(C, "cut_finish", True)), BIG)
check("lost_finish_other_sha", rc == 8 and res.get("error") == "busy", "rc=%d %s %s" % (rc, res, err[-300:]))
# ... and a console that says no SHA-256 (1.7.3): as before, its verify is taken as this finish's
rc, res, err = send_with(EXF, lambda: (setattr(C, "v4", True), setattr(C, "other_finish", ""),
                                       setattr(C, "cut_finish", True)), BIG)
check("lost_finish_no_echo", rc == 0 and res.get("ok") is True, "rc=%d %s %s" % (rc, res, err[-300:]))
# a console whose finish says 409 state while it still receives (its writer busy): the finish goes again
rc, res, err = send_with(P5Z, lambda: setattr(C, "state_once", True))
check("finish_state_while_receiving", rc == 0 and len(finishes()) == 2, "rc=%d %s %s" % (rc, res, err[-300:]))
# a console that says the SHA-256 it verifies, of a normal send
rc, res, err = send_with(EXF, lambda: (setattr(C, "v4", True), setattr(C, "echo_sha", True)), BIG)
check("echo_sha_normal_send", rc == 0 and res.get("ok") is True, "rc=%d %s %s" % (rc, res, err[-300:]))

# the console forgot the token at the finish (it started again) and the file is there with its name: sent only
# when it is what the console says is there
for what, path, args, done, v4, size, sha, code in [
        ("old_console", P5Z, SMALL, DATA[:-1], False, False, False, 0),   # no size said: as before
        ("size_same", P5Z, SMALL, DATA, False, True, False, 0),
        ("size_other", P5Z, SMALL, DATA[:-1], False, True, False, 7),
        ("sha_same", EXF, BIG, IMG, True, True, True, 0),
        ("sha_other", EXF, BIG, b"\x01" + IMG[1:], True, True, True, 7)]:
    rc, res, err = send_with(path, lambda: (setattr(C, "forget_at_finish", done), setattr(C, "v4", v4),
                                            setattr(C, "exists_size", size), setattr(C, "exists_sha", sha)), args)
    check("exists_after_restart_" + what, rc == code and (res.get("ok") is True if code == 0 else res.get("error") == "exists"),
          "rc=%d %s %s" % (rc, res, err[-300:]))

# the file changes here while it is sent: never finished, said in words of its own
for what, path, args, v4 in [("p5z", P5Z, SMALL, False), ("exfat", EXF, BIG, True)]:
    moving = os.path.join(TMP, "Moving " + os.path.basename(path))
    shutil.copyfile(path, moving)
    rc, res, err = send_with(moving, lambda: (setattr(C, "touch", moving), setattr(C, "v4", v4)), args)
    check("source_changed_" + what, rc == 24 and res.get("error") == "source_changed" and not finishes()
          and "changed" in err, "rc=%d %s %s" % (rc, res, err[-300:]))

# ---- usage -------------------------------------------------------------------------------------
rc, _, err = run("send", P5Z, ADDR)
check("usage_needs_the_code", rc == 2 and "--code" in err, err[-300:])
rc, _, err = run("send", P5Z, ADDR, "--code", "12345")
check("usage_code_six_digits", rc == 2, err[-300:])
rc, _, err = run("send", P5Z, "console.local", "--code", CODE)
check("usage_numeric_address", rc == 2, err[-300:])
rc, _, err = run("send", P5Z, "192.168.001.20", "--code", CODE)
check("usage_no_leading_zeros", rc == 2, err[-300:])
rc, _, err = run("send", P5Z, ADDR, "--code", CODE, "--retry-wait", "30001")
check("usage_retry_wait_at_most_30_s", rc == 2, err[-300:])
rc, _, err = run("send", P5Z, ADDR, "--code", CODE, "--chunk", "100")
check("usage_chunk", rc == 2, err[-300:])
rc, so, _ = run("--help")
check("help_send", "maxpack send <game.p5z|game.exfat|game.ffpkg|game.ffpfs|game.ffpfsc> <ps5-ip> --code" in so and "maxpack send --drives" in so, so[-3000:])
rc, so, _ = run("--capabilities")
check("capabilities_send", json.loads(so or "{}").get("send") is True, so)
check("capabilities_send_exfat", json.loads(so or "{}").get("send_exfat") is True, so)
check("capabilities_send_ffpkg", json.loads(so or "{}").get("send_ffpkg") is True, so)
check("capabilities_send_pfs", json.loads(so or "{}").get("send_ffpfs") is True
      and json.loads(so or "{}").get("send_ffpfsc") is True, so)

server.shutdown()
print("test_send: %d failures" % len(failures))
sys.exit(1 if failures else 0)
