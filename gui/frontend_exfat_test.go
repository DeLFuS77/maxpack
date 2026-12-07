// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os/exec"
	"strings"
	"testing"
)

// exfatChecks runs in node over the folder of the page, as consoleChecks does, and prints one line for each thing
// Convert does not do or say as it should now that it makes an .exfat image by default: the mode it reads, the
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
  // the mode Settings keeps, which Convert all to starts at: any but p5z and folder is the .exfat image
  for (const [mode, want] of [["exfat", "exfat"], ["p5z", "p5z"], ["folder", "folder"], ["original", "exfat"], ["", "exfat"]]) {
    state.settings = Object.assign({}, state.settings, { Mode: mode });
    if (savedMode() !== want) say("savedMode with Mode " + JSON.stringify(mode) + ": " + savedMode());
  }
  if (defaults.Mode !== "exfat") say("the default Mode: " + defaults.Mode);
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
  for (const why of ["forbidden_char", "not_utf8", "not_ascii", "too_long", "not_nfc", "replacement_char", "case_clash", "too_deep", "path_too_long", "file_and_folder", "folder_too_big", "reserved", "empty"])
    if (typeof t("badWhy_" + why) !== "string") say("no text for the reason " + why);
  // the reasons that are exFAT's own rules say exFAT in an .exfat's list, and words that hold for any format in the
  // others' (a .pkg's, a PFS or UFS2 image's: other characters, 64 levels); the others are the same for all
  for (const why of ["forbidden_char", "too_deep"]) {
    const exfat = badNameLines([{ path: "a", why }], 1, "exfat")[0], other = badNameLines([{ path: "a", why }], 1, "")[0];
    if (exfat !== "a — " + t("badWhy_" + why + "_exfat") || other !== "a — " + t("badWhy_" + why) || exfat === other) say("the reason " + why + ": " + exfat + " | " + other);
  }
  if (/exFAT|32/.test(t("badWhy_forbidden_char") + t("badWhy_too_deep"))) say("a reason for any format names exFAT's rules: " + t("badWhy_forbidden_char") + " | " + t("badWhy_too_deep"));
  if (badNameLines([{ path: "a", why: "too_long" }], 1, "exfat")[0] !== "a — " + t("badWhy_too_long")) say("a reason of every format in an .exfat: " + badNameLines([{ path: "a", why: "too_long" }], 1, "exfat"));
  // a row keeps the names of its event, and a new run clears them
  {
    const row = { section: "convert", path: "D:/g", game: { Name: "Copper Vale", OriginalSize: 10 }, warnings: [], state: "", detail: "", tr: document.createElement("tr"), names: [] };
    state.job = { section: "convert", mode: "exfat", rows: [row], running: true, early: {} };
    onItem({ i: 0, state: "error", detail: "bad_names:2", names: [{ path: "a", why: "too_long" }] });
    if (!row.names || row.names.length !== 1) say("the names of the event: " + JSON.stringify(row.names));
    onItem({ i: 0, state: "packing", detail: "" });
    if (row.names.length) say("names kept by a later event: " + JSON.stringify(row.names));
    state.job = null;
  }
  // the end card sends what Convert made well: an .exfat as a .p5z
  const job = { section: "convert", mode: "exfat", rows: [{ state: "ok", out: "D:/a.exfat" }, { state: "error", out: "D:/b.exfat" }] };
  if (madeSendable(job).join() !== "D:/a.exfat" || madeSendable(Object.assign({}, job, { mode: "folder" })).length) say("the .exfat made: " + madeSendable(job));
  if (nextStep({ mode: "exfat", rows: [] }) !== t("nextExfat")) say("the next step of an .exfat: " + nextStep({ mode: "exfat", rows: [] }));
  // the room of an image, as jobs.exfatRoom counts it
  if (exfatRoom(1073741824) !== 68222976) say("exfatRoom(1 GiB): " + exfatRoom(1073741824));
  if (exfatRoom(200 * 1048576 * 1024) !== 512 * 1048576 + 200 * 1048576 * 1024 / 16384 + 1048576) say("exfatRoom(200 GiB): " + exfatRoom(200 * 1048576 * 1024));
  // and a cluster of 64 KiB for each file of the game, as Compare levels and the estimate count it
  if (exfatRoom(1073741824, 18) !== 68222976 + 18 * 65536) say("exfatRoom(1 GiB, 18 files): " + exfatRoom(1073741824, 18));
  for (const files of [4096, 4097, 100000]) if (exfatRoom(1073741824, files) !== 68222976 + 256 * 1048576) say("exfatRoom(1 GiB, " + files + " files): " + exfatRoom(1073741824, files));
  if (levelMade({ FolderSize: 1073741824, FolderSeconds: 1 }, "exfat", 18).made !== 1073741824 + 68222976 + 18 * 65536) say("levelMade with 18 files: " + levelMade({ FolderSize: 1073741824 }, "exfat", 18).made);
  // the FAT32 dialog: its own words for an .exfat
  if (JSON.stringify(fat32Texts("exfat")) !== '["fat32TextExfat","fat32AnywayExfat"]' || fat32Texts("p5z")[0] !== "fat32Text") say("fat32Texts: " + JSON.stringify(fat32Texts("exfat")));
  {
    let asked = 0, planned = 0;
    ask = () => { asked++; return Promise.resolve("anyway"); };
    line = () => ({});
    window.go = { main: { App: { Plan: async (section, items, opts) => { planned++; return [{ Item: { Name: "A", OriginalSize: 10 }, Warnings: [], Block: opts.ContinueFat32 ? "" : "fat32_too_big_exfat" }]; } } } };
    state.setup = { builtInRuntime: "B" };
    const opts = { Mode: "exfat", Runtime: "" };
    const plans = await plan("convert", [{ section: "convert", game: { Name: "A" }, path: "D:/A", warnings: [] }], opts);
    if (asked !== 1 || !opts.ContinueFat32 || !plans || planned !== 2) say("the FAT32 dialog of an .exfat: asked " + asked + ", planned " + planned);
    if ($("fat32-text").textContent !== t("fat32TextExfat") || $("fat32-anyway").textContent !== t("fat32AnywayExfat")) say("the FAT32 dialog's words: " + $("fat32-text").textContent);
  }
  // Compare levels of an .exfat: the folder's figures and the room of the image
  if (levelMade({ P5zSize: 5, FolderSize: 1073741824, P5zSeconds: 1, FolderSeconds: 2 }, "exfat").made !== 1073741824 + 68222976) say("levelMade exfat");
  if (levelMade({ P5zSize: 5, FolderSize: 7, P5zSeconds: 1, FolderSeconds: 2 }, "p5z").made !== 5 || levelMade({ P5zSize: 5, FolderSize: 7, P5zSeconds: 1, FolderSeconds: 2 }, "folder").made !== 7) say("levelMade p5z, folder");
  if (levelMade({ P5zSize: 5, FolderSize: 7, P5zSeconds: 1, FolderSeconds: 2 }, "exfat").seconds !== 2) say("levelMade seconds");
  // the levels of a game are of what it packs to: its To, never what Settings makes
  for (const [mode, head, key] of [["exfat", ".exfat", "forExfat"], ["p5z", ".p5z", "forP5z"], ["folder", t("levelsFolder"), "toConsole"]]) {
    const packing = { to: mode, game: { Name: "Copper Vale", OriginalSize: 10, Destinations: ["exfat", "p5z", "folder"] } };
    state.settings = Object.assign({}, state.settings, { Mode: mode === "p5z" ? "exfat" : "p5z", Level: 19 });
    paintLevels({ row: packing, rows: [], running: false, result: null, error: "" });
    if ($("levels-size-head").textContent.replace(/\u200E/g, "") !== head) say("the head of the sizes in " + mode + ": " + $("levels-size-head").textContent);
    if ($("levels-for").textContent !== t("colTo") + ": " + t(key)) say("the levels of a row packed to " + mode + ": " + $("levels-for").textContent);
  }
  return problems.join("\\n");
})()` + "`" + `, context).then(out => console.log(out), error => console.log("fails: " + error.stack));
`

// estimateChecks: the warning before Start of a file that is compressed already. It shows when the estimate of the
// level chosen says what the row's To makes would not be smaller than the file; it never shows for a folder, a dump
// folder, a smaller estimate or a row that ran, and never stops Start; it is asked once per row, level and To, only of
// a file that can be compressed already, and that row's estimate is cancelled when the row goes, its To becomes a
// folder or a queue starts. argv: the folder.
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
  // a row of Convert becomes what to says (Settings' Mode, which says otherwise, is not what it reads)
  let to = "exfat";
  state.settings = Object.assign({}, state.settings, { Mode: "folder" });
  const row = (game, more) => {
    game.Destinations = ["exfat", "p5z", "folder"];
    const r = Object.assign({ section: "convert", path: "D:/Copper Vale.pkg", game, to, warnings: [], state: "", detail: "", error: "", tr: document.createElement("tr"), estimates: {} }, more || {});
    if (more && "estimate" in more) { r.estimates = more.estimate === undefined ? {} : { ["19:" + r.to]: more.estimate }; delete r.estimate; }
    return r;
  };
  const bigger = { Level: 19, P5zSize: 7.0 * GB, FolderSize: 6.95 * GB, P5zSeconds: 1, FolderSeconds: 1 };
  const smaller = { Level: 19, P5zSize: 3 * GB, FolderSize: 3.2 * GB, P5zSeconds: 1, FolderSeconds: 1 };
  const warned = r => rowWarnings(r).some(w => w.indexOf(t("notSmaller")(".p5z", "").slice(0, 12)) === 0);
  state.settings = Object.assign({}, state.settings, { Level: 19 });
  // shown: a .p5z or an .exfat not smaller than the file, with the kind and the estimate in it
  to = "p5z";
  if (estimateWarning(row(pkg(), { estimate: bigger })) !== t("notSmaller")(".p5z", size(7.0 * GB))) say("a .p5z of 7.0 GB of a 6.9 GB package: " + estimateWarning(row(pkg(), { estimate: bigger })));
  if (!warned(row(pkg(), { estimate: bigger }))) say("the row does not warn: " + rowWarnings(row(pkg(), { estimate: bigger })));
  to = "exfat";
  const image = bigger.FolderSize + exfatRoom(bigger.FolderSize);
  if (estimateWarning(row(pkg(), { estimate: bigger })) !== t("notSmaller")(".exfat", size(image))) say("an .exfat: " + estimateWarning(row(pkg(), { estimate: bigger })));
  // about the same size counts: within 2 %
  if (!estimateWarning(row(pkg(), { estimate: Object.assign({}, bigger, { FolderSize: 6.75 * GB }) }))) say("an .exfat of about the same size");
  // not shown: smaller, a folder, nothing estimated yet, failed, a dump folder, a row that ran or is in a queue
  if (estimateWarning(row(pkg(), { estimate: smaller }))) say("a smaller .exfat warns");
  to = "p5z";
  if (estimateWarning(row(pkg(), { estimate: smaller }))) say("a smaller .p5z warns");
  to = "folder";
  if (estimateWarning(row(pkg(), { estimate: bigger }))) say("a folder warns");
  to = "exfat";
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
  // packed already; never of an uncompressed image, a dump folder, a DLC or one to a folder
  const image1 = (game) => row(Object.assign({ Name: "Copper Vale", TitleID: "PPSA01234", OriginalSize: 9 * GB, ImageSize: 9 * GB, Packed: false }, game));
  for (const game of [{ Kind: "fpkg" }, { Kind: "pfsc" }, { Kind: "pfs", Compressed: true }, { Kind: "exfat", Packs: "lz4" }])
    if (!wantsEstimate(image1(game))) say("not estimated: " + JSON.stringify(game));
  // a game packed already with zstd packs (an .exfat MaxPack or another tool made): the engine samples none, and
  // its row says, with no estimate, that what its To makes would take about the same as its file
  const zstdImage = { Kind: "exfat", Packs: "zstd", Packed: true, ImageSize: 8 * GB };
  if (wantsEstimate(image1(zstdImage))) say("a game packed already with zstd is sampled");
  // packed again (Keep packs off): no warning, its size cannot be told beforehand
  state.settings.KeepPacks = false;
  if (wantsEstimate(image1(zstdImage))) say("packed again, it is sampled");
  if (estimateWarning(image1(zstdImage))) say("packed again, it warns: " + estimateWarning(image1(zstdImage)));
  if (rowWarnings(image1(zstdImage)).some(w => w.indexOf(t("packedRepack")(19)) === 0)) say("packed again, the row warns");
  // its packs kept: about the same as its file
  state.settings.KeepPacks = true;
  if (estimateWarning(image1(zstdImage)) !== t("packedSame")(".exfat", size(8 * GB))) say("a packed .exfat: " + estimateWarning(image1(zstdImage)));
  if (!rowWarnings(image1(zstdImage)).includes(t("packedSame")(".exfat", size(8 * GB)))) say("the packed row does not warn: " + rowWarnings(image1(zstdImage)));
  to = "p5z";
  if (estimateWarning(image1(zstdImage)) !== t("packedSame")(".p5z", size(8 * GB))) say("a packed image for a .p5z: " + estimateWarning(image1(zstdImage)));
  to = "folder";
  if (estimateWarning(image1(zstdImage))) say("a packed image warns for a folder");
  to = "exfat";
  if (estimateWarning(image1(Object.assign({}, zstdImage, { Content: "dlc" })))) say("a packed DLC warns");
  for (const st of ["ok", "waiting"]) if (estimateWarning(row(zstdImage, { state: st }))) say("a packed image warns in the state " + st);
  state.settings.KeepPacks = false;
  for (const game of [{ Kind: "exfat" }, { Kind: "ufs2" }, { Kind: "pfs" }, { Kind: "folder", ImageSize: 0, Compressed: true }])
    if (wantsEstimate(image1(game))) say("estimated, though it can never be smaller: " + JSON.stringify(game));
  if (wantsEstimate(row(dump))) say("a dump folder is estimated");
  if (wantsEstimate(row(Object.assign(pkg(), { Content: "dlc" })))) say("a DLC is estimated");
  if (wantsEstimate(row(pkg(), { estimate: bigger })) || wantsEstimate(row(pkg(), { estimate: "asking" })) || wantsEstimate(row(pkg(), { estimate: "failed" }))) say("estimated twice");
  to = "folder";
  if (wantsEstimate(row(pkg()))) say("estimated for a folder");
  to = "exfat";
  // once per row and level, one at a time, and the window writes nothing for it (Estimate, not a queue)
  const calls = [];
  let answer = null;
  window.go = { main: { App: {
    Estimate: (item, level) => { calls.push("Estimate " + item.Path + " " + level); return new Promise(resolve => { answer = resolve; }); },
    CancelEstimate: path => { calls.push("CancelEstimate " + path); return Promise.resolve(); },
  } } };
  const a = row(pkg(), { path: "D:/a.pkg" }), b = row(pkg(), { path: "D:/b.pkg" }), c = row(dump, { path: "D:/c" });
  a.game.Path = "D:/a.pkg"; b.game.Path = "D:/b.pkg"; c.game.Path = "D:/c";
  state.lists.convert = [a, b, c];
  state.busy = false;
  askEstimates();
  askEstimates();
  if (calls.join() !== "Estimate D:/a.pkg 19") say("asked: " + calls);
  answer(bigger);
  for (let n = 0; n < 5; n++) await Promise.resolve();
  if (!a.estimates["19:exfat"] || a.estimates["19:exfat"].P5zSize !== bigger.P5zSize) say("the estimate is not kept: " + JSON.stringify(a.estimates));
  if (calls.join() !== "Estimate D:/a.pkg 19,Estimate D:/b.pkg 19") say("the next one: " + calls);
  // the row at work removed: its estimate, and only that one, is cancelled
  calls.length = 0;
  removeRow(b);
  if (calls.join() !== "CancelEstimate D:/b.pkg") say("removing the row does not cancel its estimate: " + calls);
  answer(Promise.reject(new Error("cancelled")));
  for (let n = 0; n < 5; n++) await Promise.resolve();
  if (state.lists.convert.includes(b)) say("the row was not removed");
  // its To switched to a folder: the estimate at work stops, and none is asked
  const d = row(pkg(), { path: "D:/d.pkg" });
  d.game.Path = "D:/d.pkg";
  state.lists.convert = [a, d];
  calls.length = 0;
  askEstimates();
  if (calls.join() !== "Estimate D:/d.pkg 19") say("asked of d: " + calls);
  calls.length = 0;
  d.to = "folder";
  askEstimates();
  if (calls.join() !== "CancelEstimate D:/d.pkg") say("Folder does not stop the estimate: " + calls);
  answer(Promise.reject(new Error("cancelled")));
  for (let n = 0; n < 5; n++) await Promise.resolve();
  if (calls.some(call => call.startsWith("Estimate"))) say("asked for a folder: " + calls);
  d.to = "exfat";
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
  if (d.estimates["19:exfat"] !== undefined && d.estimates["19:exfat"] !== "asking") say("a cancelled estimate is kept as " + JSON.stringify(d.estimates));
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

// buttonChecks: the Estimate button of Convert. It estimates every game of the list at the level of now and for each
// row's To, says on each row what it would give (or that it would be no smaller, or why there is none), keeps that per
// level and To, becomes Stop estimating while it runs, and never stops Start. argv: the folder.
const buttonChecks = `
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const dir = process.argv[1];
const element = () => ({ replaceChildren() {}, append() {}, classList: { toggle() {}, add() {}, remove() {}, contains: () => false }, style: {},
  dataset: {}, setAttribute() {}, removeAttribute() {}, addEventListener() {}, content: { firstElementChild: { cloneNode: () => element() } }, querySelector: () => element() });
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
  const GB = 1073741824;
  render = () => {};
  toast = () => {};
  const settle = async () => { for (let n = 0; n < 8; n++) await Promise.resolve(); };
  const row = (p, game) => ({ section: "convert", to: "exfat", path: p, game: Object.assign({ Name: "Copper Vale", TitleID: "PPSA01234", Path: p, Packed: false, Destinations: ["exfat", "p5z", "folder"] }, game),
    warnings: [], state: "", detail: "", error: "", tr: document.createElement("tr"), estimates: {}, names: [] });
  const dump = row("D:/Copper Vale", { Kind: "folder", OriginalSize: 10 * GB });
  const pkg = row("D:/Iron Harbor.pkg", { Kind: "fpkg", OriginalSize: 9 * GB, ImageSize: 6.9 * GB, Compressed: true });
  const odd = row("D:/Quiet Tide", { Kind: "folder", OriginalSize: 2 * GB });
  const dlc = row("D:/Copper Vale DLC", { Kind: "folder", Content: "dlc", OriginalSize: GB });
  const packed = row("D:/Copper Vale.exfat", { Kind: "exfat", Packs: "zstd", Packed: true, OriginalSize: 8 * GB, ImageSize: 8.2 * GB, MaxpackImage: true });
  state.lists.convert = [dump, pkg, packed, odd, dlc];
  state.settings = Object.assign({}, state.settings, { Mode: "folder", Level: 19 });
  const toAll = to => { for (const r of state.lists.convert) r.to = to; };
  state.setup = { builtInRuntime: "B" };
  state.section = "convert";
  state.busy = false;
  const calls = [];
  let finish = null;
  window.go = { main: { App: {
    EstimateGames: (items, level) => { calls.push("EstimateGames " + items.map(item => item.Path).join() + " " + level); return new Promise((resolve, reject) => { finish = { resolve, reject }; }); },
    StopEstimates: () => { calls.push("StopEstimates"); return Promise.resolve(); },
    Estimate: () => new Promise(() => {}),
    CancelEstimate: () => Promise.resolve(),
  } } };
  // the button: Estimate, beside Start, in Convert, with its hint
  paintStart();
  if ($("estimate").hidden || $("estimate").textContent !== t("estimateGo") || $("estimate").disabled) say("the button before: " + $("estimate").hidden + " " + $("estimate").textContent);
  if (typeof t("estimateHint") !== "string" || !t("estimateHint")) say("no hint");
  // every game but the DLC, in the order of the list, at the level chosen; the button stops it while it runs
  const running = estimateAll();
  await settle();
  if (calls.join() !== "EstimateGames D:/Copper Vale,D:/Iron Harbor.pkg,D:/Quiet Tide 19") say("asked: " + calls);
  if ($("estimate").textContent !== t("estimateStop") || $("estimate").disabled) say("the button while it runs: " + $("estimate").textContent);
  // a game packed already is not sampled (the engine refuses it): its row says at once what it would take, with its
  // packs kept; packed again, that it is packed again at the level and its size cannot be told beforehand
  if (estimateLineText(packed) !== t("packedRepack")(19)) say("a packed .exfat, packed again: " + estimateLineText(packed));
  state.settings.KeepPacks = true;
  if (estimateLineText(packed) !== t("packedSame")(".exfat", size(8.2 * GB))) say("a packed .exfat, its packs kept: " + estimateLineText(packed));
  state.settings.KeepPacks = false;
  // each row as the window tells it: smaller, no smaller, and one with nothing to pack
  const folderRow = { Level: 19, P5zSize: 6 * GB, FolderSize: 7 * GB, P5zSeconds: 200, FolderSeconds: 240 };
  const pkgRow = { Level: 19, P5zSize: 7 * GB, FolderSize: 6.95 * GB, P5zSeconds: 100, FolderSeconds: 100 };
  onEstimateRow({ I: 0, Path: dump.path, Level: 19, Row: folderRow, Error: "" });
  onEstimateRow({ I: 1, Path: pkg.path, Level: 19, Row: pkgRow, Error: "" });
  onEstimateRow({ I: 2, Path: odd.path, Level: 19, Row: {}, Error: "bad_input" });
  const made = folderRow.FolderSize + exfatRoom(folderRow.FolderSize);
  const want = t("estimateRow")(size(10 * GB), size(made), Math.round((1 - made / (10 * GB)) * 100), time(240));
  if (estimateLineText(dump) !== want) say("a game that gets smaller: " + estimateLineText(dump) + ", not " + want);
  const pkgMade = pkgRow.FolderSize + exfatRoom(pkgRow.FolderSize);
  if (estimateLineText(pkg) !== t("estimateNoSmaller")(size(6.9 * GB), size(pkgMade))) say("a package no smaller: " + estimateLineText(pkg));
  if (estimateLineText(odd) !== t("estimateNone")(detailText("bad_input"))) say("one not estimated: " + estimateLineText(odd));
  // the warning before Start reads the same figures
  if (estimateWarning(pkg) !== t("notSmaller")(".exfat", size(pkgMade))) say("the warning of the package: " + estimateWarning(pkg));
  if (estimateWarning(dump) || estimateWarning(odd)) say("a dump warns");
  finish.resolve([]);
  await running;
  if ($("estimate").textContent !== t("estimateGo")) say("the button after: " + $("estimate").textContent);
  // kept per level and To: another says nothing until estimated, and comes back (Settings' Mode is not what it reads)
  toAll("p5z");
  if (estimateLineText(dump) || estimateWarning(pkg)) say("the .exfat figures said for a .p5z: " + estimateLineText(dump));
  toAll("exfat");
  state.settings.Level = 12;
  if (estimateLineText(dump)) say("the level 19 figures said at 12: " + estimateLineText(dump));
  state.settings.Level = 19;
  if (estimateLineText(dump) !== want) say("back at 19: " + estimateLineText(dump));
  // the same for a .p5z: its own figures and time
  toAll("p5z");
  calls.length = 0;
  const again = estimateAll();
  await settle();
  onEstimateRow({ I: 0, Path: dump.path, Level: 19, Row: folderRow, Error: "" });
  if (estimateLineText(dump) !== t("estimateRow")(size(10 * GB), size(6 * GB), 40, time(200))) say("a .p5z: " + estimateLineText(dump));
  // pressed again while it runs: it stops, and what it did not reach says nothing
  await estimateAll();
  if (!calls.includes("StopEstimates")) say("Stop estimating: " + calls);
  if ($("estimate").disabled !== true) say("the button is not waiting for the stop");
  finish.reject(new Error("cancelled"));
  await again;
  if (pkg.estimates["19:p5z"] !== undefined || estimateLineText(pkg)) say("what it did not reach: " + JSON.stringify(pkg.estimates["19:p5z"]));
  // Start is never stopped by it: a run at work is stopped and the queue goes, with the rows it has figures of
  toAll("exfat");
  calls.length = 0;
  const third = estimateAll();
  await settle();
  state.settings.LastDest = "D:/out";
  Object.assign(window.go.main.App, {
    Plan: async (section, items) => items.map(item => ({ Item: item, Block: "", Warnings: [], Replace: [], Out: "D:/out/x.exfat" })),
    Space: async () => [],
    Start: async (section, items) => { calls.push("Start " + items.map(item => item.Path).join()); },
  });
  state.deleteOriginals = false;
  await startQueue();
  if (!calls.includes("StopEstimates") || !calls.includes("Start D:/Copper Vale,D:/Iron Harbor.pkg,D:/Copper Vale.exfat,D:/Quiet Tide")) say("Start during the estimates: " + calls);
  finish.reject(new Error("cancelled"));
  await third;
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

