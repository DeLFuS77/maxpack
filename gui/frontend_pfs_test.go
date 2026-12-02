// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// pfsFixture is convertFixture with an engine that writes .ffpkg, .ffpfs and .ffpfsc: the games offer them where the
// window does (Destinations, Ruling 1), never an .ffpfsc of an image whose dump it does not wholly keep (mineHalf,
// Ruling 13).
const pfsFixture = convertFixture + `
  games.dump.Destinations = ["exfat", "p5z", "ffpkg", "ffpfs", "ffpfsc", "folder"];
  games.pkg.Destinations = ["exfat", "p5z", "ffpkg", "ffpfs", "ffpfsc", "folder"];
  games.other.Destinations = ["exfat", "p5z", "ffpkg", "ffpfs", "ffpfsc", "folder"];
  games.p5z.Destinations = ["exfat", "ffpkg", "ffpfs", "ffpfsc", "folder", "original"];
  games.mine.Destinations = ["p5z", "ffpkg", "ffpfs", "ffpfsc", "folder", "original"];
  games.mineF.Destinations = ["exfat", "p5z", "ffpfs", "ffpfsc", "folder", "original"];
  games.otherF.Destinations = ["exfat", "p5z", "ffpfs", "ffpfsc", "folder"];
  games.mineS.Destinations = ["exfat", "p5z", "ffpkg", "ffpfsc", "folder", "original"];
  games.mineC.Destinations = ["exfat", "p5z", "ffpkg", "ffpfs", "folder", "original"];
  games.otherS.Destinations = ["exfat", "p5z", "ffpkg", "ffpfsc", "folder"];
  games.otherC.Destinations = ["exfat", "p5z", "ffpkg", "ffpfs", "folder"];
  games.mineHalf.Destinations = ["p5z", "ffpkg", "ffpfs", "folder", "original"];
  state.setup = { canFfpkg: true, canFfpfs: true, canFfpfsc: true };
`

