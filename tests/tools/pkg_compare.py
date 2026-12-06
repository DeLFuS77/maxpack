# SPDX-License-Identifier: GPL-3.0-or-later
"""What a PS5 package's files must be, against the game's: compare() for MaxPack's reader (test_pkg_cli.py),
compare_ref() for ps5upload's (check_pkg_ref.py), which gives back less of what the package's CNT carries."""
import os

# Files a package makes itself: its PlayGo tables stand in for the game's own, its art for the game's DDS
GENERATED = ("sce_sys/playgo-chunk.dat", "sce_sys/playgo-hash-table.dat", "sce_sys/playgo-ficm.dat",
             "sce_sys/playgo-scenario.json")
MAYBE_ART = ("sce_sys/icon0.png", "sce_sys/icon0.dds")
LEFT_OUT = ("entitlements.txt", "sce_sys/playgo-chunk.dat", "Game/Saved/Config/x.ini", "fakelib/libSceAmpr.sprx")
# The game's files that MaxPack's package carries in its CNT only and ps5upload's reader does not give back: the licence
# pair (protected entries 0x0400 and 0x0401, which pkg_source.rs leaves out as "package-level metadata")
NOT_RESTORED_BY_REF = ("sce_sys/license.dat", "sce_sys/license.info")


def tree(root):
    out = {}
    for d, _, files in os.walk(root):
        for f in files:
            p = os.path.join(d, f)
            with open(p, "rb") as fh:
                out[os.path.relpath(p, root).replace(os.sep, "/")] = fh.read()
    return out


def compare(game_files, back):
    """What differs between the game's files and a package's (read back): D4's exclusions must be absent (the AMPR
    emulator among them, and any ampr_* file), the generated PlayGo chunk table is not the game's own, and every other
    file is the game's byte for byte but param.json (rewritten) and the art the package may add; dates are not compared."""
    wrong = []
    for path, data in game_files.items():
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
    wrong += ["extra: " + p for p in back if p not in game_files and p not in GENERATED and p not in MAYBE_ART]
    if back.get("fakelib/libSceAgc.sprx") != game_files["fakelib/libSceAgc.sprx"]:
        wrong.append("fakelib/libSceAgc.sprx not kept whole")
    return wrong


def compare_ref(game_files, back):
    """What differs between ps5upload's tree_extract of MaxPack's package (back) and what it must be, exactly: every
    file of the game but D4's exclusions and NOT_RESTORED_BY_REF, byte for byte but param.json (rewritten, and there),
    sce_sys/icon0.png among them (from the CNT); nothing else: no PlayGo table and no empty icon0.dds, which that
    reader does not restore. Dates are not compared."""
    want = {p: d for p, d in game_files.items() if p not in LEFT_OUT and p not in NOT_RESTORED_BY_REF}
    wrong = []
    for path, data in want.items():
        if path not in back:
            wrong.append("missing: " + path)
        elif path == "sce_sys/param.json":
            if back[path] == data:
                wrong.append("not rewritten: " + path)
        elif back[path] != data:
            wrong.append("differs: " + path)
    wrong += ["extra: " + p for p in back if p not in want]
    return wrong
