// SPDX-License-Identifier: GPL-3.0-or-later
// The PlayGo tables (mp_pkg_playgo.c), the SI, its CRC table and the FIH (mp_pkg_si.c, mp_pkg_fih.c)
// of a PS5 package: the chunk count a game needs; the languages its scenario declares; the chunk
// table's layout, the hash table and the file map; the SI's members, their order, STORED, with their
// IEEE CRCs and the DOS times of gen_mtime, and no naps_meta_18.dat; every FIH field at its offset;
// the CRC-32C table fed unit by unit against the one-shot one and a bit-by-bit reference.
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/playgo.rs, cnt_write.rs, si_write.rs, fih_write.rs and crypto.rs at 0341b87.
// playgo_chunks takes upstream's a_package_has_every_chunk_its_game_asks_about; playgo_languages its
// the_games_own_languages_are_kept, a_game_with_one_language_declares_that_one,
// a_game_with_several_languages_declares_those and a_game_that_declares_no_languages_keeps_them_all;
// playgo_tables its one_chunk_keeps_the_installing_shape, many_chunks_slice_the_data_and_chunk_zero_
// takes_the_tail, a_small_image_gets_fewer_chunks and one_chunk_matches_the_installing_samples (with
// this project's test content ID); si_zip its meta_300_carries_the_inner_geometry and
// zip_round_trips_through_a_member_scan; fih_fields its header_carries_the_template_fields; crc32c
// its chunk_crc_is_four_bytes_per_block and crc32c_check_value.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_crypto.h"
#include "mp_hash.h"
#include "mp_pkg_cnt.h"
#include "mp_pkg_playgo.h"
#include "playgo_fixture.h"
#include "mp_playgo.h"
#include "mp_test.h"

#define BLK 0x10000ull
#define CID "UP0000-PPSA01234_00-COPPERVALE000000"

static uint64_t le(const uint8_t *p, int n) {
    uint64_t v = 0;
    for (int i = n - 1; i >= 0; i--) v = v << 8 | p[i];
    return v;
}

static void put(uint8_t *p, uint64_t v, int n) {
    for (int i = 0; i < n; i++) p[i] = (uint8_t)(v >> (8 * i));
}

static int all(const uint8_t *p, size_t n, uint8_t b) {
    for (size_t i = 0; i < n; i++)
        if (p[i] != b) return 0;
    return 1;
}

// A game's own chunk table as far as the counts and languages read it: "plgx", the chunk count at
// 0x0A, the language mask at 0x38.
static void own_table(uint8_t t[0x40], uint16_t chunks, uint64_t mask) {
    memset(t, 0, 0x40);
    memcpy(t, "plgx", 4);
    put(t + 0x0A, chunks, 2);
    put(t + 0x38, mask, 8);
}

static uint16_t count_for(const uint8_t *t, size_t n, const char *const *paths, size_t np) {
    return mp_pkg_playgo_chunks_for_game(t, n, paths, np);
}

MP_TEST(playgo_chunks) {
    uint8_t t[0x40];
    const char *eboot[] = {"eboot.bin"};
    own_table(t, 100, ~0ull);
    MP_CHECK_EQ_U64(count_for(t, sizeof t, eboot, 1), 100);
    own_table(t, 1, ~0ull);
    const char *pak17[] = {"eboot.bin", "Game/Content/Paks/pakchunk17-PS5.pak"};
    MP_CHECK_EQ_U64(count_for(t, sizeof t, pak17, 2), 18);
    MP_CHECK_EQ_U64(count_for(NULL, 0, eboot, 1), 1);
    own_table(t, 300, ~0ull);
    MP_CHECK_EQ_U64(count_for(t, sizeof t, eboot, 1), 255);

    // Upstream's paths: .pak, .utoc and .ucas count, any letter case; .sig and .mp4 do not.
    const char *paths[] = {"eboot.bin",
                           "Game/Content/Paks/pakchunk0-ps5.pak",
                           "Game/Content/Paks/pakchunk0optional-ps5.utoc",
                           "Game/Content/Paks/PakChunk7-PS5.ucas",
                           "Game/Content/Paks/pakchunk12-ps5.sig",
                           "Game/Content/Movies/pakchunk40.mp4"};
    MP_CHECK_EQ_U64(count_for(NULL, 0, paths, 6), 8);
    const char *plain_pak[] = {"eboot.bin", "data/a.pak"};
    MP_CHECK_EQ_U64(count_for(NULL, 0, plain_pak, 2), 1);
    const char *big[] = {"x/pakchunk999-ps5.pak"};
    MP_CHECK_EQ_U64(count_for(NULL, 0, big, 1), 255);
    // A number past 16 bits names no chunk (Rust's u16 parse fails); leading zeros are fine; no
    // digits is no chunk; 65535 saturates and is held to 255.
    const char *wide[] = {"x/pakchunk70000-ps5.pak"};
    MP_CHECK_EQ_U64(count_for(NULL, 0, wide, 1), 1);
    const char *zeros[] = {"x/pakchunk00000000007-ps5.pak"};
    MP_CHECK_EQ_U64(count_for(NULL, 0, zeros, 1), 8);
    const char *none[] = {"x/pakchunk-ps5.pak", "x/pakchunk3", "pakchunk2.PAK"};
    MP_CHECK_EQ_U64(count_for(NULL, 0, none, 3), 3);
    const char *top[] = {"pakchunk65535.utoc"};
    MP_CHECK_EQ_U64(count_for(NULL, 0, top, 1), 255);

    // A table of the game's own (a Publishing Tools package's, 64 chunks) counts too, built here.
    const char *p1[] = {"data"};
    uint64_t at[] = {0}, size[] = {100 * BLK};
    mp_pkg_playgo pg;
    mp_err e = {{0}};
    MP_CHECK(mp_pkg_playgo_build(CID, p1, at, size, 1, 0x800000, 64, NULL, 0, NULL, 0, NULL, 0, &pg, &e) == 0);
    MP_CHECK_EQ_U64(count_for(pg.chunk_dat, pg.chunk_dat_len, eboot, 1), 64);
    MP_CHECK_EQ_U64(count_for(pg.chunk_dat, pg.chunk_dat_len, paths, 6), 64);
    mp_pkg_playgo_free(&pg);
    MP_CHECK_EQ_U64(count_for((const uint8_t *)"nope", 4, eboot, 1), 1);
    own_table(t, 0, ~0ull);
    MP_CHECK_EQ_U64(count_for(t, sizeof t, eboot, 1), 1);
    memcpy(t, "plgy", 4);
    put(t + 0x0A, 50, 2);
    MP_CHECK_EQ_U64(count_for(t, sizeof t, eboot, 1), 1);
    own_table(t, 50, ~0ull);
    MP_CHECK_EQ_U64(count_for(t, 0x0B, eboot, 1), 1);
}

static const char *const LANGS[31] = {"ja-JP", "en-US", "fr-FR", "es-ES", "de-DE", "it-IT", "nl-NL", "pt-PT",
                                      "ru-RU", "ko-KR", "zh-Hant", "zh-Hans", "fi-FI", "sv-SE", "da-DK", "no-NO",
                                      "pl-PL", "pt-BR", "en-GB", "tr-TR", "es-419", "ar-AE", "fr-CA", "cs-CZ",
                                      "hu-HU", "el-GR", "ro-RO", "th-TH", "vi-VN", "id-ID", "uk-UA"};

