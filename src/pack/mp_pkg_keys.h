// SPDX-License-Identifier: GPL-3.0-or-later
// The key material of a PS5 package's CNT (design D9), public only: the RSA-3072 moduli of the
// Prospero publishing tools, and what is wrapped under them.
//
//   entry 0x0010 (MP_PKG_KEYS_LEN bytes)        SHA3-256 of the content ID padded to 48; for each of the
//                                               seven passcode-derived keys k, SHA3-256(k) xor k; then
//                                               seven 384-byte wraps under the seven passcode moduli:
//                                               slot 0 wraps the ASCII passcode, slots 1-6 the keys
//   entry 0x0020 (MP_PKG_IMAGE_KEY_LEN bytes)   the wrap of the image key (EKPFS, derived key 1) under the
//                                               mount-image modulus, back to back, the last one cut
//   CNT+0x1000 (MP_PKG_HEADER_WRAP_LEN bytes)   the wrap of SHA3-256 of CNT[0..0x1000) under the metadata
//                                               modulus (the fourth passcode modulus, slot 3)
//
// A wrap is RSA PKCS#1 v1.5 public-key encryption with e = 65537 and the padding bytes 0xFF, not
// random (rsa.rs): the same input gives the same bytes, and the console accepts that padding. No
// private key is involved and none is in MaxPack: the console decrypts with the private halves.
//
// Ported from phantomptr/ps5upload (GPL-3.0-or-later), engine/crates/ps5upload-fpkg/src/rsa.rs, crypto.rs and cnt_write.rs at 0341b87.
//
// Deterministic; no global state and no OS call.
#ifndef MP_PKG_KEYS_H
#define MP_PKG_KEYS_H

#include <stddef.h>
#include <stdint.h>

#define MP_PKG_KEYS_LEN 2944u
#define MP_PKG_IMAGE_KEY_LEN 2048u
#define MP_PKG_HEADER_WRAP_LEN 384u
// crypto.rs DEFAULT_PASSCODE: the passcode of a debug package when none is chosen.
#define MP_PKG_DEFAULT_PASSCODE "00000000000000000000000000000000"

// The public moduli, 384 big-endian bytes each: the passcode moduli by slot (0-6; NULL past 6), the
// mount-image modulus and the metadata modulus (the same value as passcode slot 3).
const uint8_t *mp_pkg_passcode_modulus(unsigned slot);
const uint8_t *mp_pkg_mount_image_modulus(void);
const uint8_t *mp_pkg_metadata_modulus(void);

// rsa.rs pkcs1_encrypt for a 3072-bit modulus: the block 00 02, 0xFF up to the message, 00, the
// message (len bytes); then block^65537 mod modulus, big-endian, in out. The modulus is odd with its
// top byte not 0, as every RSA-3072 modulus. len at most 373; past it out is all zeros.
void mp_rsa3072_encrypt(const uint8_t modulus[384], const uint8_t *msg, size_t len, uint8_t out[384]);

// crypto.rs derive_pfs_key: SHA3-256(SHA3-256(BE32(index)) || SHA3-256(content ID, NUL-padded or cut to
// 48 bytes) || passcode). Index 1 is the image key (EKPFS); 3 and 4 key the protected entries. Here
// and in mp_pkg_keys_entry a NULL or empty passcode is MP_PKG_DEFAULT_PASSCODE.
void mp_pkg_pfs_key(const char *content_id, const char *passcode, uint32_t index, uint8_t out[32]);

// cnt_write.rs keys_entry: entry 0x0010.
void mp_pkg_keys_entry(const char *content_id, const char *passcode, uint8_t out[MP_PKG_KEYS_LEN]);
// cnt_write.rs image_key_entry: entry 0x0020, for the image key.
void mp_pkg_image_key(const uint8_t ekpfs[32], uint8_t out[MP_PKG_IMAGE_KEY_LEN]);
// cnt_write.rs's header wrap: the 384 bytes at CNT+0x1000, for SHA3-256 of CNT[0..0x1000).
void mp_pkg_header_wrap(const uint8_t digest[32], uint8_t out[MP_PKG_HEADER_WRAP_LEN]);

#endif
