#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
"""Reference PFS reader (.ffpfs and .ffpfsc), independent of the C code, to compare results.

  pfs_ref.py ls  <image>          -> "size<TAB>sha256<TAB>path" per file, sorted by UTF-8 bytes
  pfs_ref.py cat <image> <path>   -> the file's bytes to stdout

Read-only, Python's standard library only. Reads the unsigned PFS images MkPFS 1.1.0 writes, and MaxPack's
(docs/pfs-image.md): 32-bit inodes, each file contiguous from its first block, PFSC-compressed when its inode's
flag 1 says so. A container (an image whose only file is itself a PFS, exFAT or UFS2 image) is entered when the
image inside is a PFS one, through its PFSC stream when it is compressed; an exFAT or UFS2 image inside ends with
"inner exfat" or "inner ufs2" and exit code 3. A damaged image ends with exit code 1.

Written from the layout in docs/pfs-image.md and docs/source-images.md; it shares no code with the engine.
"""
import hashlib
import struct
import sys
import zlib

PFS_MAGIC = 20130315
PFSC_MAGIC = b"PFSC"
INODE = 0xA8          # a 32-bit inode
IF_DIR, IF_FILE = 0x4000, 0x8000
DT_FILE, DT_DIR, DT_DOT, DT_DOTDOT = 2, 3, 4, 5
MAX_LEVELS = 64
MAX_DEPTH = 3         # images inside images, the outer one included
CHUNK = 1 << 20


class Bad(Exception):
    """A damaged or unsupported image (exit code 1)."""


class Inner(Exception):
    """A container holding an exFAT or UFS2 image (exit code 3)."""


class FileView:
    def __init__(self, path):
        self.f = open(path, "rb")
        self.f.seek(0, 2)
        self.size = self.f.tell()

    def read(self, off, n):
        if off < 0 or n < 0 or off + n > self.size:
            raise Bad("read past the end of the image (%d bytes at %d)" % (n, off))
        self.f.seek(off)
        return self.f.read(n)


class Slice:
    """Bytes [off, off + size) of another view."""

    def __init__(self, base, off, size):
        self.base, self.off, self.size = base, off, size

    def read(self, off, n):
        if off < 0 or n < 0 or off + n > self.size:
            raise Bad("read past the end of a file")
        return self.base.read(self.off + off, n)


