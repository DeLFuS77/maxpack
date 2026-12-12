// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"archive/zip"
	"bytes"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"io"
	"net/http"
	"net/http/httptest"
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
	p, _ := parseSavePatch(";PPSA08576\n:USR-DATA\n[A (Required)]\nset range:0x10,EOF\nDECRYPT aes_cbc(\"0123456789abcdef\", 0)\n" +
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

// The editor shows such a save plain and saves it signed and encrypted again; the comparison with another copy is of
// the plain bytes; a copy whose game has no such lines, or lines that are not this save's, is read as it is.
func TestSavesEditPlainLayer(t *testing.T) {
	a, path, plain := cryptSample(t)
	dir := filepath.Dir(path)
	raw := fileOf(t, path, "files/USR-DATA")
	open := func() (SavesEditView, []byte) {
		view, err := a.SavesEditOpen(path)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := a.SavesEditRead(view.ID, "files/USR-DATA", 0, int64(len(raw)))
		b, _ := base64.StdEncoding.DecodeString(got)
		return view, b
	}
	if _, got := open(); !bytes.Equal(got, raw) {
		t.Fatal("with no cheats file the copy is not read as it is")
	}
	cheatsWrite(t, dir, strings.ReplaceAll(cryptRecipe, cryptKey, "another-made-up-key"))
	if _, got := open(); !bytes.Equal(got, raw) {
		t.Fatal("lines that are not this save's changed what is read")
	}
	cheatsWrite(t, dir, cryptRecipe)
	view, got := open()
	// plain but for the CRC and the HMAC, which the sample's plain bytes do not carry
	want := append([]byte(nil), plain...)
	copy(want[0x20:0x24], got[0x20:0x24])
	copy(want[len(want)-32:len(want)-12], got[len(got)-32:len(got)-12])
	if !bytes.Equal(got, want) {
		t.Fatal("the copy is not shown plain")
	}
	// the sample's bytes repeat every 256: the first place is 0x100 (in the cipher text there is none)
	if at, _ := a.SavesEditFind(view.ID, "files/USR-DATA", hexBytes(plain[0x200:0x208]), true, 0, nil); at != 0x100 {
		t.Fatalf("the search does not see the plain bytes: %d", at)
	}
	saved, err := a.SavesEditSave(view.ID, []SavesPatch{{File: "files/USR-DATA", Offset: 0x100, Bytes: b64([]byte{0x0F, 0x27, 0, 0})}})
	if err != nil {
		t.Fatal(err)
	}
	changed := append([]byte(nil), plain...)
	copy(changed[0x100:], []byte{0x0F, 0x27, 0, 0})
	if !bytes.Equal(fileOf(t, saved, "files/USR-DATA"), cryptSeal(changed)) {
		t.Fatal("the copy saved is not the changed save signed and encrypted")
	}
	// against the copy saved: the four bytes, the CRC and the HMAC, not blocks of cipher text
	ranges, err := a.SavesEditDiff(view.ID, "files/USR-DATA", saved)
	if err != nil || len(ranges) < 1 || len(ranges) > 30 {
		t.Fatalf("ranges %+v %v", ranges, err)
	}
	found := false
	for _, r := range ranges {
		found = found || (r.Offset <= 0x100 && r.Offset+r.Length >= 0x102 && r.Length <= 4)
	}
	if !found {
		t.Fatalf("the change is not among the differences: %+v", ranges)
	}
	// saved with no change, it is the copy again
	same, err := a.SavesEditSave(view.ID, nil)
	if err != nil || !bytes.Equal(fileOf(t, same, "files/USR-DATA"), raw) {
		t.Fatalf("saved unchanged it is another save: %v", err)
	}
	// and a cheat kept from the editor is written for the plain save
	if err := a.SavesCheatAdd(view.ID, "More coins", []SavesPatch{{File: "files/USR-DATA", Offset: 0x100, Bytes: b64([]byte{0x0F, 0x27, 0, 0})}}); err != nil {
		t.Fatal(err)
	}
	cheats, _ := a.SavesCheats("PPSA08576")
	byCheat, err := a.SavesCheatApply(path, []int{len(cheats) - 1})
	if err != nil || !bytes.Equal(fileOf(t, byCheat, "files/USR-DATA"), cryptSeal(changed)) {
		t.Fatalf("the cheat kept does not give the changed save: %v", err)
	}
}

// A PS5 game whose saves a PS4 game's lines open takes those lines from Apollo's file of that game, not its cheats.
func TestCheatsApolloRecipeForPS5(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/PS4/CUSA07820.savepatch" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, strings.Replace(cryptRecipe, ";PPSA08576", ";CUSA07820\r\n;a game", 1))
	}))
	defer srv.Close()
	was := apolloPatchesURL
	apolloPatchesURL = srv.URL
	apolloForget()
	defer func() { apolloPatchesURL = was }()
	dir := t.TempDir()
	a := &App{}
	a.savesFolder = func() string { return dir }
	if !a.SavesCheatApolloHas("PPSA07642") || !a.SavesCheatApolloHas("CUSA00001") || a.SavesCheatApolloHas("PPSA00001") {
		t.Fatal("which games Apollo may have something for")
	}
	if title, err := a.SavesCheatApollo("PPSA07642"); err != nil || title != "PPSA07642" {
		t.Fatalf("fetch %q %v", title, err)
	}
	cheats, _ := a.SavesCheats("PPSA07642")
	if len(cheats) != 4 {
		t.Fatalf("cheats %+v", cheats)
	}
	for _, c := range cheats {
		if !c.Required || !c.Applicable {
			t.Fatalf("%+v", c)
		}
	}
}

