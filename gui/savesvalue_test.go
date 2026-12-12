// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"crypto/md5"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// valueCopies writes each data as the memory.dat of a copy of the same save, one after another in time.
func valueCopies(t *testing.T, datas ...[]byte) (*App, []string) {
	t.Helper()
	dir := t.TempDir()
	var paths []string
	for i, data := range datas {
		files := map[string][]byte{"files/memory.dat": data, "files/sce_sys/param.sfo": make([]byte, 64)}
		name := fmt.Sprintf("PPSA08576_sce_sdmemory_11dcf0c6_20120116-21080%d_o.mpsave", i)
		paths = append(paths, editFixture(t, dir, name, "decrypted", files, []string{"files/memory.dat", "files/sce_sys/param.sfo"}))
	}
	a := &App{}
	a.savesFolder = func() string { return dir }
	return a, paths
}

// bytes with no pattern and no zero, the same each time
func valueFiller(n int, seed int64) []byte {
	out := make([]byte, n)
	r := rand.New(rand.NewSource(seed))
	for i := range out {
		out[i] = byte(1 + r.Intn(255))
	}
	return out
}

func valueSteps(paths []string, values ...string) []SavesValueStep {
	var steps []SavesValueStep
	for i, v := range values {
		steps = append(steps, SavesValueStep{Path: paths[i], Value: v})
	}
	return steps
}

