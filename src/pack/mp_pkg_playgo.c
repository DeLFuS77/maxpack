// SPDX-License-Identifier: GPL-3.0-or-later
// The PlayGo tables of a PS5 package (see mp_pkg_playgo.h): playgo.rs build, chunk_dat, hash_table,
// ficm, language_mask, source_chunk_count, unreal_pak_chunk_max and chunks_for_game; cnt_write.rs
// SCENARIO_LANGUAGES, known_language, GameLanguages, languages_of_mask, game_languages,
// scenario_json, declared_languages and playgo_scenario_extra. The path hash is mp_flt_hash
// (flt.rs hash_path).
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/playgo.rs and cnt_write.rs at 0341b87.
//
// On purpose unlike upstream:
// - no language option (build.rs request.language): a package declares the game's own languages,
//   which is declared_languages with no option; playgo_scenario_json (the option's document) is not
//   ported;
// - chunks_for_game's floor is 1 (upstream's default request.playgo_chunks);
// - a file whose end, or its end rounded up to 64 KiB, passes 2^64 is refused (upstream would wrap or
//   panic);
// - param.json and the game's scenario are read with mp_json: a key given twice is read where it
//   first appears (serde_json keeps the last), and nesting past 32 levels reads as no JSON.
#include "mp_pkg_playgo.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_json.h"
#include "mp_playgo.h"

#define BLOCK 0x10000ull   // crate::BLOCK
#define NLANG 31

// cnt_write.rs SCENARIO_LANGUAGES: LibProsperoPkg's order; language i is bit 63 - i of a mask.
static const char *const SCENARIO_LANGUAGES[NLANG] = {
    "ja-JP", "en-US", "fr-FR", "es-ES", "de-DE", "it-IT", "nl-NL", "pt-PT", "ru-RU", "ko-KR", "zh-Hant",
    "zh-Hans", "fi-FI", "sv-SE", "da-DK", "no-NO", "pl-PL", "pt-BR", "en-GB", "tr-TR", "es-419", "ar-AE",
    "fr-CA", "cs-CZ", "hu-HU", "el-GR", "ro-RO", "th-TH", "vi-VN", "id-ID", "uk-UA"};

static void put16(uint8_t *d, size_t at, uint16_t v) {
    d[at] = (uint8_t)v;
    d[at + 1] = (uint8_t)(v >> 8);
}
static void put32(uint8_t *d, size_t at, uint32_t v) {
    for (int k = 0; k < 4; k++) d[at + (size_t)k] = (uint8_t)(v >> (8 * k));
}
static void put64(uint8_t *d, size_t at, uint64_t v) {
    for (int k = 0; k < 8; k++) d[at + (size_t)k] = (uint8_t)(v >> (8 * k));
}

static size_t round16(size_t v) { return (v + 15) / 16 * 16; }

// playgo.rs source_chunk_count: the u16 at 0x0A of a "plgx" table; 0 when not one.
static uint16_t source_chunk_count(const uint8_t *d, size_t n) {
    if (!d || n < 0x0C || memcmp(d, "plgx", 4)) return 0;
    return (uint16_t)(d[0x0A] | (d[0x0B] << 8));
}

// playgo.rs language_mask: the u64 at 0x38 of a "plgx" table; 0 with *ok 0 when not one.
static uint64_t language_mask(const uint8_t *d, size_t n, int *ok) {
    *ok = d && n >= 0x40 && !memcmp(d, "plgx", 4);
    uint64_t v = 0;
    if (*ok)
        for (int k = 7; k >= 0; k--) v = v << 8 | d[0x38 + k];
    return v;
}

static int lower(int c) { return c >= 'A' && c <= 'Z' ? c + 32 : c; }

static int same_lower(const char *a, size_t n, const char *lower_b) {
    if (strlen(lower_b) != n) return 0;
    for (size_t i = 0; i < n; i++)
        if (lower((unsigned char)a[i]) != lower_b[i]) return 0;
    return 1;
}

