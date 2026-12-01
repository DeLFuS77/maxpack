#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
"""The .ffpkg images of the engine through FreeBSD's own tools (run as root on FreeBSD 14.3).

Usage: ffpkg_freebsd.py <dir>

<dir> is what test_ffpkg_fsck.py --keep leaves: MaxPack .ffpkg images and geom.txt. For each *.ffpkg
(reference.ffpkg aside):
  - mdconfig -a -t vnode -o readonly -S 4096 -f <img>;
  - fsck_ffs -n -f /dev/<md>: rc 0, its output has "** Phase 5" and no line with "?" (a question);
  - dumpfs: bsize, fsize, frag, minfree, optim, maxcontig, contigsumsize, maxbpg, avgfilesize, avgfpdir,
    sbsize and nindir equal those of `newfs -O 2 -b 65536 -f 65536 -m 0 -S 4096` on a device of the same
    size; sblkno 2, cblkno 3, iblkno 4, ipg = roundup(ceil(fpg/2), 256), dblkno = 4 + ipg/256, and size
    (frags) x 65536 is the file's size. Only geometry: newfs turns soft updates and check hashes on for
    UFS2, and a MaxPack image has neither (fs_flags 0);
  - mount -t ufs -o ro /dev/<md> /mnt/ffpkg: the regular files are exactly maxpack.sums's stored paths
    plus maxpack.sums, each with its size and SHA-256 (a volume from byte 64); umount, mdconfig -d.
At least one image must have 2 or more cylinder groups and a file past the single-indirect block.

For each size in geom.txt (the lines mp_ufs2geom prints) it newfs's a sparse file of that size and checks
that dumpfs gives the same fields. Then it builds reference.ffpkg: newfs (soft updates turned off with
tunefs -n disable), with a MaxPack image's files copied in by cp -Rp, and checks it as above, for the
console's tests. It writes nothing but under <dir> and /mnt/ffpkg.
"""
import hashlib
import os
import shutil
import subprocess
import sys

BS = 65536
NEWFS = ["newfs", "-O", "2", "-b", "65536", "-f", "65536", "-m", "0", "-S", "4096"]
SAME_AS_NEWFS = ("bsize", "fsize", "frag", "minfree", "optim", "maxcontig", "contigsumsize", "maxbpg",
                 "avgfilesize", "avgfpdir", "sbsize", "nindir")
# what dumpfs prints of the superblock that these checks read (each key's first appearance)
DUMPFS_KEYS = set(SAME_AS_NEWFS) | {"ncg", "size", "fpg", "ipg", "cgsize", "sblkno", "cblkno", "iblkno",
                                     "dblkno"}
