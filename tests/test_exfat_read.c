// SPDX-License-Identifier: GPL-3.0-or-later
// A MaxPack .exfat read through its maxpack.sums: its packs read from the image, the full verify (each stored
// file, then each packed original decoded from the packs), the original dump rebuilt from it with the replaced
// originals listed, and what describe and info say of it; an image without maxpack.sums cannot be verified.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_describe.h"
#include "mp_exfat_fixture.h"
#include "mp_p5z.h"
#include "mp_test.h"

#define TMP MP_TEST_TMP "/exfat_read"
#define SRC_A TMP "/srcA"          // MPT_BASIC's dump, with a dump tool's list and an old runtime of its own
#define SRC_LESS TMP "/basic_orig" // the same without those two: what the image keeps of it
#define IMG TMP "/a.exfat"
#define BAD TMP "/bad.exfat"       // IMG with a byte of volume 0's chunks flipped
#define RUNTIME TMP "/libSceAmpr.sprx"

static int g_ready;   // srcA was packed into IMG and BAD made from it
// what the image's maxpack.sums lists: its stored files, and the dump's files, packed or replaced
static size_t g_stored, g_originals, g_packed, g_replaced;

static int ready(void) {
    if (!g_ready) MP_FAIL_("the image of srcA was not made");
    return g_ready;
}

// The original dump of the .p5z rebuilt in dir.
static int original_of(const char *p5z, const char *dir) {
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    if (mp_p5z_open(p5z, &p, &e) != 0 || mp_unpack_original(p, dir, 2, 0, &e) != 0) {
        MP_FAIL_("%s: %s", p5z, e.msg);
        mp_p5z_close(p);
        return -1;
    }
    mp_p5z_close(p);
    return 0;
}

static uint32_t rd32(const uint8_t *p) { return p[0] | p[1] << 8 | p[2] << 16 | (uint32_t)p[3] << 24; }

// A copy of IMG with the byte 200 bytes into volume 0's chunks flipped (the volume starts with its header).
static int damaged_copy(const char *dst) {
    size_t n = 0;
    uint8_t *b = mpt_slurp(IMG, &n);
    size_t at = n;
    for (size_t i = 0; b && i + MP_ZPK_VOL_HEADER + 201 <= n && at == n; i += 512)   // files start on clusters
        if (!memcmp(b + i, "AMPRZDT1", 8) && rd32(b + i + 16) == 0) at = i;
    if (at == n) {
        MP_FAIL_("volume 0 is not in %s", IMG);
        free(b);
        return -1;
    }
    b[at + MP_ZPK_VOL_HEADER + 200] ^= 0x5A;
    mpt_clear(dst);
    mpt_put(dst, b, n);
    free(b);
    return 0;
}

// A line of maxpack.sums, without its LF.
typedef struct {
    const char *p;
    size_t n;
} sline;

// The path of a record line: after its fourth TAB.
static const char *sline_path(const sline *l, size_t *n) {
    const char *p = l->p;
    for (int t = 0; t < 4; t++) p = (const char *)memchr(p, '\t', l->n - (size_t)(p - l->p)) + 1;
    *n = l->n - (size_t)(p - l->p);
    return p;
}

static int cmp_sline(const void *a, const void *b) {
    size_t an, bn;
    const char *ap = sline_path(a, &an), *bp = sline_path(b, &bn);
    int c = memcmp(ap, bp, an < bn ? an : bn);
    return c ? c : (an > bn) - (an < bn);
}

