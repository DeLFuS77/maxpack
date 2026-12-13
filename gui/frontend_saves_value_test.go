// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os/exec"
	"strings"
	"testing"
)

// savesValueChecks runs in node over the folder of the page (as savesCheatsChecks): it opens Find a value for a
// game's copies with a stand-in for the Go side, searches, and saves. One line for each wrong answer. argv: the folder.
const savesValueChecks = `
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
  const file = when => ({ name: "PPSA01970_AUTOSAVE0_1a2b3c4d_" + when + "_o.mpsave", path: "C:/saves/" + when + "_o.mpsave" });
  const exact = { name: "PPSA01970_AUTOSAVE0_1a2b3c4d_20261203-100000_x.mpsave", path: "C:/saves/x.mpsave" };
  const copy = (...loose) => ({ items: loose.map(f => ({ name: f.name, label: "Autosave" })), loose });
  const said = [], calls = [];
  toast = text => said.push(text);
  loadSaves = () => calls.push("load");
  const site = (offset, moved) => ({ file: "files/checkpoint.dat", offset, width: 4, order: "le", float: false, moved });
  let answer = { sites: [site(256, false), site(512, false)], total: 2 };
  window.go = { main: { App: {
    SavesValueFind: steps => { calls.push(["find", steps]); if (answer instanceof Error) throw answer; return answer; },
    SavesValueSave: (p, value, sets) => { calls.push(["save", p, value, sets]); return "C:/saves/new_o.mpsave"; },
  } } };

  // one copy for another user is not enough (a backup copy does not count): said, and nothing opens
  savesValueOpen([copy(file("20261201-100000"), exact)]);
  same("one copy", [said.splice(0), sv], [[t("savesValueNeedTwo")], null]);
  // two: the older is Before, the newer After
  savesValueOpen([copy(file("20261202-100000")), copy(file("20261201-100000"), exact)]);
  same("the rows", sv.rows.map(r => r.path), ["C:/saves/20261201-100000_o.mpsave", "C:/saves/20261202-100000_o.mpsave"]);
  same("the views", [byId("saves-lists").hidden, byId("saves-value").hidden, byId("saves-value-found").hidden], [true, false, true]);
  sv.rows[0].value = " 100 ";
  sv.rows[1].value = "250";
  await savesValueFind();
  same("the search", calls.splice(0), [["find", [{ path: "C:/saves/20261201-100000_o.mpsave", value: "100" }, { path: "C:/saves/20261202-100000_o.mpsave", value: "250" }]]]);
  same("what fits", [byId("saves-value-found").hidden, byId("saves-value-sites").children.length, byId("saves-value-status").textContent, byId("saves-value-tip").hidden,
    byId("saves-value-actions").hidden, byId("saves-value-cheat").hidden], [false, 2, t("savesValueCount") + " 2", false, false, false]);
  // a box of the rows left empty: said as that, and nothing is asked
  sv.rows[1].value = " ";
  await savesValueFind();
  same("an empty box", [said.splice(0), calls.splice(0)], [[t("savesValueEmpty")], []]);
  sv.rows[1].value = "250";
  // no number put: said, nothing saved
  await savesValueSave();
  same("nothing put", [said.splice(0), calls.splice(0)], [[t("savesValuePick")], []]);
  // a number put in the second place: saved in a new copy of the last copy, and the lists are back
  sv.found.put[1] = " 9999 ";
  await savesValueSave();
  same("saved", calls.splice(0), [["save", "C:/saves/20261202-100000_o.mpsave", "250", [{ site: site(512, false), value: "9999" }]], "load"]);
  same("after saving", [sv, byId("saves-value").hidden, byId("saves-lists").hidden, said.splice(0).length], [null, true, false, 1]);

  // the pair it opens with is of one save when there is one: not the two newest when those are of two saves
  const other = { name: "PPSA01970_PROFILE_1a2b3c4d_20261205-100000_o.mpsave", path: "C:/saves/profile_o.mpsave" };
  savesValueOpen([copy(other), copy(file("20261202-100000")), copy(file("20261201-100000"))]);
  same("the pair of one save", sv.rows.map(r => r.path), ["C:/saves/20261201-100000_o.mpsave", "C:/saves/20261202-100000_o.mpsave"]);
  savesValueOpen([copy(other), copy(file("20261202-100000"))]);
  same("no pair of one save", sv.rows.map(r => r.path), ["C:/saves/20261202-100000_o.mpsave", "C:/saves/profile_o.mpsave"]);
  same("a number too big", cheatText("cheat:value_fit:65535"), t("savesCE_value_fit") + " 65535");
  // a number too big for a place is said with the place's name, before anything is asked of the Go side; a small
  // place says how much it holds
  savesValueOpen([copy(file("20261202-100000")), copy(file("20261201-100000"))]);
  sv.rows[0].value = "195";
  sv.rows[1].value = "190";
  answer = { sites: [{ file: "files/checkpoint.dat", offset: 9, width: 1, order: "le", float: false, moved: false }, site(512, true)], total: 2 };
  await savesValueFind();
  same("how much a place holds", [byId("saves-value-sites").children[0].children.length, byId("saves-value-sites").children[1].children.length], [3, 2]);
  sv.found.put = ["999", "999"];
  calls.length = 0;
  await savesValueSave();
  same("too big for the first place", [said.splice(0), calls.splice(0)], [[t("savesValueSite") + " 1: " + t("savesCE_value_fit") + " 255"], []]);
  sv.found.put = ["", "999"];
  await savesValueSave();
  same("only the place it fits", calls.splice(0)[0].slice(0, 3), ["save", "C:/saves/20261202-100000_o.mpsave", "190"]);
  said.length = 0;
  // too many places are not listed, and nothing can be saved; a place that moves leaves no cheat to make
  savesValueOpen([copy(file("20261202-100000")), copy(file("20261201-100000"))]);
  sv.rows[0].value = "1";
  sv.rows[1].value = "2";
  answer = { sites: Array.from({ length: 200 }, (_, i) => site(i, false)), total: 5000 };
  await savesValueFind();
  same("too many", [byId("saves-value-sites").children.length, byId("saves-value-status").textContent, byId("saves-value-actions").hidden], [0, t("savesValueMany"), true]);
  answer = { sites: [site(256, true)], total: 1 };
  await savesValueFind();
  same("a place that moves", [byId("saves-value-sites").children.length, byId("saves-value-cheat").hidden, byId("saves-value-tip").hidden], [1, true, true]);
  answer = { sites: [], total: 0 };
  await savesValueFind();
  same("nothing fits", [byId("saves-value-status").textContent, byId("saves-value-actions").hidden], [t("savesValueNone"), true]);
  // what the Go side refuses is said in words, and what was found before is not left on show
  answer = new Error("cheat:value_same:");
  await savesValueFind();
  same("refused", [said.splice(0), byId("saves-value-found").hidden], [[t("savesCE_value_same")], true]);
  console.log(problems.join("\\n"));
})()` + "`" + `, context).catch(error => console.log("the checks failed: " + (error && error.stack || error)));
`

func TestPageSavesValue(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node: the page's script cannot be run")
	}
	out, err := exec.Command(node, "-e", savesValueChecks, "frontend").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, problem := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if problem != "" {
			t.Error(problem)
		}
	}
}
