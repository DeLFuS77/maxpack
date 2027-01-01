// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// completeChecks runs in node over the folder of the page, as imageChecks does: it loads base.js,
// en.js and app.js without a window and prints one line for each thing the page does not say as it
// should of a game against the list of the original package's files. argv: the folder.
const completeChecks = `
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
  const say = text => problems.push(text);
  // the built-in ampr-emu-ng is there, as it is in MaxPack: an .exfat (Settings' default) wants one as a folder does
  state.setup = { builtInRuntime: "B", builtInRuntimeVersion: "v0.5.1-maxpack.2" };
  const complete = { Checkable: true, Reason: "", Listed: 1234, Present: 1234, Missing: 0, ExtraCount: 0, ExtraBytes: 0, LeftoverCount: 0, LeftoverBytes: 0 };
  const missing = Object.assign({}, complete, { Present: 1231, Missing: 3, ExtraCount: 2, ExtraBytes: 3000000000, LeftoverCount: 1, LeftoverBytes: 2000000000 });
  const one = Object.assign({}, complete, { Present: 1233, Missing: 1 });
  const none = { Checkable: false, Reason: "no_table", Listed: 0, Present: 0, Missing: 0, ExtraCount: 0, ExtraBytes: 0, LeftoverCount: 4, LeftoverBytes: 1000000000 };
  const row = (section, game) => ({ section, game: Object.assign({ Name: "A", TitleID: "PPSA00000", Kind: "folder", OriginalSize: 10, Path: "D:/Iron Harbor" }, game),
    warnings: [], state: "", detail: "", path: "D:/Iron Harbor" });
  // Convert warns of the files that are missing, before anything is packed; nothing for a complete
  // game, one that cannot be checked or an engine that says nothing
  const warns = game => rowWarnings(row("convert", game));
  if (!warns({ Completeness: missing }).includes("3 files of the original game are missing")) say("compress: " + warns({ Completeness: missing }).join(" · "));
  if (!warns({ Completeness: one }).includes("1 file of the original game is missing")) say("compress, one: " + warns({ Completeness: one }).join(" · "));
  for (const c of [complete, none, null, undefined]) {
    if (warns({ Completeness: c }).length) say("compress warns of " + JSON.stringify(c) + ": " + warns({ Completeness: c }).join(" · "));
  }
  // Verify says it in a line under the game, when it could be checked
  const line = (section, c) => completeLineText(row(section, { Kind: "p5z", Packed: true, Completeness: c }));
  if (line("verify", complete) !== "Complete: all 1234 files of the original package") say("verify, complete: " + line("verify", complete));
  if (line("verify", missing) !== "Incomplete: 3 of the 1234 files of the original package are missing") say("verify, missing: " + line("verify", missing));
  if (line("verify", none) !== "" || line("verify", null) !== "") say("verify says a line of a game that cannot be checked");
  if (line("details", missing) !== "" || line("convert", missing) !== "") say("the line is not only for Verify");
  // Details: whether it is complete, what is not in the package and what dump tools left
  const facts = game => completenessFacts(Object.assign({ Kind: "folder" }, game)).map(([name, value]) => name + ": " + value);
  const said = facts({ Completeness: missing }).join(" | ");
  for (const want of ["Complete: No: 3 of the 1234 files of the original package are missing", "Not in the original package: 2 files · 2.8 GB",
    "Left by dump tools: 1.9 GB · 1 file · left out when compressing"]) {
    if (!said.includes(want)) say("details does not say " + want + ": " + said);
  }
  if (facts({ Completeness: complete }).join(" | ") !== "Complete: Yes: all 1234 files of the original package") say("details, complete: " + facts({ Completeness: complete }).join(" | "));
  const unproven = facts({ Completeness: none }).join(" | ");
  if (!unproven.includes("Complete: Cannot tell: it has no list of its files") || !unproven.includes("kept: nothing proves")) say("details, no table: " + unproven);
  for (const [reason, words] of [["unknown_format", "format MaxPack does not know"], ["damaged", "damaged"], ["unreadable", "could not be read"], ["later", "Cannot tell"],
    ["dump_index_damaged", "the dump tool's list of its files (ampr_emu.index) is damaged"], ["dump_index_mismatch", "does not match it"], ["dump_index_packed", "in packs"]]) {
    const text = facts({ Completeness: { Checkable: false, Reason: reason } }).join(" | ");
    if (!text.includes(words)) say("details, " + reason + ": " + text);
  }
  if (facts({}).length || facts({ Completeness: null }).length) say("details says a completeness the engine did not");
  // with Settings keeping them, the leftovers stay; in a .p5z they are only what is there
  state.settings.KeepLeftovers = true;
  if (!facts({ Completeness: missing }).join(" | ").includes("kept (Settings)")) say("details, kept: " + facts({ Completeness: missing }).join(" | "));
  state.settings.KeepLeftovers = false;
  const inP5z = facts({ Kind: "p5z", Completeness: missing }).join(" | ");
  if (inP5z.includes("left out") || inP5z.includes("kept")) say("details of a .p5z: " + inP5z);
  // a report has the counts, never the names nor the paths of the files
  const report = gameReport(row("details", { Completeness: Object.assign({ extra_paths: ["decrypted/eboot.bin"] }, missing) }));
  const c = report.Completeness || {};
  if (c.Missing !== 3 || c.Listed !== 1234 || c.LeftoverBytes !== 2000000000 || c.Checkable !== true) say("the report: " + JSON.stringify(report));
  if (JSON.stringify(report).includes("decrypted") || JSON.stringify(report).includes("Iron Harbor")) say("the report has a name: " + JSON.stringify(report));
  if (gameReport(row("details", {})).Completeness !== null) say("the report of a game the engine said nothing of: " + JSON.stringify(gameReport(row("details", {}))));
  // against the dump tool's list: never "complete"; a copy with files missing or of another size is
  // a damaged copy, said before it is packed, in Details and in Verify
  const fine = { Checkable: true, Reason: "", Source: "dump_index", Listed: 95, Present: 95, Missing: 0, SizeMismatch: 0, ExtraCount: 1, ExtraBytes: 4096, LeftoverCount: 1, LeftoverBytes: 7000 };
  const cut = Object.assign({}, fine, { Present: 92, Missing: 2, SizeMismatch: 1 });
  if (warns({ Completeness: fine }).length) say("compress warns of a fine copy: " + warns({ Completeness: fine }).join(" · "));
  const cutWarns = warns({ Completeness: cut }).join(" · ");
  if (cutWarns !== "2 files the dump tool wrote are missing · 1 file is not the size the dump tool wrote") say("compress, damaged copy: " + cutWarns);
  const fineFacts = facts({ Completeness: fine }).join(" | ");
  if (fineFacts !== "Dump tool's list: All 95 files the dump tool wrote are here · it does not prove the dump tool got every file of the game | Not in the dump tool's list: 1 file · 4.0 KB | Left by dump tools: 6.8 KB · 1 file · kept: nothing proves they are not the game's") say("details, dump tool's list: " + fineFacts);
  if (/Complete/.test(fineFacts)) say("the dump tool's list says complete: " + fineFacts);
  const cutFacts = facts({ Completeness: cut }).join(" | ");
  if (!cutFacts.includes("Dump tool's list: Damaged copy: 2 files the dump tool wrote are missing, 1 file is not the size the dump tool wrote")) say("details, damaged copy: " + cutFacts);
  if (line("verify", fine) !== "All 95 files the dump tool wrote are here") say("verify, dump tool's list: " + line("verify", fine));
  if (line("verify", cut) !== "Damaged copy: 2 files the dump tool wrote are missing, 1 file is not the size the dump tool wrote") say("verify, damaged copy: " + line("verify", cut));
  const cutReport = gameReport(row("details", { Completeness: cut })).Completeness || {};
  if (cutReport.Source !== "dump_index" || cutReport.SizeMismatch !== 1) say("the report of a damaged copy: " + JSON.stringify(cutReport));
  // #7: the backups the dump tool listed and deleted are not missing: a fine copy, with a fact of their own; a
  // report has their count, never their paths
  const baks = Object.assign({}, fine, { ExtraCount: 0, LeftoverCount: 0, DumpBackups: 5, BackupPaths: ["eboot_decrypted.self.bak_20261212_101500"] });
  const bakFacts = facts({ Completeness: baks }).join(" | ");
  if (bakFacts !== "Dump tool's list: All 95 files the dump tool wrote are here · it does not prove the dump tool got every file of the game | Dump backups: 5 in the list, already deleted · not needed to play") say("details, dump backups: " + bakFacts);
  if (warns({ Completeness: baks }).length) say("compress warns of the dump backups: " + warns({ Completeness: baks }).join(" · "));
  if (line("verify", baks) !== "All 95 files the dump tool wrote are here") say("verify, dump backups: " + line("verify", baks));
  const bakReport = gameReport(row("details", { Completeness: baks })).Completeness || {};
  if (bakReport.DumpBackups !== 5 || JSON.stringify(bakReport).includes("eboot")) say("the report of the dump backups: " + JSON.stringify(bakReport));
  if (facts({ Completeness: Object.assign({}, complete, { DumpBackups: 2 }) }).join(" | ").includes("backups")) say("the original package's list has dump backups");
  // the setting starts on: the leftovers go
  if (defaults.KeepLeftovers !== false) say("the default keeps the leftovers");
  return problems.join("\\n");
})()` + "`" + `, context));
`

