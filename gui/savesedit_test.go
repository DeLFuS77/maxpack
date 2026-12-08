// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// editFixture writes a copy for another user as MaxPack for the console makes it: files/ with the save's files,
// sce_sys among them, and manifest.json last. files maps a path in the zip to its bytes.
func editFixture(t *testing.T, dir, name, kind string, files map[string][]byte, order []string) string {
	t.Helper()
	return editFixtureDir(t, dir, name, kind, "sce_sdmemory", files, order)
}

func editFixtureDir(t *testing.T, dir, name, kind, saveDir string, files map[string][]byte, order []string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	var listed []map[string]any
	for _, p := range order {
		data := files[p]
		h, err := w.CreateHeader(&zip.FileHeader{Name: p, Method: zip.Store, Modified: time.Unix(1326750000, 0)})
		if err != nil {
			t.Fatal(err)
		}
		h.Write(data)
		sum := sha256.Sum256(data)
		listed = append(listed, map[string]any{"path": p, "size": len(data), "mode": 0o775, "uid": 0, "gid": 0, "sha256": hex.EncodeToString(sum[:])})
	}
	manifest, _ := json.Marshal(map[string]any{"format": 1, "kind": kind, "title_id": "PPSA08576", "dir_name": saveDir, "uid": "11dcf0c6", "db_row": map[string]any{"account_id": json.Number("-8155930467347312345")},
		"account_id": "0D52645A981203C7", "console": "c0ffee", "created": "2012-01-16T21:08:15Z", "fw": "13.60", "maxpack": "1.5.0", "files": listed, "skipped": []any{}})
	h, _ := w.CreateHeader(&zip.FileHeader{Name: "manifest.json", Method: zip.Store})
	h.Write(manifest)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return path
}

const editName = "PPSA08576_sce_sdmemory_11dcf0c6_20120116-210804_o.mpsave"

