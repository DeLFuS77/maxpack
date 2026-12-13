// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"io"
)

// A save file some games keep packed (compressed in pieces): MaxPack reads and changes it unpacked, as the game
// does once it has loaded it, and packs it again when the copy is saved. The editor, the search, the comparison and
// the cheats all see the unpacked bytes, and the file's size is the unpacked one while the copy is open.

// savesPacked is such a file of a copy opened: its bytes unpacked, and how they are packed again.
type savesPacked struct {
	plain []byte
	pack  func(plain []byte) ([]byte, error)
	// its length as it is kept in the copy
	stored int64
}

const (
	// what MaxPack reads of a packed file, and unpacks of it, at most
	savesPackedMaxRaw   = 64 << 20
	savesPackedMaxPlain = 256 << 20
)

// savesContainers are the packings known: each gives the file unpacked, or nil when the bytes are not of it.
var savesContainers = []func(raw []byte) *savesPacked{zlibPiecesOpen}

// savesPackedStart tells whether a file that starts with these bytes may be of a packing known.
func savesPackedStart(start []byte) bool {
	return bytes.Equal(start, zlibPiecesMagic)
}

// savesUnpack gives a file's bytes unpacked when they are of a packing known.
func savesUnpack(raw []byte) *savesPacked {
	for _, open := range savesContainers {
		if p := open(raw); p != nil {
			return p
		}
	}
	return nil
}

// Pieces of zlib, as the saves of Death Stranding are (checkpoint.dat): 8 bytes that name the packing, the number of
// pieces, the length of each piece as it is stored, 68 bytes MaxPack keeps as they are, and the pieces: the length
// each unpacks to (8 bytes, big-endian, the same in all of them) and a zlib stream of exactly that many bytes.
var zlibPiecesMagic = []byte{0x2a, 0x26, 0xf4, 0xdd, 0x69, 0x39, 0x93, 0xfb}

const (
	zlibPiecesKept = 68
	// what one piece unpacks to, at most
	zlibPieceMax = 16 << 20
)

func zlibPiecesOpen(raw []byte) *savesPacked {
	if len(raw) < 12 || !bytes.Equal(raw[:8], zlibPiecesMagic) {
		return nil
	}
	n := int(binary.LittleEndian.Uint32(raw[8:]))
	head := 12 + 4*n + zlibPiecesKept
	if n < 1 || n > 1<<16 || head > len(raw) {
		return nil
	}
	at, piece := head, 0
	var plain, first []byte
	for i := 0; i < n; i++ {
		stored := int(binary.LittleEndian.Uint32(raw[12+4*i:]))
		if stored < 8 || stored > len(raw)-at {
			return nil
		}
		chunk := raw[at : at+stored]
		if i == 0 {
			first = chunk[:8]
			if size := binary.BigEndian.Uint64(first); size < 1 || size > zlibPieceMax {
				return nil
			}
			piece = int(binary.BigEndian.Uint64(first))
		} else if !bytes.Equal(chunk[:8], first) {
			return nil
		}
		in := bytes.NewReader(chunk[8:])
		z, err := zlib.NewReader(in)
		if err != nil {
			return nil
		}
		// one byte more than the piece should hold, so a longer one is seen
		out, err := io.ReadAll(io.LimitReader(z, int64(piece)+1))
		if err != nil || len(out) != piece || in.Len() != 0 || len(plain)+piece > savesPackedMaxPlain {
			return nil
		}
		plain = append(plain, out...)
		at += stored
	}
	if at != len(raw) {
		return nil
	}
	start := append([]byte(nil), raw[:12]...)
	kept := append([]byte(nil), raw[12+4*n:head]...)
	first = append([]byte(nil), first...)
	return &savesPacked{plain: plain, pack: func(plain []byte) ([]byte, error) {
		if len(plain) != n*piece {
			return nil, errors.New("the file unpacked is of another length")
		}
		lengths := make([]byte, 4*n)
		var body bytes.Buffer
		for i := 0; i < n; i++ {
			before := body.Len()
			body.Write(first)
			z := zlib.NewWriter(&body)
			z.Write(plain[i*piece : (i+1)*piece])
			if err := z.Close(); err != nil {
				return nil, err
			}
			binary.LittleEndian.PutUint32(lengths[4*i:], uint32(body.Len()-before))
		}
		out := make([]byte, 0, len(start)+len(lengths)+len(kept)+body.Len())
		return append(append(append(append(out, start...), lengths...), kept...), body.Bytes()...), nil
	}}
}
