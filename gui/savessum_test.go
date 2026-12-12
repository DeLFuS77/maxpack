// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"crypto/sha1"
	"encoding/binary"
	"hash/crc32"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sumCopy makes a copy for another user of a save with one file of the game.
func sumCopy(t *testing.T, dir, when string, data []byte) string {
	t.Helper()
	files := map[string][]byte{"files/memory.dat": data, "files/sce_sys/param.sfo": make([]byte, 64)}
	return editFixtureDir(t, dir, "PPSA08576_SAVE_11dcf0c6_"+when+"_o.mpsave", "decrypted", "SAVE", files, []string{"files/memory.dat", "files/sce_sys/param.sfo"})
}

func sumData(seed int64) []byte {
	r := rand.New(rand.NewSource(seed))
	data := make([]byte, 0x2000)
	r.Read(data[0x40:])
	return data
}

// A SHA-1 of the rest of the file kept in its header is found in one copy alone, and from then on a change saved in
// the editor has its own: the lines found are written as the game's "(Required)" lines.
func TestSumFoundWide(t *testing.T) {
	data := sumData(1)
	sum := sha1.Sum(data[0x40:])
	copy(data[0x10:], sum[:])
	dir := t.TempDir()
	path := sumCopy(t, dir, "20120116-210804", data)
	a := &App{}
	a.savesFolder = func() string { return dir }
	view, _ := a.SavesEditOpen(path)
	saved, err := a.SavesEditSave(view.ID, []SavesPatch{{File: "files/memory.dat", Offset: 0x100, Bytes: b64([]byte{1, 2, 3, 4})}})
	if err != nil {
		t.Fatal(err)
	}
	got := fileOf(t, saved, "files/memory.dat")
	want := sha1.Sum(got[0x40:])
	if !bytes.Equal(got[0x100:0x104], []byte{1, 2, 3, 4}) || !bytes.Equal(got[0x10:0x24], want[:]) {
		t.Fatal("the SHA-1 was not found and computed again")
	}
	text, _ := os.ReadFile(filepath.Join(dir, "Cheats", "PPSA08576.savepatch"))
	if !strings.Contains(string(text), "[Checksum found by MaxPack (Required)]") || !strings.Contains(string(text), "set [h]:sha1") || !strings.Contains(string(text), ":memory.dat") {
		t.Fatalf("%s", text)
	}
}

// A CRC-32 in the last four bytes, low byte first, of all before it: 32 bits could match by chance among all that
// is tried, so with one copy alone nothing is taken; with another copy of the same save beside it, for which the
// same lines hold, it is.
func TestSumFoundNarrowNeedsAnotherCopy(t *testing.T) {
	seal := func(data []byte) []byte {
		binary.LittleEndian.PutUint32(data[len(data)-4:], crc32.ChecksumIEEE(data[:len(data)-4]))
		return data
	}
	dir := t.TempDir()
	path := sumCopy(t, dir, "20120116-210804", seal(sumData(2)))
	a := &App{}
	a.savesFolder = func() string { return dir }
	change := []SavesPatch{{File: "files/memory.dat", Offset: 0x100, Bytes: b64([]byte{1, 2, 3, 4})}}
	view, _ := a.SavesEditOpen(path)
	saved, err := a.SavesEditSave(view.ID, change)
	if err != nil {
		t.Fatal(err)
	}
	got := fileOf(t, saved, "files/memory.dat")
	if _, err := os.Stat(filepath.Join(dir, "Cheats", "PPSA08576.savepatch")); err == nil || binary.LittleEndian.Uint32(got[len(got)-4:]) == crc32.ChecksumIEEE(got[:len(got)-4]) {
		t.Fatal("a 32-bit checksum was taken from one copy alone")
	}
	os.Remove(saved)
	// another copy of the save (other data, its own CRC), and the first one opened anew
	sumCopy(t, dir, "20120116-220000", seal(sumData(3)))
	again := sumCopy(t, dir, "20120116-230000", seal(sumData(2)))
	view, _ = a.SavesEditOpen(again)
	if saved, err = a.SavesEditSave(view.ID, change); err != nil {
		t.Fatal(err)
	}
	got = fileOf(t, saved, "files/memory.dat")
	if binary.LittleEndian.Uint32(got[len(got)-4:]) != crc32.ChecksumIEEE(got[:len(got)-4]) {
		t.Fatal("the CRC-32 was not found with another copy beside")
	}
	text, _ := os.ReadFile(filepath.Join(dir, "Cheats", "PPSA08576.savepatch"))
	if !strings.Contains(string(text), "set [h]:crc32\nset [h]:endian_swap") && !strings.Contains(string(text), "set [h]:crc32\r\nset [h]:endian_swap") {
		t.Fatalf("%s", text)
	}
}

// A save with no checksum MaxPack knows: nothing is written, and the change is saved as it is. A file the game's
// cheats file already has "(Required)" lines for is not looked into.
func TestSumNotFound(t *testing.T) {
	dir := t.TempDir()
	path := sumCopy(t, dir, "20120116-210804", sumData(4))
	a := &App{}
	a.savesFolder = func() string { return dir }
	c, _ := savesOpenCopy(path)
	if lines := a.cheatsFindSum(c, "files/memory.dat", nil); lines != "" {
		t.Fatalf("%s", lines)
	}
	view, _ := a.SavesEditOpen(path)
	saved, err := a.SavesEditSave(view.ID, []SavesPatch{{File: "files/memory.dat", Offset: 0x100, Bytes: b64([]byte{9})}})
	if err != nil {
		t.Fatal(err)
	}
	want := sumData(4)
	want[0x100] = 9
	if !bytes.Equal(fileOf(t, saved, "files/memory.dat"), want) {
		t.Fatal("the change was not saved as it is")
	}
	if _, err := os.Stat(filepath.Join(dir, "Cheats", "PPSA08576.savepatch")); err == nil {
		t.Fatal("lines were written for a save with no checksum")
	}
	// lines there already: the file is theirs
	cheatsWrite(t, dir, ";PPSA08576\n:memory.dat\n[Sum (Required)]\nset range:0x40,EOF\nset [h]:md5\nwrite at 0x10:[h]\n")
	c, _ = savesOpenCopy(path)
	if a.cheatsEnsureSum(c, []string{"files/memory.dat"}) {
		t.Fatal("a file with lines of its own was looked into")
	}
}