// Lines that decrypt a save that is not theirs, or that only decrypt and encrypt (any key undoes itself, so nothing
// tells a wrong one), are not used: no cheat is applied through them and the editor shows the copy as it is.
func TestCheatsRecipeMustFit(t *testing.T) {
	a, path, _ := cryptSample(t)
	dir := filepath.Dir(path)
	cipherOnly := ";PPSA08576\n:USR-DATA\n[Decrypt (Required)]\nset range:0x10,0x3F3\nDECRYPT blowfish_ecb(\"any-other-key\")\n" +
		"[Coins]\nwrite at 0x100: 0x0F270000\n[Encrypt (Required)]\nset range:0x10,0x3F3\nENCRYPT blowfish_ecb(\"any-other-key\")\n"
	for name, text := range map[string]string{"another key": strings.ReplaceAll(cryptRecipe, cryptKey, "another-made-up-key"),
		"another signing key": strings.ReplaceAll(cryptRecipe, cryptHMAC, "not the key"), "a cipher alone": cipherOnly} {
		cheatsWrite(t, dir, text)
		if saved, err := a.SavesCheatApply(path, []int{1}); err == nil || !strings.Contains(err.Error(), "cheat:required:") {
			t.Fatalf("%s: applied (%q, %v)", name, saved, err)
		}
		view, _ := a.SavesEditOpen(path)
		got, _ := a.SavesEditRead(view.ID, "files/USR-DATA", 0, 0x400)
		if got != b64(fileOf(t, path, "files/USR-DATA")) {
			t.Fatalf("%s: the editor does not show the copy as it is", name)
		}
	}
}

