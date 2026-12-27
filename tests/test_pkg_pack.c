// SPDX-License-Identifier: GPL-3.0-or-later
// pack --pkg (mp_pkg_pack): a game written as a folder (SELF executables, its own licence and keystone, an icon, its
// old PlayGo table, and what a package leaves out: the AMPR emulator and its index, a .esbak) packed into a PS5
// package from the folder, from a .p5z of it and from a MaxPack .exfat of it (one of them keeping the game's own AMPR
// runtime as its own, which it does not give back as an original). The engine's reader gives back every
// file that went in, byte for byte (param.json rewritten, the licence from the CNT), none of those left out, and the
// generated PlayGo table rather than the game's; the .p5z gives the same bytes as the folder; a passcode of its own
// (the licence reads back only with it), with 1 or 8 threads alike. The refusals, each with its code and nothing
// left at the output: a plain ELF, no licence or another game's, no keystone, a DLC or an app, a name a package
// cannot hold, a param.json that is not JSON, a cancel; a MaxPack image whose dump is not whole. left_out counts every
// file of the source the package does not carry: what a MaxPack image does not give back, and the leftovers left out
// (gather's skipped), among them. The package's content
// ID in the executables that are fake SELFs already, from the folder and from a MaxPack .exfat (as ps5upload's builds
// write it: fself.rs at 0341b87), and nowhere else.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_describe.h"
#include "mp_exfat_fixture.h"
#include "mp_fpkg.h"
#include "mp_hash.h"
#include "mp_originals.h"
#include "mp_parallel.h"
#include "mp_pkg_pack.h"
#include "mp_test.h"

#include "playgo_fixture.h"

#define TMP MP_TEST_TMP "/pkg_pack"
#define FOLDER TMP "/game"
#define CID "UP0000-PPSA01234_00-COPPERVALE000000"
#define OTHER_CID "UP0000-PPSA01234_00-COPPERVALE000001"   // a licence for another content ID

// What the game is made with: the base game, or one thing changed.
enum {
    G_NO_LICENCE = 1,
    G_OTHER_LICENCE = 2,
    G_NO_KEYSTONE = 4,
    G_PLAIN_ELF = 8,
    G_DLC = 16,          // a DLC's param.json, and no eboot.bin
    G_APP = 32,          // an app's param.json (applicationCategoryType 1)
    G_BAD_NAME = 64,     // a name with é (0xC3 0xA9)
    G_NO_AMPR = 128,     // without fakelib/libSceAmpr.sprx and ampr_emu.index
    G_AC_450 = 256,      // addcont.acSizeInGib 450
    G_BAD_PARAM = 512,   // a param.json that is not JSON
    G_FSELF = 1024,      // eboot.bin and sce_module/a.prx fake SELFs as make_fself writes them, and FSELF_OTHERS
    G_APP_SIZE = 2048,   // kernel.appSizeInGib 320 beside flexibleMemorySize, which the console refuses in a package
};

// With G_FSELF: the fake SELFs that get the package's content ID, and the files beside them that are left as they are: a
// Sony-signed SELF (program type 4), one in make_fself's newer header, and a fake SELF's bytes under a data file's name.
static const char *const FSELF_SET[] = {"eboot.bin", "sce_module/a.prx"};
static const char *const FSELF_OTHERS[] = {"sce_module/sony.prx", "sce_module/newer.sprx", "data/fself.bin"};
#define CID_AT 0x540   // where a real dump's eboot.bin holds it: header size 0x560, its NPDRM block at 0x530

// The files of the base game the package leaves out (D4); the game's own playgo-chunk.dat is among them, and the
// package has its generated one there.
static const char *const LEFT_OUT[] = {"fakelib/libSceAmpr.sprx", "ampr_emu.index", "sce_sys/playgo-chunk.dat",
                                       "x.esbak"};
// What the package's reader adds: the generated PlayGo tables, and the icons the CNT always has.
static const char *const ADDED[] = {"sce_sys/playgo-chunk.dat", "sce_sys/playgo-hash-table.dat",
                                    "sce_sys/playgo-ficm.dat", "sce_sys/playgo-scenario.json", "sce_sys/icon0.png",
                                    "sce_sys/icon0.dds"};

static int listed(const char *const *v, size_t n, const char *path) {
    for (size_t i = 0; i < n; i++)
        if (!strcmp(v[i], path)) return 1;
    return 0;
}

static void sha256(const void *p, size_t n, uint8_t out[32]) {
    mp_sha256 s;
    mp_sha256_init(&s);
    mp_sha256_update(&s, p, n);
    mp_sha256_final(&s, out);
}

// Bytes from a seed (splitmix64).
static void seeded(uint8_t *p, size_t n, uint64_t seed) {
    for (size_t i = 0; i < n; i++) {
        uint64_t x = seed + 0x9E3779B97F4A7C15ull * (i + 1);
        x = (x ^ (x >> 30)) * 0xBF58476D1CE4E5B9ull;
        x = (x ^ (x >> 27)) * 0x94D049BB133111EBull;
        p[i] = (uint8_t)(x ^ (x >> 31));
    }
}

// Numbered English sentences.
static void text(uint8_t *p, size_t n, unsigned seed) {
    static const char *const S[] = {"The copper vale lies quiet under the morning fog. ",
                                    "A lantern swings by the old mill, and the river answers. ",
                                    "Every gear in the clock tower turns for a reason. ",
                                    "She counted the steps to the gate: forty-two, as always. "};
    size_t at = 0;
    unsigned k = seed;
    while (at < n) {
        char line[96];
        int m = snprintf(line, sizeof line, "%u. %s", k, S[(k * 7 + seed) % 4]);
        for (int i = 0; i < m && at < n; i++) p[at++] = (uint8_t)line[i];
        k++;
    }
}

