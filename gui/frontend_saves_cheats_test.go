// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os/exec"
	"strings"
	"testing"
)

// savesCheatsChecks runs in node over the folder of the page (as savesRegionChecks): it loads the page's script with
// no window, opens the cheats dialog of a copy with a stand-in for the Go side, presses Find Apollo's cheats, and
// tells what the dialog did. One line for each wrong answer. argv: the folder.
const savesCheatsChecks = `
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const dir = process.argv[1];
const made = {};
const element = id => ({ id, hidden: false, disabled: false, children: [], closed: "", style: {}, dataset: {}, classList: { toggle() {}, add() {}, remove() {} },
  replaceChildren(...c) { this.children = c; }, append(...c) { this.children.push(...c); }, close(v) { this.closed = v; },
  addEventListener() {}, querySelector: () => element(""), content: { firstElementChild: { cloneNode: () => element("") } } });
const byId = id => made[id] || (made[id] = element(id));
const context = { navigator: {}, console, Promise, setTimeout: () => 0, clearTimeout() {} };
context.window = context;
context.document = { readyState: "loading", addEventListener() {}, getElementById: byId, querySelectorAll: () => [], querySelector: () => element(""),
  createElement: () => element("") };
vm.createContext(context);
let source = "";
for (const name of ["i18n/base.js", "i18n/en.js", "app.js"]) source += fs.readFileSync(path.join(dir, name), "utf8") + "\n;\n";
vm.runInContext(source, context);
context.byId = byId;
vm.runInContext(` + "`" + `(async () => {
  const problems = [];
  const same = (what, got, want) => { if (JSON.stringify(got) !== JSON.stringify(want)) problems.push(what + ": " + JSON.stringify(got) + ", want " + JSON.stringify(want)); };
  const cheat = (index, name, required) => ({ index, name, required: !!required, default: false, applicable: true, why: "", detail: "" });
  const required = [cheat(0, "Decrypt (Required)", true), cheat(1, "Encrypt (Required)", true)];
  const some = [cheat(0, "Gold (PS4, not confirmed)"), cheat(1, "Update MD5 Hash (Required)", true)];
  const own = [cheat(0, "My gold")];
  const f = { path: "C:/saves/copy_o.mpsave" };
  // what is said while a dialog is open goes inside it (a dialog covers the page, its backdrop included), else in the page
  const dialog = Object.assign(byId("some-dialog"), { matches: () => true, contains: () => false });
  document.body = byId("body");
  document.querySelectorAll = () => [dialog];
  toast("said");
  same("said over a dialog", [dialog.children.map(c => c.id), byId("body").children.length], [["toast"], 0]);
  document.querySelectorAll = () => [];
  toast("said");
  same("said in the page", byId("body").children.map(c => c.id), ["toast"]);
  // names as the dialog says them: what MaxPack wrote in them is in the person's language, the rest is the cheat's own
  same("names", [cheat(0, "Gold (PS4, not confirmed)"), cheat(0, "Gold (community, unchecked)"), cheat(0, "Update MD5 Hash (Required)", true),
    cheat(0, "Checksum found by MaxPack (Required)", true), cheat(0, "Gold (x2)"), cheat(0, "(Required)", true), cheat(0, "Gold (Required)")].map(cheatName),
    ["Gold (" + t("savesMark_ps4_unconfirmed") + ")", "Gold (" + t("savesMark_community") + ")", "Update MD5 Hash", t("savesCheatFoundSum"), "Gold (x2)", "(Required)", "Gold (Required)"]);
  // one opening of the dialog: what the Go side has before and after the fetch, and what the fetch answers; the
  // dialog is left open until the button was pressed, then cancelled
  const run = async (tid, has, before, after, fetched) => {
    const said = [], calls = [];
    let list = before, pressed = null;
    window.go = { main: { App: {
      SavesCheatApolloHas: id => has,
      SavesCheats: id => { if (list instanceof Error) throw list; return list; },
      SavesCheatApolloFor: (id, copy) => { calls.push([id, copy]); if (fetched instanceof Error) throw fetched; list = after; return fetched; },
      SavesCheatApply: () => { calls.push("apply"); return ""; },
    } } };
    toast = text => said.push(text);
    let asked = 0;
    ask = async () => { asked++; const b = byId("saves-cheats-apollo"); pressed = { hidden: b.hidden }; if (!b.hidden) await b.onclick(); return "cancel"; };
    for (const id of ["saves-cheats-apollo", "saves-cheats-dialog", "saves-cheats-list", "saves-cheats-none"]) Object.assign(byId(id), { hidden: false, disabled: false, closed: "", children: [] });
    await savesCheatsFor(f, { tid, kind: "o" });
    return { said, calls, asked, shownAtOpen: pressed ? !pressed.hidden : null, hiddenAfter: byId("saves-cheats-apollo").hidden,
      disabled: byId("saves-cheats-apollo").disabled, closed: byId("saves-cheats-dialog").closed, listed: byId("saves-cheats-list").children.length };
  };

  // a PS5 game with no cheats yet whose PS4 version Apollo may have: the button is there; pressed, the cheats found
  // are listed, and there is no more to fetch
  let r = await run("PPSA01970", true, [], some, "PPSA01970");
  same("PS5, cheats found", [r.asked, r.shownAtOpen, r.calls, r.hiddenAfter, r.listed, r.closed, r.said],
    [1, true, [["PPSA01970", "C:/saves/copy_o.mpsave"]], true, 2, "", [t("savesCheatApolloDone") + " PPSA01970"]]);
  // only the lines that open and sign its saves came: nothing to tick, the dialog closes and says so
  r = await run("PPSA07642", true, [], required, "PPSA07642");
  same("PS5, only required lines", [r.closed, r.said], ["cancel", [t("savesCheatsNone")]]);
  // the files found do not fit, or cannot be checked: said in words, the button stays for another try
  for (const code of ["apollo_unfit", "apollo_unsure", "apollo_none"]) {
    r = await run("PPSA01970", true, [], [], new Error("cheat:" + code + ":PPSA01970"));
    same("PS5, " + code, [r.said, r.hiddenAfter, r.disabled, r.listed, r.closed], [[t("savesCE_" + code) + " (PPSA01970)"], false, false, 0, ""]);
    if (!t("savesCE_" + code)) problems.push("no text for " + code);
  }
  // a PS5 game that has its cheats: nothing more to fetch
  r = await run("PPSA01970", true, some, some, "PPSA01970");
  same("PS5 with cheats", [r.asked, r.shownAtOpen, r.calls, r.listed], [1, false, [], 2]);
  // a PS5 game with only cheats the person made: Apollo's are still offered, and come beside them
  r = await run("PPSA01970", true, own, own.concat(some.map((c, i) => Object.assign({}, c, { index: i + 1 }))), "PPSA01970");
  same("PS5 with its own cheats only", [r.shownAtOpen, r.calls.length, r.hiddenAfter, r.listed], [true, 1, true, 3]);
  // the cheats were added but the list cannot be read again: it is said, and nothing is closed nor emptied
  r = await run("PPSA01970", true, [], new Error("the list cannot be read"), "PPSA01970");
  same("PS5, added but not listed again", [r.said, r.closed, r.hiddenAfter], [[t("savesCheatApolloDone") + " PPSA01970"], "", false]);
  // Apollo had nothing new and the community's quick codes came: said as theirs
  const theirs = [cheat(0, "Max Gold - Someone (community, unchecked)")];
  r = await run("PPSA01970", true, [], theirs, "PPSA01970");
  same("PS5, the community's codes", [r.said, r.hiddenAfter, r.listed], [[t("savesCheatCommunityDone") + " PPSA01970"], true, 1]);
  if (!t("savesCheatCommunityDone")) problems.push("no text for the community's codes");
  // a PS5 game whose only lines are the checksum MaxPack found: Apollo's cheats are still offered
  const found = [cheat(0, "Checksum found by MaxPack (Required)", true)];
  r = await run("PPSA01970", true, found, found.concat([cheat(1, "Gold (PS4, not confirmed)")]), "PPSA01970");
  same("PS5 with the checksum MaxPack found alone", [r.asked, r.shownAtOpen, r.calls.length, r.listed], [1, true, 1, 2]);
  // and with a cheat the person made beside it
  r = await run("PPSA01970", true, found.concat([cheat(1, "My gold")]), found.concat([cheat(1, "My gold")]), "");
  same("PS5 with the found checksum and its own cheat", [r.asked, r.shownAtOpen], [1, true]);
  // with only the required lines there is nothing to tick, and no dialog
  r = await run("PPSA07642", true, required, required, "");
  same("PS5 with only required lines", [r.asked, r.said], [0, [t("savesCheatsNone")]]);
  // a PS5 game Apollo has nothing for, and no cheats: no dialog
  r = await run("PPSA05103", false, [], [], "");
  same("PS5, nothing anywhere", [r.asked, r.said], [0, [t("savesCheatsNone")]]);
  // a PS4 game: the button stays after a fetch (the collection may have more later)
  r = await run("CUSA11260", true, [], some, "CUSA11260");
  same("PS4, cheats found", [r.shownAtOpen, r.hiddenAfter, r.listed, r.said], [true, false, 2, [t("savesCheatApolloDone") + " CUSA11260"]]);
  console.log(problems.join("\\n"));
})()` + "`" + `, context).catch(error => console.log("the checks failed: " + (error && error.stack || error)));
`

func TestPageSavesCheatsDialog(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node: the page's script cannot be run")
	}
	out, err := exec.Command(node, "-e", savesCheatsChecks, "frontend").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, problem := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if problem != "" {
			t.Error(problem)
		}
	}
}
