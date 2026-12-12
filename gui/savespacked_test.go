// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"compress/zlib"
	"crypto/md5"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A save packed in pieces of zlib whose body carries an MD5 of itself, as a PS4 game's file in Apollo's collection
// describes it: its length at 0x1FC, the MD5 of the bytes from 0x200 at 0x1EC. All of it is made up.
const (
	packedPiece  = 0x400
	packedRecipe = "; CUSA11260\n; A game\n:*.dat\n" +
		"[Gold]\n80010004 474F4C44\n28000004 0001869F\n" +
		"[Gone]\n80010004 DEADBEEF\n28000004 00000001\n" +
		"[Update MD5 Hash (Required)]\nset [size]:read(0x1FC, 4)\nset [size]:endian_swap\nset [size]:[size]+0x1FF\n" +
		"set range:0x0200,[size]\nset [hash]:md5\nwrite at 0x01EC:[hash]\n"
)

func packedPlain() []byte {
	plain := make([]byte, 3*packedPiece)
	for i := 0x200; i < 0x900; i++ {
		plain[i] = byte(i * 7)
	}
	copy(plain[0x500:], "GOLD")
	binary.LittleEndian.PutUint32(plain[0x1fc:], 0x700)
	sum := md5.Sum(plain[0x200:0x900])
	copy(plain[0x1ec:], sum[:])
	return plain
}

// packedStore packs plain as the game would, with another zlib level than MaxPack's.
func packedStore(plain []byte) []byte {
	n := len(plain) / packedPiece
	lengths, body := make([]byte, 4*n), bytes.Buffer{}
	for i := 0; i < n; i++ {
		before := body.Len()
		binary.Write(&body, binary.BigEndian, uint64(packedPiece))
		z, _ := zlib.NewWriterLevel(&body, zlib.BestSpeed)
		z.Write(plain[i*packedPiece : (i+1)*packedPiece])
		z.Close()
		binary.LittleEndian.PutUint32(lengths[4*i:], uint32(body.Len()-before))
	}
	kept := bytes.Repeat([]byte{0}, zlibPiecesKept)
	copy(kept[60:], "keepthis")
	out := append(append([]byte(nil), zlibPiecesMagic...), byte(n), 0, 0, 0)
	return append(append(append(out, lengths...), kept...), body.Bytes()...)
}

func packedSample(t *testing.T, plain []byte) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	files := map[string][]byte{"files/checkpoint.dat": packedStore(plain), "files/sce_sys/param.sfo": make([]byte, 64)}
	path := editFixtureDir(t, dir, "PPSA08576_AUTOSAVE0_11dcf0c6_20120116-210804_o.mpsave", "decrypted", "AUTOSAVE0", files, []string{"files/checkpoint.dat", "files/sce_sys/param.sfo"})
	a := &App{}
	a.savesFolder = func() string { return dir }
	return a, path
}

