// SPDX-License-Identifier: GPL-3.0-or-later
// PFS format primitives: the path hash, folder entry sizes, the names a PFS image refuses, MkPFS's
// inode numbering, the metadata region a .ffpfs starts with, and recognizing an image.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_fixture.h"
#include "mp_pfs_fmt.h"
#include "mp_platform.h"
#include "mp_source.h"
#include "mp_test.h"

#define FX MP_FIXTURES_DIR
#define BS 65536u

static uint16_t rd16(const uint8_t *p) { return (uint16_t)(p[0] | p[1] << 8); }
static uint32_t rd32(const uint8_t *p) {
    return (uint32_t)p[0] | (uint32_t)p[1] << 8 | (uint32_t)p[2] << 16 | (uint32_t)p[3] << 24;
}
static uint64_t rd64(const uint8_t *p) { return (uint64_t)rd32(p) | (uint64_t)rd32(p + 4) << 32; }

// Inode ino of a region whose inode table starts at block 1.
static const uint8_t *ino_at(const uint8_t *r, uint32_t ino) {
    return r + (size_t)(1 + ino / MP_PFS_IPB) * BS + (size_t)(ino % MP_PFS_IPB) * MP_PFS_INODE;
}
static int32_t db(const uint8_t *di, int k) { return (int32_t)rd32(di + 0x64 + 4 * k); }

// ---- hash and sizes ----------------------------------------------------------------------------

MP_TEST(hash_and_sizes) {
    MP_CHECK(mp_pfs_hash("AB") == 0xb890u && mp_pfs_hash("B#") == 0xb890u);
    MP_CHECK(mp_pfs_hash("eboot.bin") == mp_pfs_hash("EBOOT.BIN"));
    MP_CHECK(mp_pfs_dirent_size(1) == 24 && mp_pfs_dirent_size(5) == 24 &&
             mp_pfs_dirent_size(15) == 32 && mp_pfs_dirent_size(13) == 32);
    MP_CHECK(mp_pfs_path_cmp("ampr_zstd-000.pak", "ampr_zstd.index") < 0 &&
             mp_pfs_path_cmp("B.bin", "a.bin") > 0);
    MP_CHECK(mp_pfs_path_cmp("Data", "data") == 0 && mp_pfs_path_cmp("deep", "deep/a") < 0);
}

// ---- the tree ----------------------------------------------------------------------------------

// The stage-1 tiny tree plus maxpack.sums, in no particular order; no two paths share a hash.
static const char *const tiny[] = {"eboot.bin",        "sce_sys/param.json", "data/three.bin",
                                   "deep/a/b/c/d.bin", "empty.txt",          "ampr_zstd.index",
                                   "data/one.bin",     "ampr_zstd-001.pak",  "maxpack.sums",
                                   "ampr_emu.index",   "data/exact.bin",     "ampr_zstd-000.pak"};
#define NTINY (sizeof tiny / sizeof tiny[0])
static const uint32_t tiny_ino[NTINY] = {17, 20, 15, 16, 18, 12, 14, 11, 19, 9, 13, 10};
static const uint64_t tiny_size[NTINY] = {10000, 120, 196613, 4096, 0, 300,
                                          1, 70000, 500, 200, 65536, 131072};

static uint32_t ino_of(const mp_pfs_tree *t, const char *const *paths, size_t n, const char *p) {
    for (size_t i = 0; i < n; i++)
        if (strcmp(paths[i], p) == 0) return mp_pfs_tree_ino(t, i);
    return 0xFFFFFFFFu;
}

MP_TEST(tree_numbering) {
    mp_pfs_tree *t = NULL;
    mp_err e;
    MP_CHECK(mp_pfs_tree_new(tiny, NTINY, &t, &e) == 0);
    if (!t) return;
    MP_CHECK_EQ_U64(mp_pfs_tree_inodes(t), 21);
    for (size_t i = 0; i < NTINY; i++) MP_CHECK_EQ_U64(mp_pfs_tree_ino(t, i), tiny_ino[i]);
    MP_CHECK_EQ_U64(mp_pfs_meta_blocks(t), 12);  // 1 + 1 + 1 + 1 + 1 + 7 folders
    MP_CHECK_EQ_U64(mp_pfs_meta_inode_block(t, 0), 1);
    MP_CHECK_EQ_U64(mp_pfs_meta_inode_block(t, 20), 1);
    mp_pfs_tree_free(t);
}

// Places the files of paths one after the other from block first; returns the end block.
static uint64_t place_all(const uint64_t *sizes, size_t n, uint64_t first, mp_pfs_place *pl) {
    uint64_t b = first;
    for (size_t i = 0; i < n; i++) {
        pl[i].db0 = b;
        pl[i].size = pl[i].size2 = sizes[i];
        pl[i].mtime = 1700000000 + (int64_t)i;
        pl[i].compressed = 0;
        uint64_t nb = (sizes[i] + BS - 1) / BS;
        b += nb ? nb : 1;
    }
    return b;
}

