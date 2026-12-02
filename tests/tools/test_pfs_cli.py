#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
"""Command-line tests for pack --ffpfs and pack --ffpfsc, and for reading both (info, verify, unpack --original).

Usage: test_pfs_cli.py <maxpack> <fixtures folder> <temporary folder>
"""
import json
import os
import shutil
import struct
import subprocess
import sys

EXE, FX, TMP = sys.argv[1], sys.argv[2], sys.argv[3]
BASIC = os.path.join(FX, "basic.exfat")
# basic.exfat's game without its name that is not ASCII: a .ffpfsc holds every file of a game, and a PFS image
# MaxPack writes holds ASCII names only
GAME = os.path.join(FX, "pfsgame.exfat")
PFS_MAGIC = 20130315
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


def read_back_last(so):
    """1 when the progress events end with the phase verifying, reaching its total, after the packing ones."""
    evs = json_lines(so)
    phases = [e["phase"] for e in evs if e["event"] == "progress"]
    return ("verifying" in phases and "packing" in phases
            and phases.index("verifying") > max(i for i, x in enumerate(phases) if x == "packing")
            and any(e["event"] == "progress" and e["phase"] == "verifying" and e["done"] == e["total"] > 0
                    for e in evs))


os.makedirs(TMP, exist_ok=True)

# A game into one PFS image, read back as the phase "verifying" after the packs
g = fresh(os.path.join(TMP, "g.ffpfs"))
rc, so, err = run("pack", BASIC, "--ffpfs", "-o", g, "--threads", "2", "--progress", "json")
try:
    res = result_of(so)
    check("pack_ffpfs",
          rc == 0 and res.get("ok") is True and os.path.isfile(g) and res.get("output_size") == os.path.getsize(g)
          and os.path.getsize(g) % 65536 == 0 and read_back_last(so) and "Verifying the image" in err,
          "rc=%d %s %s" % (rc, so[-400:], err[-300:]))
except Exception as ex:  # noqa: BLE001
    check("pack_ffpfs", False, repr(ex) + so[-300:] + err[-300:])
magic = b""
if os.path.isfile(g):
    with open(g, "rb") as f:
        f.seek(8)
        magic = f.read(8)
