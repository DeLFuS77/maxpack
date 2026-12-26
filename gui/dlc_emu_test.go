// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// What Add DLC… takes: DLC packages and dumped DLC folders, as Convert takes them, and a dlc_emu setup the
// user brings: dlc_emu.ini and .sprx files, or a folder of them (at its top or in its fakelib/).
func TestExpandDLC(t *testing.T) {
	root := t.TempDir()
	put := func(rel string) string {
		path := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	pkg := put("dlc.pkg")
	ini := put("loose/dlc_emu.ini")
	sprx := put("loose/libSceAppContent.SPRX")
	put("loose/readme.txt")
	put("setup/fakelib/libSceGameUpdate.sprx")
	put("setup/README.md")
	put("top/DLC_EMU.INI")
	dump := filepath.Join(root, "dlcdump")
	put("dlcdump/sce_sys/param.json")
	put("dlcdump/libSceAppContent.sprx") // a DLC as it was dumped, whatever it holds
	put("nothing/readme.txt")
	got := (&App{}).Expand([]string{pkg, ini, sprx, filepath.Join(root, "loose", "readme.txt"),
		filepath.Join(root, "setup"), filepath.Join(root, "top"), dump, filepath.Join(root, "nothing")}, "dlc")
	want := []string{pkg, ini, sprx, filepath.Join(root, "setup"), filepath.Join(root, "top"), dump}
	if !slices.Equal(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
	// Convert itself takes none of the dlc_emu files
	if got := (&App{}).Expand([]string{ini, sprx, filepath.Join(root, "setup")}, "convert"); len(got) != 0 {
		t.Errorf("convert: %v", got)
	}
}