enum { K_SEEDED, K_TEXT, K_SELF, K_ELF };

// dir/rel, n bytes of that kind (a SELF or a plain ELF: its magic, then text).
static void put_kind(const char *dir, const char *rel, size_t n, int kind, unsigned seed) {
    char path[512];
    snprintf(path, sizeof path, "%s/%s", dir, rel);
    uint8_t *b = malloc(n ? n : 1);
    if (!b) {
        MP_FAIL_("out of memory");
        return;
    }
    if (kind == K_SEEDED) seeded(b, n, seed);
    else text(b, n, seed);
    if (kind == K_SELF && n >= 4) memcpy(b, "\x54\x14\xF5\xEE", 4);
    if (kind == K_ELF && n >= 4) memcpy(b, "\x7F" "ELF", 4);
    mpt_put(path, b, n);
    free(b);
}

static void put_bytes(const char *dir, const char *rel, const void *p, size_t n) {
    char path[512];
    snprintf(path, sizeof path, "%s/%s", dir, rel);
    mpt_put(path, p, n);
}

static void le(uint8_t *p, uint64_t v, int n) {
    for (int i = 0; i < n; i++) p[i] = (uint8_t)(v >> (8 * i));
}

// dir/rel, n bytes (at least 0x560) of a SELF as make_fself writes it (fself.rs) and a real dump's eboot.bin has it:
// magic, version 00 01 01 12, key type 0x101 at 8 (newer: its newer header, version 0x10 and key type 0x10000101),
// header size 0x560 at 0xC; the ex-info at 0x4F0 (paid 0x3100000000000002, program type ptype at 0x4F8), the NPDRM
// block at 0x530 (type 3, a zero content ID at CID_AT); then text.
static void put_fself(const char *dir, const char *rel, size_t n, uint64_t ptype, int newer, unsigned seed) {
    uint8_t *b = malloc(n);
    if (!b) {
        MP_FAIL_("out of memory");
        return;
    }
    text(b, n, seed);
    memset(b, 0, 0x560);
    memcpy(b, "\x54\x14\xF5\xEE", 4);
    memcpy(b + 4, newer ? "\x10\x01\x01\x12" : "\x00\x01\x01\x12", 4);
    le(b + 8, newer ? 0x10000101 : 0x101, 4);
    le(b + 0xC, 0x560, 2);
    le(b + 0x4F0, 0x3100000000000002ull, 8);
    le(b + 0x4F8, ptype, 8);
    le(b + 0x530, 3, 2);
    put_bytes(dir, rel, b, n);
    free(b);
}

// A well-formed licence for cid (D10): RIF\0, the content ID at 0x20, SHA-256(cid48)[0:16] at 0x260.
static void licence(uint8_t lic[1024], const char *cid) {
    seeded(lic, 1024, 77);
    memcpy(lic, "RIF\0", 4);
    memcpy(lic + 0x20, cid, 36);
    uint8_t cid48[48] = {0}, d[32];
    memcpy(cid48, cid, 36);
    sha256(cid48, sizeof cid48, d);
    memcpy(lic + 0x260, d, 16);
}

// The game in dir (emptied first), with flags.
static void make_game(const char *dir, unsigned flags) {
    mpt_clear(dir);
    char param[640];
    if (flags & G_DLC)
        snprintf(param, sizeof param, "{\"contentId\":\"%s\",\"titleId\":\"PPSA01234\",\"contentVersion\":"
                                      "\"01.000.000\"}",
                 CID);
    else
        snprintf(param, sizeof param,
                 "{\"contentId\":\"%s\",\"titleId\":\"PPSA01234\",\"applicationCategoryType\":%d,"
                 "\"applicationDrmType\":\"free\",\"contentVersion\":\"01.000.000\",%s%s"
                 "\"localizedParameters\":{\"defaultLanguage\":\"en-US\",\"en-US\":{\"titleName\":"
                 "\"Copper Vale\"}}}",
                 CID, flags & G_APP ? 1 : 0, flags & G_AC_450 ? "\"addcont\":{\"acSizeInGib\":450}," : "",
                 flags & G_APP_SIZE ? "\"kernel\":{\"appSizeInGib\":320,\"flexibleMemorySize\":312475648}," : "");
    if (flags & G_BAD_PARAM) snprintf(param, sizeof param, "{\"contentId\":\"%s\",", CID);
    put_bytes(dir, "sce_sys/param.json", param, strlen(param));
    if (!(flags & G_NO_KEYSTONE)) put_kind(dir, "sce_sys/keystone", 96, K_SEEDED, 1);
    if (!(flags & G_NO_LICENCE)) {
        uint8_t lic[1024];
        licence(lic, flags & G_OTHER_LICENCE ? OTHER_CID : CID);
        put_bytes(dir, "sce_sys/license.dat", lic, sizeof lic);
        put_kind(dir, "sce_sys/license.info", 512, K_SEEDED, 2);
    }
    put_kind(dir, "sce_sys/icon0.png", 3000, K_SEEDED, 3);
    uint8_t chunk[64] = {0};   // the game's own PlayGo table: 3 chunks
    memcpy(chunk, "plgx", 4);
    chunk[0x0A] = 3;
    put_bytes(dir, "sce_sys/playgo-chunk.dat", chunk, sizeof chunk);
    if (!(flags & G_DLC)) put_kind(dir, "eboot.bin", 300000, flags & G_PLAIN_ELF ? K_ELF : K_SELF, 1);
    put_kind(dir, "sce_module/libc.prx", 70000, K_SELF, 2);
    put_kind(dir, "fakelib/libSceAgc.sprx", 40000, K_SELF, 3);
    if (!(flags & G_NO_AMPR)) {
        put_kind(dir, "fakelib/libSceAmpr.sprx", 20000, K_SELF, 4);
        put_kind(dir, "ampr_emu.index", 500, K_TEXT, 5);
    }
    put_kind(dir, "x.esbak", 100, K_TEXT, 6);
    put_kind(dir, "data/text.txt", 1000000, K_TEXT, 7);
    put_kind(dir, "data/noise.bin", 200000, K_SEEDED, 8);
    put_bytes(dir, "data/empty.bin", "", 0);
    if (flags & G_BAD_NAME) put_kind(dir, "data/caf\xC3\xA9.bin", 10, K_TEXT, 9);
    if (flags & G_FSELF) {
        put_fself(dir, "eboot.bin", 300000, 1, 0, 1);
        put_fself(dir, "sce_module/a.prx", 70000, 1, 0, 10);
        put_fself(dir, "sce_module/sony.prx", 50000, 4, 0, 11);
        put_fself(dir, "sce_module/newer.sprx", 40000, 1, 1, 12);
        put_fself(dir, "data/fself.bin", 30000, 1, 0, 13);
    }
}

