// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// convertFixture is the window as the checks of Convert give it: a dump folder, a PS5 package, a .p5z, an .exfat
// MaxPack made, an .exfat of another tool, a DLC of their title and a game Convert cannot take, each with what the
// window says it can become (Game.Destinations). row makes a row of Convert of one of them, with a tr whose elements
// keep what is written to them (cells) and the handlers given to them.
const convertFixture = `
  const games = {
    dump: { Kind: "folder", Destinations: ["exfat", "p5z", "folder"] },
    pkg: { Kind: "fpkg", ImageSize: 80, Compressed: true, Destinations: ["exfat", "p5z", "folder"] },
    p5z: { Kind: "p5z", Packed: true, Destinations: ["exfat", "folder", "original"] },
    mine: { Kind: "exfat", MaxpackImage: true, ImageSize: 90, Destinations: ["p5z", "folder", "original"] },
    other: { Kind: "exfat", ImageSize: 95, Destinations: ["exfat", "p5z", "folder"] },
    dlc: { Kind: "fpkg", Content: "dlc", DLCData: true, ContentID: "UP0000-PPSA01234_00-AAAAAAAAAAAAAAAA", OriginalSize: 7, Destinations: [] },
    old: { Kind: "folder", Packed: true, Destinations: [] },
  };
  const trOf = () => {
    const cells = {}, handlers = {};
    const keep = name => {
      if (cells[name]) return cells[name];
      const e = document.createElement("x");
      e.querySelector = keep;
      e.addEventListener = (event, fn) => { handlers[name + " " + event] = fn; };
      e.replaceChildren = (...children) => { e.children = children; };
      return (cells[name] = e);
    };
    const tr = keep("tr");
    tr.cells = cells;
    tr.handlers = handlers;
    return tr;
  };
  const row = (name, more) => Object.assign({ path: "D:/g/" + name, section: "convert", error: "", state: "", detail: "", warnings: [], names: [], estimates: {},
    to: "", toKept: "", tr: trOf(),
    game: Object.assign({ Name: "Copper Vale " + name, TitleID: "PPSA01234", OriginalSize: 100, Path: "D:/g/" + name }, games[name]) }, more || {});
  const toasts = [];
  toast = text => toasts.push(text);
  // the document of the harness has no nav: what render paints is not what these check
  render = () => {};
  const settle = async () => { for (let n = 0; n < 200; n++) await null; };
`

