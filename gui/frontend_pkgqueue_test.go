// SPDX-License-Identifier: GPL-3.0-or-later

package main

import "testing"

// TestPagePkgQueue: Install several packages, in the Console section: packages added or dropped are asked about
// together, the summary says how many there are of each kind, the problems are one line each, the button copies to
// the folder chosen and says what it did, and a window whose engine cannot read a package shows no such card.
func TestPagePkgQueue(t *testing.T) {
	runPage(t, `
  const plan = { steps: [{ path: "D:/g.pkg", name: "g.pkg", kind: "game", title: "PPSA1", note: "" }, { path: "D:/u.pkg", name: "u.pkg", kind: "update", title: "PPSA1", note: "" },
    { path: "D:/d1.pkg", name: "d1.pkg", kind: "dlc", title: "PPSA1", note: "" }, { path: "D:/d2.pkg", name: "d2.pkg", kind: "dlc", title: "PPSA1", note: "" }],
    problems: [{ path: "D:/r.pkg", name: "r.pkg", reason: "unreadable", detail: "a retail package" }, { path: "D:/g.pkg", name: "g.pkg", reason: "same_file" }],
    games: 1, updates: 1, dlc: 2 };
  // without an engine that says what a package is, the card is not there
  state.setup = { canPkgQueue: false };
  paintPkgq();
  if (!$("pkgq").hidden) say("the card shows without the engine");
  state.setup = { canPkgQueue: true };
  window.answers = { PkgQueueScan: { plan, error: "", message: "" } };
  // added, dropped: only .pkg, once each, and asked together
  await pkgqAdd(["D:/g.pkg", "D:/u.pkg", "D:/x.p5z", "D:/g.pkg"]);
  if (calls.join("|") !== 'PkgQueueScan [["D:/g.pkg","D:/u.pkg"]]') say("the first scan: " + calls);
  await pkgqAdd(["D:/g.pkg"]);
  if (calls.length !== 1) say("a package already in the list is asked again: " + calls);
  await pkgqAdd(["D:/D1.pkg"]);
  if (calls.length !== 2 || !calls[1].includes('"D:/D1.pkg"') || !calls[1].includes("D:/u.pkg")) say("the second scan: " + calls[1]);
  if ($("pkgq").hidden) say("the card is hidden");
  if ($("pkgq-summary").textContent !== "4 packages: a game, 1 update, 2 DLC.") say("summary: " + $("pkgq-summary").textContent);
  if ($("pkgq-go").disabled || $("pkgq-clear").disabled) say("buttons: go " + $("pkgq-go").disabled + ", clear " + $("pkgq-clear").disabled);
  // only the problems that say something: one line each, and the same file given twice says nothing
  if (state.pkgq.problems.length !== 2 || pkgqProblemText(state.pkgq.problems[0]) !== "r.pkg: it cannot be used (a retail package).") say("problem: " + pkgqProblemText(state.pkgq.problems[0]));
  for (const reason of ["duplicate_game", "no_space", "after_failed", "write_failed"])
    if (!pkgqProblemText({ name: "x.pkg", reason, detail: "" }).startsWith("x.pkg: ")) say("the line of " + reason);
  if (t("pkgqSummary")(1, 1, 0, 0) !== "1 package: a game.") say("one: " + t("pkgqSummary")(1, 1, 0, 0));
  // the copy: it asks for the folder, and says it is done
  window.answers = { PkgQueueScan: { plan, error: "", message: "" }, PkgQueueChooseDest: "E:/", PkgQueuePrepare: { copied: 4, total: 4, problems: [], cancelled: false, error: "" } };
  calls.length = 0;
  await pkgqGo();
  if (calls[0] !== "PkgQueueChooseDest" || !calls[1].startsWith('PkgQueuePrepare [["D:/g.pkg","D:/u.pkg","D:/D1.pkg"],"E:/"]')) say("the copy: " + calls);
  if (state.pkgq.text !== t("pkgqDone")(4) || state.pkgq.warn || state.pkgq.busy) say("done: " + state.pkgq.text);
  // some did not go: it says so, and the line of each is there
  window.answers.PkgQueuePrepare = { copied: 2, total: 4, problems: [{ name: "d1.pkg", reason: "no_space" }], cancelled: false, error: "" };
  await pkgqGo();
  if (state.pkgq.text !== t("pkgqDoneSome")(2, 4) || !state.pkgq.warn || state.pkgq.problems.length !== 1) say("partly: " + state.pkgq.text);
  window.answers.PkgQueuePrepare = { copied: 1, total: 4, problems: [], cancelled: true, error: "" };
  await pkgqGo();
  if (state.pkgq.text !== t("pkgqCancelled")) say("cancelled: " + state.pkgq.text);
  // no folder chosen: nothing is copied
  window.answers.PkgQueueChooseDest = "";
  calls.length = 0;
  await pkgqGo();
  if (calls.join() !== "PkgQueueChooseDest") say("copied with no folder: " + calls);
  // progress while it copies
  state.pkgq.busy = true;
  pkgqProgress({ index: 2, count: 4, name: "u.pkg", done: 50, size: 200 });
  if (state.pkgq.text !== t("pkgqProgress")(2, 4, 25)) say("progress: " + state.pkgq.text);
  state.pkgq.busy = false;
  // clear
  pkgqClear();
  if (state.pkgq.paths.length || $("pkgq-summary").textContent !== t("pkgqEmpty") || !$("pkgq-go").disabled) say("cleared: " + $("pkgq-summary").textContent);
  // every language says each text, with arguments
  for (const key of ["pkgqTitle", "pkgqHint", "pkgqAdd", "pkgqGo", "pkgqClear", "pkgqEmpty", "pkgqNoGame", "pkgqCancelled", "pkgqNoFolder"])
    if (typeof t(key) !== "string" || !t(key)) say("no text " + key);
`)
}
