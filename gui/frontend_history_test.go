// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"strings"
	"testing"
)

// historyFixture is the History section with three works kept, as the window gives them (the oldest first): a queue
// of Convert that went well, one of Verify with a game that failed and one of Convert that was cancelled. The
// elements made keep what is put in them (children), toasts are kept in toasts, and below, inside and texts read what
// was painted.
const historyFixture = `
  const made = document.createElement;
  document.createElement = tag => {
    const e = made(tag);
    e.tagName = String(tag).toUpperCase();
    e.append = function (...nodes) { this.children.push(...nodes); };
    e.replaceChildren = function (...nodes) { this.children = nodes; };
    return e;
  };
  $("history-list").replaceChildren = function (...nodes) { this.children = nodes; };
  const toasts = [];
  toast = text => toasts.push(text);
  const day = 86400000, now = Date.now();
  const workOf = (when, section, mode, rows, more) => Object.assign({ when, section, mode, seconds: 75, done: rows.filter(r => r.state === "ok").length,
    failed: rows.filter(r => r.state === "error").length, skipped: 0, cancelledGames: rows.filter(r => r.state === "cancelled").length, rows, text: "" }, more);
  const racing = { name: "Velocity Rush", titleId: "PPSA01111", state: "ok", source: "D:/Games/Racing/Velocity Rush", output: "E:/Out/Velocity Rush.exfat", before: 1000, after: 600 };
  const harbor = { name: "Silent Harbor", titleId: "PPSA04444", state: "ok", source: "D:/Games/Sea/Silent Harbor", output: "E:/Out/Silent Harbor.exfat", before: 2000, after: 900 };
  const garden = { name: "Pokémon Garden", titleId: "CUSA02222", state: "error", note: "a file differs", source: "D:/Games/Puzzle/Pokémon Garden.p5z" };
  const copper = { name: "Copper Vale", titleId: "PPSA03333", state: "cancelled", source: "E:/Backups/Copper Vale" };
  const good = workOf(now - 2 * day, "convert", "exfat", [racing, harbor], { saved: 1500 });
  const failed = workOf(now - day, "verify", "verify", [garden]);
  const cancelled = workOf(now, "convert", "p5z", [copper], { cancelled: true });
  state.history = [good, failed, cancelled];
  state.historyFile = "C:/Settings/history.txt";
  state.section = "history";
  // the tiles of the titles have their icon already (the stand-in document has no menu to take it from)
  $("history-tile").firstChild = {};
  $("settings-tile").firstChild = {};
  // every element under one, the element itself first
  const below = node => [node, ...(node.children || []).flatMap(below)];
  const texts = node => below(node).map(e => e.textContent).filter(Boolean).join(" | ");
  const cards = () => below($("history-list")).filter(e => e.tagName === "DETAILS");
  const shownWorks = () => historyShown().map(shown => shown.work);
  // the same things, in the same order
  const same = (a, b) => a.length === b.length && a.every((x, n) => x === b[n]);
`

// historyQueue is a queue of Convert the watched folder brought, with a game made and one skipped by the user, about
// to end: its job as startQueue makes it, and render painting nothing (onDone is what is checked).
const historyQueue = `
  const toasts = [];
  toast = text => toasts.push(text);
  render = () => {};
  showDone = () => {};
  state.historyFile = "C:/Settings/history.txt";
  state.settings.HistoryKeep = 100;
  const made = newRow("D:/Games/Velocity Rush", "convert");
  Object.assign(made, { game: { Name: "Velocity Rush", TitleID: "PPSA01111", Kind: "folder", OriginalSize: 1000 }, state: "ok", out: "E:/Out/Velocity Rush.exfat", outSize: 600 });
  const skipped = newRow("D:/Games/Copper Vale", "convert");
  Object.assign(skipped, { game: { Name: "Copper Vale", TitleID: "PPSA03333", Kind: "folder", OriginalSize: 2000 }, state: "skipped", detail: "skipped_now" });
  const queue = more => { state.busy = true; state.job = Object.assign({ section: "convert", mode: "exfat", rows: [made, skipped], running: true, watched: true, started: 1764930000000 }, more); calls.length = 0; };
  const added = () => calls.filter(call => call.startsWith("AddToHistory "));
`