// IMG with its root file `from` named `to` (as long, ASCII) in its directory entry, and its maxpack.sums listing it
// so, the same length, its records sorted again and its end hash made again: what a hostile tool could write. The
// reader checks no entry set's checksum, so only the name changes.
static int renamed_copy(const char *dst, const char *from, const char *to) {
    size_t n = 0, fl = strlen(from);
    uint8_t *b = mpt_slurp(IMG, &n);
    uint8_t f16[128], t16[128];
    if (!b || strlen(to) != fl || fl > 64) {
        MP_FAIL_("renamed_copy: %s", b ? "names of other lengths" : "cannot read the image");
        free(b);
        return -1;
    }
    for (size_t k = 0; k < fl; k++) {
        f16[2 * k] = (uint8_t)from[k];
        t16[2 * k] = (uint8_t)to[k];
        f16[2 * k + 1] = t16[2 * k + 1] = 0;
    }
    size_t hits = 0, s0 = n, stop = 0;
    for (size_t i = 0; i + 2 * fl <= n; i++)
        if (!memcmp(b + i, f16, 2 * fl)) {
            memcpy(b + i, t16, 2 * fl);
            hits++;
        }
    for (size_t i = 0; i + 15 <= n && s0 == n; i += 512)   // maxpack.sums starts on a cluster
        if (!memcmp(b + i, "maxpack.sums 1\n", 15)) s0 = i;
    const uint8_t *end = NULL;
    for (size_t i = s0; s0 < n && i + 5 <= n && !end; i++)
        if (!memcmp(b + i, "\nend\t", 5)) end = b + i + 1;
    const uint8_t *lf = end ? memchr(end, '\n', n - (size_t)(end - b)) : NULL;
    if (hits != 1 || !lf) {
        MP_FAIL_("renamed_copy: %zu names, maxpack.sums %s", hits, lf ? "found" : "not found");
        free(b);
        return -1;
    }
    stop = (size_t)(lf - b) + 1;
    // its lines before `end`, the path renamed in place, each list of records sorted again
    sline *l = calloc(stop - s0, sizeof *l);
    char *out = malloc(stop - s0 + 70);
    size_t nl = 0, at = 0;
    for (const uint8_t *p = b + s0; p < end;) {
        const uint8_t *e = memchr(p, '\n', (size_t)(end - p));
        l[nl].p = (const char *)p;
        l[nl].n = (size_t)(e - p);
        size_t pl = 0;
        if (memchr(l[nl].p, '\t', l[nl].n)) {
            const char *path = l[nl].n > 9 && (memcmp(p, "file\t", 5) == 0 || memcmp(p, "volume\t", 7) == 0 ||
                                               memcmp(p, "loose\t", 6) == 0 || memcmp(p, "packed\t", 7) == 0 ||
                                               memcmp(p, "replaced\t", 9) == 0)
                                   ? sline_path(&l[nl], &pl)
                                   : NULL;
            if (path && pl == fl && !memcmp(path, from, fl)) memcpy((char *)path, to, fl);
        }
        nl++;
        p = e + 1;
    }
    for (size_t i = 0; i < nl; i++) {
        unsigned long cnt = 0;
        if (sscanf(l[i].p, "stored\t%lu", &cnt) == 1 || sscanf(l[i].p, "original\t%lu", &cnt) == 1) {
            if (cnt > 1) qsort(&l[i + 1], cnt, sizeof *l, cmp_sline);
            i += cnt;
        }
    }
    for (size_t i = 0; i < nl; i++) {
        memcpy(out + at, l[i].p, l[i].n);
        at += l[i].n;
        out[at++] = '\n';
    }
    uint8_t d[32];
    char hex[65];
    mpt_xf_sha(out, at, d);
    mp_sha256_hex(d, hex);
    at += (size_t)snprintf(out + at, stop - s0 + 70 - at, "end\t%s", hex);
    out[at++] = '\n';
    int rc = at == stop - s0 ? 0 : -1;
    if (rc != 0) MP_FAIL_("renamed_copy: maxpack.sums of %zu bytes, not %zu", at, stop - s0);
    if (rc == 0) {
        memcpy(b + s0, out, stop - s0);
        mpt_clear(dst);
        mpt_put(dst, b, n);
    }
    free(out);
    free(l);
    free(b);
    return rc;
}

