// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package system

import (
	"os/exec"
	"strings"
)

// commandLine is the command line a command runs: its arguments, the program first.
func commandLine(command *exec.Cmd) string { return strings.Join(command.Args, " ") }
