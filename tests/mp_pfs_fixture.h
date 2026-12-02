// SPDX-License-Identifier: GPL-3.0-or-later
// .ffpfs and .ffpfsc image tests: the tiny tree of mp_exfat_fixture.h written through mp_pack_out_ffpfs (and its
// loose files through mp_pack_out_ffpfsc), reading an inode of an image by the format's arithmetic, and a game
// packed into an image by mp_pack_run.
#ifndef MP_PFS_FIXTURE_H
#define MP_PFS_FIXTURE_H

#include <stdint.h>

#include "mp_exfat_fixture.h"
#include "mp_ffpfs.h"
#include "mp_image.h"
#include "mp_pfs_fmt.h"
#include "mp_platform.h"

// Writes the tiny tree to the image at path (removed first) through mp_pack_out_ffpfs. 0, or -1 with the
// reason on stderr.
static inline int mpt_ffpfs_tiny(const char *path, const mp_ffpfs_opts *o, uint64_t zidx_max) {
    return mpt_image_tiny(mp_pack_out_ffpfs, "mpt_ffpfs_tiny", path, o, zidx_max);
}

// The 0xA8 bytes of inode ino of the PFS image img: 390 to a 64 KiB block, from block 1. 0, or -1 when it cannot
// be read.
static inline int mpt_pfs_inode(const char *img, uint32_t ino, uint8_t out[0xA8]) {
    mp_file *f = NULL;
    size_t got = 0;
    if (mp_file_open_read(img, &f, NULL) != 0) return -1;
    uint64_t at = (1 + (uint64_t)(ino / 390)) * 65536 + (uint64_t)(ino % 390) * 0xA8;
    int rc = mp_file_pread(f, out, 0xA8, at, &got, NULL) == 0 && got == 0xA8 ? 0 : -1;
    mp_file_close(f);
    return rc;
}

// Packs src with o into the image dst (removed first, only inside MP_TEST_TMP) by mp_pack_run.
static inline mpt_xpack mpt_pack_ffpfs_with(const char *src, const char *dst, const mp_pack_opts *o) {
    return mpt_pack_image_with(mp_pack_out_ffpfs, mp_pack_out_ffpfs_code, src, dst, o);
}

// Packs src into the image dst as mpt_pack_exfat does (4 threads, the default level), with the runtime (or
// NULL), volumes of at most volume_limit bytes and the DLC dlc[0..ndlc).
static inline mpt_xpack mpt_pack_ffpfs(const char *src, const char *dst, const char *runtime, uint64_t volume_limit,
                                       const char *const *dlc, size_t ndlc) {
    return mpt_pack_image(mp_pack_out_ffpfs, mp_pack_out_ffpfs_code, src, dst, runtime, volume_limit, dlc, ndlc);
}

// ---- .ffpfsc ----------------------------------------------------------------------------------------------------

static inline int mpt_ffpfsc_man_cmp(const void *a, const void *b) {
    return strcmp(((const mp_manifest_entry *)a)->path, ((const mp_manifest_entry *)b)->path);
}

