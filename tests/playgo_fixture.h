// SPDX-License-Identifier: GPL-3.0-or-later
// A game's own PlayGo files with two play modes, as Uncharted: Legacy of Thieves and The Last of Us Part I declare
// them: n chunks, mode 0 is chunks 0..split-1, mode 1 (the default) chunk 0 and split..n-1. The table's mchunks are
// its own image's; its labels, language mask and chunk 2's own language are what a package has to keep.
#ifndef PLAYGO_FIXTURE_H
#define PLAYGO_FIXTURE_H

#include <stdint.h>
#include <stdio.h>
#include <string.h>

#define TWO_MODES_JSON                                                                                             \
    "{\"scenarioCount\":2,\"scenarioDefaultId\":1,\"scenarios\":[{\"id\":0,\"type\":\"playmode\"},"               \
    "{\"id\":1,\"type\":\"playmode\"}],\"chunkDefaultLanguage\":\"en-US\",\"chunkSupportedLanguages\":[\"en-US\"]}"
#define ONE_MODE_JSON "{\"scenarioCount\":1,\"scenarios\":[{\"id\":0,\"type\":\"playmode\"}]}"

#define FIXTURE_MAX 0x4000u

static void fx_put(uint8_t *p, uint64_t v, int n) {
    for (int i = 0; i < n; i++) p[i] = (uint8_t)(v >> (8 * i));
}

// The table into d (FIXTURE_MAX bytes, n <= 64); its length. scenarios: 1 or 2.
static size_t two_mode_table(uint8_t *d, unsigned n, unsigned split, unsigned scenarios) {
    char labels[1024];
    size_t ll = 0;
    uint32_t label_at[64];
    for (unsigned k = 0; k < n; k++) {
        label_at[k] = (uint32_t)ll;
        ll += (size_t)snprintf(labels + ll, sizeof labels - ll, "Part %u", k) + 1;
    }
    static const char names[] = "Uncharted 4\0The Lost Legacy";
    unsigned ids = split + 1 + (n - split);
    const size_t sizes[7] = {n * 0x20, n * 4, ll, n * 0x10, scenarios * 0x20, (scenarios > 1 ? ids : split) * 2,
                             sizeof names};
    size_t off[7], at = 0x100;
    for (int i = 0; i < 7; i++) {
        off[i] = at;
        at = (at + sizes[i] + 15) / 16 * 16;
    }
    memset(d, 0, at);
    memcpy(d, "plgx", 4);
    fx_put(d + 0x04, 0x1000, 2);
    fx_put(d + 0x0A, n, 2);
    fx_put(d + 0x0E, scenarios, 2);
    fx_put(d + 0x10, at, 4);
    fx_put(d + 0x14, scenarios - 1, 2);
    fx_put(d + 0x38, 0x4000000000000000ull, 8);
    for (int i = 0; i < 7; i++) {
        fx_put(d + 0xC0 + i * 8, off[i], 4);
        fx_put(d + 0xC4 + i * 8, sizes[i], 4);
    }
    for (unsigned k = 0; k < n; k++) {
        uint8_t *r = d + off[0] + k * 0x20;
        r[0] = 0x80;
        r[2] = 0x03;
        fx_put(r + 4, 1, 4);
        fx_put(r + 0x10, k == 2 ? 0x2000000000000000ull : UINT64_MAX, 8);
        fx_put(r + 0x18, k * 4, 4);
        fx_put(r + 0x1C, label_at[k], 4);
        fx_put(d + off[1] + k * 4, k, 4);
        fx_put(d + off[3] + k * 0x10, (uint64_t)k * 0x300000, 8);
        fx_put(d + off[3] + k * 0x10 + 8, 0x300000, 8);
    }
    memcpy(d + off[2], labels, ll);
    unsigned w = 0;
    for (unsigned s = 0; s < scenarios; s++) {
        uint8_t *r = d + off[4] + s * 0x20;
        unsigned count = s == 0 ? split : 1 + (n - split);
        r[0] = 0x21;
        fx_put(r + 0x14, 1, 2);
        fx_put(r + 0x16, count, 2);
        fx_put(r + 0x18, w * 2, 4);
        fx_put(r + 0x1C, s ? 12 : 0, 4);
        for (unsigned i = 0; i < count; i++) fx_put(d + off[5] + 2 * w++, s == 0 || i == 0 ? i : split + i - 1, 2);
    }
    memcpy(d + off[6], names, sizeof names);
    return at;
}

#endif
