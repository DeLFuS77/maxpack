// SPDX-License-Identifier: GPL-3.0-or-later
// What goes into a PS5 package and its param.json (mp_pkg_rules.c): the files left out, an Unreal game's
// Saved tree, the plain ELFs, the game's own licence, a full game, and the rewrites of param.json byte for
// byte.
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/sdk_rules.rs and source.rs at 0341b87.
// excluded takes upstream's leftovers_are_excluded_and_game_files_are_kept; unreal_saved its
// unreal_saved_folders_are_excluded and only_an_unreal_game_is_unreal; size_class_rewrite its
// size_class_follows_the_limits and rewrite_inserts_or_replaces_only_the_values; launch_rewrite its
// launch_rewrite_clears_update_and_patch_fields; drm_rewrite its a_non_standard_drm_is_rewritten_in_place;
// content_id_rewrite its the_packaged_param_json_names_the_id_it_is_built_under; content_version_word its
// content_version_packs_as_bcd. The executables' names and where an already fake-signed one holds its content ID follow
// fself.rs at 0341b87 (executable, self_header, fself_content_id_at; its only_a_fake_self_in_the_known_header_is_restamped).
// With this project's test content ID.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_hash.h"
#include "mp_json.h"
#include "mp_pkg_rules.h"
#include "mp_test.h"

#define CID "UP0000-PPSA01234_00-COPPERVALE000000"
#define GIB (1ull << 30)

static const char *const LEFT_OUT[] = {
    "sce_sys/param.sfo", "sce_sys/playgo-chunk.dat", "sce_sys/target-deltainfo.dat",
    "sce_sys/eboot.bin.auth_info", "sce_sys/disc_info.dat", "sce_sys/ext_info.dat",
    "sce_sys/imagedigs.dat", "sce_sys/playgo-hash-table.dat", "sce_sys/playgo-ficm.dat",
    "sce_sys/playgo-scenario.json", "sce_sys/playgo-manifest.xml", "sce_sys/playgo-chunk.crc",
    "sce_sys/pfsimage.xml", "sce_sys/pfs-region-hints.json", "sce_sys/param_cp_values.json",
    "sce_sys/pronunciation.sig", "sce_sys/origin-deltainfo.dat", "sce_sys/origin-param.json",
    "sce_sys/target-param.json", "sce_sys/origin-relocinfo.dat", "sce_sys/target-relocinfo.dat",
    "SCE_SYS/Param.SFO", "sce_suppl/x.bin", "sce_sc/keys/a", "game.gp5", "a/b.GP4", "x.esbak",
    "entitlements.txt", "Entitlement_Key.dat", "decrypted/eboot.bin", "playgo-languages/01-en-US.bin", "playgo-chunks/001.bin",
    ".gp5-assets/x/sce_sys/param.json", "data/x.playgo-scenario.json",
    // The AMPR emulator and the packs (D4), any case.
    "fakelib/libSceAmpr.sprx", "FAKELIB/libsceampr.sprx", "ampr_emu.index", "AMPR_EMU.INDEX",
    "ampr_zstd.index", "ampr_zstd-000.pak", "ampr_zstd_x", "ampr_lz4.index", "ampr_lz4-001.pak",
    "ampr_assets.index", "ampr_commands.bin", "apr_emu.log", "ampr_emu.log", "maxpack.sums",
};
static const char *const KEPT[] = {
    "eboot.bin", "sce_sys/param.json", "sce_sys/keystone", "sce_sys/icon0.dds", "sce_sys/about/right.sprx",
    "sce_sys/pfs-version.dat", "sce_sys/nptitle.dat", "sce_sys/trophy2/trophy00.ucp",
    "fakelib/libSceAgc.sprx", "fakelib/libScePlayGo.sprx", "data/sce_sys/param.sfo", "data/ampr_emu.index",
    "data/entitlements.txt", "data/decrypted/a.bin", "decrypted", "sce_sys/sub/param.sfo",
    // The CNT carries these two (D10): never in the image, but not "left out" either.
    "sce_sys/license.dat", "sce_sys/license.info",
    "data/Saved/defaults.bin", "nuts/saved/config/ps5/engine.ini",
};

