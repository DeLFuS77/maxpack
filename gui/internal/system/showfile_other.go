// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package system

import (
	"os/exec"
	"path/filepath"
	"runtime"
)

// selectFile is the Finder with the file chosen in its folder on macOS; on Linux, where no file manager is sure to
// choose a file, its folder opened with xdg-open.
func selectFile(path string) *exec.Cmd {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", "-R", path)
	}
	return exec.Command("xdg-open", filepath.Dir(path))
}

// openFolder is the file manager in the folder.
func openFolder(folder string) *exec.Cmd {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", folder)
	}
	return exec.Command("xdg-open", folder)
}

// openWithDefault is the program of the system for the file: open on macOS, xdg-open on Linux.
func openWithDefault(path string) *exec.Cmd {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", path)
	}
	return exec.Command("xdg-open", path)
}
