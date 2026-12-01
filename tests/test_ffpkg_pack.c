// SPDX-License-Identifier: GPL-3.0-or-later
// pack into an .ffpkg image (mp_pack_run into mp_pack_out_ffpkg): the same files and maxpack.sums as an .exfat of
// the same pack, the same bytes with any number of threads, several volumes, the DLC, what it refuses before
// writing, and an image packed again into a .p5z.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_ffpkg_fixture.h"
#include "mp_import.h"
#include "mp_p5z.h"
#include "mp_test.h"

#define FX MP_FIXTURES_DIR
#define TMP MP_TEST_TMP "/ffpkg_pack"
#define RUNTIME TMP "/libSceAmpr.sprx"
#define LIMIT MP_ZPK_VOLUME_LIMIT

static mp_source *open_or_fail(const char *path) {
    mp_err e = {{0}};
    mp_source *s = NULL;
    if (mp_source_open(path, &s, &e) != 0) MP_FAIL_("%s: %s", path, e.msg);
    return s;
}

static int packed_ok(const mpt_xpack *k, const char *what) {
    if (k->rc != 0) MP_FAIL_("%s: rc %d, code %s: %s", what, k->rc, k->code ? k->code : "(none)", k->e.msg);
    return k->rc == 0;
}

// Every file of a is in b with its size and SHA-256, and b has no other: the number of them.
static size_t same_files(mp_source *a, mp_source *b) {
    MP_CHECK_EQ_U64(mp_source_count(a), mp_source_count(b));
    for (size_t i = 0; i < mp_source_count(a); i++) {
        const mp_entry *en = mp_source_entry(a, i);
        long at = mp_source_find(b, en->path);
        uint8_t x[32], y[32];
        if (at < 0 || mp_source_entry(b, (size_t)at)->size != en->size || mpt_source_sha(a, i, 0, x) != 0 ||
            mpt_source_sha(b, (size_t)at, 0, y) != 0 || memcmp(x, y, 32) != 0)
            MP_FAIL_("%s is not in the .ffpkg as it is in the .exfat", en->path);
    }
    return mp_source_count(a);
}

// 1 when the .p5z's manifest has a record of that path.
static int manifest_has(const char *p5z, const char *path) {
    mp_err e = {{0}};
    mp_p5z *p = NULL;
    if (mp_p5z_open(p5z, &p, &e) != 0) {
        MP_FAIL_("%s: %s", p5z, e.msg);
        return 0;
    }
    const mp_pack_manifest *m = mp_p5z_manifest(p);
    int has = 0;
    for (size_t i = 0; i < m->n; i++) has |= !strcmp(m->v[i].path, path);
    mp_p5z_close(p);
    return has;
}

// MPT_BASIC with a runtime into an .exfat and into an .ffpkg: the same stored files, sizes and SHA-256, and the
// same maxpack.sums byte for byte.
MP_TEST(same_files_as_exfat) {
    mpt_put_text(RUNTIME, "AMPRZPK1 test runtime");
    mpt_xpack x = mpt_pack_exfat(MPT_BASIC, TMP "/basic.exfat", RUNTIME, LIMIT, NULL, 0);
    mpt_xpack k = mpt_pack_ffpkg(MPT_BASIC, TMP "/basic.ffpkg", RUNTIME, LIMIT, NULL, 0);
    if (!packed_ok(&x, "basic .exfat") || !packed_ok(&k, "basic .ffpkg")) return;
    MP_CHECK(k.code == NULL);
    MP_CHECK_EQ_U64(k.r.volumes, x.r.volumes);
    mp_source *a = open_or_fail(TMP "/basic.exfat"), *b = open_or_fail(TMP "/basic.ffpkg");
    if (a && b) {
        MP_CHECK(mp_source_kind_of(b) == MP_SRC_UFS2);
        // eboot.bin, sce_sys/param.json, empty.txt, the runtime, both indexes, the volume and maxpack.sums
        MP_CHECK_EQ_U64(same_files(a, b), 8);
        MP_CHECK(mp_source_find(b, "fakelib/libSceAmpr.sprx") >= 0);
        size_t na = 0, nb = 0;
        uint8_t *sa = mpt_source_whole(a, MP_EXFAT_SUMS, &na), *sb = mpt_source_whole(b, MP_EXFAT_SUMS, &nb);
        MP_CHECK(sa && sb && na > 0 && na == nb && memcmp(sa, sb, na) == 0);
        free(sa);
        free(sb);
    }
    mp_source_close(a);
    mp_source_close(b);
    MP_CHECK(mpt_idx3_matches_image(TMP "/basic.ffpkg"));
    mpt_clear(TMP "/basic.exfat");
    mpt_clear(TMP "/basic.ffpkg");
}

