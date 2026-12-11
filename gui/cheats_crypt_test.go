// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"archive/zip"
	"bytes"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/binary"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/crypto/blowfish"
)

// A save that protects itself the way some games do: a body in Blowfish ECB whose length the header gives, a CRC-32C
// of a block inside it, and an HMAC-SHA1 of the plain body near the end. The keys here are made up.
const (
	cryptKey  = "made-up-cipher-key"
	cryptHMAC = "made-up (signing) key"
	// the shape of Apollo's lines for such a save
	cryptRecipe = ";PPSA08576\n:USR-DATA\n" +
		"[Decrypt (Required)]\nset [end]:read(0x08, 4)\nset [end]:endian_swap\nset range:0x000010,[end]+0x0F\nDECRYPT blowfish_ecb(\"" + cryptKey + "\")\n" +
		"[Coins]\nwrite at 0x100: 0x0F270000\n" +
		"[CRC (Required)]\nset [n]:read(0x24,4)\nset [n]:endian_swap\nset [n]:[n]+0x1F\nset range:0x24,[n]\n" +
		"set crc_bandwidth:32\nset crc_polynomial:0x1EDC6F41\nset crc_initial_value:0xFFFFFFFF\nset crc_output_xor:0xFFFFFFFF\n" +
		"set crc_reflection_input:1\nset crc_reflection_output:1\nset [hash]:crc\nset [hash]:endian_swap\nwrite at 0x20:[hash]\n" +
		"[HMAC (Required)]\nset pointer:EOF-0x1F\nset range:0x000010,pointer\nset [hash]:hmac_sha1(\"" + cryptHMAC + "\")\nwrite next (0):[hash]\n" +
		"[Encrypt (Required)]\nset [end]:read(0x08, 4)\nset [end]:endian_swap\nset range:0x000010,[end]+0x0F\nENCRYPT blowfish_ecb(\"" + cryptKey + "\")\n"
)

// cryptSeal signs and encrypts a plain save of that shape.
func cryptSeal(plain []byte) []byte {
	out := append([]byte(nil), plain...)
	n := binary.LittleEndian.Uint32(out[0x24:])
	binary.LittleEndian.PutUint32(out[0x20:], crc32.Checksum(out[0x24:0x24+n-4], crc32.MakeTable(crc32.Castagnoli)))
	at := len(out) - 32
	h := hmac.New(sha1.New, []byte(cryptHMAC))
	h.Write(out[0x10:at])
	copy(out[at:], h.Sum(nil))
	c, _ := blowfish.NewCipher([]byte(cryptKey))
	end := 0x10 + int(binary.LittleEndian.Uint32(out[8:]))
	for i := 0x10; i+8 <= end; i += 8 {
		c.Encrypt(out[i:], out[i:])
	}
	return out
}

func cryptSample(t *testing.T) (*App, string, []byte) {
	t.Helper()
	plain := make([]byte, 0x400)
	for i := 0x28; i < 0x3d0; i++ {
		plain[i] = byte(i * 13)
	}
	binary.LittleEndian.PutUint32(plain[8:], uint32(len(plain)-0x10-12)) // the last 12 bytes are not encrypted
	binary.LittleEndian.PutUint32(plain[0x24:], 0x300)
	dir := t.TempDir()
	files := map[string][]byte{"files/USR-DATA": cryptSeal(plain), "files/sce_sys/param.sfo": make([]byte, 64), "files/sce_sys/keystone": bytes.Repeat([]byte{9}, 96)}
	path := editFixtureDir(t, dir, "PPSA08576_SAVEFILE00_11dcf0c6_20120116-210804_o.mpsave", "decrypted", "SAVEFILE00", files, []string{"files/USR-DATA", "files/sce_sys/keystone", "files/sce_sys/param.sfo"})
	a := &App{}
	a.savesFolder = func() string { return dir }
	return a, path, plain
}

// fileOf reads a whole file of a copy.
func fileOf(t *testing.T, copyPath, name string) []byte {
	t.Helper()
	z, err := zip.OpenReader(copyPath)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	f, err := z.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(f)
	return b
}

// The cheat is written on the save decrypted, and the copy saved is signed and encrypted again: decrypt first, then
// the cheat, then the CRC, the HMAC and the cipher, though the cheat comes between them in the file.
func TestCheatsDecryptChangeSignEncrypt(t *testing.T) {
	a, path, plain := cryptSample(t)
	cheatsWrite(t, filepath.Dir(path), cryptRecipe)
	cheats, err := a.SavesCheats("PPSA08576")
	if err != nil || len(cheats) != 5 {
		t.Fatalf("cheats %+v %v", cheats, err)
	}
	for _, c := range cheats {
		if !c.Applicable {
			t.Fatalf("%q is off: %s %s", c.Name, c.Why, c.Detail)
		}
	}
	saved, err := a.SavesCheatApply(path, []int{1})
	if err != nil {
		t.Fatal(err)
	}
	want := append([]byte(nil), plain...)
	copy(want[0x100:], []byte{0x0F, 0x27, 0, 0})
	if got := fileOf(t, saved, "files/USR-DATA"); !bytes.Equal(got, cryptSeal(want)) {
		t.Fatal("the copy saved is not the changed save signed and encrypted")
	}
}

