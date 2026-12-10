// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os/exec"
	"strings"
	"testing"
)

// savesPaintChecks runs in node over the folder of the page: it loads the page's script with a small page of its own
// (elements that keep their children, their text and their classes), gives the Saves section a console's list and
// this PC's files, paints it, and reads what the page then shows. One line for each thing that is wrong. The games
// are made up.
const savesPaintChecks = `
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const dir = process.argv[1];
const mk = tag => { const e = { tag, children: [], className: "", textContent: "", dataset: {}, style: {}, hidden: false, title: "", disabled: false,
  get firstChild() { return e.children[0] || mk("none"); }, get lastChild() { return e.children[e.children.length - 1] || mk("none"); },
  classList: { add(...c) { e.className += " " + c.join(" "); }, toggle(c, on) { if (on) e.className += " " + c; }, remove() {} },
  append(...n) { e.children.push(...n); }, prepend(...n) { e.children.unshift(...n); }, replaceChildren(...n) { e.children = n; },
  addEventListener() {}, setAttribute() {}, cloneNode: () => mk(tag),
  querySelector(sel) { const want = sel.replace(".", ""); const find = n => { for (const c of n.children) { if ((" " + c.className + " ").includes(" " + want + " ")) return c; const d = find(c); if (d) return d; } return null; }; return find(e) || mk("none"); },
  querySelectorAll: () => [], firstElementChild: { style: {} }, content: { firstElementChild: { cloneNode: () => mk("x") } } }; return e; };
const byId = {};
const context = { navigator: {}, console, Promise, setTimeout };
context.window = context;
context.document = { readyState: "loading", addEventListener() {}, getElementById: id => byId[id] || (byId[id] = mk("#" + id)), querySelectorAll: () => [],
  querySelector: () => Object.assign(mk("svg"), { namespaceURI: "svg" }), createElement: mk, createElementNS: (ns, tag) => mk(tag) };
vm.createContext(context);
let source = "";
for (const name of ["i18n/base.js", "i18n/en.js", "app.js"]) source += fs.readFileSync(path.join(dir, name), "utf8") + "\n;\n";
vm.runInContext(source, context);
context.__byId = byId;
console.log(vm.runInContext(` + "`" + `(() => {
  const problems = [];
  const say = text => problems.push(text);
  const texts = node => { let out = node.textContent ? [node.textContent] : []; for (const c of node.children || []) out = out.concat(texts(c)); return out; };
  const buttons = node => { let out = node.tag === "button" ? [node] : []; for (const c of node.children || []) out = out.concat(buttons(c)); return out; };
  const has = (list, text) => list.some(x => x === text || x.startsWith(text));
  const save = (title_id, dir, main_title, sub_title) => ({ title_id, dir, size: 1000, mtime: 1700000000, main_title, sub_title, broken: false, ps4: false });
  const b = (name, mtime, drive) => ({ name, mtime, drive: drive || "internal", size: 500 });
  const data = { users: [{ uid: "10000001", saves: [save("PPSA00001", "SAVE00", "Copper Vale", "Save 1"), save("PPSA00001", "PROFILE", "Copper Vale", "Profile"),
      save("PPSA00002", "SAVE00", "Copper Vale", "Save 1"), save("PPSA00003", "DATA", "Saved data", "")] }],
    backups: [b("PPSA00001_SAVE00_10000001_20261201-100000_o.mpsave", 1700000100), b("PPSA00001_PROFILE_10000001_20261201-100005_o.mpsave", 1700000105),
      b("PPSA00001_SAVE00_10000001_20261201-110000_x.mpsave", 1700003700, "auto"), b("PPSA00009_GONE_10000001_20261201-090000_o.mpsave", 1699990000)],
    drives: ["internal"], errors: [], job: null, last: null, games: { PPSA00001: { name: "Copper Vale", region: "EU" }, PPSA00002: { name: "Copper Vale", region: "US" } } };
  const files = [{ name: "PPSA00001_SAVE00_10000001_20261201-100000_o.mpsave", path: "C:/s/a.mpsave", size: 500, mtime: 1 },
    { name: "PPSA00004_10000001_20261202-101500.zip", path: "C:/s/z.zip", size: 900, mtime: 2, names: ["PPSA00004_SAVE00_10000001_20261202-101400_o.mpsave"] },
    { name: "notes.txt", path: "C:/s/notes.txt", size: 3, mtime: 3 }];
  state.lang = "en";
  state.section = "saves";
  saves.titles = { PPSA00001: { concept: "7" }, PPSA00002: { concept: "7" } };
  saves.view = { error: "", folder: "C:/s", data, files };

  const page = tid => { saves.selected = tid; paintSaves(); return { side: texts(__byId["saves-games"]), all: texts(__byId["saves-list"]), buttons: buttons(__byId["saves-list"]), head: texts(__byId["saves-detail-head"]) }; };
  // the page of a game that is on the console and on this PC
  let p = page("PPSA00001");
  if (saves.selected !== "PPSA00001") say("the game chosen is " + saves.selected);
  if (!has(p.head, "Copper Vale") || !p.head.some(x => x.includes("PPSA00001") && x.includes("EU"))) say("the head: " + p.head.join(" | "));
  for (const want of [t("savesOnConsole"), t("savesOnPc"), t("savesSetsTitle"), t("savesMoveTitle"), t("savesAdvanced"), t("savesMoveRegion") + " US", t("savesBringRegion") + " US", t("savesTransfer")]) {
    if (!has(p.all, want)) say("the page of a game lacks: " + want);
  }
  const named = text => p.buttons.filter(x => x.textContent === text);
  if (named(t("savesKeepCopy")).length !== 1 || named(t("savesKeepCopy"))[0].disabled) say("Keep a copy: " + named(t("savesKeepCopy")).length);
  if (named(t("savesUndo")).length !== 1) say("Undo is offered " + named(t("savesUndo")).length + " times (an automatic backup is there)");
  // its one copy (two files made together) is on the console; one of its files here does not make it "on this PC"
  if (named(t("savesDownload")).filter(x => (" " + x.className + " ").includes(" to-pc ")).length !== 1) say("the copy that is only part here is not offered to come down");
  if (named(t("savesRestore")).length < 1) say("no Restore on the page");
  // the list beside: the installed games first, then the others, then what belongs to no game
  if (!p.side.includes(t("savesNotInstalled")) || !p.side.includes(t("savesLoose")) || !p.side.includes(t("savesOtherFiles"))) say("the list beside: " + p.side.join(" | "));
  // nothing unsaid on any page: a game only on this PC, one with no copies, what belongs to no game
  for (const tid of ["PPSA00001", "PPSA00002", "PPSA00003", "PPSA00004", "*loose", "*other"]) {
    p = page(tid);
    if (saves.selected !== tid) say(tid + " cannot be chosen: " + saves.selected);
    const bad = p.all.concat(p.side, p.head).filter(x => /undefined|NaN|\\[object|null/.test(x));
    if (bad.length) say(tid + " shows: " + bad.join(" | "));
    if (!p.all.length && !p.buttons.length) say(tid + " shows nothing");
  }
  // a game only on this PC has no console to copy from, and its zip goes up
  p = page("PPSA00004");
  if (p.buttons.some(x => x.textContent === t("savesKeepCopy"))) say("Keep a copy on a game the console has not");
  if (!p.buttons.some(x => x.textContent === t("savesUpload"))) say("a copy only on this PC cannot go up");
  // a console that does not answer: the page still paints, and nothing can be started
  saves.view = { error: "unreachable", message: "", folder: "C:/s", data: null, files };
  p = page("PPSA00004");
  if (p.buttons.some(x => x.textContent === t("savesUpload") && !x.disabled)) say("an upload is offered with no console");
  // the search leaves the games it finds, and the page follows
  saves.view = { error: "", folder: "C:/s", data, files };
  saves.query = "00003";
  p = page("PPSA00001");
  if (saves.selected !== "PPSA00003") say("the search did not move the page: " + saves.selected);
  saves.query = "";
  return problems.join("\\n");
})()` + "`" + `, context));
`

// TestPageSavesPaint: the Saves section paints the list of games and the page of each kind of game (on the console and
// this PC, only on this PC, with no copies, what belongs to no game) with what each must offer and nothing unsaid.
func TestPageSavesPaint(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node: the page's script cannot be run")
	}
	out, err := exec.Command(node, "-e", savesPaintChecks, "frontend").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, problem := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if problem != "" {
			t.Error(problem)
		}
	}
}