// cnt_write.rs scenario_json, written out here: the document declaring list[0..n), starting in def.
static char *scenario_of(const char *const *list, size_t n, const char *def) {
    size_t cap = 512 + n * 96;
    char *s = malloc(cap);
    if (!s) return NULL;
    int k = snprintf(s, cap, "{\"scenarioCount\":1,\"scenarioDefaultId\":0,\"scenarioDefaultLanguage\":\"%s\","
                             "\"scenarios\":[{\"id\":0,\"type\":\"playmode\"",
                     def);
    for (size_t i = 0; i < n; i++)
        k += snprintf(s + k, cap - (size_t)k, ",\"%s\":{\"title\":\"Scenario #0\",\"description\":\"Scenario #0\"}",
                      list[i]);
    k += snprintf(s + k, cap - (size_t)k, "}],\"chunkDefaultLanguage\":\"%s\",\"chunkSupportedLanguages\":[", def);
    for (size_t i = 0; i < n; i++) k += snprintf(s + k, cap - (size_t)k, "%s\"%s\"", i ? "," : "", list[i]);
    snprintf(s + k, cap - (size_t)k, "]}");
    return s;
}

// The scenario a package of a game with these own files declares.
static int declared(const char *scen, const uint8_t *chunk, size_t chunk_len, const char *param, char **out) {
    const char *paths[] = {"eboot.bin"};
    uint64_t at[] = {BLK}, size[] = {5};
    mp_pkg_playgo pg;
    mp_err e = {{0}};
    *out = NULL;
    if (mp_pkg_playgo_build(CID, paths, at, size, 1, 0xC0000, 1, (const uint8_t *)scen, scen ? strlen(scen) : 0,
                            chunk, chunk_len, (const uint8_t *)param, param ? strlen(param) : 0, &pg, &e) != 0)
        return -1;
    *out = malloc(pg.scenario_len + 1);
    if (*out) {
        memcpy(*out, pg.scenario, pg.scenario_len);
        (*out)[pg.scenario_len] = 0;
    }
    mp_pkg_playgo_free(&pg);
    return *out ? 0 : -1;
}

static void check_declared(const char *scen, const uint8_t *chunk, size_t chunk_len, const char *param,
                           const char *const *list, size_t n, const char *def) {
    char *got = NULL, *want = scenario_of(list, n, def);
    MP_CHECK(declared(scen, chunk, chunk_len, param, &got) == 0);
    MP_CHECK_STR(got, want);
    free(got);
    free(want);
}

MP_TEST(playgo_languages) {
    // The brief's three cases. A scenario listing en-US and fr-FR: exactly those, byte for byte.
    char *got = NULL;
    MP_CHECK(declared("{\"chunkSupportedLanguages\":[\"en-US\",\"fr-FR\"]}", NULL, 0, NULL, &got) == 0);
    MP_CHECK_STR(got, "{\"scenarioCount\":1,\"scenarioDefaultId\":0,\"scenarioDefaultLanguage\":\"en-US\","
                      "\"scenarios\":[{\"id\":0,\"type\":\"playmode\","
                      "\"en-US\":{\"title\":\"Scenario #0\",\"description\":\"Scenario #0\"},"
                      "\"fr-FR\":{\"title\":\"Scenario #0\",\"description\":\"Scenario #0\"}}],"
                      "\"chunkDefaultLanguage\":\"en-US\",\"chunkSupportedLanguages\":[\"en-US\",\"fr-FR\"]}");
    free(got);
    // No scenario, a chunk table whose mask holds ja-JP (bit 63) and en-US (62): those.
    uint8_t t[0x40];
    own_table(t, 1, 0xC000000000000000ull);
    const char *ja_en[] = {"ja-JP", "en-US"};
    check_declared(NULL, t, sizeof t, NULL, ja_en, 2, "ja-JP");
    // Neither: all 31, in the table's order, starting in param.json's default language.
    const char *param_gb = "{\"localizedParameters\":{\"defaultLanguage\":\"en-GB\",\"en-GB\":{\"titleName\":\"Copper Vale\"},"
                           "\"fr-FR\":{\"titleName\":\"Copper Vale\"}}}";
    check_declared(NULL, NULL, 0, param_gb, LANGS, 31, "en-GB");

    // Upstream: an EU game's own scenario wins over a chunk table that says something else; unknown
    // codes and repeats are dropped; its default is kept.
    const char *own = "{\"scenarioCount\":1,\"scenarioDefaultId\":0,\"scenarioDefaultLanguage\":\"en-GB\",\"scenarios\":"
                      "[{\"id\":0,\"type\":\"playmode\"}],\"chunkDefaultLanguage\":\"en-GB\","
                      "\"chunkSupportedLanguages\":[\"en-GB\",\"fr-FR\",\"de-DE\",\"xx-XX\",\"fr-FR\"]}";
    own_table(t, 1, 0x4000000000000000ull);
    const char *eu[] = {"en-GB", "fr-FR", "de-DE"};
    check_declared(own, t, sizeof t, "{\"localizedParameters\":{\"defaultLanguage\":\"en-US\"}}", eu, 3, "en-GB");
    // A default the list does not hold: the first listed. scenarioDefaultLanguage is the second choice.
    const char *fr[] = {"fr-FR"};
    check_declared("{\"chunkDefaultLanguage\":\"ja-JP\",\"chunkSupportedLanguages\":[\"fr-FR\"]}", NULL, 0, NULL, fr, 1,
                   "fr-FR");
    const char *de_it[] = {"de-DE", "it-IT"};
    check_declared("{\"scenarioDefaultLanguage\":\"it-IT\",\"chunkDefaultLanguage\":\"ja-JP\","
                   "\"chunkSupportedLanguages\":[\"de-DE\",\"it-IT\"]}",
                   NULL, 0, NULL, de_it, 2, "it-IT");
    // A byte-order mark in front is not in the way (source.rs parse_param_json).
    check_declared("\xEF\xBB\xBF{\"chunkSupportedLanguages\":[\"fr-FR\"]}", NULL, 0, NULL, fr, 1, "fr-FR");

    // One language in the chunk table's mask: that one (#939), not the 31 param.json names.
    own_table(t, 1, 0x4000000000000000ull);
    const char *en[] = {"en-US"};
    check_declared(NULL, t, sizeof t,
                   "{\"localizedParameters\":{\"defaultLanguage\":\"en-US\",\"en-US\":{\"titleName\":\"Copper Vale\"},"
                   "\"ja-JP\":{\"titleName\":\"Copper Vale\"}}}",
                   en, 1, "en-US");
    // Several: those, starting in param.json's default when the mask holds it, else in the first.
    own_table(t, 1, 0xE800000000000000ull);
    const char *four[] = {"ja-JP", "en-US", "fr-FR", "de-DE"};
    check_declared(NULL, t, sizeof t, "{\"localizedParameters\":{\"defaultLanguage\":\"fr-FR\"}}", four, 4, "fr-FR");
    check_declared(NULL, t, sizeof t, "{\"localizedParameters\":{\"defaultLanguage\":\"ko-KR\"}}", four, 4, "ja-JP");
    // A real package's mask of all 31, and the lowest language bit.
    own_table(t, 1, 0xFFFFFFFE00000000ull);
    check_declared(NULL, t, sizeof t, NULL, LANGS, 31, "ja-JP");
    own_table(t, 1, 1ull << 33);
    const char *uk[] = {"uk-UA"};
    check_declared(NULL, t, sizeof t, NULL, uk, 1, "uk-UA");
    // Bits below the languages name none: as no table.
    own_table(t, 1, 0xFFFFFFFFull);
    check_declared(NULL, t, sizeof t, NULL, LANGS, 31, "en-US");

    // A game that declares none: a table with every bit set, no table, or not a table, keeps all 31
    // starting in param.json's default; with nothing at all (or a scenario listing nothing), in en-US.
    own_table(t, 1, ~0ull);
    check_declared(NULL, t, sizeof t, param_gb, LANGS, 31, "en-GB");
    check_declared(NULL, (const uint8_t *)"not a table", 11, param_gb, LANGS, 31, "en-GB");
    own_table(t, 1, 0x4000000000000000ull);
    check_declared(NULL, t, 0x3C, param_gb, LANGS, 31, "en-GB");   // too short for the mask
    const char *params[] = {"{}", "not json", NULL, "{\"localizedParameters\":{\"defaultLanguage\":\"xx-XX\"}}"};
    for (int i = 0; i < 4; i++)
        check_declared("{\"chunkSupportedLanguages\":[]}", NULL, 0, params[i], LANGS, 31, "en-US");
    check_declared("not json", NULL, 0, NULL, LANGS, 31, "en-US");
    check_declared("[1,2]", NULL, 0, NULL, LANGS, 31, "en-US");
}

