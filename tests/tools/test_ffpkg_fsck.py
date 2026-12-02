#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
"""The .ffpkg images of the engine, made for FreeBSD's own checks (tests/tools/ffpkg_freebsd.py).

Usage: test_ffpkg_fsck.py <maxpack> <mp_ufs2geom> <fixtures folder> <temporary folder> [--keep <dir>]

Makes images with the CLI: a fixture game, a folder game (1000 small files, one of 5 MB, accented names, a
name of 255 bytes), the same in volumes of 256 KiB with --volume-limit 262208, a converted .p5z and a copied
MaxPack .exfat. Each one must pass `maxpack verify`. With --keep, they and the ones test_ffpkg_write left in
<temporary folder>/ffpkg_write (big.ffpkg among them: several groups, a double-indirect block) go into <dir>,
with geom.txt: mp_ufs2geom's geometry for 600, 2048, 8300, 100000 and 1000000 frags.
With fsck_ffs (FreeBSD, as root) it runs ffpkg_freebsd.py's checks on them itself; without it the test says
"skipped" for those and ends with 0; with MP_REQUIRE_FSCK=1 that is a failure.
"""
import hashlib
import importlib.util
import os
import shutil
import struct
import subprocess
import sys

args = sys.argv[1:]
KEEP = None
if "--keep" in args:
    i = args.index("--keep")
    KEEP = args[i + 1]
    del args[i:i + 2]
if len(args) != 4:
    print("usage: test_ffpkg_fsck.py <maxpack> <mp_ufs2geom> <fixtures> <tmp> [--keep <dir>]", file=sys.stderr)
    sys.exit(2)
EXE, GEOM, FX, TMP = args
# absolute: Windows does not run a relative path written with "/"
EXE, GEOM = os.path.abspath(EXE), os.path.abspath(GEOM)
CAT = os.path.join(os.path.dirname(GEOM), "mp_cat" + (".exe" if os.name == "nt" else ""))
HERE = os.path.dirname(os.path.abspath(__file__))
GEOM_FRAGS = ("600", "2048", "8300", "100000", "1000000")
failures = []


def check(name, cond, detail=""):
    print(("ok    " if cond else "FAIL  ") + name + ("" if cond else "  " + detail), flush=True)
    if not cond:
        failures.append(name)
    return cond