// TestPageConvertSection: Convert is the first section, in place of Compress and Decompress, and opens at the start;
// it takes every game (a dump, the images and a .p5z); Convert all to offers .exfat, .p5z, folder and original dump,
// in that order, with the one of Settings' Mode checked; and a queue of Convert goes by each row's To (per_row).
func TestPageConvertSection(t *testing.T) {
	page, err := html.Parse(strings.NewReader(readPage(t, "index.html")))
	if err != nil {
		t.Fatal(err)
	}
	var sections, radios []string
	checked := ""
	walk(page, func(node *html.Node) {
		if node.Type != html.ElementNode {
			return
		}
		if section, ok := attr(node, "data-section"); ok && node.Data == "button" {
			sections = append(sections, section)
		}
		if name, _ := attr(node, "name"); node.Data == "input" && name == "convert-all" {
			value, _ := attr(node, "value")
			radios = append(radios, value)
			if _, on := attr(node, "checked"); on {
				checked += value
			}
		}
	})
	if got := strings.Join(sections, ","); got != "convert,verify,details,rename,console,settings" {
		t.Errorf("the sections: %s", got)
	}
	if got := strings.Join(radios, ","); got != "exfat,p5z,folder,original" {
		t.Errorf("Convert all to: %s (exfat, p5z, folder and original, in this order)", got)
	}
	if checked != "exfat" {
		t.Errorf("Convert all to starts at %q, not exfat", checked)
	}
	runPage(t, convertFixture+`
  if (state.section !== "convert" || t(state.section) !== t("convert") || t("convert") !== "Convert") say("the section at the start: " + state.section);
  if (JSON.stringify(takes.convert) !== JSON.stringify([["", "typeDump"], [".exfat", ""], [".ffpkg", ""], [".ffpfs", ""], [".ffpfsc", ""], [".pkg", ""], [".zstd", ""], [".p5z", ""]]))
    say("takes.convert: " + JSON.stringify(takes.convert));
  if ("compress" in takes || "decompress" in takes || "compress" in state.lists || "decompress" in state.lists) say("Compress or Decompress are still there");
  if (queues.join() !== "convert,verify" || writes.join() !== "convert") say("the queues: " + queues + " / " + writes);
  if (modeOf("convert") !== "per_row" || modeOf("verify") !== "verify") say("modeOf: " + modeOf("convert") + " " + modeOf("verify"));
  // the radios: the one of Settings' Mode is checked once the settings are read
  const radios = ["exfat", "p5z", "folder", "original"].map(value => ({ value, checked: false, addEventListener() {} }));
  document.querySelectorAll = selector => (selector.includes("convert-all") ? radios : []);
  window.answers = { GetSettings: { Mode: "p5z" }, Setup: null };
  window.addEventListener = () => {};
  await main();
  paintOptions();
  if (state.convertAll !== "p5z") say("Convert all to starts at " + state.convertAll + ", not Settings' Mode");
  if (radios.filter(r => r.checked).map(r => r.value).join() !== "p5z") say("the radio checked: " + radios.filter(r => r.checked).map(r => r.value));
  if (state.section !== "convert") say("the section after main: " + state.section);
  // the localStorage of Decompress is not read
  if ("unpackTo" in state) say("state.unpackTo is still there");
`)
}

