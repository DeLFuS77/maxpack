// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/DeLFuS77/maxpack/gui/internal/fakecore"
	"github.com/DeLFuS77/maxpack/gui/jobs"
)

// reviewInfos are what the fake engine says of the files and folders of reviewFolder, by name.
const reviewInfos = `{
  "Salt Fen [PPSA20001].p5z": {"kind": "p5z", "name": "Salt Fen", "title_id": "PPSA20001", "version": "01.002.000",
    "content_id": "UP0001-PPSA20001_00-SALTFENGAME00000", "dlc": [{"content_id": "UP0001-PPSA20001_00-SALTFENEXTRA0001", "data": true}]},
  "Salt Fen v4": {"kind": "folder", "name": "Salt Fen", "title_id": "PPSA20001", "version": "01.004.000", "content_id": "UP0001-PPSA20001_00-SALTFENGAME00000"},
  "extra2.pkg": {"kind": "fpkg", "name": "Salt Fen Extra 2", "content": "dlc", "content_id": "UP0001-PPSA20001_00-SALTFENEXTRA0002"},
  "extra1.pkg": {"kind": "fpkg", "name": "Salt Fen Extra 1", "content": "dlc", "content_id": "UP0001-PPSA20001_00-SALTFENEXTRA0001"},
  "Glass Orbit [PPSA20002].p5z": {"kind": "p5z", "name": "Glass Orbit", "title_id": "PPSA20002", "version": "01.000.000"},
  "x.pkg": {"kind": "fpkg", "name": "Salt Fen Extra 9", "content": "dlc", "content_id": "UP0001-PPSA20001_00-SALTFENEXTRA0009"}
}`

// reviewFolder makes a folder with a .p5z of a game, a newer dump of it, two of its DLC (one it carries), another
// game, a text file and a subfolder with a third DLC; the engine is the fake one in "info" mode, which keeps its calls.
func reviewFolder(t *testing.T) (*App, string, func() []string) {
	t.Helper()
	folder := t.TempDir()
	for _, name := range []string{"Salt Fen [PPSA20001].p5z", "extra2.pkg", "extra1.pkg", "Glass Orbit [PPSA20002].p5z", "notes.txt", "sub/x.pkg"} {
		path := filepath.Join(folder, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, []byte("x"), 0o644)
	}
	dump := filepath.Join(folder, "Salt Fen v4", "sce_sys")
	os.MkdirAll(dump, 0o755)
	os.WriteFile(filepath.Join(dump, "param.json"), []byte("{}"), 0o644)
	work := t.TempDir()
	infos, calls := filepath.Join(work, "info.json"), filepath.Join(work, "calls.txt")
	os.WriteFile(infos, []byte(reviewInfos), 0o644)
	t.Setenv(fakecore.Env, "info")
	t.Setenv(fakecore.InfoEnv, infos)
	t.Setenv(fakecore.CallsEnv, calls)
	read := func() []string {
		data, _ := os.ReadFile(calls)
		var lines []string
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			if line != "" {
				lines = append(lines, line)
			}
		}
		return lines
	}
	return &App{core: os.Args[0]}, folder, read
}

