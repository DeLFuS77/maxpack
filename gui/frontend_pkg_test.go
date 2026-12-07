// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// pkgFixture is pfsFixture with an engine that also writes a .pkg: the games offer it where the window does
// (Destinations), after the .ffpfsc.
const pkgFixture = pfsFixture + `
  games.dump.Destinations = ["exfat", "p5z", "ffpkg", "ffpfs", "ffpfsc", "pkg", "folder"];
  games.p5z.Destinations = ["exfat", "ffpkg", "ffpfs", "ffpfsc", "pkg", "folder", "original"];
  games.mine.Destinations = ["p5z", "ffpkg", "ffpfs", "ffpfsc", "pkg", "folder", "original"];
  state.setup = { canFfpkg: true, canFfpfs: true, canFfpfsc: true, canPkg: true };
`

// TestPagePkgNeedsEngine: with an engine that does not write a .pkg, a Mode .pkg kept in Settings reads as .exfat, with
// nothing written, and the .pkg is hidden; with one, it is kept and shown.
func TestPagePkgNeedsEngine(t *testing.T) {
	page, err := html.Parse(strings.NewReader(readPage(t, "index.html")))
	if err != nil {
		t.Fatal(err)
	}
	needs := map[string]string{}
	walk(page, func(node *html.Node) {
		if need, ok := attr(node, "data-needs"); ok && need == "pkg" {
			needs[node.Data] = need
		}
	})
	if needs["label"] != "pkg" || needs["dt"] != "pkg" || needs["dd"] != "pkg" {
		t.Errorf("the .pkg option and its name preview do not need the engine: %v", needs)
	}
	runPage(t, convertFixture+`
  const radios = ["exfat", "p5z", "ffpkg", "ffpfs", "ffpfsc", "pkg", "folder", "original"].map(value => ({ value, checked: false, addEventListener() {} }));
  const needs = { pkg: [{ hidden: false }] };
  document.querySelectorAll = selector => {
    if (selector.includes("convert-all")) return radios;
    const m = /^\[data-needs="(\w+)"\]$/.exec(selector);
    return (m && needs[m[1]]) || [];
  };
  window.answers = { GetSettings: { Mode: "pkg" }, Setup: { canFfpkg: true, canFfpfs: true, canFfpfsc: true, canPkg: false } };
  window.addEventListener = () => {};
  await main();
  paintOptions();
  if (canPkg()) say("canPkg without the engine");
  if (savedMode() !== "exfat" || state.convertAll !== "exfat") say("Convert all to: " + state.convertAll + " " + savedMode());
  if (radios.filter(r => r.checked).map(r => r.value).join() !== "exfat") say("the radio checked: " + radios.filter(r => r.checked).map(r => r.value));
  if (needs.pkg.some(e => !e.hidden)) say("the .pkg is offered without its engine: " + JSON.stringify(needs.pkg));
  if (calls.some(call => call.startsWith("SetSettings"))) say("Settings written: " + calls.filter(call => call.startsWith("SetSettings")));
  state.setup = { canPkg: true };
  state.settings = Object.assign({}, state.settings, { Mode: "pkg" });
  if (!canPkg() || savedMode() !== "pkg") say("savedMode of a .pkg the engine writes: " + savedMode());
  paintOptions();
  if (needs.pkg.some(e => e.hidden)) say("the .pkg is hidden with its engine: " + JSON.stringify(needs.pkg));
`)
}

