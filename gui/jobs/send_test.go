// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DeLFuS77/maxpack/gui/core"
	"github.com/DeLFuS77/maxpack/gui/internal/fakecore"
)

const testCode = "482913"

func sendOptions() Options {
	return Options{Mode: ModeSend, Console: "192.168.1.20", ConsoleCode: testCode, Drive: "usb0"}
}

// A .p5z goes to the console with `maxpack send`: to the drive chosen, the code never on the command line
// (the engine gets it in its environment); nothing is written on the PC. Anything but a .p5z or an .exfat cannot go,
// nor anything at all without the console's address and code.
func TestPlanSend(t *testing.T) {
	dir := t.TempDir()
	p5z := filepath.Join(dir, "Game [PPSA10001].p5z")
	os.WriteFile(p5z, []byte("a .p5z"), 0o644)
	items := []Item{{Path: p5z, Kind: "p5z", Name: "Game", OriginalSize: 10 * gib}, {Path: dir, Kind: "folder"}}
	plans := PlanSend(items, sendOptions())
	p := plans[0]
	if p.Block != "" || p.Out != "" || p.Need != 0 || len(p.Replace) != 0 {
		t.Errorf("the .p5z: %+v", p)
	}
	if strings.Join(p.Args, " ") != "send "+p5z+" 192.168.1.20 --drive usb0" {
		t.Errorf("its args: %q", p.Args)
	}
	if slices.ContainsFunc(p.Args, func(a string) bool { return strings.Contains(a, testCode) }) {
		t.Errorf("the code is on the command line: %q", p.Args)
	}
	if plans[1].Block != "not_sendable" {
		t.Errorf("a folder: %+v", plans[1])
	}
	for _, o := range []Options{{Mode: ModeSend, ConsoleCode: testCode}, {Mode: ModeSend, Console: "192.168.1.20"}} {
		if p := PlanSend(items[:1], o)[0]; p.Block != "no_console" {
			t.Errorf("without the console's address or code (%+v): %+v", o, p)
		}
	}
	// no drive chosen: the engine's own (internal when the console has it)
	o := sendOptions()
	o.Drive = ""
	if p := PlanSend(items[:1], o)[0]; slices.Contains(p.Args, "--drive") {
		t.Errorf("no drive: %q", p.Args)
	}
}

// An .exfat goes to the console as a .p5z does (contract v4), whether MaxPack made it or another tool did: the
// engine checks it is a game's image; a folder, or anything that is neither, cannot go ("not_sendable").
func TestPlanSendExfat(t *testing.T) {
	dir := t.TempDir()
	ours, theirs := filepath.Join(dir, "Copper Vale [PPSA01234].exfat"), filepath.Join(dir, "dump.EXFAT")
	p5z := filepath.Join(dir, "Game [PPSA10001].p5z")
	for _, path := range []string{ours, theirs, p5z} {
		os.WriteFile(path, []byte("x"), 0o644)
	}
	o := sendOptions()
	o.Drive = ""
	items := []Item{
		{Path: ours, Kind: "exfat", Name: "Copper Vale", TitleID: "PPSA01234", MaxpackImage: true, ImageSize: 5 * gib},
		{Path: theirs, Kind: "exfat", Name: "Copper Vale", TitleID: "PPSA01234", ImageSize: 5 * gib},
		{Path: p5z, Kind: "p5z", Name: "Game", OriginalSize: 10 * gib},
		{Path: dir, Kind: "folder"},
		// what the page says is an image, with another name, and a .p5z named as an image
		{Path: filepath.Join(dir, "x.p5z"), Kind: "exfat"},
		{Path: filepath.Join(dir, "y.exfat"), Kind: "p5z"},
	}
	plans := PlanSend(items, o)
	for i, path := range []string{ours, theirs, p5z} {
		if p := plans[i]; p.Block != "" || strings.Join(p.Args, " ") != "send "+path+" 192.168.1.20" || p.Out != "" || p.Need != 0 {
			t.Errorf("%s: %+v", filepath.Base(path), p)
		}
	}
	for i := 3; i < len(items); i++ {
		if plans[i].Block != "not_sendable" || plans[i].Args != nil {
			t.Errorf("%s (%s): %+v", filepath.Base(items[i].Path), items[i].Kind, plans[i])
		}
	}
	for i, it := range items {
		if want := i < 3; isSendable(it) != want {
			t.Errorf("isSendable(%s, %s) = %v", filepath.Base(it.Path), it.Kind, !want)
		}
	}
}

