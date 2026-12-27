// SPDX-License-Identifier: GPL-3.0-or-later
// The PlayGo tables of a PS5 package, generated (design D7), never copied from the game:
//
//   playgo-chunk.dat        "plgx" version 0x1000: n chunks, each an equal slice of the data on 64 KiB
//                           boundaries (the first units % n one unit longer), chunk 0 also owning the
//                           rest of the image up to the container (the file system's metadata); one
//                           chunk is one mchunk over [0, cnt_offset) with no labels, the shape the
//                           installing single-chunk packages have. The language mask at 0x38 and each
//                           chunk's own mask stay all ones. The mchunk count is the byte at 0x20 and a
//                           chunk's mchunk list is u32 entries; every table 16-byte aligned.
//   playgo-hash-table.dat   a "\x7FFLT" header and each file's flat path table hash, sorted
//   playgo-ficm.dat         a 16-byte header and a u16 chunk id per hash-table entry, the chunk
//                           holding the start of that file
//   playgo-scenario.json    one play-mode scenario declaring the game's own languages: its own
//                           playgo-scenario.json's list, else the languages of its playgo-chunk.dat's
//                           mask, else all 31 starting in param.json's default language
//
// How many chunks: at least as many as the game may ask PlayGo about. A package with only chunk 0
// answers a question about any other chunk with 0x80B2000C (measured on FW 13.60 by ps5upload).
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/playgo.rs and cnt_write.rs at 0341b87.
//
// Deterministic; no global state and no OS call.
#ifndef MP_PKG_PLAYGO_H
#define MP_PKG_PLAYGO_H

#include <stddef.h>
#include <stdint.h>

#include "mp_err.h"

// playgo.rs MAX_CHUNKS: the most chunks the format's scenario table and the SDK allow.
#define MP_PKG_PLAYGO_MAX_CHUNKS 255u

// The generated tables (each malloc'd) and the chunk map they declare. chunks: the chunks declared
// (the count asked for, lowered when the data has fewer 64 KiB units). mchunks[0..nmchunks): each
// mchunk's {offset, size} in the package; chunk k owns mchunk k, and chunk 0 also owns mchunk
// chunks when nmchunks is chunks + 1 (the tail up to the container). One chunk: one mchunk.
typedef struct {
    uint8_t *chunk_dat, *hash_table, *ficm, *scenario;
    size_t chunk_dat_len, hash_table_len, ficm_len, scenario_len;
    uint16_t chunks;
    uint64_t (*mchunks)[2];
    size_t nmchunks;
} mp_pkg_playgo;

// The chunks a package of this game declares (playgo.rs chunks_for_game with a floor of 1): the
// count the game's own playgo-chunk.dat declares (the u16 at 0x0A of a "plgx" table), and one past
// the highest Unreal pak chunk (pakchunk<N> starting a .pak, .utoc or .ucas file name, any letter
// case), whichever is more; at least 1, at most 255. game_chunk_dat may be NULL (n 0).
uint16_t mp_pkg_playgo_chunks_for_game(const uint8_t *game_chunk_dat, size_t n, const char *const *paths,
                                       size_t npaths);

// The four tables (playgo.rs build, cnt_write.rs game_languages and playgo_scenario_extra) for an
// image whose files are paths[i], each where its bytes are stored, as stream.rs gives them: from
// mount_off[i] in the package (0x10000 + the stored offset) for sizes[i] bytes. For a compressed
// image that is the stored extent of the file's blocks (0x10000 + the lowest stored_at, and the span
// up to the end of its last block), not its logical offset and size; for a file without blocks, its
// stored position and 0. The data's end sets the chunks' slices and the tail mchunk, so sizes that
// reach too far change the tables. The image's container starts at cnt_offset,
// in `chunks` chunks (1-255). game_scenario, game_chunk_dat and param_json are the game's own
// sce_sys/playgo-scenario.json, sce_sys/playgo-chunk.dat and sce_sys/param.json, for the languages
// only (each may be NULL, its length 0). Refuses, with *e, a content ID that is not 36 characters, a
// chunk count out of range, a file whose end passes 2^64. 0, or -1 with *out zeroed.
int mp_pkg_playgo_build(const char *content_id, const char *const *paths, const uint64_t *mount_off,
                        const uint64_t *sizes, size_t n, uint64_t cnt_offset, uint16_t chunks,
                        const uint8_t *game_scenario, size_t scen_len, const uint8_t *game_chunk_dat,
                        size_t chunk_len, const uint8_t *param_json, size_t param_len, mp_pkg_playgo *out,
                        mp_err *e);

// A game with more than one play mode keeps its own layout (ps5upload's playgo.rs OwnLayout, at 5f013ea): with the
// one scenario a generated table declares, its second mode (Uncharted's The Lost Legacy, The Last of Us's Left Behind)
// closes or black-screens. Kept: its chunk count, each chunk's record and label, its scenarios, the default one, the
// language mask and its playgo-scenario.json. Not kept: where the chunks lay in its own image. Chunk 0 holds the game
// and the tail; every other chunk is a MP_PKG_PLAYGO_HOLDER_LEN file of zeros named mp_pkg_playgo_holder(k), stored
// after all the game's data in chunk order.
#define MP_PKG_PLAYGO_HOLDER_LEN (1u << 20)
#define MP_PKG_PLAYGO_HOLDER_NAME 32u   // room for a holder's path
void mp_pkg_playgo_holder(unsigned k, char name[MP_PKG_PLAYGO_HOLDER_NAME]);
// k of a holder's path, or -1.
long mp_pkg_playgo_holder_index(const char *path);

// The game's chunk count when its layout is to be kept; else 0 and the package is generated as mp_pkg_playgo_build
// does, with *why NULL when the game declares one play mode (or none), or the reason when it declares several and its
// playgo-chunk.dat cannot be used.
uint16_t mp_pkg_playgo_own(const uint8_t *game_scenario, size_t scen_len, const uint8_t *game_chunk_dat,
                           size_t chunk_len, const char *const *paths, size_t npaths, const char **why);

// mp_pkg_playgo_build keeping the game's layout: chunks is what mp_pkg_playgo_own gave, and paths hold a holder for
// every chunk past 0 after the game's data. 0, or -1 with *e and *out zeroed.
int mp_pkg_playgo_build_own(const char *content_id, const char *const *paths, const uint64_t *mount_off,
                            const uint64_t *sizes, size_t n, uint64_t cnt_offset, uint16_t chunks,
                            const uint8_t *game_scenario, size_t scen_len, const uint8_t *game_chunk_dat,
                            size_t chunk_len, const uint8_t *param_json, size_t param_len, mp_pkg_playgo *out,
                            mp_err *e);

void mp_pkg_playgo_free(mp_pkg_playgo *p);

#endif
