#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
"""MaxPack's PS5 packages through ps5upload's own reader, written apart from MaxPack's.

Usage: check_pkg_ref.py <maxpack> <fpkg_verify> <tree_extract> <workdir>

Builds make_pkg_game.py's game, packs it with --pkg at `stored` and at `balanced`, runs fpkg_verify on each (exit 0; its
report goes to <workdir>/reports/<level>.txt) and tree_extract on each (every file against the game's, by SHA-256, with
D4's exclusions and the rewritten param.json aside, as test_pkg_cli.py). Give NONE for the two tools to stop after the
packages are made (the tools are only built in CI).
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

    # tree_extract: every file of the package as a folder, against the game's
    out = fresh(os.path.join(WORK, "extract_" + level))
    p = subprocess.run([EXTRACT, pkg, out], stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    text = p.stdout.decode("utf-8", "replace")
    print("---- tree_extract %s ----\n%s" % (level, text))
    check("extract_" + level, p.returncode == 0, "rc=%d %s" % (p.returncode, text[-300:]))
    if p.returncode != 0:
        continue
    back = sha_tree(out)
    problems = pc.compare(GAME_HASH, back)  # equality only, so hashes stand in for bytes
    check("files_" + level, not problems, str(problems[:8]))
    check("param_" + level, "sce_sys/param.json" in back and back["sce_sys/param.json"] != GAME_PARAM,
          "param.json missing or not rewritten")
    fresh(out)

fresh(GAME)
print("check_pkg_ref:%d failures" % len(failures))
sys.exit(1 if failures else 0)
