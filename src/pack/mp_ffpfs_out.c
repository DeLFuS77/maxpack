// SPDX-License-Identifier: GPL-3.0-or-later
// The .ffpfs image output (docs/pfs-image.md): an unsigned PFS image in MkPFS's raw layout (PSBrew/MkPFS, GPL-3.0;
// no code taken), written in one pass. plan builds the PFS tree of the largest path set the plan allows (every
// file, every volume, maxpack.sums) and keeps its metadata blocks M_max at the front: a subset's metadata is never
// larger. Each file then streams forward from the next free block, contiguous and hashed on the way (a volume from
// byte 64); the gap to the next block is made by cutting the file longer, never by writing zeros, and an empty file
// takes one block. finish adds maxpack.sums last, builds the tree of the paths written, lays its metadata from block
// 0 (the reserved blocks it does not use stay zero), cuts the file to the end of maxpack.sums and reads it back.
// MaxPack for the console builds this file too: no global state and no OS call outside mp_platform.h.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_ffpfs.h"
#include "mp_hash.h"
#include "mp_maximg.h"
#include "mp_pfs_fmt.h"
#include "mp_platform.h"
#include "mp_sums.h"
#include "mp_zpk.h"

#define BS ((uint64_t)MP_PFS_BSIZE)
#define BLOCKS_MAX 0x80000000ull   // block numbers are signed 32-bit in an inode

enum { CUR_NONE, CUR_FILE, CUR_SKIP, CUR_VOLUME };

typedef struct {
    char *path;
    int role;
    uint64_t size_max;
    int written;
    uint64_t db0, size;
    int64_t mtime;
    uint8_t sha[32];
} ffile;

typedef struct {
    char name[24];
    uint64_t db0, size;   // size with its header
    uint8_t sha[32];      // of bytes [64, end)
} fvol;

typedef struct {
    char *path;
    mp_ffpfs_opts opts;   // for the read-back
    const char *code;
    mp_wfile *f;
    int planned, created, finished;
    ffile *files;         // sorted by strcmp of path
    size_t nfiles;
    fvol *vols;
    uint32_t volumes_max, nvol;
    uint64_t volume_bytes_max, volume_bytes;
    uint64_t sums_max;
    uint64_t meta_max;    // the metadata blocks of the largest tree
    int64_t gen_mtime;
    uint64_t next;        // the next free block
    int cur;              // CUR_*
    ffile *cf;            // CUR_FILE: the file being written
    uint64_t got;
    mp_sha256 sha;
} xout;

static int oom(mp_err *e) {
    mp_err_set(e, "out of memory");
    return -1;
}

static uint64_t blocks_of(uint64_t bytes) {
    uint64_t b = (bytes + BS - 1) / BS;
    return b ? b : 1;
}

static int cmp_file(const void *a, const void *b) { return strcmp(((const ffile *)a)->path, ((const ffile *)b)->path); }

static ffile *find_file(const xout *x, const char *path) {
    ffile key;
    key.path = (char *)path;
    return x->nfiles ? bsearch(&key, x->files, x->nfiles, sizeof *x->files, cmp_file) : NULL;
}

// The next file starts at block next: the room before it is made by cutting the file longer.
static int start_at(xout *x, uint64_t db0, mp_err *e) {
    if (db0 >= BLOCKS_MAX) {
        mp_err_set(e, "the game is too large for a PFS image");
        return -1;
    }
    return mp_wfile_size(x->f) < db0 * BS ? mp_wfile_truncate(x->f, db0 * BS, e) : 0;
}

// ---- plan ---------------------------------------------------------------------------------------------------

// The metadata blocks of the tree of paths[0..n) plus maxpack.sums.
static int meta_blocks(const char **paths, size_t n, uint64_t *blocks, mp_err *e) {
    mp_pfs_tree *t = NULL;
    paths[n] = MP_EXFAT_SUMS;
    if (mp_pfs_tree_new(paths, n + 1, &t, e) != 0) return -1;
    *blocks = mp_pfs_meta_blocks(t);
    mp_pfs_tree_free(t);
    return 0;
}