def run(argv):
    p = subprocess.run(argv, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    return p.returncode, p.stdout.decode("utf-8", "replace")


def long_path(path):
    """A path Windows takes past 260 characters (the 255-byte name)."""
    path = os.path.abspath(path)
    return "\\\\?\\" + path if os.name == "nt" else path


def link_or_copy(src, dst):
    try:
        os.link(src, dst)
    except OSError:
        shutil.copyfile(src, dst)


def stored_paths(img):
    """The paths maxpack.sums stores as files (mp_cat, built next to mp_ufs2geom, reads it)."""
    rc, o = run([CAT, img, "maxpack.sums"])
    lines = o.split("\n") if rc == 0 else []
    for i, line in enumerate(lines):
        if line.startswith("stored\t"):
            rows = [r.split("\t", 4) for r in lines[i + 1:i + 1 + int(line.split("\t")[1])]]
            return {f[4] for f in rows if f[0] == "file"}
    return set()


def ncg_of(img):
    """fs_ncg of a UFS2 image's superblock (byte 65536 + 44)."""
    with open(img, "rb") as f:
        f.seek(65536 + 44)
        return struct.unpack("<i", f.read(4))[0]


os.makedirs(TMP, exist_ok=True)
work = os.path.join(TMP, "ffpkg_fsck")
shutil.rmtree(long_path(work), ignore_errors=True)
os.makedirs(work)
images = []


def pack(label, src, out, *more):
    rc, o = run([EXE, "pack", src, "--ffpkg" if out.endswith(".ffpkg") else "--" + out.rsplit(".", 1)[1],
                 "-o", out] + list(more))
    check("pack " + label, rc == 0 and os.path.isfile(out), "rc=%d %s" % (rc, o[-400:]))
    if out.endswith(".ffpkg"):
        images.append(out)


# A fixture game (long Unicode name, empty file, deep folders, a folder of 200 files)
pack("basic", os.path.join(FX, "basic.exfat"), os.path.join(work, "basic.ffpkg"), "--level", "3")

# A folder game: 1000 small files, one of 5 MB, accented names, a name of 255 bytes
game = os.path.join(work, "game")
for d in ("sce_sys", "many", "ñ"):
    os.makedirs(os.path.join(game, d))
with open(os.path.join(game, "eboot.bin"), "wb") as f:
    f.write(b"\x7fELF" + bytes(range(256)) * 40)
with open(os.path.join(game, "sce_sys", "param.json"), "w") as f:
    f.write('{"titleId":"PPSA01234","contentVersion":"01.000.000"}')
for i in range(1000):
    with open(os.path.join(game, "many", "f%04d.bin" % i), "wb") as f:
        f.write(b"%d " % i * (1 + i % 50))
with open(os.path.join(game, "big.bin"), "wb") as f:
    block = hashlib.sha256(b"seed").digest()
    for _ in range(5 * 1024 * 1024 // 32):
        block = hashlib.sha256(block).digest()
        f.write(block)
with open(os.path.join(game, "ñ", "é.bin"), "wb") as f:
    f.write(b"accented" * 100)
LONG = "n" * 251 + ".bin"
with open(long_path(os.path.join(game, LONG)), "wb") as f:
    f.write(b"a name of 255 bytes")
# their names on the image itself: the small files, the accented ones and the 255-byte one stay loose
pack("game", game, os.path.join(work, "game.ffpkg"), "--level", "3", "--keep-loose", "many/*",
     "--keep-loose", "ñ/*", "--keep-loose", LONG)
loose = {"many/f%04d.bin" % i for i in range(1000)} | {"ñ/é.bin", LONG}
stored = stored_paths(os.path.join(work, "game.ffpkg"))
check("game: maxpack.sums stores the loose names", loose <= stored,
      "%d missing: %s" % (len(loose - stored), sorted(loose - stored)[:5]))

# The same in volumes of at most 262208 bytes
pack("game in volumes", game, os.path.join(work, "volumes.ffpkg"), "--level", "3", "--volume-limit", "262208")

# A .p5z converted, and a MaxPack .exfat copied
p5z = os.path.join(work, "game.p5z")
pack("game .p5z", game, p5z, "--level", "3")
pack("convert .p5z", p5z, os.path.join(work, "converted.ffpkg"))
exfat = os.path.join(work, "game.exfat")
pack("game .exfat", game, exfat, "--level", "3")
pack("copy .exfat", exfat, os.path.join(work, "copied.ffpkg"))

for img in images:
    if os.path.isfile(img):
        rc, o = run([EXE, "verify", img])
        check("verify " + os.path.basename(img), rc == 0, "rc=%d %s" % (rc, o[-400:]))

# What test_ffpkg_write left behind: big.ffpkg is the one with several groups and a double-indirect block
kept = os.path.join(TMP, "ffpkg_write")
written = sorted(n for n in os.listdir(kept) if n.endswith(".ffpkg")) if os.path.isdir(kept) else []
if KEEP:
    check("ffpkg_write/big.ffpkg has several groups", "big.ffpkg" in written
          and ncg_of(os.path.join(kept, "big.ffpkg")) >= 2, "images there: %s" % written)

out = KEEP or work
if KEEP:
    os.makedirs(KEEP, exist_ok=True)
    for name in os.listdir(KEEP):
        if name.endswith(".ffpkg") or name == "geom.txt":
            os.remove(os.path.join(KEEP, name))
    for img in images:
        if os.path.isfile(img):
            link_or_copy(img, os.path.join(KEEP, os.path.basename(img)))
FSCK = shutil.which("fsck_ffs") or shutil.which("fsck_ffs", path="/sbin:/usr/sbin")
if KEEP or FSCK:
    for name in written:
        link_or_copy(os.path.join(kept, name), os.path.join(out, "write-" + name))
    rc, o = run([GEOM] + list(GEOM_FRAGS))
    check("mp_ufs2geom", rc == 0 and o.count("frags ") == len(GEOM_FRAGS), "rc=%d %s" % (rc, o[-400:]))
    with open(os.path.join(out, "geom.txt"), "w", encoding="utf-8", newline="\n") as f:
        f.write(o.replace("\r\n", "\n"))
    print("images and geom.txt in " + out)

if FSCK:
    spec = importlib.util.spec_from_file_location("ffpkg_freebsd", os.path.join(HERE, "ffpkg_freebsd.py"))
    fb = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(fb)
    if fb.main(out) != 0:
        failures.append("FreeBSD's checks")
elif os.environ.get("MP_REQUIRE_FSCK") == "1":
    check("fsck_ffs is needed (MP_REQUIRE_FSCK=1)", False)
else:
    print("skipped: no fsck_ffs (FreeBSD's checks run in the CI's FreeBSD job)")

print("%d images" % len(images))
if failures:
    print("FAILED: " + ", ".join(failures))
    sys.exit(1)
print("all ok")
