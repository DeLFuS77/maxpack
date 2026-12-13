// SPDX-License-Identifier: GPL-3.0-or-later
package main

import "testing"

// TestPageCompare: the Compare section. The two slots fill in the order of the versions (the older one Before),
// the button asks the engine for the two paths in that order, and the result is said in plain words: what changed,
// the same, two games, or one that cannot be read (with Verify it). The list under Advanced options filters and
// finds, and Copy the list copies what it shows.
func TestPageCompare(t *testing.T) {
	runPage(t, `
  state.setup = { canCompare: true, coreVersion: "maxpack 1.7.0" };
  for (const key of ["compare", "hintCompare", "about_compare", "compareRun", "compareCard", "verdictOk", "verdictCannot"])
    if (!t(key)) say("no text " + key);
  state.section = "compare";
  paintCompare();
  if (!$("cmp-run").disabled) say("Compare can run with no .p5z");

  // the newer one first: the slots keep the older one Before
  await compareSet("before", "D:/g/new.p5z", { Name: "Iron Bay", Version: "01.05", Kind: "p5z", Size: 9e9 });
  await compareSet("after", "D:/g/old.p5z", { Name: "Iron Bay", Version: "01.02", Kind: "p5z", Size: 8e9 });
  if (comparing.before.path !== "D:/g/old.p5z" || comparing.after.path !== "D:/g/new.p5z") say("not the older one Before: " + comparing.before.path);
  if ($("cmp-run").disabled) say("Compare cannot run with two .p5z");
  if ($("cmp-before-version").textContent !== "Version 01.02") say("the version Before: " + $("cmp-before-version").textContent);

  window.answers = { Compare: { ok: true, title_id: "PPSA01234", name: "Iron Bay", old_version: "01.02", new_version: "01.05",
    same_files: 1400, new_files: 12, changed_files: 118, removed_files: 2, update_bytes: 8.4e9, total_bytes: 40e9, mostly_changed: false,
    dlc: { added: ["addcont0/"], removed: [] },
    files: [{ path: "eboot.bin", status: "changed", old_size: 10, new_size: 12 }, { path: "data/new.pak", status: "new", old_size: 0, new_size: 99 },
      { path: "data/old.pak", status: "removed", old_size: 5, new_size: 0 }] } };
  await compareRun();
  if (!calls.includes('Compare ["D:/g/old.p5z","D:/g/new.p5z"]')) say("Compare was asked: " + calls);
  const view = compareView(comparing.result);
  if (view.tone !== "info" || view.head !== "Version 01.05 changes 132 files") say("the result: " + JSON.stringify(view));
  if (!view.extra.some(line => line.includes("01.02") && line.includes("01.05"))) say("no update size: " + view.extra);
  if (!view.extra.includes(t("compareDlcAdded")(1))) say("no DLC line: " + view.extra);
  if ($("cmp-result").hidden || $("cmp-head").textContent !== view.head) say("the result does not show");
  if ($("cmp-adv").hidden) say("no Advanced options with files");

  comparing.filter = "new";
  if (compareFilesShown().map(f => f.path).join() !== "data/new.pak") say("the filter New: " + compareFilesShown().map(f => f.path));
  comparing.filter = "all"; comparing.find = "PAK";
  if (compareFilesShown().length !== 2) say("the find: " + compareFilesShown().length);
  const text = compareListText();
  if (!text.includes("data/new.pak") || text.includes("eboot.bin")) say("the list copied: " + text);
  comparing.find = "";

  // the same, other games, one that cannot be read
  comparing.result = { ok: true, same_files: 10, new_files: 0, changed_files: 0, removed_files: 0, files: [], dlc: { added: [], removed: [] } };
  if (compareView(comparing.result).tone !== "ok" || compareView(comparing.result).head !== t("compareSame")) say("the same: " + JSON.stringify(compareView(comparing.result)));
  comparing.result = { ok: false, error: "other_game", which: 0, message: "" };
  if (compareView(comparing.result).tone !== "bad") say("other games: " + JSON.stringify(compareView(comparing.result)));
  comparing.result = { ok: false, error: "interrupted_append", which: 2, message: "", before: "D:/g/old.p5z", after: "D:/g/new.p5z" };
  const unread = compareView(comparing.result);
  if (unread.tone !== "warn" || unread.verify !== "D:/g/new.p5z" || unread.line !== t("compareUnreadableAfter")) say("one unreadable: " + JSON.stringify(unread));

  // a slot changed while the engine compared: its answer is let go
  comparing.result = null;
  let answer;
  const call = go.call;
  go.call = (name, ...args) => (name === "Compare" ? new Promise(done => { answer = done; }) : call.call(go, name, ...args));
  const running = compareRun();
  await compareSet("after", "D:/g/other.p5z", { Name: "Iron Bay", Version: "01.07", Kind: "p5z", Size: 9e9 });
  answer({ ok: true, same_files: 10, new_files: 0, changed_files: 0, removed_files: 0, files: [], dlc: { added: [], removed: [] } });
  await running;
  go.call = call;
  if (comparing.result) say("an answer kept for slots that changed: " + JSON.stringify(comparing.result));

  // the same file twice cannot be compared
  await compareSet("after", "D:/g/old.p5z", { Name: "Iron Bay", Version: "01.02", Kind: "p5z", Size: 8e9 });
  if (comparable()) say("the same file twice is comparable");

  // without an engine that compares, no section and no card button
  state.setup = { canCompare: false, coreVersion: "maxpack 1.7.0" };
  if (cardButtons({ Kind: "p5z" }).includes("to-compare")) say("the card offers Compare without the engine");
  state.setup = { canCompare: true, coreVersion: "maxpack 1.7.0" };
  if (!cardButtons({ Kind: "p5z" }).includes("to-compare")) say("the card does not offer Compare");
`)
}

