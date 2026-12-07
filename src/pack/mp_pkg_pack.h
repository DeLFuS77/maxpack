// SPDX-License-Identifier: GPL-3.0-or-later
// pack --pkg: the original files of a game into a PS5 debug package (.pkg) the console installs (design §4, D4-D6,
// D10, D12, D13, D15, D16). The files come from any source that gives them whole (mp_originals.h: a .p5z, a MaxPack
// image whose dump is whole, a dump, another tool's image or package, a game packed by another tool); the package
// writer (mp_pkg_out.h) takes them, Kraken-compressed. The PC's only (mp_cancel_check, mp_progress).
#ifndef MP_PKG_PACK_H
#define MP_PKG_PACK_H

#include <stdint.h>

#include "mp_complete.h"
#include "mp_err.h"
#include "mp_kraken_enc.h"

#define MP_PKG_STEM_MAX 63   // bytes of a package's name without .pkg (D17, the image rule)

// 1 when the file name of path is <stem>.pkg (ASCII case-insensitive), or that name and .maxpack-tmp, with a stem of
// 1 to MP_PKG_STEM_MAX bytes; else 0.
int mp_pkg_image_name_ok(const char *path);

// threads: in all, as pack --threads N counts them (0: all the CPU's): this thread reads the source and writes the
// package, and N - 1 (at least 1) compress its blocks; progress: the phases on stderr; leave_out_leftovers: as
// mp_pack_opts's; level: MP_KENC_STORED, _FAST, _BALANCED or _SMALLEST; passcode: the package's (NULL or "" for the
// default, 32 zeros), 32 printable characters.
typedef struct {
    unsigned threads;
    int progress;
    int leave_out_leftovers;
    mp_kenc_level level;
    const char *passcode;
} mp_pkg_pack_opts;

// What it wrote: the game's files that went in and their bytes (as the source gives them), the package's size, the
// files of the source the package leaves out (left_out: D4's, mp_pkg_excluded then an Unreal game's Saved/ tree; and
// those the source did not give it, a MaxPack image's originals it does not give back that the package leaves out
// anyway and the leftovers left out with leave_out_leftovers: none of them is in the package), the executables
// that are fake SELFs already whose NPDRM content ID the package set to its own (content_id_set: those whose 19 bytes
// said something else, zeros as a dump has them), the TITLE_ID of the package's sce_sys/param.json, the completeness
// of the source (counts only, as mp_pack_result's), why it stopped as a code for a front end (NULL when it says none),
// and a warning (static, NULL when none):
// "over_450_gib" when the package's size plus param.json's acSizeInGib (GiB; read at the top level or under addcont,
// a number or a string of digits) passes 450 GiB, the most a console on 13.x starts (ps5upload's package_limit.rs,
// not measured).
typedef struct {
    uint64_t files, bytes, output_size, left_out, content_id_set;
    char title_id[16];
    const char *code;
    const char *warning;
    mp_complete complete;
} mp_pkg_pack_result;

// The original files of the game at src into the new package dst (refused if it exists). In order, each refusal before
// anything is written: the source (mp_originals_open, mp_originals_gather: their codes, as mp_ffpfsc_pack's, but a
// MaxPack image may lack an original the package leaves out anyway, such as its dump's own fakelib/libSceAmpr.sprx,
// which a packed image does not give); what the package leaves out (D4); a source that is not a full game, by
// mp_pkg_is_game (D16: "not_a_game"); a name a package's PFS cannot hold (D15: "bad_names", each on stderr as
// "bad name: <path>: <why>"); no sce_sys/keystone ("no_keystone"); the files read whole before the stream (D12: every file
// the CNT carries, sce_sys/param.json, the licence pair and the game's own sce_sys/playgo-chunk.dat and
// playgo-scenario.json, each at most 256 MiB and at most 1 GiB in all, else "bad_input" naming the file); param.json
// rewritten (D6, mp_pkg_param_rewrite: "bad_input" when it refuses); sce_sys/license.dat for the content ID of the
// rewritten param.json (D10, mp_pkg_licence_ok, else "no_licence"); a tree the engine's package reader would refuse
// (more files and folders than it takes, a folder whose entries pass 256 MiB) or the format cannot hold (1 TiB)
// ("too_big"); the first 4 bytes of every file (the inode's module flag), and an executable that is a plain ELF (D5:
// "unsigned_executables", naming up to 10 of them and how many); the writer's own, at mp_pkg_out_open, before the
// output is created: a game whose layout map would be refused ("too_big"). Then the stream, in the inner image's order
// ("Packing"), and the read-back ("Verifying the package": "verify_failed"); a MaxPack image's files are checked
// against its maxpack.sums on the way, as read ("bad_input"); a packed game's damaged packs keep mp_import's codes. On
// the way too, every executable (D5's names) that is a fake SELF already (mp_pkg_fself_content_id_at) gets the first 19
// bytes of the package's content ID in its NPDRM block, as ps5upload's builds write it (its fself.rs); the read-back
// expects them there. A cancel (mp_cancel_request) stops it with "cancelled" and code NULL. dst is deleted on any
// failure. 0, or -1 with e set.
int mp_pkg_pack(const char *src, const char *dst, const mp_pkg_pack_opts *o, mp_pkg_pack_result *r, mp_err *e);

// What pack --pkg accepts a MaxPack image not giving back from its original dump (mp_originals_gather's left_out_anyway):
// the image's own AMPR runtime and packs (mp_import_left_out) only, NULL for any other path. Not all of mp_pkg_excluded:
// the game's old PlayGo files are in it, and the package's PlayGo counts read them.
const char *mp_pkg_image_left_out(const char *path);

#endif