MP_TEST(make_image) {
    mpt_clear(TMP);
    if (mpt_pack(MPT_BASIC, TMP "/basic.p5z", 1, NULL) != 0) return;
    if (original_of(TMP "/basic.p5z", SRC_A) != 0 || original_of(TMP "/basic.p5z", SRC_LESS) != 0) return;
    mpt_put_text(SRC_A "/ampr_emu.index", "dump tool list");
    mpt_put_text(SRC_A "/fakelib/libSceAmpr.sprx", "old runtime");
    mpt_put_text(RUNTIME, "AMPRZPK1 test runtime");
    mpt_xpack k = mpt_pack_exfat(SRC_A, IMG, RUNTIME, MP_ZPK_VOLUME_LIMIT, NULL, 0);
    if (k.rc != 0) {
        MP_FAIL_("pack --exfat: rc %d: %s", k.rc, k.e.msg);
        return;
    }
    mp_err e = {{0}};
    mp_source *s = NULL;
    mp_sums sums;
    memset(&sums, 0, sizeof sums);
    if (mp_source_open(IMG, &s, &e) != 0 || mp_sums_read(s, &sums, &e) != 0) {
        MP_FAIL_("%s: %s", IMG, e.msg);
        mp_source_close(s);
        return;
    }
    g_stored = sums.nstored;
    g_originals = sums.man.n;
    for (size_t i = 0; i < sums.man.n; i++) {
        g_packed += (sums.man.v[i].flags & MP_MANIFEST_PACKED) != 0;
        g_replaced += (sums.man.v[i].flags & MP_MANIFEST_REPLACED) != 0;
    }
    mp_sums_free(&sums);
    mp_source_close(s);
    MP_CHECK_EQ_U64(g_replaced, 2);   // the dump tool's list and the old runtime
    MP_CHECK(g_packed > 100);
    g_ready = damaged_copy(BAD) == 0;
}