// TestPagePfsTo: Convert all to offers .ffpfs and .ffpfsc after .ffpkg, each hidden without the engine that writes it;
// the pairs to and from them run as Ruling 2 says; the names preview and the hint of where each game goes say them.
func TestPagePfsTo(t *testing.T) {
	page, err := html.Parse(strings.NewReader(readPage(t, "index.html")))
	if err != nil {
		t.Fatal(err)
	}
	var radios []string
	needs := map[string]string{}
	walk(page, func(node *html.Node) {
		if node.Type != html.ElementNode {
			return
		}
		if name, _ := attr(node, "name"); node.Data == "input" && name == "convert-all" {
			value, _ := attr(node, "value")
			radios = append(radios, value)
		}
		if need, ok := attr(node, "data-needs"); ok {
			id, _ := attr(node, "id")
			value := ""
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				if v, _ := attr(child, "value"); child.Type == html.ElementNode && v != "" {
					value = v
				}
			}
			if dt, _ := attr(node, "data-t"); dt != "" {
				value = dt
			}
			needs[node.Data+"#"+id+value] = need
		}
	})
	if got := strings.Join(radios, ","); got != "exfat,p5z,ffpkg,ffpfs,ffpfsc,folder,original" {
		t.Errorf("Convert all to: %s", got)
	}
	for key, want := range map[string]string{"label#ffpfs": "ffpfs", "label#ffpfsc": "ffpfsc", "dt#forFfpfs": "ffpfs", "dt#forFfpfsc": "ffpfsc",
		"dd#preview-ffpfs": "ffpfs", "dd#preview-ffpfsc": "ffpfsc"} {
		if needs[key] != want {
			t.Errorf("%s does not need %s: %v", key, want, needs)
		}
	}
	runPage(t, pfsFixture+`
  for (const [to, key] of [["ffpfs", "forFfpfs"], ["ffpfsc", "forFfpfsc"]])
    if (toLabel(to) !== t(key) || !t(key)) say("toLabel(" + to + "): " + toLabel(to));
  const r = name => row(name);
  for (const [name, to, want] of [["p5z", "ffpfs", "convert_ffpfs"], ["p5z", "ffpfsc", "ffpfsc"], ["mineS", "ffpkg", "convert_ffpkg"], ["mineS", "exfat", "convert"],
    ["mineC", "exfat", "exfat"], ["mineC", "ffpfs", "ffpfs"], ["mine", "ffpfs", "convert_ffpfs"], ["mineF", "ffpfs", "convert_ffpfs"], ["dump", "ffpfsc", "ffpfsc"],
    ["dump", "ffpfs", "ffpfs"], ["otherS", "ffpfs", ""], ["otherS", "exfat", "exfat"], ["otherC", "ffpfs", "ffpfs"], ["mineHalf", "ffpfsc", ""], ["mineS", "original", "original"]])
    if (modeOfPair(r(name).game, to) !== want) say("modeOfPair " + name + " to " + to + ": " + modeOfPair(r(name).game, to) + ", not " + want);
  // an .ffpfs packs as an .exfat does; an .ffpfsc compresses but takes no DLC, level nor packs (preflight F7)
  if (packTo(row("dump", { to: "ffpfs" })) !== "ffpfs" || packTo(row("dump", { to: "ffpfsc" })) !== "") say("packTo of a dump to .ffpfs, .ffpfsc");
  if (!packs("ffpfs") || packs("ffpfsc") || !compresses("ffpfsc") || !compresses("ffpfs") || compresses("convert_ffpfs")) say("packs, compresses");
  if (!converts("convert_ffpfs")) say("converts(convert_ffpfs)");
  if (canCompare(row("dump", { to: "ffpfsc" })) || !canCompare(row("dump", { to: "ffpfs" }))) say("Compare levels of a game to .ffpfsc or .ffpfs");
  // the runtime: an .ffpfs plays with the one of an .exfat; an .ffpfsc holds no fakelib/
  if (!needsRuntime("ffpfs") || !needsRuntime("convert_ffpfs") || needsRuntime("ffpfsc")) say("needsRuntime of the PFS images");
  // the hint of where Convert all to puts each game
  for (const [all, key] of [["ffpfs", "destFfpfsHint"], ["ffpfsc", "destFfpfscHint"]]) {
    state.convertAll = all;
    paintOptions();
    if ($("dest-hint").textContent !== t(key) || !t(key)) say("the dest hint of " + all + ": " + $("dest-hint").textContent);
  }
  // the names preview
  window.answers = { NamePreview: { Exfat: "a.exfat", Ffpkg: "a.ffpkg", Ffpfs: "a.ffpfs", Ffpfsc: "a.ffpfsc", P5z: "a.p5z", Original: "a", Folder: "PPSA01234" } };
  await previewNames("{title}");
  if ($("preview-ffpfs").textContent !== "a.ffpfs" || $("preview-ffpfsc").textContent !== "a.ffpfsc") say("the preview: " + $("preview-ffpfs").textContent + " " + $("preview-ffpfsc").textContent);
  // shown with an engine that writes them
  const needs = { ffpfs: [{ hidden: true }, { hidden: true }, { hidden: true }], ffpfsc: [{ hidden: true }, { hidden: true }, { hidden: true }] };
  document.querySelectorAll = selector => { const m = /^\[data-needs="(\w+)"\]$/.exec(selector); return (m && needs[m[1]]) || []; };
  paintOptions();
  if (needs.ffpfs.some(e => e.hidden) || needs.ffpfsc.some(e => e.hidden)) say("a PFS image is hidden with an engine that writes it");
  // a MaxPack .ffpfs or .ffpfsc is MaxPack's only with an engine that writes it (Ruling 6)
  if (!maxpackImage(row("mineS").game) || !maxpackImage(row("mineC").game) || maxpackImage(row("otherS").game)) say("maxpackImage of the PFS images");
  state.setup = { canFfpkg: true, canFfpfs: false, canFfpfsc: false };
  if (maxpackImage(row("mineS").game) || maxpackImage(row("mineC").game)) say("maxpackImage of the PFS images without their engine");
`)
}