// What the console or the engine refuses of an .exfat is said in words of its own: a console that takes no images
// says to update it, and an image or a name it does not take is not said as a .p5z's would be; a .p5z's are as
// they were.
func TestSendExfatRefusals(t *testing.T) {
	t.Setenv(fakecore.Env, "sends")
	dir := t.TempDir()
	image := Item{Path: filepath.Join(dir, "Copper Vale [PPSA01234].exfat"), Name: "Copper Vale", TitleID: "PPSA01234", Kind: "exfat", ImageSize: 4096}
	os.WriteFile(image.Path, make([]byte, 4096), 0o644)
	p5z := existing(t, dir, 1)[0]
	o := sendOptions()
	for _, c := range []struct {
		code string
		item Item
		want string
	}{
		{"exfat_unsupported", image, "send_exfat_unsupported"},
		{"invalid", image, "send_invalid_exfat"}, {"invalid", p5z, "send_invalid"},
		{"bad_name", image, "send_bad_name_exfat"}, {"bad_name", p5z, "send_bad_name"},
		{"verify_failed", image, "send_verify_failed: ampr_zstd-001.pak"}, {"no_space", image, "send_no_space"},
	} {
		t.Setenv(fakecore.SendFailEnv, c.code)
		rec := newRecorder()
		sum := (&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), PlanSend([]Item{c.item}, o), o)
		if state, detail := rec.last(0); state != StateError || detail != c.want || sum.Failed != 1 {
			t.Errorf("%s of a %s: %s %q", c.code, c.item.Kind, state, detail)
		}
	}
}

// An .exfat the console's check refused with nothing listed (no game it plays, not the length sent, or not read
// back now) is said in the console's own words, which the engine gives in detail, as one part however they read:
// not as a send that arrived damaged. One that lists what did not match keeps that.
func TestSendExfatRefusedByConsole(t *testing.T) {
	t.Setenv(fakecore.Env, "sends")
	dir := t.TempDir()
	image := Item{Path: filepath.Join(dir, "Copper Vale [PPSA01234].exfat"), Name: "Copper Vale", TitleID: "PPSA01234", Kind: "exfat", ImageSize: 4096}
	os.WriteFile(image.Path, make([]byte, 4096), 0o644)
	o := sendOptions()
	for fail, want := range map[string]string{
		"verify_failed+refused": "send_refused: " + fakecore.SendRefusedDetail,
		"verify_failed":         "send_verify_failed: ampr_zstd-001.pak",
	} {
		t.Setenv(fakecore.SendFailEnv, fail)
		rec := newRecorder()
		sum := (&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), PlanSend([]Item{image}, o), o)
		if state, detail := rec.last(0); state != StateError || detail != want || sum.Failed != 1 {
			t.Errorf("%s: %s %q", fail, state, detail)
		}
	}
	// what the engine says: no bad items and no detail is still a damaged send, as before
	for _, raw := range []map[string]any{{"bad": []any{}}, {"bad": []any{}, "detail": ""}, {}} {
		if got := sendFailure("verify_failed", core.Event{Raw: raw}); got != "send_verify_failed" {
			t.Errorf("%v: %q", raw, got)
		}
	}
}

