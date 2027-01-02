#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
"""Generates THIRD_PARTY_NOTICES: zstd, zlib and lz4 (from the submodules), the code of ProsperoPkgTool the
engine adapts (its license, which the header of src/core/mp_playgo.c also keeps), what it ports from
ps5upload (the package writer and its Kraken encoder, the exFAT up-case table), the UFS2 sizing and
checks it ports from FreeBSD, the ampr-emu-ng inside the window (gui/bundled/ampr-emu-ng), the table of
PlayStation titles inside it (gui/titles/playstation-titles), the Go
modules in gui/go.mod and par2cmdline-turbo (the submodule built as maxpack-par2).

  python tools/gen_third_party.py            # rewrites THIRD_PARTY_NOTICES
  python tools/gen_third_party.py --check    # fails if it does not match what would come out now

Go and the downloaded modules are needed (`go mod download` in gui/). For each module in go.mod its
version and license text come out, read from its folder; those the program really links (the
packages that compile on Windows, Linux or macOS, with the production tags) are marked.
"""
import json
import os
import re
import subprocess
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
GUI = os.path.join(ROOT, "gui")
OUT = os.path.join(ROOT, "THIRD_PARTY_NOTICES")
# the libSceAmpr.sprx of ampr-emu-ng inside the window, with its VERSION and the release's SHA256SUMS
AMPR = os.path.join(GUI, "bundled", "ampr-emu-ng")
# the commit of phantomptr/ps5upload the package writer is ported from (the files' headers say 0341b87)
PS5UPLOAD_COMMIT = "0341b87d3eabcebd5275cd20ba232e9dbefdc119"

# License of each module (SPDX), checked by hand against the text of its LICENSE; the generator
# fails if a new module appears without an entry, so that someone looks at it.
LICENSES = {
    "git.sr.ht/~jackmordaunt/go-toast/v2": "Unlicense OR MIT",
    "github.com/bep/debounce": "MIT",
    "github.com/dustin/go-humanize": "MIT",
    "github.com/gabriel-vasile/mimetype": "MIT",
    "github.com/go-ole/go-ole": "MIT",
    "github.com/godbus/dbus/v5": "BSD-2-Clause",
    "github.com/google/uuid": "BSD-3-Clause",
    "github.com/gorilla/websocket": "BSD-2-Clause",
    "github.com/jchv/go-winloader": "ISC",
    "github.com/labstack/echo/v4": "MIT",
    "github.com/labstack/gommon": "MIT",
    "github.com/leaanthony/go-ansi-parser": "MIT",
    "github.com/leaanthony/gosod": "MIT",
    "github.com/leaanthony/slicer": "MIT",
    "github.com/leaanthony/u": "MIT",
    "github.com/mattn/go-colorable": "MIT",
    "github.com/mattn/go-isatty": "MIT",
    "github.com/ncruces/go-strftime": "MIT",
    "github.com/pkg/browser": "BSD-2-Clause",
    "github.com/pkg/errors": "BSD-2-Clause",
    "github.com/remyoudompheng/bigfft": "BSD-3-Clause",
    "github.com/rivo/uniseg": "MIT",
    "github.com/samber/lo": "MIT",
    "github.com/tkrajina/go-reflector": "Apache-2.0",
    "github.com/valyala/bytebufferpool": "MIT",
    "github.com/valyala/fasttemplate": "MIT",
    "github.com/wailsapp/go-webview2": "MIT",
    "github.com/wailsapp/wails/v2": "MIT",
    "golang.org/x/crypto": "BSD-3-Clause",
    "golang.org/x/net": "BSD-3-Clause",
    "golang.org/x/sys": "BSD-3-Clause",
    "golang.org/x/text": "BSD-3-Clause",
    "modernc.org/libc": "BSD-3-Clause",
    "modernc.org/mathutil": "BSD-3-Clause",
    "modernc.org/memory": "BSD-3-Clause",
    "modernc.org/sqlite": "BSD-3-Clause",
}
LICENSE_FILES = ("LICENSE", "LICENSE.md", "LICENSE.txt", "LICENCE", "COPYING", "License", "license")


