// SPDX-License-Identifier: GPL-3.0-or-later
// add and update (mp_grow.h): the new dump each one makes of a .p5z, for the grow engine.
//   add:    the dump the .p5z was made of, its DLC and the new ones (addcontN/ after its last), with the
//           dlc_emu.ini written again; the game's files are taken from the .p5z itself, never read.
//           A dlc_emu setup the user brings (dlc_emu.ini, *.sprx) goes to the root and fakelib/.
//   update: the new dump given, of the same game in another version, with the DLC the .p5z carries.
//   drop-backups: the dump the .p5z was made of, its dump tool's list without the dump backups.
#include "mp_grow.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_describe.h"
#include "mp_dlc.h"
#include "mp_hash.h"
#include "mp_idx3.h"
#include "mp_p5z_internal.h"
#include "mp_param.h"
#include "mp_platform.h"

static int lower(int c) { return c >= 'A' && c <= 'Z' ? c + 32 : c; }

static int ieq(const char *a, const char *b) {
    for (;; a++, b++) {
        if (lower((unsigned char)*a) != lower((unsigned char)*b)) return 0;
        if (!*a) return 1;
    }
}

static long find_manifest(const mp_p5z *p, const char *path) {
    size_t lo = 0, hi = p->man.n;
    while (lo < hi) {
        size_t mid = lo + (hi - lo) / 2;
        int c = strcmp(p->man.v[mid].path, path);
        if (c == 0) return (long)mid;
        if (c < 0)
            lo = mid + 1;
        else
            hi = mid;
    }
    return -1;
}

static int is_ini(void *ctx, const char *path) {
    (void)ctx;
    return ieq(path, MP_DLC_INI);
}

static int not_ini(void *ctx, const char *path) { return !is_ini(ctx, path); }

// A file taken from the .p5z itself is the one of its manifest: its SHA-256 is known, never read.
static int known_old(void *ctx, const char *path, uint64_t size, uint8_t sha[32]) {
    const mp_p5z *p = ctx;
    long k = find_manifest(p, path);
    if (k < 0 || p->man.v[k].size != size || is_ini(NULL, path)) return 0;
    memcpy(sha, p->man.v[k].sha, 32);
    return 1;
}

static int open_recovered(const char *p5z, mp_p5z **p, mp_grow_result *r, mp_err *e) {
    int what = 0;
    if (mp_p5z_recover(p5z, &what, e) != 0) return -1;
    if (what == MP_RECOVER_BUSY) {
        r->code = "busy";
        mp_err_set(e, MP_P5Z_BUSY_TEXT, p5z);
        return -1;
    }
    return mp_p5z_open(p5z, p, e);
}

// The DLC a .p5z carries, from its dlc_emu.ini (none when it has none). -1 with *code "dlc_has_ini" when
// the ini is not exactly the one MaxPack writes for them (a game's own, written by hand), which add will
// not write again.
static int carried_dlc(mp_p5z *p, mp_dlc_list *have, char **bytes, size_t *nbytes, const char **code, mp_err *e) {
    memset(have, 0, sizeof *have);
    if (bytes) *bytes = NULL;
    if (nbytes) *nbytes = 0;
    mp_source *s = NULL;
    if (mp_p5z_source(p, is_ini, NULL, &s, e) != 0) return -1;
    int rc = 0, ours = 0;
    if (mp_source_count(s) == 1) {
        uint64_t size = mp_source_entry(s, 0)->size;
        char *b = NULL, *again = NULL;
        size_t len = 0;
        rc = -1;
        if (size <= MP_DLC_INI_MAX) {
            if (!(b = malloc((size_t)size + 1))) {
                mp_err_set(e, "out of memory");
            } else if (mp_source_read(s, 0, 0, b, (size_t)size, e) == 0) {
                if (mp_dlc_parse(b, (size_t)size, have) != 0) {
                    mp_err_set(e, "out of memory");
                } else {
                    again = mp_dlc_ini(have->v, have->n, &len);
                    ours = again && len == size && !memcmp(again, b, len);
                    rc = 0;
                }
            }
        } else {
            rc = 0;   // over what dlc_emu reads: not one MaxPack wrote
        }
        if (!rc && !ours) {
            rc = -1;
            *code = "dlc_has_ini";
            mp_err_set(e, "the game has a dlc_emu.ini that MaxPack did not write: MaxPack writes it again for the DLC "
                          "it adds and does not mix two lists; pack the game again with all its DLC (--dlc)");
        }
        free(again);
        if (!rc && bytes) {
            *bytes = b;
            *nbytes = (size_t)size;
            b = NULL;
        }
        free(b);
        if (rc) mp_dlc_list_free(have);
    }
    mp_source_close(s);
    return rc;
}

