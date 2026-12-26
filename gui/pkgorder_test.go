// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/DeLFuS77/maxpack/gui/core"
)

func pkg(path, kind, title string) core.PackageInfo {
	return core.PackageInfo{Path: path, Kind: kind, TitleID: title}
}

func names(plan PkgPlan) []string {
	out := []string{}
	for _, s := range plan.Steps {
		out = append(out, s.Name)
	}
	return out
}

// The game goes first, then its updates, then its DLC, whatever the order they were given in.
func TestOrderGameUpdateDLC(t *testing.T) {
	plan := OrderPackages([]core.PackageInfo{
		pkg("C:/p/dlc2.pkg", "dlc", "PPSA01234"),
		pkg("C:/p/update.pkg", "update", "PPSA01234"),
		pkg("C:/p/dlc1.pkg", "dlc", "PPSA01234"),
		pkg("C:/p/game.pkg", "game", "PPSA01234"),
	})
	want := []string{"game.pkg", "update.pkg", "dlc1.pkg", "dlc2.pkg"}
	if got := names(plan); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if plan.Games != 1 || plan.Updates != 1 || plan.DLC != 2 || len(plan.Problems) != 0 {
		t.Fatalf("counts: %+v", plan)
	}
}

// Each game brings its own updates and DLC with it; the games keep the order they were given in.
func TestOrderTwoGames(t *testing.T) {
	plan := OrderPackages([]core.PackageInfo{
		pkg("b-dlc.pkg", "dlc", "PPSA00002"),
		pkg("a-game.pkg", "game", "PPSA00001"),
		pkg("b-game.pkg", "game", "PPSA00002"),
		pkg("a-update.pkg", "update", "PPSA00001"),
	})
	want := []string{"a-game.pkg", "a-update.pkg", "b-game.pkg", "b-dlc.pkg"}
	if got := names(plan); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// The updates of a game go oldest first: by the version in the name, else by the name with its numbers as numbers.
func TestOrderUpdatesByVersion(t *testing.T) {
	plan := OrderPackages([]core.PackageInfo{
		pkg("EP-PPSA01234_00-X-A0110-V0100.pkg", "update", "PPSA01234"),
		pkg("game.pkg", "game", "PPSA01234"),
		pkg("EP-PPSA01234_00-X-A0102-V0100.pkg", "update", "PPSA01234"),
		pkg("EP-PPSA01234_00-X-A0105-V0100.pkg", "update", "PPSA01234"),
	})
	want := []string{"game.pkg", "EP-PPSA01234_00-X-A0102-V0100.pkg", "EP-PPSA01234_00-X-A0105-V0100.pkg", "EP-PPSA01234_00-X-A0110-V0100.pkg"}
	if got := names(plan); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	plan = OrderPackages([]core.PackageInfo{
		pkg("patch10.pkg", "update", "PPSA01234"),
		pkg("patch2.pkg", "update", "PPSA01234"),
	})
	if got := names(plan); !reflect.DeepEqual(got, []string{"patch2.pkg", "patch10.pkg"}) {
		t.Fatalf("got %v", got)
	}
}

// An update or a DLC whose game is not in the queue still goes (the game may be on the console), after the games,
// with a note; a package with no title the engine could read takes it from its name.
func TestOrderWithoutItsGame(t *testing.T) {
	plan := OrderPackages([]core.PackageInfo{
		pkg("dlc.pkg", "dlc", "PPSA00009"),
		pkg("u.pkg", "update", ""),
		pkg("game.pkg", "game", "PPSA00001"),
		pkg("EP9000-PPSA00009_00-X-A0101-V0100.pkg", "update", ""),
	})
	want := []string{"game.pkg", "EP9000-PPSA00009_00-X-A0101-V0100.pkg", "u.pkg", "dlc.pkg"}
	if got := names(plan); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if plan.Steps[1].Note != "no_game" || plan.Steps[2].Note != "no_title" || plan.Steps[3].Note != "no_game" {
		t.Fatalf("notes: %+v", plan.Steps)
	}
	if plan.Steps[0].Note != "" {
		t.Fatal("a game with nothing wrong has a note")
	}
}

// What cannot go is left out with its reason, and the rest goes: a package the engine could not read, a second game of
// a title, and the same file given twice.
func TestOrderLeavesOutWhatCannotGo(t *testing.T) {
	plan := OrderPackages([]core.PackageInfo{
		pkg("game.pkg", "game", "PPSA00001"),
		{Path: "retail.pkg", Error: "a retail package"},
		pkg("game-again.pkg", "game", "PPSA00001"),
		pkg("C:/p/up.pkg", "update", "PPSA00001"),
		pkg("C:/P/UP.pkg", "update", "PPSA00001"),
	})
	if got := names(plan); !reflect.DeepEqual(got, []string{"game.pkg", "up.pkg"}) {
		t.Fatalf("got %v", got)
	}
	reasons := []string{}
	for _, p := range plan.Problems {
		reasons = append(reasons, p.Name+":"+p.Reason)
	}
	want := "retail.pkg:unreadable game-again.pkg:duplicate_game UP.pkg:same_file"
	if strings.Join(reasons, " ") != want {
		t.Fatalf("got %v, want %s", reasons, want)
	}
	if plan.Problems[0].Detail != "a retail package" {
		t.Fatalf("detail %q", plan.Problems[0].Detail)
	}
}

func TestOrderNothing(t *testing.T) {
	plan := OrderPackages(nil)
	if plan.Steps == nil || plan.Problems == nil || plan.Games+plan.Updates+plan.DLC != 0 {
		t.Fatalf("%+v", plan)
	}
}
