#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
"""Writes "Copper Vale", a game shaped like a real PS5 dump that `maxpack pack --pkg` can make a package of.

Usage: make_pkg_game.py --out <folder> [--variant <name>]

Deterministic (fixed seeds and times) and quick. The game has what the package rules (design D4-D10) look at:
  sce_sys/param.json     contentId UP0000-PPSA01234_00-COPPERVALE000000, titleId PPSA01234, a game's category
  sce_sys/keystone       96 bytes, starting "keystone"
  sce_sys/license.dat    1024 bytes laid out as D10 checks it; a FAKE made only to pass those checks
                         (no key of any kind: the secret and the signature are seeded noise)
  sce_sys/license.info   512 bytes
  eboot.bin, *.prx       SELF-headed (54 14 F5 EE), as a dump's are
  Game/Content/Paks/pakchunk3-PS5.pak and Game/Saved/Config/x.ini   an Unreal game, whose Saved/ stays out
  fakelib/libSceAmpr.sprx, fakelib/libSceAgc.sprx   SELF-headed; the first is the AMPR emulator and stays out of a
                         package, the second is any other fakelib file and stays in (no ampr_emu.index: with it the
                         folder would be read as a game packed by another tool)
  entitlements.txt, sce_sys/playgo-chunk.dat   what a package leaves out
  data/many/f0000.txt ... 2,000 small files in one folder, data/big.txt (5 MiB of text), data/noise.bin (3 MiB)

Needs Python 3.9 or later (random.Random.randbytes).

--variant writes the same game with one edit, for the refusals of the package (each its error code):
  plain_elf        eboot.bin is a plain ELF                         unsigned_executables
  no_licence       no sce_sys/license.dat                           no_licence
  licence_other    the licence is for another content ID            no_licence
  no_keystone      no sce_sys/keystone                              no_keystone
  dlc              a DLC's param.json (no eboot.bin, and no category or DRM type: with an eboot.bin that
                   param.json would be a game's)                    not_a_game
  app              an app's param.json (applicationCategoryType 1)  not_a_game
  bad_name         a file name with a character that is not ASCII   bad_names
  bad_param        param.json that is not JSON                      bad_input
  empty_run        3,000 small files, then 240 empty ones in a row: too many blocks in one group of 8 ublocks for
                   the layout map, which the package writer finds before it writes   too_big
  no_ampr          no fakelib/libSceAmpr.sprx (an .exfat cannot carry it: its maxpack.sums rejects it)   none: packs
"""
import argparse
import hashlib
import os
import random
import sys

CID = "UP0000-PPSA01234_00-COPPERVALE000000"
OTHER_CID = "UP0000-PPSA05678_00-OTHERGAME0000000"
TITLE_ID = "PPSA01234"
MTIME = 1700000000   # 2023-11-14, the same on every run
SELF = b"\x54\x14\xf5\xee"
ELF = b"\x7fELF"
VARIANTS = ("plain_elf", "no_licence", "licence_other", "no_keystone", "dlc", "app", "bad_name", "bad_param", "no_ampr",
            "empty_run")


def param_json(category=0, with_drm=True):
    """A dump's param.json: a game's (category 0), its DRM left as a dump has it, ids for the rewrite to bring along."""
    lines = ['  "applicationCategoryType": %d' % category]
    if with_drm:
        lines.append('  "applicationDrmType": "free"')
    lines += ['  "contentId": "%s"' % CID,
              '  "contentVersion": "01.000.000"',
              '  "originContentVersion": "01.000.000"',
              '  "titleId": "%s"' % TITLE_ID,
              '  "titleName": "Copper Vale"',
              '  "versionFileUri": "https://example.invalid/copper/version.xml"']
    return ("{\n" + ",\n".join(lines) + "\n}\n").encode()


def licence(content_id, seed=3):
    """sce_sys/license.dat as D10 checks it: "RIF\\0", 00 01 ff ff, the content ID at 0x20, the first 16 bytes of
    SHA-256(content ID zero-padded to 48 bytes) at 0x260, seeded noise elsewhere. A fake: no key is involved."""
    b = bytearray(random.Random(seed).randbytes(1024))
    b[0:8] = b"RIF\0" + bytes([0x00, 0x01, 0xFF, 0xFF])
    b[0x20:0x60] = content_id.encode().ljust(0x40, b"\0")
    b[0x260:0x270] = hashlib.sha256(content_id.encode().ljust(48, b"\0")).digest()[:16]
    return bytes(b)