MP_TEST(rules_excluded) {
    for (size_t i = 0; i < sizeof LEFT_OUT / sizeof *LEFT_OUT; i++) {
        const char *why = mp_pkg_excluded(LEFT_OUT[i]);
        if (!why || !*why) fprintf(stderr, "not left out: %s\n", LEFT_OUT[i]);
        MP_CHECK(why && *why);
    }
    for (size_t i = 0; i < sizeof KEPT / sizeof *KEPT; i++) {
        if (mp_pkg_excluded(KEPT[i])) fprintf(stderr, "left out: %s\n", KEPT[i]);
        MP_CHECK(mp_pkg_excluded(KEPT[i]) == NULL);
    }

    // An Unreal game's Saved tree is left out, and only in an Unreal game (upstream's pair of tests).
    const char *unreal[] = {"eboot.bin", "Game/Content/Paks/pakchunk0-PS5.pak", "Game/Saved/Config/x.ini"};
    const char *plain[] = {"eboot.bin", "Game/Saved/Config/x.ini", "data/Saved/defaults.bin"};
    MP_CHECK(mp_pkg_is_unreal(unreal, 3));
    MP_CHECK(!mp_pkg_is_unreal(plain, 3));
    const char *paks[] = {"Game/content/paks/global.utoc"};
    MP_CHECK(mp_pkg_is_unreal(paks, 1));
    const char *paks2[] = {"Game/Content/Paks/a.ucas"};
    MP_CHECK(mp_pkg_is_unreal(paks2, 1));
    const char *deep[] = {"eboot.bin", "Nuts/Content/Paks/sub/x.pak", "x.pak", "Nuts/Content/Paks/x.txt"};
    MP_CHECK(!mp_pkg_is_unreal(deep, 4));
    MP_CHECK(!mp_pkg_is_unreal(NULL, 0));

    const char *saved[] = {"engine/saved/config/ps5", "Nuts/Saved/Logs/x.log", "game/saved", "nuts/saved/",
                           "engine/saved/config/ps5/manifest.ini", "Engine/Saved/Config/PS5/Engine.ini",
                           "nuts/plugins/x/saved/config/ps5/a.ini", "Game/Saved/Config/x.ini"};
    for (size_t i = 0; i < sizeof saved / sizeof *saved; i++) {
        if (!mp_pkg_unreal_saved(saved[i])) fprintf(stderr, "not Saved: %s\n", saved[i]);
        MP_CHECK(mp_pkg_unreal_saved(saved[i]) != NULL);
    }
    const char *not_saved[] = {"saved/x.bin", "nuts/content/saved/x.uasset", "sce_sys/saved/x", "SCE_SYS/Saved/x",
                               "nuts/savedgames/x", "engine/config/basegame.ini", "nuts/plugins/x/saved/data.bin",
                               "eboot.bin", "", "/"};
    for (size_t i = 0; i < sizeof not_saved / sizeof *not_saved; i++) {
        if (mp_pkg_unreal_saved(not_saved[i])) fprintf(stderr, "Saved: %s\n", not_saved[i]);
        MP_CHECK(mp_pkg_unreal_saved(not_saved[i]) == NULL);
    }
}

static void put_cid(uint8_t *lic, const char *cid) {
    memcpy(lic + 0x20, cid, 36);
    uint8_t padded[48] = {0}, d[32];
    memcpy(padded, cid, 36);
    mp_sha256 s;
    mp_sha256_init(&s);
    mp_sha256_update(&s, padded, sizeof padded);
    mp_sha256_final(&s, d);
    memcpy(lic + 0x260, d, 16);
}