def run(cmd, cwd, env=None):
    e = dict(os.environ)
    e.update(env or {})
    return subprocess.run(cmd, cwd=cwd, env=e, check=True, capture_output=True, text=True).stdout


def read(path):
    with open(path, encoding="utf-8", errors="replace", newline="") as f:
        return f.read().replace("\r\n", "\n").strip("\n")


def modules():
    """The modules in go.mod: path -> (version, folder)."""
    out = {}
    required = {r["Path"] for r in json.loads(run(["go", "mod", "edit", "-json"], GUI))["Require"]}
    text = run(["go", "list", "-m", "-json", "all"], GUI)
    dec = json.JSONDecoder()
    i = 0
    while i < len(text):
        while i < len(text) and text[i].isspace():
            i += 1
        if i >= len(text):
            break
        m, i = dec.raw_decode(text, i)
        if m.get("Main") or not m.get("Dir") or m["Path"] not in required:
            continue
        out[m["Path"]] = (m["Version"], m["Dir"])
    return out


def linked():
    """The modules from which some package of the program comes, on some system."""
    seen = set()
    for goos in ("windows", "linux", "darwin"):
        for goarch in ("amd64", "arm64"):
            text = run(["go", "list", "-deps", "-tags", "desktop,production,webkit2_41", "-f",
                        "{{with .Module}}{{if not .Main}}{{.Path}}{{end}}{{end}}", "./..."], GUI,
                       {"GOOS": goos, "GOARCH": goarch, "CGO_ENABLED": "1"})
            seen.update(t for t in text.split() if t)
    return seen


def license_text(folder):
    for name in LICENSE_FILES:
        p = os.path.join(folder, name)
        if os.path.isfile(p):
            return read(p)
    raise SystemExit(f"no license in {folder}")


# ProsperoPkgTool's licence (its LICENSE at the commit read, 2026). The header of src/core/mp_playgo.c
# keeps the same text; prospero() checks that they agree.
PROSPERO_MIT = """MIT License

Copyright (c) 2026 pearlxcore

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE."""


# FreeBSD's notices on the UFS files read at releng/14.3 (sbin/newfs/mkfs.c, sys/ufs/ffs/fs.h,
# ffs_subr.c, sys/ufs/ufs/dinode.h and dir.h): the Regents' BSD-3-Clause and, on mkfs.c and dinode.h,
# Networks Associates Technology's.
FREEBSD_BSD = """Copyright (c) 2002 Networks Associates Technology, Inc.
All rights reserved.

This software was developed for the FreeBSD Project by Marshall
Kirk McKusick and Network Associates Laboratories, the Security
Research Division of Network Associates, Inc. under DARPA/SPAWAR
contract N66001-01-C-8035 ("CBOSS"), as part of the DARPA CHATS
research program.

Copyright (c) 1980, 1982, 1986, 1989, 1993
	The Regents of the University of California.  All rights reserved.
(c) UNIX System Laboratories, Inc.
All or some portions of this file are derived from material licensed
to the University of California by American Telephone and Telegraph
Co. or Unix System Laboratories, Inc. and are reproduced herein with
the permission of UNIX System Laboratories, Inc.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions
are met:
1. Redistributions of source code must retain the above copyright
   notice, this list of conditions and the following disclaimer.
2. Redistributions in binary form must reproduce the above copyright
   notice, this list of conditions and the following disclaimer in the
   documentation and/or other materials provided with the distribution.
3. Neither the name of the University nor the names of its contributors
   may be used to endorse or promote products derived from this software
   without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE REGENTS AND CONTRIBUTORS ``AS IS'' AND
ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE
IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE
ARE DISCLAIMED.  IN NO EVENT SHALL THE REGENTS OR CONTRIBUTORS BE LIABLE
FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL
DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS
OR SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION)
HOWEVER CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT
LIABILITY, OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY
OUT OF THE USE OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF
SUCH DAMAGE."""