// upstream's playgo.rs files(): (path, offset in the package, size).
static const char *const FILES[] = {"eboot.bin", "data/a.bin", "data/b.bin", "sce_sys/keystone"};
static const uint64_t FILES_AT[] = {BLK, 7 * BLK, 40 * BLK, 101 * BLK};
static const uint64_t FILES_SIZE[] = {5 * BLK, 30 * BLK, 60 * BLK, 96};

static int build(const char *const *p, const uint64_t *at, const uint64_t *size, size_t n, uint64_t cnt,
                 uint16_t chunks, mp_pkg_playgo *pg) {
    mp_err e = {{0}};
    return mp_pkg_playgo_build(CID, p, at, size, n, cnt, chunks, NULL, 0, NULL, 0, NULL, 0, pg, &e);
}

// The (offset, size) pairs of the chunk table's seven tables, at 0xC0.
static void tables(const uint8_t *d, uint64_t v[7][2]) {
    for (int i = 0; i < 7; i++) {
        v[i][0] = le(d + 0xC0 + 8 * i, 4);
        v[i][1] = le(d + 0xC4 + 8 * i, 4);
    }
}

static uint64_t hash_of(const char *path) { return mp_flt_hash(path); }

MP_TEST(playgo_tables) {
    mp_pkg_playgo pg;

    // One chunk keeps the shape the installing packages carry: 400 bytes, one mchunk over the image,
    // empty labels, every file in chunk 0.
    MP_CHECK(build(FILES, FILES_AT, FILES_SIZE, 4, 0x200000, 1, &pg) == 0);
    const uint8_t *d = pg.chunk_dat;
    MP_CHECK_EQ_U64(pg.chunk_dat_len, 0x190);
    MP_CHECK(!memcmp(d, "plgx", 4));
    MP_CHECK_EQ_U64(d[0x20], 1);
    uint64_t tb[7][2];
    tables(d, tb);
    const uint64_t want1[7][2] = {{0x100, 0x20}, {0x120, 4}, {0x130, 1}, {0x140, 0x10},
                                  {0x150, 0x20}, {0x170, 2}, {0x180, 1}};
    MP_CHECK(!memcmp(tb, want1, sizeof tb));
    MP_CHECK_EQ_U64(le(d + 0x148, 8), 0x200000);
    MP_CHECK_EQ_U64(pg.chunks, 1);
    MP_CHECK_EQ_U64(pg.nmchunks, 1);
    MP_CHECK(pg.nmchunks == 1 && pg.mchunks[0][0] == 0 && pg.mchunks[0][1] == 0x200000);
    MP_CHECK_EQ_U64(pg.ficm_len, 0x10 + 4 * 2);
    MP_CHECK(all(pg.ficm + 0x10, pg.ficm_len - 0x10, 0));
    mp_pkg_playgo_free(&pg);

    // The installing samples' shape (upstream's one_chunk_matches_the_installing_samples).
    const char *eb[] = {"eboot.bin"};
    uint64_t eb_at[] = {BLK}, eb_size[] = {5};
    MP_CHECK(build(eb, eb_at, eb_size, 1, 0xC0000, 1, &pg) == 0);
    d = pg.chunk_dat;
    MP_CHECK_EQ_U64(pg.chunk_dat_len, 400);
    MP_CHECK(!memcmp(d, "plgx", 4));
    MP_CHECK(!memcmp(d + 0x40, CID, 36));
    MP_CHECK_EQ_U64(le(d + 0x10, 4), 400);
    MP_CHECK_EQ_U64(le(d + 0x20, 4), 1);
    MP_CHECK_EQ_U64(le(d + 0xDC, 4), 0x10);
    MP_CHECK_EQ_U64(le(d + 0x104, 4), 1);
    MP_CHECK_EQ_U64(le(d + 0x140, 8), 0);
    MP_CHECK_EQ_U64(le(d + 0x148, 8), 0xC0000);
    MP_CHECK_EQ_U64(le(d + 0x120, 4), 0);
    // The header's fixed fields, the masks all ones.
    MP_CHECK_EQ_U64(le(d + 0x04, 2), 0x1000);
    MP_CHECK_EQ_U64(le(d + 0x08, 2), 1);
    MP_CHECK_EQ_U64(le(d + 0x0A, 2), 1);
    MP_CHECK_EQ_U64(le(d + 0x0E, 2), 1);
    MP_CHECK_EQ_U64(le(d + 0x16, 2), 1);
    MP_CHECK_EQ_U64(d[0x1E], 0x85);
    MP_CHECK_EQ_U64(d[0x24], 1);
    MP_CHECK_EQ_U64(d[0x30], 0x11);
    MP_CHECK(all(d + 0x38, 8, 0xFF));
    MP_CHECK(all(d + 0x110, 8, 0xFF));   // chunk 0's own mask
    mp_pkg_playgo_free(&pg);

    // Many chunks slice the data and chunk 0 takes the tail: data ends at block 102 (keystone's end
    // rounded up), 102 units over 4 chunks, then 18 blocks up to the container at block 120.
    MP_CHECK(build(FILES, FILES_AT, FILES_SIZE, 4, 120 * BLK, 4, &pg) == 0);
    d = pg.chunk_dat;
    MP_CHECK_EQ_U64(pg.chunks, 4);
    MP_CHECK_EQ_U64(pg.nmchunks, 5);
    const uint64_t sizes[5] = {26, 26, 25, 25, 18};
    uint64_t covered = 0, at = 0;
    for (size_t m = 0; m < pg.nmchunks && m < 5; m++) {
        MP_CHECK_EQ_U64(pg.mchunks[m][1], sizes[m] * BLK);
        MP_CHECK_EQ_U64(pg.mchunks[m][0], at);
        at += pg.mchunks[m][1];
        covered += pg.mchunks[m][1];
    }
    MP_CHECK_EQ_U64(covered, 120 * BLK);
    tables(d, tb);
    MP_CHECK_EQ_U64(le(d + 0x20, 2), 5);
    MP_CHECK_EQ_U64(tb[3][1], 5 * 0x10);
    for (size_t m = 0; m < 5; m++) {
        MP_CHECK_EQ_U64(le(d + tb[3][0] + 0x10 * m, 8), pg.mchunks[m][0]);
        MP_CHECK_EQ_U64(le(d + tb[3][0] + 0x10 * m + 8, 8), pg.mchunks[m][1]);
    }
    // Chunk 0 owns mchunks 0 and 4, chunk k mchunk k; the lists are back to back.
    const uint32_t owned[5] = {0, 4, 1, 2, 3};
    MP_CHECK_EQ_U64(tb[1][1], 5 * 4);
    for (int i = 0; i < 5; i++) MP_CHECK_EQ_U64(le(d + tb[1][0] + 4 * i, 4), owned[i]);
    const uint64_t counts[4] = {2, 1, 1, 1}, list_at[4] = {0, 8, 12, 16};
    for (int k = 0; k < 4; k++) {
        const uint8_t *r = d + tb[0][0] + 0x20 * k;
        MP_CHECK_EQ_U64(r[0], 0x80);
        MP_CHECK_EQ_U64(r[2], 0x03);
        MP_CHECK_EQ_U64(le(r + 4, 4), counts[k]);
        MP_CHECK_EQ_U64(r[8], 0x11);
        MP_CHECK(all(r + 0x10, 8, 0xFF));
        MP_CHECK_EQ_U64(le(r + 0x18, 4), list_at[k]);
    }
    // Labelled as the Publishing Tools package is: "Chunk #k" and "Scenario #0".
    MP_CHECK(!memcmp(d + tb[2][0], "Chunk #0\0Chunk #1\0Chunk #2\0Chunk #3\0", 36));
    MP_CHECK_EQ_U64(tb[2][1], 36);
    for (int k = 0; k < 4; k++) MP_CHECK_EQ_U64(le(d + tb[0][0] + 0x20 * k + 0x1C, 4), 9 * (uint64_t)k);
    MP_CHECK(!memcmp(d + tb[6][0], "Scenario #0", 12));
    // One scenario: every chunk, the first initial.
    MP_CHECK_EQ_U64(d[tb[4][0]], 0x21);
    MP_CHECK_EQ_U64(le(d + tb[4][0] + 0x14, 2), 1);
    MP_CHECK_EQ_U64(le(d + tb[4][0] + 0x16, 2), 4);
    for (int k = 0; k < 4; k++) MP_CHECK_EQ_U64(le(d + tb[5][0] + 2 * k, 2), k);
    // Every table 16-byte aligned after 0x100, the total at 0x10.
    MP_CHECK_EQ_U64(tb[0][0], 0x100);
    for (int i = 0; i < 7; i++) MP_CHECK_EQ_U64(tb[i][0] % 16, 0);
    for (int i = 1; i < 7; i++) MP_CHECK_EQ_U64(tb[i][0], (tb[i - 1][0] + tb[i - 1][1] + 15) / 16 * 16);
    MP_CHECK_EQ_U64(le(d + 0x10, 4), pg.chunk_dat_len);
    MP_CHECK_EQ_U64(pg.chunk_dat_len, (tb[6][0] + tb[6][1] + 15) / 16 * 16);
    // Each file's chunk is where its data starts, listed in hash order.
    uint64_t hv[4];
    uint16_t want_chunk[4];
    for (int i = 0; i < 4; i++) {
        uint64_t unit = FILES_AT[i] / BLK;
        hv[i] = hash_of(FILES[i]);
        want_chunk[i] = (uint16_t)(unit <= 25 ? 0 : unit <= 51 ? 1 : unit <= 76 ? 2 : 3);
    }
    for (int i = 0; i < 4; i++) {
        size_t rank = 0;
        for (int j = 0; j < 4; j++) rank += hv[j] < hv[i];
        MP_CHECK_EQ_U64(le(pg.hash_table + 0x38 + 8 * rank, 8), hv[i]);
        MP_CHECK_EQ_U64(le(pg.ficm + 0x10 + 2 * rank, 2), want_chunk[i]);
    }
    mp_pkg_playgo_free(&pg);

    // A small image gets fewer chunks; 0 and 256 are refused, as is a content ID of the wrong length.
    const char *one[] = {"eboot.bin"};
    uint64_t one_at[] = {0}, one_size[] = {3 * BLK};
    MP_CHECK(build(one, one_at, one_size, 1, 10 * BLK, 100, &pg) == 0);
    MP_CHECK_EQ_U64(pg.chunks, 3);
    MP_CHECK_EQ_U64(le(pg.chunk_dat + 0x0A, 2), 3);
    mp_pkg_playgo_free(&pg);
    mp_err e = {{0}};
    MP_CHECK(build(FILES, FILES_AT, FILES_SIZE, 4, BLK, 0, &pg) != 0);
    MP_CHECK(pg.chunk_dat == NULL && pg.scenario == NULL);
    MP_CHECK(build(FILES, FILES_AT, FILES_SIZE, 4, BLK, 256, &pg) != 0);
    MP_CHECK(mp_pkg_playgo_build("UP0000-PPSA01234_00-COPPERVALE00000", FILES, FILES_AT, FILES_SIZE, 4, BLK, 1, NULL,
                                 0, NULL, 0, NULL, 0, &pg, &e) != 0);
    MP_CHECK_CONTAINS(e.msg, "36");
    uint64_t huge_at[] = {~0ull - 5}, huge_size[] = {10};
    MP_CHECK(build(one, huge_at, huge_size, 1, BLK, 1, &pg) != 0);

    // The brief's case: 3 chunks over 10 files.
    const char *ten[10] = {"eboot.bin",      "sce_sys/keystone", "sce_sys/param.json", "data/a.bin",  "data/b.bin",
                           "data/sub/c.bin", "data/sub/d.bin",   "movies/intro.mp4",   "z.bin",       "readme.txt"};
    uint64_t ten_at[10], ten_size[10];
    for (int i = 0; i < 10; i++) {
        ten_at[i] = BLK + (uint64_t)i * 3 * BLK + 16 * (uint64_t)i;
        ten_size[i] = 2 * BLK + 100 * (uint64_t)i;
    }
    MP_CHECK(build(ten, ten_at, ten_size, 10, 40 * BLK, 3, &pg) == 0);
    d = pg.chunk_dat;
    MP_CHECK(!memcmp(d, "plgx", 4));
    MP_CHECK_EQ_U64(le(d + 0x04, 2), 0x1000);
    MP_CHECK_EQ_U64(le(d + 0x0A, 2), 3);
    MP_CHECK_EQ_U64(pg.chunks, 3);
    MP_CHECK(all(d + 0x38, 8, 0xFF));
    MP_CHECK(!memcmp(d + 0x40, CID, 36));
    MP_CHECK_EQ_U64(le(d + 0x10, 4), pg.chunk_dat_len);
    uint64_t *hashes = NULL;
    size_t count = 0;
    const char *why = NULL;
    MP_CHECK(mp_playgo_parse(pg.hash_table, pg.hash_table_len, &hashes, &count, &why) == 0);
    MP_CHECK_EQ_U64(count, 10);
    for (int i = 0; i < 10 && hashes; i++) {
        int found = 0;
        for (size_t j = 0; j < count; j++) found |= hashes[j] == mp_flt_hash(ten[i]);
        MP_CHECK(found);
    }
    free(hashes);
    MP_CHECK_EQ_U64(pg.hash_table_len, 0x38 + 10 * 8);
    MP_CHECK_EQ_U64(le(pg.hash_table + 0x04, 4), 0x08000000);
    static const uint8_t seed[16] = {0x51, 0x4f, 0xa2, 0x26, 0xab, 0x8a, 0xca, 0x92,
                                     0x4d, 0xc4, 0x1b, 0xa4, 0x61, 0xb7, 0xbb, 0x09};
    MP_CHECK(!memcmp(pg.hash_table + 0x28, seed, 16));
    for (int i = 1; i < 10; i++) MP_CHECK(le(pg.hash_table + 0x38 + 8 * i, 8) >= le(pg.hash_table + 0x30 + 8 * i, 8));
    MP_CHECK_EQ_U64(pg.ficm_len, 0x10 + 10 * 2);
    MP_CHECK_EQ_U64(le(pg.ficm, 4), 1);
    MP_CHECK_EQ_U64(le(pg.ficm + 0x08, 4), 0x10);
    MP_CHECK_EQ_U64(le(pg.ficm + 0x0C, 4), 20);

    // The same files given in another order: the same tables.
    const char *rev[10];
    uint64_t rev_at[10], rev_size[10];
    for (int i = 0; i < 10; i++) {
        rev[i] = ten[9 - i];
        rev_at[i] = ten_at[9 - i];
        rev_size[i] = ten_size[9 - i];
    }
    mp_pkg_playgo again;
    MP_CHECK(build(rev, rev_at, rev_size, 10, 40 * BLK, 3, &again) == 0);
    MP_CHECK(again.chunk_dat_len == pg.chunk_dat_len && !memcmp(again.chunk_dat, pg.chunk_dat, pg.chunk_dat_len));
    MP_CHECK(again.hash_table_len == pg.hash_table_len &&
             !memcmp(again.hash_table, pg.hash_table, pg.hash_table_len));
    MP_CHECK(again.ficm_len == pg.ficm_len && !memcmp(again.ficm, pg.ficm, pg.ficm_len));
    MP_CHECK(again.scenario_len == pg.scenario_len && !memcmp(again.scenario, pg.scenario, pg.scenario_len));
    mp_pkg_playgo_free(&again);
    mp_pkg_playgo_free(&pg);
}

