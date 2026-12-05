// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// OpenFile hands the file to the system's own program for it; a path that is not there runs nothing.
func TestOpenFileCommand(t *testing.T) {
	var ran []string
	old := runShow
	runShow = func(command *exec.Cmd) error {
		ran = append(ran, commandLine(command))
		return nil
	}
	t.Cleanup(func() { runShow = old })
	file := filepath.Join(t.TempDir(), "history.txt")
	if err := os.WriteFile(file, []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := "xdg-open " + file
	switch runtime.GOOS {
	case "windows":
		want = `rundll32.exe url.dll,FileProtocolHandler ` + file
	case "darwin":
		want = "open " + file
	}
	if err := OpenFile(file); err != nil || len(ran) != 1 || ran[0] != want {
		t.Errorf("%v, ran %q, want %q", err, ran, want)
	}
	ran = nil
	if err := OpenFile(filepath.Join(filepath.Dir(file), "gone.txt")); !errors.Is(err, ErrNotThere) || len(ran) != 0 {
		t.Errorf("a file not there: %v, ran %q", err, ran)
	}
	if err := OpenFile(""); !errors.Is(err, ErrNotThere) {
		t.Errorf("no path: %v", err)
	}
}