// ---- update ---------------------------------------------------------------------------------------

// The first segment of path is name (ASCII case aside), with something after it.
static int in_folder(const char *path, const char *name) {
    size_t k = strlen(name);
    for (size_t i = 0; i < k; i++)
        if (lower((unsigned char)path[i]) != lower((unsigned char)name[i])) return 0;
    return path[k] == '/' && path[k + 1];
}

// The DLC the .p5z carries and keeps through an update: its dlc_emu.ini and the folders it lists.
typedef struct {
    const mp_p5z *p;
    const mp_dlc_list *have;
} carried;

static int in_carried_folder(const carried *c, const char *path) {
    for (size_t k = 0; k < c->have->n; k++)
        if (c->have->v[k].data && c->have->v[k].folder[0] && in_folder(path, c->have->v[k].folder)) return 1;
    return 0;
}

static int is_carried(void *ctx, const char *path) {
    const carried *c = ctx;
    if (is_ini(NULL, path)) return 1;
    for (size_t k = 0; k < c->have->n; k++)
        if (c->have->v[k].data && c->have->v[k].folder[0] && in_folder(path, c->have->v[k].folder)) return 1;
    return 0;
}

static int carried_folder_cb(void *ctx, const char *path) { return in_carried_folder(ctx, path); }

// Only what comes from the .p5z itself has its SHA-256 known: the new dump's own files are read.
static int known_carried(void *ctx, const char *path, uint64_t size, uint8_t sha[32]) {
    const carried *c = ctx;
    if (!is_carried(ctx, path)) return 0;
    long k = find_manifest(c->p, path);
    if (k < 0 || c->p->man.v[k].size != size) return 0;
    memcpy(sha, c->p->man.v[k].sha, 32);
    return 1;
}

static long find_ci(mp_source *s, const char *path) {
    long i = mp_source_find(s, path);
    if (i >= 0) return i;
    for (size_t k = 0; k < mp_source_count(s); k++)
        if (ieq(mp_source_entry(s, k)->path, path)) return (long)k;
    return -1;
}

