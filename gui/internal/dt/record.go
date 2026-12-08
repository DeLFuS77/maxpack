// SPDX-License-Identifier: GPL-3.0-or-later

package dt

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"fmt"
	"io"
)

// Each Data Transfer channel frames its traffic as AES-128-GCM records. A record is a 24-byte little-endian header
// (version = 8, sequence, padded plaintext size) used as the GCM additional data, then the ciphertext and its 16-byte
// tag. The nonce is the 4-byte channel prefix followed by the sequence as little-endian 8 bytes. The keys and nonce
// prefixes come from the jailbroken console's /dev/ncdt derivation (POST /api/transfer/derive): 40 bytes = send key
// (16), receive key (16), send nonce prefix (4), receive nonce prefix (4).
const (
	recordVersion    = 8
	RecordHeaderSize = 24
	gcmTagSize       = 16
	NoncePrefixSize  = 4
	KeySize          = 16
)

// pad appends (count-1) zero bytes then the byte count, where count = 16 - len%16 (always 1..16 bytes added).
func pad(plaintext []byte) []byte {
	count := 16 - len(plaintext)%16
	out := make([]byte, len(plaintext)+count)
	copy(out, plaintext)
	out[len(out)-1] = byte(count)
	return out
}

// unpad reverses pad: the last byte is the number of bytes to drop.
func unpad(padded []byte) ([]byte, error) {
	if len(padded) == 0 {
		return nil, fmt.Errorf("dt: empty plaintext")
	}
	count := int(padded[len(padded)-1])
	if count < 1 || count > 16 || count > len(padded) {
		return nil, fmt.Errorf("dt: invalid record padding (%d)", count)
	}
	return padded[:len(padded)-count], nil
}

func nonce(prefix []byte, seq uint64) []byte {
	n := make([]byte, NoncePrefixSize+8)
	copy(n, prefix)
	binary.LittleEndian.PutUint64(n[NoncePrefixSize:], seq)
	return n
}

func gcmFor(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// WriteRecord encrypts one record and writes it to w.
func WriteRecord(w io.Writer, key, noncePrefix []byte, seq uint64, plaintext []byte) error {
	gcm, err := gcmFor(key)
	if err != nil {
		return err
	}
	padded := pad(plaintext)
	header := make([]byte, RecordHeaderSize)
	binary.LittleEndian.PutUint64(header[0:], recordVersion)
	binary.LittleEndian.PutUint64(header[8:], seq)
	binary.LittleEndian.PutUint64(header[16:], uint64(len(padded)))
	ct := gcm.Seal(nil, nonce(noncePrefix, seq), padded, header)
	if _, err := w.Write(header); err != nil {
		return err
	}
	_, err = w.Write(ct)
	return err
}

// ReadRecord reads and decrypts one record from r, checking the header's version and that its sequence is the one
// expected.
func ReadRecord(r io.Reader, key, noncePrefix []byte, seq uint64) ([]byte, error) {
	header := make([]byte, RecordHeaderSize)
	if _, err := io.ReadFull(r, header); err != nil {
		return nil, err
	}
	version := binary.LittleEndian.Uint64(header[0:])
	wireSeq := binary.LittleEndian.Uint64(header[8:])
	size := binary.LittleEndian.Uint64(header[16:])
	if version != recordVersion || wireSeq != seq || size > RecordMax {
		return nil, fmt.Errorf("dt: unexpected record header (version %d, seq %d, size %d)", version, wireSeq, size)
	}
	gcm, err := gcmFor(key)
	if err != nil {
		return nil, err
	}
	ct := make([]byte, int(size)+gcmTagSize)
	if _, err := io.ReadFull(r, ct); err != nil {
		return nil, err
	}
	padded, err := gcm.Open(nil, nonce(noncePrefix, seq), ct, header)
	if err != nil {
		return nil, err
	}
	return unpad(padded)
}

// CmdSize is the length of a command header.
const CmdSize = 16

// CommandHeader is the 16-byte header that opens each command/body: cmd, sub, protocol version, result, body size.
type CommandHeader struct {
	Cmd      uint8
	Sub      uint8
	Version  uint16
	Result   uint32
	BodySize uint64
}

// Pack serialises the header (little-endian).
func (c CommandHeader) Pack() []byte {
	b := make([]byte, CmdSize)
	b[0] = c.Cmd
	b[1] = c.Sub
	binary.LittleEndian.PutUint16(b[2:], c.Version)
	binary.LittleEndian.PutUint32(b[4:], c.Result)
	binary.LittleEndian.PutUint64(b[8:], c.BodySize)
	return b
}

// ParseCommandHeader reads a 16-byte command header.
func ParseCommandHeader(b []byte) (CommandHeader, error) {
	if len(b) != CmdSize {
		return CommandHeader{}, fmt.Errorf("dt: command header is %d bytes", CmdSize)
	}
	return CommandHeader{
		Cmd:      b[0],
		Sub:      b[1],
		Version:  binary.LittleEndian.Uint16(b[2:]),
		Result:   binary.LittleEndian.Uint32(b[4:]),
		BodySize: binary.LittleEndian.Uint64(b[8:]),
	}, nil
}

// CmdHeader builds a request command header (sub 2, firmware-13 protocol version, result 0).
func CmdHeader(cmd uint8, bodySize uint64) []byte {
	return CommandHeader{Cmd: cmd, Sub: 2, Version: 0x130, Result: 0, BodySize: bodySize}.Pack()
}
