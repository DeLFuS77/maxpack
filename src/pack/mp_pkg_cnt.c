// SPDX-License-Identifier: GPL-3.0-or-later
// The CNT of a PS5 package (see mp_pkg_cnt.h): cnt_write.rs write, the "\x7FCNT" container after the
// outer PFS. Big-endian, every offset relative to the container:
//
//   0x0000          the header: counts, the entry table's offset, the rollup and body sizes, the
//                   content ID (0x40), DRM type 0x10, content type and flags, the container's size
//                   (0x7C), the version date and hash (0x80, 0x84), the four region digests (0x100
//                   rollup over the body up to the names, 0x120 over the key, image-key and general-
//                   digest entries and the six system rows, 0x140 the digest table's, 0x160 the body's),
//                   the content ID again (0x200)
//   0x0400          the descriptor: the outer PFS's size, the SI's offset twice, the game digest (0x440),
//                   SHA3 of the FIH (0x460); the seed slot (0x4A0, MP_PKG_MARKER), the container's
//                   offset and size (0x4B0), the image key's and the image digests' place and digests
//                   (0x510-0x560)
//   0x0FE0          the package digest, SHA3 of [0, 0xFE0); the installer copies it to app.json
//   0x1000          the header wrap (mp_pkg_keys.h)
//   0x2000          the body: every entry's payload on a 16-byte boundary, in the Publishing Tools
//                   order (body_rank), then zeros to a 64 KiB boundary (the SI starts on one)
//
// The entry table (entry 0x0100 is the table itself) is in id order; each row {id, name offset,
// flags1, flags2 (key << 12), offset, size, 8 zero bytes}. A protected entry (flags1 bit 31) is stored
// padded to 16 and AES-128-CBC encrypted with SHA3(its row || derive_pfs_key(content ID, passcode,
// key)): IV the first 16 bytes, key the last 16, as the engine's reader decrypts it (mp_fpkg.c). The
// digest table (0x0001) holds SHA3 of each payload (a protected one's stored ciphertext, padding
// included; its own slot zero); the image digests (0x040A) each outer block's SHA3 byte-reversed.
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/cnt_write.rs, cnt.rs and crypto.rs at 0341b87.
//
// Deterministic; no global state and no OS call.
#include "mp_pkg_cnt.h"

#include <stdlib.h>
#include <string.h>

#include "mp_crypto.h"
#include "mp_fpkg.h"
#include "mp_json.h"
#include "mp_pkg_keys.h"
#include "mp_pkg_outer.h"

#define BODY_AT 0x2000u              // where the body region starts
#define PACKAGE_DIGEST_AT 0xFE0u     // the package digest (the container's self-seal)
#define SIGNATURE_AT 0x1000u         // the header wrap
#define SC_ENTRY_COUNT 6u            // the leading system entries the header counts at 0x14
#define ENTRY_ROW 32u                // one entry-table row
#define GENERAL_DIGEST_SET 0x10DEu   // the set_digests bits a debug package sets
#define GENERAL_LEN (0x20u + 14u * 32u)
#define ENTRY_ALIGN 16u              // every payload starts on this boundary
#define BLOCK 0x10000ull             // crate::BLOCK
#define LICENSED_DRM_TYPE 0x10u      // the DRM type of a package that carries a licence
#define FLAG_PROTECTED 0x80000000u
#define FLAG_EXTRA 0x08000000u
#define MAX_ENTRIES 32

// cnt.rs ids.
enum {
    DIGESTS = 0x0001,
    ENTRY_KEYS = 0x0010,
    IMAGE_KEY = 0x0020,
    GENERAL_DIGESTS = 0x0080,
    METAS = 0x0100,
    ENTRY_NAMES = 0x0200,
    IMAGE_DIGESTS = 0x040A,
    PLAYGO_CHUNK = 0x1001,
    ICON0_PNG = 0x1200,
    ICON0_DDS = 0x1280,
    PARAM_JSON = 0x2000,
    PLAYGO_HASH_TABLE = 0x2010,
    PLAYGO_FICM = 0x2011,
    PLAYGO_SCENARIO_JSON = 0x3000,
};

