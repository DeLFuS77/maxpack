// SPDX-License-Identifier: GPL-3.0-or-later
// What goes into a PS5 package, and the param.json the package carries (design D4, D5, D6, D10, D16).
//
//   mp_pkg_excluded        the files left out: dumper and packaging leftovers (ps5upload's
//                          sdk_rules::excluded, but for sce_sys/license.dat and license.info, which the
//                          CNT carries, D10), the AMPR emulator and its packs, maxpack.sums
//   mp_pkg_is_unreal,      an Unreal game's <Project>/Saved/ tree, a run's leftovers (only in a game
//   mp_pkg_unreal_saved    that has <Project>/Content/Paks/*.pak|utoc|ucas)
//   mp_pkg_is_executable,  an executable by its name (D5); one that would need fake-signing and is a plain
//   mp_pkg_is_plain_elf    ELF (D5)
//   mp_pkg_fself_content_id_at
//                          where an executable that is a fake SELF already holds its NPDRM content ID, which
//                          a package sets to its own (fself.rs)
//   mp_pkg_licence_ok      the game's own sce_sys/license.dat is usable (D10: no key involved)
//   mp_pkg_is_game         a full game (D16)
//   mp_pkg_param_rewrite   sce_sys/param.json as the console needs it (D6), in build.rs's order: DRM type,
//                          launch fields, content and title ID, size class; then kernel.appSizeInGib
//                          dropped, MaxPack's own step (not build.rs's), added after a console test
//
// The rewrites edit the file's bytes where the values are and change nothing else (formatting, key
// order, a byte-order mark, CRLF): the engine's mp_json only finds values, it never writes them.
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/sdk_rules.rs
// (excluded, is_unreal_game, unreal_saved, size_class_rewrite, choose_size_class, set_number,
// number_value_span) and source.rs (drm_rewrite, launch_rewrite, content_id_rewrite, content_id,
// content_version_word, string_value_span, set_string_value, insert_raw_field, remove_string_field,
// blank_string_array) and fself.rs (executable, self_header, fself_header_size, fself_content_id_at,
// CONTENT_ID_PREFIX) at 0341b87.
//
// Deterministic; no global state and no OS call.
#ifndef MP_PKG_RULES_H
#define MP_PKG_RULES_H

#include <stddef.h>
#include <stdint.h>

#include "mp_err.h"

// Why path (a source-relative, '/'-separated path) stays out of the package, or NULL when it belongs in
// it. Letter case does not matter. The reason is a static string. Left out: the folders sce_suppl/,
// sce_sc/, decrypted/, .gp5-assets/, playgo-languages/ (with something below them, at the root); *.gp4,
// *.gp5, *.esbak; entitlements.txt and entitlement_key.dat at the root; *.playgo-scenario.json; in
// sce_sys/ itself disc_info.dat, ext_info.dat, imagedigs.dat, playgo-chunk.dat, playgo-hash-table.dat,
// playgo-ficm.dat, playgo-scenario.json, playgo-manifest.xml, playgo-chunk.crc, pfsimage.xml,
// pfs-region-hints.json, param.sfo, param_cp_values.json, pronunciation.sig, origin-deltainfo.dat,
// target-deltainfo.dat, origin-param.json, target-param.json, origin-relocinfo.dat, target-relocinfo.dat;
// sce_sys/*.auth_info; and, at the root, the AMPR emulator and packs: fakelib/libSceAmpr.sprx,
// ampr_emu.index, ampr_zstd*, ampr_lz4*, ampr_assets*, ampr_commands.bin, apr_emu.log, ampr_emu.log,
// maxpack.sums. NOT left out: sce_sys/license.dat and sce_sys/license.info (mp_pkg_cnt_role routes
// them to the CNT), sce_sys/param.json, the rest of fakelib/.
const char *mp_pkg_excluded(const char *path);

// 1 if paths[0..n) hold <Project>/Content/Paks/<name>.pak, .utoc or .ucas (exactly four components,
// '/' at either end ignored, case ignored), the mark of an Unreal Engine game.
int mp_pkg_is_unreal(const char *const *paths, size_t n);
// Why path (a file or a folder) of an Unreal game stays out, else NULL: anything under a Saved folder
// one level below the root (Engine/Saved/..., <Project>/Saved/..., but not sce_sys/), and deeper down
// only <dir>/Saved/Config/<platform>/*.ini. The caller asks only in a game mp_pkg_is_unreal accepts.
const char *mp_pkg_unreal_saved(const char *path);