// One member of a STORED ZIP, read back.
typedef struct {
    char name[128];
    const uint8_t *data;
    size_t len;
    uint16_t time, date;
} zmember;

// Reads every member through the local headers and checks the central directory and its end against
// them. The number of members, or -1.
static int zip_scan(const uint8_t *z, size_t n, zmember *m, int max) {
    if (n < 22) return -1;
    const uint8_t *eocd = z + n - 22;
    if (le(eocd, 4) != 0x06054B50 || le(eocd + 4, 2) || le(eocd + 6, 2) || le(eocd + 20, 2)) return -1;
    uint64_t count = le(eocd + 8, 2), dir_len = le(eocd + 12, 4), dir_at = le(eocd + 16, 4);
    if (le(eocd + 10, 2) != count || count > (uint64_t)max || dir_at + dir_len != n - 22) return -1;
    size_t at = 0, cd = (size_t)dir_at;
    for (uint64_t i = 0; i < count; i++) {
        const uint8_t *h = z + at, *c = z + cd;
        if (le(h, 4) != 0x04034B50 || le(h + 4, 2) != 20 || le(h + 6, 2) || le(h + 8, 2) || le(h + 28, 2)) return -1;
        size_t nl = (size_t)le(h + 26, 2), len = (size_t)le(h + 18, 4);
        if (le(h + 22, 4) != len || nl >= sizeof m[i].name) return -1;
        memcpy(m[i].name, h + 30, nl);
        m[i].name[nl] = 0;
        m[i].data = h + 30 + nl;
        m[i].len = len;
        m[i].time = (uint16_t)le(h + 10, 2);
        m[i].date = (uint16_t)le(h + 12, 2);
        if (le(h + 14, 4) != mp_crc32(m[i].data, len, 0)) return -1;
        // The central record repeats it.
        if (le(c, 4) != 0x02014B50 || le(c + 4, 2) || le(c + 6, 2) != 20 || le(c + 8, 2) || le(c + 10, 2) ||
            le(c + 12, 2) != m[i].time || le(c + 14, 2) != m[i].date || le(c + 16, 4) != le(h + 14, 4) ||
            le(c + 20, 4) != len || le(c + 24, 4) != len || le(c + 28, 2) != nl || le(c + 30, 2) || le(c + 32, 2) ||
            le(c + 34, 2) || le(c + 36, 2) || le(c + 38, 4) || le(c + 42, 4) != at || memcmp(c + 46, m[i].name, nl))
            return -1;
        at += 30 + nl + len;
        cd += 46 + nl;
    }
    if (at != dir_at || cd != dir_at + dir_len) return -1;
    return (int)count;
}