MP_TEST(rules_refusals) {
    const uint8_t elf[4] = {0x7F, 'E', 'L', 'F'}, self5[4] = {0x54, 0x14, 0xF5, 0xEE},
                  self4[4] = {0x4F, 0x15, 0x3D, 0x1D};
    MP_CHECK(mp_pkg_is_plain_elf("eboot.bin", elf));
    MP_CHECK(mp_pkg_is_plain_elf("sce_module/a.prx", elf));
    MP_CHECK(mp_pkg_is_plain_elf("FAKELIB/libX.SPRX", elf));
    MP_CHECK(mp_pkg_is_plain_elf("a/b/game.ELF", elf));
    MP_CHECK(mp_pkg_is_plain_elf("x.self", elf));
    MP_CHECK(mp_pkg_is_plain_elf("sub/EBOOT_x.BIN", elf));
    MP_CHECK(!mp_pkg_is_plain_elf("eboot.bin", self5));
    MP_CHECK(!mp_pkg_is_plain_elf("eboot.bin", self4));
    MP_CHECK(!mp_pkg_is_plain_elf("sce_module/a.prx", self5));
    MP_CHECK(!mp_pkg_is_plain_elf("sce_module/a.prx", self4));
    MP_CHECK(!mp_pkg_is_plain_elf("data/x.bin", elf));
    MP_CHECK(!mp_pkg_is_plain_elf("data/eboot.txt", elf));
    MP_CHECK(!mp_pkg_is_plain_elf("data/noteboot.bin", elf));
    MP_CHECK(!mp_pkg_is_plain_elf("", elf));

    uint8_t lic[1024] = {0};
    memcpy(lic, "RIF\0", 4);
    put_cid(lic, CID);
    MP_CHECK(mp_pkg_licence_ok(lic, sizeof lic, CID));
    MP_CHECK(!mp_pkg_licence_ok(lic, sizeof lic, "UP0000-PPSA01234_00-OTHERGAME0000000"));   // another game's
    MP_CHECK(!mp_pkg_licence_ok(lic, 1000, CID));
    MP_CHECK(!mp_pkg_licence_ok(lic, 1025, CID));
    MP_CHECK(!mp_pkg_licence_ok(NULL, 1024, CID));
    MP_CHECK(!mp_pkg_licence_ok(lic, sizeof lic, NULL));
    MP_CHECK(!mp_pkg_licence_ok(lic, sizeof lic, "UP0000-PPSA01234_00-SHORT"));
    uint8_t bad[1024];
    memcpy(bad, lic, sizeof bad);
    bad[0x260] ^= 1;   // a wrong IV
    MP_CHECK(!mp_pkg_licence_ok(bad, sizeof bad, CID));
    memcpy(bad, lic, sizeof bad);
    bad[2] = 'X';      // no RIF\0
    MP_CHECK(!mp_pkg_licence_ok(bad, sizeof bad, CID));
    memcpy(bad, lic, sizeof bad);
    bad[0x30] ^= 0x20;   // another content ID in the file
    MP_CHECK(!mp_pkg_licence_ok(bad, sizeof bad, CID));
    // Another game's well-formed licence is refused for this one, and good for its own.
    uint8_t other[1024] = {0};
    memcpy(other, "RIF\0", 4);
    put_cid(other, "UP0000-PPSA01234_00-OTHERGAME0000000");
    MP_CHECK(!mp_pkg_licence_ok(other, sizeof other, CID));
    MP_CHECK(mp_pkg_licence_ok(other, sizeof other, "UP0000-PPSA01234_00-OTHERGAME0000000"));

    // A full game only (D16).
    const char *game = "{\"applicationCategoryType\": 0, \"contentId\": \"" CID "\"}";
    const char *app = "{\"applicationCategoryType\": 65536}";
    const char *dlc = "{\"titleName\": \"Copper Vale\"}";
    MP_CHECK(mp_pkg_is_game((const uint8_t *)game, strlen(game), 1));
    MP_CHECK(!mp_pkg_is_game((const uint8_t *)game, strlen(game), 0));
    MP_CHECK(!mp_pkg_is_game((const uint8_t *)app, strlen(app), 1));
    MP_CHECK(!mp_pkg_is_game((const uint8_t *)dlc, strlen(dlc), 0));
    uint8_t bom_game[64] = {0xEF, 0xBB, 0xBF};
    memcpy(bom_game + 3, "{\"applicationCategoryType\":0}", 29);
    MP_CHECK(mp_pkg_is_game(bom_game, 32, 1));
    MP_CHECK(!mp_pkg_is_game(bom_game, 32, 0));
}

// The param.json of a dump, and what the package carries of it.
#define PARAM_IN                                                                                   \
    "{\n"                                                                                          \
    "  \"applicationCategoryType\": 0,\n"                                                          \
    "  \"applicationDrmType\": \"free\",\n"                                                        \
    "  \"addcont\": {\n"                                                                           \
    "    \"serviceIdForSharing\": [\"UP0000-PPSA01234_00\", \"UP0000-TEST00001_00\"]\n"            \
    "  },\n"                                                                                       \
    "  \"contentId\": \"" CID "\",\n"                                                              \
    "  \"contentVersion\": \"01.002.001\",\n"                                                      \
    "  \"kernel\": {\n"                                                                            \
    "    \"addcontMountLevel\": 2\n"                                                               \
    "  },\n"                                                                                       \
    "  \"originContentVersion\": \"01.000.000\",\n"                                                \
    "  \"targetContentVersion\": \"01.043.000\",\n"                                                \
    "  \"titleId\": \"TEST00001\",\n"                                                              \
    "  \"titleName\": \"Copper Vale\",\n"                                                          \
    "  \"versionFileUri\": \"https://example/version.xml\"\n"                                      \
    "}\n"
#define PARAM_OUT                                                                                  \
    "{\n"                                                                                          \
    "  \"attributePub\": 0,\n"                                                                     \
    "  \"applicationCategoryType\": 0,\n"                                                          \
    "  \"applicationDrmType\": \"standard\",\n"                                                    \
    "  \"addcont\": {\n"                                                                           \
    "    \"serviceIdForSharing\": [\"                   \", \"                   \"]\n"            \
    "  },\n"                                                                                       \
    "  \"contentId\": \"" CID "\",\n"                                                              \
    "  \"contentVersion\": \"01.002.001\",\n"                                                      \
    "  \"kernel\": {\n"                                                                            \
    "    \"addcontMountLevel\": 2\n"                                                               \
    "  },\n"                                                                                       \
    "  \"titleId\": \"PPSA01234\",\n"                                                              \
    "  \"titleName\": \"Copper Vale\",\n"                                                          \
    "  \"versionFileUri\": \"\"\n"                                                                 \
    "}\n"

