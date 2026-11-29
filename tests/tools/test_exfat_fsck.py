#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
"""The exFAT images of the engine through the system's own checkers.

Usage: test_exfat_fsck.py <maxpack> <fixtures folder> <temporary folder>

Makes images with the CLI (a fixture game, a folder game, the same in volumes of 256 KiB, a converted
.p5z) and takes the ones test_exfat_write left in <temporary folder>/exfat_write. For each one:
  - tools/exfat_ref.py lists exactly the stored files of maxpack.sums, plus maxpack.sums itself;
  - Linux: fsck.exfat -n gives 0;
  - macOS: hdiutil attach -imagekey diskimage-class=CRawDiskImage -nomount -readonly (a raw image), fsck_exfat
    -n on the device gives 0, hdiutil detach;
  - with MP_MOUNT_EXFAT=1 (Linux): a read-only kernel mount (sudo -n mount), the SHA-256 of every stored
    file read through it equals maxpack.sums, then sudo -n umount.
Without fsck.exfat or fsck_exfat the test is skipped (rc 0); with MP_REQUIRE_FSCK=1 that is a failure.
"""
import hashlib
import os
import re
import shutil
import subprocess
import sys
import tempfile

EXE, FX, TMP = sys.argv[1], sys.argv[2], sys.argv[3]
HERE = os.path.dirname(os.path.abspath(__file__))
REF = os.path.join(os.path.dirname(os.path.dirname(HERE)), "tools", "exfat_ref.py")
failures = []


def check(name, cond, detail=""):
    print(("ok    " if cond else "FAIL  ") + name + ("" if cond else "  " + detail), flush=True)
    if not cond:
        failures.append(name)


