// SPDX-License-Identifier: GPL-3.0-or-later
// pack --pkg (mp_pkg_pack.h): the original files of a game, from any source mp_originals.h reads, through the
// package's rules (mp_pkg_rules.h) into the package writer (mp_pkg_out.h). Every refusal comes before the output is
// created: here, or in mp_pkg_out_open before it creates it (a game whose layout map would be refused); the writer then
// takes the files in the inner image's order, those read whole from their bytes and the others streamed from the
// source once, and reads the package back. An executable that is a fake SELF already reaches it with the package's
// content ID in its NPDRM block, as ps5upload's builds write it (fself.rs). The writer borrows the files' paths (the
// source's) and bytes until mp_pkg_out_close, so the source closes after it. The PC's only (mp_cancel_check,
// mp_progress).
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_fpkg.h"
#include "mp_hash.h"
#include "mp_import.h"
#include "mp_json.h"
#include "mp_maximg.h"
#include "mp_originals.h"
#include "mp_param.h"
#include "mp_pfs_fmt.h"
#include "mp_pkg_cnt.h"
#include "mp_pkg_inner.h"
#include "mp_pkg_out.h"
#include "mp_pkg_pack.h"
#include "mp_pkg_playgo.h"
#include "mp_pkg_rules.h"
#include "mp_platform.h"
#include "mp_source_impl.h"   // the package reader's limits: MP_IMAGE_MAX_ENTRIES, MP_FPKG_MAX_DIR

#define PIECE (4u << 20)
#define WHOLE_ONE (256ull << 20)   // a file read whole before the stream (D12)
#define WHOLE_ALL (1ull << 30)     // all of them
#define GIB (1ull << 30)
#define CEILING_13 (450ull * GIB)   // the package plus acSizeInGib, on 13.00-13.60 (ps5upload package_limit.rs)
#define ELF_LISTED 10               // plain ELFs named in the message

#define PARAM "sce_sys/param.json"
#define KEYSTONE "sce_sys/keystone"
#define LICENCE "sce_sys/license.dat"
#define OLD_CHUNK "sce_sys/playgo-chunk.dat"
#define OLD_SCENARIO "sce_sys/playgo-scenario.json"

int mp_pkg_image_name_ok(const char *path) { return mp_maximg_name_ok(path, ".pkg", MP_PKG_STEM_MAX); }

// What a run holds; freed by done().
typedef struct {
    const char *src;
    mp_pkg_pack_result *r;
    mp_p5z *p5z;
    mp_source *s;
    mp_sums sums;
    mp_original *it, *kept;   // the originals; those that go in
    size_t n, nk;
    size_t skipped;           // the originals gather went through and did not give (mp_originals_gather's *skipped)
    uint8_t **whole;          // kept[k]'s bytes when read whole, else NULL
    uint8_t *param;           // the package's param.json (rewritten)
    size_t param_len;
    uint8_t *old_chunk, *old_scen;   // the game's own PlayGo files, for the counts
    size_t chunk_len, scen_len;
    uint64_t whole_bytes;     // read whole so far
    const char **paths;       // kept[k].path
    const char *cid;          // the package's content ID, once known
    mp_pkg_file *pf;
    size_t npf;               // nk, plus the holders of a kept PlayGo layout
    char (*holders)[MP_PKG_PLAYGO_HOLDER_NAME];
    uint8_t *zeros;           // what every holder holds
    uint8_t *buf;
    mp_pkg_out *w;
} run;

// The source stopped a read: a packed game's damaged packs say so (mp_import_explain), anything else keeps e.
static int source_failed(run *x, mp_err *e) {
    if (!mp_cancelled()) x->r->code = mp_import_explain(x->s, x->src, e);
    return -1;
}

static long find_kept(const run *x, const char *path) {
    for (size_t k = 0; k < x->nk; k++)
        if (!strcmp(x->kept[k].path, path)) return (long)k;
    return -1;
}

static const mp_original *find_original(const run *x, const char *path) {
    for (size_t k = 0; k < x->n; k++)
        if (!strcmp(x->it[k].path, path)) return &x->it[k];
    return NULL;
}

