// SPDX-License-Identifier: GPL-3.0-or-later
// The .ffpkg image writer (mp_pack_out_ffpkg): its layout byte by byte, what it reads back, files past the direct
// blocks and across cylinder groups, and what it refuses; and its layout check. The images stay in
// MP_TEST_TMP/ffpkg_write for the fsck test (big.ffpkg is the one with several groups and a double-indirect block).
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_ffpkg.h"
#include "mp_ffpkg_fixture.h"
#include "mp_hash.h"
#include "mp_source_impl.h"
#include "mp_sums.h"
#include "mp_test.h"
#include "mp_ufs2_fmt.h"

#define FD MP_TEST_TMP "/ffpkg_write"
#define TINY FD "/tiny.ffpkg"
#define BIG FD "/big.ffpkg"
#define BS 65536ull

static uint16_t rd16(const uint8_t *p) { return (uint16_t)(p[0] | p[1] << 8); }
static uint32_t rd32(const uint8_t *p) { return mpt_ff_rd32(p); }
static uint64_t rd64(const uint8_t *p) { return mpt_ff_rd64(p); }

// Fields of an inode.
#define DI_MODE(d) rd16((d) + 0)
#define DI_NLINK(d) rd16((d) + 2)
#define DI_GID(d) rd32((d) + 8)
#define DI_SIZE(d) rd64((d) + 16)
#define DI_BLOCKS(d) rd64((d) + 24)
#define DI_MTIME(d) ((int64_t)rd64((d) + 40))
#define DI_DB(d, k) rd64((d) + 112 + 8 * (k))
#define DI_IB(d, k) rd64((d) + 208 + 8 * (k))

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

// The bytes of the folder or small file whose inode is ino (at most 12 blocks), malloc'd; *n its size.
static uint8_t *read_ino(const char *img, uint32_t ino, uint64_t *n) {
    uint8_t di[256];
    *n = 0;
    if (mpt_ffpkg_inode(img, ino, di) != 0) {
        MP_FAIL_("cannot read inode %u of %s", ino, img);
        return NULL;
    }
    uint64_t size = DI_SIZE(di);
    uint8_t *b = calloc(1, size ? (size_t)size : 1);
    for (uint64_t k = 0; b && k * BS < size && k < 12; k++) {
        uint64_t len = size - k * BS < BS ? size - k * BS : BS;
        uint8_t *blk = read_at(img, DI_DB(di, k) * BS, (size_t)len);
        memcpy(b + k * BS, blk, (size_t)len);
        free(blk);
    }
    *n = size;
    return b;
}

// The inode of name in the folder whose inode is dir, or 0.
static uint32_t lookup(const char *img, uint32_t dir, const char *name) {
    uint64_t n = 0;
    uint8_t *d = read_ino(img, dir, &n);
    uint32_t ino = 0;
    for (uint64_t at = 0; d && at + 8 <= n;) {
        unsigned reclen = rd16(d + at + 4), namlen = d[at + 7];
        if (reclen < 8) break;
        if (rd32(d + at) && namlen == strlen(name) && !memcmp(d + at + 8, name, namlen)) {
            ino = rd32(d + at);
            break;
        }
        at += reclen;
    }
    free(d);
    return ino;
}

static int tiny_state = 0;   // 1 written, -1 failed
static int ensure_tiny(void) {
    if (tiny_state == 0) tiny_state = mpt_ffpkg_tiny(TINY, NULL, 0) == 0 ? 1 : -1;
    if (tiny_state < 0) MP_FAIL_("the tiny image could not be written");
    return tiny_state == 1;
}