MP_TEST(tree_collision) {
    static const char *const paths[] = {"eboot.bin", "sce_sys/param.json", "B#", "AB"};
    static const uint64_t sizes[] = {10000, 120, 5, 6};
    mp_pfs_tree *t = NULL;
    mp_err e;
    MP_CHECK(mp_pfs_tree_new(paths, 4, &t, &e) == 0);
    if (!t) return;
    // 0 super-root, 1 flat_path_table, 2 collision_resolver, 3 uroot, 4 sce_sys, 5 AB, 6 B#,
    // 7 eboot.bin, 8 sce_sys/param.json.
    MP_CHECK_EQ_U64(mp_pfs_tree_inodes(t), 9);
    MP_CHECK_EQ_U64(ino_of(t, paths, 4, "AB"), 5);
    MP_CHECK_EQ_U64(ino_of(t, paths, 4, "B#"), 6);
    MP_CHECK_EQ_U64(ino_of(t, paths, 4, "eboot.bin"), 7);
    MP_CHECK_EQ_U64(ino_of(t, paths, 4, "sce_sys/param.json"), 8);
    // header, inodes, super-root, table, resolver, 2 folders
    MP_CHECK_EQ_U64(mp_pfs_meta_blocks(t), 7);
    mp_pfs_place pl[4];
    uint64_t end = place_all(sizes, 4, 7, pl);
    uint8_t *r = NULL;
    MP_CHECK(mp_pfs_meta(t, pl, 1714979290, end, &r, &e) == 0);
    if (!r) {
        mp_pfs_tree_free(t);
        return;
    }
    // The super-root lists flat_path_table, collision_resolver, uroot.
    const uint8_t *sr = r + 2 * BS;
    MP_CHECK(rd32(sr) == 1 && rd32(sr + 4) == 2 && rd32(sr + 8) == 15 && rd32(sr + 12) == 32);
    MP_CHECK(memcmp(sr + 16, "flat_path_table", 16) == 0);
    sr += 32;
    MP_CHECK(rd32(sr) == 2 && rd32(sr + 4) == 2 && rd32(sr + 8) == 18 && rd32(sr + 12) == 40);
    MP_CHECK(memcmp(sr + 16, "collision_resolver", 19) == 0);
    sr += 40;
    MP_CHECK(rd32(sr) == 3 && rd32(sr + 4) == 3 && rd32(sr + 8) == 5 && rd32(sr + 12) == 24);
    MP_CHECK(memcmp(sr + 16, "uroot", 6) == 0);
    MP_CHECK_EQ_U64(rd32(sr + 24 + 12), 0);
    // The table: sce_sys, eboot.bin, sce_sys/param.json and the shared 0xb890, by hash.
    const uint8_t *fi = ino_at(r, 1);
    MP_CHECK_EQ_U64(rd64(fi + 8), 32);
    MP_CHECK_EQ_U64(db(fi, 0), 3);
    const uint8_t *tab = r + 3 * BS;
    int found = 0;
    for (int k = 0; k < 4; k++) {
        uint32_t h = rd32(tab + 8 * k), v = rd32(tab + 8 * k + 4);
        if (k) MP_CHECK(rd32(tab + 8 * (k - 1)) < h);
        if (h == 0xb890u) {
            MP_CHECK_EQ_U64(v, 0x80000000u);
            found = 1;
        } else if (h == mp_pfs_hash("sce_sys")) {
            MP_CHECK_EQ_U64(v, 0x20000004u);
        } else if (h == mp_pfs_hash("eboot.bin")) {
            MP_CHECK_EQ_U64(v, 7);
        } else {
            MP_CHECK_EQ_U64(h, mp_pfs_hash("sce_sys/param.json"));
            MP_CHECK_EQ_U64(v, 8);
        }
    }
    MP_CHECK(found);
    MP_CHECK_EQ_U64(rd64(tab + 32), 0);
    // The resolver: "/AB" and "/B#" (files), then 24 zero bytes.
    const uint8_t *ci = ino_at(r, 2);
    MP_CHECK_EQ_U64(rd16(ci), 0100555);
    MP_CHECK_EQ_U64(rd32(ci + 4), 0x20010);
    MP_CHECK_EQ_U64(rd64(ci + 8), 72);
    MP_CHECK_EQ_U64(rd64(ci + 0x10), 72);
    MP_CHECK_EQ_U64(rd32(ci + 0x60), 1);
    MP_CHECK_EQ_U64(db(ci, 0), 4);
    MP_CHECK_EQ_U64((uint32_t)db(ci, 1), 0xFFFFFFFFu);
    const uint8_t *cr = r + 4 * BS;
    MP_CHECK(rd32(cr) == 5 && rd32(cr + 4) == 2 && rd32(cr + 8) == 3 && rd32(cr + 12) == 24);
    MP_CHECK(memcmp(cr + 16, "/AB", 4) == 0);
    MP_CHECK(rd32(cr + 24) == 6 && rd32(cr + 28) == 2 && rd32(cr + 32) == 3 && rd32(cr + 36) == 24);
    MP_CHECK(memcmp(cr + 40, "/B#", 4) == 0);
    for (int k = 48; k < 72 + 64; k++) MP_CHECK(cr[k] == 0);
    MP_CHECK_EQ_U64(db(ino_at(r, 3), 0), 5);  // uroot
    MP_CHECK_EQ_U64(db(ino_at(r, 4), 0), 6);  // sce_sys
    free(r);
    mp_pfs_tree_free(t);
}