// What mp_pkg_pack gave.
typedef struct {
    int rc;
    mp_pkg_pack_result r;
    mp_err e;
} kpack;

// src into the package dst (removed first), at that level, with that many threads and passcode.
static kpack pkg_with(const char *src, const char *dst, mp_kenc_level level, unsigned threads, const char *passcode) {
    kpack k;
    memset(&k, 0, sizeof k);
    mpt_clear(dst);
    mpt_parent_dirs(dst);
    mp_pkg_pack_opts o = {threads, 0, 0, level, passcode};
    k.rc = mp_pkg_pack(src, dst, &o, &k.r, &k.e);
    return k;
}

// The same with 4 threads and the default passcode.
static kpack pkg_of(const char *src, const char *dst, mp_kenc_level level) {
    return pkg_with(src, dst, level, 4, NULL);
}

static int kpacked_ok(const kpack *k, const char *what) {
    if (k->rc != 0) MP_FAIL_("%s: rc %d, code %s: %s", what, k->rc, k->r.code ? k->r.code : "(none)", k->e.msg);
    return k->rc == 0;
}

static int same_bytes(const char *a, const char *b) {
    size_t na = 0, nb = 0;
    uint8_t *x = mpt_slurp(a, &na), *y = mpt_slurp(b, &nb);
    int same = x && y && na > 0 && na == nb && memcmp(x, y, na) == 0;
    free(x);
    free(y);
    return same;
}

// The package pkg holds the files of the game in folder but those it leaves out, byte for byte (param.json
// rewritten: DRM type standard), none of those left out but the generated PlayGo table (not the game's), and nothing
// else but what its reader adds. The number of the game's files in it; *bytes their bytes in the folder.
static size_t holds_the_game(const char *pkg, const char *folder, uint64_t *bytes) {
    *bytes = 0;
    mp_err e = {{0}};
    mp_source *p = NULL;
    if (mp_source_open(pkg, &p, &e) != 0) {
        MP_FAIL_("%s: %s", pkg, e.msg);
        return 0;
    }
    MP_CHECK_STR(mp_source_kind_name(p), "fpkg");
    MP_CHECK_STR(mp_source_package_id(p), CID);
    mpt_list l = mpt_list_dir(folder);
    size_t in = 0;
    for (size_t i = 0; i < l.n; i++) {
        const char *rel = l.v[i];
        char full[512];
        snprintf(full, sizeof full, "%s/%s", folder, rel);
        size_t n = 0, m = 0;
        uint8_t *want = mpt_slurp(full, &n);
        long k = mp_source_find(p, rel);
        uint8_t *got = k >= 0 ? mpt_source_whole(p, rel, &m) : NULL;
        if (listed(LEFT_OUT, sizeof LEFT_OUT / sizeof *LEFT_OUT, rel)) {
            if (!strcmp(rel, "sce_sys/playgo-chunk.dat")) {   // the package's own, generated
                if (!got || (m == n && memcmp(got, want, n) == 0)) MP_FAIL_("%s is the game's, not generated", rel);
            } else if (k >= 0) {
                MP_FAIL_("%s is in the package", rel);
            }
        } else if (!got) {
            MP_FAIL_("%s is not in the package", rel);
        } else if (!strcmp(rel, "sce_sys/param.json")) {
            in++;
            *bytes += n;
            char *t = malloc(m + 1);
            if (t) {
                memcpy(t, got, m);
                t[m] = 0;
                MP_CHECK_CONTAINS(t, "\"applicationDrmType\":\"standard\"");
                MP_CHECK_CONTAINS(t, CID);
            }
            free(t);
        } else {
            in++;
            *bytes += n;
            if (m != n || memcmp(got, want, n) != 0) MP_FAIL_("%s comes back different", rel);
        }
        free(want);
        free(got);
    }
    for (size_t j = 0; j < mp_source_count(p); j++) {
        const char *path = mp_source_entry(p, j)->path;
        int theirs = 0;
        for (size_t i = 0; i < l.n && !theirs; i++)
            theirs = !strcmp(l.v[i], path) && !listed(LEFT_OUT, sizeof LEFT_OUT / sizeof *LEFT_OUT, path);
        if (!theirs && !listed(ADDED, sizeof ADDED / sizeof *ADDED, path)) MP_FAIL_("%s should not be there", path);
    }
    mpt_list_free(&l);
    mp_source_close(p);
    return in;
}

// The result of a package made of the base game: 11 of its files in, and left_out every other file of the source (4 of
// 15; 2 without the AMPR files; 3 when the image does not give back the runtime it keeps as its own).
static void result_ok(const kpack *k, const char *pkg, uint64_t left_out, uint64_t bytes) {
    MP_CHECK(k->r.code == NULL);
    MP_CHECK_EQ_U64(k->r.files, 11);
    MP_CHECK_EQ_U64(k->r.left_out, left_out);
    MP_CHECK_EQ_U64(k->r.bytes, bytes);
    MP_CHECK_STR(k->r.title_id, "PPSA01234");
    uint64_t size = 0;
    MP_CHECK(mp_stat(pkg, &size, NULL) == 0 && size == k->r.output_size && size > 0x10000);
}

