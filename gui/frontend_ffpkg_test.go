// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// ffpkgFixture is convertFixture with an engine that writes .ffpkg: the games offer it where the window does
// (Destinations, Ruling 1), a MaxPack .ffpkg (mineF) and one of another tool (otherF) among them.
const ffpkgFixture = convertFixture + `
  games.dump.Destinations = ["exfat", "p5z", "ffpkg", "folder"];
  games.pkg.Destinations = ["exfat", "p5z", "ffpkg", "folder"];
  games.p5z.Destinations = ["exfat", "ffpkg", "folder", "original"];
  games.mine.Destinations = ["p5z", "ffpkg", "folder", "original"];
  state.setup = { canFfpkg: true };
`

// TestPageFfpkgTo: Convert all to offers .ffpkg between .p5z and folder; the pairs to and from .ffpkg run as Ruling 2
// says, and only a game packed to an .ffpkg takes its DLC.
func TestPageFfpkgTo(t *testing.T) {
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
			needs[node.Data+"#"+id] = need
		}
	})
	if got := strings.Join(radios, ","); got != "exfat,p5z,ffpkg,folder,original" {
		t.Errorf("Convert all to: %s", got)
	}
	for _, key := range []string{"label#", "dt#", "dd#preview-ffpkg"} {
		if needs[key] != "ffpkg" {
			t.Errorf("%s does not need the .ffpkg: %v", key, needs)
		}
	}
	runPage(t, ffpkgFixture+`
  if (toLabel("ffpkg") !== t("forFfpkg") || !t("forFfpkg")) say("toLabel(ffpkg): " + toLabel("ffpkg"));
  const mineF = row("mineF"), otherF = row("otherF"), dump = row("dump"), p5z = row("p5z"), mine = row("mine");
  for (const [r, to, want] of [[p5z, "ffpkg", "convert_ffpkg"], [mine, "ffpkg", "convert_ffpkg"], [mineF, "exfat", "convert"], [dump, "ffpkg", "ffpkg"], [otherF, "ffpkg", ""],
    [p5z, "exfat", "convert"], [p5z, "folder", "console"], [mineF, "p5z", "p5z"], [mineF, "original", "original"], [otherF, "exfat", "exfat"]])
    if (modeOfPair(r.game, to) !== want) say("modeOfPair " + r.path + " to " + to + ": " + modeOfPair(r.game, to) + ", not " + want);
  if (packTo(Object.assign(dump, { to: "ffpkg" })) !== "ffpkg") say("packTo of a dump to .ffpkg: " + packTo(dump));
  if (packTo(Object.assign(mine, { to: "ffpkg" })) !== "") say("packTo of a MaxPack .exfat to .ffpkg: " + packTo(mine));
  if (packTo(Object.assign(p5z, { to: "ffpkg" })) !== "") say("packTo of a .p5z to .ffpkg: " + packTo(p5z));
  // a DLC goes inside the game packed to an .ffpkg, not inside one converted
  const dlc = row("dlc", { path: "D:/g/dlc.pkg" });
  state.lists.convert = [dump, mine, dlc];
  const items = itemsOf([dump, mine]);
  if (JSON.stringify(items[0].AddDLC) !== '["D:/g/dlc.pkg"]' || items[1].AddDLC.length) say("the DLC: " + JSON.stringify(items.map(item => item.AddDLC)));
  if (items[0].To !== "ffpkg") say("the To sent: " + items[0].To);
  // the hint of where Convert all to puts each game
  state.convertAll = "ffpkg";
  paintOptions();
  if ($("dest-hint").textContent !== t("destFfpkgHint") || !t("destFfpkgHint")) say("the dest hint: " + $("dest-hint").textContent);
  // the runtime: what an .ffpkg plays with is the one of an .exfat
  if (!needsRuntime("ffpkg") || !needsRuntime("convert_ffpkg")) say("needsRuntime of the .ffpkg");
  // the names preview
  window.answers = { NamePreview: { Exfat: "a.exfat", Ffpkg: "a.ffpkg", P5z: "a.p5z", Original: "a", Folder: "PPSA01234" } };
  await previewNames("{title}");
  if ($("preview-ffpkg").textContent !== "a.ffpkg") say("the preview of the .ffpkg: " + $("preview-ffpkg").textContent);
  // shown with an engine that writes it
  const needs = [{ hidden: true }, { hidden: true }];
  document.querySelectorAll = selector => (selector === '[data-needs="ffpkg"]' ? needs : []);
  paintOptions();
  if (needs.some(e => e.hidden)) say("the .ffpkg is hidden with an engine that writes it");
`)
}

