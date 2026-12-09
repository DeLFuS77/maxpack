// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"archive/zip"
	"bytes"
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
