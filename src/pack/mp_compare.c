// SPDX-License-Identifier: GPL-3.0-or-later
// Comparing two .p5z (mp_compare.h): their manifests, both in path order, walked together.
#include "mp_compare.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_p5z.h"
#include "mp_pack.h"
#include "mp_platform.h"

void mp_compare_free(mp_compare_result *r) {
    if (!r) return;
    for (size_t i = 0; i < r->nfiles; i++) free(r->files[i].path);
    for (size_t i = 0; i < r->ndlc_added; i++) free(r->dlc_added[i]);
    for (size_t i = 0; i < r->ndlc_removed; i++) free(r->dlc_removed[i]);
    free(r->files);
    free(r->dlc_added);
    free(r->dlc_removed);
    r->files = NULL;
    r->dlc_added = r->dlc_removed = NULL;
    r->nfiles = r->ndlc_added = r->ndlc_removed = 0;
}

static int add_file(mp_compare_result *r, size_t *cap, const char *path, int status, uint64_t old_size,
                    uint64_t new_size) {
    if (r->nfiles == *cap) {
        size_t n = *cap ? *cap * 2 : 64;
        mp_compare_file *v = realloc(r->files, n * sizeof *v);
        if (!v) return -1;
        r->files = v;
        *cap = n;
    }
    char *p = mp_strdup(path);
    if (!p) return -1;
    r->files[r->nfiles++] = (mp_compare_file){p, status, old_size, new_size};
    return 0;
}

// The length of "addcontN" when path is in a DLC's folder (addcont followed by digits, then '/'), else 0.
static size_t dlc_folder(const char *path) {
    if (strncmp(path, "addcont", 7)) return 0;
    size_t i = 7;
    while (path[i] >= '0' && path[i] <= '9') i++;
    return i > 7 && path[i] == '/' ? i : 0;
}

static int has_folder(const mp_pack_manifest *m, const char *folder, size_t n) {
    for (size_t i = 0; i < m->n; i++)
        if (dlc_folder(m->v[i].path) == n && !strncmp(m->v[i].path, folder, n)) return 1;
    return 0;
}

// The DLC folders of a that b does not have, each once, into *out.
static int dlc_only_in(const mp_pack_manifest *a, const mp_pack_manifest *b, char ***out, size_t *nout) {
    for (size_t i = 0; i < a->n; i++) {
        size_t n = dlc_folder(a->v[i].path);
        if (!n || (i && dlc_folder(a->v[i - 1].path) == n && !strncmp(a->v[i - 1].path, a->v[i].path, n))) continue;
        if (has_folder(b, a->v[i].path, n)) continue;
        char **v = realloc(*out, (*nout + 1) * sizeof *v);
        if (!v) return -1;
        *out = v;
        if (!(v[*nout] = malloc(n + 1))) return -1;
        memcpy(v[*nout], a->v[i].path, n);
        v[*nout][n] = 0;
        (*nout)++;
    }
    return 0;
}

static int open_one(const char *path, int which, mp_p5z **p, mp_compare_result *r, mp_err *e) {
    if (!mp_p5z_is_file(path)) {
        r->code = "not_p5z";
        r->which = which;
        mp_err_set(e, "%s is not a .p5z", path);
        return -1;
    }
    if (mp_p5z_journal_pending(path)) {
        r->code = "interrupted_append";
        r->which = which;
        mp_err_set(e, "%s has an append that stopped: open it with MaxPack first (verify --quick, say), which puts "
                      "it back as it was",
                   path);
        return -1;
    }
    if (mp_p5z_open(path, p, e) != 0) {
        r->code = "unreadable";
        r->which = which;
        return -1;
    }
    return 0;
}

int mp_compare_p5z(const char *a, const char *b, mp_compare_result *r, mp_err *e) {
    memset(r, 0, sizeof *r);
    mp_p5z *pa = NULL, *pb = NULL;
    int rc = -1;
    if (open_one(a, 1, &pa, r, e) != 0 || open_one(b, 2, &pb, r, e) != 0) goto done;
    const mp_pack_manifest *ma = mp_p5z_manifest(pa), *mb = mp_p5z_manifest(pb);
    if (strcmp(ma->title_id, mb->title_id)) {
        r->code = "other_game";
        mp_err_set(e, "they are two games: %s and %s", ma->title_id[0] ? ma->title_id : "no title ID",
                   mb->title_id[0] ? mb->title_id : "no title ID");
        goto done;
    }
    snprintf(r->title_id, sizeof r->title_id, "%s", mb->title_id);
    snprintf(r->old_version, sizeof r->old_version, "%s", ma->content_version);
    snprintf(r->new_version, sizeof r->new_version, "%s", mb->content_version);
    snprintf(r->title_name, sizeof r->title_name, "%s", mb->title_name[0] ? mb->title_name : ma->title_name);

    size_t i = 0, j = 0, cap = 0;
    while (i < ma->n || j < mb->n) {
        int c = i == ma->n ? 1 : j == mb->n ? -1 : strcmp(ma->v[i].path, mb->v[j].path);
        int st = 0;
        const char *path;
        uint64_t os = 0, ns = 0;
        if (c < 0) {
            st = MP_CMP_REMOVED;
            path = ma->v[i].path;
            os = ma->v[i++].size;
            r->removed_files++;
            r->removed_bytes += os;
        } else if (c > 0) {
            st = MP_CMP_NEW;
            path = mb->v[j].path;
            ns = mb->v[j++].size;
            r->total_bytes += ns;
            r->new_files++;
            r->new_bytes += ns;
        } else {
            path = mb->v[j].path;
            os = ma->v[i].size;
            ns = mb->v[j].size;
            r->total_bytes += ns;
            // the date is not compared: the same bytes are the same file
            if (os != ns || memcmp(ma->v[i].sha, mb->v[j].sha, 32)) {
                st = MP_CMP_CHANGED;
                r->changed_files++;
                r->changed_bytes += ns;
            } else {
                r->same_files++;
            }
            i++;
            j++;
        }
        if (st && add_file(r, &cap, path, st, os, ns) != 0) {
            mp_err_set(e, "out of memory");
            goto done;
        }
    }
    r->update_bytes = r->new_bytes + r->changed_bytes;
    r->mostly_changed = r->update_bytes * 2 > r->total_bytes;
    if (dlc_only_in(mb, ma, &r->dlc_added, &r->ndlc_added) != 0 ||
        dlc_only_in(ma, mb, &r->dlc_removed, &r->ndlc_removed) != 0) {
        mp_err_set(e, "out of memory");
        goto done;
    }
    rc = 0;
done:
    mp_p5z_close(pa);
    mp_p5z_close(pb);
    return rc;
}
