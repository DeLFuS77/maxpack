// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os/exec"
	"strings"
	"testing"
)

// packedChecks runs in node over the folder of the page, as packageChecks does, and prints one line for
// each thing the page does not do with a game packed already as it should. argv: the folder.
const packedChecks = `
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const dir = process.argv[1];
const element = () => ({ replaceChildren() {}, append() {}, classList: { toggle() {}, add() {}, remove() {} }, style: {},
  dataset: {}, content: { firstElementChild: { cloneNode: () => element() } }, querySelector: () => element() });
const elements = {};
const byId = id => (elements[id] = elements[id] || Object.assign(element(), { id, hidden: false, textContent: "" }));
const radios = [{ value: "again", checked: false }, { value: "keep", checked: false }];
const context = { navigator: {}, console, Promise };
context.window = context;
context.document = { readyState: "loading", addEventListener() {}, getElementById: byId,
  querySelectorAll: sel => (sel === 'input[name="packed-games"]' ? radios : []), querySelector: () => element(),
  createElement: () => ({ textContent: "", className: "" }) };
vm.createContext(context);
let source = "";
for (const name of ["i18n/base.js", "i18n/en.js", "app.js"]) source += fs.readFileSync(path.join(dir, name), "utf8") + "\n;\n";
vm.runInContext(source, context);
console.log(vm.runInContext(` + "`" + `(() => {
  const problems = [];
  const choices = () => document.querySelectorAll('input[name="packed-games"]');
  const say = text => problems.push(text);
  // the built-in ampr-emu-ng is there, as it is in MaxPack: an .exfat (Settings' default) wants one as a folder does
  state.setup = { builtInRuntime: "B", builtInRuntimeVersion: "v0.5.1-maxpack.2" };
  // a row of a section; in Convert, one packed to an .exfat, as the window says what each game can become
  const row = (section, game) => ({ section, to: section === "convert" ? "exfat" : "", game: Object.assign({ Name: "A", TitleID: "PPSA01234", OriginalSize: 10, Destinations: ["exfat", "p5z", "folder"] }, game), warnings: [], state: "", detail: "" });
  const zstd = { Kind: "folder", Packed: true, Packs: "zstd", PackedLevel: 5, OriginalSize: 100, UnpackedSize: 300, HasZstdRuntime: true, Path: "D:/games/Starfall" };
  const image = { Kind: "exfat", Packed: true, Packs: "zstd", PackedLevel: 19, OriginalSize: 100, ImageSize: 120, Path: "D:/games/Starfall.zstd" };
  const lz4 = { Kind: "folder", Packs: "lz4", OriginalSize: 100, UnpackedSize: 300, HasZstdRuntime: true, Path: "D:/games/Copper" };
  const dump = { Kind: "folder", OriginalSize: 100, Path: "D:/games/Vale" };
  // a game packed with zstd or LZ4 packs goes in Convert, with no warning
  state.lists.convert = [row("convert", zstd), row("convert", image), row("convert", lz4), row("convert", dump)];
  const ready = readyRows("convert").map(r => r.game.Path);
  if (ready.join() !== [zstd.Path, image.Path, lz4.Path, dump.Path].join()) say("the rows that go: " + ready.join());
  if (rowWarnings(state.lists.convert[0]).length) say("a zstd game is warned of: " + rowWarnings(state.lists.convert[0]).join());
  if (rowWarnings(state.lists.convert[2]).length) say("an LZ4 game is warned of: " + rowWarnings(state.lists.convert[2]).join());
  if (!packedZstd(zstd) || !packedZstd(image) || packedZstd(lz4) || packedZstd(dump) || packedZstd({ Kind: "p5z", Packed: true })) say("packedZstd");
  if (!packedAlready(zstd) || !packedAlready(lz4) || packedAlready(dump) || packedAlready({ Kind: "p5z", Packed: true, Packs: "zstd" })) say("packedAlready");
  if (cannotCompress(lz4) || cannotCompress(zstd) || cannotCompress(dump) || !cannotCompress({ Kind: "folder", Packed: true })) say("cannotCompress");
  // its row says it is packed already, with what and at what level
  if (packedNote(zstd) !== "already packed (zstd, level 5)") say("the note of a zstd game: " + packedNote(zstd));
  if (packedNote(lz4) !== "already packed (LZ4)") say("the note of an LZ4 game: " + packedNote(lz4));
  if (packedNote(dump) !== "") say("the note of a dump: " + packedNote(dump));
  // a folder for the console, or an .exfat, loses the runtime the other tool gave it, even one that reads zstd: with
  // no runtime at all (none chosen, no built-in one) it is warned of; with the built-in one, not
  const setup = state.setup;
  for (const mode of ["folder", "exfat"]) {
    state.settings = Object.assign({}, defaults, { Mode: mode, Runtime: "" });
    state.setup = null;
    if (rowWarnings(state.lists.convert[2]).join() !== t("warn_needs_runtime")) say("an LZ4 game for " + mode + " with no runtime: " + rowWarnings(state.lists.convert[2]).join());
    state.setup = setup;
    if (rowWarnings(state.lists.convert[2]).length) say("an LZ4 game for " + mode + " with the built-in runtime: " + rowWarnings(state.lists.convert[2]).join());
  }
  state.settings = Object.assign({}, defaults);
  // the card of Details says a game with LZ4 packs is compressed, with its packs, as one with zstd packs
  for (const game of [zstd, lz4]) {
    const items = [];
    const card = Object.assign(row("details", Object.assign({}, game, { PackedFiles: 7, Volumes: 2 })),
      { tr: { querySelector: () => ({ hidden: false, replaceChildren() {}, append: (...x) => items.push(...x) }) } });
    paintFacts(card);
    const texts = items.map(x => x.textContent), at = texts.indexOf(t("factPacked"));
    if (at < 0 || texts[at + 1] !== t("yes") || !texts.includes(t("packsOf")(7, 2))) say("the card of a " + game.Packs + " game: " + texts.join(" | "));
  }
  // a level a broken header gives is none: the note says zstd only
  if (packedNote(Object.assign({}, zstd, { PackedLevel: 0 })) !== "already packed (zstd)") say("the note without a level: " + packedNote(Object.assign({}, zstd, { PackedLevel: 0 })));
  // a .zstd (an exFAT image with a game packed already in it) is taken where an image is
  for (const section of ["convert", "details", "rename"]) if (!takes[section].some(([type]) => type === ".zstd")) say(section + " does not take a .zstd");
  for (const section of ["verify"]) if (takes[section].some(([type]) => type === ".zstd")) say(section + " takes a .zstd");
  // a packed folder says it once, and an LZ4 one is no dump
  if (kindName(lz4) !== t("kindPacked")) say("kindName of an LZ4 folder: " + kindName(lz4));
  const stub = () => ({ textContent: "", hidden: false, className: "", classList: { toggle() {}, add() {}, remove() {} }, style: {}, dataset: {},
    replaceChildren() {}, append() {}, setAttribute() {}, removeAttribute() {}, querySelector: () => stub() });
  const cells = {}, cell = sel => (cells[sel] = cells[sel] || stub());
  const painted = Object.assign(row("convert", image), { path: image.Path, tr: { querySelector: cell, classList: { toggle() {} } } });
  paintRow(painted);
  if (!String(cells[".file"].textContent).includes("already packed (zstd, level 19)")) say("the line of a packed image: " + cells[".file"].textContent);
  const folderCells = {}, folderCell = sel => (folderCells[sel] = folderCells[sel] || stub());
  paintRow(Object.assign(row("convert", zstd), { path: zstd.Path, tr: { querySelector: folderCell, classList: { toggle() {} } } }));
  const line = String(folderCells[".file"].textContent);
  if (!line.includes("already packed (zstd, level 5)") || line.includes(t("kindPacked"))) say("the line of a packed folder: " + line);
  const lz4Cells = {}, lz4Cell = sel => (lz4Cells[sel] = lz4Cells[sel] || stub());
  paintRow(Object.assign(row("convert", lz4), { path: lz4.Path, tr: { querySelector: lz4Cell, classList: { toggle() {} } } }));
  const lz4Line = String(lz4Cells[".file"].textContent);
  if (!lz4Line.includes("already packed (LZ4)") || lz4Line.includes(t("kindPacked"))) say("the line of an LZ4 folder: " + lz4Line);
  // its DLC go inside it, as a dump's
  const dlc = row("convert", { Kind: "folder", Content: "dlc", DLCData: true, ContentID: "UP0000-PPSA01234_00-DLCDLCDLCDLCDLC0", TitleID: "PPSA01234", Path: "D:/dlc/A" });
  state.lists.convert = [row("convert", zstd), dlc];
  if (dlcRowsOf(state.lists.convert[0]).length !== 1) say("a DLC does not go inside a zstd game");
  // the choice for the games packed already: compressed again by default, or their packs kept; shown when
  // Convert has one
  if (defaults.KeepPacks !== false) say("the default of KeepPacks: " + defaults.KeepPacks);
  state.section = "convert";
  state.settings = Object.assign({}, defaults);
  state.lists.convert = [row("convert", dump)];
  paintPackedChoice();
  if (!document.getElementById("packed-block").hidden) say("the choice shows with no packed game");
  // LZ4 packs cannot be kept: a game with them alone brings no choice
  state.lists.convert = [row("convert", lz4)];
  paintPackedChoice();
  if (!document.getElementById("packed-block").hidden) say("the choice shows with an LZ4 game alone");
  state.lists.convert = [row("convert", zstd)];
  paintPackedChoice();
  if (document.getElementById("packed-block").hidden) say("the choice does not show with a packed game");
  if (!choices()[0].checked || choices()[1].checked) say("the choice is not to compress again by default");
  state.settings.KeepPacks = true;
  paintPackedChoice();
  if (choices()[0].checked || !choices()[1].checked) say("the choice does not show Keep their packs");
  // once made, its row says what it was made from
  if (detailText("from_packed") !== t("detail_from_packed")) say("from_packed: " + detailText("from_packed"));
  if (detailText("from_packed_kept:5") !== t("detail_from_packed_kept")(5) || !t("detail_from_packed_kept")(5).includes("5")) say("from_packed_kept: " + detailText("from_packed_kept:5"));
  const made = Object.assign(row("convert", zstd), { state: "ok", detail: "from_packed_kept:5" });
  if (!goodNote(made)) say("what it was made from is not good news");
  // and a packed game that is refused says why
  // a DLC packed already is a DLC that goes nowhere yet: it says why, and goes inside no game
  const packedDlc = row("convert", { Kind: "folder", Content: "dlc", DLCData: true, Packed: true, Packs: "zstd", PackedLevel: 19,
    ContentID: "UP0000-PPSA01234_00-DLCDLCDLCDLCDLC0", TitleID: "PPSA01234", Path: "D:/dlc/B" });
  state.lists.convert = [row("convert", zstd), packedDlc];
  if (dlcErrorOf(packedDlc) !== t("detail_dlc_packed")) say("a packed DLC says: " + dlcErrorOf(packedDlc));
  if (dlcRowsOf(state.lists.convert[0]).length !== 0 || readyRows("convert").includes(packedDlc)) say("a packed DLC goes inside a game");
  for (const code of ["packs_damaged", "packed_file_missing", "packs_lz4", "packed_and_loose", "dlc_packed"]) {
    if (detailText(code) !== t("detail_" + code) || /^Something/.test(detailText(code))) say(code + ": " + detailText(code));
  }
  // the report of a game says its packs, never its name
  const report = gameReport(row("convert", zstd));
  if (report.Packs !== "zstd" || report.PackedLevel !== 5 || JSON.stringify(report).includes("Starfall")) say("the report: " + JSON.stringify(report));
  return problems.join("\\n");
})()` + "`" + `, context));
`

// TestPagePackedGames: a game packed already with zstd packs is no error in Convert: it goes, its row says it
// is packed already and at what level, its DLC go inside it, the choice of compressing it again or keeping its
// packs shows when the list has one, and its row says, once made, what it was made from; one with LZ4 packs
// goes too, its row saying so, and brings no choice (it is always compressed again).
func TestPagePackedGames(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node: the page's script cannot be run")
	}
	out, err := exec.Command(node, "-e", packedChecks, "frontend").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, problem := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if problem != "" {
			t.Error(problem)
		}
	}
	page := readPage(t, "index.html")
	for _, want := range []string{`id="packed-block"`, `name="packed-games" value="again"`, `name="packed-games" value="keep"`, `data-t="packedAgain"`, `data-t="packedKeep"`} {
		if !strings.Contains(page, want) {
			t.Errorf("index.html lacks %s", want)
		}
	}
}