int mp_grow_update(const char *p5z, const char *dump, const mp_grow_opts *o, mp_grow_result *r, mp_err *e) {
    memset(r, 0, sizeof *r);
    mp_p5z *p = NULL;
    mp_source *d = NULL, *dlc = NULL;
    mp_dlc_list have;
    memset(&have, 0, sizeof have);
    const char *code = NULL;
    char *ini = NULL;   // the .p5z's dlc_emu.ini, when its DLC go on with it
    size_t ini_len = 0;
    int rc = -1;
    if (open_recovered(p5z, &p, r, e) != 0) goto done;
    if (mp_source_open_as(dump, MP_OPEN_ANY, &d, e) != 0) goto done;
    // a game: a DLC (a package of additional content, or a folder without an eboot.bin) given by mistake
    // would leave the .p5z with only the DLC
    if (mp_source_is_dlc_package(d) || find_ci(d, "eboot.bin") < 0) {
        const char *why = mp_source_is_dlc_package(d) ? "it is a DLC package" : "it has no eboot.bin";
        code = "not_a_game";
        mp_err_set(e, "the new dump is not a game (%s): a DLC goes in with add", why);
        goto done;
    }
    // the same game (its title ID), in another version
    char id[16] = "", ver[16] = "", name[128] = "";
    long pi = find_ci(d, "sce_sys/param.json");
    if (pi >= 0 && mp_source_entry(d, (size_t)pi)->size <= (1u << 20)) {
        size_t pl = (size_t)mp_source_entry(d, (size_t)pi)->size;
        char *pj = malloc(pl + 1);
        if (pj && mp_source_read(d, (size_t)pi, 0, pj, pl, NULL) == 0) mp_param_read(pj, pl, id, ver, name);
        free(pj);
    }
    if (!p->man.title_id[0] || !id[0]) {
        code = "no_title_id";
        mp_err_set(e, "%s gives no title ID (its sce_sys/param.json has no titleId), so it cannot be told whether "
                      "it is the same game",
                   !p->man.title_id[0] ? p5z : dump);
        goto done;
    }
    if (strcmp(id, p->man.title_id)) {
        code = "other_game";
        mp_err_set(e, "the new dump is another game: it is %s, and the .p5z is %s", id, p->man.title_id);
        goto done;
    }
    if (!strcmp(ver, p->man.content_version)) {
        code = "same_version";
        mp_err_set(e, "the new dump is the version the .p5z has already (%s)", ver[0] ? ver : "no version");
        goto done;
    }
    // its DLC go on with it, unless the new dump brings a dlc_emu.ini of its own (then it says what it has)
    carried c = {p, &have};
    const char *cc = NULL;
    mp_err ce = {{0}};
    int keep_dlc = find_ci(d, MP_DLC_INI) < 0 && carried_dlc(p, &have, &ini, &ini_len, &cc, &ce) == 0 && have.n > 0;
    if (!keep_dlc && !cc && ce.msg[0]) {   // the ini could not be read: not a reason to lose the DLC
        *e = ce;
        goto done;
    }
    if (keep_dlc) {
        for (size_t k = 0; k < mp_source_count(d); k++)
            if (is_carried(&c, mp_source_entry(d, k)->path)) {
                code = "dlc_refused";
                mp_err_set(e, "the new dump has %s, where the .p5z keeps one of its DLC: take it out of the dump",
                           mp_source_entry(d, k)->path);
                goto done;
            }
        if (mp_p5z_source(p, carried_folder_cb, &c, &dlc, e) != 0) goto done;
        // dlc_emu.ini, the same bytes, dated as pack --dlc dates it: the newest of the game's files and the DLC's
        int64_t mtime = 0;
        for (size_t k = 0; k < mp_source_count(d); k++)
            if (mp_source_entry(d, k)->mtime > mtime) mtime = mp_source_entry(d, k)->mtime;
        for (size_t k = 0; k < mp_source_count(dlc); k++)
            if (mp_source_entry(dlc, k)->mtime > mtime) mtime = mp_source_entry(dlc, k)->mtime;
        mp_source *parts[1] = {dlc};
        const char *prefixes[1] = {""};
        mp_source *m = NULL;
        dlc = NULL;   // taken by the merge, with d
        int mr = mp_source_merge(d, parts, prefixes, 1, NULL, MP_DLC_INI, (const uint8_t *)ini, ini_len, mtime, &m, e);
        d = mr == 0 ? m : NULL;
        if (mr != 0) goto done;
    }
    rc = mp_grow_run(p5z, d, keep_dlc ? known_carried : NULL, &c, o, r, e);
    code = r->code;
done:
    if (rc != 0 && code) r->code = code;
    free(ini);
    mp_source_close(dlc);
    mp_source_close(d);
    mp_dlc_list_free(&have);
    mp_p5z_close(p);
    return rc;
}

// ---- add: a dlc_emu setup -------------------------------------------------------------------------

#define EMU_FILE_MAX (64u << 20)   // a .sprx is tens of KiB: anything this big is not one

// A file of a dlc_emu setup: where it goes in the game, and its bytes (read whole: they are small).
typedef struct {
    char dest[300];      // "dlc_emu.ini" or "fakelib/<name>.sprx"
    char game[300];      // the path of the file the game has there (any case), when it has one
    const char *src;     // where it was given (for messages)
    char *src_own;       // src, when made here
    uint8_t *bytes;
    size_t len;
    int64_t mtime;
    int same;            // the game has these bytes there already: nothing to do
    int replaced;        // the game has another file there, which this one replaces
} emu_file;

typedef struct {
    emu_file *v;
    size_t n, cap;
} emu_list;