// TestPagePfsNeedsEngine: with an engine that writes .ffpfs but not .ffpfsc, a Mode .ffpfsc kept in Settings reads as
// .exfat, with nothing written, and only the .ffpfsc is hidden.
func TestPagePfsNeedsEngine(t *testing.T) {
	runPage(t, convertFixture+`
  const radios = ["exfat", "p5z", "ffpkg", "ffpfs", "ffpfsc", "folder", "original"].map(value => ({ value, checked: false, addEventListener() {} }));
  const needs = { ffpkg: [{ hidden: false }], ffpfs: [{ hidden: true }, { hidden: true }, { hidden: true }], ffpfsc: [{ hidden: false }, { hidden: false }, { hidden: false }] };
  document.querySelectorAll = selector => {
    if (selector.includes("convert-all")) return radios;
    const m = /^\[data-needs="(\w+)"\]$/.exec(selector);
    return (m && needs[m[1]]) || [];
  };
  window.answers = { GetSettings: { Mode: "ffpfsc" }, Setup: { canFfpkg: true, canFfpfs: true, canFfpfsc: false } };
  window.addEventListener = () => {};
  await main();
  paintOptions();
  if (!canFfpfs() || canFfpfsc()) say("canFfpfs, canFfpfsc: " + canFfpfs() + " " + canFfpfsc());
  if (savedMode() !== "exfat" || state.convertAll !== "exfat") say("Convert all to: " + state.convertAll + " " + savedMode());
  if (radios.filter(r => r.checked).map(r => r.value).join() !== "exfat") say("the radio checked: " + radios.filter(r => r.checked).map(r => r.value));
  if (needs.ffpfsc.some(e => !e.hidden)) say("the .ffpfsc is offered: " + JSON.stringify(needs.ffpfsc));
  if (needs.ffpfs.some(e => e.hidden)) say("the .ffpfs is hidden: " + JSON.stringify(needs.ffpfs));
  if (calls.some(call => call.startsWith("SetSettings"))) say("Settings written: " + calls.filter(call => call.startsWith("SetSettings")));
  // a Mode .ffpfs is kept with an engine that writes it, and reads as .exfat without
  state.settings = Object.assign({}, state.settings, { Mode: "ffpfs" });
  if (savedMode() !== "ffpfs") say("savedMode of a .ffpfs the engine writes: " + savedMode());
  state.setup = { canFfpfs: false, canFfpfsc: true };
  if (savedMode() !== "exfat") say("savedMode of a .ffpfs the engine does not write: " + savedMode());
  state.settings = Object.assign({}, state.settings, { Mode: "ffpfsc" });
  if (savedMode() !== "ffpfsc") say("savedMode of a .ffpfsc the engine writes: " + savedMode());
`)
}

// TestPagePfsSteps: a game to an .ffpfs or an .ffpfsc has the steps of one to an .exfat, and one converted to an .ffpfs
// those of a conversion; the two made by compressing get repair data, the conversion none.
func TestPagePfsSteps(t *testing.T) {
	runPage(t, pfsFixture+`
  const job = { section: "convert", mode: "per_row", repair: 5, rows: [] };
  for (const mode of ["ffpfs", "ffpfsc"]) {
    if (rowSteps({ mode, repair: 5 }, job).join() !== "packing,reading_back,verifying,protecting") say("the steps of " + mode + ": " + rowSteps({ mode, repair: 5 }, job));
    if (rowSteps({ mode, repair: 0 }, job).join() !== "packing,reading_back,verifying") say("the steps of " + mode + " without repair data");
  }
  if (rowSteps({ mode: "convert_ffpfs" }, job).join() !== "converting,reading_back,verifying") say("the steps of a conversion to .ffpfs: " + rowSteps({ mode: "convert_ffpfs" }, job));
  const dump = row("dump", { to: "ffpfs" }), pkg = row("pkg", { to: "ffpfsc" }), p5z = row("p5z", { to: "ffpfs" });
  state.lists.convert = [dump, pkg, p5z];
  state.section = "convert";
  state.settings = Object.assign({}, state.settings, { LastDest: "D:/out", RepairData: true, RepairPercent: 5 });
  state.setup = { canFfpkg: true, canFfpfs: true, canFfpfsc: true, par2: "maxpack-par2.exe" };
  window.go = { main: { App: {
    Plan: async (section, items) => items.map((item, n) => ({ Item: item, Mode: ["ffpfs", "ffpfsc", "convert_ffpfs"][n], Block: "", Warnings: [], Replace: [], Out: "D:/out/" + n })),
    Space: async () => [],
    Start: async () => {},
  } } };
  await startQueue();
  if (dump.mode !== "ffpfs" || pkg.mode !== "ffpfsc" || p5z.mode !== "convert_ffpfs") say("the rows' modes: " + [dump.mode, pkg.mode, p5z.mode]);
  if (dump.repair !== 5 || pkg.repair !== 5 || p5z.repair !== 0) say("the rows' repair: " + [dump.repair, pkg.repair, p5z.repair]);
  // games to them join the queue that runs: with repair data when made by compressing
  const late = row("dump", { path: "D:/g/late", to: "ffpfsc" }), conv = row("p5z", { path: "D:/g/conv", to: "ffpfs" });
  state.lists.convert = [late, conv];
  state.busy = true;
  state.job = Object.assign({}, job, { rows: [], running: true, early: {}, opts: { Mode: "per_row" }, deletes: false });
  window.go.main.App.Append = async () => 0;
  toJoin.push(late, conv);
  await joinQueue();
  if (late.mode !== "ffpfsc" || late.repair !== 5 || conv.mode !== "convert_ffpfs" || conv.repair !== 0) say("joined: " + [late.mode, late.repair, conv.mode, conv.repair]);
`)
}

