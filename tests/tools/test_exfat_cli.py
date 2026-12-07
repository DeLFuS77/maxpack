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

# ---- info, verify and unpack --original of an .exfat, through its maxpack.sums ----------------------------
# srcA: BASIC's dump with a dump tool's list and an old runtime of its own, which the image replaces (not kept)
bp = fresh(os.path.join(TMP, "basic.p5z"))
rc, so, err = run("pack", BASIC, "--p5z", "-o", bp, "--level", "3")
srca = fresh(os.path.join(TMP, "srcA"))
rc2, so2, err2 = run("unpack", bp, "--original", "-o", srca, "--progress", "json")
check("read_source", rc == 0 and rc2 == 0 and result_of(so2).get("not_stored") == [],
      "rc=%d/%d %s %s" % (rc, rc2, so2[-300:], err + err2[-300:]))
with open(os.path.join(srca, "ampr_emu.index"), "w") as f:
    f.write("dump tool list")
os.makedirs(os.path.join(srca, "fakelib"), exist_ok=True)
with open(os.path.join(srca, "fakelib", "libSceAmpr.sprx"), "w") as f:
    f.write("old runtime")
rt = os.path.join(TMP, "runtime.sprx")
with open(rt, "w") as f:
    f.write("AMPRZPK1 test runtime")
xi = fresh(os.path.join(TMP, "a.exfat"))
rc, so, err = run("pack", srca, "--exfat", "-o", xi, "--runtime", rt, "--level", "3", "--progress", "json")
check("read_image", rc == 0 and os.path.isfile(xi), "rc=%d %s" % (rc, err[-300:]))
exfat_original = result_of(so).get("original_size")

# original_size is the dump's as pack says it, whatever the output and the way to it: the files of the dump the
# output holds, loose or packed, without the ones MaxPack replaces (here the dump tool's list and the old runtime)
want = sum(os.path.getsize(os.path.join(r, f)) for r, _, fs in os.walk(srca) for f in fs)
want -= len("dump tool list") + len("old runtime")
sp = fresh(os.path.join(TMP, "srcA.p5z"))
rc1, so1, err1 = run("pack", srca, "--p5z", "-o", sp, "--runtime", rt, "--level", "3", "--progress", "json")
sc = fresh(os.path.join(TMP, "srcA.exfat"))
rc2, so2, err2 = run("pack", sp, "--exfat", "-o", sc, "--progress", "json")
# packed without the runtime (the old one kept), converted with it (the old one replaced then)
sp0 = fresh(os.path.join(TMP, "srcA_kept.p5z"))
rc3, so3, err3 = run("pack", srca, "--p5z", "-o", sp0, "--level", "3")
sc0 = fresh(os.path.join(TMP, "srcA_kept.exfat"))
rc4, so4, err4 = run("pack", sp0, "--exfat", "-o", sc0, "--runtime", rt, "--progress", "json")
sizes = [exfat_original, result_of(so1).get("original_size"), result_of(so2).get("original_size"),
         result_of(so4).get("original_size")]
check("original_size_same", (rc1, rc2, rc3, rc4) == (0, 0, 0, 0) and sizes == [want] * 4,
      "rc=%s %s, want %d: %s" % ((rc1, rc2, rc3, rc4), sizes, want, (err1 + err2 + err3 + err4)[-400:]))
for path in (sp, sc, sp0, sc0):
    fresh(path)


def json_of(text):
    try:
        return json.loads(text or "{}")
    except ValueError:
        return {}


rc, so, err = run("info", "--json", xi)
d = json_of(so)
check("info_json_maxpack_image", rc == 0 and d.get("kind") == "exfat" and d.get("maxpack_image") is True
      and d.get("not_stored") == 2 and d.get("not_stored_for_pkg") == 0 and d.get("title_id") == "TEST00001", so + err[-300:])
rc, so, err = run("info", "--json", BASIC)
d = json_of(so)
check("info_json_other_image", rc == 0 and d.get("maxpack_image") is False and d.get("not_stored") == 0
      and d.get("not_stored_for_pkg") == 0,
      so + err[-300:])
rc, so, err = run("info", xi)
check("info_text", rc == 0 and "made by MaxPack" in so and "not made by MaxPack" not in so and "TEST00001" in so
      and "ampr_emu.index" in so, so + err[-300:])
rc, so, err = run("info", BASIC)
check("info_text_other", rc == 0 and "not made by MaxPack" in so and "TEST00001" in so, so + err[-300:])

rc, so, err = run("verify", xi)
check("verify_exfat", rc == 0 and so.startswith("verify: ") and " 0 failed, 2 skipped" in so
      and "skipped: ampr_emu.index: not in the .exfat (only a .p5z keeps it)" in err
      and "skipped: fakelib/libSceAmpr.sprx: not in the .exfat (only a .p5z keeps it)" in err,
      so + err[-400:])
