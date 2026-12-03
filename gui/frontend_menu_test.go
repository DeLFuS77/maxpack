// SPDX-License-Identifier: GPL-3.0-or-later

package main

import "testing"

// menuFixture is a list of Verify with three games, made as the page makes its rows, each keeping the parts of its
// row (parts) so what is painted there can be read. keyOf makes a key pressed (handed to onKey, as the document
// does), openOn opens the menu of a row with a right-click at a place, menuKeys says the items of the open menu
// (groups apart with "|", a disabled one with "(off)"), pick runs the item of a key as a click on it does, and
// settle lets the calls to the window answer. The page is painted as its list (render needs the whole document).
const menuFixture = `
  render = () => paintList();
  const parts = new Map();
  const rowOf = (path, game, rowState) => {
    const r = newRow(path, "verify");
    const own = {};
    parts.set(r, own);
    r.tr.querySelector = selector => own[selector] || (own[selector] = document.createElement("x"));
    r.game = game === null ? null : Object.assign({ Path: path, Name: "", TitleID: "", Kind: "p5z", Packed: true, OriginalSize: 10 }, game);
    r.state = rowState || "";
    return r;
  };
  const racing = rowOf("D:/Games/Racing/Velocity Rush.p5z", { Name: "Velocity Rush", TitleID: "PPSA01111" });
  const garden = rowOf("D:/Games/Puzzle/Quiet Garden.p5z", { Name: "Quiet Garden", TitleID: "", ContentID: "" });
  const copper = rowOf("E:/Backups/Copper Vale.p5z", { Name: "Copper Vale", TitleID: "CUSA03333" });
  state.lists.verify = [racing, garden, copper];
  state.section = "verify";
  paintList();
  const keyOf = (key, more) => Object.assign({ key, code: "", ctrlKey: false, metaKey: false, shiftKey: false, altKey: false, target: {},
    preventDefault() { this.prevented = true; }, stopPropagation() {} }, more || {});
  const openOn = (r, x, y) => {
    const event = { clientX: x === undefined ? 120 : x, clientY: y === undefined ? 80 : y, button: 2, target: r.tr, preventDefault() { this.prevented = true; } };
    rowContextMenu(r, event);
    return event;
  };
  const menuKeys = () => rowMenu.items.map((item, n) => (n && item.group !== rowMenu.items[n - 1].group ? "|" : "") + item.key + (item.disabled ? "(off)" : "")).join(" ").replace(/ \|/g, " | ");
  const settle = async () => { for (let k = 0; k < 20; k++) await Promise.resolve(); };
  const pick = async key => {
    const n = rowMenu.items.findIndex(item => item.key === key);
    if (n < 0) { say("no item " + key + " in: " + menuKeys()); return; }
    runMenuItem(n);
    await settle();
  };
  const runQueue = rows => {
    state.busy = true;
    state.job = { section: "verify", mode: "verify", rows, running: true, early: {} };
  };
`