static int holds_text(const uint8_t *p, size_t n, const char *s) {
    const size_t m = strlen(s);
    for (size_t i = 0; p && i + m <= n; i++)
        if (!memcmp(p + i, s, m)) return 1;
    return 0;
}

// A game with two play modes: the package keeps its chunks and both modes, with 1 MiB of zeros for each chunk past
// the first; what an earlier package left under playgo-chunks/ gives way. Compressed and stored.
MP_TEST(pack_keeps_the_games_play_modes) {
    static uint8_t t[FIXTURE_MAX];
    size_t n = two_mode_table(t, 4, 2, 2);
    make_game(TMP "/modes", 0);
    put_bytes(TMP "/modes", "sce_sys/playgo-chunk.dat", t, n);
    put_bytes(TMP "/modes", "sce_sys/playgo-scenario.json", TWO_MODES_JSON, strlen(TWO_MODES_JSON));
    put_kind(TMP "/modes", "playgo-chunks/001.bin", 500, K_TEXT, 21);   // stale
    static const mp_kenc_level levels[2] = {MP_KENC_BALANCED, MP_KENC_STORED};
    for (int i = 0; i < 2; i++) {
        kpack k = pkg_of(TMP "/modes", TMP "/modes.pkg", levels[i]);
        if (!kpacked_ok(&k, "two play modes")) return;
        MP_CHECK_EQ_U64(k.r.files, 11);
        mp_err e = {{0}};
        mp_source *p = NULL;
        if (mp_source_open(TMP "/modes.pkg", &p, &e) != 0) {
            MP_FAIL_("%s", e.msg);
            return;
        }
        for (int c = 1; c < 4; c++) {
            char name[40];
            snprintf(name, sizeof name, "playgo-chunks/%03d.bin", c);
            size_t m = 0;
            uint8_t *got = mpt_source_whole(p, name, &m);
            MP_CHECK(got != NULL);
            MP_CHECK_EQ_U64(m, 1u << 20);
            size_t z = 0;
            while (got && z < m && !got[z]) z++;
            MP_CHECK_EQ_U64(z, m);
            free(got);
        }
        size_t m = 0;
        uint8_t *d = mpt_source_whole(p, "sce_sys/playgo-chunk.dat", &m);
        MP_CHECK(d && m >= 0x100 && d[0x0A] == 4 && d[0x0E] == 2 && d[0x14] == 1);
        free(d);
        uint8_t *j = mpt_source_whole(p, "sce_sys/playgo-scenario.json", &m);
        MP_CHECK(j && m == strlen(TWO_MODES_JSON) && !memcmp(j, TWO_MODES_JSON, m));
        free(j);
        mp_source_close(p);
        // the install manifest (pfsimage.xml, in the SI) declares both modes, each with its chunks
        size_t pn = 0;
        uint8_t *pkg = mpt_slurp(TMP "/modes.pkg", &pn);
        MP_CHECK(holds_text(pkg, pn, "<scenarios num=\"2\" default=\"1\""));
        MP_CHECK(holds_text(pkg, pn, "num=\"3\""));
        MP_CHECK(holds_text(pkg, pn, ">0 2 3</overall>"));
        free(pkg);
    }
    // the same game with one play mode: no placeholders
    put_bytes(TMP "/modes", "sce_sys/playgo-scenario.json", ONE_MODE_JSON, strlen(ONE_MODE_JSON));
    kpack k = pkg_of(TMP "/modes", TMP "/onemode.pkg", MP_KENC_BALANCED);
    if (!kpacked_ok(&k, "one play mode")) return;
    mp_err e = {{0}};
    mp_source *p = NULL;
    if (mp_source_open(TMP "/onemode.pkg", &p, &e) != 0) {
        MP_FAIL_("%s", e.msg);
        return;
    }
    MP_CHECK(mp_source_find(p, "playgo-chunks/001.bin") < 0);
    mp_source_close(p);
}

MP_TEST(pack_from_folder) {
    make_game(FOLDER, 0);
    kpack k = pkg_of(FOLDER, TMP "/f.pkg", MP_KENC_BALANCED);
    if (!kpacked_ok(&k, "the folder")) return;
    uint64_t bytes = 0;
    MP_CHECK_EQ_U64(holds_the_game(TMP "/f.pkg", FOLDER, &bytes), 11);
    result_ok(&k, TMP "/f.pkg", 4, bytes);
    MP_CHECK(k.r.warning == NULL);
}

