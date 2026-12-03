// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// findFixture is a list of Verify with three games in folders, made as the page makes its rows. The timers are kept
// in timers (runTimers runs the ones still due), typeFind writes in the box as the user would, chooseFilter picks a
// choice of the selector, and shown and hidden say the paths of the rows the find leaves in sight and the ones it hides.
const findFixture = `
  $("list-filter").replaceChildren = function (...nodes) { this.children = nodes; };
  const timers = new Map();
  let timerId = 0;
  setTimeout = (fn, ms) => { timers.set(++timerId, { fn, ms }); return timerId; };
  clearTimeout = id => { timers.delete(id); };
  const runTimers = () => { const due = [...timers.values()]; timers.clear(); for (const timer of due) timer.fn(); };
  const rowOf = (path, game, rowState) => {
    const r = newRow(path, "verify");
    r.game = Object.assign({ Path: path, Name: "", TitleID: "", Kind: "p5z", Packed: true, OriginalSize: 10 }, game);
    r.state = rowState || "";
    return r;
  };
  const racing = rowOf("D:/Games/Racing/Velocity Rush.p5z", { Name: "Velocity Rush", TitleID: "PPSA01111" });
  const garden = rowOf("D:/Games/Puzzle/Pokémon Garden.p5z", { Name: "Pokémon Garden", TitleID: "CUSA02222" });
  const copper = rowOf("E:/Backups/Copper Vale Deluxe.p5z", { Name: "Copper Vale", TitleID: "PPSA03333" });
  state.lists.verify = [racing, garden, copper];
  state.section = "verify";
  const view = () => state.view.verify;
  const paths = list => list.map(r => r.path).join();
  const shown = () => paths(state.lists.verify.filter(r => !r.tr.classList.contains("find-out")));
  const typeFind = text => { $("list-find").value = text; findTyped(); };
  const chooseFilter = value => { $("list-filter").value = value; filterChosen(); };
  paintList();
`

// TestPageFindByName: a word of the game's name keeps that row in sight and hides the others.
func TestPageFindByName(t *testing.T) {
	runPage(t, findFixture+`
  if (typeof rowMatches !== "function" || typeof paintFind !== "function") say("no rowMatches or paintFind");
  if (JSON.stringify(view()) !== JSON.stringify({ find: "", filter: "", sortKey: "", sortDir: 1 })) say("the view at the start: " + JSON.stringify(view()));
  if (shown() !== paths([racing, garden, copper])) say("before finding: " + shown());
  typeFind("velocity");
  if (view().find !== "velocity") say("the view's find: " + view().find);
  if (shown() !== racing.path) say("by name: " + shown());
  // a row not read yet is found by its file name
  const unread = newRow("F:/Other/Silent Harbor.p5z", "verify");
  state.lists.verify.push(unread);
  typeFind("harbor");
  if (shown() !== unread.path) say("by the file name of a row not read: " + shown());
  if (!rowMatches(racing, { find: "rush", filter: "" }) || rowMatches(racing, { find: "copper", filter: "" })) say("rowMatches by name");
`)
}

// TestPageFindByTitleID: the title ID (CUSA/PPSA) finds its game.
func TestPageFindByTitleID(t *testing.T) {
	runPage(t, findFixture+`
  typeFind("cusa02222");
  if (shown() !== garden.path) say("by title ID: " + shown());
  typeFind("PPSA03333");
  if (shown() !== copper.path) say("by title ID in capitals: " + shown());
`)
}

// TestPageFindByFolder: a folder of the path finds the games in it, and the file name finds a game whose name differs.
func TestPageFindByFolder(t *testing.T) {
	runPage(t, findFixture+`
  typeFind("games");
  if (shown() !== paths([racing, garden])) say("by folder: " + shown());
  typeFind("backups");
  if (shown() !== copper.path) say("by another folder: " + shown());
  typeFind("deluxe");
  if (shown() !== copper.path) say("by the file name: " + shown());
`)
}

