// SPDX-License-Identifier: GPL-3.0-or-later
// The CNT of a PS5 package (mp_pkg_cnt.c) and its key material (mp_pkg_keys.c): the public moduli by
// their SHA-256 pins; RSA-3072 against upstream's reference vectors; the keys entry's layout; a CNT
// behind a plaintext outer PFS with a three-block layout map and an FIH, opened by the engine's own
// reader (every entry back, protected ones decrypted, the names, pfs_image.dat sized by its inode) and
// checked with upstream's own self-checks of a CNT (cnt.rs: the package digest, the rollups, the body
// digest, the descriptors, every entry digest, the general digests, the image digests); the body order
// and flags of upstream's Publishing Tools layout; where each game file goes; the content class; the
// refusals.
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/cnt_write.rs, cnt.rs and rsa.rs at 0341b87.
// rsa_vectors is rsa.rs's pkcs1_encrypt_matches_reference_vectors and block_has_the_pkcs1_shape, byte
// for byte; cnt_order is cnt_write.rs's extras_take_the_publishing_tools_layout; cnt_reader_agrees
// carries its container_passes_its_own_checks and
// signature_is_a_public_key_encryption_of_the_header_digest; cnt_content_class its
// the_content_class_follows_the_param_json, with this project's test content ID and title.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_crypto.h"
#include "mp_fpkg.h"
#include "mp_hash.h"
#include "mp_pkg_cnt.h"
#include "mp_pkg_keys.h"
#include "mp_pkg_outer.h"
#include "mp_pkg_playgo.h"
#include "mp_platform.h"
#include "mp_test.h"

#define BLK 0x10000ull
#define CID "UP0000-PPSA01234_00-COPPERVALE000000"
#define TMP MP_TEST_TMP "/pkg_cnt"
#define PROTECTED_FLAG 0x80000000u

static const char PARAM[] = "{\"contentId\":\"" CID "\",\"titleId\":\"PPSA01234\",\"applicationCategoryType\":0,"
                            "\"applicationDrmType\":\"standard\",\"localizedParameters\":{\"defaultLanguage\":"
                            "\"en-US\",\"en-US\":{\"titleName\":\"Copper Vale\"}}}";

static uint32_t be32(const uint8_t *p) {
    return (uint32_t)p[0] << 24 | (uint32_t)p[1] << 16 | (uint32_t)p[2] << 8 | (uint32_t)p[3];
}
static uint64_t be64(const uint8_t *p) { return (uint64_t)be32(p) << 32 | be32(p + 4); }

static void sha3(const void *p, size_t n, uint8_t out[32]) { mp_sha3_256(p, n, out); }

static void sha256(const void *p, size_t n, uint8_t out[32]) {
    mp_sha256 s;
    mp_sha256_init(&s);
    mp_sha256_update(&s, p, n);
    mp_sha256_final(&s, out);
}

static void unhex(const char *h, uint8_t *out) {
    for (size_t i = 0; h[2 * i]; i++) {
        unsigned v;
        sscanf(h + 2 * i, "%2x", &v);
        out[i] = (uint8_t)v;
    }
}

