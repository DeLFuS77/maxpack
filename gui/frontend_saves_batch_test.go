// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// savesBatchChecks runs in node over the folder of the page (as savesRegionChecks): the games chosen for an action
// on several at once, what each action would do with each game, how the end is counted, and the history as its
// search and filter leave it. One line for each wrong answer. argv: the folder.
const savesBatchChecks = `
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

  // choosing: a game is ticked and unticked; what belongs to no game is never chosen; a game that left the list is
  // chosen no more; "all" is the games shown (as the search and the filter leave them)
  const items = [{ tid: "PPSA00001" }, { tid: "PPSA00002" }, { tid: "CUSA00003" }, { tid: "*loose" }, { tid: "*other" }];
  let picked = savesBatchToggle(new Set(), "PPSA00001");
  picked = savesBatchToggle(picked, "CUSA00003");
  picked = savesBatchToggle(picked, "*loose");
  same("ticked", [...picked], ["PPSA00001", "CUSA00003"]);
  same("unticked", [...savesBatchToggle(picked, "PPSA00001")], ["CUSA00003"]);
  same("gone from the list", [...savesBatchKept(new Set(["PPSA00001", "PPSA09999"]), items)], ["PPSA00001"]);
  same("all of those shown", [...savesBatchAll(new Set(["CUSA00003"]), items.slice(0, 2).concat(items[3]))], ["CUSA00003", "PPSA00001", "PPSA00002"]);
  // in the order of the list, whatever the order they were ticked in
  same("in the list's order", savesBatchOrder(new Set(["CUSA00003", "PPSA00001"]), items), ["PPSA00001", "CUSA00003"]);

  // what an action would do with a game
  const save = (title_id, dir, more) => Object.assign({ title_id, dir, size: 100, main_title: "" }, more);
  const b = (name, mtime, drive) => ({ name, mtime, drive: drive || "internal", size: 5 });
  const list = [save("PPSA00001", "SAVE"), save("PPSA00001", "PROFILE"), save("PPSA00002", "SAVE"), save("PPSA00004", "SAVE", { broken: true }),
    save("PPSA00005", "SAVE"), save("PPSA00006", "SAVE"), save("PPSA00007", "SAVE"), save("PPSA00008", "SAVE")];
  const backups = [
    b("PPSA00001_SAVE_10000001_20261201-100000_o.mpsave", 500), b("PPSA00001_PROFILE_10000001_20261201-100005_o.mpsave", 505),
    b("PPSA00001_SAVE_10000001_20261101-100000_o.mpsave", 100),
    // what a restore wrote over is no copy of the user's
    b("PPSA00002_SAVE_10000001_20261201-110000_x.mpsave", 600, "auto"),
    // an exact copy of this user's own save
    b("PPSA00005_SAVE_10000001_20261201-120000_x.mpsave", 700)];
  const users = [{ uid: "10000001", saves: list }];
  const groups = savesGroups(list, backups, "10000001", new Map());
  const titles = { PPSA00001: { concept: "1" }, PPSA00002: { concept: "1" }, PPSA00005: { concept: "5" }, PPSA00006: { concept: "5" }, PPSA00007: { concept: "5" } };
  const step = (action, tid) => { const s = savesBatchStep(action, tid, groups, users, "10000001", new Map(), new Map(), titles); return [s.can, s.why || ""]; };
  same("a copy of a game with saves", step("backup", "PPSA00001"), [true, ""]);
  same("a copy of a game whose only save is broken", step("backup", "PPSA00004"), [false, "savesBatchNoSaves"]);
  same("a copy of a game the console has no save of", step("backup", "PPSA09999"), [false, "savesBatchNoSaves"]);
  const down = savesBatchStep("download", "PPSA00001", groups, users, "10000001", new Map(), new Map(), titles);
  same("download: the newest copy, whole", [down.can, down.backups.map(x => savesSlotOf(x.name).dir).sort()], [true, ["PROFILE", "SAVE"]]);
  same("download with only an automatic backup", step("download", "PPSA00002"), [false, "savesBatchNoCopies"]);
  const back = savesBatchStep("restore", "PPSA00001", groups, users, "10000001", new Map(), new Map(), titles);
  same("restore: the newest copy into its own saves", [back.can, back.plan.map(x => [x.dir, x.backup.mtime]).sort()], [true, [["PROFILE", 505], ["SAVE", 500]]]);
  same("restore with no copy", step("restore", "PPSA00006"), [false, "savesBatchNoCopies"]);
  // the same game of another region, when the console has just one
  const region = savesBatchStep("region", "PPSA00001", groups, users, "10000001", new Map(), new Map(), titles);
  same("region", [region.can, region.into], [true, "PPSA00002"]);
  same("region with none", step("region", "PPSA00008"), [false, "savesBatchNoRegion"]);
  same("region of a game with no save to pass", step("region", "PPSA00004"), [false, "savesBatchNoSaves"]);
  same("region with two to choose from", step("region", "PPSA00005"), [false, "savesBatchManyRegions"]);
  same("another console", step("console", "PPSA00005"), [true, ""]);
  same("an action nobody knows", step("erase", "PPSA00001"), [false, "savesBatchNoSaves"]);
  // two games that are only named alike are never passed one over the other with nobody choosing
  const alike = new Map([["PPSA00006", "Great Game 2"], ["PPSA00008", "Great Game 3"]]);
  const named = [save("PPSA00006", "SAVE"), save("PPSA00008", "SAVE")], namedGroups = savesGroups(named, [], "10000001", alike);
  same("alike by name is the same game for the page", savesSameGame("PPSA00006", "PPSA00008", alike, alike, {}), true);
  same("region by name only", savesBatchStep("region", "PPSA00006", namedGroups, [{ uid: "10000001", saves: named }], "10000001", alike, alike, {}).why, "savesBatchManyRegions");
  // a PS4 save is not sent to another console
  const ps4 = [save("CUSA00003", "SAVE")];
  same("another console, a PS4 game", savesBatchStep("console", "CUSA00003", savesGroups(ps4, [], "10000001", new Map()), [{ uid: "10000001", saves: ps4 }], "10000001", new Map(), new Map(), {}).why, "savesErrPs4Convert");
  // restore: the newest copy of each save, also when the newest copy made holds only one of them
  const partial = savesGroups(list, [b("PPSA00001_SAVE_10000001_20261205-100000_o.mpsave", 900), ...backups], "10000001", new Map());
  same("restore after a copy of one save only", savesBatchStep("restore", "PPSA00001", partial, users, "10000001", new Map(), new Map(), titles).plan.map(x => [x.dir, x.backup.mtime]).sort(),
    [["PROFILE", 505], ["SAVE", 900]]);
  // an exact copy of this user's own save goes back into it; nothing of another user's does
  const other = savesGroups(list, [b("PPSA00006_SAVE_10000002_20261201-100000_o.mpsave", 500)], "10000001", new Map());
  same("restore of an exact copy", savesBatchStep("restore", "PPSA00005", groups, users, "10000001", new Map(), new Map(), titles).plan.map(x => x.slot.kind), ["x"]);
  same("restore with only another user's copy", savesBatchStep("restore", "PPSA00006", other, users, "10000001", new Map(), new Map(), titles).can, false);

  // the end, counted
  const done = [{ state: "ok" }, { state: "fail" }, { state: "ok" }, { state: "skip" }, { state: "wait" }];
  same("counted", savesBatchCount(done), { ok: 2, fail: 1, skip: 1, left: 1 });
  same("said", savesBatchSaid(done.slice(0, 4)), "Done: 2 went well, 1 with a problem, 1 skipped");
  same("said of all well", savesBatchSaid([{ state: "ok" }]), "Done: 1 went well");
  same("to try again", savesBatchAgain([{ tid: "A", state: "ok" }, { tid: "B", state: "fail" }, { tid: "C", state: "skip" }]), ["B"]);
  // what goes to the history: one record for each game that ended, with when and the action
  same("records", savesBatchRecords({ action: "backup", at: 77, items: [{ tid: "PPSA00001", name: "A", state: "ok", text: "x" }, { tid: "PPSA00002", name: "", state: "fail", text: "why" },
    { tid: "PPSA00003", name: "C", state: "wait", text: "" }] }),
    [{ at: 77, action: "backup", titleId: "PPSA00001", name: "A", result: "ok", detail: "" }, { at: 77, action: "backup", titleId: "PPSA00002", name: "", result: "fail", detail: "why" }]);

  // the history, as its search (a name or a title id, whatever the capitals and accents) and its filter leave it
  const history = [{ at: 3, action: "backup", titleId: "PPSA00001", name: "Árbol Game", result: "ok", detail: "" },
    { at: 2, action: "restore", titleId: "CUSA00003", name: "", result: "fail", detail: "busy" }, { at: 1, action: "download", titleId: "PPSA00002", name: "Other", result: "skip", detail: "" }];
  const shown = (q, r) => savesHistoryShown(history, q, r).map(e => e.at);
  same("all of it", shown("", "all"), [3, 2, 1]);
  same("by name", shown("arbol", "all"), [3]);
  same("by title id", shown("cusa", "all"), [2]);
  same("what went wrong", shown("", "fail"), [2]);
  same("what went well, by name", shown("other", "ok"), []);
  same("a line of it", savesHistoryLine(history[1]).slice(1), ["CUSA00003", "Restore", "busy"]);
  return problems.join("\\n");
})()` + "`" + `, context));
`

