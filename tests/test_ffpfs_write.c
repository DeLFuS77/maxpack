// SPDX-License-Identifier: GPL-3.0-or-later
// The .ffpfs image writer (mp_pack_out_ffpfs): its layout and its inodes byte by byte, what it reads back, a
// folder whose entries cross a block, dates, what it refuses; the layout check and the damage it finds; the name
// rule and the kinds of image. The images stay in MP_TEST_TMP/pfs_write for the PFS reference tests; the damaged
// copies go to MP_TEST_TMP/pfs_damage.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_ffpfs.h"
#include "mp_maximg.h"
#include "mp_pfs_fixture.h"
#include "mp_source.h"
#include "mp_sums.h"
#include "mp_test.h"

#define FX MP_FIXTURES_DIR
#define FD MP_TEST_TMP "/pfs_write"
#define DMG MP_TEST_TMP "/pfs_damage"
#define TINY FD "/tiny.ffpfs"
#define BS 65536ull

static uint16_t rd16(const uint8_t *p) { return (uint16_t)(p[0] | p[1] << 8); }
static uint32_t rd32(const uint8_t *p) {
    return (uint32_t)p[0] | (uint32_t)p[1] << 8 | (uint32_t)p[2] << 16 | (uint32_t)p[3] << 24;
}
static uint64_t rd64(const uint8_t *p) { return (uint64_t)rd32(p) | (uint64_t)rd32(p + 4) << 32; }
static void wr32(uint8_t *p, uint32_t v) {
    for (int i = 0; i < 4; i++) p[i] = (uint8_t)(v >> (8 * i));
}

// Fields of an inode.
#define DI_MODE(d) rd16((d) + 0)
#define DI_FLAGS(d) rd32((d) + 4)
#define DI_SIZE(d) rd64((d) + 0x08)
#define DI_TIME(d, k) ((int64_t)rd64((d) + 0x18 + 8 * (k)))
#define DI_BLOCKS(d) rd32((d) + 0x60)
#define DI_DB(d, k) rd32((d) + 0x64 + 4 * (k))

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

// The bytes of the file or folder whose inode is ino (contiguous from db[0]), malloc'd; *n its size.
static uint8_t *read_ino(const char *img, uint32_t ino, uint64_t *n) {
    uint8_t di[0xA8];
    *n = 0;
    if (mpt_pfs_inode(img, ino, di) != 0) {
        MP_FAIL_("cannot read inode %u of %s", ino, img);
        return NULL;
    }
    *n = DI_SIZE(di);
    return read_at(img, (uint64_t)DI_DB(di, 0) * BS, (size_t)*n);
}

// The inode of name in the folder whose inode is dir (entries back to back, up to the first empty one), or 0.
static uint32_t lookup(const char *img, uint32_t dir, const char *name) {
    uint64_t n = 0;
    uint8_t *d = read_ino(img, dir, &n);
    uint32_t ino = 0;
    for (uint64_t at = 0; d && at + 16 <= n;) {
        uint32_t namelen = rd32(d + at + 8), size = rd32(d + at + 12);
        if (size < 16 || at + size > n) break;
        if (namelen == strlen(name) && !memcmp(d + at + 16, name, namelen)) {
            ino = rd32(d + at);
            break;
        }
        at += size;
    }
    free(d);
    return ino;
}

static int tiny_state = 0;   // 1 written, -1 failed
static int ensure_tiny(void) {
    if (tiny_state == 0) tiny_state = mpt_ffpfs_tiny(TINY, NULL, 0) == 0 ? 1 : -1;
    if (tiny_state < 0) MP_FAIL_("the tiny image could not be written");
    return tiny_state == 1;
}