// TestPageCompleteness: Convert warns of the files of the original game a dump lacks before it is
// packed, Verify says whether what it checked was complete, and Details says it all: whether it is
// complete (or why that cannot be told), what is not in the original package and what dump tools
// left, which Convert leaves out unless Settings keeps it. A report says the counts, never a name.
func TestPageCompleteness(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node: the page's script cannot be run")
	}
	out, err := exec.Command(node, "-e", completeChecks, "frontend").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, problem := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if problem != "" {
			t.Error(problem)
		}
	}
}

// TestPageDetailsListsPaths (#6): against the dump tool's list, the card of Details has a button under its line for the
// files a copy lacks and another for the ones of another size. Each opens its list (the paths as text, every one of
// them), which stays open while the window paints and folds when the game is read again; Copy the list and Save as
// .txt… give the paths one per line. A report never has them, nor does a game the original package's table checked.
func TestPageDetailsListsPaths(t *testing.T) {
	runPage(t, `
  const makeElement = document.createElement;
  document.createElement = tag => {
    const e = makeElement(tag);
    e.tagName = String(tag).toUpperCase();
    e.listeners = {};
    e.addEventListener = function (type, handler) { this.listeners[type] = handler; };
    e.append = function (...nodes) { this.children.push(...nodes); };
    e.replaceChildren = function (...nodes) { this.children = nodes; };
    Object.defineProperty(e, "lastChild", { get() { return this.children[this.children.length - 1]; } });
    return e;
  };
  const below = node => [node, ...(node.children || []).flatMap(below)];
  const facts = document.createElement("dl"), tr = { querySelector: selector => selector === ".facts" ? facts : makeElement("div") };
  const buttons = () => below(facts).filter(e => e.tagName === "BUTTON"), lists = () => below(facts).filter(e => e.tagName === "PRE");
  const said = () => buttons().map(e => e.textContent).join(" | ");
  const toasts = [];
  toast = text => toasts.push(text);
  const settle = async () => { for (let i = 0; i < 4; i++) await Promise.resolve(); };
  const nl = String.fromCharCode(10);
  // more than the 20 the engine kept before, and a name that looks like markup
  const missing = Array.from({ length: 25 }, (_, i) => "data/f" + String(i).padStart(2, "0") + ".bin");
  missing.push("Media/<img src=x onerror=alert(1)>.pak");
  const other = ["eboot.bin", "data/big.bin"];
  const game = { Name: "Iron Harbor", TitleID: "PPSA10002", Kind: "folder", Path: "D:/Games/Iron Harbor", OriginalSize: 10,
    Completeness: { Checkable: true, Source: "dump_index", Listed: 211, Present: 183, Missing: 26, SizeMismatch: 2, MissingPaths: missing, MismatchPaths: other } };
  const row = { section: "details", game, path: game.Path, tr, repair: null, state: "", detail: "", warnings: [] };
  paintFacts(row);
  if (said() !== "See the 26 missing | See the 2 of another size") say("the buttons: " + said());
  if (lists().length) say("a list starts open");
  const at = facts.children.findIndex(e => e.className === "path-list");
  if (at < 2 || facts.children[at - 2].textContent !== t("factDumpList") || !facts.children[at - 1].textContent.startsWith(t("damagedCopy")))
    say("the buttons are not under the line of the dump tool's list: " + facts.children.map(e => e.textContent).join(" | "));
  if (facts.lastChild.className !== "path-fact" || facts.lastChild.textContent !== game.Path) say("where it is: " + facts.lastChild.textContent);

  buttons()[0].listeners.click();
  if (lists().length !== 1 || lists()[0].textContent !== missing.join(nl)) say("the list of the missing: " + (lists()[0] || {}).textContent);
  if (said() !== "Hide the list | Copy the list | Save as .txt… | See the 2 of another size") say("open: " + said());
  if (buttons()[0].attributes["aria-expanded"] !== "true") say("aria-expanded: " + JSON.stringify(buttons()[0].attributes));
  if (below(facts).some(e => "innerHTML" in e)) say("a path went in as markup");
  // the window paints again and again: the list stays open, the same element, so its scroll stays
  const shown = lists()[0];
  paintFacts(row);
  paintFacts(row);
  if (lists()[0] !== shown) say("painting again made the list anew");

  buttons()[1].listeners.click();
  await settle();
  if (!calls.includes("CopyText " + JSON.stringify([missing.join(nl)]))) say("copy: " + calls.join(" ; "));
  if (!toasts.includes("List copied")) say("copy toasts: " + toasts);
  window.answers = { SaveList: "C:/Docs/Iron Harbor - missing files.txt" };
  await buttons()[2].listeners.click();
  await settle();
  if (!calls.includes("SaveList " + JSON.stringify(["Iron Harbor - missing files", missing]))) say("save: " + calls.join(" ; "));
  if (!toasts.includes(t("historyExported")(ltr("C:/Docs/Iron Harbor - missing files.txt")))) say("save toasts: " + toasts);
  window.answers = {};
  toasts.length = 0;
  await buttons()[2].listeners.click();
  await settle();
  if (toasts.length) say("a save cancelled toasts: " + toasts);

  // the files of another size: their own list, apart
  buttons().find(e => e.textContent === "See the 2 of another size").listeners.click();
  if (lists().length !== 2 || lists()[1].textContent !== other.join(nl)) say("the two lists: " + lists().map(e => e.textContent).join(" || "));
  buttons()[0].listeners.click();
  if (lists().length !== 1 || lists()[0].textContent !== other.join(nl) || !said().startsWith("See the 26 missing | Hide the list")) say("hidden: " + said());
  calls.length = 0;
  buttons().find(e => e.textContent === "Save as .txt…").listeners.click();
  await settle();
  if (!calls.includes("SaveList " + JSON.stringify(["Iron Harbor - files of another size", other]))) say("save the other size: " + calls.join(" ; "));

  // the game read again: folded
  row.game = Object.assign({}, game);
  paintFacts(row);
  if (lists().length) say("open after the game was read again");
  // a .p5z: its name without the extension
  calls.length = 0;
  row.game = Object.assign({}, game, { Kind: "p5z", Path: "E:/Out/Iron Harbor.p5z" });
  paintFacts(row);
  buttons()[0].listeners.click();
  buttons()[2].listeners.click();
  await settle();
  if (!calls.some(call => call.startsWith("SaveList " + JSON.stringify(["Iron Harbor - missing files"]).slice(0, -1)))) say("the .p5z's name: " + calls.join(" ; "));
  // one
  row.game = Object.assign({}, game, { Completeness: Object.assign({}, game.Completeness, { Missing: 1, SizeMismatch: 0, MissingPaths: ["a.bin"], MismatchPaths: [] }) });
  paintFacts(row);
  if (said() !== "See the one missing") say("one: " + said());
  // the original package's table has no names; an engine of before said none
  row.game = Object.assign({}, game, { Completeness: { Checkable: true, Source: "playgo", Listed: 10, Present: 7, Missing: 3 } });
  paintFacts(row);
  if (buttons().length) say("playgo: " + said());
  row.game = Object.assign({}, game, { Completeness: Object.assign({}, game.Completeness, { MissingPaths: null, MismatchPaths: undefined }) });
  paintFacts(row);
  if (buttons().length) say("no paths: " + said());
  // #7: the dump backups, with a button of their own under their line, and the same list
  const backups = ["Media/config.ini.bak", "eboot_decrypted.self.bak_20261212_101500", "sce_module/libc_decrypted.sprx.bak_20261212_101502"];
  row.game = Object.assign({}, game, { Completeness: Object.assign({}, game.Completeness, { Present: 211, Missing: 0, SizeMismatch: 0, MissingPaths: [], MismatchPaths: [],
    DumpBackups: 3, BackupPaths: backups }) });
  paintFacts(row);
  if (said() !== "See the 3") say("backups: " + said());
  const bat = facts.children.findIndex(e => e.className === "path-list");
  if (bat < 2 || facts.children[bat - 2].textContent !== "Dump backups" || facts.children[bat - 1].textContent !== "3 in the list, already deleted · not needed to play")
    say("the button is not under the line of the backups: " + facts.children.map(e => e.textContent).join(" | "));
  buttons()[0].listeners.click();
  if (lists().length !== 1 || lists()[0].textContent !== backups.join(nl)) say("the list of the backups: " + (lists()[0] || {}).textContent);
  calls.length = 0;
  window.answers = { SaveList: "C:/Docs/b.txt" };
  buttons().find(e => e.textContent === "Save as .txt…").listeners.click();
  await settle();
  window.answers = {};
  if (!calls.includes("SaveList " + JSON.stringify(["Iron Harbor - dump backups", backups]))) say("save the backups: " + calls.join(" ; "));
  row.game = Object.assign({}, game, { Completeness: Object.assign({}, game.Completeness, { DumpBackups: 1, BackupPaths: [backups[1]] }) });
  paintFacts(row);
  if (said() !== "See the 26 missing | See the 2 of another size | See the backup") say("missing and a backup: " + said());
  // a report has the counts only
  const report = JSON.stringify(gameReport(Object.assign({}, row, { game })));
  if (report.includes("data/f00") || report.includes("eboot.bin") || report.includes("Paths")) say("the report has paths: " + report);
`)
}