// kernel.appSizeInGib is in the game's param.json and in neither of the package's copies: the image's (what the
// package's reader gives for sce_sys/param.json) and the container's entry (the one the installer turns into appmeta);
// kernel.flexibleMemorySize stays in both.
MP_TEST(pack_param_app_size) {
    make_game(TMP "/gz", G_APP_SIZE);
    kpack k = pkg_of(TMP "/gz", TMP "/z.pkg", MP_KENC_FAST);
    if (kpacked_ok(&k, "appSizeInGib")) {
        mp_err e = {{0}};
        mp_source *s = NULL;
        size_t m = 0;
        uint8_t *img = NULL;
        if (mp_source_open(TMP "/z.pkg", &s, &e) == 0) img = mpt_source_whole(s, "sce_sys/param.json", &m);
        else MP_FAIL_("the package: %s", e.msg);
        mp_source_close(s);
        MP_CHECK(img != NULL);
        char *t = malloc(m + 1);
        if (t) {
            memcpy(t, img, m);
            t[m] = 0;
            MP_CHECK(strstr(t, "appSizeInGib") == NULL);
            MP_CHECK_CONTAINS(t, "\"kernel\":{\"flexibleMemorySize\":312475648},");
        }
        free(t);
        free(img);
        mp_image *im = NULL;
        mp_fpkg *p = NULL;
        int seen = 0;
        if (mp_image_open_file(TMP "/z.pkg", &im, &e) == 0 && mp_fpkg_open(im, NULL, MP_FPKG_GAME, &p, &e) == 0) {
            for (size_t i = 0; i < p->nentries; i++) {
                const char *name = mp_fpkg_entry_path(p, i);
                uint8_t *got = NULL;
                size_t n = 0;
                if (!name || strcmp(name, "param.json") || mp_fpkg_entry(p, i, &got, &n, &e) != 0) continue;
                seen++;
                char *c = malloc(n + 1);
                if (c) {
                    memcpy(c, got, n);
                    c[n] = 0;
                    MP_CHECK(strstr(c, "appSizeInGib") == NULL);
                    MP_CHECK_CONTAINS(c, "\"kernel\":{\"flexibleMemorySize\":312475648},");
                }
                free(c);
                free(got);
            }
        } else {
            MP_FAIL_("the package's container: %s", e.msg);
        }
        mp_fpkg_close(p);
        MP_CHECK_EQ_U64(seen, 1);
    }
    mpt_clear(TMP "/z.pkg");
    mpt_clear(TMP "/gz");
}

// The folder into a .p5z, that into a package: the same bytes as from the folder (f.pkg).
MP_TEST(pack_from_p5z) {
    if (mpt_pack(FOLDER, TMP "/g.p5z", 1, NULL) != 0) return;
    kpack k = pkg_of(TMP "/g.p5z", TMP "/p.pkg", MP_KENC_BALANCED);
    if (kpacked_ok(&k, "the .p5z")) {
        uint64_t bytes = 0;
        MP_CHECK_EQ_U64(holds_the_game(TMP "/p.pkg", FOLDER, &bytes), 11);
        result_ok(&k, TMP "/p.pkg", 4, bytes);
        MP_CHECK(same_bytes(TMP "/f.pkg", TMP "/p.pkg"));
    }
    mpt_clear(TMP "/g.p5z");
    mpt_clear(TMP "/p.pkg");
    mpt_clear(TMP "/f.pkg");
}

// The licence of a package made with a passcode of its own reads back only with it (a protected entry of the CNT);
// 1 thread (the writer's one worker) and 8 give the same bytes.
MP_TEST(pack_passcode) {
    static const char PASS[] = "CopperVale-Passcode-0123456789ab";
    kpack a = pkg_with(FOLDER, TMP "/q1.pkg", MP_KENC_FAST, 1, PASS);
    kpack b = pkg_with(FOLDER, TMP "/q8.pkg", MP_KENC_FAST, 8, PASS);
    if (kpacked_ok(&a, "1 thread") && kpacked_ok(&b, "8 threads")) {
        MP_CHECK(same_bytes(TMP "/q1.pkg", TMP "/q8.pkg"));
        size_t n = 0, m = 0, d = 0;
        uint8_t *want = mpt_slurp(FOLDER "/sce_sys/license.dat", &n), *got = NULL, *other = NULL;
        mp_source *s = NULL;
        mp_err e = {{0}};
        if (mp_source_open_passcode(TMP "/q1.pkg", PASS, &s, &e) == 0)
            got = mpt_source_whole(s, "sce_sys/license.dat", &m);
        else
            MP_FAIL_("with its passcode: %s", e.msg);
        mp_source_close(s);
        s = NULL;
        if (mp_source_open_passcode(TMP "/q1.pkg", NULL, &s, &e) == 0)
            other = mpt_source_whole(s, "sce_sys/license.dat", &d);
        mp_source_close(s);
        MP_CHECK(want && got && m == n && memcmp(got, want, n) == 0);
        MP_CHECK(other && (d != n || memcmp(other, want, n) != 0));   // a plain package opens without it
        free(want);
        free(got);
        free(other);
    }
    mpt_clear(TMP "/q1.pkg");
    mpt_clear(TMP "/q8.pkg");
}

// A MaxPack .exfat of the game (without the AMPR files: a MaxPack image of a dump with its own ampr_emu.index cannot
// give it whole), whose param.json keeps 450 GiB for add-ons: the package is over the 13.x ceiling, with a warning.
MP_TEST(pack_from_exfat) {
    make_game(TMP "/gx", G_NO_AMPR | G_AC_450);
    mpt_xpack x = mpt_pack_exfat(TMP "/gx", TMP "/x.exfat", NULL, MP_ZPK_VOLUME_LIMIT, NULL, 0);
    if (x.rc != 0) {
        MP_FAIL_("the .exfat: rc %d: %s", x.rc, x.e.msg);
        return;
    }
    kpack k = pkg_of(TMP "/x.exfat", TMP "/x.pkg", MP_KENC_FAST);
    if (kpacked_ok(&k, "the .exfat")) {
        uint64_t bytes = 0;
        MP_CHECK_EQ_U64(holds_the_game(TMP "/x.pkg", TMP "/gx", &bytes), 11);
        result_ok(&k, TMP "/x.pkg", 2, bytes);
        MP_CHECK_STR(k.r.warning, "over_450_gib");
    }
    mpt_clear(TMP "/x.exfat");
    mpt_clear(TMP "/x.pkg");
    mpt_clear(TMP "/gx");
}