// TestPageMenuOpens: a right-click on a row opens its menu at the pointer, kept inside the window; the Menu key and
// Shift+F10 open it on the row with the focus (on it or inside it), but not while typing or with a dialog open, and
// never on a row of the Console section.
func TestPageMenuOpens(t *testing.T) {
	runPage(t, menuFixture+`
  if (typeof rowContextMenu !== "function" || typeof openRowMenu !== "function" || typeof closeRowMenu !== "function") { say("no menu"); return problems.join("\n"); }
  const menu = $("row-menu");
  const event = openOn(racing, 140, 90);
  if (!event.prevented) say("the right-click left the browser's own menu");
  if (rowMenu.row !== racing || menu.hidden) say("the right-click did not open the menu");
  if (menu.style.left !== "140px" || menu.style.top !== "90px") say("the menu is not at the pointer: " + menu.style.left + " " + menu.style.top);
  if (rowMenu.at !== 0) say("the focus is not on the first item: " + rowMenu.at);
  if (menu.getAttribute("aria-label") !== "Velocity Rush") say("the menu does not say its game: " + menu.getAttribute("aria-label"));
  // one at a time: another row's menu takes its place
  openOn(copper);
  if (rowMenu.row !== copper) say("a second menu did not take the place of the first");
  closeRowMenu();
  if (rowMenu.row || !menu.hidden) say("the menu did not close");
  // kept inside the window
  window.innerWidth = 300; window.innerHeight = 200; menu.offsetWidth = 200; menu.offsetHeight = 150;
  openOn(racing, 250, 150);
  const left = parseInt(menu.style.left), top = parseInt(menu.style.top);
  if (left + 200 > 300 || top + 150 > 200 || left < 0 || top < 0) say("the menu goes out of the window: " + left + " " + top);
  closeRowMenu();
  // the Menu key and Shift+F10, with the focus on the row or inside it
  const inner = { tagName: "BUTTON" };
  garden.tr.contains = element => element === inner;
  let key = keyOf("ContextMenu", { target: racing.tr });
  onKey(key);
  if (rowMenu.row !== racing || !key.prevented) say("the Menu key on the row did not open its menu");
  closeRowMenu();
  key = keyOf("F10", { shiftKey: true, target: inner });
  onKey(key);
  if (rowMenu.row !== garden) say("Shift+F10 inside the row did not open its menu");
  closeRowMenu();
  if (shortcutOf(keyOf("F10")) !== "" || shortcutOf(keyOf("ContextMenu")) !== "menu" || shortcutOf(keyOf("F10", { shiftKey: true })) !== "menu" || shortcutOf(keyOf("F10", { shiftKey: true, ctrlKey: true })) !== "")
    say("the menu keys: " + [shortcutOf(keyOf("F10")), shortcutOf(keyOf("ContextMenu")), shortcutOf(keyOf("F10", { shiftKey: true }))]);
  // a key with the focus elsewhere, while typing, or with a dialog open opens nothing
  onKey(keyOf("ContextMenu", { target: {} }));
  if (rowMenu.row) { say("the Menu key outside the rows opened a menu"); closeRowMenu(); }
  const typing = { tagName: "SELECT" };
  racing.tr.contains = element => element === typing;
  onKey(keyOf("ContextMenu", { target: typing }));
  if (rowMenu.row) { say("the Menu key while typing opened the menu"); closeRowMenu(); }
  const query = document.querySelector;
  document.querySelector = selector => (selector === "dialog[open]" ? {} : null);
  onKey(keyOf("ContextMenu", { target: racing.tr }));
  document.querySelector = query;
  if (rowMenu.row) { say("the Menu key with a dialog open opened the menu"); closeRowMenu(); }
  // a contextmenu the Menu key brings after its own keydown does not open it again
  onKey(keyOf("ContextMenu", { target: racing.tr }));
  closeRowMenu();
  rowContextMenu(racing, { clientX: 0, clientY: 0, target: racing.tr, preventDefault() {} });
  if (rowMenu.row) { say("the contextmenu of the Menu key opened the menu again"); closeRowMenu(); }
  // a right-click on another row right after it is a right-click
  openOn(copper);
  if (rowMenu.row !== copper) say("a right-click on another row just after the Menu key was swallowed");
  closeRowMenu();
  // a Menu key that opened nothing (typing) swallows no right-click
  keyMenu.row = null;
  onKey(keyOf("ContextMenu", { target: typing }));
  openOn(racing);
  if (rowMenu.row !== racing) say("a right-click just after a Menu key that opened nothing was swallowed");
  closeRowMenu();
  // the Console section's rows have no menu
  const sent = newRow("D:/Library/Copper Vale.p5z", "console");
  state.lists.console = [sent];
  rowContextMenu(sent, { clientX: 10, clientY: 10, target: sent.tr, preventDefault() {} });
  if (rowMenu.row) say("a row of the Console section opened the menu");
`)
}

