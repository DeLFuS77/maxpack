// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeSFO is a save's param.sfo with the fields a console writes that say what save it is: texts (format 0x0204)
// and bytes (0x0004), in the order given.
func fakeSFO(fields ...[2]any) []byte {
	var keys, data bytes.Buffer
	index := make([]byte, 16*len(fields))
	for i, f := range fields {
		key := f[0].(string)
		var value []byte
		format := uint16(0x0004)
		if text, ok := f[1].(string); ok {
			value, format = append([]byte(text), 0), 0x0204
		} else {
			value = f[1].([]byte)
		}
		e := index[i*16:]
		binary.LittleEndian.PutUint16(e, uint16(keys.Len()))
		binary.LittleEndian.PutUint16(e[2:], format)
		binary.LittleEndian.PutUint32(e[4:], uint32(len(value)))
		binary.LittleEndian.PutUint32(e[8:], uint32(len(value)))
		binary.LittleEndian.PutUint32(e[12:], uint32(data.Len()))
		keys.WriteString(key)
		keys.WriteByte(0)
		data.Write(value)
	}
	head := make([]byte, 20)
	copy(head, "\x00PSF")
	binary.LittleEndian.PutUint32(head[4:], 0x0101)
	binary.LittleEndian.PutUint32(head[8:], uint32(20+len(index)))
	binary.LittleEndian.PutUint32(head[12:], uint32(20+len(index)+keys.Len()))
	binary.LittleEndian.PutUint32(head[16:], uint32(len(fields)))
	return append(append(append(head, index...), keys.Bytes()...), data.Bytes()...)
}

// a save's param.sfo: its game, its directory, and in PARAMS (at 4) the user who made it
func fakeSaveSFO(title, dir string, uid uint32) []byte {
	params := make([]byte, 1024)
	binary.LittleEndian.PutUint32(params[4:], uid)
	account := make([]byte, 8)
	binary.LittleEndian.PutUint64(account, 0x0102030405060708)
	return fakeSFO([2]any{"ACCOUNT_ID", account}, [2]any{"MAINTITLE", "A Game"}, [2]any{"PARAMS", params},
		[2]any{"SAVEDATA_DIRECTORY", dir}, [2]any{"TITLE_ID", title})
}

type zipFile struct {
	name string
	data []byte
}