// The bytes of o, read whole (D12: at most WHOLE_ONE, and WHOLE_ALL with those read before), checked against its
// record of maxpack.sums. 0, or -1 with e (and the code) set.
static int read_whole(run *x, const mp_original *o, uint8_t **out, size_t *len, mp_err *e) {
    uint64_t size = mp_source_entry(x->s, o->i)->size;
    *out = NULL;
    *len = 0;
    if (size > WHOLE_ONE) {
        x->r->code = "bad_input";
        mp_err_set(e, "%s is %llu bytes: a file the package carries in its header may be 256 MiB at most", o->path,
                   (unsigned long long)size);
        return -1;
    }
    if (x->whole_bytes + size > WHOLE_ALL) {
        x->r->code = "bad_input";
        mp_err_set(e, "the files the package carries in its header pass 1 GiB in all at %s", o->path);
        return -1;
    }
    uint8_t *b = malloc(size ? (size_t)size : 1);
    if (!b) {
        mp_err_set(e, "out of memory");
        return -1;
    }
    for (uint64_t off = 0; off < size;) {
        size_t k = size - off < PIECE ? (size_t)(size - off) : PIECE;
        if (mp_cancel_check(e) != 0) {
            free(b);
            return -1;
        }
        if (mp_source_read(x->s, o->i, off, b + off, k, e) != 0) {
            free(b);
            return source_failed(x, e);
        }
        off += k;
    }
    if (o->want) {
        uint8_t sha[32];
        mp_sha256 h;
        mp_sha256_init(&h);
        mp_sha256_update(&h, b, (size_t)size);
        mp_sha256_final(&h, sha);
        if (memcmp(sha, o->want->sha, 32) != 0) {
            free(b);
            x->r->code = "bad_input";
            return mp_originals_mismatch(o->path, e);
        }
    }
    x->whole_bytes += size;
    *out = b;
    *len = (size_t)size;
    return 0;
}

// D4: what the package leaves out of the originals, in order: mp_pkg_excluded, then an Unreal game's Saved/ tree
// (the source's own exclusions, mp_import's, are made already). x->kept and x->nk; r->left_out, every file of the
// source the package does not carry: those, and the originals gather did not give (x->skipped: what a MaxPack image
// does not give back that the package leaves out anyway, and the leftovers left out).
static int leave_out(run *x, mp_err *e) {
    x->kept = malloc((x->n ? x->n : 1) * sizeof *x->kept);
    x->paths = malloc((x->n ? x->n : 1) * sizeof *x->paths);
    if (!x->kept || !x->paths) {
        mp_err_set(e, "out of memory");
        return -1;
    }
    x->nk = 0;
    for (size_t k = 0; k < x->n; k++)
        if (!mp_pkg_excluded(x->it[k].path)) x->kept[x->nk++] = x->it[k];
    for (size_t k = 0; k < x->nk; k++) x->paths[k] = x->kept[k].path;
    if (mp_pkg_is_unreal(x->paths, x->nk)) {
        size_t m = 0;
        for (size_t k = 0; k < x->nk; k++)
            if (!mp_pkg_unreal_saved(x->kept[k].path)) x->kept[m++] = x->kept[k];
        x->nk = m;
        for (size_t k = 0; k < x->nk; k++) x->paths[k] = x->kept[k].path;
    }
    x->r->left_out = x->n - x->nk + x->skipped;
    return 0;
}

// D16: a full game, by its param.json (read whole here) and eboot.bin.
static int check_game(run *x, mp_err *e) {
    long p = find_kept(x, PARAM), eboot = find_kept(x, "eboot.bin");
    if (p < 0) {
        x->r->code = "not_a_game";
        mp_err_set(e, "not a game: it has %s", eboot < 0 ? "neither eboot.bin nor sce_sys/param.json"
                                                         : "no sce_sys/param.json");
        return -1;
    }
    size_t len = 0;
    if (read_whole(x, &x->kept[p], &x->whole[p], &len, e) != 0) return -1;
    if (!mp_pkg_is_game(x->whole[p], len, eboot >= 0)) {
        uint32_t type = 0, flags = 0;
        mp_pkg_content_class(x->whole[p], len, eboot >= 0, &type, &flags);
        x->r->code = "not_a_game";
        if (eboot < 0)
            mp_err_set(e, "not a game: it has no eboot.bin (%s); only a full game is made a package",
                       type == 0x21 ? "additional content" : "a patch or other content");
        else
            mp_err_set(e, "not a game: its sce_sys/param.json is an app's (applicationCategoryType is not 0); only "
                          "a full game is made a package");
        return -1;
    }
    return 0;
}

