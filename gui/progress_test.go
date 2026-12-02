// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/DeLFuS77/maxpack/gui/internal/par2/par2test"
	"github.com/DeLFuS77/maxpack/gui/jobs"
)

// In a queue of Convert each game's bar has the steps of its own pair, and only an .exfat or a .p5z packed counts
// the repair data; a game added later gets its pair's steps too.
func TestShareStepsPerRow(t *testing.T) {
	plans := []jobs.Plan{{Mode: jobs.ModeExfat}, {Mode: jobs.ModeConvert}, {Mode: jobs.ModeOriginal}}
	want := [][]string{
		{jobs.StatePacking, jobs.StateReadingBack, jobs.StateVerifying, jobs.StateProtecting},
		{jobs.StateConverting, jobs.StateReadingBack, jobs.StateVerifying},
		{jobs.StateUnpacking},
	}
	s := newShare(plans, jobs.ModePerRow, 5)
	for i, w := range want {
		if !reflect.DeepEqual(s.rows[i].steps, w) {
			t.Errorf("%d (%s): %v, want %v", i, plans[i].Mode, s.rows[i].steps, w)
		}
	}
	s.add([]jobs.Plan{{Mode: jobs.ModeConsole}, {Mode: jobs.ModeP5z}}, jobs.ModePerRow, 5)
	if got := s.rows[3].steps; !reflect.DeepEqual(got, []string{jobs.StateUnpacking, jobs.StateVerifying}) {
		t.Errorf("a .p5z to a folder added: %v", got)
	}
	if got := s.rows[4].steps; !reflect.DeepEqual(got, []string{jobs.StatePacking, jobs.StateVerifying, jobs.StateProtecting}) {
		t.Errorf("a .p5z made added: %v", got)
	}
	// a queue of one mode keeps it
	if got := planMode(jobs.Plan{}, jobs.ModeVerify); got != jobs.ModeVerify {
		t.Errorf("no Mode of its own: %q", got)
	}
}

// An .ffpkg has the steps of an .exfat, and its conversion those of an .exfat's.
func TestShareStepsFfpkg(t *testing.T) {
	plans := []jobs.Plan{{Mode: jobs.ModeFfpkg}, {Mode: jobs.ModeConvertFfpkg}}
	want := [][]string{
		{jobs.StatePacking, jobs.StateReadingBack, jobs.StateVerifying, jobs.StateProtecting},
		{jobs.StateConverting, jobs.StateReadingBack, jobs.StateVerifying},
	}
	s := newShare(plans, jobs.ModePerRow, 5)
	for i, w := range want {
		if !reflect.DeepEqual(s.rows[i].steps, w) {
			t.Errorf("%d (%s): %v, want %v", i, plans[i].Mode, s.rows[i].steps, w)
		}
	}
}

// A game made as an .ffpkg with repair data says what its set takes, as a .p5z's and an .exfat's does.
func TestTellerFfpkgRepair(t *testing.T) {
	root := t.TempDir()
	out := filepath.Join(root, "Copper Vale [PPSA01234].ffpkg")
	if err := os.WriteFile(out, make([]byte, 100_000), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := par2test.Write(out, filepath.Base(out), 4096, 2); err != nil {
		t.Fatal(err)
	}
	var sent []itemEvent
	a := &App{emit: func(event string, data any) {
		if e, ok := data.(itemEvent); ok {
			sent = append(sent, e)
		}
	}}
	page := &teller{app: a, plans: jobs.NewQueue([]jobs.Plan{{Out: out, Mode: jobs.ModeFfpkg}}), mode: jobs.ModePerRow, repair: 5, drives: rootFS{root: root}}
	page.item(0, jobs.StateOK, "")
	if len(sent) != 1 || sent[0].Repair == 0 {
		t.Fatalf("%+v", sent)
	}
}

// A game of Convert made a folder for the console says whether it is in homebrew/, as its pair does.
func TestTellerPerRow(t *testing.T) {
	root := t.TempDir()
	out := filepath.Join(root, "homebrew", "PPSA01234")
	var sent []itemEvent
	a := &App{emit: func(event string, data any) {
		if e, ok := data.(itemEvent); ok {
			sent = append(sent, e)
		}
	}}
	page := &teller{app: a, plans: jobs.NewQueue([]jobs.Plan{{Out: out, Mode: jobs.ModeFolder}}), mode: jobs.ModePerRow, drives: rootFS{root: root}}
	page.item(0, jobs.StateOK, "")
	if len(sent) != 1 || sent[0].Out != out || !sent[0].Homebrew {
		t.Fatalf("%+v", sent)
	}
}

// An .ffpfs and an .ffpfsc have the steps of an .exfat, and an .ffpfs's conversion those of an .exfat's.
func TestShareStepsPfs(t *testing.T) {
	plans := []jobs.Plan{{Mode: jobs.ModeFfpfs}, {Mode: jobs.ModeFfpfsc}, {Mode: jobs.ModeConvertFfpfs}}
	made := []string{jobs.StatePacking, jobs.StateReadingBack, jobs.StateVerifying, jobs.StateProtecting}
	want := [][]string{made, made, {jobs.StateConverting, jobs.StateReadingBack, jobs.StateVerifying}}
	s := newShare(plans, jobs.ModePerRow, 5)
	for i, w := range want {
		if !reflect.DeepEqual(s.rows[i].steps, w) {
			t.Errorf("%d (%s): %v, want %v", i, plans[i].Mode, s.rows[i].steps, w)
		}
	}
}

// A game made as an .ffpfs or an .ffpfsc with repair data says what its set takes, as an .exfat's does.
func TestTellerPfsRepair(t *testing.T) {
	for mode, name := range map[jobs.Mode]string{jobs.ModeFfpfs: "Copper Vale [PPSA01234].ffpfs", jobs.ModeFfpfsc: "Copper Vale [PPSA01234].ffpfsc"} {
		root := t.TempDir()
		out := filepath.Join(root, name)
		if err := os.WriteFile(out, make([]byte, 100_000), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := par2test.Write(out, filepath.Base(out), 4096, 2); err != nil {
			t.Fatal(err)
		}
		var sent []itemEvent
		a := &App{emit: func(event string, data any) {
			if e, ok := data.(itemEvent); ok {
				sent = append(sent, e)
			}
		}}
		page := &teller{app: a, plans: jobs.NewQueue([]jobs.Plan{{Out: out, Mode: mode}}), mode: jobs.ModePerRow, repair: 5, drives: rootFS{root: root}}
		page.item(0, jobs.StateOK, "")
		if len(sent) != 1 || sent[0].Repair == 0 {
			t.Errorf("%s: %+v", mode, sent)
		}
	}
}
