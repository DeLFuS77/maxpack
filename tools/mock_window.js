// SPDX-License-Identifier: GPL-3.0-or-later
// Development only: serves the page of the window (gui/frontend) with a stand-in for what the Go
// side gives it, to look at the page in a browser without building the window.
//   node tools/mock_window.js [port]          then open http://127.0.0.1:8765/
// Query parameters of the page:
//   ?system=pt-BR,en    the languages the "system" has (navigator.languages); default the browser's
//   ?lang=ja            a language already chosen in Settings (the Lang setting); default none
//   ?empty=1            no games in the list
//   ?mode=p5z|folder    Convert all to ".p5z (for keeping)" or "Folder for the PS5" (the saved Mode setting); default the .exfat
//   ?exfat=1            the .exfat cases: Details and Verify get an .exfat MaxPack made (2 files of the dump
//                       are not in it) and one of another tool; Convert also gets Lost Signal, whose names
//                       an .exfat cannot hold, and the .pkg; the card of a .p5z can Convert to .exfat; with
//                       ?console=1 the Console tab has an .exfat game, one held by another tool and an image
//                       the console does not play. Estimate, beside Start, and the warning of a file
//                       compressed already (the .ffpfsc and the .pkg) are there in every mode but the folder
//   ?ffpkg=0            an engine that does not write .ffpkg (canFfpkg false): no .ffpkg in To nor in Convert all to,
//                       and every .ffpkg is another tool's; by default the engine writes it, and ?exfat=1 also
//                       has an .ffpkg MaxPack made and one of another tool (?mode=ffpkg: Convert all to .ffpkg)
//   ?ffpfs=0, ?ffpfsc=0 an engine that does not write .ffpfs, or .ffpfsc (canFfpfs, canFfpfsc false): neither in To nor in
//                       Convert all to, and every one of that kind is another tool's; by default the engine writes both, and
//                       ?exfat=1 also has an .ffpfs and an .ffpfsc MaxPack made (in Verify, Details and the Console tab's
//                       library) and the console has one of each. ?mode=ffpfs or ?mode=ffpfsc: Convert all to that, so the
//                       queue of Convert has rows To .ffpfsc (Quiet Tide, an .ffpfsc of another tool, cannot become one: it
//                       stays .exfat); a .p5z made an .ffpfsc keeps its original, and a row To .ffpfsc is not estimated
//   ?runtime=<path>     a libSceAmpr.sprx chosen in Settings (the Runtime setting); default none
//   ?nobuiltin=1        the window could not write the ampr-emu-ng that comes with MaxPack
//   ?delete=1           Settings deletes the originals once checked (?delete=good: for good)
//   ?nobin=1            the originals cannot go to the recycle bin (too big for it)
//   ?space=1            the queue does not fit in its destination
//   ?leftovers=1        a run cut short left two copies apart, offered as the page opens
//   ?low=1              low priority on
//   ?template=<t>       the template of the names (the NameTemplate setting)
//   ?section=rename     the section open at the start (convert, rename, details, settings...)
//   ?threads=24         the threads a measure found (the Threads setting); default all of them
//   ?nodest=1           no destination chosen yet (Measure this PC then measures no disk)
//   ?places=menu,files  the places of MaxPack in the Explorer already there (menu, sendto, files)
//   ?moved=sendto       places there for another copy of MaxPack
//   ?other=1            another program still opens .p5z files
//   ?portable=1         the portable version: Settings › Windows Explorer says it writes nothing
//   ?explorer=none      a system without the Explorer (macOS, Linux): no Windows Explorer in Settings
//   ?opened=1           MaxPack opened by a double click on a .p5z: its card in Details
//   ?handoff=details    a .p5z handed over by another MaxPack a moment after the page opens, as a
//                       double click while the window is open does (or verify, from the menu)
//   ?repair=1           Convert makes repair data (the RepairData setting), at ?percent=10 (5 by default)
//   ?nopar2=1           a build without maxpack-par2: the page offers no repair data, and says why
//   ?verify=1           three .p5z in Verify: one with repair data that verifies, one damaged with repair
//                       data of its own (Verify finds it damaged, then Repair), one with the set of another file
//   ?images=1           the images of ShadowMountPlus and the PS5 packages in Details (.exfat, .ffpkg,
//                       .ffpfsc, .pkg), to see their cards; one more .pkg needs another passcode until
//                       Settings › FPKG passcode has one
//   ?complete=1         Details with what each game says against the file list it carries: a
//                       complete dump, one that lacks three files (Convert warns of it too), one without a
//                       list, one whose list proves its leftovers are not the game's, and a .p5z of each kind;
//                       and, without that list, against the dump tool's (ampr_emu.index): a copy with every
//                       file it wrote, and a damaged one (Convert warns of it too); and a .pkg, complete
//                       against the table its builder made
//   ?dlc=1              Convert with two DLC of Starfall Odyssey (a package with files of its own and a
//                       license-only folder), the same package again and a DLC of a game not in the list;
//                       a game's Add DLC gives two more; Details with a .p5z made with two DLC
//   ?console=1          Settings has a console (an IP address and a pairing code): Send to the console, on
//                       the card of a .p5z and at the end of Convert, asks it for its drives and sends;
//                       ?console=refused: the console refuses the code; the Console tab then lists the library
//                       (E:\) and what the console has
//   ?watch=1            Settings watches D:\incoming: two games of the list arrive in it a moment after the page
//                       opens (one whole, one that lacks files of its list) and Convert takes the whole one
//   ?grow=1             Details with a .p5z that grew twice (by DLC and an update) and one that never did:
//                       Add DLC… ends well, and Update the game… stops because most of the game
//                       changed until Update anyway
//   ?review=1           the reviewer of Details: a .p5z of Lost Signal with a newer dump, a DLC it does not carry and
//                       three missing files next to it (each with its button: Update to 1.004 and Add the DLC start at
//                       once), one with all in order, and a dump of Starfall Odyssey with two DLC and a newer dump next
//                       to it (they go to Convert); Convert has the newer dump of Lost Signal, which offers to update its
//                       .p5z in E:\ instead of compressing it whole
//   ?update=found       Settings looks for new versions (on): MaxPack 1.1.0 is found a moment later, signed, with
//                       its installer checked (Update); ?update=page: found, Update opens its page (macOS,
//                       Linux, portable); ?update=none: this is the latest; ?update=bad: its signature is not
//                       right; ?update=nokey: a build without the key (not available)
//   ?paused=1           Convert starts by itself and its queue pauses a moment later, to see it paused (Pause
//                       and Resume work in any queue of Convert and Verify)
// Start runs a queue made up here: each game packs and verifies in a few seconds (and gets its repair
// data), the games added meanwhile join it, and the card of the end shows; in Verify the damaged
// .p5z fails, and Repair and Add repair data run their own steps. Compare levels and Measure this PC tell made-up
// rows over a few seconds. Settings are kept in memory (they are lost
// when the page is reloaded). Nothing here is part of MaxPack.
"use strict";
const fs = require("fs"), http = require("http"), path = require("path");