// TestPagePfsOriginals: an .ffpfs or an .ffpfsc made by compressing takes its original away as an .exfat does, but an
// .ffpfsc made of a .p5z keeps it, and a conversion to .ffpfs always does (Ruling 14, as jobs.LosesOriginal).
func TestPagePfsOriginals(t *testing.T) {
	runPage(t, pfsFixture+`
  for (const [name, mode, want] of [["dump", "ffpfsc", true], ["dump", "ffpfs", true], ["p5z", "ffpfsc", false], ["p5z", "convert_ffpfs", false],
    ["mineC", "exfat", true], ["mineS", "convert_ffpkg", false], ["p5z", "convert", false], ["dump", "exfat", true], ["mine", "p5z", true]])
    if (losesOriginal(row(name).game, mode) !== want) say("losesOriginal " + name + " " + mode + ": " + losesOriginal(row(name).game, mode));
  const rows = [row("dump", { to: "ffpfsc" }), row("p5z", { to: "ffpfsc" }), row("p5z", { path: "D:/g/p5z2", to: "ffpfs" }), row("mineC", { to: "exfat" })];
  const modes = ["ffpfsc", "ffpfsc", "convert_ffpfs", "exfat"];
  state.lists.convert = rows;
  state.section = "convert";
  state.deleteOriginals = true;
  state.settings = Object.assign({}, state.settings, { LastDest: "D:/out" });
  let asked = null;
  askOriginals = async plans => { asked = plans.map(p => p.Item.Name); return "keep"; };
  window.go = { main: { App: {
    Plan: async (section, items) => items.map((item, n) => ({ Item: item, Mode: modes[n], Block: "", Warnings: [], Replace: [], Out: "D:/out/" + n })),
    Space: async () => [],
    Start: async () => {},
  } } };
  await startQueue();
  if (!asked || asked.join() !== "Copper Vale dump,Copper Vale mineC") say("the originals asked about: " + asked);
  // the queue that runs: a .p5z to .ffpfsc joining it is not asked about
  asked = null;
  const late = row("p5z", { path: "D:/g/late", to: "ffpfsc" });
  state.lists.convert = [late];
  state.busy = true;
  state.job = { section: "convert", mode: "per_row", repair: 0, rows: [], running: true, early: {}, opts: { Mode: "per_row" }, deletes: true };
  window.go.main.App.Plan = async (section, items) => items.map(item => ({ Item: item, Mode: "ffpfsc", Block: "", Warnings: [], Replace: [] }));
  window.go.main.App.Append = async () => 0;
  toJoin.push(late);
  await joinQueue();
  if (asked) say("a .p5z to .ffpfsc joining is asked about: " + asked);
  // the end card counts what an .ffpfsc saved, as any game packed
  const made = row("dump", { to: "ffpfsc", state: "ok", mode: "ffpfsc", outSize: 40 });
  const sizes = doneSizes({ section: "convert", mode: "per_row", rows: [made] });
  if (!sizes || sizes.after !== 40) say("doneSizes of an .ffpfsc: " + JSON.stringify(sizes));
`)
}