// The folder entry at p: its inode, type and name.
static int entry_is(const uint8_t *p, uint32_t ino, uint32_t type, const char *name) {
    size_t nl = strlen(name);
    return rd32(p) == ino && rd32(p + 4) == type && rd32(p + 8) == nl &&
           rd32(p + 12) == mp_pfs_dirent_size(nl) && memcmp(p + 16, name, nl) == 0 &&
           p[16 + nl] == 0;
}

MP_TEST(meta_bytes) {
    mp_pfs_tree *t = NULL;
    mp_err e;
    MP_CHECK(mp_pfs_tree_new(tiny, NTINY, &t, &e) == 0);
    if (!t) return;
    mp_pfs_place pl[NTINY];
    uint64_t end = place_all(tiny_size, NTINY, 12, pl);
    const int64_t gen = 1714979290;
    uint8_t *r = NULL;
    MP_CHECK(mp_pfs_meta(t, pl, gen, end, &r, &e) == 0);
    if (!r) {
        mp_pfs_tree_free(t);
        return;
    }
    // The header; every byte not listed is zero.
    MP_CHECK_EQ_U64(rd64(r), 2);
    MP_CHECK_EQ_U64(rd64(r + 8), 20130315);
    MP_CHECK_EQ_U64(r[0x1A], 1);
    MP_CHECK_EQ_U64(rd16(r + 0x1C), 0x8);
    MP_CHECK_EQ_U64(rd32(r + 0x20), 65536);
    MP_CHECK_EQ_U64(rd64(r + 0x28), 1);
    MP_CHECK_EQ_U64(rd64(r + 0x30), 21);
    MP_CHECK_EQ_U64(rd64(r + 0x38), end);
    MP_CHECK_EQ_U64(rd64(r + 0x40), 1);
    MP_CHECK_EQ_U64(rd16(r + 0x52), 1);
    MP_CHECK_EQ_U64(rd32(r + 0x54), 0x10);
    MP_CHECK_EQ_U64(rd64(r + 0x58), 65536);
    MP_CHECK_EQ_U64(rd64(r + 0x60), 65536);
    for (int k = 0; k < 4; k++) MP_CHECK_EQ_U64(rd64(r + 0x68 + 8 * k), (uint64_t)gen);
    MP_CHECK_EQ_U64(rd32(r + 0xB0), 1);
    MP_CHECK_EQ_U64(rd64(r + 0xD8), 1);
    MP_CHECK_EQ_U64(rd32(r + 0x368), 1);
    MP_CHECK_EQ_U64(rd32(r + 0x36C), 0);
    {
        static uint8_t h[BS];
        memcpy(h, r, BS);
        static const struct { unsigned off, len; } set[] = {
            {0, 8},     {8, 8},     {0x1A, 1},  {0x1C, 2},  {0x20, 4}, {0x28, 8},
            {0x30, 8},  {0x38, 8},  {0x40, 8},  {0x52, 2},  {0x54, 4}, {0x58, 16},
            {0x68, 32}, {0xB0, 4},  {0xD8, 8},  {0x368, 4}};
        for (size_t k = 0; k < sizeof set / sizeof set[0]; k++)
            memset(h + set[k].off, 0, set[k].len);
        size_t nz = 0;
        for (size_t k = 0; k < BS; k++) nz += h[k] != 0;
        MP_CHECK_EQ_U64(nz, 0);
    }
    // The super-root, the table and uroot.
    const uint8_t *di = ino_at(r, 0);
    MP_CHECK_EQ_U64(rd16(di), 040555);
    MP_CHECK_EQ_U64(rd16(di + 2), 1);
    MP_CHECK_EQ_U64(rd32(di + 4), 0x20010);
    MP_CHECK_EQ_U64(rd64(di + 8), 65536);
    MP_CHECK_EQ_U64(rd64(di + 0x10), 65536);
    MP_CHECK_EQ_U64(rd64(di + 0x20), (uint64_t)gen);
    MP_CHECK_EQ_U64(rd32(di + 0x60), 1);
    MP_CHECK_EQ_U64(db(di, 0), 2);
    for (int k = 1; k < 12; k++) MP_CHECK_EQ_U64(db(di, k), 0);
    di = ino_at(r, 1);
    MP_CHECK_EQ_U64(rd16(di), 0100555);
    MP_CHECK_EQ_U64(rd32(di + 4), 0x20010);
    MP_CHECK_EQ_U64(db(di, 0), 3);
    MP_CHECK_EQ_U64(db(di, 1), -1);
    MP_CHECK_EQ_U64(rd64(di + 8), 8 * 18);
    MP_CHECK_EQ_U64(rd64(di + 0x10), 8 * 18);
    di = ino_at(r, 2);
    MP_CHECK_EQ_U64(rd16(di), 040555);
    MP_CHECK_EQ_U64(rd16(di + 2), 3 + 3);
    MP_CHECK_EQ_U64(rd32(di + 4), 0x10);
    MP_CHECK_EQ_U64(rd64(di + 8), 65536);
    MP_CHECK_EQ_U64(db(di, 0), 5);
    for (int k = 1; k < 12; k++) MP_CHECK_EQ_U64(db(di, k), -1);
    // Folders 3 data ... 8 sce_sys, one block each from 6, with their link counts.
    static const unsigned nlink[] = {2, 3, 3, 3, 2, 2};
    for (uint32_t k = 0; k < 6; k++) {
        di = ino_at(r, 3 + k);
        MP_CHECK_EQ_U64(rd16(di), 040555);
        MP_CHECK_EQ_U64(rd16(di + 2), nlink[k]);
        MP_CHECK_EQ_U64(db(di, 0), 6 + k);
        MP_CHECK_EQ_U64(rd64(di + 0x18), (uint64_t)gen);
    }
    // Files: their own place, size and time.
    for (size_t i = 0; i < NTINY; i++) {
        di = ino_at(r, tiny_ino[i]);
        uint64_t nb = (tiny_size[i] + BS - 1) / BS;
        MP_CHECK_EQ_U64(rd16(di), 0100555);
        MP_CHECK_EQ_U64(rd16(di + 2), 1);
        MP_CHECK_EQ_U64(rd32(di + 4), 0x10);
        MP_CHECK_EQ_U64(rd64(di + 8), tiny_size[i]);
        MP_CHECK_EQ_U64(rd64(di + 0x10), tiny_size[i]);
        for (int k = 0; k < 4; k++) MP_CHECK_EQ_U64(rd64(di + 0x18 + 8 * k), (uint64_t)pl[i].mtime);
        MP_CHECK_EQ_U64(rd32(di + 0x60), nb ? nb : 1);
        MP_CHECK_EQ_U64(db(di, 0), pl[i].db0);
        for (int k = 1; k < 12; k++) MP_CHECK_EQ_U64(db(di, k), -1);
        for (int k = 0; k < 5; k++) MP_CHECK_EQ_U64(rd32(di + 0x94 + 4 * k), 0);
    }
    di = ino_at(r, 17);  // eboot.bin
    MP_CHECK(rd64(di + 8) == 10000 && rd32(di + 0x60) == 1 && rd64(di + 0x20) == 1700000000);
    di = ino_at(r, 18);  // empty.txt
    MP_CHECK(rd64(di + 8) == 0 && rd32(di + 0x60) == 1);
    MP_CHECK_EQ_U64(mp_pfs_meta_inode_block(t, 19), 1);
    // uroot's entries.
    static const struct { uint32_t ino, type; const char *name; } root[] = {
        {2, 4, "."},          {2, 5, ".."},
        {3, 3, "data"},       {4, 3, "deep"},
        {8, 3, "sce_sys"},    {9, 2, "ampr_emu.index"},
        {10, 2, "ampr_zstd-000.pak"}, {11, 2, "ampr_zstd-001.pak"},
        {12, 2, "ampr_zstd.index"},   {17, 2, "eboot.bin"},
        {18, 2, "empty.txt"}, {19, 2, "maxpack.sums"}};
    const uint8_t *p = r + 5 * BS;
    for (size_t k = 0; k < sizeof root / sizeof root[0]; k++) {
        MP_CHECK(entry_is(p, root[k].ino, root[k].type, root[k].name));
        p += rd32(p + 12) ? rd32(p + 12) : 1;
    }
    MP_CHECK_EQ_U64(rd64(p), 0);
    // deep/a/b/c: ".", "..", d.bin.
    p = r + 10 * BS;
    MP_CHECK(entry_is(p, 7, 4, "."));
    MP_CHECK(entry_is(p + 24, 6, 5, ".."));
    MP_CHECK(entry_is(p + 48, 16, 2, "d.bin"));
    // The table: one record per folder but uroot and per file, increasing hash.
    const uint8_t *tab = r + 3 * BS;
    for (int k = 1; k < 18; k++) MP_CHECK(rd32(tab + 8 * (k - 1)) < rd32(tab + 8 * k));
    MP_CHECK_EQ_U64(rd64(tab + 8 * 18), 0);
    static const struct { const char *path; uint32_t v; } want[] = {
        {"data", 0x20000003}, {"deep/a/b/c", 0x20000007}, {"sce_sys", 0x20000008},
        {"ampr_emu.index", 9}, {"maxpack.sums", 19}, {"sce_sys/param.json", 20}};
    for (size_t k = 0; k < sizeof want / sizeof want[0]; k++) {
        uint32_t h = mp_pfs_hash(want[k].path), v = 0;
        for (int j = 0; j < 18; j++)
            if (rd32(tab + 8 * j) == h) v = rd32(tab + 8 * j + 4);
        MP_CHECK_EQ_U64(v, want[k].v);
    }
    // Block 4, the spare, is zero; so are the last 16 bytes of the inode block.
    size_t nz = 0;
    for (size_t k = 0; k < BS; k++) nz += r[4 * BS + k] != 0;
    for (size_t k = BS - 16; k < BS; k++) nz += r[BS + k] != 0;
    MP_CHECK_EQ_U64(nz, 0);
    // A file before the end of the metadata, or past ndblock, is refused.
    pl[3].db0 = 11;
    uint8_t *r2 = NULL;
    MP_CHECK(mp_pfs_meta(t, pl, gen, end, &r2, &e) == -1 && r2 == NULL);
    pl[3].db0 = end;
    MP_CHECK(mp_pfs_meta(t, pl, gen, end, &r2, &e) == -1 && r2 == NULL);
    free(r);
    mp_pfs_tree_free(t);
}

