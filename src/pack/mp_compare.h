// SPDX-License-Identifier: GPL-3.0-or-later
// Comparing two .p5z of the same game: which files of the dump each was made of are new, changed or
// removed. Only the two indexes are read (each file's path, size and SHA-256 is in the manifest), so it
// takes seconds and decompresses nothing; nothing is ever written, and an append that stopped is not
// undone (the .p5z is refused instead, as info --json --read-only says it).
#ifndef MP_COMPARE_H
#define MP_COMPARE_H

#include <stddef.h>
#include <stdint.h>

#include "mp_err.h"

enum { MP_CMP_NEW = 1, MP_CMP_CHANGED = 2, MP_CMP_REMOVED = 3 };

typedef struct {
    char *path;
    int status;                  // MP_CMP_NEW, MP_CMP_CHANGED or MP_CMP_REMOVED
    uint64_t old_size, new_size; // 0 for the side that does not have it
} mp_compare_file;

typedef struct {
    char title_id[16], old_version[16], new_version[16], title_name[128];
    uint64_t same_files, new_files, changed_files, removed_files;
    uint64_t new_bytes, changed_bytes, removed_bytes;   // new and changed: their size in the second
    uint64_t update_bytes;      // what an update would store: the new and changed files, uncompressed
    uint64_t total_bytes;       // the second's whole dump
    int mostly_changed;         // more than half of the second's bytes: as update's "mostly_changed"
    char **dlc_added, **dlc_removed;   // the addcontN/ folders only one of them has
    size_t ndlc_added, ndlc_removed;
    mp_compare_file *files;     // the files that differ, in path order (the same ones are only counted)
    size_t nfiles;
    // on failure, why as a code: "interrupted_append" (one has an append that stopped: opening it with
    // MaxPack puts it back first), "other_game", "not_p5z", "unreadable" (it
    // cannot be opened: damaged, or of a format this version does not read); NULL for any other
    const char *code;
    int which;                  // on failure: 1 or 2, the .p5z it is about (0: both, or neither)
} mp_compare_result;

// Compares the .p5z at a (the one before) with the one at b (after). 0 when it compared them, whatever
// it found; -1 with r->code and e on failure. mp_compare_free frees r either way.
int mp_compare_p5z(const char *a, const char *b, mp_compare_result *r, mp_err *e);
void mp_compare_free(mp_compare_result *r);

#endif