def lz4_version():
    """The version lz4.h says (LZ4_VERSION_MAJOR, _MINOR and _RELEASE), as 1.10.0."""
    h = read(os.path.join(ROOT, "third_party", "lz4", "lib", "lz4.h"))
    parts = []
    for name in ("MAJOR", "MINOR", "RELEASE"):
        m = re.search(r"^#define LZ4_VERSION_%s\s+(\d+)" % name, h, re.M)
        if not m:
            raise SystemExit("third_party/lz4/lib/lz4.h does not say LZ4_VERSION_" + name)
        parts.append(m.group(1))
    return ".".join(parts)


def build():
    mods = modules()
    used = linked()
    required = set(mods)
    missing = sorted(set(mods) - set(LICENSES))
    if missing:
        raise SystemExit("modules without a recorded license in gen_third_party.py: " + ", ".join(missing))
    goroot = run(["go", "env", "GOROOT"], GUI).strip()
    goversion = run(["go", "env", "GOVERSION"], GUI).strip()
    ampr_version = read(os.path.join(AMPR, "VERSION")).strip()
    ampr_sha = [f[0] for f in (ln.split() for ln in read(os.path.join(AMPR, "SHA256SUMS")).splitlines())
                if len(f) == 2 and f[1].lstrip("*") == "libSceAmpr.sprx"]
    if len(ampr_sha) != 1:
        raise SystemExit("gui/bundled/ampr-emu-ng/SHA256SUMS does not give libSceAmpr.sprx once")
    ampr_sha = ampr_sha[0]

    o = []
    w = o.append
    w("MaxPack - third-party software notices")
    w("=" * 40)
    w("")
    w("MaxPack is free software under GPL-3.0-or-later (see LICENSE). MaxPack's packages (the")
    w("installer and zip for Windows, the .dmg and .tar.gz for macOS and the .tar.gz for Linux) include")
    w("the third-party code below, each under its own license. This file is generated by")
    w("tools/gen_third_party.py from the submodules, gui/bundled and gui/go.mod; do not edit it by hand.")
    w("")
    w("The source code corresponding to each MaxPack binary is this repository, at the tag of")
    w("its version: https://github.com/DeLFuS77/maxpack")
    w("")
    w("Window runtime: MaxPack uses the system's WebView2 (Windows), WebKitGTK (Linux) and WebKit (macOS);")
    w("they are not distributed with MaxPack.")
    w("")
    w("")
    w("1. Engine (maxpack / maxpack-core)")
    w("-" * 34)
    w("")
    w("zstd 1.5.6 - https://github.com/facebook/zstd (third_party/zstd)")
    w("  License: BSD-3-Clause (zstd is offered under BSD-3-Clause or GPL-2.0 at your choice; MaxPack uses it")
    w("  under BSD-3-Clause).")
    w("")
    w(read(os.path.join(ROOT, "third_party", "zstd", "LICENSE")))
    w("")
    w("zlib 1.3.1 - https://github.com/madler/zlib (third_party/zlib)")
    w("  License: zlib. The text is in zlib.h's header:")
    w("")
    zh = read(os.path.join(ROOT, "third_party", "zlib", "zlib.h"))
    a = zh.index("Copyright (C)")
    b = zh.index("*/", a)
    w("\n".join(ln.strip() for ln in zh[a:b].splitlines()).strip("\n"))
    w("")
    w(f"lz4 {lz4_version()} - https://github.com/lz4/lz4 (third_party/lz4)")
    w("  License: BSD-2-Clause (the lz4 library, lib/: MaxPack builds lib/lz4.c alone, which decodes the")
    w("  chunks of LZ4 packs).")
    w("")
    w(read(os.path.join(ROOT, "third_party", "lz4", "lib", "LICENSE")))
    w("")
    prospero(w)
    w("")
    ps5upload(w)
    w("")
    freebsd_ufs(w)
    w("")
    w("")
    w("2. PC window (MaxPack.exe / maxpack)")
    w("-" * 41)
    w("")
    w(f"ampr-emu-ng {ampr_version} - https://github.com/DeLFuS77/ampr-emu-ng (gui/bundled/ampr-emu-ng)")
    w("  License: GPL-3.0-or-later, the same as MaxPack's (the text is in LICENSE).")
    w("  The libSceAmpr.sprx of this release, as published, is inside the window, which writes it to its")
    w("  own folder and puts it in fakelib/ of the games that do not carry one. SHA-256:")
    w(f"  {ampr_sha}")
    w("  It is MaxPack's own build of ampr-emu-ng by quer3q (https://github.com/quer3q/ampr-emu-ng), with")
    w("  the p5z mode (a game served from a .p5z file). gui/bundled/ampr-emu-ng/SOURCE records the")
    w("  release, the commit and the CI run that built it.")
    w(f"  Corresponding Source: https://github.com/DeLFuS77/ampr-emu-ng/tree/{ampr_version}")
    w("")
    apollo_dir = os.path.join(GUI, "apollo", "apollo-patches")
    apollo_commit = [ln.split(":", 1)[1].strip() for ln in read(os.path.join(apollo_dir, "SOURCE")).splitlines() if ln.startswith("commit:")]
    if len(apollo_commit) != 1:
        raise SystemExit("gui/apollo/apollo-patches/SOURCE does not give its commit once")
    w("apollo-patches - https://github.com/bucanero/apollo-patches (Damian Parrino and contributors; gui/apollo/apollo-patches)")
    w("  License: GPL-3.0, the same family as MaxPack's (the text is in LICENSE). The .savepatch files of its PS4")
    w("  folder that have no line that decrypts, encrypts or signs a save are inside the window, as published (made")
    w("  into one list by gui/apollo/gen). The Saves section fetches the others, and any that changed since, from it")
    w("  when the person asks (Find Apollo's cheats), and reads them all as Apollo's SavePatch format")
    w("  (https://bucanero.github.io/apollo-lib/).")
    w("  Commit: " + apollo_commit[0])
    w("")
    w("SaveWizard-Resources - https://github.com/sterben-Dev10/SaveWizard-Resources (the community's Save Wizard")
    w("  quick codes, by the people its files name)")
    w("  License: GPL-3.0 on the repository. Nothing of it is inside the window: its Saves section fetches a")
    w("  game's text file of quick codes from it when the person asks for the game's cheats and Apollo's collection")
    w("  gave nothing new, and adds only the codes that find their place in the person's copy.")
    w("")
    w(f"Go ({goversion}) - https://go.dev  License: BSD-3-Clause. Go's standard library is inside")
    w("the window.")
    w("")
    w(read(os.path.join(goroot, "LICENSE")))
    w("")
    titles_dir = os.path.join(GUI, "titles", "playstation-titles")
    titles_commit = [ln.split(":", 1)[1].strip() for ln in read(os.path.join(titles_dir, "SOURCE")).splitlines() if ln.startswith("commit:")]
    if len(titles_commit) != 1:
        raise SystemExit("gui/titles/playstation-titles/SOURCE does not give its commit once")
    w("PlayStation-Titles - https://github.com/andshrew/PlayStation-Titles (gui/titles/playstation-titles)")
    w("  License: MIT. The table of PlayStation title ids inside the window (the name, the region and the concept")
    w("  of each PS5 and PS4 title) is made from its PS5_Titles.tsv and PS4_Titles.tsv by gui/titles/gen.")
    w("  Commit: " + titles_commit[0])
    w("")
    w(read(os.path.join(titles_dir, "LICENSE")))
    w("")
    w("go-winres 0.3.3 - https://github.com/tc-hib/go-winres. Only used when building, for the icon and the")
    w("version of MaxPack.exe; its code is not in the program.")
    w("")
    w("The Go modules in gui/go.mod (version, license). Those marked with * are linked by the program on")
    w("at least one system; the others are go.mod dependencies that only Wails's development tools use")
    w("and are not in the packages.")
    w("")
    for path in sorted(required):
        ver, _ = mods[path]
        w(f"  {'*' if path in used else ' '} {path} {ver} - {LICENSES[path]}")
    w("")
    for path in sorted(required):
        ver, folder = mods[path]
        w("")
        w("-" * 72)
        w(f"{path} {ver}  ({LICENSES[path]})" + ("" if path in used else "  [not linked]"))
        w("-" * 72)
        w("")
        w(license_text(folder))
    w("")
    w("")
    par2(w)
    w("")
    return "\n".join(o)