MP_TEST(entries_cross_blocks) {
    enum { N = 2500 };
    char **paths = (char **)malloc(N * sizeof *paths);
    uint64_t *sizes = (uint64_t *)calloc(N, sizeof *sizes);
    mp_pfs_place *pl = (mp_pfs_place *)malloc(N * sizeof *pl);
    for (int i = 0; i < N; i++) {
        paths[i] = (char *)malloc(16);
        snprintf(paths[i], 16, "many/f%04d.bin", i);
        sizes[i] = (uint64_t)i;
    }
    mp_pfs_tree *t = NULL;
    mp_err e;
    MP_CHECK(mp_pfs_tree_new((const char *const *)paths, N, &t, &e) == 0);
    if (t) {
        // 0 super-root, 1 table, 2 uroot, 3 many, 4... files; 2504 inodes in 7 blocks.
        MP_CHECK_EQ_U64(mp_pfs_tree_inodes(t), N + 4);
        MP_CHECK_EQ_U64(mp_pfs_tree_ino(t, 0), 4);
        MP_CHECK_EQ_U64(mp_pfs_tree_ino(t, N - 1), N + 3);
        MP_CHECK_EQ_U64(mp_pfs_meta_inode_block(t, 389), 1);
        MP_CHECK_EQ_U64(mp_pfs_meta_inode_block(t, 390), 2);
        MP_CHECK_EQ_U64(mp_pfs_meta_inode_block(t, N + 3), 7);
        uint64_t mb = mp_pfs_meta_blocks(t);
        MP_CHECK_EQ_U64(mb, 1 + 7 + 1 + 1 + 1 + 1 + 2);
        uint64_t end = place_all(sizes, N, mb, pl);
        uint8_t *r = NULL;
        MP_CHECK(mp_pfs_meta(t, pl, 1714979290, end, &r, &e) == 0);
        if (r) {
            MP_CHECK_EQ_U64(rd64(r + 0x40), 7);
            // The inode table's own record: 7 blocks, but only its first block named (db[0] = 1
            // at 0xD8, db[1] at 0x100 zero), as MkPFS 1.1.0 writes an unsigned image.
            MP_CHECK_EQ_U64(rd64(r + 0x58), 7 * BS);
            MP_CHECK_EQ_U64(rd64(r + 0x60), 7 * BS);
            MP_CHECK_EQ_U64(rd32(r + 0xB0), 7);
            MP_CHECK_EQ_U64(rd64(r + 0xD8), 1);
            MP_CHECK_EQ_U64(rd64(r + 0x100), 0);
            const uint8_t *di = ino_at(r, 3);
            MP_CHECK_EQ_U64(rd64(di + 8), 131072);
            MP_CHECK_EQ_U64(rd32(di + 0x60), 2);
            int32_t first = db(di, 0);
            MP_CHECK_EQ_U64(first, mb - 2);
            const uint8_t *base = r + (size_t)first * BS;
            size_t off = 0, count = 0, crossing = 0;
            while (off + 16 <= 2 * BS && rd32(base + off + 12)) {
                size_t es = rd32(base + off + 12);
                if (count >= 2) {
                    char want[16];
                    snprintf(want, sizeof want, "f%04d.bin", (int)(count - 2));
                    MP_CHECK(entry_is(base + off, (uint32_t)(count + 2), 2, want));
                }
                if (off < BS && off + es > BS) crossing++;
                off += es;
                count++;
            }
            MP_CHECK_EQ_U64(count, N + 2);
            MP_CHECK_EQ_U64(crossing, 1);
            free(r);
        }
        mp_pfs_tree_free(t);
    }
    for (int i = 0; i < N; i++) free(paths[i]);
    free(paths);
    free(sizes);
    free(pl);
}