func packedCheats(t *testing.T, dir string) {
	t.Helper()
	os.MkdirAll(filepath.Join(dir, "Cheats"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, "Cheats", "PPSA08576.savepatch"), apolloForPS5([]byte(packedRecipe), "PPSA08576", "CUSA11260"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The file is read unpacked; a cheat of the PS4 version is applied to it there, its MD5 computed again, and the copy
// written holds it packed again, with its new size in the manifest.
func TestSavesPackedCheat(t *testing.T) {
	plain := packedPlain()
	a, path := packedSample(t, plain)
	packedCheats(t, filepath.Dir(path))
	list, err := a.SavesCheats("PPSA08576")
	if err != nil || len(list) != 3 || list[0].Name != "Gold (PS4)" || !list[2].Required || !list[0].Applicable {
		t.Fatalf("%+v %v", list, err)
	}
	saved, err := a.SavesCheatApply(path, []int{0})
	if err != nil {
		t.Fatal(err)
	}
	stored := fileOf(t, saved, "files/checkpoint.dat")
	back := savesUnpack(stored)
	if back == nil {
		t.Fatal("the copy written does not hold the file packed")
	}
	want := append([]byte(nil), plain...)
	binary.LittleEndian.PutUint32(want[0x504:], 99999)
	sum := md5.Sum(want[0x200:0x900])
	copy(want[0x1ec:], sum[:])
	if !bytes.Equal(back.plain, want) {
		t.Fatal("the file unpacked is not the one expected")
	}
	if !bytes.Equal(stored[:12], packedStore(plain)[:12]) || !bytes.Contains(stored, []byte("keepthis")) {
		t.Fatal("the packing's own bytes changed")
	}
	var manifest struct {
		Files []struct {
			Path string
			Size int64
		}
	}
	json.Unmarshal(fileOf(t, saved, "manifest.json"), &manifest)
	if manifest.Files[0].Path != "files/checkpoint.dat" || manifest.Files[0].Size != int64(len(stored)) {
		t.Fatalf("manifest %+v, stored %d", manifest.Files, len(stored))
	}
	// a search that finds nothing applies nothing
	if got, err := a.SavesCheatApply(path, []int{1}); err == nil || !strings.Contains(err.Error(), "cheat:not_found:") {
		t.Fatalf("%q %v", got, err)
	}
}

// A save whose MD5 is not the one the lines compute is laid out otherwise: no cheat of the PS4 version is applied.
func TestSavesPackedCheatMustFit(t *testing.T) {
	plain := packedPlain()
	plain[0x1ec] ^= 1
	a, path := packedSample(t, plain)
	packedCheats(t, filepath.Dir(path))
	if got, err := a.SavesCheatApply(path, []int{0}); err == nil || !strings.Contains(err.Error(), "cheat:required:") {
		t.Fatalf("%q %v", got, err)
	}
}

// The editor shows the file unpacked, finds in it and compares it so, and what it saves has its MD5 computed again.
func TestSavesPackedEditor(t *testing.T) {
	plain := packedPlain()
	a, path := packedSample(t, plain)
	view, err := a.SavesEditOpen(path)
	if err != nil || view.Files[0].Size != int64(len(plain)) {
		t.Fatalf("%+v %v", view, err)
	}
	if got, _ := a.SavesEditRead(view.ID, "files/checkpoint.dat", 0x500, 4); got != b64([]byte("GOLD")) {
		t.Fatalf("read %q", got)
	}
	// saved with nothing changed in it, the file is the one that was kept, byte for byte (packed again it would
	// be other bytes: the sample is packed at another level than MaxPack packs at)
	same, err := a.SavesEditSave(view.ID, nil)
	if err != nil || !bytes.Equal(fileOf(t, same, "files/checkpoint.dat"), fileOf(t, path, "files/checkpoint.dat")) {
		t.Fatalf("an unchanged packed file was written otherwise (%v)", err)
	}
	os.Remove(same)
	// with no cheats file MaxPack finds the save's MD5 by itself (savessum.go): the changed file has its own, and
	// the lines found are now the game's
	saved, err := a.SavesEditSave(view.ID, []SavesPatch{{File: "files/checkpoint.dat", Offset: 0x504, Bytes: b64([]byte{7})}})
	if err != nil {
		t.Fatal(err)
	}
	back := savesUnpack(fileOf(t, saved, "files/checkpoint.dat"))
	found := md5.Sum(back.plain[0x200:0x900])
	if back == nil || back.plain[0x504] != 7 || !bytes.Equal(back.plain[0x1ec:0x1fc], found[:]) {
		t.Fatal("saved without a cheats file: the MD5 was not found and computed again")
	}
	if list, _ := a.SavesCheats("PPSA08576"); len(list) != 1 || list[0].Name != "Checksum found by MaxPack (Required)" {
		t.Fatalf("%+v", list)
	}
	os.Remove(saved)
	os.Remove(filepath.Join(filepath.Dir(path), "Cheats", "PPSA08576.savepatch"))
	// with Apollo's lines, the MD5 is the changed file's
	packedCheats(t, filepath.Dir(path))
	view, _ = a.SavesEditOpen(path)
	if saved, err = a.SavesEditSave(view.ID, []SavesPatch{{File: "files/checkpoint.dat", Offset: 0x504, Bytes: b64([]byte{7})}}); err != nil {
		t.Fatal(err)
	}
	back = savesUnpack(fileOf(t, saved, "files/checkpoint.dat"))
	sum := md5.Sum(back.plain[0x200:0x900])
	if back.plain[0x504] != 7 || !bytes.Equal(back.plain[0x1ec:0x1fc], sum[:]) {
		t.Fatal("the MD5 was not computed again")
	}
	ranges, err := a.SavesEditDiff(view.ID, "files/checkpoint.dat", saved)
	if err != nil || len(ranges) != 2 || ranges[1].Offset != 0x504 || ranges[1].Length != 1 || ranges[0].Offset < 0x1ec || ranges[0].Offset+ranges[0].Length > 0x1fc {
		t.Fatalf("%+v %v", ranges, err)
	}
}

// Bytes that only look like the packing are read as they are.
func TestSavesPackedStrict(t *testing.T) {
	good := packedStore(packedPlain())
	if savesUnpack(good) == nil {
		t.Fatal("the packing is not read")
	}
	longer := append(append([]byte(nil), good...), 0)
	count := append([]byte(nil), good...)
	count[8]++
	short := append([]byte(nil), good...)
	short[12+4*3+zlibPiecesKept+7]++
	for name, raw := range map[string][]byte{"a byte more": longer, "another count": count, "a piece of another length": short, "its start alone": good[:40], "nothing": nil} {
		if savesUnpack(raw) != nil {
			t.Fatalf("%s: read as packed", name)
		}
	}
}

// Apollo's file of the PS4 version is taken whole for the PS5 game, under its title, each cheat named as of PS4.
func TestCheatsApolloSameGameForPS5(t *testing.T) {
	asked := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Path
		io.WriteString(w, packedRecipe)
	}))
	defer server.Close()
	old := apolloPatchesURL
	apolloPatchesURL = server.URL
	apolloForget()
	defer func() { apolloPatchesURL = old }()
	// the sample copy's game, as one whose PS4 version is known
	if apolloSameGame["PPSA01970"] != "CUSA11260" {
		t.Fatal("Death Stranding Director's Cut is not paired with its PS4 version")
	}
	apolloSameGame["PPSA08576"] = "CUSA11260"
	defer delete(apolloSameGame, "PPSA08576")
	a, path := packedSample(t, packedPlain())
	if !a.SavesCheatApolloHas("PPSA08576") {
		t.Fatal("no Apollo for the game")
	}
	title, err := a.SavesCheatApollo("PPSA08576")
	if err != nil || title != "PPSA08576" || asked != "/PS4/CUSA11260.savepatch" {
		t.Fatalf("%q %v, asked %q", title, err, asked)
	}
	text, _ := os.ReadFile(filepath.Join(filepath.Dir(path), "Cheats", "PPSA08576.savepatch"))
	if !strings.HasPrefix(string(text), ";PPSA08576") || strings.Contains(string(text), "; CUSA11260") || !strings.Contains(string(text), "[Gold (PS4)]") ||
		!strings.Contains(string(text), "[Update MD5 Hash (Required)]") {
		t.Fatalf("%s", text)
	}
	if _, err := a.SavesCheatApply(path, []int{0}); err != nil {
		t.Fatal(err)
	}
}