def prospero(w):
    """ProsperoPkgTool, whose code the engine adapts twice: the reading of PS5 debug packages and the
    PS5 flat path table hash with the layout of playgo-hash-table.dat (src/core/mp_playgo.c, whose
    header keeps the license). The license is written once, and the copy in mp_playgo.c must be the
    same text."""
    src = read(os.path.join(ROOT, "src", "core", "mp_playgo.c"))
    start, end = src.index("// MIT License"), src.index("// (end of the license of ProsperoPkgTool)")
    text = "\n".join(ln[3:] if ln.startswith("// ") else ln[2:] for ln in src[start:end].splitlines()).strip("\n")
    if text != PROSPERO_MIT:
        raise SystemExit("src/core/mp_playgo.c's copy of ProsperoPkgTool's license is not PROSPERO_MIT")
    w("ProsperoPkgTool - https://github.com/pearlxcore/ProsperoPkgTool")
    w("  License: MIT. The engine's reading of PS5 debug packages (src/core/mp_fpkg.c, mp_naps.c and")
    w("  mp_source_fpkg.c: the package header, the CNT, the key derivation, the outer PFS, the block map")
    w("  of the inner image and its PFS) and its Kraken decoder (src/core/mp_kraken.c) are C ported from")
    w("  its C# code; so is the builder of the test packages (tests/tools/fpkg_build.py and fpkg_kraken.py),")
    w("  which is not in the packages. Alembic (https://github.com/fthdgn-gh/Alembic, GPL-3.0-or-later),")
    w("  which ports the same code, was read as a second reference. The PS5 flat path table hash")
    w("  (FltPathHash) and the layout of sce_sys/playgo-hash-table.dat (ProsperoPlayGoHashTableBuilder) are")
    w("  adapted in src/core/mp_playgo.c, which MaxPack uses to tell whether a dump has every file of the")
    w("  file list it carries.")
    w("")
    w(PROSPERO_MIT)


