// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os/exec"
	"strings"
	"testing"
)

// exfatChecks runs in node over the folder of the page, as consoleChecks does, and prints one line for each thing
// Compress does not do or say as it should now that it makes an .exfat image by default: the mode it reads, the
// steps of a row, the names an image cannot hold, what its end card sends, the FAT32 dialog, Compare levels and
// the warning before Start of a file that is compressed already. argv: the folder.
const exfatChecks = `
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const dir = process.argv[1];
const element = () => ({ replaceChildren() {}, append() {}, classList: { toggle() {}, add() {}, remove() {}, contains: () => false }, style: {},
  dataset: {}, setAttribute() {}, removeAttribute() {}, content: { firstElementChild: { cloneNode: () => element() } }, querySelector: () => element() });
const elements = {};
const context = { navigator: {}, console, Promise, setTimeout: () => 0, clearTimeout() {} };
context.window = context;
context.document = { readyState: "loading", addEventListener() {}, getElementById: id => elements[id] || (elements[id] = element()), querySelectorAll: () => [],
  querySelector: () => element(), createElement: () => element(), body: element(), documentElement: element() };
vm.createContext(context);
let source = "";
for (const name of ["i18n/base.js", "i18n/en.js", "app.js"]) source += fs.readFileSync(path.join(dir, name), "utf8") + "\n;\n";
vm.runInContext(source, context);
vm.runInContext(` + "`" + `(async () => {
  const problems = [];
  const say = text => problems.push(text);
  // the mode Compress reads: any but p5z and folder is the .exfat image
  for (const [mode, want] of [["exfat", "exfat"], ["p5z", "p5z"], ["folder", "folder"], ["original", "exfat"], ["", "exfat"]]) {
    state.settings = Object.assign({}, state.settings, { Mode: mode });
    if (modeOf("compress") !== want) say("modeOf with Mode " + JSON.stringify(mode) + ": " + modeOf("compress"));
  }
  if (defaults.Mode !== "exfat") say("the default Made for: " + defaults.Mode);
  // the steps of an .exfat: made, read back by the engine, verified by the window, and its repair data
  if (JSON.stringify(stepsOf({ mode: "exfat", repair: 0 })) !== '["packing","reading_back","verifying"]') say("the steps: " + JSON.stringify(stepsOf({ mode: "exfat", repair: 0 })));
  if (JSON.stringify(stepsOf({ mode: "exfat", repair: 5 })) !== '["packing","reading_back","verifying","protecting"]') say("the steps with repair data: " + JSON.stringify(stepsOf({ mode: "exfat", repair: 5 })));
  if (!working.includes("reading_back") || typeof t("state_reading_back") !== "string") say("reading_back is not a state at work");
  // what a row of an .exfat says
  if (partText("bad_names:3") !== t("detail_bad_names")(3)) say("bad_names: " + partText("bad_names:3"));
  if (partText("exfat_not_a_game") !== t("detail_exfat_not_a_game")) say("exfat_not_a_game: " + partText("exfat_not_a_game"));
  if (partText("files_skipped:2") !== t("detail_files_skipped")(2)) say("files_skipped: " + partText("files_skipped:2"));
  if (partText("original_kept_not_stored") !== t("detail_original_kept_not_stored")) say("original_kept_not_stored: " + partText("original_kept_not_stored"));
  // 100 names given of 152: 100 lines and "and 52 more"; an unknown reason shows its code
  const lines = badNameLines(Array.from({ length: 100 }, (_, n) => ({ path: "f" + n, why: "too_long" })), 152);
  if (lines.length !== 101 || lines[100] !== t("badNamesMore")(52) || lines[0] !== "f0 — " + t("badWhy_too_long")) say("100 of 152 names: " + lines.length + " " + lines[0] + " " + lines[100]);
  if (badNameLines([{ path: "a: b.bin", why: "forbidden_char" }], 1)[0] !== "a: b.bin — " + t("badWhy_forbidden_char")) say("a name with a colon: " + badNameLines([{ path: "a: b.bin", why: "forbidden_char" }], 1));
  if (badNameLines([{ path: "z", why: "zzz" }], 1)[0] !== "z — zzz" || badNameLines([{ path: "z", why: "zzz" }], 1).length !== 1) say("an unknown reason: " + badNameLines([{ path: "z", why: "zzz" }], 1));
  for (const why of ["forbidden_char", "not_utf8", "too_long", "not_nfc", "replacement_char", "case_clash", "too_deep", "path_too_long", "file_and_folder", "folder_too_big", "reserved", "empty"])
    if (typeof t("badWhy_" + why) !== "string") say("no text for the reason " + why);
  // a row keeps the names of its event, and a new run clears them
  {
    const row = { section: "compress", path: "D:/g", game: { Name: "Copper Vale", OriginalSize: 10 }, warnings: [], state: "", detail: "", tr: document.createElement("tr"), names: [] };
    state.job = { section: "compress", mode: "exfat", rows: [row], running: true, early: {} };
    onItem({ i: 0, state: "error", detail: "bad_names:2", names: [{ path: "a", why: "too_long" }] });
    if (!row.names || row.names.length !== 1) say("the names of the event: " + JSON.stringify(row.names));
    onItem({ i: 0, state: "packing", detail: "" });
    if (row.names.length) say("names kept by a later event: " + JSON.stringify(row.names));
    state.job = null;
  }
  // the end card sends what Compress made well: an .exfat as a .p5z
  const job = { section: "compress", mode: "exfat", rows: [{ state: "ok", out: "D:/a.exfat" }, { state: "error", out: "D:/b.exfat" }] };
  if (madeSendable(job).join() !== "D:/a.exfat" || madeSendable(Object.assign({}, job, { mode: "folder" })).length) say("the .exfat made: " + madeSendable(job));
  if (nextStep({ mode: "exfat", rows: [] }) !== t("nextExfat")) say("the next step of an .exfat: " + nextStep({ mode: "exfat", rows: [] }));
  // the room of an image, as jobs.exfatRoom counts it
  if (exfatRoom(1073741824) !== 68222976) say("exfatRoom(1 GiB): " + exfatRoom(1073741824));
  if (exfatRoom(200 * 1048576 * 1024) !== 512 * 1048576 + 200 * 1048576 * 1024 / 16384 + 1048576) say("exfatRoom(200 GiB): " + exfatRoom(200 * 1048576 * 1024));
  // the FAT32 dialog: its own words for an .exfat
  if (JSON.stringify(fat32Texts("exfat")) !== '["fat32TextExfat","fat32AnywayExfat"]' || fat32Texts("p5z")[0] !== "fat32Text") say("fat32Texts: " + JSON.stringify(fat32Texts("exfat")));
  {
    let asked = 0, planned = 0;
    ask = () => { asked++; return Promise.resolve("anyway"); };
    line = () => ({});
    window.go = { main: { App: { Plan: async (section, items, opts) => { planned++; return [{ Item: { Name: "A", OriginalSize: 10 }, Warnings: [], Block: opts.ContinueFat32 ? "" : "fat32_too_big_exfat" }]; } } } };
    state.setup = { builtInRuntime: "B" };
    const opts = { Mode: "exfat", Runtime: "" };
    const plans = await plan("compress", [{ section: "compress", game: { Name: "A" }, path: "D:/A", warnings: [] }], opts);
    if (asked !== 1 || !opts.ContinueFat32 || !plans || planned !== 2) say("the FAT32 dialog of an .exfat: asked " + asked + ", planned " + planned);
    if ($("fat32-text").textContent !== t("fat32TextExfat") || $("fat32-anyway").textContent !== t("fat32AnywayExfat")) say("the FAT32 dialog's words: " + $("fat32-text").textContent);
  }
  // Compare levels in .exfat mode: the folder's figures and the room of the image
  if (levelMade({ P5zSize: 5, FolderSize: 1073741824, P5zSeconds: 1, FolderSeconds: 2 }, "exfat").made !== 1073741824 + 68222976) say("levelMade exfat");
  if (levelMade({ P5zSize: 5, FolderSize: 7, P5zSeconds: 1, FolderSeconds: 2 }, "p5z").made !== 5 || levelMade({ P5zSize: 5, FolderSize: 7, P5zSeconds: 1, FolderSeconds: 2 }, "folder").made !== 7) say("levelMade p5z, folder");
  if (levelMade({ P5zSize: 5, FolderSize: 7, P5zSeconds: 1, FolderSeconds: 2 }, "exfat").seconds !== 2) say("levelMade seconds");
  for (const [mode, head, key] of [["exfat", ".exfat", "forExfat"], ["p5z", ".p5z", "forP5z"], ["folder", t("levelsFolder"), "forFolder"]]) {
    state.settings = Object.assign({}, state.settings, { Mode: mode, Level: 19 });
    paintLevels({ row: { game: { Name: "Copper Vale", OriginalSize: 10 } }, rows: [], running: false, result: null, error: "" });
    if ($("levels-size-head").textContent.replace(/\u200E/g, "") !== head) say("the head of the sizes in " + mode + ": " + $("levels-size-head").textContent);
    if ($("levels-for").textContent !== t("madeFor") + ": " + t(key)) say("the line of the levels in " + mode + ": " + $("levels-for").textContent);
  }
  return problems.join("\\n");
})()` + "`" + `, context).then(out => console.log(out), error => console.log("fails: " + error.stack));
`

