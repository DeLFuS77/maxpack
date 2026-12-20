// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"crypto/aes"
	"encoding/binary"
	"path/filepath"
	"strings"
	"testing"
)

func TestMurmur3(t *testing.T) {
	for _, c := range []struct {
		text string
		seed uint32
		want uint32
	}{{"", 0, 0}, {"", 1, 0x514E28B7}, {"abc", 0, 0xB3DD93FA}, {"Hello, world!", 1234, 0xFAF6CDB3},
		{"The quick brown fox jumps over the lazy dog", 0x9747b28c, 0x2FA826CD}, {"aaaa", 0x9747b28c, 0x5A97808A},
		// a tail of three, two and one bytes
		{"aaa", 0x9747b28c, 0x283E0130}, {"aa", 0x9747b28c, 0x5D211726}, {"a", 0x9747b28c, 0x7FA09EA6}} {
		if got := murmur3([]byte(c.text), c.seed); got != c.want {
			t.Fatalf("murmur3(%q, %#x) = %#x, want %#x", c.text, c.seed, got, c.want)
		}
	}
}

// The checksum some games end their saves with: a MurmurHash3 of all but the last four bytes, from a seed, written
// there low byte first (the lines of Apollo's files for them). A copy that comes with it takes the cheat and gets it
// computed again; one that comes with another does not.
func TestCheatsMurmurRequired(t *testing.T) {
	recipe := ";PPSA08576\n:memory.dat\n[Money]\nwrite at 0x300: 0x01020304\n" +
		"[Update Murmur3-32 checksum (Required)]\nset pointer:EOF-3\nset range:0,pointer\nset [hash]:murmur3_32:0xFFFFFFFF\nset [hash]:endian_swap\nwrite next (0):[hash]\n"
	// a seed of more than 32 bits is not one
	if bad, _ := parseSavePatch(strings.ReplaceAll(recipe, "0xFFFFFFFF", "0x1FFFFFFFF")); bad.Cheats[1].Why == "" {
		t.Fatal("a 33-bit seed was taken")
	}
	p, _ := parseSavePatch(recipe)
	if len(p.Cheats) != 2 || p.Cheats[1].Why != "" || !p.Cheats[1].checks() {
		t.Fatalf("%+v", p.Cheats)
	}
	sum := func(memory []byte) {
		binary.LittleEndian.PutUint32(memory[len(memory)-4:], murmur3(memory[:len(memory)-4], 0xFFFFFFFF))
	}
	a, path := editSampleSummed(t, sum)
	cheatsWrite(t, filepath.Dir(path), recipe)
	saved, err := a.SavesCheatApply(path, []int{0})
	if err != nil {
		t.Fatal(err)
	}
	got, want := fileOf(t, saved, "files/memory.dat"), fileOf(t, path, "files/memory.dat")
	copy(want[0x300:], []byte{1, 2, 3, 4})
	sum(want)
	if !bytes.Equal(got, want) {
		t.Fatal("the save is not the one expected")
	}
	a, path = editSampleSummed(t, func(memory []byte) {})
	cheatsWrite(t, filepath.Dir(path), recipe)
	if got, err := a.SavesCheatApply(path, []int{0}); err == nil || !strings.Contains(err.Error(), "cheat:required:") {
		t.Fatalf("%q %v", got, err)
	}
}

// A save in AES-ECB whole, its key the text in the lines, and an MD5 inside: decrypted, changed, summed and
// encrypted again. The range goes to one past the last byte, as Apollo's files write it.
func TestCheatsAESRequired(t *testing.T) {
	const key = "0123456789abcdef0123456789abcdef"
	recipe := ";PPSA08576\n:memory.dat\n[AES Decrypt savedata (Required)]\nset range:0x0000,EOF+1\nDECRYPT aes_ecb(\"" + key + "\")\n" +
		"[Money]\nwrite at 0x300: 0x01020304\n" +
		"[Hash (Required)]\nset range:0x10,EOF\nset [h]:murmur3_32\nwrite at 0x0:[h]\n" +
		"[AES Encrypt savedata (Required)]\nset range:0x0000,EOF+1\nENCRYPT aes_ecb(\"" + key + "\")\n"
	p, _ := parseSavePatch(recipe)
	for _, ch := range p.Cheats {
		if ch.Why != "" {
			t.Fatalf("%q is off: %s %s", ch.Name, ch.Why, ch.Detail)
		}
	}
	block, _ := aes.NewCipher([]byte(key))
	seal := func(plain []byte) []byte {
		out := append([]byte(nil), plain...)
		binary.BigEndian.PutUint32(out, murmur3(out[0x10:], 0))
		for i := 0; i+16 <= len(out); i += 16 {
			block.Encrypt(out[i:], out[i:])
		}
		return out
	}
	var plain []byte
	a, path := editSampleSummed(t, func(memory []byte) {
		plain = append([]byte(nil), memory...)
		copy(memory, seal(plain))
	})
	cheatsWrite(t, filepath.Dir(path), recipe)
	saved, err := a.SavesCheatApply(path, []int{1})
	if err != nil {
		t.Fatal(err)
	}
	copy(plain[0x300:], []byte{1, 2, 3, 4})
	if !bytes.Equal(fileOf(t, saved, "files/memory.dat"), seal(plain)) {
		t.Fatal("the save is not the one expected")
	}
	// a key of a length AES does not take is not run
	bad, _ := parseSavePatch(strings.ReplaceAll(recipe, key, "short"))
	if bad.Cheats[0].Why == "" {
		t.Fatal("a 5-byte AES key was taken")
	}
}
