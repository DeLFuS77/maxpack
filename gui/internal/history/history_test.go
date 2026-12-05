// SPDX-License-Identifier: GPL-3.0-or-later

package history

import (
	"os"
	"path/filepath"
	"testing"
)

func work(when int64, text string) Work {
	return Work{When: when, Section: "convert", Mode: "exfat", Done: 1, Rows: []Row{{Name: "Starfall Odyssey", State: "ok"}}, Text: text}
}

// A missing file, one that is not JSON and one that holds null all read as no works, never nil.
func TestHistoryReadMissingOrSpoilt(t *testing.T) {
	folder := t.TempDir()
	if works := Read(folder); works == nil || len(works) != 0 {
		t.Fatalf("a missing history reads as empty: %+v", works)
	}
	for _, content := range []string{"{not json", "null"} {
		if err := os.WriteFile(filepath.Join(folder, ListName), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if works := Read(folder); works == nil || len(works) != 0 {
			t.Fatalf("%q must read as empty: %+v", content, works)
		}
	}
	// the next work replaces the spoilt file
	if works, err := Add(folder, work(1, "work"), 0); err != nil || len(works) != 1 || len(Read(folder)) != 1 {
		t.Fatalf("a work must start a spoilt history again: %v %+v", err, works)
	}
}

// Add keeps the order, and past keep the oldest go from the list and from the text file.
func TestHistoryAddTrims(t *testing.T) {
	folder := t.TempDir()
	for when := int64(1); when <= 5; when++ {
		if _, err := Add(folder, work(when, "work"), 3); err != nil {
			t.Fatal(err)
		}
	}
	works := Read(folder)
	if len(works) != 3 || works[0].When != 3 || works[2].When != 5 {
		t.Fatalf("only the 3 newest must be kept, oldest first: %+v", works)
	}
	if kept := Trim(works, 0); len(kept) != 3 {
		t.Errorf("0 keeps them all: %d", len(kept))
	}
	if kept := Trim(works, 1); len(kept) != 1 || kept[0].When != 5 {
		t.Errorf("the newest must be kept: %+v", kept)
	}
	text, _ := os.ReadFile(filepath.Join(folder, TextName))
	if string(text) != "work\n\nwork\n\nwork\n" {
		t.Errorf("the text file must hold as many works: %q", text)
	}
}

// Both files are written: the list reads back with its rows, the text has the works oldest first with a
// blank line between, and no temporary file is left.
func TestHistoryWriteBothFiles(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "settings")
	if _, err := Add(folder, work(1, "first work\n"), 0); err != nil {
		t.Fatal(err)
	}
	works, err := Add(folder, work(2, "second work"), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(works) != 2 || works[0].When != 1 || works[1].When != 2 {
		t.Fatalf("oldest first: %+v", works)
	}
	if read := Read(folder); len(read) != 2 || read[1].Rows[0].Name != "Starfall Odyssey" || read[1].Section != "convert" {
		t.Fatalf("the list must read back: %+v", read)
	}
	text, err := os.ReadFile(filepath.Join(folder, TextName))
	if err != nil {
		t.Fatal(err)
	}
	if string(text) != "first work\n\nsecond work\n" {
		t.Fatalf("the text file: %q", text)
	}
	entries, _ := os.ReadDir(folder)
	if len(entries) != 2 {
		t.Fatalf("only the two files must be there: %v", entries)
	}
}

// Writing no works, and Clear, remove both files; clearing twice is no error.
func TestHistoryWriteNoneClears(t *testing.T) {
	folder := t.TempDir()
	works, _ := Add(folder, work(1, "work"), 0)
	if err := Write(folder, nil); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{ListName, TextName} {
		if _, err := os.Stat(filepath.Join(folder, name)); !os.IsNotExist(err) {
			t.Fatalf("%s must be gone", name)
		}
	}
	if err := Clear(folder); err != nil {
		t.Fatalf("clearing what is not there is no error: %v", err)
	}
	if err := Write(folder, works); err != nil || len(Read(folder)) != 1 {
		t.Fatalf("writing works back must restore them: %v", err)
	}
}
