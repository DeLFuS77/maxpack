// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os/exec"
	"strings"
	"testing"
)

// savesRegionChecks runs in node over the folder of the page (as runtimeChecks): it loads the page's script with no
// window and asks its Saves section which games and saves a backup may be restored into, and which title id a save
// may be converted to. One line for each wrong answer. argv: the folder.
const savesRegionChecks = `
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
  const save = (title_id, dir, more) => Object.assign({ title_id, dir, size: 100, main_title: "Game " + title_id }, more);
  const users = [
    { uid: "10000001", saves: [save("PPSA07642", "SAVEFILE00"), save("PPSA07642", "SAVEFILE0P"), save("PPSA07642", "sce_bu_SAVEFILE00"),
      save("PPSA03396", "SAVEFILE00"), save("PPSA11111", "BROKEN", { broken: true }), save("PPSA22222", "NOIMAGE", { size: null }),
      save("CUSA00001", "PS4SAVE", { ps4: true })] },
    { uid: "10000002", saves: [save("PPSA07642", "SAVEFILE00"), save("PPSA44444", "OTHER")] },
  ];
  const open = savesSlotOf("PPSA07642_SAVEFILE00_10000001_20261209-101500_o.mpsave");
  const exact = savesSlotOf("PPSA07642_SAVEFILE00_10000001_20261209-101500_x.mpsave");

  // the games: the backup's own first, then the other PS5 games with a save that can take it; never a PS4 one, a
  // broken save's or one with no image
  same("games of an open backup", savesRestoreGames(users, open).map(g => g[0]), ["PPSA07642", "PPSA03396", "PPSA44444"]);
  same("their names", savesRestoreGames(users, open)[1], ["PPSA03396", "PPSA03396 · Game PPSA03396"]);
  // an exact backup goes only into its own save: no other game
  same("games of an exact backup", savesRestoreGames(users, exact).map(g => g[0]), ["PPSA07642"]);
  // a PS4 backup: only PS4 games
  const ps4 = savesSlotOf("CUSA00002_PS4SAVE_10000001_20261209-101500_o.mpsave");
  same("games of a PS4 backup", savesRestoreGames(users, ps4).map(g => g[0]), ["CUSA00001"]);
  // a backup of a game with no save here, and no other game either
  same("no game at all", savesRestoreGames([{ uid: "10000001", saves: [] }], open), []);
  // the backup's own game is not on the console: the others are still offered
  const gone = savesSlotOf("PPSA99999_SAVEFILE00_10000001_20261209-101500_o.mpsave");
  same("games when its own is gone", savesRestoreGames(users, gone).map(g => g[0]), ["PPSA03396", "PPSA07642", "PPSA44444"]);

  // what the dialog opens on: the backup's own game; with that one gone, no game at all until the user chooses one
  // (another game is never the one already chosen)
  same("opens on its own game", savesRestoreChoice(savesRestoreGames(users, open), open), { items: savesRestoreGames(users, open), value: "PPSA07642" });
  const choice = savesRestoreChoice(savesRestoreGames(users, gone), gone);
  same("opens on no game when its own is gone", [choice.value, choice.items[0][0], choice.items.length], ["", "", 4]);
  same("nothing to restore into yet", [savesRestoreReady("", "10000001", "SAVEFILE00"), savesRestoreReady("PPSA03396", "", ""), savesRestoreReady("PPSA03396", "10000001", "SAVEFILE00")], [false, false, true]);

  // the saves of a game of a user that may take it
  same("targets, same game", savesRestoreTargets(users, open, "PPSA07642", "10000001"), ["SAVEFILE00", "SAVEFILE0P"]);
  same("targets, other game", savesRestoreTargets(users, open, "PPSA03396", "10000001"), ["SAVEFILE00"]);
  same("targets, other game, a user without it", savesRestoreTargets(users, open, "PPSA03396", "10000002"), []);
  same("targets of an exact backup", savesRestoreTargets(users, exact, "PPSA07642", "10000001"), ["SAVEFILE00"]);
  same("targets of an exact backup, another user", savesRestoreTargets(users, exact, "PPSA07642", "10000002"), []);
  same("targets of an exact backup, another game", savesRestoreTargets(users, exact, "PPSA03396", "10000001"), []);

  // a title id a PS5 save may be converted to
  for (const [from, to, want] of [["PPSA07642", "PPSA03396", true], ["PPSA07642", " ppsa03396 ", true], ["PPSA07642", "PPSA07642", false],
    ["PPSA07642", "CUSA03396", false], ["PPSA07642", "PPSA0339", false], ["PPSA07642", "", false], ["PPSA07642", "PPSA033967", false],
    ["CUSA00001", "CUSA00002", false], ["PPSA07642", "PLAS12345", false], ["PPSA07642", "NPXS20001", false], ["PLAS12345", "PPSA07642", false]]) {
    same("convert " + from + " to " + JSON.stringify(to), savesConvertOk(from, to), want);
  }
  // the ids offered: the other PS5 games seen on the console, each once
  same("ids offered", savesConvertIds(users, "PPSA07642"), ["PPSA03396", "PPSA11111", "PPSA22222", "PPSA44444"]);
  return problems.join("\\n");
})()` + "`" + `, context));
`

// TestPageSavesRegion: a backup for another user is offered the saves of the other games of its console family (the
// same game of another region has another title id), an exact one only its own save; and a save is converted only
// to another PS5 title id.
func TestPageSavesRegion(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node: the page's script cannot be run")
	}
	out, err := exec.Command(node, "-e", savesRegionChecks, "frontend").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, problem := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if problem != "" {
			t.Error(problem)
		}
	}
}
