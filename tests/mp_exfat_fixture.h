// SPDX-License-Identifier: GPL-3.0-or-later
// exFAT image tests: the tiny tree, written through mp_pack_out_exfat in mp_pack_run's order, the small
// helpers the other cases write their own streams with, and a game packed into an image by mp_pack_run.
#ifndef MP_EXFAT_FIXTURE_H
#define MP_EXFAT_FIXTURE_H

#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_exfat.h"
#include "mp_exfat_fmt.h"
#include "mp_fixture.h"
#include "mp_hash.h"
#include "mp_idx3.h"
#include "mp_source.h"
#include "mp_sums.h"
#include "mp_zpk.h"

#define MPT_XF_MTIME 1714979290       // the tiny tree's gen_mtime and the date of all its files but one
#define MPT_XF_MTIME_ONE 1714979291   // data/one.bin's
#define MPT_XF_PARAM "{\"titleId\":\"PPSA01234\",\"contentVersion\":\"01.000.000\",\"titleName\":\"Copper Vale\"}"

// One piece of a stream, in the order it is written: a file (its path, role, bytes and date) or, with role
// MP_ROLE_VOLUME, the next volume (path NULL; data is what follows its 64-byte header). size_max is the
// plan's for a file (0: its size).
typedef struct {
    const char *path;
    int role;
    const uint8_t *data;
    size_t size;
    int64_t mtime;
    uint64_t size_max;
} mpt_xf_item;

static inline void mpt_xf_sha(const void *p, size_t n, uint8_t out[32]) {
    mp_sha256 s;
    mp_sha256_init(&s);
    mp_sha256_update(&s, p, n);
    mp_sha256_final(&s, out);
}

// n bytes where byte i is (i * mul + add) & 0xFF (malloc'd, at least 1 byte).
static inline uint8_t *mpt_xf_pattern(size_t n, unsigned mul, unsigned add) {
    uint8_t *b = malloc(n ? n : 1);
    for (size_t i = 0; b && i < n; i++) b[i] = (uint8_t)((i * mul + add) & 0xFF);
    return b;
}

// The plan of items: every file but the originals; volumes_max and volume_bytes_max are those of the
// volumes (headers included). files has room for n.
static inline void mpt_xf_plan(const mpt_xf_item *it, size_t n, const mp_pack_manifest *man, int64_t gen_mtime,
                               mp_plan_file *files, mp_pack_plan *p) {
    memset(p, 0, sizeof *p);
    size_t k = 0;
    for (size_t i = 0; i < n; i++) {
        if (it[i].role == MP_ROLE_VOLUME) {
            p->volumes_max++;
            p->volume_bytes_max += MP_ZPK_VOL_HEADER + it[i].size;
        } else if (it[i].role != MP_ROLE_ORIGINAL) {
            files[k].path = it[i].path;
            files[k].role = it[i].role;
            files[k].size_max = it[i].size_max ? it[i].size_max : it[i].size;
            files[k].mtime = it[i].mtime;
            k++;
        }
    }
    p->files = files;
    p->nfiles = k;
    p->noriginals = man ? man->n : 0;
    for (size_t i = 0; man && i < man->n; i++) p->original_path_bytes += strlen(man->v[i].path);
    p->gen_mtime = gen_mtime;
}

// The 64-byte header volume k of a stream gets (of nvol, with the manifest's archive_id).
static inline void mpt_xf_header(uint32_t k, uint32_t nvol, const mp_pack_manifest *man, size_t payload,
                                 uint8_t h[64]) {
    mp_zpk_volume_header(k, nvol, man->archive_id, MP_ZPK_VOL_HEADER + payload, h);
}

