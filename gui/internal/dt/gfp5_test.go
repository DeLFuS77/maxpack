// SPDX-License-Identifier: GPL-3.0-or-later

package dt

import (
	"encoding/binary"
	"strings"
	"testing"
)

func TestGfp5Header(t *testing.T) {
	h, err := Gfp5Header(7, 0x1234, "sce_sys/param.sfo")
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != Gfp5HeaderSize {
		t.Fatalf("size %d, want %d", len(h), Gfp5HeaderSize)
	}
	if got := binary.LittleEndian.Uint32(h[0x00:]); got != gfp5Magic {
		t.Errorf("magic %#x", got)
	}
	if got := binary.LittleEndian.Uint32(h[0x04:]); got != 7 {
		t.Errorf("fileId %d", got)
	}
	if got := binary.LittleEndian.Uint64(h[0x20:]); got != 0x1234 {
		t.Errorf("size@0x20 %#x", got)
	}
	if got := binary.LittleEndian.Uint64(h[0xF0:]); got != 0x1234 {
		t.Errorf("size@0xF0 %#x", got)
	}
	if got := binary.LittleEndian.Uint16(h[0x110:]); got != gfp5ModeReg {
		t.Errorf("mode %#x", got)
	}
	if h[274] != 0 {
		t.Errorf("isFinal %d, want 0", h[274])
	}
	if got := string(h[gfp5PathOff : gfp5PathOff+len("sce_sys/param.sfo")]); got != "sce_sys/param.sfo" {
		t.Errorf("path %q", got)
	}
	if h[gfp5PathOff+len("sce_sys/param.sfo")] != 0 {
		t.Errorf("path not NUL-terminated")
	}
}

func TestGfp5Final(t *testing.T) {
	h := Gfp5Final(7)
	if len(h) != Gfp5HeaderSize {
		t.Fatalf("size %d", len(h))
	}
	if binary.LittleEndian.Uint32(h[0x00:]) != gfp5Magic || binary.LittleEndian.Uint32(h[0x04:]) != 7 {
		t.Errorf("magic/fileId wrong")
	}
	if h[274] != 1 {
		t.Errorf("final flag %d, want 1", h[274])
	}
	if binary.LittleEndian.Uint64(h[0x20:]) != 0 {
		t.Errorf("final header should carry no size")
	}
}

func TestGfp5PathTooLong(t *testing.T) {
	if _, err := Gfp5Header(1, 0, strings.Repeat("a", gfp5PathMax)); err == nil {
		t.Errorf("expected error for an over-long path")
	}
}
