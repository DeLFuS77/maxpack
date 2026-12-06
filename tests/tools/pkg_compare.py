# SPDX-License-Identifier: GPL-3.0-or-later
"""What a PS5 package's files must be, against the game's: shared by test_pkg_cli.py (MaxPack reads the package back)
and check_pkg_ref.py (ps5upload's reader does)."""
import os

# Files a package makes itself: its PlayGo tables stand in for the game's own, its art for the game's DDS
GENERATED = ("sce_sys/playgo-chunk.dat", "sce_sys/playgo-hash-table.dat", "sce_sys/playgo-ficm.dat",
             "sce_sys/playgo-scenario.json")
MAYBE_ART = ("sce_sys/icon0.png", "sce_sys/icon0.dds")
LEFT_OUT = ("entitlements.txt", "sce_sys/playgo-chunk.dat", "Game/Saved/Config/x.ini", "fakelib/libSceAmpr.sprx")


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