MP_TEST(tiny_layout) {
    if (!ensure_tiny()) return;
    mp_pfs_layout l;
    mp_err e = {{0}};
    if (mp_ffpfs_check_layout(TINY, &l, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        return;
    }
    MP_CHECK_EQ_U64(l.ninodes, 21);
    MP_CHECK_EQ_U64(l.iblocks, 1);
    MP_CHECK_EQ_U64(l.dirs, 7);
    MP_CHECK_EQ_U64(l.files, 12);
    MP_CHECK_EQ_U64(l.collisions, 0);
    MP_CHECK_EQ_U64((uint64_t)l.time, MPT_XF_MTIME);
    MP_CHECK_EQ_U64(l.size, l.ndblock * BS);
    MP_CHECK_EQ_U64(file_size(TINY), l.size);
    // the image ends at the last block of maxpack.sums (19)
    uint8_t di[0xA8];
    MP_CHECK(mpt_pfs_inode(TINY, 19, di) == 0);
    MP_CHECK(DI_SIZE(di) > 0);
    MP_CHECK_EQ_U64((uint64_t)DI_DB(di, 0) + DI_BLOCKS(di), l.ndblock);
}

MP_TEST(tiny_raw_bytes) {
    if (!ensure_tiny()) return;
    uint8_t di[0xA8];
    // eboot.bin
    MP_CHECK(mpt_pfs_inode(TINY, 17, di) == 0);
    MP_CHECK_EQ_U64(DI_MODE(di), 0100555);
    MP_CHECK_EQ_U64(DI_FLAGS(di), 0x10);
    MP_CHECK_EQ_U64(DI_SIZE(di), 10000);
    MP_CHECK_EQ_U64(DI_BLOCKS(di), 1);
    MP_CHECK_EQ_U64(DI_DB(di, 1), 0xFFFFFFFFu);
    for (int k = 0; k < 4; k++) MP_CHECK_EQ_U64((uint64_t)DI_TIME(di, k), MPT_XF_MTIME);
    // data/one.bin, dated on its own
    MP_CHECK(mpt_pfs_inode(TINY, 14, di) == 0);
    for (int k = 0; k < 4; k++) MP_CHECK_EQ_U64((uint64_t)DI_TIME(di, k), MPT_XF_MTIME_ONE);
    // empty.txt: one block all the same
    MP_CHECK(mpt_pfs_inode(TINY, 18, di) == 0);
    MP_CHECK_EQ_U64(DI_SIZE(di), 0);
    MP_CHECK_EQ_U64(DI_BLOCKS(di), 1);
    // maxpack.sums takes the last blocks of the files
    uint8_t sums[0xA8];
    MP_CHECK(mpt_pfs_inode(TINY, 19, sums) == 0);
    for (uint32_t ino = 9; ino <= 20; ino++) {
        if (ino == 19 || mpt_pfs_inode(TINY, ino, di) != 0) continue;
        if ((uint64_t)DI_DB(di, 0) + DI_BLOCKS(di) > DI_DB(sums, 0)) MP_FAIL_("inode %u ends after maxpack.sums", ino);
    }
    // the names of the inodes, as MkPFS numbers them
    MP_CHECK_EQ_U64(lookup(TINY, 2, "eboot.bin"), 17);
    MP_CHECK_EQ_U64(lookup(TINY, 2, "empty.txt"), 18);
    MP_CHECK_EQ_U64(lookup(TINY, 2, "maxpack.sums"), 19);
    uint32_t data = lookup(TINY, 2, "data");
    MP_CHECK(data != 0 && lookup(TINY, data, "one.bin") == 14);
}

MP_TEST(tiny_reads_back) {
    if (!ensure_tiny()) return;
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
    MP_CHECK_STR(mp_source_kind_name(s), "pfs");
    MP_CHECK_EQ_U64(mp_source_levels(s), 0);
    MP_CHECK_EQ_U64(mp_source_count(s), 12);
    static const char *const names[] = {"ampr_emu.index", "ampr_zstd-000.pak", "ampr_zstd-001.pak",
                                        "ampr_zstd.index", "data/exact.bin", "data/one.bin", "data/three.bin",
                                        "deep/a/b/c/d.bin", "eboot.bin", "empty.txt", "sce_sys/param.json"};
    for (size_t k = 0; k < sizeof names / sizeof *names; k++) {
        size_t n = 0;
        uint8_t *want = mpt_tiny_bytes(&t, names[k], &n);
        long i = mp_source_find(s, names[k]);
        if (!want || i < 0) {
            MP_FAIL_("%s is not in the image", names[k]);
            free(want);
            continue;
        }
        const mp_entry *en = mp_source_entry(s, (size_t)i);
        MP_CHECK_EQ_U64(en->size, n);
        MP_CHECK_EQ_U64((uint64_t)en->mtime, !strcmp(names[k], "data/one.bin") ? MPT_XF_MTIME_ONE : MPT_XF_MTIME);
        uint8_t *got = malloc(n ? n : 1);
        if (en->size == n && mp_source_read(s, (size_t)i, 0, got, n, &e) != 0) MP_FAIL_("%s: %s", names[k], e.msg);
        if (en->size == n && memcmp(got, want, n) != 0) MP_FAIL_("%s does not read back as written", names[k]);
        free(got);
        free(want);
    }
    mp_sums got;
    if (mp_sums_read(s, &got, &e) == 0) {
        MP_CHECK_STR(got.man.title_id, "PPSA01234");
        MP_CHECK_EQ_U64(got.man.level, 19);
        MP_CHECK_EQ_U64(got.nstored, 11);
        MP_CHECK_EQ_U64(got.man.n, MPT_TINY_ORIGINALS);
        mp_sums_free(&got);
    } else {
        MP_FAIL_("maxpack.sums: %s", e.msg);
    }
    mp_source_close(s);
    mpt_tiny_free(&t);
}

// 1 when the two files have the same bytes.
static int same_bytes(const char *a, const char *b) {
    uint64_t n = file_size(a);
    if (file_size(b) != n) return 0;
    const size_t piece = 4u << 20;
    for (uint64_t off = 0; off < n; off += piece) {
        size_t k = n - off < piece ? (size_t)(n - off) : piece;
        uint8_t *x = read_at(a, off, k), *y = read_at(b, off, k);
        int same = !memcmp(x, y, k);
        free(x);
        free(y);
        if (!same) return 0;
    }
    return 1;
}

MP_TEST(deterministic) {
    if (!ensure_tiny()) return;
    const char *again = DMG "/tiny_again.ffpfs";
    if (mpt_ffpfs_tiny(again, NULL, 0) != 0) {
        MP_FAIL_("the second tiny image could not be written");
        return;
    }
    MP_CHECK(same_bytes(TINY, again));
    mpt_clear(again);
}

// The plan allows 400 volumes and 2 are written: the largest tree has 419 inodes (two blocks of them), the tree
// written 21 (one block). The files start after the planned metadata; the block between is zero and in no inode.
MP_TEST(unused_volumes) {
    mpt_tiny t;
    if (mpt_tiny_build(&t, 0) != 0) {
        MP_FAIL_("out of memory");
        return;
    }
    mp_plan_file pf[MPT_TINY_ITEMS];
    mp_pack_plan p;
    mpt_xf_plan(t.it, t.n, &t.man, MPT_XF_MTIME, pf, &p);
    p.volumes_max = 400;   // 2 written
    const char *path = FD "/unused_volumes.ffpfs";
    mp_err e = {{0}};
    int rc = mpt_image_write(mp_pack_out_ffpfs, path, NULL, t.it, t.n, &p, &t.man, &e);
    mpt_tiny_free(&t);
    if (rc != 0) {
        MP_FAIL_("%s", e.msg);
        return;
    }
    mp_pfs_layout l;
    if (mp_ffpfs_check_layout(path, &l, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        return;
    }
    MP_CHECK_EQ_U64(l.ninodes, 21);
    MP_CHECK_EQ_U64(l.iblocks, 1);
    MP_CHECK_EQ_U64(l.meta_blocks, 12);
    // the blocks the inodes hold, and the first block of the files (inodes 9 to 20)
    uint8_t *used = calloc((size_t)l.ndblock, 1);
    if (!used) {
        MP_FAIL_("out of memory");
        return;
    }
    uint64_t first = l.ndblock;
    for (uint32_t ino = 0; ino < l.ninodes; ino++) {
        uint8_t di[0xA8];
        if (mpt_pfs_inode(path, ino, di) != 0) continue;
        uint64_t db0 = DI_DB(di, 0);
        for (uint64_t b = db0; b < db0 + DI_BLOCKS(di) && b < l.ndblock; b++) used[b] = 1;
        if (ino >= 9 && db0 < first) first = db0;
    }
    MP_CHECK_EQ_U64(first, 13);   // the planned metadata: one block of inodes more
    for (uint64_t b = l.meta_blocks; b < first; b++) {
        if (used[b]) MP_FAIL_("block %llu, kept by the plan, is in an inode", (unsigned long long)b);
        uint8_t *blk = read_at(path, b * BS, (size_t)BS);
        size_t i = 0;
        while (i < BS && blk[i] == 0) i++;
        if (i < BS) MP_FAIL_("block %llu, kept by the plan, is not zero", (unsigned long long)b);
        free(blk);
    }
    free(used);
}

MP_TEST(big_folder_crosses_block) {
    enum { NM = 2500 };
    const size_t n = 2 + NM;
    mpt_xf_item *it = calloc(n, sizeof *it);
    mp_plan_file *pf = calloc(n, sizeof *pf);
    mp_manifest_entry *mv = calloc(n, sizeof *mv);
    char (*names)[24] = calloc(NM, sizeof *names);
    uint8_t *eboot = mpt_xf_pattern(10000, 17, 9), one = 0;
    mp_source *s = NULL;
    if (!it || !pf || !mv || !names || !eboot) {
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
    for (size_t i = 0; i < n; i++) {
        mv[i].path = (char *)it[i].path;
        mv[i].size = it[i].size;
        mv[i].mtime = it[i].mtime;
        mpt_xf_sha(it[i].data, it[i].size, mv[i].sha);
    }
    mp_pack_manifest man;
    memset(&man, 0, sizeof man);
    man.v = mv;
    man.n = n;
    snprintf(man.title_id, sizeof man.title_id, "PPSA01234");
    mp_pack_plan p;
    mpt_xf_plan(it, n, &man, MPT_XF_MTIME, pf, &p);
    const char *path = FD "/big_folder.ffpfs";
    mp_err e = {{0}};
    if (mpt_image_write(mp_pack_out_ffpfs, path, NULL, it, n, &p, &man, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        goto done;
    }
    if (mp_source_open(path, &s, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        goto done;
    }
    MP_CHECK_EQ_U64(mp_source_count(s), n + 1);
    for (size_t i = 0; i < n; i++) {
        long j = mp_source_find(s, it[i].path);
        if (j < 0 || mp_source_entry(s, (size_t)j)->size != it[i].size) {
            MP_FAIL_("%s is not in the image with its size", it[i].path);
            continue;
        }
        uint8_t buf[10000];
        if (it[i].size && (mp_source_read(s, (size_t)j, 0, buf, it[i].size, &e) != 0 ||
                           memcmp(buf, it[i].data, it[i].size) != 0))
            MP_FAIL_("%s does not read back as written", it[i].path);
    }
    uint32_t many = lookup(path, 2, "many");
    uint8_t di[0xA8];
    MP_CHECK(many && mpt_pfs_inode(path, many, di) == 0);
    MP_CHECK_EQ_U64(DI_SIZE(di), 131072);
done:
    if (s) mp_source_close(s);
    free(it);
    free(pf);
    free(mv);
    free(names);
    free(eboot);
}

MP_TEST(dates) {
    static const int64_t when[4] = {0, -5, 5000000000LL, 1714979291};
    static const char *const name[4] = {"d0.bin", "d1.bin", "d2.bin", "d3.bin"};
    uint8_t one = 'd';
    mpt_xf_item it[6];
    size_t k = 0;
    for (int i = 0; i < 4; i++) it[k++] = (mpt_xf_item){name[i], MP_ROLE_LOOSE, &one, 1, when[i], 0};
    it[k++] = (mpt_xf_item){"eboot.bin", MP_ROLE_LOOSE, &one, 1, MPT_XF_MTIME, 0};
    it[k++] = (mpt_xf_item){"sce_sys/param.json", MP_ROLE_LOOSE, (const uint8_t *)MPT_XF_PARAM,
                            sizeof MPT_XF_PARAM - 1, MPT_XF_MTIME, 0};
    mp_manifest_entry mv[6];
    memset(mv, 0, sizeof mv);
    for (size_t i = 0; i < k; i++) {
        mv[i].path = (char *)it[i].path;
        mv[i].size = it[i].size;
        mv[i].mtime = it[i].mtime;
        mpt_xf_sha(it[i].data, it[i].size, mv[i].sha);
    }
    mp_pack_manifest man;
    memset(&man, 0, sizeof man);
    man.v = mv;
    man.n = k;
    mp_plan_file pf[6];
    mp_pack_plan p;
    // a file's own date goes into its inode, even 0 when there is a gen_mtime
    mpt_xf_plan(it, k, &man, MPT_XF_MTIME, pf, &p);
    const char *path = FD "/dates.ffpfs";
    mp_err e = {{0}};
    if (mpt_image_write(mp_pack_out_ffpfs, path, NULL, it, k, &p, &man, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        return;
    }
    mp_source *s = NULL;
    if (mp_source_open(path, &s, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        return;
    }
    for (int i = 0; i < 4; i++) {
        long j = mp_source_find(s, name[i]);
        MP_CHECK(j >= 0 && mp_source_entry(s, (size_t)j)->mtime == when[i]);
    }
    mp_source_close(s);
}

// ---- refusals -----------------------------------------------------------------------------------------------

// A plan of these loose files of 10 bytes, volumes_max volumes of at most vbm bytes in all.
static void small_plan(const char *const *paths, size_t n, uint32_t volumes_max, uint64_t vbm, mp_plan_file *pf,
                       mp_pack_plan *p) {
    memset(p, 0, sizeof *p);
    for (size_t i = 0; i < n; i++) {
        pf[i].path = paths[i];
        pf[i].role = MP_ROLE_LOOSE;
        pf[i].size_max = 10;
    }
    p->files = pf;
    p->nfiles = n;
    p->volumes_max = volumes_max;
    p->volume_bytes_max = vbm;
    p->gen_mtime = MPT_XF_MTIME;
}

// The output's plan with those files: its result, with the code and e.
static int try_plan(const char *path, const char *const *paths, size_t n, const char **code, mp_err *e) {
    mpt_clear(path);
    mpt_parent_dirs(path);
    mp_pack_out out;
    mp_plan_file pf[8];
    mp_pack_plan p;
    small_plan(paths, n, 0, 0, pf, &p);
    if (mp_pack_out_ffpfs(path, NULL, &out, e) != 0) return -2;
    int rc = out.plan(out.ctx, &p, e);
    *code = mp_pack_out_ffpfs_code(&out);
    out.destroy(out.ctx);
    return rc;
}

MP_TEST(refusals) {
    const char *path = DMG "/refused.ffpfs";
    const char *code = NULL;
    mp_err e = {{0}};
    {   // names a PFS image cannot hold, all at once
        char n256[257];
        memset(n256, 'n', 256);
        n256[256] = 0;
        const char *const v[] = {"a\\b.bin",      n256,          "Dir/A.bin", "Dir/a.bin", "MAXPACK.SUMS",
                                 "caf\xC3\xA9.bin", "eboot.bin", "sce_sys/param.json"};
        MP_CHECK(try_plan(path, v, 8, &code, &e) == -1);
        MP_CHECK_STR(code, "bad_names");
        MP_CHECK(strncmp(e.msg, "5 names a PFS image cannot hold", 31) == 0);
        MP_CHECK_EQ_U64(mp_path_kind(path), 0);
    }
    {   // not a game
        const char *const v[] = {"sce_sys/param.json"};
        e.msg[0] = 0;
        MP_CHECK(try_plan(path, v, 1, &code, &e) == -1);
        MP_CHECK_STR(code, "not_a_game");
        MP_CHECK_CONTAINS(e.msg, "eboot.bin");
        MP_CHECK_EQ_U64(mp_path_kind(path), 0);
    }
    const char *const game[] = {"eboot.bin", "sce_sys/param.json"};
    mp_plan_file pf[2];
    mp_pack_plan p;
    mp_pack_out out;
    {   // a file larger than planned
        small_plan(game, 2, 0, 0, pf, &p);
        e.msg[0] = 0;
        MP_CHECK(mp_pack_out_ffpfs(path, NULL, &out, &e) == 0);
        MP_CHECK(out.plan(out.ctx, &p, &e) == 0);
        MP_CHECK_EQ_U64(mp_path_kind(path), 1);
        MP_CHECK(out.file_begin(out.ctx, "eboot.bin", MP_ROLE_LOOSE, 11, MPT_XF_MTIME, &e) == -1);
        MP_CHECK_CONTAINS(e.msg, "larger than planned");
        MP_CHECK(mp_pack_out_ffpfs_code(&out) == NULL);
        out.destroy(out.ctx);
        MP_CHECK_EQ_U64(mp_path_kind(path), 0);
    }
    {   // more volumes than planned
        small_plan(game, 2, 2, 1000, pf, &p);
        e.msg[0] = 0;
        MP_CHECK(mp_pack_out_ffpfs(path, NULL, &out, &e) == 0);
        MP_CHECK(out.plan(out.ctx, &p, &e) == 0);
        for (uint32_t v = 0; v < 2; v++) {
            MP_CHECK(out.zpk.vol_begin(out.zpk.ctx, v, &e) == 0);
            MP_CHECK(out.zpk.vol_write(out.zpk.ctx, "abc", 3, &e) == 0);
            MP_CHECK(out.zpk.vol_end(out.zpk.ctx, v, &e) == 0);
        }
        MP_CHECK(out.zpk.vol_begin(out.zpk.ctx, 2, &e) == -1);
        MP_CHECK_CONTAINS(e.msg, "more volumes");
        out.destroy(out.ctx);
        MP_CHECK_EQ_U64(mp_path_kind(path), 0);
    }
    {   // destroyed before finish
        small_plan(game, 2, 0, 0, pf, &p);
        e.msg[0] = 0;
        MP_CHECK(mp_pack_out_ffpfs(path, NULL, &out, &e) == 0);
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
        MP_CHECK(mp_pack_out_ffpfs(path, NULL, &out, &e) == -1);
        MP_CHECK_CONTAINS(e.msg, path);
        mpt_clear(path);
    }
}

// ---- the layout check -----------------------------------------------------------------------------------------

// A copy of the tiny image at copy with n bytes at off replaced by p: the layout check must refuse it, saying want.
static void refused_copy(const char *copy, uint64_t off, const void *p, size_t n, const char *want) {
    mpt_clear(copy);
    mpt_parent_dirs(copy);
    mpt_copy_file(TINY, copy);
    write_at(copy, off, p, n);
    mp_pfs_layout l;
    mp_err e = {{0}};
    MP_CHECK(mp_ffpfs_check_layout(copy, &l, &e) == -1);
    MP_CHECK_CONTAINS(e.msg, want);
    mpt_clear(copy);
}

// The byte offset of field off of inode ino.
static uint64_t inode_at(uint32_t ino, uint32_t off) {
    return (1 + (uint64_t)(ino / 390)) * BS + (ino % 390) * 0xA8 + off;
}

MP_TEST(layout_refuses_damage) {
    if (!ensure_tiny()) return;
    {   // the mode
        uint8_t m[2] = {0x18, 0};
        refused_copy(DMG "/mode.ffpfs", 0x1C, m, 2, "(header: mode)");
    }
    {   // inode 17's db[0] into inode 16's blocks
        uint8_t di[0xA8], db[4];
        MP_CHECK(mpt_pfs_inode(TINY, 16, di) == 0);
        wr32(db, DI_DB(di, 0));
        refused_copy(DMG "/overlap.ffpfs", inode_at(17, 0x64), db, 4,
                     "(inode 17: its blocks overlap those of inode 16)");
    }
    {   // a record of the flat path table: its hash + 1
        uint8_t di[0xA8], h[4];
        MP_CHECK(mpt_pfs_inode(TINY, 1, di) == 0);
        uint64_t at = (uint64_t)DI_DB(di, 0) * BS + 8;
        uint8_t *b = read_at(TINY, at, 4);
        wr32(h, rd32(b) + 1);
        free(b);
        refused_copy(DMG "/fpt.ffpfs", at, h, 4, "(flat_path_table)");
    }
    {   // uroot's entries data and deep swapped (24 bytes each, after "." and "..")
        uint8_t di[0xA8];
        MP_CHECK(mpt_pfs_inode(TINY, 2, di) == 0);
        uint64_t at = (uint64_t)DI_DB(di, 0) * BS;
        uint8_t *b = read_at(TINY, at, 96), sw[48];
        MP_CHECK(!memcmp(b + 48 + 16, "data", 4) && !memcmp(b + 72 + 16, "deep", 4));
        memcpy(sw, b + 72, 24);
        memcpy(sw + 24, b + 48, 24);
        free(b);
        refused_copy(DMG "/order.ffpfs", at + 48, sw, 48, "(folder /)");
    }
}

MP_TEST(image_name_rule) {
    char g[65], ok63[1024], bad64[128];
    memset(g, 'g', 64);
    g[64] = 0;
    snprintf(bad64, sizeof bad64, "%s.ffpfs", g);
    g[63] = 0;
    snprintf(ok63, sizeof ok63, "%s/%s.ffpfs", FD, g);
    MP_CHECK(mp_ffpfs_image_name_ok(ok63) == 1);
    MP_CHECK(mp_ffpfs_image_name_ok("a.FFPFS") == 1);
    MP_CHECK(mp_ffpfs_image_name_ok("a.ffpfs.maxpack-tmp") == 1);
    MP_CHECK(mp_ffpfs_image_name_ok(bad64) == 0);
    MP_CHECK(mp_ffpfs_image_name_ok(".ffpfs") == 0);
    MP_CHECK(mp_ffpfs_image_name_ok("a.ffpfsc") == 0);
    MP_CHECK(mp_ffpfs_image_name_ok("a.exfat") == 0);
    // the same with .ffpfsc
    snprintf(bad64, sizeof bad64, "%sg.ffpfsc", g);
    snprintf(ok63, sizeof ok63, "%s/%s.ffpfsc", FD, g);
    MP_CHECK(mp_ffpfsc_image_name_ok(ok63) == 1);
    MP_CHECK(mp_ffpfsc_image_name_ok("a.FFPFSC") == 1);
    MP_CHECK(mp_ffpfsc_image_name_ok("a.ffpfsc.maxpack-tmp") == 1);
    MP_CHECK(mp_ffpfsc_image_name_ok(bad64) == 0);
    MP_CHECK(mp_ffpfsc_image_name_ok(".ffpfsc") == 0);
    MP_CHECK(mp_ffpfsc_image_name_ok("a.ffpfs") == 0);
    MP_CHECK(mp_ffpfsc_image_name_ok("a.exfat") == 0);
}

MP_TEST(kinds) {
    if (!ensure_tiny()) return;
    MP_CHECK_EQ_U64(mp_maximg_kind_of(TINY), MP_MAXIMG_FFPFS);
    MP_CHECK_EQ_U64(mp_maximg_kind_of(FX "/mkpfs_plain.ffpfs"), MP_MAXIMG_FFPFS);
    MP_CHECK_EQ_U64(mp_maximg_kind_of(FX "/mkpfs_pfs.ffpfsc"), MP_MAXIMG_FFPFSC);
    MP_CHECK_EQ_U64(mp_maximg_kind_of(FX "/mkpfs_exfat.ffpfsc"), MP_MAXIMG_FFPFSC);
    MP_CHECK_EQ_U64(mp_maximg_kind_of(FX "/basic_raw.exfat.ffpfsc"), MP_MAXIMG_FFPFSC);   // stored as is
    MP_CHECK_EQ_U64(mp_maximg_kind_of(FX "/basic_c.ffpfs"), MP_MAXIMG_FFPFS);             // files compressed
    {   // a container whose PFSC table is damaged, so that it cannot be opened, is still one
        const char *copy = DMG "/table.ffpfsc";
        uint8_t di[0xA8], junk[16];
        memset(junk, 0xEE, sizeof junk);
        mpt_clear(copy);
        mpt_parent_dirs(copy);
        mpt_copy_file(FX "/mkpfs_pfs.ffpfsc", copy);
        MP_CHECK(mpt_pfs_inode(copy, 3, di) == 0 && (DI_FLAGS(di) & 1));   // the inner file
        write_at(copy, (uint64_t)DI_DB(di, 0) * BS + 0x400, junk, sizeof junk);
        mp_source *bad = NULL;
        mp_err be = {{0}};
        MP_CHECK(mp_source_open(copy, &bad, &be) != 0);
        if (bad) mp_source_close(bad);
        MP_CHECK_EQ_U64(mp_maximg_kind_of(copy), MP_MAXIMG_FFPFSC);
        mpt_clear(copy);
    }
    MP_CHECK(strcmp(mp_maximg_ext(MP_MAXIMG_FFPFS), ".ffpfs") == 0);
    MP_CHECK(strcmp(mp_maximg_ext(MP_MAXIMG_FFPFSC), ".ffpfsc") == 0);
    mp_source *s = NULL;
    mp_err e = {{0}};
    if (mp_source_open(FX "/mkpfs_pfs.ffpfsc", &s, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        return;
    }
    MP_CHECK_EQ_U64(mp_source_levels(s), 1);
    mp_source_close(s);
}

int main(void) {
    MP_RUN(tiny_layout);
    MP_RUN(tiny_raw_bytes);
    MP_RUN(tiny_reads_back);
    MP_RUN(deterministic);
    MP_RUN(unused_volumes);
    MP_RUN(big_folder_crosses_block);
    MP_RUN(dates);
    MP_RUN(refusals);
    MP_RUN(layout_refuses_damage);
    MP_RUN(image_name_rule);
    MP_RUN(kinds);
    MP_TEST_MAIN_END();
}
