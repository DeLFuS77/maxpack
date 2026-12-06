// SPDX-License-Identifier: GPL-3.0-or-later
// The inner image of a PS5 package (mp_pkg_inner.c): the afid order, the inode numbers and the
// folder entries; the two spread rules; the metadata base; the metadata itself, read back from a
// mount (zeros up to meta_base, the region after it) the way the engine's package reader
// (mp_source_fpkg.c) walks it; the flat path tables and the afid table; the same bytes whatever the
// order of the files given; the refusals.
//
// The cases of inner_against_rust are ported from phantomptr/ps5upload (GPL-3.0-or-later), the tests
// of engine/crates/ps5upload-fpkg/src/plan.rs, inner.rs and flt.rs at 0341b87, and the values its
// comments measured on Sony's packages. ps5upload's tests plan without the spread rules and generate
// the keystone; here the image is always spread (the Kraken layout) and the keystone always given,
// so the logical offsets of its sample are the spread ones, worked out by hand from plan.rs.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_pfs_fixture.h"
#include "mp_pkg_inner.h"
#include "mp_playgo.h"
#include "mp_test.h"

#define BLK 0x10000ull
#define UB 0x40000ull
#define GEN 1700000000ll
#define KS "sce_sys/keystone"

#define rd16 mpt_pfs_rd16
#define rd32 mpt_pfs_rd32
#define rd64 mpt_pfs_rd64

// ---- a tree of files ----

typedef struct {
    mp_pkg_in_file *f;
    size_t n, cap;
} tree;

static void add(tree *t, const char *path, uint64_t size, int64_t mtime, int module) {
    if (t->n == t->cap) {
        t->cap = t->cap ? t->cap * 2 : 64;
        t->f = realloc(t->f, t->cap * sizeof *t->f);
        if (!t->f) abort();
    }
    char *p = malloc(strlen(path) + 1);
    if (!p) abort();
    strcpy(p, path);
    t->f[t->n].path = p;
    t->f[t->n].size = size;
    t->f[t->n].mtime = mtime;
    t->f[t->n].module = (uint8_t)module;
    t->n++;
}

static void tree_free(tree *t) {
    for (size_t i = 0; i < t->n; i++) free((char *)t->f[i].path);
    free(t->f);
    memset(t, 0, sizeof *t);
}

static mp_pkg_inner *plan_of(const tree *t) {
    mp_pkg_inner *p = NULL;
    mp_err e;
    e.msg[0] = 0;
    if (mp_pkg_inner_plan(t->f, t->n, GEN, &p, &e) != 0) {
        MP_FAIL_("plan: %s", e.msg);
        return NULL;
    }
    return p;
}

static size_t index_of(const tree *t, const char *path) {
    for (size_t i = 0; i < t->n; i++)
        if (!strcmp(t->f[i].path, path)) return i;
    return (size_t)-1;
}

static const mp_pkg_placed *at(const mp_pkg_inner *p, const tree *t, const char *path) {
    const mp_pkg_placed *pl = mp_pkg_inner_file(p, index_of(t, path));
    if (!pl) MP_FAIL_("no placement for %s", path);
    return pl;
}

// ---- the mount, read as mp_source_fpkg.c reads it ----

typedef struct {
    uint8_t *m;
    uint64_t len, sb, n;
} mnt;

// The mount: zeros up to meta_base, then the region.
static int mount_of(const mp_pkg_inner *p, mnt *x) {
    memset(x, 0, sizeof *x);
    uint8_t *r = NULL;
    size_t len = 0;
    mp_err e;
    e.msg[0] = 0;
    if (mp_pkg_inner_metadata(p, &r, &len, &e) != 0) {
        MP_FAIL_("metadata: %s", e.msg);
        return -1;
    }
    uint64_t base = mp_pkg_inner_meta_base(p);
    MP_CHECK_EQ_U64(base + len, mp_pkg_inner_mount(p));
    x->m = calloc((size_t)(base + len), 1);
    if (!x->m) abort();
    memcpy(x->m + base, r, len);
    free(r);
    x->len = base + len;
    x->sb = base;
    const uint8_t *s = x->m + base;
    if (rd64(s) != 2 || rd64(s + 8) != 20130315 || rd32(s + 0x20) != BLK) {
        MP_FAIL_("no superblock at meta_base");
        free(x->m);
        x->m = NULL;
        return -1;
    }
    x->n = rd64(s + 0x30);
    return 0;
}

// Inode i: 390 of 0xA8 bytes to each 64 KiB block of the table, which starts a block after the
// superblock.
static const uint8_t *ino(const mnt *x, uint64_t i) {
    if (i >= x->n) return NULL;
    uint64_t o = x->sb + BLK + i / 390 * BLK + i % 390 * 0xA8;
    return o + 0xA8 <= x->len ? x->m + o : NULL;
}

typedef struct {
    uint32_t ino, type, namelen;
    const uint8_t *name;
    uint64_t at, reclen;
} ent;

// The entries of folder i, as mp_source_fpkg.c next_entry reads them: a header of 16 bytes
// (inode, type, name length, entry length), an entry length of 17 or more within the folder, an
// all-zero header ending the 64 KiB block it is in. The count, or -1.
static long dir_of(const mnt *x, uint64_t i, ent *out, long max) {
    const uint8_t *d = ino(x, i);
    if (!d || (rd16(d) & 0xF000) != 0x4000) return -1;
    uint64_t size = rd64(d + 8), off = rd64(d + 0x60), pos = 0;
    if (off > x->len || size > x->len - off) return -1;
    const uint8_t *b = x->m + off;
    long k = 0;
    while (pos + 16 <= size) {
        const uint8_t *q = b + pos;
        uint32_t in = rd32(q), type = rd32(q + 4), nl = rd32(q + 8), rl = rd32(q + 12);
        if (rl == 0) {
            if (in || type || nl) return -1;
            pos = (pos / BLK + 1) * BLK;
            continue;
        }
        if (rl < 17 || rl > size - pos || nl < 1 || nl > rl - 16 || k == max) return -1;
        out[k].ino = in;
        out[k].type = type;
        out[k].namelen = nl;
        out[k].name = q + 16;
        out[k].at = pos;
        out[k].reclen = rl;
        k++;
        pos += rl;
    }
    return k;
}

// "name:inode:type ..." of folder i.
static void listing(const mnt *x, uint64_t i, char *buf, size_t cap) {
    ent v[64];
    long k = dir_of(x, i, v, 64);
    buf[0] = 0;
    if (k < 0) {
        snprintf(buf, cap, "(bad folder %u)", (unsigned)i);
        return;
    }
    size_t used = 0;
    for (long j = 0; j < k; j++)
        used += (size_t)snprintf(buf + used, cap - used, "%s%.*s:%u:%u", j ? " " : "", (int)v[j].namelen,
                                 (const char *)v[j].name, v[j].ino, v[j].type);
}

typedef struct {
    char path[1100];
    uint32_t ino;
} found;

// Every file under folder i, by its path, as the reader's walk finds them.
static int walk(const mnt *x, uint64_t i, const char *prefix, found *out, size_t *n, size_t max, int depth) {
    if (depth > 64) return -1;
    enum { MAXE = 50000 };
    ent *v = malloc(MAXE * sizeof *v);
    if (!v) abort();
    long k = dir_of(x, i, v, MAXE);
    int rc = k < 0 ? -1 : 0;
    for (long j = 0; rc == 0 && j < k; j++) {
        if (v[j].type == 4 || v[j].type == 5) continue;
        char path[1100];
        snprintf(path, sizeof path, "%s%s%.*s", prefix, *prefix ? "/" : "", (int)v[j].namelen,
                 (const char *)v[j].name);
        const uint8_t *d = ino(x, v[j].ino);
        if (!d) rc = -1;
        else if (v[j].type == 3)
            rc = (rd16(d) & 0xF000) == 0x4000 ? walk(x, v[j].ino, path, out, n, max, depth + 1) : -1;
        else if (v[j].type == 2 && (rd16(d) & 0xF000) == 0x8000 && *n < max) {
            snprintf(out[*n].path, sizeof out[*n].path, "%s", path);
            out[*n].ino = v[j].ino;
            (*n)++;
        } else
            rc = -1;
    }
    free(v);
    return rc;
}

