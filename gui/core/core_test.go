// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/DeLFuS77/maxpack/gui/internal/fakecore"
)

// needCore gives the engine and the fixtures of the environment, or skips the test.
func needCore(t *testing.T) (core, fixtures string) {
	t.Helper()
	core, fixtures = os.Getenv("MAXPACK_CORE"), os.Getenv("MP_FIXTURES")
	if core == "" || fixtures == "" {
		t.Skip("MAXPACK_CORE and MP_FIXTURES are missing: the engine and the test images are needed")
	}
	return core, fixtures
}

func TestRunProgressAndResult(t *testing.T) {
	core, fixtures := needCore(t)
	out := filepath.Join(t.TempDir(), "x.p5z")
	progress := 0
	result, code, err := Run(context.Background(), core,
		[]string{"pack", filepath.Join(fixtures, "basic.exfat"), "-o", out, "--p5z"},
		func(e Event) {
			if e.Kind == "progress" {
				progress++
			}
		})
	if err != nil {
		t.Fatal(err)
	}
	if code != 0 || result.Kind != "result" || result.Raw["ok"] != true {
		t.Fatalf("code %d, result %+v", code, result)
	}
	if progress == 0 {
		t.Fatal("no progress event arrived")
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatal(err)
	}
}

func TestRunCancel(t *testing.T) {
	core, fixtures := needCore(t)
	out := filepath.Join(t.TempDir(), "x.p5z")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result, code, err := Run(ctx, core,
		[]string{"pack", filepath.Join(fixtures, "basic.exfat"), "-o", out, "--p5z"},
		func(e Event) {
			if e.Kind == "progress" {
				cancel()
			}
		})
	if err != nil {
		t.Fatal(err)
	}
	if code != 130 || result.Raw["error"] != "cancelled" {
		t.Fatalf("code %d, result %+v", code, result)
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("the half-written .p5z was left")
	}
}

func TestLocateMissing(t *testing.T) {
	t.Setenv("MAXPACK_CORE", filepath.Join(t.TempDir(), "no-existe.exe"))
	_, err := Locate()
	if err == nil || !strings.Contains(err.Error(), "maxpack-core") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestVersionInfoIcon(t *testing.T) {
	core, fixtures := needCore(t)
	version, err := Version(core)
	if err != nil || !strings.HasPrefix(version, "maxpack ") {
		t.Fatalf("version %q, %v", version, err)
	}
	pack := filepath.Join(t.TempDir(), "x.p5z")
	if _, code, err := Run(context.Background(), core, []string{"pack", filepath.Join(fixtures, "basic.exfat"), "-o", pack, "--p5z"}, nil); err != nil || code != 0 {
		t.Fatalf("pack: %d, %v", code, err)
	}
	if info, err := Info(core, pack); err != nil || len(info) == 0 {
		t.Fatalf("info: %v, %v", info, err)
	}
	// the test dump has no icon: Icon says so with an error
	if err := Icon(core, pack, filepath.Join(t.TempDir(), "i.png")); err == nil {
		t.Log("the dump has an icon")
	}
}

// TestMain lets the test binary act as an engine (see fakecore).
func TestMain(m *testing.M) {
	fakecore.Main()
	os.Exit(m.Run())
}

func TestRunKillsStubbornCore(t *testing.T) {
	t.Setenv(fakecore.Env, "stubborn")
	old := CancelGrace
	CancelGrace = 300 * time.Millisecond
	defer func() { CancelGrace = old }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	begin := time.Now()
	result, code, err := Run(ctx, os.Args[0], []string{"pack"}, func(e Event) { cancel() })
	if err != nil {
		t.Fatal(err)
	}
	if code != 130 || result.Raw["error"] != "cancelled" || result.Raw["ok"] != false {
		t.Fatalf("code %d, result %+v", code, result)
	}
	if time.Since(begin) > 5*time.Second {
		t.Fatalf("took %v", time.Since(begin))
	}
}

// CancelGrace is only for an engine that hangs: one that cancels a batch of 32 MiB zstd 19 frames
// on each thread, or takes away a big output from a slow USB, takes well over 5 s, and killing it
// then leaves its output half written.
func TestCancelGraceIsForAHungEngine(t *testing.T) {
	if CancelGrace < 2*time.Minute {
		t.Fatalf("CancelGrace = %v: an engine still cleaning up would be killed", CancelGrace)
	}
}

// A queue stopped because the window closes asks the engine to cancel and closes its input, but
// does not kill it, however long it takes: it takes away what it wrote on its own, even once the
// window is gone.
func TestRunClosingLeavesTheEngineToCleanUp(t *testing.T) {
	t.Setenv(fakecore.Env, "writes-slow-clean")
	t.Setenv("MP_FAKE_CLEAN_MS", "800")
	old := CancelGrace
	CancelGrace = 100 * time.Millisecond
	defer func() { CancelGrace = old }()
	out := filepath.Join(t.TempDir(), "x.p5z")
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	result, code, err := Run(ctx, os.Args[0], []string{"pack", "juego", "-o", out, "--p5z"}, func(e Event) { cancel(ErrClosing) })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(out + ".cleaned"); err != nil || code != 130 || result.Raw["error"] != "cancelled" {
		t.Fatalf("the engine did not end on its own: code %d, %+v, %v", code, result.Raw, err)
	}
	if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the output is still there: %v", err)
	}
}