def text(n, seed):
    """n bytes of compressible text (seeded words)."""
    r = random.Random(seed)
    words = [b"copper", b"vale", b"mine", b"river", b"lantern", b"ore", b"bridge", b"quarry", b"smelter", b"cart",
             b"lever", b"tunnel", b"ember", b"anvil", b"ridge", b"gate"]
    out, size = [], 0
    while size < n:
        line = b" ".join(r.choice(words) for _ in range(r.randint(4, 14))) + b"\n"
        out.append(line)
        size += len(line)
    return b"".join(out)[:n]


def game_files(variant=None):
    """[(path, bytes)] of Copper Vale, edited for the variant."""
    r = random.Random(77)
    eboot = (ELF if variant == "plain_elf" else SELF) + r.randbytes(150000)
    files = [("eboot.bin", eboot),
             ("Game/Binaries/PS5/CopperVale.prx", SELF + r.randbytes(60000)),
             ("Engine/Binaries/PS5/libengine.sprx", SELF + r.randbytes(40000)),
             ("fakelib/libSceAmpr.sprx", SELF + r.randbytes(9000)),
             ("fakelib/libSceAgc.sprx", SELF + r.randbytes(7000)),
             ("sce_sys/param.json", param_json(1 if variant == "app" else 0, variant != "dlc")),
             ("sce_sys/icon0.png", b"\x89PNG\r\n\x1a\n" + r.randbytes(12000)),
             ("sce_sys/keystone", b"keystone" + r.randbytes(88)),
             ("sce_sys/license.dat", licence(OTHER_CID if variant == "licence_other" else CID)),
             ("sce_sys/license.info", r.randbytes(512)),
             ("sce_sys/nptitle.dat", r.randbytes(0x50)),
             ("sce_sys/changeinfo/changeinfo.xml", b'<changeinfo><changes app_ver="01.000"/></changeinfo>\n'),
             ("sce_sys/playgo-chunk.dat", b"PLGO" + r.randbytes(300)),
             ("entitlements.txt", b"left behind by a dump tool\n"),
             ("Game/Content/Paks/pakchunk3-PS5.pak", r.randbytes(400000)),
             ("Game/Saved/Config/x.ini", b"[Run]\nlast=1\n"),
             ("data/big.txt", text(5 * 1024 * 1024, 9)),
             ("data/noise.bin", r.randbytes(3 * 1024 * 1024)),
             ("data/empty.bin", b"")]
    files += [("data/many/f%04d.txt" % i, b"small file %d\n" % i * (1 + i % 7)) for i in range(2000)]
    drop = {"no_licence": "sce_sys/license.dat", "no_keystone": "sce_sys/keystone", "dlc": "eboot.bin",
            "no_ampr": "fakelib/libSceAmpr.sprx"}.get(variant)
    files = [(p, d) for p, d in files if p != drop]
    if variant == "bad_name":
        files.append(("data/café.txt", b"not ASCII\n"))
    if variant == "bad_param":
        files = [(p, b"this is not JSON" if p == "sce_sys/param.json" else d) for p, d in files]
    if variant == "empty_run":
        files += [("small/d%02d/f%04d.bin" % (i % 37, i), (b"small %d " % i * 64)[:1 + (i * 7919) % 300])
                  for i in range(3000)]
        files += [("small/empty/e%03d.bin" % i, b"") for i in range(240)]
    return files


def write_game(out, variant=None):
    if os.path.exists(out) and os.listdir(out):
        sys.exit("make_pkg_game: %s is not empty" % out)
    for path, data in game_files(variant):
        full = os.path.join(out, *path.split("/"))
        os.makedirs(os.path.dirname(full), exist_ok=True)
        with open(full, "wb") as f:
            f.write(data)
        os.utime(full, (MTIME, MTIME))


def main():
    ap = argparse.ArgumentParser(description="Writes the Copper Vale game folder for the package tests")
    ap.add_argument("--out", required=True, help="new or empty folder")
    ap.add_argument("--variant", choices=VARIANTS, help="the game with one edit that a package refuses")
    a = ap.parse_args()
    os.makedirs(a.out, exist_ok=True)
    write_game(a.out, a.variant)
    return 0


if __name__ == "__main__":
    sys.exit(main())