// TestPageFindIgnoresCaseAndAccents: neither the case nor the accents count, on either side.
func TestPageFindIgnoresCaseAndAccents(t *testing.T) {
	runPage(t, findFixture+`
  typeFind("pokemon");
  if (shown() !== garden.path) say("pokemon: " + shown());
  typeFind("POKÉMON");
  if (shown() !== garden.path) say("POKÉMON: " + shown());
  typeFind("vÉlocity");
  if (shown() !== racing.path) say("vÉlocity: " + shown());
`)
}

// TestPageFindAllWords: every word typed must be there, anywhere in the name, ID or path.
func TestPageFindAllWords(t *testing.T) {
	runPage(t, findFixture+`
  typeFind("copper vale");
  if (shown() !== copper.path) say("two words: " + shown());
  typeFind("copper rush");
  if (shown() !== "") say("two words of different games: " + shown());
  typeFind("  rush   racing ");
  if (shown() !== racing.path) say("words with spaces around: " + shown());
  typeFind("ppsa backups");
  if (shown() !== copper.path) say("an ID and a folder: " + shown());
`)
}

// TestPageFindEscEmpties: Esc in the box empties it and shows every row, and never cancels the queue running.
func TestPageFindEscEmpties(t *testing.T) {
	runPage(t, findFixture+`
  typeFind("velocity");
  state.busy = true;
  state.job = { section: "verify", mode: "verify", rows: [], running: true };
  calls.length = 0;
  const esc = { key: "Escape", code: "Escape", ctrlKey: false, metaKey: false, shiftKey: false, altKey: false, target: Object.assign($("list-find"), { tagName: "INPUT", type: "search" }) };
  esc.preventDefault = () => { esc.prevented = true; };
  findKey(esc);
  onKey(esc);
  if ($("list-find").value !== "" || view().find !== "") say("Esc did not empty the box: " + $("list-find").value + " " + view().find);
  if (shown() !== paths([racing, garden, copper])) say("after Esc: " + shown());
  if ($("cancel-dialog").open || calls.includes("Cancel")) say("Esc in the box asks to cancel: " + calls);
`)
}

// TestPageFindCount: the count says how many rows show, once the typing stops for 300 ms, and goes at once when
// nothing is found or filtered.
func TestPageFindCount(t *testing.T) {
	runPage(t, findFixture+`
  if ($("list-found").textContent !== "") say("a count with nothing found: " + $("list-found").textContent);
  typeFind("velo");
  typeFind("velocity");
  const due = [...timers.values()];
  if (due.length !== 1 || due[0].ms !== 300) say("the timers of the count: " + JSON.stringify(due.map(timer => timer.ms)));
  if ($("list-found").textContent !== "") say("the count before the timer: " + $("list-found").textContent);
  runTimers();
  if ($("list-found").textContent !== t("listFound")(1, 3) || t("listFound")(1, 3) !== "Showing 1 of 3") say("the count: " + $("list-found").textContent);
  // a paint that changes nothing does not start the timer again
  paintList();
  if (timers.size) say("a paint with the same count starts a timer");
  typeFind("");
  if ($("list-found").textContent !== "") say("the count with the box empty: " + $("list-found").textContent);
  runTimers();
  if ($("list-found").textContent !== "") say("a count came after the box was emptied: " + $("list-found").textContent);
`)
}

// TestPageNothingMatches: with nothing found the list says so, and Show all empties the box and the filter.
func TestPageNothingMatches(t *testing.T) {
	runPage(t, findFixture+`
  if (!$("list-none").hidden) say("Nothing matches shows with every row in sight");
  copper.state = "error";
  paintList();
  chooseFilter("error");
  typeFind("velocity");
  if ($("list-none").hidden) say("Nothing matches is hidden with no row in sight");
  showAll();
  if (view().find !== "" || view().filter !== "" || $("list-find").value !== "") say("Show all: " + JSON.stringify(view()) + " " + $("list-find").value);
  if (shown() !== paths([racing, garden, copper])) say("after Show all: " + shown());
  if (!$("list-none").hidden) say("Nothing matches after Show all");
  // an empty list is not a list where nothing matches
  view().find = "velocity";
  state.lists.verify = [];
  paintList();
  if (!$("list-none").hidden) say("Nothing matches in an empty list");
  for (const key of ["findPlaceholder", "filterPending", "nothingFound", "showAll", "keyFind"]) if (typeof t(key) !== "string" || !t(key)) say("no text " + key);
  for (const key of ["filterAll", "listFound"]) if (typeof t(key) !== "function") say("no text " + key);
  if (t("filterAll")(3) !== "All (3)") say("filterAll: " + t("filterAll")(3));
`)
}