// cnt.rs SYSTEM_DIGEST_IDS: the presentation entries the system general digest covers, in this order.
static const uint32_t SYSTEM_DIGEST_IDS[8] = {0x100D, 0x1200, 0x1220, 0x1240, 0x1280, 0x12A0, 0x12C0, 0x2060};

// cnt_write.rs ENTRIES: (id, flags1, name) in entry-table order; every CNT has them.
static const struct {
    uint32_t id, flags1;
    const char *name;
} ENTRIES[13] = {
    {DIGESTS, 0x40000000u, ""},
    {ENTRY_KEYS, 0x60000000u, ""},
    {IMAGE_KEY, 0x60000000u, ""},
    {GENERAL_DIGESTS, 0x60000000u, ""},
    {METAS, 0x60000000u, ""},
    {ENTRY_NAMES, 0x40000000u, ""},
    {IMAGE_DIGESTS, 0x08000000u, ""},
    {PLAYGO_CHUNK, 0x08000000u, "playgo-chunk.dat"},
    {ICON0_PNG, 0x08000000u, "icon0.png"},
    {ICON0_DDS, 0x08000000u, "icon0.dds"},
    {PARAM_JSON, 0x00000000u, "param.json"},
    {PLAYGO_HASH_TABLE, 0x08000000u, "playgo-hash-table.dat"},
    {PLAYGO_FICM, 0x08000000u, "playgo-ficm.dat"},
};

// The game files the CNT carries, by path: the icons of ENTRIES and CONTAINER_ONLY, PRESENTATION
// (the ids and names a Publishing Tools package uses), PROTECTED (key 3, as Sony's and
// LibProsperoPkg's packages), license_extras' layout (0x0400 key 3, 0x0401 key 4, named) with the
// game's own licence (D10), and param.json, which the writer is given apart. key -1: in the clear.
static const struct {
    const char *path;
    uint32_t id;
    const char *name;
    int key, role;
} CARRIED[] = {
    {"sce_sys/icon0.png", ICON0_PNG, "icon0.png", -1, MP_PKG_CNT_ONLY},
    {"sce_sys/icon0.dds", ICON0_DDS, "icon0.dds", -1, MP_PKG_CNT_ONLY},
    {"sce_sys/save_data.png", 0x100D, "save_data.png", -1, MP_PKG_CNT_ONLY},
    {"sce_sys/pic0.png", 0x1220, "pic0.png", -1, MP_PKG_CNT_ONLY},
    {"sce_sys/snd0.at9", 0x1240, "snd0.at9", -1, MP_PKG_CNT_ONLY},
    {"sce_sys/pic0.dds", 0x12A0, "pic0.dds", -1, MP_PKG_CNT_ONLY},
    {"sce_sys/pic1.dds", 0x12C0, "pic1.dds", -1, MP_PKG_CNT_ONLY},
    {"sce_sys/trophy2/trophy00.ucp", 0x1480, "trophy2/trophy00.ucp", -1, MP_PKG_BOTH},
    {"sce_sys/uds/uds00.ucp", 0x14A0, "uds/uds00.ucp", -1, MP_PKG_BOTH},
    {"sce_sys/pic2.dds", 0x2060, "pic2.dds", -1, MP_PKG_CNT_ONLY},
    {"sce_sys/nptitle.dat", 0x0402, "nptitle.dat", 3, MP_PKG_BOTH},
    {"sce_sys/uds/npbind.dat", 0x2020, "uds/npbind.dat", 3, MP_PKG_BOTH},
    {"sce_sys/trophy2/npbind.dat", 0x2021, "trophy2/npbind.dat", 3, MP_PKG_BOTH},
    {"sce_sys/license.dat", 0x0400, "license.dat", 3, MP_PKG_PROTECTED},
    {"sce_sys/license.info", 0x0401, "license.info", 4, MP_PKG_PROTECTED},
    {"sce_sys/param.json", PARAM_JSON, "param.json", -1, MP_PKG_BOTH},
};
#define NCARRIED (sizeof CARRIED / sizeof CARRIED[0])