// s with every "\n" a "\r\n" if crlf and a byte-order mark in front if bom; malloc'd, *n bytes.
static uint8_t *dress(const char *s, int crlf, int bom, size_t *n) {
    size_t cap = strlen(s) * 2 + 8, k = 0;
    uint8_t *o = malloc(cap);
    if (bom) o[k++] = 0xEF, o[k++] = 0xBB, o[k++] = 0xBF;
    for (; *s; s++) {
        if (crlf && *s == '\n') o[k++] = '\r';
        o[k++] = (uint8_t)*s;
    }
    *n = k;
    return o;
}

static int same(const uint8_t *a, size_t an, const char *b) {
    return a && an == strlen(b) && !memcmp(a, b, an);
}

// Rewrites s (the whole string) and says whether the result is want, byte for byte.
static int rewrites_to(const char *s, uint64_t unpacked, uint64_t files, const char *want) {
    uint8_t *out = NULL;
    size_t on = 0;
    char cid[37];
    mp_err e = {0};
    int rc = mp_pkg_param_rewrite((const uint8_t *)s, strlen(s), unpacked, files, &out, &on, cid, NULL, &e);
    int ok = rc == 0 && same(out, on, want);
    if (!ok) fprintf(stderr, "rc %d, got:\n%.*s\n", rc, (int)on, out ? (const char *)out : "(null)");
    free(out);
    return ok;
}

static int refused(const char *s, uint64_t files) {
    uint8_t *out = (uint8_t *)1;
    size_t on = 0;
    char cid[37];
    uint32_t ver;
    mp_err e = {0};
    int rc = mp_pkg_param_rewrite((const uint8_t *)s, strlen(s), GIB, files, &out, &on, cid, &ver, &e);
    return rc == -1 && out == NULL;
}

