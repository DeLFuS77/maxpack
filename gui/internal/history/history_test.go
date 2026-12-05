// SPDX-License-Identifier: GPL-3.0-or-later

package history

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func work(when int64, text string) Work {
	return Work{When: when, Section: "convert", Mode: "per_row", Done: 1, Rows: []Row{{Name: "Starfall Odyssey", State: "ok", To: "exfat"}}, Text: text}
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
	// the next work starts it again, and the spoilt file is set aside, in place of one set aside before
	if err := os.WriteFile(filepath.Join(folder, ListName+".bad"), []byte("older"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, ListName), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if works, err := Add(folder, work(1, "work"), 0); err != nil || len(works) != 1 || len(Read(folder)) != 1 {
		t.Fatalf("a work must start a spoilt history again: %v %+v", err, works)
	}
	if bad, err := os.ReadFile(filepath.Join(folder, ListName+".bad")); err != nil || string(bad) != "{not json" {
		t.Fatalf("the spoilt file must be set aside: %v %q", err, bad)
	}
}

// A history that cannot be read is never written over: Add and Keep fail and leave both files as they were.
func TestHistoryUnreadableIsKept(t *testing.T) {
	folder := t.TempDir()
	if _, err := Add(folder, work(1, "first"), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(folder, work(2, "second"), 0); err != nil {
		t.Fatal(err)
	}
	list, _ := os.ReadFile(filepath.Join(folder, ListName))
	text, _ := os.ReadFile(filepath.Join(folder, TextName))
	old := readFile
	readFile = func(string) ([]byte, error) { return nil, os.ErrPermission }
	t.Cleanup(func() { readFile = old })
	if _, err := Add(folder, work(3, "third"), 0); !errors.Is(err, os.ErrPermission) {
		t.Errorf("Add: %v", err)
	}
	if _, err := Keep(folder, 1); !errors.Is(err, os.ErrPermission) {
		t.Errorf("Keep: %v", err)
	}
	if works := Read(folder); len(works) != 0 {
		t.Errorf("Read shows an unreadable history as empty: %+v", works)
	}
	readFile = old
	if now, _ := os.ReadFile(filepath.Join(folder, ListName)); string(now) != string(list) {
		t.Errorf("the list was written over: %q", now)
	}
	if now, _ := os.ReadFile(filepath.Join(folder, TextName)); string(now) != string(text) {
		t.Errorf("the text was written over: %q", now)
	}
	if _, err := os.Stat(filepath.Join(folder, ListName+".bad")); !os.IsNotExist(err) {
		t.Error("an unreadable history is not spoilt")
	}
}

// Keep leaves out the oldest past keep from both files, and writes nothing when none goes.
func TestHistoryKeep(t *testing.T) {
	folder := t.TempDir()
	for when := int64(1); when <= 3; when++ {
		if _, err := Add(folder, work(when, "work"), 0); err != nil {
			t.Fatal(err)
		}
	}
	if works, err := Keep(folder, 0); err != nil || len(works) != 3 {
		t.Fatalf("0 keeps all: %v %+v", err, works)
	}
	works, err := Keep(folder, 2)
	if err != nil || len(works) != 2 || works[0].When != 2 || len(Read(folder)) != 2 {
		t.Fatalf("%v %+v", err, works)
	}
}

// The list, which the window reads, is written before the text: a text that cannot be written leaves the list new.
func TestHistoryWriteListFirst(t *testing.T) {
	folder := t.TempDir()
	if err := os.MkdirAll(filepath.Join(folder, TextName, "in the way"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Write(folder, []Work{work(1, "work")}); err == nil {
		t.Fatal("a text file that cannot be written must fail")
	}
	if works := Read(folder); len(works) != 1 {
		t.Fatalf("the list must be written first: %+v", works)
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
	if read := Read(folder); len(read) != 2 || read[1].Rows[0].Name != "Starfall Odyssey" || read[1].Rows[0].To != "exfat" || read[1].Section != "convert" {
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