static int carried(const char *path) {
    if (!path) return -1;
    for (size_t i = 0; i < NCARRIED; i++)
        if (!strcmp(CARRIED[i].path, path)) return (int)i;
    return -1;
}

int mp_pkg_cnt_role(const char *path) {
    int k = carried(path);
    return k < 0 ? MP_PKG_IMAGE : CARRIED[k].role;
}

// source.rs parse_param_json: the bytes as JSON, byte-order marks in front skipped; NULL if not JSON.
static mp_json *parse_json(const uint8_t *p, size_t n) {
    if (!p) return NULL;
    while (n >= 3 && p[0] == 0xEF && p[1] == 0xBB && p[2] == 0xBF) {
        p += 3;
        n -= 3;
    }
    return mp_json_parse((const char *)p, n, NULL);
}

void mp_pkg_content_class(const uint8_t *param_json, size_t len, int has_eboot, uint32_t *content_type,
                          uint32_t *content_flags) {
    mp_json *j = parse_json(param_json, len);
    uint32_t type, flags;
    if (!has_eboot && j && !mp_json_get(j, "applicationCategoryType") && !mp_json_get(j, "applicationDrmType")) {
        type = 0x21;
        flags = 0x0A020000u;
    } else {
        uint64_t category = 0;
        if (mp_json_u64(mp_json_get(j, "applicationCategoryType"), &category) != 0) category = 0;
        type = category == 0 ? 0x20 : 0x26;
        flags = category == 0 ? 0x02020000u : 0x06020000u;
    }
    mp_json_free(j);
    if (content_type) *content_type = type;
    if (content_flags) *content_flags = flags;
}

// ---- the writer ----------------------------------------------------------------------------------

typedef struct {
    uint32_t id, flags1, flags2, name_off, at;
    const char *name;
    const uint8_t *data;   // the payload (NULL: zeros, filled in place later)
    uint64_t len;
    int key;               // -1: in the clear
} ent;

static void put32(uint8_t *p, uint32_t v) {
    p[0] = (uint8_t)(v >> 24);
    p[1] = (uint8_t)(v >> 16);
    p[2] = (uint8_t)(v >> 8);
    p[3] = (uint8_t)v;
}

static void put64(uint8_t *p, uint64_t v) {
    put32(p, (uint32_t)(v >> 32));
    put32(p + 4, (uint32_t)v);
}

static uint64_t up(uint64_t v, uint64_t a) { return (v + a - 1) / a * a; }

// body_rank: every body starts with the key and table entries, then param.json, then the entries in
// the 0x2000 range ahead of the image digests (and the others), the PlayGo chunk table and the
// 0x1000-range presentation entries after them, the two PlayGo tables last. Measured on a Publishing
// Tools package with 26 entries.
static uint64_t body_rank(uint32_t id) {
    uint64_t rank;
    switch (id) {
    case ENTRY_KEYS: return 0;
    case IMAGE_KEY: return (uint64_t)1 << 32;
    case GENERAL_DIGESTS: return (uint64_t)2 << 32;
    case METAS: return (uint64_t)3 << 32;
    case DIGESTS: return (uint64_t)4 << 32;
    case ENTRY_NAMES: return (uint64_t)5 << 32;
    case PARAM_JSON: return (uint64_t)6 << 32;
    case IMAGE_DIGESTS: return (uint64_t)8 << 32;
    case PLAYGO_CHUNK: return (uint64_t)9 << 32;
    case PLAYGO_HASH_TABLE:
    case PLAYGO_FICM: rank = 11; break;
    default: rank = id >= 0x1000 && id <= 0x1FFF ? 10 : 7; break;
    }
    return rank << 32 | id;
}

