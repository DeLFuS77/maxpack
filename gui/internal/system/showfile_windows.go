// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import (
	"os/exec"
	"syscall"
)

// selectFile is the Explorer with the file chosen in its folder. The command line is given whole: /select, takes
// the path quoted right after its comma, which Go's own quoting of each argument would break.
func selectFile(path string) *exec.Cmd {
	command := exec.Command("explorer.exe")
	command.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	return command
}

// openFolder is the Explorer in the folder.
func openFolder(folder string) *exec.Cmd {
	command := exec.Command("explorer.exe")
	command.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe "` + folder + `"`}
	return command
}

// openWithDefault is the program of Windows for the file. The command line is given whole, so a path with spaces
// is not split.
func openWithDefault(path string) *exec.Cmd {
	command := exec.Command("rundll32.exe")
	command.SysProcAttr = &syscall.SysProcAttr{CmdLine: `rundll32.exe url.dll,FileProtocolHandler ` + path}
	return command
}
