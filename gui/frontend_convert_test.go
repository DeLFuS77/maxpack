// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// convertFixture is the window as the checks of Convert give it: a dump folder, a PS5 package, a .p5z, an .exfat
// MaxPack made, an .exfat of another tool, an .ffpkg MaxPack made, an .ffpkg of another tool, an .ffpfs and an .ffpfsc
// MaxPack made, an .ffpfs and an .ffpfsc of another tool, an .exfat MaxPack made whose dump it does not wholly keep, a
// DLC of their title and a game Convert cannot take, each with what the window says it can become (Game.Destinations,
// here of an engine that writes neither .ffpkg nor the PFS images). row makes a row of
// Convert of one of them, with a tr whose elements keep what is written to them (cells) and the handlers given to them.
const convertFixture = `
  const games = {
    dump: { Kind: "folder", Destinations: ["exfat", "p5z", "folder"] },
    pkg: { Kind: "fpkg", ImageSize: 80, Compressed: true, Destinations: ["exfat", "p5z", "folder"] },
    p5z: { Kind: "p5z", Packed: true, Destinations: ["exfat", "folder", "original"] },
    mine: { Kind: "exfat", MaxpackImage: true, ImageSize: 90, Destinations: ["p5z", "folder", "original"] },
    other: { Kind: "exfat", ImageSize: 95, Destinations: ["exfat", "p5z", "folder"] },
    mineF: { Kind: "ufs2", MaxpackImage: true, ImageSize: 90, Destinations: ["exfat", "p5z", "folder", "original"] },
    otherF: { Kind: "ufs2", ImageSize: 95, Destinations: ["exfat", "p5z", "folder"] },
    mineS: { Kind: "pfs", MaxpackImage: true, ImageSize: 90, Destinations: ["exfat", "p5z", "folder"] },
    mineC: { Kind: "pfsc", Inner: "exfat", MaxpackImage: true, ImageSize: 60, Destinations: ["exfat", "p5z", "folder"] },
    otherS: { Kind: "pfs", ImageSize: 95, Destinations: ["exfat", "p5z", "folder"] },
    otherC: { Kind: "pfsc", Inner: "exfat", ImageSize: 70, Destinations: ["exfat", "p5z", "folder"] },
    mineHalf: { Kind: "exfat", MaxpackImage: true, NotStored: 2, ImageSize: 90, Destinations: ["p5z", "folder", "original"] },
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
// it takes every game (a dump, the images and a .p5z); Convert all to offers .exfat, .p5z, .ffpkg, .ffpfs, .ffpfsc, .pkg, folder
// and original dump, in that order, with the one of Settings' Mode checked; and a queue of Convert goes by each row's To (per_row).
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
	if got := strings.Join(sections, ","); got != "convert,verify,compare,details,rename,console,saves,history,settings" {
		t.Errorf("the sections: %s", got)
	}
	if got := strings.Join(radios, ","); got != "exfat,p5z,ffpkg,ffpfs,ffpfsc,pkg,folder,original" {
		t.Errorf("Convert all to: %s (exfat, p5z, ffpkg, ffpfs, ffpfsc, folder and original, in this order)", got)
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
  // its name for a screen reader says whose To it is
  if (pick.attributes["aria-label"] !== t("colTo") + ": " + p5z.game.Name) say("the select's label: " + pick.attributes["aria-label"]);
  // it waits while the queue is planned (from Plan to Start), and on a game made
  if (pick.disabled) say("the select is locked with nothing at work");
  state.busy = true;
  paintRow(p5z);
  if (!pick.disabled) say("the select is not locked while the queue is planned");
  setTo(p5z, "exfat");
  if (p5z.to !== "folder") say("setTo while the queue is planned: " + p5z.to);
  state.busy = false;
  p5z.state = "ok";
  paintRow(p5z);
  if (!pick.disabled) say("the select of a game made is not locked");
  p5z.state = "";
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
  if (pkg.to !== "p5z" || pkg.state !== "ok") say("setTo of a row done: " + pkg.to + " " + pkg.state);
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

// TestPageConvertEstimate: Estimate, the automatic estimate, the already-compressed warning and Compare levels are of
// what each row packs to (its To), never of Settings' Mode (Ruling 14); a row that packs nothing is not estimated.
func TestPageConvertEstimate(t *testing.T) {
	runPage(t, convertFixture+`
  state.settings = Object.assign({}, state.settings, { Level: 19, Mode: "folder", KeepPacks: false });
  state.busy = false;
  const asked = [];
  let answer = null;
  window.go = { main: { App: {
    Estimate: (item, level) => { asked.push(item.Path + " " + level); return new Promise(resolve => { answer = resolve; }); },
    CancelEstimate: path => { asked.push("cancel " + path); return Promise.resolve(); },
  } } };
  const figures = { Level: 19, P5zSize: 79, FolderSize: 30, P5zSeconds: 1, FolderSeconds: 1 };
  // a package to an .exfat: estimated on its own, kept by its level and its To
  const pkg = row("pkg", { to: "exfat" });
  state.lists.convert = [pkg];
  if (estimateKey(19, "exfat") !== "19:exfat") say("estimateKey: " + estimateKey(19, "exfat"));
  if (!estimable(pkg) || !wantsEstimate(pkg)) say("a package to an .exfat is not estimated: " + estimable(pkg) + " " + wantsEstimate(pkg));
  askEstimates();
  if (asked.join() !== "D:/g/pkg 19") say("asked: " + asked);
  answer(figures);
  await settle();
  if (!pkg.estimates["19:exfat"] || typeof pkg.estimates["19:exfat"] !== "object") say("the estimate is not kept as 19:exfat: " + JSON.stringify(pkg.estimates));
  if (estimateOf(pkg) !== pkg.estimates["19:exfat"]) say("estimateOf of a package to an .exfat");
  const image = levelMade(figures, "exfat", pkg.game.Files).made;
  if (estimateWarning(pkg) !== t("notSmaller")(isolate(".exfat"), size(image))) say("the .exfat's warning: " + estimateWarning(pkg));
  // another To: nothing said of it until it is estimated for that one, which is asked
  asked.length = 0;
  setTo(pkg, "p5z");
  if (estimateOf(pkg) !== undefined) say("the .exfat's estimate is said for a .p5z: " + JSON.stringify(estimateOf(pkg)));
  if (!wantsEstimate(row("pkg", { to: "p5z" }))) say("a package to a .p5z is not estimated");
  await settle();
  if (asked.join() !== "D:/g/pkg 19") say("a To changed does not ask its estimate again: " + asked);
  answer(figures);
  await settle();
  // not smaller than its file (98 %): said with the .p5z's own figures
  if (estimateWarning(pkg) !== t("notSmaller")(isolate(".p5z"), size(79))) say("a .p5z no smaller than its package: " + estimateWarning(pkg));
  // a folder is never estimated on its own, and warns of nothing
  setTo(pkg, "folder");
  if (wantsEstimate(pkg) || estimateWarning(pkg)) say("a package to a folder is estimated or warns");
  // a .p5z to an .exfat and a MaxPack .exfat to its original dump pack nothing: no estimate, no warning, no levels
  const p5z = row("p5z", { to: "exfat" }), mine = row("mine", { to: "original" });
  p5z.estimates = { "19:exfat": { Level: 19, P5zSize: 500, FolderSize: 500 } };
  for (const r of [p5z, mine]) {
    if (estimable(r) || wantsEstimate(r)) say(r.path + " is estimable");
    if (estimateWarning(r) !== "") say(r.path + " warns: " + estimateWarning(r));
    if (canCompare(r)) say(r.path + " can compare levels");
  }
  // an .exfat of another tool, packed with zstd, to a .p5z with Keep packs: about what its file takes, as a .p5z
  state.settings.KeepPacks = true;
  const zstd = row("other", { to: "p5z" });
  Object.assign(zstd.game, { Packs: "zstd", Packed: true });
  if (estimateWarning(zstd) !== t("packedSame")(isolate(".p5z"), size(sizeBefore(zstd.game)))) say("a packed .exfat to a .p5z: " + estimateWarning(zstd));
  zstd.to = "folder";
  if (estimateWarning(zstd)) say("a packed .exfat to a folder warns: " + estimateWarning(zstd));
  state.settings.KeepPacks = false;
  // the Estimate button: each row kept by its own To
  const dump = row("dump", { to: "p5z" }), box = row("pkg", { to: "exfat" });
  state.lists.convert = [dump, box, p5z];
  let finish = null;
  window.go.main.App.EstimateGames = items => { asked.push("games " + items.map(item => item.Path).join()); return new Promise(resolve => { finish = resolve; }); };
  window.go.main.App.StopEstimates = () => Promise.resolve();
  asked.length = 0;
  const run = estimateAll();
  await settle();
  if (asked.join() !== "games D:/g/dump,D:/g/pkg") say("the button asked: " + asked);
  onEstimateRow({ I: 0, Row: { Level: 19, P5zSize: 40, FolderSize: 50 } });
  onEstimateRow({ I: 1, Row: { Level: 19, P5zSize: 40, FolderSize: 50 } });
  if (finish) finish([]);
  await run;
  if (!dump.estimates["19:p5z"] || !box.estimates["19:exfat"] || dump.estimates["19:exfat"] || box.estimates["19:p5z"]) say("the button's keys: " + JSON.stringify([dump.estimates, box.estimates]));
  // Compare levels: of a game that packs, by its To
  if (!canCompare(row("dump", { to: "folder" }))) say("a dump to a folder cannot compare levels");
  paintLevels({ row: row("dump", { to: "p5z" }), rows: [], running: false, result: null, error: "" });
  if ($("levels-for").textContent !== t("colTo") + ": " + toLabel("p5z")) say("the levels of a dump to a .p5z: " + $("levels-for").textContent);