// TestPageFilterOffered: the selector shows once a row ended, with the counts of the choices that have rows.
func TestPageFilterOffered(t *testing.T) {
	runPage(t, findFixture+`
  if (!$("list-filter").hidden) say("the filter shows with no row ended");
  racing.state = "ok";
  garden.state = "error";
  copper.state = "waiting";
  paintList();
  const select = $("list-filter");
  if (select.hidden) say("the filter is hidden with rows ended");
  const options = (select.children || []).map(option => option.value + "=" + option.textContent).join("|");
  const want = ["=" + t("filterAll")(3), "pending=" + t("filterPending") + " (1)", "ok=" + t("state_ok") + " (1)", "error=" + t("state_error") + " (1)"].join("|");
  if (options !== want) say("the choices: " + options + ", not " + want);
  if (options !== "=All (3)|pending=Not finished (1)|ok=OK (1)|error=Error (1)") say("the choices in English: " + options);
  chooseFilter("pending");
  if (view().filter !== "pending" || shown() !== copper.path) say("Not finished: " + view().filter + " " + shown());
  chooseFilter("ok");
  if (shown() !== racing.path) say("OK: " + shown());
  chooseFilter("");
  if (shown() !== paths([racing, garden, copper])) say("All: " + shown());
`)
}

// TestPageFilterBackToAll: a state chosen that runs out of rows (the game ran again) goes back to All.
func TestPageFilterBackToAll(t *testing.T) {
	runPage(t, findFixture+`
  racing.state = "ok";
  garden.state = "error";
  paintList();
  chooseFilter("error");
  if (shown() !== garden.path) say("Error: " + shown());
  garden.state = "";
  paintList();
  if (view().filter !== "") say("the filter of a state with no rows: " + view().filter);
  if (shown() !== paths([racing, garden, copper])) say("after the filter went back to All: " + shown());
  // with no row ended, the selector goes, and so does its choice
  chooseFilter("pending");
  racing.state = "";
  paintList();
  if (!$("list-filter").hidden || view().filter !== "") say("with no row ended: " + $("list-filter").hidden + " " + view().filter);
`)
}

// TestPageFindAndFilter: the box and the selector apply together; Clear empties both.
func TestPageFindAndFilter(t *testing.T) {
	runPage(t, findFixture+`
  racing.state = "error";
  garden.state = "error";
  copper.state = "ok";
  paintList();
  chooseFilter("error");
  typeFind("games");
  if (shown() !== paths([racing, garden])) say("Error and games: " + shown());
  typeFind("garden");
  if (shown() !== garden.path) say("Error and garden: " + shown());
  typeFind("copper");
  if (shown() !== "") say("Error and copper: " + shown());
  if (!rowMatches(garden, { find: "garden", filter: "error" }) || rowMatches(garden, { find: "garden", filter: "ok" }) || rowMatches(copper, { find: "", filter: "pending" })) say("rowMatches with both");
  // Clear empties the box and the filter of its section, and only of it
  state.view.convert.find = "kept";
  render = () => {};
  clearList();
  if (view().find !== "" || view().filter !== "" || state.view.convert.find !== "kept") say("Clear: " + JSON.stringify(state.view));
`)
}

// TestPageFindKeepsStart: the rows the find hides still go to Start.
func TestPageFindKeepsStart(t *testing.T) {
	runPage(t, findFixture+`
  typeFind("velocity");
  if (shown() !== racing.path) say("the find: " + shown());
  if (paths(readyRows("verify")) !== paths([racing, garden, copper])) say("readyRows: " + paths(readyRows("verify")));
  render = () => {};
  window.answers = { Plan: state.lists.verify.map(r => ({ Item: itemOf(r), Block: "", Warnings: [], Replace: [], Out: "" })), Space: [] };
  calls.length = 0;
  await startQueue();
  const start = calls.find(call => call.startsWith("Start "));
  const sent = start ? JSON.parse(start.slice("Start ".length))[1].map(item => item.Path).join() : "";
  if (sent !== paths([racing, garden, copper])) say("Start: " + calls.map(call => call.split(" ")[0]) + " " + sent);
`)
}