// D15: every name at once, as an .ffpfs takes them ("bad_names"). A folder too big for one is left to too_big(),
// which measures it as the package lays it out.
static int check_names(run *x, mp_err *e) {
    mp_exfat_bad *bad = NULL;
    size_t nbad = 0;
    if (mp_pfs_check_names(x->paths, x->nk, &bad, &nbad, e) != 0) return -1;
    mp_exfat_bad *named = malloc((nbad ? nbad : 1) * sizeof *named);
    int rc = 0;
    if (!named) {
        mp_err_set(e, "out of memory");
        rc = -1;
    } else {
        size_t m = 0;
        for (size_t k = 0; k < nbad; k++)
            if (strcmp(bad[k].why, "folder_too_big") != 0) named[m++] = bad[k];
        if (m) {
            x->r->code = "bad_names";
            rc = mp_maximg_refuse_names(named, m, "a package's PFS", e);
        }
    }
    free(named);
    mp_exfat_bad_free(bad, nbad);
    return rc;
}

// D12: the files the package carries in its header (every one whose role is not MP_PKG_IMAGE: param.json, the art,
// the licence pair, the NP and trophy files) and the game's own PlayGo files, before they are left out.
static int read_header_files(run *x, mp_err *e) {
    for (size_t k = 0; k < x->nk; k++) {
        if (x->whole[k] || mp_pkg_cnt_role(x->kept[k].path) == MP_PKG_IMAGE) continue;
        size_t len = 0;
        if (read_whole(x, &x->kept[k], &x->whole[k], &len, e) != 0) return -1;
    }
    const mp_original *c = find_original(x, OLD_CHUNK), *sc = find_original(x, OLD_SCENARIO);
    if (c && read_whole(x, c, &x->old_chunk, &x->chunk_len, e) != 0) return -1;
    if (sc && read_whole(x, sc, &x->old_scen, &x->scen_len, e) != 0) return -1;
    return 0;
}

// A game with more than one play mode keeps its own PlayGo chunks and modes (mp_pkg_playgo_own): a holder of zeros
// for each chunk past 0 joins the files. Its chunk count, or 0 when the tables are generated; -1 with e.
static int keep_layout(run *x, mp_err *e) {
    const char *why = NULL;
    const uint16_t chunks = mp_pkg_playgo_own(x->old_scen, x->scen_len, x->old_chunk, x->chunk_len, x->paths, x->nk, &why);
    x->npf = x->nk;
    if (why) fprintf(stderr, "PlayGo: the game's play modes are not kept: %s; packaging one\n", why);
    if (!chunks) return 0;
    fprintf(stderr, "PlayGo: keeping the game's own play modes and %u chunks\n", (unsigned)chunks);
    if (chunks == 1) return chunks;
    mp_pkg_file *pf = realloc(x->pf, (x->nk + chunks) * sizeof *pf);
    if (pf) x->pf = pf;
    x->holders = malloc(chunks * sizeof *x->holders);
    x->zeros = calloc(MP_PKG_PLAYGO_HOLDER_LEN, 1);
    if (!pf || !x->holders || !x->zeros) {
        mp_err_set(e, "out of memory");
        return -1;
    }
    for (unsigned k = 1; k < chunks; k++) {
        mp_pkg_playgo_holder(k, x->holders[k]);
        x->pf[x->npf++] = (mp_pkg_file){x->holders[k], MP_PKG_PLAYGO_HOLDER_LEN, 0, 0, x->zeros};
    }
    return chunks;
}

// D6: param.json as the console needs it, and the content ID, from the size and count of the files that go in.
static int rewrite_param(run *x, char cid[37], uint32_t *version, mp_err *e) {
    long p = find_kept(x, PARAM);
    uint64_t unpacked = 0;
    for (size_t k = 0; k < x->nk; k++)
        if ((long)k != p) unpacked += mp_source_entry(x->s, x->kept[k].i)->size;
    size_t len = (size_t)mp_source_entry(x->s, x->kept[p].i)->size;
    // the count is every file that goes in, param.json included (ps5upload build.rs: files.len())
    if (mp_pkg_param_rewrite(x->whole[p], len, unpacked, x->nk, &x->param, &x->param_len, cid, version, e) != 0) {
        x->r->code = "bad_input";
        return -1;
    }
    return 0;
}