`)
}

// TestPageConvertSteps: the bar of each game of a Convert queue has the steps of its own pair (Ruling 16), a game that
// joins the queue too.
func TestPageConvertSteps(t *testing.T) {
	runPage(t, convertFixture+`
  const job = { section: "convert", mode: "per_row", repair: 5, rows: [] };
  for (const [r, want] of [[{ mode: "exfat", repair: 5 }, "packing,reading_back,verifying,protecting"], [{ mode: "convert", repair: 0 }, "converting,reading_back,verifying"],
    [{ mode: "console" }, "unpacking,verifying"], [{ mode: "original" }, "unpacking"], [{ mode: "p5z", repair: 0 }, "packing,verifying"]])
    if (rowSteps(r, job).join() !== want) say("rowSteps of " + JSON.stringify(r) + ": " + rowSteps(r, job));
  // a queue of one mode: its own
  if (rowSteps({}, { mode: "exfat", repair: 0 }).join() !== "packing,reading_back,verifying") say("rowSteps of an .exfat queue: " + rowSteps({}, { mode: "exfat" }));
  // how far a game is, by its own steps
  const at = { mode: "exfat", repair: 0, state: "verifying", step: "verifying", total: 0, offset: 0, done: 0 };
  if (Math.abs(rowShare(at, job) - 2 / 3) > 1e-9) say("rowShare: " + rowShare(at, job));
  const going = Object.assign({}, job, { rows: [at, Object.assign({}, at, { mode: "original", state: "unpacking", step: "unpacking" })] });
  if (Math.abs(progressOf(going).share - 0.5) > 1e-9) say("progressOf: " + progressOf(going).share);
  // a .p5z to a folder joins the queue that runs: it unpacks, with no repair data
  const p5z = row("p5z", { to: "folder" });
  state.lists.convert = [p5z];
  state.busy = true;
  state.job = Object.assign({}, job, { rows: [], running: true, early: {}, opts: { Mode: "per_row" }, deletes: false });
  window.answers = { Append: 0, Space: [] };
  toJoin.push(p5z);
  await joinQueue();
  if (p5z.mode !== "console" || p5z.repair !== 0) say("the .p5z joined: " + p5z.mode + " " + p5z.repair);
  if (rowSteps(p5z, state.job).join() !== "unpacking,verifying") say("the steps of the .p5z joined: " + rowSteps(p5z, state.job));
