// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DeLFuS77/maxpack/gui/internal/fakecore"
)

// A game of Convert says in a report what it became (its To); a game of another section says nothing of it. Its row
// for the compatibility list follows its own To, whatever the Convert all to value the report has as its Mode.
func TestReportTo(t *testing.T) {
	useSettings(t, t.TempDir())
	t.Setenv(fakecore.Env, "info")
	t.Setenv(fakecore.InfoEnv, filepath.Join(t.TempDir(), "none.json"))
	a := &App{core: os.Args[0]}
	text := a.reportText(ReportRequest{Section: "convert", Mode: "exfat", Games: []ReportGame{
		{Kind: "folder", OriginalSize: 8 << 30, OutSize: 2 << 30, Volumes: 1, State: "ok", To: "p5z"},
		{Kind: "folder", OriginalSize: 8 << 30},
	}})
	first, second := strings.Index(text, "\nGame 1\n"), strings.Index(text, "\nGame 2\n")
	rows := strings.Index(text, "\nRows for the compatibility list")
	if first < 0 || second < first || rows < second {
		t.Fatalf("%s", text)
	}
	games := []string{"", text[first:second], text[second:rows]}
	if !strings.Contains(games[1], "\nTo: p5z\n") {
		t.Errorf("the first game does not say its To:\n%s", games[1])
	}
	if strings.Contains(games[2], "To:") {
		t.Errorf("the second game says a To:\n%s", games[2])
	}
	if !strings.Contains(text, "| 8.0 → 2.0 GiB (−75 %) | p5z | 1 |") {
		t.Errorf("no row for the .p5z made:\n%s", text)
	}
}

// The Settings line of a report says each mode a queue of Convert can have in words, never its code.
func TestReportModeWords(t *testing.T) {
	useSettings(t, t.TempDir())
	t.Setenv(fakecore.Env, "info")
	t.Setenv(fakecore.InfoEnv, filepath.Join(t.TempDir(), "none.json"))
	a := &App{core: os.Args[0]}
	for _, mode := range []string{"exfat", "p5z", "folder", "original", "console", "convert", "per_row"} {
		text := a.reportText(ReportRequest{Section: "convert", Mode: mode})
		if words := modeWords[mode]; words == "" || !strings.Contains(text, "\nSettings: "+words+", level ") {
			t.Errorf("%s: %q\n%s", mode, words, text)
		}
	}
}

// A game made as an .ffpkg says its To in a queue of Convert, and the words of the modes of an .ffpkg are there.
func TestReportFfpkg(t *testing.T) {
	useSettings(t, t.TempDir())
	t.Setenv(fakecore.Env, "info")
	t.Setenv(fakecore.InfoEnv, filepath.Join(t.TempDir(), "none.json"))
	a := &App{core: os.Args[0]}
	text := a.reportText(ReportRequest{Section: "convert", Mode: "per_row", Games: []ReportGame{
		{Kind: "folder", OriginalSize: 8 << 30, OutSize: 2 << 30, Volumes: 1, State: "ok", To: "ffpkg"},
	}})
	if !strings.Contains(text, "\nTo: ffpkg\n") {
		t.Errorf("no To:\n%s", text)
	}
	for mode, want := range map[string]string{"ffpkg": "UFS2 image (.ffpkg)", "convert_ffpkg": "to a UFS2 image (.ffpkg), its packs copied",
		"convert": "to an exFAT image (.exfat), its packs copied"} {
		if modeWords[mode] != want {
			t.Errorf("%s: %q, want %q", mode, modeWords[mode], want)
		}
		if text := a.reportText(ReportRequest{Section: "convert", Mode: mode}); !strings.Contains(text, "\nSettings: "+want+", level ") {
			t.Errorf("%s:\n%s", mode, text)
		}
	}
}

// A game made as an .ffpfs or an .ffpfsc says its To in a queue of Convert, and the words of the PFS modes are there.
func TestReportPfs(t *testing.T) {
	useSettings(t, t.TempDir())
	t.Setenv(fakecore.Env, "info")
	t.Setenv(fakecore.InfoEnv, filepath.Join(t.TempDir(), "none.json"))
	a := &App{core: os.Args[0]}
	text := a.reportText(ReportRequest{Section: "convert", Mode: "per_row", Games: []ReportGame{
		{Kind: "folder", OriginalSize: 8 << 30, OutSize: 2 << 30, Volumes: 1, State: "ok", To: "ffpfs"},
		{Kind: "p5z", OriginalSize: 8 << 30, OutSize: 3 << 30, Volumes: 1, State: "ok", To: "ffpfsc"},
	}})
	for _, to := range []string{"ffpfs", "ffpfsc"} {
		if !strings.Contains(text, "\nTo: "+to+"\n") {
			t.Errorf("no To: %s:\n%s", to, text)
		}
	}
	for mode, want := range map[string]string{"ffpfs": "PFS image (.ffpfs)", "convert_ffpfs": "to a PFS image (.ffpfs), its packs copied",
		"ffpfsc": "compressed PFS container (.ffpfsc) of the game's own files"} {
		if modeWords[mode] != want {
			t.Errorf("%s: %q, want %q", mode, modeWords[mode], want)
		}
		if text := a.reportText(ReportRequest{Section: "convert", Mode: mode}); !strings.Contains(text, "\nSettings: "+want+", level ") {
			t.Errorf("%s:\n%s", mode, text)
		}
	}
}