// 1 if path (a '/'-separated path) names an executable: eboot*.bin, *.elf, *.self, *.prx, *.sprx, any
// case, in any folder.
int mp_pkg_is_executable(const char *path);

// 1 if path is a file that would be fake-signed (mp_pkg_is_executable) whose first bytes head are
// "\x7F" "ELF" (plain, unsigned). A SELF of either magic (54 14 F5 EE, 4F 15 3D 1D) is not.
int mp_pkg_is_plain_elf(const char *path, const uint8_t head[4]);

// The bytes of a content ID an NPDRM control block holds (make_fself's
// SELF_NPDRM_CONTROL_BLOCK_CONTENT_ID_SIZE): its first 19, UP0000-PPSA01234_00 of a 36-character one.
#define MP_PKG_CID_PREFIX 19

// Where a file that is a fake SELF already holds its NPDRM content ID (MP_PKG_CID_PREFIX bytes), from
// head[0..n), its first bytes, and size, the file's: 0 when it is not one, and is left as it is. One is a
// SELF of either magic in the header make_fself writes (version 00 01 01 12, key type 0x101 at 8) whose
// header size hs (a u16 at 0xC) is at least 0x70, at most size and at most n; its ex-info, right before
// its NPDRM block, says program type 1, fake (a u64 at hs - 0x70 + 8), and its NPDRM block (at hs - 0x30)
// is of type 3 (a u16): the content ID is then at hs - 0x30 + 0x10. Left as they are: a Sony-signed SELF
// (another program type; the same header and blocks), make_fself's newer header (version 0x10, key type
// 0x10000101: its block layout is not confirmed), any other layout. Whether the file is an executable is
// the caller's (mp_pkg_is_executable).
size_t mp_pkg_fself_content_id_at(const uint8_t *head, size_t n, uint64_t size);

// 1 if lic[0..n) is a licence the package can carry (D10): 1024 bytes, "RIF\0" at 0, content_id (36
// characters) at 0x20, and at 0x260 the IV SHA-256(content ID zero-padded to 48 bytes)[0:16]. The
// signature and the encrypted secret are not looked at (they need Sony keys).
int mp_pkg_licence_ok(const uint8_t *lic, size_t n, const char *content_id);

// 1 only for a full game: the content class mp_pkg_content_class gives param_json with has_eboot is a
// game (type 0x20). An app (0x26), additional content (0x21) or no eboot.bin: 0 (D16).
int mp_pkg_is_game(const uint8_t *param_json, size_t n, int has_eboot);

// D6 in build.rs's order. in[0..n) is the game's param.json (a byte-order mark and CRLF welcome); unpacked
// and files the size and count of the game's files without param.json itself (the size class is chosen
// from them). *out is malloc'd, *out_len bytes (the file with only these values changed):
//   applicationDrmType            "free" (any value but "standard", case aside) becomes "standard"
//   versionFileUri                emptied
//   originContentVersion,
//   targetContentVersion          removed, with the comma that joined them to their neighbour
//   addcont.serviceIdForSharing   each id blanked to spaces of the same length
//   contentId, titleId            titleId made to agree with contentId (the part between its first '-'
//                                 and first '_'), added if absent; contentId is the file's own
//   attributePub                  the size class (0 standard, 1 and 2 large package), added if absent,
//                                 and kernel.addcontMountLevel brought down if the size needs it; a
//                                 param.json whose applicationCategoryType is not 0 keeps both
//   kernel.appSizeInGib           removed (member and joining comma, whatever its value), after the others,
//                                 MaxPack's own step (not build.rs's), added after a console test: the
//                                 console's mount of a fake package refused it; nothing else of kernel
//                                 changes, and an appSizeInGib anywhere else stays
// content_id gets the package's content ID, read from the file's contentId (36 characters of
// [A-Za-z0-9_-]); *content_version the BCD word of its contentVersion ("01.002.001" is 0x01002001), 0 if
// it has none or not of the form MM.mmm.ppp. Refuses (-1, with *e, *out NULL): memory, a file that is not
// JSON, one without a contentId of that form, an addcontMountLevel above 2, a size that needs more files
// than a large package takes. content_version may be NULL.
int mp_pkg_param_rewrite(const uint8_t *in, size_t n, uint64_t unpacked, uint64_t files, uint8_t **out,
                         size_t *out_len, char content_id[37], uint32_t *content_version, mp_err *e);

#endif