// --threads 4 and --threads 1 give the same bytes.
MP_TEST(deterministic) {
    mp_pack_opts o;
    mp_pack_opts_default(&o);
    o.progress = 0;
    o.threads = 4;
    mpt_xpack a = mpt_pack_ffpkg_with(MPT_BASIC, TMP "/t4.ffpkg", &o);
    o.threads = 1;
    mpt_xpack b = mpt_pack_ffpkg_with(MPT_BASIC, TMP "/t1.ffpkg", &o);
    if (!packed_ok(&a, "4 threads") || !packed_ok(&b, "1 thread")) return;
    size_t na = 0, nb = 0;
    uint8_t *x = mpt_slurp(TMP "/t4.ffpkg", &na), *y = mpt_slurp(TMP "/t1.ffpkg", &nb);
    MP_CHECK(x && y && na > 0 && na == nb && memcmp(x, y, na) == 0);
    free(x);
    free(y);
    mpt_clear(TMP "/t4.ffpkg");
    mpt_clear(TMP "/t1.ffpkg");
}

// Volumes of 262208 bytes: at least 3, and the image verifies.
MP_TEST(multi_volume) {
    mpt_xpack k = mpt_pack_ffpkg(MPT_BASIC, TMP "/multi.ffpkg", NULL, 262208, NULL, 0);
    if (!packed_ok(&k, "basic")) return;
    MP_CHECK(k.r.volumes >= 3);
    mp_qv_report rep;
    mp_err e = {{0}};
    MP_CHECK(mp_ffpkg_verify_quick(TMP "/multi.ffpkg", NULL, NULL, &rep, &e) == MP_QV_CHECKED);
    MP_CHECK(rep.ok);
    MP_CHECK_EQ_U64(rep.volumes, k.r.volumes);
    mp_qv_report_free(&rep);
    MP_CHECK(mpt_idx3_matches_image(TMP "/multi.ffpkg"));
    mpt_clear(TMP "/multi.ffpkg");
}

// The mini game with a DLC with data (its package) and a license (its folder): addcont0/ and dlc_emu.ini as in
// the .exfat made with the same DLC.
MP_TEST(with_dlc) {
    const char *dlc[] = {FX "/dlc_data.pkg", FX "/dlc_license"};
    mpt_xpack x = mpt_pack_exfat(FX "/mini", TMP "/dlc.exfat", NULL, LIMIT, dlc, 2);
    mpt_xpack k = mpt_pack_ffpkg(FX "/mini", TMP "/dlc.ffpkg", NULL, LIMIT, dlc, 2);
    if (!packed_ok(&x, "mini with its DLC, .exfat") || !packed_ok(&k, "mini with its DLC, .ffpkg")) return;
    MP_CHECK_EQ_U64(k.r.dlc_data, 1);
    MP_CHECK_EQ_U64(k.r.dlc_license, 1);
    mp_source *a = open_or_fail(TMP "/dlc.exfat"), *b = open_or_fail(TMP "/dlc.ffpkg");
    if (a && b) {
        size_t dlc_files = 0;
        for (size_t i = 0; i < mp_source_count(a); i++) {
            const char *p = mp_source_entry(a, i)->path;
            if (strncmp(p, "addcont0/", 9) != 0 && strcmp(p, "dlc_emu.ini") != 0) continue;
            dlc_files++;
            long at = mp_source_find(b, p);
            uint8_t s1[32], s2[32];
            if (at < 0 || mpt_source_sha(a, i, 0, s1) != 0 || mpt_source_sha(b, (size_t)at, 0, s2) != 0 ||
                memcmp(s1, s2, 32) != 0)
                MP_FAIL_("%s is not in the .ffpkg as it is in the .exfat", p);
        }
        MP_CHECK(dlc_files >= 3);
        MP_CHECK(mp_source_find(b, "dlc_emu.ini") >= 0);
        MP_CHECK(mp_source_find(b, "addcont0/sce_sys/param.json") >= 0);
    }
    mp_source_close(a);
    mp_source_close(b);
    MP_CHECK(mpt_idx3_matches_image(TMP "/dlc.ffpkg"));
    mpt_clear(TMP "/dlc.exfat");
    mpt_clear(TMP "/dlc.ffpkg");
}