rc, so, err = run("verify", xi, "--progress", "json", "--threads", "2")
res = result_of(so)
check("verify_exfat_json", rc == 0 and res.get("ok") is True and res.get("files_bad") == 0
      and res.get("files_skipped") == 2 and res.get("files_ok", 0) > 200, so[-400:] + err[-300:])
rc, so, err = run("verify", "--quick", xi, "--json")
d = json_of(so)
check("verify_quick_exfat", rc == 0 and d.get("ok") is True and d.get("bad_count") == 0 and d.get("version") == 1
      and d.get("volumes") == 1 and d.get("files", 0) > 0 and "verify --quick: " in err, so + err[-300:])

# one byte flipped in volume 0's chunks
data = bytearray(open(xi, "rb").read())
at = data.find(b"AMPRZDT1")
xbad = fresh(os.path.join(TMP, "bad.exfat"))
data[at + 64 + 200] ^= 0x5A
with open(xbad, "wb") as f:
    f.write(data)
del data
rc, so, err = run("verify", "--quick", xbad, "--progress", "json")
res = result_of(so)
check("verify_quick_exfat_bad", rc == 1 and res.get("ok") is False and res.get("error") == "verify_failed"
      and res.get("bad_count") == 1 and "FAILED: ampr_zstd-000.pak" in err, so[-400:] + err[-300:])
rc, so, err = run("verify", "--quick", xbad, "--json")
d = json_of(so)
bad0 = (d.get("bad") or [{}])[0]
check("verify_quick_exfat_bad_json", rc == 1 and d.get("ok") is False and bad0.get("path") == "ampr_zstd-000.pak"
      and bad0.get("why") == "sha256" and bad0.get("kind") == "volume", so + err[-300:])
rc, so, err = run("verify", xbad)
check("verify_exfat_bad", rc == 1 and "FAILED: ampr_zstd-000.pak" in err and " 0 failed" not in so,
      so + err[-400:])
fresh(xbad)

# maxpack.sums damaged (one bit of its title_id): verify and unpack --original say invalid, as verify --quick does
data = bytearray(open(xi, "rb").read())
SUMS_HEAD = b"maxpack.sums 1\ntitle_id\t"
at = data.find(SUMS_HEAD)
xsums = fresh(os.path.join(TMP, "bad_sums.exfat"))
if at > 0:
    data[at + len(SUMS_HEAD)] ^= 0x01
    with open(xsums, "wb") as f:
        f.write(data)
