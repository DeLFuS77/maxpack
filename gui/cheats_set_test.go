// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"crypto/md5"
	"encoding/base64"
	"encoding/binary"
	"path/filepath"
	"testing"
)

// editSampleSummed is the sample copy with its save prepared first: a save comes with the checksum its game left in
// it, and the lines that compute it are checked against that before a cheat is applied.
func editSampleSummed(t *testing.T, prepare func(memory []byte)) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	memory := make([]byte, 3<<20)
	for i := range memory {
		memory[i] = byte(i * 7)
	}
	prepare(memory)
	files := map[string][]byte{"files/memory.dat": memory, "files/sce_sys/param.sfo": make([]byte, 64), "files/sce_sys/keystone": bytes.Repeat([]byte{9}, 96)}
	path := editFixture(t, dir, editName, "decrypted", files, []string{"files/memory.dat", "files/sce_sys/keystone", "files/sce_sys/param.sfo"})
	a := &App{}
	a.savesFolder = func() string { return dir }
	return a, path
}

// The checksum of an Apollo patch: a size read from the save, a range, an MD5 of it written back, after the cheat
// chosen (the shape of Apollo's "Update MD5 Hash (Required)", written here).
func TestCheatsSetMD5Required(t *testing.T) {
	a, path := editSampleSummed(t, func(memory []byte) {
		binary.LittleEndian.PutUint32(memory[0x1fc:], 0x1000)
		sum := md5.Sum(memory[0x200:0x1200])
		copy(memory[0x1ec:], sum[:])
	})
	cheatsWrite(t, filepath.Dir(path), ";PPSA08576\n:memory.dat\n[Money]\nwrite at 0x1FC: 0x00100000\nwrite at 0x300: 0x01020304\n"+
		"[Update MD5 Hash (Required)]\nset [size]:read(0x1FC, 4)\nset [size]:endian_swap\nset [size]:[size]+0x1FF\n"+
		"set range:0x0200,[size]\nset [hash]:md5\nwrite at 0x01EC:[hash]\n")
	cheats, _ := a.SavesCheats("PPSA08576")
	if len(cheats) != 2 || !cheats[1].Applicable {
		t.Fatalf("cheats %+v", cheats)
	}
	saved, err := a.SavesCheatApply(path, []int{0})
	if err != nil {
		t.Fatal(err)
	}
	view, _ := a.SavesEditOpen(saved)
	// the range is 0x200 .. 0x200+0x1000-1 of the save as the cheat left it
	var data []byte
	for off := int64(0x200); off < 0x1200; off += 0x800 {
		b, _ := a.SavesEditRead(view.ID, "files/memory.dat", off, 0x800)
		raw, _ := base64.StdEncoding.DecodeString(b)
		data = append(data, raw...)
	}
	if got, _ := a.SavesEditRead(view.ID, "files/memory.dat", 0x300, 4); got != b64([]byte{1, 2, 3, 4}) {
		t.Fatalf("the cheat did not write: %q", got)
	}
	sum := md5.Sum(data)
	if got, _ := a.SavesEditRead(view.ID, "files/memory.dat", 0x1ec, 16); got != b64(sum[:]) {
		t.Fatalf("the hash at 0x1EC is %q, want %q", got, b64(sum[:]))
	}
}

func TestCheatsSetUnknownStaysOff(t *testing.T) {
	p, _ := parseSavePatch(";PPSA08576\n:memory.dat\n[CRC (Required)]\nset [c]:crc64_ecma\nwrite at 0x0:[c]\n[Other]\nset [x]:read(0x0, 4)\nwrite at 0x10:[y]\n")
	if p.Cheats[0].Why == "" || p.Cheats[1].Why == "" {
		t.Fatalf("an unknown function or an unset variable was taken: %+v", p.Cheats)
	}
}

// A required checksum ticked as well still runs after the changes, though it comes first in the file.
func TestCheatsRequiredTickedRunsLast(t *testing.T) {
	a, path := editSampleSummed(t, func(memory []byte) {
		sum := md5.Sum(memory[:0x10])
		copy(memory[0x100:], sum[:])
	})
	cheatsWrite(t, filepath.Dir(path), ";PPSA08576\n:memory.dat\n[Hash (Required)]\nset range:0x0,0xF\nset [h]:md5\nwrite at 0x100:[h]\n[Money]\nwrite at 0x5: 0xFF\n")
	saved, err := a.SavesCheatApply(path, []int{0, 1})
	if err != nil {
		t.Fatal(err)
	}
	view, _ := a.SavesEditOpen(saved)
	head, _ := a.SavesEditRead(view.ID, "files/memory.dat", 0, 16)
	raw, _ := base64.StdEncoding.DecodeString(head)
	sum := md5.Sum(raw)
	if got, _ := a.SavesEditRead(view.ID, "files/memory.dat", 0x100, 16); got != b64(sum[:]) {
		t.Fatal("the hash was made before the change")
	}
}
