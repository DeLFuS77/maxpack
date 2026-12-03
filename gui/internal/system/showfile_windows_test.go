// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package system

import "os/exec"

// commandLine is the command line a command runs: Windows' own, when it is given whole.
func commandLine(command *exec.Cmd) string {
	if command.SysProcAttr != nil && command.SysProcAttr.CmdLine != "" {
		return command.SysProcAttr.CmdLine
	}
	return command.String()
}
