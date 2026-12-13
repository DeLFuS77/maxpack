// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os/exec"
	"strings"
	"testing"
)

// savesGroupsChecks runs in node over the folder of the page (as savesRegionChecks): it loads the page's script with
// no window and asks its Saves section how the saves and the backups are grouped: a block for each game, by its name,
// each save with its own backups under it, and the backups of no save apart. One line for each wrong answer.
const savesGroupsChecks = `
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const dir = process.argv[1];
const element = () => ({ replaceChildren() {}, append() {}, classList: { toggle() {}, add() {}, remove() {} }, style: {},
  dataset: {}, content: { firstElementChild: { cloneNode: () => element() } }, querySelector: () => element() });
const context = { navigator: {}, console, Promise };
context.window = context;
context.document = { readyState: "loading", addEventListener() {}, getElementById: () => element(), querySelectorAll: () => [], querySelector: () => element() };
vm.createContext(context);
let source = "";
for (const name of ["i18n/base.js", "i18n/en.js", "app.js"]) source += fs.readFileSync(path.join(dir, name), "utf8") + "\n;\n";
vm.runInContext(source, context);
console.log(vm.runInContext(` + "`" + `(() => {
  const problems = [];
  const same = (what, got, want) => { if (JSON.stringify(got) !== JSON.stringify(want)) problems.push(what + ": " + JSON.stringify(got) + ", want " + JSON.stringify(want)); };
  const save = (title_id, dir, main_title, sub_title, more) => Object.assign({ title_id, dir, size: 100, main_title, sub_title }, more);
  const list = [
    save("PPSA07642", "SAVEFILE00", "Second Game", "Save 1"), save("PPSA07642", "SAVEFILE0P", "Second Game", "Profile"),
    save("CUSA11260", "AUTOSAVE0", "Order 374 - 64:28", "FIRST GAME - Autosave"), save("CUSA11260", "MANUAL1", "Order 108 - 69:15", "FIRST GAME - Manual save"),
    save("PPSA06732", "SAVEDATA00", "Saved data", ""),
    save("PPSA50000", "A", "One thing", "x"), save("PPSA50000", "B", "Another", "y"),
  ];
  const known = new Map([["PPSA06732", "Third Game"]]);

  // the name of a game: the console's own when it knows the game; else what its saves agree on
  same("name the console knows", savesGameName("PPSA06732", list, known), "Third Game");
  same("name all the saves say", savesGameName("PPSA07642", list, known), "Second Game");
  same("name the saves begin with", savesGameName("CUSA11260", list, known), "FIRST GAME");
  same("no name the saves agree on", savesGameName("PPSA50000", list, known), "");
  // subtitles that go on alike past the game's name, and a save with none: the name ends at the separator
  const long = [save("CUSA2", "A", "Order 1", "BIG GAME - Save auto"), save("CUSA2", "B", "Order 2", "BIG GAME - Save manual"), save("CUSA2", "C", "", "")];
  same("name up to the separator", savesGameName("CUSA2", long, known), "BIG GAME");
  // saves that all say the same subtitle name no game by it
  same("no name from one subtitle", savesGameName("PPSA3", [save("PPSA3", "A", "One", "Autosave"), save("PPSA3", "B", "Two", "Autosave")], known), "");
  // the name of a save: what tells it from the others of its game
  same("a save by its subtitle", savesSaveName(list[0], "Second Game"), "Save 1");
  same("a save by its title", savesSaveName(list[2], "FIRST GAME"), "Order 374 - 64:28");
  same("a save with nothing else", savesSaveName(save("PPSA1", "DIR", "", ""), ""), "DIR");
  // a title that is the game's name written a little differently (a space, the region's spelling) is the game's still
  same("a save whose title is the game's", [savesSaveName(save("PPSA1", "DIR", "The Game™ Part I ", "Save 1"), "The Game™ Parte I"),
    savesSaveName(save("PPSA1", "DIR", "the game", "Save 2"), "The Game")], ["Save 1", "Save 2"]);

  // a backup's time, read from its name as the console's clock (UTC) says it
  same("the time of a backup", savesSlotOf("PPSA07642_SAVEFILE00_10000001_20120118-091240_o.mpsave").secs, Date.UTC(2012, 0, 18, 9, 12, 40) / 1000);

  const b = (name, mtime, drive) => ({ name, mtime, drive: drive || "internal", size: 5 });
  const backups = [
    b("PPSA07642_SAVEFILE00_10000001_20120118-091240_o.mpsave", 300),
    b("PPSA07642_SAVEFILE00_10000001_20120118-091633_x.mpsave", 400, "auto"),
    b("PPSA07642_SAVEFILE0P_10000001_20120118-091249_o.mpsave", 200),
    b("PPSA07642_SAVEFILE00_10000002_20120118-080000_o.mpsave", 100),
    b("PPSA07642_SAVEFILE09_10000001_20120118-070000_o.mpsave", 90),
    b("PPSA99999_GONE_10000001_20120118-060000_x.mpsave", 80),
    b("notes.txt", 70),
  ];
  const groups = savesGroups(list, backups, "10000001", known);
  // a block for each game, by name (those with none last, by title id)
  same("the games", groups.games.map(g => [g.tid, g.name, g.saves.length, g.copies]),
    [["CUSA11260", "FIRST GAME", 2, 0], ["PPSA07642", "Second Game", 2, 3], ["PPSA06732", "Third Game", 1, 0], ["PPSA50000", "", 2, 0]]);
  const second = groups.games[1];
  same("the saves of a game", second.saves.map(s => [s.save.dir, s.label]), [["SAVEFILE00", "Save 1"], ["SAVEFILE0P", "Profile"]]);
  // each save has its own backups of this user, the newest first
  same("the backups of a save", second.saves[0].backups.map(x => x.name),
    ["PPSA07642_SAVEFILE00_10000001_20120118-091633_x.mpsave", "PPSA07642_SAVEFILE00_10000001_20120118-091240_o.mpsave"]);
  same("the backups of another save", second.saves[1].backups.map(x => x.name), ["PPSA07642_SAVEFILE0P_10000001_20120118-091249_o.mpsave"]);
  // the rest apart: another user's, a save that is gone, a game that is gone, a name that is no backup's
  same("the backups of no save", groups.loose.map(x => x.name), ["PPSA07642_SAVEFILE00_10000002_20120118-080000_o.mpsave",
    "PPSA07642_SAVEFILE09_10000001_20120118-070000_o.mpsave", "PPSA99999_GONE_10000001_20120118-060000_x.mpsave", "notes.txt"]);
  same("no saves and no backups", savesGroups([], [], "10000001", known), { games: [], loose: [] });
  // what the console says of its installed games (their name and region) comes before every other name
  const told = { PPSA07642: { name: "Second Game (console)", region: "EU" }, PPSA50000: { region: "US" }, CUSA11260: { name: "First" } };
  same("the console's games", [...savesToldNames(told, new Map([["PPSA07642", "x"], ["PPSA06732", "Third Game"]]))],
    [["PPSA07642", "Second Game (console)"], ["CUSA11260", "First"], ["PPSA06732", "Third Game"]]);
  same("a game's region", [savesRegionOf(told, "PPSA07642"), savesRegionOf(told, "PPSA50000"), savesRegionOf(told, "CUSA11260"), savesRegionOf(null, "PPSA1")], ["EU", "US", "", ""]);
  // the Restore button says where it writes, so a game left as it was is seen before it is pressed
  same("the button of Restore", [savesRestoreLabel("Restore", "PPSA03396", "US"), savesRestoreLabel("Restore", "PPSA03396", ""), savesRestoreLabel("Restore", "", "US")],
    ["Restore → PPSA03396 · US", "Restore → PPSA03396", "Restore"]);
  // a game in a list to choose from: its title id, its name and its region
  same("a game to choose", [savesGameText("PPSA03396", "The Game", "US"), savesGameText("PPSA03396", "", "US"), savesGameText("PPSA03396", "The Game", ""), savesGameText("PPSA03396", "", "")],
    ["PPSA03396 · The Game · US", "PPSA03396 · US", "PPSA03396 · The Game", "PPSA03396"]);
  // a title that the saves of several games say ("Saved data") is no game's name: those go by their title id, with
  // the title beside it; one the console knows keeps its name
  const twins = savesGroups([save("PPSA2", "A", "Saved data", ""), save("PPSA1", "B", "Saved data", ""), save("PPSA06732", "C", "Saved data", ""),
    save("PPSA3", "D", "Real Game", "")], [], "10000001", known);
  same("a title of several games", twins.games.map(g => [g.tid, g.name, g.hint || ""]),
    [["PPSA06732", "Third Game", ""], ["PPSA1", "", "Saved data"], ["PPSA2", "", "Saved data"], ["PPSA3", "", "Real Game"]]);
  same("their saves keep the title", twins.games[1].saves.map(s => s.label), ["Saved data"]);
  // the title of a game's only save ("Preferences", "Profile") may be the save's alone: the game goes by its title
  // id with it beside, unless the console knows the game; two saves that agree do name it
  const lone = savesGroups([save("PPSA1", "A", "Preferences", ""), save("PPSA2", "B", "A Game", "one"), save("PPSA2", "C", "A Game", "two"),
    save("PPSA06732", "D", "Profile", "")], [], "10000001", known);
  same("the title of an only save", lone.games.map(g => [g.tid, g.name, g.hint || ""]), [["PPSA2", "A Game", ""], ["PPSA06732", "Third Game", ""], ["PPSA1", "", "Preferences"]]);

  // the backups of this PC: by game and save, the newest first; a file that is no backup apart
  const f = name => ({ name, path: "/s/" + name, size: 5, mtime: 1 });
  const files = [f("PPSA07642_SAVEFILE00_10000001_20120118-091240_o.mpsave"), f("PPSA07642_SAVEFILE00_10000002_20120119-091240_x.mpsave"),
    f("PPSA07642_SAVEFILE0P_10000001_20120118-091249_o.mpsave"), f("PPSA99999_GONE_10000001_20120118-060000_x.mpsave"), f("other.bin")];
  const pc = savesFileGroups(files, new Map([["PPSA07642", "Second Game"]]));
  same("the games of this PC", pc.games.map(g => [g.tid, g.name, g.copies]), [["PPSA07642", "Second Game", 3], ["PPSA99999", "", 1]]);
  same("their saves", pc.games[0].saves.map(s => [s.dir, s.files.map(x => x.name.slice(30, 45))]),
    [["SAVEFILE00", ["20120119-091240", "20120118-091240"]], ["SAVEFILE0P", ["20120118-091249"]]]);
  same("the other files", pc.other.map(x => x.name), ["other.bin"]);
  // the same game of another region: a name that differs a little at its end ("Part I", "Parte I"); never a sequel
  // (a name that only goes on) nor another game
  for (const [x, y, want] of [["The Game™ Part I", "The Game™ Parte I", true], ["The Game", "THE GAME", true], ["Trails through Daybreak", "Trails through Daybreak II", false],
    ["Hades", "Hades II", false], ["The Game Part I", "Other Thing", false], ["", "The Game", false], ["Saved data", "Save Data", false]]) {
    same("related " + x + " / " + y, savesRelatedNames(x, y), want);
  }
  // the games the Restore dialog offers at first: the backup's own and the ones that look like it; the rest only when asked
  const ru = [{ uid: "10000001", saves: [save("PPSA07642", "SAVEFILE00", "The Game Parte I", "Save 1"), save("PPSA03396", "SAVEFILE00", "The Game Part I", "Save 1"),
    save("PPSA44444", "SAVEFILE00", "Other Thing", "x"), save("PPSA55555", "DATA", "", ""), save("PPSA66666", "SAVEFILE00", "", "")] }];
  const rnames = savesNames(ru, new Map());
  const open = savesSlotOf("PPSA07642_SAVEFILE00_10000001_20261209-101500_o.mpsave");
  const allGames = savesRestoreGames(ru, open);
  same("all the games", allGames.map(g => g[0]), ["PPSA07642", "PPSA03396", "PPSA44444", "PPSA55555", "PPSA66666"]);
  // PPSA66666 has no name but a save of the same name: it may be the same game
  same("the related games", savesRelatedGames(allGames, open, rnames, ru).map(g => g[0]), ["PPSA07642", "PPSA03396", "PPSA66666"]);
  // a name the saves give ("Saved data") is shared by games that have nothing else alike: it relates two games only
  // with a save of the same name; the console's own names need no more
  const gen = [{ uid: "10000001", saves: [save("PPSA07642", "SAVEFILE00", "Saved data", ""), save("PPSA11111", "DATA", "Saved data", ""),
    save("PPSA22222", "SAVEFILE00", "Saved data", ""), save("PPSA33333", "slot", "", "")] }];
  const genGames = savesRestoreGames(gen, open);
  same("generic names", savesRelatedGames(genGames, open, savesNames(gen, new Map()), gen).map(g => g[0]), ["PPSA07642", "PPSA22222"]);
  const sure = new Map([["PPSA07642", "The Game Parte I"], ["PPSA33333", "The Game Part I"], ["PPSA11111", "Other"]]);
  same("the console's names", savesRelatedGames(genGames, open, savesNames(gen, sure), gen, sure).map(g => g[0]), ["PPSA07642", "PPSA33333"]);
  // the concept of the table of titles settles it where both games have one: the same concept is the same game
  // whatever their names, and another concept is another game even with a save of the same name
  const concepts = { PPSA07642: { concept: "7" }, PPSA44444: { concept: "7" }, PPSA03396: { concept: "8" }, PPSA55555: { name: "x" } };
  same("related by concept", savesRelatedGames(allGames, open, rnames, ru, null, concepts).map(g => g[0]), ["PPSA07642", "PPSA44444", "PPSA66666"]);
  const first = savesRestoreChoice(allGames, open, savesRelatedGames(allGames, open, rnames, ru));
  same("the dialog's games", [first.items.map(g => g[0]), first.value], [["PPSA07642", "PPSA03396", "PPSA66666", "*"], "PPSA07642"]);
  // nothing left out: no "other games" line
  same("no other games line", savesRestoreChoice(allGames, open, allGames).items.map(g => g[0]), allGames.map(g => g[0]));
  // a game's backups as one: the newest of each save that has one. Never an automatic one: that is what a restore
  // wrote over, and taking it would undo the restore
  same("the newest of each save", savesGroupNewest(second).map(x => x.name),
    ["PPSA07642_SAVEFILE00_10000001_20120118-091240_o.mpsave", "PPSA07642_SAVEFILE0P_10000001_20120118-091249_o.mpsave"]);
  const autoOnly = { tid: "PPSA1", saves: [{ save: { dir: "A" }, backups: [b("PPSA00001_A_10000001_20120118-091633_x.mpsave", 9, "auto")] }] };
  same("no group of automatic backups", savesGroupNewest(autoOnly), []);
  // restoring a whole game: for each save, its newest backup that may go into the save of the same name of the target.
  // Into its own saves an exact backup goes; into another game's only one for another user, and only the saves it has.
  const gu = [{ uid: "10000001", saves: [save("PPSA07642", "SAVEFILE00", "Second Game", "Save 1"), save("PPSA07642", "SAVEFILE0P", "Second Game", "Profile"),
    save("PPSA03396", "SAVEFILE00", "Second Game US", "Save 1")] }];
  same("a whole game into itself", savesRestoreAllPlan(second, gu, "PPSA07642", "10000001").map(x => [x.dir, x.backup.name.slice(-20)]),
    [["SAVEFILE00", "0118-091240_o.mpsave"], ["SAVEFILE0P", "0118-091249_o.mpsave"]]);
  // an exact backup the user made goes into its own save before an older one
  const exact = { tid: "PPSA07642", saves: [{ save: { dir: "SAVEFILE00" }, backups: [b("PPSA07642_SAVEFILE00_10000001_20120118-091633_x.mpsave", 9, "auto"),
    b("PPSA07642_SAVEFILE00_10000001_20120118-091500_x.mpsave", 8), b("PPSA07642_SAVEFILE00_10000001_20120118-091240_o.mpsave", 7)] }] };
  same("the user's exact backup into its own save", savesRestoreAllPlan(exact, gu, "PPSA07642", "10000001").map(x => x.backup.name.slice(-20)), ["0118-091500_x.mpsave"]);
  same("and the open one into another game", savesRestoreAllPlan(exact, gu, "PPSA03396", "10000001").map(x => x.backup.name.slice(-20)), ["0118-091240_o.mpsave"]);
  same("a whole game into another", savesRestoreAllPlan(second, gu, "PPSA03396", "10000001").map(x => [x.dir, x.backup.name.slice(-20)]),
    [["SAVEFILE00", "0118-091240_o.mpsave"]]);
  same("a whole game into one with no save", savesRestoreAllPlan(second, gu, "PPSA44444", "10000001"), []);

  // a group's zip: its game, its user and when; and its name, by this PC's clock
  same("a zip's name", [savesZipSlot("PPSA07642_10000001_20261209-101500.zip").tid, savesZipSlot("PPSA07642_10000001_20261209-101500.zip").uid,
    savesZipSlot("x.zip"), savesZipSlot("PPSA07642_SAVEFILE00_10000001_20120118-091240_o.mpsave")], ["PPSA07642", "10000001", null, null]);
  same("the name of a new zip", savesZipFileName("PPSA07642", "10000001", new Date(2026, 11, 9, 7, 5, 3)), "PPSA07642_10000001_20261209-070503.zip");
  // on this PC a zip goes with its game, before its saves
  const withZip = savesFileGroups([...files, f("PPSA07642_10000001_20261209-101500.zip"), f("PPSA88888_10000001_20261209-101500.zip")], new Map());
  same("the zips of this PC", withZip.games.map(g => [g.tid, g.zips.map(z => z.name), g.copies]),
    [["PPSA07642", ["PPSA07642_10000001_20261209-101500.zip"], 3], ["PPSA88888", ["PPSA88888_10000001_20261209-101500.zip"], 0], ["PPSA99999", [], 1]]);
  // The list of games beside the detail: one line for each game with saves on the console or backups on this PC,
  // the installed ones (those the console tells of) first, by name; then the others; then what belongs to no game.
  const sideTold = { PPSA07642: { name: "Second Game", region: "EU" }, PPSA06732: { name: "Third Game", region: "US" } };
  const sidePc = savesFileGroups([f("PPSA07642_SAVEFILE00_10000001_20120118-091240_o.mpsave"), f("PPSA07642_10000001_20261209-101500.zip"),
    f("PPSA99999_GONE_10000001_20120118-060000_x.mpsave"), f("other.bin")], new Map());
  const side = savesSideList(groups, sidePc, sideTold);
  same("the games beside", side.map(g => [g.tid, g.name, g.region, g.saves, g.copies, g.files, g.installed]), [
    ["PPSA07642", "Second Game", "EU", 2, 3, 2, true], ["PPSA06732", "Third Game", "US", 1, 0, 0, true],
    ["CUSA11260", "FIRST GAME", "", 2, 0, 0, false], ["PPSA50000", "", "", 2, 0, 0, false], ["PPSA99999", "", "", 0, 0, 1, false],
    ["*loose", "", "", 0, 4, 0, false], ["*other", "", "", 0, 0, 1, false]]);
  // a game the console does not tell of takes its region from the table of titles; it is still not installed
  const sideMore = savesSideList(groups, sidePc, sideTold, { PPSA50000: { name: "x", region: "JP" }, PPSA07642: { region: "US" } });
  same("regions from the table", sideMore.filter(g => g.tid === "PPSA50000" || g.tid === "PPSA07642").map(g => [g.tid, g.region, g.installed]),
    [["PPSA07642", "EU", true], ["PPSA50000", "JP", false]]);
  // how many copies a game has, as its page counts them (a copy of several files is one, the automatic ones are none)
  same("the copies counted", side.map(g => g.all), [2, 0, 0, 0, 1, 4, 1]);
  // the search: by name or by title id, whatever the capitals and the accents; what belongs to no game only with no search
  const tids = (q, kind) => savesSideShown(side, q, kind).map(g => g.tid);
  same("no search", tids("", "all"), side.map(g => g.tid));
  same("search by name", tids("  second ", "all"), ["PPSA07642"]);
  same("search by name, accents", tids("sécond gáme", "all"), ["PPSA07642"]);
  same("search by title id", tids("ppsa0", "all"), ["PPSA07642", "PPSA06732"]);
  same("search by digits", tids("11260", "all"), ["CUSA11260"]);
  same("search with no match", tids("zzz", "all"), []);
  same("games with backups", tids("", "copies"), ["PPSA07642", "PPSA99999", "*loose", "*other"]);
  same("PS5 games", tids("", "ps5"), ["PPSA07642", "PPSA06732", "PPSA50000", "PPSA99999"]);
  same("PS4 games", tids("", "ps4"), ["CUSA11260"]);
  same("PS4 games by name", tids("first", "ps4"), ["CUSA11260"]);
  // the game shown: the one chosen while it is in the list, else the first
  same("the game chosen", [savesPick(side, "PPSA06732"), savesPick(side, "PPSA00000"), savesPick([], "PPSA06732")], ["PPSA06732", "PPSA07642", ""]);
  // a save's backups: the user's own apart from the automatic ones
  const split = savesSplitBackups(second.saves[0].backups);
  same("own and automatic backups", [split.own.map(x => x.name.slice(-20)), split.auto.map(x => x.name.slice(-20))], [["0118-091240_o.mpsave"], ["0118-091633_x.mpsave"]]);
  // A game's backups as the user made them: the backups of its saves made one after another (a profile, a save, an
  // autosave) are one backup of the game. Same kind, each within a few minutes of the one before, each save once;
  // the newest first; never an automatic one.
  const setGame = { tid: "PPSA07642", saves: [
    { save: { dir: "SAVEFILE00" }, label: "Save 1", backups: [b("PPSA07642_SAVEFILE00_10000001_20120118-104550_x.mpsave", 5000, "auto"),
      b("PPSA07642_SAVEFILE00_10000001_20120118-091240_o.mpsave", 1000), b("PPSA07642_SAVEFILE00_10000001_20120118-004003_o.mpsave", 400),
      b("PPSA07642_SAVEFILE00_10000001_20120118-003955_x.mpsave", 390)] },
    { save: { dir: "SAVEFILE0A" }, label: "Autosave", backups: [b("PPSA07642_SAVEFILE0A_10000001_20120118-091246_o.mpsave", 1006),
      b("PPSA07642_SAVEFILE0A_10000001_20120118-004010_o.mpsave", 410)] },
    { save: { dir: "SAVEFILE0P" }, label: "Profile", backups: [b("PPSA07642_SAVEFILE0P_10000001_20120118-091249_o.mpsave", 1009),
      b("PPSA07642_SAVEFILE0P_10000001_20120118-091300_o.mpsave", 1020)] },
    { save: { dir: "SAVEFILE01" }, label: "Save 2", backups: [] },
  ] };
  const sets = savesSets(setGame);
  same("the backups of a game", sets.map(x => [x.kind, x.mtime, x.size, x.items.map(i => i.dir + ":" + i.label)]), [
    // the profile copied again 11 s later is a backup of its own: a set has each save once
    ["o", 1020, 5, ["SAVEFILE0P:Profile"]],
    ["o", 1009, 15, ["SAVEFILE00:Save 1", "SAVEFILE0A:Autosave", "SAVEFILE0P:Profile"]],
    ["o", 410, 10, ["SAVEFILE00:Save 1", "SAVEFILE0A:Autosave"]],
    // another kind is another backup, however close
    ["x", 390, 5, ["SAVEFILE00:Save 1"]]]);
  same("a game with no backups", savesSets({ tid: "PPSA1", saves: [{ save: { dir: "A" }, label: "A", backups: [] }] }), []);
  // restoring one of them: each of its backups into the save of the same name of the target, those that may go there
  const setPlan = (set, tid) => savesPlanFor(set.items.map(i => i.backup), gu, tid, "10000001").map(x => x.dir);
  same("a backup of the game into itself", setPlan(sets[1], "PPSA07642"), ["SAVEFILE00", "SAVEFILE0P"]);
  same("a backup of the game into another region's", setPlan(sets[1], "PPSA03396"), ["SAVEFILE00"]);
  same("an exact backup into another game", setPlan(sets[3], "PPSA03396"), []);
  // The same game of another region, to show its backups on a game's own page: the table's concept settles it where
  // both have one; else two names the console or the table gives that look alike. Never a name read from the saves.
  const sgNames = new Map([["PPSA1", "The Game Part I"], ["PPSA2", "The Game Parte I"], ["PPSA3", "The Game Part I"], ["PPSA4", "Saved data"], ["PPSA5", "Saved data"]]);
  const sgKnown = new Map([["PPSA1", "The Game Part I"], ["PPSA2", "The Game Parte I"]]);
  const sgTitles = { PPSA1: { concept: "7" }, PPSA3: { concept: "9" }, PPSA6: { concept: "7" } };
  same("the same game", [savesSameGame("PPSA1", "PPSA6", sgNames, sgKnown, sgTitles), savesSameGame("PPSA1", "PPSA3", sgNames, sgKnown, sgTitles),
    savesSameGame("PPSA1", "PPSA2", sgNames, sgKnown, sgTitles), savesSameGame("PPSA4", "PPSA5", sgNames, sgKnown, sgTitles),
    savesSameGame("PPSA1", "PPSA1", sgNames, sgKnown, sgTitles)], [true, false, true, false, false]);
  // the Restore of a whole game opens on the game it was asked from, when that one may take it
  same("opens on the game asked", [savesRestoreChoice(allGames, open, allGames, "PPSA03396").value, savesRestoreChoice(allGames, open, allGames, "PPSA99999").value,
    savesRestoreChoice(allGames, open, allGames).value], ["PPSA03396", "PPSA07642", "PPSA07642"]);
  // A game's copies, wherever they are, as one list: a backup of the game on the console and the same files on this
  // PC (loose, or inside a zip) are one copy, on both; files only on this PC are copies of their own. The newest first.
  const pf = (name, names) => ({ name, path: "/s/" + name, size: 7, mtime: 1, names });
  const acFiles = savesFileGroups([
    pf("PPSA07642_SAVEFILE00_10000001_20120118-091240_o.mpsave"),                       // of the console's copy of 09:12
    pf("PPSA07642_10000001_20261209-101500.zip", ["PPSA07642_SAVEFILE00_10000001_20120118-004003_o.mpsave", "PPSA07642_SAVEFILE0A_10000001_20120118-004010_o.mpsave"]),
    pf("PPSA07642_SAVEFILE00_2a2b2c2d_20120101-100000_o.mpsave"), pf("PPSA07642_SAVEFILE0P_2a2b2c2d_20120101-100005_o.mpsave"),   // a friend's, only here
    pf("PPSA07642_2a2b2c2d_20261201-101500.zip", ["PPSA07642_SAVEFILE00_2a2b2c2d_20111231-100000_x.mpsave"]),                     // a zip only here
  ], new Map()).games[0];
  const copies = savesAllCopies(setGame, acFiles);
  // a copy the console has is shown by the time in its files' names, not by when the console got them
  same("when a copy was made", copies.filter(c => c.console).every(c => c.named === Math.max(...c.backups.map(b => savesSlotOf(b.name).secs))), true);
  // when: the console's own time of a copy it has (its clock, as its saves' times), the time in the names for one only here
  same("the copies of a game", copies.map(c => [c.kind, c.uid, c.console, c.pc, c.items.map(i => i.dir).join("+"), c.loose.length, c.zips.length, c.secs]), [
    ["o", "2a2b2c2d", false, true, "SAVEFILE00+SAVEFILE0P", 2, 0, Date.UTC(2012, 0, 1, 10, 0, 5) / 1000],
    ["x", "2a2b2c2d", false, true, "SAVEFILE00", 0, 1, Date.UTC(2011, 11, 31, 10, 0, 0) / 1000],
    ["o", "10000001", true, false, "SAVEFILE0P", 0, 0, 1020],
    // one of its three files is here: the copy is not on this PC (it would be thought safe here)
    ["o", "10000001", true, false, "SAVEFILE00+SAVEFILE0A+SAVEFILE0P", 1, 0, 1009],
    ["o", "10000001", true, true, "SAVEFILE00+SAVEFILE0A", 0, 1, 410],
    ["x", "10000001", true, false, "SAVEFILE00", 0, 0, 390]]);
  same("their names", [copies[3].items.map(i => i.label), copies[0].items.map(i => i.label)], [["Save 1", "Autosave", "Profile"], ["Save 1", "Profile"]]);
  same("what the console has of a copy", [copies[3].backups.length, copies[0].backups.length], [3, 0]);
  // a game only on this PC, and one only on the console
  same("copies only on this PC", savesAllCopies(null, acFiles).map(c => [c.console, c.pc, c.items.length]), [[false, true, 1], [false, true, 2], [false, true, 2], [false, true, 1]]);
  same("copies only on the console", savesAllCopies(setGame, null).map(c => [c.console, c.pc]), [[true, false], [true, false], [true, false], [true, false]]);
  same("no copies", savesAllCopies(null, null), []);
  // a zip taken apart: its files and the zip are one copy, not two
  const apart = savesFileGroups([pf("PPSA07642_SAVEFILE00_2a2b2c2d_20120101-100000_o.mpsave"), pf("PPSA07642_SAVEFILE0P_2a2b2c2d_20120101-100005_o.mpsave"),
    pf("PPSA07642_2a2b2c2d_20261201-101500.zip", ["PPSA07642_SAVEFILE00_2a2b2c2d_20120101-100000_o.mpsave", "PPSA07642_SAVEFILE0P_2a2b2c2d_20120101-100005_o.mpsave"])], new Map()).games[0];
  same("a zip and its files", savesAllCopies(null, apart).map(c => [c.items.length, c.loose.length, c.zips.length, c.pc]), [[2, 2, 1, true]]);

  // The end of a console job, as its list says it: over when no job is at work and what it did last is another
  // thing than before; a console that started again (nothing done last, or the same as before) is not over
  const jobData = (job, seq) => ({ job, last: seq == null ? null : { seq, end: "done" } });
  same("a job's end", [savesJobOver(jobData(null, 5), 4), savesJobOver(jobData({ stage: "pack" }, 5), 4), savesJobOver(jobData(null, 4), 4),
    savesJobOver(jobData(null, null), 4), savesJobOver(jobData(null, 1), undefined), savesJobOver(null, 4)].map(x => (x ? x.seq : null)), [5, null, null, null, 1, null]);
  // the backups a chain made, found again in a fresh list by their names (never by when they were made)
  const fresh = [b("PPSA07642_SAVEFILE00_10000001_20120118-091240_o.mpsave", 1), b("PPSA07642_SAVEFILE0P_10000001_20120118-091249_o.mpsave", 2), b("x_o.mpsave", 3)];
  same("the backups just made", [savesMade(fresh, ["PPSA07642_SAVEFILE0P_10000001_20120118-091249_o.mpsave", "PPSA07642_SAVEFILE00_10000001_20120118-091240_o.mpsave"]).map(x => x.mtime),
    savesMade(fresh, ["gone_o.mpsave", "PPSA07642_SAVEFILE00_10000001_20120118-091240_o.mpsave"]), savesMade(fresh, [])], [[1, 2], null, null]);

  // Undo: what the last restore wrote over, the automatic backups made together last; none when there are none
  const undoGame = { tid: "PPSA07642", saves: [
    { save: { dir: "SAVEFILE00" }, label: "Save 1", backups: [b("PPSA07642_SAVEFILE00_10000001_20120118-110411_x.mpsave", 5000, "auto"),
      b("PPSA07642_SAVEFILE00_10000001_20120118-104550_x.mpsave", 4000, "auto"), b("PPSA07642_SAVEFILE00_10000001_20120118-091240_o.mpsave", 1000)] },
    { save: { dir: "SAVEFILE0P" }, label: "Profile", backups: [b("PPSA07642_SAVEFILE0P_10000001_20120118-110413_x.mpsave", 5002, "auto")] }] };
  const undo = savesUndo(undoGame);
  same("what Undo puts back", [undo.mtime, undo.backups.map(x => x.name.slice(-20))], [5002, ["0118-110411_x.mpsave", "0118-110413_x.mpsave"]]);
  same("nothing to undo", savesUndo(setGame.saves.length ? { tid: "P", saves: [{ save: { dir: "A" }, label: "A", backups: [b("PPSA00001_A_10000001_20120118-091240_o.mpsave", 9)] }] } : null), null);
  return problems.join("\\n");
})()` + "`" + `, context));
`

// TestPageSavesGroups: the Saves section shows a block for each game, by its name, each save with its own backups
// under it, and the backups of no save apart; this PC's backups go by game and save too.
func TestPageSavesGroups(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node: the page's script cannot be run")
	}
	out, err := exec.Command(node, "-e", savesGroupsChecks, "frontend").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, problem := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if problem != "" {
			t.Error(problem)
		}
	}
}