// TestPagePfsFat32: the FAT32 dialog speaks of images when a game too big becomes an .ffpfs or an .ffpfsc, and Use a
// folder makes those games folders, with nothing kept in Settings.
func TestPagePfsFat32(t *testing.T) {
	runPage(t, pfsFixture+`
  if (fat32Texts(["ffpfsc", "exfat"]).join() !== "fat32TextImage,fat32AnywayImage") say("an .ffpfsc and an .exfat: " + fat32Texts(["ffpfsc", "exfat"]));
  if (fat32Texts(["ffpfs"]).join() !== "fat32TextImage,fat32AnywayImage") say("an .ffpfs: " + fat32Texts(["ffpfs"]));
  if (fat32Texts(["convert_ffpfs", "convert"]).join() !== "fat32TextConvert,fat32AnywayImage") say("converted to .ffpfs: " + fat32Texts(["convert_ffpfs", "convert"]));
  if (fat32Texts(["convert"]).join() !== "fat32TextConvert,fat32AnywayExfat") say("converted to .exfat: " + fat32Texts(["convert"]));
  line = (name, text) => ({});
  const dump = row("dump", { to: "ffpfsc" }), pkg = row("pkg", { to: "ffpfs" }), small = row("other", { to: "p5z" });
  const rows = [dump, pkg, small];
  state.lists.convert = rows;
  state.busy = true;
  const planned = [];
  window.go = { main: { App: {
    Plan: async (section, items) => { planned.push(items.map(item => item.To).join()); return items.map((item, n) => ({ Item: { Name: "Copper Vale " + n, OriginalSize: 100 }, Mode: item.To, Warnings: [],
      Block: n < 2 && item.To !== "folder" ? "fat32_too_big_pfs" : "" })); },
    SetSettings: async () => { planned.push("SetSettings"); },
  } } };
  let text = "", anyway = "", folderHidden = null, asked = 0;
  ask = () => { asked++; text = $("fat32-text").textContent; anyway = $("fat32-anyway").textContent; folderHidden = $("fat32-folder").hidden; return Promise.resolve("folder"); };
  const plans = await plan("convert", rows, { Mode: "per_row", Runtime: "" });
  if (asked !== 1) say("the dialog was asked " + asked + " times");
  if (text !== t("fat32TextImage") || anyway !== t("fat32AnywayImage") || folderHidden !== false) say("the words of an .ffpfsc and an .ffpfs: " + text + " | " + anyway + " " + folderHidden);
  if (planned.join("|") !== "ffpfsc,ffpfs,p5z|folder,folder,p5z") say("planned: " + planned.join("|"));
  if (dump.to !== "folder" || pkg.to !== "folder" || small.to !== "p5z") say("the To after Use a folder: " + [dump.to, pkg.to, small.to]);
  if (calls.some(call => call.startsWith("SetSettings")) || planned.includes("SetSettings")) say("Use a folder kept something in Settings");
  if (!plans || plans.length !== 3) say("the plans after Use a folder: " + JSON.stringify(plans));
  if (typeof t("warn_fat32_pfs") !== "string" || !t("warn_fat32_pfs")) say("no text warn_fat32_pfs");
  if (detailText("fat32_too_big_pfs") !== t("detail_fat32_too_big_pfs") || !t("detail_fat32_too_big_pfs")) say("the detail fat32_too_big_pfs: " + detailText("fat32_too_big_pfs"));
`)
}