def ps5upload(w):
    """The PS5 packages the engine writes (pack --pkg: src/pack/mp_pkg_*.c, src/core/mp_kraken_enc.c and
    mp_kraken_huff_enc.c, ported from ps5upload at one commit) and the exFAT images it writes and checks
    (src/core/mp_exfat_fmt.c and the image writer)."""
    w("ps5upload - https://github.com/phantomptr/ps5upload")
    w("  License: GPL-3.0-or-later, the same as MaxPack's (the text is in LICENSE). The PS5 packages the engine")
    w("  writes (pack --pkg) are C ported from its engine/crates/ps5upload-fpkg at commit")
    w(f"  {PS5UPLOAD_COMMIT}: the Kraken encoder (src/core/mp_kraken_enc.c and")
    w("  mp_kraken_huff_enc.c) from src/kraken.rs and src/kraken/huff.rs, which ps5upload writes from powzix/ooz")
    w("  (https://github.com/powzix/ooz, GPL-3.0-or-later, Copyright (C) 2016, Powzix); the package's layout")
    w("  (src/pack/mp_pkg_*.c) from src/plan.rs, inner.rs, flt.rs, kraken_image.rs, outer_write.rs, cnt_write.rs,")
    w("  fih_write.rs, si_write.rs, pfsimage.rs, playgo.rs, sdk_rules.rs, source.rs and rsa.rs, with the parts of")
    w("  stream.rs, crypto.rs, cnt.rs and build.rs those files name, and the content ID an executable that is")
    w("  fake-signed already gets in a package from fself.rs. The public RSA-3072 moduli in")
    w("  src/pack/mp_pkg_keys.c (the seven passcode moduli, the mount-image modulus and the metadata modulus:")
    w("  keys.rs's three public constants, copied from it) are the public moduli of the Prospero publishing tools")
    w("  as LibProsperoPKG (https://github.com/drakmor/LibProsperoPKG, GPL-3.0) publishes them. They are public")
    w("  keys only, which encrypt (wrap) the package's keys; no private or secret key is in MaxPack.")
    w("  The standard exFAT up-case table of the exFAT images the engine writes (5836 bytes, TableChecksum")
    w("  0xE619D30D) is the one its engine/crates/ps5upload-fpkg/src/exfat_upcase.bin holds, transcribed into")
    w("  src/core/mp_exfat_fmt.c. The console accepts that table and no other. The rest of the exFAT code is")
    w("  written from Microsoft's published exFAT file system specification, with Dump Forge")
    w("  (https://github.com/quer3q/ps5-dump-forge, GPL-3.0-or-later), Alembic")
    w("  (https://github.com/fthdgn-gh/Alembic, GPL-3.0-or-later) and ShadowMountPlus")
    w("  (https://github.com/drakmor/ShadowMountPlus, GPL-3.0) read as references for the layout of the image; no")
    w("  code of theirs is copied.")