MNT = "/mnt/ffpkg"
DOUBLE_INDIRECT = (12 + BS // 8) * BS   # a file larger than this has a double-indirect block
failures = []


def check(name, cond, detail=""):
    print(("ok    " if cond else "FAIL  ") + name + ("" if cond else "  " + detail), flush=True)
    if not cond:
        failures.append(name)
    return cond


def run(args):
    p = subprocess.run(args, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    return p.returncode, p.stdout.decode("utf-8", "replace")


def parse_dumpfs(text):
    """The superblock fields of dumpfs's output: {key: value}, minfree without its "%"."""
    vals = {}
    for line in text.split("\n"):
        if line.startswith("cs[]"):
            break   # the groups' counts, then the groups
        if line.startswith(("magic", "last ", "superblock location", "flags", "check hashes", "fsmnt",
                            "volname")):
            continue
        toks = line.split()
        for i in range(len(toks) - 1):
            if toks[i] in DUMPFS_KEYS and toks[i] not in vals:
                vals[toks[i]] = toks[i + 1].rstrip("%")
    return vals


def parse_geom(text):
    """mp_ufs2geom's output: [(frags, {key: value})]."""
    out = []
    for line in text.split("\n"):
        f = line.split()
        if len(f) != 2:
            continue
        if f[0] == "frags":
            out.append((int(f[1]), {}))
        elif out:
            out[-1][1][f[0]] = f[1]
    return out


def parse_sums(data):
    """(kind, size, sha256, path) of every stored line of maxpack.sums (bytes)."""
    lines = data.decode("utf-8").split("\n")
    for i, line in enumerate(lines):
        if line.startswith("stored\t"):
            n = int(line.split("\t")[1])
            rows = []
            for r in lines[i + 1:i + 1 + n]:
                f = r.split("\t", 4)
                rows.append((f[0], int(f[1]), f[3], f[4]))
            return rows
    return []


def expected_ipg(fpg):
    return (-(-fpg // 2) + 255) // 256 * 256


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


def tree_check(label, root, rows):
    """The regular files under root against maxpack.sums's stored rows: (ok, largest file size)."""
    found = {}
    others = []
    broot = os.fsencode(root)
    for d, dirs, files in os.walk(broot):
        for name in files:
            p = os.path.join(d, name)
            rel = os.path.relpath(p, broot).replace(os.sep.encode(), b"/")
            if os.path.isfile(p) and not os.path.islink(p):
                found[rel] = os.path.getsize(p)
            else:
                others.append(rel)
    want = {path.encode("utf-8"): (kind, size, sha) for kind, size, sha, path in rows}
    sums = found.pop(b"maxpack.sums", None)
    check(label + ": files are maxpack.sums's", bool(rows) and sums is not None and set(found) == set(want)
          and not others, "only in the image %s, only in the sums %s, not regular %s" % (
              sorted(set(found) - set(want))[:5], sorted(set(want) - set(found))[:5], others[:5]))
    bad = []
    for path, (kind, size, sha) in sorted(want.items()):
        if path not in found:
            continue
        p = os.path.join(broot, *path.split(b"/"))
        # a volume's hash leaves out its 64-byte header
        if found[path] != size or sha_of(p, 64 if kind == "volume" else 0) != sha:
            bad.append(path)
    check(label + ": size and sha256 through the kernel", not bad, "%d wrong: %s" % (len(bad), bad[:5]))
    return max(list(found.values()) + [0])


class Md:
    """A file attached as a memory disk (vnode), detached on exit."""

    def __init__(self, label, path, readonly):
        args = ["mdconfig", "-a", "-t", "vnode"] + (["-o", "readonly"] if readonly else [])
        rc, out = run(args + ["-S", "4096", "-f", os.path.abspath(path)])
        self.unit = out.strip() if rc == 0 else None
        check(label + ": mdconfig -a", self.unit is not None and self.unit.startswith("md"),
              "rc=%d %s" % (rc, out[-300:]))
        self.dev = "/dev/" + self.unit if self.unit else None

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        if self.unit:
            rc, out = run(["mdconfig", "-d", "-u", self.unit])
            check("mdconfig -d " + self.unit, rc == 0, out[-300:])


def dumpfs(label, dev):
    rc, out = run(["dumpfs", dev])
    vals = parse_dumpfs(out)
    check(label + ": dumpfs", rc == 0 and DUMPFS_KEYS <= set(vals),
          "rc=%d missing %s %s" % (rc, sorted(DUMPFS_KEYS - set(vals)), out[-300:]))
    return vals


def newfs_file(label, path, size):
    """A sparse file of size bytes with newfs's file system on it; its dumpfs fields."""
    with open(path, "wb") as f:
        f.truncate(size)
    vals = {}
    with Md(label, path, False) as md:
        if md.dev:
            rc, out = run(NEWFS + [md.dev])
            if check(label + ": newfs", rc == 0, "rc=%d %s" % (rc, out[-400:])):
                vals = dumpfs(label, md.dev)
    return vals


_newfs_of_size = {}


def newfs_reference(size, tmp):
    if size not in _newfs_of_size:
        path = os.path.join(tmp, "newfs.img")
        _newfs_of_size[size] = newfs_file("newfs of %d bytes" % size, path, size)
        os.remove(path)
    return _newfs_of_size[size]


def mounted(label, dev, where, ro=True):
    rc, out = run(["mount", "-t", "ufs"] + (["-o", "ro"] if ro else []) + [dev, where])
    return check(label + ": mount" + (" -o ro" if ro else ""), rc == 0, "rc=%d %s" % (rc, out[-300:]))


def unmount(label, where):
    rc, out = run(["umount", where])
    check(label + ": umount", rc == 0, out[-300:])


def image_checks(label, img, tmp):
    """Every check of one image; True when it has several groups and a double-indirect file."""
    size = os.path.getsize(img)
    big = False
    with Md(label, img, True) as md:
        if not md.dev:
            return False
        rc, out = run(["fsck_ffs", "-n", "-f", md.dev])
        asked = [line for line in out.split("\n") if "?" in line]
        check(label + ": fsck_ffs -n -f", rc == 0 and "** Phase 5" in out and not asked,
              "rc=%d %s" % (rc, "\n".join(asked[:10]) or out[-800:]))
        g = dumpfs(label, md.dev)
        ref = newfs_reference(size, tmp)
        if DUMPFS_KEYS <= set(g) and ref:
            diff = [(k, g[k], ref.get(k)) for k in SAME_AS_NEWFS if g[k] != ref.get(k)]
            check(label + ": geometry as newfs's", not diff, "(field, image, newfs): %s" % diff)
            fpg = int(g["fpg"])
            want = {"sblkno": 2, "cblkno": 3, "iblkno": 4, "ipg": expected_ipg(fpg),
                    "dblkno": 4 + expected_ipg(fpg) // 256}
            diff = [(k, g[k], v) for k, v in want.items() if int(g[k]) != v]
            check(label + ": sblkno, cblkno, iblkno, ipg and dblkno", not diff, "(field, image, wanted): %s" % diff)
            check(label + ": size in frags", int(g["size"]) * BS == size, "%s frags, %d bytes" % (g["size"], size))
            ncg = int(g["ncg"])
        else:
            ncg = 0
        if mounted(label, md.dev, MNT):
            try:
                with open(os.path.join(MNT, "maxpack.sums"), "rb") as f:
                    rows = parse_sums(f.read())
            except OSError as ex:
                rows = []
                check(label + ": maxpack.sums", False, str(ex))
            try:
                largest = tree_check(label, MNT, rows)
                big = ncg >= 2 and largest > DOUBLE_INDIRECT
            finally:
                unmount(label, MNT)
    return big


def geom_checks(d, tmp):
    path = os.path.join(d, "geom.txt")
    try:
        with open(path, "r", encoding="utf-8") as f:
            sizes = parse_geom(f.read())
    except OSError as ex:
        check("geom.txt", False, str(ex))
        return
    check("geom.txt has sizes", bool(sizes))
    for frags, want in sizes:
        label = "geometry of %d frags" % frags
        img = os.path.join(tmp, "geom.img")
        got = newfs_file(label, img, frags * BS)
        os.remove(img)
        if got:
            diff = [(k, v, got.get(k)) for k, v in sorted(want.items()) if got.get(k) != v]
            check(label + ": mp_ufs2geom = newfs", not diff, "(field, mp_ufs2geom, newfs): %s" % diff)


def reference(d, images, tmp):
    """reference.ffpkg: newfs's file system of the size of one MaxPack image, with its files."""
    names = [n for n in images if n == "game.ffpkg"] or images
    src = os.path.join(d, names[0])
    out = os.path.join(d, "reference.ffpkg")
    if os.path.exists(out):
        os.remove(out)
    with open(out, "wb") as f:
        f.truncate(os.path.getsize(src))
    ref_mnt = os.path.join(tmp, "reference")
    os.makedirs(ref_mnt)
    ok = False
    with Md("reference", out, False) as rmd, Md("reference source " + names[0], src, True) as smd:
        if rmd.dev and smd.dev:
            rc, o = run(NEWFS + [rmd.dev])
            ok = check("reference: newfs", rc == 0, "rc=%d %s" % (rc, o[-400:]))
            rc, o = run(["tunefs", "-n", "disable", rmd.dev])
            ok = check("reference: tunefs -n disable", rc == 0, "rc=%d %s" % (rc, o[-400:])) and ok
            if ok and mounted("reference", rmd.dev, ref_mnt, ro=False):
                try:
                    if mounted("reference source", smd.dev, MNT):
                        try:
                            # a source ending in / copies its contents (BSD cp)
                            rc, o = run(["cp", "-Rp", MNT + "/", ref_mnt])
                            ok = check("reference: cp -Rp", rc == 0, "rc=%d %s" % (rc, o[-400:]))
                        finally:
                            unmount("reference source", MNT)
                finally:
                    unmount("reference", ref_mnt)
    if ok:
        image_checks("reference", out, tmp)
    else:
        os.remove(out)


def main(d):
    if os.geteuid() != 0:
        print("FAIL  ffpkg_freebsd.py runs as root (mdconfig, mount)")
        return 1
    images = sorted(n for n in os.listdir(d) if n.endswith(".ffpkg") and n != "reference.ffpkg")
    check("images to check", bool(images), d)
    tmp = os.path.join(d, "freebsd-tmp")
    shutil.rmtree(tmp, ignore_errors=True)
    os.makedirs(tmp)
    os.makedirs(MNT, exist_ok=True)
    big = False
    for name in images:
        big = image_checks(name, os.path.join(d, name), tmp) or big
    check("an image of several groups with a double-indirect file", big)
    geom_checks(d, tmp)
    if images:
        reference(d, images, tmp)
    shutil.rmtree(tmp, ignore_errors=True)
    print("%d images" % len(images))
    if failures:
        print("FAILED: " + ", ".join(failures))
        return 1
    print("all ok")
    return 0


if __name__ == "__main__":
    if len(sys.argv) != 2:
        print("usage: ffpkg_freebsd.py <dir>", file=sys.stderr)
        sys.exit(2)
    sys.exit(main(sys.argv[1]))