static void emu_free(emu_list *l) {
    for (size_t k = 0; k < l->n; k++) {
        free(l->v[k].bytes);
        free(l->v[k].src_own);
    }
    free(l->v);
    memset(l, 0, sizeof *l);
}

static const char *base_name(const char *path) {
    const char *b = path;
    for (const char *c = path; *c; c++)
        if (*c == '/' || *c == '\\') b = c + 1;
    return b;
}

static int is_sprx(const char *name) {
    size_t k = strlen(name);
    return k > 5 && ieq(name + k - 5, ".sprx");
}

static char *join(const char *dir, const char *name) {
    size_t a = strlen(dir), b = strlen(name);
    char *p = malloc(a + b + 2);
    if (!p) return NULL;
    memcpy(p, dir, a);
    p[a] = '/';
    memcpy(p + a + 1, name, b + 1);
    return p;
}

// Reads the file at src whole and lists it to go to dest. Two files for one place: the same bytes are
// one, others stop it ("emu_twice").
static int emu_add(emu_list *l, const char *dest, const char *src, char *src_own, const char **code, mp_err *e) {
    uint64_t size = 0;
    int64_t mtime = 0;
    if (mp_stat(src, &size, &mtime) != 0) {
        free(src_own);
        mp_err_set(e, "cannot read %s", src);
        return -1;
    }
    if (size > EMU_FILE_MAX || (ieq(dest, MP_DLC_INI) && size > MP_DLC_INI_MAX)) {
        if (ieq(dest, MP_DLC_INI)) *code = "emu_ini_bad";
        mp_err_set(e, "%s is too big to be a file of dlc_emu", src);
        free(src_own);
        return -1;
    }
    uint8_t *b = malloc((size_t)size + 1);
    mp_file *f = NULL;
    size_t got = 0;
    int rc = -1;
    if (!b) {
        mp_err_set(e, "out of memory");
    } else if (mp_file_open_read(src, &f, e) == 0) {
        if (mp_file_pread(f, b, (size_t)size, 0, &got, e) == 0) {
            if (got == size)
                rc = 0;
            else
                mp_err_set(e, "%s changed while it was read", src);
        }
        mp_file_close(f);
    }
    if (rc) {
        free(b);
        free(src_own);
        return -1;
    }
    for (size_t k = 0; k < l->n; k++) {
        if (!ieq(l->v[k].dest, dest)) continue;
        int dup = l->v[k].len == size && !memcmp(l->v[k].bytes, b, (size_t)size);
        free(b);
        if (dup) {
            free(src_own);
            return 0;
        }
        *code = "emu_twice";
        mp_err_set(e, "%s and %s are two different files for the game's %s: give only one", l->v[k].src, src, dest);
        free(src_own);
        return -1;
    }
    if (l->n == l->cap) {
        size_t cap = l->cap ? l->cap * 2 : 8;
        emu_file *v = realloc(l->v, cap * sizeof *v);
        if (!v) {
            free(b);
            free(src_own);
            mp_err_set(e, "out of memory");
            return -1;
        }
        l->v = v;
        l->cap = cap;
    }
    emu_file *x = &l->v[l->n++];
    memset(x, 0, sizeof *x);
    snprintf(x->dest, sizeof x->dest, "%s", dest);
    x->src = src_own ? src_own : src;
    x->src_own = src_own;
    x->bytes = b;
    x->len = (size_t)size;
    x->mtime = mtime;
    return 0;
}

// The file at path, by its name: dlc_emu.ini to the root, a .sprx to fakelib/. 1 if it is one of them.
static int emu_file_of(emu_list *l, const char *path, char *own, const char **code, mp_err *e) {
    const char *name = base_name(path);
    char dest[300];
    if (ieq(name, MP_DLC_INI))
        snprintf(dest, sizeof dest, "%s", MP_DLC_INI);
    else if (is_sprx(name) && strlen(name) < sizeof dest - 9)
        snprintf(dest, sizeof dest, "fakelib/%s", name);
    else {
        free(own);
        return 0;
    }
    return emu_add(l, dest, path, own, code, e) == 0 ? 1 : -1;
}

typedef struct {
    emu_list *l;
    const char *dir;
    const char **code;
    mp_err *e;
    int found, failed;
    int in_fakelib;      // listing its fakelib/: only .sprx
    char fakelib[300];   // its fakelib/ folder, in the case it has
} emu_walk;

