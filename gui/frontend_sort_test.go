// SPDX-License-Identifier: GPL-3.0-or-later

package main

import "testing"

// sortFixture is the list of Verify with the headers of Game, Size and State as the page has them (a th with
// data-sort and a button in it). rowOf makes a row as the page makes it, read (a game, its name and size) or not
// (no game), with a state; click is a click on a header's button; order says the paths of the list in its order, and
// placed the order the rows were last put in the table (puts counts the times they were put in). The timers are kept
// in timers (runTimers runs the ones still due).
const sortFixture = `
  const timers = new Map();
  let timerId = 0;
  setTimeout = (fn, ms) => { timers.set(++timerId, { fn, ms }); return timerId; };
  clearTimeout = id => { timers.delete(id); };
  const runTimers = () => { const due = [...timers.values()]; timers.clear(); for (const timer of due) timer.fn(); };
  const heads = ["name", "size", "state"].map(key => {
    const th = document.createElement("th"), button = document.createElement("button");
    th.dataset.sort = key;
    th.classList = (() => { const on = new Set(); return { toggle(name, yes) { if (yes) on.add(name); else on.delete(name); }, add(name) { on.add(name); }, remove(name) { on.delete(name); }, contains: name => on.has(name) }; })();
    th.querySelector = () => button;
    th.button = button;
    return th;
  });
  const query = document.querySelectorAll;
  document.querySelectorAll = selector => (selector === "#files th[data-sort]" ? heads : query(selector));
  const head = key => heads.find(th => th.dataset.sort === key);
  let placed = [], puts = 0;
  $("rows").replaceChildren = function (...nodes) { placed = nodes; this.children = nodes; puts++; };
  const rowOf = (path, name, size, rowState) => {
    const r = newRow(path, "verify");
    if (name !== null) r.game = { Path: path, Name: name, TitleID: "PPSA01111", Kind: "p5z", Packed: true, OriginalSize: size };
    r.state = rowState || "";
    return r;
  };
  state.section = "verify";
  render = () => paintList();
  const view = () => state.view.verify;
  const paths = list => list.map(r => r.path).join();
  const order = () => paths(state.lists.verify);
  const shownOrder = () => paths(placed.map(tr => state.lists.verify.find(r => r.tr === tr)).filter(Boolean));
  const click = key => sortBy(key);
`

// TestPageSortByName: by the game's name (the file's until it is read), with the numbers in order and the case
// ignored; the second click turns it round.
func TestPageSortByName(t *testing.T) {
	runPage(t, sortFixture+`
  if (typeof sortBy !== "function" || typeof sortList !== "function") say("no sortBy or sortList");
  const ten = rowOf("D:/G/ten.p5z", "Game 10", 10);
  const two = rowOf("D:/G/two.p5z", "game 2", 10);
  const alpha = rowOf("D:/G/alpha.p5z", "Alpha", 10);
  const unread = rowOf("D:/G/Beta.p5z", null);
  state.lists.verify = [ten, two, alpha, unread];
  if (!(ten.seq < two.seq && two.seq < alpha.seq && alpha.seq < unread.seq)) say("seq is not the order added: " + [ten.seq, two.seq, alpha.seq, unread.seq]);
  if (view().sortKey !== "" || view().sortDir !== 1) say("the sort at the start: " + JSON.stringify(view()));
  paintList();
  click("name");
  if (view().sortKey !== "name" || view().sortDir !== 1) say("the view after a click: " + JSON.stringify(view()));
  if (order() !== paths([alpha, unread, two, ten])) say("by name: " + order());
  if (shownOrder() !== order()) say("the table is not in the list's order: " + shownOrder());
  click("name");
  if (view().sortDir !== -1) say("the second click: " + JSON.stringify(view()));
  if (order() !== paths([ten, two, unread, alpha])) say("by name, descending: " + order());
  // a click on another header sorts by it, ascending
  click("size");
  if (view().sortKey !== "size" || view().sortDir !== 1) say("another header: " + JSON.stringify(view()));
`)
}