// Review reads what is next to a game, read-only and on the first level of its folder only, and says what the
// reviewer finds: here a newer dump and the DLC it does not carry. What it read is kept while it stays the same.
func TestReviewNeighbours(t *testing.T) {
	a, folder, calls := reviewFolder(t)
	game := jobs.Item{Path: filepath.Join(folder, "Salt Fen [PPSA20001].p5z"), Kind: "p5z", Name: "Salt Fen", TitleID: "PPSA20001",
		Version: "01.002.000", DLC: []jobs.DLC{{ContentID: "UP0001-PPSA20001_00-SALTFENEXTRA0001", Data: true}}}
	got := a.Review(game)
	want := []jobs.Finding{
		{Code: "newer_version", Paths: []string{filepath.Join(folder, "Salt Fen v4")}, Version: "01.004.000"},
		{Code: "missing_dlc", Paths: []string{filepath.Join(folder, "extra2.pkg")}, Count: 1},
		{Code: "carries_dlc", Count: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	lines := calls()
	for _, line := range lines {
		if !strings.Contains(line, "--read-only") {
			t.Errorf("read not read-only: %q", line)
		}
		for _, never := range []string{"notes.txt", "x.pkg", "Salt Fen [PPSA20001].p5z"} {
			if strings.Contains(line, never) {
				t.Errorf("read %s: %q", never, line)
			}
		}
	}
	if len(lines) != 4 {
		t.Errorf("%d reads: %v", len(lines), lines)
	}
	a.Review(game)
	if again := calls(); len(again) != len(lines) {
		t.Errorf("read again: %v", again[len(lines):])
	}
	// a game whose folder cannot be read says what it says of itself only
	alone := game
	alone.Path = filepath.Join(folder, "gone", "Salt Fen.p5z")
	if got := a.Review(alone); !reflect.DeepEqual(got, []jobs.Finding{{Code: "carries_dlc", Count: 1}}) {
		t.Errorf("alone: %+v", got)
	}
}

// UpdateTargets says, of the games of a Convert queue going to a .p5z, the ones whose game has an older .p5z in the
// folder each goes to (the destination, else its own folder), and which.
func TestUpdateTargets(t *testing.T) {
	a, folder, _ := reviewFolder(t)
	newer := jobs.Item{Path: filepath.Join(t.TempDir(), "Salt Fen v5"), Kind: "folder", Name: "Salt Fen", TitleID: "PPSA20001", Version: "01.005.000", To: jobs.ToP5z}
	same := jobs.Item{Path: filepath.Join(t.TempDir(), "Glass Orbit"), Kind: "folder", Name: "Glass Orbit", TitleID: "PPSA20002", Version: "01.000.000", To: jobs.ToP5z}
	exfat := newer
	exfat.To = jobs.ToExfat
	got := a.UpdateTargets([]jobs.Item{same, newer, exfat}, folder)
	want := []UpdateOffer{{Index: 1, Path: filepath.Join(folder, "Salt Fen [PPSA20001].p5z"), Version: "01.002.000"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	// without a destination, each looks in its own folder: the newer dump is in the folder of the .p5z
	inPlace := newer
	inPlace.Path = filepath.Join(folder, "Salt Fen v5")
	if got := a.UpdateTargets([]jobs.Item{inPlace}, ""); len(got) != 1 || got[0].Index != 0 {
		t.Errorf("in its own folder: %+v", got)
	}
}

// UpdateTargets reads only the .p5z where a game goes, and the ones named with its title ID first: an older .p5z of it
// in a folder of many is offered even past the most the reviewer reads.
func TestUpdateTargetsReadsP5zFirstByTitle(t *testing.T) {
	a, folder, calls := reviewFolder(t)
	for n := 0; n < maxNeighbours+6; n++ {
		os.WriteFile(filepath.Join(folder, fmt.Sprintf("aaa %03d.p5z", n)), []byte("x"), 0o644)
	}
	newer := jobs.Item{Path: filepath.Join(t.TempDir(), "Salt Fen v5"), Kind: "folder", Name: "Salt Fen", TitleID: "PPSA20001", Version: "01.005.000", To: jobs.ToP5z}
	got := a.UpdateTargets([]jobs.Item{newer}, folder)
	if len(got) != 1 || got[0].Path != filepath.Join(folder, "Salt Fen [PPSA20001].p5z") {
		t.Errorf("got %+v", got)
	}
	lines := calls()
	// the .p5z are read a few at a time, so the order of the calls is not fixed; but only the most the reviewer reads
	// are read, and the one named with its title ID, which sorts after all the others by name, is among them
	if len(lines) > maxNeighbours {
		t.Errorf("read %d, more than %d", len(lines), maxNeighbours)
	}
	if !strings.Contains(strings.Join(lines, "\n"), "PPSA20001") {
		t.Errorf("the one named with its title ID was not read: %v", lines)
	}
	for _, line := range lines {
		if !strings.HasSuffix(line, ".p5z") {
			t.Errorf("read what is not a .p5z: %q", line)
		}
	}
}