static int emu_list_cb(void *ctx, const char *name, int is_dir, uint64_t size) {
    (void)size;
    emu_walk *w = ctx;
    if (is_dir) {
        if (ieq(name, "fakelib")) snprintf(w->fakelib, sizeof w->fakelib, "%s", name);
        return 0;
    }
    if (!is_sprx(name) && (w->in_fakelib || !ieq(name, MP_DLC_INI))) return 0;
    char *path = join(w->dir, name);
    if (!path) {
        mp_err_set(w->e, "out of memory");
        w->failed = 1;
        return 1;
    }
    int got = emu_file_of(w->l, path, path, w->code, w->e);
    if (got < 0) {
        w->failed = 1;
        return 1;
    }
    w->found += got;
    return 0;
}

// A folder that is not a DLC (no sce_sys/param.json) with dlc_emu.ini or .sprx at its top or in its fakelib/:
// those go in. 1 if it is one, 0 if not (it goes as a DLC), -1 on failure.
static int emu_folder(emu_list *l, const char *dir, const char **code, mp_err *e) {
    char *pj = join(dir, "sce_sys/param.json");
    if (!pj) {
        mp_err_set(e, "out of memory");
        return -1;
    }
    int dlc = mp_path_kind(pj) == 1;
    free(pj);
    if (dlc) return 0;
    emu_walk w = {l, dir, code, e, 0, 0, 0, ""};
    if (mp_dir_list(dir, emu_list_cb, &w, e) != 0 && !w.failed) return 0;
    if (w.failed) return -1;
    if (w.fakelib[0]) {
        char *sub = join(dir, w.fakelib);
        if (!sub) {
            mp_err_set(e, "out of memory");
            return -1;
        }
        w.dir = sub;
        w.in_fakelib = 1;
        mp_dir_list(sub, emu_list_cb, &w, e);   // only its .sprx count: a folder in it is not looked into
        free(sub);
        if (w.failed) return -1;
    }
    return w.found > 0;
}

// Splits what add is given into the files of a dlc_emu setup (l) and DLC (real[0..*nreal)).
static int emu_split(const char *const *paths, size_t n, emu_list *l, const char **real, size_t *nreal,
                     const char **code, mp_err *e) {
    *nreal = 0;
    for (size_t k = 0; k < n; k++) {
        int kind = mp_path_kind(paths[k]), got = 0;
        if (kind == 1) got = emu_file_of(l, paths[k], NULL, code, e);
        if (kind == 2) got = emu_folder(l, paths[k], code, e);
        if (got < 0) return -1;
        if (!got) real[(*nreal)++] = paths[k];
    }
    return 0;
}

static long find_manifest_ci(const mp_p5z *p, const char *path) {
    long k = find_manifest(p, path);
    if (k >= 0) return k;
    for (size_t i = 0; i < p->man.n; i++)
        if (ieq(p->man.v[i].path, path)) return (long)i;
    return -1;
}

// What the folders of the DLC in l hold in the game: one whose folder is empty has no data (mp_dlc_sizes).
static int game_sizes(const mp_p5z *p, mp_dlc_list *l, mp_err *e) {
    mp_cfile *files = malloc((p->man.n ? p->man.n : 1) * sizeof *files);
    if (!files) {
        mp_err_set(e, "out of memory");
        return -1;
    }
    for (size_t i = 0; i < p->man.n; i++) {
        files[i].path = p->man.v[i].path;
        files[i].size = p->man.v[i].size;
    }
    mp_dlc_sizes(l, files, p->man.n);
    mp_dlc_empty_are_licenses(l);
    free(files);
    return 0;
}

