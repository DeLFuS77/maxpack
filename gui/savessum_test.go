// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"crypto/md5"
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
	return editFixtureDir(t, dir, "PPSA08576_SAVE_1a2b3c4d_"+when+"_o.mpsave", "decrypted", "SAVE", files, []string{"files/memory.dat", "files/sce_sys/param.sfo"})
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
	if !strings.Contains(string(text), "[Checksum found by MaxPack (Required)]") || !strings.Contains(string(text), "set [h]:sha1") || !strings.Contains(string(text), ":SAVE\\memory.dat") {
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
	if added := a.cheatsEnsureSum(c, []string{"files/memory.dat"}); len(added) != 0 {
		t.Fatal("a file with lines of its own was looked into")
	}
}

// The lines found are of one save folder: a file of the same name in another save of the game (its settings, its
// profile), which has no such checksum, is not written into when a cheat is applied to it.
func TestSumFoundIsOfItsSaveFolder(t *testing.T) {
	data := sumData(5)
	sum := sha1.Sum(data[0x40:])
	copy(data[0x10:], sum[:])
	dir := t.TempDir()
	path := sumCopy(t, dir, "20120116-210804", data)
	a := &App{}
	a.savesFolder = func() string { return dir }
	view, _ := a.SavesEditOpen(path)
	if _, err := a.SavesEditSave(view.ID, []SavesPatch{{File: "files/memory.dat", Offset: 0x100, Bytes: b64([]byte{1})}}); err != nil {
		t.Fatal(err)
	}
	// another save folder of the game, with a file of the same name and no checksum; and a cheat for every file
	other := sumData(6)
	files := map[string][]byte{"files/memory.dat": other, "files/sce_sys/param.sfo": make([]byte, 64)}
	system := editFixtureDir(t, dir, "PPSA08576_SYSTEM_1a2b3c4d_20120116-210804_o.mpsave", "decrypted", "SYSTEM", files, []string{"files/memory.dat", "files/sce_sys/param.sfo"})
	text, _ := os.ReadFile(filepath.Join(dir, "Cheats", "PPSA08576.savepatch"))
	os.WriteFile(filepath.Join(dir, "Cheats", "PPSA08576.savepatch"), append(text, []byte("\r\n:*\r\n[One]\r\nwrite at 0x200: 0x07\r\n")...), 0o644)
	list, _ := a.SavesCheats("PPSA08576")
	saved, err := a.SavesCheatApply(system, []int{len(list) - 1})
	if err != nil {
		t.Fatal(err)
	}
	other[0x200] = 7
	if !bytes.Equal(fileOf(t, saved, "files/memory.dat"), other) {
		t.Fatal("the checksum of another save was written into this one")
	}
	// a copy of the save the lines are of, whose checksum is not the one they compute: no cheat is applied
	bad := append([]byte(nil), data...)
	bad[0x10] ^= 1
	wrong := sumCopy(t, dir, "20120117-000000", bad)
	if got, err := a.SavesCheatApply(wrong, []int{len(list) - 1}); err == nil || !strings.Contains(err.Error(), "cheat:required:") {
		t.Fatalf("%q %v", got, err)
	}
}

// Each hash has its share of the work: in a file with no pattern, where every field looks like a hash, a SHA-1 in
// its last bytes is still found, though MD5 is tried first and finds nothing.
func TestSumFoundInAFileWithNoPattern(t *testing.T) {
	r := rand.New(rand.NewSource(8))
	data := make([]byte, 2<<20)
	r.Read(data)
	sum := sha1.Sum(data[:len(data)-20])
	copy(data[len(data)-20:], sum[:])
	dir := t.TempDir()
	c, _ := savesOpenCopy(sumCopy(t, dir, "20120116-210804", data))
	a := &App{}
	a.savesFolder = func() string { return dir }
	lines := a.cheatsFindSum(c, "files/memory.dat", nil)
	if !strings.Contains(lines, "set [h]:sha1") || !strings.Contains(lines, "set pointer:EOF-0x13") {
		t.Fatalf("%q", lines)
	}
}

// A copy looked into alone, with nothing found, is looked into again once another copy of the save is beside it.
func TestSumLookedAgainWithAnotherCopy(t *testing.T) {
	seal := func(data []byte) []byte {
		binary.LittleEndian.PutUint32(data[len(data)-4:], crc32.ChecksumIEEE(data[:len(data)-4]))
		return data
	}
	dir := t.TempDir()
	path := sumCopy(t, dir, "20120116-210804", seal(sumData(9)))
	a := &App{}
	a.savesFolder = func() string { return dir }
	change := []SavesPatch{{File: "files/memory.dat", Offset: 0x100, Bytes: b64([]byte{1, 2, 3, 4})}}
	right := func(saved string) bool {
		got := fileOf(t, saved, "files/memory.dat")
		return binary.LittleEndian.Uint32(got[len(got)-4:]) == crc32.ChecksumIEEE(got[:len(got)-4])
	}
	view, _ := a.SavesEditOpen(path)
	saved, err := a.SavesEditSave(view.ID, change)
	if err != nil || right(saved) {
		t.Fatalf("one copy alone: %v", err)
	}
	// the copy just saved is one of the save too, but its checksum is wrong: only a copy as its game left it
	// vouches. Another one comes, and the same copy is saved again
	os.Remove(saved)
	sumCopy(t, dir, "20120116-220000", seal(sumData(10)))
	view, _ = a.SavesEditOpen(path)
	if saved, err = a.SavesEditSave(view.ID, change); err != nil || !right(saved) {
		t.Fatalf("with another copy beside: %v", err)
	}
}

// A long save whose MD5 is some way into its header, of a stretch whose length is kept beside it (Death Stranding's
// unpacked checkpoint.dat): the stretches that run to the end of the file, tried at each place before it, must not
// take the whole share of the work before that place comes.
func TestSumFoundInALongFile(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	data := make([]byte, 1<<20)
	r.Read(data)
	binary.LittleEndian.PutUint32(data[0x1FC:], 0x80000)
	sum := md5.Sum(data[0x200 : 0x200+0x80000])
	copy(data[0x1EC:], sum[:])
	dir := t.TempDir()
	path := sumCopy(t, dir, "20120116-210804", data)
	a := &App{}
	a.savesFolder = func() string { return dir }
	// the share of each hash: a few times the file, as 512 MiB is of a save of 12 MiB
	defer func(was int64) { sumBudget = was }(sumBudget)
	sumBudget = int64(len(sumAlgos)) * 6 << 20
	c, err := savesOpenCopy(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := a.cheatsFindSum(c, "files/memory.dat", nil)
	if !strings.Contains(lines, "set [n]:read(0x1FC, 4)") || !strings.Contains(lines, "set [h]:md5") || !strings.Contains(lines, "write at 0x1EC:[h]") {
		t.Fatalf("%q", lines)
	}
}