func TestCapabilities(t *testing.T) {
	core, _ := needCore(t)
	missing, err := Missing(core)
	if err != nil || len(missing) != 0 {
		t.Fatalf("this version's engine: missing %v, %v", missing, err)
	}
	can, err := Capabilities(core)
	if err != nil || !can["ffpkg"] {
		t.Fatalf("this version's engine does not say ffpkg: %v, %v", can, err)
	}
	for _, key := range []string{"ffpfs", "ffpfsc", "send_ffpfs", "send_ffpfsc"} {
		if !can[key] {
			t.Errorf("this version's engine does not say %s: %v", key, can)
		}
	}
}

// ffpfs and ffpfsc are optional, each on its own: leaving one out changes only it and misses nothing.
func TestCapabilitiesPfs(t *testing.T) {
	t.Setenv(fakecore.Env, "exfat")
	can, err := Capabilities(os.Args[0])
	if err != nil || !can["ffpfs"] || !can["ffpfsc"] || len(MissingOf(can)) != 0 {
		t.Fatalf("%v, %v", can, err)
	}
	t.Setenv(fakecore.FfpfsEnv, "0")
	can, err = Capabilities(os.Args[0])
	if err != nil || can["ffpfs"] || !can["ffpfsc"] || !can["ffpkg"] || len(MissingOf(can)) != 0 {
		t.Fatalf("without ffpfs: %v, %v", can, err)
	}
	if missing, err := Missing(os.Args[0]); err != nil || len(missing) != 0 {
		t.Fatalf("missing %v, %v", missing, err)
	}
	t.Setenv(fakecore.FfpfsEnv, "")
	t.Setenv(fakecore.FfpfscEnv, "0")
	can, err = Capabilities(os.Args[0])
	if err != nil || !can["ffpfs"] || can["ffpfsc"] || len(MissingOf(can)) != 0 {
		t.Fatalf("without ffpfsc: %v, %v", can, err)
	}
}

// ffpkg is optional: the engine that does not say it is not missing anything, and one of before
// --capabilities is an error from both.
func TestCapabilitiesOptional(t *testing.T) {
	t.Setenv(fakecore.Env, "exfat")
	can, err := Capabilities(os.Args[0])
	if err != nil || !can["ffpkg"] {
		t.Fatalf("%v, %v", can, err)
	}
	if missing, err := Missing(os.Args[0]); err != nil || len(missing) != 0 {
		t.Fatalf("missing %v, %v", missing, err)
	}
	t.Setenv(fakecore.FfpkgEnv, "0")
	can, err = Capabilities(os.Args[0])
	if err != nil || can["ffpkg"] {
		t.Fatalf("%v, %v", can, err)
	}
	if missing, err := Missing(os.Args[0]); err != nil || len(missing) != 0 {
		t.Fatalf("missing %v, %v", missing, err)
	}
	t.Setenv(fakecore.Env, "old")
	if _, err := Capabilities(os.Args[0]); err == nil {
		t.Fatal("Capabilities of an engine without --capabilities gives no error")
	}
	if _, err := Missing(os.Args[0]); err == nil {
		t.Fatal("Missing of an engine without --capabilities gives no error")
	}
}