// TestPageMenuItems: the items each row's menu has, in their groups, by its state: the title ID only with one, Skip
// only for the game at work, Take out only for one waiting in the queue running, Verify only this only in Verify with
// nothing running and a game that can be verified, and Remove disabled exactly when the ✕ is.
func TestPageMenuItems(t *testing.T) {
	runPage(t, menuFixture+`
  const all = "menuShow | menuCopyId menuCopyName menuCopyPath | menuVerifyOnly | menuRemove";
  openOn(racing);
  if (menuKeys() !== all) say("a game with nothing running: " + menuKeys());
  openOn(garden);
  if (menuKeys() !== "menuShow | menuCopyName menuCopyPath | menuVerifyOnly | menuRemove") say("a game with no title ID: " + menuKeys());
  // a title ID from the content ID
  garden.game.ContentID = "EP0000-PPSA02222_00-QUIETGARDEN00000";
  openOn(garden);
  if (menuKeys() !== all) say("a game with a content ID: " + menuKeys());
  // a game Verify cannot verify, and one not read
  copper.game = { Name: "Copper Vale", TitleID: "CUSA03333", Kind: "folder", Packed: false };
  openOn(copper);
  if (menuKeys() !== "menuShow | menuCopyId menuCopyName menuCopyPath | menuRemove") say("a game not verifiable: " + menuKeys());
  const unread = rowOf("F:/Other/Silent Harbor.p5z", null);
  state.lists.verify.push(unread);
  openOn(unread);
  if (menuKeys() !== "menuShow | menuCopyName menuCopyPath | menuRemove") say("a game not read: " + menuKeys());
  closeRowMenu();
  // a queue running: the game at work, one waiting and one not in the queue
  racing.state = "verifying"; garden.state = "waiting";
  runQueue([racing, garden]);
  openOn(racing);
  if (menuKeys() !== "menuShow | menuCopyId menuCopyName menuCopyPath | menuSkip | menuRemove(off)") say("the game at work: " + menuKeys());
  paintState(racing);
  if (!parts.get(racing)[".remove button"].disabled) say("the ✕ of the game at work is not disabled");
  openOn(garden);
  if (menuKeys() !== "menuShow | menuCopyId menuCopyName menuCopyPath | menuUnqueue | menuRemove") say("a game waiting: " + menuKeys());
  paintState(garden);
  if (parts.get(garden)[".remove button"].disabled) say("the ✕ of a game waiting is disabled");
  openOn(copper);
  if (menuKeys() !== "menuShow | menuCopyId menuCopyName menuCopyPath | menuRemove") say("a game not in the queue: " + menuKeys());
  // a game of the queue that ended
  garden.state = "ok";
  openOn(garden);
  if (menuKeys() !== "menuShow | menuCopyId menuCopyName menuCopyPath | menuRemove(off)") say("a game of the queue that ended: " + menuKeys());
  // Verify only this is not in Convert, which has its card's Verify
  state.busy = false; state.job = null;
  const other = newRow("D:/Games/Racing/Velocity Rush", "convert");
  other.game = { Name: "Velocity Rush", TitleID: "PPSA01111", Kind: "folder", Packed: true };
  state.lists.convert = [other];
  state.section = "convert";
  openOn(other);
  if (menuKeys() !== "menuShow | menuCopyId menuCopyName menuCopyPath | menuRemove") say("a game of Convert: " + menuKeys());
  // the texts
  for (const key of ["menuShow", "menuCopyId", "menuCopyName", "menuCopyPath", "menuSkip", "menuUnqueue", "menuVerifyOnly", "menuRemove", "fileGone", "detail_skipped_now"])
    if (typeof t(key) !== "string" || !t(key)) say("no text " + key);
  if (t("copied")("PPSA01111") !== "Copied: PPSA01111" || t("skipping")("Velocity Rush") !== "Skipping Velocity Rush…") say("the toasts: " + t("copied")("PPSA01111") + " " + t("skipping")("Velocity Rush"));
`)
}