// A cheat of the PS4 version named as not for the PS5 game is left out of its file, with its lines.
func TestCheatsApolloLeftOut(t *testing.T) {
	text := string(apolloForPS5([]byte("; CUSA11260\n:*.dat\n[Max HP]\n80010004 474F4C44\n28000004 0001869F\n[Max Porter Grade]\n80010004 9B21C18E\n"+
		"A8000011 00000004\nFFE30B54 00000000\n[Sum (Required)]\nset range:0x0,0xF\nset [h]:md5\nwrite at 0x100:[h]\n"), "PPSA01970", "CUSA11260"))
	p, err := parseSavePatch(text)
	if err != nil || len(p.Cheats) != 2 || p.Cheats[0].Name != "Max HP (PS4)" || !p.Cheats[1].Required || p.Cheats[0].Why != "" || p.Cheats[1].Why != "" {
		t.Fatalf("%+v %v\n%s", p.Cheats, err, text)
	}
	if strings.Contains(text, "9B21C18E") || strings.Contains(text, "FFE30B54") || !strings.Contains(text, ";Left out, not for this version: Max Porter Grade") {
		t.Fatalf("%s", text)
	}
}

// With MAXPACK_DS_COPIES (copies for another user of real saves, separated by the list separator) and
// MAXPACK_DS_PATCH (Apollo's file of the PS4 game), each real save must take its lines: the checksum it came with is
// the one they compute, a cheat that searches finds its bytes, and the copy written opens with only the cheat's
// bytes and the MD5 changed. Nothing of them is in the repository.
func TestSavesPackedReal(t *testing.T) {
	copies, patch := os.Getenv("MAXPACK_DS_COPIES"), os.Getenv("MAXPACK_DS_PATCH")
	if copies == "" || patch == "" {
		t.Skip("no real save given")
	}
	text, err := os.ReadFile(patch)
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range filepath.SplitList(copies) {
		dir := t.TempDir()
		data, _ := os.ReadFile(src)
		path := filepath.Join(dir, filepath.Base(src))
		os.WriteFile(path, data, 0o644)
		title := strings.SplitN(filepath.Base(src), "_", 2)[0]
		a := &App{}
		a.savesFolder = func() string { return dir }
		os.MkdirAll(filepath.Join(dir, "Cheats"), 0o755)
		os.WriteFile(filepath.Join(dir, "Cheats", title+".savepatch"), apolloForPS5(text, title, "CUSA11260"), 0o644)
		list, err := a.SavesCheats(title)
		if err != nil {
			t.Fatal(err)
		}
		c, err := savesOpenCopy(path)
		if err != nil {
			t.Fatal(err)
		}
		file := "files/checkpoint.dat"
		if c.packed[file] == nil {
			t.Fatalf("%s: not read as packed", src)
		}
		before := c.packed[file].plain
		p, _ := a.cheatsRead(title)
		id := savesEditRegister(c)
		if summed, fits := a.cheatsSummed(id, c, &p, file); !summed || !fits {
			t.Fatalf("%s: summed %v fits %v", src, summed, fits)
		}
		a.SavesEditClose(id)
		applied := 0
		for _, ch := range list {
			if ch.Required || !ch.Applicable {
				continue
			}
			saved, err := a.SavesCheatApply(path, []int{ch.Index})
			if err != nil {
				t.Logf("%s: %q is not applied: %v", filepath.Base(src), ch.Name, err)
				continue
			}
			applied++
			after, err := savesOpenCopy(saved)
			if err != nil {
				t.Fatal(err)
			}
			got := after.packed[file].plain
			size := int(binary.LittleEndian.Uint32(got[0x1fc:]))
			sum := md5.Sum(got[0x200 : 0x200+size])
			changed := 0
			for i := range got {
				if got[i] != before[i] && (i < 0x1ec || i >= 0x1fc) {
					changed++
				}
			}
			if !bytes.Equal(got[0x1ec:0x1fc], sum[:]) || changed == 0 || len(got) != len(before) {
				t.Fatalf("%s: %q: MD5 right %v, %d bytes changed", src, ch.Name, bytes.Equal(got[0x1ec:0x1fc], sum[:]), changed)
			}
			t.Logf("%s: %q changes %d bytes", filepath.Base(src), ch.Name, changed)
			os.Remove(saved)
		}
		if applied == 0 {
			t.Fatalf("%s: no cheat applied", src)
		}
	}
}