// A cheat that changes nothing gives the save back byte for byte: the recipe undoes itself.
func TestCheatsCryptRoundTrip(t *testing.T) {
	a, path, plain := cryptSample(t)
	cheatsWrite(t, filepath.Dir(path), strings.Replace(cryptRecipe, "0x0F270000", "0x"+hexBytes(plain[0x100:0x104]), 1))
	saved, err := a.SavesCheatApply(path, []int{1})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(fileOf(t, saved, "files/USR-DATA"), fileOf(t, path, "files/USR-DATA")) {
		t.Fatal("the save came back changed")
	}
}

func hexBytes(b []byte) string {
	const digits = "0123456789ABCDEF"
	out := make([]byte, 0, len(b)*2)
	for _, x := range b {
		out = append(out, digits[x>>4], digits[x&15])
	}
	return string(out)
}

func TestCheatsCryptLinesRead(t *testing.T) {
	p, _ := parseSavePatch(";PPSA08576\n:USR-DATA\n[A (Required)]\nset range:0x10,EOF\nDECRYPT aes_ecb(\"0123456789abcdef\")\n" +
		"[B]\nset pointer:EOF-0x1F\nset range:0x10,pointer\nset [h]:hmac_sha1(\"k(1)\")\nwrite next (0):[h]\n" +
		"[C]\nset crc_width:16\nset [c]:crc\n[D]\nDECRYPT blowfish_ecb(\"abc\")\n[E]\nset [v]:read(EOF-3, 4)\nwrite at 0x0:[v]\n")
	want := []bool{false, true, false, false, true}
	for i, c := range p.Cheats {
		if (c.Why == "") != want[i] {
			t.Fatalf("%q: applied %v, want %v (%s %s)", c.Name, c.Why == "", want[i], c.Why, c.Detail)
		}
	}
}

// With MAXPACK_ND_COPY (a copy of a real save), MAXPACK_ND_PATCH (Apollo's .savepatch whose "(Required)" lines protect
// it) and MAXPACK_ND_AT/_OLD/_NEW (a text of the same length to change at a position), the real recipe must give the
// save back when nothing changes, and the file MAXPACK_ND_WANT when the text does. Nothing of them is in the repository.
func TestCheatsRealRecipe(t *testing.T) {
	src, patch := os.Getenv("MAXPACK_ND_COPY"), os.Getenv("MAXPACK_ND_PATCH")
	if src == "" || patch == "" {
		t.Skip("no real save given")
	}
	text, err := os.ReadFile(patch)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	data, _ := os.ReadFile(src)
	path := filepath.Join(dir, filepath.Base(src))
	os.WriteFile(path, data, 0o644)
	a := &App{}
	a.savesFolder = func() string { return dir }
	title := strings.SplitN(filepath.Base(src), "_", 2)[0]
	// the sections kept: the required ones, with the cheat after the first (the decrypting one)
	sections := regexp.MustCompile(`(?m)^\[`).Split(strings.ReplaceAll(string(text), "\r\n", "\n"), -1)
	at, old, new := os.Getenv("MAXPACK_ND_AT"), os.Getenv("MAXPACK_ND_OLD"), os.Getenv("MAXPACK_ND_NEW")
	for _, value := range []string{old, new} {
		out := ";" + title + "\n:USR-DATA\n"
		n := 0
		for _, s := range sections[1:] {
			if !strings.Contains(strings.ToLower(strings.SplitN(s, "\n", 2)[0]), "(required)") {
				continue
			}
			out += "[" + s
			if n++; n == 1 {
				out += "[Text]\nwrite at " + at + ": \"" + value + "\"\n"
			}
		}
		os.MkdirAll(filepath.Join(dir, "Cheats"), 0o755)
		os.WriteFile(filepath.Join(dir, "Cheats", title+".savepatch"), []byte(out), 0o644)
		saved, err := a.SavesCheatApply(path, []int{1})
		if err != nil {
			t.Fatal(err)
		}
		got := fileOf(t, saved, "files/USR-DATA")
		want := fileOf(t, path, "files/USR-DATA")
		if value == new {
			if want, err = os.ReadFile(os.Getenv("MAXPACK_ND_WANT")); err != nil {
				t.Fatal(err)
			}
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("with %q the save is not the one expected (%d bytes, want %d)", value, len(got), len(want))
		}
		os.Remove(saved)
	}
}