// writeZip makes a zip as another tool would: compressed, with the names as given (also ones no MaxPack zip has).
func writeZip(t *testing.T, path string, files ...zipFile) {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, f := range files {
		zw, err := w.CreateHeader(&zip.FileHeader{Name: f.name, Method: zip.Deflate})
		if err != nil {
			t.Fatal(err)
		}
		zw.Write(f.data)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// a copy MaxPack made, as bytes: stored entries and a manifest that lists them
func fakeCopy(t *testing.T, kind, title, dir, uid string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	body := []byte("the save's data")
	zw, _ := w.CreateHeader(&zip.FileHeader{Name: "files/DATA", Method: zip.Store})
	zw.Write(body)
	sum := sha256.Sum256(body)
	manifest, _ := json.Marshal(map[string]any{"format": 1, "kind": kind, "title_id": title, "dir_name": dir, "uid": uid,
		"created": "2026-12-01T10:20:30Z", "skipped": []string{},
		"files": []map[string]any{{"path": "files/DATA", "size": len(body), "mode": 511, "sha256": hex.EncodeToString(sum[:])}}})
	zw, _ = w.CreateHeader(&zip.FileHeader{Name: "manifest.json", Method: zip.Store})
	zw.Write(manifest)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func importedManifest(t *testing.T, path string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(zipEntries(t, path)["manifest.json"], &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func folderNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// TestSavesImportFolder: a save's own files in a zip (a folder with sce_sys/param.sfo, inside whatever folders the
// tool that made it put around) become a copy for another user that the console takes: every entry stored, the files
// under files/ with their size and SHA-256 in a manifest of format 1 written last, nothing skipped, and a name made
// of what the manifest says.
func TestSavesImportFolder(t *testing.T) {
	a, dir := newSavesApp(t, &fakeSavesConsole{})
	src := filepath.Join(t.TempDir(), "a friend's save.zip")
	big := bytes.Repeat([]byte("progress "), 5000)
	writeZip(t, src,
		zipFile{"Some Site/PS5/SAVEDATA/whatever/sce_sys/param.sfo", fakeSaveSFO("PPSA00001", "SAVE.01", 0x1a2b3c4d)},
		zipFile{"Some Site/PS5/SAVEDATA/whatever/sce_sys/keystone", bytes.Repeat([]byte{7}, 96)},
		zipFile{"Some Site/PS5/SAVEDATA/whatever/USR-DATA", big},
		zipFile{"Some Site/PS5/SAVEDATA/whatever/slots/one.bin", []byte("one")},
		zipFile{"Some Site/readme.txt", []byte("thanks for downloading")},
		zipFile{"__MACOSX/Some Site/._readme.txt", []byte("junk")},
		zipFile{"Some Site/PS5/SAVEDATA/whatever/.DS_Store", []byte("junk")})
	res := a.SavesImport(src)
	if res.Error != "" || len(res.Names) != 1 || res.Made != 1 || len(res.Skipped) != 0 {
		t.Fatalf("result = %+v", res)
	}
	name := res.Names[0]
	if !savesValidName(name) || !strings.HasPrefix(name, "PPSA00001_SAVE.01_1a2b3c4d_") || !strings.HasSuffix(name, "_o.mpsave") {
		t.Fatalf("name = %q", name)
	}
	if got := folderNames(t, dir); len(got) != 1 || got[0] != name {
		t.Fatalf("the saves folder has %v, want only the copy", got)
	}
	path := filepath.Join(dir, name)
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, f := range r.File {
		if f.Method != zip.Store {
			t.Errorf("%s is compressed: the console reads stored entries only", f.Name)
		}
		order = append(order, f.Name)
	}
	r.Close()
	want := []string{"files/USR-DATA", "files/sce_sys/keystone", "files/sce_sys/param.sfo", "files/slots/one.bin", "manifest.json"}
	if strings.Join(order, " ") != strings.Join(want, " ") {
		t.Fatalf("entries = %v, want %v", order, want)
	}
	entries := zipEntries(t, path)
	if !bytes.Equal(entries["files/USR-DATA"], big) || string(entries["files/slots/one.bin"]) != "one" {
		t.Fatal("the save's files are not the zip's")
	}
	m := importedManifest(t, path)
	if m["format"] != float64(1) || m["kind"] != "decrypted" || m["title_id"] != "PPSA00001" || m["dir_name"] != "SAVE.01" ||
		m["uid"] != "1a2b3c4d" || m["account_id"] != "0102030405060708" || m["imported"] != true || m["imported_from"] != "a friend's save.zip" {
		t.Fatalf("manifest = %v", m)
	}
	if skipped, ok := m["skipped"].([]any); !ok || len(skipped) != 0 {
		t.Fatalf("skipped = %v: the console refuses a copy that left files out", m["skipped"])
	}
	files := m["files"].([]any)
	if len(files) != 4 {
		t.Fatalf("the manifest lists %d files, want 4", len(files))
	}
	for _, item := range files {
		f := item.(map[string]any)
		data, ok := entries[f["path"].(string)]
		sum := sha256.Sum256(data)
		if !ok || f["size"] != float64(len(data)) || f["sha256"] != hex.EncodeToString(sum[:]) {
			t.Errorf("%v does not say what its file is", f)
		}
	}
	// what the editor and the transfer read of a copy reads this one too
	if _, err := savesOpenCopy(path); err != nil {
		t.Fatalf("the copy does not open as one MaxPack made: %v", err)
	}

	// the same zip again: the copy made before, and no other
	again := a.SavesImport(src)
	if again.Error != "" || len(again.Names) != 1 || again.Names[0] != name || again.Made != 0 {
		t.Fatalf("the second time = %+v", again)
	}
	if got := folderNames(t, dir); len(got) != 1 {
		t.Fatalf("the saves folder has %v after the second time", got)
	}
}

// TestSavesImportTellsTheSave: what save a folder is comes from its param.sfo; what that does not say, from the
// folders: Apollo's <user>_<title id>_<dir>, or a title id above and the folder's own name. A folder that names no
// game is left and told.
func TestSavesImportTellsTheSave(t *testing.T) {
	a, _ := newSavesApp(t, &fakeSavesConsole{})
	bare := fakeSFO([2]any{"MAINTITLE", "A Game"})
	src := filepath.Join(t.TempDir(), "saves.zip")
	writeZip(t, src,
		// a zip made on Windows by a tool that writes "\" between folders
		zipFile{`PS4\APOLLO\0a0b0c0d_CUSA00002_Slot-3\sce_sys\param.sfo`, bare},
		zipFile{`PS4\APOLLO\0a0b0c0d_CUSA00002_Slot-3\data.sav`, []byte("apollo")},
		zipFile{"PS4/SAVEDATA/0102030405060708/CUSA00003/Auto0/sce_sys/param.sfo", bare},
		zipFile{"PS4/SAVEDATA/0102030405060708/CUSA00003/Auto0/data.sav", []byte("plain")},
		// the two say different things: the param.sfo is the one believed
		zipFile{"11111111_CUSA00009_Wrong/sce_sys/param.sfo", fakeSaveSFO("CUSA00004", "Right", 0x22222222)},
		zipFile{"11111111_CUSA00009_Wrong/data.sav", []byte("sfo")},
		zipFile{"mystery/sce_sys/param.sfo", bare},
		zipFile{"mystery/data.sav", []byte("?")},
		// only its sce_sys: no file of the game's
		zipFile{"CUSA00005/Empty/sce_sys/param.sfo", bare})
	res := a.SavesImport(src)
	if res.Error != "" || res.Made != 3 {
		t.Fatalf("result = %+v", res)
	}
	heads := map[string]bool{}
	for _, name := range res.Names {
		heads[name[:strings.LastIndex(name[:len(name)-len("_o.mpsave")], "_")]] = true
	}
	for _, want := range []string{"CUSA00002_Slot-3_0a0b0c0d", "CUSA00003_Auto0_00000000", "CUSA00004_Right_22222222"} {
		if !heads[want] {
			t.Errorf("no copy of %s in %v", want, res.Names)
		}
	}
	// the saves of one zip are made at one time: the list shows them as one copy
	stamp := func(name string) string {
		return name[len(name)-len("20261212-101500_o.mpsave") : len(name)-len("_o.mpsave")]
	}
	for _, name := range res.Names {
		if stamp(name) != stamp(res.Names[0]) {
			t.Errorf("%s and %s are of different times", name, res.Names[0])
		}
	}
	why := map[string]string{}
	for _, s := range res.Skipped {
		why[s.Name] = s.Why
	}
	if len(why) != 2 || why["mystery"] != "unknown_game" || why["CUSA00005/Empty"] != "bad_files" {
		t.Fatalf("skipped = %+v", res.Skipped)
	}
}

// TestSavesImportCopies: the copies MaxPack made that a zip holds, at any depth and whatever the zip is called, go to
// the saves folder as they are, under the name their manifest gives them (a renamed one too); a file there already
// is never written over (another copy of that name goes beside it, a second later), and a file that only looks like
// a copy is left and told.
func TestSavesImportCopies(t *testing.T) {
	a, dir := newSavesApp(t, &fakeSavesConsole{})
	good := fakeCopy(t, "decrypted", "PPSA00001", "Auto", "10000001")
	exact := fakeCopy(t, "encrypted", "PPSA00001", "Auto", "10000001")
	const goodName, exactName = "PPSA00001_Auto_10000001_20261130-080000_o.mpsave", "PPSA00001_Auto_10000001_20261130-080001_x.mpsave"
	if err := os.WriteFile(filepath.Join(dir, exactName), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "from a friend.zip")
	writeZip(t, src,
		zipFile{"saves/deep/" + goodName, good},
		zipFile{"saves/" + exactName, exact},
		zipFile{"saves/my save (1).mpsave", fakeCopy(t, "decrypted", "CUSA00002", "Slot", "20000002")},
		// a name of another save than its manifest says
		zipFile{"saves/PPSA00009_Other_10000001_20261130-080000_o.mpsave", fakeCopy(t, "decrypted", "PPSA00007", "Real", "30000003")},
		zipFile{"saves/PPSA00001_Fake_10000001_20261130-080000_o.mpsave", []byte("not a zip")})
	res := a.SavesImport(src)
	if res.Error != "" || res.Made != 4 || len(res.Names) != 4 {
		t.Fatalf("result = %+v", res)
	}
	want := map[string]bool{goodName: true, "PPSA00001_Auto_10000001_20261130-080002_x.mpsave": true, "CUSA00002_Slot_20000002_20261201-102030_o.mpsave": true, "PPSA00007_Real_30000003_20261201-102030_o.mpsave": true}
	for _, name := range res.Names {
		if !want[name] {
			t.Errorf("took %q", name)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(dir, goodName)); !bytes.Equal(data, good) {
		t.Error("the copy is not the zip's, byte for byte")
	}
	if data, _ := os.ReadFile(filepath.Join(dir, exactName)); string(data) != "mine" {
		t.Error("a copy that was there was written over")
	}
	if len(res.Skipped) != 1 || res.Skipped[0].Why != "bad_backup" || !strings.HasSuffix(res.Skipped[0].Name, "PPSA00001_Fake_10000001_20261130-080000_o.mpsave") {
		t.Fatalf("skipped = %+v", res.Skipped)
	}
	if got := folderNames(t, dir); len(got) != 5 {
		t.Fatalf("the saves folder has %v: nothing but the copies may be left", got)
	}

	// a copy on its own, renamed: the same
	a2, dir2 := newSavesApp(t, &fakeSavesConsole{})
	lone := filepath.Join(t.TempDir(), "save.mpsave")
	os.WriteFile(lone, good, 0o644)
	if res := a2.SavesImport(lone); res.Error != "" || res.Made != 1 || res.Names[0] != "PPSA00001_Auto_10000001_20261201-102030_o.mpsave" {
		t.Fatalf("a copy on its own = %+v", res)
	}
	if got := folderNames(t, dir2); len(got) != 1 {
		t.Fatalf("the saves folder has %v", got)
	}
}

// TestSavesImportSealed: a save still sealed (an image, or a PS4 save with its key beside it) is told and left: only
// a console opens it. A zip with no save at all says so, and so does a file that is no zip.
func TestSavesImportSealed(t *testing.T) {
	a, dir := newSavesApp(t, &fakeSavesConsole{})
	src := filepath.Join(t.TempDir(), "sealed.zip")
	writeZip(t, src,
		zipFile{"PS4/SAVEDATA/0102030405060708/CUSA00002/Slot1", bytes.Repeat([]byte{1}, 4096)},
		zipFile{"PS4/SAVEDATA/0102030405060708/CUSA00002/Slot1.bin", bytes.Repeat([]byte{2}, 96)},
		zipFile{"PPSA00001/sdimg_Auto", bytes.Repeat([]byte{3}, 4096)},
		zipFile{"notes.bin", []byte("not a key")},
		zipFile{"notes", []byte("nor a save")})
	res := a.SavesImport(src)
	if res.Error != "" || len(res.Names) != 0 || len(res.Skipped) != 2 {
		t.Fatalf("result = %+v", res)
	}
	for _, s := range res.Skipped {
		if s.Why != "encrypted" || (s.Name != "PS4/SAVEDATA/0102030405060708/CUSA00002/Slot1" && s.Name != "PPSA00001/sdimg_Auto") {
			t.Errorf("skipped %+v", s)
		}
	}
	empty := filepath.Join(t.TempDir(), "photos.zip")
	writeZip(t, empty, zipFile{"a.jpg", []byte("jpg")})
	if res := a.SavesImport(empty); res.Error != "nothing" {
		t.Fatalf("a zip with no save = %+v", res)
	}
	plain := filepath.Join(t.TempDir(), "text.zip")
	os.WriteFile(plain, []byte("hello"), 0o644)
	if res := a.SavesImport(plain); res.Error != "bad_backup" {
		t.Fatalf("a file that is no zip = %+v", res)
	}
	if res := a.SavesImport(filepath.Join(t.TempDir(), "gone.zip")); res.Error != "io" {
		t.Fatalf("a file that is not there = %+v", res)
	}
	if got := folderNames(t, dir); len(got) != 0 {
		t.Fatalf("the saves folder has %v", got)
	}
}

// TestSavesImportBadFiles: a save with a file name that would leave its folder, or twice the same file, is left
// whole (a copy that left files out would lose them on the console), and nothing is written outside the saves folder.
func TestSavesImportBadFiles(t *testing.T) {
	a, dir := newSavesApp(t, &fakeSavesConsole{})
	src := filepath.Join(t.TempDir(), "odd.zip")
	sfo := fakeSaveSFO("PPSA00001", "Auto", 1)
	writeZip(t, src,
		zipFile{"up/sce_sys/param.sfo", sfo}, zipFile{"up/data", []byte("a")}, zipFile{"up/../../escaped", []byte("b")},
		zipFile{"twice/sce_sys/param.sfo", fakeSaveSFO("PPSA00002", "Auto", 1)}, zipFile{"twice/data", []byte("a")}, zipFile{`twice\data`, []byte("b")},
		zipFile{"spare/sce_sys/param.sfo", fakeSaveSFO("PPSA00003", "sce_bu_Auto", 1)}, zipFile{"spare/data", []byte("a")})
	res := a.SavesImport(src)
	why := map[string]string{}
	for _, s := range res.Skipped {
		why[s.Name] = s.Why
	}
	if res.Error != "" || len(res.Names) != 0 || why["up"] != "bad_files" || why["twice"] != "bad_files" || why["spare"] != "unknown_game" {
		t.Fatalf("result = %+v", res)
	}
	if got := folderNames(t, dir); len(got) != 0 {
		t.Fatalf("the saves folder has %v", got)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escaped")); err == nil {
		t.Fatal("a file was written outside the saves folder")
	}
}

// TestSavesSFO: a param.sfo's fields, and nothing for what is not one or points outside itself.
func TestSavesSFO(t *testing.T) {
	sfo := fakeSaveSFO("PPSA00001", "Auto", 0x11dcf0c6)
	fields := savesSFO(sfo)
	if fields["TITLE_ID"] != "PPSA00001" || fields["SAVEDATA_DIRECTORY"] != "Auto" || len(fields["PARAMS"].([]byte)) != 1024 {
		t.Fatalf("fields = %v", fields)
	}
	if title, dir, uid, account, ok := savesImportSlot(fields, ""); !ok || title != "PPSA00001" || dir != "Auto" || uid != "11dcf0c6" || account != "0102030405060708" {
		t.Fatalf("slot = %s %s %s %s %v", title, dir, uid, account, ok)
	}
	// its head, its index and its keys, a byte at a time, and every length of it: fields or none, never a panic
	for i := range sfo[:200] {
		for _, with := range []byte{0x00, 0x7f, 0x80, 0xff} {
			cut := append([]byte(nil), sfo...)
			cut[i] = with
			savesImportSlot(savesSFO(cut), "a/")
		}
	}
	for n := 0; n < len(sfo); n++ {
		savesSFO(sfo[:n])
	}
	if savesSFO([]byte("not a param.sfo at all")) != nil || savesSFO(nil) != nil {
		t.Fatal("fields of what is no param.sfo")
	}
}

// TestSavesImportOddNames: a save with a file name that is not UTF-8 (the console reads none), or with a name that is
// a file and a folder at once, is left and told, and the other saves of the zip are still taken.
func TestSavesImportOddNames(t *testing.T) {
	a, dir := newSavesApp(t, &fakeSavesConsole{})
	src := filepath.Join(t.TempDir(), "odd names.zip")
	writeZip(t, src,
		zipFile{"a/sce_sys/param.sfo", fakeSaveSFO("PPSA00001", "Auto", 1)}, zipFile{"a/\xff.dat", []byte("x")},
		zipFile{"b/sce_sys/param.sfo", fakeSaveSFO("PPSA00002", "Auto", 1)}, zipFile{"b/data", []byte("x")}, zipFile{"b/data/inside", []byte("y")},
		zipFile{"c/sce_sys/param.sfo", fakeSaveSFO("PPSA00003", "Auto", 1)}, zipFile{"c/data", []byte("x")}, zipFile{"c/desktop.ini", []byte("the game's own")})
	res := a.SavesImport(src)
	why := map[string]string{}
	for _, s := range res.Skipped {
		why[s.Name] = s.Why
	}
	if res.Error != "" || res.Made != 1 || why["a"] != "bad_files" || why["b"] != "bad_files" || !strings.HasPrefix(res.Names[0], "PPSA00003_Auto_00000001_") {
		t.Fatalf("result = %+v", res)
	}
	// a file of the save is the save's whatever it is called: a restore puts back exactly the copy's files
	if string(zipEntries(t, filepath.Join(dir, res.Names[0]))["files/desktop.ini"]) != "the game's own" {
		t.Error("a file of the save was left out of its copy")
	}
	if got := folderNames(t, dir); len(got) != 1 {
		t.Fatalf("the saves folder has %v", got)
	}
}

// TestSavesImportMost: a file may put only so much in the saves folder, all its saves together; what is past it is
// left and told.
func TestSavesImportMost(t *testing.T) {
	a, dir := newSavesApp(t, &fakeSavesConsole{})
	was := savesImportMaxTotal
	savesImportMaxTotal = 6000
	defer func() { savesImportMaxTotal = was }()
	src := filepath.Join(t.TempDir(), "bomb.zip")
	var files []zipFile
	for _, title := range []string{"PPSA00001", "PPSA00002", "PPSA00003"} {
		files = append(files, zipFile{title + "/sce_sys/param.sfo", fakeSaveSFO(title, "Auto", 1)}, zipFile{title + "/data", make([]byte, 1500)})
	}
	writeZip(t, src, files...)
	res := a.SavesImport(src)
	if res.Error != "" || res.Made != 2 || len(res.Skipped) != 1 || res.Skipped[0].Why != "too_big" {
		t.Fatalf("result = %+v", res)
	}
	if got := folderNames(t, dir); len(got) != 2 {
		t.Fatalf("the saves folder has %v", got)
	}
}

// TestSavesImportSameName: a copy whose name is taken by another copy (other bytes) is kept beside it, a second
// later; the same copy again is the one there. A date no name can carry gives a name of now, not one nothing reads.
func TestSavesImportSameName(t *testing.T) {
	a, dir := newSavesApp(t, &fakeSavesConsole{})
	mine := fakeCopy(t, "decrypted", "PPSA00001", "Auto", "10000001")
	const name = "PPSA00001_Auto_10000001_20261130-080000_o.mpsave"
	theirs := append(append([]byte(nil), mine...), 0) // other bytes (a zip may carry a tail), the same manifest
	if err := os.WriteFile(filepath.Join(dir, name), mine, 0o644); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "same name.zip")
	writeZip(t, src, zipFile{"one/" + name, theirs}, zipFile{"two/" + name, mine})
	res := a.SavesImport(src)
	const next = "PPSA00001_Auto_10000001_20261130-080001_o.mpsave"
	if res.Error != "" || res.Made != 1 || len(res.Names) != 2 || len(res.Skipped) != 0 {
		t.Fatalf("result = %+v", res)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, name)); !bytes.Equal(data, mine) {
		t.Error("the copy that was there changed")
	}
	if data, _ := os.ReadFile(filepath.Join(dir, next)); !bytes.Equal(data, theirs) {
		t.Errorf("the other copy is not beside it as %s: %v", next, folderNames(t, dir))
	}

	// "created" of a year a name cannot say
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	zw, _ := w.CreateHeader(&zip.FileHeader{Name: "files/DATA", Method: zip.Store})
	zw.Write([]byte("x"))
	zw, _ = w.CreateHeader(&zip.FileHeader{Name: "manifest.json", Method: zip.Store})
	zw.Write([]byte(`{"format":1,"kind":"decrypted","title_id":"PPSA00005","dir_name":"Auto","uid":"10000001","created":"9999-12-31T23:59:59-23:59","files":[{"path":"files/DATA","size":1,"sha256":"` + strings.Repeat("0", 64) + `"}]}`))
	w.Close()
	lone := filepath.Join(t.TempDir(), "far.mpsave")
	os.WriteFile(lone, buf.Bytes(), 0o644)
	far := a.SavesImport(lone)
	if far.Error != "" || far.Made != 1 || !savesImportCopyName.MatchString(far.Names[0]) {
		t.Fatalf("a copy of a far year = %+v", far)
	}

	// a compressed .mpsave is not a copy MaxPack made
	var packed bytes.Buffer
	w = zip.NewWriter(&packed)
	zw, _ = w.CreateHeader(&zip.FileHeader{Name: "manifest.json", Method: zip.Deflate})
	zw.Write([]byte(`{"format":1}`))
	w.Close()
	os.WriteFile(lone, packed.Bytes(), 0o644)
	if res := a.SavesImport(lone); res.Error != "bad_backup" {
		t.Fatalf("a compressed copy = %+v", res)
	}
	for _, left := range folderNames(t, dir) {
		if strings.HasSuffix(left, ".part") {
			t.Errorf("%s was left in the saves folder", left)
		}
	}
}

// TestSavesImportAfterAnEdit: the same save taken again is the copy made the first time, but never one the editor
// changed since (it keeps the mark of where it came from, with other bytes): the friend's own comes back.
func TestSavesImportAfterAnEdit(t *testing.T) {
	a, dir := newSavesApp(t, &fakeSavesConsole{})
	src := filepath.Join(t.TempDir(), "friend.zip")
	writeZip(t, src, zipFile{"s/sce_sys/param.sfo", fakeSaveSFO("PPSA00001", "Auto", 1)}, zipFile{"s/data", []byte("0123456789")})
	first := a.SavesImport(src)
	if first.Made != 1 {
		t.Fatalf("result = %+v", first)
	}
	id, err := a.SavesEditOpen(filepath.Join(dir, first.Names[0]))
	if err != nil {
		t.Fatal(err)
	}
	edited, err := a.SavesEditSave(id.ID, []SavesPatch{{File: "files/data", Offset: 0, Bytes: "/w=="}})
	a.SavesEditClose(id.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, first.Names[0])); err != nil {
		t.Fatal(err)
	}
	again := a.SavesImport(src)
	if again.Error != "" || again.Made != 1 || again.Names[0] == filepath.Base(edited) {
		t.Fatalf("after an edit = %+v (the edited copy is %s)", again, edited)
	}
	if string(zipEntries(t, filepath.Join(dir, again.Names[0]))["files/data"]) != "0123456789" {
		t.Error("the copy made again is not the friend's")
	}
}

// TestSavesImportTitleInAFolder: a title id is taken from a folder's name only when it stands alone there.
func TestSavesImportTitleInAFolder(t *testing.T) {
	bare := savesSFO(fakeSFO([2]any{"MAINTITLE", "A Game"}))
	if _, _, _, _, ok := savesImportSlot(bare, "XABCD12345678/Slot/"); ok {
		t.Error("a title id was read out of the middle of a longer word")
	}
	if title, dir, _, _, ok := savesImportSlot(bare, "saves (CUSA00002)/Slot/"); !ok || title != "CUSA00002" || dir != "Slot" {
		t.Errorf("a title id alone in a folder's name = %s %s %v", title, dir, ok)
	}
}

// TestSavesImportRoots: which folders are saves. A zip that is itself a save's folder (sce_sys at its top) is one
// save, with everything in it; a save's folder inside another's is that one's files; and a folder is only of the
// save whose folder it is in, not of one whose name it begins with.
func TestSavesImportRoots(t *testing.T) {
	a, dir := newSavesApp(t, &fakeSavesConsole{})
	top := filepath.Join(t.TempDir(), "PPSA00001 my save.zip")
	writeZip(t, top, zipFile{"sce_sys/param.sfo", fakeSaveSFO("PPSA00001", "Auto", 1)}, zipFile{"data", []byte("d")},
		zipFile{"inner/sce_sys/param.sfo", fakeSaveSFO("PPSA00009", "Other", 1)}, zipFile{"inner/data", []byte("i")})
	res := a.SavesImport(top)
	if res.Error != "" || res.Made != 1 || !strings.HasPrefix(res.Names[0], "PPSA00001_Auto_00000001_") {
		t.Fatalf("a zip that is a save's folder = %+v", res)
	}
	got := zipEntries(t, filepath.Join(dir, res.Names[0]))
	if string(got["files/data"]) != "d" || string(got["files/inner/data"]) != "i" || got["files/inner/sce_sys/param.sfo"] == nil {
		t.Errorf("the save's files are not all in its copy")
	}

	a2, dir2 := newSavesApp(t, &fakeSavesConsole{})
	beside := filepath.Join(t.TempDir(), "two.zip")
	writeZip(t, beside, zipFile{"a/sce_sys/param.sfo", fakeSaveSFO("PPSA00002", "One", 1)}, zipFile{"a/data", []byte("a")},
		zipFile{"ab/sce_sys/param.sfo", fakeSaveSFO("PPSA00003", "Two", 1)}, zipFile{"ab/data", []byte("ab")},
		zipFile{"abc/loose.txt", []byte("of no save")})
	res = a2.SavesImport(beside)
	if res.Error != "" || res.Made != 2 || len(res.Skipped) != 0 {
		t.Fatalf("two saves side by side = %+v", res)
	}
	for _, name := range res.Names {
		files := zipEntries(t, filepath.Join(dir2, name))
		want := map[bool]string{true: "a", false: "ab"}[strings.HasPrefix(name, "PPSA00002_")]
		if len(files) != 3 || string(files["files/data"]) != want {
			t.Errorf("%s has %d entries and data %q, want 3 and %q", name, len(files), files["files/data"], want)
		}
	}
}

// TestSavesImportNoDate: a copy that says no date of its own takes the one its name had, and taken again (whatever
// it is called then) it is the copy there, not another.
func TestSavesImportNoDate(t *testing.T) {
	a, dir := newSavesApp(t, &fakeSavesConsole{})
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	zw, _ := w.CreateHeader(&zip.FileHeader{Name: "files/DATA", Method: zip.Store})
	zw.Write([]byte("x"))
	zw, _ = w.CreateHeader(&zip.FileHeader{Name: "manifest.json", Method: zip.Store})
	zw.Write([]byte(`{"format":1,"kind":"decrypted","title_id":"PPSA00005","dir_name":"Auto","uid":"10000001","files":[{"path":"files/DATA","size":1,"sha256":"` + strings.Repeat("0", 64) + `"}]}`))
	w.Close()
	from := t.TempDir()
	// a name of another save than its manifest says, with a date
	named := filepath.Join(from, "PPSA00009_Wrong_10000001_20261105-121314_o.mpsave")
	os.WriteFile(named, buf.Bytes(), 0o644)
	first := a.SavesImport(named)
	if first.Error != "" || first.Made != 1 || first.Names[0] != "PPSA00005_Auto_10000001_20261105-121314_o.mpsave" {
		t.Fatalf("a copy with no date = %+v", first)
	}
	plain := filepath.Join(from, "save.mpsave")
	os.WriteFile(plain, buf.Bytes(), 0o644)
	again := a.SavesImport(plain)
	if again.Error != "" || again.Made != 0 || again.Names[0] != first.Names[0] {
		t.Fatalf("the same copy again = %+v", again)
	}
	if got := folderNames(t, dir); len(got) != 1 {
		t.Fatalf("the saves folder has %v", got)
	}
}

// TestSavesImportNoLinks: on a disk with no hard links (FAT, exFAT) a copy still takes its name, and never the place
// of a file that is there.
func TestSavesImportNoLinks(t *testing.T) {
	was := savesImportLink
	savesImportLink = func(string, string) error { return os.ErrInvalid }
	defer func() { savesImportLink = was }()
	a, dir := newSavesApp(t, &fakeSavesConsole{})
	src := filepath.Join(t.TempDir(), "friend.zip")
	writeZip(t, src, zipFile{"s/sce_sys/param.sfo", fakeSaveSFO("PPSA00001", "Auto", 1)}, zipFile{"s/data", []byte("0123456789")})
	res := a.SavesImport(src)
	if res.Error != "" || res.Made != 1 {
		t.Fatalf("result = %+v", res)
	}
	if _, err := savesOpenCopy(filepath.Join(dir, res.Names[0])); err != nil {
		t.Fatalf("the copy does not open: %v", err)
	}
	if got := folderNames(t, dir); len(got) != 1 {
		t.Fatalf("the saves folder has %v", got)
	}
	part := filepath.Join(dir, "new.part")
	os.WriteFile(part, []byte("new"), 0o644)
	there := filepath.Join(dir, "there.mpsave")
	os.WriteFile(there, []byte("old"), 0o644)
	if made, err := savesImportPlace(part, there); made || err != nil {
		t.Fatalf("placing over a file = %v, %v", made, err)
	}
	if data, _ := os.ReadFile(there); string(data) != "old" {
		t.Error("a file that was there was written over")
	}
}