// TestPageHistoryAddsWork: a queue that ends goes to the window with its rows as the list showed them (name, title ID,
// result, note, paths and sizes), its counts, how long it took, the watched folder's mark and its text, with how many
// to keep; the list the window gives back is the one History shows.
func TestPageHistoryAddsWork(t *testing.T) {
	runPage(t, historyQueue+`
  const kept = [{ when: 1 }];
  window.answers = { AddToHistory: kept };
  queue();
  onDone({ Done: 1, Failed: 0, Skipped: 1, Cancelled: 0, Saved: 400, Duration: 75e9 });
  if (added().length !== 1) say("AddToHistory calls: " + added().length);
  else {
    const [work, keep] = JSON.parse(added()[0].slice("AddToHistory ".length));
    if (keep !== 100) say("keep: " + keep);
    for (const [field, want] of [["when", 1764930000000], ["section", "convert"], ["mode", "exfat"], ["watched", true], ["cancelled", false], ["seconds", 75],
      ["done", 1], ["failed", 0], ["skipped", 1], ["cancelledGames", 0], ["saved", 400]])
      if (work[field] !== want) say(field + ": " + JSON.stringify(work[field]));
    const want = [{ name: "Velocity Rush", titleId: "PPSA01111", state: "ok", note: "", source: "D:/Games/Velocity Rush", output: "E:/Out/Velocity Rush.exfat", before: 1000, after: 600 },
      { name: "Copper Vale", titleId: "PPSA03333", state: "skipped", note: t("detail_skipped_now"), source: "D:/Games/Copper Vale", output: "", before: 2000, after: 0 }];
    if (JSON.stringify(work.rows) !== JSON.stringify(want)) say("the rows: " + JSON.stringify(work.rows));
    const lines = String(work.text).split(String.fromCharCode(10));
    if (lines.length !== 3) say("the text has " + lines.length + " lines: " + work.text);
    if (!lines[0].includes(workLine(work)) || !lines[0].includes(t("historyWatched")) || !lines[0].includes("2025-12-05")) say("the text's first line: " + lines[0]);
    if (!lines[1].includes("Velocity Rush") || !lines[1].includes(t("state_ok")) || !lines[1].includes("E:/Out/Velocity Rush.exfat")) say("the text of the game made: " + lines[1]);
    if (!lines[2].includes(t("detail_skipped_now")) || !lines[2].includes(t("state_skipped"))) say("the text of the game skipped: " + lines[2]);
    if (!workLine(work).startsWith(t("convert") + ": .exfat")) say("the line: " + workLine(work));
  }
  await Promise.resolve();
  await Promise.resolve();
  if (state.history !== kept) say("the list kept is not the window's: " + JSON.stringify(state.history));
  if (toasts.length) say("toasts: " + toasts);
  // the user cancelled it: the work says so
  state.cancelling = true;
  queue({ watched: false });
  onDone({ Done: 0, Failed: 0, Skipped: 0, Cancelled: 2, Duration: 1e9 });
  const [work] = JSON.parse(added()[0].slice("AddToHistory ".length));
  if (!work.cancelled || work.watched || work.cancelledGames !== 2) say("the cancelled one: " + JSON.stringify(work));
`)
}

// TestPageHistoryNotForEmptyQueue: a queue in which no game was even tried is not kept, nor anything without a folder for
// the settings; a failure of the window only toasts, and the end of the queue goes on.
func TestPageHistoryNotForEmptyQueue(t *testing.T) {
	runPage(t, historyQueue+`
  queue();
  onDone({ Done: 0, Failed: 0, Skipped: 0, Cancelled: 0, Duration: 0 });
  if (added().length) say("an empty queue is kept");
  queue();
  state.historyFile = "";
  onDone({ Done: 1, Failed: 0, Skipped: 0, Cancelled: 0, Duration: 0 });
  if (added().length) say("kept with no folder for it");
  state.historyFile = "C:/Settings/history.txt";
  go.call = name => (name === "AddToHistory" ? Promise.reject(new Error("disk full")) : Promise.resolve(null));
  queue();
  onDone({ Done: 1, Failed: 0, Skipped: 0, Cancelled: 0, Duration: 0 });
  await Promise.resolve();
  await Promise.resolve();
  if (!toasts.includes("disk full")) say("the failure is not said: " + toasts);
  if (state.busy || !state.job.summary) say("the end of the queue stopped");
`)
}