// TestPageDetailsHideBackups (#8): with the list of the dump backups open, the card offers Remove from Details, with its
// note; pressed, the window keeps it (HideDumpBackups, by the file's key and the list's print), the row and its list
// go and the foot of the card has Show the dump backups again, which undoes it. Nothing else of the card changes, nor
// the report, nor Verify's line; a game the window gave no key of them is never offered it.
func TestPageDetailsHideBackups(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("frontend", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), `<button class="to-compact"></button><button class="to-hide-backups" hidden></button>`) {
		t.Error("the card has no Remove from Details button next to Compact…")
	}
	runPage(t, `
  const makeElement = document.createElement;
  document.createElement = tag => {
    const e = makeElement(tag);
    e.tagName = String(tag).toUpperCase();
    e.listeners = {};
    e.addEventListener = function (type, handler) { this.listeners[type] = handler; };
    e.append = function (...nodes) { this.children.push(...nodes); };
    e.replaceChildren = function (...nodes) { this.children = nodes; };
    Object.defineProperty(e, "lastChild", { get() { return this.children[this.children.length - 1]; } });
    return e;
  };
  const below = node => [node, ...(node.children || []).flatMap(below)];
  const facts = document.createElement("dl"), hide = document.createElement("button"), card = document.createElement("div");
  hide.hidden = true;
  const tr = { querySelector: selector => selector === ".facts" ? facts : selector === ".to-hide-backups" ? hide : selector === ".card-actions" ? card : makeElement("div") };
  const buttons = () => below(facts).filter(e => e.tagName === "BUTTON");
  const said = () => facts.children.map(e => e.textContent).join(" | ");
  const settle = async () => { for (let i = 0; i < 4; i++) await Promise.resolve(); };
  const backups = ["Media/config.ini.bak", "eboot_decrypted.self.bak_20261212_101500"];
  const c = { Checkable: true, Source: "dump_index", Listed: 95, Present: 95, Missing: 0, SizeMismatch: 0, MissingPaths: [], MismatchPaths: [],
    DumpBackups: 2, BackupPaths: backups };
  const game = { Name: "Iron Harbor", TitleID: "PPSA10002", Kind: "folder", Path: "D:/Games/Iron Harbor", OriginalSize: 10, Completeness: c,
    BackupsKey: "folder:d:/games/iron harbor", BackupsPrint: "2:0011", BackupsHidden: false };
  const row = { section: "details", game, path: game.Path, tr, repair: null, state: "", detail: "", warnings: [] };
  state.lists.details.push(row);
  // as newRow wires it
  hide.addEventListener("click", () => setBackupsHidden(row, true));
  paintFacts(row);
  paintHideBackups(row);
  if (!said().includes("Dump backups")) say("no row of the backups: " + said());
  if (!hide.hidden) say("Remove from Details before the list is open");
  buttons().find(e => e.textContent === "See the 2").listeners.click();
  if (hide.hidden || hide.textContent !== "Remove from Details" || hide.dataset.hint !== "Only for this file. The file itself doesn't change.")
    say("the button with the list open: " + hide.hidden + " " + hide.textContent + " / " + hide.dataset.hint);
  const before = said();
  calls.length = 0;
  hide.listeners.click();
  await settle();
  if (!calls.includes("HideDumpBackups " + JSON.stringify([game.BackupsKey, game.BackupsPrint]))) say("hide: " + calls.join(" ; "));
  if (!row.game.BackupsHidden) say("not hidden");
  if (said().includes("Dump backups") || said().includes("already deleted")) say("the row stays: " + said());
  if (below(facts).some(e => e.tagName === "PRE") || buttons().some(e => e.textContent === "See the 2")) say("the list stays");
  if (!hide.hidden) say("Remove from Details stays");
  if (!said().startsWith(before.split(" | Dump backups")[0])) say("the facts before changed: " + said());
  const foot = facts.lastChild;
  if (!foot || foot.className !== "backups-again" || foot.children[0].textContent !== "Show the dump backups again") say("the foot: " + said());
  // the report and Verify say what they said
  const report = gameReport(row).Completeness || {};
  if (report.DumpBackups !== 2) say("the report: " + JSON.stringify(report));
  // painted again, the same
  paintFacts(row);
  if (facts.lastChild.className !== "backups-again") say("painted again: " + said());
  // undone
  calls.length = 0;
  foot.children[0].listeners.click();
  await settle();
  if (!calls.includes("ShowDumpBackups " + JSON.stringify([game.BackupsKey]))) say("show: " + calls.join(" ; "));
  if (row.game.BackupsHidden || !said().includes("Dump backups") || facts.lastChild.className !== "path-fact") say("shown again: " + said());
  if (!hide.hidden) say("Remove from Details with the list folded");
  // a game the window said hidden: no row, the link at the foot
  row.game = Object.assign({}, game, { BackupsHidden: true });
  paintFacts(row);
  if (said().includes("Dump backups") || facts.lastChild.className !== "backups-again") say("hidden by the window: " + said());
  // no key: never offered
  row.game = Object.assign({}, game, { BackupsKey: "", BackupsPrint: "" });
  paintFacts(row);
  buttons().find(e => e.textContent === "See the 2").listeners.click();
  if (!hide.hidden) say("offered with no key");
  if (facts.lastChild.className !== "path-fact") say("no key, a foot: " + said());
`)
}

