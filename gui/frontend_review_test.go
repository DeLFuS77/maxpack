// SPDX-License-Identifier: GPL-3.0-or-later

package main

import "testing"

// TestPageReview: the reviewer of Details says, in the page's words, what the window found of a game, each with the
// one button that does it: a .p5z is updated with the newer dump or given its DLC at once (no file is asked for), and
// verified; a game not compressed goes to Convert, with its DLC and To .p5z, or the newer one does. The list says how
// many things to look at, or that all is in order, once the window said.
func TestPageReview(t *testing.T) {
	runPage(t, `
  for (const key of ["reviewTitle", "reviewAllGood", "reviewNewer", "reviewMissingFiles", "reviewConvertNewer", "updateCardHint",
    "offerUpdateTitle", "offerUpdateWhy", "offerUpdateDo", "offerUpdateWhole"])
    if (typeof t(key) !== "string" || !t(key)) say("no text " + key);
  for (const key of ["reviewWarnings", "reviewMissingDlc", "reviewMissingDlcText", "reviewAddDlc", "reviewDlcBeside", "reviewDlcBesideText",
    "reviewConvertWithDlc", "reviewCarriesDlc", "reviewCarriesDlcText", "reviewUpdateTo", "offerUpdateAll"])
    if (typeof t(key) !== "function") say("no text " + key);
  if (shortVersion("01.004.000") !== "1.004" || shortVersion("01.002.010") !== "1.002.010" || shortVersion("10.000.000") !== "10.000" || shortVersion("") !== "")
    say("shortVersion: " + shortVersion("01.004.000") + " " + shortVersion("01.002.010") + " " + shortVersion("10.000.000"));

  const p5z = { Name: "Salt Fen", TitleID: "PPSA20001", Version: "01.002.000", Kind: "p5z", Packed: true, OriginalSize: 1000, DLC: [{ ContentID: "x", Data: true }] };
  const row = { path: "E:/Salt Fen.p5z", section: "details", game: p5z, warnings: [], state: "", detail: "", error: "", review: null };
  // not reviewed yet: nothing in the list, no box
  if (reviewBadge(row) !== null || reviewLines(row).length) say("before the window said: " + JSON.stringify(reviewBadge(row)));
  row.review = [
    { code: "newer_version", paths: ["E:/Salt Fen v4"], version: "01.004.000" },
    { code: "missing_dlc", paths: ["E:/extra2.pkg"], count: 1 },
    { code: "missing_files", missing: 3, listed: 3120 },
    { code: "carries_dlc", count: 1 },
  ];
  const lines = reviewLines(row);
  const seen = lines.map(l => l.tone + ":" + l.action).join(" ");
  if (seen !== "up:update warn:add_dlc warn:verify ok:") say("the lines of a .p5z: " + seen);
  if (lines[0].title !== t("reviewNewer") || lines[0].button !== t("reviewUpdateTo")("1.004") || !lines[0].text.includes("1.004") || !lines[0].text.includes("1.002"))
    say("the newer line: " + JSON.stringify(lines[0]));
  if (lines[1].title !== t("reviewMissingDlc")(1) || lines[1].button !== t("reviewAddDlc")(1)) say("the DLC line: " + JSON.stringify(lines[1]));
  if (lines[2].title !== t("reviewMissingFiles") || lines[2].button !== t("verify") || !lines[2].text.includes("3")) say("the files line: " + JSON.stringify(lines[2]));
  if (lines[3].title !== t("reviewCarriesDlc")(1) || lines[3].button) say("the carried line: " + JSON.stringify(lines[3]));
  const badge = reviewBadge(row);
  if (!badge || badge.warn !== true || badge.text !== t("reviewWarnings")(3)) say("the badge: " + JSON.stringify(badge));
  row.review = [{ code: "carries_dlc", count: 1 }];
  if (JSON.stringify(reviewBadge(row)) !== JSON.stringify({ warn: false, text: t("reviewAllGood") })) say("all good: " + JSON.stringify(reviewBadge(row)));
  // a DLC row, or one of another section, is not reviewed
  if (reviewBadge(Object.assign({}, row, { section: "convert" })) !== null) say("a row of Convert has a badge");

  // the buttons of a .p5z: the update and the DLC start at once, with what the window found, and nothing is chosen
  row.review = [{ code: "newer_version", paths: ["E:/Salt Fen v4"], version: "01.004.000" }, { code: "missing_dlc", paths: ["E:/a.pkg", "E:/b"], count: 2 }];
  state.lists.details = [row];
  let started = [];
  startQueue = async (kind, rows) => { started.push(kind + " " + JSON.stringify(rows.map(r => r.grow))); };
  doReview(row, reviewLines(row)[0]);
  if (started.join() !== 'update [["E:/Salt Fen v4"]]' || row.growKind !== "update" || row.force) say("the update: " + started + " " + row.growKind);
  started = [];
  doReview(row, reviewLines(row)[1]);
  if (started.join() !== 'add_dlc [["E:/a.pkg","E:/b"]]' || row.growKind !== "add_dlc") say("the DLC: " + started);
  if (calls.some(c => /^Choose/.test(c))) say("a file was asked for: " + calls);
  // busy: nothing starts
  state.busy = true;
  started = [];
  doReview(row, reviewLines(row)[0]);
  if (started.length) say("started while busy: " + started);
  state.busy = false;

  // a dump: its DLC and the newer one go to Convert; missing files of a dump have no button
  const dump = { Name: "Salt Fen", TitleID: "PPSA20001", Version: "01.002.000", Kind: "folder", OriginalSize: 1000 };
  const drow = { path: "D:/Salt Fen", section: "details", game: dump, warnings: [], state: "", detail: "", error: "",
    review: [{ code: "newer_version", paths: ["D:/Salt Fen v4"], version: "01.004.000" }, { code: "missing_dlc", paths: ["D:/a.pkg", "D:/b.pkg"], count: 2 },
      { code: "missing_files", missing: 1, listed: 10 }] };
  const dlines = reviewLines(drow);
  if (dlines.map(l => l.tone + ":" + l.action).join(" ") !== "up:convert_newer warn:convert_dlc warn:") say("the lines of a dump: " + dlines.map(l => l.tone + ":" + l.action).join(" "));
  if (dlines[1].title !== t("reviewDlcBeside")(2) || dlines[1].button !== t("reviewConvertWithDlc")(2) || dlines[0].button !== t("reviewConvertNewer")) say("dump buttons: " + JSON.stringify(dlines));
  let added = [];
  addPaths = (section, paths) => { added.push(section + " " + paths.join(",")); return paths.length; };
  setSection = () => {};
  doReview(drow, dlines[1]);
  if (added.join() !== "convert D:/Salt Fen,D:/a.pkg,D:/b.pkg") say("with its DLC: " + added);
  added = [];
  doReview(drow, dlines[0]);
  if (added.join() !== "convert D:/Salt Fen v4") say("the newer one: " + added);
  // a game Convert cannot compress again (LZ4 packs) takes no DLC: the line says it, with no button
  const lz4 = Object.assign({}, drow, { game: Object.assign({}, dump, { Packed: true, Packs: "lz4" }) });
  const dlcLine = reviewLines(lz4).find(l => l.code === "missing_dlc");
  if (!dlcLine || dlcLine.button || dlcLine.action) say("a game that cannot be compressed again: " + JSON.stringify(dlcLine));
`)
}