// TestPageSortBySize: by the size shown; the rows not read yet go last both ways, in the order added.
func TestPageSortBySize(t *testing.T) {
	runPage(t, sortFixture+`
  const big = rowOf("D:/G/big.p5z", "Big", 30);
  const first = rowOf("D:/G/first.p5z", null);
  const small = rowOf("D:/G/small.p5z", "Small", 10);
  const second = rowOf("D:/G/second.p5z", null);
  const middle = rowOf("D:/G/middle.p5z", "Middle", 20);
  const same = rowOf("D:/G/same.p5z", "Same", 20);
  state.lists.verify = [big, first, small, second, middle, same];
  paintList();
  click("size");
  if (order() !== paths([small, middle, same, big, first, second])) say("by size: " + order());
  click("size");
  if (order() !== paths([big, middle, same, small, first, second])) say("by size, descending: " + order());
`)
}

// TestPageSortByState: problems first: Error (and a game that could not be read), Cancelled, Skipped, Not finished, OK;
// ties in the order added.
func TestPageSortByState(t *testing.T) {
	runPage(t, sortFixture+`
  const ok = rowOf("D:/G/ok.p5z", "A", 1, "ok");
  const none = rowOf("D:/G/none.p5z", "B", 1, "");
  const error = rowOf("D:/G/error.p5z", "C", 1, "error");
  const skipped = rowOf("D:/G/skipped.p5z", "D", 1, "skipped");
  const cancelled = rowOf("D:/G/cancelled.p5z", "E", 1, "cancelled");
  const waiting = rowOf("D:/G/waiting.p5z", "F", 1, "waiting");
  const ok2 = rowOf("D:/G/ok2.p5z", "G", 1, "ok");
  // a game that could not be read is a problem too: it goes with Error
  const unreadable = rowOf("D:/G/unreadable.p5z", null);
  unreadable.error = "not a game";
  state.lists.verify = [ok, none, unreadable, error, skipped, cancelled, waiting, ok2];
  paintList();
  click("state");
  if (order() !== paths([error, unreadable, cancelled, skipped, none, waiting, ok, ok2])) say("by state: " + order());
  click("state");
  if (order() !== paths([ok, ok2, none, waiting, skipped, cancelled, error, unreadable])) say("by state, descending: " + order());
`)
}

// TestPageSortThirdClick: the third click goes back to the order the rows were added, after some went and others came.
func TestPageSortThirdClick(t *testing.T) {
	runPage(t, sortFixture+`

  toast = () => {};
  const c = rowOf("D:/G/c.p5z", "C", 1);
  const a = rowOf("D:/G/a.p5z", "A", 1);
  const b = rowOf("D:/G/b.p5z", "B", 1);
  state.lists.verify = [c, a, b];
  paintList();
  click("name");
  dropRow(a);
  window.answers = { Describe: { Path: "D:/G/d.p5z", Name: "Aaa", TitleID: "PPSA02222", Kind: "p5z", Packed: true, OriginalSize: 1 }, RepairInfo: null };
  addPaths("verify", ["D:/G/d.p5z"]);
  for (let n = 0; n < 40; n++) await Promise.resolve();
  runTimers();
  const d = state.lists.verify.find(r => r.path === "D:/G/d.p5z");
  if (!d || !d.game) say("the row added was not read");
  if (order() !== paths([d, b, c])) say("sorted by name: " + order());
  click("name");
  click("name");
  if (view().sortKey !== "" || view().sortDir !== 1) say("the third click: " + JSON.stringify(view()));
  if (order() !== paths([c, b, d])) say("the order added: " + order());
  if (shownOrder() !== order()) say("the table after the third click: " + shownOrder());
`)
}