static int si_with(int64_t gen, uint64_t mount, uint8_t **z, size_t *n, mp_err *e) {
    static const uint8_t chunk[400] = {'p', 'l', 'g', 'x'};
    static const uint8_t crc[16] = {1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16};
    static const char xml[] = "<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<package-configuration/>\n";
    mp_pkg_si_in in = {CID, mount, chunk, sizeof chunk, crc, sizeof crc, (const uint8_t *)xml, sizeof xml - 1, gen};
    return mp_pkg_si_build(&in, z, n, e);
}

MP_TEST(si_zip) {
    uint8_t *z = NULL;
    size_t n = 0;
    mp_err e = {{0}};
    const uint64_t mount = 25392 * BLK;
    MP_CHECK(si_with(1700000000, mount, &z, &n, &e) == 0);
    zmember m[8];
    int k = z ? zip_scan(z, n, m, 8) : -1;
    MP_CHECK_EQ_U64(k, 7);
    const char *names[7] = {"common/etc/naps_meta_300.dat", "common/etc/naps_meta_301.dat",
                            "common/etc/naps_meta_302.dat", "common/etc/naps_meta_308.dat",
                            "common/etc/pfsimage.xml",      "common/etc/playgo-chunk.dat",
                            "config/" CID "/playgo-chunk.crc"};
    for (int i = 0; i < k && i < 7; i++) {
        MP_CHECK_STR(m[i].name, names[i]);
        // 2023-11-14 22:13:20 UTC: (43 << 9 | 11 << 5 | 14) and (22 << 11 | 13 << 5 | 20 / 2).
        MP_CHECK_EQ_U64(m[i].date, 0x576E);
        MP_CHECK_EQ_U64(m[i].time, 0xB1AA);
    }
    if (k == 7) {
        // The four records are one, R = the mount - 64 KiB at 0x10 and 0x20, 0x3E9 at 0x18, the block
        // size at 0x28.
        for (int i = 0; i < 4; i++) {
            MP_CHECK_EQ_U64(m[i].len, 48);
            MP_CHECK(!memcmp(m[i].data, m[0].data, 48));
        }
        MP_CHECK(all(m[0].data, 0x10, 0));
        MP_CHECK_EQ_U64(le(m[0].data + 0x10, 8), mount - BLK);
        MP_CHECK_EQ_U64(le(m[0].data + 0x18, 8), 0x3E9);
        MP_CHECK_EQ_U64(le(m[0].data + 0x20, 8), mount - BLK);
        MP_CHECK_EQ_U64(le(m[0].data + 0x28, 8), BLK);
        MP_CHECK_EQ_U64(m[4].len, 64);
        MP_CHECK(!memcmp(m[4].data, "<?xml", 5));
        MP_CHECK_EQ_U64(m[5].len, 400);
        MP_CHECK(!memcmp(m[5].data, "plgx", 4));
        MP_CHECK_EQ_U64(m[6].len, 16);
        MP_CHECK_EQ_U64(m[6].data[15], 16);
    }
    // No naps_meta_18.dat anywhere (design D8).
    int found = 0;
    for (size_t i = 0; z && i + 12 <= n; i++) found |= !memcmp(z + i, "naps_meta_18", 12);
    MP_CHECK(!found);
    // The ZIP's own CRC is the IEEE one, not the Castagnoli one of the CRC table (si_write.rs test).
    if (z) MP_CHECK_EQ_U64(le(z + 14, 4), mp_crc32(z + 30 + strlen(names[0]), 48, 0));
    uint8_t *z2 = NULL;
    size_t n2 = 0;
    MP_CHECK(si_with(1700000000, mount, &z2, &n2, &e) == 0);
    MP_CHECK(n2 == n && z2 && !memcmp(z, z2, n));
    free(z2);
    free(z);

    // The times come from gen_mtime alone: a leap day at noon, the Unix epoch (before 1980: year 0
    // of DOS, its month and day kept), a second before it.
    struct {
        int64_t t;
        uint16_t date, time;
    } times[] = {{1709208000, (44 << 9) | (2 << 5) | 29, 12 << 11},
                 {0, (1 << 5) | 1, 0},
                 {-1, (12 << 5) | 31, (23 << 11) | (59 << 5) | 29},
                 {4354819199ll, (127 << 9) | (12 << 5) | 31, (23 << 11) | (59 << 5) | 29}};
    for (size_t i = 0; i < sizeof times / sizeof times[0]; i++) {
        MP_CHECK(si_with(times[i].t, mount, &z, &n, &e) == 0);
        MP_CHECK(z && zip_scan(z, n, m, 8) == 7);
        MP_CHECK_EQ_U64(m[0].date, times[i].date);
        MP_CHECK_EQ_U64(m[0].time, times[i].time);
        free(z);
    }
    // A mount under 64 KiB saturates to 0 (si_write.rs saturating_sub).
    MP_CHECK(si_with(0, 100, &z, &n, &e) == 0);
    MP_CHECK(z && zip_scan(z, n, m, 8) == 7 && le(m[0].data + 0x10, 8) == 0);
    free(z);

    // Refusals: no content ID, an empty manifest, a CRC table of part of an entry.
    static const uint8_t crc[6] = {0};
    mp_pkg_si_in in = {NULL, mount, crc, 4, crc, 4, crc, 4, 0};
    MP_CHECK(mp_pkg_si_build(&in, &z, &n, &e) != 0 && z == NULL);
    in.content_id = CID;
    in.pfsimage_len = 0;
    MP_CHECK(mp_pkg_si_build(&in, &z, &n, &e) != 0);
    MP_CHECK_CONTAINS(e.msg, "pfsimage.xml");
    in.pfsimage_len = 4;
    in.crc_len = 6;
    MP_CHECK(mp_pkg_si_build(&in, &z, &n, &e) != 0);
    in.crc_len = 4;
    in.chunk_len = 0;
    MP_CHECK(mp_pkg_si_build(&in, &z, &n, &e) != 0);
    in.chunk_len = 4;
    MP_CHECK(mp_pkg_si_build(&in, &z, &n, &e) == 0);
    free(z);
}

