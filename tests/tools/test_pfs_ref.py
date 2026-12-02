#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
"""The .ffpfs and .ffpfsc images read by tools/pfs_ref.py, a PFS reader that shares no code with the engine.

Usage: test_pfs_ref.py <maxpack> <fixtures folder> <temporary folder>

Makes the images of docs/pfs-image.md's "What the CI checks" with the CLI (make_images, which test_pfs_mkpfs.py
uses too): a fixture game into an .ffpfs and an .ffpfsc; a folder game with 3,000 files in its root folder (its
entries cross a 64 KiB block), a 5 MB file, empty files, a 64 KiB file and the names AB and B#, whose paths share
the hash 0xb890; the same in volumes of 256 KiB (--volume-limit 262208); a .p5z of it converted to .ffpfs, and the
.ffpfsc made from that .p5z. For each of them and each image test_ffpfs_write and test_ffpfsc_write left in
<temporary folder>/pfs_write, `pfs_ref.py ls` must list exactly maxpack.sums's stored files plus maxpack.sums, with
their sizes and SHA-256 (a volume's from byte 64); the game's has its root entries past 64 KiB and a
collision_resolver. A changed byte of a file or of a PFSC block shows, and make_pfs.py's damaged images are refused
(rc 1). MkPFS's own images of tests/data must list as the engine reads them: the file count of `maxpack info --json`
and each file's bytes through mp_cat (built next to maxpack); the two holding an exFAT or UFS2 image say so (rc 3).
"""
import hashlib
import importlib.util
import json
import os
import shutil
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
PFS_REF = os.path.join(HERE, "..", "..", "tools", "pfs_ref.py")
spec = importlib.util.spec_from_file_location("pfs_ref", PFS_REF)
pfs_ref = importlib.util.module_from_spec(spec)
spec.loader.exec_module(pfs_ref)
ROOT_FILES = 3000
failures = []


def check(name, cond, detail=""):
    print(("ok    " if cond else "FAIL  ") + name + ("" if cond else "  " + detail), flush=True)
    if not cond:
        failures.append(name)
    return cond


def run(argv):
    p = subprocess.run(argv, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    return p.returncode, p.stdout, p.stderr.decode("utf-8", "replace")


def ref_ls(img):
    """pfs_ref.py ls: rc, {path: (size, sha256)}, stderr."""
    rc, out, err = run([sys.executable, "-I", PFS_REF, "ls", img])
    files = {}
    for line in out.decode("utf-8").splitlines() if rc == 0 else []:
        size, sha, path = line.split("\t", 2)
        files[path] = (int(size), sha)
    return rc, files, err


def ref_cat(img, path):
    rc, out, _ = run([sys.executable, "-I", PFS_REF, "cat", img, path])
    return out if rc == 0 else None


def parse_sums(data):
    """maxpack.sums's stored records, {path: (kind, size, sha256)}; None when it does not parse or its end hash
    does not match."""
    try:
        cut = data.rindex(b"\nend\t") + 1
        if data[cut + 4:] != hashlib.sha256(data[:cut]).hexdigest().encode() + b"\n":
            return None
        lines = data[:cut].decode("utf-8").split("\n")
        if lines[0] != "maxpack.sums 1":
            return None
        i = next(k for k, line in enumerate(lines) if line.startswith("stored\t"))
        rows = [r.split("\t", 4) for r in lines[i + 1:i + 1 + int(lines[i].split("\t")[1])]]
        return {r[4]: (r[0], int(r[1]), r[3]) for r in rows}
    except (ValueError, IndexError, StopIteration):
        return None


def match_sums(files, read):
    """What differs between a listing {path: (size, sha256)} and the maxpack.sums it holds (read(path) gives a
    file's bytes): a list of problems, empty when they agree."""
    data = read("maxpack.sums") if "maxpack.sums" in files else None
    sums = parse_sums(data) if data is not None else None
    if sums is None:
        return ["no maxpack.sums that parses"]
    bad = []
    want = set(sums) | {"maxpack.sums"}
    for p in sorted(want - set(files))[:5]:
        bad.append("missing: " + p)
    for p in sorted(set(files) - want)[:5]:
        bad.append("not in maxpack.sums: " + p)
    if files["maxpack.sums"] != (len(data), hashlib.sha256(data).hexdigest()):
        bad.append("maxpack.sums: its listing is not its bytes")
    for p, (kind, size, sha) in sorted(sums.items()):
        if p not in files:
            continue
        got = files[p]
        if kind == "volume":   # the SHA-256 from byte 64, after the volume's header
            body = read(p)
            got = (got[0], hashlib.sha256(body[64:]).hexdigest() if body is not None else "")
        if got != (size, sha):
            bad.append("%s: %s, maxpack.sums says %s" % (p, got, (size, sha)))
    return bad[:10]


def pack(exe, label, src, out, *more):
    rc, so, err = run([exe, "pack", src, "--" + out.rsplit(".", 1)[1], "-o", out] + list(more))
    check("pack " + label, rc == 0 and os.path.isfile(out), "rc=%d %s %s" % (rc, so[-300:], err[-400:]))
    return out


def write(path, data):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "wb") as f:
        f.write(data)