// TestPageSortAriaSort: the header sorted says so (aria-sort) and has its arrow; the others say none.
func TestPageSortAriaSort(t *testing.T) {
	runPage(t, sortFixture+`
  state.lists.verify = [rowOf("D:/G/a.p5z", "A", 1), rowOf("D:/G/b.p5z", "B", 2)];
  paintList();
  const said = () => heads.map(th => th.dataset.sort + "=" + th.getAttribute("aria-sort") + (th.classList.contains("sort-asc") ? "^" : "") + (th.classList.contains("sort-desc") ? "v" : "")).join();
  if (said() !== "name=none,size=none,state=none") say("at the start: " + said());
  click("size");
  if (said() !== "name=none,size=ascending^,state=none") say("ascending: " + said());
  click("size");
  if (said() !== "name=none,size=descendingv,state=none") say("descending: " + said());
  click("size");
  if (said() !== "name=none,size=none,state=none") say("the third click: " + said());
  click("state");
  if (said() !== "name=none,size=none,state=ascending^") say("another header: " + said());
  if (heads.some(th => th.button.disabled || th.button.title)) say("a header is disabled with no queue running");
  if (typeof t("sortBusy") !== "string" || t("sortBusy") !== "The order is kept while the queue runs") say("sortBusy: " + t("sortBusy"));
`)
}

// TestPageSortStartOrder: the work follows the order seen: sorted by size, Start gets the smallest first.
func TestPageSortStartOrder(t *testing.T) {
	runPage(t, sortFixture+`

  const big = rowOf("D:/G/big.p5z", "Big", 30);
  const small = rowOf("D:/G/small.p5z", "Small", 10);
  const middle = rowOf("D:/G/middle.p5z", "Middle", 20);
  state.lists.verify = [big, small, middle];
  paintList();
  click("size");
  window.answers = { Plan: state.lists.verify.map(r => ({ Item: itemOf(r), Block: "", Warnings: [], Replace: [], Out: "" })), Space: [] };
  calls.length = 0;
  await startQueue();
  const start = calls.find(call => call.startsWith("Start "));
  const sent = start ? JSON.parse(start.slice("Start ".length))[1].map(item => item.Path).join() : "";
  if (sent !== paths([small, middle, big])) say("Start: " + calls.map(call => call.split(" ")[0]) + " " + sent);
`)
}

// TestPageSortKeptWhileRunning: while the section's queue runs its headers are disabled and say why, a click sorts
// nothing and a state the queue tells moves no row; once it ends, the sort chosen applies. A queue of another section
// does not hold this one.
func TestPageSortKeptWhileRunning(t *testing.T) {
	runPage(t, sortFixture+`

  toast = () => {};
  const a = rowOf("D:/G/a.p5z", "A", 30);
  const b = rowOf("D:/G/b.p5z", "B", 10);
  const c = rowOf("D:/G/c.p5z", "C", 20);
  state.lists.verify = [a, b, c];
  paintList();
  click("state");
  state.busy = true;
  state.job = { section: "verify", mode: "verify", rows: [a, b, c], running: true, early: {} };
  for (const r of [a, b, c]) r.state = "waiting";
  paintList();
  if (heads.some(th => !th.button.disabled || th.button.title !== t("sortBusy"))) say("the headers while the queue runs: " + heads.map(th => th.button.disabled + " " + th.button.title));
  click("size");
  if (view().sortKey !== "state" || order() !== paths([a, b, c])) say("a click while it runs: " + JSON.stringify(view()) + " " + order());
  onItem({ i: 0, state: "ok" });
  onItem({ i: 1, state: "error" });
  paintList();
  if (order() !== paths([a, b, c])) say("a state told moved the rows: " + order());
  onItem({ i: 2, state: "ok" });
  onDone({ Done: 2, Failed: 1, Cancelled: 0, Skipped: 0, Saved: 0, Duration: 0 });
  if (order() !== paths([b, a, c])) say("once it ended: " + order());
  if (heads.some(th => th.button.disabled || th.button.title)) say("the headers once it ended: " + heads.map(th => th.button.disabled + " " + th.button.title));
  // a queue of Convert running leaves Verify's order free
  state.busy = true;
  state.job = { section: "convert", mode: "p5z", rows: [], running: true, early: {} };
  paintList();
  if (heads.some(th => th.button.disabled)) say("the headers of Verify with Convert's queue running");
  click("size");
  if (view().sortKey !== "size" || order() !== paths([b, c, a])) say("a click with Convert's queue running: " + order());
`)
}