// TestPageFfpkgNeedsEngine: with an engine that does not write .ffpkg, a Mode .ffpkg kept in Settings reads as .exfat,
// with nothing written, and nothing offers the .ffpkg.
func TestPageFfpkgNeedsEngine(t *testing.T) {
	runPage(t, convertFixture+`
  const radios = ["exfat", "p5z", "ffpkg", "folder", "original"].map(value => ({ value, checked: false, addEventListener() {} }));
  const needs = [{ hidden: false }, { hidden: false }, { hidden: false }];
  document.querySelectorAll = selector => (selector.includes("convert-all") ? radios : selector === '[data-needs="ffpkg"]' ? needs : []);
  window.answers = { GetSettings: { Mode: "ffpkg" }, Setup: { canFfpkg: false } };
  window.addEventListener = () => {};
  await main();
  paintOptions();
  if (canFfpkg()) say("canFfpkg with an engine that does not write it");
  if (savedMode() !== "exfat" || state.convertAll !== "exfat") say("Convert all to: " + state.convertAll + " " + savedMode());
  if (radios.filter(r => r.checked).map(r => r.value).join() !== "exfat") say("the radio checked: " + radios.filter(r => r.checked).map(r => r.value));
  if (needs.some(e => !e.hidden)) say("the .ffpkg is offered: " + JSON.stringify(needs));
  // a game added: an .exfat
  window.answers.Describe = Object.assign({ Name: "Copper Vale", TitleID: "PPSA01234", OriginalSize: 100, Path: "D:/x/dump" }, games.dump, { Destinations: ["exfat", "p5z", "folder"] });
  addPaths("convert", ["D:/x/dump"]);
  await settle();
  const added = state.lists.convert.find(r => r.path === "D:/x/dump");
  if (!added || added.to !== "exfat") say("a new dump's To: " + (added && added.to));
  if (calls.some(call => call.startsWith("SetSettings"))) say("Settings written: " + calls.filter(call => call.startsWith("SetSettings")));
  // with one that writes it, the Mode kept is the .ffpkg
  state.setup = { canFfpkg: true };
  if (savedMode() !== "ffpkg") say("savedMode with an engine that writes it: " + savedMode());
`)
}