static uint32_t uroot_of(const mnt *x) {
    ent v[8];
    long k = dir_of(x, 0, v, 8);
    for (long j = 0; j < k; j++)
        if (v[j].type == 3 && v[j].namelen == 5 && !memcmp(v[j].name, "uroot", 5)) return v[j].ino;
    MP_FAIL_("no uroot in the super-root");
    return 0;
}

// A metadata table (inode 1, 2 or 3): its bytes in the mount.
static const uint8_t *table_of(const mnt *x, uint32_t i, uint64_t *size) {
    const uint8_t *d = ino(x, i);
    *size = d ? rd64(d + 8) : 0;
    uint64_t off = d ? rd64(d + 0x60) : 0;
    if (!d || off > x->len || *size > x->len - off) {
        MP_FAIL_("table %u out of the mount", (unsigned)i);
        *size = 0;
        return NULL;
    }
    return x->m + off;
}

// The packed value of path's hash in a flat path table (0 if absent, which no real entry is).
static uint64_t flt_find(const uint8_t *t, uint64_t size, const char *path) {
    uint64_t h = mp_flt_hash(path), count = size >= 0x40 ? rd32(t + 0x2C) : 0;
    for (uint64_t k = 0; k < count && 0x40 + k * 16 + 16 <= size; k++)
        if (rd64(t + 0x40 + k * 16) == h) return rd64(t + 0x40 + k * 16 + 8);
    return 0;
}

// flt.rs writes_the_samples_outer_table: the header both samples' outer table carries (its count
// apart), and the entries sorted ascending by hash.
static void check_flt_header(const uint8_t *t, uint64_t size, uint32_t count) {
    static const uint8_t head[0x40] = {0x01, 0, 0, 0, 0x10, 0, 0, 0, 0x40, 0, 0, 0, 0, 0, 0, 0,
                                       0,    0, 0, 0, 0,    0, 0, 0, 0,    0, 0, 0, 0, 0, 0, 0,
                                       0x7f, 'F', 'L', 'T', 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
                                       0x51, 0x4f, 0xa2, 0x26, 0xab, 0x8a, 0xca, 0x92,
                                       0x4d, 0xc4, 0x1b, 0xa4, 0x61, 0xb7, 0xbb, 0x09};
    if (!t || size < 0x40) {
        MP_FAIL_("flat path table too short");
        return;
    }
    MP_CHECK_EQ_U64(size, 0x40 + 16ull * count);
    MP_CHECK(!memcmp(t, head, 0x2C));
    MP_CHECK_EQ_U64(rd32(t + 0x2C), count);
    MP_CHECK(!memcmp(t + 0x30, head + 0x30, 0x10));
    for (uint32_t k = 1; k < count; k++) MP_CHECK(rd64(t + 0x40 + (k - 1) * 16) < rd64(t + 0x40 + k * 16));
}

// ---- the tests ----

// The afid order (sce_sys/keystone at 0, the sce_sys tree pre-order, the rest pre-order), the
// inode numbers (0-3 the super-root and the tables, folders pre-order from 4, files by folder
// post-order) and the folder entries.
MP_TEST(inner_order) {
    tree t = {0};
    add(&t, "eboot.bin", 100, 10, 1);
    add(&t, "sce_sys/param.json", 50, 11, 0);
    add(&t, KS, 96, 12, 0);
    add(&t, "sce_sys/trophy2/trophy00.ucp", 200, 13, 0);
    add(&t, "data/a.bin", 10, 14, 0);
    add(&t, "data/sub/b.bin", 20, 15, 0);
    add(&t, "z.bin", 30, 16, 0);
    mp_pkg_inner *p = plan_of(&t);
    if (!p) return;
    static const struct {
        const char *path;
        uint32_t afid, inode;
        uint64_t logical, span;
    } want[] = {
        {KS, 0, 12, 0, 96},
        {"sce_sys/param.json", 1, 13, 96, 50},
        {"sce_sys/trophy2/trophy00.ucp", 2, 11, 146, 200},
        {"eboot.bin", 3, 14, 346, 100},
        {"z.bin", 4, 15, 446, 30},
        {"data/a.bin", 5, 10, 476, 10},
        {"data/sub/b.bin", 6, 9, 486, 20},
    };
    for (size_t k = 0; k < sizeof want / sizeof want[0]; k++) {
        const mp_pkg_placed *pl = at(p, &t, want[k].path);
        if (!pl) continue;
        MP_CHECK_EQ_U64(pl->afid, want[k].afid);
        MP_CHECK_EQ_U64(pl->inode, want[k].inode);
        MP_CHECK_EQ_U64(pl->logical, want[k].logical);
        MP_CHECK_EQ_U64(pl->span, want[k].span);
        MP_CHECK_EQ_U64(mp_pkg_inner_by_afid(p, want[k].afid), index_of(&t, want[k].path));
    }
    MP_CHECK_EQ_U64(mp_pkg_inner_by_afid(p, 7), (size_t)-1);
    MP_CHECK(mp_pkg_inner_file(p, 7) == NULL);
    MP_CHECK_EQ_U64(mp_pkg_inner_data_end(p), 506);
    MP_CHECK_EQ_U64(mp_pkg_inner_content_inodes(p), 7 + 4);
    MP_CHECK_EQ_U64(mp_pkg_inner_app_files(p), 4);
    MP_CHECK_EQ_U64(mp_pkg_inner_flt_count(p), 2);

    mnt x;
    if (mount_of(p, &x) == 0) {
        char buf[512];
        listing(&x, 0, buf, sizeof buf);
        MP_CHECK_STR(buf, "inode_flat_path_table:1:2 apr_flat_path_table:2:2 afid_to_ino_table:3:2 uroot:4:3");
        listing(&x, 4, buf, sizeof buf);
        MP_CHECK_STR(buf, ".:4:4 ..:4:5 data:5:3 sce_sys:7:3 eboot.bin:14:2 z.bin:15:2");
        listing(&x, 5, buf, sizeof buf);
        MP_CHECK_STR(buf, ".:5:4 ..:4:5 sub:6:3 a.bin:10:2");
        listing(&x, 6, buf, sizeof buf);
        MP_CHECK_STR(buf, ".:6:4 ..:5:5 b.bin:9:2");
        listing(&x, 7, buf, sizeof buf);
        MP_CHECK_STR(buf, ".:7:4 ..:4:5 trophy2:8:3 keystone:12:2 param.json:13:2");
        listing(&x, 8, buf, sizeof buf);
        MP_CHECK_STR(buf, ".:8:4 ..:7:5 trophy00.ucp:11:2");
        MP_CHECK_EQ_U64(x.n, 16);
        // The super-root and the three tables, then the folders: mode, nlink, flags, parent (db2)
        // and the offset of the folder's entry in its parent (db3).
        static const struct {
            uint32_t i;
            uint16_t mode, nlink;
            uint32_t flags;
            int32_t parent, dirent;
        } node[] = {
            {0, 0x416d, 1, 0x20010, -1, -1}, {1, 0x816d, 1, 0x20010, -1, -1}, {2, 0x816d, 1, 0x20010, -1, -1},
            {3, 0x816d, 1, 0x20010, -1, -1}, {4, 0x416d, 5, 0x10, -1, -1},     {5, 0x416d, 3, 0x10, 4, 48},
            {6, 0x416d, 2, 0x10, 5, 48},     {7, 0x4168, 3, 0x20010, 4, 72}, {8, 0x4168, 2, 0x20010, 7, 48},
        };
        for (size_t k = 0; k < sizeof node / sizeof node[0]; k++) {
            const uint8_t *d = ino(&x, node[k].i);
            if (!d) {
                MP_FAIL_("no inode %u", (unsigned)node[k].i);
                continue;
            }
            MP_CHECK_EQ_U64(rd16(d), node[k].mode);
            MP_CHECK_EQ_U64(rd16(d + 2), node[k].nlink);
            MP_CHECK_EQ_U64(rd32(d + 4), node[k].flags);
            MP_CHECK_EQ_U64(rd32(d + 0x68), 0xFFFFFFFFu);
            MP_CHECK_EQ_U64(rd32(d + 0x6C), (uint32_t)node[k].parent);
            MP_CHECK_EQ_U64(rd32(d + 0x70), (uint32_t)node[k].dirent);
        }
        // Files: the afid at db1, the parent at db2, the entry's offset at db3.
        const uint8_t *eb = ino(&x, 14), *z = ino(&x, 15), *k = ino(&x, 12), *pj = ino(&x, 13);
        if (eb && z && k && pj) {
            MP_CHECK_EQ_U64(rd32(eb + 0x68), 3);
            MP_CHECK_EQ_U64(rd32(eb + 0x6C), 4);
            MP_CHECK_EQ_U64(rd32(eb + 0x70), 96);
            MP_CHECK_EQ_U64(rd32(z + 0x70), 128);
            MP_CHECK_EQ_U64(rd32(k + 0x6C), 7);
            MP_CHECK_EQ_U64(rd32(k + 0x70), 72);
            MP_CHECK_EQ_U64(rd32(pj + 0x70), 104);
            MP_CHECK_EQ_U64(rd16(eb), 0x816d);
            MP_CHECK_EQ_U64(rd16(k), 0x8168);
        }
    }
    free(x.m);
    mp_pkg_inner_free(p);
    tree_free(&t);

    // Sub-folders go by name, not by path: data-x sorts before data/sub as a path but after data as
    // a name, so the pre-order is uroot, data, data/sub, data-x, sce_sys.
    add(&t, "data-x/y.bin", 5, 1, 0);
    add(&t, "data/sub/c.bin", 5, 1, 0);
    add(&t, KS, 96, 1, 0);
    p = plan_of(&t);
    if (p && mount_of(p, &x) == 0) {
        char buf[512];
        listing(&x, 4, buf, sizeof buf);
        MP_CHECK_STR(buf, ".:4:4 ..:4:5 data:5:3 data-x:7:3 sce_sys:8:3");
        listing(&x, 5, buf, sizeof buf);
        MP_CHECK_STR(buf, ".:5:4 ..:4:5 sub:6:3");
        MP_CHECK_EQ_U64(at(p, &t, "data/sub/c.bin")->inode, 9);
        MP_CHECK_EQ_U64(at(p, &t, "data-x/y.bin")->inode, 10);
        MP_CHECK_EQ_U64(at(p, &t, KS)->inode, 11);
        MP_CHECK_EQ_U64(at(p, &t, "data/sub/c.bin")->afid, 1);
        MP_CHECK_EQ_U64(at(p, &t, "data-x/y.bin")->afid, 2);
        free(x.m);
    }
    mp_pkg_inner_free(p);
    tree_free(&t);
}

