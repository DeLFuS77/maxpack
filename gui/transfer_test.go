// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"encoding/binary"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// writeFixtureMpsave writes a minimal open-backup .mpsave: a stored zip with files/ and a manifest.json.
func writeFixtureMpsave(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "PPSA01325_sce_sdmemory_x_o.mpsave")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z := zip.NewWriter(f)
	add := func(name string, data []byte) {
		w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		w.Write(data)
	}
	add("image/sdimg_sce_sdmemory", bytes.Repeat([]byte{0xAA}, 2048))
	manifest := `{"format":1,"kind":"encrypted","title_id":"PPSA01325","dir_name":"sce_sdmemory","uid":"11dcf0c6",
		"account_id":"0D52645A981203C7","files":[
		{"path":"image/sdimg_sce_sdmemory","size":2048,"mode":420},
		{"path":"meta/param.sfo","size":8,"mode":420}]}`
	add("manifest.json", []byte(manifest))
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOpenTransferSource(t *testing.T) {
	path := writeFixtureMpsave(t)
	src, err := openTransferSource(path, 0x11dcf0c6, 0x0D52645A981203C7, "player1")
	if err != nil {
		t.Fatal(err)
	}
	if src.titleID != "PPSA01325" || src.dir != "sce_sdmemory" {
		t.Errorf("title/dir: %q %q", src.titleID, src.dir)
	}
	// The image, and the same image as the console's spare copy, at their full console paths.
	if len(src.files) != 2 {
		t.Fatalf("files %d, want 2", len(src.files))
	}
	if src.files[0].rel != "/user/home/11dcf0c6/savedata_prospero/PPSA01325/sdimg_sce_sdmemory" || src.files[0].size != 2048 {
		t.Errorf("file0 %+v", src.files[0])
	}
	if src.files[1].rel != "/user/home/11dcf0c6/savedata_prospero/PPSA01325/sdimg_sce_bu_sce_sdmemory" {
		t.Errorf("file1 %+v", src.files[1])
	}
}

func TestTransferSourceItemsAndMetadata(t *testing.T) {
	path := writeFixtureMpsave(t)
	src, err := openTransferSource(path, 0x11dcf0c6, 0x0D52645A981203C7, "player1")
	if err != nil {
		t.Fatal(err)
	}
	items, err := src.Items()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("items %d", len(items))
	}
	// The first item's GFP5 header carries its size and path, and its bytes open and read back.
	if binary.LittleEndian.Uint64(items[0].Header[0x20:]) != 2048 {
		t.Errorf("item0 header size wrong")
	}
	rc, err := items[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(rc)
	rc.Close()
	if len(data) != 2048 || data[0] != 0xAA {
		t.Errorf("item0 bytes: %d", len(data))
	}

	meta, err := src.Metadata()
	if err != nil {
		t.Fatal(err)
	}
	if len(meta) < 16 || string(meta[:16]) != "SQLite format 3\x00" {
		t.Errorf("metadata is not a sqlite file")
	}
}

func TestAccountPrefix(t *testing.T) {
	p, err := accountPrefix("0D52645A981203C7")
	if err != nil {
		t.Fatal(err)
	}
	if len(p) != 32 {
		t.Fatalf("prefix len %d", len(p))
	}
	// Same input, same prefix (deterministic); 0x-prefixed and spaced accepted.
	p2, _ := accountPrefix("  0x0d52645a981203c7 ")
	if hex.EncodeToString(p) != hex.EncodeToString(p2) {
		t.Errorf("prefix not case/space/0x stable")
	}
	if _, err := accountPrefix("1234"); err == nil {
		t.Error("short account id should fail")
	}
}

