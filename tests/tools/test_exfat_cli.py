#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
"""Command-line tests for pack --exfat.

Usage: test_exfat_cli.py <maxpack> <fixtures folder> <temporary folder>
"""
import json
import os
import shutil
import subprocess
import sys

EXE, FX, TMP = sys.argv[1], sys.argv[2], sys.argv[3]
BASIC = os.path.join(FX, "basic.exfat")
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
    evs = []
    for line in text.splitlines():
        if line.strip():
            evs.append(json.loads(line))
    return evs


def last_result(evs):
    return evs[-1] if evs and evs[-1].get("event") == "result" else {}


def result_of(so):
    try:
        return last_result(json_lines(so))
    except ValueError:
        return {}


os.makedirs(TMP, exist_ok=True)

# A game into one image, its read-back said as the phase "verifying" after the packs
g = fresh(os.path.join(TMP, "g.exfat"))
rc, so, err = run("pack", BASIC, "--exfat", "-o", g, "--threads", "2", "--progress", "json")
try:
    evs = json_lines(so)
    res = last_result(evs)
    phases = [e["phase"] for e in evs if e["event"] == "progress"]
    check("pack_exfat",
          rc == 0 and res.get("ok") is True and os.path.isfile(g) and res.get("output_size") == os.path.getsize(g)
          and os.path.getsize(g) % 65536 == 0 and "verifying" in phases
          and phases.index("verifying") > max(i for i, x in enumerate(phases) if x == "packing")
          and any(e["event"] == "progress" and e["phase"] == "verifying" and e["done"] == e["total"] > 0 for e in evs)
          and "Verifying the image" in err,
          "rc=%d %s %s" % (rc, so[-400:], err[-300:]))
except Exception as ex:  # noqa: BLE001
    check("pack_exfat", False, repr(ex) + so[-300:] + err[-300:])