// Checks the spread rules over the afid order: starts never share a 16-byte unit, at most 16
// starts of files with bytes in one ublock, no overlap, each span up to the next start (the last:
// its size), an empty file's being the 1-16 bytes of the step to the next unit.
static void check_spread(const mp_pkg_inner *p, const tree *t, int capped) {
    uint64_t prev_start = 0, end = 0, ub = (uint64_t)-1;
    unsigned in_ub = 0;
    for (size_t a = 0; a < t->n; a++) {
        size_t i = mp_pkg_inner_by_afid(p, a);
        const mp_pkg_placed *pl = mp_pkg_inner_file(p, i);
        if (!pl) {
            MP_FAIL_("afid %u has no file", (unsigned)a);
            return;
        }
        MP_CHECK_EQ_U64(pl->afid, a);
        if (a) {
            if (pl->logical / 16 == prev_start / 16) MP_FAIL_("afid %u shares a 16-byte unit", (unsigned)a);
            if (pl->logical < end) MP_FAIL_("afid %u overlaps the one before", (unsigned)a);
        }
        if (pl->logical / UB != ub) {
            ub = pl->logical / UB;
            in_ub = 0;
        }
        if (t->f[i].size) in_ub++;
        if (capped && in_ub > 16) MP_FAIL_("afid %u is start %u in its ublock", (unsigned)a, in_ub);
        if (a + 1 < t->n) {
            const mp_pkg_placed *nx = mp_pkg_inner_file(p, mp_pkg_inner_by_afid(p, a + 1));
            if (!nx) return;
            MP_CHECK_EQ_U64(pl->span, nx->logical - pl->logical);
            if (!t->f[i].size) MP_CHECK(pl->span >= 1 && pl->span <= 16);
        } else
            MP_CHECK_EQ_U64(pl->span, t->f[i].size);
        prev_start = pl->logical;
        end = pl->logical + t->f[i].size;
    }
}

