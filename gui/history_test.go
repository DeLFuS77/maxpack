// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DeLFuS77/maxpack/gui/internal/history"
	"github.com/DeLFuS77/maxpack/gui/settings"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

func historyWork(when int64) history.Work {
	return history.Work{When: when, Section: "convert", Mode: "exfat", Done: 1, Rows: []history.Row{{Name: "Starfall Odyssey", State: "ok"}}, Text: "a queue"}
}

// With no folder for the settings nothing is kept and nothing panics: the lists are empty, the writes and the
// open say why.
func TestAppHistoryNoSettingsFolder(t *testing.T) {
	old := settings.Dir
	settings.Dir = func() (string, error) { return "", os.ErrNotExist }
	t.Cleanup(func() { settings.Dir = old })
	a := &App{ctx: context.Background()}
	if works := a.History(); works == nil || len(works) != 0 {
		t.Errorf("History: %+v", works)
	}
	if _, err := a.AddToHistory(historyWork(1), 0); err == nil {
		t.Error("AddToHistory must fail")
	}
	if _, err := a.KeepHistory(1); err == nil {
		t.Error("KeepHistory must fail")
	}
	if err := a.ClearHistory(); err == nil {
		t.Error("ClearHistory must fail")
	}
	if a.HistoryFile() != "" {
		t.Errorf("HistoryFile: %q", a.HistoryFile())
	}
	if err := a.OpenHistoryFile(); err == nil {
		t.Error("OpenHistoryFile must fail")
	}
}

// Lowering the number kept drops the oldest at once, from both files; clearing removes both; the file to open
// is the text one, and an empty history has none to open.
func TestAppKeepHistoryTrims(t *testing.T) {
	folder := t.TempDir()
	useSettings(t, folder)
	a := &App{ctx: context.Background()}
	if err := a.OpenHistoryFile(); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Errorf("nothing to open: %v", err)
	}
	for when := int64(1); when <= 4; when++ {
		if _, err := a.AddToHistory(historyWork(when), 0); err != nil {
			t.Fatal(err)
		}
	}
	if works := a.History(); len(works) != 4 {
		t.Fatalf("%+v", works)
	}
	if works, err := a.KeepHistory(0); err != nil || len(works) != 4 {
		t.Fatalf("0 keeps all: %v %+v", err, works)
	}
	works, err := a.KeepHistory(2)
	if err != nil || len(works) != 2 || works[0].When != 3 || len(a.History()) != 2 {
		t.Fatalf("%v %+v", err, works)
	}
	if text, _ := os.ReadFile(a.HistoryFile()); strings.Count(string(text), "a queue") != 2 || a.HistoryFile() != filepath.Join(folder, history.TextName) {
		t.Errorf("text file %q: %q", a.HistoryFile(), text)
	}
	if works, err := a.AddToHistory(historyWork(5), 2); err != nil || len(works) != 2 || works[1].When != 5 {
		t.Fatalf("add past keep: %v %+v", err, works)
	}
	if err := a.ClearHistory(); err != nil || len(a.History()) != 0 {
		t.Fatalf("clear: %v", err)
	}
	if _, err := os.Stat(a.HistoryFile()); !os.IsNotExist(err) {
		t.Error("the text file must be gone")
	}
}

// ExportHistory writes the rows where the dialog said, as the format asked (the dialog is the stand-in), proposes
// the name made safe, and writes nothing when the dialog is cancelled.
func TestAppExportHistoryWritesChosenPath(t *testing.T) {
	folder := t.TempDir()
	var chosen string
	var options wailsruntime.SaveDialogOptions
	a := &App{ctx: context.Background(), saveFile: func(_ context.Context, o wailsruntime.SaveDialogOptions) (string, error) {
		options = o
		return chosen, nil
	}}
	texts := ExportTexts{Sheet: "History", File: `MaxPack: history/2026`, Header: []string{"Game", "Saved"}}
	rows := [][]any{{"Starfall Odyssey", int64(1500)}}

	chosen = filepath.Join(folder, "out.xlsx")
	path, err := a.ExportHistory("xlsx", texts, rows)
	if err != nil || path != chosen {
		t.Fatalf("%q, %v", path, err)
	}
	if data, _ := os.ReadFile(chosen); !strings.HasPrefix(string(data), "PK") {
		t.Error("not an xlsx")
	}
	if options.DefaultFilename != "MaxPack  history 2026.xlsx" || len(options.Filters) != 1 || options.Filters[0].Pattern != "*.xlsx" {
		t.Errorf("dialog: %+v", options)
	}

	chosen = filepath.Join(folder, "out") // no extension: the format's is added
	path, err = a.ExportHistory("csv", texts, rows)
	if err != nil || path != chosen+".csv" {
		t.Fatalf("%q, %v", path, err)
	}
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), "Starfall Odyssey,1500") {
		t.Errorf("csv: %q", data)
	}

	chosen = ""
	if path, err := a.ExportHistory("csv", texts, rows); path != "" || err != nil {
		t.Errorf("cancelled: %q, %v", path, err)
	}
	if entries, _ := os.ReadDir(folder); len(entries) != 2 {
		t.Errorf("files: %v", entries)
	}
}

// SaveList writes the lines where the dialog said, one each in UTF-8, as a .txt with the name proposed made safe, and
// nothing when the dialog is cancelled.
func TestAppSaveListWritesLines(t *testing.T) {
	folder := t.TempDir()
	var chosen string
	var options wailsruntime.SaveDialogOptions
	a := &App{ctx: context.Background(), saveFile: func(_ context.Context, o wailsruntime.SaveDialogOptions) (string, error) {
		options = o
		return chosen, nil
	}}
	chosen = filepath.Join(folder, "lacks")
	path, err := a.SaveList("Iron Harbor: files missing", []string{"data/a.bin", "Media/Café ñ.pak"})
	if err != nil || path != chosen+".txt" {
		t.Fatalf("%q, %v", path, err)
	}
	if data, _ := os.ReadFile(path); string(data) != "data/a.bin\nMedia/Café ñ.pak\n" {
		t.Errorf("text: %q", data)
	}
	if options.DefaultFilename != "Iron Harbor  files missing.txt" || len(options.Filters) != 1 || options.Filters[0].Pattern != "*.txt" {
		t.Errorf("dialog: %+v", options)
	}
	chosen = ""
	if path, err := a.SaveList("x", []string{"y"}); path != "" || err != nil {
		t.Errorf("cancelled: %q, %v", path, err)
	}
	if entries, _ := os.ReadDir(folder); len(entries) != 1 {
		t.Errorf("files: %v", entries)
	}
}