// An .exfat the console has part of already is hashed here first (the v4 phase "hashing"), which the row shows
// within Sending: its states are sending, verifying and ok, and the page is told of the hashing while it sends.
func TestSendExfatHashing(t *testing.T) {
	t.Setenv(fakecore.Env, "sends")
	dir := t.TempDir()
	image := Item{Path: filepath.Join(dir, "Copper Vale [PPSA01234].exfat"), Name: "Copper Vale", TitleID: "PPSA01234", Kind: "exfat", ImageSize: 4096}
	os.WriteFile(image.Path, make([]byte, 4096), 0o644)
	o := sendOptions()
	rec := newRecorder()
	var mu sync.Mutex
	state, hashingIn := "", []string{}
	onItem := func(i int, s, detail string) {
		mu.Lock()
		state = s
		mu.Unlock()
		rec.item(i, s, detail)
	}
	onEvent := func(i int, e core.Event) {
		if e.Kind == "progress" && e.Phase == "hashing" {
			mu.Lock()
			hashingIn = append(hashingIn, state)
			mu.Unlock()
		}
	}
	sum := (&Runner{Core: os.Args[0], OnItem: onItem, OnEvent: onEvent}).Run(context.Background(), PlanSend([]Item{image}, o), o)
	if s, detail := rec.last(0); s != StateOK || detail != "sent" || sum.Done != 1 || strings.Join(rec.states[0], ",") != "waiting,sending,verifying,ok" {
		t.Errorf("%v %q %+v", rec.states[0], detail, sum)
	}
	if strings.Join(hashingIn, ",") != StateSending {
		t.Errorf("the hashing was told while the row was %q", hashingIn)
	}
}

// The Runner sends each .p5z, which the console then verifies: the states the page shows are sending,
// verifying (the console's) and ok, "sent"; the engine had the code in its environment.
func TestSendRun(t *testing.T) {
	t.Setenv(fakecore.Env, "sends")
	dir := t.TempDir()
	items := existing(t, dir, 2)
	o := sendOptions()
	rec := newRecorder()
	sum := (&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), PlanSend(items, o), o)
	for i := range items {
		if state, detail := rec.last(i); state != StateOK || detail != "sent" || strings.Join(rec.states[i], ",") != "waiting,sending,verifying,ok" {
			t.Errorf("game %d: %v %q", i, rec.states[i], detail)
		}
		said, _ := os.ReadFile(items[i].Path + ".sent")
		if string(said) != "to 192.168.1.20 drive usb0 code "+testCode {
			t.Errorf("what the engine was given: %q", said)
		}
	}
	if sum.Done != 2 || sum.Failed != 0 {
		t.Errorf("%+v", sum)
	}
}

// What the console refuses, or a .p5z that arrived damaged, is said with a code of its own (send_...),
// so that the page does not take them for Compress's; a .p5z another MaxPack is changing is "busy".
func TestSendFailures(t *testing.T) {
	t.Setenv(fakecore.Env, "sends")
	dir := t.TempDir()
	items := existing(t, dir, 1)
	o := sendOptions()
	for code, want := range map[string]string{"bad_code": "send_bad_code", "receive_off": "send_receive_off", "no_space": "send_no_space",
		"exists": "send_exists", "busy": "send_busy", "unreachable": "send_unreachable", "console_cancelled": "send_console_cancelled",
		"verify_failed": "send_verify_failed: ampr_zstd-001.pak", "p5z_busy": "busy", "invalid": "send_invalid", "fat32": "send_fat32",
		"console_stopped": "send_console_stopped", "stalled": "send_stalled", "write_error": "send_write_error",
		// the file changed on this PC while it was sent
		"source_changed": "send_source_changed",
		// a drive with no room where part of it is already (contract v3): kept there, to be deleted; a send this PC
		// slept through says so, not that nothing moved on the console
		"no_space+kept": "send_no_space_kept", "stalled+slept": "send_slept"} {
		t.Setenv(fakecore.SendFailEnv, code)
		rec := newRecorder()
		sum := (&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), PlanSend(items, o), o)
		if state, detail := rec.last(0); state != StateError || detail != want || sum.Failed != 1 {
			t.Errorf("%s: %s %q", code, state, detail)
		}
	}
}

// The window needs an engine that sends .exfat images (contract v4).
func TestRequiredSendExfat(t *testing.T) {
	if !slices.Contains(core.Required, "send_exfat") {
		t.Errorf("%v", core.Required)
	}
}

