// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/DeLFuS77/maxpack/gui/internal/fakecore"
)

// the content IDs of the games and DLC of these tests (36 characters, as dlc_emu takes them)
const (
	reviewGameID = "UP0001-PPSA20001_00-SALTFENGAME00000"
	reviewDlcA   = "UP0001-PPSA20001_00-SALTFENEXTRA0001"
	reviewDlcB   = "UP0001-PPSA20001_00-SALTFENEXTRA0002"
)

func reviewP5z() Item {
	return Item{Path: "E:/Salt Fen [PPSA20001].p5z", TitleID: "PPSA20001", Name: "Salt Fen", Version: "01.002.000", Kind: "p5z",
		ContentID: reviewGameID, DLC: []DLC{{ContentID: reviewDlcA, Data: true}}}
}

func codes(findings []Finding) []string {
	list := []string{}
	for _, f := range findings {
		list = append(list, f.Code)
	}
	return list
}

// A .p5z with all it can have, and nothing next to it, has nothing to look at but the DLC it carries.
func TestReviewNothingToLookAt(t *testing.T) {
	got := Review(reviewP5z(), nil)
	want := []Finding{{Code: "carries_dlc", Count: 1}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	plain := Item{Path: "E:/Glass Orbit [PPSA20002].p5z", TitleID: "PPSA20002", Version: "01.000.000", Kind: "p5z"}
	if got := Review(plain, nil); len(got) != 0 {
		t.Errorf("a .p5z with no DLC and nothing next to it: %+v", got)
	}
}

// The newest dump, image or package of its game next to it, by version; an older one, the same version, another game,
// a .p5z (that is already made) and versions that cannot be compared say nothing.
func TestReviewNewerVersion(t *testing.T) {
	others := []Item{
		{Path: "E:/old", TitleID: "PPSA20001", Version: "01.001.000", Kind: "folder"},
		{Path: "E:/same", TitleID: "PPSA20001", Version: "01.002.000", Kind: "folder"},
		{Path: "E:/v4.exfat", TitleID: "PPSA20001", Version: "01.004.000", Kind: "exfat"},
		{Path: "E:/v3", TitleID: "PPSA20001", Version: "01.003.000", Kind: "folder"},
		{Path: "E:/other", TitleID: "PPSA29999", Version: "09.000.000", Kind: "folder"},
		{Path: "E:/v9.p5z", TitleID: "PPSA20001", Version: "01.009.000", Kind: "p5z"},
		{Path: "E:/odd", TitleID: "PPSA20001", Version: "1.10", Kind: "folder"},
	}
	got := Review(reviewP5z(), others)
	if len(got) == 0 || got[0].Code != "newer_version" || !reflect.DeepEqual(got[0].Paths, []string{"E:/v4.exfat"}) || got[0].Version != "01.004.000" {
		t.Errorf("got %+v", got)
	}
	// the game itself, listed among its neighbours, is not a newer version of itself
	self := reviewP5z()
	self.Version = "01.005.000"
	if got := Review(reviewP5z(), []Item{self}); reflect.DeepEqual(codes(got)[:1], []string{"newer_version"}) {
		t.Errorf("itself: %+v", got)
	}
}

// The DLC of its title next to it that it does not carry, once each by content ID; one it carries, a packed one
// (the engine does not take it), one of another game and one with a content ID dlc_emu does not take are left out.
func TestReviewMissingDLC(t *testing.T) {
	others := []Item{
		{Path: "E:/a.pkg", ContentID: reviewDlcA, Content: "dlc"},
		{Path: "E:/b.pkg", ContentID: reviewDlcB, Content: "dlc"},
		{Path: "E:/b again", ContentID: reviewDlcB, Content: "dlc", Kind: "folder"},
		{Path: "E:/packed", ContentID: "UP0001-PPSA20001_00-SALTFENEXTRA0003", Content: "dlc", Packed: true, Packs: "zstd"},
		{Path: "E:/theirs.pkg", ContentID: "UP0001-PPSA29999_00-OTHERGAMEEXTRA01", Content: "dlc"},
		{Path: "E:/bad.pkg", TitleID: "PPSA20001", ContentID: "PPSA20001-SHORT", Content: "dlc"},
	}
	got := Review(reviewP5z(), others)
	want := []Finding{{Code: "missing_dlc", Paths: []string{"E:/b.pkg"}, Count: 1}, {Code: "carries_dlc", Count: 1}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	// a dump carries none: every DLC of its title next to it is missing
	dump := Item{Path: "E:/Salt Fen", TitleID: "PPSA20001", Version: "01.002.000", Kind: "folder", ContentID: reviewGameID}
	got = Review(dump, others)
	want = []Finding{{Code: "missing_dlc", Paths: []string{"E:/a.pkg", "E:/b.pkg"}, Count: 2}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("a dump: got %+v, want %+v", got, want)
	}
}

// Missing files only when its list can tell; a DLC is never reviewed; the order is newer, DLC, files, what it carries.
func TestReviewMissingFilesAndOrder(t *testing.T) {
	game := reviewP5z()
	game.Completeness = &Completeness{Checkable: true, Listed: 3120, Present: 3117, Missing: 3}
	others := []Item{
		{Path: "E:/b.pkg", ContentID: reviewDlcB, Content: "dlc"},
		{Path: "E:/v4", TitleID: "PPSA20001", Version: "01.004.000", Kind: "folder"},
	}
	got := codes(Review(game, others))
	if want := []string{"newer_version", "missing_dlc", "missing_files", "carries_dlc"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	files := Review(game, nil)[0]
	if files.Code != "missing_files" || files.Missing != 3 || files.Listed != 3120 {
		t.Errorf("the missing files: %+v", files)
	}
	game.Completeness.Checkable = false
	if got := codes(Review(game, nil)); reflect.DeepEqual(got[:1], []string{"missing_files"}) {
		t.Errorf("a list that cannot tell: %v", got)
	}
	dlc := Item{Path: "E:/b.pkg", ContentID: reviewDlcB, Content: "dlc"}
	if got := Review(dlc, others); len(got) != 0 {
		t.Errorf("a DLC: %+v", got)
	}
}

// The .p5z a newer dump updates: the newest older .p5z of its game, by version. None for a .p5z, a DLC, the same or an
// older version, or versions that cannot be compared.
func TestUpdateTarget(t *testing.T) {
	dump := Item{Path: "D:/Salt Fen v4", TitleID: "PPSA20001", Version: "01.004.000", Kind: "folder"}
	others := []Item{
		{Path: "E:/v1.p5z", TitleID: "PPSA20001", Version: "01.001.000", Kind: "p5z"},
		{Path: "E:/v2.p5z", TitleID: "PPSA20001", Version: "01.002.000", Kind: "p5z"},
		{Path: "E:/v5.p5z", TitleID: "PPSA20001", Version: "01.005.000", Kind: "p5z"},
		{Path: "E:/v3.exfat", TitleID: "PPSA20001", Version: "01.003.000", Kind: "exfat"},
		{Path: "E:/other.p5z", TitleID: "PPSA29999", Version: "01.000.000", Kind: "p5z"},
	}
	got, ok := UpdateTarget(dump, others)
	if !ok || got.Path != "E:/v2.p5z" {
		t.Errorf("got %+v %v", got, ok)
	}
	for _, it := range []Item{
		{Path: "D:/x.p5z", TitleID: "PPSA20001", Version: "01.004.000", Kind: "p5z"},
		{Path: "D:/dlc", ContentID: reviewDlcB, Content: "dlc", Version: "01.004.000"},
		{Path: "D:/v1", TitleID: "PPSA20001", Version: "01.001.000", Kind: "folder"},
		{Path: "D:/odd", TitleID: "PPSA20001", Version: "4", Kind: "folder"},
	} {
		if got, ok := UpdateTarget(it, others); ok {
			t.Errorf("%s updates %s", it.Path, got.Path)
		}
	}
}

// A game of Convert told to update a .p5z (UpdateOf) is planned as that .p5z's update in its place, as Details plans
// it: mode update, the .p5z its output, the game what is given; nothing is in its way. Without UpdateOf, the same game
// is compressed as before; a .p5z or a DLC told to update is not.
func TestPlanToUpdateOf(t *testing.T) {
	s := newSources(t)
	o := Options{Mode: ModePerRow, Dest: t.TempDir(), Level: 19, Threads: 4, Originals: OriginalsTrash, Repair: 5}
	game := withTo(s.dump, ToP5z)
	game.UpdateOf = s.p5z.Path
	p := PlanTo([]Item{game}, o, newFS())[0]
	want := PlanGrow([]Item{{Path: s.p5z.Path, Kind: "p5z", Grow: []string{s.dump.Path}}}, OptionsFor(o, ModeUpdate), newFS())[0]
	if p.Mode != ModeUpdate || p.Out != s.p5z.Path || p.Block != "" || len(p.Replace) != 0 || !reflect.DeepEqual(p.Args, want.Args) {
		t.Errorf("the update: %+v, want args %v", p, want.Args)
	}
	if p.Item.Path != s.dump.Path || p.Item.Name != "Copper Vale" {
		t.Errorf("the plan's game is the one given: %+v", p.Item)
	}
	plain := withTo(s.dump, ToP5z)
	if p := PlanTo([]Item{plain}, o, newFS())[0]; p.Mode != ModeP5z {
		t.Errorf("without UpdateOf: %+v", p)
	}
	for name, it := range map[string]Item{"p5z": s.p5z, "dlc": s.dlc} {
		it = withTo(it, ToP5z)
		it.UpdateOf = s.p5z.Path
		if p := PlanTo([]Item{it}, o, newFS())[0]; p.Mode == ModeUpdate {
			t.Errorf("a %s updates: %+v", name, p)
		}
	}
}

// A game of Convert told to update a .p5z runs as that update in a Convert queue: the engine is given the .p5z and the
// game, the .p5z grows in its place and is verified, the game stays (its original is not deleted, whatever the queue
// says of originals) and nothing else is written in the destination. When most of the game changed, it fails and the
// .p5z stays as it was.
func TestConvertUpdateOfRuns(t *testing.T) {
	t.Setenv(fakecore.Env, "grows")
	dir := t.TempDir()
	target := existing(t, dir, 1)[0]
	dump := item("Game", target.TitleID, 8)
	dump.Path = filepath.Join(t.TempDir(), "Game v2")
	os.MkdirAll(filepath.Join(dump.Path, "sce_sys"), 0o755)
	os.WriteFile(filepath.Join(dump.Path, "eboot.bin"), []byte("the game"), 0o644)
	dump.To, dump.UpdateOf = ToP5z, target.Path
	o := Options{Mode: ModePerRow, Dest: dir, Level: 19, Originals: OriginalsTrash, Repair: 5}
	plans := PlanTo([]Item{dump}, o, newFS())
	rec := newRecorder()
	sum := (&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), plans, o)
	if state, detail := rec.last(0); state != StateOK || detail != "grown" || strings.Join(rec.states[0], ",") != "waiting,growing,verifying,ok" {
		t.Errorf("the update: %v %q", rec.states[0], detail)
	}
	if sum.Done != 1 || sum.Trashed != 0 || sum.Deleted != 0 {
		t.Errorf("%+v", sum)
	}
	if data, _ := os.ReadFile(target.Path); !strings.HasSuffix(string(data), "+grown") {
		t.Error("the .p5z did not grow in its place")
	}
	if _, err := os.Stat(filepath.Join(dump.Path, "eboot.bin")); err != nil {
		t.Errorf("the game is gone: %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("written in the destination: %v", entries)
	}
	t.Setenv(fakecore.Env, "mostly")
	before, _ := os.ReadFile(target.Path)
	rec = newRecorder()
	(&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), PlanTo([]Item{dump}, o, newFS()), o)
	if state, detail := rec.last(0); state != StateError || detail != "mostly_changed" {
		t.Errorf("mostly changed: %s %q", state, detail)
	}
	if after, _ := os.ReadFile(target.Path); string(after) != string(before) {
		t.Error("the .p5z changed")
	}
}

// A newer dump that lacks files of its list is never offered as the update (one click would put an incomplete game
// into a good .p5z: the watched folder does not take one either); a "DLC" with the game's own content ID is that game,
// not a DLC of it.
func TestReviewLeavesOutIncompleteAndSelf(t *testing.T) {
	others := []Item{
		{Path: "E:/v5", TitleID: "PPSA20001", Version: "01.005.000", Kind: "folder", Completeness: &Completeness{Checkable: true, Listed: 10, Present: 9, Missing: 1}},
		{Path: "E:/v4", TitleID: "PPSA20001", Version: "01.004.000", Kind: "folder", Completeness: &Completeness{Checkable: true, Listed: 10, Present: 10}},
		{Path: "E:/self.pkg", ContentID: reviewGameID, Content: "dlc"},
	}
	got := Review(reviewP5z(), others)
	want := []Finding{{Code: "newer_version", Paths: []string{"E:/v4"}, Version: "01.004.000"}, {Code: "carries_dlc", Count: 1}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