// TestPageFfpkgSteps: a game to an .ffpkg has the steps of one to an .exfat, and one converted to it those of a
// conversion; only the one packed gets repair data, at Start and as it joins.
func TestPageFfpkgSteps(t *testing.T) {
	runPage(t, ffpkgFixture+`
  const job = { section: "convert", mode: "per_row", repair: 5, rows: [] };
  if (rowSteps({ mode: "ffpkg", repair: 5 }, job).join() !== "packing,reading_back,verifying,protecting") say("the steps of an .ffpkg: " + rowSteps({ mode: "ffpkg", repair: 5 }, job));
  if (rowSteps({ mode: "ffpkg", repair: 0 }, job).join() !== "packing,reading_back,verifying") say("the steps of an .ffpkg without repair data");
  if (rowSteps({ mode: "convert_ffpkg" }, job).join() !== "converting,reading_back,verifying") say("the steps of a conversion to .ffpkg: " + rowSteps({ mode: "convert_ffpkg" }, job));
  const dump = row("dump", { to: "ffpkg" }), p5z = row("p5z", { to: "ffpkg" });
  state.lists.convert = [dump, p5z];
  state.section = "convert";
  state.settings = Object.assign({}, state.settings, { LastDest: "D:/out", RepairData: true, RepairPercent: 5 });
  state.setup = { canFfpkg: true, par2: "maxpack-par2.exe" };
  window.go = { main: { App: {
    Plan: async (section, items) => items.map((item, n) => ({ Item: item, Mode: ["ffpkg", "convert_ffpkg"][n], Block: "", Warnings: [], Replace: [], Out: "D:/out/" + n })),
    Space: async () => [],
    Start: async () => {},
  } } };
  await startQueue();
  if (dump.mode !== "ffpkg" || p5z.mode !== "convert_ffpkg") say("the rows' modes: " + dump.mode + " " + p5z.mode);
  if (dump.repair !== repairOf() || repairOf() !== 5 || p5z.repair !== 0) say("the rows' repair: " + dump.repair + " " + p5z.repair);
  // a dump to an .ffpkg joins the queue that runs: with repair data
  const late = row("dump", { path: "D:/g/late", to: "ffpkg" }), conv = row("mine", { to: "ffpkg" });
  state.lists.convert = [late, conv];
  state.busy = true;
  state.job = Object.assign({}, job, { rows: [], running: true, early: {}, opts: { Mode: "per_row" }, deletes: false });
  window.go.main.App.Append = async () => 0;
  toJoin.push(late, conv);
  await joinQueue();
  if (late.mode !== "ffpkg" || late.repair !== 5 || conv.mode !== "convert_ffpkg" || conv.repair !== 0) say("joined: " + [late.mode, late.repair, conv.mode, conv.repair]);
`)
}