// D10: the game's own licence, for the package's content ID.
static int check_licence(run *x, const char *cid, mp_err *e) {
    long l = find_kept(x, LICENCE);
    size_t len = l < 0 ? 0 : (size_t)mp_source_entry(x->s, x->kept[l].i)->size;
    if (l >= 0 && mp_pkg_licence_ok(x->whole[l], len, cid)) return 0;
    x->r->code = "no_licence";
    if (l < 0)
        mp_err_set(e, "the game has no %s: a package needs the game's own licence, which MaxPack does not make",
                   LICENCE);
    else
        mp_err_set(e, "the game's %s is not a licence for its content ID, %s (sce_sys/param.json's contentId): a "
                      "package needs the game's own",
                   LICENCE, cid);
    return -1;
}

// Ruling 13, D15: the tree as the package lays it out, refused ("too_big") when the format cannot hold it (1 TiB,
// a folder past 2 GiB) or the engine's package reader would not take it back: more files and folders below uroot than
// MP_IMAGE_MAX_ENTRIES, a folder whose entries (padded to whole 64 KiB blocks, its inode's size) pass
// MP_FPKG_MAX_DIR (mp_source_fpkg.c).
static int check_size(run *x, mp_err *e) {
    mp_pkg_in_file *in = malloc((x->npf ? x->npf : 1) * sizeof *in);
    if (!in) {
        mp_err_set(e, "out of memory");
        return -1;
    }
    size_t m = 0;
    for (size_t k = 0; k < x->npf; k++) {
        int role = mp_pkg_cnt_role(x->pf[k].path);
        if (role == MP_PKG_IMAGE || role == MP_PKG_BOTH) in[m++] = (mp_pkg_in_file){x->pf[k].path, x->pf[k].size, 0, 0};
    }
    mp_pkg_inner *p = NULL;
    mp_err pe = {{0}};
    int rc = mp_pkg_inner_plan(in, m, 0, &p, &pe);
    free(in);
    if (rc != 0) {
        if (!strcmp(pe.msg, "out of memory")) {
            mp_err_set(e, "out of memory");
            return -1;
        }
        x->r->code = "too_big";
        mp_err_set(e, "a package cannot hold this game: %s", pe.msg);
        return -1;
    }
    uint32_t entries = mp_pkg_inner_content_inodes(p);
    if (entries > MP_IMAGE_MAX_ENTRIES) {
        x->r->code = "too_big";
        mp_err_set(e, "the game has %u files and folders; a package MaxPack can read back holds at most %u", entries,
                   MP_IMAGE_MAX_ENTRIES);
        rc = -1;
    }
    mp_pkg_inner_dir d;
    for (size_t j = 0; rc == 0 && mp_pkg_inner_dir_of(p, j, &d) == 0; j++) {
        if (d.bytes <= MP_FPKG_MAX_DIR) continue;   // its inode's size rounds up to 64 KiB, as MP_FPKG_MAX_DIR does
        x->r->code = "too_big";
        mp_err_set(e, "the folder %.*s has too many entries (%llu bytes of them): a package MaxPack can read back "
                      "takes at most 256 MiB in one folder",
                   j ? (int)d.namelen : 5, j ? d.name : "uroot", (unsigned long long)d.bytes);
        rc = -1;
    }
    mp_pkg_inner_free(p);
    return rc;
}

// plan.rs is_module_header: a PS5 or PS4 SELF (fake-signed or genuine) or a plain ELF.
static int is_module(const uint8_t h[4]) {
    return !memcmp(h, "\x7F" "ELF", 4) || !memcmp(h, "\x54\x14\xF5\xEE", 4) || !memcmp(h, "\x4F\x15\x3D\x1D", 4) ||
           !memcmp(h, "SCE\0", 4);
}