// Writes an image of the tree (each file's bytes are its index + 1) and lists it with the engine's
// reader: every path with its size, date and first byte.
static void reader_lists(const char *name, const char *const *paths, size_t n,
                         const uint64_t *sizes) {
    mp_pfs_tree *t = NULL;
    mp_err e;
    MP_CHECK(mp_pfs_tree_new(paths, n, &t, &e) == 0);
    if (!t) return;
    mp_pfs_place *pl = (mp_pfs_place *)malloc(n * sizeof *pl);
    uint64_t end = place_all(sizes, n, mp_pfs_meta_blocks(t), pl);
    uint8_t *r = NULL;
    MP_CHECK(mp_pfs_meta(t, pl, 1714979290, end, &r, &e) == 0);
    char path[512];
    snprintf(path, sizeof path, "%s/%s", MP_TEST_TMP, name);
    mp_make_dirs(MP_TEST_TMP, &e);
    FILE *f = fopen(path, "wb");
    MP_CHECK(f != NULL);
    if (f && r) {
        fwrite(r, 1, (size_t)mp_pfs_meta_blocks(t) * BS, f);
        static uint8_t blk[BS];
        for (size_t i = 0; i < n; i++) {
            uint64_t nb = (sizes[i] + BS - 1) / BS;
            memset(blk, (int)(i + 1), sizeof blk);
            for (uint64_t k = 0; k < (nb ? nb : 1); k++) {
                size_t len = BS;
                if (k + 1 == nb && sizes[i] % BS) len = (size_t)(sizes[i] % BS);
                if (!nb) len = 0;
                fwrite(blk, 1, len, f);
                if (len < BS) {
                    static uint8_t zero[BS];
                    fwrite(zero, 1, BS - len, f);
                }
            }
        }
    }
    if (f) fclose(f);
    mp_source *s = NULL;
    MP_CHECK(mp_source_open(path, &s, &e) == 0);
    if (s) {
        MP_CHECK_STR(mp_source_kind_name(s), "pfs");
        MP_CHECK_EQ_U64(mp_source_count(s), n);
        for (size_t i = 0; i < n; i++) {
            long k = mp_source_find(s, paths[i]);
            MP_CHECK(k >= 0);
            if (k < 0) continue;
            const mp_entry *en = mp_source_entry(s, (size_t)k);
            MP_CHECK_EQ_U64(en->size, sizes[i]);
            MP_CHECK_EQ_U64(en->mtime, pl[i].mtime);
            uint8_t c = 0;
            if (sizes[i]) {
                MP_CHECK(mp_source_read(s, (size_t)k, sizes[i] - 1, &c, 1, &e) == 0);
                MP_CHECK_EQ_U64(c, (uint8_t)(i + 1));
            }
        }
        mp_source_close(s);
    } else {
        fprintf(stderr, "%s: %s\n", name, e.msg);
    }
    remove(path);
    free(r);
    free(pl);
    mp_pfs_tree_free(t);
}