// TestPageSortNewRows: with a sort chosen, a row added takes its place, and moves to it again once read (its name
// arrives then): once the reads stop for 400 ms, not at each, and the rows are put in the table again only when their
// order changed (each time plays their entrance again and closes a To being chosen).
func TestPageSortNewRows(t *testing.T) {
	runPage(t, sortFixture+`

  toast = () => {};
  const b = rowOf("D:/G/b.p5z", "Bravo", 1);
  const m = rowOf("D:/G/m.p5z", "Mike", 1);
  state.lists.verify = [m, b];
  paintList();
  click("name");
  if (order() !== paths([b, m])) say("by name: " + order());
  const answers = {};
  go.call = (name, path) => (name === "Describe" ? new Promise(resolve => { answers[path] = resolve; }) : Promise.resolve(null));
  addPaths("verify", ["D:/New/Alpha.p5z", "D:/New/Kilo.p5z"]);
  const fresh = state.lists.verify.find(r => r.path === "D:/New/Alpha.p5z"), kilo = state.lists.verify.find(r => r.path === "D:/New/Kilo.p5z");
  if (order() !== paths([fresh, b, kilo, m])) say("the rows added by their file names: " + order());
  if (shownOrder() !== order()) say("the table with the rows added: " + shownOrder());
  const read = async (row, name) => {
    answers[row.path]({ Path: row.path, Name: name, TitleID: "PPSA03333", Kind: "p5z", Packed: true, OriginalSize: 1 });
    for (let n = 0; n < 40; n++) await Promise.resolve();
  };
  await read(fresh, "Zulu");
  await read(kilo, "Kilo");
  if (!fresh.game || !kilo.game) say("the rows were not read");
  if (order() !== paths([fresh, b, kilo, m])) say("the rows moved before the reads stopped: " + order());
  const due = [...timers.values()].map(timer => timer.ms);
  if (JSON.stringify(due) !== "[400]") say("the timers of the sort: " + JSON.stringify(due));
  runTimers();
  if (order() !== paths([b, kilo, m, fresh])) say("the rows read by their names: " + order());
  if (shownOrder() !== order()) say("the table with the rows read: " + shownOrder());
  // a read that changes no place puts nothing in the table again
  const before = puts;
  fresh.game = null;
  describe(fresh);
  for (let n = 0; n < 40; n++) await Promise.resolve();
  await read(fresh, "Zulu");
  runTimers();
  if (puts !== before) say("a read that moved nothing put the rows in again: " + (puts - before));
  // with no sort chosen, the rows stay as added
  click("name");
  click("name");
  addPaths("verify", ["D:/New/Aaa.p5z"]);
  if (state.lists.verify[state.lists.verify.length - 1].path !== "D:/New/Aaa.p5z") say("with no sort, a row added did not go last: " + order());
`)
}

// TestPageSortKeptWhilePlanned: from Start to the queue running (Plan and the questions asked), the order is the one
// the queue was given: the headers are disabled and a click sorts nothing, so the work and the table keep one order.
func TestPageSortKeptWhilePlanned(t *testing.T) {
	runPage(t, sortFixture+`
  toast = () => {};
  const big = rowOf("D:/G/big.p5z", "Alpha", 30);
  const small = rowOf("D:/G/small.p5z", "Charlie", 10);
  const middle = rowOf("D:/G/middle.p5z", "Bravo", 20);
  state.lists.verify = [big, small, middle];
  paintList();
  click("name");
  window.answers = { Plan: state.lists.verify.map(r => ({ Item: itemOf(r), Block: "", Warnings: [], Replace: [], Out: "" })), Space: [] };
  const call = go.call;
  let release = null;
  go.call = (name, ...args) => (name === "Plan" ? new Promise(resolve => { release = () => resolve(call.apply(go, [name, ...args])); }) : call.apply(go, [name, ...args]));
  calls.length = 0;
  const started = startQueue();
  for (let n = 0; n < 20 && !release; n++) await Promise.resolve();
  if (!release) say("Plan was not asked");
  if (heads.some(th => !th.button.disabled || th.button.title !== t("sortBusy"))) say("the headers while planned: " + heads.map(th => th.button.disabled + " " + th.button.title));
  click("size");
  if (view().sortKey !== "name" || order() !== paths([big, middle, small])) say("a click while planned: " + JSON.stringify(view()) + " " + order());
  if (release) release();
  await started;
  const start = calls.find(call => call.startsWith("Start "));
  const sent = start ? JSON.parse(start.slice("Start ".length))[1].map(item => item.Path).join() : "";
  if (sent !== paths([big, middle, small]) || shownOrder() !== sent) say("Start and the table: " + sent + " / " + shownOrder());
`)
}

