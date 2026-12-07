// SPDX-License-Identifier: GPL-3.0-or-later
// pack --ffpfsc: the original files of a game into a .ffpfsc (D12). They come from any source that gives them whole:
// a .p5z (its manifest's files), a MaxPack image whose maxpack.sums lists no replaced original (checked against it
// first, then each file as it is copied), or anything else mp_import_open reads (a dump, another tool's image or
// package, a game packed by another tool, read from its packs); mp_originals.c finds them, as it does for pack --pkg.
// Every file goes in loose, in the image's order, with its own date; nothing is packed and the image holds no
// runtime. The PC's only (mp_cancel_check, mp_progress).
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_complete.h"
#include "mp_exfat_fmt.h"
#include "mp_ffpfs.h"
#include "mp_import.h"
#include "mp_maximg.h"
#include "mp_originals.h"
#include "mp_p5z.h"
#include "mp_parallel.h"
#include "mp_pfs_fmt.h"
#include "mp_sums.h"

#define PIECE (4u << 20)

static int item_cmp(const void *a, const void *b) {
    return mp_pfs_path_cmp((*(const mp_original *const *)a)->path, (*(const mp_original *const *)b)->path);
}

int mp_ffpfsc_pack(const char *src, const char *dst, const mp_ffpfsc_pack_opts *o, mp_ffpfsc_pack_result *r,
                   mp_err *e) {
    memset(r, 0, sizeof *r);
    mp_ffpfsc_pack_opts dflt = {0, 0, 0};
    if (!o) o = &dflt;
    mp_p5z *p5z = NULL;
    mp_source *s = NULL;
    mp_sums sums;
    memset(&sums, 0, sizeof sums);
    mp_pack_manifest man;
    memset(&man, 0, sizeof man);
    mp_original *it = NULL, **ord = NULL;
    mp_plan_file *pf = NULL;
    uint8_t *buf = NULL;
    mp_pack_out out;
    memset(&out, 0, sizeof out);
    int maxpack = 0, rc = -1, made = 0;
    mp_originals_bar vb = {"Verifying the image", o->progress, 0, 0};

    // 1. The source of the original files, and which they are.
    if (mp_originals_open(src, o->progress, &p5z, &s, &sums, &maxpack, NULL, &r->code, e) != 0) goto done;
    size_t ns = mp_source_count(s), n = 0;
    if (!(it = malloc((ns ? ns : 1) * sizeof *it)) || !(ord = malloc((ns ? ns : 1) * sizeof *ord)) ||
        !(pf = malloc((ns ? ns : 1) * sizeof *pf)) || !(man.v = calloc(ns ? ns : 1, sizeof *man.v)) ||
        !(buf = malloc(PIECE)))
        goto oom;
    if (mp_originals_gather(s, &sums, maxpack, o->leave_out_leftovers, NULL, it, &n, NULL, &r->complete, &r->code,
                            e) != 0)
        goto done;
    if (n == 0) {
        mp_err_set(e, "the source has no files: %s", src);
        goto done;
    }

    // 2. The plan (the files in the image's order, each with its size and date) and the manifest (in path order).
    mp_pack_plan plan;
    memset(&plan, 0, sizeof plan);
    uint64_t total = 0;
    for (size_t k = 0; k < n; k++) {
        ord[k] = &it[k];
        uint64_t size = mp_source_entry(s, it[k].i)->size;
        man.v[k] = (mp_manifest_entry){(char *)it[k].path, size, it[k].mtime, {0}, 0};
        plan.original_path_bytes += strlen(it[k].path);
        if (it[k].mtime > plan.gen_mtime) plan.gen_mtime = it[k].mtime;
        total += size;
    }
    man.n = n;
    if (n > 1) qsort(ord, n, sizeof *ord, item_cmp);
    for (size_t k = 0; k < n; k++)
        pf[k] = (mp_plan_file){ord[k]->path, MP_ROLE_LOOSE, man.v[ord[k] - it].size, ord[k]->mtime};
    plan.files = pf;
    plan.nfiles = n;
    plan.noriginals = n;
    mp_originals_title(s, it, n, &man);
    memcpy(r->title_id, man.title_id, sizeof r->title_id);

    // 3. The output, read back once written as verify --quick would.
    mp_ffpfsc_opts fo = {{mp_originals_bar_step, &vb}, {mp_originals_cancelled, NULL}, o->threads};
    if (mp_pack_out_ffpfsc(dst, &fo, &out, e) != 0) goto done;
    made = 1;
    if (out.plan(out.ctx, &plan, e) != 0) goto refused;

    // 4. Every file, in the image's order, hashed as it goes (a MaxPack image's against its maxpack.sums).
    mp_progress prog;
    mp_progress_init(&prog, "Packing", total, o->progress);
    for (size_t k = 0; k < n; k++) {
        const mp_original *t = ord[k];
        mp_manifest_entry *m = &man.v[t - it];
        if (mp_cancel_check(e) != 0 ||
            mp_pack_copy_file_as(s, t->i, t->path, MP_ROLE_LOOSE, t->mtime, &out, buf, m->sha, &prog, e) != 0) {
            mp_progress_free(&prog);
            goto refused;
        }
        if (t->want && memcmp(m->sha, t->want->sha, 32) != 0) {
            mp_progress_free(&prog);
            r->code = "bad_input";
            mp_originals_mismatch(t->path, e);
            goto done;
        }
    }
    if (prog.print && total) fprintf(stderr, "\rPacking: 100.0 %%\n");
    mp_progress_free(&prog);

    // 5. maxpack.sums, and the read-back.
    if (mp_cancel_check(e) != 0 || out.finish(out.ctx, &man, e) != 0) goto refused;
    mp_originals_bar_end(&vb, 1);
    r->files = n;
    r->bytes = total;
    mp_stat(dst, &r->output_size, NULL);
    rc = 0;
    goto done;
oom:
    mp_err_set(e, "out of memory");
    goto done;
refused:
    // the image refused (bad_names, not_a_game, verify_failed), or the packs of the game stopped it
    if (!mp_cancelled()) {
        const char *why = mp_import_explain(s, src, e);
        r->code = why ? why : mp_pack_out_ffpfsc_code(&out);
    }
done:
    mp_originals_bar_end(&vb, 0);
    if (made) out.destroy(out.ctx);   // an image that did not finish is deleted
    free(it);
    free(ord);
    free(pf);
    free(man.v);   // its paths are the source's
    free(buf);
    mp_sums_free(&sums);
    mp_source_close(s);
    if (p5z) mp_p5z_close(p5z);
    return rc;
}