`)
}

// TestPageConvertDone: the end card of a Convert queue says the next step of each mode made, in order, sends what can
// be sent, and counts its sizes and speed by each game's mode (Ruling 16); the report says each game's To.
func TestPageConvertDone(t *testing.T) {
	runPage(t, convertFixture+`
  const done = (name, to, mode, out, more) => Object.assign(row(name, { to, state: "ok", mode, out }), more || {});
  const job = { section: "convert", mode: "per_row", dest: "D:/out", rows: [
    done("mine", "original", "original", "D:/out/Copper Vale mine"),
    done("dump", "exfat", "exfat", "D:/out/dump.exfat", { outSize: 60 }),
    done("p5z", "exfat", "convert", "D:/out/p5z.exfat", { outSize: 50 }),
    row("pkg", { to: "p5z", state: "error", mode: "p5z", out: "" }) ] };
  const want = [t("nextExfat"), t("nextConvert"), t("nextOriginal")("D:/out")].join(" ");
  if (nextStep(job) !== want) say("nextStep: " + nextStep(job) + ", not " + want);
  if (nextStep(Object.assign({}, job, { rows: [job.rows[1]] })) !== t("nextExfat")) say("nextStep of an .exfat alone: " + nextStep(Object.assign({}, job, { rows: [job.rows[1]] })));
  if (nextStep(Object.assign({}, job, { rows: [done("dump", "p5z", "p5z", "D:/out/a.p5z")] })) !== t("nextP5z")) say("nextStep of a .p5z alone");
  const folder = done("p5z", "folder", "console", "D:/elsewhere/Game", { homebrew: false });
  if (nextStep(Object.assign({}, job, { rows: [folder] })) !== t("nextMove")("D:/elsewhere")) say("nextStep of a folder: " + nextStep(Object.assign({}, job, { rows: [folder] })));
  // the queues of one mode say what they said
  if (nextStep({ mode: "exfat", rows: [] }) !== t("nextExfat") || nextStep({ mode: "send", rows: [] }) !== t("nextSend")) say("nextStep of a queue of one mode");
  // Send: the .exfat made and converted, not the dump
  if (madeSendable(job).join() !== "D:/out/dump.exfat,D:/out/p5z.exfat") say("madeSendable: " + madeSendable(job));
  // the sizes: only what was packed (the dump unpacked would say it grew)
  const sizes = doneSizes(job);
  if (!sizes || sizes.before !== beforeOf(job.rows[1]) || sizes.after !== 60) say("doneSizes: " + JSON.stringify(sizes));
  // the speed: a conversion goes through what it made, the others through the game
  showDone(job, { Done: 3, Duration: 1e9, Saved: 0 });
  const through = job.rows[0].game.OriginalSize + job.rows[1].game.OriginalSize + 50;
  if ($("done-tile-speed").textContent !== t("speed")(size(through))) say("the speed: " + $("done-tile-speed").textContent + ", not " + t("speed")(size(through)));
  if ($("done-next").textContent !== want) say("the next step said: " + $("done-next").textContent);
  // the report: each game's To, and the queue's Convert all to as its Mode
  state.convertAll = "exfat";
  calls.length = 0;
  copyReport(inQueue(job), job.section, job.mode);
  const sent = calls.find(call => call.startsWith("CopyReport "));
  const report = sent && JSON.parse(sent.slice("CopyReport ".length))[0];
  if (!report || report.Mode !== "exfat" || report.Games.map(g => g.To).join() !== "original,exfat,exfat,p5z") say("the report: " + sent);
  calls.length = 0;
  copyReport([row("dump", { to: "folder", section: "verify" })], "verify");
  if (!calls[0] || JSON.parse(calls[0].slice("CopyReport ".length))[0].Games[0].To) say("a row of Verify says a To: " + calls[0]);