// TestPageExfatCompress: Convert makes an .exfat image by default, with its steps, its names, its FAT32 words, its
// end card and its Compare levels.
func TestPageExfatCompress(t *testing.T) { runPageChecks(t, exfatChecks) }

// TestPageEstimateWarning: a file compressed already is said before Start, when the estimate says what the row's To
// makes would not be smaller, and never blocks it.
func TestPageEstimateWarning(t *testing.T) { runPageChecks(t, estimateChecks) }

// TestPageEstimateButton: the Estimate button beside Start says what each game would give, per level and To.
func TestPageEstimateButton(t *testing.T) { runPageChecks(t, buttonChecks) }

// verifyChecks runs in node over the folder of the page, as exfatChecks does, and prints one line for each thing
// Verify and the repair data do not do or say as they should of an .exfat: one MaxPack made is verified and given
// repair data as a .p5z; one of another tool says it cannot be verified.
// argv: the folder.
const verifyChecks = `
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
try { console.log(vm.runInContext(` + "`" + `(() => {
  const problems = [];
  const say = text => problems.push(text);
  // what can be verified, and what can have repair data
  if (!(verifiable({ Kind: "exfat", MaxpackImage: true }) && !verifiable({ Kind: "exfat" }) && verifiable({ Kind: "p5z", Packed: true })))
    say("verifiable: " + [verifiable({ Kind: "exfat", MaxpackImage: true }), verifiable({ Kind: "exfat" }), verifiable({ Kind: "p5z", Packed: true })]);
  if (verifiable({ Kind: "folder" }) || !verifiable({ Kind: "folder", Packed: true }) || verifiable(null)) say("verifiable of a folder");
  if (!(protectable({ Kind: "exfat", MaxpackImage: true }) && !protectable({ Kind: "exfat" }) && !protectable({ Kind: "folder", Packed: true }) && protectable({ Kind: "p5z" })))
    say("protectable: " + [protectable({ Kind: "exfat", MaxpackImage: true }), protectable({ Kind: "exfat" }), protectable({ Kind: "folder", Packed: true })]);
  // what Verify takes, as the empty list says it
  if (JSON.stringify(takes.verify) !== '[[".p5z",""],[".exfat",""],[".ffpkg",""],[".ffpfs",""],[".ffpfsc",""],["","typePacked"]]') say("takes.verify: " + JSON.stringify(takes.verify));
  // an .exfat of another tool says it cannot be verified; MaxPack's says nothing
  const warnings = game => rowWarnings({ section: "verify", game, warnings: [], state: "", detail: "" });
  if (!warnings({ Kind: "exfat" }).includes(t("detail_not_maxpack"))) say("another tool's .exfat: " + warnings({ Kind: "exfat" }));
  if (warnings({ Kind: "exfat" }).includes(t("detail_not_packed"))) say("another tool's .exfat is said not compressed");
  if (warnings({ Kind: "exfat", MaxpackImage: true }).length) say("MaxPack's .exfat: " + warnings({ Kind: "exfat", MaxpackImage: true }));
  if (!warnings({ Kind: "folder" }).includes(t("detail_not_packed"))) say("a folder not compressed: " + warnings({ Kind: "folder" }));
  // what its rows say
  if (partText("not_stored:1") !== t("detail_not_stored")(1)) say("not_stored:1: " + partText("not_stored:1"));
  if (partText("not_stored:3") !== t("detail_not_stored")(3)) say("not_stored:3: " + partText("not_stored:3"));
  if (partText("not_maxpack") !== t("detail_not_maxpack")) say("not_maxpack: " + partText("not_maxpack"));
  if (partText("exfat_is_folder") !== t("detail_exfat_is_folder")) say("exfat_is_folder: " + partText("exfat_is_folder"));
  // files of the dump an image does not keep are a good note, not a warning
  for (const detail of ["files_skipped:2", "not_stored:2"]) {
    if (!goodNote({ state: "ok", detail })) say("not a good note: " + detail);
    if (goodNote({ state: "error", detail })) say("a good note of an error: " + detail);
  }
  // a MaxPack .exfat found damaged with repair data of its own can be repaired; another tool's never
  const damaged = game => ({ section: "verify", game, state: "error", repair: { state: "match" }, detail: "files_bad:1" });
  if (!canRepair(damaged({ Kind: "exfat", MaxpackImage: true }))) say("a damaged MaxPack .exfat cannot be repaired");
  if (canRepair(damaged({ Kind: "exfat" }))) say("another tool's .exfat can be repaired");
  if (!canRepair(damaged({ Kind: "p5z" }))) say("a damaged .p5z cannot be repaired");
  // the rows that go: Verify by what can be verified, Add repair data by what can have it
  const row = game => ({ section: "verify", game, state: "", detail: "", warnings: [] });
  const mine = row({ Kind: "exfat", MaxpackImage: true, Path: "D:/a.exfat" }), other = row({ Kind: "exfat", Path: "D:/b.exfat" }),
    p5z = row({ Kind: "p5z", Packed: true, Path: "D:/c.p5z" }), folder = row({ Kind: "folder", Path: "D:/d" });
  state.lists.verify = [mine, other, p5z, folder];
  if (readyRows("verify").map(r => r.game.Path).join() !== "D:/a.exfat,D:/c.p5z") say("readyRows verify: " + readyRows("verify").map(r => r.game.Path));
  if (readyRows("verify", "protect").map(r => r.game.Path).join() !== "D:/a.exfat,D:/c.p5z") say("readyRows protect: " + readyRows("verify", "protect").map(r => r.game.Path));
  state.lists.verify = [];
  return problems.join("\\n");
})()` + "`" + `, context)); } catch (error) { console.log("fails: " + error.stack); }
`