// The packs read through the image's files: volume k is its entry ampr_zstd-NNN.pak.
MP_TEST(volsrc_source) {
    if (!ready()) return;
    mp_err e = {{0}};
    mp_source *s = NULL;
    if (mp_source_open(IMG, &s, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        return;
    }
    size_t n = 0;
    uint8_t *idx = mpt_source_whole(s, "ampr_zstd.index", &n);
    long v0 = mp_source_find(s, "ampr_zstd-000.pak");
    mp_zpk_volsrc vs;
    memset(&vs, 0, sizeof vs);
    mp_zpk *z = NULL;
    MP_CHECK(idx && v0 >= 0);
    MP_CHECK(mp_zpk_volsrc_source(s, &vs, &e) == 0);
    if (idx && v0 >= 0 && vs.read) {
        uint64_t size = mp_source_entry(s, (size_t)v0)->size;
        uint8_t h[8];
        MP_CHECK_EQ_U64(vs.size(vs.ctx, 0), size);
        MP_CHECK_EQ_U64(vs.size(vs.ctx, 1), 0);   // no such volume
        MP_CHECK(vs.read(vs.ctx, 0, 0, h, 8, &e) == 0 && !memcmp(h, "AMPRZDT1", 8));
        mp_err past = {{0}};
        MP_CHECK(vs.read(vs.ctx, 0, size - 4, h, 8, &past) != 0);
        MP_CHECK_CONTAINS(past.msg, "ampr_zstd-000.pak");
        mp_err none = {{0}};
        MP_CHECK(vs.read(vs.ctx, 7, 0, h, 8, &none) != 0);
        MP_CHECK_CONTAINS(none.msg, "ampr_zstd-007.pak");
        MP_CHECK(mp_zpk_open(idx, n, &vs, &z, &e) == 0);
        MP_CHECK_EQ_U64(z ? mp_zpk_count(z) : 0, g_packed);
    }
    mp_zpk_close(z);
    mp_zpk_volsrc_free(&vs);
    MP_CHECK(vs.ctx == NULL);
    free(idx);
    mp_source_close(s);
}

// Each stored file and each packed original checked; the two replaced originals skipped.
MP_TEST(verify_ok) {
    if (!ready()) return;
    mp_err e = {{0}};
    mp_verify_result r;
    MP_CHECK(mp_verify_exfat(IMG, 4, 0, &r, &e) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    MP_CHECK_EQ_U64(r.files_bad, 0);
    MP_CHECK_EQ_U64(r.files_skipped, 2);
    MP_CHECK_EQ_U64(r.files_ok, g_stored + g_packed);
    MP_CHECK(r.bytes_checked > 0);
    // the same with one thread
    mp_verify_result one;
    MP_CHECK(mp_verify_exfat(IMG, 1, 0, &one, &e) == 0);
    MP_CHECK(one.files_ok == r.files_ok && one.files_bad == 0 && one.files_skipped == 2);
}

// A byte flipped in volume 0's chunks: the volume (its SHA-256) and the packed file that chunk holds.
MP_TEST(verify_packed_damage) {
    if (!ready()) return;
    mp_err e = {{0}};
    mp_verify_result r;
    MP_CHECK(mp_verify_exfat(BAD, 4, 0, &r, &e) == 0);
    MP_CHECK(r.files_bad >= 2);
    MP_CHECK_EQ_U64(r.files_ok + r.files_bad, g_stored + g_packed);
    MP_CHECK_EQ_U64(r.files_skipped, 2);
}

// An exFAT image without maxpack.sums: nothing to check it against.
MP_TEST(verify_not_maxpack) {
    mp_err e = {{0}};
    mp_verify_result r;
    MP_CHECK(mp_verify_exfat(MPT_BASIC, 2, 0, &r, &e) == MP_VERIFY_NOT_MAXPACK);
    MP_CHECK_CONTAINS(e.msg, "cannot be verified: it was not made by MaxPack (it has no maxpack.sums)");
}

// The dump back, each file checked and dated as it was, but the two only a .p5z keeps, which are listed.
MP_TEST(unpack_original) {
    if (!ready()) return;
    mp_err e = {{0}};
    mp_path_list ns;
    mpt_clear(TMP "/orig");
    MP_CHECK(mp_unpack_original_exfat(IMG, TMP "/orig", 4, 0, &ns, &e) == 0);
    if (e.msg[0]) fprintf(stderr, "  %s\n", e.msg);
    MP_CHECK(mpt_dirs_equal(TMP "/orig", SRC_LESS, NULL));
    MP_CHECK_EQ_U64(ns.n, 2);
    if (ns.n == 2) {
        MP_CHECK_STR(ns.v[0], "ampr_emu.index");
        MP_CHECK_STR(ns.v[1], "fakelib/libSceAmpr.sprx");
    }
    mp_path_list_free(&ns);
    MP_CHECK(ns.v == NULL && ns.n == 0);
    // one thread gives the same
    mpt_clear(TMP "/orig1");
    MP_CHECK(mp_unpack_original_exfat(IMG, TMP "/orig1", 1, 0, &ns, &e) == 0);
    MP_CHECK(mpt_dirs_equal(TMP "/orig1", SRC_LESS, NULL));
    mp_path_list_free(&ns);
    mpt_clear(TMP "/orig");
    mpt_clear(TMP "/orig1");
}

// What it refuses: an image without maxpack.sums (nothing is made), damaged packs, an output not empty.
MP_TEST(unpack_refusals) {
    if (!ready()) return;
    mp_err e = {{0}};
    mp_path_list ns;
    mpt_clear(TMP "/none");
    MP_CHECK(mp_unpack_original_exfat(MPT_BASIC, TMP "/none", 2, 0, &ns, &e) == MP_VERIFY_NOT_MAXPACK);
    MP_CHECK_CONTAINS(e.msg, "not made by MaxPack");
    MP_CHECK(ns.n == 0 && mp_path_kind(TMP "/none") == 0);
    mp_err bad = {{0}};
    mpt_clear(TMP "/bad_orig");
    MP_CHECK(mp_unpack_original_exfat(BAD, TMP "/bad_orig", 2, 0, &ns, &bad) == -1);
    MP_CHECK(bad.msg[0] != 0);
    MP_CHECK(ns.n == 0);
    mpt_clear(TMP "/bad_orig");
    mp_err full = {{0}};
    MP_CHECK(mp_unpack_original_exfat(IMG, SRC_LESS, 2, 0, &ns, &full) == -1);
    MP_CHECK_CONTAINS(full.msg, "not empty");
}

// A hostile image: a root file named "..\em.txt" (Windows reads the backslash as a separator: a file of the folder
// above the output) and a maxpack.sums that lists it so, right in all else. Nothing is written outside the output,
// and neither unpack nor verify takes it: an image they cannot read (MP_VERIFY_INVALID).
MP_TEST(hostile_name) {
    if (!ready()) return;
    const char *evil = TMP "/evil.exfat";
    if (renamed_copy(evil, "empty.txt", "..\\em.txt") != 0) return;
    mp_err e = {{0}}, ve = {{0}};
    mp_path_list ns;
    mpt_clear(TMP "/ev");
    mp_make_dirs(TMP "/ev", &e);
    int rc = mp_unpack_original_exfat(evil, TMP "/ev/out", 2, 0, &ns, &e);
    if (rc == 0) mp_path_list_free(&ns);
    MP_CHECK(rc == MP_VERIFY_INVALID);
    MP_CHECK_CONTAINS(e.msg, "..\\em.txt");
    MP_CHECK(mp_path_kind(TMP "/ev/em.txt") == 0);
    MP_CHECK(mp_path_kind(TMP "/ev/out") == 0);   // refused before anything is made
    mp_verify_result r;
    MP_CHECK(mp_verify_exfat(evil, 2, 0, &r, &ve) == MP_VERIFY_INVALID);
    MP_CHECK(ve.msg[0] != 0);
    mpt_clear(TMP "/ev");
    mpt_clear(evil);
}

// maxpack.sums damaged (a bit of its title_id): the image cannot be checked against it, and verify and unpack
// --original say so as the quick verify does (MP_VERIFY_INVALID, which a front end gives as verify --quick's
// MP_QV_ERROR: invalid); nothing is made.
MP_TEST(damaged_sums_invalid) {
    if (!ready()) return;
    static const char head[] = "maxpack.sums 1\ntitle_id\t";
    const char *img = TMP "/bad_sums.exfat";
    size_t n = 0;
    uint8_t *b = mpt_slurp(IMG, &n);
    size_t at = n;
    for (size_t i = 0; b && i + sizeof head <= n && at == n; i += 512)   // files start on clusters
        if (!memcmp(b + i, head, sizeof head - 1)) at = i + sizeof head - 1;
    if (at == n) {
        MP_FAIL_("maxpack.sums is not in %s", IMG);
        free(b);
        return;
    }
    b[at] ^= 0x01;
    mpt_clear(img);
    mpt_put(img, b, n);
    free(b);
    mp_err e = {{0}}, u = {{0}}, q = {{0}};
    mp_verify_result r;
    MP_CHECK(mp_verify_exfat(img, 2, 0, &r, &e) == MP_VERIFY_INVALID);
    MP_CHECK_CONTAINS(e.msg, "damaged");
    mp_path_list ns;
    mpt_clear(TMP "/bad_sums_orig");
    MP_CHECK(mp_unpack_original_exfat(img, TMP "/bad_sums_orig", 2, 0, &ns, &u) == MP_VERIFY_INVALID);
    MP_CHECK_CONTAINS(u.msg, "damaged");
    MP_CHECK(ns.n == 0 && mp_path_kind(TMP "/bad_sums_orig") == 0);
    mp_qv_report rep;
    MP_CHECK(mp_exfat_verify_quick(img, NULL, NULL, &rep, &q) == MP_QV_ERROR);
    MP_CHECK_CONTAINS(q.msg, "damaged");
    mp_qv_report_free(&rep);
    mpt_clear(img);
}

// A cancel stops both as it stops pack and verify: -1 and "cancelled".
MP_TEST(cancelled) {
    if (!ready()) return;
    mp_err e = {{0}}, u = {{0}};
    mp_verify_result r;
    mp_path_list ns;
    mpt_clear(TMP "/cancelled");
    mp_cancel_request();
    MP_CHECK(mp_verify_exfat(IMG, 2, 0, &r, &e) == -1);
    MP_CHECK_CONTAINS(e.msg, "cancelled");
    MP_CHECK(mp_unpack_original_exfat(IMG, TMP "/cancelled", 2, 0, &ns, &u) == -1);
    MP_CHECK_CONTAINS(u.msg, "cancelled");
    MP_CHECK(ns.n == 0);
    mp_cancel_reset();
    mpt_clear(TMP "/cancelled");
}

MP_TEST(describe_maxpack) {
    if (!ready()) return;
    mp_err e = {{0}};
    mp_describe d;
    MP_CHECK(mp_describe_path(IMG, &d, &e) == 0);
    MP_CHECK_STR(d.kind, "exfat");
    MP_CHECK_EQ_U64(d.maxpack_image, 1);
    MP_CHECK_STR(d.title_id, "TEST00001");
    MP_CHECK_STR(d.version, "01.000.000");
    MP_CHECK_EQ_U64(d.files, g_originals);
    MP_CHECK_EQ_U64(d.packed_files, g_packed);
    MP_CHECK_EQ_U64(d.not_stored, 2);
    MP_CHECK_EQ_U64(d.packed_level, 19);
    MP_CHECK_EQ_U64(d.original_size, mpt_dir_size(SRC_A));
    MP_CHECK(d.packed == 1 && d.volumes == 1);
}

MP_TEST(describe_other) {
    mp_err e = {{0}};
    mp_describe d;
    MP_CHECK(mp_describe_path(MPT_BASIC, &d, &e) == 0);
    MP_CHECK_STR(d.kind, "exfat");
    MP_CHECK_EQ_U64(d.maxpack_image, 0);
    MP_CHECK_EQ_U64(d.not_stored, 0);
    MP_CHECK_STR(d.title_id, "TEST00001");
}

// The text of info, of a MaxPack image and of another.
static void info_text(const char *path, char *buf, size_t n, int *rc) {
    mp_err e = {{0}};
    FILE *f = tmpfile();
    buf[0] = 0;
    *rc = f ? mp_exfat_info(path, f, &e) : -1;
    if (*rc != 0) MP_FAIL_("info %s: %s", path, e.msg);
    if (!f) return;
    rewind(f);
    size_t k = fread(buf, 1, n - 1, f);
    buf[k] = 0;
    fclose(f);
}

MP_TEST(info) {
    if (!ready()) return;
    char buf[4096];
    int rc = -1;
    info_text(IMG, buf, sizeof buf, &rc);
    MP_CHECK(rc == 0);
    MP_CHECK_CONTAINS(buf, "TEST00001");
    MP_CHECK_CONTAINS(buf, "made by MaxPack");
    MP_CHECK(strstr(buf, "not made by MaxPack") == NULL);
    MP_CHECK_CONTAINS(buf, "ampr_emu.index");
    info_text(MPT_BASIC, buf, sizeof buf, &rc);
    MP_CHECK(rc == 0);
    MP_CHECK_CONTAINS(buf, "TEST00001");
    MP_CHECK_CONTAINS(buf, "not made by MaxPack");
}

int main(void) {
    MP_RUN(make_image);
    MP_RUN(volsrc_source);
    MP_RUN(verify_ok);
    MP_RUN(verify_packed_damage);
    MP_RUN(verify_not_maxpack);
    MP_RUN(unpack_original);
    MP_RUN(unpack_refusals);
    MP_RUN(hostile_name);
    MP_RUN(damaged_sums_invalid);
    MP_RUN(cancelled);
    MP_RUN(describe_maxpack);
    MP_RUN(describe_other);
    MP_RUN(info);
    mpt_clear(TMP);
    MP_TEST_MAIN_END();
}