MP_TEST(fih_fields) {
    uint8_t naps[104];
    memset(naps, 7, sizeof naps);
    mp_pkg_fih f = {7 * BLK, 2, 7 * BLK, 4 * BLK, 0x30000, {0}, naps, sizeof naps, 4, 3, 0x01001000, 1, 1};
    memset(f.game_digest, 1, 32);
    uint8_t *h = malloc(BLK);
    if (!h) {
        MP_CHECK(h != NULL);
        return;
    }
    memset(h, 0xEE, BLK);
    mp_pkg_fih_write(&f, h);
    // Upstream's header_carries_the_template_fields.
    MP_CHECK(!memcmp(h, "\x7F" "FIH\x01", 5));
    MP_CHECK_EQ_U64(h[5], 0);
    MP_CHECK_EQ_U64(h[6], 3);
    MP_CHECK_EQ_U64(le(h + 0x50, 4), 3);
    MP_CHECK_EQ_U64(le(h + 0x58, 8), 7 * BLK);
    MP_CHECK(all(h + 0x30, 32, 1));
    uint8_t d[32];
    mp_sha3_256(naps, sizeof naps, d);
    MP_CHECK(!memcmp(h + 0xB0, d, 32));
    MP_CHECK_EQ_U64(le(h + 0x20, 8), 3 * BLK);

    // Every field of design §2 item 1, with values that tell them apart, and nothing else written.
    mp_pkg_fih g = {0x123450000ull, 0x2345, 0x1234A0000ull, 0x56780000ull, 0x9AB40000ull, {0},
                    naps, 99, 0x11223344, 0x55667788, 0x09012345, 0x0A0B0C0D, 2};
    for (int i = 0; i < 32; i++) g.game_digest[i] = (uint8_t)(0xA0 + i);
    memset(h, 0xEE, BLK);
    mp_pkg_fih_write(&g, h);
    uint8_t want[0x100];
    memset(want, 0, sizeof want);
    memcpy(want, "\x7F" "FIH", 4);
    want[4] = 1;
    want[5] = 0;
    want[6] = 3;
    put(want + 0x08, 1, 4);
    put(want + 0x10, BLK, 8);
    put(want + 0x18, g.outer_size, 8);
    put(want + 0x20, BLK + 0x2345 * BLK, 8);
    put(want + 0x28, BLK, 8);
    memcpy(want + 0x30, g.game_digest, 32);
    put(want + 0x50, 0x9AB4, 4);
    put(want + 0x58, g.cnt_offset, 8);
    put(want + 0x60, BLK, 8);
    put(want + 0x68, 0x0000800000000000ull, 8);
    memcpy(want + 0x70, g.game_digest, 32);
    put(want + 0x90, 0x11223344, 4);
    put(want + 0x94, 0x55667788, 4);
    put(want + 0x98, 0x55667788, 4);
    put(want + 0x9C, 0x09012345, 4);
    put(want + 0xA0, g.inner_mount, 8);
    put(want + 0xA8, 99, 8);
    mp_sha3_256(naps, 99, want + 0xB0);
    memcpy(want + 0xD0, g.game_digest, 32);
    put(want + 0xF0, 0x0A0B0C0D, 4);
    put(want + 0xF8, 2, 4);
    MP_CHECK(!memcmp(h, want, sizeof want));
    MP_CHECK(all(h + 0x100, BLK - 0x100, 0));
    free(h);
}