MP_TEST(inner_spread) {
    // 40 files of 100 bytes after the keystone: the 17th start (afid 16) opens the next ublock,
    // and the 33rd the one after; the gap belongs to the span of the file before.
    tree t = {0};
    char path[64];
    add(&t, KS, 96, 1, 0);
    for (int k = 0; k < 40; k++) {
        snprintf(path, sizeof path, "data/f%02d.bin", k);
        add(&t, path, 100, 1, 0);
    }
    mp_pkg_inner *p = plan_of(&t);
    if (p) {
        check_spread(p, &t, 1);
        MP_CHECK_EQ_U64(mp_pkg_inner_file(p, mp_pkg_inner_by_afid(p, 15))->logical, 96 + 14 * 100);
        MP_CHECK_EQ_U64(mp_pkg_inner_file(p, mp_pkg_inner_by_afid(p, 15))->span, UB - (96 + 14 * 100));
        MP_CHECK_EQ_U64(mp_pkg_inner_file(p, mp_pkg_inner_by_afid(p, 16))->logical, UB);
        MP_CHECK_EQ_U64(mp_pkg_inner_file(p, mp_pkg_inner_by_afid(p, 32))->logical, 2 * UB);
        MP_CHECK_EQ_U64(mp_pkg_inner_data_end(p), 2 * UB + 9 * 100);
    }
    mp_pkg_inner_free(p);
    tree_free(&t);

    // Files under 16 bytes and an empty one: each start moves up to a 16-byte unit of its own.
    add(&t, KS, 96, 1, 0);
    add(&t, "a/0.bin", 5, 1, 0);
    add(&t, "a/1.bin", 5, 1, 0);
    add(&t, "a/2.bin", 0, 1, 0);
    add(&t, "a/3.bin", 3, 1, 0);
    add(&t, "a/4.bin", 20, 1, 0);
    p = plan_of(&t);
    if (p) {
        check_spread(p, &t, 1);
        static const uint64_t logical[] = {0, 96, 112, 128, 144, 160}, span[] = {96, 16, 16, 16, 16, 20};
        for (size_t a = 0; a < 6; a++) {
            MP_CHECK_EQ_U64(mp_pkg_inner_file(p, mp_pkg_inner_by_afid(p, a))->logical, logical[a]);
            MP_CHECK_EQ_U64(mp_pkg_inner_file(p, mp_pkg_inner_by_afid(p, a))->span, span[a]);
        }
        MP_CHECK_EQ_U64(mp_pkg_inner_data_end(p), 180);
    }
    mp_pkg_inner_free(p);
    tree_free(&t);

    // kraken_image.rs plan_blocks: an empty file between two others spans the gap up to the next
    // start (here 11 bytes: it starts at 117, the next file at 128); an empty last file spans 0,
    // and the data ends at its start.
    add(&t, KS, 96, 1, 0);
    add(&t, "b/0.bin", 21, 1, 0);
    add(&t, "b/1.bin", 0, 1, 0);
    add(&t, "b/2.bin", 4, 1, 0);
    p = plan_of(&t);
    if (p) {
        check_spread(p, &t, 1);
        static const uint64_t logical[] = {0, 96, 117, 128}, span[] = {96, 21, 11, 4};
        for (size_t a = 0; a < 4; a++) {
            MP_CHECK_EQ_U64(mp_pkg_inner_file(p, mp_pkg_inner_by_afid(p, a))->logical, logical[a]);
            MP_CHECK_EQ_U64(mp_pkg_inner_file(p, mp_pkg_inner_by_afid(p, a))->span, span[a]);
        }
    }
    mp_pkg_inner_free(p);
    tree_free(&t);
    add(&t, KS, 96, 1, 0);
    add(&t, "c/0.bin", 5, 1, 0);
    add(&t, "c/1.bin", 0, 1, 0);
    p = plan_of(&t);
    if (p) {
        check_spread(p, &t, 1);
        MP_CHECK_EQ_U64(at(p, &t, "c/0.bin")->span, 16);
        MP_CHECK_EQ_U64(at(p, &t, "c/1.bin")->logical, 112);
        MP_CHECK_EQ_U64(at(p, &t, "c/1.bin")->span, 0);
        MP_CHECK_EQ_U64(mp_pkg_inner_data_end(p), 112);
    }
    mp_pkg_inner_free(p);
    tree_free(&t);

    // plan.rs spreading_caps_file_starts_per_ublock: 200 files of 4000 bytes with an empty file
    // after every 16th, where each gap opens in name order.
    add(&t, KS, 96, 1, 0);
    for (int k = 0; k < 200; k++) {
        snprintf(path, sizeof path, "d/%03d", k);
        add(&t, path, 4000, 1, 0);
    }
    for (int k = 15; k < 200; k += 16) {
        snprintf(path, sizeof path, "d/%03de", k);
        add(&t, path, 0, 1, 0);
    }
    p = plan_of(&t);
    if (p) {
        check_spread(p, &t, 1);
        MP_CHECK(mp_pkg_inner_data_end(p) > UB);
    }
    mp_pkg_inner_free(p);
    tree_free(&t);

    // ps5upload moves to the next ublock only once its flat image (each file on a 64 KiB boundary
    // of its own) reaches that ublock: after 80,000 empty files the 16 small files that follow
    // start in ublock 4 with the flat extent at 17 x 64 KiB, so the jump waits for the 19th.
    add(&t, KS, 96, 1, 0);
    for (int k = 0; k < 80000; k++) {
        snprintf(path, sizeof path, "e/%05d", k);
        add(&t, path, 0, 1, 0);
    }
    for (int k = 0; k < 20; k++) {
        snprintf(path, sizeof path, "s/%02d", k);
        add(&t, path, 16, 1, 0);
    }
    p = plan_of(&t);
    if (p) {
        check_spread(p, &t, 0);
        MP_CHECK_EQ_U64(at(p, &t, "e/79999")->logical, 96 + 16ull * 79999);
        MP_CHECK_EQ_U64(at(p, &t, "s/00")->logical, 0x138860);
        MP_CHECK_EQ_U64(at(p, &t, "s/18")->logical, 0x138860 + 18 * 16);
        MP_CHECK_EQ_U64(at(p, &t, "s/18")->span, 0x140000 - (0x138860 + 18 * 16));
        MP_CHECK_EQ_U64(at(p, &t, "s/19")->logical, 0x140000);
    }
    mp_pkg_inner_free(p);
    tree_free(&t);
}

static void check_base(const mp_pkg_inner *p, const tree *t) {
    uint64_t end = 0;
    for (size_t i = 0; i < t->n; i++) {
        const mp_pkg_placed *pl = mp_pkg_inner_file(p, i);
        if (pl && pl->logical + t->f[i].size > end) end = pl->logical + t->f[i].size;
    }
    uint64_t de = mp_pkg_inner_data_end(p), mb = mp_pkg_inner_meta_base(p), mount = mp_pkg_inner_mount(p);
    MP_CHECK_EQ_U64(de, end);
    MP_CHECK_EQ_U64(mb, (de + 0x400000) / UB * UB);
    MP_CHECK_EQ_U64(mb % UB, 0);
    MP_CHECK_EQ_U64(mount % BLK, 0);
    MP_CHECK(mount > mb);
}

MP_TEST(inner_meta_base) {
    tree t = {0};
    char path[64];
    add(&t, KS, 96, 1, 0);
    mp_pkg_inner *p = plan_of(&t);
    if (p) {
        check_base(p, &t);
        MP_CHECK_EQ_U64(mp_pkg_inner_meta_base(p), 0x400000);
    }
    mp_pkg_inner_free(p);
    // The last file fills the 16th start of ublock 0: the cursor jumps to the next ublock, the data
    // still ends with that file.
    for (int k = 0; k < 15; k++) {
        snprintf(path, sizeof path, "f%02d", k);
        add(&t, path, 100, 1, 0);
    }
    p = plan_of(&t);
    if (p) {
        check_base(p, &t);
        MP_CHECK_EQ_U64(mp_pkg_inner_data_end(p), 96 + 15 * 100);
        MP_CHECK_EQ_U64(at(p, &t, "f14")->span, 100);
    }
    mp_pkg_inner_free(p);
    tree_free(&t);
    // Data ending one byte before a ublock boundary, and at it: the base moves up by a ublock.
    for (int k = 0; k < 2; k++) {
        add(&t, KS, 96, 1, 0);
        add(&t, "big", UB - 96 - 1 + (uint64_t)k, 1, 0);
        p = plan_of(&t);
        if (p) {
            check_base(p, &t);
            MP_CHECK_EQ_U64(mp_pkg_inner_data_end(p), UB - 1 + (uint64_t)k);
            MP_CHECK_EQ_U64(mp_pkg_inner_meta_base(p), k ? 0x440000 : 0x400000);
        }
        mp_pkg_inner_free(p);
        tree_free(&t);
    }
}

// Paths of about 150 bytes, so the data folder's entries outgrow one 64 KiB block.
static void long_name(char *out, size_t cap, int k) {
    snprintf(out, cap, "data/copper_vale_%03d_", k);
    size_t n = strlen(out);
    while (n < 5 + 150) out[n++] = (char)('a' + (k + (int)n) % 26);
    out[n] = 0;
}

static void game400(tree *t) {
    char path[256];
    add(t, KS, 96, 1000, 0);
    add(t, "sce_sys/param.json", 300, 1001, 0);
    add(t, "eboot.bin", 64, 1002, 1);
    for (int k = 0; k < 397; k++) {
        long_name(path, sizeof path, k);
        add(t, path, k == 7 ? 0 : (uint64_t)(k * 37 % 5000 + 1), 2000 + k, 0);
    }
}

