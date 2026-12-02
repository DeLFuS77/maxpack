// SPDX-License-Identifier: GPL-3.0-or-later
// Conversions into and out of an .ffpkg with nothing compressed again: a .p5z into an .ffpkg (mp_unpack_to into
// mp_pack_out_ffpkg), and a MaxPack .exfat into an .ffpkg and back (mp_maximg_copy), each stored file checked
// against maxpack.sums on the way; a damaged source refused with nothing left, and another tool's image packed
// as any source is.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_convert_fixture.h"
#include "mp_grow.h"
#include "mp_p5z_internal.h"

#define FX MP_FIXTURES_DIR
#define TMP MP_TEST_TMP "/ffpkg_convert"
#define LIMIT MP_ZPK_VOLUME_LIMIT
#define SMALL 262208
#define V1 TMP "/v1.p5z"       // MPT_BASIC packed with volumes of SMALL bytes
#define GROWN TMP "/g.p5z"     // V1 after an update (need_grown)
#define X1 TMP "/x1.exfat"     // MPT_BASIC packed into an .exfat with volumes of SMALL bytes

static int need_v1(void) {
    if (mp_path_kind(V1) == 1) return 0;
    return mpt_pack_vol(MPT_BASIC, V1, 1, NULL, SMALL);
}

// X1, made once: a MaxPack .exfat of MPT_BASIC with several volumes.
static int need_x1(void) {
    if (mp_path_kind(X1) == 1) return 0;
    mpt_xpack k = mpt_pack_exfat(MPT_BASIC, X1, NULL, SMALL, NULL, 0);
    if (k.rc != 0) MP_FAIL_("the .exfat: %s", k.e.msg);
    return k.rc == 0 ? 0 : -1;
}

// A .p5z as packed: each volume of the image is the .p5z's, its files are those of unpack --folder.
MP_TEST(p5z_packs_identical) {
    if (need_v1() != 0) return;
    mpt_cv_p5z_packs_identical(V1, TMP "/v1.ffpkg", TMP "/v1_folder");
}

// GROWN, made once: V1 updated to its next version, random.bin's first 4096 bytes changed to zeros, so its first
// chunk is stored smaller and the chunks after it move (the packs laid out again get a new archive_id).
static int need_grown(void) {
    if (mp_path_kind(GROWN) == 1) return 0;
    if (need_v1() != 0) return -1;
    mp_p5z *p = mpt_cv_open_p5z(V1);
    mp_err e = {{0}};
    mpt_clear(TMP "/dump2");
    int rc = p ? mp_unpack_original(p, TMP "/dump2", 2, 0, &e) : -1;
    mp_p5z_close(p);
    if (rc != 0) {
        MP_FAIL_("unpack --original: %s", e.msg);
        return -1;
    }
    size_t n = 0;
    uint8_t *b = mpt_slurp(TMP "/dump2/random.bin", &n);
    MP_CHECK(b && n > 4096);
    if (!b || n <= 4096) {
        free(b);
        return -1;
    }
    memset(b, 0, 4096);
    mpt_put(TMP "/dump2/random.bin", b, n);
    free(b);
    mp_set_mtime(TMP "/dump2/random.bin", 1714979400, NULL);
    mpt_put_text(TMP "/dump2/sce_sys/param.json", "{\"titleId\": \"TEST00001\", \"contentVersion\": \"01.001.000\"}");
    mp_set_mtime(TMP "/dump2/sce_sys/param.json", 1714979400, NULL);
    mpt_copy_file(V1, GROWN);
    mp_grow_opts go;
    mp_grow_opts_default(&go);
    go.threads = 2;
    go.progress = 0;
    go.force = 1;
    go.volume_limit = SMALL;
    mp_grow_result gr;
    rc = mp_grow_update(GROWN, TMP "/dump2", &go, &gr, &e);
    mpt_clear(TMP "/dump2");
    if (rc != 0) {
        MP_FAIL_("update: %s", e.msg);
        mpt_clear(GROWN);
        return -1;
    }
    return 0;
}