// Every way a number is kept is found, each place once and as wide as it is; a number that did not change, or that
// is only in one copy, is no place.
func TestSavesValueKinds(t *testing.T) {
	a, b := valueFiller(0x1000, 1), valueFiller(0x1000, 1)
	put := func(at int, was, now []byte) {
		copy(a[at:], was)
		copy(b[at:], now)
	}
	u := func(order binary.ByteOrder, width int, v uint64) []byte {
		out := make([]byte, 8)
		if order == binary.LittleEndian {
			binary.LittleEndian.PutUint64(out, v)
			return out[:width]
		}
		binary.BigEndian.PutUint64(out, v)
		return out[8-width:]
	}
	f32 := func(order binary.ByteOrder, v float32) []byte { return u(order, 4, uint64(math.Float32bits(v))) }
	put(0x100, u(binary.LittleEndian, 4, 100), u(binary.LittleEndian, 4, 250))
	put(0x200, u(binary.BigEndian, 4, 100), u(binary.BigEndian, 4, 250))
	put(0x300, u(binary.LittleEndian, 2, 100), u(binary.LittleEndian, 2, 250))
	put(0x400, u(binary.BigEndian, 2, 100), u(binary.BigEndian, 2, 250))
	put(0x500, []byte{100}, []byte{250})
	put(0x600, f32(binary.LittleEndian, 100), f32(binary.LittleEndian, 250))
	put(0x700, f32(binary.BigEndian, 100), f32(binary.BigEndian, 250))
	put(0x800, u(binary.LittleEndian, 8, math.Float64bits(100)), u(binary.LittleEndian, 8, math.Float64bits(250)))
	put(0x900, u(binary.LittleEndian, 8, 100), u(binary.LittleEndian, 8, 250))
	put(0xA00, u(binary.LittleEndian, 4, 100), u(binary.LittleEndian, 4, 100)) // did not change
	put(0xB00, u(binary.LittleEndian, 4, 77), u(binary.LittleEndian, 4, 250))  // was another number
	app, paths := valueCopies(t, a, b)
	found, err := app.SavesValueFind(valueSteps(paths, "100", "250"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range found.Sites {
		got = append(got, fmt.Sprintf("%X:%d%s float=%v moved=%v", s.Offset, s.Width, s.Order, s.Float, s.Moved))
	}
	want := []string{"100:4le float=false moved=false", "200:4be float=false moved=false", "300:2le float=false moved=false",
		"400:2be float=false moved=false", "500:1le float=false moved=false", "600:4le float=true moved=false",
		"700:4be float=true moved=false", "800:8le float=true moved=false", "900:8le float=false moved=false"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") || found.Total != len(want) {
		t.Fatalf("found %d:\n%s", found.Total, strings.Join(got, "\n"))
	}
	// a number with decimals is looked for as a float only; a negative one as its two's complement
	c, d := valueFiller(0x400, 2), valueFiller(0x400, 2)
	copy(c[0x100:], f32(binary.LittleEndian, 12.5))
	copy(d[0x100:], f32(binary.LittleEndian, 13.25))
	copy(c[0x200:], u(binary.LittleEndian, 4, uint64(uint32(0xFFFFFFFB)))) // -5
	copy(d[0x200:], u(binary.LittleEndian, 4, 3))
	app, paths = valueCopies(t, c, d)
	if found, err := app.SavesValueFind(valueSteps(paths, "12,5", "13.25")); err != nil || len(found.Sites) != 1 || found.Sites[0].Offset != 0x100 || !found.Sites[0].Float {
		t.Fatalf("decimals: %+v %v", found, err)
	}
	if found, err := app.SavesValueFind(valueSteps(paths, "-5", "3")); err != nil || len(found.Sites) != 1 || found.Sites[0].Offset != 0x200 || found.Sites[0].Width != 4 {
		t.Fatalf("negative: %+v %v", found, err)
	}
	for _, bad := range [][]string{{"100", "100"}, {"abc", "1"}, {"1", ""}, {"1e5", "2"}} {
		if _, err := app.SavesValueFind(valueSteps(paths, bad...)); err == nil || !strings.HasPrefix(err.Error(), "cheat:value_") {
			t.Fatalf("%v: %v", bad, err)
		}
	}
	if _, err := app.SavesValueFind([]SavesValueStep{{paths[0], "1"}, {paths[0], "2"}}); err == nil {
		t.Fatal("one copy twice was taken")
	}
}

// A list before the number grew, and the number is further on in the second copy: it is found where it is now.
func TestSavesValueMovedData(t *testing.T) {
	a := valueFiller(64<<10, 3)
	binary.LittleEndian.PutUint32(a[0x8000:], 100)
	b := append(append(append([]byte(nil), a[:0x80]...), valueFiller(300, 4)...), a[0x80:]...)
	binary.LittleEndian.PutUint32(b[0x8000+300:], 250)
	app, paths := valueCopies(t, a, b)
	found, err := app.SavesValueFind(valueSteps(paths, "100", "250"))
	if err != nil || len(found.Sites) != 1 || found.Sites[0].Offset != 0x8000+300 || !found.Sites[0].Moved || found.Sites[0].Width != 4 {
		t.Fatalf("%+v %v", found, err)
	}
	// a cheat writes at a fixed place: none is made of a place that moves
	set := []SavesValueSet{{Site: found.Sites[0], Value: "9999"}}
	if err := app.SavesValueCheat(paths[1], "250", "Gold", set); err == nil || !strings.HasPrefix(err.Error(), "cheat:value_moved:") {
		t.Fatalf("a cheat of a place that moves: %v", err)
	}
	// the new copy has it where it is in the copy changed
	saved, err := app.SavesValueSave(paths[1], "250", set)
	if err != nil {
		t.Fatal(err)
	}
	want := append([]byte(nil), b...)
	binary.LittleEndian.PutUint32(want[0x8000+300:], 9999)
	if !bytes.Equal(fileOf(t, saved, "files/memory.dat"), want) {
		t.Fatal("the copy written is not the one expected")
	}
}

// Two places fit; a third copy, where only one of them has the new number, leaves that one. A copy where the
// number did not change keeps the places that still hold it.
func TestSavesValueThirdCopy(t *testing.T) {
	a := valueFiller(0x1000, 5)
	b, c, d := append([]byte(nil), a...), append([]byte(nil), a...), append([]byte(nil), a...)
	for _, at := range []int{0x100, 0x800} {
		binary.LittleEndian.PutUint32(a[at:], 100)
		binary.LittleEndian.PutUint32(b[at:], 250)
	}
	binary.LittleEndian.PutUint32(c[0x100:], 250) // a coincidence: it stayed
	binary.LittleEndian.PutUint32(c[0x800:], 400)
	binary.LittleEndian.PutUint32(d[0x100:], 250)
	binary.LittleEndian.PutUint32(d[0x800:], 7)
	app, paths := valueCopies(t, a, b, c, d)
	if found, err := app.SavesValueFind(valueSteps(paths, "100", "250")); err != nil || len(found.Sites) != 2 {
		t.Fatalf("two copies: %+v %v", found, err)
	}
	found, err := app.SavesValueFind(valueSteps(paths, "100", "250", "400"))
	if err != nil || len(found.Sites) != 1 || found.Sites[0].Offset != 0x800 || found.Total != 1 {
		t.Fatalf("three copies: %+v %v", found, err)
	}
	found, err = app.SavesValueFind([]SavesValueStep{{paths[0], "100"}, {paths[1], "250"}, {paths[3], "250"}})
	if err != nil || len(found.Sites) != 1 || found.Sites[0].Offset != 0x100 {
		t.Fatalf("a copy where it did not change: %+v %v", found, err)
	}
}

// What is written: no more bytes than the place has, and of those only the ones the new number needs; a number
// too big for the place is refused, and so is a place that no longer holds the number.
func TestSavesValueWrites(t *testing.T) {
	a := valueFiller(0x1000, 6)
	b := append([]byte(nil), a...)
	binary.LittleEndian.PutUint16(a[0x100:], 100)
	binary.LittleEndian.PutUint16(b[0x100:], 250)
	binary.LittleEndian.PutUint32(a[0x200:], 100)
	binary.LittleEndian.PutUint32(b[0x200:], 250)
	binary.BigEndian.PutUint32(a[0x300:], 100)
	binary.BigEndian.PutUint32(b[0x300:], 250)
	app, paths := valueCopies(t, a, b)
	found, err := app.SavesValueFind(valueSteps(paths, "100", "250"))
	if err != nil || len(found.Sites) != 3 {
		t.Fatalf("%+v %v", found, err)
	}
	c, done, err := app.savesValueOpen(paths[1])
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	patch := func(site int, value string) (string, error) {
		p, err := savesValuePatches(c, "250", []SavesValueSet{{Site: found.Sites[site], Value: value}})
		if err != nil {
			return "", err
		}
		data, _ := base64.StdEncoding.DecodeString(p[0].Bytes)
		return fmt.Sprintf("%X:%X", p[0].Offset, data), nil
	}
	for _, tc := range []struct {
		site        int
		value, want string
	}{{0, "9999", "100:0F27"}, {0, "7", "100:0700"}, {1, "9999", "200:0F270000"}, {1, "70000", "200:70110100"},
		{2, "9999", "300:0000270F"}, {2, "7", "300:00000007"}, {1, "-1", "200:FFFFFFFF"}} {
		if got, err := patch(tc.site, tc.value); err != nil || got != tc.want {
			t.Errorf("site %d, %s: %s %v, want %s", tc.site, tc.value, got, err, tc.want)
		}
	}
	if _, err := patch(0, "70000"); err == nil || err.Error() != "cheat:value_fit:65535" {
		t.Errorf("a number too big for two bytes: %v", err)
	}
	if _, err := savesValuePatches(c, "251", []SavesValueSet{{Site: found.Sites[0], Value: "1"}}); err == nil || !strings.HasPrefix(err.Error(), "cheat:value_gone:") {
		t.Errorf("a place that does not hold the number: %v", err)
	}
	gone := found.Sites[0]
	gone.File = "files/sce_sys/param.sfo"
	if _, err := savesValuePatches(c, "250", []SavesValueSet{{Site: gone, Value: "1"}}); err == nil {
		t.Error("a file that cannot be changed was taken")
	}
	// kept as a cheat of the game: what it writes, at its place
	if err := app.SavesValueCheat(paths[1], "250", "Gold 9999", []SavesValueSet{{Site: found.Sites[1], Value: "9999"}}); err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(filepath.Join(filepath.Dir(paths[1]), "Cheats", "PPSA08576.savepatch"))
	if !strings.Contains(string(text), "[Gold 9999]") || !strings.Contains(string(text), "write at 0x200: 0x0F270000") {
		t.Fatalf("the cheat written:\n%s", text)
	}
}

// A smaller number put where a bigger one was leaves none of the bigger one's bytes: 70000 made 7 reads 7.
func TestSavesValueSmallerNumber(t *testing.T) {
	a := valueFiller(0x1000, 8)
	b := append([]byte(nil), a...)
	binary.LittleEndian.PutUint32(a[0x100:], 100)
	binary.LittleEndian.PutUint32(b[0x100:], 70000)
	binary.BigEndian.PutUint32(a[0x200:], 100)
	binary.BigEndian.PutUint32(b[0x200:], 70000)
	app, paths := valueCopies(t, a, b)
	found, err := app.SavesValueFind(valueSteps(paths, "100", "70000"))
	if err != nil || len(found.Sites) != 2 {
		t.Fatalf("%+v %v", found, err)
	}
	saved, err := app.SavesValueSave(paths[1], "70000", []SavesValueSet{{Site: found.Sites[0], Value: "7"}, {Site: found.Sites[1], Value: "7"}})
	if err != nil {
		t.Fatal(err)
	}
	got := fileOf(t, saved, "files/memory.dat")
	if le, be := binary.LittleEndian.Uint32(got[0x100:]), binary.BigEndian.Uint32(got[0x200:]); le != 7 || be != 7 {
		t.Fatalf("7 was put and the copy reads %d and %d", le, be)
	}
}

// A file kept packed is searched unpacked, and the copy written holds it packed with its checksum right.
func TestSavesValuePacked(t *testing.T) {
	make2 := func(v uint32) []byte {
		plain := packedPlain()
		binary.LittleEndian.PutUint32(plain[0x600:], v)
		sum := md5.Sum(plain[0x200:0x900])
		copy(plain[0x1ec:], sum[:])
		return plain
	}
	dir := t.TempDir()
	var paths []string
	for i, v := range []uint32{100, 250} {
		files := map[string][]byte{"files/checkpoint.dat": packedStore(make2(v)), "files/sce_sys/param.sfo": make([]byte, 64)}
		paths = append(paths, editFixtureDir(t, dir, fmt.Sprintf("PPSA08576_AUTOSAVE0_11dcf0c6_20120116-21080%d_o.mpsave", i), "decrypted", "AUTOSAVE0", files,
			[]string{"files/checkpoint.dat", "files/sce_sys/param.sfo"}))
	}
	app := &App{}
	app.savesFolder = func() string { return dir }
	packedCheats(t, dir)
	found, err := app.SavesValueFind(valueSteps(paths, "100", "250"))
	if err != nil || len(found.Sites) != 1 || found.Sites[0].Offset != 0x600 || found.Sites[0].File != "files/checkpoint.dat" {
		t.Fatalf("%+v %v", found, err)
	}
	saved, err := app.SavesValueSave(paths[1], "250", []SavesValueSet{{Site: found.Sites[0], Value: "9999"}})
	if err != nil {
		t.Fatal(err)
	}
	back := savesUnpack(fileOf(t, saved, "files/checkpoint.dat"))
	if back == nil || !bytes.Equal(back.plain, make2(9999)) {
		t.Fatal("the copy written does not hold the file packed, changed and with its MD5 right")
	}
}

// A save the game's lines decrypt is searched plain; with no such lines its cipher text holds no number.
func TestSavesValueEncrypted(t *testing.T) {
	app, path, plain := cryptSample(t)
	dir := filepath.Dir(path)
	binary.LittleEndian.PutUint32(plain[0x100:], 100)
	other := append([]byte(nil), plain...)
	binary.LittleEndian.PutUint32(other[0x100:], 250)
	var paths []string
	for i, p := range [][]byte{plain, other} {
		files := map[string][]byte{"files/USR-DATA": cryptSeal(p), "files/sce_sys/param.sfo": make([]byte, 64)}
		paths = append(paths, editFixtureDir(t, dir, fmt.Sprintf("PPSA08576_SAVEFILE00_11dcf0c6_20120116-21081%d_o.mpsave", i), "decrypted", "SAVEFILE00", files,
			[]string{"files/USR-DATA", "files/sce_sys/param.sfo"}))
	}
	if found, err := app.SavesValueFind(valueSteps(paths, "100", "250")); err != nil || len(found.Sites) != 0 {
		t.Fatalf("in cipher text: %+v %v", found, err)
	}
	cheatsWrite(t, dir, cryptRecipe)
	found, err := app.SavesValueFind(valueSteps(paths, "100", "250"))
	if err != nil || len(found.Sites) != 1 || found.Sites[0].Offset != 0x100 {
		t.Fatalf("%+v %v", found, err)
	}
	saved, err := app.SavesValueSave(paths[1], "250", []SavesValueSet{{Site: found.Sites[0], Value: "9999"}})
	if err != nil {
		t.Fatal(err)
	}
	view, err := app.SavesEditOpen(saved)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := app.SavesEditRead(view.ID, "files/USR-DATA", 0x100, 4)
	if raw, _ := base64.StdEncoding.DecodeString(got); binary.LittleEndian.Uint32(raw) != 9999 {
		t.Fatalf("the copy written, opened again, has %X there", raw)
	}
}

// With MAXPACK_DS_COPIES (real copies of Death Stranding Director's Cut for another user, ";" between them): the
// checksum of each is found in the copy alone, and a material that differs between two of them is found where it
// is in the second, though its place moved, put to 9999 and saved with the MD5 right.
func TestSavesValueReal(t *testing.T) {
	src := os.Getenv("MAXPACK_DS_COPIES")
	if src == "" {
		t.Skip("MAXPACK_DS_COPIES is not set")
	}
	dir := t.TempDir()
	app := &App{}
	app.savesFolder = func() string { return dir }
	var paths []string
	for _, s := range strings.Split(src, ";") {
		in, err := os.Open(s)
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, filepath.Base(s))
		out, _ := os.Create(p)
		io.Copy(out, in)
		in.Close()
		out.Close()
		paths = append(paths, p)
	}
	const file = "files/checkpoint.dat"
	plain := func(p string) []byte {
		c, done, err := app.savesValueOpen(p)
		if err != nil {
			t.Fatal(err)
		}
		defer done()
		b, _ := c.readAt(file, 0, c.files[file].size)
		return b
	}
	for _, p := range paths {
		c, done, err := app.savesValueOpen(p)
		if err != nil {
			t.Fatal(err)
		}
		if lines := app.cheatsFindSum(c, file, nil); !strings.Contains(lines, "set [h]:md5") || !strings.Contains(lines, "write at 0x1EC:[h]") {
			t.Errorf("%s: the checksum found is %q", filepath.Base(p), lines)
		}
		done()
	}
	marker, _ := hex.DecodeString("D598821705F1C4895529")
	for i := range paths {
		for j := range paths {
			if i == j {
				continue
			}
			x, y := plain(paths[i]), plain(paths[j])
			mx, my := bytes.Index(x, marker), bytes.Index(y, marker)
			if mx < 0 || my < 0 {
				continue
			}
			for at := 0x0D + 0x34; at < 0x0D+60*0x98; at += 8 {
				vx, vy := binary.LittleEndian.Uint32(x[mx+at:]), binary.LittleEndian.Uint32(y[my+at:])
				if vx == vy || vx == 0 || vy == 0 || vx > 100000 || vy > 100000 {
					continue
				}
				found, err := app.SavesValueFind([]SavesValueStep{{paths[i], fmt.Sprint(vx)}, {paths[j], fmt.Sprint(vy)}})
				if err != nil {
					t.Fatal(err)
				}
				for _, s := range found.Sites {
					if s.Offset != int64(my+at) {
						continue
					}
					saved, err := app.SavesValueSave(paths[j], fmt.Sprint(vy), []SavesValueSet{{Site: s, Value: "9999"}})
					if err != nil {
						t.Fatal(err)
					}
					z := plain(saved)
					sum := md5.Sum(z[0x200 : 0x200+binary.LittleEndian.Uint32(z[0x1FC:])])
					if binary.LittleEndian.Uint32(z[my+at:]) != 9999 || !bytes.Equal(sum[:], z[0x1EC:0x1FC]) {
						t.Fatal("the copy saved does not hold 9999 there with its MD5 right")
					}
					t.Logf("%d -> %d at 0x%X (0x%X in the copy before): %d places, moved %v", vx, vy, my+at, mx+at, found.Total, s.Moved)
					return
				}
				t.Fatalf("%d -> %d at 0x%X was not among the %d places found", vx, vy, my+at, found.Total)
			}
		}
	}
	t.Skip("no material differs between the copies")
}