MP_TEST(inner_metadata_reads) {
    tree t = {0};
    game400(&t);
    mp_pkg_inner *p = plan_of(&t);
    mnt x;
    if (!p || mount_of(p, &x) != 0) {
        mp_pkg_inner_free(p);
        tree_free(&t);
        return;
    }
    // The superblock: version, magic, block size, inode count, mount blocks, and the inode table
    // (two blocks for 407 inodes) at 0x40, 0x58, 0x60 and 0xB0, its absolute block at 0xD8.
    const uint8_t *s = x.m + x.sb;
    MP_CHECK_EQ_U64(rd64(s), 2);
    MP_CHECK_EQ_U64(rd64(s + 8), 20130315);
    MP_CHECK_EQ_U64(rd32(s + 0x20), BLK);
    MP_CHECK_EQ_U64(rd64(s + 0x28), 1);
    MP_CHECK_EQ_U64(rd64(s + 0x30), 4 + 3 + 400);
    MP_CHECK_EQ_U64(rd64(s + 0x38), mp_pkg_inner_mount(p) / BLK);
    MP_CHECK_EQ_U64(rd64(s + 0x40), 2);
    MP_CHECK_EQ_U64(rd16(s + 0x52), 1);
    MP_CHECK_EQ_U64(rd32(s + 0x54), 0x10);
    MP_CHECK_EQ_U64(rd64(s + 0x58), 2 * BLK);
    MP_CHECK_EQ_U64(rd64(s + 0x60), 2 * BLK);
    MP_CHECK_EQ_U64(rd64(s + 0xB0), 2);
    MP_CHECK_EQ_U64(rd64(s + 0xD8), x.sb / BLK + 1);
    MP_CHECK_EQ_U64(s[0x1A], 1);
    MP_CHECK_EQ_U64(rd16(s + 0x1C), 0x18);
    MP_CHECK_EQ_U64(s[0x368], 1);
    for (int k = 0; k < 4; k++) MP_CHECK_EQ_U64(rd64(s + 0x68 + 8 * k), GEN);
    MP_CHECK_EQ_U64(rd64(s + 0x88), 0);

    // Every file, found by walking uroot, at its own inode, with its size, place, afid and dates
    // (D11: its own mtime in all four times); the folders and the super-root carry gen_mtime.
    found *fv = malloc(500 * sizeof *fv);
    size_t nf = 0, second_block = 0;
    if (!fv) abort();
    MP_CHECK(walk(&x, uroot_of(&x), "", fv, &nf, 500, 0) == 0);
    MP_CHECK_EQ_U64(nf, 400);
    for (size_t k = 0; k < nf; k++) {
        if (fv[k].ino >= 390) second_block++;
        size_t i = index_of(&t, fv[k].path);
        const mp_pkg_placed *pl = mp_pkg_inner_file(p, i);
        const uint8_t *d = ino(&x, fv[k].ino);
        if (!pl || !d) {
            MP_FAIL_("%s found but not given", fv[k].path);
            continue;
        }
        MP_CHECK_EQ_U64(fv[k].ino, pl->inode);
        MP_CHECK_EQ_U64(rd64(d + 8), t.f[i].size);
        MP_CHECK_EQ_U64(rd64(d + 0x10), t.f[i].size);
        MP_CHECK_EQ_U64(rd64(d + 0x60), pl->logical);
        MP_CHECK_EQ_U64(rd32(d + 0x68), pl->afid);
        for (int k2 = 0; k2 < 4; k2++) MP_CHECK_EQ_U64(rd64(d + 0x18 + 8 * k2), t.f[i].mtime);
        for (int k2 = 0; k2 < 4; k2++) MP_CHECK_EQ_U64(rd32(d + 0x38 + 4 * k2), 0);
        int sce = !strncmp(fv[k].path, "sce_sys/", 8);
        uint32_t flags = 0x10 | (t.f[i].module ? 0x40 : 0x20) | (sce ? 0x20000 : 0);
        MP_CHECK_EQ_U64(rd32(d + 4), flags);
    }
    MP_CHECK_EQ_U64(second_block, 407 - 390);
    // Inodes 0-3, then uroot (4), data (5), sce_sys (6).
    for (uint32_t i = 0; i < 7; i++) {
        const uint8_t *d = ino(&x, i);
        for (int k2 = 0; d && k2 < 4; k2++) MP_CHECK_EQ_U64(rd64(d + 0x18 + 8 * k2), GEN);
    }
    // The data folder runs over two blocks, no entry crossing into the second.
    const uint8_t *dd = ino(&x, 5);
    MP_CHECK(dd && rd64(dd + 8) == 2 * BLK);
    ent *v = malloc(500 * sizeof *v);
    if (!v) abort();
    long ne = dir_of(&x, 5, v, 500);
    MP_CHECK_EQ_U64(ne, 2 + 397);
    int stretched = 0;
    for (long k = 0; k < ne; k++) {
        MP_CHECK_EQ_U64(v[k].at / BLK, (v[k].at + v[k].reclen - 1) / BLK);
        if (k + 1 < ne) MP_CHECK_EQ_U64(v[k + 1].at, v[k].at + v[k].reclen);
        if (v[k].reclen > (v[k].namelen + 17 + 7) / 8 * 8) {
            stretched++;
            MP_CHECK_EQ_U64((v[k].at + v[k].reclen) % BLK, 0);
        }
    }
    MP_CHECK_EQ_U64(stretched, 1);
    free(v);

    // The flat path tables: inode 1 holds every folder below uroot and every file, inode 2 the
    // files outside sce_sys; inode 3 is the afid table.
    uint64_t size;
    const uint8_t *flt = table_of(&x, 1, &size);
    check_flt_header(flt, size, 2 + 400);
    const uint8_t *apr = table_of(&x, 2, &size);
    uint64_t apr_size = size;
    check_flt_header(apr, apr_size, 398);
    if (flt && apr) {
        uint64_t fsize = 0x40 + 16 * 402;
        for (size_t i = 0; i < t.n; i++) {
            const mp_pkg_placed *pl = mp_pkg_inner_file(p, i);
            int sce = !strncmp(t.f[i].path, "sce_sys/", 8);
            uint64_t want = pl->inode | (sce ? 0x80000000ull : 0) | (uint64_t)pl->afid << 40 |
                            (t.f[i].size ? 0 : 0x20000000ull);
            MP_CHECK_EQ_U64(flt_find(flt, fsize, t.f[i].path), want);
            if (!sce) MP_CHECK_EQ_U64(flt_find(apr, apr_size, t.f[i].path), t.f[i].size | (uint64_t)pl->afid << 40);
        }
        MP_CHECK_EQ_U64(flt_find(flt, fsize, "data"), 5 | 0x40000000ull | 0xFFFFFFull << 40);
        MP_CHECK_EQ_U64(flt_find(flt, fsize, "sce_sys"), 6 | 0xC0000000ull | 0xFFFFFFull << 40);
    }
    const uint8_t *afid = table_of(&x, 3, &size);
    MP_CHECK_EQ_U64(size, 4 * (400 + 3));
    if (afid && size == 4 * 403) {
        MP_CHECK_EQ_U64(rd32(afid), 402);
        for (size_t a = 0; a < 400; a++)
            MP_CHECK_EQ_U64(rd32(afid + 4 + 4 * a), mp_pkg_inner_file(p, mp_pkg_inner_by_afid(p, a))->inode);
        MP_CHECK_EQ_U64(rd32(afid + 4 * 401), 0xFFFFFFFFu);
        MP_CHECK_EQ_U64(rd32(afid + 4 * 402), 0xFFFFFFFFu);
    }
    free(fv);
    free(x.m);
    mp_pkg_inner_free(p);
    tree_free(&t);
}

