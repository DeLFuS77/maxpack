// SPDX-License-Identifier: GPL-3.0-or-later

package dt

import (
	"bytes"
	"testing"
)

func TestPadUnpad(t *testing.T) {
	// len%16 != 0: count = 16 - r; last byte = count; (count-1) zeros before it.
	p := pad([]byte("abc")) // 3 -> count 13
	if len(p) != 16 || p[len(p)-1] != 13 {
		t.Fatalf("pad abc: len %d last %d", len(p), p[len(p)-1])
	}
	// Aligned input gets a whole extra block (count 16).
	p = pad(bytes.Repeat([]byte{1}, 16))
	if len(p) != 32 || p[len(p)-1] != 16 {
		t.Fatalf("pad aligned: len %d last %d", len(p), p[len(p)-1])
	}
	for _, in := range [][]byte{nil, []byte("x"), []byte("sixteen bytes!!!"), bytes.Repeat([]byte{7}, 100)} {
		got, err := unpad(pad(in))
		if err != nil {
			t.Fatalf("unpad(pad(%q)): %v", in, err)
		}
		if !bytes.Equal(got, in) {
			t.Errorf("round trip %q -> %q", in, got)
		}
	}
}

func TestUnpadRejectsBad(t *testing.T) {
	if _, err := unpad(nil); err == nil {
		t.Error("empty should fail")
	}
	if _, err := unpad([]byte{0}); err == nil {
		t.Error("count 0 should fail")
	}
	if _, err := unpad([]byte{0x20}); err == nil {
		t.Error("count 32 should fail")
	}
}

func TestRecordRoundTrip(t *testing.T) {
	key := bytes.Repeat([]byte{0xAB}, KeySize)
	prefix := []byte{1, 2, 3, 4}
	for _, msg := range [][]byte{nil, []byte("hello"), bytes.Repeat([]byte{0x5A}, 4096)} {
		var buf bytes.Buffer
		if err := WriteRecord(&buf, key, prefix, 7, msg); err != nil {
			t.Fatalf("write: %v", err)
		}
		got, err := ReadRecord(&buf, key, prefix, 7)
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if !bytes.Equal(got, msg) {
			t.Errorf("round trip: got %d bytes, want %d", len(got), len(msg))
		}
	}
}

func TestRecordWrongSequenceFails(t *testing.T) {
	key := bytes.Repeat([]byte{0xAB}, KeySize)
	prefix := []byte{1, 2, 3, 4}
	var buf bytes.Buffer
	_ = WriteRecord(&buf, key, prefix, 7, []byte("x"))
	if _, err := ReadRecord(&buf, key, prefix, 8); err == nil {
		t.Error("reading with the wrong expected sequence should fail")
	}
}

func TestCommandHeaderRoundTrip(t *testing.T) {
	h := CmdHeader(0xB2, 0x1234)
	if len(h) != CmdSize {
		t.Fatalf("len %d", len(h))
	}
	c, err := ParseCommandHeader(h)
	if err != nil {
		t.Fatal(err)
	}
	if c.Cmd != 0xB2 || c.Sub != 2 || c.Version != 0x130 || c.Result != 0 || c.BodySize != 0x1234 {
		t.Errorf("parsed %+v", c)
	}
}