// TestPageExfatVerify: Verify and the repair data take an .exfat MaxPack made; one of another tool says
// it cannot be verified; and the files of the dump an image does not keep are a good note.
func TestPageExfatVerify(t *testing.T) { runPageChecks(t, verifyChecks) }

// detailsChecks runs in node over the folder of the page, as verifyChecks does, and prints one line for each thing
// Details does not do or say as it should of an .exfat, and of a .p5z converted to one in Convert: the buttons of its
// card, the facts of an image, where a queue of each kind runs, the steps of a conversion and its end. argv: the folder.
const detailsChecks = `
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
try { console.log(vm.runInContext(` + "`" + `(() => {
  const problems = [];
  const say = text => problems.push(text);
  // the buttons of the card: a .p5z does everything, MaxPack's .exfat is verified, converted and sent, another
  // tool's converted and sent, a dump converted (Convert takes it to that section)
  if (cardButtons({ Kind: "p5z" }).join() !== "to-verify,to-convert,to-add-dlc,to-update,to-send") say("a .p5z: " + cardButtons({ Kind: "p5z" }));
  if (cardButtons({ Kind: "exfat", MaxpackImage: true }).join() !== "to-verify,to-convert,to-send") say("MaxPack's .exfat: " + cardButtons({ Kind: "exfat", MaxpackImage: true }));
  if (cardButtons({ Kind: "exfat" }).join() !== "to-convert,to-send") say("another tool's .exfat: " + cardButtons({ Kind: "exfat" }));
  if (cardButtons({ Kind: "folder" }).join() !== "to-convert" || cardButtons(null).length) say("a folder: " + cardButtons({ Kind: "folder" }));
  // the facts of an image: who made it, and what of the dump it does not keep
  const mine = imageFacts({ Kind: "exfat", MaxpackImage: true, NotStored: 2 });
  if (mine.length !== 2 || mine[0][0] !== t("factMadeBy") || mine[0][1] !== t("exfatByMaxpack") || mine[1][0] !== t("factNotStored") || mine[1][1] !== t("notStoredFact")(2))
    say("MaxPack's .exfat facts: " + JSON.stringify(mine));
  if (imageFacts({ Kind: "exfat" }).length !== 1 || imageFacts({ Kind: "exfat" })[0][1] !== t("exfatByOther")) say("another tool's facts: " + JSON.stringify(imageFacts({ Kind: "exfat" })));
  if (imageFacts({ Kind: "p5z" }).length) say("a .p5z has image facts");
  if (t("notStoredFact")(1).indexOf("1 file ") !== 0) say("notStoredFact(1): " + t("notStoredFact")(1));
  // where each kind of queue runs: a .p5z converts in Convert, by its To, and no more in Details
  if (queueSection("send") !== "console" || queueSection("update") !== "details" || queueSection("add_dlc") !== "details")
    say("queueSection: " + [queueSection("send"), queueSection("update"), queueSection("add_dlc")]);
  if (queueSection("repair") !== "verify" || queueSection("", true) !== "convert") say("queueSection of repair and the watched folder");
  state.section = "convert";
  if (queueSection("") !== "convert") say("queueSection of the open section: " + queueSection(""));
  // a conversion: its steps, its state at work, what its end sends and says
  if (JSON.stringify(stepsOf({ mode: "convert" })) !== '["converting","reading_back","verifying"]') say("the steps: " + JSON.stringify(stepsOf({ mode: "convert" })));
  if (JSON.stringify(stepsOf({ mode: "convert", repair: 5 })) !== '["converting","reading_back","verifying"]') say("the steps with a repair share");
  if (!working.includes("converting") || t("state_converting") !== "Converting") say("converting is not a state at work");
  if (madeSendable({ section: "convert", mode: "per_row", rows: [{ state: "ok", mode: "convert", out: "D:/a.exfat" }, { state: "ok", mode: "original", out: "D:/b" }] }).join() !== "D:/a.exfat")
    say("madeSendable of a conversion");
  if (madeSendable({ section: "details", mode: "update", rows: [{ state: "ok", out: "D:/a.p5z" }] }).length) say("madeSendable of an update");
  if (nextStep({ mode: "convert", rows: [] }) !== t("nextConvert")) say("nextStep: " + nextStep({ mode: "convert", rows: [] }));
  if (!goodNote({ state: "ok", detail: "relaid" }) || partText("relaid") !== t("detail_relaid")) say("relaid: " + partText("relaid"));
  if (t("convert") !== "Convert" || typeof t("badNamesHintConvert") !== "string") say("the texts of the card");
  return problems.join("\\n");
})()` + "`" + `, context)); } catch (error) { console.log("fails: " + error.stack); }
`