// The same files in another order give the same plan and the same bytes.
MP_TEST(inner_deterministic) {
    tree a = {0}, b = {0};
    game400(&a);
    for (size_t k = a.n; k-- > 0;) add(&b, a.f[(k * 7) % a.n].path, a.f[(k * 7) % a.n].size,
                                         a.f[(k * 7) % a.n].mtime, a.f[(k * 7) % a.n].module);
    MP_CHECK_EQ_U64(a.n, b.n);
    mp_pkg_inner *p = plan_of(&a), *q = plan_of(&b);
    if (p && q) {
        for (size_t i = 0; i < a.n; i++) {
            const mp_pkg_placed *x = mp_pkg_inner_file(p, i), *y = at(q, &b, a.f[i].path);
            if (y) MP_CHECK(!memcmp(x, y, sizeof *x));
        }
        MP_CHECK_EQ_U64(mp_pkg_inner_mount(p), mp_pkg_inner_mount(q));
        uint8_t *r1 = NULL, *r2 = NULL;
        size_t l1 = 0, l2 = 0;
        mp_err e;
        MP_CHECK(mp_pkg_inner_metadata(p, &r1, &l1, &e) == 0);
        MP_CHECK(mp_pkg_inner_metadata(q, &r2, &l2, &e) == 0);
        MP_CHECK(r1 && r2 && l1 == l2 && !memcmp(r1, r2, l1));
        free(r1);
        free(r2);
    }
    mp_pkg_inner_free(p);
    mp_pkg_inner_free(q);
    tree_free(&a);
    tree_free(&b);
}

static uint32_t flags_of(const mnt *x, const mp_pkg_placed *pl) {
    const uint8_t *d = pl ? ino(x, pl->inode) : NULL;
    return d ? rd32(d + 4) : 0;
}