static int zero(const uint8_t *p, size_t n) {
    for (size_t i = 0; i < n; i++)
        if (p[i]) return 0;
    return 1;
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

// a < b, both 384 big-endian bytes.
static int below(const uint8_t *a, const uint8_t *b) {
    for (int i = 0; i < 384; i++)
        if (a[i] != b[i]) return a[i] < b[i];
    return 0;
}

// ---- the CNT, as cnt.rs reads it -----------------------------------------------------------------

typedef struct {
    uint32_t id, name_off, flags1, flags2, off, size;
} row;

// The entry table (at most max rows); 0 if it is out of range.
static size_t rows_of(const uint8_t *c, size_t n, row *out, size_t max) {
    if (n < 0x1000) return 0;
    uint32_t count = be32(c + 0x10), table = be32(c + 0x18);
    if (count > max || (uint64_t)table + 32ull * count > n) return 0;
    for (uint32_t i = 0; i < count; i++) {
        const uint8_t *r = c + table + 32 * i;
        row v = {be32(r), be32(r + 4), be32(r + 8), be32(r + 12), be32(r + 16), be32(r + 20)};
        if ((uint64_t)v.off + v.size > n || !zero(r + 24, 8)) return 0;
        out[i] = v;
    }
    return count;
}

static const row *find(const row *r, size_t n, uint32_t id) {
    for (size_t i = 0; i < n; i++)
        if (r[i].id == id) return &r[i];
    return NULL;
}

// The name of a row, from the names table (0x0200); "" for none.
static const char *name_of(const uint8_t *c, const row *r, size_t n, const row *e) {
    const row *names = find(r, n, 0x0200);
    if (!names || e->name_off == 0 || e->name_off >= names->size) return "";
    const char *s = (const char *)c + names->off + e->name_off;
    return memchr(s, 0, names->size - e->name_off) ? s : "";
}

// Every check cnt.rs makes of a CNT, plus the key wraps and the header fields cnt_write.rs writes.
static void check_cnt(const uint8_t *c, size_t n, const uint8_t game[32], const uint8_t *fih,
                      const uint8_t (*imagedigs)[32], size_t nimg, uint64_t outer_size, uint64_t cnt_offset,
                      const char *passcode) {
    row r[64];
    size_t count = rows_of(c, n, r, 64);
    MP_CHECK(count > 0);
    if (!count) return;
    uint8_t d[32], w[384];
    MP_CHECK(memcmp(c, "\x7F" "CNT", 4) == 0);
    MP_CHECK(n % BLK == 0);
    // the header cnt_write.rs writes
    MP_CHECK_EQ_U64(be32(c + 0x04), 0x20001);
    MP_CHECK_EQ_U64(be32(c + 0x08), 0x80000000u);
    MP_CHECK_EQ_U64(be32(c + 0x0C), 0xC);
    MP_CHECK_EQ_U64(be32(c + 0x10), count);
    MP_CHECK_EQ_U64((uint32_t)c[0x14] << 8 | c[0x15], 6);
    MP_CHECK_EQ_U64((uint32_t)c[0x16] << 8 | c[0x17], count);
    MP_CHECK_EQ_U64(be32(c + 0x18), find(r, count, 0x0100) ? find(r, count, 0x0100)->off : 0);
    MP_CHECK_EQ_U64(be32(c + 0x1C), find(r, count, 0x0200) ? find(r, count, 0x0200)->off - 0x2000 : 0);
    MP_CHECK_EQ_U64(be64(c + 0x20), 0x2000);
    MP_CHECK_EQ_U64(be64(c + 0x28), n - 0x2000);
    MP_CHECK_EQ_U64(be64(c + 0x30), find(r, count, 0x040A) ? find(r, count, 0x040A)->off : 0);
    MP_CHECK(memcmp(c + 0x40, CID, 36) == 0);
    MP_CHECK_EQ_U64(be32(c + 0x70), 0x10);
    MP_CHECK_EQ_U64(be32(c + 0x7C), n);
    MP_CHECK_EQ_U64(be32(c + 0x80), 0x20240508u);
    MP_CHECK_EQ_U64(be32(c + 0x84), 0x090FBFC1u);
    MP_CHECK(memcmp(c + 0x200, CID, 36) == 0);
    MP_CHECK_EQ_U64(be32(c + 0x400), 1);
    MP_CHECK_EQ_U64(be32(c + 0x404), 1);
    MP_CHECK_EQ_U64(be32(c + 0x408), 0xA0000000u);
    MP_CHECK_EQ_U64((uint32_t)c[0x40E] << 8 | c[0x40F], 0x030C);
    MP_CHECK_EQ_U64(be64(c + 0x410), 0x10000);
    MP_CHECK_EQ_U64(be64(c + 0x418), outer_size);
    MP_CHECK_EQ_U64(be64(c + 0x428), cnt_offset + n);
    MP_CHECK_EQ_U64(be64(c + 0x430), cnt_offset + n);
    MP_CHECK_EQ_U64(be32(c + 0x438), 0x10000);
    MP_CHECK(memcmp(c + 0x440, game, 32) == 0);
    MP_CHECK(memcmp(c + 0x4A0, MP_PKG_MARKER, 16) == 0);
    MP_CHECK_EQ_U64(be64(c + 0x4B0), cnt_offset);
    MP_CHECK_EQ_U64(be64(c + 0x4B8), n);
    // the entry table: id order, payloads on 16-byte boundaries in the body
    for (size_t i = 0; i < count; i++) {
        if (i) MP_CHECK(r[i - 1].id < r[i].id);
        MP_CHECK(r[i].off % 16 == 0 && r[i].off >= 0x2000);
    }
    // package_digest_ok
    sha3(c, 0xFE0, d);
    MP_CHECK(memcmp(c + 0xFE0, d, 32) == 0);
    // the header wrap: the metadata modulus over SHA3(CNT[0..0x1000))
    sha3(c, 0x1000, d);
    mp_pkg_header_wrap(d, w);
    MP_CHECK(memcmp(c + 0x1000, w, 384) == 0);
    MP_CHECK(!zero(c + 0x1000, 384));
    MP_CHECK(zero(c + 0x1180, 0x2000 - 0x1180));
    // header_rollup_ok
    {
        uint64_t off = be64(c + 0x20), size = be32(c + 0x1C);
        MP_CHECK(off + size <= n);
        if (off + size <= n) {
            sha3(c + off, (size_t)size, d);
            MP_CHECK(memcmp(c + 0x100, d, 32) == 0);
        }
    }
    // sc_entries2_ok
    {
        const row *k = find(r, count, 0x0010), *ik = find(r, count, 0x0020), *g = find(r, count, 0x0080),
                  *m = find(r, count, 0x0100);
        MP_CHECK(k && ik && g && m);
        if (k && ik && g && m) {
            mp_sha3 s;
            mp_sha3_init(&s);
            mp_sha3_update(&s, c + k->off, k->size);
            mp_sha3_update(&s, c + ik->off, ik->size);
            mp_sha3_update(&s, c + g->off, g->size);
            mp_sha3_update(&s, c + m->off, 6 * 32);
            mp_sha3_final(&s, d);
            MP_CHECK(memcmp(c + 0x120, d, 32) == 0);
            // the wraps (mp_pkg_keys.h)
            uint8_t keys[MP_PKG_KEYS_LEN], ekpfs[32], image[MP_PKG_IMAGE_KEY_LEN];
            mp_pkg_keys_entry(CID, passcode, keys);
            mp_pkg_pfs_key(CID, passcode, 1, ekpfs);
            mp_pkg_image_key(ekpfs, image);
            MP_CHECK_EQ_U64(k->size, MP_PKG_KEYS_LEN);
            MP_CHECK_EQ_U64(ik->size, MP_PKG_IMAGE_KEY_LEN);
            MP_CHECK(k->size == MP_PKG_KEYS_LEN && memcmp(c + k->off, keys, MP_PKG_KEYS_LEN) == 0);
            MP_CHECK(ik->size == MP_PKG_IMAGE_KEY_LEN && memcmp(c + ik->off, image, MP_PKG_IMAGE_KEY_LEN) == 0);
            // 0x0100 is the entry table itself, its first six rows the six system entries
            MP_CHECK_EQ_U64(m->size, 32 * count);
            static const uint32_t SC[6] = {0x0001, 0x0010, 0x0020, 0x0080, 0x0100, 0x0200};
            for (int i = 0; i < 6; i++) MP_CHECK_EQ_U64(r[i].id, SC[i]);
        }
    }
    // body_digest_ok
    sha3(c + 0x2000, n - 0x2000, d);
    MP_CHECK(memcmp(c + 0x160, d, 32) == 0);
    // fih_digest_ok
    sha3(fih, BLK, d);
    MP_CHECK(memcmp(c + 0x460, d, 32) == 0);
    // descriptor_ok, and the image key's and the image digests' own digests (entry_digest_at)
    {
        const row *ik = find(r, count, 0x0020), *id = find(r, count, 0x040A);
        MP_CHECK(ik && id);
        if (ik && id) {
            MP_CHECK(be32(c + 0x510) == ik->off && be32(c + 0x514) == ik->size);
            MP_CHECK(be32(c + 0x518) == id->off && be32(c + 0x51C) == id->size);
            sha3(c + ik->off, ik->size, d);
            MP_CHECK(memcmp(c + 0x520, d, 32) == 0);
            sha3(c + id->off, id->size, d);
            MP_CHECK(memcmp(c + 0x540, d, 32) == 0);
            // image_digests: back in natural order
            MP_CHECK_EQ_U64(id->size, 32 * nimg);
            for (size_t i = 0; i < nimg && id->size == 32 * nimg; i++)
                for (int b = 0; b < 32; b++)
                    if (c[id->off + 32 * i + (size_t)b] != imagedigs[i][31 - b]) {
                        MP_FAIL_("image digest %zu byte %d is not reversed", i, b);
                        i = nimg;
                        break;
                    }
        }
    }
    // digest_table_digest_ok and entry_digests
    const row *dt = find(r, count, 0x0001);
    MP_CHECK(dt && dt->size == 32 * count);
    if (dt && dt->size == 32 * count) {
        sha3(c + dt->off, dt->size, d);
        MP_CHECK(memcmp(c + 0x140, d, 32) == 0);
        for (size_t i = 0; i < count; i++) {
            const uint8_t *slot = c + dt->off + 32 * i;
            if (r[i].id == 0x0001) {
                MP_CHECK(zero(slot, 32));
                continue;
            }
            // a protected entry is digested as stored: its ciphertext, padded to 16
            size_t len = r[i].flags1 & PROTECTED_FLAG ? (r[i].size + 15u) / 16u * 16u : r[i].size;
            sha3(c + r[i].off, len, d);
            if (memcmp(slot, d, 32) != 0) MP_FAIL_("entry 0x%04x: its digest does not match", (unsigned)r[i].id);
        }
    }
    // general_digests
    const row *g = find(r, count, 0x0080);
    MP_CHECK(g && g->size == 0x20 + 14 * 32);
    if (g && g->size == 0x20 + 14 * 32) {
        const uint8_t *gd = c + g->off;
        MP_CHECK(gd[0] == 0xD2 && gd[1] == 0x56 && gd[2] == 0x01 && gd[3] == 0x02);
        MP_CHECK_EQ_U64(be32(gd + 0x1C), 0x10DE);
        uint8_t pre[0x38 + 64] = {0};
        memcpy(pre, c + 0x40, 0x38);
        memcpy(pre + 0x38, game, 32);
        sha3(pre, sizeof pre, d);
        MP_CHECK(memcmp(gd + 0x20, d, 32) == 0);   // content
        MP_CHECK(memcmp(gd + 0x40, game, 32) == 0);   // game
        uint8_t head[0xC0];
        memcpy(head, c, 0x40);
        memcpy(head + 0x40, c + 0x400, 0x80);
        sha3(head, sizeof head, d);
        MP_CHECK(memcmp(gd + 0x60, d, 32) == 0);   // header
        static const uint32_t SYSTEM[8] = {0x100D, 0x1200, 0x1220, 0x1240, 0x1280, 0x12A0, 0x12C0, 0x2060};
        mp_sha3 s;
        mp_sha3_init(&s);
        int any = 0;
        for (int i = 0; i < 8; i++) {
            const row *e = find(r, count, SYSTEM[i]);
            if (!e) continue;
            sha3(c + e->off, e->size, d);
            mp_sha3_update(&s, d, 32);
            any = 1;
        }
        mp_sha3_final(&s, d);
        MP_CHECK(any && memcmp(gd + 0x80, d, 32) == 0);   // system
        const row *pj = find(r, count, 0x2000);
        MP_CHECK(pj);
        if (pj) {
            sha3(c + pj->off, pj->size, d);
            MP_CHECK(memcmp(gd + 0xC0, d, 32) == 0);   // param
        }
        const row *pc = find(r, count, 0x1001), *ph = find(r, count, 0x2010), *pf = find(r, count, 0x2011);
        MP_CHECK(pc && ph && pf);
        if (pc && ph && pf) {
            uint8_t three[96];
            sha3(c + pc->off, pc->size, three);
            sha3(c + ph->off, ph->size, three + 32);
            sha3(c + pf->off, pf->size, three + 64);
            sha3(three, sizeof three, d);
            MP_CHECK(memcmp(gd + 0xE0, d, 32) == 0);   // playgo
        }
        MP_CHECK(memcmp(gd + 0x20 + 11 * 32, game, 32) == 0);   // target
        MP_CHECK(zero(gd + 0x20 + 4 * 32, 32) && zero(gd + 0x20 + 7 * 32, 4 * 32) && zero(gd + 0x20 + 12 * 32, 64));
    }
}

// ---- the public moduli and RSA -------------------------------------------------------------------

MP_TEST(keys_moduli) {
    uint8_t d[32], want[32];
    mp_sha256 s;
    mp_sha256_init(&s);
    for (unsigned slot = 0; slot < 7; slot++) {
        const uint8_t *m = mp_pkg_passcode_modulus(slot);
        MP_CHECK(m != NULL);
        if (!m) return;
        MP_CHECK(m[0] != 0 && (m[383] & 1));
        mp_sha256_update(&s, m, 384);
    }
    mp_sha256_final(&s, d);
    unhex("81e8283d582f522d8da34565ecd6ab39a38b3d3c0cacef078df97d2b285ec24e", want);
    MP_CHECK(memcmp(d, want, 32) == 0);
    MP_CHECK(mp_pkg_passcode_modulus(7) == NULL);
    sha256(mp_pkg_mount_image_modulus(), 384, d);
    unhex("4510462812321cea26b4c0155e363955b16e31b89252b92510accad02eca5cd0", want);
    MP_CHECK(memcmp(d, want, 32) == 0);
    sha256(mp_pkg_metadata_modulus(), 384, d);
    unhex("4a585ee47fea88d6b121d5e8afc9829438a27ee325cebec56a2ff537129a37c5", want);
    MP_CHECK(memcmp(d, want, 32) == 0);
    MP_CHECK(memcmp(mp_pkg_metadata_modulus(), mp_pkg_passcode_modulus(3), 384) == 0);
    MP_CHECK(mp_pkg_metadata_modulus() != mp_pkg_passcode_modulus(3));   // its own copy, checked equal
}

MP_TEST(rsa_vectors) {
    // Upstream's vectors, computed with Python's pow(m, 65537, n) over the same modulus.
    static const char V1[] =
        "43c644ee5d4d2989aa602457e2a368486f1f90c659d7505b8d14dd9a81fdd4c2ff6a84691562e067960a1f00ec05d985b4e786cf6b80"
        "45021ce2624daba3cbb51f0d16279a6a7f942c2b4a75cfbf1975c44f1c615b3f32f643f2c38ba96ce5eaeba8aa4bd383bb0f5828e930"
        "c96ea0a7117d52df69256157b393f84f48a51c6b4613d603be6faa6da93abb17776d0df8cc845db02bf0c1343c6a29b292ed086b7bc1"
        "0076c1055b52df14adc52c647184db41e0117a52a330f56db832a7073a0089d64016a0d436bae711b4ef7ded932b1237238ce5fc742b"
        "f7cacccdcecc6472b6b2bd005ef20622db9b68ad56676c559afd3975f32272c24684f5b08774dcaef7a371033495f864755af0b6320d"
        "23c56fbc239c5198687beee22602b2a68c7e8ad25bced42eeeb486936dc7a8521f9e45284d96db7f04c51c498ba01095900bdbee9bb0"
        "7bf5b56e7e07cae48feb38cc9c2d5cd9319d5d38e0ce4837bb6ef781857a9e152ef32b4f1cc2e2654bb26ac14731fbbcfc8a1cd26964"
        "91e3100179a2";
    static const char V2[] =
        "2b32ea134a812ae8c5e0445dff3c594c900b755c73263032df80443aee91dee4178176a69c08eece658a4c2e61bbd4f95ff58268b4b4"
        "618cff7cb5c78d2545cdfbddea66687a137e54f5fd466d89fbb91dea1aaa7683540bb7f4e7a55454ea2746dfbbcf055c07897f018389"
        "51baa432f36bb2ebb68120e6c93df86090dc74eb0597acfd4c6a45ca71f828ef4b4fd346de0c8c093350f3891cb893938733f083ad6f"
        "23e29d5761f02f9afca4d5a59a4bc202b23a64d197ad6397105bd48fb260d34f69e15e5a8c1633dd8198e5571f78d2f57918484f3370"
        "e2fd12d0cb0509f9385fe22427e11c87e5333d9c7935445e486a21aa5ce9583aa307dc37c9a34fccaa6dbf9c95da0fe62b268c4e4667"
        "c2befb090c18ef205bc4e78a074faa3ad1bce281ffe1ef21b653f73947994a9bc16658a2c12917ec74029c8b58770be29973eaf81e04"
        "a936fd7cf7a382e2ff31d28f931dfda6ed45a0cf703e22f10dedd951cbb343eee7bef70492ea5a1439236081ff33a0666fd1f0957841"
        "7de86b33d9c9";
    uint8_t want[384], out[384], msg[32];
    for (int i = 0; i < 32; i++) msg[i] = (uint8_t)i;
    unhex(V1, want);
    mp_rsa3072_encrypt(mp_pkg_metadata_modulus(), msg, 32, out);
    MP_CHECK(memcmp(out, want, 384) == 0);
    unhex(V2, want);
    mp_rsa3072_encrypt(mp_pkg_metadata_modulus(), (const uint8_t *)"0123456789abcdef", 16, out);
    MP_CHECK(memcmp(out, want, 384) == 0);
    // block_has_the_pkcs1_shape
    memset(msg, 0, sizeof msg);
    mp_rsa3072_encrypt(mp_pkg_mount_image_modulus(), msg, 32, out);
    MP_CHECK(!zero(out, 384));
    MP_CHECK(below(out, mp_pkg_mount_image_modulus()));
    // the header wrap is the metadata modulus's
    uint8_t w[MP_PKG_HEADER_WRAP_LEN];
    for (int i = 0; i < 32; i++) msg[i] = (uint8_t)i;
    mp_pkg_header_wrap(msg, w);
    unhex(V1, want);
    MP_CHECK(memcmp(w, want, 384) == 0);
    // the longest message the block holds, and one past it (all zeros)
    uint8_t big[374];
    memset(big, 0x5A, sizeof big);
    mp_rsa3072_encrypt(mp_pkg_metadata_modulus(), big, 373, out);
    MP_CHECK(!zero(out, 384) && below(out, mp_pkg_metadata_modulus()));
    mp_rsa3072_encrypt(mp_pkg_metadata_modulus(), big, 374, out);
    MP_CHECK(zero(out, 384));
}

MP_TEST(keys_entry_layout) {
    static uint8_t a[MP_PKG_KEYS_LEN], b[MP_PKG_KEYS_LEN];
    mp_pkg_keys_entry(CID, MP_PKG_DEFAULT_PASSCODE, a);
    mp_pkg_keys_entry(CID, NULL, b);   // NULL: the default passcode
    MP_CHECK(memcmp(a, b, sizeof a) == 0);
    mp_pkg_keys_entry(CID, MP_PKG_DEFAULT_PASSCODE, b);
    MP_CHECK(memcmp(a, b, sizeof a) == 0);
    uint8_t cid48[48] = {0}, d[32], h_cid[32], w[384];
    memcpy(cid48, CID, 36);
    sha3(cid48, sizeof cid48, h_cid);
    MP_CHECK(memcmp(a, h_cid, 32) == 0);
    for (uint32_t i = 0; i < 7; i++) {
        // k = SHA3(SHA3(BE32 i) || SHA3(cid48) || passcode), worked out here apart from the library
        uint8_t pre[96], k[32], be[4] = {0, 0, 0, (uint8_t)i};
        sha3(be, 4, pre);
        memcpy(pre + 32, h_cid, 32);
        memcpy(pre + 64, MP_PKG_DEFAULT_PASSCODE, 32);
        sha3(pre, sizeof pre, k);
        uint8_t lib[32];
        mp_pkg_pfs_key(CID, MP_PKG_DEFAULT_PASSCODE, i, lib);
        MP_CHECK(memcmp(lib, k, 32) == 0);
        sha3(k, 32, d);
        for (int j = 0; j < 32; j++) d[j] ^= k[j];
        if (memcmp(a + 32 + 32 * i, d, 32) != 0) MP_FAIL_("key %u: its xor digest differs", (unsigned)i);
        const uint8_t *wrap = a + 256 + 384 * i, *mod = mp_pkg_passcode_modulus(i);
        MP_CHECK(!zero(wrap, 384));
        MP_CHECK(below(wrap, mod));
        if (i == 0)
            mp_rsa3072_encrypt(mod, (const uint8_t *)MP_PKG_DEFAULT_PASSCODE, 32, w);
        else
            mp_rsa3072_encrypt(mod, k, 32, w);
        if (memcmp(wrap, w, 384) != 0) MP_FAIL_("wrap %u differs", (unsigned)i);
    }
    // the image key: one wrap of the EKPFS under the mount-image modulus, again and again, cut at 0x800
    uint8_t ekpfs[32], img[MP_PKG_IMAGE_KEY_LEN];
    mp_pkg_pfs_key(CID, MP_PKG_DEFAULT_PASSCODE, 1, ekpfs);
    mp_pkg_image_key(ekpfs, img);
    mp_rsa3072_encrypt(mp_pkg_mount_image_modulus(), ekpfs, 32, w);
    for (size_t at = 0; at < MP_PKG_IMAGE_KEY_LEN; at += 384) {
        size_t n = MP_PKG_IMAGE_KEY_LEN - at < 384 ? MP_PKG_IMAGE_KEY_LEN - at : 384;
        MP_CHECK(memcmp(img + at, w, n) == 0);
    }
    // another passcode, another entry
    mp_pkg_keys_entry(CID, "Copper-Vale-passcode-0123456789A", b);
    MP_CHECK(memcmp(a, b, 32) == 0 && memcmp(a + 32, b + 32, 32) != 0);
}

// ---- a package around a CNT, read by the engine --------------------------------------------------

// A well-formed licence (D10's checks): RIF\0, the content ID at 0x20, SHA-256(cid48)[0:16] at 0x260,
// a seeded rest.
static void licence(uint8_t lic[1024]) {
    seeded(lic, 1024, 77);
    memcpy(lic, "RIF\0", 4);
    memcpy(lic + 0x20, CID, 36);
    uint8_t cid48[48] = {0}, d[32];
    memcpy(cid48, CID, 36);
    sha256(cid48, sizeof cid48, d);
    memcpy(lic + 0x260, d, 16);
}

static int build_playgo(uint64_t cnt_offset, mp_pkg_playgo *pg) {
    const char *paths[1] = {"eboot.bin"};
    uint64_t at[1] = {BLK}, size[1] = {5};
    mp_err e = {{0}};
    if (mp_pkg_playgo_build(CID, paths, at, size, 1, cnt_offset, 1, NULL, 0, NULL, 0, (const uint8_t *)PARAM,
                            sizeof PARAM - 1, pg, &e) != 0) {
        MP_FAIL_("playgo: %s", e.msg);
        return -1;
    }
    return 0;
}

MP_TEST(cnt_reader_agrees) {
    // pfs_image.dat of four blocks; naps_pkg_layout.dat spanning three (the reader is given no map to
    // read: it opens the outer PFS and the CNT, and keeps the map's bytes)
    const uint64_t inner_len = 4 * BLK, naps_len = 2 * BLK + 1000, nd = 7;
    uint8_t *data = calloc((size_t)(nd * BLK), 1), (*dig)[32] = malloc((size_t)nd * 32);
    MP_CHECK(data && dig);
    if (!data || !dig) return;
    seeded(data, (size_t)inner_len, 1);
    seeded(data + inner_len, (size_t)naps_len, 2);
    for (uint64_t i = 0; i < nd; i++) sha3(data + i * BLK, BLK, dig[i]);
    mp_err e = {{0}};
    mp_pkg_outer *o = NULL;
    uint8_t *meta = NULL;
    size_t mlen = 0;
    MP_CHECK(mp_pkg_outer_new(inner_len, naps_len, 0, &o, &e) == 0);
    MP_CHECK(o && mp_pkg_outer_metadata(o, (const uint8_t (*)[32])dig, &meta, &mlen, &e) == 0);
    if (!o || !meta) {
        MP_FAIL_("outer: %s", e.msg);
        return;
    }
    const uint64_t blocks = mp_pkg_outer_blocks(o), sb = mp_pkg_outer_sb_block(o), outer_size = blocks * BLK,
                   cnt_offset = BLK + outer_size;
    MP_CHECK_EQ_U64(sb, nd);
    MP_CHECK_EQ_U64(mlen, (blocks - nd) * BLK);
    uint8_t game[32];
    sha3(mp_pkg_outer_superblock(o), BLK, game);
    // every outer block's digest, in block order
    uint8_t (*imagedigs)[32] = malloc((size_t)blocks * 32);
    MP_CHECK(imagedigs != NULL);
    if (!imagedigs) return;
    memcpy(imagedigs, dig, (size_t)nd * 32);
    for (uint64_t i = nd; i < blocks; i++) sha3(meta + (i - nd) * BLK, BLK, imagedigs[i]);
    // the FIH
    static uint8_t fih[0x10000];
    mp_pkg_fih f = {outer_size, sb, cnt_offset, inner_len, 0x80000, {0}, data + inner_len, (size_t)naps_len, 4, 3, 0, 1, 1};
    memcpy(f.game_digest, game, 32);
    mp_pkg_fih_write(&f, fih);
    // the members: the art, the licence pair, an NP file (lengths not a multiple of 16)
    static uint8_t icon[1000], lic[1024], info[200], npbind[777];
    seeded(icon, sizeof icon, 3);
    licence(lic);
    seeded(info, sizeof info, 4);
    seeded(npbind, sizeof npbind, 5);
    const mp_pkg_member members[4] = {
        {"sce_sys/trophy2/npbind.dat", npbind, sizeof npbind},
        {"sce_sys/license.dat", lic, sizeof lic},
        {"sce_sys/icon0.png", icon, sizeof icon},
        {"sce_sys/license.info", info, sizeof info},
    };
    mp_pkg_playgo pg;
    memset(&pg, 0, sizeof pg);
    if (build_playgo(cnt_offset, &pg) != 0) return;
    mp_pkg_cnt_in in = {CID, NULL, (const uint8_t *)PARAM, sizeof PARAM - 1, members, 4, &pg,
                        (const uint8_t (*)[32])imagedigs, (size_t)blocks, {0}, fih, outer_size, cnt_offset,
                        inner_len};
    memcpy(in.game_digest, game, 32);
    uint8_t *cnt = NULL;
    size_t clen = 0;
    mp_pkg_cnt_facts facts;
    memset(&facts, 0xAB, sizeof facts);
    MP_CHECK(mp_pkg_cnt_write(&in, &cnt, &clen, &facts, &e) == 0);
    if (!cnt) {
        MP_FAIL_("cnt: %s", e.msg);
        return;
    }
    check_cnt(cnt, clen, game, fih, (const uint8_t (*)[32])imagedigs, (size_t)blocks, outer_size, cnt_offset,
              MP_PKG_DEFAULT_PASSCODE);
    MP_CHECK(memcmp(cnt + 0x4A0, MP_PKG_MARKER, 16) == 0);
    row r[64];
    size_t count = rows_of(cnt, clen, r, 64);
    MP_CHECK_EQ_U64(count, 17);   // the 13 of every CNT, the licence pair, trophy2/npbind.dat, the scenario

    // the facts the install manifest repeats
    {
        uint8_t d[32];
        MP_CHECK_EQ_U64(facts.container_size, clen);
        MP_CHECK_EQ_U64(facts.mandatory_size, find(r, count, 0x040A) ? find(r, count, 0x040A)->off : 1);
        MP_CHECK_EQ_U64(facts.body_offset, 0x2000);
        MP_CHECK_EQ_U64(facts.body_size, clen - 0x2000);
        MP_CHECK(memcmp(facts.body_digest, cnt + 0x160, 32) == 0);
        MP_CHECK(memcmp(facts.package_digest, cnt + 0xFE0, 32) == 0);
        sha3(fih, sizeof fih, d);
        MP_CHECK(memcmp(facts.fih_digest, d, 32) == 0);
        const row *g = find(r, count, 0x0080);
        if (g) {
            MP_CHECK(memcmp(facts.content_digest, cnt + g->off + 0x20, 32) == 0);
            MP_CHECK(memcmp(facts.header_digest, cnt + g->off + 0x60, 32) == 0);
            MP_CHECK(memcmp(facts.system_digest, cnt + g->off + 0x80, 32) == 0);
            MP_CHECK(memcmp(facts.param_digest, cnt + g->off + 0xC0, 32) == 0);
        }
        // the named entries, in offset order
        size_t named = 0;
        for (size_t i = 0; i < count; i++) named += name_of(cnt, r, count, &r[i])[0] != 0;
        MP_CHECK_EQ_U64(facts.nentries, named);
        for (size_t i = 0; i < facts.nentries && facts.nentries == named; i++) {
            // an empty entry (icon0.dds here) shares its offset with the next one
            if (i) MP_CHECK(facts.entries[i - 1].offset <= facts.entries[i].offset);
            const row *hit = NULL;
            for (size_t j = 0; j < count; j++)
                if (r[j].off == facts.entries[i].offset && facts.entries[i].name &&
                    !strcmp(facts.entries[i].name, name_of(cnt, r, count, &r[j])))
                    hit = &r[j];
            MP_CHECK(hit && hit->size == facts.entries[i].size);
        }
        mp_pkg_cnt_facts_free(&facts);
        MP_CHECK(facts.entries == NULL && facts.nentries == 0);
    }

    // the package: FIH | outer PFS | CNT
    mp_make_dirs(TMP, &e);
    const char *path = TMP "/copper.pkg";
    mp_wfile *w = NULL;
    MP_CHECK(mp_wfile_create(path, &w, &e) == 0);
    if (w) {
        MP_CHECK(mp_wfile_write(w, fih, sizeof fih, &e) == 0);
        MP_CHECK(mp_wfile_write(w, data, (size_t)(nd * BLK), &e) == 0);
        MP_CHECK(mp_wfile_write(w, meta, mlen, &e) == 0);
        MP_CHECK(mp_wfile_write(w, cnt, clen, &e) == 0);
        MP_CHECK(mp_wfile_close(w, &e) == 0);
    }
    mp_image *img = NULL;
    mp_fpkg *p = NULL;
    MP_CHECK(mp_image_open_file(path, &img, &e) == 0);
    if (img && mp_fpkg_open(img, NULL, MP_FPKG_GAME, &p, &e) != 0) MP_FAIL_("mp_fpkg_open: %s", e.msg);
    if (p) {
        MP_CHECK_STR(p->content_id, CID);
        MP_CHECK_EQ_U64(p->content_type, 0x20);
        MP_CHECK(p->plain);
        MP_CHECK_EQ_U64(p->cnt_off, cnt_offset);
        MP_CHECK_EQ_U64(p->sb, sb);
        MP_CHECK_EQ_U64(p->nentries, count);
        // the map, every block of it, as written
        MP_CHECK_EQ_U64(p->naps_len, naps_len);
        MP_CHECK(p->naps_len == naps_len && memcmp(p->naps, data + inner_len, (size_t)naps_len) == 0);
        // pfs_image.dat: its inode's size, not the blocks up to the superblock less one (a map of one block)
        mp_image *inner = NULL;
        MP_CHECK(mp_fpkg_inner_image(p, &inner, &e) == 0);
        if (inner) {
            MP_CHECK_EQ_U64(inner->size, inner_len);
            uint8_t *back = malloc((size_t)inner_len);
            size_t got = 0;
            MP_CHECK(back && mp_image_pread(inner, back, (size_t)inner_len, 0, &got, &e) == 0);
            MP_CHECK(back && got == inner_len && memcmp(back, data, (size_t)inner_len) == 0);
            // its last block: read alone, at an odd offset and length
            if (back) MP_CHECK(mp_image_pread(inner, back, 4097, inner_len - BLK + 3, &got, &e) == 0);
            MP_CHECK(back && got == 4097 && memcmp(back, data + inner_len - BLK + 3, 4097) == 0);
            free(back);
            mp_image_close(inner);
        }
        // every entry back; the protected ones decrypted
        uint8_t keys[MP_PKG_KEYS_LEN], ekpfs[32], image[MP_PKG_IMAGE_KEY_LEN];
        mp_pkg_keys_entry(CID, NULL, keys);
        mp_pkg_pfs_key(CID, NULL, 1, ekpfs);
        mp_pkg_image_key(ekpfs, image);
        int seen[5] = {0};
        static const char *const NAMED[5] = {"param.json", "icon0.png", "license.dat", "license.info",
                                             "trophy2/npbind.dat"};
        for (size_t i = 0; i < p->nentries; i++) {
            const mp_cnt_entry *en = &p->entries[i];
            const uint8_t *want = NULL;
            size_t wlen = 0;
            int prot = 0;
            switch (en->id) {
            case 0x0010: want = keys, wlen = sizeof keys; break;
            case 0x0020: want = image, wlen = sizeof image; break;
            case 0x1001: want = pg.chunk_dat, wlen = pg.chunk_dat_len; break;
            case 0x1200: want = icon, wlen = sizeof icon; break;
            case 0x1280: want = (const uint8_t *)"", wlen = 0; break;
            case 0x2000: want = (const uint8_t *)PARAM, wlen = sizeof PARAM - 1; break;
            case 0x2010: want = pg.hash_table, wlen = pg.hash_table_len; break;
            case 0x2011: want = pg.ficm, wlen = pg.ficm_len; break;
            case 0x3000: want = pg.scenario, wlen = pg.scenario_len; break;
            case 0x0400: want = lic, wlen = sizeof lic, prot = 3; break;
            case 0x0401: want = info, wlen = sizeof info, prot = 4; break;
            case 0x2021: want = npbind, wlen = sizeof npbind, prot = 3; break;
            default: want = cnt + en->data_off, wlen = en->data_size; break;   // the tables, the digests
            }
            uint8_t *got = NULL;
            size_t glen = 0;
            if (mp_fpkg_entry(p, i, &got, &glen, &e) != 0) MP_FAIL_("entry 0x%04x: %s", (unsigned)en->id, e.msg);
            if (got && (glen != wlen || memcmp(got, want, wlen) != 0))
                MP_FAIL_("entry 0x%04x: not its plaintext", (unsigned)en->id);
            free(got);
            MP_CHECK(((en->flags1 & PROTECTED_FLAG) != 0) == (prot != 0));
            MP_CHECK_EQ_U64(en->flags2, (uint32_t)prot << 12);
            if (prot) MP_CHECK(memcmp(cnt + en->data_off, want, 16) != 0);   // stored encrypted
            const char *name = mp_fpkg_entry_path(p, i);
            for (int k = 0; k < 5; k++)
                if (name && !strcmp(name, NAMED[k])) seen[k]++;
        }
        for (int k = 0; k < 5; k++)
            if (seen[k] != 1) MP_FAIL_("mp_fpkg_entry_path names %s %d times", NAMED[k], seen[k]);
    }
    mp_fpkg_close(p);
    // another passcode opens with it, and only with it
    {
        static const char PASS[] = "Copper-Vale-passcode-0123456789A";
        uint8_t *c2 = NULL;
        size_t l2 = 0;
        in.passcode = PASS;
        MP_CHECK(mp_pkg_cnt_write(&in, &c2, &l2, NULL, &e) == 0);
        if (c2) {
            check_cnt(c2, l2, game, fih, (const uint8_t (*)[32])imagedigs, (size_t)blocks, outer_size, cnt_offset, PASS);
            MP_CHECK(l2 == clen && memcmp(c2, cnt, 0x10) == 0 && memcmp(c2, cnt, clen) != 0);
            const char *path2 = TMP "/copper-pass.pkg";
            w = NULL;
            MP_CHECK(mp_wfile_create(path2, &w, &e) == 0);
            if (w) {
                MP_CHECK(mp_wfile_write(w, fih, sizeof fih, &e) == 0);
                MP_CHECK(mp_wfile_write(w, data, (size_t)(nd * BLK), &e) == 0);
                MP_CHECK(mp_wfile_write(w, meta, mlen, &e) == 0);
                MP_CHECK(mp_wfile_write(w, c2, l2, &e) == 0);
                MP_CHECK(mp_wfile_close(w, &e) == 0);
            }
            img = NULL;
            p = NULL;
            MP_CHECK(mp_image_open_file(path2, &img, &e) == 0);
            if (img && mp_fpkg_open(img, PASS, MP_FPKG_GAME, &p, &e) != 0) MP_FAIL_("passcode: %s", e.msg);
            for (size_t i = 0; p && i < p->nentries; i++) {
                if (p->entries[i].id != 0x0400) continue;
                uint8_t *got = NULL;
                size_t glen = 0;
                MP_CHECK(mp_fpkg_entry(p, i, &got, &glen, &e) == 0);
                MP_CHECK(got && glen == sizeof lic && memcmp(got, lic, sizeof lic) == 0);
                free(got);
            }
            mp_fpkg_close(p);
            mp_remove_file(path2);
        }
        free(c2);
    }
    // pfs_image.dat's inode (inode 3 of the table in the block after the superblock) is what sizes it:
    // a size short of its blocks is taken as it is; none, one past the blocks before the superblock,
    // or a folder's mode is a damaged package
    {
        static const struct {
            uint16_t mode;
            uint64_t size;
            int ok;
        } CASES[4] = {{0x816D, 4 * BLK - 100, 1}, {0x816D, 0, 0}, {0x816D, 7 * BLK + 1, 0}, {0x416D, 4 * BLK, 0}};
        const char *path3 = TMP "/copper-inode.pkg";
        uint8_t *meta2 = malloc(mlen);
        MP_CHECK(meta2 != NULL);
        for (int k = 0; meta2 && k < 4; k++) {
            memcpy(meta2, meta, mlen);
            uint8_t *ino = meta2 + BLK + 3 * 0x2C8;
            MP_CHECK_EQ_U64((uint32_t)ino[8] | (uint32_t)ino[9] << 8 | (uint32_t)ino[10] << 16, inner_len);
            ino[0] = (uint8_t)CASES[k].mode;
            ino[1] = (uint8_t)(CASES[k].mode >> 8);
            for (int b = 0; b < 8; b++) ino[8 + b] = (uint8_t)(CASES[k].size >> (8 * b));
            w = NULL;
            MP_CHECK(mp_wfile_create(path3, &w, &e) == 0);
            if (w) {
                MP_CHECK(mp_wfile_write(w, fih, sizeof fih, &e) == 0);
                MP_CHECK(mp_wfile_write(w, data, (size_t)(nd * BLK), &e) == 0);
                MP_CHECK(mp_wfile_write(w, meta2, mlen, &e) == 0);
                MP_CHECK(mp_wfile_write(w, cnt, clen, &e) == 0);
                MP_CHECK(mp_wfile_close(w, &e) == 0);
            }
            img = NULL;
            p = NULL;
            e.msg[0] = 0;
            MP_CHECK(mp_image_open_file(path3, &img, &e) == 0);
            int rc = img ? mp_fpkg_open(img, NULL, MP_FPKG_GAME, &p, &e) : -1;
            if (CASES[k].ok) {
                MP_CHECK(rc == 0);
                mp_image *inner = NULL;
                MP_CHECK(p && mp_fpkg_inner_image(p, &inner, &e) == 0);
                MP_CHECK(inner && inner->size == CASES[k].size);
                mp_image_close(inner);
            } else {
                MP_CHECK(rc != 0);
                MP_CHECK_CONTAINS(e.msg, "pfs_image.dat is not a file that fits");
            }
            mp_fpkg_close(p);
            mp_remove_file(path3);
        }
        free(meta2);
    }
    mp_remove_file(path);
    free(cnt);
    mp_pkg_playgo_free(&pg);
    free(imagedigs);
    free(meta);
    mp_pkg_outer_free(o);
    free(dig);
    free(data);
}

// ---- the layout of upstream's tests --------------------------------------------------------------

// cnt_write.rs PRESENTATION: the paths the Publishing Tools layout carries beside the icons.
static const char *const PRESENTATION[8] = {
    "sce_sys/save_data.png", "sce_sys/pic0.png",  "sce_sys/snd0.at9", "sce_sys/pic0.dds", "sce_sys/pic1.dds",
    "sce_sys/trophy2/trophy00.ucp", "sce_sys/uds/uds00.ucp", "sce_sys/pic2.dds",
};

typedef struct {
    uint8_t *cnt;
    size_t len;
} written;

// The CNT of upstream's params(): game digest 3s, outer 0xB0000 at 0xC0000, three image digests of
// 9s, an FIH of 1s, icons of 7s (333 bytes) and 8s (555), param.json {"a":1}; plus `extra` members.
static int write_order(const mp_pkg_playgo *pg, const mp_pkg_member *extra, size_t nextra, written *out,
                       uint8_t game[32], uint8_t **fih_out, mp_err *e) {
    static uint8_t fih[0x10000], png[333], dds[555];
    static uint8_t digs[3][32];
    memset(fih, 1, sizeof fih);
    memset(png, 7, sizeof png);
    memset(dds, 8, sizeof dds);
    memset(digs, 9, sizeof digs);
    memset(game, 3, 32);
    mp_pkg_member m[32];
    size_t n = 0;
    m[n++] = (mp_pkg_member){"sce_sys/icon0.png", png, sizeof png};
    m[n++] = (mp_pkg_member){"sce_sys/icon0.dds", dds, sizeof dds};
    for (size_t i = 0; i < nextra && n < 32; i++) m[n++] = extra[i];
    mp_pkg_cnt_in in = {CID, MP_PKG_DEFAULT_PASSCODE, (const uint8_t *)"{\"a\":1}", 7, m, n, pg,
                        (const uint8_t (*)[32])digs, 3, {0}, fih, 0xB0000, 0xC0000, 0x50000};
    memcpy(in.game_digest, game, 32);
    *fih_out = fih;
    return mp_pkg_cnt_write(&in, &out->cnt, &out->len, NULL, e);
}

// The ids in body (offset) order.
static size_t body_order(const uint8_t *c, size_t n, uint32_t *ids) {
    row r[64];
    size_t count = rows_of(c, n, r, 64);
    for (size_t i = 1; i < count; i++)
        for (size_t j = i; j > 0 && r[j - 1].off > r[j].off; j--) {
            row t = r[j];
            r[j] = r[j - 1];
            r[j - 1] = t;
        }
    for (size_t i = 0; i < count; i++) ids[i] = r[i].id;
    return count;
}

MP_TEST(cnt_order) {
    mp_pkg_playgo pg;
    memset(&pg, 0, sizeof pg);
    if (build_playgo(0xB0000, &pg) != 0) return;
    static uint8_t bufs[8][1008];
    mp_pkg_member pres[8];
    for (int i = 0; i < 8; i++) {
        memset(bufs[i], i + 1, sizeof bufs[i]);
        pres[i] = (mp_pkg_member){PRESENTATION[i], bufs[i], (size_t)(1001 + i)};
    }
    uint8_t game[32], *fih = NULL, imgd[3][32];
    memset(imgd, 9, sizeof imgd);
    mp_err e = {{0}};
    uint32_t ids[64];
    row r[64];

    // upstream's entry set: the 13 of every CNT and the eight presentation entries (its test gives no
    // scenario, so neither does this one)
    mp_pkg_playgo noscen = pg;
    noscen.scenario = NULL;
    noscen.scenario_len = 0;
    written a = {0}, b = {0};
    MP_CHECK(write_order(&noscen, pres, 8, &a, game, &fih, &e) == 0);
    if (!a.cnt) {
        MP_FAIL_("%s", e.msg);
        return;
    }
    check_cnt(a.cnt, a.len, game, fih, (const uint8_t (*)[32])imgd, 3, 0xB0000, 0xC0000, MP_PKG_DEFAULT_PASSCODE);
    static const uint32_t UPSTREAM[21] = {0x0010, 0x0020, 0x0080, 0x0100, 0x0001, 0x0200, 0x2000,
                                          0x2060, 0x040A, 0x1001, 0x100D, 0x1200, 0x1220, 0x1240,
                                          0x1280, 0x12A0, 0x12C0, 0x1480, 0x14A0, 0x2010, 0x2011};
    size_t count = body_order(a.cnt, a.len, ids);
    MP_CHECK_EQ_U64(count, 21);
    MP_CHECK(count == 21 && memcmp(ids, UPSTREAM, sizeof UPSTREAM) == 0);
    // the flags: cnt_write.rs ENTRIES, and 0x08000000 for an entry beyond them in the clear
    count = rows_of(a.cnt, a.len, r, 64);
    static const struct {
        uint32_t id, flags1;
        const char *name;
    } FIXED[13] = {
        {0x0001, 0x40000000u, ""}, {0x0010, 0x60000000u, ""}, {0x0020, 0x60000000u, ""},
        {0x0080, 0x60000000u, ""}, {0x0100, 0x60000000u, ""}, {0x0200, 0x40000000u, ""},
        {0x040A, 0x08000000u, ""}, {0x1001, 0x08000000u, "playgo-chunk.dat"},
        {0x1200, 0x08000000u, "icon0.png"}, {0x1280, 0x08000000u, "icon0.dds"},
        {0x2000, 0x00000000u, "param.json"}, {0x2010, 0x08000000u, "playgo-hash-table.dat"},
        {0x2011, 0x08000000u, "playgo-ficm.dat"},
    };
    for (int i = 0; i < 13; i++) {
        const row *x = find(r, count, FIXED[i].id);
        MP_CHECK(x != NULL);
        if (!x) continue;
        MP_CHECK_EQ_U64(x->flags1, FIXED[i].flags1);
        MP_CHECK_EQ_U64(x->flags2, 0);
        MP_CHECK_STR(name_of(a.cnt, r, count, x), FIXED[i].name);
    }
    static const struct {
        uint32_t id;
        const char *name;
    } PRES[8] = {{0x100D, "save_data.png"}, {0x1220, "pic0.png"},  {0x1240, "snd0.at9"},
                 {0x12A0, "pic0.dds"},      {0x12C0, "pic1.dds"},  {0x1480, "trophy2/trophy00.ucp"},
                 {0x14A0, "uds/uds00.ucp"}, {0x2060, "pic2.dds"}};
    for (int i = 0; i < 8; i++) {
        const row *x = find(r, count, PRES[i].id);
        MP_CHECK(x && x->flags1 == 0x08000000u && x->flags2 == 0 && x->size == (uint32_t)(1001 + i));
        if (x) MP_CHECK_STR(name_of(a.cnt, r, count, x), PRES[i].name);
        if (x) MP_CHECK(x->size == (uint32_t)(1001 + i) && memcmp(a.cnt + x->off, bufs[i], x->size) == 0);
    }
    // the names table: the empty name, then each name in entry (id) order
    {
        const row *nt = find(r, count, 0x0200);
        MP_CHECK(nt && a.cnt[nt->off] == 0);
        uint32_t last = 0;
        for (size_t i = 0; i < count; i++) {
            if (!r[i].name_off) continue;
            MP_CHECK(r[i].name_off > last);
            last = r[i].name_off;
        }
    }
    // the same entries, the same bytes
    MP_CHECK(write_order(&noscen, pres, 8, &b, game, &fih, &e) == 0);
    MP_CHECK(b.cnt && b.len == a.len && memcmp(a.cnt, b.cnt, a.len) == 0);
    free(b.cnt);
    b.cnt = NULL;
    // a member given twice is refused rather than written twice
    {
        mp_pkg_member twice[2] = {pres[0], pres[0]};
        MP_CHECK(write_order(&noscen, twice, 2, &b, game, &fih, &e) != 0);
        MP_CHECK(b.cnt == NULL);
        MP_CHECK_CONTAINS(e.msg, "twice");
    }
    free(a.cnt);

    // with the scenario (0x3000) and the protected entries of a game: the body order of a typical
    // package (the NP files and the licence among the entries ahead of the image digests)
    static uint8_t lic[1024], info[200], nptitle[100], uds_np[48], tro_np[777];
    licence(lic);
    seeded(info, sizeof info, 4);
    seeded(nptitle, sizeof nptitle, 6);
    seeded(uds_np, sizeof uds_np, 7);
    seeded(tro_np, sizeof tro_np, 8);
    mp_pkg_member game_m[13];
    memcpy(game_m, pres, sizeof pres);
    game_m[8] = (mp_pkg_member){"sce_sys/license.info", info, sizeof info};
    game_m[9] = (mp_pkg_member){"sce_sys/nptitle.dat", nptitle, sizeof nptitle};
    game_m[10] = (mp_pkg_member){"sce_sys/uds/npbind.dat", uds_np, sizeof uds_np};
    game_m[11] = (mp_pkg_member){"sce_sys/license.dat", lic, sizeof lic};
    game_m[12] = (mp_pkg_member){"sce_sys/trophy2/npbind.dat", tro_np, sizeof tro_np};
    MP_CHECK(write_order(&pg, game_m, 13, &a, game, &fih, &e) == 0);
    if (!a.cnt) {
        MP_FAIL_("%s", e.msg);
        mp_pkg_playgo_free(&pg);
        return;
    }
    check_cnt(a.cnt, a.len, game, fih, (const uint8_t (*)[32])imgd, 3, 0xB0000, 0xC0000, MP_PKG_DEFAULT_PASSCODE);
    static const uint32_t TYPICAL[27] = {0x0010, 0x0020, 0x0080, 0x0100, 0x0001, 0x0200, 0x2000, 0x0400, 0x0401,
                                         0x0402, 0x2020, 0x2021, 0x2060, 0x3000, 0x040A, 0x1001, 0x100D, 0x1200,
                                         0x1220, 0x1240, 0x1280, 0x12A0, 0x12C0, 0x1480, 0x14A0, 0x2010, 0x2011};
    count = body_order(a.cnt, a.len, ids);
    MP_CHECK_EQ_U64(count, 27);
    MP_CHECK(count == 27 && memcmp(ids, TYPICAL, sizeof TYPICAL) == 0);
    count = rows_of(a.cnt, a.len, r, 64);
    static const struct {
        uint32_t id, key;
        const char *name;
    } PROT[5] = {{0x0400, 3, "license.dat"},
                 {0x0401, 4, "license.info"},
                 {0x0402, 3, "nptitle.dat"},
                 {0x2020, 3, "uds/npbind.dat"},
                 {0x2021, 3, "trophy2/npbind.dat"}};
    for (int i = 0; i < 5; i++) {
        const row *x = find(r, count, PROT[i].id);
        MP_CHECK(x && x->flags1 == PROTECTED_FLAG && x->flags2 == PROT[i].key << 12);
        if (x) MP_CHECK_STR(name_of(a.cnt, r, count, x), PROT[i].name);
    }
    const row *sc = find(r, count, 0x3000);
    MP_CHECK(sc && sc->flags1 == 0x08000000u && sc->flags2 == 0 && sc->size == pg.scenario_len);
    if (sc) {
        MP_CHECK_STR(name_of(a.cnt, r, count, sc), "playgo-scenario.json");
        MP_CHECK(memcmp(a.cnt + sc->off, pg.scenario, pg.scenario_len) == 0);
    }
    free(a.cnt);

    // an empty member: one only in the CNT keeps its entry, empty; one in the image as well has none
    {
        mp_pkg_member empties[2] = {{"sce_sys/pic0.png", NULL, 0}, {"sce_sys/trophy2/trophy00.ucp", NULL, 0}};
        MP_CHECK(write_order(&pg, empties, 2, &a, game, &fih, &e) == 0);
        if (a.cnt) {
            count = rows_of(a.cnt, a.len, r, 64);
            const row *x = find(r, count, 0x1220);
            MP_CHECK(x && x->size == 0 && x->flags1 == 0x08000000u);
            MP_CHECK(find(r, count, 0x1480) == NULL);
            MP_CHECK_EQ_U64(count, 15);
            check_cnt(a.cnt, a.len, game, fih, (const uint8_t (*)[32])imgd, 3, 0xB0000, 0xC0000,
                      MP_PKG_DEFAULT_PASSCODE);
        }
        free(a.cnt);
    }
    mp_pkg_playgo_free(&pg);
}

// ---- where a file goes, the content class, the refusals ------------------------------------------

MP_TEST(cnt_roles) {
    static const struct {
        const char *path;
        int role;
    } CASES[] = {
        {"sce_sys/icon0.png", MP_PKG_CNT_ONLY},
        {"sce_sys/icon0.dds", MP_PKG_CNT_ONLY},
        {"sce_sys/pic0.png", MP_PKG_CNT_ONLY},
        {"sce_sys/pic0.dds", MP_PKG_CNT_ONLY},
        {"sce_sys/pic1.dds", MP_PKG_CNT_ONLY},
        {"sce_sys/pic2.dds", MP_PKG_CNT_ONLY},
        {"sce_sys/snd0.at9", MP_PKG_CNT_ONLY},
        {"sce_sys/save_data.png", MP_PKG_CNT_ONLY},
        {"sce_sys/param.json", MP_PKG_BOTH},
        {"sce_sys/trophy2/trophy00.ucp", MP_PKG_BOTH},
        {"sce_sys/uds/uds00.ucp", MP_PKG_BOTH},
        {"sce_sys/nptitle.dat", MP_PKG_BOTH},
        {"sce_sys/uds/npbind.dat", MP_PKG_BOTH},
        {"sce_sys/trophy2/npbind.dat", MP_PKG_BOTH},
        {"sce_sys/license.dat", MP_PKG_PROTECTED},
        {"sce_sys/license.info", MP_PKG_PROTECTED},
        {"eboot.bin", MP_PKG_IMAGE},
        {"sce_sys/keystone", MP_PKG_IMAGE},
        {"sce_sys/pic1.png", MP_PKG_IMAGE},   // a name no table of cnt_write.rs carries
        {"sce_sys/ICON0.PNG", MP_PKG_IMAGE},  // paths compare exactly
        {"icon0.png", MP_PKG_IMAGE},
        {"sce_sys/playgo-chunk.dat", MP_PKG_IMAGE},
        {"sce_sys/about/right.sprx", MP_PKG_IMAGE},
        {"", MP_PKG_IMAGE},
    };
    for (size_t i = 0; i < sizeof CASES / sizeof CASES[0]; i++)
        if (mp_pkg_cnt_role(CASES[i].path) != CASES[i].role)
            MP_FAIL_("%s: role %d, not %d", CASES[i].path, mp_pkg_cnt_role(CASES[i].path), CASES[i].role);
    MP_CHECK(mp_pkg_cnt_role(NULL) == MP_PKG_IMAGE);
}

MP_TEST(cnt_content_class) {
    static const char GAME[] = "{\"applicationCategoryType\": 0, \"applicationDrmType\": \"standard\"}";
    static const char APP[] = "{\"applicationCategoryType\": 65536, \"applicationDrmType\": \"free\"}";
    static const char ADDON[] = "{\"contentId\": \"" CID "\", \"contentVersion\":"
                                " \"01.000.000\", \"masterVersion\": \"01.00\", \"titleId\": \"PPSA01234\","
                                " \"localizedParameters\": {\"defaultLanguage\": \"en-US\", \"en-US\":"
                                " {\"titleName\": \"Copper Vale Soundtrack\"}}}";
    uint32_t t = 0, f = 0;
#define CLASS(s, eboot) mp_pkg_content_class((const uint8_t *)(s), strlen(s), (eboot), &t, &f)
    CLASS(GAME, 1);
    MP_CHECK(t == 0x20 && f == 0x02020000u);
    CLASS(APP, 1);
    MP_CHECK(t == 0x26 && f == 0x06020000u);
    CLASS(ADDON, 0);
    MP_CHECK(t == 0x21 && f == 0x0A020000u);
    // the same minimal param.json with an eboot.bin is a homebrew game, not additional content
    CLASS(ADDON, 1);
    MP_CHECK(t == 0x20 && f == 0x02020000u);
    // either key alone keeps it an application; an unreadable file stays a game
    CLASS("{\"applicationDrmType\": \"standard\"}", 0);
    MP_CHECK(t == 0x20);
    CLASS("{\"applicationCategoryType\": 0}", 0);
    MP_CHECK(t == 0x20);
    CLASS("not json", 0);
    MP_CHECK(t == 0x20);
    // a byte-order mark in front is skipped
    CLASS("\xEF\xBB\xBF{\"applicationCategoryType\": 65536}", 1);
    MP_CHECK(t == 0x26 && f == 0x06020000u);
#undef CLASS
    mp_pkg_content_class(NULL, 0, 0, &t, &f);
    MP_CHECK(t == 0x20 && f == 0x02020000u);
    // an app's param.json makes an app's CNT
    mp_pkg_playgo pg;
    memset(&pg, 0, sizeof pg);
    if (build_playgo(0xB0000, &pg) != 0) return;
    static uint8_t fih[0x10000];
    mp_pkg_cnt_in in = {CID, NULL, (const uint8_t *)APP, sizeof APP - 1, NULL, 0, &pg, NULL, 0, {0}, fih,
                        0xB0000, 0xC0000, 0};
    uint8_t *cnt = NULL;
    size_t len = 0;
    mp_err e = {{0}};
    MP_CHECK(mp_pkg_cnt_write(&in, &cnt, &len, NULL, &e) == 0);
    if (cnt) MP_CHECK(be32(cnt + 0x74) == 0x26 && be32(cnt + 0x78) == 0x06020000u && be32(cnt + 0x70) == 0x10);
    free(cnt);
    in.param_json = (const uint8_t *)GAME;
    in.param_len = sizeof GAME - 1;
    cnt = NULL;
    MP_CHECK(mp_pkg_cnt_write(&in, &cnt, &len, NULL, &e) == 0);
    if (cnt) MP_CHECK(be32(cnt + 0x74) == 0x20 && be32(cnt + 0x78) == 0x02020000u);
    free(cnt);
    mp_pkg_playgo_free(&pg);
}

MP_TEST(cnt_refusals) {
    mp_pkg_playgo pg;
    memset(&pg, 0, sizeof pg);
    if (build_playgo(0xB0000, &pg) != 0) return;
    static uint8_t fih[0x10000], buf[16];
    const mp_pkg_cnt_in good = {CID, NULL, (const uint8_t *)PARAM, sizeof PARAM - 1, NULL, 0, &pg, NULL, 0, {0},
                                fih, 0xB0000, 0xC0000, 0};
    mp_pkg_cnt_in in;
    uint8_t *cnt = NULL;
    size_t len = 0;
    mp_err e = {{0}};
    mp_pkg_cnt_facts facts;
    // it writes with nothing wrong
    in = good;
    MP_CHECK(mp_pkg_cnt_write(&in, &cnt, &len, &facts, &e) == 0);
    free(cnt);
    mp_pkg_cnt_facts_free(&facts);
#define REFUSED(what)                                                                                             \
    do {                                                                                                          \
        cnt = (uint8_t *)1;                                                                                       \
        memset(&facts, 0x5A, sizeof facts);                                                                       \
        e.msg[0] = 0;                                                                                             \
        if (mp_pkg_cnt_write(&in, &cnt, &len, &facts, &e) == 0) {                                                 \
            MP_FAIL_("%s: written", what);                                                                        \
            free(cnt);                                                                                            \
            mp_pkg_cnt_facts_free(&facts);                                                                        \
        } else {                                                                                                  \
            MP_CHECK(cnt == NULL && facts.entries == NULL && facts.nentries == 0 && e.msg[0]);                   \
        }                                                                                                         \
        in = good;                                                                                                \
    } while (0)
    in.content_id = "UP0000-PPSA01234_00-COPPERVALE00000";   // 35 characters
    REFUSED("a short content ID");
    in.content_id = "UP0000-PPSA01234_00-COPPER VALE00000";   // a space
    REFUSED("a content ID with a space");
    in.content_id = NULL;
    REFUSED("no content ID");
    in.passcode = "0000000000000000000000000000000";   // 31
    REFUSED("a short passcode");
    in.passcode = "000000000000000000000000000000000";   // 33
    REFUSED("a long passcode");
    in.param_json = NULL;
    REFUSED("no param.json");
    in.playgo = NULL;
    REFUSED("no PlayGo tables");
    in.fih = NULL;
    REFUSED("no FIH");
    mp_pkg_member m[2] = {{"eboot.bin", buf, sizeof buf}, {"sce_sys/icon0.png", buf, sizeof buf}};
    in.members = m;
    in.nmembers = 1;
    REFUSED("a file of the image");
    m[0].path = "sce_sys/param.json";
    in.members = m;
    in.nmembers = 1;
    REFUSED("param.json among the members");
    m[0].path = "sce_sys/icon0.png";
    in.members = m;
    in.nmembers = 2;
    REFUSED("a member twice");
    m[0].path = NULL;
    in.members = m;
    in.nmembers = 1;
    REFUSED("a member without a path");
    m[0] = (mp_pkg_member){"sce_sys/pic0.png", NULL, 5};
    in.members = m;
    in.nmembers = 1;
    REFUSED("a member without its bytes");
    in.members = NULL;
    in.nmembers = 1;
    REFUSED("no members where some are counted");
    MP_CHECK(mp_pkg_cnt_write(NULL, &cnt, &len, NULL, &e) != 0);
#undef REFUSED
    mp_pkg_cnt_facts_free(NULL);
    mp_pkg_playgo_free(&pg);
}

int main(void) {
    MP_RUN(keys_moduli);
    MP_RUN(rsa_vectors);
    MP_RUN(keys_entry_layout);
    MP_RUN(cnt_reader_agrees);
    MP_RUN(cnt_order);
    MP_RUN(cnt_roles);
    MP_RUN(cnt_content_class);
    MP_RUN(cnt_refusals);
    MP_TEST_MAIN_END();
}