// TestPageMenuKeys: Up and Down move through the items that are not disabled, round from the last to the first;
// Home and End; Enter and Space run the item; Esc and Tab close the menu and give the focus back to what had it, and
// Esc never asks to cancel the queue running.
func TestPageMenuKeys(t *testing.T) {
	runPage(t, menuFixture+`
  const press = key => { const event = keyOf(key, { target: rowMenu.items[rowMenu.at] && rowMenu.items[rowMenu.at].el }); onKey(event); return event; };
  openOn(racing);
  const count = rowMenu.items.length;
  if (count !== 6) say("the items: " + menuKeys());
  const moves = [["ArrowDown", 1], ["ArrowDown", 2], ["ArrowUp", 1], ["ArrowUp", 0], ["ArrowUp", count - 1], ["ArrowDown", 0], ["End", count - 1], ["Home", 0]];
  for (const [key, want] of moves) {
    const event = press(key);
    if (rowMenu.at !== want || !event.prevented) say(key + " went to " + rowMenu.at + ", not " + want);
  }
  // Enter runs the item with the focus (Copy name), and closes the menu
  press("ArrowDown"); press("ArrowDown");
  calls.length = 0;
  press("Enter");
  await settle();
  if (calls.join() !== 'CopyText ["Velocity Rush"]' || rowMenu.row) say("Enter: " + calls + " " + !!rowMenu.row);
  openOn(racing);
  press("End");
  calls.length = 0;
  window.answers = {};
  press(" ");
  await settle();
  if (rowMenu.row || state.lists.verify.includes(racing)) say("Space did not run Remove from the list");
  state.lists.verify.unshift(racing);
  // a disabled item is passed over: the game at work cannot be removed
  racing.state = "verifying";
  runQueue([racing]);
  openOn(racing);
  press("End");
  if (rowMenu.items[rowMenu.at].key !== "menuSkip") say("End went to " + rowMenu.items[rowMenu.at].key);
  press("ArrowDown");
  if (rowMenu.at !== 0) say("Down passed the last item that can be used to " + rowMenu.at);
  // Esc closes and gives the focus back, and does not ask to cancel
  let focused = null;
  const back = { tagName: "BUTTON", focus() { focused = this; } };
  closeRowMenu();
  document.activeElement = back;
  openOn(racing);
  document.activeElement = rowMenu.items[0].el;
  calls.length = 0;
  const esc = press("Escape");
  if (rowMenu.row || !$("row-menu").hidden || !esc.prevented) say("Esc did not close the menu");
  if (focused !== back) say("Esc did not give the focus back");
  if ($("cancel-dialog").open || calls.includes("Cancel")) say("Esc in the menu asks to cancel the queue: " + calls);
  // Tab closes too, and goes on from what had the focus
  focused = null;
  document.activeElement = back;
  openOn(racing);
  const tab = press("Tab");
  if (rowMenu.row || focused !== back || tab.prevented) say("Tab: " + !!rowMenu.row + " " + (focused === back) + " " + tab.prevented);
  // a click on a disabled item does nothing
  openOn(racing);
  const off = rowMenu.items.findIndex(item => item.disabled);
  calls.length = 0;
  runMenuItem(off);
  await settle();
  if (!rowMenu.row || calls.length || !state.lists.verify.includes(racing)) say("a disabled item ran: " + calls);
`)
}

// TestPageMenuCopy: Copy title ID, name and path put that text on the clipboard through the window and say what was
// copied; a game not read copies its file's name; Show in folder shows the file made once there is one, else the row's
// own, and says when it is not there any more.
func TestPageMenuCopy(t *testing.T) {
	runPage(t, menuFixture+`
  const cases = [[racing, "menuCopyId", "PPSA01111"], [racing, "menuCopyName", "Velocity Rush"], [racing, "menuCopyPath", racing.path]];
  const unread = rowOf("F:/Other/Silent Harbor.p5z", null);
  state.lists.verify.push(unread);
  cases.push([unread, "menuCopyName", "Silent Harbor.p5z"]);
  for (const [r, key, text] of cases) {
    calls.length = 0;
    openOn(r);
    await pick(key);
    if (calls.join() !== "CopyText " + JSON.stringify([text])) say(key + ": " + calls);
    if ($("toast").textContent !== "Copied: " + text) say(key + " says: " + $("toast").textContent);
  }
  calls.length = 0;
  openOn(racing);
  await pick("menuShow");
  if (calls.join() !== "ShowFile " + JSON.stringify([racing.path])) say("Show in folder: " + calls);
  Object.assign(racing, { state: "ok", out: "F:/Made/Velocity Rush.exfat" });
  calls.length = 0;
  openOn(racing);
  await pick("menuShow");
  if (calls.join() !== 'ShowFile ["F:/Made/Velocity Rush.exfat"]') say("Show in folder of a game made: " + calls);
  // neither the file nor its folder is there any more
  const app = window.go;
  window.go = { main: { App: { ShowFile: async () => { throw "not_there"; } } } };
  openOn(copper);
  await pick("menuShow");
  window.go = app;
  if ($("toast").textContent !== t("fileGone") || t("fileGone") !== "The file is not there any more") say("a file gone says: " + $("toast").textContent);
`)
}