// playgo.rs unreal_pak_chunk_max, for one path: N of a file name pakchunk<N>... with the extension
// .pak, .utoc or .ucas (any letter case), N fitting 16 bits; -1 when the path names none.
static long pak_chunk(const char *path) {
    const char *name = strrchr(path, '/');
    name = name ? name + 1 : path;
    const char *dot = strrchr(name, '.');
    if (!dot) return -1;
    size_t extlen = strlen(dot + 1);
    if (!same_lower(dot + 1, extlen, "pak") && !same_lower(dot + 1, extlen, "utoc") &&
        !same_lower(dot + 1, extlen, "ucas"))
        return -1;
    if (strlen(name) < 8 || !same_lower(name, 8, "pakchunk")) return -1;
    long v = -1;
    for (const char *p = name + 8; *p >= '0' && *p <= '9'; p++) {
        v = (v < 0 ? 0 : v) * 10 + (*p - '0');
        if (v > 0xFFFF) return -1;   // Rust's u16 parse fails
    }
    return v;
}

uint16_t mp_pkg_playgo_chunks_for_game(const uint8_t *game_chunk_dat, size_t n, const char *const *paths,
                                       size_t npaths) {
    unsigned own = source_chunk_count(game_chunk_dat, n);
    if (!own) own = 1;
    long top = -1;
    for (size_t i = 0; paths && i < npaths; i++) {
        long v = paths[i] ? pak_chunk(paths[i]) : -1;
        if (v > top) top = v;
    }
    // map_or(1, |n| n.saturating_add(1)), then floor 1 and at most MAX_CHUNKS.
    unsigned unreal = top < 0 ? 1u : top < 0xFFFF ? (unsigned)top + 1 : 0xFFFFu;
    unsigned c = own > unreal ? own : unreal;
    return (uint16_t)(c > MP_PKG_PLAYGO_MAX_CHUNKS ? MP_PKG_PLAYGO_MAX_CHUNKS : c);
}

// cnt_write.rs known_language: the index of one of the 31 by its code, or -1.
static int known_language(const char *code) {
    if (!code) return -1;
    for (int i = 0; i < NLANG; i++)
        if (!strcmp(SCENARIO_LANGUAGES[i], code)) return i;
    return -1;
}

// source.rs parse_param_json: the bytes as JSON, byte-order marks in front skipped; NULL if not JSON.
static mp_json *parse_json(const uint8_t *p, size_t n) {
    if (!p) return NULL;
    while (n >= 3 && p[0] == 0xEF && p[1] == 0xBB && p[2] == 0xBF) {
        p += 3;
        n -= 3;
    }
    mp_err e;
    return mp_json_parse((const char *)p, n, &e);
}

// cnt_write.rs GameLanguages (without declared_by, which only a progress line reads): the
// languages, indexes into SCENARIO_LANGUAGES, and the default one.
typedef struct {
    int list[NLANG];
    size_t n;
    int def;
} langs;

static int has(const langs *l, int x) {
    for (size_t i = 0; i < l->n; i++)
        if (l->list[i] == x) return 1;
    return 0;
}

// cnt_write.rs game_languages: the game's own scenario's list and default when it names a known
// language; else the languages of its chunk table's mask, starting in param.json's default when the
// mask holds it; else all 31, starting in param.json's default or en-US.
static void game_languages(const uint8_t *scen, size_t sn, const uint8_t *chunk, size_t cn, const uint8_t *param,
                           size_t pn, langs *out) {
    int param_default = -1;
    mp_json *pj = parse_json(param, pn);
    if (pj) {
        const mp_json *lp = mp_json_get(pj, "localizedParameters");
        param_default = known_language(mp_json_str(mp_json_get(lp, "defaultLanguage")));
        mp_json_free(pj);
    }
    out->n = 0;
    mp_json *sj = parse_json(scen, sn);
    if (sj) {
        const mp_json *listed = mp_json_get(sj, "chunkSupportedLanguages");
        for (size_t i = 0; i < mp_json_len(listed); i++) {
            int k = known_language(mp_json_str(mp_json_at(listed, i)));
            if (k >= 0 && !has(out, k)) out->list[out->n++] = k;
        }
        if (out->n) {
            static const char *const keys[2] = {"chunkDefaultLanguage", "scenarioDefaultLanguage"};
            out->def = out->list[0];
            for (int i = 0; i < 2; i++) {
                int k = known_language(mp_json_str(mp_json_get(sj, keys[i])));
                if (k >= 0 && has(out, k)) {
                    out->def = k;
                    break;
                }
            }
            mp_json_free(sj);
            return;
        }
        mp_json_free(sj);
    }
    // languages_of_mask: none for a mask with every bit set.
    int ok;
    uint64_t mask = language_mask(chunk, cn, &ok);
    if (ok && mask != UINT64_MAX)
        for (int i = 0; i < NLANG; i++)
            if (mask & (1ull << (63 - i))) out->list[out->n++] = i;
    if (out->n) {
        out->def = param_default >= 0 && has(out, param_default) ? param_default : out->list[0];
        return;
    }
    for (int i = 0; i < NLANG; i++) out->list[i] = i;
    out->n = NLANG;
    out->def = param_default >= 0 ? param_default : 1;   // en-US
}