// TestPageSortJoinOrder: games added to Convert while its queue runs join it in the order the list shows, however
// their reads end: a read that ends first does not run first, and what joins in a later go is put after what is already
// in the queue in the list too, so the table and the work keep one order.
func TestPageSortJoinOrder(t *testing.T) {
	runPage(t, sortFixture+`
  toast = () => {};
  state.section = "convert";
  const convertView = state.view.convert;
  const convertOrder = () => paths(state.lists.convert);
  const convertShown = () => paths(placed.map(tr => state.lists.convert.find(r => r.tr === tr)).filter(Boolean));
  const gameOf = (path, name) => ({ Path: path, Name: name, TitleID: "PPSA01111", Kind: "p5z", Packed: true, OriginalSize: 10, Destinations: ["exfat", "folder", "original"] });
  const rowIn = (path, name) => Object.assign(newRow(path, "convert"), { game: gameOf(path, name), to: "exfat" });
  const delta = rowIn("D:/G/delta.p5z", "Delta"), bravo = rowIn("D:/G/bravo.p5z", "Bravo");
  state.lists.convert = [delta, bravo];
  state.settings = Object.assign({}, state.settings, { LastDest: "D:/out" });
  paintList();
  click("name");
  if (convertView.sortKey !== "name" || convertOrder() !== paths([bravo, delta])) say("Convert by name: " + convertOrder());
  const reads = {}, appended = [];
  window.go = { main: { App: {
    Plan: async (section, items) => items.map(item => ({ Item: { Name: item.Path, Kind: "p5z", OriginalSize: 10 }, Mode: "exfat", Block: "", Warnings: [], Replace: [], Out: "D:/out/x" })),
    Space: async () => [],
    Start: async () => {},
    Describe: path => new Promise(resolve => { reads[path] = () => resolve(gameOf(path, baseName(path))); }),
    Append: async (section, items) => { appended.push(items.map(item => item.Path)); return state.job.rows.length; },
  } } };
  const settle = async () => { for (let n = 0; n < 200; n++) await null; };
  await startQueue();
  if (!running() || paths(state.job.rows) !== paths([bravo, delta])) say("the queue did not start in the order shown: " + (state.job && paths(state.job.rows)));
  addPaths("convert", ["D:/New/Alpha.p5z", "D:/New/Charlie.p5z", "D:/New/Echo.p5z"]);
  const [alpha, charlie, echo] = ["Alpha", "Charlie", "Echo"].map(name => state.lists.convert.find(r => r.path === "D:/New/" + name + ".p5z"));
  if (convertOrder() !== paths([bravo, delta, alpha, charlie, echo])) say("the rows added while it runs: " + convertOrder());
  // Echo is read first and joins alone; then Charlie and Alpha, read in that order, join together
  reads[echo.path]();
  await settle();
  runTimers();
  await settle();
  reads[charlie.path]();
  await settle();
  reads[alpha.path]();
  await settle();
  runTimers();
  await settle();
  if (JSON.stringify(appended) !== JSON.stringify([[echo.path], [alpha.path, charlie.path]])) say("what joined: " + JSON.stringify(appended));
  if (paths(state.job.rows) !== paths([bravo, delta, echo, alpha, charlie])) say("the queue: " + paths(state.job.rows));
  if (convertOrder() !== paths(state.job.rows)) say("the list and the queue: " + convertOrder() + " / " + paths(state.job.rows));
  if (convertShown() !== convertOrder()) say("the table and the list: " + convertShown() + " / " + convertOrder());
`)
}