MP_TEST(inner_against_rust) {
    tree t = {0};
    mnt x;
    // plan.rs reproduces_the_websample_geometry (its sample's inner sizes): 3 folders, 7 content
    // inodes, 3 app files, a 10-block metadata region. Spread, m.dat moves from 12858 (the 16-byte
    // unit of 00.dat) to 12864 and z.dat follows; the data then ends at 42540 and meta_base is the
    // 0x400000 plan.rs measured on that sample (from 0xA626), with the inode table at block 0x41.
    add(&t, KS, 96, 1, 0);
    add(&t, "sce_sys/about/right.sprx", 12752, 1, 1);
    add(&t, "00.dat", 10, 1, 0);
    add(&t, "m.dat", 14942, 1, 0);
    add(&t, "z.dat", 14734, 1, 0);
    mp_pkg_inner *p = plan_of(&t);
    if (p) {
        static const uint64_t logical[] = {0, 96, 12848, 12864, 27806};
        for (size_t a = 0; a < 5; a++)
            MP_CHECK_EQ_U64(mp_pkg_inner_file(p, mp_pkg_inner_by_afid(p, a))->logical, logical[a]);
        MP_CHECK_EQ_U64(mp_pkg_inner_content_inodes(p), 7);
        MP_CHECK_EQ_U64(mp_pkg_inner_app_files(p), 3);
        MP_CHECK_EQ_U64(mp_pkg_inner_data_end(p), 42540);
        MP_CHECK_EQ_U64(mp_pkg_inner_meta_base(p), 0x400000);
        MP_CHECK_EQ_U64(mp_pkg_inner_mount(p) - mp_pkg_inner_meta_base(p), 10 * BLK);
        if (mount_of(p, &x) == 0) {
            MP_CHECK_EQ_U64(rd64(x.m + x.sb + 0xD8), 0x41);
            MP_CHECK_EQ_U64(rd64(x.m + x.sb + 0x30), 4 + 3 + 5);
            free(x.m);
        }
    }
    mp_pkg_inner_free(p);
    tree_free(&t);

    // plan.rs's COMPRESSED_META_GAP: two more references' data ends and metadata bases, and the
    // inode table's block the superblock records at 0xD8 (read from the region: these mounts are
    // too big for a buffer).
    static const struct {
        uint64_t end, base, table;
    } ref[] = {{0x3f68d373feull, 0x3f69100000ull, 0x3f6911ull}, {0x5736f513ull, 0x57740000ull, 0x5775ull}};
    mp_err e;
    for (size_t k = 0; k < 2; k++) {
        add(&t, KS, 96, 1, 0);
        add(&t, "pak", ref[k].end - 96, 1, 0);
        p = plan_of(&t);
        if (p) {
            MP_CHECK_EQ_U64(mp_pkg_inner_data_end(p), ref[k].end);
            MP_CHECK_EQ_U64(mp_pkg_inner_meta_base(p), ref[k].base);
            uint8_t *r = NULL;
            size_t len = 0;
            MP_CHECK(mp_pkg_inner_metadata(p, &r, &len, &e) == 0);
            if (r) MP_CHECK_EQ_U64(rd64(r + 0xD8), ref[k].table);
            free(r);
        }
        mp_pkg_inner_free(p);
        tree_free(&t);
    }

    // plan.rs inodes_follow_the_measured_order: folders 4 uroot, 5 data, 6 sce_sys, 7 sce_sys/about;
    // files by folder post-order; the afid table [8, 11, 12, 10, 13, 8, 9, -1, -1] (its count
    // happens to equal the first file inode here).
    add(&t, "eboot.bin", 10, 1, 0);
    add(&t, "sce_sys/param.json", 10, 1, 0);
    add(&t, "sce_sys/about/right.sprx", 10, 1, 0);
    add(&t, "data/a.bin", 10, 1, 0);
    add(&t, "data/b.bin", 10, 1, 0);
    add(&t, KS, 96, 1, 0);
    p = plan_of(&t);
    if (p && mount_of(p, &x) == 0) {
        static const struct {
            const char *path;
            uint32_t inode;
        } want[] = {{"data/a.bin", 8},  {"data/b.bin", 9},          {"sce_sys/about/right.sprx", 10},
                    {KS, 11},           {"sce_sys/param.json", 12}, {"eboot.bin", 13}};
        for (size_t k = 0; k < 6; k++) MP_CHECK_EQ_U64(at(p, &t, want[k].path)->inode, want[k].inode);
        char buf[256];
        listing(&x, 4, buf, sizeof buf);
        MP_CHECK_STR(buf, ".:4:4 ..:4:5 data:5:3 sce_sys:6:3 eboot.bin:13:2");
        listing(&x, 6, buf, sizeof buf);
        MP_CHECK_STR(buf, ".:6:4 ..:4:5 about:7:3 keystone:11:2 param.json:12:2");
        uint64_t size;
        const uint8_t *afid = table_of(&x, 3, &size);
        static const int32_t table[] = {8, 11, 12, 10, 13, 8, 9, -1, -1};
        MP_CHECK_EQ_U64(size, sizeof table);
        for (size_t k = 0; afid && size == sizeof table && k < 9; k++)
            MP_CHECK_EQ_U64(rd32(afid + 4 * k), (uint32_t)table[k]);
        free(x.m);
    }
    mp_pkg_inner_free(p);
    tree_free(&t);

    // plan.rs executables_are_flagged_as_modules: 0x50 for a module, 0x30 for anything else, the
    // sce_sys bit on top; a "module" under 4 bytes cannot have the header (mark_modules).
    add(&t, "eboot.bin", 64, 1, 1);
    add(&t, "sce_sys/about/right.sprx", 64, 1, 1);
    add(&t, "data/level.pak", 64, 1, 0);
    add(&t, "data/tiny.prx", 3, 1, 1);
    add(&t, KS, 96, 1, 0);
    p = plan_of(&t);
    if (p && mount_of(p, &x) == 0) {
        MP_CHECK_EQ_U64(flags_of(&x, at(p, &t, "eboot.bin")), 0x50);
        MP_CHECK_EQ_U64(flags_of(&x, at(p, &t, "sce_sys/about/right.sprx")), 0x20050);
        MP_CHECK_EQ_U64(flags_of(&x, at(p, &t, "data/level.pak")), 0x30);
        MP_CHECK_EQ_U64(flags_of(&x, at(p, &t, "data/tiny.prx")), 0x30);
        MP_CHECK_EQ_U64(flags_of(&x, at(p, &t, KS)), 0x20030);
        free(x.m);
    }
    mp_pkg_inner_free(p);
    tree_free(&t);

    // plan.rs pfs_version_dat_is_not_app_payload.
    add(&t, "eboot.bin", 10, 1, 0);
    add(&t, "pfs-version.dat", 10, 1, 0);
    add(&t, KS, 96, 1, 0);
    p = plan_of(&t);
    if (p) {
        MP_CHECK_EQ_U64(mp_pkg_inner_app_files(p), 1);
        MP_CHECK_EQ_U64(mp_pkg_inner_flt_count(p), 2);
    }
    mp_pkg_inner_free(p);
    tree_free(&t);
    // Nothing outside sce_sys: the apr table is empty and the FIH's 0xF8 is 1.
    add(&t, KS, 96, 1, 0);
    p = plan_of(&t);
    if (p) {
        MP_CHECK_EQ_U64(mp_pkg_inner_flt_count(p), 1);
        MP_CHECK_EQ_U64(mp_pkg_inner_app_files(p), 0);
        MP_CHECK_EQ_U64(mp_pkg_inner_content_inodes(p), 2);
    }
    mp_pkg_inner_free(p);
    tree_free(&t);

    // plan.rs keystone_is_generated_when_absent: here the keystone is the game's own (D10), so a
    // tree without one is refused.
    add(&t, "eboot.bin", 100, 1, 0);
    e.msg[0] = 0;
    p = (mp_pkg_inner *)&t;
    MP_CHECK(mp_pkg_inner_plan(t.f, t.n, GEN, &p, &e) == -1);
    MP_CHECK(p == NULL);
    MP_CHECK_CONTAINS(e.msg, "no sce_sys/keystone");
    tree_free(&t);

    // plan.rs no_dirent_crosses_a_block and dirent_offsets_are_eight_byte_packed: 4000 entries of
    // 40 bytes in one folder; the entry before a block's end takes up the slack; ".", ".." and
    // "eboot.bin" take 24, 24 and 32 bytes.
    char path[64];
    add(&t, KS, 96, 1, 0);
    add(&t, "eboot.bin", 1, 1, 0);
    for (int k = 0; k < 4000; k++) {
        snprintf(path, sizeof path, "t/texture_%05d_long.png", k);
        add(&t, path, 1, 1, 0);
    }
    p = plan_of(&t);
    if (p && mount_of(p, &x) == 0) {
        ent v[8];
        long n = dir_of(&x, 4, v, 8);
        MP_CHECK_EQ_U64(n, 5);
        if (n == 5) {
            MP_CHECK_EQ_U64(v[0].reclen, 24);
            MP_CHECK_EQ_U64(v[1].reclen, 24);
            MP_CHECK_EQ_U64(v[4].reclen, 32);
        }
        ent *w = malloc(4100 * sizeof *w);
        if (!w) abort();
        n = dir_of(&x, 6, w, 4100);
        MP_CHECK_EQ_U64(n, 4002);
        int stretched = 0;
        for (long k = 0; k < n; k++) {
            MP_CHECK_EQ_U64(w[k].at / BLK, (w[k].at + w[k].reclen - 1) / BLK);
            uint64_t own = (w[k].namelen + 17 + 7) / 8 * 8;
            MP_CHECK(w[k].reclen >= own);
            if (w[k].reclen > own) {
                stretched++;
                MP_CHECK_EQ_U64((w[k].at + w[k].reclen) % BLK, 0);
            }
            if (k + 1 < n) MP_CHECK_EQ_U64(w[k + 1].at, w[k].at + w[k].reclen);
        }
        MP_CHECK(stretched > 0);
        const uint8_t *d = ino(&x, 6);
        MP_CHECK(d && rd64(d + 8) == 3 * BLK);
        free(w);
        free(x.m);
    }
    mp_pkg_inner_free(p);
    tree_free(&t);

    // plan.rs every_file_gets_a_distinct_afid.
    add(&t, "eboot.bin", 10, 1, 0);
    add(&t, "data/one.bin", 10, 1, 0);
    add(&t, "sce_sys/param.json", 10, 1, 0);
    add(&t, "sce_sys/icon0.png", 10, 1, 0);
    add(&t, "sce_sys/about/right.sprx", 10, 1, 0);
    add(&t, KS, 96, 1, 0);
    p = plan_of(&t);
    if (p) {
        int seen[6] = {0};
        for (size_t i = 0; i < t.n; i++) {
            uint32_t a = mp_pkg_inner_file(p, i)->afid;
            if (a < 6) seen[a]++;
            MP_CHECK_EQ_U64(mp_pkg_inner_by_afid(p, a), i);
        }
        for (int a = 0; a < 6; a++) MP_CHECK_EQ_U64(seen[a], 1);
        // The keystone opens the layout although sce_sys/icon0.png sorts before it.
        static const char *const order[] = {KS, "sce_sys/icon0.png", "sce_sys/param.json",
                                            "sce_sys/about/right.sprx", "eboot.bin", "data/one.bin"};
        for (size_t a = 0; a < 6; a++) MP_CHECK_EQ_U64(mp_pkg_inner_by_afid(p, a), index_of(&t, order[a]));
        MP_CHECK_EQ_U64(at(p, &t, KS)->logical, 0);
        MP_CHECK_EQ_U64(at(p, &t, "sce_sys/icon0.png")->logical, 96);
    }
    mp_pkg_inner_free(p);
    tree_free(&t);

    // plan.rs afid_table_leads_with_its_entry_count: the count, not the first file inode.
    for (int k = 0; k < 40; k++) {
        snprintf(path, sizeof path, "data/d%02d/f.bin", k);
        add(&t, path, 10, 1, 0);
    }
    add(&t, "eboot.bin", 10, 1, 0);
    add(&t, KS, 96, 1, 0);
    p = plan_of(&t);
    if (p && mount_of(p, &x) == 0) {
        uint64_t size;
        const uint8_t *afid = table_of(&x, 3, &size);
        if (afid) {
            MP_CHECK_EQ_U64(rd32(afid), 42 + 2);
            MP_CHECK_EQ_U64(size / 4 - 1, 44);
        }
        // Folders: uroot, data, d00-d39, sce_sys; the first file inode is 4 + 43 = 47.
        MP_CHECK_EQ_U64(at(p, &t, "data/d00/f.bin")->inode, 4 + 43);
        free(x.m);
    }
    mp_pkg_inner_free(p);
    tree_free(&t);

    // plan.rs paths_that_differ_only_by_case_are_refused_together: naming both; a folder spelt two
    // ways counts; same-case repeats of a folder are fine.
    add(&t, "eboot.bin", 10, 1, 0);
    add(&t, "x.bin", 10, 1, 0);
    add(&t, "X.BIN", 10, 1, 0);
    add(&t, KS, 96, 1, 0);
    MP_CHECK(mp_pkg_inner_plan(t.f, t.n, GEN, &p, &e) == -1);
    MP_CHECK_CONTAINS(e.msg, "\"X.BIN\"");
    MP_CHECK_CONTAINS(e.msg, "\"x.bin\"");
    tree_free(&t);
    add(&t, "Data/a.bin", 10, 1, 0);
    add(&t, "data/b.bin", 10, 1, 0);
    add(&t, KS, 96, 1, 0);
    MP_CHECK(mp_pkg_inner_plan(t.f, t.n, GEN, &p, &e) == -1);
    MP_CHECK_CONTAINS(e.msg, "\"Data\"");
    MP_CHECK_CONTAINS(e.msg, "\"data\"");
    tree_free(&t);
    add(&t, "data/a.bin", 10, 1, 0);
    add(&t, "data/b.bin", 10, 1, 0);
    add(&t, KS, 96, 1, 0);
    p = plan_of(&t);
    mp_pkg_inner_free(p);
    tree_free(&t);

    // inner.rs inode_table_is_390_to_a_block: 37,552 inodes take 97 blocks, 7 take one.
    add(&t, KS, 96, 1, 0);
    for (int k = 0; k < 37545; k++) {
        snprintf(path, sizeof path, "f%05d", k);
        add(&t, path, 1, 1, 0);
    }
    p = plan_of(&t);
    if (p) {
        uint8_t *r = NULL;
        size_t len = 0;
        MP_CHECK(mp_pkg_inner_metadata(p, &r, &len, &e) == 0);
        if (r) {
            MP_CHECK_EQ_U64(rd64(r + 0x30), 37552);
            MP_CHECK_EQ_U64(rd64(r + 0x40), 97);
            MP_CHECK_EQ_U64(rd64(r + 0x58), 97 * BLK);
            MP_CHECK_EQ_U64(rd64(r + 0xB0), 97);
        }
        free(r);
    }
    mp_pkg_inner_free(p);
    tree_free(&t);
    add(&t, KS, 96, 1, 0);
    p = plan_of(&t);
    if (p) {
        uint8_t *r = NULL;
        size_t len = 0;
        MP_CHECK(mp_pkg_inner_metadata(p, &r, &len, &e) == 0);
        if (r) {
            MP_CHECK_EQ_U64(rd64(r + 0x30), 7);
            MP_CHECK_EQ_U64(rd64(r + 0xB0), 1);
        }
        free(r);
    }
    mp_pkg_inner_free(p);
    tree_free(&t);
}