// A .p5z that grew (update): its volumes laid out again, as unpack --folder lays them out at the same limit.
MP_TEST(p5z_grown_relaid) {
    if (need_grown() != 0) return;
    mp_p5z *p = mpt_cv_open_p5z(GROWN);
    MP_CHECK(p && mp_p5z_version(p) == 2);
    uint8_t old_aid[16] = {0};
    if (p) memcpy(old_aid, mp_p5z_manifest(p)->archive_id, 16);
    mp_p5z_close(p);
    mpt_cv_conv c = mpt_cv_convert(GROWN, TMP "/g.ffpkg", SMALL, NULL);
    if (!mpt_cv_converted(&c, "grown")) return;
    MP_CHECK_EQ_U64(c.r.relaid, 1);
    // maxpack.sums has the archive_id of the packs laid out again, not the .p5z's
    mp_source *img = mpt_cv_open_src(TMP "/g.ffpkg");
    mp_sums s;
    size_t n = 0;
    uint8_t *zidx = img ? mpt_source_whole(img, "ampr_zstd.index", &n) : NULL;
    if (zidx && n >= 40 && mpt_cv_read_sums(TMP "/g.ffpkg", &s)) {
        MP_CHECK(memcmp(s.man.archive_id, zidx + 24, 16) == 0);
        MP_CHECK(memcmp(s.man.archive_id, old_aid, 16) != 0);
        mp_sums_free(&s);
    } else {
        MP_FAIL_("the image's ampr_zstd.index or maxpack.sums");
    }
    free(zidx);
    mp_source_close(img);
    if (mpt_cv_unpack_folder(GROWN, TMP "/g_folder", SMALL) != 0) return;
    MP_CHECK(mp_path_kind(TMP "/g_folder/ampr_zstd-002.pak") == 1);
    MP_CHECK(mpt_cv_image_is_folder(TMP "/g.ffpkg", TMP "/g_folder"));
    MP_CHECK_EQ_U64(c.r.bytes, mpt_dir_size(TMP "/g_folder"));
    MP_CHECK(mpt_cv_quick_ok(TMP "/g.ffpkg"));
    MP_CHECK(mpt_idx3_matches_image(TMP "/g.ffpkg"));
    mpt_clear(TMP "/g_folder");
    mpt_clear(TMP "/g.ffpkg");
}

// With a runtime: that file at fakelib/libSceAmpr.sprx and its row in ampr_emu.index, the dump's own runtime
// marked replaced, and a .p5z's runtime replaced by another.
MP_TEST(p5z_with_runtime) {
    if (need_v1() != 0) return;
    mpt_cv_p5z_with_runtime(MPT_BASIC, V1, TMP, ".ffpkg");
}

// A MaxPack .exfat with several volumes into an .ffpkg, and that .ffpkg into an .exfat: the three have the same
// maxpack.sums, byte for byte, and the same bytes in every file it lists; both copies verify.
MP_TEST(exfat_to_ffpkg_and_back) {
    if (need_x1() != 0) return;
    mpt_cv_copied c = mpt_cv_copy(X1, TMP "/y.ffpkg");
    if (!mpt_cv_copy_ok(&c, "the .exfat into an .ffpkg")) return;
    mpt_cv_copied d = mpt_cv_copy(TMP "/y.ffpkg", TMP "/z.exfat");
    if (!mpt_cv_copy_ok(&d, "the .ffpkg into an .exfat")) return;
    MP_CHECK(mp_maximg_has_sums(TMP "/y.ffpkg") == MP_MAXIMG_FFPKG);
    MP_CHECK(mp_maximg_has_sums(TMP "/z.exfat") == MP_MAXIMG_EXFAT);
    mp_sums s;
    if (!mpt_cv_read_sums(X1, &s)) return;
    size_t vols = 0;
    uint64_t stored = 0, originals = 0;
    for (size_t i = 0; i < s.nstored; i++) {
        vols += s.stored[i].kind == MP_SUMS_VOLUME;
        stored += s.stored[i].size;
    }
    for (size_t i = 0; i < s.man.n; i++)
        if (!(s.man.v[i].flags & MP_MANIFEST_REPLACED)) originals += s.man.v[i].size;
    MP_CHECK(vols >= 2);
    MP_CHECK_EQ_U64(c.r.bytes, stored);
    MP_CHECK_EQ_U64(d.r.bytes, stored);
    MP_CHECK_EQ_U64(c.r.original_bytes, originals);
    MP_CHECK(mpt_cv_same_sums(X1, TMP "/y.ffpkg"));
    MP_CHECK(mpt_cv_same_sums(X1, TMP "/z.exfat"));
    MP_CHECK(mpt_cv_same_stored(X1, TMP "/y.ffpkg", &s));
    MP_CHECK(mpt_cv_same_stored(X1, TMP "/z.exfat", &s));
    mp_sums_free(&s);
    MP_CHECK(mpt_cv_quick_ok(TMP "/y.ffpkg"));
    MP_CHECK(mpt_cv_quick_ok(TMP "/z.exfat"));
    MP_CHECK(mpt_idx3_matches_image(TMP "/y.ffpkg"));
    MP_CHECK(mpt_idx3_matches_image(TMP "/z.exfat"));
    mpt_clear(TMP "/y.ffpkg");
    mpt_clear(TMP "/z.exfat");
}