MP_TEST(rules_param) {
    char cid[37] = "";
    uint32_t ver = 0;
    mp_err e = {0};
    uint8_t *out = NULL;
    size_t on = 0;

    // Every shape the real dumps come in: LF or CRLF, with or without a byte-order mark. Only the named
    // values change; the rest comes out byte for byte (a new field takes the file's own line ending).
    for (int shape = 0; shape < 4; shape++) {
        size_t in_n, want_n;
        uint8_t *in = dress(PARAM_IN, shape & 1, shape & 2, &in_n);
        uint8_t *want = dress(PARAM_OUT, shape & 1, shape & 2, &want_n);
        memset(cid, 'x', 36);
        MP_CHECK(mp_pkg_param_rewrite(in, in_n, 3 * GIB, 10, &out, &on, cid, &ver, &e) == 0);
        int ok = out != NULL && on == want_n && !memcmp(out, want, on);
        if (!ok) fprintf(stderr, "shape %d:\n%.*s\n", shape, (int)on, out ? (const char *)out : "(null)");
        MP_CHECK(ok);
        MP_CHECK_STR(cid, CID);
        MP_CHECK_EQ_U64(ver, 0x01002001u);
        free(out);
        out = NULL;
        free(in);
        free(want);
    }

    // Done once, done: a second pass changes nothing.
    MP_CHECK(rewrites_to(PARAM_OUT, 3 * GIB, 10, PARAM_OUT));

    // One line, no spacing: only the values' bytes go; a titleId is added after the opening brace.
    MP_CHECK(rewrites_to("{\"contentId\":\"" CID "\",\"applicationDrmType\":\"free\",\"contentVersion\":\"01.001.000\"}",
                         GIB, 1,
                         "{\"titleId\":\"PPSA01234\",\"contentId\":\"" CID
                         "\",\"applicationDrmType\":\"standard\",\"contentVersion\":\"01.001.000\"}"));
    // A DRM type already standard (any case) and a titleId that agrees: nothing to do.
    {
        const char *ok = "{\"applicationDrmType\":\"Standard\",\"contentId\":\"" CID "\",\"titleId\":\"PPSA01234\"}";
        MP_CHECK(rewrites_to(ok, GIB, 1, ok));
    }
    // 01.001.000 is the word the upstream test gives.
    {
        const char *p = "{\"contentId\":\"" CID "\",\"contentVersion\":\"01.001.000\"}";
        MP_CHECK(mp_pkg_param_rewrite((const uint8_t *)p, strlen(p), GIB, 1, &out, &on, cid, &ver, &e) == 0);
        MP_CHECK_EQ_U64(ver, 0x01001000u);
        free(out);
        out = NULL;
        // No contentVersion, or not MM.mmm.ppp: 0.
        const char *q = "{\"contentId\":\"" CID "\",\"contentVersion\":\"1.2\"}";
        ver = 7;
        MP_CHECK(mp_pkg_param_rewrite((const uint8_t *)q, strlen(q), GIB, 1, &out, &on, cid, &ver, &e) == 0);
        MP_CHECK_EQ_U64(ver, 0);
        free(out);
        out = NULL;
        const char *r = "{\"contentId\":\"" CID "\"}";
        ver = 7;
        MP_CHECK(mp_pkg_param_rewrite((const uint8_t *)r, strlen(r), GIB, 1, &out, &on, cid, &ver, &e) == 0);
        MP_CHECK_EQ_U64(ver, 0);
        free(out);
        out = NULL;
    }

    // Size class: 170 GiB replaces attributePub in place and a level-2 mount comes down to 0; 100 GiB takes
    // the mount to 1; 200 GiB is the second large-package level.
    {
#define SC(att, lvl)                                                                                \
    "{\"applicationCategoryType\": 0, \"attributePub\": " att ", \"contentId\": \"" CID           \
    "\", \"titleId\": \"PPSA01234\", \"kernel\": {\"addcontMountLevel\": " lvl "}}"
        MP_CHECK(rewrites_to(SC("0", "2"), 170 * GIB, 1000, SC("1", "1")));
        MP_CHECK(rewrites_to(SC("0", "2"), 100 * GIB, 10, SC("0", "1")));
        MP_CHECK(rewrites_to(SC("0", "2"), 50 * GIB, 10, SC("0", "2")));
        MP_CHECK(rewrites_to(SC("1", "0"), 200 * GIB, 1000, SC("2", "0")));
        MP_CHECK(rewrites_to(SC("2", "0"), GIB, 10, SC("0", "0")));
        // Too many files for a large package.
        MP_CHECK(refused(SC("0", "0"), 600000) == 0);   // only at the unpacked size that needs one
        const char *big = SC("0", "0");
        MP_CHECK(mp_pkg_param_rewrite((const uint8_t *)big, strlen(big), 200 * GIB, 600000, &out, &on, cid, NULL, &e) == -1);
        MP_CHECK(out == NULL);
        // An app keeps both; so does a file that names no category.
        const char *app = "{\"applicationCategoryType\": 65536, \"contentId\": \"" CID "\", \"titleId\": \"PPSA01234\"}";
        MP_CHECK(rewrites_to(app, 200 * GIB, 10, app));
        const char *nocat = "{\"contentId\": \"" CID "\", \"titleId\": \"PPSA01234\"}";
        MP_CHECK(rewrites_to(nocat, 200 * GIB, 10, nocat));
        // A mount level the console has no such thing as.
        MP_CHECK(refused("{\"applicationCategoryType\": 0, \"contentId\": \"" CID "\", \"kernel\": {\"addcontMountLevel\": 3}}", 1));
    }

    // Upstream's insert test: a CRLF file gets a CRLF line.
    MP_CHECK(rewrites_to("{\r\n  \"applicationCategoryType\": 0,\r\n  \"contentId\": \"" CID "\",\r\n  \"titleId\": \"PPSA01234\"\r\n}\r\n",
                         GIB, 1,
                         "{\r\n  \"attributePub\": 0,\r\n  \"applicationCategoryType\": 0,\r\n  \"contentId\": \"" CID
                         "\",\r\n  \"titleId\": \"PPSA01234\"\r\n}\r\n"));

    // Refusals: a content ID of 35 or 37 characters, one with a character it never has, none, not JSON.
    MP_CHECK(refused("{\"contentId\": \"UP0000-PPSA01234_00-COPPERVALE00000\"}", 1));
    MP_CHECK(refused("{\"contentId\": \"UP0000-PPSA01234_00-COPPERVALE0000000\"}", 1));
    MP_CHECK(refused("{\"contentId\": \"UP0000-PPSA01234_00-COPPER VALE00000\"}", 1));
    MP_CHECK(refused("{\"contentId\": 12}", 1));
    MP_CHECK(refused("{\"titleName\": \"Copper Vale\"}", 1));
    MP_CHECK(refused("not json at all", 1));
    MP_CHECK(refused("", 1));
    MP_CHECK(mp_pkg_param_rewrite(NULL, 0, GIB, 1, &out, &on, cid, &ver, &e) == -1);

    // Removing the last field takes the comma before it; the first takes the one after.
    MP_CHECK(rewrites_to("{\"contentId\": \"" CID "\", \"titleId\": \"PPSA01234\", \"originContentVersion\": \"01.000.000\"}",
                         GIB, 1, "{\"contentId\": \"" CID "\", \"titleId\": \"PPSA01234\"}"));
    MP_CHECK(rewrites_to("{\"originContentVersion\": \"01.000.000\", \"targetContentVersion\": \"x\", \"contentId\": \"" CID
                         "\", \"titleId\": \"PPSA01234\"}",
                         GIB, 1, "{\"contentId\": \"" CID "\", \"titleId\": \"PPSA01234\"}"));

    // The same names in a nested object ahead of the top-level ones (and a serviceIdForSharing outside
    // addcont): only the top-level values change, the nested ones stay byte for byte.
    {
#define NESTED                                                                                         "\"other\": {\"titleId\": \"TEST00001\", \"contentId\": \"EP0000-TEST00001_00-OTHER00000000000\", "         "\"applicationDrmType\": \"free\", \"attributePub\": 7, \"versionFileUri\": \"u\", "                      "\"originContentVersion\": \"01.000.000\", \"addcontMountLevel\": 9, "                                  "\"serviceIdForSharing\": [\"KEEP-ME\"]}, \"list\": [{\"titleId\": \"x]\\\"}\"}], "
        const char *in = "{" NESTED "\"applicationCategoryType\": 0, \"applicationDrmType\": \"free\", "
                         "\"addcont\": {\"x\": {\"serviceIdForSharing\": [\"AA\"]}, \"serviceIdForSharing\": [\"UP0000-PPSA01234_00\"]}, "
                         "\"contentId\": \"" CID "\", \"titleId\": \"TEST00001\", \"attributePub\": 3, "
                         "\"kernel\": {\"addcontMountLevel\": 2}, \"versionFileUri\": \"https://x\", "
                         "\"originContentVersion\": \"01.000.000\"}";
        const char *want = "{" NESTED "\"applicationCategoryType\": 0, \"applicationDrmType\": \"standard\", "
                           "\"addcont\": {\"x\": {\"serviceIdForSharing\": [\"AA\"]}, \"serviceIdForSharing\": [\"                   \"]}, "
                           "\"contentId\": \"" CID "\", \"titleId\": \"PPSA01234\", \"attributePub\": 0, "
                           "\"kernel\": {\"addcontMountLevel\": 2}, \"versionFileUri\": \"\"}";
        MP_CHECK(rewrites_to(in, GIB, 10, want));
        // A top-level titleId that is missing is added, not borrowed from the nested one; a top-level
        // addcont that is missing blanks nothing.
        const char *in2 = "{\"other\": {\"titleId\": \"TEST00001\", \"serviceIdForSharing\": [\"KEEP\"]}, "
                          "\"contentId\": \"" CID "\"}";
        const char *want2 = "{\"titleId\":\"PPSA01234\",\"other\": {\"titleId\": \"TEST00001\", \"serviceIdForSharing\": [\"KEEP\"]}, "
                            "\"contentId\": \"" CID "\"}";
        MP_CHECK(rewrites_to(in2, GIB, 10, want2));
    }

    // Bytes that are not UTF-8 (the engine's JSON reader refuses them): a clean refusal, no cut anywhere.
    {
        uint8_t p[256];
        memcpy(p, "{\"junk\":\"", 9);
        memset(p + 9, 0xFF, 40);
        const char *rest = "\",\"contentId\":\"" CID "\",\"applicationDrmType\":\"free\"}";
        memcpy(p + 49, rest, strlen(rest));
        int rc = mp_pkg_param_rewrite(p, 49 + strlen(rest), GIB, 1, &out, &on, cid, NULL, &e);
        int kept = 0;   // accepted: the 40 bytes are still there, where the titleId pushed them
        for (size_t i = 0; rc == 0 && out && i + 40 <= on; i++) kept |= !memcmp(out + i, p + 9, 40);
        MP_CHECK(rc == -1 ? out == NULL : kept);
        free(out);
        out = NULL;
    }
}