MP_TEST(reader_reads_it) {
    reader_lists("pfs_fmt_tiny.ffpfs", tiny, NTINY, tiny_size);
    static const char *const coll[] = {"eboot.bin", "sce_sys/param.json", "B#", "AB"};
    static const uint64_t coll_size[] = {10000, 120, 5, 6};
    reader_lists("pfs_fmt_coll.ffpfs", coll, 4, coll_size);
    enum { N = 2500 };
    char **many = (char **)malloc(N * sizeof *many);
    uint64_t *sizes = (uint64_t *)malloc(N * sizeof *sizes);
    for (int i = 0; i < N; i++) {
        many[i] = (char *)malloc(16);
        snprintf(many[i], 16, "many/f%04d.bin", i);
        sizes[i] = 1 + (uint64_t)i % 7;
    }
    reader_lists("pfs_fmt_many.ffpfs", (const char *const *)many, N, sizes);
    for (int i = 0; i < N; i++) free(many[i]);
    free(many);
    free(sizes);
}

// ---- names -------------------------------------------------------------------------------------

static char *rep(const char *s, int times, const char *tail) {
    size_t ls = strlen(s), lt = strlen(tail);
    char *r = (char *)malloc(ls * (size_t)times + lt + 1);
    for (int i = 0; i < times; i++) memcpy(r + ls * (size_t)i, s, ls);
    memcpy(r + ls * (size_t)times, tail, lt + 1);
    return r;
}

