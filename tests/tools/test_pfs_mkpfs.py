#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
"""The .ffpfs and .ffpfsc images through MkPFS 1.1.0 (PSBrew/MkPFS), the tool whose images ShadowMountPlus mounts.

Usage: test_pfs_mkpfs.py <maxpack> <fixtures folder> <temporary folder> [--keep <dir>]

Makes the images test_pfs_ref.py makes (its make_images) and takes those test_ffpfs_write and test_ffpfsc_write
left in <temporary folder>/pfs_write. With `mkpfs` on PATH, for each one: `mkpfs verify <img>` exits 0 and prints
no error; `mkpfs unpack <img> <dir>` (MkPFS 1.1.0's extract) exits 0; the files it gives are exactly maxpack.sums's
stored files plus maxpack.sums, with their sizes and SHA-256 (a volume's from byte 64). For an .ffpfsc, the one
file it gives is the inner .ffpfs, verified and unpacked the same way. With --keep, the images go into <dir> too.
Without mkpfs the test says "skipped" and ends with 0; with MP_REQUIRE_MKPFS=1 (the CI's linux job, where MkPFS is
installed in a venv of its own) that is a failure. MkPFS is never installed by this script.
"""
import hashlib
import importlib.util
import os
import re
import shutil
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location("test_pfs_ref", os.path.join(HERE, "test_pfs_ref.py"))
ref = importlib.util.module_from_spec(spec)
spec.loader.exec_module(ref)
check = ref.check
# MkPFS's summary line; every other line with "error" in it is one
ERRORS_NONE = re.compile(r"\s*Errors:\s+0\s*")


def mkpfs(tool, *args):
    env = dict(os.environ, MKPFS_NO_UTF8="1", MKPFS_NO_COLOR="1")
    p = subprocess.run([tool, *args], stdout=subprocess.PIPE, stderr=subprocess.STDOUT, env=env)
    return p.returncode, p.stdout.decode("utf-8", "replace")


def verify_and_unpack(tool, label, img, out):
    """mkpfs verify and mkpfs unpack of img into out: True when both pass."""
    rc, o = mkpfs(tool, "verify", img)
    errors = [line for line in o.splitlines() if "error" in line.lower() and not ERRORS_NONE.fullmatch(line)]
    ok = check("mkpfs verify " + label, rc == 0 and not errors, "rc=%d %s" % (rc, "\n".join(errors[:10]) or o[-600:]))
    rc, o = mkpfs(tool, "unpack", "--no-progress", img, out)
    return check("mkpfs unpack " + label, rc == 0 and os.path.isdir(out), "rc=%d %s" % (rc, o[-600:])) and ok


def listing(folder):
    """{path: (size, sha256)} of every file under folder, paths with "/"."""
    files = {}
    for d, _, names in os.walk(folder):
        for n in names:
            p = os.path.join(d, n)
            h = hashlib.sha256()
            with open(p, "rb") as f:
                for chunk in iter(lambda f=f: f.read(1 << 20), b""):
                    h.update(chunk)
            files[os.path.relpath(p, folder).replace(os.sep, "/")] = (os.path.getsize(p), h.hexdigest())
    return files


def read_in(folder):
    def read(path):
        with open(os.path.join(folder, *path.split("/")), "rb") as f:
            return f.read()
    return read


def main(argv):
    keep = None
    if "--keep" in argv:
        i = argv.index("--keep")
        keep = argv[i + 1]
        del argv[i:i + 2]
    if len(argv) != 3:
        print("usage: test_pfs_mkpfs.py <maxpack> <fixtures> <tmp> [--keep <dir>]", file=sys.stderr)
        return 2
    exe, fx, tmp = os.path.abspath(argv[0]), argv[1], argv[2]
    tool = shutil.which("mkpfs")
    if not tool and not keep:
        if os.environ.get("MP_REQUIRE_MKPFS") == "1":
            check("mkpfs is needed (MP_REQUIRE_MKPFS=1)", False)
            return 1
        print("skipped: no mkpfs (MkPFS runs in the CI's linux job)")
        return 0

    images = [p for p in ref.make_images(exe, fx, os.path.join(tmp, "pfs_mkpfs"))
              if os.path.isfile(p)] + ref.written_images(tmp)
    if keep:
        shutil.rmtree(keep, ignore_errors=True)
        os.makedirs(keep)
        for img in images:
            shutil.copyfile(img, os.path.join(keep, os.path.basename(img)))
        print("images in " + keep)
    if tool:
        out = os.path.join(tmp, "pfs_mkpfs", "unpacked")
        for k, img in enumerate(images):
            label = os.path.relpath(img, tmp)
            d = os.path.join(out, str(k))
            if not verify_and_unpack(tool, label, img, d):
                continue
            if img.endswith(".ffpfsc"):
                inner = listing(d)
                if not check(label + ": one inner .ffpfs", len(inner) == 1 and next(iter(inner)).endswith(".ffpfs"),
                             "unpacked: %s" % sorted(inner)[:5]):
                    continue
                img, d = os.path.join(d, next(iter(inner))), d + "-inner"
                label += " (inner)"
                if not verify_and_unpack(tool, label, img, d):
                    continue
            files = listing(d)
            bad = ref.match_sums(files, read_in(d))
            check("%s: %d files unpacked, those of maxpack.sums" % (label, len(files)), not bad, "; ".join(bad))
    elif os.environ.get("MP_REQUIRE_MKPFS") == "1":
        check("mkpfs is needed (MP_REQUIRE_MKPFS=1)", False)
    else:
        print("skipped: no mkpfs (MkPFS runs in the CI's linux job)")

    if ref.failures:
        print("FAILED: " + ", ".join(ref.failures))
        return 1
    print("%d images, all ok" % len(images))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