// TestPageCtrlFFocusesFind: Ctrl+F (⌘F) puts the focus in the box in a section with a list that has rows, and the
// keyboard list says it; nothing in the Console section, in Settings or with an empty list.
func TestPageCtrlFFocusesFind(t *testing.T) {
	runPage(t, findFixture+`
  const ctrl = (k, more) => Object.assign({ key: k, code: "", ctrlKey: true, metaKey: false, shiftKey: false, altKey: false, target: {} }, more || {});
  for (const [event, want] of [[ctrl("f"), "find"], [ctrl("F"), "find"], [ctrl("а", { code: "KeyF" }), "find"], [ctrl("f", { shiftKey: true }), ""],
    [ctrl("f", { altKey: true }), ""], [Object.assign(ctrl("f"), { ctrlKey: false, metaKey: true }), "find"]])
    if (shortcutOf(event) !== want) say("the shortcut of " + JSON.stringify(event) + ": " + shortcutOf(event));
  let focused = 0;
  $("list-find").focus = () => { focused++; };
  const press = (event, section) => { state.section = section; event.preventDefault = () => { event.prevented = true; }; onKey(event); return event; };
  const e = press(ctrl("f"), "verify");
  if (focused !== 1 || !e.prevented) say("Ctrl+F in Verify: " + focused + " " + e.prevented);
  press(ctrl("f"), "convert");
  if (focused !== 1) say("Ctrl+F in Convert with no rows gave the focus to the box");
  state.lists.console = [racing];
  press(ctrl("f"), "console");
  press(ctrl("f"), "settings");
  if (focused !== 1) say("Ctrl+F in the Console section or Settings: " + focused);
  // nothing while a dialog is open: it has its own keys
  const query = document.querySelector;
  document.querySelector = selector => (selector === "dialog[open]" ? {} : null);
  const under = press(ctrl("f"), "verify");
  document.querySelector = query;
  if (focused !== 1 || under.prevented) say("Ctrl+F under an open dialog: " + focused);
  const rows = keyRows("Win32");
  if (!rows.some(([keys, text]) => keys === "Ctrl+F" && text === t("keyFind"))) say("the keyboard list: " + JSON.stringify(rows));
  if (!keyRows("MacIntel").some(([keys]) => keys === "⌘F")) say("the keyboard list on macOS");
`)
}

// TestPageFindFollowsQueue: as a queue tells a row's state, the filter leaves it out or takes it in, its counts and
// the count line follow, and the selector shows once the first row ends.
func TestPageFindFollowsQueue(t *testing.T) {
	runPage(t, findFixture+`
  state.busy = true;
  state.job = { section: "verify", mode: "verify", rows: [racing, garden, copper], running: true, early: {} };
  for (const r of [racing, garden, copper]) r.state = "waiting";
  paintList();
  if (!$("list-filter").hidden) say("the filter shows with no row ended");
  onItem({ i: 0, state: "ok" });
  if ($("list-filter").hidden) say("the filter is hidden once a row ended in the queue");
  chooseFilter("pending");
  runTimers();
  if (shown() !== paths([garden, copper]) || $("list-found").textContent !== t("listFound")(2, 3)) say("Not finished: " + shown() + " " + $("list-found").textContent);
  onItem({ i: 1, state: "error" });
  if (shown() !== copper.path) say("a row that ended stays under Not finished: " + shown());
  const options = (select => (select.children || []).map(option => option.textContent).join("|"))($("list-filter"));
  if (options !== [t("filterAll")(3), t("filterPending") + " (1)", t("state_ok") + " (1)", t("state_error") + " (1)"].join("|")) say("the choices: " + options);
  runTimers();
  if ($("list-found").textContent !== t("listFound")(1, 3)) say("the count: " + $("list-found").textContent);
  // the last one ends: Not finished has no rows left and the filter goes back to all
  onItem({ i: 2, state: "ok" });
  if (view().filter !== "" || shown() !== paths([racing, garden, copper])) say("after the last ended: " + view().filter + " " + shown());
`)
}

