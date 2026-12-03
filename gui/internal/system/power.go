// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"errors"
	"os/exec"
	"strings"
)

// runSaying runs a command that turns the computer off or hibernates it; when it fails, the error says what the
// command wrote, which tells why (a program that refused, no right to), else how it failed.
func runSaying(command *exec.Cmd) error {
	out, err := command.CombinedOutput()
	if err == nil {
		return nil
	}
	if text := strings.TrimSpace(string(out)); text != "" {
		return errors.New(text)
	}
	return err
}
