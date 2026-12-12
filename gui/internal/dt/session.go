// SPDX-License-Identifier: GPL-3.0-or-later

package dt

import (
	"crypto/rand"
	"fmt"
	"io"
)

// SessionKeys are the keys and nonce prefixes of one encrypted channel, from the initiator's (console's) perspective:
// the 40-byte /dev/ncdt derivation is send key (16), receive key (16), send nonce prefix (4), receive nonce prefix (4).
// The source (us) uses Swapped, since we are the other endpoint.
type SessionKeys struct {
	SendKey   []byte
	RecvKey   []byte
	SendNonce []byte
	RecvNonce []byte
}

// KeysFromDerive splits the 40-byte derivation result.
func KeysFromDerive(out []byte) (SessionKeys, error) {
	if len(out) != 40 {
		return SessionKeys{}, fmt.Errorf("dt: derive result is %d bytes, want 40", len(out))
	}
	return SessionKeys{SendKey: out[0:16], RecvKey: out[16:32], SendNonce: out[32:36], RecvNonce: out[36:40]}, nil
}

// Swapped is the same channel seen from the other endpoint.
func (k SessionKeys) Swapped() SessionKeys {
	return SessionKeys{SendKey: k.RecvKey, RecvKey: k.SendKey, SendNonce: k.RecvNonce, RecvNonce: k.SendNonce}
}

// Deriver turns the two 16-byte handshake values into a channel's 40-byte key set. In production this is the jailbroken
// console's POST /api/transfer/derive; tests use a static one.
type Deriver interface {
	Derive(clientValue, serverValue []byte) ([]byte, error)
}

// Session carries one encrypted channel: the record layer plus the running send/receive sequence numbers.
type Session struct {
	rw      io.ReadWriter
	keys    SessionKeys
	recvSeq uint64
	sendSeq uint64
	sub     uint8 // the last command sent, when this end is the one that asks (client.go)
}

// serverHandshake performs the 64-byte authenticated-encryption exchange for the source (server) side and returns a
// ready Session. On the command channel the server sends first (commandFirst true); on the data channel it reads first.
// The derived keys are swapped for the server's perspective, and the empty completion record (sequence 0) is consumed.
func serverHandshake(rw io.ReadWriter, deriver Deriver, commandFirst bool) (*Session, error) {
	serverValue := make([]byte, 16)
	if _, err := rand.Read(serverValue); err != nil {
		return nil, err
	}
	readClient := func() ([]byte, error) {
		buf := make([]byte, 64)
		if _, err := io.ReadFull(rw, buf); err != nil {
			return nil, err
		}
		return buf[:16], nil
	}
	writeServer := func() error {
		_, err := rw.Write(append(serverValue, make([]byte, 48)...))
		return err
	}
	var clientValue []byte
	var err error
	if commandFirst {
		if err = writeServer(); err != nil {
			return nil, err
		}
		if clientValue, err = readClient(); err != nil {
			return nil, err
		}
	} else {
		if clientValue, err = readClient(); err != nil {
			return nil, err
		}
		if err = writeServer(); err != nil {
			return nil, err
		}
	}
	out, err := deriver.Derive(clientValue, serverValue)
	if err != nil {
		return nil, err
	}
	keys, err := KeysFromDerive(out)
	if err != nil {
		return nil, err
	}
	s := &Session{rw: rw, keys: keys.Swapped()}
	if _, err := ReadRecord(s.rw, s.keys.RecvKey, s.keys.RecvNonce, 0); err != nil {
		return nil, fmt.Errorf("dt: completion record: %w", err)
	}
	s.recvSeq = 1
	s.sendSeq = 0
	return s, nil
}

// recv reads the next record from the peer.
func (s *Session) recv() ([]byte, error) {
	b, err := ReadRecord(s.rw, s.keys.RecvKey, s.keys.RecvNonce, s.recvSeq)
	if err != nil {
		return nil, err
	}
	s.recvSeq++
	return b, nil
}

// send writes one record to the peer.
func (s *Session) send(b []byte) error {
	if err := WriteRecord(s.rw, s.keys.SendKey, s.keys.SendNonce, s.sendSeq, b); err != nil {
		return err
	}
	s.sendSeq++
	return nil
}

// recvCommand reads a command header and, unless it is the echo quirk, its body.
func (s *Session) recvCommand() (CommandHeader, []byte, error) {
	hb, err := s.recv()
	if err != nil {
		return CommandHeader{}, nil, err
	}
	h, err := ParseCommandHeader(hb)
	if err != nil {
		return CommandHeader{}, nil, err
	}
	var body []byte
	if h.BodySize != 0 && !(h.Cmd == 0x92 && h.BodySize == echoQuirkSize) {
		body, err = s.recvBody(h.BodySize)
		if err != nil {
			return CommandHeader{}, nil, err
		}
	}
	return h, body, nil
}

// recvBody accumulates records until size bytes have arrived.
func (s *Session) recvBody(size uint64) ([]byte, error) {
	out := make([]byte, 0, size)
	for uint64(len(out)) < size {
		chunk, err := s.recv()
		if err != nil {
			return nil, err
		}
		if len(chunk) == 0 {
			return nil, fmt.Errorf("dt: empty body chunk")
		}
		out = append(out, chunk...)
	}
	return out, nil
}

// sendResponse sends a response header (with the given result) and the body in BodyChunk-sized records. declaredSize
// is the size written in the header (defaults to len(body) when zero and body is non-empty).
func (s *Session) sendResponse(h CommandHeader, result uint32, body []byte, declaredSize uint64) error {
	if declaredSize == 0 {
		declaredSize = uint64(len(body))
	}
	hdr := CommandHeader{Cmd: h.Cmd, Sub: h.Sub, Version: h.Version, Result: result, BodySize: declaredSize}
	if err := s.send(hdr.Pack()); err != nil {
		return err
	}
	for off := 0; off < len(body); off += BodyChunk {
		end := off + BodyChunk
		if end > len(body) {
			end = len(body)
		}
		if err := s.send(body[off:end]); err != nil {
			return err
		}
	}
	return nil
}

const echoQuirkSize = 4_000_000