// TestPageConvertTo: what each row becomes by default (Ruling 3), the mode of each pair (Ruling 2), what packs (Ruling
// 14), the To sent to the window, and the From and To columns of a row.
func TestPageConvertTo(t *testing.T) {
	runPage(t, convertFixture+`
  const dump = row("dump"), p5z = row("p5z"), mine = row("mine"), dlc = row("dlc"), old = row("old");
  if (defaultTo(dump, "original") !== "exfat" || defaultTo(p5z, "p5z") !== "exfat" || defaultTo(mine, "exfat") !== "p5z" || defaultTo(dlc, "exfat") !== "" || defaultTo(old, "exfat") !== "")
    say("defaultTo: " + [defaultTo(dump, "original"), defaultTo(p5z, "p5z"), defaultTo(mine, "exfat"), defaultTo(dlc, "exfat"), defaultTo(old, "exfat")]);
  if (defaultTo(dump, "folder") !== "folder" || defaultTo(p5z, "original") !== "original") say("defaultTo when it can: " + defaultTo(dump, "folder") + " " + defaultTo(p5z, "original"));
  if (modeOfPair(p5z.game, "exfat") !== "convert" || modeOfPair(p5z.game, "folder") !== "console" || modeOfPair(mine.game, "original") !== "original")
    say("modeOfPair of a .p5z and an .exfat: " + [modeOfPair(p5z.game, "exfat"), modeOfPair(p5z.game, "folder"), modeOfPair(mine.game, "original")]);
  if (modeOfPair(dump.game, "folder") !== "folder" || modeOfPair(dump.game, "exfat") !== "exfat" || modeOfPair(mine.game, "p5z") !== "p5z") say("modeOfPair of a pack");
  if (modeOfPair(p5z.game, "p5z") !== "" || modeOfPair(dump.game, "original") !== "" || modeOfPair(dlc.game, "exfat") !== "" || modeOfPair(null, "exfat") !== "") say("modeOfPair of no pair");
  if (packTo(Object.assign(dump, { to: "p5z" })) !== "p5z" || packTo(Object.assign(p5z, { to: "exfat" })) !== "" || packTo(Object.assign(mine, { to: "original" })) !== "")
    say("packTo: " + [packTo(dump), packTo(p5z), packTo(mine)]);
  if (packTo(Object.assign(mine, { to: "folder" })) !== "folder" || packTo(Object.assign(dump, { to: "original" })) !== "") say("packTo of a MaxPack .exfat to a folder, or of no pair");
  dump.to = "p5z";
  if (itemOf(dump).To !== "p5z") say("the To sent: " + itemOf(dump).To);
  if (itemOf(Object.assign(row("dump"), { section: "details" })).To) say("a row of Details sends a To");
  for (const [to, key] of [["exfat", "forExfat"], ["p5z", "forP5z"], ["folder", "toConsole"], ["original", "toOriginal"]])
    if (toLabel(to) !== t(key)) say("toLabel(" + to + "): " + toLabel(to));
  if (JSON.stringify(destinationsOf(p5z)) !== '["exfat","folder","original"]' || destinationsOf(dlc).length || destinationsOf({ game: null }).length) say("destinationsOf");
  // the columns: From is what it is; To offers only its destinations, labelled by toLabel, with its own chosen
  p5z.to = "folder";
  paintRow(p5z);
  const pick = p5z.tr.cells[".to-pick"], text = p5z.tr.cells[".to-text"];
  if (p5z.tr.cells[".from"].textContent !== kindName(p5z.game)) say("From: " + p5z.tr.cells[".from"].textContent);
  if ((pick.children || []).map(o => o.value).join() !== "exfat,folder,original") say("the choices of a .p5z: " + (pick.children || []).map(o => o.value));
  if ((pick.children || []).map(o => o.textContent).join("|") !== [toLabel("exfat"), toLabel("folder"), toLabel("original")].join("|")) say("the labels of the choices");
  if (pick.value !== "folder" || pick.hidden || !text.hidden) say("the select of a .p5z: " + pick.value + " " + pick.hidden);
  paintRow(dlc);
  if (!dlc.tr.cells[".to-pick"].hidden || dlc.tr.cells[".to-text"].textContent !== t("toInsideGame") || dlc.tr.cells[".to-text"].hidden) say("a DLC's To: " + dlc.tr.cells[".to-text"].textContent);
  paintRow(old);
  if (!old.tr.cells[".to-pick"].hidden || old.tr.cells[".to-text"].textContent !== t("toNone")) say("a game with no destination: " + old.tr.cells[".to-text"].textContent);
  // left out of Start: a DLC, one with no destination, one done
  state.lists.convert = [Object.assign(row("dump"), { to: "exfat" }), dlc, old, Object.assign(row("p5z"), { to: "original", state: "ok" }), Object.assign(row("mine"), { to: "p5z" })];
  if (readyRows("convert").map(r => r.path).join() !== "D:/g/dump,D:/g/mine") say("readyRows: " + readyRows("convert").map(r => r.path));
  // a choice made by hand in the select goes through setTo
  const tr = trOf();
  $("row-template").content.firstElementChild.cloneNode = () => tr;
  const made = newRow("D:/g/made", "convert");
  Object.assign(made, { game: row("dump").game, to: "exfat", toKept: "x" });
  tr.cells[".to-pick"].value = "folder";
  if (!tr.handlers[".to-pick change"]) say("the select has no handler");
  else tr.handlers[".to-pick change"]({ target: tr.cells[".to-pick"] });
  if (made.to !== "folder" || made.toKept) say("the select: " + made.to + " " + made.toKept);
  for (const key of ["colFrom", "colTo", "toInsideGame", "toNone", "convertAll", "hintConvert", "about_convert", "detail_no_destination"])
    if (typeof t(key) !== "string" || !t(key)) say("no text " + key);
`)
}