// TestPagePkgDestinations: a game To .pkg runs as one To .ffpfsc does (compresses, takes no DLC, level, packs, runtime nor
// repair data, is not estimated), has its own steps, says where Convert all to puts it, and says how to install it; a .p5z made a .pkg keeps its source.
func TestPagePkgDestinations(t *testing.T) {
	runPage(t, pkgFixture+`
  if (toLabel("pkg") !== t("forPkg") || !t("forPkg") || !t("forPkgHint")) say("toLabel(pkg): " + toLabel("pkg"));
  const r = name => row(name);
  for (const [name, to, want] of [["dump", "pkg", "pkg"], ["p5z", "pkg", "pkg"], ["mine", "pkg", "pkg"], ["mineS", "pkg", ""], ["dump", "ffpfsc", "ffpfsc"]])
    if (modeOfPair(r(name).game, to) !== want) say("modeOfPair " + name + " to " + to + ": " + modeOfPair(r(name).game, to) + ", not " + want);
  if (packs("pkg") || !compresses("pkg") || !gameFilesOnly("pkg") || !gameFilesOnly("ffpfsc") || gameFilesOnly("ffpfs")) say("packs, compresses, gameFilesOnly");
  if (packTo(row("dump", { to: "pkg" })) !== "") say("packTo of a dump to .pkg: " + packTo(row("dump", { to: "pkg" })));
  if (canCompare(row("dump", { to: "pkg" }))) say("Compare levels of a game to .pkg");
  if (needsRuntime("pkg") || takesRepair("pkg") || !takesRepair("ffpfsc")) say("needsRuntime, takesRepair of a .pkg");
  if (!losesOriginal(row("dump").game, "pkg") || losesOriginal(row("p5z").game, "pkg") || !losesOriginal(row("mine").game, "pkg")) say("losesOriginal of a .pkg");
  if (stepsOf({ mode: "pkg", repair: 0 }).join() !== "packing,verifying") say("the steps of a .pkg: " + stepsOf({ mode: "pkg", repair: 0 }));
  // the hint of where Convert all to puts each game
  state.convertAll = "pkg";
  paintOptions();
  if ($("dest-hint").textContent !== t("destPkgHint") || !t("destPkgHint")) say("the dest hint of pkg: " + $("dest-hint").textContent);
  // estimate: none, and the line says why; no estimate is asked
  const zlib = row("dump", { to: "pkg" });
  state.lists.convert = [zlib];
  if (estimable(zlib) || wantsEstimate(zlib) || packedFile(zlib)) say("a game to .pkg is estimated");
  if (estimateLineText(zlib) !== t("estimateNotPkg") || !t("estimateNotPkg") || estimateWarning(zlib) !== "") say("the line of a .pkg: " + estimateLineText(zlib));
  if (estimateLineText(row("dump", { to: "ffpfsc" })) !== t("estimateNotFfpfsc")) say("the .ffpfsc line changed");
  if (levelMade({ P5zSize: 1, FolderSize: 1 }, "pkg", 10) !== null) say("levelMade of a .pkg");
  // a finished job with a .pkg says how to install it
  const made = row("dump", { to: "pkg", state: "ok", mode: "pkg", out: "D:/out/a.pkg" });
  const next = nextStep({ section: "convert", mode: "per_row", dest: "D:/out", rows: [made] });
  if (next !== t("nextPkg") || !t("nextPkg").includes(".pkg") && !t("nextPkg").includes("Package Installer")) say("nextStep of a .pkg: " + next);
  if (nextStep({ section: "convert", mode: "per_row", dest: "D:/out", rows: [made, row("other", { to: "exfat", state: "ok", mode: "exfat", out: "D:/out/b.exfat" })] }) !== t("nextExfat") + " " + t("nextPkg")) say("nextStep of an .exfat and a .pkg");
  // it needs the capability to be kept as Mode
  state.settings = Object.assign({}, state.settings, { Mode: "pkg" });
  state.setup = { canPkg: false };
  if (savedMode() !== "exfat") say("savedMode of a .pkg without the engine: " + savedMode());
`)
}

// TestPagePkgDetails: every code a failed or finished .pkg has is said in its own words: the engine's refusals, the
// FAT32 block and warning, the 450 GiB note, and the names a .pkg cannot hold.
func TestPagePkgDetails(t *testing.T) {
	runPage(t, pkgFixture+`
  for (const code of ["pkg_not_a_game", "pkg_not_whole", "pkg_source_damaged", "pkg_unsigned_executables", "pkg_no_licence", "pkg_no_keystone", "pkg_too_big",
    "fat32_too_big_pkg"])
    if (detailText(code) !== t("detail_" + code) || typeof t("detail_" + code) !== "string" || !t("detail_" + code)) say("the detail " + code + ": " + detailText(code));
  if (detailText("pkg_over_450") !== t("warn_pkg_over_450") || !t("warn_pkg_over_450")) say("the note pkg_over_450: " + detailText("pkg_over_450"));
  if (typeof t("warn_fat32_pkg") !== "string" || !t("warn_fat32_pkg")) say("no text warn_fat32_pkg");
  if (detailText("bad_names_pkg:3") !== t("detail_bad_names_pkg")(3)) say("the detail bad_names_pkg: " + detailText("bad_names_pkg:3"));
  if (t("detail_bad_names_pkg")(1) === t("detail_bad_names_pkg")(3)) say("detail_bad_names_pkg does not count");
  const names = [{ path: "a/b", why: "too_long" }];
  const r = row("dump", { to: "pkg", mode: "pkg", state: "error", detail: "bad_names_pkg:3", names });
  paintRow(r);
  const painted = (r.tr.cells[".bad-names"].children || []).map(item => item.textContent);
  const want = [...badNameLines(names, 3), t("badNamesHint")];
  if (painted.join("|") !== want.join("|")) say("the names of a dump to .pkg: " + painted.join("|"));
  // the plan's warning of a game to a FAT32 destination
  const g = row("dump", { to: "pkg", warnings: ["fat32_pkg", "pkg_over_450"] });
  if (!rowWarnings(g).includes(t("warn_fat32_pkg")) || !rowWarnings(g).includes(t("warn_pkg_over_450"))) say("the warnings of a .pkg: " + rowWarnings(g));
`)
}

