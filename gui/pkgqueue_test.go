// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DeLFuS77/maxpack/gui/core"
)

// write makes a file of n bytes (its content says which one it is).
func write(t *testing.T, path string, n int) {
	t.Helper()
	if err := os.WriteFile(path, []byte(strings.Repeat(filepath.Base(path)[:1], n)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func appWith(infos map[string]core.PackageInfo) *App {
	a := &App{}
	a.pkgInfo = func(paths []string) ([]core.PackageInfo, error) {
		out := []core.PackageInfo{}
		for _, p := range paths {
			info, ok := infos[filepath.Base(p)]
			if !ok {
				info = core.PackageInfo{Error: "not a PS5 package"}
			}
			info.Path = p
			out = append(out, info)
		}
		return out, nil
	}
	return a
}

// The packages land in the folder with their place in front, in the order they are installed in.
func TestPrepareNumbersInOrder(t *testing.T) {
	src, dest := t.TempDir(), t.TempDir()
	for _, n := range []string{"dlc.pkg", "update.pkg", "game.pkg"} {
		write(t, filepath.Join(src, n), 100)
	}
	a := appWith(map[string]core.PackageInfo{
		"game.pkg": {Kind: "game", TitleID: "PPSA00001"}, "update.pkg": {Kind: "update", TitleID: "PPSA00001"},
		"dlc.pkg": {Kind: "dlc", TitleID: "PPSA00001"},
	})
	view := a.PkgQueuePrepare([]string{filepath.Join(src, "dlc.pkg"), filepath.Join(src, "update.pkg"), filepath.Join(src, "game.pkg")}, dest)
	if view.Error != "" || view.Copied != 3 || view.Total != 3 || len(view.Problems) != 0 || view.Cancelled {
		t.Fatalf("%+v", view)
	}
	entries, _ := os.ReadDir(dest)
	got := []string{}
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if strings.Join(got, " ") != "01-game.pkg 02-update.pkg 03-dlc.pkg" {
		t.Fatalf("got %v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dest, "01-game.pkg")); len(b) != 100 || b[0] != 'g' {
		t.Fatal("the copy is not the game")
	}
	// again: what is there with its size is left as it is
	view = a.PkgQueuePrepare([]string{filepath.Join(src, "game.pkg")}, dest)
	if view.Copied != 1 || len(view.Problems) != 0 {
		t.Fatalf("second time: %+v", view)
	}
}

// A package that cannot be read goes in Problems and the others are copied.
func TestPrepareKeepsTheRest(t *testing.T) {
	src, dest := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "game.pkg"), 10)
	write(t, filepath.Join(src, "bad.pkg"), 10)
	a := appWith(map[string]core.PackageInfo{"game.pkg": {Kind: "game", TitleID: "PPSA00001"}})
	view := a.PkgQueuePrepare([]string{filepath.Join(src, "bad.pkg"), filepath.Join(src, "game.pkg")}, dest)
	if view.Copied != 1 || len(view.Problems) != 1 || view.Problems[0].Reason != "unreadable" {
		t.Fatalf("%+v", view)
	}
}

// A package that cannot be copied stops the rest of its game, not the other games.
func TestPrepareStopsAGameNotTheOthers(t *testing.T) {
	src, dest := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "a-game.pkg"), 10)
	write(t, filepath.Join(src, "a-update.pkg"), 10)
	write(t, filepath.Join(src, "b-game.pkg"), 10)
	// the update of the first game is not there to be read when its turn comes
	a := appWith(map[string]core.PackageInfo{
		"a-game.pkg": {Kind: "game", TitleID: "PPSA00001"}, "a-update.pkg": {Kind: "update", TitleID: "PPSA00001"},
		"a-dlc.pkg": {Kind: "dlc", TitleID: "PPSA00001"}, "b-game.pkg": {Kind: "game", TitleID: "PPSA00002"},
	})
	paths := []string{filepath.Join(src, "a-game.pkg"), filepath.Join(src, "a-update.pkg"), filepath.Join(src, "a-dlc.pkg"), filepath.Join(src, "b-game.pkg")}
	view := a.PkgQueuePrepare(paths, dest)
	if view.Total != 4 || view.Copied != 3 || len(view.Problems) != 1 {
		t.Fatalf("%+v", view)
	}
	if p := view.Problems[0]; p.Name != "a-dlc.pkg" || p.Reason != "write_failed" {
		t.Fatalf("%+v", p)
	}
	// and if the game itself fails, its update does not go either
	os.Remove(filepath.Join(src, "a-game.pkg"))
	dest2 := t.TempDir()
	view = a.PkgQueuePrepare(paths, dest2)
	reasons := []string{}
	for _, p := range view.Problems {
		reasons = append(reasons, p.Name+":"+p.Reason)
	}
	if view.Copied != 1 || strings.Join(reasons, " ") != "a-game.pkg:write_failed a-update.pkg:after_failed a-dlc.pkg:after_failed" {
		t.Fatalf("%+v %v", view, reasons)
	}
	// the other game keeps its place in the order, gaps and all
	if _, err := os.Stat(filepath.Join(dest2, "04-b-game.pkg")); err != nil {
		t.Fatal("the other game is not in its place:", err)
	}
}

func TestPrepareNoFolder(t *testing.T) {
	a := appWith(nil)
	if view := a.PkgQueuePrepare([]string{"x.pkg"}, filepath.Join(t.TempDir(), "nope")); view.Error != "no_dest" {
		t.Fatalf("%+v", view)
	}
}

func TestScanSaysThePlan(t *testing.T) {
	a := appWith(map[string]core.PackageInfo{"g.pkg": {Kind: "game", TitleID: "PPSA00001"}, "d.pkg": {Kind: "dlc", TitleID: "PPSA00001"}})
	view := a.PkgQueueScan([]string{"/x/d.pkg", "/x/g.pkg"})
	if view.Error != "" || view.Plan.Games != 1 || view.Plan.DLC != 1 || view.Plan.Steps[0].Name != "g.pkg" {
		t.Fatalf("%+v", view)
	}
}

func TestNumberedWidth(t *testing.T) {
	if numbered(3, 9, "a.pkg") != "03-a.pkg" || numbered(3, 120, "a.pkg") != "003-a.pkg" {
		t.Fatal(numbered(3, 9, "a.pkg"), numbered(3, 120, "a.pkg"))
	}
}
