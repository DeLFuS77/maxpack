// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DeLFuS77/maxpack/gui/internal/fakecore"
)

// The page learns whether the engine compares two .p5z; an engine of another version does not.
func TestSetupCanCompare(t *testing.T) {
	useSettings(t, t.TempDir())
	t.Setenv("MAXPACK_CORE", os.Args[0])
	t.Setenv(fakecore.Env, "exfat")
	if setup := (&App{}).Setup(); !setup.CanCompare || setup.CoreError != "" {
		t.Errorf("with compare: %+v", setup)
	}
	t.Setenv(fakecore.CompareEnv, "0")
	if setup := (&App{}).Setup(); setup.CanCompare || setup.CoreError != "" || setup.CoreOtherVersion {
		t.Errorf("without compare: %+v", setup)
	}
	t.Setenv(fakecore.CompareEnv, "")
	t.Setenv(fakecore.Env, "partial")
	if setup := (&App{}).Setup(); setup.CanCompare {
		t.Errorf("partial: %+v", setup)
	}
}

// Compare gives the engine's answer as it is, the one of two .p5z it could not compare too, and gives the
// engine the older one first.
func TestCompareGivesTheEngineAnswer(t *testing.T) {
	dir := t.TempDir()
	calls, answer := filepath.Join(dir, "calls"), filepath.Join(dir, "answer.json")
	t.Setenv(fakecore.Env, "exfat")
	t.Setenv(fakecore.CallsEnv, calls)
	t.Setenv(fakecore.CompareEnv, answer)
	a := &App{core: os.Args[0]}
	os.WriteFile(answer, []byte(`{"ok":true,"title_id":"PPSA00000","new_files":2,"files":[{"path":"a","status":"new"}]}`), 0o644)
	said, err := a.Compare(filepath.Join(dir, "v1.p5z"), filepath.Join(dir, "v2.p5z"))
	if err != nil || said["ok"] != true || said["new_files"] != float64(2) || len(said["files"].([]any)) != 1 {
		t.Fatalf("%v %v", said, err)
	}
	logged, _ := os.ReadFile(calls)
	if want := "compare\t" + filepath.Join(dir, "v1.p5z") + "\t" + filepath.Join(dir, "v2.p5z") + "\t--json"; strings.TrimSpace(string(logged)) != want {
		t.Fatalf("called with %q, want %q", logged, want)
	}
	os.WriteFile(answer, []byte(`{"ok":false,"error":"other_game","which":0,"message":"they are two games"}`), 0o644)
	said, err = a.Compare("x.p5z", "y.p5z")
	if err != nil || said["ok"] != false || said["error"] != "other_game" {
		t.Fatalf("%v %v", said, err)
	}
	// an engine that says nothing of them
	os.WriteFile(answer, []byte("not json"), 0o644)
	if said, err = a.Compare("x.p5z", "y.p5z"); err == nil {
		t.Fatalf("no error: %v", said)
	}
}

// Compare takes only .p5z: a dropped folder or image is not one of its games.
func TestExpandCompare(t *testing.T) {
	dir := t.TempDir()
	p5z, image := filepath.Join(dir, "a.p5z"), filepath.Join(dir, "b.exfat")
	os.WriteFile(p5z, []byte("x"), 0o644)
	os.WriteFile(image, []byte("x"), 0o644)
	os.MkdirAll(filepath.Join(dir, "dump", "sce_sys"), 0o755)
	os.WriteFile(filepath.Join(dir, "dump", "sce_sys", "param.json"), []byte("{}"), 0o644)
	got := (&App{}).Expand([]string{p5z, image, filepath.Join(dir, "dump")}, "compare")
	if len(got) != 1 || got[0] != p5z {
		t.Fatalf("%v", got)
	}
	if got := (&App{}).Expand([]string{dir}, "compare"); len(got) != 1 || got[0] != p5z {
		t.Fatalf("folder: %v", got)
	}
}

// With the real engine: two .p5z of the same game are the same file by file.
func TestCompareRealEngine(t *testing.T) {
	engine, fixtures := needCore(t)
	dir := t.TempDir()
	one, two := filepath.Join(dir, "one.p5z"), filepath.Join(dir, "two.p5z")
	for _, out := range []string{one, two} {
		if b, err := exec.Command(engine, "pack", filepath.Join(fixtures, "basic.exfat"), "-o", out, "--p5z", "--level", "1").CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	said, err := (&App{core: engine}).Compare(one, two)
	if err != nil || said["ok"] != true || said["same_files"].(float64) == 0 || len(said["files"].([]any)) != 0 {
		t.Fatalf("%v %v", said, err)
	}
	said, err = (&App{core: engine}).Compare(one, dir)
	if err != nil || said["ok"] != false || said["error"] != "not_p5z" || said["which"] != float64(2) {
		t.Fatalf("%v %v", said, err)
	}
}