// TestPagePkgSkipped: a .pkg leaves out what the console makes and what is not the game's, and keeps an original it does not
// replace: its row says it in the words of a package, while an .ffpfsc keeps the words of an image.
func TestPagePkgSkipped(t *testing.T) {
	runPage(t, pkgFixture+`
  const pkgRow = row("dump", { to: "pkg", mode: "pkg", state: "ok", detail: "files_skipped:3; original_kept_not_stored" });
  const imageRow = row("dump", { to: "ffpfsc", mode: "ffpfsc", state: "ok", detail: "files_skipped:3; original_kept_not_stored" });
  const wantPkg = [t("detail_files_skipped_pkg")(3), t("detail_original_kept_pkg")].join("; ");
  const wantImage = [t("detail_files_skipped")(3), t("detail_original_kept_not_stored")].join("; ");
  if (noteText(pkgRow) !== wantPkg) say("the note of a .pkg: " + noteText(pkgRow));
  if (noteText(imageRow) !== wantImage) say("the note of an .ffpfsc: " + noteText(imageRow));
  if (wantPkg === wantImage || t("detail_files_skipped_pkg")(1) === t("detail_files_skipped_pkg")(3)) say("the texts of a .pkg do not differ or count");
  if (t("detail_files_skipped_pkg")(3) !== "3 files of the dump are not in the package: a package leaves out what the console makes at install and what is not the game's (the AMPR emulator, extraction leftovers)") say("the English text: " + t("detail_files_skipped_pkg")(3));
`)
}

// TestPagePkgDLC: a game To .pkg takes no DLC: its DLC row says it is left out and goes nowhere, and the window is told of
// it only to leave it out and warn.
func TestPagePkgDLC(t *testing.T) {
	runPage(t, pkgFixture+`
  const dump = row("dump", { to: "pkg" }), dlc = row("dlc", { path: "D:/g/dlc.pkg" });
  state.lists.convert = [dump, dlc];
  if (!rowWarnings(dlc).includes(t("detail_dlc_not_in_pkg")) || !t("detail_dlc_not_in_pkg")) say("the DLC of a game to .pkg: " + rowWarnings(dlc));
  if (rowWarnings(dlc).includes(t("dlcNoGame")("PPSA01234")) || rowWarnings(dlc).includes(t("detail_dlc_not_in_ffpfsc"))) say("the DLC of a game to .pkg: " + rowWarnings(dlc));
  if (dlcLineText(dlc) !== "" || dlcCountOf(dump) !== 0 || readyRows("convert").includes(dlc)) say("the DLC goes with the .pkg: " + dlcLineText(dlc) + " " + dlcCountOf(dump));
  const items = itemsOf([dump]);
  if (JSON.stringify(items[0].AddDLC) !== '["D:/g/dlc.pkg"]' || items[0].To !== "pkg") say("the item To .pkg: " + JSON.stringify(items[0]));
  if ((dump.dlcSent || []).length || dump.dlcSentData) say("the DLC sent with the .pkg: " + JSON.stringify(dump.dlcSent));
  dump.warnings = ["dlc_not_in_pkg"];
  if (!rowWarnings(dump).includes(t("warn_dlc_not_in_pkg")) || !t("warn_dlc_not_in_pkg")) say("the game's warning: " + rowWarnings(dump));
  // a game To .ffpfsc keeps its own words
  dump.warnings = [];
  setTo(dump, "ffpfsc");
  if (!rowWarnings(dlc).includes(t("detail_dlc_not_in_ffpfsc"))) say("the DLC of a game to .ffpfsc: " + rowWarnings(dlc));
`)
}