class Pfsc:
    """A PFSC stream (stored bytes [off, off + stored) of base) seen as its first `size` logical bytes."""

    def __init__(self, base, off, stored, size):
        self.base, self.off, self.size = base, off, size
        if stored < 0x30:
            raise Bad("PFSC stream shorter than its header")
        h = base.read(off, 0x30)
        bs, bs2, table, data, length = struct.unpack_from("<I4Q", h, 0x0C)
        if h[:4] != PFSC_MAGIC:
            raise Bad("no PFSC signature")
        if bs != bs2 or bs < 4096 or bs & (bs - 1):
            raise Bad("PFSC block size %d" % bs)
        if length % bs or size > length:
            raise Bad("PFSC length %d for a file of %d bytes" % (length, size))
        self.bs = bs
        n = (size + bs - 1) // bs
        if table < 0x30 or table + (length // bs + 1) * 8 > data or data > stored:
            raise Bad("PFSC block table at %d, data at %d" % (table, data))
        self.offs = struct.unpack("<%dQ" % (n + 1), base.read(off + table, (n + 1) * 8))
        if self.offs[0] < data or self.offs[n] > stored:
            raise Bad("PFSC blocks outside the stream")
        for i in range(n):
            if not 0 < self.offs[i + 1] - self.offs[i] <= bs:
                raise Bad("PFSC block %d is empty, longer than a block or before the one ahead of it" % i)
        self.cached = (-1, b"")

    def block(self, b):
        if self.cached[0] != b:
            raw = self.base.read(self.off + self.offs[b], self.offs[b + 1] - self.offs[b])
            if len(raw) == self.bs:
                out = raw
            else:
                z = zlib.decompressobj()
                try:
                    out = z.decompress(raw, self.bs + 1)
                except zlib.error as ex:
                    raise Bad("PFSC block %d does not inflate: %s" % (b, ex)) from None
                if len(out) != self.bs or not z.eof or z.unused_data:
                    raise Bad("PFSC block %d does not inflate to one block" % b)
            self.cached = (b, out)
        return self.cached[1]

    def read(self, off, n):
        if off < 0 or n < 0 or off + n > self.size:
            raise Bad("read past the end of a compressed file")
        parts = []
        while n:
            b, k = divmod(off, self.bs)
            take = min(n, self.bs - k)
            parts.append(self.block(b)[k:k + take])
            off += take
            n -= take
        return b"".join(parts)


def image_kind(v):
    """'pfs', 'exfat', 'ufs2' or None, by the image's signature."""
    if v.size >= 16:
        version, magic = struct.unpack("<QQ", v.read(0, 16))
        if version in (1, 2) and magic == PFS_MAGIC:
            return "pfs"
    if v.size >= 512 and v.read(3, 8) == b"EXFAT   ":
        return "exfat"
    for sb in (65536, 8192, 0, 262144):   # where FreeBSD looks for a UFS2 superblock; fs_magic at 1372
        if v.size >= sb + 1376 and struct.unpack("<I", v.read(sb + 1372, 4))[0] == 0x19540119:
            return "ufs2"
    return None


class Pfs:
    def __init__(self, view, depth=1):
        self.v = view
        if view.size < 0x50 or image_kind(view) != "pfs":
            raise Bad("not a PFS image")
        h = view.read(0, 0x50)
        mode, = struct.unpack_from("<H", h, 0x1C)
        self.bs, = struct.unpack_from("<I", h, 0x20)
        self.ninodes, self.ndblock, self.iblocks, self.sroot = struct.unpack_from("<4Q", h, 0x30)
        if mode & 0x5:
            raise Bad("a signed or encrypted PFS image")
        if mode & 0x2:
            raise Bad("64-bit inodes: not read")
        if self.bs < 4096 or self.bs > 1 << 20 or self.bs & (self.bs - 1):
            raise Bad("block size %d" % self.bs)
        self.ipb = self.bs // INODE
        if not self.ninodes or self.sroot >= self.ninodes or self.iblocks * self.ipb < self.ninodes:
            raise Bad("inode table: %d inodes in %d blocks" % (self.ninodes, self.iblocks))
        if self.ndblock <= self.iblocks or self.ndblock * self.bs > view.size:
            raise Bad("%d blocks in an image of %d bytes" % (self.ndblock, view.size))
        self.itab = view.read(self.bs, self.iblocks * self.bs)
        self.used = [(0, 1 + self.iblocks)]   # (first block, blocks): header and inode table
        self.seen = set()
        self.files = {}   # path -> inode
        uroot = [ino for ino, t, name in self.entries(self.sroot, "(super-root)") if t == DT_DIR and name == "uroot"]
        if not uroot:
            raise Bad("no uroot folder")
        self.walk(uroot[0], "", 0)
        end = 0
        for a, n in sorted(self.used):
            if a < end:
                raise Bad("two files or folders share block %d" % a)
            end = max(end, a + n)
        self.inner = None
        if len(self.files) == 1:
            only = self.open(next(iter(self.files)))
            kind = image_kind(only)
            if kind in ("exfat", "ufs2"):
                raise Inner(kind)
            if kind == "pfs":
                if depth >= MAX_DEPTH:
                    raise Bad("images more than %d deep" % MAX_DEPTH)
                self.inner = Pfs(only, depth + 1)

    def inode(self, ino):
        off = (ino // self.ipb) * self.bs + (ino % self.ipb) * INODE
        mode, _, flags, size, size2 = struct.unpack_from("<HHIqq", self.itab, off)
        blocks, = struct.unpack_from("<I", self.itab, off + 0x60)
        db = struct.unpack_from("<12i", self.itab, off + 0x64)
        return mode, flags, size, size2, blocks, db

    def place(self, ino, what, used=None):
        """The view of inode ino's stored bytes, contiguous from its first block; its blocks go into used."""
        mode, flags, size, size2, blocks, db = self.inode(ino)
        need = (size + self.bs - 1) // self.bs
        if size < 0 or need > blocks:
            raise Bad("%s: size %d in %d blocks" % (what, size, blocks))
        if need:
            if db[0] <= self.iblocks or db[0] + need > self.ndblock:
                raise Bad("%s: blocks %d..%d outside the data region" % (what, db[0], db[0] + need - 1))
            for k in range(1, min(need, 12)):
                if db[k] not in (-1, 0, db[0] + k):
                    raise Bad("%s: its blocks are not contiguous" % what)
            if used is not None:
                used.append((db[0], need))
        return Slice(self.v, db[0] * self.bs, size)

    def entries(self, ino, what):
        """A folder's entries, (inode, type, name), up to the first all-zero one, as MkPFS reads them."""
        mode, flags = self.inode(ino)[:2]
        if mode & (IF_DIR | IF_FILE) != IF_DIR or flags & 1:
            raise Bad("%s: not a plain folder" % what)
        d = self.place(ino, what, self.used)
        d = d.read(0, d.size)
        out, pos = [], 0
        while pos + 16 <= len(d):
            e_ino, e_type, namelen, entsize = struct.unpack_from("<Iiii", d, pos)
            if not (e_ino or e_type or namelen or entsize):
                break
            if entsize % 8 or namelen < 1 or 16 + namelen >= entsize or pos + entsize > len(d) or \
                    e_ino >= self.ninodes:
                raise Bad("%s: a damaged entry at byte %d" % (what, pos))
            try:
                out.append((e_ino, e_type, d[pos + 16:pos + 16 + namelen].decode("utf-8")))
            except UnicodeDecodeError:
                raise Bad("%s: a name that is not UTF-8 at byte %d" % (what, pos)) from None
            pos += entsize
        return out

    def walk(self, ino, prefix, level):
        if level > MAX_LEVELS:
            raise Bad("more than %d folder levels" % MAX_LEVELS)
        if ino in self.seen:
            raise Bad("inode %d reached twice" % ino)
        self.seen.add(ino)
        here = set()
        for e_ino, e_type, name in self.entries(ino, "/" + prefix):
            if e_type in (DT_DOT, DT_DOTDOT):
                if name != (".." if e_type == DT_DOTDOT else "."):
                    raise Bad("/%s: an entry %s of type %d" % (prefix, name, e_type))
                continue
            if any(c in name for c in "/\\\0") or name in (".", "..") or name.lower() in here:
                raise Bad("/%s: the name %r" % (prefix, name))
            here.add(name.lower())
            path = prefix + name
            fmt = self.inode(e_ino)[0] & (IF_DIR | IF_FILE)
            if e_type == DT_DIR and fmt == IF_DIR:
                self.walk(e_ino, path + "/", level + 1)
            elif e_type == DT_FILE and fmt == IF_FILE:
                if e_ino in self.seen:
                    raise Bad("inode %d reached twice" % e_ino)
                self.seen.add(e_ino)
                self.place(e_ino, path, self.used)
                self.files[path] = e_ino
            else:
                raise Bad("%s: entry type %d, inode mode 0%o" % (path, e_type, fmt))

    def open(self, path):
        ino = self.files[path]
        mode, flags, size, size2, blocks, db = self.inode(ino)
        stored = self.place(ino, path)
        if flags & 1:   # PFSC: the first size is what it takes stored, the second its length
            return Pfsc(stored, 0, size, size2)
        return stored

    def game(self):
        """The image holding the files: this one, or the one inside it."""
        return self.inner.game() if self.inner else self


def copy(view, out):
    for off in range(0, view.size, CHUNK):
        out(view.read(off, min(CHUNK, view.size - off)))


def main(argv):
    if len(argv) not in (2, 3) or argv[0] not in ("ls", "cat") or (argv[0] == "cat") != (len(argv) == 3):
        sys.stderr.write(__doc__)
        return 2
    try:
        img = Pfs(FileView(argv[1])).game()
        out = sys.stdout.buffer
        if argv[0] == "cat":
            if argv[2] not in img.files:
                raise Bad("not in the image: " + argv[2])
            copy(img.open(argv[2]), out.write)
            return 0
        for path in sorted(img.files, key=lambda p: p.encode("utf-8")):
            v, h = img.open(path), hashlib.sha256()
            copy(v, h.update)
            out.write(b"%d\t%s\t%s\n" % (v.size, h.hexdigest().encode(), path.encode("utf-8")))
        return 0
    except Inner as ex:
        sys.stderr.write("%s: inner %s (pfs_ref.py reads PFS images only)\n" % (argv[1], ex))
        return 3
    except (Bad, OSError, struct.error) as ex:
        sys.stderr.write("pfs_ref.py: %s: %s\n" % (argv[1], ex))
        return 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