// Writes the items through out in their order, the volume headers after the last volume (as mp_zpk_write
// does), then finishes with man.
static inline int mpt_xf_write(mp_pack_out *out, const mpt_xf_item *it, size_t n, const mp_pack_manifest *man,
                               mp_err *e) {
    uint32_t nvol = 0, v = 0;
    for (size_t i = 0; i < n; i++) nvol += it[i].role == MP_ROLE_VOLUME;
    for (size_t i = 0; i < n; i++) {
        const mpt_xf_item *t = &it[i];
        if (t->role != MP_ROLE_VOLUME) {
            if (mp_pack_put_buffer(out, t->path, t->role, t->data, t->size, t->mtime, e) != 0) return -1;
            continue;
        }
        if (v == 0 && out->packs_begin && out->packs_begin(out->ctx, e) != 0) return -1;
        if (out->zpk.vol_begin(out->zpk.ctx, v, e) != 0) return -1;
        if (t->size && out->zpk.vol_write(out->zpk.ctx, t->data, t->size, e) != 0) return -1;
        if (out->zpk.vol_end(out->zpk.ctx, v, e) != 0) return -1;
        if (++v < nvol) continue;
        uint32_t k = 0;
        for (size_t j = 0; j < n; j++) {
            if (it[j].role != MP_ROLE_VOLUME) continue;
            uint8_t h[64];
            mpt_xf_header(k, nvol, man, it[j].size, h);
            if (out->zpk.vol_header(out->zpk.ctx, k++, h, e) != 0) return -1;
        }
    }
    return out->finish(out->ctx, man, e);
}

// A packing output into the image at path, as mp_pack_out_exfat, mp_pack_out_ffpkg and mp_pack_out_ffpfs make one
// (their options are all mp_exfat_opts), and the code it stopped with.
typedef int (*mpt_out_open)(const char *path, const mp_exfat_opts *o, mp_pack_out *out, mp_err *e);
typedef const char *(*mpt_out_code)(const mp_pack_out *out);

// The image at path made by mk (removed first, only inside MP_TEST_TMP): plan p, the items, finish with man.
static inline int mpt_image_write(mpt_out_open mk, const char *path, const mp_exfat_opts *o, const mpt_xf_item *it,
                                  size_t n, const mp_pack_plan *p, const mp_pack_manifest *man, mp_err *e) {
    mpt_clear(path);
    mpt_parent_dirs(path);
    mp_pack_out out;
    if (mk(path, o, &out, e) != 0) return -1;
    int rc = out.plan(out.ctx, p, e) == 0 && mpt_xf_write(&out, it, n, man, e) == 0 ? 0 : -1;
    out.destroy(out.ctx);
    return rc;
}

// The image at path (removed first, only inside MP_TEST_TMP): plan p, the items, finish with man.
static inline int mpt_xf_image(const char *path, const mp_exfat_opts *o, const mpt_xf_item *it, size_t n,
                               const mp_pack_plan *p, const mp_pack_manifest *man, mp_err *e) {
    return mpt_image_write(mp_pack_out_exfat, path, o, it, n, p, man, e);
}

// ---- the tiny tree ----------------------------------------------------------------------------------

#define MPT_TINY_ITEMS 12
#define MPT_TINY_ORIGINALS 9

// The tiny tree's stream in mp_pack_run's order: the loose files in strcmp order, two volumes,
// ampr_emu.index, the original ampr_emu.index it replaces (dropped by the image) and ampr_zstd.index;
// and the manifest finish gets.
typedef struct {
    mpt_xf_item it[MPT_TINY_ITEMS];
    size_t n;
    mp_manifest_entry mv[MPT_TINY_ORIGINALS];
    mp_pack_manifest man;
    uint8_t *buf[MPT_TINY_ITEMS + 2];
} mpt_tiny;

static inline void mpt_tiny_free(mpt_tiny *t) {
    for (size_t i = 0; i < MPT_TINY_ITEMS + 2; i++) free(t->buf[i]);
    memset(t, 0, sizeof *t);
}

