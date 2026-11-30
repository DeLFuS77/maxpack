// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/DeLFuS77/maxpack/gui/core"
	"github.com/DeLFuS77/maxpack/gui/internal/par2/par2test"
	"github.com/DeLFuS77/maxpack/gui/jobs"
	"github.com/DeLFuS77/maxpack/gui/settings"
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

// keptChecks loads the texts of every language (argv: the folder, their codes) and prints a line for each problem
// of the end notice's count of the originals kept.
const keptChecks = `
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const dir = process.argv[1], codes = JSON.parse(process.argv[2]);
const context = { size: bytes => bytes + " B", time: seconds => seconds + " s", navigator: {} };
vm.createContext(context);
let source = "";
for (const name of ["base", ...codes]) source += fs.readFileSync(path.join(dir, "i18n", name + ".js"), "utf8") + "\n;\n";
vm.runInContext(source + "this.texts = texts;", context);
const { texts } = context;
const problems = [];
const bins = { en: "recycle bin", es: "papelera", de: "Papierkorb", fr: "corbeille", it: "cestino", pt: "lixeira", ru: "корзин",
  ja: "ごみ箱", ko: "휴지통", zh: "回收站", ar: "سلة المحذوفات" };
for (const code of codes) {
  if (!bins[code]) { problems.push(code + ": no word for the recycle bin in this check"); continue; }
  for (const n of [1, 2, 5, 21]) {
    const text = texts[code].doneKept(n);
    if (text.includes(bins[code])) problems.push(code + ".doneKept(" + n + ") gives a reason: " + text);
  }
}
const want = { en: ["1 original was kept: its row says why.", "3 originals were kept: each row says why."],
  es: ["Se ha conservado 1 original: su fila dice por qué.", "Se han conservado 3 originales: cada fila dice por qué."] };
for (const [code, [one, three]] of Object.entries(want)) {
  if (texts[code].doneKept(1) !== one || texts[code].doneKept(3) !== three) problems.push(code + ".doneKept: " + texts[code].doneKept(1) + " / " + texts[code].doneKept(3));
}
console.log(problems.join("\n"));
`

// The end notice counts every original kept, whatever kept it (no recycle bin there, or an .exfat that lacks files
// of it), so its text gives no reason of its own: each row's detail says why.
func TestPageDoneKeptNeutral(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node: the page's texts cannot be run")
	}
	codes, _ := json.Marshal(settings.Languages)
	out, err := exec.Command(node, "-e", keptChecks, "frontend", string(codes)).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, problem := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if problem != "" {
			t.Error(problem)
		}
	}
}

// Details converts a .p5z to an .exfat, as it adds DLC to one, updates one and sends one.
func TestSectionDetailsConverts(t *testing.T) {
	for _, mode := range []jobs.Mode{jobs.ModeConvert, jobs.ModeAddDLC, jobs.ModeUpdate, jobs.ModeSend} {
		if o, err := sectionOptions("details", jobs.Options{Mode: mode}); err != nil || o.Mode != mode {
			t.Errorf("%q: %q %v", mode, o.Mode, err)
		}
	}
	if _, err := sectionOptions("details", jobs.Options{Mode: jobs.ModeExfat}); err == nil {
		t.Error("Details compresses")
	}
}

// A .p5z is converted, read back by the engine, then verified: no repair data, whatever the share asked.
func TestStepsOfConvert(t *testing.T) {
	for _, repair := range []int{0, 5} {
		if got := strings.Join(stepsOf(jobs.ModeConvert, repair), ","); got != "converting,reading_back,verifying" {
			t.Errorf("repair %d: %s", repair, got)
		}
	}
}

// A conversion takes the threads of Settings and, for a .p5z without a runtime that reads zstd, the one of Settings or
// else the built-in one, as Compress does; never repair data.
func TestPlansConvert(t *testing.T) {
	useSettings(t, t.TempDir())
	saveSettings(t, func(s *settings.Settings) { s.Threads = 6 })
	a := &App{fs: realFS{}}
	a.runtimeOnce.Do(func() {})
	a.runtimePath = "B"
	p5z := jobs.Item{Path: touchFile(t, "Copper Vale [PPSA01234].p5z"), TitleID: "PPSA01234", Name: "Copper Vale", Kind: "p5z", OriginalSize: 10}
	plans, o, err := a.plans("details", []jobs.Item{p5z}, Choices{Options: jobs.Options{Mode: jobs.ModeConvert, Repair: 5, Threads: 2}})
	if err != nil || o.Repair != 0 || o.Threads != 6 || o.Runtime != "B" {
		t.Fatalf("%v, %+v", err, o)
	}
	if args := strings.Join(plans[0].Args, " "); !strings.Contains(args, "--exfat --threads 6 --runtime B") {
		t.Errorf("%q", plans[0].Args)
	}
	if _, o, _ = a.plans("details", []jobs.Item{p5z}, Choices{Options: jobs.Options{Mode: jobs.ModeConvert, Runtime: "R"}}); o.Runtime != "R" {
		t.Errorf("the runtime of Settings: %q", o.Runtime)
	}
}