`)
}

// TestPageConvertFat32: the FAT32 dialog speaks of what the big games make (Ruling 15), and "Use a folder" makes those
// games folders this time, planning again, with nothing kept in Settings.
func TestPageConvertFat32(t *testing.T) {
	runPage(t, convertFixture+`
  if (fat32Texts(["convert", "convert"]).join() !== "fat32TextConvert,fat32AnywayExfat") say("all converted: " + fat32Texts(["convert", "convert"]));
  if (fat32Texts(["exfat", "p5z"]).join() !== "fat32TextExfat,fat32AnywayExfat") say("an .exfat and a .p5z: " + fat32Texts(["exfat", "p5z"]));
  if (fat32Texts(["p5z", "convert"]).join() !== "fat32TextExfat,fat32AnywayExfat") say("a .p5z and a conversion: " + fat32Texts(["p5z", "convert"]));
  if (fat32Texts(["p5z"]).join() !== "fat32Text,fat32Anyway") say("all .p5z: " + fat32Texts(["p5z"]));
  const lines = [];
  line = (name, text) => { lines.push(name + " " + text); return {}; };
  const dump = row("dump", { to: "exfat" }), pkg = row("pkg", { to: "p5z" }), small = row("other", { to: "p5z" });
  const rows = [dump, pkg, small];
  state.lists.convert = rows;
  state.busy = true;
  const planned = [];
  window.go = { main: { App: {
    Plan: async (section, items, opts) => { planned.push(items.map(item => item.To).join()); return items.map((item, n) => ({ Item: { Name: "Copper Vale " + n, OriginalSize: 100 }, Mode: item.To, Warnings: [],
      Block: n < 2 && item.To !== "folder" ? (item.To === "exfat" ? "fat32_too_big_exfat" : "fat32_too_big") : "" })); },
    SetSettings: async () => { planned.push("SetSettings"); },
  } } };
  let text = "", folderHidden = null;
  ask = () => { text = $("fat32-text").textContent; folderHidden = $("fat32-folder").hidden; return Promise.resolve("folder"); };
  const plans = await plan("convert", rows, { Mode: "per_row", Runtime: "" });
  if (text !== t("fat32TextExfat") || folderHidden !== false) say("the words of an .exfat and a .p5z: " + text + " " + folderHidden);
  if (planned.join("|") !== "exfat,p5z,p5z|folder,folder,p5z") say("planned: " + planned.join("|"));
  if (dump.to !== "folder" || pkg.to !== "folder" || small.to !== "p5z") say("the To after Use a folder: " + [dump.to, pkg.to, small.to]);
  if (calls.some(call => call.startsWith("SetSettings")) || planned.includes("SetSettings")) say("Use a folder kept something in Settings");
  if (!plans || plans.length !== 3) say("the plans after Use a folder: " + JSON.stringify(plans));
  // all converted: their own words, the size of the image, no folder offered
  const p5z = row("p5z", { to: "exfat" });
  window.go.main.App.Plan = async (section, items) => items.map(() => ({ Item: { Name: "Copper Vale", OriginalSize: 10 }, Mode: "convert", Need: 5368709120, Warnings: [], Block: "fat32_too_big_exfat" }));
  lines.length = 0;
  ask = () => { text = $("fat32-text").textContent; folderHidden = $("fat32-folder").hidden; return Promise.resolve("cancel"); };
  await plan("convert", [p5z], { Mode: "per_row", Runtime: "" });
  if (text !== t("fat32TextConvert")(size(5368709120)) || $("fat32-anyway").textContent !== t("fat32AnywayExfat")) say("the words of a conversion: " + text);
  if (lines.join() !== "Copper Vale " + size(5368709120)) say("the size of a conversion: " + lines);
  if (folderHidden !== true) say("a conversion is offered a folder");
  // a mixed queue: Use a folder makes a folder of the big game that packs only; the big .p5z converted keeps its To
  // (never turned into an unpack), and FAT32 asks of it again, in a conversion's words
  const dump2 = row("dump", { to: "exfat" }), p5z2 = row("p5z", { to: "exfat" });
  const pairs = [dump2, p5z2];
  state.lists.convert = pairs;
  window.go.main.App.Plan = async (section, items) => items.map((item, n) => {
    const mode = modeOfPair(pairs[n].game, item.To);
    return { Item: { Name: "Copper Vale " + n, OriginalSize: 10 }, Mode: mode, Need: 5368709120, Warnings: [], Block: mode === "folder" ? "" : "fat32_too_big_exfat" };
  });
  const said = [];
  ask = () => { said.push([$("fat32-text").textContent, $("fat32-folder").hidden]); return Promise.resolve(said.length === 1 ? "folder" : "cancel"); };
  await plan("convert", pairs, { Mode: "per_row", Runtime: "" });
  if (dump2.to !== "folder" || p5z2.to !== "exfat") say("Use a folder in a mixed queue: " + dump2.to + " " + p5z2.to);
  if (said.length !== 2 || said[0][0] !== t("fat32TextExfat") || said[0][1] !== false || said[1][0] !== t("fat32TextConvert")(size(5368709120)) || said[1][1] !== true)
    say("the FAT32 dialogs of a mixed queue: " + JSON.stringify(said));