// TestPagePfsDone: the end card of a Convert queue says what to do with the .ffpfs and the .ffpfsc made, after the
// .exfat and before the conversions.
func TestPagePfsDone(t *testing.T) {
	runPage(t, pfsFixture+`
  const done = (name, to, mode, out) => row(name, { to, state: "ok", mode, out });
  const job = { section: "convert", mode: "per_row", dest: "D:/out", rows: [
    done("p5z", "ffpfs", "convert_ffpfs", "D:/out/a.ffpfs"),
    done("dump", "ffpfsc", "ffpfsc", "D:/out/b.ffpfsc"),
    done("pkg", "ffpfs", "ffpfs", "D:/out/c.ffpfs"),
    done("other", "exfat", "exfat", "D:/out/d.exfat"),
    row("mine", { to: "ffpfsc", state: "error", mode: "ffpfsc", out: "" }) ] };
  const want = [t("nextExfat"), t("nextFfpfs"), t("nextFfpfsc"), t("nextConvert")].join(" ");
  if (nextStep(job) !== want) say("nextStep: " + nextStep(job) + ", not " + want);
  if (nextStep(Object.assign({}, job, { rows: [job.rows[1]] })) !== t("nextFfpfsc")) say("nextStep of an .ffpfsc alone");
  if (nextStep(Object.assign({}, job, { rows: [job.rows[0]] })) !== t("nextConvert")) say("nextStep of a conversion to .ffpfs alone");
  if (t("nextFfpfsc") === t("nextFfpfs") || !t("nextFfpfsc").includes(".ffpfsc")) say("nextFfpfsc: " + t("nextFfpfsc"));
`)
}

// TestPagePfsEstimate: a game to an .ffpfs is estimated as one to an .exfat, kept by its own To; one to an .ffpfsc is
// not estimated, and says why (Ruling 12).
func TestPagePfsEstimate(t *testing.T) {
	runPage(t, pfsFixture+`
  state.settings = Object.assign({}, state.settings, { Level: 19, Mode: "exfat", KeepPacks: false });
  state.busy = false;
  const asked = [];
  let answer = null;
  window.go = { main: { App: {
    Estimate: (item, level) => { asked.push(item.Path + " " + level); return new Promise(resolve => { answer = resolve; }); },
    EstimateGames: async items => { asked.push("games " + items.map(item => item.Path)); return []; },
    CancelEstimate: () => Promise.resolve(),
  } } };
  const figures = { Level: 19, P5zSize: 79, FolderSize: 30, P5zSeconds: 1, FolderSeconds: 2 };
  const pkg = row("pkg", { to: "ffpfs" });
  state.lists.convert = [pkg];
  if (!estimable(pkg) || !wantsEstimate(pkg) || packedFile(pkg) !== "ffpfs") say("a package to an .ffpfs is not estimated: " + packedFile(pkg));
  askEstimates();
  if (asked.join() !== "D:/g/pkg 19") say("asked: " + asked);
  if (answer) answer(figures);
  await settle();
  if (!pkg.estimates["19:ffpfs"] || typeof pkg.estimates["19:ffpfs"] !== "object") say("the estimate is not kept as 19:ffpfs: " + JSON.stringify(pkg.estimates));
  const image = levelMade(figures, "ffpfs", pkg.game.Files).made;
  if (estimateWarning(pkg) !== t("notSmaller")(isolate(".ffpfs"), size(image))) say("the .ffpfs's warning: " + estimateWarning(pkg));
  if (JSON.stringify(levelMade(figures, "ffpfs", 10)) !== JSON.stringify(levelMade(figures, "exfat", 10))) say("levelMade of an .ffpfs: " + JSON.stringify(levelMade(figures, "ffpfs", 10)));
  if (levelMade(figures, "ffpfsc", 10) !== null) say("levelMade of an .ffpfsc: " + JSON.stringify(levelMade(figures, "ffpfsc", 10)));
  // to an .ffpfsc: nothing asked, by itself or by the button, and its line says why
  asked.length = 0;
  const zlib = row("pkg", { path: "D:/g/zlib", to: "ffpfsc" });
  state.lists.convert = [zlib];
  if (estimable(zlib) || wantsEstimate(zlib) || packedFile(zlib)) say("a package to an .ffpfsc is estimated");
  askEstimates();
  await estimateAll();
  await settle();
  if (asked.length) say("asked of an .ffpfsc: " + asked);
  if (estimateLineText(zlib) !== t("estimateNotFfpfsc") || !t("estimateNotFfpfsc")) say("the line of an .ffpfsc: " + estimateLineText(zlib));
  if (estimateWarning(zlib) !== "") say("the warning of an .ffpfsc: " + estimateWarning(zlib));
  if (estimateLineText(row("pkg", { to: "ffpfs" })) === t("estimateNotFfpfsc")) say("an .ffpfs says it is not estimated");
`)
}

