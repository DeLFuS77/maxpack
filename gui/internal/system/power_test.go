// SPDX-License-Identifier: GPL-3.0-or-later

package system

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestMain lets the test binary stand in for shutdown.exe or systemctl: with MAXPACK_POWER_SAY set, it writes
// that and fails, as they do when they refuse.
func TestMain(m *testing.M) {
	if say, ok := os.LookupEnv("MAXPACK_POWER_SAY"); ok {
		fmt.Fprintln(os.Stderr, say)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

// A command that turns the computer off and fails says why in its error: what it wrote, trimmed, else how it
// failed.
func TestRunSaying(t *testing.T) {
	command := exec.Command(os.Args[0])
	command.Env = append(os.Environ(), "MAXPACK_POWER_SAY=  Access is denied.(5)  ")
	if err := runSaying(command); err == nil || err.Error() != "Access is denied.(5)" {
		t.Fatalf("got %v, want what the command wrote", err)
	}
	command = exec.Command(os.Args[0])
	command.Env = append(os.Environ(), "MAXPACK_POWER_SAY=")
	if err := runSaying(command); err == nil || !strings.Contains(err.Error(), "exit status 1") {
		t.Fatalf("got %v, want how it failed", err)
	}
	if err := runSaying(exec.Command("maxpack-no-such-command")); err == nil {
		t.Fatal("a missing command did not fail")
	}
}

// A command that writes in another code page (shutdown.exe writes in the OEM one, CP850 on a Spanish Windows) is
// not shown as it wrote: its accents would come out broken. The error says how it failed instead.
func TestRunSayingNotUTF8(t *testing.T) {
	command := exec.Command(os.Args[0])
	command.Env = append(os.Environ(), "MAXPACK_POWER_SAY=Acceso denegado, est\xa0 en uso")
	if err := runSaying(command); err == nil || !strings.Contains(err.Error(), "exit status 1") {
		t.Fatalf("got %v, want the exit status", err)
	}
}