// TestPageHistoryBeforeCountdown: the work is given to the window before When done starts the count to shut down.
func TestPageHistoryBeforeCountdown(t *testing.T) {
	runPage(t, historyQueue+`
  // the banner of the count starts over the window, as in the checks of When done
  document.body.insertBefore = node => { node.parentNode = document.body; };
  $("shutdown-banner").parentNode = document.body;
  state.setup = { hibernate: true, coreVersion: "maxpack-core 1.0.0" };
  $("when-done").value = "off";
  queue({ watched: false });
  onDone({ Done: 1, Failed: 0, Skipped: 1, Cancelled: 0, Duration: 1e9 });
  const at = name => calls.findIndex(call => call.startsWith(name));
  if (at("AddToHistory") < 0 || at("ShutDownIn") < 0 || at("AddToHistory") > at("ShutDownIn")) say("the order: " + calls.map(call => call.split(" ")[0]));
`)
}

// TestPageHistoryGroupsByDay: the works go newest first, under Today, Yesterday, the weekday within a week and else the
// date, in the language of the window; each card starts closed.
func TestPageHistoryGroupsByDay(t *testing.T) {
	runPage(t, historyFixture+`
  const old = workOf(now - 30 * day, "verify", "verify", [racing]), earlier = workOf(now - 3 * day, "verify", "verify", [harbor]), later = workOf(now - 1, "verify", "verify", [racing]);
  state.history = [old, good, earlier, failed, later, cancelled];
  const groups = historyGroups(now);
  const tag = languageInfo(state.lang)[2] || state.lang;
  const want = [t("historyToday"), t("historyYesterday"), new Date(now - 2 * day).toLocaleDateString(tag, { weekday: "long" }),
    new Date(now - 3 * day).toLocaleDateString(tag, { weekday: "long" }), new Date(now - 30 * day).toLocaleDateString(tag, { day: "numeric", month: "long", year: "numeric" })];
  if (JSON.stringify(groups.map(group => group.label)) !== JSON.stringify(want)) say("the days: " + JSON.stringify(groups.map(group => group.label)));
  if (!same(groups[0].works.map(shown => shown.work), [cancelled, later]) || groups[0].works[0].work !== cancelled) say("today, newest first");
  paintHistory();
  const heads = below($("history-list")).filter(e => e.tagName === "H2").map(e => e.textContent);
  if (JSON.stringify(heads) !== JSON.stringify(want)) say("the headings: " + JSON.stringify(heads));
  if (cards().length !== 6 || cards().some(card => card.open)) say("the cards: " + cards().length + ", open " + cards().filter(card => card.open).length);
  if (!texts(cards()[0]).includes(workLine(cancelled)) || texts(cards()[0]).includes("Copper Vale")) say("the newest card, closed: " + texts(cards()[0]));
  // its games are made as it opens
  cards()[0].open = true;
  historyToggled(cards()[0], cancelled);
  if (!texts(cards()[0]).includes("Copper Vale") || !texts(cards()[0]).includes(t("state_cancelled"))) say("the newest card, open: " + texts(cards()[0]));
  // in another language, its own words
  state.lang = "de";
  const weekday = new Date(now - 3 * day).toLocaleDateString("de", { weekday: "long" });
  if (historyGroups(now)[3].label !== weekday) say("the weekday in German: " + historyGroups(now)[3].label + ", not " + weekday);
`)
}

