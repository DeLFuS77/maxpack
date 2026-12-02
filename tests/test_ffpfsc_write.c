// SPDX-License-Identifier: GPL-3.0-or-later
// The .ffpfsc writer (mp_pack_out_ffpfsc): its layout, what it reads back through the container, which blocks are
// stored raw, the same bytes for any number of threads, block boundaries, a big folder and an inner image whose
// PFSC table passes the first 64 KiB, what it refuses, the inner file's name, and the damage the layout check finds.
// The images stay in MP_TEST_TMP/pfs_write for the PFS reference tests; the damaged copies and the big one go to
// MP_TEST_TMP/pfs_damage.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <zlib.h>

#include "mp_ffpfs.h"
#include "mp_image.h"
#include "mp_maximg.h"
#include "mp_pfs_fixture.h"
#include "mp_pfs_fmt.h"
#include "mp_source.h"
#include "mp_sums.h"
#include "mp_test.h"

#define FD MP_TEST_TMP "/pfs_write"
#define DMG MP_TEST_TMP "/pfs_damage"
#define TINY FD "/tiny.ffpfsc"
#define BS 65536ull
#define STREAM (6 * BS)   // where the PFSC stream starts in the outer image
#define TABLE 0x400u      // where its table starts in the stream

static uint32_t rd32(const uint8_t *p) {
    return (uint32_t)p[0] | (uint32_t)p[1] << 8 | (uint32_t)p[2] << 16 | (uint32_t)p[3] << 24;
}
static uint64_t rd64(const uint8_t *p) { return (uint64_t)rd32(p) | (uint64_t)rd32(p + 4) << 32; }
static void wr32(uint8_t *p, uint32_t v) {
    for (int i = 0; i < 4; i++) p[i] = (uint8_t)(v >> (8 * i));
}
static void wr64(uint8_t *p, uint64_t v) {
    wr32(p, (uint32_t)v);
    wr32(p + 4, (uint32_t)(v >> 32));
}

// n bytes of the file at off, malloc'd (zeros past its end).
static uint8_t *read_at(const char *path, uint64_t off, size_t n) {
    uint8_t *b = calloc(1, n ? n : 1);
    mp_file *f = NULL;
    size_t got = 0;
    if (!b || mp_file_open_read(path, &f, NULL) != 0) {
        MP_FAIL_("cannot read %s", path);
        return b;
    }
    mp_file_pread(f, b, n, off, &got, NULL);
    mp_file_close(f);
    return b;
}

static void write_at(const char *path, uint64_t off, const void *p, size_t n) {
    mp_wfile *f = NULL;
    if (mp_wfile_reopen(path, &f, NULL) != 0 || mp_wfile_pwrite(f, p, n, off, NULL) != 0)
        MP_FAIL_("cannot write %s", path);
    if (f) mp_wfile_close(f, NULL);
}

static uint64_t file_size(const char *path) {
    uint64_t size = 0;
    int64_t mt = 0;
    return mp_stat(path, &size, &mt) == 0 ? size : 0;
}

// The offset of block b in the PFSC stream of the .ffpfsc at path (relative to the stream), from its table.
static uint64_t block_at(const char *path, uint64_t b) {
    uint8_t *p = read_at(path, STREAM + TABLE + 8 * b, 8);
    uint64_t v = rd64(p);
    free(p);
    return v;
}

// The stored bytes of block b.
static uint64_t span(const char *path, uint64_t b) { return block_at(path, b + 1) - block_at(path, b); }

// The layout check of the .ffpfsc at path: 1 when it passes (l filled), else 0 after a failure.
static int layout(const char *path, mp_ffpfsc_layout *l) {
    mp_err e = {{0}};
    if (mp_ffpfsc_check_layout(path, l, &e) == 0) return 1;
    MP_FAIL_("%s", e.msg);
    return 0;
}

// The 0xA8 bytes of inode ino of the inner image of the .ffpfsc at path, read through its stream.
static int inner_inode(const char *path, const mp_ffpfsc_layout *l, uint32_t ino, uint8_t di[0xA8]) {
    mp_image *img = NULL, *in = NULL;
    mp_err e = {{0}};
    size_t got = 0;
    int rc = -1;
    if (mp_image_open_file(path, &img, &e) == 0 &&
        mp_image_pfsc(img, STREAM, l->stored, l->nblocks * BS, "inner", &in, &e) == 0)
        rc = mp_image_pread(in, di, 0xA8, (1 + ino / 390) * BS + (ino % 390) * 0xA8, &got, &e) == 0 && got == 0xA8
                 ? 0
                 : -1;
    if (rc != 0) MP_FAIL_("inode %u of %s: %s", ino, path, e.msg);
    mp_image_close(in);
    return rc;
}

