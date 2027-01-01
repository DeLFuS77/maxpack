// SPDX-License-Identifier: GPL-3.0-or-later
// compact (mp_grow.h): a new .p5z with what a .p5z uses and nothing else, nothing compressed again. Its
// records are copied as they are stored, in a fresh pack's order; the chunks of its packs go to new
// volumes, back to back in the index's order (mp_zpk_relayout), with the ampr_zstd.index that goes with
// them. What comes out is a .p5z of version 1, the one a fresh pack of the same dump with the same
// volume limit writes. With drop_backups (#9), the dump tool's list it keeps is written without its dump backups;
// the copy is then the .p5z a fresh pack of the dump with that list writes.
#include "mp_grow.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_describe.h"
#include "mp_hash.h"
#include "mp_idx3.h"
#include "mp_p5z_internal.h"

#define DUMP_LIST "ampr_emu.index"
#define DUMP_LIST_MAX (512u << 20)

static int ieq(const char *a, const char *b) {
    for (; *a && *b; a++, b++) {
        char x = *a >= 'A' && *a <= 'Z' ? (char)(*a + 32) : *a, y = *b >= 'A' && *b <= 'Z' ? (char)(*b + 32) : *b;
        if (x != y) return 0;
    }
    return *a == *b;
}

static int is_path(void *ctx, const char *path) { return !strcmp(path, (const char *)ctx); }

// The dump tool's list of p without the rows mp_complete counts as dump backups (the same ones Details lists): *at is
// its manifest record, *fresh (malloc) its new bytes and *removed how many rows went (0: *fresh is NULL). A list
// with none, or a .p5z without one, is 0 with *removed 0.
static int list_without_backups(mp_p5z *p, long *at, uint8_t **fresh, size_t *fresh_len, size_t *removed, mp_err *e) {
    *at = -1;
    *fresh = NULL;
    *fresh_len = *removed = 0;
    mp_complete c;
    memset(&c, 0, sizeof c);
    mp_source *list = NULL;
    uint8_t *old = NULL;
    int rc = -1;
    if (mp_complete_p5z(p, &c, e) != 0) goto done;
    for (size_t i = 0; i < p->man.n && *at < 0; i++)
        if ((p->man.v[i].flags & MP_MANIFEST_REPLACED) && ieq(p->man.v[i].path, DUMP_LIST)) *at = (long)i;
    if (*at < 0 || !c.nbackup) {
        rc = 0;
        goto done;
    }
    const mp_manifest_entry *me = &p->man.v[*at];
    if (mp_p5z_source(p, is_path, (void *)me->path, &list, e) != 0) goto done;
    if (mp_source_count(list) != 1) {
        mp_err_set(e, "invalid .p5z: its %s is not in it", DUMP_LIST);
        goto done;
    }
    uint64_t size = mp_source_entry(list, 0)->size;
    if (size > DUMP_LIST_MAX) {
        mp_err_set(e, "%s is too large", me->path);
        goto done;
    }
    old = malloc((size_t)size + 1);
    if (!old) {
        mp_err_set(e, "out of memory");
        goto done;
    }
    if (mp_source_read(list, 0, 0, old, (size_t)size, e) != 0) goto done;
    mp_err why = {{0}};
    if (mp_idx3_drop_rows(old, (size_t)size, (const char *const *)c.backup_paths, c.nbackup, fresh, fresh_len, removed,
                          &why) != 0) {
        mp_err_set(e, "the dump tool's list (%s) cannot be written again without its dump backups: %s", DUMP_LIST,
                   why.msg);
        goto done;
    }
    if (!*removed) {
        free(*fresh);
        *fresh = NULL;
        *fresh_len = 0;
    }
    rc = 0;
done:
    mp_source_close(list);
    mp_complete_free(&c);
    free(old);
    return rc;
}

int mp_compact(const char *in, const char *out, unsigned threads, uint64_t volume_limit, int progress, uint64_t *out_size,
               mp_err *e) {
    uint64_t removed = 0;
    return mp_compact_ex(in, out, threads, volume_limit, progress, 0, out_size, &removed, e);
}