// The rewrite keeps the output parsing as JSON with kernel.flexibleMemorySize as it was (0 when the file has none).
static int flexible_kept(const char *s, uint64_t want) {
    uint8_t *out = NULL;
    size_t on = 0;
    char cid[37];
    mp_err e = {0};
    if (mp_pkg_param_rewrite((const uint8_t *)s, strlen(s), GIB, 1, &out, &on, cid, NULL, &e) != 0) return 0;
    const uint8_t *t = out;
    size_t tn = on;
    while (tn >= 3 && t[0] == 0xEF && t[1] == 0xBB && t[2] == 0xBF) t += 3, tn -= 3;
    mp_json *j = mp_json_parse((const char *)t, tn, NULL);
    uint64_t got = 0;
    int ok = j != NULL;
    if (j && want) ok = mp_json_u64(mp_json_get(mp_json_get(j, "kernel"), "flexibleMemorySize"), &got) == 0 && got == want;
    if (j && mp_json_get(mp_json_get(j, "kernel"), "appSizeInGib")) ok = 0;
    mp_json_free(j);
    free(out);
    return ok;
}

// kernel.appSizeInGib: the console refuses a fake package that declares it, so the rewrite drops the member, in every
// position, and nothing else.
MP_TEST(rules_param_app_size) {
#define HEAD "{\n    \"contentId\": \"" CID "\",\n    \"titleId\": \"PPSA01234\",\n    \"applicationDrmType\": \"standard\",\n    "
    // A large game's shape: the first member of two, and the lines around it stay as they were.
    const char *big_in = HEAD "\"kernel\": {\n        \"appSizeInGib\": 320,\n        \"flexibleMemorySize\": 312475648\n    },\n    \"x\": 1\n}\n";
    const char *big_out = HEAD "\"kernel\": {\n        \"flexibleMemorySize\": 312475648\n    },\n    \"x\": 1\n}\n";
    MP_CHECK(rewrites_to(big_in, GIB, 1, big_out));
    MP_CHECK(flexible_kept(big_in, 312475648));
    // A middle member, and the last one (the comma before it goes).
    MP_CHECK(rewrites_to(HEAD "\"kernel\": {\"a\": 1, \"appSizeInGib\": 256, \"b\": 2}}",
                         GIB, 1, HEAD "\"kernel\": {\"a\": 1, \"b\": 2}}"));
    MP_CHECK(rewrites_to("{\"contentId\":\"" CID "\",\"titleId\":\"PPSA01234\",\"applicationDrmType\":\"standard\","
                         "\"kernel\":{\"flexibleMemorySize\":1,\"appSizeInGib\":256}}",
                         GIB, 1,
                         "{\"contentId\":\"" CID "\",\"titleId\":\"PPSA01234\",\"applicationDrmType\":\"standard\","
                         "\"kernel\":{\"flexibleMemorySize\":1}}"));
    MP_CHECK(rewrites_to(HEAD "\"kernel\": {\n        \"flexibleMemorySize\": 1,\n        \"appSizeInGib\": 256\n    }\n}\n",
                         GIB, 1, HEAD "\"kernel\": {\n        \"flexibleMemorySize\": 1\n    }\n}\n"));
    // The only member: an empty kernel, which is still JSON.
    MP_CHECK(rewrites_to(HEAD "\"kernel\": {\"appSizeInGib\": 320}}", GIB, 1, HEAD "\"kernel\": {}}"));
    MP_CHECK(flexible_kept(HEAD "\"kernel\": {\"appSizeInGib\": 320}}", 0));
    // Whatever the number says, as a string too; acSizeInGib and the rest of kernel stay.
    MP_CHECK(rewrites_to(HEAD "\"kernel\": {\"appSizeInGib\": 0,\"acSizeInGib\": 5}}", GIB, 1,
                         HEAD "\"kernel\": {\"acSizeInGib\": 5}}"));
    MP_CHECK(rewrites_to(HEAD "\"kernel\": {\"appSizeInGib\": \"3,}\", \"b\": 2}}", GIB, 1, HEAD "\"kernel\": {\"b\": 2}}"));
    // CRLF and a byte-order mark: still there, the member gone.
    for (int shape = 1; shape < 4; shape++) {
        size_t in_n, want_n;
        uint8_t *in = dress(big_in, shape & 1, shape & 2, &in_n);
        uint8_t *want = dress(big_out, shape & 1, shape & 2, &want_n);
        uint8_t *out = NULL;
        size_t on = 0;
        char cid[37];
        mp_err e = {0};
        MP_CHECK(mp_pkg_param_rewrite(in, in_n, GIB, 1, &out, &on, cid, NULL, &e) == 0);
        MP_CHECK(out != NULL && on == want_n && !memcmp(out, want, on));
        free(out);
        free(in);
        free(want);
    }
    // No kernel, a kernel without it, or one that is not an object: unchanged. An appSizeInGib that is not a member of the
    // top-level kernel (top level, nested elsewhere, in a kernel inside another object) stays.
    const char *none = HEAD "\"x\": 1}";
    MP_CHECK(rewrites_to(none, GIB, 1, none));
    const char *without = HEAD "\"kernel\": {\"flexibleMemorySize\": 1}}";
    MP_CHECK(rewrites_to(without, GIB, 1, without));
    const char *scalar = HEAD "\"kernel\": 7, \"appSizeInGib\": 5}";
    MP_CHECK(rewrites_to(scalar, GIB, 1, scalar));
    const char *elsewhere = HEAD "\"appSizeInGib\": 320, \"other\": {\"kernel\": {\"appSizeInGib\": 1}, \"appSizeInGib\": 2}, "
                                 "\"kernel\": {\"deep\": {\"appSizeInGib\": 3}, \"flexibleMemorySize\": 1}}";
    MP_CHECK(rewrites_to(elsewhere, GIB, 1, elsewhere));
    // A key that only looks like it, inside a string.
    const char *text = HEAD "\"kernel\": {\"note\": \"\\\"appSizeInGib\\\": 1,\", \"flexibleMemorySize\": 1}}";
    MP_CHECK(rewrites_to(text, GIB, 1, text));
#undef HEAD
}