// Writes the loose files it[0..n) (in mp_pfs_path_cmp order of path, as the output takes them) to the .ffpfsc at
// path (removed first, only inside MP_TEST_TMP) through mp_pack_out_ffpfsc, gen_mtime MPT_XF_MTIME, with a
// manifest of them all loose and title_id (NULL: none). 0, or -1 with e set.
static inline int mpt_ffpfsc_items(const char *path, const mp_ffpfsc_opts *o, const mpt_xf_item *it, size_t n,
                                   const char *title_id, mp_err *e) {
    mp_manifest_entry *mv = calloc(n ? n : 1, sizeof *mv);
    mp_plan_file *pf = calloc(n ? n : 1, sizeof *pf);
    int rc = -1;
    if (!mv || !pf) {
        mp_err_set(e, "out of memory");
        goto done;
    }
    for (size_t i = 0; i < n; i++) {
        mv[i].path = (char *)it[i].path;
        mv[i].size = it[i].size;
        mv[i].mtime = it[i].mtime;
        mpt_xf_sha(it[i].data, it[i].size, mv[i].sha);
    }
    if (n > 1) qsort(mv, n, sizeof *mv, mpt_ffpfsc_man_cmp);
    mp_pack_manifest man;
    memset(&man, 0, sizeof man);
    man.v = mv;
    man.n = n;
    if (title_id) snprintf(man.title_id, sizeof man.title_id, "%s", title_id);
    mp_pack_plan p;
    mpt_xf_plan(it, n, &man, MPT_XF_MTIME, pf, &p);
    mpt_clear(path);
    mpt_parent_dirs(path);
    mp_pack_out out;
    if (mp_pack_out_ffpfsc(path, o, &out, e) != 0) goto done;
    rc = out.plan(out.ctx, &p, e) == 0 && mpt_xf_write(&out, it, n, &man, e) == 0 ? 0 : -1;
    out.destroy(out.ctx);
done:
    free(mv);
    free(pf);
    return rc;
}

// Writes the tiny tree's loose files only (no indexes, no volumes; the first 7 items, in mp_pfs_path_cmp order) to
// the .ffpfsc at path (removed first) through mp_pack_out_ffpfsc, its title PPSA01234. 0, or -1 with the reason on
// stderr.
static inline int mpt_ffpfsc_tiny(const char *path, const mp_ffpfsc_opts *o) {
    mpt_tiny t;
    mp_err e = {{0}};
    int rc = -1;
    if (mpt_tiny_build(&t, 0) != 0) {
        mp_err_set(&e, "out of memory");
    } else {
        size_t n = 0;
        while (n < t.n && t.it[n].role == MP_ROLE_LOOSE) n++;
        rc = mpt_ffpfsc_items(path, o, t.it, n, "PPSA01234", &e);
    }
    if (rc != 0) fprintf(stderr, "mpt_ffpfsc_tiny %s: %s\n", path, e.msg);
    mpt_tiny_free(&t);
    return rc;
}

// The 0xA8 bytes of inode ino of the inner image of the .ffpfsc at path (l its layout), read through its PFSC
// stream (from the outer block 6). 0, or -1 with e set.
static inline int mpt_ffpfsc_inner_inode(const char *path, const mp_ffpfsc_layout *l, uint32_t ino,
                                         uint8_t di[0xA8], mp_err *e) {
    mp_image *img = NULL, *in = NULL;
    size_t got = 0;
    int rc = -1;
    if (mp_image_open_file(path, &img, e) == 0 &&
        mp_image_pfsc(img, 6 * 65536ull, l->stored, l->nblocks * 65536ull, "inner", &in, e) == 0)
        rc = mp_image_pread(in, di, 0xA8, (1 + (uint64_t)(ino / 390)) * 65536 + (uint64_t)(ino % 390) * 0xA8, &got,
                            e) == 0 && got == 0xA8
                 ? 0
                 : -1;
    mp_image_close(in);
    return rc;
}

// The inode the tree of paths[0..n) plus maxpack.sums gives to paths[k] (k == n: maxpack.sums), and in *blk (or
// NULL) the metadata block that holds that inode. 0 with e set when the tree cannot be made.
static inline uint32_t mpt_pfs_tree_ino(const char *const *paths, size_t n, size_t k, uint64_t *blk, mp_err *e) {
    const char **v = malloc((n + 1) * sizeof *v);
    mp_pfs_tree *t = NULL;
    uint32_t ino = 0;
    if (!v) {
        mp_err_set(e, "out of memory");
        return 0;
    }
    memcpy(v, paths, n * sizeof *v);
    v[n] = "maxpack.sums";
    if (mp_pfs_tree_new(v, n + 1, &t, e) == 0) {
        ino = mp_pfs_tree_ino(t, k);
        if (blk) *blk = mp_pfs_meta_inode_block(t, ino);
    }
    mp_pfs_tree_free(t);
    free(v);
    return ino;
}

#endif