// A dlc_emu.ini of the user's in place of the game's must still list each DLC with files of its own that the
// game's lists, in the same folder: else those files would stay in the .p5z with nothing to show them
// ("emu_drops_dlc"). A DLC whose folder holds no bytes has none to lose. 0 when it does.
static int ini_drops_dlc(mp_p5z *p, const emu_file *x, const char **code, mp_err *e) {
    mp_source *s = NULL;
    if (mp_p5z_source(p, is_ini, NULL, &s, e) != 0) return -1;
    int rc = 0;
    if (mp_source_count(s) == 1 && mp_source_entry(s, 0)->size <= MP_DLC_INI_MAX) {
        size_t size = (size_t)mp_source_entry(s, 0)->size;
        char *b = malloc(size + 1);
        mp_dlc_list old, mine;
        memset(&old, 0, sizeof old);
        memset(&mine, 0, sizeof mine);
        rc = -1;
        if (!b) {
            mp_err_set(e, "out of memory");
        } else if (mp_source_read(s, 0, 0, b, size, e) == 0) {
            if (mp_dlc_parse(b, size, &old) != 0 || mp_dlc_parse((const char *)x->bytes, x->len, &mine) != 0) {
                mp_err_set(e, "out of memory");
            } else if (game_sizes(p, &old, e) != 0) {
                // out of memory, said
            } else {
                rc = 0;
                for (size_t k = 0; k < old.n && !rc; k++) {
                    if (!old.v[k].data || !old.v[k].folder[0]) continue;
                    int kept = 0;
                    for (size_t j = 0; j < mine.n && !kept; j++)
                        kept = mine.v[j].data && ieq(mine.v[j].folder, old.v[k].folder);
                    if (!kept) {
                        rc = -1;
                        *code = "emu_drops_dlc";
                        mp_err_set(e, "the game's dlc_emu.ini lists %s, with its files in %s/, and %s does not: those "
                                      "files would be left with nothing to show them; nothing was changed",
                                   old.v[k].content_id, old.v[k].folder, x->src);
                    }
                }
            }
        }
        free(b);
        mp_dlc_list_free(&old);
        mp_dlc_list_free(&mine);
    }
    mp_source_close(s);
    return rc;
}

// What of the .p5z goes on into the new dump: all but its dlc_emu.ini when DLC are added (MaxPack writes it
// again), and but the files a dlc_emu setup replaces.
typedef struct {
    const mp_p5z *p;
    const emu_list *l;
    int drop_ini;
} add_ctx;

static int add_keeps(void *ctx, const char *path) {
    const add_ctx *c = ctx;
    if (c->drop_ini && is_ini(NULL, path)) return 0;
    for (size_t k = 0; k < c->l->n; k++)
        if (c->l->v[k].replaced && !strcmp(c->l->v[k].game, path)) return 0;
    return 1;
}

// The game's own files are known; the ones a dlc_emu setup puts in are read.
static int known_add(void *ctx, const char *path, uint64_t size, uint8_t sha[32]) {
    const add_ctx *c = ctx;
    for (size_t k = 0; k < c->l->n; k++)
        if (!c->l->v[k].same && ieq(c->l->v[k].dest, path)) return 0;
    return known_old((void *)c->p, path, size, sha);
}

