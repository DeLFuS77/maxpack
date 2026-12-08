// SPDX-License-Identifier: GPL-3.0-or-later

// Package dt implements the PlayStation "Data Transfer" protocol MaxPack speaks to pose as the source console, so a
// save can be sent to a retail PS5 without a jailbreak (DESIGN.md "Transfer to another console"). The protocol was
// learned from earthonion's GarlicTransfer (GPL-3.0): this is MaxPack's own implementation of the interoperability
// facts (packet shapes, buffer layouts, record framing), with no code copied. The jailbroken console provides the
// session keys (POST /api/transfer/derive) and the decrypted save files (an open backup); this package does the rest.
package dt

import (
	"encoding/binary"
	"errors"
)

// GFP5 is the per-file record header the source streams before each file's bytes (opcode 0xB2). It is a fixed 1304-byte
// block; the file data follows in BodyChunk-sized records, and a terminating header ends the stream.
const (
	Gfp5HeaderSize = 1304
	gfp5Magic      = 0x35504647 // "GFP5" little-endian
	gfp5ModeReg    = 0x8180     // a regular file
	gfp5PathOff    = 276        // UTF-8, NUL-terminated
	gfp5PathMax    = 1024       // 276..1300
	// BodyChunk is the size of each file-data record; RecordMax caps one transport record.
	BodyChunk = 0x200000
	RecordMax = 0x400000
)

// Gfp5Header builds the 1304-byte header for a regular file: its entry id, its byte size, and its console path (for
// example "sce_sys/param.sfo"). An error if the path does not fit.
func Gfp5Header(fileID uint32, size uint64, path string) ([]byte, error) {
	p := []byte(path)
	if len(p)+1 > gfp5PathMax {
		return nil, errors.New("dt: gfp5 path too long")
	}
	h := make([]byte, Gfp5HeaderSize)
	binary.LittleEndian.PutUint32(h[0x00:], gfp5Magic)
	binary.LittleEndian.PutUint32(h[0x04:], fileID)
	binary.LittleEndian.PutUint64(h[0x20:], size)
	binary.LittleEndian.PutUint64(h[0xF0:], size)
	binary.LittleEndian.PutUint16(h[0x110:], gfp5ModeReg)
	h[274] = 0
	copy(h[gfp5PathOff:gfp5PathOff+len(p)], p)
	return h, nil
}

// Gfp5Final builds the terminating header that ends a save's stream: all zero except the magic, the entry id, and the
// final flag at byte 274.
func Gfp5Final(fileID uint32) []byte {
	h := make([]byte, Gfp5HeaderSize)
	binary.LittleEndian.PutUint32(h[0x00:], gfp5Magic)
	binary.LittleEndian.PutUint32(h[0x04:], fileID)
	h[274] = 1
	return h
}