// A MaxPack .exfat of the game with its own fakelib/libSceAmpr.sprx and no ampr_emu.index: the image keeps that runtime
// as its own and does not give it back as an original, but the package leaves it out anyway, so the package holds the
// game as from the folder; the runtime is counted as left out, a file of the source that the package does not carry.
MP_TEST(pack_from_exfat_runtime) {
    make_game(TMP "/gr", 0);
    mp_remove_file(TMP "/gr/ampr_emu.index");
    mpt_xpack x = mpt_pack_exfat(TMP "/gr", TMP "/r.exfat", NULL, MP_ZPK_VOLUME_LIMIT, NULL, 0);
    if (x.rc != 0) {
        MP_FAIL_("the .exfat: rc %d: %s", x.rc, x.e.msg);
        return;
    }
    kpack k = pkg_of(TMP "/r.exfat", TMP "/r.pkg", MP_KENC_FAST);
    if (kpacked_ok(&k, "the .exfat with a runtime")) {
        uint64_t bytes = 0;
        MP_CHECK_EQ_U64(holds_the_game(TMP "/r.pkg", TMP "/gr", &bytes), 11);
        result_ok(&k, TMP "/r.pkg", 3, bytes);
    }
    mpt_clear(TMP "/r.exfat");
    mpt_clear(TMP "/r.pkg");
    mpt_clear(TMP "/gr");
}

// A MaxPack image's original that the image does not give back is accepted only when it is what an image leaves out
// of its source anyway (mp_import_left_out: the AMPR runtime and packs). A file the package needs, which the image does
// not give, is refused as "bad_input" ("does not keep ..., a file of its original dump, whole"), the game's old PlayGo
// table among them (mp_pkg_excluded names it, and the package's PlayGo counts read it). No MaxPack image can lack such
// a file and still verify, so the image's maxpack.sums is given one more original, which is what gather sees.
MP_TEST(pack_not_kept_original) {
    make_game(TMP "/gk", G_NO_AMPR);
    mpt_xpack x = mpt_pack_exfat(TMP "/gk", TMP "/k.exfat", NULL, MP_ZPK_VOLUME_LIMIT, NULL, 0);
    if (x.rc != 0) {
        MP_FAIL_("the .exfat: rc %d: %s", x.rc, x.e.msg);
        return;
    }
    static const char *const MISSING[] = {"data/a.bin", "sce_sys/playgo-scenario.json"};
    for (size_t t = 0; t < sizeof MISSING / sizeof *MISSING; t++) {
        mp_p5z *p5z = NULL;
        mp_source *s = NULL;
        mp_sums sums;
        memset(&sums, 0, sizeof sums);
        int maxpack = 0;
        const char *code = NULL;
        mp_err e = {{0}};
        if (mp_originals_open(TMP "/k.exfat", 0, &p5z, &s, &sums, &maxpack, NULL, &code, &e) != 0 || !maxpack) {
            MP_FAIL_("opening the image: %s", e.msg);
            break;
        }
        mp_manifest_entry *v = realloc(sums.man.v, (sums.man.n + 1) * sizeof *v);
        if (!v) {
            MP_FAIL_("out of memory");
            break;
        }
        sums.man.v = v;
        memset(&v[sums.man.n], 0, sizeof *v);
        v[sums.man.n].path = mp_strdup(MISSING[t]);
        v[sums.man.n].size = 7;
        sums.man.n++;
        size_t ns = mp_source_count(s), n = 0;
        mp_original *it = malloc((ns + 1) * sizeof *it);
        mp_complete c;
        code = NULL;
        e.msg[0] = 0;
        int rc = it ? mp_originals_gather(s, &sums, maxpack, 0, mp_pkg_image_left_out, it, &n, NULL, &c, &code, &e) : 0;
        MP_CHECK(rc != 0);
        MP_CHECK_STR(code, "bad_input");
        MP_CHECK_CONTAINS(e.msg, MISSING[t]);
        MP_CHECK_CONTAINS(e.msg, "does not keep");
        free(it);
        mp_sums_free(&sums);
        mp_source_close(s);
    }
    // through pack --pkg itself: the image as it is verifies and goes in; nothing is left at the output when it does not
    kpack k = pkg_of(TMP "/k.exfat", TMP "/k.pkg", MP_KENC_FAST);
    MP_CHECK(kpacked_ok(&k, "the .exfat without a runtime"));
    mpt_clear(TMP "/k.exfat");
    mpt_clear(TMP "/k.pkg");
    mpt_clear(TMP "/gk");
}