// TestPageOfferUpdate: before a Convert queue starts, a game going to a .p5z whose game has an older .p5z where it goes
// is asked about: Update that .p5z (only what changed is added: its row goes as that update), compress it whole, skip it
// or cancel; the same for the others when asked so. The watched folder asks nothing.
func TestPageOfferUpdate(t *testing.T) {
	runPage(t, `
  const game = n => ({ path: "D:/v4-" + n, section: "convert", to: "p5z", warnings: [], state: "", detail: "", error: "",
    game: { Name: "Salt Fen " + n, TitleID: "PPSA2000" + n, Version: "01.004.000", Kind: "folder", OriginalSize: 10 } });
  const rows = [game(1), game(2), game(3)];
  window.answers = { UpdateTargets: [{ index: 0, path: "E:/old1.p5z", version: "01.002.000" }, { index: 2, path: "E:/old3.p5z", version: "01.001.000" }] };
  const answers = ["update", "skip"];
  let texts = [];
  ask = async dialog => { texts.push($("offer-update-text").textContent); return answers.shift(); };
  if (await askUpdates(rows, "E:/") !== "") say("not asked through");
  if (!calls.some(c => c.startsWith("UpdateTargets"))) say("the window was not asked: " + calls);
  if (rows[0].updateOf !== "E:/old1.p5z" || rows[0].updateSkip) say("the first: " + JSON.stringify([rows[0].updateOf, rows[0].updateSkip]));
  if (rows[1].updateOf || rows[1].updateSkip) say("the second was touched");
  if (rows[2].updateOf || !rows[2].updateSkip) say("the third was not skipped");
  if (texts.length !== 2 || !texts[0].includes("Salt Fen 1") || !texts[0].includes("1.002") || !texts[0].includes("1.004")) say("the texts: " + texts);
  if (itemOf(rows[0]).UpdateOf !== "E:/old1.p5z" || itemOf(rows[1]).UpdateOf !== "") say("the items: " + itemOf(rows[0]).UpdateOf);
  // asked again, what was answered before is forgotten first; "for the others too" answers the rest
  answers.push("whole");
  ask = async () => { $("offer-update-all").checked = true; return answers.shift(); };
  await askUpdates(rows, "E:/");
  if (rows.some(r => r.updateOf || r.updateSkip)) say("whole for all: " + JSON.stringify(rows.map(r => [r.updateOf, r.updateSkip])));
  // cancel stops everything
  ask = async () => "cancel";
  if (await askUpdates(rows, "E:/") !== "cancel") say("cancel did not stop");
  // what was answered is forgotten when the queue does not start (cancelled at a later question): a game that joins
  // another queue later is not sent as an update nobody asked about
  answers.push("update");
  ask = async () => answers.shift();
  plan = async () => null;
  render = () => {};
  state.busy = false;
  state.settings.LastDest = "E:/";
  await startQueue(undefined, [rows[0]]);
  if (rows[0].updateOf || rows[0].updateSkip) say("an answer of a queue that did not start stays: " + rows[0].updateOf);
  // a row that is not in Convert sends no UpdateOf
  if (itemOf(Object.assign({}, rows[0], { section: "details", updateOf: "E:/x.p5z" })).UpdateOf !== "") say("a row of Details sends UpdateOf");
  // the end of a Convert queue whose game updated its .p5z: what to do now is a grown .p5z's, and no speed is claimed
  // (only what changed went through)
  const grown = Object.assign(game(1), { state: "ok", mode: "update", out: "", outSize: 0 });
  const job = { section: "convert", mode: "per_row", rows: [grown], dest: "E:/" };
  if (nextStep(job) !== t("nextGrow")) say("what to do now: " + JSON.stringify(nextStep(job)));
  showDone(job, { Done: 1, Failed: 0, Skipped: 0, Cancelled: 0, Saved: 0, Top: [], Duration: 7e9 });
  if ($("done-tile-speed").textContent !== "—") say("a speed is claimed: " + $("done-tile-speed").textContent);
`)
}

