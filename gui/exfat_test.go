// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/DeLFuS77/maxpack/gui/core"
	"github.com/DeLFuS77/maxpack/gui/internal/par2/par2test"
	"github.com/DeLFuS77/maxpack/gui/jobs"
)

// A queue of Compress makes a .p5z or a folder when the page says so, and an .exfat for any other mode it sends.
func TestSectionCompressModes(t *testing.T) {
	for sent, want := range map[jobs.Mode]jobs.Mode{jobs.ModeP5z: jobs.ModeP5z, jobs.ModeFolder: jobs.ModeFolder,
		jobs.ModeExfat: jobs.ModeExfat, "": jobs.ModeExfat, jobs.ModeOriginal: jobs.ModeExfat} {
		if o, err := sectionOptions("compress", jobs.Options{Mode: sent}); err != nil || o.Mode != want {
			t.Errorf("%q: %q %v, expected %q", sent, o.Mode, err, want)
		}
	}
}

// An .exfat is packed, read back by the engine, then verified, and gets its repair data last; the bar of the queue
// counts the read-back as a step of its own.
func TestStepsOfExfat(t *testing.T) {
	if got := strings.Join(stepsOf(jobs.ModeExfat, 0), ","); got != "packing,reading_back,verifying" {
		t.Errorf("without repair data: %s", got)
	}
	if got := strings.Join(stepsOf(jobs.ModeExfat, 5), ","); got != "packing,reading_back,verifying,protecting" {
		t.Errorf("with repair data: %s", got)
	}
	q := newShare([]jobs.Plan{{Item: jobs.Item{OriginalSize: 1000}}}, jobs.ModeExfat, 0)
	q.item(0, jobs.StatePacking)
	q.progress(0, "packing", 1000, 1000)
	q.item(0, jobs.StateReadingBack)
	q.progress(0, "verifying", 500, 1000)
	if got := q.value(); math.Abs(got-(1.0/3+0.5/3)) > 1e-9 {
		t.Errorf("halfway through the read-back: %v", got)
	}
	for _, state := range []string{jobs.StateReadingBack, jobs.StateConverting} {
		r := shareRow{steps: []string{jobs.StateConverting, jobs.StateReadingBack}}
		s := &share{rows: []shareRow{r}}
		s.item(0, state)
		if s.rows[0].step != state {
			t.Errorf("%s is not counted as a step", state)
		}
	}
}

// The names the engine refused of a game go with its next item event, and only with it.
func TestTellerNames(t *testing.T) {
	var sent []itemEvent
	a := &App{emit: func(event string, data any) {
		if e, ok := data.(itemEvent); ok && event == "job:item" {
			sent = append(sent, e)
		}
	}}
	page := &teller{app: a, plans: jobs.NewQueue([]jobs.Plan{{}}), mode: jobs.ModeExfat}
	list := []jobs.BadName{{Path: "a:b.bin", Why: "forbidden_char"}, {Path: "x/ä.bin", Why: "case_clash"}}
	page.names(0, list)
	page.item(0, jobs.StateError, "bad_names:3")
	page.item(0, jobs.StateError, "bad_names:3")
	if len(sent) != 2 || !slices.Equal(sent[0].Names, list) || sent[1].Names != nil {
		t.Fatalf("%+v", sent)
	}
	data, _ := json.Marshal(sent[0])
	if !strings.Contains(string(data), `"names":[{"path":"a:b.bin","why":"forbidden_char"}`) {
		t.Errorf("%s", data)
	}
	if data, _ = json.Marshal(sent[1]); strings.Contains(string(data), `"names"`) {
		t.Errorf("without names: %s", data)
	}
}

// A queue of .exfat tells the page what the repair data of each one takes, as one of .p5z does.
func TestTellerRepairExfat(t *testing.T) {
	out := filepath.Join(t.TempDir(), "Copper Vale [PPSA01234].exfat")
	os.WriteFile(out, []byte("\xEB\x76\x90EXFAT   an image"), 0o644)
	if _, err := par2test.Write(out, filepath.Base(out), 4096, 1); err != nil {
		t.Fatal(err)
	}
	var sent []itemEvent
	a := &App{emit: func(event string, data any) {
		if e, ok := data.(itemEvent); ok {
			sent = append(sent, e)
		}
	}}
	page := &teller{app: a, plans: jobs.NewQueue([]jobs.Plan{{Out: out}}), mode: jobs.ModeExfat, repair: 5, drives: realFS{}}
	page.item(0, jobs.StateOK, "")
	if len(sent) != 1 || sent[0].Out != out || sent[0].Repair == 0 {
		t.Errorf("%+v", sent)
	}
}

// Compress keeps the repair data asked for an .exfat, as for a .p5z; a folder never has any.
func TestPlansKeepRepairForExfat(t *testing.T) {
	useSettings(t, t.TempDir())
	a := &App{core: os.Args[0], fs: realFS{}}
	it := jobs.Item{Path: filepath.Join(t.TempDir(), "Copper Vale"), Name: "Copper Vale", TitleID: "PPSA01234", Kind: "folder",
		OriginalSize: 10, HasZstdRuntime: true}
	for mode, want := range map[jobs.Mode]int{jobs.ModeExfat: 5, jobs.ModeP5z: 5, jobs.ModeFolder: 0} {
		_, o, err := a.plans("compress", []jobs.Item{it}, Choices{Options: jobs.Options{Mode: mode, Dest: t.TempDir(), Repair: 5}})
		if err != nil || o.Repair != want {
			t.Errorf("%s: Repair %d, %v", mode, o.Repair, err)
		}
	}
}

// The window needs an engine that makes .exfat images.
func TestRequiredExfat(t *testing.T) {
	if !slices.Contains(core.Required, "exfat") {
		t.Errorf("%v", core.Required)
	}
}
