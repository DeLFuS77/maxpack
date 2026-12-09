// SPDX-License-Identifier: GPL-3.0-or-later

package dt

import (
	"bytes"
	"io"
	"net"
	"testing"
	"time"
)

func TestKeysFromDeriveAndSwap(t *testing.T) {
	out := make([]byte, 40)
	for i := range out {
		out[i] = byte(i)
	}
	k, err := KeysFromDerive(out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(k.SendKey, out[0:16]) || !bytes.Equal(k.RecvKey, out[16:32]) ||
		!bytes.Equal(k.SendNonce, out[32:36]) || !bytes.Equal(k.RecvNonce, out[36:40]) {
		t.Fatal("split wrong")
	}
	sw := k.Swapped()
	if !bytes.Equal(sw.SendKey, k.RecvKey) || !bytes.Equal(sw.RecvKey, k.SendKey) ||
		!bytes.Equal(sw.SendNonce, k.RecvNonce) || !bytes.Equal(sw.RecvNonce, k.SendNonce) {
		t.Fatal("swap wrong")
	}
	if _, err := KeysFromDerive(out[:10]); err == nil {
		t.Error("short derive should error")
	}
}

// clientEcho plays the console (initiator) side of the command channel: it completes the handshake, sends a 0x92 echo
// command, and returns the echoed body.
func clientEcho(t *testing.T, conn net.Conn, out40, msg []byte) []byte {
	t.Helper()
	buf := make([]byte, 64)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Errorf("client read server value: %v", err)
		return nil
	}
	clientValue := bytes.Repeat([]byte{0xC1}, 16)
	if _, err := conn.Write(append(clientValue, make([]byte, 48)...)); err != nil {
		t.Errorf("client write: %v", err)
		return nil
	}
	keys, _ := KeysFromDerive(out40) // initiator perspective, no swap
	var sendSeq, recvSeq uint64
	write := func(b []byte) { _ = WriteRecord(conn, keys.SendKey, keys.SendNonce, sendSeq, b); sendSeq++ }
	write(nil)                               // completion
	write(CmdHeader(0x92, uint64(len(msg)))) // echo command header
	write(msg)                               // echo body
	hb, err := ReadRecord(conn, keys.RecvKey, keys.RecvNonce, recvSeq)
	if err != nil {
		t.Errorf("client read response header: %v", err)
		return nil
	}
	recvSeq++
	h, _ := ParseCommandHeader(hb)
	got := make([]byte, 0, h.BodySize)
	for uint64(len(got)) < h.BodySize {
		c, err := ReadRecord(conn, keys.RecvKey, keys.RecvNonce, recvSeq)
		if err != nil {
			t.Errorf("client read response body: %v", err)
			return nil
		}
		recvSeq++
		got = append(got, c...)
	}
	return got
}

func TestSessionHandshakeAndEcho(t *testing.T) {
	out := make([]byte, 40)
	for i := range out {
		out[i] = byte(0x40 + i)
	}
	srvConn, cliConn := net.Pipe()
	defer srvConn.Close()
	defer cliConn.Close()
	msg := bytes.Repeat([]byte("ping-"), 7)

	echoed := make(chan []byte, 1)
	go func() { echoed <- clientEcho(t, cliConn, out, msg) }()

	s, err := serverHandshake(srvConn, StaticDeriver{Out: out}, true)
	if err != nil {
		t.Fatalf("server handshake: %v", err)
	}
	h, body, err := s.recvCommand()
	if err != nil {
		t.Fatalf("recvCommand: %v", err)
	}
	if h.Cmd != 0x92 {
		t.Fatalf("cmd %#x", h.Cmd)
	}
	if err := s.sendResponse(h, 0, body, 0); err != nil {
		t.Fatalf("sendResponse: %v", err)
	}

	select {
	case got := <-echoed:
		if !bytes.Equal(got, msg) {
			t.Errorf("echo got %d bytes, want %d", len(got), len(msg))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for echo")
	}
}
