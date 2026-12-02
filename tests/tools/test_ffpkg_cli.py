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

# Conversions with nothing compressed again: a .p5z into an .ffpkg, and a MaxPack image into the other kind
gp = fresh(os.path.join(TMP, "g.p5z"))
gx = fresh(os.path.join(TMP, "g.exfat"))
rc1, _, err1 = run("pack", BASIC, "--p5z", "-o", gp, "--level", "3")
rc2, _, err2 = run("pack", BASIC, "--exfat", "-o", gx, "--level", "3")
check("convert_sources", rc1 == 0 and rc2 == 0, "rc=%d %d %s %s" % (rc1, rc2, err1[-300:], err2[-300:]))
cf = fresh(os.path.join(TMP, "c.ffpkg"))
rc, so, err = run("pack", gp, "--ffpkg", "-o", cf)
check("p5z_to_ffpkg", rc == 0 and os.path.isfile(cf) and "Converted to" in so and "  .ffpkg: " in so,
      "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
nf = fresh(os.path.join(TMP, "n.ffpkg"))
rc, so, err = run("pack", gp, "-o", nf)
check("p5z_needs_image", rc == 2 and "a .p5z is packed already: pack --exfat, --ffpkg, --ffpfs or --ffpfsc makes an "
      "image of it" in err
      and "unpack --folder" in err and not os.path.exists(nf), "rc=%d %s" % (rc, err[-300:]))
df = fresh(os.path.join(TMP, "d.ffpkg"))
rc, so, err = run("pack", gx, "--ffpkg", "-o", df, "--threads", "2", "--progress", "json")
res = result_of(so)
check("exfat_to_ffpkg", rc == 0 and res.get("ok") is True and res.get("copied") is True and os.path.isfile(df)
      and res.get("output_size") == os.path.getsize(df) and res.get("bytes", 0) > 0 and res.get("original_size", 0) > 0
      and "Converted to" in err and "its files copied as they are" in err,
      "rc=%d %s %s" % (rc, so[-400:], err[-300:]))
ex = fresh(os.path.join(TMP, "e.exfat"))
rc, so, err = run("pack", df, "--exfat", "-o", ex)
check("ffpkg_to_exfat", rc == 0 and os.path.isfile(ex) and "its files copied as they are" in so,
      "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
rc, so, err = run("info", "--json", ex)
try:
    info = json.loads(so) if rc == 0 else {}
except ValueError:
    info = {}
check("ffpkg_to_exfat_maxpack", info.get("maxpack_image") is True, "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
lv = fresh(os.path.join(TMP, "lv.ffpkg"))
rc, so, err = run("pack", gx, "--ffpkg", "-o", lv, "--level", "3")
check("copy_refuses_level", rc == 2 and "--level does not go with a MaxPack image: its files are copied as they are"
      in err and not os.path.exists(lv), "rc=%d %s" % (rc, err[-300:]))
ff = fresh(os.path.join(TMP, "f.exfat"))
rc, so, err = run("pack", os.path.join(FX, "basic.ffpkg"), "--exfat", "-o", ff, "--level", "3", "--progress", "json")
res = result_of(so)
check("foreign_compressed", rc == 0 and res.get("ok") is True and "copied" not in res and os.path.isfile(ff),
      "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
for p in (gp, gx, cf, df, ex, ff):
    fresh(p)

# ---- info, verify and unpack --original of an .ffpkg, through its maxpack.sums ----------------------------
# srcA: BASIC's dump with a dump tool's list and an old runtime of its own, which the image replaces (not kept)
bp = fresh(os.path.join(TMP, "basic.p5z"))
rc, so, err = run("pack", BASIC, "--p5z", "-o", bp, "--level", "3")
srca = fresh(os.path.join(TMP, "srcA"))
rc2, so2, err2 = run("unpack", bp, "--original", "-o", srca)
check("read_source", rc == 0 and rc2 == 0, "rc=%d/%d %s" % (rc, rc2, err[-300:] + err2[-300:]))
with open(os.path.join(srca, "ampr_emu.index"), "w") as f:
    f.write("dump tool list")
os.makedirs(os.path.join(srca, "fakelib"), exist_ok=True)
with open(os.path.join(srca, "fakelib", "libSceAmpr.sprx"), "w") as f:
    f.write("old runtime")
rt = os.path.join(TMP, "runtime.sprx")
with open(rt, "w") as f:
    f.write("AMPRZPK1 test runtime")
fi = fresh(os.path.join(TMP, "a.ffpkg"))
rc, so, err = run("pack", srca, "--ffpkg", "-o", fi, "--runtime", rt, "--level", "3")
check("read_image", rc == 0 and os.path.isfile(fi), "rc=%d %s" % (rc, err[-300:]))
NOT_MP = "cannot be verified: it was not made by MaxPack (it has no maxpack.sums)"
OTHER = os.path.join(FX, "basic.ffpkg")

rc, so, err = run("info", "--json", fi)
try:
    info = json.loads(so) if rc == 0 else {}
except ValueError:
    info = {}
check("info_json_ffpkg", info.get("kind") == "ufs2" and info.get("maxpack_image") is True
      and info.get("not_stored") == 2, "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
rc, so, err = run("info", "--json", OTHER)
try:
    info = json.loads(so) if rc == 0 else {}
except ValueError:
    info = {}
check("info_json_other", info.get("kind") == "ufs2" and info.get("maxpack_image") is False,
      "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
rc, so, err = run("info", fi)
check("info_ffpkg", rc == 0 and "made by MaxPack" in so and "not made" not in so and ".ffpkg:" in so
      and "TEST00001" in so, "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
rc, so, err = run("info", OTHER)
check("info_other", rc == 0 and "not made by MaxPack" in so and "it cannot be verified" in so,
      "rc=%d %s %s" % (rc, so[-300:], err[-300:]))

rc, so, err = run("verify", fi, "--progress", "json")
res = result_of(so)
check("verify_ffpkg", rc == 0 and res.get("ok") is True and res.get("files_bad") == 0 and res.get("files_skipped") == 2
      and "skipped: ampr_emu.index: not in the .ffpkg (only a .p5z keeps it)" in err,
      "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
rc, so, err = run("verify", "--quick", fi, "--json")
try:
    d = json.loads(so.strip().splitlines()[-1]) if so.strip() else {}
except ValueError:
    d = {}
check("verify_quick_ffpkg", rc == 0 and d.get("ok") is True, "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
# a copy with a byte flipped 200 bytes into volume 0's chunks
fb = fresh(os.path.join(TMP, "bad.ffpkg"))
with open(fi, "rb") as f:
    data = bytearray(f.read())
at = next(i for i in range(0, len(data), 65536)
          if data[i:i + 8] == b"AMPRZDT1" and struct.unpack_from("<I", data, i + 16)[0] == 0)
data[at + 64 + 200] ^= 0x5A
with open(fb, "wb") as f:
    f.write(data)
del data
rc, so, err = run("verify", "--quick", fb, "--json")
try:
    d = json.loads(so.strip().splitlines()[-1]) if so.strip() else {}
except ValueError:
    d = {}
check("verify_quick_ffpkg_damaged", rc == 1 and d.get("ok") is False, "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
rc, so, err = run("verify", fb, "--progress", "json")
res = result_of(so)
check("verify_ffpkg_damaged", rc == 1 and res.get("ok") is False and res.get("files_bad", 0) >= 2,
      "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
rc, so, err = run("verify", "--quick", fb, "--progress", "json")
check("verify_quick_ffpkg_damaged_code", rc == 1 and result_of(so).get("error") == "verify_failed",
      "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
fresh(fb)
rc, so, err = run("verify", OTHER, "--progress", "json")
check("verify_other_ffpkg", rc == 1 and result_of(so).get("error") == "not_maxpack" and NOT_MP in err,
      "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
rc, so, err = run("verify", "--quick", OTHER, "--json")
try:
    d = json.loads(so.strip().splitlines()[-1]) if so.strip() else {}
except ValueError:
    d = {}
check("verify_quick_other_ffpkg", rc == 1 and d.get("error") == "not_maxpack", "rc=%d %s %s" % (rc, so, err[-300:]))
rc, so, err = run("verify", fi, "--against", BASIC)
check("verify_ffpkg_against", rc == 2 and ".ffpkg" in (err.splitlines() or [""])[0], err[-300:])
rc, so, err = run("verify", "--quick", fi, "--against", BASIC)
first = err.splitlines()[0] if err else ""
check("verify_quick_ffpkg_against", rc == 2 and ".ffpkg" in first and "maxpack.sums" in first, err[-300:])

o = fresh(os.path.join(TMP, "orig"))
rc, so, err = run("unpack", fi, "--original", "-o", o, "--progress", "json")
res = result_of(so)
check("unpack_original_ffpkg", rc == 0 and res.get("ok") is True
      and res.get("not_stored") == ["ampr_emu.index", "fakelib/libSceAmpr.sprx"]
      and os.path.isfile(os.path.join(o, "eboot.bin")) and not os.path.exists(os.path.join(o, "ampr_emu.index"))
      and "warning: ampr_emu.index: not in the .ffpkg (only a .p5z keeps it)" in err,
      "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
fresh(o)
rc, so, err = run("unpack", fi, "--folder", "-o", o)
check("unpack_folder_ffpkg", rc == 2 and "an .ffpkg is the folder already: copy its files, or play it as it is" in err
      and not os.path.exists(o), "rc=%d %s" % (rc, err[-300:]))
rc, so, err = run("unpack", fi, "-o", o)
first = err.splitlines()[0] if err else ""
check("unpack_ffpkg_no_mode", rc == 2 and "--original" in first and ".ffpkg" in first and not os.path.exists(o),
      err[-300:])
rc, so, err = run("unpack", OTHER, "--original", "-o", o, "--progress", "json")
check("unpack_other_ffpkg", rc == 1 and result_of(so).get("error") == "not_maxpack" and not os.path.exists(o),
      "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
rc, so, _ = run("--help")
check("help_ffpkg_read", "maxpack unpack <game.p5z|game.exfat|game.ffpkg|game.ffpfs|game.ffpfsc>" in so
      and "maxpack verify <game.p5z|game.exfat|game.ffpkg|game.ffpfs|game.ffpfsc|folder>" in so
      and "maxpack info <game.p5z|game.exfat|game.ffpkg|game.ffpfs|game.ffpfsc>" in so
      and "maxpack verify --quick <game.exfat|game.ffpkg|game.ffpfs|game.ffpfsc>" in so, so[:3000])
for p in (bp, srca, fi, o):
    fresh(p)

fresh(g)
print("test_ffpkg_cli:%d failures" % len(failures))
sys.exit(1 if failures else 0)