// TestPageRenamedAfterAddDLC: a .p5z that DLC went into took the name that says them, and the window said where it is
// now (renamed, with its end): the row of Details and every other row of it are there now, as Rename leaves them, and
// so is the .p5z the Console section was given; once the queue ends, each of them is read again there (so Rename plans
// the name of its DLC now, and does not take it away). One that kept its name says so once, in a toast, and the row's
// note still counts as good news: the DLC went in.
func TestPageRenamedAfterAddDLC(t *testing.T) {
	runPage(t, `
  if (typeof t("detail_name_kept") !== "string" || typeof t("nameKeptToast") !== "string" || !t("nameKeptToast")) say("no texts for a name kept");
  const before = "E:/Salt Fen [PPSA20001].p5z", after = "E:/Salt Fen [PPSA20001] [+1 DLC].p5z";
  const game = { Name: "Salt Fen", TitleID: "PPSA20001", Kind: "p5z", Path: before };
  const row = { path: before, section: "details", game, warnings: [], state: "", detail: "", error: "" };
  const other = { path: before, section: "verify", game: Object.assign({}, game), warnings: [], state: "", detail: "", error: "" };
  const named = { path: before, section: "rename", game: Object.assign({}, game), warnings: [], state: "", detail: "", error: "" };
  const unrelated = { path: "E:/Copper Vale.p5z", section: "verify", game: { Name: "Copper Vale", Kind: "p5z" }, warnings: [] };
  state.lists.details = [row];
  state.lists.verify = [other, unrelated];
  state.lists.rename = [named];
  state.others = [before, "E:/Copper Vale.p5z"];
  state.job = { section: "details", mode: "add_dlc", rows: [row], running: true, early: {} };
  const toasts = [];
  toast = text => toasts.push(text);
  paintRow = () => {};
  paintSummary = () => {};
  onItem({ i: 0, state: "growing", detail: "" });
  if (row.path !== before) say("moved before its end: " + row.path);
  onItem({ i: 0, state: "ok", detail: "grown", renamed: after });
  if (row.path !== after || row.game.Path !== after) say("the row of Details: " + row.path + " " + row.game.Path);
  if (other.path !== after || other.game.Path !== after) say("its row in Verify: " + other.path + " " + other.game.Path);
  if (state.others.join() !== after + ",E:/Copper Vale.p5z") say("the .p5z of Console: " + state.others);
  if (named.path !== after || unrelated.path !== "E:/Copper Vale.p5z") say("the rows of Rename and of another game: " + named.path + " " + unrelated.path);
  if (toasts.length) say("a toast for a rename: " + toasts);
  // the queue ends: every row of it is read again at its new name, and nothing else is
  const described = [];
  describe = r => described.push(r.section + " " + r.path);
  for (const name of ["keepInHistory", "render", "showDone", "reviewRow", "watchSoon", "sendWaiting"]) globalThis[name] = () => {};
  onDone({ Done: 1, Failed: 0, Skipped: 0, Cancelled: 0 });
  if (described.sort().join() !== ["details " + after, "rename " + after, "verify " + after].join()) say("read again: " + described.join(" | "));
  state.job = { section: "details", mode: "add_dlc", rows: [row], running: true, early: {} };
  // the name another file has: it stays, and the user is told once
  row.path = before;
  row.game = Object.assign({}, game);
  onItem({ i: 0, state: "ok", detail: "grown; name_kept" });
  if (row.path !== before) say("a name kept moved it: " + row.path);
  if (toasts.join("|") !== t("nameKeptToast")) say("the toasts: " + toasts.join("|"));
  if (!goodNote(row) || !goodNote({ state: "ok", detail: "grown; repair_redone; name_kept" })) say("a name kept is not good news");
  if (detailText("grown; name_kept") !== t("detail_grown") + "; " + t("detail_name_kept")) say("the note: " + detailText("grown; name_kept"));
`)
}