// A checksum computed after the lines that encrypt the save again is of the cipher text: it is right with any key,
// so it does not make those lines this save's. Here the save does come with that checksum, and still no cheat is
// applied through a key that is not its own.
func TestCheatsRecipeSumOfCipherText(t *testing.T) {
	recipe := ";PPSA08576\n:USR-DATA\n[Decrypt (Required)]\nset range:0x10,0x3EF\nDECRYPT blowfish_ecb(\"any-other-key\")\n" +
		"[Coins]\nwrite at 0x100: 0x0F270000\n[Encrypt (Required)]\nset range:0x10,0x3EF\nENCRYPT blowfish_ecb(\"any-other-key\")\n" +
		"[Sum (Required)]\nset range:0x10,0x3EF\nset [h]:crc32\nwrite at 0x3F0:[h]\n"
	_, first, _ := cryptSample(t)
	data := fileOf(t, first, "files/USR-DATA")
	binary.BigEndian.PutUint32(data[0x3f0:], crc32.ChecksumIEEE(data[0x10:0x3f0]))
	dir := t.TempDir()
	files := map[string][]byte{"files/USR-DATA": data, "files/sce_sys/param.sfo": make([]byte, 64)}
	path := editFixtureDir(t, dir, "PPSA08576_SAVEFILE00_11dcf0c6_20120116-210804_o.mpsave", "decrypted", "SAVEFILE00", files, []string{"files/USR-DATA", "files/sce_sys/param.sfo"})
	a := &App{}
	a.savesFolder = func() string { return dir }
	cheatsWrite(t, dir, recipe)
	// the checksum itself is the one the save has
	c, _ := savesOpenCopy(path)
	p, _ := a.cheatsRead("PPSA08576")
	id := savesEditRegister(c)
	sum := []*SaveCheat{&p.Cheats[3]}
	patches, err := a.cheatRun(id, c, sum[0], "files/USR-DATA", nil)
	if err != nil || len(patches) != 1 || patches[0].Bytes != b64(data[0x3f0:0x3f4]) {
		t.Fatalf("the sample's checksum is not the one the lines compute: %+v %v", patches, err)
	}
	if _, decrypts, fits := a.cheatsFit(id, c, &p, "files/USR-DATA"); !decrypts || fits {
		t.Fatalf("decrypts %v, fits %v", decrypts, fits)
	}
	a.SavesEditClose(id)
	if saved, err := a.SavesCheatApply(path, []int{1}); err == nil || !strings.Contains(err.Error(), "cheat:required:") {
		t.Fatalf("applied (%q, %v)", saved, err)
	}
}

// A checksum of a stretch the lines never decrypted is right with any key too: the save comes with a CRC of its
// header, the lines decrypt its body with a key that is not its own, and no cheat is applied through them. Nor
// through lines whose checksum is computed and written nowhere.
func TestCheatsRecipeSumOfAnotherStretch(t *testing.T) {
	_, first, _ := cryptSample(t)
	data := fileOf(t, first, "files/USR-DATA")
	binary.BigEndian.PutUint32(data[0x10:], crc32.ChecksumIEEE(data[:0x10]))
	for name, sum := range map[string]string{
		"of the header":    "[Sum (Required)]\nset range:0x00,0x0F\nset [h]:crc32\nwrite at 0x10:[h]\n",
		"written nowhere":  "[Sum (Required)]\nset range:0x20,0xFF\nset [h]:crc32\n",
		"of a file's tail": "[Sum (Required)]\nset range:0x300,0x3EF\nset [h]:crc32\nwrite at 0x3F0:[h]\n",
	} {
		recipe := ";PPSA08576\n:USR-DATA\n[Decrypt (Required)]\nset range:0x20,0xFF\nDECRYPT blowfish_ecb(\"any-wrong-key\")\n" +
			"[Coins]\nwrite at 0x40: 0x0F270000\n" + sum + "[Encrypt (Required)]\nset range:0x20,0xFF\nENCRYPT blowfish_ecb(\"any-wrong-key\")\n"
		sample := append([]byte(nil), data...)
		if name == "of a file's tail" {
			binary.BigEndian.PutUint32(sample[0x3f0:], crc32.ChecksumIEEE(sample[0x300:0x3f0]))
		}
		dir := t.TempDir()
		files := map[string][]byte{"files/USR-DATA": sample, "files/sce_sys/param.sfo": make([]byte, 64)}
		path := editFixtureDir(t, dir, "PPSA08576_SAVEFILE00_11dcf0c6_20120116-210804_o.mpsave", "decrypted", "SAVEFILE00", files, []string{"files/USR-DATA", "files/sce_sys/param.sfo"})
		a := &App{}
		a.savesFolder = func() string { return dir }
		cheatsWrite(t, dir, recipe)
		if saved, err := a.SavesCheatApply(path, []int{1}); err == nil || !strings.Contains(err.Error(), "cheat:required:") {
			t.Fatalf("%s: applied (%q, %v)", name, saved, err)
		}
		view, _ := a.SavesEditOpen(path)
		if got, _ := a.SavesEditRead(view.ID, "files/USR-DATA", 0, 0x400); got != b64(sample) {
			t.Fatalf("%s: the editor does not show the copy as it is", name)
		}
	}
}
