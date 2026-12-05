// SPDX-License-Identifier: GPL-3.0-or-later

package atomicfile

import (
	"os"
	"path/filepath"
	"testing"
)

// Write makes the file with the bytes, replaces one that is there, and leaves no temporary file behind.
func TestWriteMakesAndReplaces(t *testing.T) {
	folder := t.TempDir()
	path := filepath.Join(folder, "list.json")
	for _, content := range []string{"first", "second, longer"} {
		if err := Write(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if data, _ := os.ReadFile(path); string(data) != content {
			t.Fatalf("got %q, want %q", data, content)
		}
	}
	if entries, _ := os.ReadDir(folder); len(entries) != 1 {
		t.Errorf("only the file must be there: %v", entries)
	}
}

// A failure (no such folder) is an error and leaves nothing; a path that is a folder keeps what it was.
func TestWriteFailsCleanly(t *testing.T) {
	folder := t.TempDir()
	if err := Write(filepath.Join(folder, "no such folder", "a.json"), []byte("x"), 0o644); err == nil {
		t.Error("a folder that is not there must fail")
	}
	target := filepath.Join(folder, "dir")
	os.Mkdir(target, 0o755)
	os.WriteFile(filepath.Join(target, "keep"), []byte("k"), 0o644)
	if err := Write(target, []byte("x"), 0o644); err == nil {
		t.Error("renaming over a non-empty folder must fail")
	}
	entries, _ := os.ReadDir(folder)
	if len(entries) != 1 || entries[0].Name() != "dir" {
		t.Errorf("no temporary file must be left: %v", entries)
	}
}