// TestPageMenuSkip: Skip this asks the window to skip the game at work by its section and its place in the queue, and
// says so at once; the row then ends Skipped with "Skipped by you", whatever else its detail says.
func TestPageMenuSkip(t *testing.T) {
	runPage(t, menuFixture+`
  copper.state = "ok"; racing.state = "verifying"; garden.state = "waiting";
  runQueue([copper, racing, garden]);
  window.answers = { Skip: true };
  openOn(racing);
  await pick("menuSkip");
  if (calls.join() !== 'Skip ["verify",1]') say("Skip: " + calls);
  if ($("toast").textContent !== "Skipping Velocity Rush…") say("the toast: " + $("toast").textContent);
  // a menu left open while its game ended: Skip this asks nothing and says nothing
  openOn(racing);
  racing.state = "ok";
  $("toast").textContent = "";
  calls.length = 0;
  await pick("menuSkip");
  if (calls.length || $("toast").textContent) say("Skip of a game that ended: " + calls + " " + $("toast").textContent);
  // the window says no (the game ended first): no toast
  racing.state = "verifying";
  window.answers = { Skip: false };
  openOn(racing);
  await pick("menuSkip");
  if (calls.join() !== 'Skip ["verify",1]' || $("toast").textContent) say("Skip refused: " + calls + " " + $("toast").textContent);
  onItem({ i: 1, state: "skipped", detail: "skipped_now" });
  const own = parts.get(racing);
  if (racing.state !== "skipped" || own[".badge"].textContent !== t("state_skipped")) say("the badge: " + own[".badge"].textContent);
  if (own[".note"].textContent !== "Skipped by you" || own[".note"].hidden) say("the note: " + own[".note"].textContent);
  onItem({ i: 1, state: "skipped", detail: "skipped_now; tmp_not_deleted: F:/tmp/x: busy" });
  if (!/^Skipped by you; /.test(own[".note"].textContent)) say("the note with more: " + own[".note"].textContent);
`)
}

// TestPageMenuUnqueue: Take it out of the queue asks the window to take the game waiting out of the queue; it stays in
// the list, no longer in the queue, and its ✕ takes it out of the list. A watched game is not brought back to the queue.
func TestPageMenuUnqueue(t *testing.T) {
	runPage(t, menuFixture+`
  racing.state = "verifying"; garden.state = "waiting";
  runQueue([racing, garden]);
  const job = state.job;
  window.answers = { Unqueue: true };
  garden.watched = true;
  openOn(garden);
  await pick("menuUnqueue");
  if (calls.join() !== 'Unqueue ["verify",1]') say("Unqueue: " + calls);
  if (!state.lists.verify.includes(garden)) say("the game went out of the list");
  if (job.rows.includes(garden) || !job.rows[1] || !job.rows[1].unqueued) say("the game is still in the queue");
  if (garden.state !== "" || removeLocked(garden)) say("the game after: " + garden.state + " " + removeLocked(garden));
  if (!garden.watchHeld) say("a watched game taken out is not held");
  // the window said no (it started meanwhile): nothing changes
  copper.state = "queued";
  job.rows.push(copper);
  window.answers = { Unqueue: false };
  calls.length = 0;
  openOn(copper);
  await pick("menuUnqueue");
  if (calls.join() !== 'Unqueue ["verify",2]' || job.rows[2] !== copper || copper.state !== "queued") say("an Unqueue refused: " + calls + " " + copper.state);
`)
}

// TestPageMenuVerifyOnly: Verify only this starts Verify with that row alone.
func TestPageMenuVerifyOnly(t *testing.T) {
	runPage(t, menuFixture+`
  const started = [];
  startQueue = (kind, only) => { started.push([kind || "", only]); };
  openOn(garden);
  await pick("menuVerifyOnly");
  if (started.length !== 1 || started[0][0] !== "" || started[0][1].length !== 1 || started[0][1][0] !== garden) say("Verify only this: " + JSON.stringify(started.map(([kind, only]) => [kind, (only || []).map(r => r.path)])));
`)
}