// zidx_max: the plan's size_max of ampr_zstd.index (0: its size, 300).
static inline int mpt_tiny_build(mpt_tiny *t, uint64_t zidx_max) {
    memset(t, 0, sizeof *t);
    static const struct {
        const char *path;
        int role;
        size_t size;
        unsigned mul, add;
    } pat[MPT_TINY_ITEMS] = {
        {"data/exact.bin", MP_ROLE_LOOSE, 65536, 0, 0xAB},
        {"data/one.bin", MP_ROLE_LOOSE, 1, 0, 'x'},
        {"data/three.bin", MP_ROLE_LOOSE, 196613, 7, 3},
        {"deep/a/b/c/d.bin", MP_ROLE_LOOSE, 4096, 13, 1},
        {"eboot.bin", MP_ROLE_LOOSE, 10000, 17, 9},
        {"empty.txt", MP_ROLE_LOOSE, 0, 0, 0},
        {"sce_sys/param.json", MP_ROLE_LOOSE, sizeof MPT_XF_PARAM - 1, 0, 0},
        {NULL, MP_ROLE_VOLUME, 100, 31, 5},
        {NULL, MP_ROLE_VOLUME, 70000, 31, 22},
        {"ampr_emu.index", MP_ROLE_IDX3, 200, 3, 1},
        {"ampr_emu.index", MP_ROLE_ORIGINAL, 50, 11, 7},
        {"ampr_zstd.index", MP_ROLE_ZPK_INDEX, 300, 5, 2},
    };
    for (size_t i = 0; i < MPT_TINY_ITEMS; i++) {
        mpt_xf_item *it = &t->it[i];
        it->path = pat[i].path;
        it->role = pat[i].role;
        it->size = pat[i].size;
        it->mtime = i == 1 ? MPT_XF_MTIME_ONE : MPT_XF_MTIME;
        t->buf[i] = mpt_xf_pattern(pat[i].size, pat[i].mul, pat[i].add);
        if (!t->buf[i]) return -1;
        if (i == 6) memcpy(t->buf[i], MPT_XF_PARAM, pat[i].size);
        it->data = t->buf[i];
        if (it->role == MP_ROLE_ZPK_INDEX) it->size_max = zidx_max;
    }
    t->n = MPT_TINY_ITEMS;
    // the packed original's bytes, only for its SHA-256
    uint8_t *packed = mpt_xf_pattern(1000, 19, 4);
    if (!packed) return -1;
    t->buf[MPT_TINY_ITEMS] = packed;
    // the manifest, in path order: the replaced ampr_emu.index, the loose files and data/packed.bin
    size_t k = 0;
    t->mv[k].path = (char *)"ampr_emu.index";
    t->mv[k].size = t->it[10].size;
    t->mv[k].mtime = MPT_XF_MTIME;
    t->mv[k].flags = MP_MANIFEST_REPLACED;
    mpt_xf_sha(t->it[10].data, t->it[10].size, t->mv[k].sha);
    k++;
    for (size_t i = 0; i < 7; i++) {
        t->mv[k].path = (char *)t->it[i].path;
        t->mv[k].size = t->it[i].size;
        t->mv[k].mtime = t->it[i].mtime;
        mpt_xf_sha(t->it[i].data, t->it[i].size, t->mv[k].sha);
        k++;
    }
    t->mv[k].path = (char *)"data/packed.bin";
    t->mv[k].size = 1000;
    t->mv[k].mtime = MPT_XF_MTIME;
    t->mv[k].flags = MP_MANIFEST_PACKED;
    mpt_xf_sha(packed, 1000, t->mv[k].sha);
    k++;
    for (size_t i = 1; i < k; i++)
        for (size_t j = i; j > 0 && strcmp(t->mv[j - 1].path, t->mv[j].path) > 0; j--) {
            mp_manifest_entry s = t->mv[j];
            t->mv[j] = t->mv[j - 1];
            t->mv[j - 1] = s;
        }
    t->man.v = t->mv;
    t->man.n = k;
    snprintf(t->man.title_id, sizeof t->man.title_id, "PPSA01234");
    snprintf(t->man.content_version, sizeof t->man.content_version, "01.000.000");
    snprintf(t->man.title_name, sizeof t->man.title_name, "Copper Vale");
    t->man.level = 19;
    for (int i = 0; i < 16; i++) t->man.archive_id[i] = (uint8_t)i;
    return 0;
}

// The bytes the tiny image holds at path (a volume with its header), malloc'd; NULL for another path.
static inline uint8_t *mpt_tiny_bytes(const mpt_tiny *t, const char *path, size_t *n) {
    uint32_t v = 0;
    for (size_t i = 0; i < t->n; i++) {
        const mpt_xf_item *it = &t->it[i];
        if (it->role == MP_ROLE_ORIGINAL) continue;
        char name[32];
        if (it->role == MP_ROLE_VOLUME) snprintf(name, sizeof name, "ampr_zstd-%03u.pak", v);
        const char *p = it->role == MP_ROLE_VOLUME ? name : it->path;
        if (strcmp(p, path) != 0) {
            v += it->role == MP_ROLE_VOLUME;
            continue;
        }
        size_t head = it->role == MP_ROLE_VOLUME ? MP_ZPK_VOL_HEADER : 0;
        uint8_t *b = malloc(head + it->size + 1);
        if (!b) return NULL;
        if (head) mpt_xf_header(v, 2, &t->man, it->size, b);
        if (it->size) memcpy(b + head, it->data, it->size);
        *n = head + it->size;
        return b;
    }
    return NULL;
}