// TestPageFindFollowsReading: a row read while a find is active shows once its name matches.
func TestPageFindFollowsReading(t *testing.T) {
	runPage(t, findFixture+`
  const unread = newRow("D:/Dumps/PPSA09999-app", "verify");
  state.lists.verify.push(unread);
  typeFind("harbor");
  if (shown() !== "" || $("list-none").hidden) say("before it is read: " + shown());
  window.answers = { Describe: { Path: unread.path, Name: "Silent Harbor", TitleID: "PPSA09999", Kind: "p5z", Packed: true, OriginalSize: 10 }, RepairInfo: null };
  describe(unread);
  for (let n = 0; n < 20; n++) await Promise.resolve();
  if (!unread.game || unread.game.Name !== "Silent Harbor") say("the row was not read");
  if (shown() !== unread.path) say("the row read does not show: " + shown());
  if (!$("list-none").hidden) say("Nothing matches stays with a row in sight");
`)
}

// TestPageTakenShows: a game taken to a section from a card of Details, or given by the Explorer, is never hidden by
// that section's find or filter: they go back to all.
func TestPageTakenShows(t *testing.T) {
	runPage(t, findFixture+`
  render = () => paintList();
  toast = () => {};
  copper.state = "error";
  paintList();
  chooseFilter("error");
  typeFind("copper");
  const card = newRow("G:/Cards/Amber Fields.p5z", "details");
  card.game = { Path: card.path, Name: "Amber Fields", TitleID: "PPSA04444", Kind: "p5z", Packed: true };
  state.lists.details = [card];
  state.section = "details";
  takeTo(card, "verify");
  const there = state.lists.verify.find(r => r.path === card.path);
  if (state.section !== "verify" || !there) say("takeTo: " + state.section);
  if (view().find !== "" || view().filter !== "") say("takeTo kept the view: " + JSON.stringify(view()));
  if (!there || there.tr.classList.contains("find-out")) say("the game taken is hidden");
  // the Explorer asks for a game of Verify, open already
  typeFind("velocity");
  const sent = newRow("H:/Sent/Quiet Tide.p5z", "verify");
  state.lists.verify.push(sent);
  showAdded({ verify: 1 }, "verify", [sent.path]);
  if (view().find !== "" || sent.tr.classList.contains("find-out")) say("showAdded with its section open: " + JSON.stringify(view()));
  // and from another section
  typeFind("velocity");
  state.section = "convert";
  showAdded({ verify: 1 }, "verify", [sent.path]);
  if (state.section !== "verify" || view().find !== "") say("showAdded from another section: " + state.section + " " + JSON.stringify(view()));
  // what came to a section that opens for it
  typeFind("velocity");
  state.section = "details";
  showAdded({ verify: 1 });
  if (state.section !== "verify" || view().find !== "") say("the section that opens for what came: " + state.section + " " + JSON.stringify(view()));
`)
}

// TestPageEmptiedKeepsNoFind: a list emptied row by row loses its find and filter, as Clear empties them.
func TestPageEmptiedKeepsNoFind(t *testing.T) {
	runPage(t, findFixture+`
  render = () => paintList();
  typeFind("velocity");
  dropRow(racing);
  if (view().find !== "velocity") say("the find went with a row while others stay: " + view().find);
  dropRow(garden);
  dropRow(copper);
  if (view().find !== "" || view().filter !== "") say("an emptied list keeps its view: " + JSON.stringify(view()));
`)
}