static int x_plan(void *ctx, const mp_pack_plan *p, mp_err *e) {
    xout *x = ctx;
    if (x->planned) {
        mp_err_set(e, "the image is planned already");
        return -1;
    }
    x->planned = 1;
    if (mp_maximg_plan_ok(p, e) != 0) return -1;
    // 1. Every name, those of every volume it may have too, all at once; then the game.
    int r = mp_maximg_check_names(p, mp_pfs_check_names, "a PFS", e);
    if (r != 0) {
        if (r > 0) x->code = "bad_names";
        return -1;
    }
    if (mp_maximg_check_game(p, 1, e) != 0) {
        x->code = "not_a_game";
        return -1;
    }
    // 2. The files, sorted, and the volumes.
    x->gen_mtime = p->gen_mtime;
    x->volumes_max = p->volumes_max;
    x->volume_bytes_max = p->volume_bytes_max;
    x->files = calloc(p->nfiles ? p->nfiles : 1, sizeof *x->files);
    x->vols = calloc(x->volumes_max ? x->volumes_max : 1, sizeof *x->vols);
    const char **paths = malloc((p->nfiles + x->volumes_max + 1) * sizeof *paths);
    if (!x->files || !x->vols || !paths) {
        free(paths);
        return oom(e);
    }
    uint64_t path_bytes = 0;
    for (size_t i = 0; i < p->nfiles; i++) {
        ffile *f = &x->files[i];
        if (!(f->path = mp_strdup(p->files[i].path))) {
            free(paths);
            return oom(e);
        }
        x->nfiles++;
        f->role = p->files[i].role;
        f->size_max = p->files[i].size_max;
        path_bytes += strlen(f->path);
        paths[i] = f->path;
    }
    for (uint32_t v = 0; v < x->volumes_max; v++) {
        snprintf(x->vols[v].name, sizeof x->vols[v].name, "ampr_zstd-%03u.pak", v);
        paths[x->nfiles + v] = x->vols[v].name;
        path_bytes += strlen(x->vols[v].name);
    }
    x->sums_max = mp_sums_size_max(x->nfiles + x->volumes_max, path_bytes, p->noriginals, p->original_path_bytes);
    // 3. The metadata of the largest tree: the files start after it.
    int rc = meta_blocks(paths, x->nfiles + x->volumes_max, &x->meta_max, e);
    free(paths);
    if (rc != 0) return -1;
    if (x->nfiles > 1) qsort(x->files, x->nfiles, sizeof *x->files, cmp_file);
    x->next = x->meta_max;
    // 4. The file, up to the first block of the files.
    if (mp_wfile_create(x->path, &x->f, e) != 0) return -1;
    x->created = 1;
    return start_at(x, x->next, e);
}

// ---- the files ----------------------------------------------------------------------------------------------

static int ready(xout *x, mp_err *e) {
    if (!x->f || x->finished) {
        mp_err_set(e, "the image is not planned");
        return -1;
    }
    if (x->cur != CUR_NONE) {
        mp_err_set(e, "a file of the image is not finished");
        return -1;
    }
    return 0;
}

static int x_begin(void *ctx, const char *rel, int role, uint64_t size, int64_t mtime, mp_err *e) {
    xout *x = ctx;
    if (ready(x, e) != 0) return -1;
    if (role == MP_ROLE_ORIGINAL) {   // only a .p5z keeps the originals that the folder replaces
        x->cur = CUR_SKIP;
        return 0;
    }
    ffile *f = find_file(x, rel);
    if (!f || f->role != role) {
        mp_err_set(e, "%s is not in the image's plan", rel);
        return -1;
    }
    if (f->written) {
        mp_err_set(e, "%s is written twice", rel);
        return -1;
    }
    if (size > f->size_max) {
        mp_err_set(e, "%s is larger than planned (%llu bytes, at most %llu)", rel, (unsigned long long)size,
                   (unsigned long long)f->size_max);
        return -1;
    }
    if (start_at(x, x->next, e) != 0) return -1;
    f->db0 = x->next;
    f->size = size;
    f->mtime = mtime;   // its own date, whatever it is
    mp_sha256_init(&x->sha);
    x->got = 0;
    x->cf = f;
    x->cur = CUR_FILE;
    return 0;
}

static int x_write(void *ctx, const void *p, size_t n, mp_err *e) {
    xout *x = ctx;
    if (x->cur == CUR_SKIP) return 0;
    if (x->cur != CUR_FILE) {
        mp_err_set(e, "no file of the image is open");
        return -1;
    }
    if (n > x->cf->size - x->got) {
        mp_err_set(e, "%s has more bytes than its size (%llu)", x->cf->path, (unsigned long long)x->cf->size);
        return -1;
    }
    mp_sha256_update(&x->sha, p, n);
    if (mp_wfile_write(x->f, p, n, e) != 0) return -1;
    x->got += n;
    return 0;
}