// cnt_write.rs scenario_json: the scenario document supporting l's languages, starting in its
// default (declared_languages with no option: the game's own exactly; playgo_scenario_extra's data).
static uint8_t *scenario_json(const langs *l, size_t *len) {
    // At most 31 languages of up to 7 bytes: far under 4 KiB.
    char buf[4096];
    const char *def = SCENARIO_LANGUAGES[l->def];
    size_t k = 0;
    k += (size_t)snprintf(buf + k, sizeof buf - k,
                          "{\"scenarioCount\":1,\"scenarioDefaultId\":0,\"scenarioDefaultLanguage\":\"%s\","
                          "\"scenarios\":[{\"id\":0,\"type\":\"playmode\",",
                          def);
    for (size_t i = 0; i < l->n; i++)
        k += (size_t)snprintf(buf + k, sizeof buf - k, "%s\"%s\":{\"title\":\"Scenario #0\",\"description\":\"Scenario #0\"}",
                              i ? "," : "", SCENARIO_LANGUAGES[l->list[i]]);
    k += (size_t)snprintf(buf + k, sizeof buf - k, "}],\"chunkDefaultLanguage\":\"%s\",\"chunkSupportedLanguages\":[",
                          def);
    for (size_t i = 0; i < l->n; i++)
        k += (size_t)snprintf(buf + k, sizeof buf - k, "%s\"%s\"", i ? "," : "", SCENARIO_LANGUAGES[l->list[i]]);
    k += (size_t)snprintf(buf + k, sizeof buf - k, "]}");
    uint8_t *out = malloc(k);
    if (out) memcpy(out, buf, k);
    *len = k;
    return out;
}

// playgo.rs chunk_dat: n chunks, chunk k owning mchunk k and chunk 0 also mchunk n when there are
// n + 1; labels names the chunks "Chunk #k" and the scenario "Scenario #0" (the single-chunk shape
// leaves both empty).
static uint8_t *chunk_dat(const char *content_id, size_t n, const uint64_t (*mchunks)[2], size_t nm, int labels,
                          size_t *len) {
    const int tail = nm > n;
    // Chunk labels, and each chunk's offset into them.
    size_t labels_len = labels ? 0 : 1;
    if (labels)
        for (size_t k = 0; k < n; k++) labels_len += (size_t)snprintf(NULL, 0, "Chunk #%u", (unsigned)k) + 1;
    const char *scenario_label = labels ? "Scenario #0" : "";
    size_t scenario_label_len = strlen(scenario_label) + 1;
    size_t list_len = n + (size_t)tail;

    // The tables, each on a 16-byte boundary, in the order the header lists them.
    const size_t sizes[7] = {n * 0x20, list_len * 4, labels_len, nm * 0x10, 0x20, n * 2, scenario_label_len};
    size_t offsets[7], at = 0x100;
    for (int i = 0; i < 7; i++) {
        offsets[i] = at;
        at = round16(at + sizes[i]);
    }
    size_t total = at;
    uint8_t *d = calloc(total, 1);
    if (!d) return NULL;
    memcpy(d, "plgx", 4);
    put16(d, 0x04, 0x1000);
    put16(d, 0x08, 1);   // images
    put16(d, 0x0A, (uint16_t)n);
    put16(d, 0x0E, 1);   // scenarios
    put32(d, 0x10, (uint32_t)total);
    put16(d, 0x16, 1);
    d[0x1E] = 0x85;
    // The mchunk count. It has to agree with the mchunk table's length: a package that declares two
    // while carrying one leaves the console reading a phantom pair out of the record that follows,
    // and it refuses to transfer (playgo.rs).
    put16(d, 0x20, (uint16_t)nm);
    d[0x24] = 0x01;
    d[0x30] = 0x11;
    memset(d + 0x38, 0xFF, 8);
    memcpy(d + 0x40, content_id, strlen(content_id));
    for (int i = 0; i < 7; i++) {
        put32(d, 0xC0 + (size_t)i * 8, (uint32_t)offsets[i]);
        put32(d, 0xC4 + (size_t)i * 8, (uint32_t)sizes[i]);
    }

    uint32_t list_at = 0, label_at = 0;
    size_t li = 0;
    for (size_t k = 0; k < n; k++) {
        size_t owned = k == 0 && tail ? 2 : 1;
        size_t r = offsets[0] + k * 0x20;
        d[r] = 0x80;
        d[r + 2] = 0x03;
        put32(d, r + 4, (uint32_t)owned);
        d[r + 8] = 0x11;
        put64(d, r + 0x10, UINT64_MAX);
        put32(d, r + 0x18, list_at);
        put32(d, r + 0x1C, labels ? label_at : 0);
        list_at += (uint32_t)owned * 4;
        put32(d, offsets[1] + 4 * li++, (uint32_t)k);
        if (owned == 2) put32(d, offsets[1] + 4 * li++, (uint32_t)n);
        if (labels) {
            int w = snprintf((char *)d + offsets[2] + label_at, labels_len - label_at, "Chunk #%u", (unsigned)k);
            label_at += (uint32_t)w + 1;
        }
    }
    for (size_t m = 0; m < nm; m++) {
        put64(d, offsets[3] + m * 0x10, mchunks[m][0]);
        put64(d, offsets[3] + m * 0x10 + 8, mchunks[m][1]);
    }
    // One scenario: every chunk, the first one initial.
    size_t s = offsets[4];
    d[s] = 0x21;
    put16(d, s + 0x14, 1);
    put16(d, s + 0x16, (uint16_t)n);
    for (size_t k = 0; k < n; k++) put16(d, offsets[5] + k * 2, (uint16_t)k);
    memcpy(d + offsets[6], scenario_label, scenario_label_len);
    *len = total;
    return d;
}