head = open(g, "rb").read(11) if os.path.isfile(g) else b""
check("pack_exfat_is_exfat", head[3:11] == b"EXFAT   ", repr(head))
rc, so, err = run("pack", BASIC, "--exfat", "-o", fresh(os.path.join(TMP, "t.exfat")), "--level", "3")
check("pack_exfat_text", rc == 0 and ".exfat: " in so and "Packed to" in so,
      "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
fresh(os.path.join(TMP, "t.exfat"))

# The image's name: a stem of 1 to 63 bytes
g63 = fresh(os.path.join(TMP, "g" * 63 + ".exfat"))
rc, so, err = run("pack", BASIC, "--exfat", "-o", g63, "--level", "3")
check("stem_63", rc == 0 and os.path.isfile(g63), "rc=%d %s" % (rc, err[-300:]))
fresh(g63)
g64 = fresh(os.path.join(TMP, "g" * 64 + ".exfat"))
rc, so, err = run("pack", BASIC, "--exfat", "-o", g64, "--progress", "json")
check("stem_64", rc == 2 and "1 to 63 bytes" in err and not os.path.exists(g64)
      and result_of(so).get("error") == "bad_name", "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
noext = fresh(os.path.join(TMP, "game.img"))
rc, so, err = run("pack", BASIC, "--exfat", "-o", noext, "--progress", "json")
check("name_without_exfat", rc == 2 and ".exfat" in err and not os.path.exists(noext)
      and result_of(so).get("error") == "bad_name", "rc=%d %s %s" % (rc, so[-200:], err[-300:]))

# -o *.exfat says which it is
x = fresh(os.path.join(TMP, "x.exfat"))
rc, so, err = run("pack", BASIC, "-o", x)
check("exfat_name_needs_flag", rc == 2 and "add --exfat" in err and not os.path.exists(x),
      "rc=%d %s" % (rc, err[-300:]))
rc, so, err = run("pack", BASIC, "--folder", "-o", x, "--level", "3")
check("folder_of_that_name", rc == 0 and os.path.isfile(os.path.join(x, "ampr_zstd.index")),
      "rc=%d %s" % (rc, err[-300:]))
fresh(x)

# Refusals before anything is written
rc, so, err = run("pack", BASIC, "--exfat", "-o", g, "--progress", "json")
check("exists", rc == 2 and result_of(so).get("error") == "exists", "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
nodir = os.path.join(TMP, "no_such_folder", "g.exfat")
rc, so, err = run("pack", BASIC, "--exfat", "-o", nodir)
check("folder_missing", rc == 2 and not os.path.exists(nodir), "rc=%d %s" % (rc, err[-300:]))
m = fresh(os.path.join(TMP, "m.exfat"))
rc, so, err = run("pack", BASIC, "--exfat", "-o", m, "--max-file-size", "9")
check("max_file_size", rc == 2 and "--max-file-size" in err and not os.path.exists(m), "rc=%d %s" % (rc, err[-300:]))
b = fresh(os.path.join(TMP, "bad.exfat"))
rc, so, err = run("pack", os.path.join(FX, "badnames.exfat"), "--exfat", "-o", b, "--progress", "json")
lines = [line for line in err.splitlines() if line.startswith("bad name: ")]
check("bad_names", rc == 1 and result_of(so).get("error") == "bad_names" and len(lines) == 3
      and "3 names an exFAT image cannot hold" in err and not os.path.exists(b),
      "rc=%d %s %s" % (rc, so[-200:], err[-500:]))
nogame = fresh(os.path.join(TMP, "no_game"))
os.makedirs(os.path.join(nogame, "sce_sys"))
with open(os.path.join(nogame, "sce_sys", "param.json"), "w") as f:
    f.write('{"titleId":"PPSA01234"}')
with open(os.path.join(nogame, "data.bin"), "wb") as f:
    f.write(b"x" * 1000)
n = fresh(os.path.join(TMP, "no_game.exfat"))
rc, so, err = run("pack", nogame, "--exfat", "-o", n, "--progress", "json")
check("not_a_game", rc == 1 and result_of(so).get("error") == "not_a_game" and "not a game" in err
      and not os.path.exists(n), "rc=%d %s %s" % (rc, so[-200:], err[-300:]))

# A cancel (the input closed at once) ends it as any pack's: 130, and no image is left
c = fresh(os.path.join(TMP, "cancel.exfat"))
rc, so, err = run("pack", BASIC, "--exfat", "-o", c, "--progress", "json", "--control", "stdin",
                  stdin=subprocess.DEVNULL)
check("cancel", rc == 130 and result_of(so).get("error") == "cancelled" and not os.path.exists(c),
      "rc=%d %s %s" % (rc, so[-200:], err[-300:]))

# A .p5z converted into an image: nothing compressed again, only the options that go with it
gp = fresh(os.path.join(TMP, "g.p5z"))
rc, so, err = run("pack", BASIC, "--p5z", "-o", gp, "--level", "3")
check("p5z_to_convert", rc == 0 and os.path.isfile(gp), "rc=%d %s" % (rc, err[-300:]))
cx = fresh(os.path.join(TMP, "c.exfat"))
rc, so, err = run("pack", gp, "--exfat", "-o", cx, "--progress", "json")
res = result_of(so)
check("convert_p5z",
      rc == 0 and res.get("ok") is True and os.path.isfile(cx) and res.get("output_size") == os.path.getsize(cx)
      and res.get("relaid") is False and res.get("runtime_without_zstd") is True
      and os.path.getsize(cx) % 65536 == 0 and "Verifying the image" in err,
      "rc=%d %s %s" % (rc, so[-400:], err[-300:]))
rc, so, err = run("pack", gp, "--exfat", "-o", cx)
check("convert_exists", rc == 2 and "already exists" in err, "rc=%d %s" % (rc, err[-300:]))
fresh(cx)
rc, so, err = run("pack", gp, "--exfat", "-o", cx)
check("convert_text", rc == 0 and "Converted to" in so and "copied as they are" in so,
      "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
fresh(cx)
for extra in (["--level", "3"], ["--keep-packs"], ["--keep-loose", "*.bin"], ["--dlc", BASIC],
              ["--leave-out-leftovers"], ["--max-file-size", "9"]):
    rc, so, err = run("pack", gp, "--exfat", "-o", cx, *extra)
    check("convert_refuses_" + extra[0].lstrip("-"),
          rc == 2 and "does not go with a .p5z: its packs are copied as they are" in err and not os.path.exists(cx),
          "rc=%d %s" % (rc, err[-300:]))
for kind in ([], ["--p5z"], ["--folder"]):
    out = fresh(os.path.join(TMP, "from_p5z" + (".p5z" if kind == ["--p5z"] else "")))
    rc, so, err = run("pack", gp, "-o", out, *kind)
    check("convert_needs_exfat" + "".join(kind).replace("-", "_"),
          rc == 2 and "a .p5z is packed already" in err and "unpack --folder" in err and not os.path.exists(out),
          "rc=%d %s" % (rc, err[-300:]))
cc = fresh(os.path.join(TMP, "cancel_c.exfat"))
rc, so, err = run("pack", gp, "--exfat", "-o", cc, "--progress", "json", "--control", "stdin",
                  stdin=subprocess.DEVNULL)
check("convert_cancel", rc == 130 and result_of(so).get("error") == "cancelled" and not os.path.exists(cc),
      "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
fresh(gp)

# What the window asks
rc, so, _ = run("--capabilities")
check("capabilities_exfat", rc == 0 and json.loads(so or "{}").get("exfat") is True, so)
rc, so, _ = run("--help")
check("help_exfat", "--exfat" in so and "exFAT image" in so, so[:3000])

fresh(g)
print("test_exfat_cli: %d failures" % len(failures))
sys.exit(1 if failures else 0)
