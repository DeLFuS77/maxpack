#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
"""Command-line tests for pack --ffpkg.

Usage: test_ffpkg_cli.py <maxpack> <fixtures folder> <temporary folder>
"""
import json
import os
import shutil
import struct
import subprocess
import sys

EXE, FX, TMP = sys.argv[1], sys.argv[2], sys.argv[3]
BASIC = os.path.join(FX, "basic.exfat")
UFS2_MAGIC = 0x19540119
failures = []


def run(*args, stdin=None):
    p = subprocess.run([EXE, *args], stdin=stdin, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    return p.returncode, p.stdout.decode("utf-8", "replace"), p.stderr.decode("utf-8", "replace")


def check(name, cond, detail=""):
    print(("ok    " if cond else "FAIL  ") + name + ("" if cond else "  " + detail))
    if not cond:
        failures.append(name)


def fresh(path):
    if os.path.isdir(path):
        shutil.rmtree(path)
    elif os.path.exists(path):
        os.remove(path)
    return path


def json_lines(text):
    return [json.loads(line) for line in text.splitlines() if line.strip()]


def result_of(so):
    try:
        evs = json_lines(so)
    except ValueError:
        return {}
    return evs[-1] if evs and evs[-1].get("event") == "result" else {}


os.makedirs(TMP, exist_ok=True)

# A game into one UFS2 image, read back as the phase "verifying" after the packs
g = fresh(os.path.join(TMP, "g.ffpkg"))
rc, so, err = run("pack", BASIC, "--ffpkg", "-o", g, "--threads", "2", "--progress", "json")
try:
    evs = json_lines(so)
    res = evs[-1] if evs and evs[-1].get("event") == "result" else {}
    phases = [e["phase"] for e in evs if e["event"] == "progress"]
    check("pack_ffpkg",
          rc == 0 and res.get("ok") is True and os.path.isfile(g) and res.get("output_size") == os.path.getsize(g)
          and os.path.getsize(g) % 65536 == 0 and "verifying" in phases
          and phases.index("verifying") > max(i for i, x in enumerate(phases) if x == "packing")
          and any(e["event"] == "progress" and e["phase"] == "verifying" and e["done"] == e["total"] > 0 for e in evs)
          and "Verifying the image" in err,
          "rc=%d %s %s" % (rc, so[-400:], err[-300:]))
except Exception as ex:  # noqa: BLE001
    check("pack_ffpkg", False, repr(ex) + so[-300:] + err[-300:])
magic = b""
if os.path.isfile(g):
    with open(g, "rb") as f:
        f.seek(65536 + 1372)
        magic = f.read(4)
check("pack_ffpkg_is_ufs2", len(magic) == 4 and struct.unpack("<I", magic)[0] == UFS2_MAGIC, repr(magic))
t = fresh(os.path.join(TMP, "t.ffpkg"))
rc, so, err = run("pack", BASIC, "--ffpkg", "-o", t, "--level", "3")
check("pack_ffpkg_text", rc == 0 and "  .ffpkg: " in so and "Packed to" in so,
      "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
fresh(t)

# The image's name: a stem of 1 to 63 bytes
g63 = fresh(os.path.join(TMP, "g" * 63 + ".ffpkg"))
rc, so, err = run("pack", BASIC, "--ffpkg", "-o", g63, "--level", "3")
check("stem_63", rc == 0 and os.path.isfile(g63), "rc=%d %s" % (rc, err[-300:]))
fresh(g63)
g64 = fresh(os.path.join(TMP, "g" * 64 + ".ffpkg"))
rc, so, err = run("pack", BASIC, "--ffpkg", "-o", g64, "--progress", "json")
check("stem_64", rc == 2 and "1 to 63 bytes" in err and not os.path.exists(g64)
      and result_of(so).get("error") == "bad_name", "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
noext = fresh(os.path.join(TMP, "game.img"))
rc, so, err = run("pack", BASIC, "--ffpkg", "-o", noext, "--progress", "json")
check("name_without_ffpkg", rc == 2 and "must end in .ffpkg" in err and not os.path.exists(noext)
      and result_of(so).get("error") == "bad_name", "rc=%d %s %s" % (rc, so[-200:], err[-300:]))

# -o *.ffpkg says which it is
x = fresh(os.path.join(TMP, "x.ffpkg"))
rc, so, err = run("pack", BASIC, "-o", x)
check("ffpkg_name_needs_flag", rc == 2 and "add --ffpkg" in err and not os.path.exists(x),
      "rc=%d %s" % (rc, err[-300:]))

# Refusals before anything is written
rc, so, err = run("pack", BASIC, "--ffpkg", "-o", g, "--progress", "json")
check("exists", rc == 2 and result_of(so).get("error") == "exists" and ".ffpkg already exists" in err,
      "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
nodir = os.path.join(TMP, "no_such_folder", "g.ffpkg")
rc, so, err = run("pack", BASIC, "--ffpkg", "-o", nodir)
check("folder_missing", rc == 2 and "the folder to save the .ffpkg in does not exist" in err
      and not os.path.exists(nodir), "rc=%d %s" % (rc, err[-300:]))
m = fresh(os.path.join(TMP, "m.ffpkg"))
rc, so, err = run("pack", BASIC, "--ffpkg", "-o", m, "--max-file-size", "9")
check("max_file_size", rc == 2 and "--max-file-size" in err and not os.path.exists(m), "rc=%d %s" % (rc, err[-300:]))
b = fresh(os.path.join(TMP, "bad.ffpkg"))
rc, so, err = run("pack", os.path.join(FX, "ufs2names.exfat"), "--ffpkg", "-o", b, "--progress", "json")
lines = [line for line in err.splitlines() if line.startswith("bad name: ")]
check("bad_names", rc == 1 and result_of(so).get("error") == "bad_names" and len(lines) == 4
      and "4 names a UFS2 image cannot hold" in err and not os.path.exists(b),
      "rc=%d %s %s" % (rc, so[-200:], err[-800:]))
nogame = fresh(os.path.join(TMP, "no_game"))
os.makedirs(os.path.join(nogame, "sce_sys"))
with open(os.path.join(nogame, "sce_sys", "param.json"), "w") as f:
    f.write('{"titleId":"PPSA01234"}')
with open(os.path.join(nogame, "data.bin"), "wb") as f:
    f.write(b"x" * 1000)
n = fresh(os.path.join(TMP, "no_game.ffpkg"))
rc, so, err = run("pack", nogame, "--ffpkg", "-o", n, "--progress", "json")
check("not_a_game", rc == 1 and result_of(so).get("error") == "not_a_game" and not os.path.exists(n),
      "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
fresh(nogame)

# A cancel (the input closed at once) ends it as any pack's: 130, and no image is left
c = fresh(os.path.join(TMP, "cancel.ffpkg"))
rc, so, err = run("pack", BASIC, "--ffpkg", "-o", c, "--progress", "json", "--control", "stdin",
                  stdin=subprocess.DEVNULL)
check("cancel", rc == 130 and result_of(so).get("error") == "cancelled" and not os.path.exists(c),
      "rc=%d %s %s" % (rc, so[-200:], err[-300:]))

# What the window asks
rc, so, _ = run("--capabilities")
caps = json.loads(so or "{}") if rc == 0 else {}
check("capabilities_ffpkg", caps.get("ffpkg") is True and caps.get("exfat") is True, so)
rc, so, _ = run("--help")
check("help_ffpkg", "--ffpkg" in so and "UFS2 image (.ffpkg)" in so, so[:3000])

fresh(g)
print("test_ffpkg_cli: %d failures" % len(failures))
sys.exit(1 if failures else 0)