// TestPagePfsBadNames: the names a PFS image cannot hold, and why an .ffpfs or .ffpfsc was not made, are said in their
// own words.
func TestPagePfsBadNames(t *testing.T) {
	runPage(t, pfsFixture+`
  if (detailText("bad_names_pfs:3") !== t("detail_bad_names_pfs")(3)) say("the detail bad_names_pfs: " + detailText("bad_names_pfs:3"));
  if (t("detail_bad_names_pfs")(1) === t("detail_bad_names_pfs")(3)) say("detail_bad_names_pfs does not count");
  const names = [{ path: "a/b", why: "too_long" }];
  const r = row("dump", { to: "ffpfsc", mode: "ffpfsc", state: "error", detail: "bad_names_pfs:3", names });
  paintRow(r);
  const painted = (r.tr.cells[".bad-names"].children || []).map(item => item.textContent);
  const want = [...badNameLines(names, 3), t("badNamesHint")];
  if (painted.join("|") !== want.join("|")) say("the names of a dump to .ffpfsc: " + painted.join("|"));
  for (const code of ["pfs_not_a_game", "ffpfsc_not_whole", "ffpfsc_source_damaged"])
    if (detailText(code) !== t("detail_" + code) || typeof t("detail_" + code) !== "string" || !t("detail_" + code)) say("the detail " + code + ": " + detailText(code));
`)
}

// TestPagePfsDLC: a game To .ffpfsc takes no DLC (Ruling 11): its DLC row says it is left out and goes nowhere, and the
// window is told of it only to leave it out and warn; To .ffpfs it rides with the game as To .exfat.
func TestPagePfsDLC(t *testing.T) {
	runPage(t, pfsFixture+`
  const dump = row("dump", { to: "ffpfsc" }), dlc = row("dlc", { path: "D:/g/dlc.pkg" });
  state.lists.convert = [dump, dlc];
  if (!rowWarnings(dlc).includes(t("detail_dlc_not_in_ffpfsc")) || !t("detail_dlc_not_in_ffpfsc")) say("the DLC of a game to .ffpfsc: " + rowWarnings(dlc));
  if (rowWarnings(dlc).includes(t("dlcNoGame")("PPSA01234"))) say("the DLC of a game to .ffpfsc has no game: " + rowWarnings(dlc));
  if (dlcLineText(dlc) !== "" || dlcCountOf(dump) !== 0 || readyRows("convert").includes(dlc)) say("the DLC goes with the .ffpfsc: " + dlcLineText(dlc) + " " + dlcCountOf(dump));
  // the window is told, to leave it out and warn (its plan says dlc_not_in_ffpfsc)
  const items = itemsOf([dump]);
  if (JSON.stringify(items[0].AddDLC) !== '["D:/g/dlc.pkg"]' || items[0].To !== "ffpfsc") say("the item To .ffpfsc: " + JSON.stringify(items[0]));
  if ((dump.dlcSent || []).length || dump.dlcSentData) say("the DLC sent with the .ffpfsc: " + JSON.stringify(dump.dlcSent));
  dump.warnings = ["dlc_not_in_ffpfsc"];
  if (!rowWarnings(dump).includes(t("warn_dlc_not_in_ffpfsc")) || !t("warn_dlc_not_in_ffpfsc")) say("the game's warning: " + rowWarnings(dump));
  // To .ffpfs it rides with the game
  dump.warnings = [];
  setTo(dump, "ffpfs");
  if (rowWarnings(dlc).length || dlcLineText(dlc) !== t("dlcGoesWith")("Copper Vale dump") || dlcCountOf(dump) !== 1) say("the DLC of a game to .ffpfs: " + rowWarnings(dlc) + " / " + dlcLineText(dlc));
  if (JSON.stringify(itemsOf([dump])[0].AddDLC) !== '["D:/g/dlc.pkg"]' || dump.dlcSent.length !== 1) say("the item To .ffpfs: " + JSON.stringify(dump.dlcSent));
`)
}