// flt.rs writes_the_samples_outer_table, byte for byte (the entries given out of order); equal
// hashes keep their order; an empty table is the header alone.
MP_TEST(inner_flt_write) {
    static const char *const want = "0100000010000000400000000000000000000000000000000000000000000000"
                                    "7f464c54000000000000000002000000514fa226ab8aca924dc41ba461b7bb09"
                                    "014715d8bd2756a60300000000000000afecec1d7af683c60400000000010000";
    const uint64_t two[2][2] = {{mp_flt_hash("naps_pkg_layout.dat"), 4 | 1ull << 40}, {mp_flt_hash("pfs_image.dat"), 3}};
    uint8_t *t = NULL;
    size_t len = 0;
    mp_err e;
    MP_CHECK(mp_pkg_flt_write(two, 2, &t, &len, &e) == 0);
    MP_CHECK_EQ_U64(len, 0x60);
    if (t && len == 0x60) {
        char hex[0xC1];
        for (size_t k = 0; k < len; k++) snprintf(hex + 2 * k, 3, "%02x", t[k]);
        MP_CHECK_STR(hex, want);
    }
    free(t);
    const uint64_t ties[3][2] = {{5, 1}, {5, 2}, {3, 9}};
    MP_CHECK(mp_pkg_flt_write(ties, 3, &t, &len, &e) == 0);
    if (t && len == 0x70) {
        static const uint64_t order[3][2] = {{3, 9}, {5, 1}, {5, 2}};
        for (size_t k = 0; k < 3; k++) {
            MP_CHECK_EQ_U64(rd64(t + 0x40 + 16 * k), order[k][0]);
            MP_CHECK_EQ_U64(rd64(t + 0x48 + 16 * k), order[k][1]);
        }
    } else
        MP_FAIL_("three entries make %u bytes", (unsigned)len);
    free(t);
    MP_CHECK(mp_pkg_flt_write(NULL, 0, &t, &len, &e) == 0);
    MP_CHECK_EQ_U64(len, 0x40);
    if (t && len == 0x40) {
        MP_CHECK_EQ_U64(rd32(t + 0x2C), 0);
        MP_CHECK(!memcmp(t + 0x20, "\x7f" "FLT", 4));
    }
    free(t);
}

static void refused(const tree *t, const char *why) {
    mp_pkg_inner *p = (mp_pkg_inner *)t;
    mp_err e;
    e.msg[0] = 0;
    if (mp_pkg_inner_plan(t->f, t->n, GEN, &p, &e) != -1) {
        MP_FAIL_("not refused (%s)", why);
        mp_pkg_inner_free(p);
        return;
    }
    MP_CHECK(p == NULL);
    if (!strstr(e.msg, why)) MP_FAIL_("\"%s\" does not contain \"%s\"", e.msg, why);
}

MP_TEST(inner_refusals) {
    mp_pkg_inner *p = (mp_pkg_inner *)&p;
    mp_err e;
    MP_CHECK(mp_pkg_inner_plan(NULL, 0, GEN, &p, &e) == -1);
    MP_CHECK(p == NULL);
    MP_CHECK_CONTAINS(e.msg, "no sce_sys/keystone");

    static const struct {
        const char *path, *why;
    } bad[] = {
        {"", "not a valid path"},        {"/a.bin", "not a valid path"},  {"a/", "not a valid path"},
        {"a//b", "not a valid path"},    {"./a", "not a valid path"},     {"a/../b", "not a valid path"},
        {"a/.", "not a valid path"},     {"..", "not a valid path"},      {KS, "twice"},
        {"sce_sys", "both a file and a folder"}, {"sce_sys/keystone/x", "both a file and a folder"},
    };
    for (size_t k = 0; k < sizeof bad / sizeof bad[0]; k++) {
        tree t = {0};
        add(&t, KS, 96, 1, 0);
        add(&t, bad[k].path, 1, 1, 0);
        refused(&t, bad[k].why);
        tree_free(&t);
    }
    tree t = {0};
    char name[300];
    memset(name, 'n', 256);
    name[256] = 0;
    add(&t, KS, 96, 1, 0);
    add(&t, name, 1, 1, 0);
    refused(&t, "over 255 bytes");
    tree_free(&t);
    name[255] = 0;
    add(&t, KS, 96, 1, 0);
    add(&t, name, 1, 1, 0);
    p = plan_of(&t);
    mp_pkg_inner_free(p);
    tree_free(&t);

    // A NULL path, and sizes that would pass the 1 TiB mount or overflow the cursor.
    add(&t, KS, 96, 1, 0);
    add(&t, "a", 1, 1, 0);
    const char *keep = t.f[1].path;
    t.f[1].path = NULL;
    refused(&t, "without a path");
    t.f[1].path = keep;
    tree_free(&t);
    add(&t, KS, 96, 1, 0);
    add(&t, "a", 1ull << 40, 1, 0);
    refused(&t, "1 TiB");
    tree_free(&t);
    add(&t, KS, 96, 1, 0);
    add(&t, "a", (1ull << 40) - 96 - 0x400000, 1, 0);
    refused(&t, "1 TiB");
    tree_free(&t);
    add(&t, KS, 96, 1, 0);
    add(&t, "a", UINT64_MAX / 2, 1, 0);
    add(&t, "b", UINT64_MAX / 2, 1, 0);
    add(&t, "c", UINT64_MAX / 2, 1, 0);
    refused(&t, "1 TiB");
    tree_free(&t);

    // A folder's nlink is 16-bit: 65,532 sub-folders fit, 65,533 do not.
    char path[32];
    add(&t, KS, 96, 1, 0);
    for (int k = 0; k < 65532; k++) {
        snprintf(path, sizeof path, "d/%05d/f", k);
        add(&t, path, 1, 1, 0);
    }
    p = plan_of(&t);
    mp_pkg_inner_free(p);
    add(&t, "d/65532/f", 1, 1, 0);
    refused(&t, "the folder d has more than 65,532 folders");
    tree_free(&t);
}

int main(void) {
    MP_RUN(inner_order);
    MP_RUN(inner_spread);
    MP_RUN(inner_meta_base);
    MP_RUN(inner_metadata_reads);
    MP_RUN(inner_deterministic);
    MP_RUN(inner_against_rust);
    MP_RUN(inner_flt_write);
    MP_RUN(inner_refusals);
    MP_TEST_MAIN_END();
}