// The sha given is not used: the image's are those of the bytes that went into it.
static int x_end(void *ctx, const uint8_t sha[32], mp_err *e) {
    xout *x = ctx;
    (void)sha;
    if (x->cur == CUR_SKIP) {
        x->cur = CUR_NONE;
        return 0;
    }
    if (x->cur != CUR_FILE) {
        mp_err_set(e, "no file of the image is open");
        return -1;
    }
    ffile *f = x->cf;
    if (x->got != f->size) {
        mp_err_set(e, "%s: %llu bytes of %llu", f->path, (unsigned long long)x->got, (unsigned long long)f->size);
        return -1;
    }
    mp_sha256_final(&x->sha, f->sha);
    f->written = 1;
    x->next += blocks_of(f->size);
    x->cf = NULL;
    x->cur = CUR_NONE;
    return 0;
}

static int volumes_room(xout *x, uint64_t n, mp_err *e) {
    if (n > x->volume_bytes_max - x->volume_bytes) {
        mp_err_set(e, "the volumes are larger than planned (%llu bytes at most)",
                   (unsigned long long)x->volume_bytes_max);
        return -1;
    }
    x->volume_bytes += n;
    return 0;
}

static int v_begin(void *ctx, uint32_t vol, mp_err *e) {
    xout *x = ctx;
    if (ready(x, e) != 0) return -1;
    if (vol >= x->volumes_max) {
        mp_err_set(e, "the packs have more volumes than planned (%u)", x->volumes_max);
        return -1;
    }
    if (vol != x->nvol) {
        mp_err_set(e, "volume %u comes after %u volumes", vol, x->nvol);
        return -1;
    }
    if (volumes_room(x, MP_ZPK_VOL_HEADER, e) != 0 || start_at(x, x->next, e) != 0) return -1;
    fvol *v = &x->vols[vol];
    v->db0 = x->next;
    v->size = MP_ZPK_VOL_HEADER;
    // the header is fixed up at the end: room for it, and the SHA-256 is of what follows it
    if (mp_wfile_truncate(x->f, v->db0 * BS + MP_ZPK_VOL_HEADER, e) != 0) return -1;
    mp_sha256_init(&x->sha);
    x->cur = CUR_VOLUME;
    return 0;
}

static int v_write(void *ctx, const void *p, size_t n, mp_err *e) {
    xout *x = ctx;
    if (x->cur != CUR_VOLUME) {
        mp_err_set(e, "no volume of the image is open");
        return -1;
    }
    if (volumes_room(x, n, e) != 0) return -1;
    mp_sha256_update(&x->sha, p, n);
    if (mp_wfile_write(x->f, p, n, e) != 0) return -1;
    x->vols[x->nvol].size += n;
    return 0;
}

static int v_end(void *ctx, uint32_t vol, mp_err *e) {
    xout *x = ctx;
    if (x->cur != CUR_VOLUME || vol != x->nvol) {
        mp_err_set(e, "volume %u of the image is not open", vol);
        return -1;
    }
    fvol *v = &x->vols[vol];
    mp_sha256_final(&x->sha, v->sha);
    x->next += blocks_of(v->size);
    x->nvol++;
    x->cur = CUR_NONE;
    return 0;
}

static int v_header(void *ctx, uint32_t vol, const uint8_t hdr[64], mp_err *e) {
    xout *x = ctx;
    if (!x->f || x->finished || vol >= x->nvol) {
        mp_err_set(e, "volume %u is not in the image", vol);
        return -1;
    }
    return mp_wfile_pwrite(x->f, hdr, MP_ZPK_VOL_HEADER, x->vols[vol].db0 * BS, e);
}

// ---- finish -------------------------------------------------------------------------------------------------

static int layout_of(const char *path, mp_err *e) {
    mp_pfs_layout l;
    return mp_ffpfs_check_layout(path, &l, e);
}