// A MaxPack .exfat of the game with its own ampr_emu.index, which the image replaced with MaxPack's (a real image of a
// dump with the dump tool's list: its maxpack.sums marks it replaced). The package leaves that file out anyway, so pack
// --pkg takes the image (mp_originals_open given mp_pkg_image_left_out) and the package holds the game without it;
// with no such callback (pack --ffpfsc) the same image is still refused ("not_whole").
MP_TEST(pack_replaced_left_out) {
    make_game(TMP "/gw", 0);
    mpt_xpack x = mpt_pack_exfat(TMP "/gw", TMP "/nw.exfat", NULL, MP_ZPK_VOLUME_LIMIT, NULL, 0);
    if (x.rc != 0) {
        MP_FAIL_("the .exfat: rc %d: %s", x.rc, x.e.msg);
        return;
    }
    for (int given = 0; given < 2; given++) {
        mp_p5z *p5z = NULL;
        mp_source *s = NULL;
        mp_sums sums;
        memset(&sums, 0, sizeof sums);
        int maxpack = 0;
        const char *code = NULL;
        mp_err e = {{0}};
        int rc = mp_originals_open(TMP "/nw.exfat", 0, &p5z, &s, &sums, &maxpack, given ? mp_pkg_image_left_out : NULL,
                                   &code, &e);
        if (given) {
            if (rc != 0 || !maxpack) MP_FAIL_("opening the image: %s", e.msg);
        } else {
            MP_CHECK(rc != 0);
            MP_CHECK_STR(code, "not_whole");
            MP_CHECK_CONTAINS(e.msg, "cannot be made whole");
        }
        if (rc == 0) mp_source_close(s);
        mp_sums_free(&sums);
    }
    // info says the same: the image keeps back the one file, and the package does not need it
    mp_describe d;
    mp_err de = {{0}};
    if (mp_describe_path(TMP "/nw.exfat", &d, &de) == 0) {
        MP_CHECK_EQ_U64(d.not_stored, 1);
        MP_CHECK_EQ_U64(d.not_stored_for_pkg, 0);
    } else {
        MP_FAIL_("describing the image: %s", de.msg);
    }
    kpack k = pkg_of(TMP "/nw.exfat", TMP "/nw.pkg", MP_KENC_FAST);
    if (kpacked_ok(&k, "the .exfat with its own ampr_emu.index")) {
        uint64_t bytes = 0;
        MP_CHECK_EQ_U64(holds_the_game(TMP "/nw.pkg", TMP "/gw", &bytes), 11);
        // the image gives back neither the runtime nor the list, and the package carries neither: both counted (the
        // image holds files the package does not, and a front end that deletes a source only at 0 keeps it)
        MP_CHECK(k.r.left_out >= 1);
        result_ok(&k, TMP "/nw.pkg", 4, bytes);
        mp_err e = {{0}};
        mp_source *p = NULL;
        if (mp_source_open(TMP "/nw.pkg", &p, &e) == 0) {
            MP_CHECK(mp_source_find(p, "ampr_emu.index") < 0);
            mp_source_close(p);
        } else {
            MP_FAIL_("the package: %s", e.msg);
        }
    }
    mpt_clear(TMP "/nw.exfat");
    mpt_clear(TMP "/nw.pkg");
    mpt_clear(TMP "/gw");
}

// A replaced original the package needs is still refused ("not_whole") with mp_pkg_image_left_out given: only what it
// names is not counted. The image is the tiny tree with one of its loose files marked replaced in its maxpack.sums (no
// dump tool makes one: it replaces only ampr_emu.index and the runtime), next to its replaced ampr_emu.index.
MP_TEST(pack_replaced_needed) {
    mpt_tiny t;
    mp_err e = {{0}};
    if (mpt_tiny_build(&t, 0) != 0) {
        mpt_tiny_free(&t);
        MP_FAIL_("out of memory");
        return;
    }
    size_t k = 0;
    while (k < t.man.n && (t.mv[k].flags != 0 || !strcmp(t.mv[k].path, "ampr_emu.index"))) k++;
    MP_CHECK(k < t.man.n);
    char path[128];
    snprintf(path, sizeof path, "%s", k < t.man.n ? t.mv[k].path : "");
    if (k < t.man.n) t.mv[k].flags = MP_MANIFEST_REPLACED;
    mp_plan_file pf[MPT_TINY_ITEMS];
    mp_pack_plan p;
    mpt_xf_plan(t.it, t.n, &t.man, MPT_XF_MTIME, pf, &p);
    int made = mpt_xf_image(TMP "/rn.exfat", NULL, t.it, t.n, &p, &t.man, &e);
    mpt_tiny_free(&t);
    if (made != 0) {
        MP_FAIL_("the image: %s", e.msg);
        return;
    }
    mp_p5z *p5z = NULL;
    mp_source *s = NULL;
    mp_sums sums;
    memset(&sums, 0, sizeof sums);
    int maxpack = 0;
    const char *code = NULL;
    int rc = mp_originals_open(TMP "/rn.exfat", 0, &p5z, &s, &sums, &maxpack, mp_pkg_image_left_out, &code, &e);
    MP_CHECK(rc != 0);
    MP_CHECK_STR(code, "not_whole");
    MP_CHECK_CONTAINS(e.msg, "cannot be made whole: 1 files");   // the replaced ampr_emu.index is not counted
    mp_describe d;
    if (mp_describe_path(TMP "/rn.exfat", &d, &e) == 0) {
        MP_CHECK_EQ_U64(d.not_stored, 2);   // the replaced file and the replaced ampr_emu.index
        MP_CHECK_EQ_U64(d.not_stored_for_pkg, 1);   // only the first is one the package needs
    } else {
        MP_FAIL_("describing the image: %s", e.msg);
    }
    if (rc == 0) mp_source_close(s);
    mp_sums_free(&sums);
    mpt_clear(TMP "/rn.exfat");
}

// The leftovers gather leaves out (leave_out, when the game's PlayGo table proves them not the game's) are counted as
// skipped, which a package adds to left_out: files of the source it does not carry. The PlayGo fixture with 3 of them.
MP_TEST(pack_leftovers_skipped) {
    size_t got[2] = {0, 0}, skipped[2] = {9, 9};
    for (int leave_out = 0; leave_out < 2; leave_out++) {
        mp_p5z *p5z = NULL;
        mp_source *s = NULL;
        mp_sums sums;
        memset(&sums, 0, sizeof sums);
        int maxpack = 0;
        const char *code = NULL;
        mp_err e = {{0}};
        if (mp_originals_open(MP_FIXTURES_DIR "/playgo/leftovers", 0, &p5z, &s, &sums, &maxpack, mp_pkg_image_left_out,
                              &code, &e) != 0) {
            MP_FAIL_("opening the fixture: %s", e.msg);
            return;
        }
        size_t ns = mp_source_count(s);
        mp_original *it = malloc((ns ? ns : 1) * sizeof *it);
        mp_complete c;
        if (!it || mp_originals_gather(s, &sums, maxpack, leave_out, mp_pkg_image_left_out, it, &got[leave_out],
                                       &skipped[leave_out], &c, &code, &e) != 0)
            MP_FAIL_("gather, leave_out %d: %s", leave_out, e.msg);
        free(it);
        mp_sums_free(&sums);
        mp_source_close(s);
    }
    MP_CHECK_EQ_U64(skipped[0], 0);
    MP_CHECK_EQ_U64(skipped[1], 3);
    MP_CHECK_EQ_U64(got[0] - got[1], 3);
}