// TestPageHistoryFindAndFilter: With problems leaves the works with a game failed or cancelled, or cancelled; the find
// takes every word, with no case or accents, in the name, title ID and paths, and opens the works it finds with only
// their games that match.
func TestPageHistoryFindAndFilter(t *testing.T) {
	runPage(t, historyFixture+`
  const typeFind = text => { $("history-find").value = text; historyFindTyped(); };
  const chooseFilter = value => { $("history-filter").value = value; historyFilterChosen(); };
  paintHistory();
  if (!same(shownWorks(), [cancelled, failed, good])) say("all, newest first");
  chooseFilter("problems");
  if (!same(shownWorks(), [cancelled, failed])) say("with problems: " + shownWorks().map(work => work.when));
  chooseFilter("");
  typeFind("POKEMON");
  if (!same(shownWorks(), [failed])) say("pokemon: " + shownWorks().length);
  typeFind("harbor ppsa04444");
  const shown = historyShown();
  if (shown.length !== 1 || shown[0].work !== good || !same(shown[0].rows, [harbor])) say("two words of one game: " + JSON.stringify(shown.map(s => s.rows)));
  if (cards().length !== 1 || !cards()[0].open || !texts(cards()[0]).includes("Silent Harbor") || texts(cards()[0]).includes("Velocity Rush")) say("the card found: " + texts(cards()[0] || {}));
  typeFind("racing");
  if (!same(shownWorks(), [good]) || !same(historyShown()[0].rows, [racing])) say("by a folder of the source");
  typeFind("harbor copper");
  if (shownWorks().length || $("history-empty").hidden || $("history-empty").textContent !== t("nothingFound")) say("words of two games: " + shownWorks().length);
  typeFind("");
  if (shownWorks().length !== 3 || historyShown()[2].rows.length !== 2) say("the find emptied");
  if (cards().some(card => card.open)) say("the cards found stay open once the find is emptied");
  if (historyMatches(good, { find: "ppsa01111", filter: "problems" })) say("historyMatches with the filter");
`)
}

// TestPageHistoryOpenCloseAll: Open all opens every card shown, Close all closes them, and a card opened by hand stays
// open as the section is painted again.
func TestPageHistoryOpenCloseAll(t *testing.T) {
	runPage(t, historyFixture+`
  paintHistory();
  historyOpenAll();
  if (cards().length !== 3 || cards().some(card => !card.open)) say("Open all: " + cards().filter(card => card.open).length);
  historyCloseAll();
  if (cards().some(card => card.open)) say("Close all: " + cards().filter(card => card.open).length);
  // opened by hand (its toggle), then painted again
  const card = cards()[1];
  card.open = true;
  historyToggled(card, failed);
  paintHistory();
  if (cards().map(c => c.open).join() !== "false,true,false") say("opened by hand: " + cards().map(c => c.open));
`)
}

// TestPageHistoryExportRowsShown: Export asks XLSX or CSV, then gives the window the rows the find and the filter leave,
// one per game, with the header and the names in the language of the window, and says where it went.
func TestPageHistoryExportRowsShown(t *testing.T) {
	runPage(t, historyFixture+`
  let answer = "xlsx";
  const asked = [];
  ask = dialog => { asked.push(dialog); return Promise.resolve(answer); };
  window.answers = { ExportHistory: "C:/Docs/History.xlsx" };
  $("history-filter").value = "problems";
  historyFilterChosen();
  calls.length = 0;
  await exportHistory();
  if (asked[0] !== $("history-export-dialog")) say("Export did not ask");
  const call = calls.find(call => call.startsWith("ExportHistory "));
  if (!call) say("no ExportHistory: " + calls);
  else {
    const [format, words, rows] = JSON.parse(call.slice("ExportHistory ".length));
    if (format !== "xlsx") say("format: " + format);
    if (words.Sheet !== t("history") || words.File !== t("historyFileName") || words.Header.length !== 11 || words.Header[3] !== t("game")) say("the texts: " + JSON.stringify(words));
    if (rows.length !== 2) say("rows: " + JSON.stringify(rows));
    else {
      if (rows[0][3] !== "Copper Vale" || rows[0][5] !== t("state_cancelled") || rows[1][3] !== "Pokémon Garden" || rows[1][4] !== "CUSA02222" || rows[1][6] !== "a file differs") say("the rows: " + JSON.stringify(rows));
      if (rows[0][1] !== t("convert") || rows[1][1] !== t("verify") || rows[1][7] !== garden.source || rows[1][9] !== "" || typeof rows[0][0] !== "string" || !rows[0][0]) say("the columns: " + JSON.stringify(rows));
    }
  }
  if (!toasts.some(text => text.includes("C:/Docs/History.xlsx"))) say("where it went is not said: " + toasts);
  // numbers as numbers, and CSV
  $("history-filter").value = "";
  historyFilterChosen();
  answer = "csv";
  calls.length = 0;
  await exportHistory();
  const [format, , rows] = JSON.parse(calls.find(call => call.startsWith("ExportHistory ")).slice("ExportHistory ".length));
  if (format !== "csv" || rows.length !== 4 || rows[2][9] !== 1000 || rows[2][10] !== 600) say("csv: " + format + " " + JSON.stringify(rows[2]));
  // the dialog left: nothing
  answer = "cancel";
  calls.length = 0;
  await exportHistory();
  if (calls.length) say("an export cancelled calls " + calls);
`)
}