def run(args):
    p = subprocess.run(args, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    return p.returncode, p.stdout.decode("utf-8", "replace")


def which(name):
    return shutil.which(name) or shutil.which(name, path="/sbin:/usr/sbin:/usr/local/sbin")


FSCK_LINUX = which("fsck.exfat") if sys.platform.startswith("linux") else None
FSCK_MAC = which("fsck_exfat") if sys.platform == "darwin" else None
if not (FSCK_LINUX or FSCK_MAC):
    if os.environ.get("MP_REQUIRE_FSCK") == "1":
        print("FAIL  fsck.exfat or fsck_exfat is needed (MP_REQUIRE_FSCK=1)")
        sys.exit(1)
    print("skipped: no fsck.exfat or fsck_exfat")
    sys.exit(0)
MOUNT = FSCK_LINUX is not None and os.environ.get("MP_MOUNT_EXFAT") == "1"


def stored_of(img):
    """(kind, size, sha256, path) of every stored line of the image's maxpack.sums."""
    rc, out = run([sys.executable, "-I", REF, "cat", img, "maxpack.sums"])
    lines = out.split("\n")
    rows = []
    for i, line in enumerate(lines):
        if line.startswith("stored\t"):
            n = int(line.split("\t")[1])
            for r in lines[i + 1:i + 1 + n]:
                f = r.split("\t", 4)
                rows.append((f[0], int(f[1]), f[3], f[4]))
            break
    return rows


def ls_check(label, img):
    rows = stored_of(img)
    p = subprocess.run([sys.executable, "-I", REF, "ls", img], stdout=subprocess.PIPE)
    listed = {}
    for line in p.stdout.decode("utf-8").split("\n"):
        if line:
            size, path = line.split("\t", 1)
            listed[path] = int(size)
    want = {path: size for _, size, _, path in rows}
    sums_size = listed.pop("maxpack.sums", None)
    check(label + ": ls", p.returncode == 0 and bool(rows) and sums_size is not None and listed == want,
          "rc=%d only in the image %s, only in the sums %s" % (
              p.returncode, sorted(set(listed) - set(want))[:5], sorted(set(want) - set(listed))[:5]))
    return rows


def fsck_linux(label, img):
    rc, out = run([FSCK_LINUX, "-n", img])
    check(label + ": fsck.exfat -n", rc == 0, "rc=%d %s" % (rc, out[-600:]))


def fsck_mac(label, img):
    # a raw image with a name hdiutil does not know (.exfat) is "not recognized" unless it is told the class
    rc, out = run(["hdiutil", "attach", "-imagekey", "diskimage-class=CRawDiskImage", "-nomount", "-readonly", img])
    dev = None
    for line in out.split("\n"):
        m = re.match(r"(/dev/disk\d+)\b", line)
        if m:
            dev = m.group(1)
            break
    if rc != 0 or not dev:
        check(label + ": hdiutil attach", False, "rc=%d %s" % (rc, out[-400:]))
        return
    try:
        rc, out = run([FSCK_MAC, "-n", dev])
        check(label + ": fsck_exfat -n", rc == 0, "rc=%d %s" % (rc, out[-600:]))
    finally:
        rc, out = run(["hdiutil", "detach", dev])
        if rc != 0:
            run(["hdiutil", "detach", "-force", dev])


def sha_of(path, skip):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        f.seek(skip)
        while True:
            b = f.read(1 << 20)
            if not b:
                break
            h.update(b)
    return h.hexdigest()


def mount_check(label, img, rows):
    mnt = tempfile.mkdtemp(prefix="mp_exfat_")
    rc, out = run(["sudo", "-n", "mount", "-t", "exfat", "-o", "ro,loop", img, mnt])
    if rc != 0:
        check(label + ": mount", False, "rc=%d %s" % (rc, out[-400:]))
        os.rmdir(mnt)
        return
    try:
        bad = []
        for kind, size, sha, path in rows:
            p = os.path.join(mnt, *path.split("/"))
            try:
                # a volume's hash leaves out its 64-byte header
                if os.path.getsize(p) != size or sha_of(p, 64 if kind == "volume" else 0) != sha:
                    bad.append(path)
            except OSError as ex:
                bad.append("%s (%s)" % (path, ex))
        check(label + ": kernel mount, sha256", not bad, "%d wrong: %s" % (len(bad), bad[:5]))
    finally:
        rc, out = run(["sudo", "-n", "umount", mnt])
        check(label + ": umount", rc == 0, out[-300:])
        if rc == 0:
            os.rmdir(mnt)


def all_checks(label, img):
    rows = ls_check(label, img)
    if FSCK_LINUX:
        fsck_linux(label, img)
    else:
        fsck_mac(label, img)
    if MOUNT and rows:
        mount_check(label, img, rows)


os.makedirs(TMP, exist_ok=True)
work = os.path.join(TMP, "exfat_fsck")
shutil.rmtree(work, ignore_errors=True)
os.makedirs(work)
images = []

# A fixture game (long Unicode name, empty file, deep folders, a folder of 200 files)
img = os.path.join(work, "basic.exfat")
rc, out = run([EXE, "pack", os.path.join(FX, "basic.exfat"), "--exfat", "-o", img, "--level", "3"])
check("pack basic", rc == 0 and os.path.isfile(img), "rc=%d %s" % (rc, out[-400:]))
images.append(("basic", img))

# A folder game: 1000 small files, one of 5 MB, accented names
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
img = os.path.join(work, "game.exfat")
rc, out = run([EXE, "pack", game, "--exfat", "-o", img, "--level", "3"])
check("pack game", rc == 0 and os.path.isfile(img), "rc=%d %s" % (rc, out[-400:]))
images.append(("game", img))

# The same in volumes of at most 262208 bytes
img = os.path.join(work, "volumes.exfat")
rc, out = run([EXE, "pack", game, "--exfat", "-o", img, "--level", "3", "--volume-limit", "262208"])
check("pack game in volumes", rc == 0 and os.path.isfile(img), "rc=%d %s" % (rc, out[-400:]))
images.append(("volumes", img))

# A .p5z converted
p5z = os.path.join(work, "game.p5z")
rc, out = run([EXE, "pack", game, "--p5z", "-o", p5z, "--level", "3"])
check("pack game .p5z", rc == 0 and os.path.isfile(p5z), "rc=%d %s" % (rc, out[-400:]))
img = os.path.join(work, "converted.exfat")
rc, out = run([EXE, "pack", p5z, "--exfat", "-o", img])
check("convert .p5z", rc == 0 and os.path.isfile(img), "rc=%d %s" % (rc, out[-400:]))
images.append(("converted", img))

# What test_exfat_write left behind (absent when this test runs alone, as on macOS)
kept = os.path.join(TMP, "exfat_write")
if os.path.isdir(kept):
    for name in sorted(os.listdir(kept)):
        if name.endswith(".exfat"):
            images.append(("write/" + name, os.path.join(kept, name)))

for label, path in images:
    if os.path.isfile(path):
        all_checks(label, path)

print("%d images" % len(images))
if failures:
    print("FAILED: " + ", ".join(failures))
    sys.exit(1)
print("all ok")