// writeExactMpsave writes an exact backup of the save saveDir of title into folder, named as the console names it;
// convertedFrom is the title the save had before, for a backup converted to another region's game.
func writeExactMpsave(t *testing.T, folder, title, saveDir, date, convertedFrom string) string {
	t.Helper()
	path := filepath.Join(folder, title+"_"+saveDir+"_11dcf0c6_"+date+"_x.mpsave")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z := zip.NewWriter(f)
	add := func(name string, data []byte) {
		w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		w.Write(data)
	}
	add("image/sdimg_"+saveDir, bytes.Repeat([]byte{0xAA}, 1024))
	converted := "null"
	if convertedFrom != "" {
		converted = `"` + convertedFrom + `"`
	}
	add("manifest.json", []byte(fmt.Sprintf(`{"format":1,"kind":"encrypted","title_id":%q,"dir_name":%q,"uid":"11dcf0c6","converted_from":%s,
		"files":[{"path":"image/sdimg_%s","size":1024,"mode":420}]}`, title, saveDir, converted, saveDir)))
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// The saves of a game go together, but never a save converted from another game with one that is that game's own:
// they are named alike (the new title id) and only the manifest tells them apart.
func TestTransferKeepsConvertedSavesApart(t *testing.T) {
	folder := t.TempDir()
	conv0 := writeExactMpsave(t, folder, "PPSA03396", "SAVEFILE00", "20261209-101500", "PPSA07642")
	writeExactMpsave(t, folder, "PPSA03396", "SAVEFILE0P", "20261209-101600", "PPSA07642")
	own := writeExactMpsave(t, folder, "PPSA03396", "PROFILE", "20261209-101700", "")
	writeExactMpsave(t, folder, "PPSA03396", "SAVEFILE0A", "20261209-101800", "PPSA11111")
	// a newer backup of the same save that is the game's own must not take the converted one's place either
	writeExactMpsave(t, folder, "PPSA03396", "SAVEFILE00", "20261209-111500", "")
	dirs := func(path string) string {
		src, err := openTransferSource(path, 0x11dcf0c6, 1, "p")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for i := 0; i < len(src.files); i += 2 {
			out = append(out, filepath.Base(src.files[i].zip)[:len("PPSA03396_")+len(src.files[i].entry)-len("image/sdimg_")])
		}
		return fmt.Sprint(out)
	}
	if got := dirs(conv0); got != "[PPSA03396_SAVEFILE00 PPSA03396_SAVEFILE0P]" {
		t.Errorf("a converted save went with %s", got)
	}
	if got := dirs(own); got != "[PPSA03396_PROFILE PPSA03396_SAVEFILE00]" {
		t.Errorf("the game's own save went with %s", got)
	}
	// the converted SAVEFILE00 sent is the converted one, not the newer own backup of that name
	src, _ := openTransferSource(conv0, 0x11dcf0c6, 1, "p")
	if src.files[0].zip != conv0 {
		t.Errorf("sent %s", src.files[0].zip)
	}
}

// exactCopy writes an exact backup of a save of PPSA08329 (or of title) into dir: its image holds `mark`, and its
// manifest says it was brought from another console when source is so.
func exactCopy(t *testing.T, dir, title, save, when, source string, mark byte) string {
	t.Helper()
	path := filepath.Join(dir, title+"_"+save+"_1a2b3c4d_"+when+"_x.mpsave")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z := zip.NewWriter(f)
	w, _ := z.CreateHeader(&zip.FileHeader{Name: "image/sdimg_" + save, Method: zip.Store})
	w.Write(bytes.Repeat([]byte{mark}, 64))
	manifest := fmt.Sprintf(`{"format":1,"kind":"encrypted","title_id":%q,"dir_name":%q,"uid":"1a2b3c4d","source":%q,"files":[{"path":"image/sdimg_%s","size":64}]}`, title, save, source, save)
	w, _ = z.CreateHeader(&zip.FileHeader{Name: "manifest.json", Method: zip.Store})
	w.Write([]byte(manifest))
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// A save brought from another console and the copy made from it since, with changes put in by a console whose clock
// is years behind: sent from another save's row, the game takes the changed one, not the one that came.
func TestTransferSendsTheChangedCopy(t *testing.T) {
	dir := t.TempDir()
	first := exactCopy(t, dir, "PPSA08329", "SAVE0", "20261212-180000", "data-transfer", 1)
	exactCopy(t, dir, "PPSA08329", "SAVE1", "20261212-180001", "data-transfer", 2)
	changed := exactCopy(t, dir, "PPSA08329", "SAVE1", "20120120-100000", "", 3)
	src, err := openTransferSource(first, 0x1a2b3c4d, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	var from []string
	for _, f := range src.files {
		from = append(from, filepath.Base(f.zip)+":"+f.entry)
	}
	want := []string{filepath.Base(first) + ":image/sdimg_SAVE0", filepath.Base(first) + ":image/sdimg_SAVE0", filepath.Base(changed) + ":image/sdimg_SAVE1", filepath.Base(changed) + ":image/sdimg_SAVE1"}
	if fmt.Sprint(from) != fmt.Sprint(want) {
		t.Fatalf("what is sent: %v\nwant %v", from, want)
	}
	// a PS4 game's save has no way to another console yet: said, not sent wrong
	ps4 := exactCopy(t, dir, "CUSA34384", "SAVE0", "20261212-180000", "data-transfer", 4)
	if _, err := openTransferSource(ps4, 0x1a2b3c4d, 1, ""); err == nil {
		t.Error("a PS4 game's save was taken to send")
	}
}