int mp_compact_ex(const char *in, const char *out, unsigned threads, uint64_t volume_limit, int progress, int drop_backups,
                  uint64_t *out_size, uint64_t *removed, mp_err *e) {
    *out_size = 0;
    *removed = 0;
    if (mp_path_kind(out) != 0) {
        mp_err_set(e, "the output .p5z already exists: %s", out);
        return -1;
    }
    int what = 0;
    if (mp_p5z_recover(in, &what, e) != 0) return -1;
    if (what == MP_RECOVER_BUSY) {
        mp_err_set(e, MP_P5Z_BUSY_TEXT, in);
        return -1;
    }
    mp_p5z *p = NULL;
    mp_zpk *z = NULL;
    mp_pack_out w;
    memset(&w, 0, sizeof w);
    uint8_t *zidx = NULL, aid[16];
    size_t zlen = 0;
    int rc = -1, laid = 0;
    uint8_t *list = NULL;   // the dump tool's list without its dump backups, when they go
    size_t list_len = 0, dropped = 0;
    long list_at = -1;
    mp_manifest_entry *entries = NULL;
    if (mp_p5z_open(in, &p, e) != 0) return -1;
    if (drop_backups) {
        if (list_without_backups(p, &list_at, &list, &list_len, &dropped, e) != 0) goto done;
        if (!dropped) {   // none: nothing is written
            rc = 0;
            goto done;
        }
    }
    uint64_t total = 0;
    size_t zrec = SIZE_MAX;
    uint32_t nvol = 0;
    for (size_t i = 0; i < p->nfiles; i++) {
        if (p->files[i].role == MP_ROLE_ZPK_INDEX) zrec = i;
        if (p->files[i].role != MP_ROLE_VOLUME) total += p->files[i].data_len;
        nvol += p->files[i].role == MP_ROLE_VOLUME;
    }
    if (zrec != SIZE_MAX) {
        if (mp_p5z_zpk(p, &z, e) != 0) goto done;
        total += mp_zpk_stored_bytes(z);
    }
    // the volumes are copied as its packs lay them out: a volume they do not have, or a packed file with no
    // packs, would be left out of the copy without a word
    if ((z ? mp_zpk_volume_count(z) : 0) != nvol) {
        mp_err_set(e, "invalid .p5z: its volumes are not those of its packs");
        goto done;
    }
    for (size_t i = 0; !z && i < p->man.n; i++)
        if (p->man.v[i].flags & MP_MANIFEST_PACKED) {
            mp_err_set(e, "invalid .p5z: its manifest has files in packs it does not have (%s)", p->man.v[i].path);
            goto done;
        }
    if (mp_pack_out_p5z(out, threads, &w, e) != 0) goto done;
    mp_progress prog;
    mp_progress_init(&prog, "Copying the .p5z", total, progress);
    // the records of both versions are in a fresh pack's order: loose files, volumes, ampr_emu.index, the
    // runtime, the originals, ampr_zstd.index
    for (size_t i = 0; i < p->nfiles; i++) {
        const p5z_file *f = &p->files[i];
        if (mp_cancel_check(e) != 0) goto stop;
        if ((f->role == MP_ROLE_VOLUME || f->role == MP_ROLE_ZPK_INDEX) && !laid && z) {
            laid = 1;
            if (w.packs_begin && w.packs_begin(w.ctx, e) != 0) goto stop;
            if (mp_zpk_relayout(z, volume_limit, &w.zpk, &prog, &zidx, &zlen, aid, e) != 0) goto stop;
        }
        if (f->role == MP_ROLE_VOLUME) continue;
        if (f->role == MP_ROLE_ZPK_INDEX) {
            if (mp_pack_put_buffer(&w, f->path, MP_ROLE_ZPK_INDEX, zidx, zlen, f->mtime, e) != 0) goto stop;
            mp_progress_add(&prog, f->data_len);
            continue;
        }
        if (list && f->role == MP_ROLE_ORIGINAL && !strcmp(f->path, p->man.v[list_at].path)) {
            if (mp_pack_put_buffer(&w, f->path, MP_ROLE_ORIGINAL, list, list_len, f->mtime, e) != 0) goto stop;
            mp_progress_add(&prog, f->data_len);
            continue;
        }
        if (p5z_out_copy(&w, p, i, e) != 0) goto stop;
        mp_progress_add(&prog, f->data_len);
        mp_progress_maybe_print(&prog);
    }
    if (prog.print) fprintf(stderr, "\rCopying the .p5z: 100.0 %%\n");
    mp_pack_manifest m = p->man;   // its records are p's; only the archive_id is the new packs'
    if (laid) memcpy(m.archive_id, aid, 16);
    if (list) {   // the list's record: its new size and SHA-256, the same date
        entries = malloc((m.n ? m.n : 1) * sizeof *entries);
        if (!entries) {
            mp_err_set(e, "out of memory");
            goto stop;
        }
        memcpy(entries, m.v, m.n * sizeof *entries);
        mp_manifest_entry *me = &entries[list_at];
        me->size = list_len;
        mp_sha256 h;
        mp_sha256_init(&h);
        mp_sha256_update(&h, list, list_len);
        mp_sha256_final(&h, me->sha);
        m.v = entries;
    }
    if (mp_cancel_check(e) != 0 || w.finish(w.ctx, &m, e) != 0) goto stop;
    rc = 0;
    *removed = dropped;
stop:
    mp_progress_free(&prog);
done:
    if (w.destroy) w.destroy(w.ctx);   // a .p5z not finished is deleted
    if (rc == 0 && mp_stat(out, out_size, NULL) != 0) *out_size = 0;
    free(zidx);
    free(list);
    free(entries);
    mp_zpk_close(z);
    mp_p5z_close(p);
    return rc;
}