def make_game(game):
    """The folder game: eboot.bin and param.json, 3,000 small files in the root folder, AB and B# (one path hash),
    a 5 MB file that does not compress, two empty files and one of 64 KiB."""
    write(os.path.join(game, "eboot.bin"), b"\x7fELF" + bytes(range(256)) * 40)
    write(os.path.join(game, "sce_sys", "param.json"),
          b'{"titleId":"PPSA01234","contentVersion":"01.000.000","localizedParameters":'
          b'{"defaultLanguage":"en-US","en-US":{"titleName":"Copper Vale"}}}')
    for i in range(ROOT_FILES):
        write(os.path.join(game, "f%04d.bin" % i), b"%d " % i * (1 + i % 50))
    write(os.path.join(game, "AB"), b"one path hash")
    write(os.path.join(game, "B#"), b"the same path hash")
    block, big = hashlib.sha256(b"seed").digest(), bytearray()
    for _ in range(5 * 1024 * 1024 // 32):
        block = hashlib.sha256(block).digest()
        big += block
    write(os.path.join(game, "big.bin"), bytes(big))
    write(os.path.join(game, "sub", "empty0.bin"), b"")
    write(os.path.join(game, "sub", "empty1.bin"), b"")
    write(os.path.join(game, "sub", "k64.bin"), bytes(range(256)) * 256)


def make_images(exe, fx, work):
    """The images of "What the CI checks", made with the CLI in work (emptied first): their paths."""
    shutil.rmtree(work, ignore_errors=True)
    os.makedirs(work)
    game = os.path.join(work, "game")
    make_game(game)
    # the root files, AB, B# and sub/ stay loose in the .ffpfs: the root folder's entries pass 64 KiB, the path
    # table has its shared hash; big.bin goes into the packs
    loose = ["--keep-loose", "f*.bin", "--keep-loose", "AB", "--keep-loose", "B#", "--keep-loose", "sub/*"]
    p5z = pack(exe, "game .p5z", game, os.path.join(work, "game.p5z"), "--level", "3")
    return [
        pack(exe, "basic.exfat .ffpfs", os.path.join(fx, "basic.exfat"), os.path.join(work, "basic.ffpfs"),
             "--level", "3"),
        # basic.exfat's game without its name that is not ASCII, which a PFS image MaxPack writes cannot hold
        pack(exe, "pfsgame.exfat .ffpfsc", os.path.join(fx, "pfsgame.exfat"), os.path.join(work, "basic.ffpfsc")),
        pack(exe, "game .ffpfs", game, os.path.join(work, "game.ffpfs"), "--level", "3", *loose),
        pack(exe, "game .ffpfs in volumes", game, os.path.join(work, "volumes.ffpfs"), "--level", "3",
             "--volume-limit", "262208", *loose),
        pack(exe, ".p5z to .ffpfs", p5z, os.path.join(work, "converted.ffpfs")),
        pack(exe, ".p5z to .ffpfsc", p5z, os.path.join(work, "game.ffpfsc")),
    ]


def written_images(tmp):
    """The images test_ffpfs_write and test_ffpfsc_write left in <tmp>/pfs_write (all valid: their damaged copies
    are in pfs_damage)."""
    kept = os.path.join(tmp, "pfs_write")
    names = sorted(os.listdir(kept)) if os.path.isdir(kept) else []
    return [os.path.join(kept, n) for n in names if n.endswith((".ffpfs", ".ffpfsc"))]


def file_offset(img, path):
    """Where a file of an .ffpfs starts (its inode's first block, read with pfs_ref.py's classes)."""
    pfs = pfs_ref.Pfs(pfs_ref.FileView(img))
    pfs.v.f.close()
    return pfs.inode(pfs.files[path])[5][0] * pfs.bs


def super_root(img):
    """The names in the super-root of the image holding the game."""
    pfs = pfs_ref.Pfs(pfs_ref.FileView(img)).game()
    return [name for _, _, name in pfs.entries(pfs.sroot, "(super-root)")]


def flip(path, off):
    with open(path, "r+b") as f:
        f.seek(off)
        b = f.read(1)
        f.seek(off)
        f.write(bytes([b[0] ^ 0xFF]))


def entries_bytes(names):
    """The bytes of a folder's entries: `.`, `..` and the names, each (16 + length + 1 + 7) & ~7."""
    return sum((16 + len(n) + 1 + 7) & ~7 for n in [".", ".."] + names)


def main(argv):
    if len(argv) != 3:
        print("usage: test_pfs_ref.py <maxpack> <fixtures> <tmp>", file=sys.stderr)
        return 2
    exe, fx, tmp = os.path.abspath(argv[0]), argv[1], argv[2]
    cat = os.path.join(os.path.dirname(exe), "mp_cat" + (".exe" if os.name == "nt" else ""))
    made = make_images(exe, fx, os.path.join(tmp, "pfs_ref"))
    written = written_images(tmp)
    check("pfs_write has the images of test_ffpfs_write and test_ffpfsc_write",
          any(p.endswith(".ffpfs") for p in written) and any(p.endswith(".ffpfsc") for p in written),
          "images there: %s" % [os.path.basename(p) for p in written])

    for img in made + written:
        if not os.path.isfile(img):
            continue
        rc, files, err = ref_ls(img)
        label = os.path.relpath(img, tmp)
        if check("ls " + label, rc == 0 and files, "rc=%d %s" % (rc, err[-400:])):
            bad = match_sums(files, lambda p, img=img: ref_cat(img, p))
            check("%s: %d files, those of maxpack.sums" % (label, len(files)), not bad, "; ".join(bad))
        if os.path.basename(img) in ("game.ffpfs", "game.ffpfsc"):
            root = [p for p in files if "/" not in p]
            check(label + ": the root folder's entries cross a 64 KiB block",
                  sum(p.startswith("f") for p in root) == ROOT_FILES and "AB" in root and "B#" in root
                  and entries_bytes(root + ["sce_sys", "sub"]) > 65536, "root: %d names" % len(root))
            names = super_root(img) if rc == 0 else []
            check(label + ": a collision_resolver (AB and B#)", "collision_resolver" in names, "%s" % names)

    # A changed byte is seen: in a file of an .ffpfs (a SHA-256 that is not maxpack.sums's), and in a PFSC block
    # of an .ffpfsc (a block that does not inflate)
    dmg = os.path.join(tmp, "pfs_ref", "damaged")
    os.makedirs(dmg)
    img = os.path.join(dmg, "basic.ffpfs")
    shutil.copyfile(made[0], img)
    flip(img, file_offset(img, "eboot.bin") + 5)
    rc, files, err = ref_ls(img)
    bad = match_sums(files, lambda p: ref_cat(img, p)) if rc == 0 else []
    check("a changed byte of eboot.bin is seen", any(b.startswith("eboot.bin:") for b in bad),
          "rc=%d %s %s" % (rc, bad, err[-300:]))
    img = os.path.join(dmg, "basic.ffpfsc")
    shutil.copyfile(made[1], img)
    with open(img, "rb") as f:   # the PFSC stream at the outer image's block 6, its first block at table[0]
        f.seek(6 * 65536 + 0x18)
        table = int.from_bytes(f.read(8), "little")
        f.seek(6 * 65536 + table)
        start = int.from_bytes(f.read(8), "little")
    flip(img, 6 * 65536 + start + 100)
    rc, files, err = ref_ls(img)
    check("a changed byte of a PFSC block is seen", rc == 1 and "PFSC block 0" in err, "rc=%d %s" % (rc, err[-300:]))
    # make_pfs.py's damaged images (gen_images) are refused
    damaged = sorted(n for n in os.listdir(fx) if n.endswith((".bad.ffpfs", ".bad.ffpfsc")))
    taken = [n for n in damaged if ref_ls(os.path.join(fx, n))[0] != 1]
    check("%d damaged PFS images refused" % len(damaged), damaged and not taken, "taken: %s" % taken)

    # MkPFS's images: as the engine reads them
    for name in ("mkpfs_plain.ffpfs", "mkpfs_raw.ffpfs", "mkpfs_pfs.ffpfsc"):
        img = os.path.join(fx, name)
        rc, files, err = ref_ls(img)
        rci, so, erri = run([exe, "info", "--json", img])
        try:
            count = json.loads(so)["files"] if rci == 0 else -1
        except (ValueError, KeyError):
            count = -1
        check(name + ": as many files as info --json says", rc == 0 and len(files) == count > 0,
              "rc=%d/%d ref %d, info %d %s %s" % (rc, rci, len(files), count, err[-300:], erri[-300:]))
        differ = []
        for p, (size, sha) in sorted(files.items()):
            rcc, data, _ = run([cat, img, p])
            if rcc != 0 or (len(data), hashlib.sha256(data).hexdigest()) != (size, sha):
                differ.append(p)
        check(name + ": every file as the engine reads it", rc == 0 and not differ, "differ: %s" % differ[:5])
    for name, inner in (("mkpfs_exfat.ffpfsc", "exfat"), ("mkpfs_ufs2.ffpfsc", "ufs2")):
        rc, files, err = ref_ls(os.path.join(fx, name))
        check(name + ": inner " + inner, rc == 3 and ("inner " + inner) in err, "rc=%d %s" % (rc, err[-300:]))

    if failures:
        print("FAILED: " + ", ".join(failures))
        return 1
    print("all ok")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