// estimateChecks: the warning before Start of a file that is compressed already. It shows when the estimate of the
// level chosen says what Made for makes would not be smaller than the file; it never shows for a folder, a dump
// folder, a smaller estimate or a row that ran, and never stops Start; it is asked once per row and level, only of a
// file that can be compressed already, and that row's estimate is cancelled when the row goes, Made for becomes
// Folder or a queue starts. argv: the folder.
const estimateChecks = `
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const dir = process.argv[1];
const element = () => ({ replaceChildren() {}, append() {}, classList: { toggle() {}, add() {}, remove() {}, contains: () => false }, style: {},
  dataset: {}, setAttribute() {}, removeAttribute() {}, addEventListener() {}, content: { firstElementChild: { cloneNode: () => element() } }, querySelector: () => element() });
const context = { navigator: {}, console, Promise, setTimeout: () => 0, clearTimeout() {} };
context.window = context;
context.document = { readyState: "loading", addEventListener() {}, getElementById: () => element(), querySelectorAll: () => [],
  querySelector: () => element(), createElement: () => element(), body: element(), documentElement: element() };
vm.createContext(context);
let source = "";
for (const name of ["i18n/base.js", "i18n/en.js", "app.js"]) source += fs.readFileSync(path.join(dir, name), "utf8") + "\n;\n";
vm.runInContext(source, context);
vm.runInContext(` + "`" + `(async () => {
  const problems = [];
  const say = text => problems.push(text);
  const GB = 1073741824;
  // the page is not drawn here: what it asks the window is what is checked
  render = () => {};
  toast = () => {};
  // a PS5 package of 6.9 GB compressed already, and a dump folder; an estimate given is the one of level 19
  const pkg = () => ({ Name: "Copper Vale", TitleID: "PPSA01234", Kind: "fpkg", OriginalSize: 9 * GB, ImageSize: 6.9 * GB, Compressed: true, Packed: false });
  const row = (game, more) => {
    const r = Object.assign({ section: "compress", path: "D:/Copper Vale.pkg", game, warnings: [], state: "", detail: "", error: "", tr: document.createElement("tr"), estimates: {} }, more || {});
    if (more && "estimate" in more) { r.estimates = more.estimate === undefined ? {} : { 19: more.estimate }; delete r.estimate; }
    return r;
  };
  const bigger = { Level: 19, P5zSize: 7.0 * GB, FolderSize: 6.95 * GB, P5zSeconds: 1, FolderSeconds: 1 };
  const smaller = { Level: 19, P5zSize: 3 * GB, FolderSize: 3.2 * GB, P5zSeconds: 1, FolderSeconds: 1 };
  const warned = r => rowWarnings(r).some(w => w.indexOf(t("notSmaller")(".p5z", "").slice(0, 12)) === 0);
  state.settings = Object.assign({}, state.settings, { Level: 19 });
  // shown: a .p5z or an .exfat not smaller than the file, with the kind and the estimate in it
  state.settings = Object.assign({}, state.settings, { Mode: "p5z" });
  if (estimateWarning(row(pkg(), { estimate: bigger })) !== t("notSmaller")(".p5z", size(7.0 * GB))) say("a .p5z of 7.0 GB of a 6.9 GB package: " + estimateWarning(row(pkg(), { estimate: bigger })));
  if (!warned(row(pkg(), { estimate: bigger }))) say("the row does not warn: " + rowWarnings(row(pkg(), { estimate: bigger })));
  state.settings = Object.assign({}, state.settings, { Mode: "exfat" });
  const image = bigger.FolderSize + exfatRoom(bigger.FolderSize);
  if (estimateWarning(row(pkg(), { estimate: bigger })) !== t("notSmaller")(".exfat", size(image))) say("an .exfat: " + estimateWarning(row(pkg(), { estimate: bigger })));
  // about the same size counts: within 2 %
  if (!estimateWarning(row(pkg(), { estimate: Object.assign({}, bigger, { FolderSize: 6.75 * GB }) }))) say("an .exfat of about the same size");
  // not shown: smaller, a folder, nothing estimated yet, failed, a dump folder, a row that ran or is in a queue
  if (estimateWarning(row(pkg(), { estimate: smaller }))) say("a smaller .exfat warns");
  state.settings = Object.assign({}, state.settings, { Mode: "p5z" });
  if (estimateWarning(row(pkg(), { estimate: smaller }))) say("a smaller .p5z warns");
  state.settings = Object.assign({}, state.settings, { Mode: "folder" });
  if (estimateWarning(row(pkg(), { estimate: bigger }))) say("a folder warns");
  state.settings = Object.assign({}, state.settings, { Mode: "exfat" });
  for (const estimate of [undefined, "asking", "failed"]) if (estimateWarning(row(pkg(), { estimate }))) say("warns with the estimate " + estimate);
  for (const st of ["ok", "error", "waiting", "packing"]) if (estimateWarning(row(pkg(), { estimate: bigger, state: st }))) say("warns in the state " + st);
  const dump = { Name: "Copper Vale", TitleID: "PPSA01234", Kind: "folder", OriginalSize: 9 * GB, ImageSize: 0 };
  if (estimateWarning(row(dump, { estimate: bigger }))) say("a dump folder warns");
  // the estimate is of a level: another level chosen says nothing until it is asked of that one
  state.settings.Level = 12;
  if (estimateWarning(row(pkg(), { estimate: bigger }))) say("the estimate of level 19 is said at level 12");
  if (!wantsEstimate(row(pkg(), { estimate: bigger }))) say("level 12 is not asked once 19 was");
  state.settings.Level = 19;
  // asked only of a file that can be compressed already: a PFS container, a package, a compressed image, a game
  // packed already; never of an uncompressed image, a dump folder, a DLC or for a folder's Made for
  const image1 = (game) => row(Object.assign({ Name: "Copper Vale", TitleID: "PPSA01234", OriginalSize: 9 * GB, ImageSize: 9 * GB, Packed: false }, game));
  for (const game of [{ Kind: "fpkg" }, { Kind: "pfsc" }, { Kind: "pfs", Compressed: true }, { Kind: "exfat", Packs: "zstd", Packed: true }, { Kind: "exfat", Packs: "lz4" }])
    if (!wantsEstimate(image1(game))) say("not estimated: " + JSON.stringify(game));
  for (const game of [{ Kind: "exfat" }, { Kind: "ufs2" }, { Kind: "pfs" }, { Kind: "folder", ImageSize: 0, Compressed: true }])
    if (wantsEstimate(image1(game))) say("estimated, though it can never be smaller: " + JSON.stringify(game));
  if (wantsEstimate(row(dump))) say("a dump folder is estimated");
  if (wantsEstimate(row(Object.assign(pkg(), { Content: "dlc" })))) say("a DLC is estimated");
  if (wantsEstimate(row(pkg(), { estimate: bigger })) || wantsEstimate(row(pkg(), { estimate: "asking" })) || wantsEstimate(row(pkg(), { estimate: "failed" }))) say("estimated twice");
  state.settings = Object.assign({}, state.settings, { Mode: "folder" });
  if (wantsEstimate(row(pkg()))) say("estimated for a folder");
  state.settings = Object.assign({}, state.settings, { Mode: "exfat" });
  // once per row and level, one at a time, and the window writes nothing for it (Estimate, not a queue)
  const calls = [];
  let answer = null;
  window.go = { main: { App: {
    Estimate: (item, level) => { calls.push("Estimate " + item.Path + " " + level); return new Promise(resolve => { answer = resolve; }); },
    CancelEstimate: path => { calls.push("CancelEstimate " + path); return Promise.resolve(); },
  } } };
  const a = row(pkg(), { path: "D:/a.pkg" }), b = row(pkg(), { path: "D:/b.pkg" }), c = row(dump, { path: "D:/c" });
  a.game.Path = "D:/a.pkg"; b.game.Path = "D:/b.pkg"; c.game.Path = "D:/c";
  state.lists.compress = [a, b, c];
  state.busy = false;
  askEstimates();
  askEstimates();
  if (calls.join() !== "Estimate D:/a.pkg 19") say("asked: " + calls);
  answer(bigger);
  for (let n = 0; n < 5; n++) await Promise.resolve();
  if (a.estimates[19] !== bigger) say("the estimate is not kept: " + JSON.stringify(a.estimates));
  if (calls.join() !== "Estimate D:/a.pkg 19,Estimate D:/b.pkg 19") say("the next one: " + calls);
  // the row at work removed: its estimate, and only that one, is cancelled
  calls.length = 0;
  removeRow(b);
  if (calls.join() !== "CancelEstimate D:/b.pkg") say("removing the row does not cancel its estimate: " + calls);
  answer(Promise.reject(new Error("cancelled")));
  for (let n = 0; n < 5; n++) await Promise.resolve();
  if (state.lists.compress.includes(b)) say("the row was not removed");
  // Made for switched to Folder: the estimate at work stops, and none is asked
  const d = row(pkg(), { path: "D:/d.pkg" });
  d.game.Path = "D:/d.pkg";
  state.lists.compress = [a, d];
  calls.length = 0;
  askEstimates();
  if (calls.join() !== "Estimate D:/d.pkg 19") say("asked of d: " + calls);
  calls.length = 0;
  state.settings = Object.assign({}, state.settings, { Mode: "folder" });
  askEstimates();
  if (calls.join() !== "CancelEstimate D:/d.pkg") say("Folder does not stop the estimate: " + calls);
  answer(Promise.reject(new Error("cancelled")));
  for (let n = 0; n < 5; n++) await Promise.resolve();
  if (calls.some(call => call.startsWith("Estimate"))) say("asked for a folder: " + calls);
  state.settings = Object.assign({}, state.settings, { Mode: "exfat" });
  // a queue that starts cancels the estimate at work
  calls.length = 0;
  askEstimates();
  if (calls.join() !== "Estimate D:/d.pkg 19") say("asked of d again: " + calls);
  calls.length = 0;
  state.settings.LastDest = "D:/out";
  window.go.main.App.Plan = async () => [];
  await startQueue("", [a]);
  if (calls.join() !== "CancelEstimate D:/d.pkg") say("a queue that starts does not cancel the estimate: " + calls);
  // cancelled, it is asked again later, once nothing else runs
  answer(Promise.reject(new Error("cancelled")));
  for (let n = 0; n < 5; n++) await Promise.resolve();
  if (d.estimates[19] !== undefined && d.estimates[19] !== "asking") say("a cancelled estimate is kept as " + JSON.stringify(d.estimates));
  // a warned row still goes: Start takes it as any other
  answer(bigger);
  for (let n = 0; n < 5; n++) await Promise.resolve();
  if (!warned(a)) say("a is not warned: " + rowWarnings(a));
  calls.length = 0;
  Object.assign(window.go.main.App, {
    Plan: async (section, items) => items.map(item => ({ Item: item, Block: "", Warnings: [], Replace: [], Out: "D:/out/a.exfat" })),
    Space: async () => [],
    Start: async (section, items) => { calls.push("Start " + items.map(item => item.Path).join()); },
  });
  state.deleteOriginals = false;
  await startQueue("", [a]);
  if (!calls.includes("Start D:/a.pkg")) say("a warned row does not start: " + calls);
  return problems.join("\\n");
})()` + "`" + `, context).then(out => console.log(out), error => console.log("fails: " + error.stack));
`

func runPageChecks(t *testing.T, script string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node: the page's script cannot be run")
	}
	out, err := exec.Command(node, "-e", script, "frontend").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, problem := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if problem != "" {
			t.Error(problem)
		}
	}
}

// TestPageExfatCompress: Compress makes an .exfat image by default, with its steps, its names, its FAT32 words, its
// end card and its Compare levels.
func TestPageExfatCompress(t *testing.T) { runPageChecks(t, exfatChecks) }

// TestPageEstimateWarning: a file compressed already is said before Start, when the estimate says what Made for
// makes would not be smaller, and never blocks it.
func TestPageEstimateWarning(t *testing.T) { runPageChecks(t, estimateChecks) }
