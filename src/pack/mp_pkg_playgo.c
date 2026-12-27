// SPDX-License-Identifier: GPL-3.0-or-later
// The PlayGo tables of a PS5 package (see mp_pkg_playgo.h): playgo.rs build, chunk_dat, hash_table,
// ficm, language_mask, source_chunk_count, unreal_pak_chunk_max and chunks_for_game; cnt_write.rs
// SCENARIO_LANGUAGES, known_language, GameLanguages, languages_of_mask, game_languages,
// scenario_json, declared_languages and playgo_scenario_extra. The path hash is mp_flt_hash
// (flt.rs hash_path).
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/playgo.rs and cnt_write.rs at 0341b87.
// The game's own layout (mp_pkg_playgo_own, _build_own: OwnLayout, own_play_modes, own_shape, own_chunk_dat) at 5f013ea,
// without the floor of 100 chunks and the generated holders it gives every other game.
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

// ---- the game's own layout -----------------------------------------------------------------------

#define HOLDER_DIR "playgo-chunks/"

void mp_pkg_playgo_holder(unsigned k, char name[MP_PKG_PLAYGO_HOLDER_NAME]) {
    snprintf(name, MP_PKG_PLAYGO_HOLDER_NAME, HOLDER_DIR "%03u.bin", k);
}

long mp_pkg_playgo_holder_index(const char *path) {
    const size_t dir = sizeof HOLDER_DIR - 1;
    if (!path || strncmp(path, HOLDER_DIR, dir) || strlen(path + dir) != 7 || strcmp(path + dir + 3, ".bin"))
        return -1;
    long k = 0;
    for (int i = 0; i < 3; i++) {
        const char c = path[dir + (size_t)i];
        if (c < '0' || c > '9') return -1;
        k = k * 10 + (c - '0');
    }
    return k;
}

static uint32_t get16(const uint8_t *d) { return (uint32_t)d[0] | (uint32_t)d[1] << 8; }
static uint32_t get32(const uint8_t *d) { return get16(d) | get16(d + 2) << 16; }

// The game's chunk table, its parts inside its bytes.
typedef struct {
    const uint8_t *d;
    size_t chunks, scenarios;
    const uint8_t *attrs, *chunk_labels, *scen_attrs, *scen_ids, *scen_labels;
    size_t chunk_labels_len, scen_ids_len, scen_labels_len;
} own_layout;

// OwnLayout::parse: NULL, or why the table cannot be kept.
static const char *own_parse(const uint8_t *d, size_t len, own_layout *o) {
    memset(o, 0, sizeof *o);
    if (!d || len < 0x100 || memcmp(d, "plgx", 4)) return "its playgo-chunk.dat is missing or not a PS5 chunk table";
    o->d = d;
    o->chunks = get16(d + 0x0A);
    o->scenarios = get16(d + 0x0E);
    if (!o->chunks || o->chunks > MP_PKG_PLAYGO_MAX_CHUNKS) return "its playgo-chunk.dat declares no usable chunks";
    if (!o->scenarios || get16(d + 0x14) >= o->scenarios) return "its playgo-chunk.dat has no usable default scenario";
    const uint8_t *t[7];
    size_t tl[7];
    for (int i = 0; i < 7; i++) {
        const uint64_t at = get32(d + 0xC0 + i * 8), n = get32(d + 0xC4 + i * 8);
        const int used = i != 1 && i != 3;   // the mchunk list and table are the package's own
        if (used && at + n > len) return "a table of its playgo-chunk.dat runs past its end";
        t[i] = used ? d + at : NULL;
        tl[i] = (size_t)n;
    }
    if (tl[0] < o->chunks * 0x20 || tl[4] < o->scenarios * 0x20) return "its chunk or scenario records are short";
    o->attrs = t[0];
    o->chunk_labels = t[2];
    o->chunk_labels_len = tl[2];
    o->scen_attrs = t[4];
    o->scen_ids = t[5];
    o->scen_ids_len = tl[5];
    o->scen_labels = t[6];
    o->scen_labels_len = tl[6];
    for (size_t k = 0; k < o->chunks; k++) {
        const uint32_t at = get32(o->attrs + k * 0x20 + 0x1C);
        if (at && at >= tl[2]) return "a chunk label of its playgo-chunk.dat is outside the table";
    }
    for (size_t s = 0; s < o->scenarios; s++) {
        const uint8_t *r = o->scen_attrs + s * 0x20;
        const uint32_t initial = get16(r + 0x14), count = get16(r + 0x16), label = get32(r + 0x1C);
        const uint64_t at = get32(r + 0x18);
        if (!count || initial > count || at + count * 2u > tl[5]) return "a scenario's chunk list is not in the table";
        for (uint32_t i = 0; i < count; i++)
            if (get16(o->scen_ids + at + i * 2) >= o->chunks) return "a scenario names a chunk the table does not have";
        if (label && label >= tl[6]) return "a scenario label of its playgo-chunk.dat is outside the table";
    }
    return NULL;
}