// TestPageMenuRemoveDisabled: Remove from the list is disabled exactly when the ✕ is, and does what the ✕ does.
func TestPageMenuRemoveDisabled(t *testing.T) {
	runPage(t, menuFixture+`
  racing.state = "packing"; garden.state = "waiting";
  runQueue([racing, garden]);
  for (const r of [racing, garden, copper]) {
    paintState(r);
    openOn(r);
    const item = rowMenu.items.find(item => item.key === "menuRemove");
    if (!item || item.disabled !== parts.get(r)[".remove button"].disabled) say("Remove of " + r.path + ": " + JSON.stringify(item && item.disabled));
  }
  // the one waiting: out of the queue, then out of the list, as the ✕ does
  window.answers = { Unqueue: true };
  calls.length = 0;
  openOn(garden);
  await pick("menuRemove");
  if (calls.join() !== 'Unqueue ["verify",1]' || state.lists.verify.includes(garden)) say("Remove of a game waiting: " + calls);
  openOn(copper);
  await pick("menuRemove");
  if (state.lists.verify.includes(copper)) say("Remove of a game not in the queue");
`)
}

// TestPageMenuClosesOnRepaint: the menu closes when its row is painted away: removed, its section left, or hidden by
// the find; a repaint that keeps the row keeps it open.
func TestPageMenuClosesOnRepaint(t *testing.T) {
	runPage(t, menuFixture+`
  openOn(garden);
  render();
  if (rowMenu.row !== garden) say("a repaint that keeps the row closed the menu");
  dropRow(garden);
  if (rowMenu.row || !$("row-menu").hidden) say("the row removed under the menu left it open");
  openOn(racing);
  setSection("details");
  if (rowMenu.row) say("the section changed under the menu left it open");
  setSection("verify");
  openOn(copper);
  $("list-find").value = "velocity";
  findTyped();
  if (rowMenu.row) say("the row hidden by the find left the menu open");
`)
}

// TestPageWatchSkippedNow: a watched game skipped with Skip this is done for the watched folder until its file
// changes, whatever else its detail says; one cancelled is not.
func TestPageWatchSkippedNow(t *testing.T) {
	runPage(t, `
  const row = { watched: true, path: "W:/In/Game", state: "skipped", detail: "skipped_now", game: null, out: "" };
  if (!watchFinal(row)) say("skipped_now is not final");
  row.detail = "skipped_now; tmp_not_deleted: W:/tmp/x: busy";
  if (!watchFinal(row)) say("skipped_now with more is not final");
  row.detail = "send_kept; skipped_now";
  if (!watchFinal(row)) say("skipped_now after another part is not final");
  row.detail = "not_skipped_now";
  if (watchFinal(row)) say("a code that only ends with skipped_now is final");
  row.detail = "skipped_now";
  watchEnded(row);
  if (calls.join() !== 'WatchEnded ["W:/In/Game",true,"","","",false]') say("the window is told: " + calls);
  if (watchFinal({ state: "cancelled", detail: "cancelled" })) say("a cancelled game is final");
`)
}

// TestPageMenuDialog: a dialog that opens by itself (the end card at job:done) closes the menu first, and the keys then
// go to the dialog: Enter runs no item and Esc is the dialog's. A key from outside the menu is not the menu's.
func TestPageMenuDialog(t *testing.T) {
	runPage(t, menuFixture+`
  const press = (key, target) => { const event = keyOf(key, { target }); onKey(event); return event; };
  racing.state = "verifying";
  runQueue([racing]);
  openOn(racing);
  racing.state = "ok";
  state.job.mode = "convert";
  state.job.section = "convert";
  calls.length = 0;
  onDone({ Done: 1, Failed: 0, Saved: 0, Duration: 1e9 });
  if (!$("done-dialog").open) say("the end card did not open");
  if (rowMenu.row || !$("row-menu").hidden) say("the end card left the menu open");
  const button = { tagName: "BUTTON" };
  const enter = press("Enter", button);
  const esc = press("Escape", button);
  await settle();
  if (calls.some(call => /^(ShowFile|CopyText|Skip|Unqueue)/.test(call)) || enter.prevented || esc.prevented) say("the keys went to the menu: " + calls);
  // ask() closes it too
  $("done-dialog").open = false;
  state.busy = false; state.job = null;
  openOn(racing);
  ask($("cancel-dialog"));
  if (rowMenu.row) say("ask() left the menu open");
  $("cancel-dialog").open = false;
  // a key whose target is outside the menu is not the menu's: it closes the menu and does what it does elsewhere
  openOn(racing);
  calls.length = 0;
  const outside = press("Enter", button);
  if (rowMenu.row || outside.prevented || calls.length) say("a key outside the menu: " + !!rowMenu.row + " " + calls);
`)
}