// TestPageFfpkgFat32: the FAT32 dialog speaks of images when a game too big becomes an .ffpkg, and Use a folder makes
// those games folders, with nothing kept in Settings.
func TestPageFfpkgFat32(t *testing.T) {
	runPage(t, ffpkgFixture+`
  if (fat32Texts(["convert_ffpkg", "convert_ffpkg"]).join() !== "fat32TextConvert,fat32AnywayImage") say("all converted to .ffpkg: " + fat32Texts(["convert_ffpkg", "convert_ffpkg"]));
  if (fat32Texts(["convert", "convert_ffpkg"]).join() !== "fat32TextConvert,fat32AnywayImage") say("converted to both: " + fat32Texts(["convert", "convert_ffpkg"]));
  if (fat32Texts(["ffpkg", "exfat"]).join() !== "fat32TextImage,fat32AnywayImage") say("an .ffpkg and an .exfat: " + fat32Texts(["ffpkg", "exfat"]));
  if (fat32Texts(["p5z", "convert_ffpkg"]).join() !== "fat32TextImage,fat32AnywayImage") say("a .p5z and a conversion to .ffpkg: " + fat32Texts(["p5z", "convert_ffpkg"]));
  if (fat32Texts(["exfat", "exfat"]).join() !== "fat32TextExfat,fat32AnywayExfat") say("all .exfat: " + fat32Texts(["exfat", "exfat"]));
  if (fat32Texts(["convert"]).join() !== "fat32TextConvert,fat32AnywayExfat") say("all converted to .exfat: " + fat32Texts(["convert"]));
  line = (name, text) => ({});
  const dump = row("dump", { to: "ffpkg" }), pkg = row("pkg", { to: "exfat" }), small = row("other", { to: "p5z" });
  const rows = [dump, pkg, small];
  state.lists.convert = rows;
  state.busy = true;
  const planned = [];
  window.go = { main: { App: {
    Plan: async (section, items) => { planned.push(items.map(item => item.To).join()); return items.map((item, n) => ({ Item: { Name: "Copper Vale " + n, OriginalSize: 100 }, Mode: item.To, Warnings: [],
      Block: n < 2 && item.To !== "folder" ? "fat32_too_big_" + item.To : "" })); },
    SetSettings: async () => { planned.push("SetSettings"); },
  } } };
  let text = "", anyway = "", folderHidden = null, asked = 0;
  ask = () => { asked++; text = $("fat32-text").textContent; anyway = $("fat32-anyway").textContent; folderHidden = $("fat32-folder").hidden; return Promise.resolve("folder"); };
  const plans = await plan("convert", rows, { Mode: "per_row", Runtime: "" });
  if (asked !== 1) say("the dialog was asked " + asked + " times");
  if (text !== t("fat32TextImage") || anyway !== t("fat32AnywayImage") || folderHidden !== false) say("the words of an .ffpkg and an .exfat: " + text + " | " + anyway + " " + folderHidden);
  if (planned.join("|") !== "ffpkg,exfat,p5z|folder,folder,p5z") say("planned: " + planned.join("|"));
  if (dump.to !== "folder" || pkg.to !== "folder" || small.to !== "p5z") say("the To after Use a folder: " + [dump.to, pkg.to, small.to]);
  if (calls.some(call => call.startsWith("SetSettings")) || planned.includes("SetSettings")) say("Use a folder kept something in Settings");
  if (!plans || plans.length !== 3) say("the plans after Use a folder: " + JSON.stringify(plans));
  // one .ffpkg alone too big: the dialog opens
  asked = 0;
  const one = row("dump", { to: "ffpkg" });
  state.lists.convert = [one];
  ask = () => { asked++; return Promise.resolve("cancel"); };
  if ((await plan("convert", [one], { Mode: "per_row", Runtime: "" })) !== null || asked !== 1) say("a .ffpkg too big: asked " + asked);
  // a .p5z converted to .ffpkg: a conversion's words, the size of the image
  const p5z = row("p5z", { to: "ffpkg" });
  window.go.main.App.Plan = async (section, items) => items.map(() => ({ Item: { Name: "Copper Vale", OriginalSize: 10 }, Mode: "convert_ffpkg", Need: 5368709120, Warnings: [], Block: "fat32_too_big_ffpkg" }));
  ask = () => { text = $("fat32-text").textContent; anyway = $("fat32-anyway").textContent; folderHidden = $("fat32-folder").hidden; return Promise.resolve("cancel"); };
  await plan("convert", [p5z], { Mode: "per_row", Runtime: "" });
  if (text !== t("fat32TextConvert")(size(5368709120)) || anyway !== t("fat32AnywayImage") || folderHidden !== true) say("the words of a conversion to .ffpkg: " + text + " | " + anyway + " " + folderHidden);
  for (const code of ["fat32_ffpkg"]) if (typeof t("warn_" + code) !== "string" || !t("warn_" + code)) say("no text warn_" + code);
  if (detailText("fat32_too_big_ffpkg") !== t("detail_fat32_too_big_ffpkg")) say("the detail fat32_too_big_ffpkg: " + detailText("fat32_too_big_ffpkg"));
`)
}

// TestPageFfpkgDone: the end card of a Convert queue says what to do with the .ffpkg made, after the .exfat and before
// the conversions, and sends the .ffpkg made and converted.
func TestPageFfpkgDone(t *testing.T) {
	runPage(t, ffpkgFixture+`
  const done = (name, to, mode, out) => row(name, { to, state: "ok", mode, out });
  const job = { section: "convert", mode: "per_row", dest: "D:/out", rows: [
    done("p5z", "exfat", "convert", "D:/out/a.exfat"),
    done("p5z", "ffpkg", "convert_ffpkg", "D:/out/b.ffpkg"),
    done("dump", "ffpkg", "ffpkg", "D:/out/c.ffpkg"),
    done("dump", "exfat", "exfat", "D:/out/d.exfat"),
    row("pkg", { to: "ffpkg", state: "error", mode: "ffpkg", out: "" }) ] };
  const want = [t("nextExfat"), t("nextFfpkg"), t("nextConvert")].join(" ");
  if (nextStep(job) !== want) say("nextStep: " + nextStep(job) + ", not " + want);
  if (nextStep(Object.assign({}, job, { rows: [job.rows[2]] })) !== t("nextFfpkg")) say("nextStep of an .ffpkg alone");
  if (nextStep(Object.assign({}, job, { rows: [job.rows[1]] })) !== t("nextConvert")) say("nextStep of a conversion to .ffpkg alone");
  if (madeSendable(job).join() !== "D:/out/a.exfat,D:/out/b.ffpkg,D:/out/c.ffpkg,D:/out/d.exfat") say("madeSendable: " + madeSendable(job));
`)
}