static int x_finish(void *ctx, const mp_pack_manifest *m, mp_err *e) {
    xout *x = ctx;
    if (ready(x, e) != 0) return -1;
    if (!m || (m->n && !m->v)) {
        mp_err_set(e, "the image has no manifest");
        return -1;
    }
    for (size_t i = 0; i < x->nfiles; i++)
        if (!x->files[i].written) {
            mp_err_set(e, "%s was planned but not written", x->files[i].path);
            return -1;
        }
    // 1. maxpack.sums of the files and volumes written (every loose original among them), last.
    size_t ns = x->nfiles + x->nvol;
    mp_sums_stored *st = malloc((ns ? ns : 1) * sizeof *st);
    const char **paths = malloc((ns + 1) * sizeof *paths);
    mp_pfs_place *pl = calloc(ns + 1, sizeof *pl);
    char *text = NULL;
    size_t len = 0;
    uint8_t *region = NULL;
    mp_pfs_tree *t = NULL;
    int rc = -1;
    if (!st || !paths || !pl) {
        oom(e);
        goto done;
    }
    for (size_t i = 0; i < x->nfiles; i++) {
        const ffile *f = &x->files[i];
        st[i] = (mp_sums_stored){f->path, f->size, f->mtime, {0}, MP_SUMS_FILE};
        memcpy(st[i].sha, f->sha, 32);
        paths[i] = f->path;
        pl[i] = (mp_pfs_place){f->db0, f->size, f->size, f->mtime, 0};
    }
    for (uint32_t v = 0; v < x->nvol; v++) {
        fvol *fv = &x->vols[v];
        size_t k = x->nfiles + v;
        st[k] = (mp_sums_stored){fv->name, fv->size, x->gen_mtime, {0}, MP_SUMS_VOLUME};
        memcpy(st[k].sha, fv->sha, 32);
        paths[k] = fv->name;
        pl[k] = (mp_pfs_place){fv->db0, fv->size, fv->size, x->gen_mtime, 0};
    }
    if (mp_maximg_sums_text(m, st, x->nfiles, x->nvol, &text, &len, e) != 0) goto done;
    if (len > x->sums_max) {
        mp_err_set(e, "maxpack.sums is larger than planned");
        goto done;
    }
    if (start_at(x, x->next, e) != 0 || mp_wfile_write(x->f, text, len, e) != 0) goto done;
    paths[ns] = MP_EXFAT_SUMS;
    pl[ns] = (mp_pfs_place){x->next, len, len, x->gen_mtime, 0};
    x->next += blocks_of(len);

    // 2. The tree of the paths written and its metadata, from block 0, within the blocks plan kept.
    if (mp_pfs_tree_new(paths, ns + 1, &t, e) != 0) goto done;
    if (mp_pfs_meta_blocks(t) > x->meta_max) {   // cannot happen: plan took the largest tree
        mp_err_set(e, "the image's metadata outgrew its plan");
        goto done;
    }
    if (mp_pfs_meta(t, pl, x->gen_mtime, x->next, &region, e) != 0 ||
        mp_wfile_pwrite(x->f, region, (size_t)(mp_pfs_meta_blocks(t) * BS), 0, e) != 0 ||
        mp_wfile_truncate(x->f, x->next * BS, e) != 0)
        goto done;
    mp_wfile *f = x->f;
    x->f = NULL;
    if (mp_wfile_close(f, e) != 0) goto done;
    // 3. The read-back: the image as it lies on disk is checked before it is called done.
    if (mp_maximg_read_back(x->path, layout_of, NULL, &x->opts.verify_progress, &x->opts.verify_cancel, &x->code,
                            e) != 0)
        goto done;
    x->finished = 1;
    rc = 0;
done:
    free(st);
    free(paths);
    free(pl);
    free(text);
    free(region);
    mp_pfs_tree_free(t);
    return rc;
}

static void x_destroy(void *ctx) {
    xout *x = ctx;
    if (!x) return;
    if (x->f) mp_wfile_close(x->f, NULL);
    if (x->created && !x->finished) mp_remove_file(x->path);   // a half-written image is no use
    for (size_t i = 0; i < x->nfiles; i++) free(x->files[i].path);
    free(x->files);
    free(x->vols);
    free(x->path);
    free(x);
}

const char *mp_pack_out_ffpfs_code(const mp_pack_out *out) {
    return out && out->destroy == x_destroy && out->ctx ? ((const xout *)out->ctx)->code : NULL;
}

int mp_pack_out_ffpfs(const char *path, const mp_ffpfs_opts *o, mp_pack_out *out, mp_err *e) {
    memset(out, 0, sizeof *out);
    if (!path || !*path || mp_path_kind(path) != 0) {
        mp_err_set(e, "the output image already exists: %s", path ? path : "");
        return -1;
    }
    xout *x = calloc(1, sizeof *x);
    if (!x || !(x->path = mp_strdup(path))) {
        free(x);
        return oom(e);
    }
    if (o) x->opts = *o;
    out->zpk.vol_begin = v_begin;
    out->zpk.vol_write = v_write;
    out->zpk.vol_end = v_end;
    out->zpk.vol_header = v_header;
    out->zpk.ctx = x;
    out->plan = x_plan;
    out->file_begin = x_begin;
    out->file_write = x_write;
    out->file_end = x_end;
    out->finish = x_finish;
    out->destroy = x_destroy;
    out->ctx = x;
    return 0;
}