// A cheat for every file of the save (":*") is for the game's own files: the ones the console keeps of the save
// (sce_sys) are not among them, so the cheat applies.
func TestCheatsEveryFileIsTheGamesOwn(t *testing.T) {
	a, path := packedSample(t, packedPlain())
	dir := filepath.Dir(path)
	os.MkdirAll(filepath.Join(dir, "Cheats"), 0o755)
	os.WriteFile(filepath.Join(dir, "Cheats", "PPSA08576.savepatch"), []byte(";PPSA08576\n:*\n[Gold]\n80010004 474F4C44\n28000004 0001869F\n:sce_sys\\param.sfo\n[Sfo]\nwrite at 0x0: 0xFF\n"), 0o644)
	c, err := savesOpenCopy(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := cheatFiles(c, "*"); len(got) != 1 || got[0] != "files/checkpoint.dat" {
		t.Fatalf("every file: %v", got)
	}
	if got := cheatFiles(c, "*.sfo"); len(got) != 0 {
		t.Fatalf("a pattern took a file of the console: %v", got)
	}
	if _, err := a.SavesCheatApply(path, []int{0}); err != nil {
		t.Fatal(err)
	}
	// named whole, such a file is found, and the cheat is refused for what it is
	if _, err := a.SavesCheatApply(path, []int{1}); err == nil || !strings.Contains(err.Error(), "cheat:read_only:") {
		t.Fatalf("%v", err)
	}
}