// The inode the tree of paths[0..n) plus maxpack.sums gives to paths[k] (k == n: maxpack.sums), and in *blk the
// metadata block that holds that inode.
static uint32_t ino_of(const char *const *paths, size_t n, size_t k, uint64_t *blk) {
    const char **v = malloc((n + 1) * sizeof *v);
    mp_pfs_tree *t = NULL;
    mp_err e = {{0}};
    uint32_t ino = 0;
    if (!v) return 0;
    memcpy(v, paths, n * sizeof *v);
    v[n] = "maxpack.sums";
    if (mp_pfs_tree_new(v, n + 1, &t, &e) == 0) {
        ino = mp_pfs_tree_ino(t, k);
        if (blk) *blk = mp_pfs_meta_inode_block(t, ino);
    } else {
        MP_FAIL_("%s", e.msg);
    }
    mp_pfs_tree_free(t);
    free(v);
    return ino;
}

static const char *const tiny_paths[] = {"data/exact.bin", "data/one.bin", "data/three.bin", "deep/a/b/c/d.bin",
                                         "eboot.bin", "empty.txt", "sce_sys/param.json"};
#define TINY_FILES (sizeof tiny_paths / sizeof *tiny_paths)

static int tiny_state = 0;   // 1 written, -1 failed
static int ensure_tiny(void) {
    if (tiny_state == 0) {
        mp_ffpfsc_opts o;
        memset(&o, 0, sizeof o);
        o.threads = 1;
        tiny_state = mpt_ffpfsc_tiny(TINY, &o) == 0 ? 1 : -1;
    }
    if (tiny_state < 0) MP_FAIL_("the tiny image could not be written");
    return tiny_state == 1;
}

MP_TEST(tiny_layout) {
    if (!ensure_tiny()) return;
    mp_ffpfsc_layout l;
    if (!layout(TINY, &l)) return;
    MP_CHECK_STR(l.inner, "PPSA01234.ffpfs");
    MP_CHECK_EQ_U64(l.size, (6 + (l.stored + BS - 1) / BS) * BS);
    MP_CHECK_EQ_U64(file_size(TINY), l.size);
    MP_CHECK_EQ_U64(l.nblocks, l.in.ndblock);
    MP_CHECK(l.raw_blocks >= 1);   // the inode block that holds maxpack.sums's inode
    MP_CHECK_EQ_U64(l.data_start, 0x10000);
    MP_CHECK_EQ_U64(l.in.dirs, 7);
    MP_CHECK_EQ_U64(l.in.files, TINY_FILES + 1);
    MP_CHECK_EQ_U64((uint64_t)l.in.time, MPT_XF_MTIME);
    // the outer image's inner file: flags 0x11, size the stream, size2 the inner image, from block 6
    uint8_t di[0xA8];
    MP_CHECK(mpt_pfs_inode(TINY, 3, di) == 0);
    MP_CHECK_EQ_U64(rd32(di + 4), 0x11);
    MP_CHECK_EQ_U64(rd64(di + 8), l.stored);
    MP_CHECK_EQ_U64(rd64(di + 0x10), l.nblocks * BS);
    MP_CHECK_EQ_U64(rd32(di + 0x64), 6);
    // the PFSC header
    uint8_t *h = read_at(TINY, STREAM, 0x30);
    MP_CHECK(!memcmp(h, "PFSC", 4));
    MP_CHECK_EQ_U64(rd32(h + 8), 6);
    MP_CHECK_EQ_U64(rd32(h + 0xC), BS);
    MP_CHECK_EQ_U64(rd64(h + 0x10), BS);
    MP_CHECK_EQ_U64(rd64(h + 0x18), TABLE);
    MP_CHECK_EQ_U64(rd64(h + 0x20), 0x10000);
    MP_CHECK_EQ_U64(rd64(h + 0x28), l.nblocks * BS);
    free(h);
    MP_CHECK_EQ_U64(block_at(TINY, 0), 0x10000);
    MP_CHECK_EQ_U64(block_at(TINY, l.nblocks), l.stored);
}