// TestPageFfpkgEstimate: a game to an .ffpkg is estimated as one to an .exfat (the folder's figures and the room of the
// image), kept by its own To.
func TestPageFfpkgEstimate(t *testing.T) {
	runPage(t, ffpkgFixture+`
  state.settings = Object.assign({}, state.settings, { Level: 19, Mode: "exfat", KeepPacks: false });
  state.busy = false;
  const asked = [];
  let answer = null;
  window.go = { main: { App: {
    Estimate: (item, level) => { asked.push(item.Path + " " + level); return new Promise(resolve => { answer = resolve; }); },
    CancelEstimate: () => Promise.resolve(),
  } } };
  const figures = { Level: 19, P5zSize: 79, FolderSize: 30, P5zSeconds: 1, FolderSeconds: 2 };
  const pkg = row("pkg", { to: "ffpkg" });
  state.lists.convert = [pkg];
  if (!estimable(pkg) || !wantsEstimate(pkg) || packedFile(pkg) !== "ffpkg") say("a package to an .ffpkg is not estimated: " + packedFile(pkg));
  askEstimates();
  if (asked.join() !== "D:/g/pkg 19") say("asked: " + asked);
  if (answer) answer(figures);
  await settle();
  if (!pkg.estimates["19:ffpkg"] || typeof pkg.estimates["19:ffpkg"] !== "object") say("the estimate is not kept as 19:ffpkg: " + JSON.stringify(pkg.estimates));
  const image = levelMade(figures, "ffpkg", pkg.game.Files).made;
  if (estimateWarning(pkg) !== t("notSmaller")(isolate(".ffpkg"), size(image))) say("the .ffpkg's warning: " + estimateWarning(pkg));
  if (JSON.stringify(levelMade(figures, "ffpkg", 10)) !== JSON.stringify(levelMade(figures, "exfat", 10))) say("levelMade of an .ffpkg: " + JSON.stringify(levelMade(figures, "ffpkg", 10)));
`)
}

// TestPageFfpkgBadNames: the names an .ffpkg cannot hold are said in its own words, and the hint of a .p5z converted
// only for a .p5z.
func TestPageFfpkgBadNames(t *testing.T) {
	runPage(t, ffpkgFixture+`
  if (detailText("bad_names_ffpkg:3") !== t("detail_bad_names_ffpkg")(3)) say("the detail bad_names_ffpkg: " + detailText("bad_names_ffpkg:3"));
  if (t("detail_bad_names_ffpkg")(1) === t("detail_bad_names_ffpkg")(3)) say("detail_bad_names_ffpkg does not count");
  const names = [{ path: "a/b", why: "too_long" }];
  const painted = (name, to, mode) => {
    const r = row(name, { to, mode, state: "error", detail: "bad_names_ffpkg:3", names });
    paintRow(r);
    return (r.tr.cells[".bad-names"].children || []).map(item => item.textContent);
  };
  const want = [...badNameLines(names, 3), t("badNamesHint")];
  if (painted("dump", "ffpkg", "ffpkg").join("|") !== want.join("|")) say("the names of a dump to .ffpkg: " + painted("dump", "ffpkg", "ffpkg").join("|"));
  if (painted("mine", "ffpkg", "convert_ffpkg").join("|") !== want.join("|")) say("the names of a MaxPack .exfat converted: " + painted("mine", "ffpkg", "convert_ffpkg").join("|"));
  const p5z = painted("p5z", "ffpkg", "convert_ffpkg");
  if (p5z[p5z.length - 1] !== t("badNamesHintConvert")) say("the hint of a .p5z converted to .ffpkg: " + p5z[p5z.length - 1]);
  for (const code of ["ffpkg_not_a_game", "ffpkg_is_folder"])
    if (detailText(code) !== t("detail_" + code) || !t("detail_" + code)) say("the detail " + code + ": " + detailText(code));
`)
}