func editSample(t *testing.T) (*App, string, []byte) {
	t.Helper()
	dir := t.TempDir()
	memory := make([]byte, 3<<20) // bigger than a chunk of the search
	for i := range memory {
		memory[i] = byte(i * 7)
	}
	copy(memory[1<<20-3:], []byte("GOLD")) // across the first chunk's end
	files := map[string][]byte{"files/memory.dat": memory, "files/sce_sys/param.sfo": make([]byte, 64), "files/sce_sys/keystone": bytes.Repeat([]byte{9}, 96)}
	path := editFixture(t, dir, editName, "decrypted", files, []string{"files/memory.dat", "files/sce_sys/keystone", "files/sce_sys/param.sfo"})
	a := &App{}
	a.savesFolder = func() string { return dir }
	return a, path, memory
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func TestSavesEditSaveRoundTrip(t *testing.T) {
	a, path, memory := editSample(t)
	before, _ := os.ReadFile(path)
	view, err := a.SavesEditOpen(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Files) != 3 || view.Files[0].Path != "files/memory.dat" || view.Files[0].ReadOnly || !view.Files[1].ReadOnly {
		t.Fatalf("files %+v", view.Files)
	}
	got, err := a.SavesEditRead(view.ID, "files/memory.dat", 10, 4)
	if err != nil || got != b64(memory[10:14]) {
		t.Fatalf("read %q %v", got, err)
	}
	saved, err := a.SavesEditSave(view.ID, []SavesPatch{{File: "files/memory.dat", Offset: 100, Bytes: b64([]byte{1, 2, 3})}})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(saved) != filepath.Dir(path) || saved == path || !savesValidName(filepath.Base(saved)) ||
		!strings.HasPrefix(filepath.Base(saved), "PPSA08576_sce_sdmemory_11dcf0c6_") || !strings.HasSuffix(saved, "_o.mpsave") {
		t.Fatalf("saved as %s", saved)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Fatal("the original changed")
	}
	// the new copy opens (its checks pass) and has the change and nothing else
	again, err := a.SavesEditOpen(saved)
	if err != nil {
		t.Fatal(err)
	}
	want := append([]byte(nil), memory...)
	copy(want[100:], []byte{1, 2, 3})
	for off := int64(0); off < int64(len(want)); off += 64 << 10 {
		n := min(int64(64<<10), int64(len(want))-off)
		got, _ := a.SavesEditRead(again.ID, "files/memory.dat", off, n)
		if got != b64(want[off:off+n]) {
			t.Fatalf("bytes at %d differ", off)
		}
	}
	z, _ := zip.OpenReader(saved)
	defer z.Close()
	var m map[string]any
	for _, f := range z.File {
		if f.Name == "manifest.json" {
			r, _ := f.Open()
			json.NewDecoder(r).Decode(&m)
			r.Close()
		}
	}
	if m["edited"] != true || m["edited_from"] != editName || m["kind"] != "decrypted" || z.File[len(z.File)-1].Name != "manifest.json" {
		t.Fatalf("manifest %v", m)
	}
}

func TestSavesEditRefusesBadBackups(t *testing.T) {
	dir := t.TempDir()
	a := &App{}
	exact := editFixture(t, dir, "PPSA08576_sce_sdmemory_11dcf0c6_20120116-210804_x.mpsave", "encrypted", map[string][]byte{"image/sdimg_sce_sdmemory": {1}}, []string{"image/sdimg_sce_sdmemory"})
	if _, err := a.SavesEditOpen(exact); err == nil {
		t.Error("a backup (exact copy) opened")
	}
	evil := editFixture(t, dir, "PPSA08576_sce_sdmemory_11dcf0c6_20120116-210805_o.mpsave", "decrypted", map[string][]byte{"files/../x": {1}}, []string{"files/../x"})
	if _, err := a.SavesEditOpen(evil); err == nil {
		t.Error("a path with .. opened")
	}
	// a file whose bytes do not match its SHA-256
	_, path, _ := editSample(t)
	data, _ := os.ReadFile(path)
	i := bytes.Index(data, []byte("GOLD"))
	data[i] = 'C'
	os.WriteFile(path, data, 0o644)
	if _, err := a.SavesEditOpen(path); err == nil {
		t.Error("a damaged copy opened")
	}
}

func TestSavesEditPatchBounds(t *testing.T) {
	a, path, memory := editSample(t)
	view, _ := a.SavesEditOpen(path)
	for _, p := range []SavesPatch{
		{File: "files/memory.dat", Offset: int64(len(memory)) - 1, Bytes: b64([]byte{1, 2})},
		{File: "files/memory.dat", Offset: -1, Bytes: b64([]byte{1})},
		{File: "files/sce_sys/keystone", Offset: 0, Bytes: b64([]byte{1})},
		{File: "files/other", Offset: 0, Bytes: b64([]byte{1})},
	} {
		if _, err := a.SavesEditSave(view.ID, []SavesPatch{p}); err == nil {
			t.Errorf("patch %+v saved", p)
		}
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Fatalf("%d files after refused saves", len(entries))
	}
}

func TestSavesEditFindAcrossChunks(t *testing.T) {
	a, path, _ := editSample(t)
	view, _ := a.SavesEditOpen(path)
	at, err := a.SavesEditFind(view.ID, "files/memory.dat", "GOLD", false, 0, nil)
	if err != nil || at != 1<<20-3 {
		t.Fatalf("text found at %d (%v)", at, err)
	}
	at, _ = a.SavesEditFind(view.ID, "files/memory.dat", "47 4f 4c 44", true, at+1, nil)
	if at != -1 {
		t.Fatalf("found again at %d", at)
	}
	// a change not saved yet is searched too
	at, _ = a.SavesEditFind(view.ID, "files/memory.dat", "CAFE", false, 0, []SavesPatch{{File: "files/memory.dat", Offset: 2 << 20, Bytes: b64([]byte("CAFE"))}})
	if at != 2<<20 {
		t.Fatalf("a pending change found at %d", at)
	}
	if _, err := a.SavesEditFind(view.ID, "files/memory.dat", "zz", true, 0, nil); err == nil {
		t.Error("bad hex taken")
	}
}

func TestSavesEditDiff(t *testing.T) {
	a, path, memory := editSample(t)
	other := append([]byte(nil), memory...)
	other[5] ^= 0xff
	other[6] ^= 0xff
	other[2<<20] ^= 1
	other = append(other, 1, 2, 3)
	dir := filepath.Dir(path)
	otherPath := editFixture(t, dir, "PPSA08576_sce_sdmemory_11dcf0c6_20120116-220000_o.mpsave", "decrypted",
		map[string][]byte{"files/memory.dat": other}, []string{"files/memory.dat"})
	view, _ := a.SavesEditOpen(path)
	ranges, err := a.SavesEditDiff(view.ID, "files/memory.dat", otherPath)
	if err != nil {
		t.Fatal(err)
	}
	want := []SavesRange{{5, 2}, {2 << 20, 1}, {int64(len(memory)), 3}}
	if len(ranges) != len(want) {
		t.Fatalf("ranges %v", ranges)
	}
	for i := range want {
		if ranges[i] != want[i] {
			t.Fatalf("ranges %v, want %v", ranges, want)
		}
	}
}

func TestSavesEditRefusesBadManifestNames(t *testing.T) {
	dir := t.TempDir()
	a := &App{}
	evil := editFixtureDir(t, dir, "PPSA08576_x_11dcf0c6_20120116-210804_o.mpsave", "decrypted", "x/../../../escaped",
		map[string][]byte{"files/a": {1}}, []string{"files/a"})
	if _, err := a.SavesEditOpen(evil); err == nil {
		t.Fatal("a copy whose save name climbs out of the folder opened")
	}
}

func TestSavesEditKeepsBigNumbers(t *testing.T) {
	a, path, _ := editSample(t)
	view, _ := a.SavesEditOpen(path)
	saved, err := a.SavesEditSave(view.ID, []SavesPatch{{File: "files/memory.dat", Offset: 0, Bytes: b64([]byte{1})}})
	if err != nil {
		t.Fatal(err)
	}
	z, _ := zip.OpenReader(saved)
	defer z.Close()
	for _, f := range z.File {
		if f.Name == "manifest.json" {
			r, _ := f.Open()
			data, _ := io.ReadAll(r)
			r.Close()
			if !bytes.Contains(data, []byte("-8155930467347312345")) {
				t.Fatalf("the account id changed: %s", data)
			}
		}
	}
}

func TestSavesEditUnknownFile(t *testing.T) {
	a, path, _ := editSample(t)
	view, _ := a.SavesEditOpen(path)
	if _, err := a.SavesEditFind(view.ID, "files/none", "GOLD", false, 0, nil); err == nil {
		t.Error("find in a file not there")
	}
	if _, err := a.SavesEditDiff(view.ID, "files/none", path); err == nil {
		t.Error("diff of a file not there")
	}
}