static int find(const ent *en, size_t n, uint32_t id) {
    for (size_t i = 0; i < n; i++)
        if (en[i].id == id) return (int)i;
    return -1;
}

static int refuse(mp_err *e, const char *what) {
    mp_err_set(e, "%s", what);
    return -1;
}

void mp_pkg_cnt_facts_free(mp_pkg_cnt_facts *f) {
    if (!f) return;
    free((void *)f->entries);
    f->entries = NULL;
    f->nentries = 0;
}

int mp_pkg_cnt_write(const mp_pkg_cnt_in *in, uint8_t **cnt, size_t *len, mp_pkg_cnt_facts *facts, mp_err *e) {
    if (cnt) *cnt = NULL;
    if (len) *len = 0;
    if (facts) memset(facts, 0, sizeof *facts);
    if (!in || !cnt || !len) return refuse(e, "CNT: nothing to write");
    const char *cid = in->content_id;
    if (!cid || strlen(cid) != 36) return refuse(e, "CNT: the content ID must be 36 characters");
    for (int i = 0; i < 36; i++)
        if ((unsigned char)cid[i] < 0x21 || (unsigned char)cid[i] > 0x7E)
            return refuse(e, "CNT: the content ID must be printable ASCII, without spaces");
    const char *pc = in->passcode && in->passcode[0] ? in->passcode : MP_PKG_DEFAULT_PASSCODE;
    if (!mp_fpkg_passcode_ok(pc))
        return refuse(e, "CNT: the passcode must be 32 characters (letters, digits or signs, no spaces)");
    const mp_pkg_playgo *pg = in->playgo;
    if (!in->param_json || !pg || !pg->chunk_dat || !pg->hash_table || !pg->ficm ||
        (pg->scenario_len && !pg->scenario) || !in->fih || (in->nimagedigs && !in->imagedigs) ||
        (in->nmembers && !in->members))
        return refuse(e, "CNT: an input is missing");

    // The entry list (entry_list): the fixed set plus the members the CNT carries and the scenario,
    // in id order.
    ent en[MAX_ENTRIES];
    size_t count = 0;
    memset(en, 0, sizeof en);
    for (size_t i = 0; i < 13; i++) {
        en[count].id = ENTRIES[i].id;
        en[count].flags1 = ENTRIES[i].flags1;
        en[count].name = ENTRIES[i].name;
        en[count].key = -1;
        count++;
    }
    int given[NCARRIED];
    memset(given, 0, sizeof given);
    for (size_t i = 0; i < in->nmembers; i++) {
        const mp_pkg_member *m = &in->members[i];
        if (!m->path) return refuse(e, "CNT: a member has no path");
        int k = carried(m->path);
        if (k < 0) {
            mp_err_set(e, "CNT: %s is not a file the CNT carries", m->path);
            return -1;
        }
        if (CARRIED[k].id == PARAM_JSON) return refuse(e, "CNT: sce_sys/param.json is given apart from the members");
        if (given[k]++) {
            mp_err_set(e, "CNT: %s given twice", m->path);
            return -1;
        }
        if (m->len && !m->data) {
            mp_err_set(e, "CNT: %s has no bytes", m->path);
            return -1;
        }
        int fixed = find(en, count, CARRIED[k].id);
        if (fixed >= 0) {   // an icon: a fixed entry
            en[fixed].data = m->data;
            en[fixed].len = m->len;
            continue;
        }
        // presentation_extras and protected_extras skip an empty file, which stays in the image; one
        // only in the CNT keeps its entry, as the icons do
        if (!m->len && CARRIED[k].role == MP_PKG_BOTH) continue;
        ent *x = &en[count++];
        x->id = CARRIED[k].id;
        x->key = CARRIED[k].key;
        x->flags1 = x->key >= 0 ? FLAG_PROTECTED : FLAG_EXTRA;
        x->flags2 = x->key >= 0 ? (uint32_t)x->key << 12 : 0;
        x->name = CARRIED[k].name;
        x->data = m->data;
        x->len = m->len;
    }
    if (pg->scenario_len) {   // playgo_scenario_extra
        ent *x = &en[count++];
        x->id = PLAYGO_SCENARIO_JSON;
        x->flags1 = FLAG_EXTRA;
        x->name = "playgo-scenario.json";
        x->data = pg->scenario;
        x->len = pg->scenario_len;
        x->key = -1;
    }
    for (size_t i = 1; i < count; i++)
        for (size_t j = i; j > 0 && en[j - 1].id > en[j].id; j--) {
            ent t = en[j];
            en[j] = en[j - 1];
            en[j - 1] = t;
        }

    // The generated payloads; the tables and the general digests are zeros until their inputs exist.
    uint8_t keys[MP_PKG_KEYS_LEN], image_key[MP_PKG_IMAGE_KEY_LEN], ekpfs[32];
    mp_pkg_keys_entry(cid, pc, keys);
    mp_pkg_pfs_key(cid, pc, 1, ekpfs);
    mp_pkg_image_key(ekpfs, image_key);
    // the names table: the empty name, then each named entry's name in entry order
    size_t names_len = 1;
    for (size_t i = 0; i < count; i++)
        if (en[i].name[0]) names_len += strlen(en[i].name) + 1;
    uint8_t *names = calloc(names_len, 1);
    uint8_t *imagedigs = malloc(in->nimagedigs ? in->nimagedigs * 32 : 1);
    if (!names || !imagedigs) {
        free(names);
        free(imagedigs);
        return refuse(e, "out of memory");
    }
    size_t at = 1;
    for (size_t i = 0; i < count; i++) {
        if (!en[i].name[0]) continue;
        size_t n = strlen(en[i].name);
        en[i].name_off = (uint32_t)at;
        memcpy(names + at, en[i].name, n);
        at += n + 1;
    }
    for (size_t i = 0; i < in->nimagedigs; i++)
        for (int b = 0; b < 32; b++) imagedigs[32 * i + (size_t)b] = in->imagedigs[i][31 - b];
    const uint64_t table_len = (uint64_t)count * ENTRY_ROW;
    for (size_t i = 0; i < count; i++) {
        ent *x = &en[i];
        switch (x->id) {
        case DIGESTS: x->len = table_len; break;
        case ENTRY_KEYS: x->data = keys, x->len = sizeof keys; break;
        case IMAGE_KEY: x->data = image_key, x->len = sizeof image_key; break;
        case GENERAL_DIGESTS: x->len = GENERAL_LEN; break;
        case METAS: x->len = table_len; break;
        case ENTRY_NAMES: x->data = names, x->len = names_len; break;
        case PARAM_JSON: x->data = in->param_json, x->len = in->param_len; break;
        case IMAGE_DIGESTS: x->data = imagedigs, x->len = (uint64_t)in->nimagedigs * 32; break;
        case PLAYGO_CHUNK: x->data = pg->chunk_dat, x->len = pg->chunk_dat_len; break;
        case PLAYGO_HASH_TABLE: x->data = pg->hash_table, x->len = pg->hash_table_len; break;
        case PLAYGO_FICM: x->data = pg->ficm, x->len = pg->ficm_len; break;
        default: break;   // a member, the icons, the scenario: given above
        }
    }

    // The body, in Publishing Tools order: each payload on a 16-byte boundary, a protected one stored
    // padded to 16 (the table keeps its real size; the padding sits in the space the next entry's
    // alignment leaves), then zeros to a 64 KiB boundary, which the SI starts on.
    size_t order[MAX_ENTRIES];
    for (size_t i = 0; i < count; i++) order[i] = i;
    for (size_t i = 1; i < count; i++)
        for (size_t j = i; j > 0 && body_rank(en[order[j - 1]].id) > body_rank(en[order[j]].id); j--) {
            size_t t = order[j];
            order[j] = order[j - 1];
            order[j - 1] = t;
        }
    // Offsets, sizes and the container's length (0x7C) are 32-bit: past 4 GiB it cannot be written.
    uint64_t pos = BODY_AT;
    int too_big = 0;
    for (size_t i = 0; i < count && !too_big; i++) {
        ent *x = &en[order[i]];
        pos = up(pos, ENTRY_ALIGN);
        too_big = pos > UINT32_MAX || x->len > UINT32_MAX;
        x->at = (uint32_t)pos;
        pos += x->key >= 0 ? up(x->len, 16) : x->len;
    }
    const uint64_t body_end = pos, padded_end = up(body_end, BLOCK);
    too_big = too_big || padded_end > UINT32_MAX;
    uint8_t *c = too_big ? NULL : calloc((size_t)padded_end, 1);
    if (!c) {
        free(names);
        free(imagedigs);
        return refuse(e, too_big ? "CNT: the container would pass 4 GiB" : "out of memory");
    }
    for (size_t i = 0; i < count; i++)
        if (en[i].data && en[i].len) memcpy(c + en[i].at, en[i].data, (size_t)en[i].len);
    free(names);
    free(imagedigs);
    const int i_digests = find(en, count, DIGESTS), i_keys = find(en, count, ENTRY_KEYS),
              i_ikey = find(en, count, IMAGE_KEY), i_general = find(en, count, GENERAL_DIGESTS),
              i_metas = find(en, count, METAS), i_names = find(en, count, ENTRY_NAMES),
              i_idigs = find(en, count, IMAGE_DIGESTS);
    const uint32_t metas_at = en[i_metas].at;

    // The entry table (0x0100's payload), in entry order; then the protected entries are encrypted,
    // now that their rows (which the key covers) are final.
    for (size_t i = 0; i < count; i++) {
        uint8_t *r = c + metas_at + ENTRY_ROW * i;
        put32(r + 0x00, en[i].id);
        put32(r + 0x04, en[i].name_off);
        put32(r + 0x08, en[i].flags1);
        put32(r + 0x0C, en[i].flags2);
        put32(r + 0x10, en[i].at);
        put32(r + 0x14, (uint32_t)en[i].len);
    }
    for (size_t i = 0; i < count; i++) {
        if (en[i].key < 0 || !en[i].len) continue;
        uint8_t pre[64], iv_key[32];
        memcpy(pre, c + metas_at + ENTRY_ROW * i, ENTRY_ROW);
        mp_pkg_pfs_key(cid, pc, (uint32_t)en[i].key, pre + 32);
        mp_sha3_256(pre, sizeof pre, iv_key);
        mp_aes128 aes;
        mp_aes128_init(&aes, iv_key + 16);
        mp_cbc_encrypt(&aes, iv_key, c + en[i].at, (size_t)up(en[i].len, 16));
    }

    // Each entry's digest (the digest table's own slot stays zero; the general digests' is only
    // final once their payload exists). A protected entry's digest covers its stored ciphertext,
    // padding included, as LibProsperoPkg writes it in a package that launches.
    uint8_t *digests = c + en[i_digests].at;
    for (size_t i = 0; i < count; i++) {
        if (en[i].id == DIGESTS || en[i].id == GENERAL_DIGESTS) continue;
        uint64_t n = en[i].key >= 0 ? up(en[i].len, 16) : en[i].len;
        mp_sha3_256(c + en[i].at, (size_t)n, digests + 32 * i);
    }

    // The header's first 0x80 bytes and the descriptor: the general digests hash them, so they come
    // first, with the game digest and the FIH's digest that sit inside the header digest's input.
    put32(c + 0x00, 0x7F434E54u);
    put32(c + 0x04, 0x20001);
    put32(c + 0x08, 0x80000000u);
    put32(c + 0x0C, 0xC);
    put32(c + 0x10, (uint32_t)count);
    c[0x14] = 0, c[0x15] = SC_ENTRY_COUNT;
    c[0x16] = (uint8_t)(count >> 8), c[0x17] = (uint8_t)count;
    put32(c + 0x18, metas_at);
    const uint32_t names_at = en[i_names].at, rollup_size = names_at - BODY_AT;
    put32(c + 0x1C, rollup_size);
    put64(c + 0x20, BODY_AT);
    // measured from the padded region's end, not the content's (webbrowser.pkg: 0x4E000 in 0x50000)
    put64(c + 0x28, padded_end - BODY_AT);
    put64(c + 0x30, en[i_idigs].at);
    memcpy(c + 0x40, cid, 36);
    put32(c + 0x70, LICENSED_DRM_TYPE);
    uint32_t content_type, content_flags;
    mp_pkg_content_class(in->param_json, in->param_len, 1, &content_type, &content_flags);
    put32(c + 0x74, content_type);
    put32(c + 0x78, content_flags);
    put32(c + 0x400, 1);
    put32(c + 0x404, 1);
    put32(c + 0x408, 0xA0000000u);
    c[0x40E] = 0x03, c[0x40F] = 0x0C;
    put64(c + 0x410, 0x10000);
    put64(c + 0x418, in->outer_size);
    // the mount image ends where the SI begins: recorded at both 0x428 and 0x430 in every sample
    const uint64_t si_offset = in->cnt_offset + padded_end;
    put64(c + 0x428, si_offset);
    put64(c + 0x430, si_offset);
    put32(c + 0x438, 0x10000);
    memcpy(c + 0x440, in->game_digest, 32);
    uint8_t fih_digest[32];
    mp_sha3_256(in->fih, (size_t)BLOCK, fih_digest);
    memcpy(c + 0x460, fih_digest, 32);

    // The general digests (general_digests): 0xD256, type 0x0102, the set mask, fourteen slots.
    uint8_t *g = c + en[i_general].at;
    g[0] = 0xD2, g[1] = 0x56, g[2] = 0x01, g[3] = 0x02;
    put32(g + 0x1C, GENERAL_DIGEST_SET);
    {
        uint8_t pre[0x38 + 64] = {0};
        memcpy(pre, c + 0x40, 0x38);
        memcpy(pre + 0x38, in->game_digest, 32);
        mp_sha3_256(pre, sizeof pre, g + 0x20);   // 0 content
        memcpy(g + 0x20 + 1 * 32, in->game_digest, 32);   // 1 game
        uint8_t head[0xC0];
        memcpy(head, c, 0x40);
        memcpy(head + 0x40, c + 0x400, 0x80);
        mp_sha3_256(head, sizeof head, g + 0x20 + 2 * 32);   // 2 header
        mp_sha3 s;
        mp_sha3_init(&s);
        int any = 0;
        for (int k = 0; k < 8; k++) {
            int i = find(en, count, SYSTEM_DIGEST_IDS[k]);
            if (i < 0) continue;
            mp_sha3_update(&s, digests + 32 * i, 32);
            any = 1;
        }
        if (any) mp_sha3_final(&s, g + 0x20 + 3 * 32);   // 3 system
        int ip = find(en, count, PARAM_JSON);
        memcpy(g + 0x20 + 5 * 32, digests + 32 * ip, 32);   // 5 param
        uint8_t three[96];
        memcpy(three, digests + 32 * find(en, count, PLAYGO_CHUNK), 32);
        memcpy(three + 32, digests + 32 * find(en, count, PLAYGO_HASH_TABLE), 32);
        memcpy(three + 64, digests + 32 * find(en, count, PLAYGO_FICM), 32);
        mp_sha3_256(three, sizeof three, g + 0x20 + 6 * 32);   // 6 playgo
        memcpy(g + 0x20 + 11 * 32, in->game_digest, 32);       // 11 target game
    }
    mp_sha3_256(g, GENERAL_LEN, digests + 32 * i_general);

    // The named entries, in offset order, for the install manifest (the set the samples show).
    mp_pkg_cnt_named *named = NULL;
    size_t nnamed = 0;
    if (facts) {
        named = malloc(count * sizeof *named);
        if (!named) {
            free(c);
            return refuse(e, "out of memory");
        }
        for (size_t i = 0; i < count; i++) {
            if (!en[i].name[0]) continue;
            mp_pkg_cnt_named v = {en[i].at, (uint32_t)en[i].len, en[i].name};
            size_t j = nnamed++;
            for (; j > 0 && named[j - 1].offset > v.offset; j--) named[j] = named[j - 1];
            named[j] = v;
        }
    }

    // The rest of the header, now that the body is final.
    put32(c + 0x7C, (uint32_t)padded_end);   // the container's own size (webbrowser.pkg: 327680)
    put32(c + 0x80, 0x20240508u);
    put32(c + 0x84, 0x090FBFC1u);
    memcpy(c + 0x200, cid, 36);
    memcpy(c + 0x4A0, MP_PKG_MARKER, 16);   // the seed slot: the plaintext build's marker
    put64(c + 0x4B0, in->cnt_offset);
    put64(c + 0x4B8, padded_end);
    put32(c + 0x510, en[i_ikey].at);
    put32(c + 0x514, (uint32_t)en[i_ikey].len);
    put32(c + 0x518, en[i_idigs].at);
    put32(c + 0x51C, (uint32_t)en[i_idigs].len);
    mp_sha3_256(c + en[i_ikey].at, (size_t)en[i_ikey].len, c + 0x520);
    mp_sha3_256(c + en[i_idigs].at, (size_t)en[i_idigs].len, c + 0x540);

    // The digests over regions: the rollup of the body up to the names; the key, image-key and
    // general-digest entries and the first SC_ENTRY_COUNT rows of the table; the digest table; the
    // padded body; the package digest; the header wrap.
    mp_sha3_256(c + BODY_AT, rollup_size, c + 0x100);
    {
        mp_sha3 s;
        mp_sha3_init(&s);
        mp_sha3_update(&s, c + en[i_keys].at, (size_t)en[i_keys].len);
        mp_sha3_update(&s, c + en[i_ikey].at, (size_t)en[i_ikey].len);
        mp_sha3_update(&s, c + en[i_general].at, (size_t)en[i_general].len);
        mp_sha3_update(&s, c + metas_at, SC_ENTRY_COUNT * ENTRY_ROW);
        mp_sha3_final(&s, c + 0x120);
    }
    mp_sha3_256(digests, (size_t)table_len, c + 0x140);
    mp_sha3_256(c + BODY_AT, (size_t)(padded_end - BODY_AT), c + 0x160);
    mp_sha3_256(c, PACKAGE_DIGEST_AT, c + PACKAGE_DIGEST_AT);
    uint8_t head_digest[32];
    mp_sha3_256(c, SIGNATURE_AT, head_digest);
    mp_pkg_header_wrap(head_digest, c + SIGNATURE_AT);

    if (facts) {
        const uint8_t *slots = g + 0x20;
        facts->container_size = padded_end;
        facts->mandatory_size = en[i_idigs].at;
        facts->body_offset = BODY_AT;
        facts->body_size = padded_end - BODY_AT;
        memcpy(facts->body_digest, c + 0x160, 32);
        memcpy(facts->package_digest, c + PACKAGE_DIGEST_AT, 32);
        memcpy(facts->fih_digest, fih_digest, 32);
        memcpy(facts->content_digest, slots, 32);
        memcpy(facts->header_digest, slots + 2 * 32, 32);
        memcpy(facts->system_digest, slots + 3 * 32, 32);
        memcpy(facts->param_digest, slots + 5 * 32, 32);
        facts->entries = named;
        facts->nentries = nnamed;
    }
    *cnt = c;
    *len = (size_t)padded_end;
    return 0;
}