MP_TEST(tiny_reads_back) {
    if (!ensure_tiny()) return;
    MP_CHECK_EQ_U64(mp_maximg_kind_of(TINY), MP_MAXIMG_FFPFSC);
    mpt_tiny t;
    if (mpt_tiny_build(&t, 0) != 0) {
        MP_FAIL_("out of memory");
        return;
    }
    mp_source *s = NULL;
    mp_err e = {{0}};
    if (mp_source_open(TINY, &s, &e) != 0) {
        MP_FAIL_("opening %s: %s", TINY, e.msg);
        mpt_tiny_free(&t);
        return;
    }
    MP_CHECK_STR(mp_source_kind_name(s), "pfsc");
    MP_CHECK_STR(mp_source_inner_name(s), "pfs");
    MP_CHECK_EQ_U64(mp_source_levels(s), 1);
    MP_CHECK_EQ_U64(mp_source_count(s), TINY_FILES + 1);
    for (size_t k = 0; k < TINY_FILES; k++) {
        size_t n = 0;
        uint8_t *want = mpt_tiny_bytes(&t, tiny_paths[k], &n);
        long i = mp_source_find(s, tiny_paths[k]);
        if (!want || i < 0) {
            MP_FAIL_("%s is not in the image", tiny_paths[k]);
            free(want);
            continue;
        }
        const mp_entry *en = mp_source_entry(s, (size_t)i);
        MP_CHECK_EQ_U64(en->size, n);
        MP_CHECK_EQ_U64((uint64_t)en->mtime,
                        !strcmp(tiny_paths[k], "data/one.bin") ? MPT_XF_MTIME_ONE : MPT_XF_MTIME);
        uint8_t *got = malloc(n ? n : 1);
        if (en->size == n && mp_source_read(s, (size_t)i, 0, got, n, &e) != 0)
            MP_FAIL_("%s: %s", tiny_paths[k], e.msg);
        if (en->size == n && memcmp(got, want, n) != 0) MP_FAIL_("%s does not read back as written", tiny_paths[k]);
        free(got);
        free(want);
    }
    mp_sums got;
    if (mp_sums_read(s, &got, &e) == 0) {
        static const uint8_t zero[16] = {0};
        MP_CHECK_STR(got.man.title_id, "PPSA01234");
        MP_CHECK_EQ_U64(got.man.level, 0);
        MP_CHECK(!memcmp(got.man.archive_id, zero, 16));
        MP_CHECK_EQ_U64(got.nstored, TINY_FILES);
        MP_CHECK_EQ_U64(got.man.n, TINY_FILES);
        for (size_t i = 0; i < got.man.n; i++) MP_CHECK_EQ_U64(got.man.v[i].flags, 0);
        mp_sums_free(&got);
    } else {
        MP_FAIL_("maxpack.sums: %s", e.msg);
    }
    mp_source_close(s);
    mpt_tiny_free(&t);
}

MP_TEST(metadata_compressed) {
    if (!ensure_tiny()) return;
    mp_ffpfsc_layout l;
    if (!layout(TINY, &l)) return;
    uint64_t raw = 0;
    ino_of(tiny_paths, TINY_FILES, TINY_FILES, &raw);
    MP_CHECK_EQ_U64(raw, 1);
    for (uint64_t b = 0; b < l.in.meta_blocks; b++) {
        uint64_t n = span(TINY, b);
        if (b == raw && n != BS) MP_FAIL_("metadata block %llu is not stored raw", (unsigned long long)b);
        if (b != raw && n >= BS) MP_FAIL_("metadata block %llu is not deflated", (unsigned long long)b);
    }
}

// 1 when the two files have the same bytes.
static int same_bytes(const char *a, const char *b) {
    uint64_t n = file_size(a);
    if (file_size(b) != n) return 0;
    uint8_t *x = read_at(a, 0, (size_t)n), *y = read_at(b, 0, (size_t)n);
    int same = !memcmp(x, y, (size_t)n);
    free(x);
    free(y);
    return same;
}

// Reads back every item through the container: its size and bytes.
static void reads_back(const char *path, const mpt_xf_item *it, size_t n) {
    mp_source *s = NULL;
    mp_err e = {{0}};
    if (mp_source_open(path, &s, &e) != 0) {
        MP_FAIL_("opening %s: %s", path, e.msg);
        return;
    }
    MP_CHECK_STR(mp_source_kind_name(s), "pfsc");
    MP_CHECK_EQ_U64(mp_source_count(s), n + 1);
    for (size_t i = 0; i < n; i++) {
        long j = mp_source_find(s, it[i].path);
        if (j < 0 || mp_source_entry(s, (size_t)j)->size != it[i].size) {
            MP_FAIL_("%s is not in the image with its size", it[i].path);
            continue;
        }
        uint8_t *got = malloc(it[i].size ? it[i].size : 1);
        if (it[i].size && (mp_source_read(s, (size_t)j, 0, got, it[i].size, &e) != 0 ||
                           memcmp(got, it[i].data, it[i].size) != 0))
            MP_FAIL_("%s does not read back as written", it[i].path);
        free(got);
    }
    mp_source_close(s);
}