// Writes the tiny tree to the image at path (removed first) through the output mk makes. 0, or -1 with the
// reason on stderr (after what).
static inline int mpt_image_tiny(mpt_out_open mk, const char *what, const char *path, const mp_exfat_opts *o,
                                 uint64_t zidx_max) {
    mpt_tiny t;
    mp_err e = {{0}};
    if (mpt_tiny_build(&t, zidx_max) != 0) {
        mpt_tiny_free(&t);
        fprintf(stderr, "%s: out of memory\n", what);
        return -1;
    }
    mp_plan_file pf[MPT_TINY_ITEMS];
    mp_pack_plan p;
    mpt_xf_plan(t.it, t.n, &t.man, MPT_XF_MTIME, pf, &p);
    int rc = mpt_image_write(mk, path, o, t.it, t.n, &p, &t.man, &e);
    if (rc != 0) fprintf(stderr, "%s %s: %s\n", what, path, e.msg);
    mpt_tiny_free(&t);
    return rc;
}

// Writes the tiny tree to the image at path (removed first) through mp_pack_out_exfat. 0, or -1 with the
// reason on stderr.
static inline int mpt_exfat_tiny(const char *path, const mp_exfat_opts *o, uint64_t zidx_max) {
    return mpt_image_tiny(mp_pack_out_exfat, "mpt_exfat_tiny", path, o, zidx_max);
}

// ---- a game packed into an image ----------------------------------------------------------------------

// What packing into an image gave: mp_pack_run's return (-2: the output could not be made), its result and
// error, and the output's code (mp_pack_out_exfat_code).
typedef struct {
    int rc;
    mp_pack_result r;
    mp_err e;
    const char *code;
} mpt_xpack;

// Packs src with o into the image dst (removed first, only inside MP_TEST_TMP) by mp_pack_run, through the output
// mk makes.
static inline mpt_xpack mpt_pack_image_with(mpt_out_open mk, mpt_out_code code, const char *src, const char *dst,
                                            const mp_pack_opts *o) {
    mpt_xpack k;
    memset(&k, 0, sizeof k);
    mpt_clear(dst);
    mpt_parent_dirs(dst);
    mp_pack_out out;
    if (mk(dst, NULL, &out, &k.e) != 0) {
        k.rc = -2;
        return k;
    }
    k.rc = mp_pack_run(src, &out, o, &k.r, &k.e);
    k.code = code(&out);
    out.destroy(out.ctx);
    return k;
}

// Packs src (folder, image or package) into the image dst as mpt_pack does into a folder (4 threads, the default
// level), with the runtime (or NULL), volumes of at most volume_limit bytes and the DLC dlc[0..ndlc), through the
// output mk makes.
static inline mpt_xpack mpt_pack_image(mpt_out_open mk, mpt_out_code code, const char *src, const char *dst,
                                       const char *runtime, uint64_t volume_limit, const char *const *dlc,
                                       size_t ndlc) {
    mp_pack_opts o;
    mp_pack_opts_default(&o);
    o.threads = 4;
    o.progress = 0;
    o.runtime = runtime;
    o.volume_limit = volume_limit;
    o.dlc = dlc;
    o.ndlc = ndlc;
    return mpt_pack_image_with(mk, code, src, dst, &o);
}

// Packs src with o into the image dst (removed first, only inside MP_TEST_TMP) by mp_pack_run.
static inline mpt_xpack mpt_pack_exfat_with(const char *src, const char *dst, const mp_pack_opts *o) {
    return mpt_pack_image_with(mp_pack_out_exfat, mp_pack_out_exfat_code, src, dst, o);
}

// Packs src into the image dst through mp_pack_out_exfat, as mpt_pack_image does.
static inline mpt_xpack mpt_pack_exfat(const char *src, const char *dst, const char *runtime, uint64_t volume_limit,
                                       const char *const *dlc, size_t ndlc) {
    return mpt_pack_image(mp_pack_out_exfat, mp_pack_out_exfat_code, src, dst, runtime, volume_limit, dlc, ndlc);
}