// TestPageVerdicts: Verify says one verdict for each game, from what the engine found: all good, good but
// incomplete, damaged (repairable or not), or cannot be checked; nothing while it is not checked.
func TestPageVerdicts(t *testing.T) {
	runPage(t, `
  const row = (state, detail, game) => ({ section: "verify", state, detail: detail || "", error: "", game: game || { Kind: "p5z" } });
  const head = r => { const v = verdictOf(r); return v ? v.tone + ":" + v.head : "none"; };
  if (head(row("waiting")) !== "none") say("a verdict before checking: " + head(row("waiting")));
  if (head(row("ok")) !== "ok:" + t("verdictOk")) say("ok: " + head(row("ok")));
  const missing = { Kind: "p5z", Completeness: { Checkable: true, Missing: 3, Listed: 100 } };
  if (head(row("ok", "", missing)) !== "warn:" + t("verdictIncomplete")) say("incomplete: " + head(row("ok", "", missing)));
  if (head(row("skipped", "not_maxpack")) !== "none:" + t("verdictCannot")) say("not MaxPack: " + head(row("skipped", "not_maxpack")));
  if (head(row("skipped", "cancelled")) !== "none") say("a verdict for one skipped: " + head(row("skipped", "cancelled")));
  if (head(row("error", "files_bad:3")) !== "bad:" + t("verdictDamaged")) say("damaged, no repair data: " + head(row("error", "files_bad:3")));
  // against the dump tool's list: the copy lacked files, or had one of another size; or it had all
  const dumpList = (missing, other) => ({ Kind: "p5z", Completeness: { Checkable: true, Source: "dump_index", Missing: missing, SizeMismatch: other, Listed: 95 } });
  const short = verdictOf(row("ok", "", dumpList(0, 2)));
  if (short.tone !== "warn" || !short.line.includes(t("copyOtherSize")(2))) say("dump list, other size: " + JSON.stringify(short));
  if (head(row("ok", "", dumpList(0, 0))) !== "ok:" + t("verdictOk")) say("dump list, all there: " + head(row("ok", "", dumpList(0, 0))));
  if (head(row("error", "repair_not_possible: too many")) !== "bad:" + t("verdictDamaged")) say("too much: " + head(row("error", "repair_not_possible: too many")));
  const tooMuch = verdictOf(row("error", "repair_not_possible: too many"));
  if (tooMuch.line !== t("verdictTooMuch")) say("too much, why: " + tooMuch.line);
  if (head(row("error", "io")) !== "bad:" + t("verdictDamaged")) say("a .p5z whose index does not read: " + head(row("error", "io")));
  if (head(row("error", "io", { Kind: "exfat" })) !== "none") say("an image's io error as damage: " + head(row("error", "io", { Kind: "exfat" })));
  if (head(row("error", "cancelled")) !== "none") say("a verdict for one cancelled: " + head(row("error", "cancelled")));
  if (verdictOf({ section: "details", state: "ok", game: { Kind: "p5z" } })) say("a verdict outside Verify");
`)
}