static void le(uint8_t *p, uint64_t v, int n) {
    for (int i = 0; i < n; i++) p[i] = (uint8_t)(v >> (8 * i));
}

// The first n bytes of a SELF as make_fself writes it (fself.rs): magic, version 00 01 01 12, key type 0x101 at 8,
// header size hs at 0xC; the ex-info at hs - 0x70 (paid 0x3100000000000002, program type ptype at +8), the NPDRM block
// at hs - 0x30 (type 3, a zero content ID at +0x10).
static void fself(uint8_t *b, size_t n, const char *magic, uint16_t hs, uint64_t ptype) {
    memset(b, 0, n);
    memcpy(b, magic, 4);
    memcpy(b + 4, "\x00\x01\x01\x12", 4);
    le(b + 8, 0x101, 4);
    le(b + 0xC, hs, 2);
    le(b + hs - 0x70, 0x3100000000000002ull, 8);
    le(b + hs - 0x70 + 8, ptype, 8);
    le(b + hs - 0x30, 3, 2);
}

MP_TEST(rules_fself) {
    // D5's names
    MP_CHECK(mp_pkg_is_executable("eboot.bin"));
    MP_CHECK(mp_pkg_is_executable("sub/EBOOT_x.BIN"));
    MP_CHECK(mp_pkg_is_executable("sce_module/a.prx"));
    MP_CHECK(mp_pkg_is_executable("FAKELIB/libX.SPRX"));
    MP_CHECK(mp_pkg_is_executable("a/b/game.ELF"));
    MP_CHECK(mp_pkg_is_executable("x.self"));
    MP_CHECK(!mp_pkg_is_executable("data/x.bin"));
    MP_CHECK(!mp_pkg_is_executable("data/eboot.txt"));
    MP_CHECK(!mp_pkg_is_executable("data/noteboot.bin"));
    MP_CHECK(!mp_pkg_is_executable("eboot.bin/x.dat"));
    MP_CHECK(!mp_pkg_is_executable(""));
    MP_CHECK(!mp_pkg_is_executable(NULL));

    // A real dump's eboot.bin: header size 0x560, the content ID at 0x540; a PS4 SELF alike.
    uint8_t b[0x600], c[0x600];
    fself(b, sizeof b, "\x54\x14\xF5\xEE", 0x560, 1);
    MP_CHECK_EQ_U64(MP_PKG_CID_PREFIX, 19);
    MP_CHECK_EQ_U64(mp_pkg_fself_content_id_at(b, sizeof b, sizeof b), 0x540);
    MP_CHECK_EQ_U64(mp_pkg_fself_content_id_at(b, 0x560, 0x10000), 0x540);   // the header read, the file bigger
    fself(c, sizeof c, "\x4F\x15\x3D\x1D", 0x200, 1);
    MP_CHECK_EQ_U64(mp_pkg_fself_content_id_at(c, sizeof c, sizeof c), 0x1E0);
    // a content ID there already: the same place (the caller compares)
    memcpy(b + 0x540, CID, 19);
    MP_CHECK_EQ_U64(mp_pkg_fself_content_id_at(b, sizeof b, sizeof b), 0x540);

    // Left as it is: a header not all read, or bigger than the file, or too small for the blocks; a Sony-signed SELF
    // (program type 4); no NPDRM block; make_fself's newer header (version 0x10, key type 0x10000101), whose layout is
    // not confirmed; another version or key type; a plain ELF; nothing.
    MP_CHECK_EQ_U64(mp_pkg_fself_content_id_at(b, 0x55F, sizeof b), 0);
    MP_CHECK_EQ_U64(mp_pkg_fself_content_id_at(b, sizeof b, 0x55F), 0);
    memcpy(c, b, sizeof c);
    le(c + 0xC, 0x6F, 2);
    MP_CHECK_EQ_U64(mp_pkg_fself_content_id_at(c, sizeof c, sizeof c), 0);
    memcpy(c, b, sizeof c);
    le(c + 0x4F8, 4, 8);
    MP_CHECK_EQ_U64(mp_pkg_fself_content_id_at(c, sizeof c, sizeof c), 0);
    memcpy(c, b, sizeof c);
    le(c + 0x530, 2, 2);
    MP_CHECK_EQ_U64(mp_pkg_fself_content_id_at(c, sizeof c, sizeof c), 0);
    memcpy(c, b, sizeof c);
    c[4] = 0x10;
    le(c + 8, 0x10000101, 4);
    MP_CHECK_EQ_U64(mp_pkg_fself_content_id_at(c, sizeof c, sizeof c), 0);
    memcpy(c, b, sizeof c);
    c[7] = 0x13;
    MP_CHECK_EQ_U64(mp_pkg_fself_content_id_at(c, sizeof c, sizeof c), 0);
    memcpy(c, b, sizeof c);
    le(c + 8, 0x100, 4);
    MP_CHECK_EQ_U64(mp_pkg_fself_content_id_at(c, sizeof c, sizeof c), 0);
    memcpy(c, b, sizeof c);
    memcpy(c, "\x7F" "ELF", 4);
    MP_CHECK_EQ_U64(mp_pkg_fself_content_id_at(c, sizeof c, sizeof c), 0);
    MP_CHECK_EQ_U64(mp_pkg_fself_content_id_at(b, 0xD, sizeof b), 0);
    MP_CHECK_EQ_U64(mp_pkg_fself_content_id_at(NULL, 0, 0), 0);
}

int main(void) {
    MP_RUN(rules_excluded);
    MP_RUN(rules_refusals);
    MP_RUN(rules_param);
    MP_RUN(rules_param_app_size);
    MP_RUN(rules_fself);
    MP_TEST_MAIN_END();
}