// Each refusal: its code, its message, and nothing at the output.
MP_TEST(pack_refusals) {
    static const struct {
        unsigned flags;
        const char *code, *says;
    } T[] = {
        {G_PLAIN_ELF, "unsigned_executables", "eboot.bin"},
        {G_NO_LICENCE, "no_licence", "license.dat"},
        {G_OTHER_LICENCE, "no_licence", "license.dat"},
        {G_NO_KEYSTONE, "no_keystone", "sce_sys/keystone"},
        {G_DLC, "not_a_game", "not a game"},
        {G_APP, "not_a_game", "not a game"},
        {G_BAD_NAME, "bad_names", "data/caf\xC3\xA9.bin"},
        {G_BAD_PARAM, "bad_input", "param.json"},
    };
    for (size_t i = 0; i < sizeof T / sizeof *T; i++) {
        make_game(TMP "/r", T[i].flags);
        kpack k = pkg_of(TMP "/r", TMP "/r.pkg", MP_KENC_FAST);
        if (k.rc == 0 || !k.r.code || strcmp(k.r.code, T[i].code) || !strstr(k.e.msg, T[i].says))
            MP_FAIL_("flags %u: rc %d, code %s (not %s): %s", T[i].flags, k.rc, k.r.code ? k.r.code : "(none)",
                     T[i].code, k.e.msg);
        MP_CHECK_EQ_U64(mp_path_kind(TMP "/r.pkg"), 0);
    }
    // a cancel: no code, "cancelled", nothing written
    make_game(TMP "/r", 0);
    mp_cancel_request();
    kpack k = pkg_of(TMP "/r", TMP "/r.pkg", MP_KENC_FAST);
    mp_cancel_reset();
    MP_CHECK(k.rc != 0 && k.r.code == NULL);
    MP_CHECK_STR(k.e.msg, "cancelled");
    MP_CHECK_EQ_U64(mp_path_kind(TMP "/r.pkg"), 0);
    mpt_clear(TMP "/r");
}

// The package's content ID in the executables that are fake SELFs already (D5's names, make_fself's header, program
// type 1, an NPDRM block), its first 19 bytes over their NPDRM block's zeros, as ps5upload's builds write it (fself.rs
// at 0341b87); every other byte of theirs, and the other files, as the game has them. From the folder, and from a
// MaxPack .exfat of it, whose maxpack.sums records the executables as the dump has them (checked on the bytes read).
MP_TEST(pack_sets_content_id) {
    make_game(TMP "/gc", G_NO_AMPR | G_FSELF);
    mpt_xpack x = mpt_pack_exfat(TMP "/gc", TMP "/c.exfat", NULL, MP_ZPK_VOLUME_LIMIT, NULL, 0);
    if (x.rc != 0) {
        MP_FAIL_("the .exfat: rc %d: %s", x.rc, x.e.msg);
        return;
    }
    static const char *const SRC[] = {TMP "/gc", TMP "/c.exfat"};
    for (size_t t = 0; t < sizeof SRC / sizeof *SRC; t++) {
        kpack k = pkg_of(SRC[t], TMP "/c.pkg", MP_KENC_FAST);
        if (!kpacked_ok(&k, SRC[t])) continue;
        MP_CHECK_EQ_U64(k.r.content_id_set, 2);
        mp_err e = {{0}};
        mp_source *p = NULL;
        if (mp_source_open(TMP "/c.pkg", &p, &e) != 0) {
            MP_FAIL_("%s: %s", SRC[t], e.msg);
            continue;
        }
        for (int set = 1; set >= 0; set--) {
            const char *const *v = set ? FSELF_SET : FSELF_OTHERS;
            size_t nv = set ? sizeof FSELF_SET / sizeof *FSELF_SET : sizeof FSELF_OTHERS / sizeof *FSELF_OTHERS;
            for (size_t i = 0; i < nv; i++) {
                char full[512];
                snprintf(full, sizeof full, "%s/%s", TMP "/gc", v[i]);
                size_t n = 0, m = 0;
                uint8_t *want = mpt_slurp(full, &n), *got = mpt_source_whole(p, v[i], &m);
                static const uint8_t ZERO[19] = {0};
                if (want && n > CID_AT + 19) {
                    MP_CHECK(memcmp(want + CID_AT, ZERO, 19) == 0);   // the game's: zeros, as a real dump's
                    if (set) memcpy(want + CID_AT, "UP0000-PPSA01234_00", 19);
                }
                if (!want || !got || m != n || memcmp(got, want, n) != 0)
                    MP_FAIL_("%s: %s comes back %s", SRC[t], v[i],
                             set ? "without the content ID, or changed elsewhere" : "changed");
                free(want);
                free(got);
            }
        }
        mp_source_close(p);
    }
    mpt_clear(TMP "/c.exfat");
    mpt_clear(TMP "/c.pkg");
    mpt_clear(TMP "/gc");
}

int main(void) {
    MP_RUN(pack_from_folder);
    MP_RUN(pack_keeps_the_games_play_modes);
    MP_RUN(pack_from_p5z);
    MP_RUN(pack_passcode);
    MP_RUN(pack_from_exfat);
    MP_RUN(pack_from_exfat_runtime);
    MP_RUN(pack_not_kept_original);
    MP_RUN(pack_replaced_left_out);
    MP_RUN(pack_replaced_needed);
    MP_RUN(pack_leftovers_skipped);
    MP_RUN(pack_refusals);
    MP_RUN(pack_sets_content_id);
    MP_RUN(pack_param_app_size);
    mpt_clear(FOLDER);
    MP_TEST_MAIN_END();
}
