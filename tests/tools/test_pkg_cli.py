#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
"""Command-line tests for pack --pkg (a PS5 debug package the console installs), on make_pkg_game.py's Copper Vale.

Usage: test_pkg_cli.py <maxpack> <temporary folder> [--keep <folder>]

--keep leaves the stored and the balanced package of the game in <folder>/stored/copper.pkg and
<folder>/balanced/copper.pkg (for the CI job that checks them elsewhere).
"""
import importlib.util
import json
import os
import shutil
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location("make_pkg_game", os.path.join(HERE, "make_pkg_game.py"))
mk = importlib.util.module_from_spec(spec)
spec.loader.exec_module(mk)

args = sys.argv[1:]
KEEP = None
if "--keep" in args:
    i = args.index("--keep")
    KEEP = args[i + 1]
    del args[i:i + 2]
EXE, TMP = args[0], args[1]
failures = []

# Files a package makes itself: its PlayGo tables stand in for the game's own, its art for the game's DDS
GENERATED = ("sce_sys/playgo-chunk.dat", "sce_sys/playgo-hash-table.dat", "sce_sys/playgo-ficm.dat",
             "sce_sys/playgo-scenario.json")
MAYBE_ART = ("sce_sys/icon0.png", "sce_sys/icon0.dds")
LEFT_OUT = ("entitlements.txt", "sce_sys/playgo-chunk.dat", "Game/Saved/Config/x.ini", "fakelib/libSceAmpr.sprx")