// TestPageMenuBlur: the menu closed as the window loses the focus gives the focus back to what opened it while that is
// in the document, and else leaves it where it is (never to the row or the page).
func TestPageMenuBlur(t *testing.T) {
	runPage(t, menuFixture+`
  let focused = null;
  const back = { tagName: "BUTTON", isConnected: true, focus() { focused = this; } };
  document.activeElement = back;
  openOn(racing);
  racing.tr.focus = () => { focused = racing.tr; };
  closeRowMenu("opener");
  if (focused !== back) say("the focus did not go back to the opener: " + focused);
  focused = null;
  back.isConnected = false;
  document.activeElement = back;
  openOn(racing);
  closeRowMenu("opener");
  if (focused) say("the focus went elsewhere with the opener gone");
`)
}

// TestPageMenuEscAnywhere: with the menu open, Esc closes it wherever the focus is (a click on its padding, a separator
// or a disabled item leaves it on the page), and never asks to cancel the queue running.
func TestPageMenuEscAnywhere(t *testing.T) {
	runPage(t, menuFixture+`
  racing.state = "verifying";
  runQueue([racing]);
  openOn(racing);
  const esc = keyOf("Escape", { target: document.body });
  onKey(esc);
  if (rowMenu.row || !esc.prevented) say("Esc with the focus off the menu did not close it");
  if ($("cancel-dialog").open || calls.includes("Cancel")) say("Esc with the menu open asks to cancel the queue");
`)
}

// TestPageMenuCancelling: while the queue is being cancelled, Skip this and Take it out of the queue are not offered,
// and a Skip from a menu opened before does nothing.
func TestPageMenuCancelling(t *testing.T) {
	runPage(t, menuFixture+`
  racing.state = "verifying"; garden.state = "waiting";
  runQueue([racing, garden]);
  window.answers = { Skip: true };
  openOn(racing);
  state.cancelling = true;
  calls.length = 0;
  $("toast").textContent = "";
  await pick("menuSkip");
  if (calls.length || $("toast").textContent) say("Skip while cancelling: " + calls + " " + $("toast").textContent);
  openOn(racing);
  if (/menuSkip/.test(menuKeys())) say("Skip offered while cancelling: " + menuKeys());
  openOn(garden);
  if (/menuUnqueue/.test(menuKeys())) say("Take out offered while cancelling: " + menuKeys());
`)
}

// TestPageMenuClosesOnMove: a repaint that moves the menu's row (a sort) closes the menu.
func TestPageMenuClosesOnMove(t *testing.T) {
	runPage(t, menuFixture+`
  openOn(copper);
  state.view.verify.sortKey = "name";
  paintList();
  if (state.lists.verify.indexOf(copper) !== 0) say("the sort did not move the row: " + state.lists.verify.indexOf(copper));
  if (rowMenu.row) say("the row moved under the menu left it open");
`)
}

// TestPageMenuSkipIndex: Skip asks for the row's place in the queue running after games joined it and one was taken
// out and joined again (its old place keeps a mark).
func TestPageMenuSkipIndex(t *testing.T) {
	runPage(t, menuFixture+`
  racing.state = "ok"; garden.state = "waiting";
  runQueue([racing, garden]);
  const job = state.job;
  window.answers = { Unqueue: true, Skip: true };
  openOn(garden);
  await pick("menuUnqueue");
  // copper joined, then garden again, at the end of the queue
  copper.state = "ok";
  job.rows.push(copper, garden);
  garden.state = "verifying";
  calls.length = 0;
  openOn(garden);
  await pick("menuSkip");
  if (calls.join() !== 'Skip ["verify",3]') say("Skip of a game that joined again: " + calls);
  garden.state = "ok";
  const late = rowOf("F:/Late/Silent Harbor.p5z", { Name: "Silent Harbor", TitleID: "PPSA04444" }, "verifying");
  state.lists.verify.push(late);
  job.rows.push(late);
  calls.length = 0;
  openOn(late);
  await pick("menuSkip");
  if (calls.join() !== 'Skip ["verify",4]') say("Skip of a game that joined: " + calls);
`)
}