// What it refuses before writing anything: a tree that is not a game, and the names a UFS2 image cannot hold,
// all of them at once (.snap, which newfs makes; an LF; two over 255 bytes that exFAT holds).
MP_TEST(refusals) {
    mpt_xpack k = mpt_pack_ffpkg(FX "/dlc_data", TMP "/no_game.ffpkg", NULL, LIMIT, NULL, 0);
    MP_CHECK(k.rc == -1);
    MP_CHECK_STR(k.code, "not_a_game");
    MP_CHECK_EQ_U64(mp_path_kind(TMP "/no_game.ffpkg"), 0);
    k = mpt_pack_ffpkg(FX "/ufs2names.exfat", TMP "/bad.ffpkg", NULL, LIMIT, NULL, 0);
    MP_CHECK(k.rc == -1);
    MP_CHECK_STR(k.code, "bad_names");
    MP_CHECK(strncmp(k.e.msg, "4 names a UFS2 image cannot hold: ", 34) == 0);
    MP_CHECK_CONTAINS(k.e.msg, "cannot hold: .snap, ");   // the folder, reserved
    MP_CHECK_CONTAINS(k.e.msg, "z\n.bin");
    char e256[257];   // U+00E9 x 126 + ".bin": 256 bytes
    for (int i = 0; i < 126; i++) memcpy(e256 + 2 * i, "\xC3\xA9", 2);
    memcpy(e256 + 252, ".bin", 5);
    MP_CHECK_CONTAINS(k.e.msg, e256);
    MP_CHECK_CONTAINS(k.e.msg, " and 1 more");   // the CJK one, 262 bytes, past what the message holds
    MP_CHECK_EQ_U64(mp_path_kind(TMP "/bad.ffpkg"), 0);
}

// An image packed again into a .p5z leaves its maxpack.sums out: with --keep-packs (its packs kept), and an
// image without packs (the files as they are).
MP_TEST(repack_image) {
    mpt_xpack k = mpt_pack_ffpkg(MPT_BASIC, TMP "/again.ffpkg", NULL, LIMIT, NULL, 0);
    if (!packed_ok(&k, "basic")) return;
    mp_pack_opts o;
    mp_pack_opts_default(&o);
    o.threads = 4;
    o.progress = 0;
    o.keep_packs = 1;
    mpt_clear(TMP "/again.p5z");
    mp_pack_out out;
    mp_pack_result r;
    mp_err e = {{0}};
    MP_CHECK(mp_pack_out_p5z_ex(TMP "/again.p5z", o.threads, 0, &out, &e) == 0);
    int rc = mp_pack_run(TMP "/again.ffpkg", &out, &o, &r, &e);
    out.destroy(out.ctx);
    if (rc != 0) {
        MP_FAIL_("the .ffpkg into a .p5z: %s", e.msg);
    } else {
        MP_CHECK_EQ_U64(r.kept_packs, 1);
        MP_CHECK(!manifest_has(TMP "/again.p5z", MP_EXFAT_SUMS));
        MP_CHECK(manifest_has(TMP "/again.p5z", "eboot.bin"));
    }
    mpt_clear(TMP "/again.ffpkg");
    mpt_clear(TMP "/again.p5z");

    mpt_clear(TMP "/loose");
    mpt_put_text(TMP "/loose/eboot.bin", "the eboot of a game with no packs");
    mpt_put_text(TMP "/loose/sce_sys/param.json", MPT_XF_PARAM);
    mpt_put_text(TMP "/loose/sce_module/libc.prx", "a module");
    k = mpt_pack_ffpkg(TMP "/loose", TMP "/loose.ffpkg", NULL, LIMIT, NULL, 0);
    if (!packed_ok(&k, "no packs")) return;
    MP_CHECK_EQ_U64(k.r.packed_files, 0);
    MP_CHECK(mpt_pack(TMP "/loose.ffpkg", TMP "/loose.p5z", 1, NULL) == 0);
    MP_CHECK(!manifest_has(TMP "/loose.p5z", MP_EXFAT_SUMS));
    MP_CHECK(manifest_has(TMP "/loose.p5z", "sce_module/libc.prx"));
    mpt_clear(TMP "/loose");
    mpt_clear(TMP "/loose.ffpkg");
    mpt_clear(TMP "/loose.p5z");
}

int main(void) {
    MP_RUN(same_files_as_exfat);
    MP_RUN(deterministic);
    MP_RUN(multi_volume);
    MP_RUN(with_dlc);
    MP_RUN(refusals);
    MP_RUN(repack_image);
    MP_TEST_MAIN_END();
}
