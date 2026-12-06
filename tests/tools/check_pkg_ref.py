#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
"""MaxPack's PS5 packages through ps5upload's own reader, written apart from MaxPack's.

Usage: check_pkg_ref.py <maxpack> <fpkg_verify> <tree_extract> <workdir>

Builds make_pkg_game.py's game, packs it with --pkg at `stored` and at `balanced`, and runs on each package two examples
of phantomptr/ps5upload's ps5upload-fpkg crate at 0341b87 (built from source in CI only; give NONE for both to stop
after the packages are made). What they do, as their source at that commit has it (examples/fpkg_verify.rs and
tree_extract.rs; src/verify.rs, source.rs and pkg_source.rs):

  fpkg_verify <package> [passcode]  verify::verify_package with the debug passcode (none is given here): the FIH, the
      CNT's digests and descriptors, the outer superblock's ICV, every outer block against its imagedigs entry, the
      inode table and every inode's block signatures, uroot's pfs_image.dat and naps_pkg_layout.dat, the inner image
      against its layout descriptor, the outer flat path table and the SI's playgo-chunk.crc. It prints its report
      (kept in <workdir>/reports/<level>.txt); exit 0 when every check holds, 1 when one fails, 2 on a usage error or a
      package it cannot read.
  tree_extract <source> <out-dir>   source::open (a .pkg, by its extension: pkg_source::open with the debug passcode),
      then every file the source lists written under out-dir, then every empty folder it lists; exit 2 on a usage
      error, 1 when the source does not open or a read fails, 101 (a panic) when a file cannot be written or a read
      comes back short.

What tree_extract gives of a package (pkg_source.rs walk_metadata and restore_container_files):
  - every file of the inner image, an empty one too (created with no bytes), but OS junk names (is_junk: .DS_Store,
    Thumbs.db, desktop.ini, ._*, ...; none in this game); and every folder of the image with nothing in it;
  - from the CNT, under sce_sys/ and only where the image lacks the path and the entry is not empty: icon0.png,
    icon0.dds and param.json, the art and the trophy and UDS files (cnt_write.rs PRESENTATION) and the protected NP
    files (PROTECTED: nptitle.dat, uds/npbind.dat, trophy2/npbind.dat). Never the licence pair (entries 0x0400 and
    0x0401) nor the PlayGo tables, "package-level metadata".
So of MaxPack's package of this game it gives exactly: every file of the game but D4's exclusions (pkg_compare.LEFT_OUT)
and sce_sys/license.dat and license.info (carried in the CNT only), byte for byte, param.json rewritten and
sce_sys/icon0.png from the CNT; no PlayGo table, no sce_sys/icon0.dds (its entry is empty: the game has none), and no
empty folder, MaxPack's package having none (its folders come from its files' paths). pkg_compare.compare_ref checks
that set, by SHA-256.
"""
import hashlib
import importlib.util
import os
import shutil
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))


def load(name):
    spec = importlib.util.spec_from_file_location(name, os.path.join(HERE, name + ".py"))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


mk = load("make_pkg_game")
pc = load("pkg_compare")

if len(sys.argv) != 5:
    sys.exit(__doc__)
EXE, VERIFY, EXTRACT, WORK = sys.argv[1:]
EXE = os.path.abspath(EXE)
if "NONE" not in (VERIFY, EXTRACT):
    VERIFY, EXTRACT = os.path.abspath(VERIFY), os.path.abspath(EXTRACT)
failures = []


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


def sha_tree(root):
    out = {}
    for path, data in pc.tree(root).items():
        out[path] = hashlib.sha256(data).hexdigest()
    return out


def empty_dirs(root):
    return [os.path.relpath(d, root).replace(os.sep, "/") for d, dirs, files in os.walk(root)
            if d != root and not dirs and not files]


os.makedirs(WORK, exist_ok=True)
GAME = fresh(os.path.join(WORK, "copper"))
mk.write_game(GAME)
GAME_HASH = sha_tree(GAME)
GAME_PARAM = GAME_HASH["sce_sys/param.json"]
check("game_has_files", len(GAME_HASH) > 2000, str(len(GAME_HASH)))

pkgs = {}
for level in ("stored", "balanced"):
    pkg = fresh(os.path.join(WORK, level, "copper.pkg"))
    os.makedirs(os.path.dirname(pkg))
    p = subprocess.run([EXE, "pack", GAME, "--pkg", "-o", pkg, "--pkg-level", level],
                       stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    ok = p.returncode == 0 and os.path.isfile(pkg) and os.path.getsize(pkg) > 0
    check("pack_" + level, ok, "rc=%d %s" % (p.returncode, p.stderr.decode("utf-8", "replace")[-300:]))
    if ok:
        pkgs[level] = pkg

if VERIFY == "NONE" or EXTRACT == "NONE":
    print("reference tools not given: skipped")
    sys.exit(1 if failures else 0)

reports = os.path.join(WORK, "reports")
os.makedirs(reports, exist_ok=True)
for level, pkg in pkgs.items():
    # fpkg_verify: exit 0 when its report is ok; the report is printed and kept for the CI artifact
    p = subprocess.run([VERIFY, pkg], stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    report = p.stdout.decode("utf-8", "replace")
    with open(os.path.join(reports, level + ".txt"), "w", encoding="utf-8") as f:
        f.write(report)
    print("---- fpkg_verify %s ----\n%s" % (level, report))
    check("verify_" + level, p.returncode == 0, "rc=%d" % p.returncode)

    # tree_extract: the package as a folder, exactly what it must give of the game (see above)
    out = fresh(os.path.join(WORK, "extract_" + level))
    p = subprocess.run([EXTRACT, pkg, out], stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    text = p.stdout.decode("utf-8", "replace")
    print("---- tree_extract %s ----\n%s" % (level, text))
    check("extract_" + level, p.returncode == 0, "rc=%d %s" % (p.returncode, text[-300:]))
    if p.returncode != 0:
        continue
    back = sha_tree(out)
    problems = pc.compare_ref(GAME_HASH, back)  # equality only, so hashes stand in for bytes
    check("files_" + level, not problems, str(problems[:8]))
    check("param_" + level, "sce_sys/param.json" in back and back["sce_sys/param.json"] != GAME_PARAM,
          "param.json missing or not rewritten")
    check("empty_" + level, back.get("data/empty.bin") == hashlib.sha256(b"").hexdigest(), "data/empty.bin")
    folders = empty_dirs(out)
    check("no_empty_folders_" + level, not folders, str(folders[:8]))
    fresh(out)

fresh(GAME)
print("check_pkg_ref:%d failures" % len(failures))
sys.exit(1 if failures else 0)
