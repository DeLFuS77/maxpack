// SPDX-License-Identifier: GPL-3.0-or-later
// What a PS5 package is from its headers only (mp_fpkg_peek, `maxpack pkginfo`): a game's package, additional
// content (DLC) and an update (the content ID looked for in its header), and what is refused: PS4, retail, not a
// package, a package cut short.
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "mp_fixture.h"
#include "mp_fpkg.h"
#include "mp_platform.h"
#include "mp_test.h"

#define FX MP_FIXTURES_DIR
#define TMP MP_TEST_TMP "/pkg_peek"

MP_TEST(peek_game_and_dlc) {
    mp_pkg_peek_info k;
    mp_err e = {{0}};
    MP_CHECK(mp_fpkg_peek(FX "/mini.pkg", &k, &e) == 0);
    MP_CHECK(k.kind == MP_PKG_GAME);
    MP_CHECK_STR(k.content_id, "UP0000-PPSA00000_00-MAXPACKTEST00000");
    MP_CHECK_STR(k.title_id, "PPSA00000");
    MP_CHECK(mp_fpkg_peek(FX "/dlc_data.pkg", &k, &e) == 0);
    MP_CHECK(k.kind == MP_PKG_DLC);
    MP_CHECK_STR(k.content_id, "UP0000-PPSA00000_00-MAXPACKDLCDATA01");
    MP_CHECK_STR(k.title_id, "PPSA00000");
}

// A content ID that is not a retail one's shape is still the package's: the title is only what it says.
MP_TEST(peek_odd_content_id) {
    mp_pkg_peek_info k;
    mp_err e = {{0}};
    MP_CHECK(mp_fpkg_peek(FX "/basic.pkg", &k, &e) == 0);
    MP_CHECK(k.kind == MP_PKG_GAME);
    MP_CHECK_STR(k.content_id, "UP0000-TEST00001_00-MAXPACKTEST00000");
    MP_CHECK_STR(k.title_id, "TEST00001");
}

MP_TEST(peek_update) {
    mp_pkg_peek_info k;
    mp_err e = {{0}};
    // the fixture's update is only its magic: an update without a content ID to read is still an update
    MP_CHECK(mp_fpkg_peek(FX "/patch.pkg", &k, &e) == 0);
    MP_CHECK(k.kind == MP_PKG_UPDATE);
    MP_CHECK_STR(k.content_id, "");
    MP_CHECK_STR(k.title_id, "");
    // one that has a content ID in its header says it
    mpt_parent_dirs(TMP "/u.pkg");
    static uint8_t buf[0x10000];
    memset(buf, 0, sizeof buf);
    memcpy(buf, "\x7F" "LIH", 4);
    memcpy(buf + 0x40, "EP9000-PPSA07654_00-UPDATENAME000000", 36);
    MP_CHECK(mp_write_file(TMP "/u.pkg", buf, sizeof buf, &e) == 0);
    MP_CHECK(mp_fpkg_peek(TMP "/u.pkg", &k, &e) == 0);
    MP_CHECK(k.kind == MP_PKG_UPDATE);
    MP_CHECK_STR(k.content_id, "EP9000-PPSA07654_00-UPDATENAME000000");
    MP_CHECK_STR(k.title_id, "PPSA07654");
    // a real update (Phantom Blade Zero's) has none there: its LIH header points, at 0x30, to an inner CNT header
    // that is past the first 64 KiB, and the content ID is at 0x40 of that one
    static uint8_t big[0x30000];
    memset(big, 0, sizeof big);
    memcpy(big, "\x7F" "LIH", 4);
    big[0x30] = 0x00, big[0x31] = 0x00, big[0x32] = 0x02; // 0x20000, little-endian
    memcpy(big + 0x20000, "\x7F" "CNT", 4);
    memcpy(big + 0x20040, "UB2134-PPSA34579_00-0622032276386943", 36);
    MP_CHECK(mp_write_file(TMP "/real.pkg", big, sizeof big, &e) == 0);
    MP_CHECK(mp_fpkg_peek(TMP "/real.pkg", &k, &e) == 0);
    MP_CHECK(k.kind == MP_PKG_UPDATE);
    MP_CHECK_STR(k.content_id, "UB2134-PPSA34579_00-0622032276386943");
    MP_CHECK_STR(k.title_id, "PPSA34579");
}

MP_TEST(peek_refusals) {
    static const struct {
        const char *file, *words;
    } bad[] = {
        {"ps4.pkg", "a PS4 package"},
        {"retail.pkg", "a retail package"},
        {"notpkg.pkg", "not a PS5 package"},
        {"other.pkg", "content type 0x1A"},
    };
    for (size_t i = 0; i < sizeof bad / sizeof bad[0]; i++) {
        char path[512];
        snprintf(path, sizeof path, FX "/%s", bad[i].file);
        mp_pkg_peek_info k;
        mp_err e = {{0}};
        MP_CHECK(mp_fpkg_peek(path, &k, &e) != 0);
        MP_CHECK_CONTAINS(e.msg, bad[i].words);
    }
    mp_pkg_peek_info k;
    mp_err e = {{0}};
    MP_CHECK(mp_fpkg_peek(FX "/no-such.pkg", &k, &e) != 0);
}

int main(void) {
    MP_RUN(peek_game_and_dlc);
    MP_RUN(peek_odd_content_id);
    MP_RUN(peek_update);
    MP_RUN(peek_refusals);
    MP_TEST_MAIN_END();
}