int mp_grow_add(const char *p5z, const char *const *dlc, size_t n, const mp_grow_opts *o, mp_grow_result *r, mp_err *e) {
    memset(r, 0, sizeof *r);
    if (!n) {
        mp_err_set(e, "no DLC to add");
        return -1;
    }
    mp_p5z *p = NULL;
    mp_source *game = NULL;
    mp_dlc_list have, added;
    memset(&have, 0, sizeof have);
    memset(&added, 0, sizeof added);
    emu_list emu;
    memset(&emu, 0, sizeof emu);
    const char *code = NULL;
    const char **real = calloc(n, sizeof *real);
    size_t nreal = 0;
    unsigned put = 0;
    int rc = -1;
    if (!real) {
        mp_err_set(e, "out of memory");
        goto done;
    }
    if (emu_split(dlc, n, &emu, real, &nreal, &code, e) != 0) goto done;
    // the user's own dlc_emu.ini: one that lists what dlc_emu takes, and not with DLC MaxPack writes one for
    for (size_t k = 0; k < emu.n; k++) {
        if (!ieq(emu.v[k].dest, MP_DLC_INI)) continue;
        if (nreal) {
            code = "emu_with_dlc";
            mp_err_set(e, "%s and DLC to add at once: MaxPack writes the dlc_emu.ini of the DLC it adds and does not "
                          "mix two lists; add the DLC or the dlc_emu.ini, not both", emu.v[k].src);
            goto done;
        }
        mp_dlc_list l;
        if (mp_dlc_parse((const char *)emu.v[k].bytes, emu.v[k].len, &l) != 0) {
            mp_err_set(e, "out of memory");
            goto done;
        }
        size_t listed = l.n;
        mp_dlc_list_free(&l);
        if (!listed) {
            code = "emu_ini_bad";
            mp_err_set(e, "%s lists no DLC that dlc_emu takes", emu.v[k].src);
            goto done;
        }
    }
    if (open_recovered(p5z, &p, r, e) != 0) goto done;
    // against what the game has: the same file stays, another one stops it unless told to replace it
    for (size_t k = 0; k < emu.n; k++) {
        emu_file *x = &emu.v[k];
        long m = find_manifest_ci(p, x->dest);
        if (m < 0) continue;
        uint8_t sha[32];
        mp_sha256 h;
        mp_sha256_init(&h);
        mp_sha256_update(&h, x->bytes, x->len);
        mp_sha256_final(&h, sha);
        if (p->man.v[m].size == x->len && !memcmp(p->man.v[m].sha, sha, 32)) {
            x->same = 1;
            continue;
        }
        if (!o->replace) {
            code = "emu_taken";
            snprintf(r->file, sizeof r->file, "%s", p->man.v[m].path);
            mp_err_set(e, "the game already has its own %s, another file than %s: nothing was changed (replace it "
                          "to put yours in its place)", p->man.v[m].path, x->src);
            goto done;
        }
        if (ieq(x->dest, MP_DLC_INI) && ini_drops_dlc(p, x, &code, e) != 0) goto done;
        x->replaced = 1;
        snprintf(x->game, sizeof x->game, "%s", p->man.v[m].path);
    }
    if (nreal && carried_dlc(p, &have, NULL, NULL, &code, e) != 0) goto done;
    add_ctx c = {p, &emu, nreal > 0};
    if (mp_p5z_source(p, add_keeps, &c, &game, e) != 0) goto done;
    if (nreal && mp_dlc_attach_ex(&game, have.v, have.n, real, nreal, &added, &code, e) != 0) goto done;   // takes game
    for (size_t k = 0; k < emu.n; k++) {
        emu_file *x = &emu.v[k];
        if (x->same) continue;
        // the new file under the name the game had for it, when it replaces one
        mp_source *m = NULL;
        int mr = mp_source_merge(game, NULL, NULL, 0, NULL, x->replaced ? x->game : x->dest, x->bytes, x->len,
                                 x->mtime, &m, e);
        game = mr == 0 ? m : NULL;   // taken by the merge
        if (mr != 0) goto done;
        if (x->replaced) snprintf(x->dest, sizeof x->dest, "%s", x->game);
        put++;
    }
    mp_grow_opts g = *o;
    g.force = 1;                  // however much the DLC take, the game is still the one it was
    g.leave_out_leftovers = 0;    // what the game left out when packed is not in the .p5z either
    rc = mp_grow_run(p5z, game, known_add, &c, &g, r, e);
    code = r->code;
    r->emu_files = put;
    for (size_t k = 0; k < added.n; k++) {
        if (added.v[k].data) {
            r->dlc_data++;
            r->dlc_bytes += added.v[k].bytes;
        } else {
            r->dlc_license++;
        }
    }
done:
    if (rc != 0 && code) r->code = code;
    mp_source_close(game);
    mp_dlc_list_free(&have);
    mp_dlc_list_free(&added);
    emu_free(&emu);
    free((void *)real);
    mp_p5z_close(p);
    return rc;
}

// ---- drop-backups --------------------------------------------------------------------------------

#define DUMP_LIST "ampr_emu.index"
#define DUMP_LIST_MAX (512u << 20)

// The dump tool's list in the manifest: its record (the original MaxPack's own list replaces), by its path.
typedef struct {
    const mp_p5z *p;
    const char *path;
} drop_ctx;

static int is_list(void *ctx, const char *path) { return !strcmp(path, ((const drop_ctx *)ctx)->path); }
static int not_list(void *ctx, const char *path) { return !is_list(ctx, path); }