// TestPageDetailsDropBackups (#9): next to Remove from Details, for a .p5z only, Remove from the file… with its note; it
// asks first (the count, the game's name, Leave it / Remove from the file), then the window takes them out of the file
// (DropDumpBackups, by its path and the key of what was removed from Details), says how many in a toast and reads the
// card again. While it runs the button says so and cannot be pressed again; a refusal is said in a toast, and nothing
// is asked while a queue runs.
func TestPageDetailsDropBackups(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("frontend", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), `<button class="to-hide-backups" hidden></button><button class="to-drop-backups" hidden></button>`) {
		t.Error("the card has no Remove from the file… button after Remove from Details")
	}
	found := regexp.MustCompile(`(?s)<dialog id="drop-dialog"([^>]*)>(.*?)</dialog>`).FindStringSubmatch(string(page))
	if found == nil {
		t.Fatal("no dialog of Remove from the file…")
	}
	for _, want := range []string{`id="drop-title-text"`, `id="drop-text"`, `id="drop-note"`, `value="cancel"`, `value="drop"`, `data-t="dropKeep"`, `data-t="dropGo"`} {
		if !strings.Contains(found[2], want) {
			t.Errorf("the dialog has no %s", want)
		}
	}
	runPage(t, `
  const facts = makeElementOf("dl"), hide = makeElementOf("button"), drop = makeElementOf("button"), card = makeElementOf("div");
  function makeElementOf(tag) { const e = document.createElement(tag); e.tagName = tag.toUpperCase(); return e; }
  hide.hidden = drop.hidden = true;
  const tr = { querySelector: selector => ({ ".facts": facts, ".to-hide-backups": hide, ".to-drop-backups": drop, ".card-actions": card })[selector] || document.createElement("div") };
  const settle = async () => { for (let i = 0; i < 6; i++) await Promise.resolve(); };
  const c = { Checkable: true, Source: "dump_index", Listed: 95, Present: 95, Missing: 0, SizeMismatch: 0, MissingPaths: [], MismatchPaths: [],
    DumpBackups: 2, BackupPaths: ["Media/config.ini.bak", "eboot_decrypted.self.bak_20261212_101500"] };
  const game = { Name: "Iron Harbor", TitleID: "PPSA10002", Kind: "p5z", Path: "D:/Games/Iron Harbor.p5z", OriginalSize: 10, Completeness: c,
    BackupsKey: "p5z:00112233445566778899aabbccddeeff", BackupsPrint: "2:0011", BackupsHidden: false };
  const row = { section: "details", game, path: game.Path, tr, repair: null, state: "", detail: "", warnings: [], openLists: { game, BackupPaths: true } };
  state.lists.details.push(row);
  paintHideBackups(row);
  if (drop.hidden || drop.textContent !== "Remove from the file…" || drop.dataset.hint !== "They stop showing in any app.")
    say("the button: " + drop.hidden + " " + drop.textContent + " / " + drop.dataset.hint);
  // with the list folded, or for a folder or an image, it is not offered
  row.openLists.BackupPaths = false;
  paintHideBackups(row);
  if (!drop.hidden) say("offered with the list folded");
  row.openLists.BackupPaths = true;
  row.game = Object.assign({}, game, { Kind: "folder" });
  row.openLists.game = row.game;
  paintHideBackups(row);
  if (!drop.hidden || hide.hidden) say("for a folder: " + drop.hidden + " " + hide.hidden);
  row.game = game;
  row.openLists = { game, BackupPaths: true };
  // the dialog's texts
  if (t("dropTitle")(2) !== "Remove the 2 backups from the file?" || t("dropTitle")(1) !== "Remove the backup from the file?") say("title: " + t("dropTitle")(2) + " / " + t("dropTitle")(1));
  if (!t("dropText")("Iron Harbor").includes("Iron Harbor")) say("text: " + t("dropText")("Iron Harbor"));
  if (t("dropDone")("Iron Harbor", 2) !== "Iron Harbor: 2 backups removed from the file" || t("dropDone")("Iron Harbor", 1) !== "Iron Harbor: 1 backup removed from the file")
    say("done: " + t("dropDone")("Iron Harbor", 2));
  // asked, and left as it was
  let asked = "";
  ask = dialog => { asked = $("drop-title-text").textContent + " | " + $("drop-text").textContent + " | " + $("drop-note").textContent; return Promise.resolve("cancel"); };
  calls.length = 0;
  await dropBackupsRow(row);
  if (asked !== t("dropTitle")(2) + " | " + t("dropText")("Iron Harbor") + " | " + t("dropNote")) say("asked: " + asked);
  if (calls.some(call => call.startsWith("DropDumpBackups"))) say("dropped when left: " + calls.join(" ; "));
  // done: the toast, the card read again
  ask = () => Promise.resolve("drop");
  let finish;
  window.go.main.App = new Proxy({}, { get: (_, name) => async (...args) => {
    calls.push(name + (args.length ? " " + JSON.stringify(args) : ""));
    if (name === "DropDumpBackups") return new Promise(resolve => { finish = resolve; });
    return name === "Details" ? game : null;
  } });
  calls.length = 0;
  const going = dropBackupsRow(row);
  await settle();
  if (!calls.includes("DropDumpBackups " + JSON.stringify([game.Path, game.BackupsKey]))) say("the window was asked: " + calls.join(" ; "));
  if (!drop.disabled || drop.textContent !== "Removing…") say("while it runs: " + drop.disabled + " " + drop.textContent);
  await dropBackupsRow(row);
  if (calls.filter(call => call.startsWith("DropDumpBackups")).length !== 1) say("pressed twice: " + calls.join(" ; "));
  finish({ Removed: 2, RepairRemoved: false, RepairStale: false });
  await going;
  await settle();
  if (elements.toast.textContent !== t("dropDone")("Iron Harbor", 2)) say("the toast: " + elements.toast.textContent);
  if (drop.disabled || drop.textContent !== "Remove from the file…") say("after: " + drop.disabled + " " + drop.textContent);
  if (!calls.some(call => call.startsWith("Details " + JSON.stringify([game.Path])))) say("the card was not read again: " + calls.join(" ; "));
  // its repair data, of the file as it was: deleted, or not, and said
  for (const [done, key] of [[{ Removed: 2, RepairRemoved: true }, "dropRepairRemoved"], [{ Removed: 2, RepairStale: true }, "dropRepairStale"]]) {
    window.go.main.App = new Proxy({}, { get: (_, name) => async () => name === "DropDumpBackups" ? done : name === "Details" ? game : null });
    await dropBackupsRow(row);
    if (elements.toast.textContent !== t("dropDone")("Iron Harbor", 2) + " " + t(key)) say("the toast with repair data: " + elements.toast.textContent);
  }
  // refused: the engine's code, or its words
  window.go.main.App = new Proxy({}, { get: (_, name) => async () => { if (name === "DropDumpBackups") throw new Error("busy"); return name === "Details" ? game : null; } });
  await dropBackupsRow(row);
  if (elements.toast.textContent !== t("detail_busy")) say("busy: " + elements.toast.textContent);
  window.go.main.App = new Proxy({}, { get: (_, name) => async () => { if (name === "DropDumpBackups") throw new Error("no_space"); return name === "Details" ? game : null; } });
  await dropBackupsRow(row);
  if (elements.toast.textContent !== t("detail_grow_no_space")) say("no room: " + elements.toast.textContent);
  window.go.main.App = new Proxy({}, { get: (_, name) => async () => { if (name === "DropDumpBackups") throw new Error("the list cannot be written again"); return name === "Details" ? game : null; } });
  await dropBackupsRow(row);
  if (elements.toast.textContent !== "the list cannot be written again") say("refused: " + elements.toast.textContent);
  window.go.main.App = new Proxy({}, { get: (_, name) => async () => { if (name === "DropDumpBackups") throw new Error("busy: a queue or a measure is at work"); return name === "Details" ? game : null; } });
  await dropBackupsRow(row);
  if (elements.toast.textContent !== t("toolBusy")) say("a tool at work: " + elements.toast.textContent);
  // a queue at work: not asked
  state.busy = true;
  asked = "";
  ask = () => { asked = "yes"; return Promise.resolve("drop"); };
  await dropBackupsRow(row);
  paintHideBackups(row);
  if (asked || !drop.disabled) say("with a queue at work: " + asked + " " + drop.disabled);
  state.busy = false;
`)
}