// Two copies of the same image give the same bytes.
MP_TEST(copy_deterministic) {
    if (need_x1() != 0) return;
    mpt_cv_copy_deterministic(X1, TMP "/a.ffpkg", TMP "/b.ffpkg");
}

// A MaxPack image one of whose files no longer matches maxpack.sums: the copy stops with that file's name and
// leaves nothing, so a damaged file is never vouched for by the new image's maxpack.sums.
MP_TEST(copy_damaged_source) {
    const char *bad = TMP "/damaged.exfat";
    mpt_clear(bad);
    mpt_parent_dirs(bad);
    if (mpt_exfat_tiny(bad, NULL, 0) != 0) {
        MP_FAIL_("the tiny image could not be written");
        return;
    }
    mpt_cv_flip(bad, 917504);   // cluster 14: data/three.bin
    mpt_cv_copy_damaged(bad, TMP "/damaged.ffpkg");
    mpt_clear(bad);
}

// Another tool's image has no maxpack.sums: it is not copied.
MP_TEST(copy_not_maxpack) {
    mpt_cv_copied c = mpt_cv_copy(MPT_BASIC, TMP "/other.ffpkg");
    MP_CHECK_EQ_U64(c.rc, (uint64_t)(int64_t)MP_VERIFY_NOT_MAXPACK);
    MP_CHECK_EQ_U64(mp_path_kind(TMP "/other.ffpkg"), 0);
}

// Another tool's .ffpkg is packed as any source is (the command line takes this path for it): the .exfat's
// maxpack.sums lists its files.
MP_TEST(foreign_is_compressed) {
    MP_CHECK_EQ_U64(mp_maximg_has_sums(FX "/profile.ffpkg"), 0);
    mpt_xpack k = mpt_pack_exfat(FX "/profile.ffpkg", TMP "/profile.exfat", NULL, LIMIT, NULL, 0);
    if (k.rc != 0) {
        MP_FAIL_("profile.ffpkg into an .exfat: %s", k.e.msg);
        return;
    }
    mp_source *src = mpt_cv_open_src(FX "/profile.ffpkg");
    mp_sums s;
    if (src && mpt_cv_read_sums(TMP "/profile.exfat", &s)) {
        MP_CHECK(s.man.n > 0);
        for (size_t i = 0; i < mp_source_count(src); i++) {
            const char *path = mp_source_entry(src, i)->path;
            int listed = 0;
            for (size_t j = 0; j < s.man.n && !listed; j++) listed = !strcmp(s.man.v[j].path, path);
            if (!listed) MP_FAIL_("%s is not in the .exfat's maxpack.sums", path);
        }
        mp_sums_free(&s);
    }
    mp_source_close(src);
    MP_CHECK(mpt_cv_quick_ok(TMP "/profile.exfat"));
    mpt_clear(TMP "/profile.exfat");
}

int main(void) {
    mpt_clear(TMP);
    MP_RUN(p5z_packs_identical);
    MP_RUN(p5z_grown_relaid);
    MP_RUN(p5z_with_runtime);
    MP_RUN(exfat_to_ffpkg_and_back);
    MP_RUN(copy_deterministic);
    MP_RUN(copy_damaged_source);
    MP_RUN(copy_not_maxpack);
    MP_RUN(foreign_is_compressed);
    mpt_clear(TMP);
    MP_TEST_MAIN_END();
}
