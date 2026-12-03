// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package system

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

// preventSleep keeps the computer from going to sleep until the function it gives is called:
// caffeinate on macOS, systemd-inhibit on Linux, when there. Both end with MaxPack too, if it
// ends without calling it.
func preventSleep() func() {
	var command *exec.Cmd
	if runtime.GOOS == "darwin" {
		command = exec.Command("caffeinate", "-i", "-w", strconv.Itoa(os.Getpid()))
	} else {
		command = exec.Command("systemd-inhibit", "--what=sleep:idle", "--who=MaxPack", "--why=Files at work", "--mode=block", "tail", "--pid="+strconv.Itoa(os.Getpid()), "-f", "/dev/null")
	}
	if command.Start() != nil {
		return func() {}
	}
	return func() {
		command.Process.Kill()
		command.Wait()
	}
}

// ShutDown turns the computer off. Closing the open programs is a choice of Windows only: macOS asks
// them (and asks the user, the first time, to let MaxPack ask System Events), and systemctl poweroff
// closes them anyway, so force is not used here.
func ShutDown(force bool) error {
	if runtime.GOOS == "darwin" {
		return runSaying(exec.Command("osascript", "-e", `tell application "System Events" to shut down`))
	}
	return runSaying(exec.Command("systemctl", "poweroff"))
}

// CanHibernate tells whether the computer can hibernate: on Linux as systemd says; macOS has no
// hibernation to ask for.
func CanHibernate() bool {
	if runtime.GOOS == "darwin" {
		return false
	}
	answer, err := exec.Command("systemctl", "can-hibernate").Output()
	return err == nil && strings.TrimSpace(string(answer)) == "yes"
}

// Hibernate keeps what is open on the disk and turns the computer off, on Linux.
func Hibernate() error {
	if runtime.GOOS == "darwin" {
		return errors.New("macOS cannot be asked to hibernate")
	}
	return runSaying(exec.Command("systemctl", "hibernate"))
}
