// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os/exec"
	"strings"
	"testing"
)

// savesPullChecks runs in node over the folder of the page (as savesCheatsChecks): it opens Find a value for a
// game's copies with a stand-in for the Go side, searches, and saves. One line for each wrong answer. argv: the folder.
const savesPullChecks = `
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const dir = process.argv[1];
const made = {};
const element = id => ({ id, hidden: false, disabled: false, children: [], closed: "", style: {}, dataset: {}, listeners: {}, classList: { toggle() {}, add() {}, remove() {} },
  replaceChildren(...c) { this.children = c; }, append(...c) { this.children.push(...c); }, prepend() {}, close(v) { this.closed = v; }, setAttribute() {}, focus() {},
  addEventListener(name, f) { this.listeners[name] = f; }, querySelector: () => element(""), content: { firstElementChild: { cloneNode: () => element("") } } });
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
  const said = [], calls = [];
  const settle = async () => { for (let i = 0; i < 30; i++) await 0; };
  toast = text => said.push(text);
  loadSaves = () => calls.push("load");
  let consoles = [{ ip: "10.0.0.5", name: "PS5-1", firmware: "14.23" }], answer = null, opened = null;
  window.go = { main: { App: {
    SavesPullFind: () => ({ error: "", consoles }),
    SavesPullOpen: ip => { calls.push(["open", ip]); return new Promise(resolve => { opened = resolve; }); },
    SavesPullFetch: ids => { calls.push(["fetch", ids]); return answer; },
    SavesPullClose: () => { calls.push("close"); },
    SavesStop: () => { calls.push("stop"); },
  } } };
  const lit = () => [1, 2, 3].filter(n => byId("saves-pull-step" + n).now);
  for (const n of [1, 2, 3]) byId("saves-pull-step" + n).classList = { toggle(name, on) { byId("saves-pull-step" + n)[name] = on; } };
  const games = [{ id: 5, title_id: "PPSA08329", name: "God of War", user: "me", size: 100 }, { id: 6, title_id: "PPSA00001", name: "", user: "", size: 5 }];

  // Open for cheats is for a backup copy brought from another console, Prepare to send back for a copy for another
  // user of the same save: not for the other copies of the folder
  saves.view = { brought: ["PPSA08329_SAVE0_1a2b3c4d_20261212-180000_x.mpsave"] };
  same("which copies the two buttons are for", [savesIsBrought("PPSA08329_SAVE0_1a2b3c4d_20261212-180000_x.mpsave"), savesIsBrought("PPSA08329_SAVE0_1a2b3c4d_20120118-115659_x.mpsave"),
    savesBroughtBase("PPSA08329_SAVE0_1a2b3c4d_20261212-190000_o.mpsave"), savesBroughtBase("PPSA08329_SAVE1_1a2b3c4d_20261212-190000_o.mpsave"),
    savesBroughtBase("PPSA07642_SAVE0_1a2b3c4d_20261212-190000_o.mpsave"), savesBroughtBase("PPSA08329_SAVE0_1a2b3c4d_20261212-180000_x.mpsave")],
    [true, false, true, false, false, false]);
  saves.view = null;
  // it opens looking for consoles, and lists the one found
  savesPullOpen();
  same("looking", [sp.stage, byId("saves-lists").hidden, byId("saves-pull").hidden], ["find", true, false]);
  await settle();
  same("found", [sp.stage, byId("saves-pull-consoles").children.length, lit()], ["choose", 1, [1]]);
  // leaving before anything was asked ends nothing
  await savesPullLeave();
  same("left before asking", [calls.splice(0), sp], [["load"], null]);

  // the console asked: it waits for its button, the button is pressed, the list comes
  savesPullOpen();
  await settle();
  savesPullAsk("10.0.0.5");
  same("asked", [sp.stage, calls.splice(0)], ["ask", [["open", "10.0.0.5"]]]);
  onSavesProgress({ kind: "pull", name: "power" });
  same("waits for the button", [sp.stage, lit(), byId("saves-pull-step2-sub").textContent], ["press", [2], t("savesPullStep2Sub")]);
  onSavesProgress({ kind: "pull", name: "approved" });
  same("pressed", [sp.stage, byId("saves-pull-step2-sub").textContent], ["read", t("savesPullPressed")]);
  opened({ error: "", games });
  await settle();
  same("the list", [sp.stage, lit(), byId("saves-pull-games").children.length, byId("saves-pull-fetch").hidden], ["list", [3], 2, false]);
  // nothing ticked: said; one ticked: brought, the lists are back and it is said how many came
  await savesPullFetch();
  same("nothing ticked", [said.splice(0), calls.splice(0)], [[t("savesPullPick")], []]);
  sp.picked.add(6);
  answer = { error: "", names: ["a_x.mpsave", "b_x.mpsave"] };
  await savesPullFetch();
  same("brought", [calls.splice(0), said.splice(0), sp, byId("saves-pull").hidden], [[["fetch", [6]], "load"], [t("savesPullDone") + " 2. " + t("savesPullDoneNote")], null, true]);

  // a console that refuses: said in words, and another can be chosen
  savesPullOpen();
  await settle();
  savesPullAsk("10.0.0.5");
  opened({ error: "other_account", message: "", games: [] });
  await settle();
  same("refused", [sp.stage, said.splice(0)], ["choose", [t("savesPE_other_account")]]);
  // leaving while the console waits for its button: the transfer is stopped and ended
  calls.length = 0;
  savesPullAsk("10.0.0.5");
  onSavesProgress({ kind: "pull", name: "power" });
  await savesPullLeave();
  same("left while it waits", [calls.splice(0), sp], [[["open", "10.0.0.5"], "stop", "close", "load"], null]);
  // its answer coming after that opens nothing; a list that came is closed
  opened({ error: "", games });
  await settle();
  same("an answer after leaving", [calls.splice(0), sp], [["close"], null]);
  // no console found: said, with the address to write
  consoles = [];
  savesPullOpen();
  await settle();
  same("none found", [byId("saves-pull-step1-sub").textContent, byId("saves-pull-find").hidden], [t("savesPullNone"), false]);
  console.log(problems.join("\\n"));
})()` + "`" + `, context).catch(error => console.log("the checks failed: " + (error && error.stack || error)));
`

func TestPageSavesPull(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node: the page's script cannot be run")
	}
	out, err := exec.Command(node, "-e", savesPullChecks, "frontend").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, problem := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if problem != "" {
			t.Error(problem)
		}
	}
}