// The edges tree: eboot.bin, files of 0, 1, 65535, 65536 and 65537 bytes, 1 MiB of random bytes (index 6) and
// sce_sys/param.json, in mp_pfs_path_cmp order; its buffers in buf[3] (free them). 0, or -1 when out of memory.
#define EDGE_ITEMS 8
#define EDGE_RANDOM 6
static int edge_items(mpt_xf_item it[EDGE_ITEMS], uint8_t *buf[3]) {
    static const size_t sizes[] = {0, 1, 65535, 65536, 65537};
    static const char *const names[] = {"edge/0.bin", "edge/1.bin", "edge/65535.bin", "edge/65536.bin",
                                        "edge/65537.bin"};
    const size_t rnd = 1u << 20;
    uint8_t *eboot = buf[0] = mpt_xf_pattern(10000, 17, 9), *big = buf[1] = mpt_xf_pattern(65537, 7, 3),
            *r = buf[2] = malloc(rnd);
    if (!eboot || !big || !r) return -1;
    uint32_t x = 0x9E3779B9u;   // xorshift32: the same bytes on every run
    for (size_t i = 0; i < rnd; i++) {
        x ^= x << 13;
        x ^= x >> 17;
        x ^= x << 5;
        r[i] = (uint8_t)x;
    }
    size_t k = 0;
    it[k++] = (mpt_xf_item){"eboot.bin", MP_ROLE_LOOSE, eboot, 10000, MPT_XF_MTIME, 0};
    for (size_t i = 0; i < 5; i++) it[k++] = (mpt_xf_item){names[i], MP_ROLE_LOOSE, big, sizes[i], MPT_XF_MTIME, 0};
    it[k++] = (mpt_xf_item){"edge/random.bin", MP_ROLE_LOOSE, r, rnd, MPT_XF_MTIME, 0};
    it[k++] = (mpt_xf_item){"sce_sys/param.json", MP_ROLE_LOOSE, (const uint8_t *)MPT_XF_PARAM,
                            sizeof MPT_XF_PARAM - 1, MPT_XF_MTIME, 0};
    return 0;
}

// The edges tree written to path with that many threads. 0, or -1 after a failure.
static int edge_image(const char *path, unsigned threads, mpt_xf_item it[EDGE_ITEMS]) {
    uint8_t *buf[3] = {NULL, NULL, NULL};
    mp_ffpfsc_opts o;
    memset(&o, 0, sizeof o);
    o.threads = threads;
    mp_err e = {{0}};
    int rc = edge_items(it, buf) == 0 ? mpt_ffpfsc_items(path, &o, it, EDGE_ITEMS, "PPSA01234", &e) : -1;
    if (rc != 0)
        MP_FAIL_("%s: %s", path, e.msg[0] ? e.msg : "out of memory");
    else
        reads_back(path, it, EDGE_ITEMS);
    for (int i = 0; i < 3; i++) free(buf[i]);
    return rc;
}

MP_TEST(edges) {
    const char *path = FD "/edges.ffpfsc";
    mpt_xf_item it[EDGE_ITEMS];
    if (edge_image(path, 1, it) != 0) return;
    // the random file's 16 blocks do not deflate shorter: they are stored raw
    mp_ffpfsc_layout l;
    const char *paths[EDGE_ITEMS];
    for (size_t i = 0; i < EDGE_ITEMS; i++) paths[i] = it[i].path;
    uint8_t di[0xA8];
    if (layout(path, &l) && inner_inode(path, &l, ino_of(paths, EDGE_ITEMS, EDGE_RANDOM, NULL), di) == 0) {
        uint64_t db0 = rd32(di + 0x64);
        MP_CHECK_EQ_U64(rd32(di + 0x60), 16);
        for (uint64_t b = db0; b < db0 + 16; b++)
            if (span(path, b) != BS) MP_FAIL_("block %llu of the random file is not raw", (unsigned long long)b);
        MP_CHECK(l.raw_blocks >= 17);
        MP_CHECK(l.raw_blocks < l.nblocks);   // raw and deflated blocks mixed
    }
}

// The edges image (raw and deflated blocks mixed) with 1 and 8 threads.
MP_TEST(deterministic) {
    const char *one = FD "/edges.ffpfsc", *eight = DMG "/edges_threads8.ffpfsc";
    mpt_xf_item it[EDGE_ITEMS];
    if (mp_path_kind(one) != 1 && edge_image(one, 1, it) != 0) return;
    if (edge_image(eight, 8, it) != 0) return;
    MP_CHECK(same_bytes(one, eight));
    mpt_clear(eight);
}