// The first 4 bytes of every file of 4 bytes or more: the inode's module flag (plan.rs mark_modules), and D5, an
// executable that is a plain ELF ("unsigned_executables", every one on stderr, the first ELF_LISTED in e).
static int read_heads(run *x, mp_err *e) {
    size_t nelf = 0, shown = 0, at = 0;
    char list[400];
    list[0] = 0;
    for (size_t k = 0; k < x->nk; k++) {
        if (x->pf[k].size < 4) continue;
        uint8_t h[4];
        if (x->pf[k].bytes) {   // read whole (param.json: the package's own)
            memcpy(h, x->pf[k].bytes, 4);
        } else {
            if (mp_cancel_check(e) != 0) return -1;
            if (mp_source_read(x->s, x->kept[k].i, 0, h, 4, e) != 0) return source_failed(x, e);
        }
        x->pf[k].module = (uint8_t)is_module(h);
        if (!mp_pkg_is_plain_elf(x->kept[k].path, h)) continue;
        fprintf(stderr, "plain ELF: %s\n", x->kept[k].path);
        if (shown < ELF_LISTED && at + 2 + strlen(x->kept[k].path) < sizeof list) {
            at += (size_t)snprintf(list + at, sizeof list - at, "%s%s", shown ? ", " : "", x->kept[k].path);
            shown++;
        }
        nelf++;
    }
    if (!nelf) return 0;
    char more[48] = "";
    if (shown < nelf) snprintf(more, sizeof more, " and %zu more", nelf - shown);
    x->r->code = "unsigned_executables";
    mp_err_set(e, "%zu executable%s of the game %s a plain ELF, not signed (a SELF), which an installed package "
                  "cannot start: %s%s",
               nelf, nelf == 1 ? "" : "s", nelf == 1 ? "is" : "are", list, more);
    return -1;
}

// The package's content ID in an executable that is a fake SELF already, as ps5upload's default build writes it since
// its 12.6.39 (a dump's are zeros): ported from fself.rs of phantomptr/ps5upload (GPL-3.0-or-later) at 0341b87,
// restamps and stamp, as its build.rs applies them through wrap_with. b[0..n) are the first bytes of kept[k] (the whole
// file, or the stream's first piece: a SELF header is at most 64 KiB, so it is in there when the file holds it); where
// the content ID goes, or 0 when kept[k] is left as it is: not an executable by its name (D5's), not a fake SELF in
// make_fself's header (a Sony-signed SELF and make_fself's newer header among them: mp_pkg_fself_content_id_at), or
// one that names the package's already. Its first MP_PKG_CID_PREFIX bytes go there; nothing else changes. ps5upload
// takes at most 4096 executables (MAX_EXECUTABLES); a game has a few dozen, and here every one is looked at.
static size_t content_id_at(const run *x, size_t k, const uint8_t *b, size_t n) {
    if (!x->cid || !mp_pkg_is_executable(x->kept[k].path)) return 0;
    size_t at = mp_pkg_fself_content_id_at(b, n, x->pf[k].size);
    return at && memcmp(b + at, x->cid, MP_PKG_CID_PREFIX) != 0 ? at : 0;
}

static void set_content_id(run *x, uint8_t *b, size_t at) {
    memcpy(b + at, x->cid, MP_PKG_CID_PREFIX);
    x->r->content_id_set++;
}

// param.json's acSizeInGib (the add-on space the game keeps), at the top level or under addcont, a number or a
// string of digits; 0 when it gives none.
static uint64_t ac_size_gib(const uint8_t *p, size_t n) {
    while (n >= 3 && p[0] == 0xEF && p[1] == 0xBB && p[2] == 0xBF) p += 3, n -= 3;
    mp_json *j = mp_json_parse((const char *)p, n, NULL);
    const mp_json *v = mp_json_get(j, "acSizeInGib");
    if (!v) v = mp_json_get(mp_json_get(j, "addcont"), "acSizeInGib");
    uint64_t g = 0;
    if (v && mp_json_u64(v, &g) != 0) {
        g = 0;
        const char *s = mp_json_str(v);
        while (s && *s == ' ') s++;
        int digits = 0;
        for (; s && *s >= '0' && *s <= '9' && g < (1ull << 40); s++, digits++) g = g * 10 + (uint64_t)(*s - '0');
        while (s && *s == ' ') s++;
        if (!s || !digits || *s) g = 0;
    }
    mp_json_free(j);
    return g;
}

// The writer's progress: "Packing" while it writes the image (in mp_pkg_out_finish too: the gap and the metadata),
// then "Verifying the package" once its read-back counts again from 0.
typedef struct {
    mp_originals_bar *pack, *verify;
    int verifying;
    uint64_t last;
} stepper;

static void step(void *ctx, uint64_t done, uint64_t total) {
    stepper *s = ctx;
    if (!s->verifying && s->pack->on && done < s->last) {
        mp_originals_bar_end(s->pack, 1);
        s->verifying = 1;
    }
    s->last = done;
    mp_originals_bar_step(s->verifying ? s->verify : s->pack, done, total);
}