// CRC-32C a bit at a time (Castagnoli, reflected 0x82F63B78): the reference.
static uint32_t crc32c_ref(const uint8_t *p, size_t n) {
    uint32_t c = 0xFFFFFFFFu;
    for (size_t i = 0; i < n; i++) {
        c ^= p[i];
        for (int k = 0; k < 8; k++) c = c & 1 ? (c >> 1) ^ 0x82F63B78u : c >> 1;
    }
    return ~c;
}

MP_TEST(crc32c) {
    uint8_t *out = NULL;
    size_t len = 0;
    MP_CHECK(mp_pkg_chunk_crc("123456789", 9, &out, &len) == 0);
    MP_CHECK_EQ_U64(len, 4);
    MP_CHECK(out && le(out, 4) == 0xE3069283u);
    free(out);
    // Eight bytes at a time gives a bit at a time, at every length and alignment.
    uint8_t buf[300];
    for (uint32_t i = 0; i < sizeof buf; i++) buf[i] = (uint8_t)((i * 2654435761u) >> 24);
    int bad = 0;
    for (size_t s = 0; s < 9; s++)
        for (size_t end = s + 1; end <= sizeof buf; end++) {
            if (mp_pkg_chunk_crc(buf + s, end - s, &out, &len) != 0 || len != 4 ||
                le(out, 4) != crc32c_ref(buf + s, end - s))
                bad++;
            free(out);
        }
    MP_CHECK_EQ_U64(bad, 0);

    // 3 x 64 KiB + 5 bytes: four entries, each the unit's CRC.
    size_t n = 3 * BLK + 5;
    uint8_t *img = malloc(n);
    if (!img) {
        MP_CHECK(img != NULL);
        return;
    }
    for (size_t i = 0; i < n; i++) img[i] = (uint8_t)((i * 7 + (i >> 9)) ^ (i >> 17));
    uint8_t *one = NULL;
    size_t one_len = 0;
    MP_CHECK(mp_pkg_chunk_crc(img, n, &one, &one_len) == 0);
    MP_CHECK_EQ_U64(one_len, 16);
    for (int u = 0; one && u < 4; u++)
        MP_CHECK_EQ_U64(le(one + 4 * u, 4), crc32c_ref(img + u * BLK, u < 3 ? BLK : 5));
    // Fed unit by unit, out of order, the FIH's unit last: the same table.
    mp_pkg_crc *c = mp_pkg_crc_new();
    MP_CHECK(c != NULL);
    mp_pkg_crc_unit(c, 2, img + 2 * BLK, BLK);
    mp_pkg_crc_unit(c, 3, img + 3 * BLK, 5);
    mp_pkg_crc_unit(c, 1, img + BLK, BLK);
    mp_pkg_crc_unit(c, 0, img, BLK);
    MP_CHECK(mp_pkg_crc_end(c, 4, &out, &len) == 0);
    MP_CHECK(len == one_len && out && one && !memcmp(out, one, len));
    free(out);
    mp_pkg_crc_free(c);
    // In order with the last unit whole: what the one-shot gives over 3 x 64 KiB.
    c = mp_pkg_crc_new();
    for (uint64_t u = 0; u < 3; u++) mp_pkg_crc_unit(c, u, img + u * BLK, BLK);
    MP_CHECK(mp_pkg_crc_end(c, 3, &out, &len) == 0);
    MP_CHECK(len == 12 && out && one && !memcmp(out, one, 12));
    free(out);
    mp_pkg_crc_free(c);

    // What fails at the end: a unit missing, a short unit not last, a unit given twice, a unit past
    // the end, more than 64 KiB, nothing.
    c = mp_pkg_crc_new();
    mp_pkg_crc_unit(c, 0, img, BLK);
    mp_pkg_crc_unit(c, 1, img, BLK);
    mp_pkg_crc_unit(c, 3, img, 5);
    MP_CHECK(mp_pkg_crc_end(c, 4, &out, &len) != 0 && out == NULL);
    mp_pkg_crc_free(c);
    c = mp_pkg_crc_new();
    mp_pkg_crc_unit(c, 0, img, BLK);
    mp_pkg_crc_unit(c, 1, img, 100);
    mp_pkg_crc_unit(c, 2, img, BLK);
    MP_CHECK(mp_pkg_crc_end(c, 3, &out, &len) != 0);
    mp_pkg_crc_free(c);
    c = mp_pkg_crc_new();
    mp_pkg_crc_unit(c, 0, img, BLK);
    mp_pkg_crc_unit(c, 0, img, BLK);
    MP_CHECK(mp_pkg_crc_end(c, 1, &out, &len) != 0);
    mp_pkg_crc_free(c);
    c = mp_pkg_crc_new();
    mp_pkg_crc_unit(c, 0, img, BLK);
    mp_pkg_crc_unit(c, 5, img, BLK);
    MP_CHECK(mp_pkg_crc_end(c, 1, &out, &len) != 0);
    mp_pkg_crc_free(c);
    c = mp_pkg_crc_new();
    mp_pkg_crc_unit(c, 0, img, BLK + 1);
    MP_CHECK(mp_pkg_crc_end(c, 1, &out, &len) != 0);
    mp_pkg_crc_free(c);
    c = mp_pkg_crc_new();
    mp_pkg_crc_unit(c, 0, img, 0);
    MP_CHECK(mp_pkg_crc_end(c, 1, &out, &len) != 0);
    mp_pkg_crc_free(c);
    c = mp_pkg_crc_new();
    mp_pkg_crc_unit(c, 1ull << 40, img, BLK);
    MP_CHECK(mp_pkg_crc_end(c, 0, &out, &len) != 0);
    mp_pkg_crc_free(c);
    mp_pkg_crc_unit(NULL, 0, img, BLK);
    mp_pkg_crc_free(NULL);
    free(one);

    // Upstream's chunk_crc_is_four_bytes_per_block, over zeros.
    memset(img, 0, n);
    MP_CHECK(mp_pkg_chunk_crc(img, n, &out, &len) == 0);
    MP_CHECK_EQ_U64(len, 16);
    free(out);
    free(img);
}