MP_TEST(inner_big_folder) {
    enum { NM = 3000 };
    const size_t n = 2 + NM;
    mpt_xf_item *it = calloc(n, sizeof *it);
    char (*names)[24] = calloc(NM, sizeof *names);
    uint8_t *eboot = mpt_xf_pattern(10000, 17, 9), one = 0;
    if (!it || !names || !eboot) {
        MP_FAIL_("out of memory");
        goto done;
    }
    size_t k = 0;
    it[k++] = (mpt_xf_item){"eboot.bin", MP_ROLE_LOOSE, eboot, 10000, MPT_XF_MTIME, 0};
    for (unsigned i = 0; i < NM; i++) {
        snprintf(names[i], sizeof names[0], "many/f%04u.bin", i);
        it[k++] = (mpt_xf_item){names[i], MP_ROLE_LOOSE, &one, 0, MPT_XF_MTIME, 0};
    }
    it[k++] = (mpt_xf_item){"sce_sys/param.json", MP_ROLE_LOOSE, (const uint8_t *)MPT_XF_PARAM,
                            sizeof MPT_XF_PARAM - 1, MPT_XF_MTIME, 0};
    const char *path = FD "/big_folder.ffpfsc";
    mp_ffpfsc_opts o;
    memset(&o, 0, sizeof o);
    o.threads = 4;
    mp_err e = {{0}};
    if (mpt_ffpfsc_items(path, &o, it, n, "PPSA01234", &e) != 0) {
        MP_FAIL_("%s", e.msg);
        goto done;
    }
    reads_back(path, it, n);
done:
    free(it);
    free(names);
    free(eboot);
}