static const char *why_of(const mp_exfat_bad *bad, size_t nbad, const char *path) {
    for (size_t i = 0; i < nbad; i++)
        if (strcmp(bad[i].path, path) == 0) return bad[i].why;
    return NULL;
}

MP_TEST(names_all_at_once) {
    char *n256 = rep("n", 256, "");
    char *deep65 = rep("d/", 65, "f.bin");
    const char *paths[] = {"eboot.bin", "sce_sys/param.json", "a\\b.bin", "x/\t.bin",
                           "caf\xC3\xA9.bin", n256, "Dir/A.bin", "Dir/a.bin", "MAXPACK.SUMS",
                           deep65, "f", "f/g.bin", ".", "ok/q?:*.bin", "x\x7F.bin"};
    size_t n = sizeof paths / sizeof paths[0];
    mp_exfat_bad *bad = NULL;
    size_t nbad = 0;
    mp_err e;
    MP_CHECK(mp_pfs_check_names(paths, n, &bad, &nbad, &e) == 0);
    MP_CHECK_EQ_U64(nbad, 10);
    MP_CHECK_STR(why_of(bad, nbad, "a\\b.bin"), "forbidden_char");
    MP_CHECK_STR(why_of(bad, nbad, "x/\t.bin"), "forbidden_char");
    MP_CHECK_STR(why_of(bad, nbad, "."), "forbidden_char");
    MP_CHECK_STR(why_of(bad, nbad, "x\x7F.bin"), "forbidden_char");
    MP_CHECK_STR(why_of(bad, nbad, "caf\xC3\xA9.bin"), "not_ascii");
    MP_CHECK_STR(why_of(bad, nbad, n256), "too_long");
    MP_CHECK_STR(why_of(bad, nbad, "Dir/a.bin"), "case_clash");
    MP_CHECK_STR(why_of(bad, nbad, "MAXPACK.SUMS"), "reserved");
    MP_CHECK_STR(why_of(bad, nbad, deep65), "too_deep");
    MP_CHECK_STR(why_of(bad, nbad, "f"), "file_and_folder");
    for (size_t i = 1; i < nbad; i++) MP_CHECK(strcmp(bad[i - 1].path, bad[i].path) < 0);
    MP_CHECK(why_of(bad, nbad, "Dir/A.bin") == NULL);
    MP_CHECK(why_of(bad, nbad, "ok/q?:*.bin") == NULL);
    MP_CHECK(why_of(bad, nbad, "f/g.bin") == NULL);
    mp_exfat_bad_free(bad, nbad);
    free(n256);
    free(deep65);
}

MP_TEST(names_other_rules) {
    char *f250 = rep("f", 250, "");
    char *long1018 = (char *)malloc(1100), *long1017 = (char *)malloc(1100);
    long1018[0] = long1017[0] = 0;
    for (int i = 0; i < 4; i++) {
        strcat(long1018, f250);
        strcat(long1018, "/");
        strcat(long1017, f250);
        strcat(long1017, "/");
    }
    strcat(long1018, "0123456789abcd");  // 1018 bytes
    strcat(long1017, "0123456789abc");   // 1017 bytes
    // A folder and a file of one name but for case clash too; the later in strcmp order is listed.
    const char *paths[] = {"", "a//b.bin", long1018, long1017, "sub/maxpack.sums",
                           "Data/x.bin", "data", "maxpack.sums/y.bin", "u/../v.bin"};
    size_t n = sizeof paths / sizeof paths[0];
    mp_exfat_bad *bad = NULL;
    size_t nbad = 0;
    mp_err e;
    MP_CHECK(mp_pfs_check_names(paths, n, &bad, &nbad, &e) == 0);
    MP_CHECK_STR(why_of(bad, nbad, ""), "empty");
    MP_CHECK_STR(why_of(bad, nbad, "a//b.bin"), "empty");
    MP_CHECK_STR(why_of(bad, nbad, long1018), "path_too_long");
    MP_CHECK_STR(why_of(bad, nbad, "data"), "case_clash");
    MP_CHECK_STR(why_of(bad, nbad, "maxpack.sums"), "reserved");
    MP_CHECK_STR(why_of(bad, nbad, "u/../v.bin"), "forbidden_char");
    MP_CHECK(why_of(bad, nbad, long1017) == NULL);
    MP_CHECK(why_of(bad, nbad, "sub/maxpack.sums") == NULL);
    MP_CHECK_EQ_U64(nbad, 6);
    mp_exfat_bad_free(bad, nbad);
    MP_CHECK(mp_pfs_check_names(tiny, NTINY, &bad, &nbad, &e) == 0);
    MP_CHECK_EQ_U64(nbad, 1);  // maxpack.sums itself is reserved: the writer adds it
    mp_exfat_bad_free(bad, nbad);
    MP_CHECK(mp_pfs_check_names(NULL, 0, &bad, &nbad, &e) == 0);
    MP_CHECK(nbad == 0 && bad == NULL);
    free(f250);
    free(long1018);
    free(long1017);
}