MP_TEST(tiny_layout) {
    if (!ensure_tiny()) return;
    mp_ffpkg_layout l;
    mp_err e = {{0}};
    if (mp_ffpkg_check_layout(TINY, &l, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        return;
    }
    MP_CHECK_EQ_U64(l.sblkno, 2);
    MP_CHECK_EQ_U64(l.cblkno, 3);
    MP_CHECK_EQ_U64(l.iblkno, 4);
    MP_CHECK_EQ_U64(l.dblkno, 4 + l.ipg / 256);
    MP_CHECK_EQ_U64(l.ipg, ((l.fpg + 1) / 2 + 255) / 256 * 256);
    // the geometry is newfs's for the planned bound
    mpt_tiny t;
    if (mpt_tiny_build(&t, 0) != 0) {
        MP_FAIL_("out of memory");
        return;
    }
    mp_plan_file pf[MPT_TINY_ITEMS];
    mp_pack_plan p;
    mpt_xf_plan(t.it, t.n, &t.man, MPT_XF_MTIME, pf, &p);
    uint64_t u = 0;
    MP_CHECK(mp_ffpkg_bound(&p, &u, &e) == 0);
    mpt_tiny_free(&t);
    mp_ufs2_geom g;
    mp_ufs2_geometry(u, &g);
    MP_CHECK_EQ_U64(l.fpg, g.fpg);
    MP_CHECK_EQ_U64(l.ipg, g.ipg);
    MP_CHECK_EQ_U64(l.size, l.fs_size * BS);
    MP_CHECK_EQ_U64(file_size(TINY), l.size);
    MP_CHECK_EQ_U64(l.ncg, (l.fs_size + l.fpg - 1) / l.fpg);
    MP_CHECK_EQ_U64(l.csaddr, l.dblkno);
    MP_CHECK_EQ_U64(l.ndir, 8);
    MP_CHECK_STR(l.volname, "PPSA01234");
    MP_CHECK_EQ_U64((uint64_t)l.time, MPT_XF_MTIME);
    // the free blocks after maxpack.sums
    uint8_t di[256];
    MP_CHECK(mpt_ffpkg_inode(TINY, 21, di) == 0);
    uint64_t end = DI_DB(di, 0) * BS + DI_SIZE(di);
    MP_CHECK(DI_SIZE(di) > 0 && DI_SIZE(di) <= BS);
    MP_CHECK(l.fs_size * BS - end >= (64ull << 20));
}

MP_TEST(tiny_raw_bytes) {
    if (!ensure_tiny()) return;
    uint8_t *sb = read_at(TINY, 65536, 8192);
    MP_CHECK_EQ_U64(rd32(sb + 1372), MP_UFS2_MAGIC);
    uint8_t di[256];
    MP_CHECK(mpt_ffpkg_inode(TINY, 2, di) == 0);
    MP_CHECK_EQ_U64(DI_MODE(di), 040755);
    MP_CHECK_EQ_U64(DI_NLINK(di), 6);
    MP_CHECK(mpt_ffpkg_inode(TINY, 3, di) == 0);
    MP_CHECK_EQ_U64(DI_MODE(di), 040775);
    MP_CHECK_EQ_U64(DI_GID(di), 5);
    MP_CHECK_EQ_U64(DI_NLINK(di), 2);
    // the root's entries, in order
    static const char *const order[] = {".",         "..",        ".snap",        "ampr_emu.index",
                                        "ampr_zstd-000.pak",      "ampr_zstd-001.pak", "ampr_zstd.index",
                                        "data",      "deep",      "eboot.bin",    "empty.txt",
                                        "maxpack.sums", "sce_sys"};
    uint64_t n = 0;
    uint8_t *root = read_ino(TINY, 2, &n);
    MP_CHECK(n > 0 && n % 512 == 0);
    size_t k = 0;
    for (uint64_t at = 0; root && at + 8 <= n;) {
        unsigned reclen = rd16(root + at + 4), namlen = root[at + 7];
        if (reclen < 8) {
            MP_FAIL_("an entry of the root has reclen %u", reclen);
            break;
        }
        if (k == 0) MP_CHECK_EQ_U64(reclen, 12);
        char name[256];
        memcpy(name, root + at + 8, namlen);
        name[namlen] = 0;
        if (k >= sizeof order / sizeof *order || strcmp(name, order[k]) != 0)
            MP_FAIL_("entry %zu of the root is %s", k, name);
        k++;
        at += reclen;
    }
    MP_CHECK_EQ_U64(k, sizeof order / sizeof *order);
    free(root);
    static const struct {
        uint32_t dir;
        const char *name;
        uint32_t ino;
    } inos[] = {{2, "ampr_emu.index", 10}, {2, "ampr_zstd.index", 11}, {2, "eboot.bin", 16},
                {2, "empty.txt", 17},      {2, "ampr_zstd-000.pak", 19}, {2, "ampr_zstd-001.pak", 20},
                {2, "maxpack.sums", 21}};
    for (size_t i = 0; i < sizeof inos / sizeof *inos; i++)
        MP_CHECK_EQ_U64(lookup(TINY, inos[i].dir, inos[i].name), inos[i].ino);
    uint32_t sce = lookup(TINY, 2, "sce_sys");
    MP_CHECK(sce != 0 && lookup(TINY, sce, "param.json") == 18);
    // eboot.bin and empty.txt
    MP_CHECK(mpt_ffpkg_inode(TINY, 16, di) == 0);
    MP_CHECK_EQ_U64(DI_MODE(di), 0100755);
    MP_CHECK_EQ_U64(DI_SIZE(di), 10000);
    MP_CHECK_EQ_U64(DI_BLOCKS(di), 128);
    MP_CHECK_EQ_U64((uint64_t)DI_MTIME(di), MPT_XF_MTIME);
    MP_CHECK(mpt_ffpkg_inode(TINY, 17, di) == 0);
    MP_CHECK_EQ_U64(DI_SIZE(di), 0);
    MP_CHECK_EQ_U64(DI_BLOCKS(di), 0);
    for (int j = 0; j < 12; j++) MP_CHECK_EQ_U64(DI_DB(di, j), 0);
    for (int j = 0; j < 3; j++) MP_CHECK_EQ_U64(DI_IB(di, j), 0);
    // fs_id[0] is the CRC-32 of maxpack.sums
    uint8_t *sums = read_ino(TINY, 21, &n);
    MP_CHECK(sums && n > 0);
    if (sums) MP_CHECK_EQ_U64(rd32(sb + 144), mp_crc32(sums, (size_t)n, 0));
    free(sums);
    free(sb);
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
    MP_CHECK_EQ_U64(s->kind, MP_SRC_UFS2);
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
    MP_CHECK(mp_source_find(s, "maxpack.sums") >= 0);
    // maxpack.sums is what the writer was given, hashed by the writer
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

MP_TEST(deterministic) {
    if (!ensure_tiny()) return;
    const char *again = FD "/tiny_again.ffpkg";
    if (mpt_ffpkg_tiny(again, NULL, 0) != 0) {
        MP_FAIL_("the second tiny image could not be written");
        return;
    }
    uint64_t n = file_size(TINY);
    MP_CHECK_EQ_U64(file_size(again), n);
    const size_t piece = 4u << 20;
    for (uint64_t off = 0; off < n; off += piece) {
        size_t k = n - off < piece ? (size_t)(n - off) : piece;
        uint8_t *a = read_at(TINY, off, k), *b = read_at(again, off, k);
        int same = !memcmp(a, b, k);
        free(a);
        free(b);
        if (!same) {
            MP_FAIL_("the images differ in [%llu, +%zu)", (unsigned long long)off, k);
            break;
        }
    }
    mpt_clear(again);
}

// ---- a file past the direct blocks, and data across cylinder groups ----------------------------------------

#define BIG_N 537657345ull                      // (12 + 8192) blocks and 1 byte: the first double-indirect block
#define BIG_VOL (13ull * 65536 + 5)             // a volume with its header: 14 blocks, a single-indirect block
static int big_state = 0;                       // 1 written, -1 failed

static int write_big(void) {
    const size_t piece = 4u << 20;
    uint8_t *pat = mpt_xf_pattern(piece, 7, 3), *eboot = mpt_xf_pattern(10000, 17, 9);
    uint8_t *vol = mpt_xf_pattern((size_t)BIG_VOL - 64, 31, 5);
    mp_err e = {{0}};
    int rc = -1;
    if (!pat || !eboot || !vol) {
        MP_FAIL_("out of memory");
        goto done;
    }
    mp_manifest_entry mv[3];
    memset(mv, 0, sizeof mv);
    mp_pack_manifest man;
    memset(&man, 0, sizeof man);
    snprintf(man.title_id, sizeof man.title_id, "PPSA01234");
    man.level = 19;
    for (int i = 0; i < 16; i++) man.archive_id[i] = (uint8_t)(i * 3);
    mp_plan_file pf[3] = {{"big.bin", MP_ROLE_LOOSE, BIG_N},
                          {"eboot.bin", MP_ROLE_LOOSE, 10000},
                          {"sce_sys/param.json", MP_ROLE_LOOSE, sizeof MPT_XF_PARAM - 1}};
    mp_pack_plan p;
    memset(&p, 0, sizeof p);
    p.files = pf;
    p.nfiles = 3;
    p.volumes_max = 1;
    p.volume_bytes_max = BIG_VOL;
    p.noriginals = 3;
    p.original_path_bytes = strlen("big.bin") + strlen("eboot.bin") + strlen("sce_sys/param.json");
    p.gen_mtime = MPT_XF_MTIME;
    mpt_clear(BIG);
    mpt_parent_dirs(BIG);
    mp_pack_out out;
    if (mp_pack_out_ffpkg(BIG, NULL, &out, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        goto done;
    }
    int ok = out.plan(out.ctx, &p, &e) == 0 &&
             out.file_begin(out.ctx, "big.bin", MP_ROLE_LOOSE, BIG_N, MPT_XF_MTIME, &e) == 0;
    mv[0] = (mp_manifest_entry){(char *)"big.bin", BIG_N, MPT_XF_MTIME, {0}, 0};
    mp_sha256 h;
    mp_sha256_init(&h);
    for (uint64_t off = 0; ok && off < BIG_N; off += piece) {
        size_t k = BIG_N - off < piece ? (size_t)(BIG_N - off) : piece;
        mp_sha256_update(&h, pat, k);
        ok = out.file_write(out.ctx, pat, k, &e) == 0;
    }
    mp_sha256_final(&h, mv[0].sha);
    mv[1] = (mp_manifest_entry){(char *)"eboot.bin", 10000, MPT_XF_MTIME, {0}, 0};
    mpt_xf_sha(eboot, 10000, mv[1].sha);
    mv[2] = (mp_manifest_entry){(char *)"sce_sys/param.json", sizeof MPT_XF_PARAM - 1, MPT_XF_MTIME, {0}, 0};
    mpt_xf_sha(MPT_XF_PARAM, sizeof MPT_XF_PARAM - 1, mv[2].sha);
    man.v = mv;
    man.n = 3;
    uint8_t hdr[64];
    mpt_xf_header(0, 1, &man, (size_t)BIG_VOL - 64, hdr);
    ok = ok && out.file_end(out.ctx, mv[0].sha, &e) == 0 &&
         mp_pack_put_buffer(&out, "eboot.bin", MP_ROLE_LOOSE, eboot, 10000, MPT_XF_MTIME, &e) == 0 &&
         mp_pack_put_buffer(&out, "sce_sys/param.json", MP_ROLE_LOOSE, (const uint8_t *)MPT_XF_PARAM,
                            sizeof MPT_XF_PARAM - 1, MPT_XF_MTIME, &e) == 0 &&
         out.zpk.vol_begin(out.zpk.ctx, 0, &e) == 0 &&
         out.zpk.vol_write(out.zpk.ctx, vol, (size_t)BIG_VOL - 64, &e) == 0 &&
         out.zpk.vol_end(out.zpk.ctx, 0, &e) == 0 && out.zpk.vol_header(out.zpk.ctx, 0, hdr, &e) == 0 &&
         out.finish(out.ctx, &man, &e) == 0;
    out.destroy(out.ctx);
    if (!ok) {
        MP_FAIL_("%s", e.msg);
        goto done;
    }
    rc = 0;
done:
    free(pat);
    free(eboot);
    free(vol);
    return rc;
}

static int ensure_big(void) {
    if (big_state == 0) big_state = write_big() == 0 ? 1 : -1;
    if (big_state < 0) MP_FAIL_("the big image could not be written");
    return big_state == 1;
}

// The SHA-256 of all the bytes of path in s, or -1.
static int sha_of(mp_source *s, const char *path, uint8_t out[32]) {
    long i = mp_source_find(s, path);
    return i < 0 ? -1 : mpt_source_sha(s, (size_t)i, 0, out);
}

MP_TEST(indirect_blocks) {
    if (!ensure_big()) return;
    mp_source *s = NULL;
    mp_err e = {{0}};
    if (mp_source_open(BIG, &s, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        return;
    }
    uint8_t got[32], want[32];
    // big.bin: the pattern in 4 MiB pieces
    {
        const size_t piece = 4u << 20;
        uint8_t *pat = mpt_xf_pattern(piece, 7, 3);
        mp_sha256 h;
        mp_sha256_init(&h);
        for (uint64_t off = 0; pat && off < BIG_N; off += piece)
            mp_sha256_update(&h, pat, BIG_N - off < piece ? (size_t)(BIG_N - off) : piece);
        mp_sha256_final(&h, want);
        free(pat);
        MP_CHECK(sha_of(s, "big.bin", got) == 0 && !memcmp(got, want, 32));
    }
    // the volume: its header and the pattern
    {
        uint8_t *v = malloc((size_t)BIG_VOL), *pay = mpt_xf_pattern((size_t)BIG_VOL - 64, 31, 5);
        mp_pack_manifest man;
        memset(&man, 0, sizeof man);
        for (int i = 0; i < 16; i++) man.archive_id[i] = (uint8_t)(i * 3);
        if (v && pay) {
            mpt_xf_header(0, 1, &man, (size_t)BIG_VOL - 64, v);
            memcpy(v + 64, pay, (size_t)BIG_VOL - 64);
            mpt_xf_sha(v, (size_t)BIG_VOL, want);
            MP_CHECK(sha_of(s, "ampr_zstd-000.pak", got) == 0 && !memcmp(got, want, 32));
        }
        free(v);
        free(pay);
    }
    mp_source_close(s);
    // where the indirect blocks are
    uint32_t bi = lookup(BIG, 2, "big.bin"), vi = lookup(BIG, 2, "ampr_zstd-000.pak");
    uint8_t di[256];
    MP_CHECK(bi && mpt_ffpkg_inode(BIG, bi, di) == 0);
    MP_CHECK_EQ_U64(DI_SIZE(di), BIG_N);
    MP_CHECK_EQ_U64(DI_IB(di, 0), DI_DB(di, 11) + 1);
    uint8_t *b = read_at(BIG, DI_IB(di, 0) * BS, 8);
    MP_CHECK_EQ_U64(rd64(b), DI_IB(di, 0) + 1);
    free(b);
    MP_CHECK(DI_IB(di, 1) != 0);
    b = read_at(BIG, DI_IB(di, 1) * BS, 8);
    MP_CHECK_EQ_U64(rd64(b), DI_IB(di, 1) + 1);
    free(b);
    MP_CHECK_EQ_U64(DI_IB(di, 2), 0);
    // its blocks: 8205 of data, 1 single, 1 double and the double's first single
    MP_CHECK_EQ_U64(DI_BLOCKS(di), (8205ull + 3) * 128);
    MP_CHECK(vi && mpt_ffpkg_inode(BIG, vi, di) == 0);
    MP_CHECK_EQ_U64(DI_SIZE(di), BIG_VOL);
    MP_CHECK(DI_IB(di, 0) != 0);
    MP_CHECK_EQ_U64(DI_IB(di, 1), 0);
}

MP_TEST(crosses_groups) {
    if (!ensure_big()) return;
    mp_ffpkg_layout l;
    mp_err e = {{0}};
    if (mp_ffpkg_check_layout(BIG, &l, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        return;
    }
    MP_CHECK(l.ncg >= 3);
    MP_CHECK_EQ_U64(file_size(BIG), l.fs_size * BS);
}

// ---- many files and folders, dates --------------------------------------------------------------------------

MP_TEST(big_folders) {
    enum { NR = 700, NM = 4000, NV = 300 };
    const size_t n = 2 + NR + NM + NV;
    mpt_xf_item *it = calloc(n, sizeof *it);
    mp_plan_file *pf = calloc(n, sizeof *pf);
    mp_manifest_entry *mv = calloc(n, sizeof *mv);
    char (*names)[24] = calloc(NR + NM, sizeof *names);
    uint8_t *eboot = mpt_xf_pattern(10000, 17, 9), one = 0x5A;
    if (!it || !pf || !mv || !names || !eboot) {
        MP_FAIL_("out of memory");
        return;
    }
    // the loose files in strcmp order, then the volumes
    size_t k = 0;
    it[k++] = (mpt_xf_item){"eboot.bin", MP_ROLE_LOOSE, eboot, 10000, MPT_XF_MTIME, 0};
    for (unsigned i = 0; i < NM; i++) {
        snprintf(names[NR + i], sizeof names[0], "many/f%04u.bin", i);
        it[k++] = (mpt_xf_item){names[NR + i], MP_ROLE_LOOSE, &one, 0, MPT_XF_MTIME_ONE, 0};
    }
    for (unsigned i = 0; i < NR; i++) {   // dated 0: they take gen_mtime
        snprintf(names[i], sizeof names[0], "r%04u.bin", i);
        it[k++] = (mpt_xf_item){names[i], MP_ROLE_LOOSE, &one, 0, 0, 0};
    }
    it[k++] = (mpt_xf_item){"sce_sys/param.json", MP_ROLE_LOOSE, (const uint8_t *)MPT_XF_PARAM,
                            sizeof MPT_XF_PARAM - 1, MPT_XF_MTIME, 0};
    size_t nloose = k;
    for (unsigned i = 0; i < NV; i++) it[k++] = (mpt_xf_item){NULL, MP_ROLE_VOLUME, &one, 1, 0, 0};
    mp_pack_manifest man;
    memset(&man, 0, sizeof man);
    for (size_t i = 0; i < nloose; i++) {
        mv[i].path = (char *)it[i].path;
        mv[i].size = it[i].size;
        mv[i].mtime = it[i].mtime;
        mpt_xf_sha(it[i].data, it[i].size, mv[i].sha);
    }
    man.v = mv;
    man.n = nloose;
    snprintf(man.title_id, sizeof man.title_id, "PPSA01234");
    man.level = 19;
    mp_pack_plan p;
    mpt_xf_plan(it, n, &man, MPT_XF_MTIME, pf, &p);
    const char *path = FD "/folders.ffpkg";
    mp_err e = {{0}};
    if (mpt_ff_image(path, NULL, it, n, &p, &man, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        goto done;
    }
    mp_ffpkg_layout l;
    MP_CHECK(mp_ffpkg_check_layout(path, &l, &e) == 0);
    MP_CHECK((uint64_t)l.ncg * l.ipg > n + 6);
    mp_source *s = NULL;
    if (mp_source_open(path, &s, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        goto done;
    }
    MP_CHECK_EQ_U64(mp_source_count(s), n + 1);
    for (size_t i = 0; i < n; i++) {
        char vn[32];
        const char *name = it[i].path;
        if (!name) {
            snprintf(vn, sizeof vn, "ampr_zstd-%03u.pak", (unsigned)(i - nloose));
            name = vn;
        }
        long j = mp_source_find(s, name);
        if (j < 0) {
            MP_FAIL_("%s is not in the image", name);
            continue;
        }
        const mp_entry *en = mp_source_entry(s, (size_t)j);
        size_t want = it[i].path ? it[i].size : 64 + it[i].size;
        int64_t mt = it[i].path && it[i].mtime ? it[i].mtime : MPT_XF_MTIME;
        if (en->size != want || en->mtime != mt) {
            MP_FAIL_("%s: %llu bytes dated %lld", name, (unsigned long long)en->size, (long long)en->mtime);
            continue;
        }
        uint8_t buf[10000];
        if (mp_source_read(s, (size_t)j, 0, buf, want, &e) != 0) {
            MP_FAIL_("%s: %s", name, e.msg);
        } else if (it[i].path ? memcmp(buf, it[i].data, want) != 0 : buf[64] != one) {
            MP_FAIL_("%s does not read back as written", name);
        }
    }
    mp_source_close(s);
    uint32_t many = lookup(path, 2, "many");
    uint8_t di[256];
    MP_CHECK(many && mpt_ffpkg_inode(path, many, di) == 0);
    MP_CHECK(DI_SIZE(di) % 512 == 0 && DI_SIZE(di) > 65536);
done:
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
    // gen_mtime 0: the file dated 0 keeps its 0 (big_folders checks that a 0 takes gen_mtime when there is one)
    mpt_xf_plan(it, k, &man, 0, pf, &p);
    const char *path = FD "/dates.ffpkg";
    mp_err e = {{0}};
    if (mpt_ff_image(path, NULL, it, k, &p, &man, &e) != 0) {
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
    if (mp_pack_out_ffpkg(path, NULL, &out, e) != 0) return -2;
    int rc = out.plan(out.ctx, &p, e);
    *code = mp_pack_out_ffpkg_code(&out);
    out.destroy(out.ctx);
    return rc;
}

MP_TEST(refusals) {
    const char *path = FD "/refused.ffpkg";
    const char *code = NULL;
    mp_err e = {{0}};
    {   // names an image cannot hold, all at once
        char n256[257];
        memset(n256, 'n', 256);
        n256[256] = 0;
        const char *const v[] = {"a\\b.bin", n256, "x/\t.bin", ".snap/x.bin", "bad\xC3.bin", "eboot.bin",
                                 "sce_sys/param.json"};
        MP_CHECK(try_plan(path, v, 7, &code, &e) == -1);
        MP_CHECK_STR(code, "bad_names");
        MP_CHECK(strncmp(e.msg, "5 names a UFS2 image cannot hold", 32) == 0);
        MP_CHECK_CONTAINS(e.msg, "a\\b.bin");
        MP_CHECK_EQ_U64(mp_path_kind(path), 0);
        const char *const w[] = {"z\n.bin", "eboot.bin", "sce_sys/param.json"};   // LF, which a Linux folder holds
        e.msg[0] = 0;
        MP_CHECK(try_plan(path, w, 3, &code, &e) == -1);
        MP_CHECK_STR(code, "bad_names");
        MP_CHECK(strncmp(e.msg, "1 name a UFS2 image cannot hold", 31) == 0);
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
        MP_CHECK(mp_pack_out_ffpkg(path, NULL, &out, &e) == 0);
        MP_CHECK(out.plan(out.ctx, &p, &e) == 0);
        MP_CHECK_EQ_U64(mp_path_kind(path), 1);
        MP_CHECK(out.file_begin(out.ctx, "eboot.bin", MP_ROLE_LOOSE, 11, MPT_XF_MTIME, &e) == -1);
        MP_CHECK_CONTAINS(e.msg, "larger than planned");
        MP_CHECK(mp_pack_out_ffpkg_code(&out) == NULL);
        out.destroy(out.ctx);
        MP_CHECK_EQ_U64(mp_path_kind(path), 0);
    }
    {   // more volumes than planned
        small_plan(game, 2, 2, 1000, pf, &p);
        e.msg[0] = 0;
        MP_CHECK(mp_pack_out_ffpkg(path, NULL, &out, &e) == 0);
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
        MP_CHECK(mp_pack_out_ffpkg(path, NULL, &out, &e) == 0);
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
        MP_CHECK(mp_pack_out_ffpkg(path, NULL, &out, &e) == -1);
        MP_CHECK_CONTAINS(e.msg, path);
        mpt_clear(path);
    }
}

// ---- the layout check -----------------------------------------------------------------------------------------

// The layout check on the image at path after its bytes at off are XORed with 0xFF (then put back): its error.
static void damaged(const char *path, uint64_t off, size_t n, const char *want) {
    uint8_t *orig = read_at(path, off, n), *bad = malloc(n);
    if (!orig || !bad) {
        MP_FAIL_("out of memory");
        free(orig);
        free(bad);
        return;
    }
    for (size_t i = 0; i < n; i++) bad[i] = (uint8_t)(orig[i] ^ 0xFF);
    write_at(path, off, bad, n);
    mp_ffpkg_layout l;
    mp_err e = {{0}};
    MP_CHECK(mp_ffpkg_check_layout(path, &l, &e) == -1);
    MP_CHECK_CONTAINS(e.msg, want);
    write_at(path, off, orig, n);
    free(orig);
    free(bad);
}

MP_TEST(layout_refuses_damage) {
    if (!ensure_tiny()) return;
    const char *copy = FD "/damaged.ffpkg";
    mpt_clear(copy);
    mpt_copy_file(TINY, copy);
    damaged(copy, 3 * BS + 4, 1, "cylinder group 0");   // cg 0's magic
    {   // fs_cstotal.cs_nbfree + 1
        uint8_t *b = read_at(copy, 65536 + 1016, 8);
        uint64_t v = rd64(b) + 1;
        for (int i = 0; i < 8; i++) b[i] = (uint8_t)(v >> (8 * i));
        write_at(copy, 65536 + 1016, b, 8);
        mp_ffpkg_layout l;
        mp_err e = {{0}};
        MP_CHECK(mp_ffpkg_check_layout(copy, &l, &e) == -1);
        MP_CHECK_CONTAINS(e.msg, "summary");
        free(b);
    }
    mpt_clear(copy);
    // a byte of the superblock copy in cg 1, on the image with several groups (put back afterwards)
    if (!ensure_big()) return;
    mp_ffpkg_layout l;
    mp_err e = {{0}};
    if (mp_ffpkg_check_layout(BIG, &l, &e) != 0 || l.ncg < 2) {
        MP_FAIL_("the big image has no cylinder group 1: %s", e.msg);
        return;
    }
    damaged(BIG, ((uint64_t)l.fpg + 2) * BS + 680, 1, "backup superblock 1");
    MP_CHECK(mp_ffpkg_check_layout(BIG, &l, &e) == 0);
}

MP_TEST(image_name_rule) {
    char g[65], ok63[1024], bad64[128];
    memset(g, 'g', 64);
    g[64] = 0;
    snprintf(bad64, sizeof bad64, "%s.ffpkg", g);
    g[63] = 0;
    snprintf(ok63, sizeof ok63, "%s/%s.ffpkg", FD, g);
    MP_CHECK(mp_ffpkg_image_name_ok(ok63) == 1);
    MP_CHECK(mp_ffpkg_image_name_ok("a.FFPKG") == 1);
    MP_CHECK(mp_ffpkg_image_name_ok("a.ffpkg.maxpack-tmp") == 1);
    MP_CHECK(mp_ffpkg_image_name_ok(bad64) == 0);
    MP_CHECK(mp_ffpkg_image_name_ok(".ffpkg") == 0);
    MP_CHECK(mp_ffpkg_image_name_ok("a.exfat") == 0);
    MP_CHECK(mp_ffpkg_image_name_ok("dir/") == 0);
}

int main(void) {
    MP_RUN(tiny_layout);
    MP_RUN(tiny_raw_bytes);
    MP_RUN(tiny_reads_back);
    MP_RUN(deterministic);
    MP_RUN(indirect_blocks);
    MP_RUN(crosses_groups);
    MP_RUN(big_folders);
    MP_RUN(dates);
    MP_RUN(refusals);
    MP_RUN(layout_refuses_damage);
    MP_RUN(image_name_rule);
    MP_TEST_MAIN_END();
}