def run(*a, stdin=None):
    p = subprocess.run([EXE, *a], stdin=stdin, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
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
    out = []
    for line in text.splitlines():
        try:
            out.append(json.loads(line))
        except ValueError:
            pass
    return out


def result_of(so):
    evs = json_lines(so)
    return evs[-1] if evs and evs[-1].get("event") == "result" else {}


def tree(root):
    out = {}
    for d, _, files in os.walk(root):
        for f in files:
            p = os.path.join(d, f)
            with open(p, "rb") as fh:
                out[os.path.relpath(p, root).replace(os.sep, "/")] = fh.read()
    return out


def compare(back):
    """What differs between the game's files and a package's (read back): D4's exclusions must be absent (the AMPR
    emulator among them, and any ampr_* file), the generated PlayGo chunk table is not the game's own, and every other
    file is the game's byte for byte but param.json (rewritten) and the art the package may add; dates are not compared."""
    wrong = []
    for path, data in GAME_FILES.items():
        if path in LEFT_OUT:
            if path in GENERATED:
                if path in back and back[path] == data:
                    wrong.append("the game's own: " + path)
            elif path in back:
                wrong.append("left in: " + path)
        elif path == "sce_sys/param.json":
            continue
        elif path not in back:
            wrong.append("missing: " + path)
        elif back[path] != data:
            wrong.append("differs: " + path)
    wrong += ["ampr leaked: " + p for p in back if os.path.basename(p).lower().startswith("ampr_")
              or p.lower() == "fakelib/libsceampr.sprx"]
    wrong += ["extra: " + p for p in back if p not in GAME_FILES and p not in GENERATED and p not in MAYBE_ART]
    if back.get("fakelib/libSceAgc.sprx") != GAME_FILES["fakelib/libSceAgc.sprx"]:
        wrong.append("fakelib/libSceAgc.sprx not kept whole")
    return wrong


def size(p):
    return os.path.getsize(p) if os.path.isfile(p) else -1


def leftovers(stem_path):
    """Anything a failed pack left beside -o (the package or its .maxpack-tmp)."""
    d, n = os.path.split(stem_path)
    return [f for f in os.listdir(d) if f.startswith(os.path.splitext(n)[0])]


os.makedirs(TMP, exist_ok=True)
GAME = fresh(os.path.join(TMP, "copper"))
mk.write_game(GAME)
GAME_FILES = tree(GAME)
check("game_has_files", len(GAME_FILES) > 2000 and GAME_FILES["sce_sys/keystone"][:8] == b"keystone"
      and len(GAME_FILES["sce_sys/license.dat"]) == 1024, str(len(GAME_FILES)))

# ---- cli_sources: a folder, a .p5z and an .exfat each become a package, and a package is a source -------------------
p5z = fresh(os.path.join(TMP, "copper.p5z"))
rc1, _, e1 = run("pack", GAME, "--p5z", "-o", p5z, "--level", "3")
# an .exfat of the game with fakelib/libSceAmpr.sprx fails its own maxpack.sums check as a source, so its game lacks it
noampr = fresh(os.path.join(TMP, "copper_noampr"))
os.makedirs(noampr)
mk.write_game(noampr, "no_ampr")
exf = fresh(os.path.join(TMP, "copper.exfat"))
rc2, _, e2 = run("pack", noampr, "--exfat", "-o", exf, "--threads", "2")
check("sources_made", rc1 == 0 and rc2 == 0 and os.path.isfile(p5z) and os.path.isfile(exf), e1[-300:] + e2[-300:])

params = {}
for label, src in (("folder", GAME), ("p5z", p5z), ("exfat", exf)):
    pkg = fresh(os.path.join(TMP, "from_" + label + ".pkg"))
    rc, so, err = run("pack", src, "--pkg", "-o", pkg, "--pkg-level", "fast", "--progress", "json")
    res = result_of(so)
    check("sources_pack_" + label, rc == 0 and res.get("ok") is True and os.path.isfile(pkg)
          and res.get("output_size") == size(pkg) and res.get("title_id") == mk.TITLE_ID,
          "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
    rc, so, err = run("info", "--json", pkg)
    try:
        kind = json.loads(so.strip().splitlines()[-1]).get("kind") if rc == 0 else None
    except (ValueError, IndexError):
        kind = None
    check("sources_info_" + label, kind == "fpkg", "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
    # a package is a source: its game's files, none packed, in a .ffpfsc, read back with unpack --original
    fc = fresh(os.path.join(TMP, "from_" + label + ".ffpfsc"))
    rc, so, err = run("pack", pkg, "--ffpfsc", "-o", fc, "--threads", "2")
    check("sources_pkg_to_ffpfsc_" + label, rc == 0 and os.path.isfile(fc), "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
    out = fresh(os.path.join(TMP, "back_" + label))
    rc, so, err = run("unpack", fc, "--original", "-o", out)
    back = tree(out) if rc == 0 else {}
    check("sources_unpack_" + label, rc == 0 and len(back) > 2000, "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
    problems = compare(back)
    check("sources_files_" + label, not problems, str(problems[:6]))
    pj = back.get("sce_sys/param.json", b"")
    params[label] = pj
    try:
        pd = json.loads(pj.decode("utf-8"))
    except ValueError:
        pd = {}
    check("sources_param_" + label, pj != GAME_FILES["sce_sys/param.json"] and pd.get("contentId") == mk.CID
          and pd.get("titleId") == mk.TITLE_ID and pd.get("applicationDrmType") == "standard"
          and pd.get("versionFileUri") == "" and "originContentVersion" not in pd, pj[:300].decode("latin-1"))
    for p in (pkg, fc, out):
        fresh(p)
check("sources_param_same", len(set(params.values())) == 1 and b"" not in params.values(), str(len(set(params.values()))))
for p in (p5z, exf, noampr):
    fresh(p)

# a game packed by another tool-shaped source: the engine's own --folder packing (zstd packs, ampr_emu.index and a
# runtime, fakelib/libSceAmpr.sprx among them) is a source whose original files are what the package holds
rt = os.path.join(TMP, "runtime.sprx")
with open(rt, "wb") as f:
    f.write(mk.SELF + b"fake runtime for the test\x00" * 40)
packed = fresh(os.path.join(TMP, "packed"))
rc, so, err = run("pack", GAME, "-o", packed, "--folder", "--level", "3", "--runtime", rt)
ampr = [p for p in tree(packed) if os.path.basename(p).startswith("ampr_")] if rc == 0 else []
check("packed_source_made", rc == 0 and ampr and os.path.isfile(os.path.join(packed, "fakelib", "libSceAmpr.sprx")),
      "rc=%d %s %s" % (rc, err[-300:], ampr))
pkg = fresh(os.path.join(TMP, "from_packed.pkg"))
rc, so, err = run("pack", packed, "--pkg", "-o", pkg, "--pkg-level", "fast", "--progress", "json")
check("packed_source_pack", rc == 0 and result_of(so).get("ok") is True, "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
fc = fresh(os.path.join(TMP, "from_packed.ffpfsc"))
rc, _, err = run("pack", pkg, "--ffpfsc", "-o", fc, "--threads", "2")
out = fresh(os.path.join(TMP, "back_packed"))
rc2, _, err2 = run("unpack", fc, "--original", "-o", out)
back = tree(out) if rc == 0 and rc2 == 0 else {}
problems = compare(back) if back else ["unreadable " + err[-200:] + err2[-200:]]
check("packed_source_files", not problems, str(problems[:6]))
for p in (packed, pkg, fc, out, rt):
    fresh(p)

# ---- cli_levels -------------------------------------------------------------------------------------------------
sizes = {}
for lv in ("stored", "fast", "balanced"):
    pkg = fresh(os.path.join(TMP, "lv_" + lv, "copper.pkg"))
    os.makedirs(os.path.dirname(pkg))
    rc, so, err = run("pack", GAME, "--pkg", "-o", pkg, "--pkg-level", lv)
    sizes[lv] = size(pkg)
    check("levels_" + lv, rc == 0 and sizes[lv] > 0 and "Packed to" in so and "a PS5 package" in so and lv in so,
          "rc=%d %s %s" % (rc, so[-300:], err[-300:]))
    if KEEP and rc == 0 and lv in ("stored", "balanced"):
        dest = os.path.join(KEEP, lv, "copper.pkg")
        os.makedirs(os.path.dirname(dest), exist_ok=True)
        shutil.copyfile(pkg, dest)
    if lv != "stored":
        fresh(os.path.dirname(pkg))
check("levels_stored_larger", sizes["stored"] > sizes["balanced"] > 0, str(sizes))
fresh(os.path.join(TMP, "lv_stored"))
bg = fresh(os.path.join(TMP, "bogus.pkg"))
rc, so, err = run("pack", GAME, "--pkg", "-o", bg, "--pkg-level", "bogus")
check("levels_bogus", rc == 2 and "--pkg-level must be" in err and not os.path.exists(bg), "rc=%d %s" % (rc, err[-300:]))

# ---- cli_progress_json ------------------------------------------------------------------------------------------
pj = fresh(os.path.join(TMP, "progress.pkg"))
rc, so, err = run("pack", GAME, "--pkg", "-o", pj, "--pkg-level", "fast", "--progress", "json")
evs = json_lines(so)
res = result_of(so)
phases = []
for e in evs:
    if e.get("event") == "progress" and (not phases or phases[-1] != e.get("phase")):
        phases.append(e.get("phase"))
pk = [i for i, p in enumerate(phases) if "ack" in str(p) and "erif" not in str(p)]
vf = [i for i, p in enumerate(phases) if "erif" in str(p)]
check("progress_phases", rc == 0 and pk and vf and min(pk) < min(vf) and "Packing" in err
      and "Verifying the package" in err and err.index("Packing") < err.index("Verifying the package"),
      "rc=%d phases=%s %s" % (rc, phases, err[-300:]))
check("progress_end", res.get("ok") is True and res.get("title_id") == mk.TITLE_ID and res.get("files", 0) > 2000
      and res.get("bytes", 0) > 8 * 1024 * 1024 and res.get("output_size") == size(pj)
      and res.get("left_out") == len(LEFT_OUT) and "warning" not in res, so[-400:])
fresh(pj)

# ---- cli_refusals: each code from a game the script edits; exit 1, nothing at -o -------------------------------------
CODES = {"plain_elf": "unsigned_executables", "no_licence": "no_licence", "licence_other": "no_licence",
         "no_keystone": "no_keystone", "dlc": "not_a_game", "app": "not_a_game", "bad_name": "bad_names",
         "bad_param": "bad_input"}
for variant, code in CODES.items():
    vg = fresh(os.path.join(TMP, "v_" + variant))
    os.makedirs(vg)
    mk.write_game(vg, variant)
    out = os.path.join(TMP, "refused_" + variant + ".pkg")
    fresh(out)
    rc, so, err = run("pack", vg, "--pkg", "-o", out, "--pkg-level", "stored", "--progress", "json")
    check("refusal_" + variant, rc == 1 and result_of(so).get("error") == code and not leftovers(out),
          "rc=%d %s %s %s" % (rc, so[-200:], err[-300:], leftovers(out)))
    fresh(vg)

# ---- cli_usage -----------------------------------------------------------------------------------------------------
dlc = os.path.join(TMP, "nodlc")
for name, extra, out in (("dlc", ["--dlc", dlc], "u1.pkg"), ("runtime", ["--runtime", dlc], "u2.pkg"),
                         ("level", ["--level", "3"], "u3.pkg")):
    o = fresh(os.path.join(TMP, out))
    rc, so, err = run("pack", GAME, "--pkg", "-o", o, *extra)
    check("usage_" + name, rc == 2 and extra[0] + " does not go with --pkg" in err and not os.path.exists(o),
          "rc=%d %s" % (rc, err[-300:]))
o = fresh(os.path.join(TMP, "u4.exfat"))
rc, so, err = run("pack", GAME, "-o", o, "--pkg")
check("usage_exfat_with_pkg", rc == 2 and not os.path.exists(o), "rc=%d %s" % (rc, err[-300:]))
o = fresh(os.path.join(TMP, "u5.pkg"))
rc, so, err = run("pack", GAME, "-o", o)
check("usage_pkg_without_flag", rc == 2 and "--pkg" in err and not os.path.exists(o), "rc=%d %s" % (rc, err[-300:]))

# ---- cli_capabilities ----------------------------------------------------------------------------------------------
rc, so, _ = run("--capabilities")
try:
    caps = json.loads(so) if rc == 0 else {}
except ValueError:
    caps = {}
check("capabilities_pkg", caps.get("pkg") is True and caps.get("ffpfsc") is True, so[:300])

fresh(GAME)
print("test_pkg_cli:%d failures" % len(failures))
sys.exit(1 if failures else 0)