`)
}

// TestPageConvertOriginals: with Delete originals on, the originals dialog lists only the games whose pair packs
// (Ruling 15): a .p5z converted and an .exfat unpacked keep theirs and are not listed, nor asked about when they join.
func TestPageConvertOriginals(t *testing.T) {
	runPage(t, convertFixture+`
  const dump = row("dump", { to: "exfat" }), p5z = row("p5z", { to: "exfat" }), mine = row("mine", { to: "original" });
  state.lists.convert = [dump, p5z, mine];
  state.section = "convert";
  state.deleteOriginals = true;
  state.settings = Object.assign({}, state.settings, { LastDest: "D:/out" });
  window.go = { main: { App: {
    Plan: async (section, items) => items.map(item => ({ Item: { Name: item.Path, Kind: item.Path === "D:/g/dump" ? "folder" : "p5z", OriginalSize: 100 },
      Mode: modeOfPair(state.lists.convert.find(r => r.path === item.Path).game, item.To), Block: "", Warnings: [], Replace: [], Out: "D:/out/x" })),
    Space: async () => [],
    Start: async () => {},
  } } };
  const lines = [];
  line = name => { lines.push(name); return {}; };
  let asked = 0;
  ask = () => { asked++; return Promise.resolve("cancel"); };
  await startQueue();
  if (asked !== 1 || lines.join() !== "D:/g/dump") say("the originals listed: " + lines + " (asked " + asked + ")");
  // no game that packs: nothing is asked
  lines.length = 0;
  asked = 0;
  state.lists.convert = [p5z, mine];
  await startQueue();
  if (asked || lines.length) say("asked about originals that do not go: " + lines);
  // a game that joins the queue: asked only of one that packs
  state.busy = true;
  state.job = { section: "convert", mode: "per_row", repair: 0, rows: [], running: true, early: {}, opts: { Mode: "per_row", DeleteOriginals: true }, deletes: true };
  state.lists.convert = [p5z];
  p5z.state = "";
  const appended = [];
  window.go.main.App.Append = async (...args) => { appended.push(args[4]); return 0; };
  toJoin.push(p5z);
  await joinQueue();
  if (asked || appended.join() !== "false") say("a .p5z converted that joins is asked about its original: " + asked + " " + appended);