def freebsd_ufs(w):
    """The UFS2 (.ffpkg) images the engine writes and checks: arithmetic ported from FreeBSD."""
    w("FreeBSD - https://github.com/freebsd/freebsd-src (releng/14.3)")
    w("  License: BSD-3-Clause (sys/ufs/ufs/dinode.h: BSD-2-Clause AND BSD-3-Clause). The cylinder-group")
    w("  sizing of sbin/newfs/mkfs.c is ported in src/core/mp_ufs2_fmt.c, and the superblock checks of")
    w("  sys/ufs/ffs/ffs_subr.c (validate_sblock) in src/pack/mp_ffpkg_check.c. The UFS2 images the engine")
    w("  writes follow the layouts of sys/ufs/ffs/fs.h, sys/ufs/ufs/dinode.h and sys/ufs/ufs/dir.h.")
    w("")
    w(FREEBSD_BSD)


def par2(w):
    """par2cmdline-turbo, built from its submodule as maxpack-par2, a program of its own."""
    folder = os.path.join(ROOT, "third_party", "par2cmdline-turbo")
    configure = read(os.path.join(folder, "configure.ac"))
    start = configure.index("AC_INIT([par2cmdline-turbo], [") + len("AC_INIT([par2cmdline-turbo], [")
    version = configure[start:configure.index("]", start)]
    commit = run(["git", "rev-parse", "HEAD:third_party/par2cmdline-turbo"], ROOT).strip()
    w("3. Repair data (maxpack-par2)")
    w("-" * 29)
    w("")
    w(f"par2cmdline-turbo {version} - https://github.com/animetosho/par2cmdline-turbo (third_party/par2cmdline-turbo)")
    w("  License: GPL-2.0-or-later. maxpack-par2 is par2cmdline-turbo built from that submodule, unchanged,")
    w("  as a program of its own next to maxpack-core: the window runs it to make and use the PAR2 repair")
    w("  data of a .p5z. It includes ParPar's processing backend (by Anime Tosho, part of par2cmdline-turbo),")
    w("  a CRC32 routine from Intel's zlib patch (zlib license, the text is above), Hedley (CC0-1.0) and the")
    w("  Khronos OpenCL headers (Apache-2.0, the text is above with github.com/tkrajina/go-reflector).")
    w(f"  Corresponding Source: the submodule at commit {commit} (its tag v{version}),")
    w(f"  https://github.com/animetosho/par2cmdline-turbo/tree/{commit}, which this repository pins at the")
    w("  tag of each MaxPack version.")
    w("")
    w(read(os.path.join(folder, "COPYING")))


def main():
    text = build()
    if "--check" in sys.argv:
        cur = read(OUT) if os.path.exists(OUT) else ""
        if cur.strip() != text.strip():
            raise SystemExit("THIRD_PARTY_NOTICES is out of date: run tools/gen_third_party.py")
        print("ok")
        return
    with open(OUT, "w", encoding="utf-8", newline="\n") as f:
        f.write(text)
    print(f"wrote {OUT} ({len(text)} bytes)")


main()