// scenario_count: the length of the document's "scenarios" list, else its "scenarioCount"; 0 when it is not one.
static size_t scenario_count(const uint8_t *p, size_t n) {
    mp_json *j = parse_json(p, n);
    if (!j) return 0;
    const mp_json *list = mp_json_get(j, "scenarios");
    uint64_t c = 0;
    if (list)
        c = mp_json_len(list);
    else if (mp_json_u64(mp_json_get(j, "scenarioCount"), &c) != 0)
        c = 0;
    mp_json_free(j);
    return (size_t)c;
}

uint16_t mp_pkg_playgo_own(const uint8_t *game_scenario, size_t scen_len, const uint8_t *game_chunk_dat,
                           size_t chunk_len, const char *const *paths, size_t npaths, const char **why) {
    *why = NULL;
    const size_t modes = scenario_count(game_scenario, scen_len);
    if (modes <= 1) return 0;
    own_layout o;
    if ((*why = own_parse(game_chunk_dat, chunk_len, &o))) return 0;
    if (o.scenarios != modes) {
        *why = "its playgo-scenario.json and playgo-chunk.dat declare different play modes";
        return 0;
    }
    for (size_t i = 0; paths && i < npaths; i++) {
        const long pak = paths[i] ? pak_chunk(paths[i]) : -1;
        if (pak >= 0 && (size_t)pak >= o.chunks) {
            *why = "an Unreal pak names a chunk its playgo-chunk.dat does not declare";
            return 0;
        }
    }
    return (uint16_t)o.chunks;
}

