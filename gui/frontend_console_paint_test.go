// SPDX-License-Identifier: GPL-3.0-or-later

package main

import "testing"

// TestPageSendTimeLeft: the time left of a send is what is still to go over the network at the speed it goes; the
// console verifies at the speed of its own drive, so that step is not counted at the network's.
func TestPageSendTimeLeft(t *testing.T) {
	runPage(t, `
  const game = { Name: "Copper Vale", Kind: "exfat", ImageSize: 1000, OriginalSize: 3000 };
  const half = { path: "D:/a.exfat", section: "console", game, state: "sending", step: "sending", offset: 0, done: 500, total: 1000, warnings: [] };
  const next = { path: "D:/b.exfat", section: "console", game: Object.assign({}, game), state: "", step: "", offset: 0, done: 0, total: 0, warnings: [] };
  let job = { section: "console", mode: "send", rows: [half], rate: 10, running: true };
  let left = progressOf(job).left;
  if (Math.abs(left - 50) > 0.5) say("half sent, 500 bytes at 10 a second: " + left);
  job = { section: "console", mode: "send", rows: [half, next], rate: 10, running: true };
  left = progressOf(job).left;
  if (Math.abs(left - 150) > 0.5) say("half sent and one waiting: " + left);
  const checking = Object.assign({}, half, { step: "verifying", state: "verifying", done: 100, total: 1000 });
  job = { section: "console", mode: "send", rows: [checking], rate: 10, running: true };
  left = progressOf(job).left;
  if (left >= 1) say("all sent, the console verifying: " + left);
  // the bar itself still goes through both steps
  const share = progressOf({ section: "console", mode: "send", rows: [Object.assign({}, half)], rate: 10, running: true }).share;
  if (Math.abs(share - 0.25) > 0.001) say("the bar half way through sending: " + share);
`)
}

// TestPageConsoleLinesKept: a game of the console keeps its line from one paint to the next, so its cover is not
// loaded again at each tick of a send (it flickered); a game that goes away takes its line with it.
func TestPageConsoleLinesKept(t *testing.T) {
	runPage(t, `
  const game = { titleId: "PPSA01234", version: "01.000.000", kind: "exfat", drive: "internal", size: 1000, path: "/data/homebrew/a.exfat", name: "Copper Vale" };
  const other = { titleId: "PPSA01235", version: "01.000.000", kind: "p5z", drive: "internal", size: 2000, path: "/data/homebrew/b.p5z", name: "Tin Harbor" };
  const first = consoleGameLine(game, []), again = consoleGameLine(Object.assign({}, game), []);
  if (first !== again) say("the same game got a new line");
  if (consoleGameLine(other, []) === first) say("another game took its line");
  const moved = Object.assign({}, game, { path: "/mnt/usb0/homebrew/a.exfat", drive: "usb0" });
  if (consoleGameLine(moved, []) === first) say("the same title on another drive took its line");
`)
}

// TestPagePlaceChildren: a list whose lines are already there, in that order, is left alone: putting a line in
// again plays its cover's entrance once more, which flickered at every tick of a send.
func TestPagePlaceChildren(t *testing.T) {
	runPage(t, `
  const a = document.createElement("li"), b = document.createElement("li");
  let placed = 0;
  const list = { children: [a, b], replaceChildren(...nodes) { placed++; this.children = nodes; } };
  placeChildren(list, [a, b]);
  if (placed) say("the same lines were put in again");
  placeChildren(list, [b, a]);
  if (placed !== 1 || list.children[0] !== b) say("a new order was not put in");
  placeChildren(list, [b]);
  if (placed !== 2 || list.children.length !== 1) say("a line gone stayed");
`)
}

// TestPageSendingRowTicked: the row of a game being sent, or waiting its turn, shows its box ticked (and not to be
// changed); it showed unticked while it went.
func TestPageSendingRowTicked(t *testing.T) {
	runPage(t, `
  const parts = {};
  const tr = { querySelector: s => parts[s] || (parts[s] = document.createElement("x")) };
  const row = { path: "D:/a.exfat", section: "console", tr, game: { Name: "Copper Vale", Kind: "exfat", ImageSize: 1000 },
    item: { titleId: "PPSA01234", version: "01.000.000" }, state: "sending", step: "sending", warnings: [] };
  state.busy = true;
  state.job = { section: "console", mode: "send", rows: [row], running: true };
  paintConsoleRow(row);
  if (!parts[".pick"].checked) say("the row being sent shows unticked");
  if (!parts[".pick"].disabled) say("the row being sent can be unticked");
`)
}