// TestPageExfatDetails: the card of an .exfat in Details shows what can be done with it and who made it, and a .p5z
// converted to an .exfat has its steps and its end.
func TestPageExfatDetails(t *testing.T) { runPageChecks(t, detailsChecks) }

// fat32Checks runs in node over the folder of the page, as exfatChecks does, and prints one line for each thing the
// FAT32 dialog does not say or offer as it should of a conversion: an .exfat's words and the size of the image; and
// that Convert offers a folder. argv: the folder.
const fat32Checks = `
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const dir = process.argv[1];
const element = () => ({ replaceChildren() {}, append() {}, classList: { toggle() {}, add() {}, remove() {}, contains: () => false }, style: {},
  dataset: {}, setAttribute() {}, removeAttribute() {}, addEventListener() {}, content: { firstElementChild: { cloneNode: () => element() } }, querySelector: () => element() });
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
  const lines = [];
  line = (name, text) => { lines.push(text); return {}; };
  state.setup = { builtInRuntime: "B" };
  state.settings = Object.assign({}, state.settings, { Mode: "exfat" });
  let planned = 0, folderHidden = null;
  window.go = { main: { App: {
    Plan: async (section, items, opts) => { planned++; return [{ Item: { Name: "Copper Vale", OriginalSize: 10 }, Need: 5368709120, Warnings: [], Block: "fat32_too_big_exfat" }]; },
    SetSettings: async () => {} } } };
  // a conversion: its own words
  ask = () => Promise.resolve("cancel");
  await plan("convert", [{ section: "convert", game: { Name: "Copper Vale", Kind: "p5z" }, path: "D:/a.p5z", warnings: [] }], { Mode: "convert", Runtime: "" });
  // with the size of the image; never that a folder fits
  if (typeof texts.en.fat32TextConvert !== "function" || $("fat32-text").textContent !== t("fat32TextConvert")(size(5368709120)) ||
    $("fat32-anyway").textContent !== t("fat32AnywayExfat")) say("the words of a conversion: " + $("fat32-text").textContent);
  if (/folder/i.test($("fat32-text").textContent)) say("a conversion is told a folder fits: " + $("fat32-text").textContent);
  if (lines[0] !== size(5368709120)) say("the size of a conversion: " + lines[0]);
  // Convert offers the folder
  lines.length = 0;
  ask = () => { folderHidden = $("fat32-folder").hidden; return Promise.resolve("cancel"); };
  await plan("convert", [{ section: "convert", game: { Name: "Copper Vale" }, path: "D:/A", warnings: [] }], { Mode: "exfat", Runtime: "" });
  if (folderHidden !== false) say("Use a folder is not offered in Convert");
  if (lines[0] !== size(10)) say("the size in Convert: " + lines[0]);
  return problems.join("\\n");
})()` + "`" + `, context).then(out => console.log(out), error => console.log("fails: " + error.stack));
`

// TestPageFat32Words: a conversion over 4 GiB to FAT32 is told in an .exfat's words, by the image's size; Convert
// offers a folder.
func TestPageFat32Words(t *testing.T) { runPageChecks(t, fat32Checks) }
