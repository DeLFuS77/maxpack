// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
)

// ErrNotThere says that neither the file to show nor its folder is there any more.
var ErrNotThere = errors.New("not_there")

// runShow starts the file manager and does not wait for it, which is waited for apart so that it leaves no
// process behind once it ends (a variable so the tests can see the command instead).
var runShow = func(command *exec.Cmd) error {
	if err := command.Start(); err != nil {
		return err
	}
	go command.Wait()
	return nil
}

// ShowFile opens the file manager of the system with the file chosen in its folder. A file that is not there any
// more shows its folder, when that is there; else ErrNotThere.
func ShowFile(path string) error {
	if path == "" {
		return ErrNotThere
	}
	if _, err := os.Stat(path); err == nil {
		return runShow(selectFile(path))
	}
	folder := filepath.Dir(path)
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return ErrNotThere
	}
	return runShow(openFolder(folder))
}

// OpenFile opens a file with the program the system has for it (a text file in the editor). A file that is not
// there is ErrNotThere.
func OpenFile(path string) error {
	if path == "" {
		return ErrNotThere
	}
	if _, err := os.Stat(path); err != nil {
		return ErrNotThere
	}
	return runShow(openWithDefault(path))
}