// The fake engine says every key of Required (it copies the list: it cannot import core).
func TestFakeCapabilitiesMatchRequired(t *testing.T) {
	t.Setenv(fakecore.Env, "exfat")
	can, err := Capabilities(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, need := range Required {
		if !can[need] {
			t.Errorf("the fake engine does not say %s", need)
		}
	}
}

// An engine of another version: one of before --capabilities fails it, and one that lacks
// something says so.
func TestCapabilitiesOfAnotherVersion(t *testing.T) {
	t.Setenv(fakecore.Env, "old")
	if _, err := Missing(os.Args[0]); err == nil {
		t.Fatal("an engine without --capabilities gives no error")
	}
	t.Setenv(fakecore.Env, "partial")
	missing, err := Missing(os.Args[0])
	if err != nil || len(missing) == 0 {
		t.Fatalf("missing %v, %v", missing, err)
	}
	for _, m := range missing {
		if m == "progress_json" || m == "control_stdin" {
			t.Fatalf("%s does have it: %v", m, missing)
		}
	}
}

// What the engine says on stderr also goes where RunOptions.Stderr says, as it comes: the names an .exfat cannot
// hold, which its result only counts as bad_names.
func TestRunStderr(t *testing.T) {
	t.Setenv(fakecore.Env, "exfat")
	t.Setenv(fakecore.ExfatFailEnv, "bad_names")
	var buf bytes.Buffer
	out := filepath.Join(t.TempDir(), "x.exfat.maxpack-tmp")
	result, code, err := RunWith(context.Background(), os.Args[0], []string{"pack", "game", "-o", out, "--exfat"}, RunOptions{Stderr: &buf}, nil)
	if err != nil || code != 1 || result.Raw["error"] != "bad_names" {
		t.Fatalf("code %d, %+v, %v", code, result.Raw, err)
	}
	lines := 0
	for _, line := range strings.Split(buf.String(), "\n") {
		if strings.HasPrefix(line, "bad name: ") {
			lines++
		}
	}
	if lines != 3 {
		t.Errorf("%d lines of bad names in %q", lines, buf.String())
	}
	// a writer that refuses what it is given changes nothing of a run that ends well (its progress in words is on
	// stderr too)
	t.Setenv(fakecore.ExfatFailEnv, "")
	result, code, err = RunWith(context.Background(), os.Args[0], []string{"pack", "game", "-o", out, "--exfat"}, RunOptions{Stderr: refusing{}}, nil)
	if err != nil || code != 0 || result.Raw["ok"] != true {
		t.Errorf("with a writer that fails: code %d, %+v, %v", code, result.Raw, err)
	}
}

type refusing struct{}

func (refusing) Write([]byte) (int, error) { return 0, errors.New("refused") }

// With low priority the engine runs below the other programs, so the PC stays usable: below
// normal on Windows, nice 10 elsewhere. Without it, at the priority of the window.
func TestRunLowPriority(t *testing.T) {
	t.Setenv(fakecore.Env, "priority")
	for _, low := range []bool{false, true} {
		result, code, err := RunWith(context.Background(), os.Args[0], []string{"verify", "x"}, RunOptions{Low: low}, nil)
		if err != nil || code != 0 || result.Raw["ok"] != true {
			t.Fatalf("low=%v: code %d, %+v, %v", low, code, result.Raw, err)
		}
		got, _ := result.Raw["priority"].(string)
		if want := fakecore.NormalPriority(); !low && got != want {
			t.Errorf("without low priority the engine runs at %q, not %q", got, want)
		}
		if want := fakecore.LowPriority(); low && got != want {
			t.Errorf("with low priority the engine runs at %q, not %q", got, want)
		}
	}
}

// The engine's words of a failure, for a report: its last "error: " line, with no path of the user or name of a game.
func TestEngineError(t *testing.T) {
	stderr := "Copying the .p5z: 100.0 %\r\nerror: first\r\n" +
		"error: cannot open C:\\Users\\Ana Pérez\\Juegos\\Starfall Odyssey [PPSA10001].p5z: Access is denied; try again\r\n"
	if got, want := EngineError(stderr), "cannot open <file>.p5z: Access is denied, try again"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	for in, want := range map[string]string{
		"error: no such file: /home/ana/games/Starfall.p5z":                         "no such file: <file>.p5z",
		"error: the output .p5z already exists: \\\\?\\D:\\x\\Game.p5z.maxpack-tmp": "the output .p5z already exists: <file>.maxpack-tmp",
		"error: E:/PS5/Game (1)/eboot.bin is not a .p5z file":                       "<file>", // what follows a path goes with it
		"error: invalid ampr_emu.index: not under /app0/":                           "invalid ampr_emu.index: not under /app0/",
		"nothing wrong": "",
	} {
		if got := EngineError(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	long := EngineError("error: " + strings.Repeat("ñ", 400))
	if len(long) > engineErrorMax+len("…") || !strings.HasSuffix(long, "…") || !utf8.ValidString(long) {
		t.Errorf("cut: %d bytes, %q", len(long), long[len(long)-8:])
	}
}