func TestPageSavesBatch(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node: the page's script cannot be run")
	}
	out, err := exec.Command(node, "-e", savesBatchChecks, "frontend").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, problem := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if problem != "" {
			t.Error(problem)
		}
	}
}

// TestPageSavesBatchWired: the page has what the batch and the history need, the script answers it, and every
// language says its texts.
func TestPageSavesBatchWired(t *testing.T) {
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join("frontend", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	page, script := read("index.html"), read("app.js")
	for _, id := range []string{"saves-batch-toggle", "saves-history-open", "saves-batch-bar", "saves-batch-count", "saves-batch-all", "saves-batch-none",
		"saves-batch-backup", "saves-batch-download", "saves-batch-restore", "saves-batch-region", "saves-batch-console",
		"saves-batch-dialog", "saves-batch-list", "saves-batch-stop", "saves-batch-again", "saves-batch-close", "saves-batch-ask",
		"saves-history-dialog", "saves-history-search", "saves-history-filter", "saves-history-list"} {
		if !strings.Contains(page, `id="`+id+`"`) {
			t.Errorf("the page has no %s", id)
		}
		// the five buttons of the actions are reached by the action's name
		byAction := strings.HasPrefix(id, "saves-batch-") && strings.Contains(script, `"`+strings.TrimPrefix(id, "saves-batch-")+`"`) && strings.Contains(script, `$("saves-batch-" + action)`)
		if !strings.Contains(script, `$("`+id+`")`) && !byAction {
			t.Errorf("the script never uses %s", id)
		}
	}
	keys := []string{"savesBatchPick", "savesBatchPickDone", "savesHistory", "savesBatchChosen", "savesBatchAll", "savesBatchNone", "savesBatchDownload",
		"savesBatchRestore", "savesBatchRegion", "savesBatchConsole", "savesBatchConsoleTip", "savesBatchRunning", "savesBatchDone", "savesBatchWell",
		"savesBatchBad", "savesBatchSkipped", "savesBatchStop", "savesBatchStopped", "savesBatchAgain", "savesBatchAskRestore", "savesBatchAskRegion",
		"savesBatchNoSaves", "savesBatchNoCopies", "savesBatchNoRegion", "savesBatchManyRegions", "savesBatchOk_backup", "savesBatchOk_download",
		"savesBatchOk_restore", "savesBatchOk_region", "savesBatchOk_console", "savesHistoryNone", "savesHistorySearch", "savesHistoryAll",
		"savesHistoryOk", "savesHistoryFail", "savesHistorySkip", "savesHistAct_backup", "savesHistAct_download", "savesHistAct_restore",
		"savesHistAct_region", "savesHistAct_console"}
	for _, code := range []string{"en", "es", "fr", "de", "it", "pt", "ru", "ja", "ko", "zh", "ar"} {
		text := read("i18n/" + code + ".js")
		for _, key := range keys {
			if !strings.Contains(text, "\n  "+key+": \"") {
				t.Errorf("%s does not say %s", code, key)
			}
		}
	}
}

// savesBatchRunChecks runs a whole batch in node against a console that stands in: every game ticked gets its turn,
// one that fails does not stop the rest, one with nothing for the action is skipped, Stop leaves the rest undone,
// and each game that ended goes to the history. One line for each wrong answer. argv: the folder.
const savesBatchRunChecks = `
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const dir = process.argv[1];
const element = () => { const e = { replaceChildren() {}, append() {}, prepend() {}, setAttribute() {}, addEventListener() {}, showModal() { e.open = true; }, close() { e.open = false; },
  cloneNode: () => element(), classList: { toggle() {}, add() {}, remove() {} }, style: {}, dataset: {}, firstElementChild: { style: {} }, firstChild: {},
  content: { firstElementChild: { cloneNode: () => element() } }, querySelector: () => element(), querySelectorAll: () => [] }; return e; };
const kept = {};
const context = { kept, navigator: {}, console, Promise, setTimeout: fn => { Promise.resolve().then(fn); return 0; }, clearTimeout() {}, setInterval: () => 1, clearInterval() {} };
context.window = context;
context.document = { readyState: "loading", addEventListener() {}, createElement: () => element(), createElementNS: () => element(), getElementById: id => (kept[id] = kept[id] || element()),
  querySelectorAll: () => [], querySelector: () => element() };
vm.createContext(context);
let source = "";
for (const name of ["i18n/base.js", "i18n/en.js", "app.js"]) source += fs.readFileSync(path.join(dir, name), "utf8") + "\n;\n";
vm.runInContext(source, context);
vm.runInContext(` + "`" + `(async () => {
  const problems = [];
  const same = (what, got, want) => { if (JSON.stringify(got) !== JSON.stringify(want)) problems.push(what + ": " + JSON.stringify(got) + ", want " + JSON.stringify(want)); };
  const save = (title_id, dir, more) => Object.assign({ title_id, dir, size: 100, main_title: "" }, more);
  // the console: three games with a save, one of them refuses a backup (its game is running), one has no save
  const con = { who: [], refuse: "", seq: 0, backups: [], asked: [], restored: [], history: [], last: null,
    saves: [save("PPSA00001", "SAVE"), save("PPSA00001", "PROFILE"), save("PPSA00002", "SAVE"), save("PPSA00003", "SAVE"), save("PPSA00004", "SAVE", { broken: true })] };
  const view = () => ({ error: "", files: [], folder: "C:/saves", data: { users: [{ uid: "10000001", saves: con.saves }], backups: con.backups, drives: ["internal", "usb0"], games: {}, job: null, last: con.last } });
  window.go = { main: { App: {
    SavesList: () => view(),
    SavesTitles: () => ({}), SavesIcon: () => "", SavesCover: () => "", ConsoleIcon: () => "",
    SavesBackup: (uid, tid, dir, kind, drive) => {
      con.asked.push([tid, dir, kind]);
      con.who.push(uid + " " + drive);
      if (tid === "PPSA00002") return { error: "console", code: "game_running", message: "" };
      const name = tid + "_" + dir + "_" + uid + "_20261220-1000" + String(10 + con.seq) + "_" + (kind === "encrypted" ? "x" : "o") + ".mpsave";
      con.backups.unshift({ name, drive: "internal", size: 5, mtime: 1000 + con.seq });
      con.last = { seq: ++con.seq, end: "done", name };
      return { error: "" };
    },
    SavesRestore: (drive, name, uid, tid, dir, other) => {
      con.who.push(uid);
      if (con.refuse === dir) { con.refuse = ""; return { error: "console", code: "save_in_use", message: "" }; }
      con.restored.push([name.slice(0, 9), tid, dir, other]); con.last = { seq: ++con.seq, end: "done", name: "" }; return { error: "" }; },
    SavesDownloadZip: (name, items) => { con.zip = [name.slice(0, 9), items.length]; return { error: "" }; },
    SavesDownload: (drive, name) => { (con.down = con.down || []).push(name.slice(0, 9)); return { error: "" }; },
    SavesHistoryAdd: entries => { con.history.push(...entries); },
  } } };
  // the page of a game is not what is tried here (this page has no real elements for it)
  paintSavesDetail = () => {};
  state.section = "saves";
  saves.user = "10000001";
  saves.view = view();
  paintSaves();
  const ends = () => saves.batch.items.map(item => [item.tid, item.state]);

  await savesBatchRun("backup", ["PPSA00001", "PPSA00002", "PPSA00003", "PPSA00004"], false);
  same("a copy of each", ends(), [["PPSA00001", "ok"], ["PPSA00002", "fail"], ["PPSA00003", "ok"], ["PPSA00004", "skip"]]);
  same("what the console was asked", con.asked.map(a => a.join(" ")), ["PPSA00001 SAVE decrypted", "PPSA00001 PROFILE decrypted", "PPSA00002 SAVE decrypted", "PPSA00003 SAVE decrypted"]);
  same("over, and nothing left busy", [saves.batch.over, saves.busy, !!saves.transfer], [true, false, false]);
  same("why it failed is said", !!saves.batch.items[1].text && saves.batch.items[1].text.startsWith("SAVE: "), true);
  same("as the user and on the drive shown", [...new Set(con.who)], ["10000001 internal"]);
  same("the history", con.history.map(e => [e.action, e.titleId, e.result, !!e.detail]),
    [["backup", "PPSA00001", "ok", false], ["backup", "PPSA00002", "fail", true], ["backup", "PPSA00003", "ok", false], ["backup", "PPSA00004", "skip", true]]);
  same("the view opened", kept["saves-batch-dialog"].open, true);
  same("to try again", savesBatchAgain(saves.batch.items), ["PPSA00002"]);

  // Restore asks once; with no yes, nothing is restored and no batch begins
  const before = saves.batch;
  const asker = document.getElementById("saves-batch-ask");
  asker.addEventListener = (name, fn) => { Promise.resolve().then(() => { asker.returnValue = "cancel"; fn(); }); };
  await savesBatchRun("restore", ["PPSA00001"], false);
  same("not without a yes", [con.restored.length, saves.batch === before], [0, true]);
  // said yes: the newest copy of the game, each file into its own save
  await savesBatchRun("restore", ["PPSA00001", "PPSA00002"], true);
  same("restored", [ends(), con.restored.map(r => r.join(" ")).sort()],
    [[["PPSA00001", "ok"], ["PPSA00002", "skip"]], ["PPSA00001 PPSA00001 PROFILE false", "PPSA00001 PPSA00001 SAVE false"]]);

  // down to this PC: one zip with the copy's two files
  await savesBatchRun("download", ["PPSA00001"], false);
  same("downloaded", [ends(), con.zip], [[["PPSA00001", "ok"]], ["PPSA00001", 2]]);

  // for another console: an exact copy made now, and brought down
  con.asked = [];
  await savesBatchRun("console", ["PPSA00003"], false);
  same("for another console", [ends(), con.asked.map(a => a.join(" ")), con.down], [[["PPSA00003", "ok"]], ["PPSA00003 SAVE encrypted"], ["PPSA00003"]]);

  // the other region: a copy made now goes into the one other game that is the same game
  saves.titles = { PPSA00001: { concept: "1" }, PPSA00003: { concept: "1" } };
  con.restored = [];
  await savesBatchRun("region", ["PPSA00003", "PPSA00002"], true);
  same("the other region", [ends(), con.restored.map(r => r.join(" "))], [[["PPSA00003", "ok"], ["PPSA00002", "skip"]], ["PPSA00003 PPSA00001 SAVE true"]]);

  // Stop: the game at work ends, the rest are left
  con.asked = [];
  const app = window.go.main.App, backup = app.SavesBackup;
  app.SavesBackup = (...args) => { saves.batch.stop = true; return backup(...args); };
  await savesBatchRun("backup", ["PPSA00003", "PPSA00001"], false);
  same("stopped", [ends(), con.asked.length], [[["PPSA00003", "ok"], ["PPSA00001", "skip"]], 1]);
  app.SavesBackup = backup;

  // The page's own user and drive may change while a batch runs (a list that could not be asked empties them, and
  // the next one puts the first user back): the batch keeps the ones it began with, to its last game.
  con.who = []; con.restored = [];
  const restore = app.SavesRestore;
  app.SavesRestore = (...args) => { saves.user = "20000002"; saves.drive = "usb0"; return restore(...args); };
  app.SavesBackup = (...args) => { saves.user = "20000002"; saves.drive = "usb0"; return backup(...args); };
  await savesBatchRun("region", ["PPSA00003"], true);
  saves.user = "10000001"; saves.drive = "internal";
  await savesBatchRun("backup", ["PPSA00003", "PPSA00001"], false);
  same("the user it began with", [...new Set(con.who)].sort(), ["10000001", "10000001 internal"]);
  // and a user the console no longer has is no user to write as
  saves.user = "30000003";
  await savesBatchRun("backup", ["PPSA00003"], false);
  same("a user that is gone", ends(), [["PPSA00003", "fail"]]);
  app.SavesRestore = restore; app.SavesBackup = backup;
  saves.user = "10000001"; saves.drive = "internal";

  // both regions of a game ticked: the first goes over the second, and the second is not then passed back
  con.restored = [];
  await savesBatchRun("region", ["PPSA00003", "PPSA00001"], true);
  same("never back over the first", [ends(), con.restored.map(r => r[0] + ">" + r[1])], [[["PPSA00003", "ok"], ["PPSA00001", "skip"]], ["PPSA00003>PPSA00001"]]);

  // Try again after a game restored in part: what it already wrote is not written a second time (the console's
  // Undo keeps what was there before the first)
  con.restored = []; con.refuse = "PROFILE";
  await savesBatchRun("restore", ["PPSA00001"], true);
  same("restored in part", [ends(), con.restored.map(r => r[2])], [[["PPSA00001", "fail"]], ["SAVE"]]);
  await savesBatchRun("restore", savesBatchAgain(saves.batch.items), true, saves.batch);
  same("the rest, once", [ends(), con.restored.map(r => r[2])], [[["PPSA00001", "ok"]], ["SAVE", "PROFILE"]]);

  // the history is kept as each game ends, not at the end
  let seen = -1;
  con.history = [];
  app.SavesBackup = (...args) => { if (args[1] === "PPSA00001") seen = con.history.length; return backup(...args); };
  await savesBatchRun("backup", ["PPSA00003", "PPSA00001"], false);
  same("kept game by game", seen, 1);
  app.SavesBackup = backup;

  // a list that could not be asked takes no tick away
  saves.picking = true; saves.picked = new Set(["PPSA00001", "PPSA00003"]);
  saves.view = { error: "unreachable", message: "", data: null, files: [] };
  paintSaves();
  same("ticks kept through a failed list", [...saves.picked], ["PPSA00001", "PPSA00003"]);
  saves.view = view(); paintSaves();

  // a batch at work takes no other
  saves.busy = true;
  const held = saves.batch;
  await savesBatchRun("backup", ["PPSA00001"], false);
  same("one at a time", saves.batch === held, true);
  return problems.join("\\n");
})()` + "`" + `, context).then(out => console.log(out), error => console.log("the run threw: " + (error && error.stack || error)));
`

func TestPageSavesBatchRun(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node: the page's script cannot be run")
	}
	out, err := exec.Command(node, "-e", savesBatchRunChecks, "frontend").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, problem := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if problem != "" {
			t.Error(problem)
		}
	}
}