// TestPageConvertAll: Convert all to sets every row that can become it and keeps the others, each saying why, with
// one toast; it keeps the choice in Settings unless it is the original dump (Ruling 10).
func TestPageConvertAll(t *testing.T) {
	runPage(t, convertFixture+`
  const dump = row("dump", { to: "exfat" }), pkg = row("pkg", { to: "p5z" }), p5z = row("p5z", { to: "exfat" }), mine = row("mine", { to: "p5z" }), other = row("other", { to: "folder" });
  state.lists.convert = [dump, pkg, p5z, mine, other];
  state.section = "convert";
  calls.length = 0;
  const kept = convertAllTo("original");
  if (kept !== 3) say("kept: " + kept);
  for (const [r, was] of [[dump, "exfat"], [pkg, "p5z"], [other, "folder"]]) {
    if (r.to !== was) say(r.path + " changed: " + r.to);
    if (r.toKept !== t("toKept")(toLabel("original"), toLabel(was))) say(r.path + " says: " + r.toKept);
  }
  if (p5z.to !== "original" || mine.to !== "original" || p5z.toKept || mine.toKept) say("the .p5z and MaxPack's .exfat: " + p5z.to + " " + mine.to);
  if (toasts.join("|") !== t("convertAllKept")(3)) say("the toast: " + toasts.join("|"));
  if (calls.some(call => call.startsWith("SetSettings"))) say("the original dump was kept in Settings: " + calls);
  if (state.convertAll !== "original") say("Convert all to: " + state.convertAll);
  toasts.length = 0;
  calls.length = 0;
  if (convertAllTo("p5z") !== 1) say("kept for .p5z: not 1");
  const saved = calls.filter(call => call.startsWith("SetSettings ")).map(call => JSON.parse(call.slice("SetSettings ".length))[0].Mode);
  if (saved.join() !== "p5z" || state.settings.Mode !== "p5z") say("the .p5z is not kept in Settings: " + saved);
  for (const r of [dump, pkg, mine, other]) if (r.to !== "p5z" || r.toKept) say(r.path + " for .p5z: " + r.to + " " + r.toKept);
  if (p5z.to !== "original" || p5z.toKept !== t("toKept")(toLabel("p5z"), toLabel("original"))) say("the .p5z for .p5z: " + p5z.to + " " + p5z.toKept);
  if (toasts.join("|") !== t("convertAllKept")(1)) say("the toast for one: " + toasts.join("|"));
  // a choice made by hand clears what the row said, and an ended row that did not end well starts again
  dump.toKept = "x";
  Object.assign(dump, { state: "error", detail: "verify_failed" });
  setTo(dump, "folder");
  if (dump.to !== "folder" || dump.toKept || dump.state || dump.detail) say("setTo: " + JSON.stringify([dump.to, dump.toKept, dump.state, dump.detail]));
  Object.assign(pkg, { state: "ok" });
  setTo(pkg, "exfat");
  if (pkg.to !== "exfat" || pkg.state !== "ok") say("setTo of a row done: " + pkg.state);
  // while it is in the queue that runs, its To stays
  state.busy = true;
  state.job = { section: "convert", mode: "per_row", rows: [mine], running: true };
  Object.assign(mine, { state: "packing" });
  setTo(mine, "folder");
  if (mine.to !== "p5z") say("setTo of a row at work: " + mine.to);
  if (typeof t("convertAllKept")(1) !== "string" || t("convertAllKept")(1) === t("convertAllKept")(2)) say("convertAllKept does not count");
`)
}

