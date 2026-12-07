// SPDX-License-Identifier: GPL-3.0-or-later
// The original files of a game from any source that gives them whole (mp_originals.h): what pack --ffpfsc and
// pack --pkg share. The PC's only (mp_cancel_check, mp_progress).
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_exfat_fmt.h"
#include "mp_import.h"
#include "mp_maximg.h"
#include "mp_originals.h"
#include "mp_param.h"
#include "mp_pfs_fmt.h"
#include "mp_verify_quick.h"

#define PARAM "sce_sys/param.json"
#define PARAM_MAX (1u << 20)

void mp_originals_bar_step(void *ctx, uint64_t done, uint64_t total) {
    mp_originals_bar *b = ctx;
    if (!b->on) {
        mp_progress_init(&b->p, b->phase, total, b->print);
        b->on = 1;
    }
    if (done > b->done) {
        mp_progress_add(&b->p, done - b->done);
        b->done = done;
    }
    mp_progress_maybe_print(&b->p);
}

void mp_originals_bar_end(mp_originals_bar *b, int whole) {
    if (!b->on) return;
    if (whole && b->p.print) fprintf(stderr, "\r%s: 100.0 %%\n", b->phase);
    mp_progress_free(&b->p);
    b->on = 0;
}

int mp_originals_cancelled(void *ctx) {
    (void)ctx;
    mp_pause_wait(NULL, NULL);
    return mp_cancelled();
}

int mp_originals_mismatch(const char *path, mp_err *e) {
    mp_err_set(e, "the source image does not match its maxpack.sums: %s: verify it", path);
    return -1;
}

// A MaxPack image as a source of its original dump: its maxpack.sums (in sums) lists none that only a .p5z keeps (but
// those left_out_anyway, may be NULL, names: files the output leaves out anyway), and the image matches it. 0, or -1
// with e and *code set.
static int check_maxpack(const char *src, int kind, int progress, const char *(*left_out_anyway)(const char *path),
                         mp_sums *sums, const char **code, mp_err *e) {
    mp_source *s = NULL;
    *code = "bad_input";
    if (mp_maximg_open(src, kind, &s, e) != 0) return -1;
    mp_err se = {{0}};
    int got = mp_sums_read(s, sums, &se);
    mp_source_close(s);
    if (got != 0) {
        mp_err_set(e, "%s is unusable: %s", MP_EXFAT_SUMS, se.msg);
        return -1;
    }
    size_t replaced = 0;
    for (size_t k = 0; k < sums->man.n; k++) {
        const mp_manifest_entry *m = &sums->man.v[k];
        if ((m->flags & MP_MANIFEST_REPLACED) && !(left_out_anyway && left_out_anyway(m->path))) replaced++;
    }
    if (replaced) {
        *code = "not_whole";
        mp_err_set(e, "its original dump cannot be made whole: %zu files of it are only in a .p5z", replaced);
        return -1;
    }
    mp_originals_bar vb = {"Checking the source image", progress, 0, 0};
    mp_qv_progress qp = {mp_originals_bar_step, &vb};
    mp_qv_cancel qc = {mp_originals_cancelled, NULL};
    mp_qv_report rep;
    int rc = mp_maximg_verify_quick(src, &qp, &qc, &rep, e);
    mp_originals_bar_end(&vb, rc == MP_QV_CHECKED);
    if (rc == MP_QV_CANCELLED) {
        *code = NULL;
        mp_err_set(e, "cancelled");
    } else if (rc == MP_QV_CHECKED && !rep.ok) {
        mp_originals_mismatch(rep.nlisted ? rep.bad[0].path : src, e);
    }
    int ok = rc == MP_QV_CHECKED && rep.ok;
    mp_qv_report_free(&rep);
    if (ok) *code = NULL;
    return ok ? 0 : -1;
}

int mp_originals_open(const char *src, int progress, mp_p5z **p5z, mp_source **s, mp_sums *sums, int *maxpack,
                      const char *(*left_out_anyway)(const char *path), const char **code, mp_err *e) {
    *maxpack = 0;
    if (mp_p5z_is_file(src)) {
        *code = "bad_input";
        if (mp_p5z_open(src, p5z, e) != 0 || mp_p5z_source(*p5z, NULL, NULL, s, e) != 0) return -1;
        *code = NULL;
        return 0;
    }
    int kind = mp_maximg_has_sums(src);
    if (kind && check_maxpack(src, kind, progress, left_out_anyway, sums, code, e) != 0) return -1;
    *maxpack = kind != 0;
    mp_import_info imp;
    if (mp_import_open(src, MP_OPEN_GAME, s, &imp, e) != 0) {
        *code = imp.code;
        return -1;
    }
    return 0;
}

int mp_originals_gather(mp_source *s, const mp_sums *sums, int maxpack, int leave_out,
                        const char *(*left_out_anyway)(const char *path), mp_original *it, size_t *n, size_t *skipped,
                        mp_complete *checked, const char **code, mp_err *e) {
    size_t ns = mp_source_count(s), passed = 0;
    uint8_t *cls = malloc(ns ? ns : 1);
    mp_complete c;
    memset(&c, 0, sizeof c);
    *n = 0;
    if (skipped) *skipped = 0;
    if (!cls) {
        mp_err_set(e, "out of memory");
        return -1;
    }
    int rc = -1;
    if (mp_complete_source(s, &c, cls, e) != 0) goto done;
    int drop = leave_out && mp_complete_proves_leftovers(&c);
    size_t want = maxpack ? sums->man.n : ns;
    for (size_t k = 0; k < want; k++) {
        const mp_manifest_entry *m = maxpack ? &sums->man.v[k] : NULL;
        long i = maxpack ? mp_source_find(s, m->path) : (long)k;
        if (i < 0) {   // an original the image does not give (mp_import_open leaves out a packed image's runtime)
            if (left_out_anyway && left_out_anyway(m->path)) {
                passed++;
                continue;
            }
            *code = "bad_input";
            mp_err_set(e, "the source image does not keep %s, a file of its original dump, whole", m->path);
            goto done;
        }
        if (m && mp_source_entry(s, (size_t)i)->size != m->size) {
            *code = "bad_input";
            mp_originals_mismatch(m->path, e);
            goto done;
        }
        if (drop && cls[i] == MP_CF_LEFTOVER) {
            passed++;
            continue;
        }
        const mp_entry *en = mp_source_entry(s, (size_t)i);
        it[(*n)++] = (mp_original){(size_t)i, en->path, m ? m->mtime : en->mtime, m};
    }
    if (skipped) *skipped = passed;
    rc = 0;
done:
    mp_complete_counts_only(&c);
    *checked = c;
    free(cls);
    return rc;
}

void mp_originals_title(mp_source *s, const mp_original *it, size_t n, mp_pack_manifest *man) {
    for (size_t k = 0; k < n; k++) {
        if (mp_pfs_path_cmp(it[k].path, PARAM) != 0) continue;
        uint64_t size = mp_source_entry(s, it[k].i)->size;
        uint8_t *b = size <= PARAM_MAX ? malloc((size_t)size + 1) : NULL;
        if (b && mp_source_read(s, it[k].i, 0, b, (size_t)size, NULL) == 0)
            mp_param_read((const char *)b, (size_t)size, man->title_id, man->content_version, man->title_name);
        free(b);
        return;
    }
}
