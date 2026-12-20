// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// savesImportChecks runs in node over the folder of the page (as savesRegionChecks): what the page says of an import
// (savesimport.go), and where the list puts the copies it made. One line for each wrong answer. argv: the folder.
const savesImportChecks = `
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const dir = process.argv[1];
const element = () => ({ replaceChildren() {}, append() {}, classList: { toggle() {}, add() {}, remove() {} }, style: {},
  dataset: {}, content: { firstElementChild: { cloneNode: () => element() } }, querySelector: () => element() });
const context = { navigator: {}, console, Promise };
context.window = context;
context.document = { readyState: "loading", addEventListener() {}, getElementById: () => element(), querySelectorAll: () => [], querySelector: () => element() };
vm.createContext(context);
let source = "";
for (const name of ["i18n/base.js", "i18n/en.js", "app.js"]) source += fs.readFileSync(path.join(dir, name), "utf8") + "\n;\n";
vm.runInContext(source, context);
console.log(vm.runInContext(` + "`" + `(() => {
  const problems = [];
  const same = (what, got, want) => { if (JSON.stringify(got) !== JSON.stringify(want)) problems.push(what + ": " + JSON.stringify(got) + ", want " + JSON.stringify(want)); };
  const made = "Saves added: 2", there = "That save was already here.", nothing = "There is no save in that file.";
  const sealed = "Some saves in it are still locked by the console that made them: MaxPack cannot open those yet.";
  const left = "Some saves in it could not be read.";
  same("two made", savesImportText({ error: "", names: ["a", "b"], made: 2, skipped: [] }), made);
  same("already here", savesImportText({ error: "", names: ["a"], made: 0, skipped: [] }), there);
  same("one made, one already here", savesImportText({ error: "", names: ["a", "b"], made: 1, skipped: [] }), "Saves added: 1 " + there);
  // what is dropped on the section: a backup goes up to the console, a zip is taken in, the rest is told
  same("dropped", savesDropPlan(["C:/a/x.mpsave", "C:/a/friend.ZIP", "C:/a/photo.jpg", "C:/a/y.zip"]), { upload: ["C:/a/x.mpsave"], take: ["C:/a/friend.ZIP", "C:/a/y.zip"], other: 1 });
  same("nothing dropped", savesDropPlan(null), { upload: [], take: [], other: 0 });
  // the list opens on the game of a save just added once it has it, and then stays where the user goes
  saves.selected = "PPSA00001"; saves.wanted = "PPSA00002";
  same("not in the list yet", [savesWanted([{ tid: "PPSA00001" }]), saves.wanted], ["PPSA00001", "PPSA00002"]);
  same("in the list", [savesWanted([{ tid: "PPSA00001" }, { tid: "PPSA00002" }]), saves.wanted], ["PPSA00002", ""]);
  saves.selected = "PPSA00001";
  same("asked no more", savesWanted([{ tid: "PPSA00001" }, { tid: "PPSA00002" }]), "PPSA00001");
  same("no save", savesImportText({ error: "nothing", names: [], made: 0, skipped: [] }), nothing);
  // a sealed save is never dropped without a word, with others made or alone
  same("made and sealed", savesImportText({ error: "", names: ["a", "b"], made: 2, skipped: [{ name: "x", why: "encrypted" }] }), made + " " + sealed);
  same("only sealed", savesImportText({ error: "", names: [], made: 0, skipped: [{ name: "x", why: "encrypted" }] }), sealed);
  same("sealed and unread", savesImportText({ error: "", names: [], made: 0, skipped: [{ name: "x", why: "encrypted" }, { name: "y", why: "unknown_game" }] }), sealed + " " + left);
  same("no zip", savesImportText({ error: "bad_backup", message: "zip: not a valid zip file" }), savesErrorText("bad_backup", "", "zip: not a valid zip file"));
  if (!savesImportText({ error: "io", message: "disk" }).includes("disk")) problems.push("an error of the disk does not say what it was");
  // an error part of the way: what was made before it is said too
  const part = savesImportText({ error: "io", message: "disk", names: ["a"], made: 1, skipped: [] });
  if (!part.startsWith("Saves added: 1. ") || !part.includes("disk")) problems.push("an error after one copy says " + JSON.stringify(part));

  // the copies of an import are of a user this console does not have: they are listed under their game all the
  // same, as one copy of this PC (they are named at one time)
  const files = ["PPSA07642_SAVEFILE00_0a0b0c0d_20261213-101500_o.mpsave", "PPSA07642_PROFILE_0a0b0c0d_20261213-101500_o.mpsave",
    "CUSA00002_Slot-3_00000000_20261213-101500_o.mpsave"].map(name => ({ name, path: "C:/saves/" + name, size: 10, mtime: 1 }));
  const pc = savesFileGroups(files, new Map());
  same("games of the files", pc.games.map(g => g.tid).sort(), ["CUSA00002", "PPSA07642"]);
  same("none left out", pc.other, []);
  const copies = savesAllCopies(null, pc.games.find(g => g.tid === "PPSA07642"));
  same("one copy of the two saves", copies.map(c => [c.kind, c.uid, c.pc, c.console, c.items.map(i => i.dir)]), [["o", "0a0b0c0d", true, false, ["PROFILE", "SAVEFILE00"]]]);
  // and the console's saves of that game, of her own user, may take it
  const users = [{ uid: "10000001", saves: [{ title_id: "PPSA07642", dir: "SAVEFILE00", size: 100 }, { title_id: "PPSA03396", dir: "SAVEFILE00", size: 100 }] }];
  same("games it may go into", savesRestoreGames(users, savesSlotOf(files[0].name)).map(g => g[0]), ["PPSA07642", "PPSA03396"]);
  // put on the console, the friend's copy is still under her game: her save of the same name can take it, so the
  // game's page offers Restore, into her own save; an exact copy of another user stays apart (it goes nowhere here)
  const mine = [{ title_id: "PPSA07642", dir: "SAVEFILE00", size: 100, main_title: "Game" }, { title_id: "PPSA07642", dir: "PROFILE", size: 100, main_title: "Game" }];
  const up = [{ name: files[0].name, size: 10, mtime: 500, drive: "internal" }, { name: files[1].name, size: 10, mtime: 500, drive: "internal" },
    { name: "PPSA07642_SAVEFILE00_10000001_20261213-101400_o.mpsave", size: 10, mtime: 480, drive: "internal" },
    { name: "PPSA07642_SAVEFILE00_0a0b0c0d_20261213-101500_x.mpsave", size: 10, mtime: 500, drive: "internal" }];
  const groups = savesGroups(mine, up, "10000001", new Map());
  const game = groups.games.find(g => g.tid === "PPSA07642");
  same("an exact copy of another user is apart", groups.loose.map(b => b.name), [up[3].name]);
  const onBoth = savesAllCopies(game, pc.games.find(g => g.tid === "PPSA07642"));
  // her own copy made a minute before is another copy, never one with the friend's
  same("the copies of the game", onBoth.map(c => [c.uid, c.console, c.pc, c.items.map(i => i.dir).sort()]),
    [["0a0b0c0d", true, true, ["PROFILE", "SAVEFILE00"]], ["10000001", true, false, ["SAVEFILE00"]]]);
  const hers = [{ uid: "10000001", saves: mine }];
  same("Restore puts it into her own saves", savesPlanFor(onBoth[0].backups, hers, "PPSA07642", "10000001").map(x => x.dir).sort(), ["PROFILE", "SAVEFILE00"]);
  return problems.join("\\n");
})()` + "`" + `, context));
`

func TestPageSavesImport(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node: the page's script cannot be run")
	}
	out, err := exec.Command(node, "-e", savesImportChecks, "frontend").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, problem := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if problem != "" {
			t.Error(problem)
		}
	}
}

// TestPageSavesImportWired: the page has the button, the script answers it, and every language says its texts.
func TestPageSavesImportWired(t *testing.T) {
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join("frontend", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if !strings.Contains(read("index.html"), `<button id="saves-import" data-t="savesImport"></button>`) {
		t.Error("the page has no button to add a save from someone else")
	}
	if !strings.Contains(read("app.js"), `$("saves-import").addEventListener("click", savesImport);`) {
		t.Error("the script does not answer the button")
	}
	for _, code := range []string{"en", "es", "fr", "de", "it", "pt", "ru", "ja", "ko", "zh", "ar"} {
		text := read("i18n/" + code + ".js")
		for _, key := range []string{"savesImport", "savesImported", "savesImportThere", "savesImportSealed", "savesImportLeft", "savesImportNothing"} {
			if !strings.Contains(text, "\n  "+key+": \"") {
				t.Errorf("%s does not say %s", code, key)
			}
		}
	}
}