// TestPageConvertQueue: Start in Convert plans and starts with each row's To, the queue going per row; each row keeps
// the mode its plan runs with and the repair data its pair gets; a DLC goes inside a game that packs only.
func TestPageConvertQueue(t *testing.T) {
	runPage(t, convertFixture+`
  const dump = row("dump", { to: "p5z" }), p5z = row("p5z", { to: "exfat" }), dlc = row("dlc", { path: "D:/g/dlc.pkg" });
  state.lists.convert = [dump, p5z, dlc];
  state.section = "convert";
  state.settings = Object.assign({}, state.settings, { LastDest: "D:/out", RepairData: true, RepairPercent: 5 });
  state.setup = { par2: "maxpack-par2.exe" };
  const planned = [], started = [];
  window.go = { main: { App: {
    Plan: async (section, items, opts) => { planned.push([section, items, opts]); return items.map((item, n) => ({ Item: item, Mode: ["p5z", "convert"][n], Block: "", Warnings: [], Replace: [], Out: "D:/out/" + n })); },
    Space: async () => [],
    Start: async (section, items, opts) => { started.push([section, items, opts]); },
  } } };
  if (repairOf() !== 5) say("the repair share of the fixture: " + repairOf());
  await startQueue();
  if (planned.length !== 1 || started.length !== 1) say("Plan and Start: " + planned.length + " " + started.length);
  else {
    if (planned[0][0] !== "convert" || started[0][0] !== "convert") say("the section: " + planned[0][0] + " " + started[0][0]);
    if (planned[0][2].Mode !== "per_row" || started[0][2].Mode !== "per_row") say("the mode: " + planned[0][2].Mode);
    if (started[0][2].Repair !== 5) say("the repair share: " + started[0][2].Repair);
    if (planned[0][1].map(item => item.To).join() !== "p5z,exfat" || started[0][1].map(item => item.To).join() !== "p5z,exfat") say("the To: " + started[0][1].map(item => item.To));
    if (JSON.stringify(started[0][1][0].AddDLC) !== '["D:/g/dlc.pkg"]' || started[0][1][1].AddDLC.length) say("the DLC: " + JSON.stringify(started[0][1].map(item => item.AddDLC)));
  }
  if (dump.mode !== "p5z" || p5z.mode !== "convert") say("the rows' modes: " + dump.mode + " " + p5z.mode);
  if (dump.repair !== 5 || p5z.repair !== 0) say("the rows' repair: " + dump.repair + " " + p5z.repair);
  if (state.job.section !== "convert" || state.job.mode !== "per_row") say("the job: " + state.job.section + " " + state.job.mode);
  // what a DLC line says follows: it goes inside the game that packs, not the .p5z
  if (dlcStatus(dlc).games.map(r => r.path).join() !== "D:/g/dump") say("the games of the DLC: " + dlcStatus(dlc).games.map(r => r.path));
`)
}

// TestPageConvertDrops: files dropped or given to MaxPack go to Convert (a .p5z too), but on Verify, Details and
// Rename, where they stay.
func TestPageConvertDrops(t *testing.T) {
	runPage(t, convertFixture+`
  window.answers = { Expand: [] };
  state.section = "settings";
  await dropped(["D:/x/Game", "D:/x/a.pkg", "D:/x/b.p5z"]);
  if (calls.join("|") !== 'Expand [["D:/x/Game","D:/x/a.pkg","D:/x/b.p5z"],"convert"]') say("dropped on Settings: " + calls.join("|"));
  calls.length = 0;
  state.section = "convert";
  await dropped(["D:/x/c.p5z"]);
  if (calls.join("|") !== 'Expand [["D:/x/c.p5z"],"convert"]') say("dropped on Convert: " + calls.join("|"));
  for (const section of ["verify", "details", "rename"]) {
    calls.length = 0;
    state.section = section;
    await dropped(["D:/x/c.p5z"]);
    if (calls.join("|") !== 'Expand [["D:/x/c.p5z"],"' + section + '"]') say("dropped on " + section + ": " + calls.join("|"));
  }
  calls.length = 0;
  state.section = "verify";
  await addSent({ convert: ["D:/x/d"], verify: [], details: [], show: "" });
  if (calls.join("|") !== 'Expand [["D:/x/d"],"convert"]') say("sent: " + calls.join("|"));
  if (given.join() !== "convert,verify,details") say("given: " + given);
  // what Expand gives lands in Convert, and Convert opens when the section open took nothing
  calls.length = 0;
  window.answers = { Expand: ["D:/x/e"] };
  state.section = "settings";
  await dropped(["D:/x/e"]);
  if (!state.lists.convert.some(r => r.path === "D:/x/e") || state.section !== "convert") say("the drop is not in Convert: " + state.section);
`)
}