// A game with more than one play mode keeps its own PlayGo layout (ps5upload's playgo.rs OwnLayout, at 5f013ea).
MP_TEST(playgo_own_which_games) {
    static uint8_t t[FIXTURE_MAX];
    size_t n = two_mode_table(t, 6, 3, 2);
    const uint8_t *two = (const uint8_t *)TWO_MODES_JSON, *one = (const uint8_t *)ONE_MODE_JSON;
    const size_t two_len = strlen(TWO_MODES_JSON), one_len = strlen(ONE_MODE_JSON);
    const char *eboot[] = {"eboot.bin"};
    const char *why = "x";
    MP_CHECK_EQ_U64(mp_pkg_playgo_own(two, two_len, t, n, eboot, 1, &why), 6);
    MP_CHECK(why == NULL);
    // one play mode, or none declared: the generated layout, and nothing to say
    why = "x";
    MP_CHECK_EQ_U64(mp_pkg_playgo_own(one, one_len, t, n, eboot, 1, &why), 0);
    MP_CHECK(why == NULL);
    MP_CHECK_EQ_U64(mp_pkg_playgo_own((const uint8_t *)"{}", 2, t, n, eboot, 1, &why), 0);
    const char *counted = "{\"scenarioCount\":2}";   // no list: the count
    MP_CHECK_EQ_U64(mp_pkg_playgo_own((const uint8_t *)counted, strlen(counted), t, n, eboot, 1, &why), 6);
    MP_CHECK_EQ_U64(mp_pkg_playgo_own(NULL, 0, t, n, eboot, 1, &why), 0);
    MP_CHECK(why == NULL);
    // several play modes and a table that cannot be kept: the generated layout, with the reason
    MP_CHECK_EQ_U64(mp_pkg_playgo_own(two, two_len, NULL, 0, eboot, 1, &why), 0);
    MP_CHECK(why != NULL);
    why = NULL;
    MP_CHECK_EQ_U64(mp_pkg_playgo_own(two, two_len, t, n - 32, eboot, 1, &why), 0);   // runs past its end
    MP_CHECK(why != NULL);
    const char *pak6[] = {"Game/Content/Paks/pakchunk6-ps5.pak"}, *pak5[] = {"Game/Content/Paks/pakchunk5-ps5.pak"};
    MP_CHECK_EQ_U64(mp_pkg_playgo_own(two, two_len, t, n, pak6, 1, &why), 0);
    MP_CHECK_EQ_U64(mp_pkg_playgo_own(two, two_len, t, n, pak5, 1, &why), 6);
    size_t n1 = two_mode_table(t, 6, 3, 1);   // one scenario in the table, two in the document
    MP_CHECK_EQ_U64(mp_pkg_playgo_own(two, two_len, t, n1, eboot, 1, &why), 0);
    n = two_mode_table(t, 6, 3, 2);
    size_t ids = (size_t)le(t + 0xC0 + 5 * 8, 4);
    put(t + ids + 2, 6, 2);   // a scenario naming chunk 6 of 6
    MP_CHECK_EQ_U64(mp_pkg_playgo_own(two, two_len, t, n, eboot, 1, &why), 0);
}

MP_TEST(playgo_own_tables) {
    static uint8_t t[FIXTURE_MAX];
    size_t n = two_mode_table(t, 4, 2, 2);
    const char *p[] = {"eboot.bin", "data/a.bin", "playgo-chunks/001.bin", "playgo-chunks/002.bin",
                       "playgo-chunks/003.bin"};
    uint64_t at[] = {BLK, 7 * BLK, 8 * BLK, 24 * BLK, 40 * BLK};
    uint64_t size[] = {5 * BLK + 7, 3, 16 * BLK, 16 * BLK, 16 * BLK};
    mp_pkg_playgo pg;
    mp_err e = {{0}};
    MP_CHECK(mp_pkg_playgo_build_own(CID, p, at, size, 5, 64 * BLK, 4, (const uint8_t *)TWO_MODES_JSON,
                                     strlen(TWO_MODES_JSON), t, n, NULL, 0, &pg, &e) == 0);
    MP_CHECK_EQ_U64(pg.chunks, 4);
    MP_CHECK_EQ_U64(pg.nmchunks, 5);
    const uint64_t want[5][2] = {
        {0, 8 * BLK}, {8 * BLK, 16 * BLK}, {24 * BLK, 16 * BLK}, {40 * BLK, 16 * BLK}, {56 * BLK, 8 * BLK}};
    for (int m = 0; m < 5 && (size_t)m < pg.nmchunks; m++) {
        MP_CHECK_EQ_U64(pg.mchunks[m][0], want[m][0]);
        MP_CHECK_EQ_U64(pg.mchunks[m][1], want[m][1]);
    }
    const uint8_t *d = pg.chunk_dat;
    MP_CHECK_EQ_U64(pg.chunk_dat_len, le(d + 0x10, 4));
    MP_CHECK_EQ_U64(le(d + 0x0A, 2), 4);
    MP_CHECK_EQ_U64(le(d + 0x0E, 2), 2);
    MP_CHECK_EQ_U64(le(d + 0x14, 2), 1);
    MP_CHECK_EQ_U64(le(d + 0x20, 2), 5);
    MP_CHECK_EQ_U64(le(d + 0x38, 8), 0x4000000000000000ull);
    MP_CHECK(!memcmp(d + 0x40, CID, 36));
    uint64_t tb[7][2], gt[7][2];
    tables(d, tb);
    tables(t, gt);
    // the game's labels, scenario records and chunk lists, byte for byte
    static const int same[4] = {2, 4, 5, 6};
    for (int i = 0; i < 4; i++) {
        int k = same[i];
        MP_CHECK_EQ_U64(tb[k][1], gt[k][1]);
        MP_CHECK(tb[k][1] == gt[k][1] && !memcmp(d + tb[k][0], t + gt[k][0], (size_t)tb[k][1]));
    }
    // each chunk's record is the game's but for where its mchunks are; chunk 0 owns the game and the tail
    const uint32_t owned[4] = {2, 1, 1, 1}, list_at[4] = {0, 8, 12, 16};
    for (int k = 0; k < 4; k++) {
        const uint8_t *r = d + tb[0][0] + k * 0x20, *g = t + gt[0][0] + k * 0x20;
        MP_CHECK_EQ_U64(le(r + 4, 4), owned[k]);
        MP_CHECK_EQ_U64(le(r + 0x18, 4), list_at[k]);
        MP_CHECK(!memcmp(r, g, 4) && !memcmp(r + 8, g + 8, 0x10) && !memcmp(r + 0x1C, g + 0x1C, 4));
    }
    const uint32_t list[5] = {0, 4, 1, 2, 3};
    for (int i = 0; i < 5; i++) MP_CHECK_EQ_U64(le(d + tb[1][0] + 4 * i, 4), list[i]);
    // the game's scenario document as it is
    MP_CHECK(pg.scenario_len == strlen(TWO_MODES_JSON) && !memcmp(pg.scenario, TWO_MODES_JSON, pg.scenario_len));
    // the file map: the game in chunk 0, each placeholder in its own
    for (int i = 0; i < 5; i++) {
        uint16_t chunk = i < 2 ? 0 : (uint16_t)(i - 1);
        uint64_t h = hash_of(p[i]);
        size_t j = 0;
        while (j < 5 && le(pg.hash_table + 0x38 + 8 * j, 8) != h) j++;
        MP_CHECK(j < 5);
        if (j < 5) MP_CHECK_EQ_U64(le(pg.ficm + 0x10 + 2 * j, 2), chunk);
    }
    mp_pkg_playgo_free(&pg);
    // a placeholder missing: no table that leaves a play mode out
    MP_CHECK(mp_pkg_playgo_build_own(CID, p, at, size, 4, 64 * BLK, 4, (const uint8_t *)TWO_MODES_JSON,
                                     strlen(TWO_MODES_JSON), t, n, NULL, 0, &pg, &e) != 0);
}

int main(void) {
    MP_RUN(playgo_chunks);
    MP_RUN(playgo_languages);
    MP_RUN(playgo_tables);
    MP_RUN(playgo_own_which_games);
    MP_RUN(playgo_own_tables);
    MP_RUN(si_zip);
    MP_RUN(fih_fields);
    MP_RUN(crc32c);
    MP_TEST_MAIN_END();
}
