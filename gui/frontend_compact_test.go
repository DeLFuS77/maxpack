// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"regexp"
	"strings"
	"testing"
)

// TestPageCompact: the card of a .p5z offers Compact… only once it grew; the compact is a queue of Details with its
// steps, its end said as good news and in a toast, and what it did kept in History in the page's words.
func TestPageCompact(t *testing.T) {
	runPage(t, `
  const grown = { Name: "Copper Vale", TitleID: "PPSA00000", Kind: "p5z", OriginalSize: 1000, Grown: 2, UnusedBytes: 4096 };
  if (!cardButtons(grown).includes("to-compact")) say("a .p5z that grew has no Compact…: " + cardButtons(grown));
  if (cardButtons(grown).indexOf("to-compact") !== cardButtons(grown).indexOf("to-update") + 1) say("Compact… is not after Update: " + cardButtons(grown));
  for (const game of [{ Kind: "p5z", Grown: 0 }, { Kind: "p5z" }, { Kind: "exfat", Grown: 2 }, { Kind: "folder", Grown: 2 }]) {
    if (cardButtons(game).includes("to-compact")) say("Compact… for " + JSON.stringify(game));
  }
  if (queueSection("compact") !== "details") say("its queue is of " + queueSection("compact"));
  if (stepsOf({ mode: "compact", repair: 0 }).join() !== "compacting,verifying") say("steps: " + stepsOf({ mode: "compact", repair: 0 }));
  if (stepsOf({ mode: "compact", repair: 5 }).join() !== "compacting,verifying,protecting") say("steps with repair data: " + stepsOf({ mode: "compact", repair: 5 }));
  if (!working.includes("compacting")) say("compacting is not a state at work");
  if (grows.includes("compact")) say("a .p5z compacted is said as one that grew");
  // how it ended, in the page's words, and as good news
  if (detailText("compacted") !== t("detail_compacted")) say("compacted: " + detailText("compacted"));
  if (detailText("compacted_copy: E:/games/g.p5z; repair_redone") !== t("detail_compacted_copy") + ": E:/games/g.p5z; " + t("detail_repair_redone"))
    say("compacted_copy: " + detailText("compacted_copy: E:/games/g.p5z; repair_redone"));
  // the engine's own words of a failure it gave no code of its own (#10) are said as they are, after the code's
  if (detailText("io; engine_said: cannot open <file>.p5z: damaged") !== t("detail_io") + "; cannot open <file>.p5z: damaged")
    say("engine_said: " + detailText("io; engine_said: cannot open <file>.p5z: damaged"));
  for (const detail of ["compacted", "compacted; repair_redone", "compacted_copy: E:/g.p5z", "compacted_copy: E:/g.p5z; repair_redone"]) {
    if (!goodNote({ state: "ok", detail })) say("not good news: " + detail);
  }
  if (goodNote({ state: "ok", detail: "compacted; no_par2" }) || goodNote({ state: "error", detail: "compacted" })) say("good news that is not");
  // its end: a toast with what it saved
  const row = { path: "D:/g.p5z", section: "details", game: grown, state: "ok", detail: "compacted" };
  compactSaid({ rows: [row] }, { Saved: 4096 });
  if (elements.toast.textContent !== t("compactDone")("Copper Vale", size(4096))) say("the toast: " + elements.toast.textContent);
  if (workDoing({ mode: "compact", section: "details" }) !== t("compactWork")) say("History: " + workDoing({ mode: "compact", section: "details" }));
  // the dialog's texts
  if (t("compactTitle")("Copper Vale") !== "Compact Copper Vale?") say("title: " + t("compactTitle")("Copper Vale"));
  if (!t("compactText")(size(4096)).includes(size(4096))) say("text: " + t("compactText")(size(4096)));
`)
}

// The dialog of Compact…: a choice of what becomes of the original, replacing it the one checked, with Leave it and
// Compact; it warns of nothing.
func TestPageCompactDialog(t *testing.T) {
	page := readPage(t, "index.html")
	found := regexp.MustCompile(`(?s)<dialog id="compact-dialog"([^>]*)>(.*?)</dialog>`).FindStringSubmatch(page)
	if found == nil {
		t.Fatal("no compact dialog")
	}
	if strings.Contains(found[1], "warn-dialog") {
		t.Errorf("the compact dialog warns: %q", found[1])
	}
	for _, want := range []string{`id="compact-replace" value="replace" checked`, `id="compact-elsewhere" value="elsewhere">`, `value="cancel"`, `value="compact"`,
		`data-t="compactKeep"`, `data-t="compactGo"`} {
		if !strings.Contains(found[2], want) {
			t.Errorf("the compact dialog has no %s", want)
		}
	}
	if !strings.Contains(page, `<button class="to-compact"></button>`) {
		t.Error("the card has no Compact… button")
	}
}
