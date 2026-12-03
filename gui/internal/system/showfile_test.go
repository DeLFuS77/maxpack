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

// showing stands in for the file manager: it keeps the command line ShowFile would run.
func showing(t *testing.T) *[]string {
	t.Helper()
	ran := &[]string{}
	old := runShow
	runShow = func(command *exec.Cmd) error {
		*ran = append(*ran, commandLine(command))
		return nil
	}
	t.Cleanup(func() { runShow = old })
	return ran
}

// A file there is shown in its folder, chosen (Windows' Explorer /select, macOS' open -R; Linux opens its folder);
// one that is not there any more shows its folder when that is there, else nothing runs and ErrNotThere says why.
func TestShowFileCommand(t *testing.T) {
	ran := showing(t)
	folder := t.TempDir()
	file := filepath.Join(folder, "Starfall Odyssey [PPSA10001].p5z")
	if err := os.WriteFile(file, []byte("p5z"), 0o644); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(folder, "gone.p5z")
	var wantFile, wantFolder string
	switch runtime.GOOS {
	case "windows":
		wantFile, wantFolder = `explorer.exe /select,"`+file+`"`, `explorer.exe "`+folder+`"`
	case "darwin":
		wantFile, wantFolder = "open -R "+file, "open "+folder
	default:
		wantFile, wantFolder = "xdg-open "+folder, "xdg-open "+folder
	}
	if err := ShowFile(file); err != nil || len(*ran) != 1 || (*ran)[0] != wantFile {
		t.Errorf("a file there: %v, ran %q, want %q", err, *ran, wantFile)
	}
	*ran = nil
	if err := ShowFile(missing); err != nil || len(*ran) != 1 || (*ran)[0] != wantFolder {
		t.Errorf("a file gone from a folder there: %v, ran %q, want %q", err, *ran, wantFolder)
	}
	*ran = nil
	if err := ShowFile(filepath.Join(folder, "no such folder", "gone.p5z")); !errors.Is(err, ErrNotThere) || len(*ran) != 0 {
		t.Errorf("neither there: %v, ran %q", err, *ran)
	}
	if err := ShowFile(""); !errors.Is(err, ErrNotThere) || len(*ran) != 0 {
		t.Errorf("no path: %v, ran %q", err, *ran)
	}
}