// One zero-filled file of 600 MiB: the inner image passes 8064 blocks, so its PFSC table passes the first 64 KiB.
MP_TEST(big_inner) {
    const uint64_t big = 600ull << 20;
    const size_t piece = 4u << 20;
    const char *path = DMG "/big_inner.ffpfsc";
    uint8_t *zero = calloc(1, piece), *got = malloc(piece), *eboot = mpt_xf_pattern(10000, 17, 9);
    mp_source *s = NULL;
    if (!zero || !got || !eboot) {
        MP_FAIL_("out of memory");
        goto done;
    }
    mp_manifest_entry mv[3];
    memset(mv, 0, sizeof mv);
    mv[0] = (mp_manifest_entry){(char *)"big.bin", big, MPT_XF_MTIME, {0}, 0};
    mv[1] = (mp_manifest_entry){(char *)"eboot.bin", 10000, MPT_XF_MTIME, {0}, 0};
    mv[2] = (mp_manifest_entry){(char *)"sce_sys/param.json", sizeof MPT_XF_PARAM - 1, MPT_XF_MTIME, {0}, 0};
    mp_sha256 sh;
    mp_sha256_init(&sh);
    for (uint64_t at = 0; at < big; at += piece) mp_sha256_update(&sh, zero, piece);
    mp_sha256_final(&sh, mv[0].sha);
    mpt_xf_sha(eboot, 10000, mv[1].sha);
    mpt_xf_sha(MPT_XF_PARAM, sizeof MPT_XF_PARAM - 1, mv[2].sha);
    mp_pack_manifest man;
    memset(&man, 0, sizeof man);
    man.v = mv;
    man.n = 3;
    snprintf(man.title_id, sizeof man.title_id, "PPSA01234");
    mp_plan_file pf[3] = {{"big.bin", MP_ROLE_LOOSE, big, MPT_XF_MTIME},
                          {"eboot.bin", MP_ROLE_LOOSE, 10000, MPT_XF_MTIME},
                          {"sce_sys/param.json", MP_ROLE_LOOSE, sizeof MPT_XF_PARAM - 1, MPT_XF_MTIME}};
    mp_pack_plan p;
    memset(&p, 0, sizeof p);
    p.files = pf;
    p.nfiles = 3;
    p.noriginals = 3;
    p.original_path_bytes = 7 + 9 + 18;
    p.gen_mtime = MPT_XF_MTIME;
    mp_ffpfsc_opts o;
    memset(&o, 0, sizeof o);
    o.threads = 8;
    mp_err e = {{0}};
    mpt_clear(path);
    mpt_parent_dirs(path);
    mp_pack_out out;
    if (mp_pack_out_ffpfsc(path, &o, &out, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        goto done;
    }
    int rc = out.plan(out.ctx, &p, &e) == 0 &&
                     out.file_begin(out.ctx, "big.bin", MP_ROLE_LOOSE, big, MPT_XF_MTIME, &e) == 0
                 ? 0
                 : -1;
    for (uint64_t at = 0; rc == 0 && at < big; at += piece) rc = out.file_write(out.ctx, zero, piece, &e);
    if (rc == 0) rc = out.file_end(out.ctx, mv[0].sha, &e);
    if (rc == 0) rc = mp_pack_put_buffer(&out, "eboot.bin", MP_ROLE_LOOSE, eboot, 10000, MPT_XF_MTIME, &e);
    if (rc == 0)
        rc = mp_pack_put_buffer(&out, "sce_sys/param.json", MP_ROLE_LOOSE, (const uint8_t *)MPT_XF_PARAM,
                                sizeof MPT_XF_PARAM - 1, MPT_XF_MTIME, &e);
    if (rc == 0) rc = out.finish(out.ctx, &man, &e);
    out.destroy(out.ctx);
    if (rc != 0) {
        MP_FAIL_("%s", e.msg);
        goto done;
    }
    mp_ffpfsc_layout l;
    if (!layout(path, &l)) goto done;
    MP_CHECK(l.nblocks > 9600);
    MP_CHECK_EQ_U64(l.data_start, 0x20000);
    MP_CHECK(l.size < (2u << 20));
    if (mp_source_open(path, &s, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        goto done;
    }
    long i = mp_source_find(s, "big.bin");
    if (i < 0 || mp_source_entry(s, (size_t)i)->size != big) {
        MP_FAIL_("big.bin is not in the image with its size");
        goto done;
    }
    for (uint64_t at = 0; at < big; at += piece)
        if (mp_source_read(s, (size_t)i, at, got, piece, &e) != 0 || memcmp(got, zero, piece) != 0) {
            MP_FAIL_("big.bin does not read back at %llu: %s", (unsigned long long)at, e.msg);
            break;
        }
done:
    if (s) mp_source_close(s);
    mpt_clear(path);
    free(zero);
    free(got);
    free(eboot);
}

// ---- refusals -----------------------------------------------------------------------------------------------

#define GAME_PARAM_LEN (sizeof MPT_XF_PARAM - 1)

// A plan of eboot.bin (10 bytes) and sce_sys/param.json, both loose and dated MPT_XF_MTIME.
static void game_plan(mp_plan_file pf[2], mp_pack_plan *p) {
    memset(p, 0, sizeof *p);
    pf[0] = (mp_plan_file){"eboot.bin", MP_ROLE_LOOSE, 10, MPT_XF_MTIME};
    pf[1] = (mp_plan_file){"sce_sys/param.json", MP_ROLE_LOOSE, GAME_PARAM_LEN, MPT_XF_MTIME};
    p->files = pf;
    p->nfiles = 2;
    p->gen_mtime = MPT_XF_MTIME;
}

MP_TEST(order_and_size) {
    const char *path = DMG "/refused.ffpfsc";
    mp_plan_file pf[2];
    mp_pack_plan p;
    mp_pack_out out;
    mp_err e = {{0}};
    mpt_clear(path);
    mpt_parent_dirs(path);
    {   // param.json before eboot.bin
        game_plan(pf, &p);
        MP_CHECK(mp_pack_out_ffpfsc(path, NULL, &out, &e) == 0);
        MP_CHECK(out.plan(out.ctx, &p, &e) == 0);
        MP_CHECK_EQ_U64(mp_path_kind(path), 1);
        MP_CHECK(out.file_begin(out.ctx, "sce_sys/param.json", MP_ROLE_LOOSE, GAME_PARAM_LEN, MPT_XF_MTIME, &e) ==
                 -1);
        MP_CHECK_CONTAINS(e.msg, "not the planned file: sce_sys/param.json");
        out.destroy(out.ctx);
        MP_CHECK_EQ_U64(mp_path_kind(path), 0);
    }
    {   // eboot.bin of another size, then of another date
        game_plan(pf, &p);
        e.msg[0] = 0;
        MP_CHECK(mp_pack_out_ffpfsc(path, NULL, &out, &e) == 0);
        MP_CHECK(out.plan(out.ctx, &p, &e) == 0);
        MP_CHECK(out.file_begin(out.ctx, "eboot.bin", MP_ROLE_LOOSE, 11, MPT_XF_MTIME, &e) == -1);
        MP_CHECK_CONTAINS(e.msg, "not the planned file: eboot.bin");
        out.destroy(out.ctx);
        e.msg[0] = 0;
        MP_CHECK(mp_pack_out_ffpfsc(path, NULL, &out, &e) == 0);
        MP_CHECK(out.plan(out.ctx, &p, &e) == 0);
        MP_CHECK(out.file_begin(out.ctx, "eboot.bin", MP_ROLE_LOOSE, 10, MPT_XF_MTIME + 1, &e) == -1);
        MP_CHECK_CONTAINS(e.msg, "not the planned file: eboot.bin");
        out.destroy(out.ctx);
    }
    {   // a file one byte short at its end, and one byte too many
        static const uint8_t sha[32] = {0};
        game_plan(pf, &p);
        e.msg[0] = 0;
        MP_CHECK(mp_pack_out_ffpfsc(path, NULL, &out, &e) == 0);
        MP_CHECK(out.plan(out.ctx, &p, &e) == 0);
        MP_CHECK(out.file_begin(out.ctx, "eboot.bin", MP_ROLE_LOOSE, 10, MPT_XF_MTIME, &e) == 0);
        MP_CHECK(out.file_write(out.ctx, "012345678", 9, &e) == 0);
        MP_CHECK(out.file_end(out.ctx, sha, &e) == -1);
        MP_CHECK_CONTAINS(e.msg, "smaller than planned");
        out.destroy(out.ctx);
        MP_CHECK_EQ_U64(mp_path_kind(path), 0);
        MP_CHECK(mp_pack_out_ffpfsc(path, NULL, &out, &e) == 0);
        MP_CHECK(out.plan(out.ctx, &p, &e) == 0);
        MP_CHECK(out.file_begin(out.ctx, "eboot.bin", MP_ROLE_LOOSE, 10, MPT_XF_MTIME, &e) == 0);
        MP_CHECK(out.file_write(out.ctx, "0123456789A", 11, &e) == -1);
        MP_CHECK_CONTAINS(e.msg, "larger than planned");
        out.destroy(out.ctx);
    }
    {   // a plan with a volume, and one with an index: nothing is created
        game_plan(pf, &p);
        p.volumes_max = 1;
        p.volume_bytes_max = 1000;
        e.msg[0] = 0;
        MP_CHECK(mp_pack_out_ffpfsc(path, NULL, &out, &e) == 0);
        MP_CHECK(out.plan(out.ctx, &p, &e) == -1);
        MP_CHECK_CONTAINS(e.msg, "a .ffpfsc holds the game's own files only");
        out.destroy(out.ctx);
        MP_CHECK_EQ_U64(mp_path_kind(path), 0);
        game_plan(pf, &p);
        pf[0].role = MP_ROLE_IDX3;
        e.msg[0] = 0;
        MP_CHECK(mp_pack_out_ffpfsc(path, NULL, &out, &e) == 0);
        MP_CHECK(out.plan(out.ctx, &p, &e) == -1);
        MP_CHECK_CONTAINS(e.msg, "a .ffpfsc holds the game's own files only");
        out.destroy(out.ctx);
        MP_CHECK_EQ_U64(mp_path_kind(path), 0);
    }
    {   // names, and a tree that is not a game
        mp_plan_file bad[2] = {{"caf\xC3\xA9.bin", MP_ROLE_LOOSE, 1}, {"sce_sys/param.json", MP_ROLE_LOOSE, 1}};
        memset(&p, 0, sizeof p);
        p.files = bad;
        p.nfiles = 2;
        e.msg[0] = 0;
        MP_CHECK(mp_pack_out_ffpfsc(path, NULL, &out, &e) == 0);
        MP_CHECK(out.plan(out.ctx, &p, &e) == -1);
        MP_CHECK_STR(mp_pack_out_ffpfsc_code(&out), "bad_names");
        out.destroy(out.ctx);
        bad[0].path = "data.bin";
        e.msg[0] = 0;
        MP_CHECK(mp_pack_out_ffpfsc(path, NULL, &out, &e) == 0);
        MP_CHECK(out.plan(out.ctx, &p, &e) == -1);
        MP_CHECK_STR(mp_pack_out_ffpfsc_code(&out), "not_a_game");
        out.destroy(out.ctx);
        MP_CHECK_EQ_U64(mp_path_kind(path), 0);
    }
    {   // destroyed before finish
        game_plan(pf, &p);
        e.msg[0] = 0;
        MP_CHECK(mp_pack_out_ffpfsc(path, NULL, &out, &e) == 0);
        MP_CHECK(out.plan(out.ctx, &p, &e) == 0);
        MP_CHECK(mp_pack_put_buffer(&out, "eboot.bin", MP_ROLE_LOOSE, (const uint8_t *)"0123456789", 10,
                                    MPT_XF_MTIME, &e) == 0);
        MP_CHECK_EQ_U64(mp_path_kind(path), 1);
        out.destroy(out.ctx);
        MP_CHECK_EQ_U64(mp_path_kind(path), 0);
    }
    {   // the output must not exist
        mpt_put_text(path, "x");
        e.msg[0] = 0;
        MP_CHECK(mp_pack_out_ffpfsc(path, NULL, &out, &e) == -1);
        MP_CHECK_CONTAINS(e.msg, path);
        mpt_clear(path);
    }
}

MP_TEST(no_title) {
    static const char param[] = "{\"contentVersion\":\"01.000.000\",\"titleName\":\"Copper Vale\"}";
    uint8_t one = 'e';
    mpt_xf_item it[2] = {{"eboot.bin", MP_ROLE_LOOSE, &one, 1, MPT_XF_MTIME, 0},
                         {"sce_sys/param.json", MP_ROLE_LOOSE, (const uint8_t *)param, sizeof param - 1,
                          MPT_XF_MTIME, 0}};
    const char *path = FD "/no_title.ffpfsc";
    mp_err e = {{0}};
    if (mpt_ffpfsc_items(path, NULL, it, 2, NULL, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        return;
    }
    mp_ffpfsc_layout l;
    if (layout(path, &l)) MP_CHECK_STR(l.inner, "game.ffpfs");
    reads_back(path, it, 2);
}

// ---- the layout check -----------------------------------------------------------------------------------------

// The copy of the tiny image at copy, which the caller damaged: the layout check must refuse it, saying want.
static void refused(const char *copy, const char *want) {
    mp_ffpfsc_layout l;
    mp_err e = {{0}};
    MP_CHECK(mp_ffpfsc_check_layout(copy, &l, &e) == -1);
    MP_CHECK_CONTAINS(e.msg, want);
    mpt_clear(copy);
}

static void fresh_copy(const char *copy) {
    mpt_clear(copy);
    mpt_parent_dirs(copy);
    mpt_copy_file(TINY, copy);
}

MP_TEST(layout_refuses_damage) {
    if (!ensure_tiny()) return;
    mp_ffpfsc_layout l;
    if (!layout(TINY, &l)) return;
    {   // the outer image's inner file without its compressed flag
        const char *copy = DMG "/outer_flags.ffpfsc";
        uint8_t f[4];
        wr32(f, 0x10);
        fresh_copy(copy);
        write_at(copy, BS + 3 * 0xA8 + 4, f, 4);
        refused(copy, "(outer: ");
    }
    {   // the table's offset of block 2 below that of block 1
        const char *copy = DMG "/pfsc_table.ffpfsc";
        uint8_t v[8];
        wr64(v, block_at(TINY, 1) - 1);
        fresh_copy(copy);
        write_at(copy, STREAM + TABLE + 8 * 2, v, 8);
        refused(copy, "(pfsc: ");
    }
    {   // data_start not where the formula puts it for N blocks
        const char *copy = DMG "/pfsc_data_start.ffpfsc";
        uint8_t v[8];
        wr64(v, 0x8000);   // past the table and inside the stream: only the formula refuses it
        fresh_copy(copy);
        write_at(copy, STREAM + 0x20, v, 8);
        refused(copy, "(pfsc: where the data starts)");
    }
    {   // a record of the inner path table: its hash + 1. Its block is deflated, so it is inflated, changed and
        // deflated again into the room it had (the reader takes a stream followed by zeros).
        const char *copy = DMG "/inner_fpt.ffpfsc";
        uint8_t di[0xA8];
        if (inner_inode(TINY, &l, 1, di) != 0) return;
        uint64_t b = rd32(di + 0x64), at = block_at(TINY, b), room = span(TINY, b);
        MP_CHECK(room < BS);
        uint8_t *z = read_at(TINY, STREAM + at, (size_t)room), *blk = malloc(BS), *again = malloc(BS);
        uLongf n = BS, m = 0;
        int fits = 0;
        if (blk && again && uncompress(blk, &n, z, (uLong)room) == Z_OK && n == BS) {
            for (uint32_t d = 1; d < 256 && !fits; d++) {
                uint8_t *rec = blk + 8;
                wr32(rec, rd32(rec) + d);
                m = BS;
                fits = compress2(again, &m, blk, BS, 9) == Z_OK && m <= room;
                wr32(rec, rd32(rec) - d);
            }
        }
        MP_CHECK(fits);
        if (fits) {
            memset(again + m, 0, (size_t)(room - m));
            fresh_copy(copy);
            write_at(copy, STREAM + at, again, (size_t)room);
            refused(copy, "(inner: flat_path_table)");
        }
        free(z);
        free(blk);
        free(again);
    }
}

int main(void) {
    MP_RUN(tiny_layout);
    MP_RUN(tiny_reads_back);
    MP_RUN(metadata_compressed);
    MP_RUN(edges);
    MP_RUN(deterministic);
    MP_RUN(inner_big_folder);
    MP_RUN(big_inner);
    MP_RUN(order_and_size);
    MP_RUN(no_title);
    MP_RUN(layout_refuses_damage);
    MP_TEST_MAIN_END();
}