// The bytes of the file path of s (malloc'd, at least 1 byte), or NULL.
static inline uint8_t *mpt_source_whole(mp_source *s, const char *path, size_t *n) {
    long i = mp_source_find(s, path);
    *n = 0;
    if (i < 0) return NULL;
    size_t len = (size_t)mp_source_entry(s, (size_t)i)->size;
    uint8_t *b = malloc(len + 1);
    if (!b || mp_source_read(s, (size_t)i, 0, b, len, NULL) != 0) {
        free(b);
        return NULL;
    }
    *n = len;
    return b;
}

// The SHA-256 of bytes [from, end) of file i of s. 0, or -1 when it cannot be read.
static inline int mpt_source_sha(mp_source *s, size_t i, uint64_t from, uint8_t out[32]) {
    uint64_t size = mp_source_entry(s, i)->size;
    uint8_t *b = malloc(4u << 20);
    mp_sha256 h;
    mp_sha256_init(&h);
    for (uint64_t off = from; b && off < size; off += 4u << 20) {
        size_t k = size - off < (4u << 20) ? (size_t)(size - off) : (4u << 20);
        if (mp_source_read(s, i, off, b, k, NULL) != 0) {
            free(b);
            return -1;
        }
        mp_sha256_update(&h, b, k);
    }
    mp_sha256_final(&h, out);
    int rc = b ? 0 : -1;
    free(b);
    return rc;
}

// The files an image's ampr_emu.index leaves out: itself, maxpack.sums and the packs.
static inline int mpt_not_in_idx3(const char *path) {
    return !strcmp(path, "ampr_emu.index") || !strcmp(path, MP_EXFAT_SUMS) || !strcmp(path, "ampr_zstd.index") ||
           mp_glob_match("ampr_zstd-*.pak", path);
}

// 1 when the image's ampr_emu.index lists exactly every file of the image but ampr_emu.index, maxpack.sums,
// ampr_zstd.index and the volumes, with their sizes, and every packed original of its maxpack.sums, with its
// size, and never maxpack.sums; else 0, with each difference said.
static inline int mpt_idx3_matches_image(const char *img) {
    mp_err e = {{0}};
    mp_source *s = NULL;
    if (mp_source_open(img, &s, &e) != 0) {
        MP_FAIL_("%s: %s", img, e.msg);
        return 0;
    }
    size_t n = 0, nrows = 0, want = 0;
    uint8_t *d = mpt_source_whole(s, "ampr_emu.index", &n);
    mp_idx3_entry *rows = NULL;
    mp_sums sums;
    memset(&sums, 0, sizeof sums);
    int ok = d && mp_idx3_parse(d, n, &rows, &nrows, &e) == 0 && mp_sums_read(s, &sums, &e) == 0;
    if (!ok) MP_FAIL_("%s: its ampr_emu.index or its maxpack.sums cannot be read: %s", img, e.msg);
    for (size_t i = 0; ok && i < mp_source_count(s); i++) {
        const mp_entry *en = mp_source_entry(s, i);
        if (mpt_not_in_idx3(en->path)) continue;
        want++;
        long r = mp_idx3_find(rows, nrows, en->path);
        if (r < 0 || rows[r].size != en->size) {
            MP_FAIL_("%s: the file %s is not in its ampr_emu.index with its size", img, en->path);
            ok = 0;
        }
    }
    for (size_t i = 0; ok && i < sums.man.n; i++) {
        const mp_manifest_entry *m = &sums.man.v[i];
        if (!(m->flags & MP_MANIFEST_PACKED)) continue;
        want++;
        long r = mp_idx3_find(rows, nrows, m->path);
        if (r < 0 || rows[r].size != m->size) {
            MP_FAIL_("%s: the packed %s is not in its ampr_emu.index with its size", img, m->path);
            ok = 0;
        }
    }
    if (ok && mp_idx3_find(rows, nrows, MP_EXFAT_SUMS) >= 0) {
        MP_FAIL_("%s: its ampr_emu.index lists maxpack.sums", img);
        ok = 0;
    }
    if (ok && want != nrows) {
        MP_FAIL_("%s: its ampr_emu.index lists %zu files, not %zu", img, nrows, want);
        ok = 0;
    }
    mp_sums_free(&sums);
    mp_idx3_entries_free(rows, nrows);
    free(d);
    mp_source_close(s);
    return ok;
}

#endif