// Cancelled while it sends: the engine stops and the console keeps what it got (the next send goes on from
// there): the game is cancelled, "send_kept". The window never asks the engine to delete it on a cancel.
func TestSendCancelled(t *testing.T) {
	t.Setenv(fakecore.Env, "sends-waits")
	dir := t.TempDir()
	items := existing(t, dir, 1)
	o := sendOptions()
	ctx, cancel := context.WithCancel(context.Background())
	rec := newRecorder()
	onItem := func(i int, state, detail string) {
		rec.item(i, state, detail)
		if state == StateSending {
			time.AfterFunc(200*time.Millisecond, cancel)
		}
	}
	sum := (&Runner{Core: os.Args[0], OnItem: onItem}).Run(ctx, PlanSend(items, o), o)
	if state, detail := rec.last(0); state != StateCancelled || detail != "send_kept" || sum.Cancelled != 1 {
		t.Errorf("%v %q %+v", rec.states[0], detail, sum)
	}
	if args, _ := os.ReadFile(items[0].Path + ".args"); strings.Contains(string(args), "--delete-on-cancel") {
		t.Errorf("the window asked the engine to delete on a cancel: %s", args)
	}
}

// An engine that does not stop when the send is cancelled is killed after core.CancelGrace: it said nothing of
// what arrived, so the row says the console may keep some (the window never asks it to delete), and can delete it.
func TestSendKilledKeeps(t *testing.T) {
	t.Setenv(fakecore.Env, "stubborn")
	grace := core.CancelGrace
	core.CancelGrace = 300 * time.Millisecond
	defer func() { core.CancelGrace = grace }()
	dir := t.TempDir()
	items := existing(t, dir, 1)
	o := sendOptions()
	ctx, cancel := context.WithCancel(context.Background())
	rec := newRecorder()
	onItem := func(i int, state, detail string) {
		rec.item(i, state, detail)
		if state == StateSending {
			time.AfterFunc(200*time.Millisecond, cancel)
		}
	}
	sum := (&Runner{Core: os.Args[0], OnItem: onItem}).Run(ctx, PlanSend(items, o), o)
	if state, detail := rec.last(0); state != StateCancelled || detail != "send_may_keep" || sum.Cancelled != 1 {
		t.Errorf("%v %q %+v", rec.states[0], detail, sum)
	}
}

// Any .ffpkg goes to the console, MaxPack made or another tool's (Ruling 6), hashed first as an .exfat is. What a
// console refuses of one is said in words of its own (Ruling 7): one that takes no .ffpkg, or whose name it does not
// take (a console before 1.3.0 answers bad_name), says to update MaxPack for the console; an image that is no game's
// is not said as an .exfat's. An .exfat's are as they were.
func TestPlanSendFfpkg(t *testing.T) {
	useFfpkg(t, true)
	s := newSources(t)
	o := sendOptions()
	o.Drive = ""
	for name, it := range map[string]Item{"mineF": s.mineF, "otherF": s.otherF} {
		if p := PlanSend([]Item{it}, o)[0]; p.Block != "" || strings.Join(p.Args, " ") != "send "+it.Path+" 192.168.1.20" {
			t.Errorf("%s: %+v", name, p)
		}
	}
	t.Setenv(fakecore.Env, "sends")
	t.Setenv(fakecore.SendFailEnv, "")
	image := s.mineF
	os.WriteFile(image.Path, make([]byte, 4096), 0o644)
	rec := newRecorder()
	hashing := false
	onEvent := func(_ int, e core.Event) { hashing = hashing || e.Kind == "progress" && e.Phase == "hashing" }
	sum := (&Runner{Core: os.Args[0], OnItem: rec.item, OnEvent: onEvent}).Run(context.Background(), PlanSend([]Item{image}, o), o)
	if state, detail := rec.last(0); state != StateOK || detail != "sent" || sum.Done != 1 || !hashing {
		t.Errorf("sent: %s %q, hashing %v, %+v", state, detail, hashing, sum)
	}
	exfat := Item{Path: filepath.Join(t.TempDir(), "Copper Vale [PPSA01234].exfat"), Name: "Copper Vale", TitleID: "PPSA01234", Kind: "exfat", ImageSize: 4096}
	os.WriteFile(exfat.Path, make([]byte, 4096), 0o644)
	for _, c := range []struct {
		code string
		item Item
		want string
	}{
		{"bad_name", image, "send_ffpkg_unsupported"}, {"exfat_unsupported", image, "send_ffpkg_unsupported"},
		{"ffpkg_unsupported", image, "send_ffpkg_unsupported"}, {"invalid", image, "send_invalid_ffpkg"},
		{"bad_name", exfat, "send_bad_name_exfat"}, {"exfat_unsupported", exfat, "send_exfat_unsupported"},
		{"invalid", exfat, "send_invalid_exfat"},
	} {
		t.Setenv(fakecore.SendFailEnv, c.code)
		rec := newRecorder()
		sum := (&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), PlanSend([]Item{c.item}, o), o)
		if state, detail := rec.last(0); state != StateError || detail != c.want || sum.Failed != 1 {
			t.Errorf("%s of a %s: %s %q", c.code, c.item.Kind, state, detail)
		}
	}
}