// TestPageAddedShows: games added to a section (dropped, Add files, Add folder, also into the section open) empty its
// find and set its filter to all, so they never arrive hidden; the watched folder's do not touch it.
func TestPageAddedShows(t *testing.T) {
	runPage(t, findFixture+`
  render = () => paintList();
  toast = () => {};
  copper.state = "error";
  paintList();
  const narrow = () => { chooseFilter("error"); typeFind("copper"); };
  // dropped on the section open
  narrow();
  window.answers = { Expand: ["H:/Dropped/Quiet Tide.p5z"] };
  await dropped(["H:/Dropped"]);
  const dropped1 = state.lists.verify.find(r => r.path === "H:/Dropped/Quiet Tide.p5z");
  if (!dropped1 || view().find !== "" || view().filter !== "" || dropped1.tr.classList.contains("find-out")) say("dropped: " + JSON.stringify(view()));
  // Add files and Add folder (and their keys) add what was chosen to the section open
  narrow();
  addPaths("verify", ["H:/Chosen/Amber Fields.p5z"]);
  if (view().find !== "" || view().filter !== "") say("Add files: " + JSON.stringify(view()));
  // nothing new (a game already there) leaves the view as it is
  narrow();
  addPaths("verify", [racing.path]);
  if (view().find !== "copper" || view().filter !== "error") say("a game already there emptied the view: " + JSON.stringify(view()));
  // the watched folder's games do not touch Convert's view
  watchSoon = () => {};
  state.view.convert.find = "kept";
  state.view.convert.filter = "error";
  onWatchFound({ paths: ["W:/Watched/New Game"] });
  if (!state.lists.convert.some(r => r.path === "W:/Watched/New Game")) say("the watched folder's game was not added");
  if (state.view.convert.find !== "kept" || state.view.convert.filter !== "error") say("the watched folder emptied the view: " + JSON.stringify(state.view.convert));
`)
}

// TestPageFindCostLinear: adding and reading a list applies the find about once per row read, not once per row
// painted: with 10 and with 50 games in Convert, the times paintFind runs grow with the games, not with their square.
func TestPageFindCostLinear(t *testing.T) {
	runPage(t, findFixture+`
  render = () => paintList();
  toast = () => {};
  state.section = "convert";
  const paint = paintFind;
  let applied = 0;
  paintFind = () => { applied++; paint(); };
  window.answers = { Describe: { Name: "A game", TitleID: "PPSA05555", Kind: "folder", OriginalSize: 10, Destinations: ["exfat", "p5z", "folder"] } };
  const read = async n => {
    state.lists.convert = [];
    applied = 0;
    addPaths("convert", Array.from({ length: n }, (_, k) => "D:/Many/Game " + k));
    for (let k = 0; k < 100000 && (describing || toDescribe.length); k++) await Promise.resolve();
    if (describing || toDescribe.length) say("the reading of " + n + " games did not end");
    if (state.lists.convert.some(r => !r.game)) say("a game of " + n + " was not read");
    return applied;
  };
  const small = await read(10), large = await read(50);
  if (large > 2 * 50 + 10) say("the find ran " + large + " times to add and read 50 games (" + small + " for 10)");
  // the watched folder's tick and a repaint of many rows apply it once
  applied = 0;
  for (const r of state.lists.convert) r.watched = true;
  watchTick();
  if (applied > 1) say("a tick of the watched folder ran the find " + applied + " times");
`)
}

// TestPageFilterUnreadable: a game that could not be read counts as Error in the filter (its count and its choice), as
// it sorts with Error.
func TestPageFilterUnreadable(t *testing.T) {
	runPage(t, findFixture+`
  const unreadable = newRow("F:/Broken/Lost Dump", "verify");
  unreadable.error = "not a game";
  state.lists.verify.push(unreadable);
  racing.state = "ok";
  paintList();
  const options = (select => (select.children || []).map(option => option.value + "=" + option.textContent).join("|"))($("list-filter"));
  if (options !== "=All (4)|pending=Not finished (2)|ok=OK (1)|error=Error (1)") say("the choices: " + options);
  chooseFilter("error");
  if (shown() !== unreadable.path) say("Error: " + shown());
  chooseFilter("pending");
  if (shown() !== paths([garden, copper])) say("Not finished: " + shown());
  // with only a game that could not be read ended, the filter is offered
  racing.state = "";
  paintList();
  if ($("list-filter").hidden) say("the filter is hidden with a game that could not be read");
`)
}

// TestPageFilterLabel: the filter's selector says what it does to a screen reader, not the column it filters by.
func TestPageFilterLabel(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("frontend", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`<select id="list-filter"[^>]*data-t-label="filterLabel"`).Match(page) {
		t.Error(`the filter's selector has no data-t-label="filterLabel"`)
	}
	runPage(t, `
  if (t("filterLabel") !== "Filter by result") say("filterLabel: " + t("filterLabel"));
`)
}