check("pack_ffpfs_is_pfs", len(magic) == 8 and struct.unpack("<Q", magic)[0] == PFS_MAGIC, repr(magic))
t = fresh(os.path.join(TMP, "t.ffpfs"))
rc, so, err = run("pack", BASIC, "--ffpfs", "-o", t, "--level", "3")
check("pack_ffpfs_text", rc == 0 and "  .ffpfs: " in so and "Packed to" in so,
      "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
fresh(t)

# The game's own files into one compressed PFS container
c = fresh(os.path.join(TMP, "g.ffpfsc"))
rc, so, err = run("pack", GAME, "--ffpfsc", "-o", c, "--threads", "2", "--progress", "json")
try:
    res = result_of(so)
    check("pack_ffpfsc",
          rc == 0 and res.get("ok") is True and os.path.isfile(c) and res.get("output_size") == os.path.getsize(c)
          and res.get("files", 0) > 200 and read_back_last(so) and "Verifying the image" in err
          and "  .ffpfsc: " in err, "rc=%d %s %s" % (rc, so[-400:], err[-300:]))
except Exception as ex:  # noqa: BLE001
    check("pack_ffpfsc", False, repr(ex) + so[-300:] + err[-300:])
rc, so, err = run("info", "--json", c)
try:
    info = json.loads(so) if rc == 0 else {}
except ValueError:
    info = {}
check("info_json_ffpfsc", info.get("kind") == "pfsc" and info.get("inner") == "pfs"
      and info.get("maxpack_image") is True, "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
t = fresh(os.path.join(TMP, "t.ffpfsc"))
rc, so, err = run("pack", GAME, "--ffpfsc", "-o", t, "--leave-out-leftovers")
check("pack_ffpfsc_text", rc == 0 and "  .ffpfsc: " in so and "Packed to" in so,
      "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
fresh(t)
# from a .p5z: its original files
gp = fresh(os.path.join(TMP, "g.p5z"))
rc1, _, err1 = run("pack", GAME, "--p5z", "-o", gp, "--level", "3")
cp = fresh(os.path.join(TMP, "p.ffpfsc"))
rc, so, err = run("pack", gp, "--ffpfsc", "-o", cp)
same = False
if rc == 0 and os.path.isfile(cp) and os.path.isfile(c):
    with open(cp, "rb") as f1, open(c, "rb") as f2:
        same = f1.read() == f2.read()
check("p5z_to_ffpfsc", rc1 == 0 and rc == 0 and same, "rc=%d/%d %s %s" % (rc1, rc, err1[-300:], err[-300:]))
nf = fresh(os.path.join(TMP, "n.ffpfs"))
rc, so, err = run("pack", gp, "-o", nf)
check("p5z_needs_image", rc == 2 and "a .p5z is packed already: pack --exfat, --ffpkg, --ffpfs or --ffpfsc makes an "
      "image of it; unpack --folder, the folder" in err and not os.path.exists(nf), "rc=%d %s" % (rc, err[-300:]))

# Conversions with nothing compressed again: a .p5z, or a MaxPack .exfat, .ffpkg or .ffpfs, into another of these
# kinds, its packs copied as they are
pf = fresh(os.path.join(TMP, "p.ffpfs"))
rc, so, err = run("pack", gp, "--ffpfs", "-o", pf, "--progress", "json")
res = result_of(so)
check("p5z_to_ffpfs", rc == 0 and res.get("ok") is True and res.get("relaid") is False and os.path.isfile(pf)
      and "its packs copied as they are" in err, "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
ge = fresh(os.path.join(TMP, "g.exfat"))
rc1, _, err1 = run("pack", GAME, "--exfat", "-o", ge, "--threads", "2")
ef = fresh(os.path.join(TMP, "e.ffpfs"))
rc, so, err = run("pack", ge, "--ffpfs", "-o", ef, "--progress", "json")
res = result_of(so)
check("exfat_to_ffpfs", rc1 == 0 and rc == 0 and res.get("copied") is True and os.path.isfile(ef)
      and "its files copied as they are" in err, "rc=%d/%d %s %s %s" % (rc1, rc, err1[-200:], so[-300:], err[-300:]))
for flag, ext in (("--ffpkg", ".ffpkg"), ("--exfat", ".exfat")):
    out = fresh(os.path.join(TMP, "d" + ext))
    rc, so, err = run("pack", ef, flag, "-o", out, "--progress", "json")
    check("ffpfs_to" + ext, rc == 0 and result_of(so).get("copied") is True and os.path.isfile(out),
          "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
    fresh(out)
lv = fresh(os.path.join(TMP, "lv.exfat"))
rc, so, err = run("pack", ef, "--exfat", "-o", lv, "--level", "3")
check("ffpfs_refuses_level", rc == 2 and "--level does not go with a MaxPack image: its files are copied as they are"
      in err and not os.path.exists(lv), "rc=%d %s" % (rc, err[-300:]))
# a MaxPack .ffpfsc is never copied: its original files are packed as any source's
ce = fresh(os.path.join(TMP, "c.exfat"))
rc, so, err = run("pack", c, "--exfat", "-o", ce, "--threads", "2", "--progress", "json")
res = result_of(so)
check("ffpfsc_to_exfat", rc == 0 and res.get("ok") is True and "copied" not in res and os.path.isfile(ce)
      and "Packed to" in err, "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
for p in (gp, cp, pf, ge, ef, ce):
    fresh(p)

# The image's name: a stem of 1 to 63 bytes
for ext, flag, src in ((".ffpfs", "--ffpfs", BASIC), (".ffpfsc", "--ffpfsc", GAME)):
    s63 = fresh(os.path.join(TMP, "g" * 63 + ext))
    rc, so, err = run("pack", src, flag, "-o", s63, "--threads", "2")
    check("stem_63" + ext, rc == 0 and os.path.isfile(s63), "rc=%d %s" % (rc, err[-300:]))
    fresh(s63)
    s64 = fresh(os.path.join(TMP, "g" * 64 + ext))
    rc, so, err = run("pack", src, flag, "-o", s64, "--progress", "json")
    check("stem_64" + ext, rc == 2 and "1 to 63 bytes" in err and not os.path.exists(s64)
          and result_of(so).get("error") == "bad_name", "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
    noext = fresh(os.path.join(TMP, "game.img"))
    rc, so, err = run("pack", src, flag, "-o", noext)
    check("name_without" + ext, rc == 2 and "must end in " + ext in err and not os.path.exists(noext),
          "rc=%d %s" % (rc, err[-300:]))

    # -o *.ffpfs and *.ffpfsc say which they are
    x = fresh(os.path.join(TMP, "x" + ext))
    rc, so, err = run("pack", src, "-o", x)
    check("name_needs_flag" + ext, rc == 2 and "add " + flag + " (or --folder for a folder of that name)" in err
          and not os.path.exists(x), "rc=%d %s" % (rc, err[-300:]))

# What --ffpfsc does not take: a .ffpfsc holds the game's own files, compressed with zlib
for opt in (["--level", "3"], ["--dlc", os.path.join(FX, "dlc_license")], ["--keep-packs"],
            ["--keep-loose", "*.bin"], ["--runtime", BASIC], ["--volume-limit", "262208"],
            ["--max-file-size", "9"]):
    y = fresh(os.path.join(TMP, "y.ffpfsc"))
    rc, so, err = run("pack", GAME, "--ffpfsc", "-o", y, *opt)
    check("ffpfsc_refuses" + opt[0], rc == 2 and opt[0] + " does not go with --ffpfsc: a .ffpfsc holds the game's "
          "own files, compressed with zlib" in err and not os.path.exists(y), "rc=%d %s" % (rc, err[-300:]))
m = fresh(os.path.join(TMP, "m.ffpfs"))
rc, so, err = run("pack", BASIC, "--ffpfs", "-o", m, "--max-file-size", "9")
check("ffpfs_max_file_size", rc == 2 and "--max-file-size" in err and not os.path.exists(m),
      "rc=%d %s" % (rc, err[-300:]))

# Refusals before anything is written
for img, flag, src in ((g, "--ffpfs", BASIC), (c, "--ffpfsc", GAME)):
    ext = os.path.splitext(img)[1]
    rc, so, err = run("pack", src, flag, "-o", img, "--progress", "json")
    check("exists" + ext, rc == 2 and result_of(so).get("error") == "exists" and ext + " already exists" in err,
          "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
    b = fresh(os.path.join(TMP, "bad" + ext))
    rc, so, err = run("pack", os.path.join(FX, "pfsnames.exfat"), flag, "-o", b, "--progress", "json")
    lines = [line for line in err.splitlines() if line.startswith("bad name: ")]
    check("bad_names" + ext, rc == 1 and result_of(so).get("error") == "bad_names" and len(lines) == 3
          and "3 names a PFS image cannot hold" in err and not os.path.exists(b),
          "rc=%d %s %s" % (rc, so[-200:], err[-800:]))
    # A cancel (the input closed at once) ends it as any pack's: 130, and no image is left
    k = fresh(os.path.join(TMP, "cancel" + ext))
    rc, so, err = run("pack", src, flag, "-o", k, "--progress", "json", "--control", "stdin",
                      stdin=subprocess.DEVNULL)
    check("cancel" + ext, rc == 130 and result_of(so).get("error") == "cancelled" and not os.path.exists(k),
          "rc=%d %s %s" % (rc, so[-200:], err[-300:]))

# What the window asks
rc, so, _ = run("--capabilities")
caps = json.loads(so or "{}") if rc == 0 else {}
check("capabilities_pfs", caps.get("ffpfs") is True and caps.get("ffpfsc") is True and caps.get("ffpkg") is True
      and caps.get("exfat") is True, so)
rc, so, _ = run("--help")
check("help_pfs", "--ffpfs  " in so and "one PFS image (.ffpfs)" in so and "--ffpfsc  " in so
      and "compressed PFS container (.ffpfsc)" in so, so[:4000])

# Reading both through maxpack.sums: info, verify, verify --quick and unpack --original; --folder is refused
def last_json(so):
    try:
        return json.loads(so.strip().splitlines()[-1]) if so.strip() else {}
    except ValueError:
        return {}


for img, kind in ((g, "pfs"), (c, "pfsc")):
    ext = os.path.splitext(img)[1]
    rc, so, err = run("info", "--json", img)
    info = last_json(so) if rc == 0 else {}
    check("info_json" + ext, info.get("kind") == kind and info.get("inner") == ("pfs" if kind == "pfsc" else "")
          and info.get("maxpack_image") is True and info.get("not_stored") == 0,
          "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
    rc, so, err = run("info", img)
    check("info" + ext, rc == 0 and "\n" + ext + ":" in so and "made by MaxPack" in so and "not made" not in so,
          "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
    rc, so, err = run("verify", img, "--progress", "json")
    res = result_of(so)
    check("verify" + ext, rc == 0 and res.get("ok") is True and res.get("files_bad") == 0
          and res.get("files_skipped") == 0 and res.get("files_ok", 0) > 0, "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
    rc, so, err = run("verify", "--quick", img, "--json")
    check("verify_quick" + ext, rc == 0 and last_json(so).get("ok") is True,
          "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
    o = fresh(os.path.join(TMP, "orig" + ext[1:]))
    rc, so, err = run("unpack", img, "--original", "-o", o, "--progress", "json")
    res = result_of(so)
    check("unpack_original" + ext, rc == 0 and res.get("ok") is True and res.get("not_stored") == []
          and os.path.isfile(os.path.join(o, "eboot.bin")) and os.path.isfile(os.path.join(o, "sce_sys", "param.json")),
          "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
    fresh(o)
    rc, so, err = run("unpack", img, "--folder", "-o", o)
    words = ("an .ffpfs is the folder already: copy its files, or play it as it is" if kind == "pfs"
             else "a .ffpfsc holds the game's own files: pack --folder makes the folder of it")
    check("unpack_folder" + ext, rc == 2 and words in err and not os.path.exists(o), "rc=%d %s" % (rc, err[-300:]))
    rc, so, err = run("unpack", img, "-o", o)
    first = err.splitlines()[0] if err else ""
    check("unpack_no_mode" + ext, rc == 2 and "--original" in first and ext in first and not os.path.exists(o),
          err[-300:])
# the .ffpfsc gives back every file of the game, dated as it was
o = fresh(os.path.join(TMP, "orig_game"))
rc, so, err = run("unpack", c, "--original", "-o", o)
ref = fresh(os.path.join(TMP, "game_ref"))
gp = fresh(os.path.join(TMP, "g.p5z"))
rc1, _, _ = run("pack", GAME, "--p5z", "-o", gp, "--level", "1")
rc2, _, _ = run("unpack", gp, "--original", "-o", ref)


def tree(root):
    out = {}
    for d, _, files in os.walk(root):
        for f in files:
            p = os.path.join(d, f)
            with open(p, "rb") as fh:
                out[os.path.relpath(p, root)] = (fh.read(), int(os.path.getmtime(p)))
    return out


check("unpack_original_ffpfsc_whole", rc == rc1 == rc2 == 0 and tree(o) == tree(ref) and len(tree(ref)) > 200,
      "rc=%d/%d/%d" % (rc, rc1, rc2))
for p in (o, ref, gp):
    fresh(p)
# a copy with a byte flipped in its first file of data: verify_failed
fb = fresh(os.path.join(TMP, "bad.ffpfs"))
with open(g, "rb") as f:
    data = bytearray(f.read())
at = next(i for i in range(0, len(data), 65536)
          if data[i:i + 8] == b"AMPRZDT1" and struct.unpack_from("<I", data, i + 16)[0] == 0)
data[at + 64 + 200] ^= 0x5A
with open(fb, "wb") as f:
    f.write(data)
del data
rc, so, err = run("verify", "--quick", fb, "--progress", "json")
check("verify_quick_damaged.ffpfs", rc == 1 and result_of(so).get("error") == "verify_failed",
      "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
rc, so, err = run("verify", fb, "--progress", "json")
res = result_of(so)
check("verify_damaged.ffpfs", rc == 1 and res.get("ok") is False and res.get("files_bad", 0) >= 2,
      "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
fresh(fb)
# images of another tool: nothing to check them against
for name in ("mkpfs_plain.ffpfs", "mkpfs_pfs.ffpfsc"):
    other = os.path.join(FX, name)
    rc, so, err = run("verify", other, "--progress", "json")
    check("verify_other_" + name, rc == 1 and result_of(so).get("error") == "not_maxpack"
          and "it was not made by MaxPack" in err, "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
    o = fresh(os.path.join(TMP, "orig_other"))
    rc, so, err = run("unpack", other, "--original", "-o", o, "--progress", "json")
    check("unpack_other_" + name, rc == 1 and result_of(so).get("error") == "not_maxpack" and not os.path.exists(o),
          "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
rc, so, _ = run("--help")
check("help_pfs_read", "maxpack unpack <game.p5z|game.exfat|game.ffpkg|game.ffpfs|game.ffpfsc>" in so
      and "maxpack verify <game.p5z|game.exfat|game.ffpkg|game.ffpfs|game.ffpfsc|folder>" in so
      and "maxpack info <game.p5z|game.exfat|game.ffpkg|game.ffpfs|game.ffpfsc>" in so
      and "maxpack verify --quick <game.exfat|game.ffpkg|game.ffpfs|game.ffpfsc>" in so, so[:3000])

for p in (g, c):
    fresh(p)
print("test_pfs_cli:%d failures" % len(failures))
sys.exit(1 if failures else 0)