// The files the writer asks for, streamed from the source, each checked against its record of maxpack.sums; an
// executable that is a fake SELF already with the package's content ID in its first piece (content_id_at), checked on
// the bytes as read, since the writer's digest is of what it was given.
static int stream(run *x, mp_err *e) {
    for (size_t i; (i = mp_pkg_out_next(x->w)) != (size_t)-1;) {
        const mp_original *t = &x->kept[i];
        uint64_t size = x->pf[i].size;
        size_t at = 0;
        mp_sha256 as_read;
        mp_sha256_init(&as_read);
        for (uint64_t off = 0; off < size;) {
            size_t k = size - off < PIECE ? (size_t)(size - off) : PIECE;
            if (mp_cancel_check(e) != 0) return -1;
            if (mp_source_read(x->s, t->i, off, x->buf, k, e) != 0) return source_failed(x, e);
            if (off == 0) at = content_id_at(x, i, x->buf, k);
            if (at && t->want) mp_sha256_update(&as_read, x->buf, k);
            if (off == 0 && at) set_content_id(x, x->buf, at);
            if (mp_pkg_out_write(x->w, x->buf, k, e) != 0) return -1;
            off += k;
        }
        uint8_t sha[32];
        if (mp_pkg_out_file_end(x->w, sha, e) != 0) return -1;
        if (at && t->want) mp_sha256_final(&as_read, sha);
        if (t->want && memcmp(sha, t->want->sha, 32) != 0) {
            x->r->code = "bad_input";
            return mp_originals_mismatch(t->path, e);
        }
    }
    return 0;
}

static void done(run *x) {
    mp_pkg_out_close(x->w);   // a package that did not finish is deleted
    if (x->whole)
        for (size_t k = 0; k < x->nk; k++) free(x->whole[k]);
    free(x->whole);
    free(x->param);
    free(x->old_chunk);
    free(x->old_scen);
    free(x->paths);
    free(x->pf);
    free(x->holders);
    free(x->zeros);
    free(x->buf);
    free(x->kept);
    free(x->it);
    mp_sums_free(&x->sums);
    mp_source_close(x->s);
    if (x->p5z) mp_p5z_close(x->p5z);
}

const char *mp_pkg_image_left_out(const char *path) {
    return mp_import_left_out(path) ? "the AMPR runtime or its packs" : NULL;
}