const root = path.join(__dirname, "..", "gui", "frontend");
const port = Number(process.argv[2]) || 8765;
const types = { ".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".png": "image/png", ".svg": "image/svg+xml" };

// what runs before the scripts of the page: the system languages asked for, and the Go bindings
const mock = `
(() => {
  const query = new URLSearchParams(location.search);
  if (query.get("system")) {
    const languages = query.get("system").split(",");
    Object.defineProperty(navigator, "languages", { get: () => languages });
    Object.defineProperty(navigator, "language", { get: () => languages[0] });
  }
  // whether the engine writes .ffpkg (Setup's canFfpkg): ?ffpkg=0 says it does not
  const canFfpkg = query.get("ffpkg") !== "0";
  // and .ffpfs and .ffpfsc (canFfpfs, canFfpfsc): ?ffpfs=0 and ?ffpfsc=0 say it does not, each on its own
  const canFfpfs = query.get("ffpfs") !== "0", canFfpfsc = query.get("ffpfsc") !== "0";
  const templates = ["{title} [{id}]", "{title} [{id}] [v{version}]", "{title} [{id}] [{region}] [v{version}]"];
  const settings = { Lang: query.get("lang") || "", Theme: "system", Runtime: query.get("runtime") || "", LastDest: "E:\\\\", Mode: ["folder", "p5z", "ffpkg", "ffpfs", "ffpfsc"].includes(query.get("mode")) ? query.get("mode") : "exfat", Level: 19,
    DeleteOriginals: !!query.get("delete"), DeletePermanently: query.get("delete") === "good", LowPriority: !!query.get("low"), NameTemplate: query.get("template") || templates[0],
    Threads: Number(query.get("threads")) || 0, RepairData: !!query.get("repair"), RepairPercent: Number(query.get("percent")) || 5, KeepLeftovers: false,
    ConsoleIP: query.get("console") ? "192.168.1.20" : "", ConsoleCode: query.get("console") ? "482913" : "", LibraryFolder: query.get("console") ? "E:\\\\" : "",
    WatchOn: !!query.get("watch"), WatchFolder: query.get("watch") ? "D:\\\\incoming" : "", WatchSend: false,
    QuietEnd: false, UpdateCheck: !!query.get("update") };
  if (query.get("nodest")) settings.LastDest = "";
  const builtIn = query.get("nobuiltin") ? {} : { builtInRuntime: "C:\\\\Users\\\\user\\\\AppData\\\\Roaming\\\\MaxPack\\\\ampr-emu-ng\\\\libSceAmpr.sprx", builtInRuntimeVersion: "v0.5.1-maxpack.2" };
  const games = {
    "D:\\\\dumps\\\\Starfall.Odyssey-PPSA10001": { TitleID: "PPSA10001", Name: "Starfall Odyssey", Version: "01.000.010", ContentID: "EP0001-PPSA10001_00-STARFALL00000000", Kind: "folder", OriginalSize: 8390000000, HasZstdRuntime: false, Icon: "", Packed: false },
    "D:\\\\dumps\\\\Iron.Harbor-PPSA10002.exfat": { TitleID: "PPSA10002", Name: "Iron Harbor", Version: "01.000.021", ContentID: "", Kind: "exfat", OriginalSize: 180400000000, HasZstdRuntime: true, Icon: "", Packed: false,
      ImageSize: 185300000000 },
    // a PFS container made by MkPFS, PFSC-compressed, with an exFAT image inside: its file is smaller than the game
    "D:\\\\dumps\\\\Quiet Tide [PPSA10005].ffpfsc": { TitleID: "PPSA10005", Name: "Quiet Tide", Version: "01.000.004", ContentID: "UP0005-PPSA10005_00-QUIETTIDE0000000", Kind: "pfsc", Inner: "exfat", Compressed: true,
      OriginalSize: 52300000000, HasZstdRuntime: false, Icon: "", Packed: false, ImageSize: 37900000000 },
    "D:\\\\dumps\\\\Neon Meridian-PPSA10003": { TitleID: "PPSA10003", Name: "Neon Meridian", Version: "01.000.000", ContentID: "UP0003-PPSA10003_00-NEONMERIDIAN0000", Kind: "folder", OriginalSize: 133590000000, HasZstdRuntime: false, Icon: "", Packed: false },
    "D:\\\\more\\\\Lost Signal-PPSA10004": { TitleID: "PPSA10004", Name: "Lost Signal", Version: "01.000.002", ContentID: "JP0004-PPSA10004_00-LOSTSIGNAL000000", Kind: "folder", OriginalSize: 21400000000, HasZstdRuntime: true, Icon: "", Packed: false },
    // a UFS2 image (ShadowMountPlus's mkufs2.sh)
    "D:\\\\more\\\\Glass Orbit.ffpkg": { TitleID: "PPSA10006", Name: "Glass Orbit", Version: "01.000.000", ContentID: "EP0006-PPSA10006_00-GLASSORBIT000000", Kind: "ufs2", OriginalSize: 14800000000, HasZstdRuntime: false, Icon: "", Packed: false,
      ImageSize: 15400000000 },
    // a PS5 debug package (FPKG), Kraken-compressed: its file is smaller than the game
    "D:\\\\pkgs\\\\Copper Vale-PPSA10007.pkg": { TitleID: "PPSA10007", Name: "Copper Vale", Version: "01.000.003", ContentID: "UP0007-PPSA10007_00-COPPERVALE000000", Kind: "fpkg", Compressed: true,
      OriginalSize: 41200000000, HasZstdRuntime: false, Icon: "", Packed: false, ImageSize: 33800000000 },
  };
  // a package made with another passcode: the engine does not open it until Settings has one
  const locked = "D:\\\\pkgs\\\\Ember Reach-PPSA10008.pkg";
  games[locked] = { TitleID: "PPSA10008", Name: "Ember Reach", Version: "01.000.000", ContentID: "UP0008-PPSA10008_00-EMBERREACH000000", Kind: "fpkg", Compressed: false,
    OriginalSize: 9300000000, HasZstdRuntime: false, Icon: "", Packed: false, ImageSize: 9500000000 };
  const lockedError = () => new Error("info of " + locked + ": exit status 1: " + locked + ": this package was made with another passcode; give it with --passcode");
  // what the engine says of each against the file list it carries
  // (sce_sys/playgo-hash-table.dat): complete, three files missing, no list, leftovers it proves
  // are not the game's
  const counts = (listed, missing, extra, extraBytes, left, leftBytes) => ({ Checkable: true, Reason: "", Source: "playgo", Listed: listed, Present: listed - missing, Missing: missing, SizeMismatch: 0,
    ExtraCount: extra, ExtraBytes: extraBytes, LeftoverCount: left, LeftoverBytes: leftBytes });
  const noList = (left, leftBytes) => ({ Checkable: false, Reason: "no_table", Source: "", Listed: 0, Present: 0, Missing: 0, SizeMismatch: 0, ExtraCount: 0, ExtraBytes: 0, LeftoverCount: left, LeftoverBytes: leftBytes });
  // against the dump tool's list: every file it wrote, or a copy that lacks some and has one cut short
  const dumpList = (listed, missing, other, extra, extraBytes) => ({ Checkable: true, Reason: "", Source: "dump_index", Listed: listed, Present: listed - missing - other,
    Missing: missing, SizeMismatch: other, ExtraCount: extra, ExtraBytes: extraBytes, LeftoverCount: 0, LeftoverBytes: 0 });
  games["D:\\\\dumps\\\\Starfall.Odyssey-PPSA10001"].Completeness = counts(2165, 0, 0, 0, 0, 0);
  games["D:\\\\dumps\\\\Iron.Harbor-PPSA10002.exfat"].Completeness = counts(5120, 3, 2, 41000, 0, 0);
  games["D:\\\\dumps\\\\Neon Meridian-PPSA10003"].Completeness = noList(12, 3300000000);
  games["D:\\\\more\\\\Lost Signal-PPSA10004"].Completeness = counts(1880, 0, 15, 2900000000, 14, 2890000000);
  games["D:\\\\dumps\\\\Quiet Tide [PPSA10005].ffpfsc"].Completeness = dumpList(955, 0, 0, 1, 3759);
  games["D:\\\\more\\\\Glass Orbit.ffpkg"].Completeness = dumpList(2023, 2, 1, 0, 0);
  // a package carries the table its builder made of its own files: the engine says so (#11)
  games["D:\\\\pkgs\\\\Copper Vale-PPSA10007.pkg"].Completeness = Object.assign(counts(3410, 0, 0, 0, 0, 0), { TableRebuilt: true });
  const first = Object.keys(games).slice(0, 4);
  const imagesShown = Object.keys(games).filter(file => /\\.(exfat|ffpkg|ffpfs|ffpfsc|pkg)$/i.test(file));
  // the .p5z of Verify (?verify=1): good, damaged, and one with the set of another file next to it
  const good = "E:\\\\Starfall Odyssey [PPSA10001].p5z", damaged = "E:\\\\Iron Harbor [PPSA10002].p5z", foreign = "E:\\\\Neon Meridian [PPSA10003].p5z";
  const repairs = {};
  const ownSet = size => { const bs = Math.ceil(size / 4000 / 4096) * 4096, blocks = Math.round(Math.ceil(size / bs) * (settings.RepairPercent || 5) / 100);
    return { state: "match", percent: settings.RepairPercent || 5, blocks, blockSize: bs, capacity: blocks * bs, bytes: blocks * (bs + 68) + 400000 }; };
  repairs[good] = ownSet(3618000000);
  repairs[damaged] = ownSet(74400000000);
  repairs[foreign] = { state: "other", percent: 0, blocks: 0, blockSize: 0, capacity: 0, bytes: 0 };
  const listOf = { [good]: counts(2165, 0, 0, 0, 0, 0), [damaged]: counts(5120, 3, 2, 41000, 0, 0), [foreign]: noList(0, 0) };
  let broken = true;
  // a .p5z, for Details, Verify and Convert
  const p5z = "E:\\\\Starfall Odyssey [PPSA10001].p5z";
  games[p5z] = { TitleID: "PPSA10001", Name: "Starfall Odyssey", Version: "01.000.010", ContentID: "EP0001-PPSA10001_00-STARFALL00000000", Kind: "p5z", OriginalSize: 8390000000, HasZstdRuntime: true, Icon: "", Packed: true,
    InstallSize: 412000000, P5zSize: 3618000000, Files: 2165, PackedFiles: 2119, Volumes: 2, HasRuntime: true };
  games[damaged] = { TitleID: "PPSA10002", Name: "Iron Harbor", Version: "01.000.021", ContentID: "", Kind: "p5z", OriginalSize: 180400000000, HasZstdRuntime: true, Icon: "", Packed: true,
    InstallSize: 9100000000, P5zSize: 74400000000, Files: 5120, PackedFiles: 5011, Volumes: 19, HasRuntime: true };
  games[foreign] = { TitleID: "PPSA10003", Name: "Neon Meridian", Version: "01.000.000", ContentID: "UP0003-PPSA10003_00-NEONMERIDIAN0000", Kind: "p5z", OriginalSize: 133590000000, HasZstdRuntime: true, Icon: "", Packed: true,
    InstallSize: 6400000000, P5zSize: 61000000000, Files: 3811, PackedFiles: 3770, Volumes: 15, HasRuntime: true };
  for (const file of [good, damaged, foreign]) games[file].Completeness = listOf[file];
  // an .exfat MaxPack made (maxpack.sums: two files of the dump are not in it, as its own took their place) and one
  // another tool made (no maxpack.sums: it cannot be verified, but it can be sent)
  const mpExfat = "E:\\\\Copper Vale [PPSA01234].exfat", otherExfat = "E:\\\\Copper Vale other [PPSA01234].exfat";
  games[mpExfat] = { TitleID: "PPSA01234", Name: "Copper Vale", Version: "01.000.000", ContentID: "UP0123-PPSA01234_00-COPPERVALE000000", Kind: "exfat", OriginalSize: 41200000000, HasZstdRuntime: true,
    Icon: "", Packed: true, MaxpackImage: true, NotStored: 2, ImageSize: 24100000000, InstallSize: 9100000000, Files: 2210, PackedFiles: 2160, Volumes: 0, HasRuntime: true, Completeness: noList(0, 0) };
  games[otherExfat] = { TitleID: "PPSA01234", Name: "Copper Vale", Version: "01.000.000", ContentID: "UP0123-PPSA01234_00-COPPERVALE000000", Kind: "exfat", OriginalSize: 41200000000, HasZstdRuntime: true,
    Icon: "", Packed: false, MaxpackImage: false, NotStored: 0, ImageSize: 41500000000, Completeness: noList(0, 0) };
  // an .ffpkg MaxPack made (the same maxpack.sums) and one another tool made
  const mpFfpkg = "E:\\\\Copper Vale [PPSA01234].ffpkg", otherFfpkg = "E:\\\\Copper Vale other [PPSA01234].ffpkg";
  games[mpFfpkg] = Object.assign({}, games[mpExfat], { Kind: "ufs2", ImageSize: 24300000000 });
  games[otherFfpkg] = Object.assign({}, games[otherExfat], { Kind: "ufs2", ImageSize: 41600000000 });
  // an .ffpfs MaxPack made (the same maxpack.sums, so the same two files of the dump are not in it: it cannot become an
  // .ffpfsc) and an .ffpfsc MaxPack made (every file of the dump, compressed with zlib, in an .ffpfs inside it)
  const mpFfpfs = "E:\\\\Copper Vale [PPSA01234].ffpfs", mpFfpfsc = "E:\\\\Copper Vale [PPSA01234].ffpfsc";
  games[mpFfpfs] = Object.assign({}, games[mpExfat], { Kind: "pfs", ImageSize: 24000000000 });
  games[mpFfpfsc] = Object.assign({}, games[mpExfat], { Kind: "pfsc", Inner: "pfs", Compressed: true, NotStored: 0, ImageSize: 30200000000,
    InstallSize: 0, PackedFiles: 0, HasRuntime: false });
  // DLC (?dlc=1): of Starfall Odyssey, the same package once more, one of a game not in the list, two
  // more of Lost Signal for its Add DLC, and a .p5z made with two
  const dlc = (id, cid, name, data, kind, size) => ({ TitleID: id, Name: name, Version: "01.000.000", ContentID: cid, Kind: kind, OriginalSize: size, HasZstdRuntime: false,
    Icon: "", Packed: false, Content: "dlc", DLCData: data, DLC: [], ImageSize: kind === "fpkg" ? Math.round(size * 0.9) : 0 });
  const dlcShown = ["D:\\\\dlc\\\\Starfall Odyssey - Bonus Pack.pkg", "D:\\\\dlc\\\\Starfall Odyssey - Season Pass", "D:\\\\dlc\\\\copy\\\\Starfall Odyssey - Bonus Pack.pkg",
    "D:\\\\dlc\\\\Harbor Lights Expansion.pkg", "D:\\\\dlc\\\\Starfall Odyssey - Hand Made"];
  games[dlcShown[0]] = dlc("PPSA10001", "EP0001-PPSA10001_00-STARFALLBONUS001", "Starfall Odyssey: Bonus Pack", true, "fpkg", 2140000000);
  games[dlcShown[1]] = dlc("PPSA10001", "EP0001-PPSA10001_00-STARFALLSEASON01", "Starfall Odyssey: Season Pass", false, "folder", 48000);
  games[dlcShown[2]] = Object.assign({}, games[dlcShown[0]]);
  games[dlcShown[3]] = dlc("PPSA10009", "EP0009-PPSA10009_00-HARBORLIGHTS0001", "Harbor Lights Expansion", true, "fpkg", 5300000000);
  // a hand-made DLC folder whose param.json gives no content ID dlc_emu takes: an error of its own row
  games[dlcShown[4]] = dlc("PPSA10001", "", "Starfall Odyssey: Hand Made", true, "folder", 12000000);
  const dlcChosen = ["D:\\\\dlc\\\\Lost Signal - Chapter Two.pkg", "D:\\\\dlc\\\\Lost Signal - Soundtrack.pkg"];
  games[dlcChosen[0]] = dlc("PPSA10004", "JP0004-PPSA10004_00-LOSTSIGNALCHAP02", "Lost Signal: Chapter Two", true, "fpkg", 3900000000);
  games[dlcChosen[1]] = dlc("PPSA10004", "JP0004-PPSA10004_00-LOSTSIGNALMUSIC1", "Lost Signal: Soundtrack", false, "fpkg", 61000);
  const p5zDlc = "E:\\\\Starfall Odyssey [PPSA10001] with DLC.p5z";
  games[p5zDlc] = Object.assign({}, games[p5z], { OriginalSize: 10530000000, P5zSize: 5210000000, Files: 2299,
    DLC: [{ ContentID: "EP0001-PPSA10001_00-STARFALLBONUS001", Data: true, Folder: "addcont0", Size: 2140000000 },
      { ContentID: "EP0001-PPSA10001_00-STARFALLSEASON01", Data: false, Folder: "", Size: 0 }] });
  // a .p5z that grew (?grow=1): DLC added to it, then an update
  const p5zGrown = "E:\\\\Lost Signal [PPSA10004].p5z";
  games[p5zGrown] = { TitleID: "PPSA10004", Name: "Lost Signal", Version: "01.002.000", ContentID: "JP0004-PPSA10004_00-LOSTSIGNAL000000", Kind: "p5z", OriginalSize: 41200000000,
    HasZstdRuntime: true, Icon: "", Packed: true, InstallSize: 19400000000, P5zSize: 20100000000, Files: 3120, PackedFiles: 3075, Volumes: 6, HasRuntime: true,
    Grown: 2, UnusedBytes: 412000000, DLC: [{ ContentID: "JP0004-PPSA10004_00-LOSTSIGNALCHAP02", Data: true, Folder: "addcont0", Size: 3900000000 }] };
  // the reviewer (?review=1): what the window finds next to each game of Details (jobs.Review), and the .p5z of Lost
  // Signal a newer dump of it updates (jobs.UpdateTarget)
  const reviewP5z = "E:\\\\Lost Signal [PPSA10004] [+1 DLC].p5z", reviewFine = "E:\\\\Copper Vale [PPSA01234].p5z", reviewDump = "D:\\\\dumps\\\\Starfall.Odyssey-PPSA10001";
  const reviewNewer = "E:\\\\Lost Signal v1.004", reviewDumpNewer = "D:\\\\dumps\\\\Starfall.Odyssey-PPSA10001 v1.020";
  games[reviewP5z] = Object.assign({}, games[p5zGrown], { Grown: 0, UnusedBytes: 0, Completeness: counts(3120, 3, 0, 0, 0, 0) });
  games[reviewFine] = Object.assign({}, games[p5z], { TitleID: "PPSA01234", Name: "Copper Vale", Version: "01.000.000", ContentID: "UP0123-PPSA01234_00-COPPERVALE000000" });
  games[reviewNewer] = { TitleID: "PPSA10004", Name: "Lost Signal", Version: "01.004.000", ContentID: "JP0004-PPSA10004_00-LOSTSIGNAL000000", Kind: "folder", OriginalSize: 41900000000,
    HasZstdRuntime: true, Icon: "", Packed: false };
  const reviews = {
    [reviewP5z]: [{ code: "newer_version", paths: [reviewNewer], version: "01.004.000" }, { code: "missing_dlc", paths: [dlcChosen[1]], count: 1 },
      { code: "missing_files", missing: 3, listed: 3120 }, { code: "carries_dlc", count: 1 }],
    [reviewDump]: [{ code: "newer_version", paths: [reviewDumpNewer], version: "01.020.000" }, { code: "missing_dlc", paths: [dlcShown[0], dlcShown[1]], count: 2 }],
  };
  const completeShown = ["D:\\\\dumps\\\\Starfall.Odyssey-PPSA10001", "D:\\\\dumps\\\\Iron.Harbor-PPSA10002.exfat", "D:\\\\dumps\\\\Neon Meridian-PPSA10003",
    "D:\\\\more\\\\Lost Signal-PPSA10004", "D:\\\\dumps\\\\Quiet Tide [PPSA10005].ffpfsc", "D:\\\\more\\\\Glass Orbit.ffpkg",
    "D:\\\\pkgs\\\\Copper Vale-PPSA10007.pkg", good, damaged, foreign];
  // MaxPack in the Explorer: each place "" (not there), "here" or "moved"
  const listed = name => (query.get(name) || "").split(",");
  const explorer = { available: query.get("explorer") !== "none", menu: "", sendTo: "", files: "", filesOther: !!query.get("other") };
  for (const [place, field] of [["menu", "menu"], ["sendto", "sendTo"], ["files", "files"]]) {
    if (listed("places").includes(place)) explorer[field] = "here";
    if (listed("moved").includes(place)) explorer[field] = "moved";
  }
  if (!explorer.available) Object.assign(explorer, { menu: "", sendTo: "", files: "", filesOther: false });
  const handoff = query.get("handoff") === "verify" ? "verify" : "details";
  if (query.get("handoff")) setTimeout(() => emit("files:add", { convert: [], verify: handoff === "verify" ? [p5z] : [], details: handoff === "details" ? [p5z] : [], show: handoff }), 1500);
  // the events of the window, and a queue made up: each game packs, verifies and ends well
  const handlers = {};
  const emit = (event, data) => (handlers[event] || []).forEach(handler => handler(data));
  window.runtime = { EventsOn: (event, handler) => { (handlers[event] = handlers[event] || []).push(handler); }, OnFileDrop: () => {} };
  let queue = null;
  const region = item => ({ UP: "USA", EP: "EUR", JP: "JPN", HP: "ASIA", KP: "KOR" })[(item.ContentID || "").slice(0, 2)] || "";
  const nameOf = (item, template) => {
    const values = { title: item.Name, id: item.TitleID, version: item.Version, region: region(item) };
    template = template.replace(/\\s*\\[[^\\[\\]]*\\]/g, group => (group.match(/\\{(\\w+)\\}/g) || []).some(p => values[p.slice(1, -1)]) || !/\\{/.test(group) ? group : "");
    return template.replace(/\\{(\\w+)\\}/g, (all, name) => values[name] || "").replace(/[<>:"/\\\\|?*]/g, "").trim();
  };
  const validTemplate = t => !!t.trim() && /\\{(title|id)\\}/.test(t) && !(t.match(/\\{[^{}]*\\}/g) || []).some(p => !["{title}", "{id}", "{version}", "{region}"].includes(p));
  // an image MaxPack made: an .exfat, or an .ffpkg, .ffpfs or .ffpfsc when the engine writes it (else every one of that kind
  // is another tool's)
  const mpImage = game => !!game.MaxpackImage && (game.Kind === "exfat" || game.Kind === "ufs2" && canFfpkg || game.Kind === "pfs" && canFfpfs
    || game.Kind === "pfsc" && canFfpfsc);
  // the format each kind of image is already: never offered to itself
  const imageTo = { exfat: "exfat", ufs2: "ffpkg", pfs: "ffpfs", pfsc: "ffpfsc" };
  // what a game can become in Convert (its Destinations, in this order, Ruling 1 of the plan): a .p5z to any image, a folder or
  // its original dump; an image MaxPack made to the other images, a .p5z, a folder or its original dump; an image of another
  // tool to the other images (an .exfat to an .exfat too), a .p5z or a folder; any other game to any image, a .p5z or a folder.
  // An .ffpkg, .ffpfs or .ffpfsc only when the engine writes it, and an .ffpfsc only from a whole dump (NotStored 0)
  const destinationsOf = game => {
    if (!game || game.Content === "dlc") return [];
    const every = ["exfat", "p5z", "ffpkg", "ffpfs", "ffpfsc", "folder"];
    const own = game.Kind === "p5z" ? "p5z" : game.Kind === "exfat" && !mpImage(game) ? "" : imageTo[game.Kind] || "";
    const list = game.Kind === "p5z" || mpImage(game) ? every.concat(["original"]) : every;
    const can = { ffpkg: canFfpkg, ffpfs: canFfpfs, ffpfsc: canFfpfsc && (game.Kind === "p5z" || !mpImage(game) || !game.NotStored) };
    return list.filter(to => to !== own && can[to] !== false);
  };
  // the mode of a pair: a .p5z or an image MaxPack made (but an .ffpfsc) converts to another image (convert to an .exfat,
  // convert_ffpkg to an .ffpkg, convert_ffpfs to an .ffpfs), a .p5z to a folder unpacks as the console's folder, to its
  // original unpacks; any other pair compresses
  const pairOf = item => {
    // a newer dump that updates its game's .p5z (asked in Convert) goes as that update
    if (item.UpdateOf) return "update";
    const game = games[item.Path] || item, to = item.To || destinationsOf(game)[0] || "";
    const converts = game.Kind === "p5z" || mpImage(game) && game.Kind !== "pfsc";
    return to === "folder" && game.Kind === "p5z" ? "console" : converts && { exfat: "convert", ffpkg: "convert_ffpkg", ffpfs: "convert_ffpfs" }[to] || to;
  };
  // the modes that compress a game (only those may lose their original), and those that write an image read back once written
  const packsMode = mode => ["exfat", "ffpkg", "ffpfs", "ffpfsc", "p5z", "folder"].includes(mode);
  const imageMode = mode => ["exfat", "ffpkg", "ffpfs", "ffpfsc"].includes(mode);
  const extOf = { p5z: ".p5z", ffpkg: ".ffpkg", ffpfs: ".ffpfs", ffpfsc: ".ffpfsc", convert: ".exfat", convert_ffpkg: ".ffpkg", convert_ffpfs: ".ffpfs" };
  const plan = (item, opts) => {
    const stem = nameOf(item, settings.NameTemplate), mode = opts.Mode === "per_row" ? pairOf(item) : opts.Mode;
    // a .p5z converted gives its .exfat in the destination, named after it; the folder goes to homebrew/<ID>; an
    // original dump is a folder named by the template
    const out = item.UpdateOf ? item.UpdateOf : mode === "folder" || mode === "console" ? "E:\\\\homebrew\\\\" + item.TitleID
      : mode.startsWith("convert") ? "E:\\\\" + item.Path.replace(/^.*[\\\\/]/, "").replace(/\\.(p5z|exfat|ffpkg|ffpfs)$/i, extOf[mode])
      : mode === "original" ? "E:\\\\" + stem : "E:\\\\" + stem + (extOf[mode] || ".exfat");
    // a .p5z made into an .ffpfsc keeps its original (Ruling 14)
    const del = opts.DeleteOriginals && packsMode(mode) && !(mode === "ffpfsc" && item.Kind === "p5z");
    const block = opts.Mode === "per_row" && !item.UpdateOf && !destinationsOf(games[item.Path] || item).includes(item.To || pairOf(item)) ? "no_destination" : "";
    return { Item: item, Mode: opts.Mode === "per_row" ? mode : "", Out: out, Tmp: out + ".maxpack-tmp", Replace: null, Warnings: [], Block: block, Args: [], ReplaceSize: 0,
      SourceSize: del ? item.OriginalSize : 0, NoBin: del && query.get("nobin") && !settings.DeletePermanently ? "too_big" : "" };
  };
  function runQueue() {
    const q = queue;
    const step = () => {
      if (q.cancelled) { q.items.forEach((item, i) => { if (!q.removed[i] && i >= q.at) emit("job:item", { i, state: "cancelled", detail: "" }); }); return finish(); }
      while (q.at < q.items.length && q.removed[q.at]) q.at++;
      if (q.at >= q.items.length) return finish();
      const i = q.at++, item = q.items[i], total = item.OriginalSize, mode = q.opts.Mode === "per_row" ? pairOf(item) : q.opts.Mode;
      // the steps of the game in this queue, as the window does them
      const grows = mode === "add_dlc" || mode === "update";
      const steps = mode === "send" ? ["sending", "verifying"] : mode === "verify" ? ["verifying"] : mode === "repair" ? ["repairing", "verifying"] : mode === "protect" ? ["verifying", "protecting"]
        : grows ? (q.opts.Repair ? ["growing", "verifying", "protecting"] : ["growing", "verifying"])
        : mode.startsWith("convert") ? ["converting", "reading_back", "verifying"]
        : mode === "console" || mode === "original" ? ["unpacking"]
        : imageMode(mode) ? (q.opts.Repair ? ["packing", "reading_back", "verifying", "protecting"] : ["packing", "reading_back", "verifying"])
        : mode === "p5z" && q.opts.Repair ? ["packing", "verifying", "protecting"] : ["packing", "verifying"];
      // an update of most of the game stops at once, until the user says to go on
      if (mode === "update" && !item.Force && !item.UpdateOf && !(item.Grow || []).includes(reviewNewer)) {
        emit("job:item", { i, state: "growing", detail: "" });
        setTimeout(() => { q.sum.Failed++; emit("job:item", { i, state: "error", detail: "mostly_changed" }); step(); }, 900);
        return;
      }
      if (imageMode(mode) && item.TitleID === "PPSA10004") {
        emit("job:item", { i, state: steps[0], detail: "" });
        setTimeout(() => {
          q.sum.Failed++;
          emit("job:item", { i, state: "error", detail: { ffpkg: "bad_names_ffpkg:3", ffpfs: "bad_names_pfs:3", ffpfsc: "bad_names_pfs:3" }[mode] || "bad_names:3", names: [{ path: "Data\\\\cut: scene?.bin", why: "forbidden_char" },
            { path: "Data\\\\Movies\\\\Intro.mp4", why: "case_clash" }, { path: "Data\\\\Movies\\\\intro.mp4", why: "case_clash" }] });
          step();
        }, 700);
        return;
      }
      let done = 0, at = 0;
      emit("job:item", { i, state: steps[0], detail: "" });
      const tick = setInterval(() => {
        if (q.paused && !q.cancelled) return;
        done = Math.min(total, done + total / 12);
        emit("job:progress", { i, phase: steps[at] === "growing" ? (done < total / 2 ? "comparing" : "packing") : steps[at], done, total, rate: 310 * 1048576 });
        if (done < total) return;
        if (at + 1 < steps.length) { at++; done = 0; emit("job:item", { i, state: steps[at], detail: "" }); return; }
        clearInterval(tick);
        if (mode === "send") {
          q.sum.Done++;
          emit("job:item", { i, state: "ok", detail: "sent" });
          step();
          return;
        }
        if (grows) {
          const grown = item.UpdateOf || item.Path;
          games[grown] = Object.assign({}, games[grown], { Grown: (games[grown] && games[grown].Grown || 0) + 1, UnusedBytes: 512000000 });
          // what the reviewer found of it is done: the newer dump is in it now, or its DLC
          if (reviews[grown]) reviews[grown] = reviews[grown].filter(found => found.code !== (mode === "update" ? "newer_version" : "missing_dlc"));
          if (mode === "update" && grown === reviewP5z) games[grown].Version = "01.004.000";
          // DLC went in: it takes the name that says them, "[+2 DLC]", as the window renames it
          let renamed = "";
          if (mode === "add_dlc") {
            const added = (item.Grow || []).map((path, n) => ({ ContentID: "UP0001-" + (games[grown].TitleID || "PPSA00000") + "_00-ADDEDDLC" + String(n).padStart(8, "0"), Data: true, Size: 900000000, Folder: "Image0" }));
            games[grown].DLC = [...(games[grown].DLC || []), ...added];
            // the reviewer counts the DLC it carries now
            const carried = { code: "carries_dlc", count: games[grown].DLC.length };
            reviews[grown] = [...(reviews[grown] || []).filter(found => found.code !== "carries_dlc"), carried];
            const to = grown.replace(/( \\[\\+\\d+ DLC\\])?\\.p5z$/i, " [+" + games[grown].DLC.length + " DLC].p5z");
            if (to !== grown) {
              games[to] = Object.assign({}, games[grown], { Path: to });
              reviews[to] = reviews[grown];
              renamed = to;
            }
          }
          q.sum.Done++;
          if (q.opts.Repair) { q.sum.Protected++; q.sum.ProtectedSize += 40000000; }
          emit("job:item", { i, state: "ok", detail: q.opts.Repair ? "grown; repair_redone" : "grown", renamed: renamed || undefined });
          step();
          return;
        }
        if (mode === "verify" || mode === "repair" || mode === "protect") {
          const bad = mode === "verify" && item.Path === damaged && broken;
          if (mode === "repair") { broken = false; q.sum.Repaired++; }
          if (mode === "protect") { repairs[item.Path] = repairs[item.Path] || ownSet(item.P5zSize || total); q.sum.Protected++; q.sum.ProtectedSize += repairs[item.Path].bytes; }
          if (bad) q.sum.Failed++; else q.sum.Done++;
          emit("job:item", { i, state: bad ? "error" : "ok", detail: bad ? "files_bad:3" : mode === "repair" ? "repaired" : mode === "verify" && (games[item.Path] || {}).NotStored ? "files_skipped:" + games[item.Path].NotStored : "", repair: mode === "protect" ? repairs[item.Path].bytes : 0 });
          step();
          return;
        }
        const out = plan(item, q.opts).Out, made = Math.round(total * 0.42), packs = packsMode(mode);
        const loses = packs && !(mode === "ffpfsc" && item.Kind === "p5z");
        const detail = q.opts.DeleteOriginals && loses && !q.keep[i] ? ["exfat", "ffpkg", "ffpfs"].includes(mode) && item.TitleID === "PPSA10002" ? "original_kept_not_stored" : (query.get("nobin") && !settings.DeletePermanently ? "original_kept_too_big" : settings.DeletePermanently ? "original_deleted" : "original_trashed") : "";
        // what it saved is against what it took before: an image's file, a folder the game
        const before = item.Kind === "folder" ? total : item.ImageSize || 0, saved = packs ? Math.max(0, before - made) : 0;
        q.sum.Done++; q.sum.Saved += saved;
        if (saved) q.sum.Top.push({ Name: item.Name, TitleID: item.TitleID, Saved: saved });
        if (detail === "original_trashed") { q.sum.Trashed++; q.sum.TrashedSize += total; }
        if (detail === "original_deleted") { q.sum.Deleted++; q.sum.DeletedSize += total; }
        if (detail.startsWith("original_kept")) q.sum.Kept++;
        const repair = (mode === "p5z" || imageMode(mode)) && q.opts.Repair ? Math.round(made * q.opts.Repair / 100) + 400000 : 0;
        if (repair) { q.sum.Protected++; q.sum.ProtectedSize += repair; }
        emit("job:item", { i, state: "ok", detail, out, size: made, homebrew: mode === "folder" || mode === "console", repair });
        step();
      }, 260);
    };
    const finish = () => {
      q.sum.Top.sort((a, b) => b.Saved - a.Saved); q.sum.Top = q.sum.Top.slice(0, 3);
      q.sum.Duration = (Date.now() - q.started) * 1e6;
      queue = null;
      emit("job:done", q.sum);
      // the end told while the window is not in front: here, the sound the page plays where no notice goes
      if (!front && !settings.QuietEnd) emit("job:chime");
    };
    q.items.forEach((item, i) => emit("job:item", { i, state: "waiting", detail: "" }));
    setTimeout(step, 300);
    // ?paused=1: the first queue pauses by itself, as Pause does
    if (query.get("paused") && !pausedOnce && ["convert", "verify"].includes(q.section)) {
      pausedOnce = true;
      setTimeout(() => { if (queue === q) App.Pause(); }, 1300);
    }
  }
  let pausedOnce = false, front = true;
  // Compare the levels and Measure this PC: a few steps told as the engine tells them, then the result;
  // a cancel ends them as cancelled
  let tool = null;
  const toolRun = (steps, each, done) => new Promise((resolve, reject) => {
    const mine = { cancelled: false };
    tool = mine;
    let n = 0;
    const tick = () => {
      if (mine.cancelled) { tool = null; reject(new Error("cancelled")); return; }
      if (n >= steps.length) { tool = null; resolve(done()); return; }
      each(steps[n], n);
      n++;
      setTimeout(tick, 650);
    };
    setTimeout(tick, 300);
  });
  // the estimate of Convert (the button and the one before Start): a made-up sample, a second or so each; a file compressed
  // already (a PS5 package, a PFS container) gives about its own size, which the page warns of before Start
  const estimates = {};
  let estimateRun = null;
  const estimateRow = (item, level) => {
    const game = games[item.Path] || item, original = game.OriginalSize || 1e10, file = game.ImageSize || original, rate = 200 * 1048576;
    const packed = game.Kind === "fpkg" || game.Kind === "pfsc" || !!game.Compressed;
    return { Level: level, P5zSize: Math.round(packed ? file * 1.03 : original * 0.42), FolderSize: Math.round(packed ? file : original * 0.45), Rate: rate,
      P5zSeconds: Math.round(original / rate + 6), FolderSeconds: Math.round(original / rate + 1) };
  };
  // the Console tab (?console=1): the library of E:\ and what the console has
  const libraryItem = (file, kind) => { const game = games[file]; return { path: file, name: game.Name, titleId: game.TitleID, version: game.Version, kind,
    size: game.P5zSize || game.ImageSize || 0, interrupted: false, other: false, error: "" }; };
  const consoleGames = () => {
    const verified = { at: 1795900000, ok: true };
    const list = [{ titleId: "PPSA10001", name: "Starfall Odyssey", version: "01.000.010", kind: "p5z", drive: "internal", size: 3618000000, status: "", errorCode: "", image: "", heldBy: "", verified }];
    if (query.get("exfat")) list.push(
      { titleId: "PPSA01234", name: "Copper Vale", version: "01.000.000", kind: "ffpkg", drive: "usb0", size: 24300000000, status: "", errorCode: "", image: "/mnt/usb0/homebrew/Copper Vale [PPSA01234].ffpkg", heldBy: "", verified },
      { titleId: "PPSA01234", name: "Copper Vale", version: "01.000.000", kind: "exfat", drive: "usb0", size: 24100000000, status: "", errorCode: "", image: "/mnt/usb0/homebrew/Copper Vale [PPSA01234].exfat", heldBy: "", verified },
      { titleId: "PPSA01234", name: "Copper Vale", version: "01.000.000", kind: "ffpfs", drive: "usb0", size: 24000000000, status: "", errorCode: "", image: "/mnt/usb0/homebrew/Copper Vale [PPSA01234].ffpfs", heldBy: "", verified },
      { titleId: "PPSA01234", name: "Copper Vale", version: "01.000.000", kind: "ffpfsc", drive: "internal", size: 30200000000, status: "", errorCode: "", image: "/data/homebrew/Copper Vale [PPSA01234].ffpfsc", heldBy: "", verified },
      { titleId: "PPSA10003", name: "Neon Meridian", version: "01.000.000", kind: "exfat", drive: "usb0", size: 61000000000, status: "error", errorCode: "image_held", image: "/mnt/usb0/homebrew/Neon Meridian [PPSA10003].exfat", heldBy: "ShadowMount+", verified: null });
    return list;
  };
  const consoleImages = () => (query.get("exfat") ? [
    { path: "/mnt/usb0/images/Glass Orbit.exfat", kind: "exfat", titleId: "PPSA10006", code: "", detail: "" },
    { path: "/mnt/usb0/images/Empty Disk.exfat", kind: "exfat", titleId: "", code: "no_game", detail: "no eboot.bin at the root of the image" },
    { path: "/mnt/usb0/images/Cut Short.exfat", kind: "exfat", titleId: "", code: "unreadable", detail: "the boot region is cut short" }] : []);
  const App = {
    Estimate: async (item, level) => {
      const mine = { cancelled: false };
      estimates[item.Path] = mine;
      await new Promise(done => setTimeout(done, 900));
      delete estimates[item.Path];
      if (mine.cancelled) throw new Error("cancelled");
      return estimateRow(item, level);
    },
    CancelEstimate: async path => { if (estimates[path]) estimates[path].cancelled = true; },
    EstimateGames: async (items, level) => {
      const run = { cancelled: false };
      estimateRun = run;
      const results = [];
      for (let i = 0; i < items.length; i++) {
        await new Promise(done => setTimeout(done, 700));
        if (run.cancelled) { estimateRun = null; throw new Error("cancelled"); }
        const result = { I: i, Path: items[i].Path, Level: level, Row: estimateRow(items[i], level), Error: "" };
        results.push(result);
        emit("estimate:row", result);
      }
      estimateRun = null;
      return results;
    },
    StopEstimates: async () => { if (estimateRun) estimateRun.cancelled = true; },
    Library: async () => ({ folder: settings.LibraryFolder || "", error: settings.LibraryFolder ? "" : "no_folder",
      items: !settings.LibraryFolder ? [] : [libraryItem(good, "p5z"), libraryItem(damaged, "p5z")].concat(query.get("exfat") ? [libraryItem(mpExfat, "exfat"), libraryItem(otherExfat, "exfat"), libraryItem(mpFfpkg, "ufs2"), libraryItem(otherFfpkg, "ufs2"),
        libraryItem(mpFfpfs, "pfs"), libraryItem(mpFfpfsc, "pfsc")] : []) }),
    LibraryIcon: async () => "",
    ForgetLibraryErrors: async () => {},
    ChooseLibraryFolder: async () => "E:\\\\",
    ConsoleState: async () => (!query.get("console") ? { state: "no_console", address: "", games: [], images: [], disks: [], left: [], receiving: false }
      : query.get("console") === "refused" ? { state: "receive_off", address: "192.168.1.20", games: [], images: [], disks: [], left: [], receiving: false }
      : { state: "connected", address: "192.168.1.20", games: consoleGames(), images: consoleImages(), left: [], receiving: false,
        disks: [{ label: "internal", kind: "internal", total: 825e9, free: 412e9 }, { label: "usb0", kind: "usb", total: 2e12, free: 1.6e12 }] }),
    ConsoleIcon: async () => "",
    SaveConsole: async () => ({ error: "", message: "" }),
    FindConsoles: async () => [],
    Setup: async () => Object.assign({ version: "1.0.2-mock", coreVersion: "maxpack 1.0.2", lang: settings.Lang || "en", theme: "system", coreError: "", canFfpkg, canFfpfs, canFfpfsc, builtInRuntime: "", builtInRuntimeVersion: "",
      logFile: "C:\\\\Users\\\\user\\\\AppData\\\\Roaming\\\\MaxPack\\\\maxpack.log", templates, cpuThreads: 32, explorer: explorer.available, portable: !!query.get("portable"), updateKey: query.get("update") !== "nokey",
      par2: query.get("nopar2") ? "" : "C:\\\\Program Files\\\\MaxPack\\\\maxpack-par2.exe", par2Version: query.get("nopar2") ? "" : "par2cmdline-turbo version 1.5.0",
      par2Error: query.get("nopar2") ? "maxpack-par2 not found: it should be next to the program, at C:\\\\Program Files\\\\MaxPack\\\\maxpack-par2.exe" : "" }, builtIn),
    ExplorerPlaces: async () => Object.assign({}, explorer),
    SetExplorerPlace: async (place, on, texts) => {
      if (query.get("portable")) throw new Error("the portable MaxPack writes nothing in Windows: install MaxPack to add it to the Explorer");
      const field = { menu: "menu", sendto: "sendTo", files: "files" }[place];
      explorer[field] = on ? "here" : "";
      if (place === "menu" && on) console.log("menu", texts);
      return Object.assign({}, explorer);
    },
    RelabelExplorerMenu: async texts => { console.log("menu relabelled", texts); },
    CompareLevels: async item => {
      const original = item.OriginalSize || 1e10, sample = Math.max(1 << 30, original * 0.02);
      const rows = [[3, 0.664, 0.671, 1480], [9, 0.627, 0.634, 610], [15, 0.604, 0.611, 205], [19, 0.588, 0.595, 118]].map(([level, p5z, folder, mb]) => {
        const packs = original / (mb * 1048576);
        return { Level: level, P5zSize: Math.round(original * p5z), FolderSize: Math.round(original * folder), Rate: mb * 1048576,
          P5zSeconds: Math.round(packs + 6), FolderSeconds: Math.round(packs + 1) };
      });
      return toolRun(rows, (row, n) => { emit("tool:progress", { done: n + 1, total: rows.length }); emit("tool:level", row); },
        () => ({ Rows: rows, OriginalSize: original, SampleBytes: sample, SampleRate: sample / original, Threads: settings.Threads || 32 }));
    },
    MeasurePC: async folder => {
      const trials = [[8, 93], [16, 171], [24, 236], [32, 241]].map(([threads, mb]) => ({ Threads: threads, Rate: mb * 1048576 }));
      return toolRun(trials.concat([null]), (trial, n) => { emit("tool:progress", { done: n + 1, total: trials.length + 1 }); if (trial) emit("tool:trial", trial); }, () => {
        settings.Threads = 24;
        return { CPUThreads: 32, Level: settings.Level, Trials: trials, Recommended: 24, Fastest: 32, DiskMeasured: !!folder, WriteRate: 1.9e9, ReadRate: 3.1e9, DiskError: "", Threads: 24 };
      });
    },
    CancelTool: async () => { if (tool) tool.cancelled = true; },
    GetSettings: async () => Object.assign({}, settings),
    SetSettings: async next => { Object.assign(settings, next); if (!validTemplate(settings.NameTemplate)) settings.NameTemplate = templates[0]; },
    PendingFiles: async () => (query.get("opened") ? { convert: [], verify: [], details: [p5z], show: "details" } : query.get("empty") ? null
      : query.get("images") ? { convert: first, verify: [], details: imagesShown, show: "details" }
      : query.get("dlc") ? { convert: [dlcShown[0], ...first, "D:\\\\more\\\\Lost Signal-PPSA10004", ...dlcShown.slice(1)], verify: [], details: [p5zDlc, dlcShown[0]], show: "convert" }
      : query.get("grow") ? { convert: [], verify: [], details: [p5zGrown, p5z], show: "details" }
      : query.get("review") ? { convert: [reviewNewer], verify: [], details: [reviewP5z, reviewFine, reviewDump], show: "details" }
      : query.get("exfat") ? { convert: first.concat(["D:\\\\more\\\\Lost Signal-PPSA10004", "D:\\\\pkgs\\\\Copper Vale-PPSA10007.pkg"]), verify: [mpExfat, otherExfat, mpFfpkg, otherFfpkg, mpFfpfs, mpFfpfsc, good], details: [mpExfat, otherExfat, mpFfpkg, otherFfpkg, mpFfpfs, mpFfpfsc, p5z], show: "details" }
      : query.get("complete") ? { convert: first.concat(["D:\\\\more\\\\Glass Orbit.ffpkg", "D:\\\\pkgs\\\\Copper Vale-PPSA10007.pkg"]), verify: [good, damaged, foreign], details: completeShown, show: "details" }
      : { convert: first, verify: query.get("verify") ? [good, damaged, foreign] : [], details: query.get("verify") ? [damaged] : [], show: query.get("verify") ? "verify" : "" }),
    RepairInfo: async file => repairs[file] || { state: /\\.p5z$/i.test(file) || (games[file] && games[file].MaxpackImage) ? "none" : "", percent: 0, blocks: 0, blockSize: 0, capacity: 0, bytes: 0 },
    Expand: async paths => paths,
    Describe: async file => (file === locked && !settings.Passcode ? Promise.reject(lockedError()) : Object.assign({ Path: file }, games[file] || { TitleID: "PPSA00000", Name: file.split(/[\\\\/]/).pop(), Version: "01.000.000", Kind: "folder", OriginalSize: 1e9, Packed: false }, { Destinations: destinationsOf(games[file]) })),
    // what is not compressed has no packs; a .p5z or a compressed folder has its own numbers
    Details: async file => {
      if (file === locked && !settings.Passcode) throw lockedError();
      const game = games[file] || {}, packed = game.Kind === "p5z" || !!game.Packed;
      return Object.assign({ Path: file, InstallSize: packed ? 7900000000 : game.OriginalSize || 1e9, P5zSize: game.Kind === "p5z" ? 2400000000 : 0, Files: 2165,
        PackedFiles: packed ? 2119 : 0, Volumes: packed ? 1 : 0, HasRuntime: packed || !!game.HasZstdRuntime }, game, { Destinations: destinationsOf(game), Repair: repairs[file] || { state: /\\.p5z$/i.test(file) || game.MaxpackImage ? "none" : "" } });
    },
    ChooseFiles: async () => Object.keys(games).slice(4), ChooseFolder: async () => Object.keys(games), ChooseDest: async () => "E:\\\\", ChooseRuntime: async () => "",
    ChooseDLC: async () => dlcChosen, ChooseAddDLC: async () => dlcChosen,
    Review: async game => (reviews[game.Path] || []).map(found => Object.assign({}, found)),
    UpdateTargets: async (items, dest) => items.map((item, index) => ({ item, index })).filter(({ item }) => item.To === "p5z" && item.Path === reviewNewer)
      .map(({ index }) => ({ index, path: reviewP5z, version: games[reviewP5z].Version })),
    CloseTexts: async () => {}, TellLanguage: async () => {}, ConfirmClose: async () => {},
    TellFront: async now => { front = !!now; },
    Plan: async (section, items, opts) => items.map(item => Object.assign(plan(item, opts), opts.Mode === "repair" && !(repairs[item.Path] && repairs[item.Path].state === "match") ? { Block: "no_repair_data" } : {},
      // an image of another tool (an .ffpkg, .ffpfs or .ffpfsc too, and every one without an engine that writes it) has no
      // maxpack.sums to be verified against
      section === "verify" && ["exfat", "ufs2", "pfs", "pfsc"].includes((games[item.Path] || {}).Kind) && !mpImage(games[item.Path]) ? { Block: "not_maxpack" } : {},
      {})),
    Space: async (section, items, opts) => (query.get("space") ? [{ Root: "E:\\\\", Need: 322390000000, Free: 118200000000 }] : []),
    StartWatch: async () => {
      if (settings.WatchOn) setTimeout(() => emit("watch:found", { paths: ["D:\\\\dumps\\\\Starfall.Odyssey-PPSA10001", "D:\\\\dumps\\\\Iron.Harbor-PPSA10002.exfat"] }), 1500);
      return { folder: settings.WatchOn ? settings.WatchFolder : "", error: "" };
    },
    WatchEnded: async () => {},
    WatchTakeExisting: async () => [],
    ChooseWatchFolder: async () => "D:\\\\incoming",
    CancelConsoleDrives: async () => {},
    DiscardOnConsole: async () => ({ had: 123456789, deleted: true, error: "", message: "" }),
    ConsoleDrives: async () => (query.get("console") === "refused" ? { drives: [], error: "bad_code", message: "" }
      : { drives: [{ id: "internal", free: 412e9, total: 825e9, fs: "ufs" }, { id: "usb0", free: 1.6e12, total: 2e12, fs: "exfat" }, { id: "usb1", free: 2e9, total: 64e9, fs: "exfat" }], error: "", message: "" }),
    Start: async (section, items, opts) => {
      queue = { section, items: items.slice(), opts, at: 0, removed: {}, keep: {}, started: Date.now(), sum: { Done: 0, Failed: 0, Skipped: 0, Cancelled: 0, NoZstdRuntime: 0, Saved: 0, Top: [], Duration: 0, Trashed: 0, Deleted: 0, Kept: 0, TrashedSize: 0, DeletedSize: 0,
        Protected: 0, Unprotected: 0, ProtectedSize: 0, Repaired: 0 } };
      runQueue();
    },
    Append: async (section, items, replace, redo, keepOriginals) => {
      if (!queue || queue.section !== section) throw new Error("no queue of this section is running");
      const at = queue.items.length;
      items.forEach((item, n) => { queue.items.push(item); queue.keep[at + n] = keepOriginals; setTimeout(() => emit("job:item", { i: at + n, state: "queued", detail: "" }), 0); });
      return at;
    },
    Unqueue: async (section, i) => { if (!queue || i < queue.at) return false; queue.removed[i] = true; return true; },
    Cancel: async () => { if (queue) queue.cancelled = true; },
    CheckUpdate: async () => {
      const kind = query.get("update") || "";
      if (kind === "nokey") return { state: "unavailable", error: "", version: "", page: "", install: false };
      if (!settings.UpdateCheck) return { state: "off", error: "", version: "", page: "", install: false };
      await new Promise(done => setTimeout(done, 1500));
      if (kind === "none") return { state: "none", error: "", version: "", page: "", install: false };
      if (kind === "bad") return { state: "error", error: "bad_signature", version: "", page: "", install: false };
      return { state: "found", error: "", version: "1.1.0", page: "https://github.com/DeLFuS77/maxpack/releases/tag/v1.1.0", install: kind !== "page" };
    },
    Update: async () => { console.log("update"); },
    Pause: async () => {
      if (!queue || !["convert", "verify"].includes(queue.section)) throw new Error("no queue that can pause is running");
      if (!queue.paused) { queue.paused = true; emit("job:paused", { paused: true }); }
    },
    Resume: async () => {
      if (!queue || !["convert", "verify"].includes(queue.section)) throw new Error("no queue that can pause is running");
      if (queue.paused) { queue.paused = false; emit("job:paused", { paused: false }); }
    },
    Leftovers: async () => (query.get("leftovers") ? [{ Path: "E:\\\\Starfall Odyssey [PPSA10001].p5z.maxpack-tmp", Size: 3123456789 }, { Path: "E:\\\\homebrew\\\\PPSA10003.maxpack-tmp", Size: 41234567890 },
      { Path: "E:\\\\Iron Harbor [PPSA10002].p5z.maxpack-repair", Size: 148800000000, Restore: "E:\\\\Iron Harbor [PPSA10002].p5z", Keep: false }] : []),
    CleanLeftovers: async () => [],
    CopyReport: async request => "MaxPack report\\n" + JSON.stringify(request),
    OpenLink: async name => { console.log("open link", name); },
    NamePreview: async (template, item) => {
      const it = item || { Name: "Starfall Odyssey", TitleID: "PPSA10001", Version: "01.000.021", ContentID: "EP0001-PPSA10001_00-X" };
      const error = !validTemplate(template), use = error ? templates[0] : template;
      return { Exfat: nameOf(it, use) + ".exfat", Ffpkg: nameOf(it, use) + ".ffpkg", Ffpfs: nameOf(it, use) + ".ffpfs", Ffpfsc: nameOf(it, use) + ".ffpfsc", P5z: nameOf(it, use) + ".p5z", Original: nameOf(it, use), Folder: it.TitleID, Error: error };
    },
    RenamePlan: async items => items.map(item => {
      const ext = { exfat: ".exfat", ufs2: ".ffpkg", pfs: ".ffpfs", pfsc: ".ffpfsc", p5z: ".p5z" }[item.Kind] || "";
      const to = item.Path.replace(/[^\\\\/]+$/, "") + nameOf(item, settings.NameTemplate) + ext;
      return { Item: item, From: item.Path, To: to, Block: to === item.Path ? "same_name" : item.TitleID === "PPSA10004" ? "name_taken" : "" };
    }),
    Rename: async items => (await App.RenamePlan(items)).map(p => ({ From: p.From, To: p.To, State: p.Block ? "skipped" : "ok", Detail: p.Block })),
  };
  window.go = { main: { App } };
  if (query.get("paused")) window.addEventListener("load", () => setTimeout(() => document.getElementById("start").click(), 1500));
  if (query.get("section")) document.addEventListener("DOMContentLoaded", () => setTimeout(() => { const b = document.querySelector('nav button[data-section="' + query.get("section") + '"]'); if (b) b.click(); }, 50));
})();
`;

http.createServer((request, response) => {
  const url = new URL(request.url, "http://localhost");
  if (url.pathname === "/__mock.js") { response.writeHead(200, { "content-type": types[".js"] }); response.end(mock); return; }
  const name = url.pathname === "/" ? "index.html" : decodeURIComponent(url.pathname.slice(1));
  const file = path.join(root, name);
  if (!file.startsWith(root + path.sep) || !fs.existsSync(file) || !fs.statSync(file).isFile()) { response.writeHead(404); response.end("not found"); return; }
  let body = fs.readFileSync(file);
  if (name === "index.html") body = Buffer.from(body.toString("utf8").replace('<script src="i18n/base.js">', '<script src="__mock.js"></script>\n<script src="i18n/base.js">'));
  response.writeHead(200, { "content-type": types[path.extname(file)] || "application/octet-stream", "cache-control": "no-store" });
  response.end(body);
}).listen(port, "127.0.0.1", () => console.log("http://127.0.0.1:" + port + "/"));