// ---- recognizing an image ----------------------------------------------------------------------

static void write_file(const char *path, const void *b, size_t len) {
    FILE *f = fopen(path, "wb");
    MP_CHECK(f != NULL);
    if (!f) return;
    fwrite(b, 1, len, f);
    fclose(f);
}

MP_TEST(is_image) {
    MP_CHECK_EQ_U64(mp_pfs_is_image(FX "/mkpfs_plain.ffpfs"), 1);
    MP_CHECK_EQ_U64(mp_pfs_is_image(FX "/mkpfs_pfs.ffpfsc"), 1);
    MP_CHECK_EQ_U64(mp_pfs_is_image(MPT_BASIC), 0);
    MP_CHECK_EQ_U64(mp_pfs_is_image(FX "/basic.ffpkg"), 0);
    MP_CHECK_EQ_U64(mp_pfs_is_image(FX "/no_such_image.ffpfs"), 0);
    char path[512];
    snprintf(path, sizeof path, "%s/pfs_fmt_probe.bin", MP_TEST_TMP);
    mp_err e;
    mp_make_dirs(MP_TEST_TMP, &e);
    static uint8_t b[BS];
    memset(b, 0, sizeof b);
    memcpy(b, "\x7F" "FIH", 4);
    write_file(path, b, sizeof b);
    MP_CHECK_EQ_U64(mp_pfs_is_image(path), 0);
    // A header of its own: version 1, the magic, mode 0x8, 4096-byte blocks.
    memset(b, 0, sizeof b);
    b[0] = 1;
    b[8] = 20130315 & 0xFF;
    b[9] = (20130315 >> 8) & 0xFF;
    b[10] = (20130315 >> 16) & 0xFF;
    b[11] = (uint8_t)(20130315 >> 24);
    b[0x1C] = 0x8;
    b[0x21] = 0x10;  // 4096
    write_file(path, b, 0x28);
    MP_CHECK_EQ_U64(mp_pfs_is_image(path), 1);
    write_file(path, b, 0x27);
    MP_CHECK_EQ_U64(mp_pfs_is_image(path), 0);
    b[0x1C] = 0x8 | 0x4;  // encrypted
    write_file(path, b, 0x28);
    MP_CHECK_EQ_U64(mp_pfs_is_image(path), 0);
    b[0x1C] = 0x8 | 0x1;  // signed
    write_file(path, b, 0x28);
    MP_CHECK_EQ_U64(mp_pfs_is_image(path), 0);
    b[0x1C] = 0x8;
    b[0x21] = 0x18;  // 6144: not a power of two
    write_file(path, b, 0x28);
    MP_CHECK_EQ_U64(mp_pfs_is_image(path), 0);
    b[0x21] = 0;
    b[0x22] = 0x20;  // 2 MiB
    write_file(path, b, 0x28);
    MP_CHECK_EQ_U64(mp_pfs_is_image(path), 0);
    b[0x22] = 0;
    b[0x21] = 0x10;
    b[0] = 3;  // version 3
    write_file(path, b, 0x28);
    MP_CHECK_EQ_U64(mp_pfs_is_image(path), 0);
    remove(path);
}

int main(void) {
    MP_RUN(hash_and_sizes);
    MP_RUN(tree_numbering);
    MP_RUN(tree_collision);
    MP_RUN(meta_bytes);
    MP_RUN(entries_cross_blocks);
    MP_RUN(reader_reads_it);
    MP_RUN(names_all_at_once);
    MP_RUN(names_other_rules);
    MP_RUN(is_image);
    MP_TEST_MAIN_END();
}
