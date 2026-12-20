// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func historyAt(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data", "saves-history.json")
	was := savesHistoryPath
	savesHistoryPath = func() string { return path }
	t.Cleanup(func() { savesHistoryPath = was })
	return path
}

// TestSavesHistory: what was done with the saves is kept on this PC, the newest first, and read back as it was
// written; what is no record of the section (another action, a result nobody gives, a title id that is none) is not
// kept, and long texts are cut.
func TestSavesHistory(t *testing.T) {
	path := historyAt(t)
	a := &App{}
	if got := a.SavesHistory(); len(got) != 0 {
		t.Fatalf("a history before anything was done = %+v", got)
	}
	long := make([]byte, 5000)
	for i := range long {
		long[i] = 'x'
	}
	err := a.SavesHistoryAdd([]SavesHistoryEntry{
		{At: 100, Action: "backup", TitleID: "PPSA00001", Name: "A Game", Result: "ok"},
		{At: 100, Action: "backup", TitleID: "CUSA00002", Name: "", Result: "fail", Detail: "the game is running"},
		{At: 100, Action: "format-disk", TitleID: "PPSA00001", Result: "ok"},
		{At: 100, Action: "restore", TitleID: "../../x", Result: "ok"},
		{At: 100, Action: "restore", TitleID: "PPSA00003", Result: "maybe"},
		{At: 0, Action: "download", TitleID: "PPSA00004", Name: string(long), Result: "skip", Detail: string(long)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SavesHistoryAdd([]SavesHistoryEntry{{At: 200, Action: "region", TitleID: "PPSA00001", Name: "A Game", Result: "ok"}}); err != nil {
		t.Fatal(err)
	}
	got := a.SavesHistory()
	if len(got) != 4 {
		t.Fatalf("history = %+v", got)
	}
	// the last of an action is its newest
	if got[0].At != 200 || got[0].Action != "region" || got[3].TitleID != "PPSA00001" || got[3].Name != "A Game" || got[2].Detail != "the game is running" {
		t.Fatalf("history = %+v", got)
	}
	if long := got[1]; long.At == 0 || len(long.Name) != 200 || len(long.Detail) != 300 {
		t.Fatalf("a long record = at %d, name %d, detail %d", long.At, len(long.Name), len(long.Detail))
	}
	// another MaxPack reads the same
	if again := (&App{}).SavesHistory(); len(again) != 4 || again[0].At != 200 {
		t.Fatalf("read again = %+v", again)
	}
	// a file that is no history is no history, and the next record starts one
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := a.SavesHistory(); len(got) != 0 {
		t.Fatalf("a broken file = %+v", got)
	}
	if err := a.SavesHistoryAdd([]SavesHistoryEntry{{At: 300, Action: "console", TitleID: "PPSA00001", Result: "ok"}}); err != nil {
		t.Fatal(err)
	}
	if got := a.SavesHistory(); len(got) != 1 || got[0].At != 300 {
		t.Fatalf("after a broken file = %+v", got)
	}
	if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 1 {
		t.Fatalf("the folder has %d files, want only the history", len(left))
	}
}

// TestSavesHistoryMost: the history keeps its newest records, up to the most it holds.
func TestSavesHistoryMost(t *testing.T) {
	historyAt(t)
	a := &App{}
	var many []SavesHistoryEntry
	for i := 1; i <= savesHistoryMost+50; i++ {
		many = append(many, SavesHistoryEntry{At: int64(i), Action: "backup", TitleID: fmt.Sprintf("PPSA%05d", i%90000), Result: "ok"})
	}
	if err := a.SavesHistoryAdd(many); err != nil {
		t.Fatal(err)
	}
	got := a.SavesHistory()
	if len(got) != savesHistoryMost || got[0].At != int64(savesHistoryMost+50) || got[len(got)-1].At != 51 {
		t.Fatalf("%d records, from %d to %d", len(got), got[0].At, got[len(got)-1].At)
	}
}