`)
}

// TestPageConvertToWhileQueued: a game that waits its turn in the queue that runs can still change its To: it leaves
// the queue and joins it again with its new To. One that started, or ended well, cannot.
func TestPageConvertToWhileQueued(t *testing.T) {
	runPage(t, convertFixture+`
  const going = row("dump", { to: "exfat", state: "packing", mode: "exfat" });
  const waits = row("pkg", { to: "exfat", state: "queued", mode: "exfat" });
  state.lists.convert = [going, waits];
  state.busy = true;
  state.job = { section: "convert", mode: "per_row", repair: 0, rows: [going, waits], running: true, early: {}, opts: { Mode: "per_row" }, deletes: false };
  if (toLocked(waits)) say("the To of a game that waits is locked");
  if (!toLocked(going)) say("the To of a game at work is not locked");
  window.answers = { Unqueue: true, Append: 2, Space: [] };
  setTo(waits, "p5z");
  await Promise.resolve(); await Promise.resolve();
  if (!calls.includes('Unqueue ["convert",1]')) say("not taken out of the queue: " + calls);
  if (waits.to !== "p5z") say("its To: " + waits.to);
  if (state.job.rows[1] === waits || !state.job.rows[1].unqueued) say("its old place still holds it");
  await joinQueue();
  if (state.job.rows[2] !== waits || waits.state !== "queued" || waits.mode !== "p5z") say("not queued again as a .p5z: " + state.job.rows.indexOf(waits) + " " + waits.state + " " + waits.mode);
  // the window says it started meanwhile: it keeps its To
  const late = row("dump", { to: "exfat", state: "queued", mode: "exfat" });
  state.lists.convert.push(late);
  state.job.rows[3] = late;
  window.answers = { Unqueue: false };
  setTo(late, "p5z");
  await Promise.resolve(); await Promise.resolve();
  if (late.to !== "exfat" || state.job.rows[3] !== late) say("a game that started changed its To: " + late.to);
`)
}