// TestPageConvertWatched: what the watched folder brings goes by Settings' Mode, never by Convert all to: it never
// unpacks a game (Ruling 9).
func TestPageConvertWatched(t *testing.T) {
	runPage(t, convertFixture+`
  const read = { "D:/w/mine.exfat": games.mine, "D:/w/Dump": games.dump, "D:/x/mine.exfat": games.mine };
  window.go = { main: { App: { Describe: async p => Object.assign({ Name: "Copper Vale", TitleID: "PPSA01234", OriginalSize: 100, Path: p }, read[p]) } } };
  state.settings.Mode = "exfat";
  state.convertAll = "original";
  state.section = "convert";
  onWatchFound({ paths: ["D:/w/mine.exfat", "D:/w/Dump"] });
  await settle();
  const to = p => (state.lists.convert.find(r => r.path === p) || {}).to;
  if (to("D:/w/mine.exfat") !== "p5z" || to("D:/w/Dump") !== "exfat") say("the watched rows: " + to("D:/w/mine.exfat") + " " + to("D:/w/Dump"));
  // a game added by hand takes Convert all to
  addPaths("convert", ["D:/x/mine.exfat"]);
  await settle();
  if (to("D:/x/mine.exfat") !== "original") say("a row added by hand: " + to("D:/x/mine.exfat"));
  // Convert all to the original dump leaves the watched rows as they were
  convertAllTo("original");
  if (to("D:/w/mine.exfat") !== "p5z") say("Convert all to changed a watched row: " + to("D:/w/mine.exfat"));
  for (const code of ["watch_not_destination", "watch_never_unpacks", "no_destination"])
    if (detailText(code) !== t("detail_" + code)) say("the detail " + code + ": " + detailText(code));
`)
}

// TestPageConvertCard: the card of Details takes a game to Convert (Ruling 19), with the buttons of what it is.
func TestPageConvertCard(t *testing.T) {
	runPage(t, convertFixture+`
  for (const [game, want] of [[{ Kind: "p5z" }, "to-verify,to-convert,to-add-dlc,to-update,to-send"], [{ Kind: "exfat", MaxpackImage: true }, "to-verify,to-convert,to-send"],
    [{ Kind: "exfat" }, "to-convert,to-send"], [{ Kind: "folder" }, "to-convert"], [{ Kind: "fpkg" }, "to-convert"]])
    if (cardButtons(game).join() !== want) say("the card of " + JSON.stringify(game) + ": " + cardButtons(game));
  if (cardButtons(null).length) say("the card of nothing");
  // the card's Convert says Convert, and takes the game there
  const tr = trOf();
  $("row-template").content.firstElementChild.cloneNode = () => tr;
  const card = newRow("D:/g/p5z", "details");
  card.game = Object.assign({ Name: "Copper Vale", TitleID: "PPSA01234", OriginalSize: 100, Path: "D:/g/p5z" }, games.p5z);
  state.lists.details = [card];
  paintRow(card);
  if (tr.cells[".to-convert"].textContent !== t("convert") || tr.cells[".to-convert"].hidden) say("the card's Convert: " + tr.cells[".to-convert"].textContent);
  if (tr.cells[".to-decompress"] && !tr.cells[".to-decompress"].hidden) say("the card still has Decompress");
  state.section = "details";
  tr.handlers[".to-convert click"]();
  if (state.section !== "convert" || !state.lists.convert.some(r => r.path === "D:/g/p5z")) say("Convert of the card: " + state.section);
`)
}