// The game's files are known; the list, which changes, is not.
static int known_drop(void *ctx, const char *path, uint64_t size, uint8_t sha[32]) {
    const drop_ctx *c = ctx;
    if (is_list(ctx, path)) return 0;
    return known_old((void *)c->p, path, size, sha);
}

// The bytes of the file of the source s (malloc), at most max.
static int read_whole(mp_source *s, size_t i, uint64_t max, uint8_t **out, size_t *len, mp_err *e) {
    uint64_t size = mp_source_entry(s, i)->size;
    *out = NULL;
    *len = 0;
    if (size > max) {
        mp_err_set(e, "%s is too large", mp_source_entry(s, i)->path);
        return -1;
    }
    uint8_t *b = malloc((size_t)size + 1);
    if (!b) {
        mp_err_set(e, "out of memory");
        return -1;
    }
    if (mp_source_read(s, i, 0, b, (size_t)size, e) != 0) {
        free(b);
        return -1;
    }
    *out = b;
    *len = (size_t)size;
    return 0;
}

int mp_grow_drop_backups(const char *p5z, const mp_grow_opts *o, mp_grow_result *r, mp_err *e) {
    memset(r, 0, sizeof *r);
    mp_p5z *p = NULL;
    mp_source *list = NULL, *game = NULL;
    mp_complete c;
    memset(&c, 0, sizeof c);
    uint8_t *old = NULL, *fresh = NULL;
    size_t old_len = 0, fresh_len = 0, removed = 0;
    int rc = -1;
    if (open_recovered(p5z, &p, r, e) != 0) goto done;
    // the dump backups as the completeness of the .p5z counts them: the same rows Details lists
    if (mp_complete_p5z(p, &c, e) != 0) goto done;
    long at = -1;
    for (size_t i = 0; i < p->man.n && at < 0; i++)
        if ((p->man.v[i].flags & MP_MANIFEST_REPLACED) && ieq(p->man.v[i].path, DUMP_LIST)) at = (long)i;
    drop_ctx dc = {p, at >= 0 ? p->man.v[at].path : DUMP_LIST};
    if (at >= 0 && c.nbackup) {
        if (mp_p5z_source(p, is_list, &dc, &list, e) != 0) goto done;
        if (mp_source_count(list) != 1) {
            mp_err_set(e, "invalid .p5z: its %s is not in it", DUMP_LIST);
            goto done;
        }
        if (read_whole(list, 0, DUMP_LIST_MAX, &old, &old_len, e) != 0) goto done;
        mp_err why = {{0}};
        if (mp_idx3_drop_rows(old, old_len, (const char *const *)c.backup_paths, c.nbackup, &fresh, &fresh_len, &removed,
                              &why) != 0) {
            mp_err_set(e, "the dump tool's list (%s) cannot be written again without its dump backups: %s", DUMP_LIST,
                       why.msg);
            goto done;
        }
    }
    if (!removed) {   // none: nothing is written
        r->nothing = 1;
        r->p5z_size = p->size;
        r->grown = p->grown;
        for (size_t i = 0; i < p->nfiles; i++) r->volumes += p->files[i].role == MP_ROLE_VOLUME;
        rc = mp_p5z_unused(p, &r->unused_bytes, e);
        goto done;
    }
    // the dump as it was, its list without them, with the date it had
    if (mp_p5z_source(p, not_list, &dc, &game, e) != 0) goto done;
    mp_source *m = NULL;
    int mr = mp_source_merge(game, NULL, NULL, 0, NULL, dc.path, fresh, fresh_len, p->man.v[at].mtime, &m, e);
    game = mr == 0 ? m : NULL;   // taken by the merge
    if (mr != 0) goto done;
    mp_grow_opts g = *o;
    g.force = 1;                 // the game is the one it was
    g.leave_out_leftovers = 0;   // what the .p5z holds stays in it
    g.keep_loose = NULL;
    g.nkeep = 0;
    rc = mp_grow_run(p5z, game, known_drop, &dc, &g, r, e);
    if (rc == 0) r->backups_removed = removed;
done:
    mp_source_close(list);
    mp_source_close(game);
    mp_complete_free(&c);
    free(old);
    free(fresh);
    mp_p5z_close(p);
    return rc;
}
