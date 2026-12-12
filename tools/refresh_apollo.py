#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
"""Renews the cheats of PS4 games' saves that come with MaxPack (gui/apollo/apollo-patches/ps4.txt) from
https://github.com/bucanero/apollo-patches, and records where they came from:

    python tools/refresh_apollo.py              clones the collection (its main branch) into a temporary folder
    python tools/refresh_apollo.py <checkout>   takes a clone you already have, as it is

It runs gui/apollo/gen over the clone's PS4 folder, then writes the clone's commit and the number of files in
gui/apollo/apollo-patches/SOURCE and the commit in THIRD_PARTY_NOTICES. A list much shorter than the one before,
or one that does not pass `go test ./apollo/` (no file that may carry keys), is not kept: the old one stays.
"""
import os
import re
import subprocess
import sys
import tempfile

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
GUI = os.path.join(ROOT, "gui")
LIST = os.path.join(GUI, "apollo", "apollo-patches", "ps4.txt")
SOURCE = os.path.join(GUI, "apollo", "apollo-patches", "SOURCE")
NOTICES = os.path.join(ROOT, "THIRD_PARTY_NOTICES")
REPO = "https://github.com/bucanero/apollo-patches"


def run(args, cwd):
    return subprocess.run(args, cwd=cwd, check=True, capture_output=True, text=True).stdout.strip()


def rewrite(path, change):
    with open(path, encoding="utf-8", newline="") as f:
        text = f.read()
    new = change(text)
    if new != text:
        with open(path, "w", encoding="utf-8", newline="") as f:
            f.write(new)


def main():
    if len(sys.argv) > 2:
        raise SystemExit(__doc__)
    with open(LIST, encoding="utf-8", newline="") as f:
        before = f.read()
    had = sum(1 for line in before.splitlines() if line.startswith("@@ "))
    with tempfile.TemporaryDirectory() as tmp:
        clone = sys.argv[1] if len(sys.argv) == 2 else os.path.join(tmp, "apollo-patches")
        if len(sys.argv) != 2:
            run(["git", "clone", "--quiet", "--depth", "1", REPO, clone], ROOT)
        commit = run(["git", "rev-parse", "HEAD"], clone)[:12]
        date = run(["git", "show", "-s", "--format=%cs", "HEAD"], clone)
        branch = run(["git", "rev-parse", "--abbrev-ref", "HEAD"], clone)
        if branch == "HEAD":
            branch = "no branch"
        # the files as the commit has them, byte for byte, read from git itself: a clone's own files, and what
        # `git archive` writes, may have other line ends (core.autocrlf), and the list names each file by the id git
        # gives the committed one
        files = os.path.join(tmp, "files", "PS4")
        os.makedirs(files)
        for line in run(["git", "ls-tree", "HEAD", "PS4/"], clone).splitlines():
            meta, name = line.split("\t", 1)
            name = name.split("/")
            if meta.split()[1] == "blob" and len(name) == 2 and re.fullmatch(r"[A-Z]{4}[0-9]{5}\.savepatch", name[1]):
                data = subprocess.run(["git", "cat-file", "blob", meta.split()[2]], cwd=clone, check=True, capture_output=True).stdout
                with open(os.path.join(files, name[1]), "wb") as out:
                    out.write(data)
        said = run(["go", "run", "./apollo/gen", files, LIST], GUI)
    with open(LIST, encoding="utf-8", newline="") as f:
        count = sum(1 for line in f if line.startswith("@@ "))
    # a list much shorter than the one before is the collection moved or renamed, not its news: the old list stays
    if count < 100 or count < had * 8 // 10:
        with open(LIST, "w", encoding="utf-8", newline="") as f:
            f.write(before)
        raise SystemExit("only %d files came (there were %d): the list was left as it was" % (count, had))
    # no file that may carry keys, and the list reads back whole
    try:
        run(["go", "test", "./apollo/"], GUI)
    except subprocess.CalledProcessError as error:
        with open(LIST, "w", encoding="utf-8", newline="") as f:
            f.write(before)
        raise SystemExit("the new list does not pass its tests, and was left as it was:\n" + (error.stdout or "") + (error.stderr or ""))
    where = "%s (%s, %s)" % (commit, branch, date)

    def source(text):
        text, a = re.subn(r"(?m)^commit: .*$", lambda m: "commit: " + where, text)
        text, b = re.subn(r"(?m)^patches: .*$", lambda m: "patches: %d" % count, text)
        if a != 1 or b != 1:
            raise SystemExit("gui/apollo/apollo-patches/SOURCE does not give its commit and its patches once each")
        return text

    def notices(text):
        # the Commit line of the apollo-patches paragraph: the first one after its heading
        at = text.find("apollo-patches - " + REPO)
        m = re.compile(r"(?m)^  Commit: .*?(\r?)$").search(text, at) if at >= 0 else None
        if not m or "\n\n" in text[at:m.start()].replace("\r\n", "\n"):
            raise SystemExit("THIRD_PARTY_NOTICES has no Commit line in its apollo-patches paragraph")
        return text[:m.start()] + "  Commit: " + where + m.group(1) + text[m.end():]

    rewrite(SOURCE, source)
    rewrite(NOTICES, notices)
    print(said)
    print("commit: " + where)
    print("Its tests pass. Now look at `git diff --stat` and commit what changed.")


if __name__ == "__main__":
    main()