// own_chunk_dat: the game's records, labels and scenarios over n chunks and nm mchunks (chunk 0 also owning mchunk n
// when nm is n + 1).
static uint8_t *own_chunk_dat(const char *content_id, const own_layout *o, const uint64_t (*mchunks)[2], size_t nm,
                              size_t *len) {
    const size_t n = o->chunks;
    const int tail = nm > n;
    const size_t list_len = n + (size_t)tail;
    const size_t sizes[7] = {n * 0x20,  list_len * 4,    o->chunk_labels_len, nm * 0x10,
                             o->scenarios * 0x20, o->scen_ids_len, o->scen_labels_len};
    size_t offsets[7], at = 0x100;
    for (int i = 0; i < 7; i++) {
        offsets[i] = at;
        at = round16(at + sizes[i]);
    }
    uint8_t *d = calloc(at, 1);
    if (!d) return NULL;
    memcpy(d, "plgx", 4);
    put16(d, 0x04, 0x1000);
    put16(d, 0x08, 1);
    put16(d, 0x0A, (uint16_t)n);
    put16(d, 0x0E, (uint16_t)o->scenarios);
    put32(d, 0x10, (uint32_t)at);
    put16(d, 0x14, (uint16_t)get16(o->d + 0x14));
    put16(d, 0x16, 1);
    d[0x1E] = 0x85;
    put16(d, 0x20, (uint16_t)nm);
    d[0x24] = 0x01;
    d[0x30] = 0x11;
    memcpy(d + 0x38, o->d + 0x38, 8);
    memcpy(d + 0x40, content_id, strlen(content_id));
    for (int i = 0; i < 7; i++) {
        put32(d, 0xC0 + (size_t)i * 8, (uint32_t)offsets[i]);
        put32(d, 0xC4 + (size_t)i * 8, (uint32_t)sizes[i]);
    }
    uint32_t list_at = 0;
    size_t li = 0;
    for (size_t k = 0; k < n; k++) {
        const uint32_t owned = k == 0 && tail ? 2 : 1;
        uint8_t *r = d + offsets[0] + k * 0x20;
        memcpy(r, o->attrs + k * 0x20, 0x20);
        put32(r, 4, owned);
        put32(r, 0x18, list_at);
        list_at += owned * 4;
        put32(d, offsets[1] + 4 * li++, (uint32_t)k);
        if (owned == 2) put32(d, offsets[1] + 4 * li++, (uint32_t)n);
    }
    for (size_t m = 0; m < nm; m++) {
        put64(d, offsets[3] + m * 0x10, mchunks[m][0]);
        put64(d, offsets[3] + m * 0x10 + 8, mchunks[m][1]);
    }
    memcpy(d + offsets[2], o->chunk_labels, o->chunk_labels_len);
    memcpy(d + offsets[4], o->scen_attrs, o->scenarios * 0x20);
    memcpy(d + offsets[5], o->scen_ids, o->scen_ids_len);
    memcpy(d + offsets[6], o->scen_labels, o->scen_labels_len);
    *len = at;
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

// playgo-hash-table.dat (a "\x7FFLT" header and the sorted path hashes) and playgo-ficm.dat (a 16-byte header and a
// u16 chunk id per hash), from v[0..n), which is sorted here. 0, or -1 without memory.
static int file_tables(entry *v, size_t n, mp_pkg_playgo *out) {
    qsort(v, n, sizeof *v, entry_cmp);
    out->hash_table_len = 0x38 + n * 8;
    out->hash_table = calloc(out->hash_table_len, 1);
    out->ficm_len = 0x10 + n * 2;
    out->ficm = calloc(out->ficm_len, 1);
    if (!out->hash_table || !out->ficm) return -1;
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
    return 0;
}

int mp_pkg_playgo_build_own(const char *content_id, const char *const *paths, const uint64_t *mount_off,
                            const uint64_t *sizes, size_t n, uint64_t cnt_offset, uint16_t chunks,
                            const uint8_t *game_scenario, size_t scen_len, const uint8_t *game_chunk_dat,
                            size_t chunk_len, const uint8_t *param_json, size_t param_len, mp_pkg_playgo *out,
                            mp_err *e) {
    (void)param_json;   // the game's scenario document says its languages
    (void)param_len;
    if (!out) {
        mp_err_set(e, "no place for the PlayGo tables");
        return -1;
    }
    memset(out, 0, sizeof *out);
    own_layout o;
    if (!content_id || strlen(content_id) != 36 || !paths || !mount_off || !sizes || !n || !game_scenario ||
        own_parse(game_chunk_dat, chunk_len, &o) != NULL || o.chunks != chunks) {
        mp_err_set(e, "PlayGo: the game's own layout cannot be built from these files");
        return -1;
    }
    // placeholder_placement: each holder's whole 64 KiB units, after the game's data and in chunk order.
    out->mchunks = malloc((o.chunks + 1) * sizeof *out->mchunks);
    entry *v = malloc(n * sizeof *v);
    size_t *at_of = calloc(o.chunks, sizeof *at_of);   // chunk k's holder: its index + 1
    if (!out->mchunks || !v || !at_of) {
        free(at_of);
        return fail(out, v, e, "out of memory");
    }
    uint64_t game_end = 0;
    const char *bad = NULL;
    for (size_t i = 0; i < n && !bad; i++) {
        const long k = mp_pkg_playgo_holder_index(paths[i]);
        if (!paths[i] || sizes[i] > UINT64_MAX - mount_off[i] || mount_off[i] + sizes[i] > UINT64_MAX - BLOCK)
            bad = "PlayGo: a file without a path or past the end of what a package can address";
        else if (k >= 0) {
            if (k < 1 || (size_t)k >= o.chunks || at_of[k]) bad = "PlayGo: a holder too many";
            else at_of[k] = i + 1;
        } else if (sizes[i] && mount_off[i] + sizes[i] > game_end) {
            game_end = mount_off[i] + sizes[i];
        }
        if (!bad) v[i] = (entry){mp_flt_hash(paths[i]), (uint16_t)(k >= 0 ? k : 0), i};
    }
    uint64_t last = 0;
    size_t nm = 1;
    for (size_t k = 1; k < o.chunks && !bad; k++) {
        if (!at_of[k]) {
            bad = "PlayGo: a chunk has no holder";
            break;
        }
        const size_t i = at_of[k] - 1;
        const uint64_t start = mount_off[i] / BLOCK * BLOCK;
        const uint64_t end = (mount_off[i] + (sizes[i] ? sizes[i] : 1) + BLOCK - 1) / BLOCK * BLOCK;
        if (k == 1 ? game_end > start || !start : start < last) bad = "PlayGo: the holders do not follow the game's data";
        out->mchunks[k][0] = start;
        out->mchunks[k][1] = end - start;
        last = end;
        nm++;
    }
    free(at_of);
    if (!bad && last > cnt_offset) bad = "PlayGo: a holder past the container";
    if (bad) return fail(out, v, e, bad);
    out->mchunks[0][0] = 0;
    out->mchunks[0][1] = o.chunks > 1 ? out->mchunks[1][0] : cnt_offset;
    if (o.chunks > 1 && cnt_offset > last) {
        out->mchunks[nm][0] = last;
        out->mchunks[nm][1] = cnt_offset - last;
        nm++;
    }
    out->nmchunks = nm;
    out->chunks = chunks;
    out->chunk_dat = own_chunk_dat(content_id, &o, (const uint64_t (*)[2])out->mchunks, nm, &out->chunk_dat_len);
    out->scenario = malloc(scen_len ? scen_len : 1);
    if (!out->chunk_dat || !out->scenario || file_tables(v, n, out) != 0) return fail(out, v, e, "out of memory");
    memcpy(out->scenario, game_scenario, scen_len);
    out->scenario_len = scen_len;
    free(v);
    return 0;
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
    out->chunk_dat = chunk_dat(content_id, nc, (const uint64_t (*)[2])out->mchunks, out->nmchunks, nc > 1,
                               &out->chunk_dat_len);
    langs l;
    game_languages(game_scenario, scen_len, game_chunk_dat, chunk_len, param_json, param_len, &l);
    out->scenario = scenario_json(&l, &out->scenario_len);
    if (!out->chunk_dat || !out->scenario || file_tables(v, n, out) != 0) return fail(out, v, e, "out of memory");
    free(v);
    return 0;
}