// The file map's entries: a file's path hash and chunk, kept in the order given on equal hashes
// (Rust's sort_by_key is stable).
typedef struct {
    uint64_t hash;
    uint16_t chunk;
    size_t ord;
} entry;

static int entry_cmp(const void *x, const void *y) {
    const entry *a = x, *b = y;
    if (a->hash != b->hash) return a->hash < b->hash ? -1 : 1;
    return (a->ord > b->ord) - (a->ord < b->ord);
}

void mp_pkg_playgo_free(mp_pkg_playgo *p) {
    if (!p) return;
    free(p->chunk_dat);
    free(p->hash_table);
    free(p->ficm);
    free(p->scenario);
    free(p->mchunks);
    memset(p, 0, sizeof *p);
}

static int fail(mp_pkg_playgo *out, entry *v, mp_err *e, const char *msg) {
    free(v);
    mp_pkg_playgo_free(out);
    mp_err_set(e, "%s", msg);
    return -1;
}

int mp_pkg_playgo_build(const char *content_id, const char *const *paths, const uint64_t *mount_off,
                        const uint64_t *sizes, size_t n, uint64_t cnt_offset, uint16_t chunks,
                        const uint8_t *game_scenario, size_t scen_len, const uint8_t *game_chunk_dat,
                        size_t chunk_len, const uint8_t *param_json, size_t param_len, mp_pkg_playgo *out,
                        mp_err *e) {
    if (!out) {
        mp_err_set(e, "no place for the PlayGo tables");
        return -1;
    }
    memset(out, 0, sizeof *out);
    if (!content_id || strlen(content_id) != 36) {
        mp_err_set(e, "content id must be 36 characters, got %u", content_id ? (unsigned)strlen(content_id) : 0u);
        return -1;
    }
    if (chunks == 0 || chunks > MP_PKG_PLAYGO_MAX_CHUNKS) {
        mp_err_set(e, "PlayGo chunk count must be 1 through 255, not %u", (unsigned)chunks);
        return -1;
    }
    if (n && (!paths || !mount_off || !sizes)) {
        mp_err_set(e, "PlayGo: files without paths, offsets or sizes");
        return -1;
    }
    uint64_t end = 0;
    for (size_t i = 0; i < n; i++) {
        if (!paths[i] || sizes[i] > UINT64_MAX - mount_off[i] || mount_off[i] + sizes[i] > UINT64_MAX - (BLOCK - 1)) {
            mp_err_set(e, "PlayGo: a file without a path or past the end of what a package can address");
            return -1;
        }
        if (mount_off[i] + sizes[i] > end) end = mount_off[i] + sizes[i];
    }
    // The data's end on a 64 KiB boundary, at least one block and at most the container's start.
    uint64_t hi = cnt_offset > BLOCK ? cnt_offset : BLOCK;
    uint64_t data_end = (end + BLOCK - 1) / BLOCK * BLOCK;
    if (data_end < BLOCK) data_end = BLOCK;
    if (data_end > hi) data_end = hi;
    uint64_t units = data_end / BLOCK;
    size_t nc = chunks < units ? chunks : (size_t)units;
    if (nc < 1) nc = 1;

    // The mchunks: one over the whole image for one chunk; else equal slices of the data, the first
    // units % n one unit longer, and the rest up to the container as one more, chunk 0's.
    out->mchunks = malloc((nc + 1) * sizeof *out->mchunks);
    if (!out->mchunks) return fail(out, NULL, e, "out of memory");
    if (nc == 1) {
        out->mchunks[0][0] = 0;
        out->mchunks[0][1] = cnt_offset;
        out->nmchunks = 1;
    } else {
        uint64_t at = 0;
        for (size_t k = 0; k < nc; k++) {
            uint64_t len = units / nc + (k < units % nc);
            out->mchunks[k][0] = at * BLOCK;
            out->mchunks[k][1] = len * BLOCK;
            at += len;
        }
        out->nmchunks = nc;
        if (cnt_offset > data_end) {
            out->mchunks[nc][0] = data_end;
            out->mchunks[nc][1] = cnt_offset - data_end;
            out->nmchunks = nc + 1;
        }
    }
    out->chunks = (uint16_t)nc;

    // The file map, in the hash table's order: each file's chunk is the first of the n slices that
    // its start is before the end of (chunk 0 when none is; always 0 for one chunk).
    entry *v = malloc((n ? n : 1) * sizeof *v);
    if (!v) return fail(out, NULL, e, "out of memory");
    for (size_t i = 0; i < n; i++) {
        size_t chunk = 0;
        if (nc > 1) {
            size_t lo = 0, hi_k = nc;
            while (lo < hi_k) {
                size_t mid = lo + (hi_k - lo) / 2;
                if (mount_off[i] < out->mchunks[mid][0] + out->mchunks[mid][1]) hi_k = mid;
                else lo = mid + 1;
            }
            chunk = lo < nc ? lo : 0;
        }
        v[i] = (entry){mp_flt_hash(paths[i]), (uint16_t)chunk, i};
    }
    qsort(v, n, sizeof *v, entry_cmp);

    out->chunk_dat = chunk_dat(content_id, nc, (const uint64_t (*)[2])out->mchunks, out->nmchunks, nc > 1,
                               &out->chunk_dat_len);
    // playgo-hash-table.dat: a "\x7FFLT" header and the sorted path hashes.
    out->hash_table_len = 0x38 + n * 8;
    out->hash_table = calloc(out->hash_table_len, 1);
    // playgo-ficm.dat: a 16-byte header and a u16 chunk id per hash-table entry.
    out->ficm_len = 0x10 + n * 2;
    out->ficm = calloc(out->ficm_len, 1);
    langs l;
    game_languages(game_scenario, scen_len, game_chunk_dat, chunk_len, param_json, param_len, &l);
    out->scenario = scenario_json(&l, &out->scenario_len);
    if (!out->chunk_dat || !out->hash_table || !out->ficm || !out->scenario) return fail(out, v, e, "out of memory");

    static const uint8_t HEADER_SEED[16] = {0x51, 0x4f, 0xa2, 0x26, 0xab, 0x8a, 0xca, 0x92,
                                            0x4d, 0xc4, 0x1b, 0xa4, 0x61, 0xb7, 0xbb, 0x09};   // flt.rs
    uint8_t *h = out->hash_table;
    put32(h, 0x00, 1);
    put32(h, 0x04, 0x08000000);
    put32(h, 0x08, 0x38);
    put32(h, 0x0C, (uint32_t)(n * 8));
    memcpy(h + 0x18, "\x7F" "FLT", 4);
    put32(h, 0x24, (uint32_t)n);
    memcpy(h + 0x28, HEADER_SEED, sizeof HEADER_SEED);
    uint8_t *f = out->ficm;
    put32(f, 0x00, 1);
    put32(f, 0x08, 0x10);
    put32(f, 0x0C, (uint32_t)(n * 2));
    for (size_t i = 0; i < n; i++) {
        put64(h, 0x38 + i * 8, v[i].hash);
        put16(f, 0x10 + i * 2, v[i].chunk);
    }
    free(v);
    return 0;
}