int mp_pkg_pack(const char *src, const char *dst, const mp_pkg_pack_opts *o, mp_pkg_pack_result *r, mp_err *e) {
    memset(r, 0, sizeof *r);
    mp_pkg_pack_opts dflt = {0, 0, 0, MP_KENC_BALANCED, NULL};
    if (!o) o = &dflt;
    const char *passcode = o->passcode && o->passcode[0] ? o->passcode : NULL;
    if ((unsigned)o->level > MP_KENC_SMALLEST) {
        mp_err_set(e, "unknown package level %d", (int)o->level);
        return -1;
    }
    if (passcode && !mp_fpkg_passcode_ok(passcode)) {
        mp_err_set(e, "the passcode must be 32 characters (letters, digits or signs, no spaces)");
        return -1;
    }
    if (mp_path_kind(dst) != 0) {
        mp_err_set(e, "the output package already exists: %s", dst);
        return -1;
    }
    run x;
    memset(&x, 0, sizeof x);
    x.src = src;
    x.r = r;
    mp_originals_bar pb = {"Packing", o->progress, 0, 0}, vb = {"Verifying the package", o->progress, 0, 0};
    stepper sp = {&pb, &vb, 0, 0};
    int rc = -1, maxpack = 0;

    // 1. The originals, and what goes in (D4).
    if (mp_originals_open(src, o->progress, &x.p5z, &x.s, &x.sums, &maxpack, mp_pkg_image_left_out, &r->code, e) != 0) goto out;
    size_t ns = mp_source_count(x.s);
    if (!(x.it = malloc((ns ? ns : 1) * sizeof *x.it))) goto oom;
    // a MaxPack image's original it does not give is no matter when the package leaves it out anyway (its dump's own
    // AMPR runtime, which mp_import_open leaves out of a packed image: mp_pkg_image_left_out, not all of mp_pkg_excluded);
    // it is still a file of the source the package does not carry, and left_out counts it (x.skipped)
    if (mp_originals_gather(x.s, &x.sums, maxpack, o->leave_out_leftovers, mp_pkg_image_left_out, x.it, &x.n,
                            &x.skipped, &r->complete, &r->code, e) != 0)
        goto out;
    if (leave_out(&x, e) != 0) goto out;
    if (!(x.whole = calloc(x.nk ? x.nk : 1, sizeof *x.whole)) || !(x.pf = calloc(x.nk ? x.nk : 1, sizeof *x.pf)))
        goto oom;

    // 2. The refusals, each before anything is written: a game, its names, its keystone, the files read whole,
    // param.json, the licence, the size, the executables.
    if (check_game(&x, e) != 0 || check_names(&x, e) != 0) goto out;
    if (find_kept(&x, KEYSTONE) < 0) {
        r->code = "no_keystone";
        mp_err_set(e, "the game has no %s: a package needs the game's own, which MaxPack does not make", KEYSTONE);
        goto out;
    }
    char cid[37] = {0};
    uint32_t version = 0;
    if (read_header_files(&x, e) != 0 || rewrite_param(&x, cid, &version, e) != 0 || check_licence(&x, cid, e) != 0)
        goto out;
    x.cid = cid;
    int64_t newest = 0;
    for (size_t k = 0; k < x.nk; k++) {
        const char *path = x.kept[k].path;
        int is_param = !strcmp(path, PARAM);
        x.pf[k] = (mp_pkg_file){path, is_param ? x.param_len : mp_source_entry(x.s, x.kept[k].i)->size,
                                x.kept[k].mtime, 0, is_param ? x.param : x.whole[k]};
        // a file given whole gets the package's content ID before the writer has it (checked already as read)
        size_t at = !is_param && x.whole[k] ? content_id_at(&x, k, x.whole[k], (size_t)x.pf[k].size) : 0;
        if (at) set_content_id(&x, x.whole[k], at);
        if (x.kept[k].mtime > newest) newest = x.kept[k].mtime;
        r->bytes += mp_source_entry(x.s, x.kept[k].i)->size;
    }
    const int own = keep_layout(&x, e);
    if (own < 0 || check_size(&x, e) != 0 || read_heads(&x, e) != 0) goto out;
    char ver[16], name[128];
    mp_param_read((const char *)x.param, x.param_len, r->title_id, ver, name);

    // 3. The package: the stream ("Packing") and the read-back ("Verifying the package").
    unsigned threads = o->threads ? o->threads : mp_cpu_count();
    mp_pkg_opts po;
    memset(&po, 0, sizeof po);
    po.content_id = cid;
    po.passcode = passcode;
    po.level = o->level;
    po.threads = threads > 1 ? threads - 1 : 1;
    po.gen_mtime = newest;
    po.own_layout = own > 0;
    po.chunks = own ? (uint16_t)own : mp_pkg_playgo_chunks_for_game(x.old_chunk, x.chunk_len, x.paths, x.nk);
    po.game_scenario = x.old_scen;
    po.scen_len = x.scen_len;
    po.game_chunk_dat = x.old_chunk;
    po.chunk_len = x.chunk_len;
    po.content_version = version;
    po.step = step;
    po.step_ctx = &sp;
    po.cancelled = mp_originals_cancelled;
    if (!(x.buf = malloc(PIECE))) goto oom;
    if (mp_pkg_out_open(dst, x.pf, x.npf, &po, &x.w, e) != 0 || stream(&x, e) != 0 || mp_pkg_out_finish(x.w, e) != 0)
        goto writer;
    mp_originals_bar_end(&pb, 1);
    mp_originals_bar_end(&vb, 1);
    r->files = x.nk;
    r->output_size = mp_pkg_out_size(x.w);
    uint64_t ac = ac_size_gib(x.param, x.param_len);
    if (ac > CEILING_13 / GIB || r->output_size > CEILING_13 - ac * GIB) r->warning = "over_450_gib";
    rc = 0;
    goto out;
oom:
    mp_err_set(e, "out of memory");
    goto out;
writer:
    // the writer stopped (too_big at its open, verify_failed, or a cancel: no code; a real I/O error has none either),
    // unless what stopped was the source or its records
    if (!r->code) {
        const char *why = mp_pkg_out_code(x.w);
        r->code = why && strcmp(why, "cancelled") ? why : NULL;
    }
out:
    mp_originals_bar_end(&pb, 0);
    mp_originals_bar_end(&vb, 0);
    done(&x);
    if (rc != 0 && mp_cancelled()) r->code = NULL;
    return rc;
}