// TestPageHistoryClearAsks: Clear history asks first; kept, nothing goes; confirmed, the window clears it and the
// section is empty.
func TestPageHistoryClearAsks(t *testing.T) {
	runPage(t, historyFixture+`
  let answer = "keep";
  const asked = [];
  ask = dialog => { asked.push(dialog); return Promise.resolve(answer); };
  calls.length = 0;
  await clearHistory();
  if (asked[0] !== $("history-clear-dialog") || calls.length || state.history.length !== 3) say("kept: " + calls);
  answer = "clear";
  await clearHistory();
  if (calls.join() !== "ClearHistory" || state.history.length) say("cleared: " + calls + " " + state.history.length);
  if ($("history-empty").hidden || $("history-empty").textContent !== t("historyEmpty")) say("the section after Clear");
`)
}

// TestPageHistoryKeepSetting: Settings › Keep in history offers 100, 500, 1000 and All, saves the choice (0 for All,
// which is sent as any other), and the window leaves out what is past it at once.
func TestPageHistoryKeepSetting(t *testing.T) {
	runPage(t, historyFixture+`
  if (defaults.HistoryKeep !== 500) say("the default: " + defaults.HistoryKeep);
  state.settings = Object.assign({}, defaults, { HistoryKeep: 1000 });
  paintSettings();
  if ($("pref-history-keep").value !== "1000") say("the choice shown: " + $("pref-history-keep").value);
  window.answers = { KeepHistory: [cancelled] };
  $("pref-history-keep").value = "100";
  calls.length = 0;
  await historyKeepChosen();
  const saved = calls.find(call => call.startsWith("SetSettings "));
  if (!saved || JSON.parse(saved.slice("SetSettings ".length))[0].HistoryKeep !== 100) say("saved: " + saved);
  if (!calls.includes("KeepHistory [100]") || state.history.length !== 1) say("kept: " + calls + " " + state.history.length);
  if (!same(shownWorks(), [cancelled])) say("not painted again");
  $("pref-history-keep").value = "0";
  calls.length = 0;
  await historyKeepChosen();
  const all = calls.find(call => call.startsWith("SetSettings "));
  if (!all || JSON.parse(all.slice("SetSettings ".length))[0].HistoryKeep !== 0 || !calls.includes("KeepHistory [0]")) say("All: " + calls);
`)
}

// TestPageHistoryEmpty: with nothing kept the section says works will show once a queue ends, without its buttons; with
// no folder for the settings, that it cannot keep any; the text file that is not there yet is said in the toast. The
// side item is above Settings.
func TestPageHistoryEmpty(t *testing.T) {
	page := readPage(t, "index.html")
	history, settings := strings.Index(page, `data-section="history"`), strings.Index(page, `data-section="settings"`)
	if history < 0 || history > settings {
		t.Errorf("the History side item is not above Settings: %d, %d", history, settings)
	}
	runPage(t, historyFixture+`
  for (const key of ["history", "historyEmpty", "historyNoFolder", "historyToday", "historyYesterday", "historyWatched", "historyProblems", "historyKeep", "historyFileEmpty"])
    if (typeof t(key) !== "string" || !t(key)) say("no text " + key);
  paintHistory();
  if (!$("history-empty").hidden || $("history-tools").hidden) say("with works: the empty line, or no buttons");
  state.history = [];
  paintHistory();
  if ($("history-empty").hidden || $("history-empty").textContent !== t("historyEmpty") || !$("history-tools").hidden || cards().length) say("empty: " + $("history-empty").textContent);
  state.historyFile = "";
  paintHistory();
  if ($("history-empty").textContent !== t("historyNoFolder")) say("no folder: " + $("history-empty").textContent);
  go.call = name => (name === "OpenHistoryFile" ? Promise.reject(new Error("the history is empty")) : Promise.resolve(null));
  await openHistoryFile();
  if (toasts.join() !== t("historyFileEmpty")) say("the text file not there: " + toasts);
`)
}