// Any .ffpfs or .ffpfsc goes to the console, MaxPack made or another tool's (Ruling 6), hashed first as an .exfat is.
// What a console refuses of one is said in words of its own (Ruling 7): one that takes no image of its format, or whose
// name it does not take, says to update MaxPack for the console; one that is no game's image it takes says so. An
// .exfat's and a .ffpkg's are as they were.
func TestPlanSendPfs(t *testing.T) {
	useImages(t)
	s := newSources(t)
	o := sendOptions()
	o.Drive = ""
	for name, it := range map[string]Item{"mineS": s.mineS, "otherC": s.otherC} {
		if p := PlanSend([]Item{it}, o)[0]; p.Block != "" || strings.Join(p.Args, " ") != "send "+it.Path+" 192.168.1.20" {
			t.Errorf("%s: %+v", name, p)
		}
	}
	t.Setenv(fakecore.Env, "sends")
	t.Setenv(fakecore.SendFailEnv, "")
	for _, image := range []Item{s.mineS, s.otherC} {
		os.WriteFile(image.Path, make([]byte, 4096), 0o644)
		rec := newRecorder()
		hashing := false
		onEvent := func(_ int, e core.Event) { hashing = hashing || e.Kind == "progress" && e.Phase == "hashing" }
		sum := (&Runner{Core: os.Args[0], OnItem: rec.item, OnEvent: onEvent}).Run(context.Background(), PlanSend([]Item{image}, o), o)
		if state, detail := rec.last(0); state != StateOK || detail != "sent" || sum.Done != 1 || !hashing {
			t.Errorf("%s sent: %s %q, hashing %v, %+v", image.Kind, state, detail, hashing, sum)
		}
	}
	type refusal struct {
		code string
		item Item
		want string
	}
	var cases []refusal
	for _, it := range []Item{s.mineS, s.otherC} {
		format := map[string]string{"pfs": "ffpfs", "pfsc": "ffpfsc"}[it.Kind]
		for _, code := range []string{"bad_name", "exfat_unsupported", "ffpkg_unsupported", format + "_unsupported"} {
			cases = append(cases, refusal{code, it, "send_" + format + "_unsupported"})
		}
		cases = append(cases, refusal{"invalid", it, "send_invalid_" + format})
	}
	exfat := Item{Path: filepath.Join(t.TempDir(), "Copper Vale [PPSA01234].exfat"), Name: "Copper Vale", TitleID: "PPSA01234", Kind: "exfat", ImageSize: 4096}
	os.WriteFile(exfat.Path, make([]byte, 4096), 0o644)
	os.WriteFile(s.mineF.Path, make([]byte, 4096), 0o644)
	cases = append(cases, refusal{"bad_name", exfat, "send_bad_name_exfat"}, refusal{"exfat_unsupported", exfat, "send_exfat_unsupported"},
		refusal{"invalid", exfat, "send_invalid_exfat"}, refusal{"bad_name", s.mineF, "send_ffpkg_unsupported"},
		refusal{"exfat_unsupported", s.mineF, "send_ffpkg_unsupported"}, refusal{"ffpkg_unsupported", s.mineF, "send_ffpkg_unsupported"},
		refusal{"invalid", s.mineF, "send_invalid_ffpkg"})
	for _, c := range cases {
		t.Setenv(fakecore.SendFailEnv, c.code)
		rec := newRecorder()
		sum := (&Runner{Core: os.Args[0], OnItem: rec.item}).Run(context.Background(), PlanSend([]Item{c.item}, o), o)
		if state, detail := rec.last(0); state != StateError || detail != c.want || sum.Failed != 1 {
			t.Errorf("%s of a %s: %s %q", c.code, c.item.Kind, state, detail)
		}
	}
}