check("bad_sums_made", at > 0 and os.path.isfile(xsums))
rc, so, err = run("verify", "--quick", xsums, "--json")
check("bad_sums_verify_quick", rc == 1 and json_of(so).get("error") == "invalid", so + err[-300:])
rc, so, err = run("verify", xsums, "--progress", "json")
check("bad_sums_verify", rc == 1 and result_of(so).get("error") == "invalid" and "damaged" in err,
      "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
ob = fresh(os.path.join(TMP, "orig_bad_sums"))
rc, so, err = run("unpack", xsums, "--original", "-o", ob, "--progress", "json")
check("bad_sums_unpack_original", rc == 1 and result_of(so).get("error") == "invalid" and "damaged" in err
      and not os.path.exists(ob), "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
fresh(xsums)
# the backup boot region changed: the layout does not check, and verify says invalid as verify --quick does
data[at + len(SUMS_HEAD)] ^= 0x01
data[12 * 512 + 100] ^= 0x01
xlay = fresh(os.path.join(TMP, "bad_layout.exfat"))
with open(xlay, "wb") as f:
    f.write(data)
del data
rc, so, err = run("verify", "--quick", xlay, "--json")
check("bad_layout_verify_quick", rc == 1 and json_of(so).get("error") == "invalid", so + err[-300:])
rc, so, err = run("verify", xlay, "--progress", "json")
check("bad_layout_verify", rc == 1 and result_of(so).get("error") == "invalid",
      "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
fresh(xlay)

# an image without maxpack.sums: nothing to check it against
NOT_MP = "cannot be verified: it was not made by MaxPack (it has no maxpack.sums)"
rc, so, err = run("verify", BASIC, "--progress", "json")
check("verify_not_maxpack", rc == 1 and result_of(so).get("error") == "not_maxpack" and NOT_MP in err,
      "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
rc, so, err = run("verify", "--quick", BASIC, "--json")
d = json_of(so)
check("verify_quick_not_maxpack", rc == 1 and d.get("ok") is False and d.get("error") == "not_maxpack"
      and NOT_MP in d.get("message", ""), so + err[-300:])
rc, so, err = run("verify", "--quick", BASIC, "--progress", "json")
check("verify_quick_not_maxpack_progress_json", rc == 1 and result_of(so).get("error") == "not_maxpack",
      so + err[-300:])
rc, so, err = run("verify", xi, "--against", BASIC)
check("verify_exfat_against", rc == 2 and "maxpack.sums" in err, err[-300:])
# a folder where a .p5z or an image is wanted is said to be a folder
rc, so, err = run("verify", "--quick", srca, "--json")
check("verify_quick_folder", rc == 1 and "is a folder, not a .p5z, .exfat, .ffpkg, .ffpfs or .ffpfsc file" in err
      and json_of(so).get("error") == "bad_input", so + err[-300:])
rc, so, err = run("send", srca, "127.0.0.1:9", "--code", "123456", "--json")
check("send_folder", rc == 1 and "is a folder, not a .p5z, .exfat, .ffpkg, .ffpfs or .ffpfsc file" in err
      and result_of(so).get("error") == "bad_input", "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
rc, so, err = run("send", "--discard", "--drives", "127.0.0.1", "--code", "123456")
check("send_discard_drives", rc == 2
      and "--discard takes a .p5z, an .exfat, an .ffpkg, an .ffpfs or an .ffpfsc, not --drives" in err, err[-300:])
# the usage errors of an image speak of the image (their first line; the usage follows)
rc, so, err = run("verify", "--quick", xi, "--against", BASIC)
first = err.splitlines()[0] if err else ""
check("verify_quick_exfat_against", rc == 2 and ".exfat" in first and "maxpack.sums" in first and ".p5z" not in first,
      err[-300:])
rc, so, err = run("unpack", xi, "-o", os.path.join(TMP, "no_mode"))
first = err.splitlines()[0] if err else ""
check("unpack_exfat_no_mode", rc == 2 and "--original" in first and ".exfat" in first and "--folder" not in first
      and not os.path.exists(os.path.join(TMP, "no_mode")), err[-300:])

# unpack --original: the dump back but what only a .p5z keeps, which it lists
o = fresh(os.path.join(TMP, "orig"))
rc, so, err = run("unpack", xi, "--original", "-o", o, "--progress", "json")
res = result_of(so)
same = True
for root, _, files in os.walk(srca):
    for name in files:
        rel = os.path.relpath(os.path.join(root, name), srca).replace(os.sep, "/")
        got = os.path.join(o, rel)
        if rel in ("ampr_emu.index", "fakelib/libSceAmpr.sprx"):
            same = same and not os.path.exists(got)
        else:
            same = same and os.path.isfile(got) and open(got, "rb").read() == open(os.path.join(root, name), "rb").read()
check("unpack_original_exfat", rc == 0 and res.get("ok") is True
      and res.get("not_stored") == ["ampr_emu.index", "fakelib/libSceAmpr.sprx"] and same
      and "warning: ampr_emu.index: not in the .exfat (only a .p5z keeps it)" in err,
      "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
rc, so, err = run("unpack", xi, "--original", "-o", fresh(o))
check("unpack_original_exfat_text", rc == 0 and "Original dump rebuilt to" in so
      and "2 files of the dump are not in the .exfat" in so, so + err[-300:])
fresh(o)
rc, so, err = run("unpack", xi, "--folder", "-o", o)
check("unpack_folder_exfat", rc == 2 and "an .exfat is the folder already: copy its files, or play it as it is" in err
      and not os.path.exists(o), "rc=%d %s" % (rc, err[-300:]))
rc, so, err = run("unpack", BASIC, "--original", "-o", o, "--progress", "json")
check("unpack_not_maxpack", rc == 1 and result_of(so).get("error") == "not_maxpack" and NOT_MP in err
      and not os.path.exists(o), "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
# a cancel (the input closed at once): 130, and nothing is left of the unpack
rc, so, err = run("verify", xi, "--progress", "json", "--control", "stdin", stdin=subprocess.DEVNULL)
check("verify_exfat_cancel", rc == 130 and result_of(so).get("error") == "cancelled",
      "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
rc, so, err = run("unpack", xi, "--original", "-o", o, "--progress", "json", "--control", "stdin",
                  stdin=subprocess.DEVNULL)
check("unpack_exfat_cancel", rc == 130 and result_of(so).get("error") == "cancelled" and not os.path.exists(o),
      "rc=%d %s %s" % (rc, so[-200:], err[-300:]))
rc, so, _ = run("--help")
check("help_exfat_read", "maxpack unpack <game.p5z|game.exfat|game.ffpkg|game.ffpfs|game.ffpfsc>" in so
      and "maxpack verify <game.p5z|game.exfat|game.ffpkg|game.ffpfs|game.ffpfsc|folder>" in so
      and "maxpack info <game.p5z|game.exfat|game.ffpkg|game.ffpfs|game.ffpfsc>" in so and "maxpack verify --quick <game.exfat|game.ffpkg|game.ffpfs|game.ffpfsc>" in so,
      so[:3000])
fresh(xi)
fresh(srca)
fresh(bp)

# What the window asks
rc, so, _ = run("--capabilities")
check("capabilities_exfat", rc == 0 and json.loads(so or "{}").get("exfat") is True, so)
rc, so, _ = run("--help")
check("help_exfat", "--exfat" in so and "exFAT image" in so, so[:3000])

fresh(g)
print("test_exfat_cli: %d failures" % len(failures))
sys.exit(1 if failures else 0)
