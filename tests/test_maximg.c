// SPDX-License-Identifier: GPL-3.0-or-later
// The kinds of MaxPack image (.exfat, .ffpkg), telling them apart by signature, and the one quick verify
// both share: it must give an .exfat what mp_exfat_verify_quick gives it.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_exfat.h"
#include "mp_exfat_fixture.h"
#include "mp_ffpkg.h"
#include "mp_fixture.h"
#include "mp_maximg.h"
#include "mp_platform.h"
#include "mp_test.h"

#define FX MP_FIXTURES_DIR
#define TMP MP_TEST_TMP "/maximg"

MP_TEST(kind_of) {
    MP_CHECK_EQ_U64(mp_maximg_kind_of(MPT_BASIC), MP_MAXIMG_EXFAT);
    MP_CHECK_EQ_U64(mp_maximg_kind_of(FX "/basic.ffpkg"), MP_MAXIMG_FFPKG);
    MP_CHECK_EQ_U64(mp_maximg_kind_of(FX "/profile.ffpkg"), MP_MAXIMG_FFPKG);
    MP_CHECK_EQ_U64(mp_maximg_kind_of(FX "/basic.ffpfs"), MP_MAXIMG_FFPFS);
    MP_CHECK_EQ_U64(mp_maximg_kind_of(FX), MP_MAXIMG_NONE);
    MP_CHECK_EQ_U64(mp_maximg_kind_of(FX "/no_such_file"), MP_MAXIMG_NONE);
    MP_CHECK(mpt_pack(MPT_BASIC, TMP "/basic.p5z", 1, NULL) == 0);
    MP_CHECK_EQ_U64(mp_maximg_kind_of(TMP "/basic.p5z"), MP_MAXIMG_NONE);
}

MP_TEST(ext) {
    MP_CHECK(strcmp(mp_maximg_ext(MP_MAXIMG_EXFAT), ".exfat") == 0);
    MP_CHECK(strcmp(mp_maximg_ext(MP_MAXIMG_FFPKG), ".ffpkg") == 0);
    MP_CHECK(strcmp(mp_maximg_ext(MP_MAXIMG_NONE), "") == 0);
}

MP_TEST(has_sums) {
    MP_CHECK(mpt_exfat_tiny(TMP "/tiny.exfat", NULL, 0) == 0);
    MP_CHECK_EQ_U64(mp_maximg_has_sums(TMP "/tiny.exfat"), MP_MAXIMG_EXFAT);
    MP_CHECK_EQ_U64(mp_maximg_has_sums(MPT_BASIC), 0);
    MP_CHECK_EQ_U64(mp_maximg_has_sums(FX "/basic.ffpfs"), 0);
}

MP_TEST(open_exfat) {
    mp_source *s = NULL;
    mp_err e = {{0}};
    MP_CHECK(mp_maximg_open(TMP "/tiny.exfat", MP_MAXIMG_EXFAT, &s, &e) == 0);
    if (s) {
        MP_CHECK(mp_source_find(s, "maxpack.sums") >= 0);
        mp_source_close(s);
    }
    MP_CHECK(mp_maximg_open(TMP "/tiny.exfat", MP_MAXIMG_NONE, &s, &e) != 0);
}

MP_TEST(dispatch_same_as_exfat) {
    mp_qv_report a, b;
    mp_err e = {{0}};
    MP_CHECK(mpt_exfat_tiny(TMP "/same.exfat", NULL, 0) == 0);
    int ra = mp_maximg_verify_quick(TMP "/same.exfat", NULL, NULL, &a, &e);
    int rb = mp_exfat_verify_quick(TMP "/same.exfat", NULL, NULL, &b, &e);
    MP_CHECK_EQ_U64(ra, MP_QV_CHECKED);
    MP_CHECK_EQ_U64(ra, rb);
    MP_CHECK_EQ_U64(a.ok, b.ok);
    MP_CHECK_EQ_U64(a.ok, 1);
    MP_CHECK_EQ_U64(a.volumes, b.volumes);
    MP_CHECK_EQ_U64(a.files, b.files);
    MP_CHECK_EQ_U64(a.total, b.total);
    MP_CHECK(a.files > 0 || a.volumes > 0);
    mp_qv_report_free(&a);
    mp_qv_report_free(&b);
}

MP_TEST(dispatch_unknown) {
    mp_qv_report r;
    mp_err e = {{0}};
    MP_CHECK_EQ_U64(mp_maximg_verify_quick(TMP "/basic.p5z", NULL, NULL, &r, &e), MP_QV_ERROR);
    MP_CHECK(strstr(e.msg, "not an .exfat, .ffpkg, .ffpfs or .ffpfsc image") != NULL);
    mp_qv_report_free(&r);
}

MP_TEST(dispatch_ffpkg) {   // a .ffpkg goes to mp_ffpkg_verify_quick: another tool's image is not MaxPack's
    mp_qv_report r, d;
    mp_err e = {{0}}, de = {{0}};
    int rc = mp_maximg_verify_quick(FX "/basic.ffpkg", NULL, NULL, &r, &e);
    MP_CHECK_EQ_U64(rc, MP_QV_NOT_MAXPACK);
    MP_CHECK_EQ_U64(mp_ffpkg_verify_quick(FX "/basic.ffpkg", NULL, NULL, &d, &de), rc);
    MP_CHECK_STR(e.msg, de.msg);
    mp_qv_report_free(&r);
    mp_qv_report_free(&d);
}

int main(void) {
    MP_RUN(kind_of);
    MP_RUN(ext);
    MP_RUN(has_sums);
    MP_RUN(open_exfat);
    MP_RUN(dispatch_same_as_exfat);
    MP_RUN(dispatch_unknown);
    MP_RUN(dispatch_ffpkg);
    MP_TEST_MAIN_END();
}
