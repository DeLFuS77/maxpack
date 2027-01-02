// SPDX-License-Identifier: GPL-3.0-or-later
"use strict";

// The page of MaxPack, as the one of NXPress: the sections on the left, the list of games, the
// options of the section on the right and the progress of the queue at the bottom. The data of
// the games goes into the page only as text (textContent and attributes), in elements cloned
// from the fixed templates of index.html.

// ---- MaxPack: every call of the page to the window goes through here -----------------------

// go is the window as Wails gives it to the page: the methods of App (window.go.main.App) and
// the events of window.runtime. Without the window (the page opened in a browser, or with a
// stand-in for it) the calls fail, the events never come, and the page says so instead of
// breaking.
const go = {
  app: () => window.go && window.go.main && window.go.main.App,
  has() { return !!this.app(); },
  call(name, ...args) {
    const app = this.app();
    if (!app || typeof app[name] !== "function") return Promise.reject(new Error(t("noWindow")));
    try { return Promise.resolve(app[name](...args)); } catch (error) { return Promise.reject(error); }
  },
  on(event, handler) {
    if (window.runtime && typeof window.runtime.EventsOn === "function") window.runtime.EventsOn(event, handler);
  },
  // files dropped anywhere on the window (Wails gives their paths)
  onDrop(handler) {
    if (window.runtime && typeof window.runtime.OnFileDrop === "function") window.runtime.OnFileDrop(handler, false);
  },
};

// ---- what the page knows ---------------------------------------------------------------------

// the sections that run a queue, and the ones of these that write games
const queues = ["convert", "verify"];
const writes = ["convert"];
const ended = ["ok", "error", "skipped", "cancelled"];
const working = ["packing", "reading_back", "verifying", "unpacking", "protecting", "repairing", "growing", "sending", "converting", "compacting"];
// what the card of a .p5z in Details does to it: DLC added, or a new dump of its game (see growRow)
const grows = ["add_dlc", "update"];
// the states of a game of a queue that did not start: there from the start, or added while it runs
const notStarted = ["waiting", "queued"];
// the shortcuts of the level, as in NXPress: the level each one sets, and the ones it covers
const presets = [[3, 1, 6], [12, 7, 14], [19, 15, 22]];
// the images of a game ShadowMountPlus mounts and the PS5 packages, which the window takes as it
// takes a dump folder (jobs.ImageExts): by their extension until the engine says what each one is
// (jobs.TakenExts: and .zstd, an exFAT image with a game packed already in it, as ModGames44 names it)
const images = [".exfat", ".ffpkg", ".ffpfs", ".ffpfsc", ".pkg", ".zstd"].map(type => [type, ""]);
// what each section takes, as the empty list says it: [type, its text or none]
const takes = {
  // every game: each row says what it can become (its To)
  convert: [["", "typeDump"], ...images, [".p5z", ""]],
  // an image MaxPack made is verified against its maxpack.sums
  verify: [[".p5z", ""], [".exfat", ""], [".ffpkg", ""], [".ffpfs", ""], [".ffpfsc", ""], ["", "typePacked"]],
  details: [["", "typeDump"], ...images, [".p5z", ""]],
  rename: [["", "typeDump"], ...images, [".p5z", ""]],
  // the Console section sends .p5z and images, from the library folder and from elsewhere
  console: [[".p5z", ""], [".exfat", ""], [".ffpkg", ""], [".ffpfs", ""], [".ffpfsc", ""]],
  // Compare takes two .p5z of a game
  compare: [[".p5z", ""]],
};
// an image of a game, of any tool: an .exfat, an .ffpkg (kind ufs2), an .ffpfs (pfs) or an .ffpfsc (pfsc); not a package
const gameImage = game => !!game && game.Kind !== "fpkg" && !!imageKinds[game.Kind];
// an image MaxPack made: an .exfat, an .ffpkg (kind ufs2), an .ffpfs (pfs) or an .ffpfsc (pfsc) with its maxpack.sums
// (all but the .exfat only with an engine that writes them: without one, every such image is another tool's)
const maxpackImage = game => !!game && !!game.MaxpackImage
  && (game.Kind === "exfat" || game.Kind === "ufs2" && canFfpkg() || game.Kind === "pfs" && canFfpfs() || game.Kind === "pfsc" && canFfpfsc());
// what Verify verifies: an image MaxPack made (one of another tool has no maxpack.sums to be verified against), a
// .p5z or a compressed folder
const verifiable = game => !!game && (gameImage(game) ? maxpackImage(game) : !!game.Packed);
// what can have repair data: a .p5z, or an image MaxPack made
const protectable = game => !!game && (game.Kind === "p5z" || maxpackImage(game));
// what the Console section takes, dropped or given: a .p5z or an image (.exfat, .ffpkg, .ffpfs, .ffpfsc), by its
// extension in any case
const sendable = path => /\.(p5z|exfat|ffpkg|ffpfs|ffpfsc)$/i.test(path || "");
const defaultTemplate = "{title} [{id}]";
const defaults = { Lang: "", Theme: "system", Runtime: "", LastDest: "", Mode: "exfat", Level: 19, DeleteOriginals: false, DeletePermanently: false, LowPriority: false, NameTemplate: defaultTemplate, Threads: 0,
  RepairData: false, RepairPercent: 5, Passcode: "", KeepLeftovers: false, KeepPacks: false, ConsoleIP: "", ConsoleCode: "",
  WatchOn: false, WatchFolder: "", WatchSend: false, QuietEnd: false, UpdateCheck: false, StoreCovers: false, LibraryFolder: "", HistoryKeep: 500 };
// the shares of repair data the window offers (a PAR2 set next to each .p5z or image MaxPack made)
const percents = [1, 5, 10];
// what an .exfat takes beyond the game it holds (made), as jobs.exfatRoom counts it: its free clusters, 0.5 % of it
// from 64 MiB to 512 MiB; its FAT, 4 bytes a cluster of 64 KiB; 1 MiB for the rest; and a cluster of 64 KiB for each
// file of the game (files), the most the end of a file can leave unused, for 4096 files at most (the count takes in
// the files that go into packs)
const mib = 1048576;
const exfatRoom = (bytes, files) => Math.min(Math.max(Math.ceil(bytes / 200), 64 * mib), 512 * mib) + Math.floor(bytes / 16384) + mib
  + Math.min(Number(files) || 0, 4096) * 65536;

const $ = id => document.getElementById(id);
const windows = /win/i.test(navigator.platform || navigator.userAgent || "");

const state = {
  section: "convert",
  // the language of the window: the one chosen in Settings (settings.Lang), else the one of the
  // system, else English; see chooseLanguage
  lang: systemLanguage(navigator),
  // the settings as GetSettings gave them, with the changes made here: SetSettings takes them whole
  settings: Object.assign({}, defaults),
  setup: null,
  // Convert all to: what the rows of Convert become when they can ("exfat", "p5z", "folder" or "original"); it
  // starts at Settings' Mode, which keeps it unless it is the original dump (see convertAllTo)
  convertAll: "exfat",
  // the rows of each section; the Console section's are the .p5z of the library (see syncConsoleRows)
  lists: { convert: [], verify: [], details: [], rename: [], console: [] },
  // what each list section shows of its list: the words of its find box, and its filter by result ("" for all,
  // "pending" for the rows not ended, else an ended state), and its sort: by what ("" for the order added, "name",
  // "size" or "state") and which way (1 or -1); kept in memory only, as the lists are (see paintFind and sortList)
  view: { convert: { find: "", filter: "", sortKey: "", sortDir: 1 }, verify: { find: "", filter: "", sortKey: "", sortDir: 1 },
    details: { find: "", filter: "", sortKey: "", sortDir: 1 }, rename: { find: "", filter: "", sortKey: "", sortDir: 1 } },
  // whether this run of Convert deletes the originals once checked: what Settings says, until
  // it is changed next to Convert
  deleteOriginals: false,
  // the queue running, or the last one: its section, mode and games in the order of the queue
  job: null,
  busy: false,
  cancelling: false,
  // the queue running is paused (job:paused), and a pause or a resume was asked and not answered yet
  paused: false,
  pausing: false,
  // the runtime of ampr-emu-ng is asked once: after "Go on without it" (runtimeWithout) the window does not insist
  askedRuntime: false,
  // Compare the levels or Measure this PC, at work or the last one: see compareLevels and measurePC
  tool: null,
  // the Estimate button's run at work: its rows, where it keeps what it finds (estimateKey) and whether it is stopping
  estimateRun: null,
  // MaxPack in the Explorer of Windows, as ExplorerPlaces tells it: each place "" (not there),
  // "here" (for this copy) or "moved" (for another copy), and whether .p5z opens with another program
  explorer: { available: false, menu: "", sendTo: "", files: "", filesOther: false },
  // a place of the Explorer is being added or removed: its switches wait
  explorerBusy: false,
  // the watched folder as the window tells it (StartWatch, watch:status): the folder, and why it cannot
  // be looked at ("gone", "unreadable"; "" when it can)
  watch: { folder: "", error: "", existing: 0 },
  // the look for a new version (Settings › Internet), as the window answered it (null while it looks), and
  // whether it was asked and the toast said, in this page
  update: null,
  updateAsked: false,
  updateTold: false,
  // the Console section: what the console has (ConsoleState; null until it answers), its icons by title ID (asked
  // once each time the section opens), the library as Library read it last (null until then) and whether it is
  // being read, the .p5z given from elsewhere while the window is open (Details, Convert, the watched folder) and
  // the ones of them to mark once their rows are there
  console: null,
  consoleIcons: {},
  consoleIconAsked: new Set(),
  library: null,
  libraryBusy: false,
  others: [],
  consolePick: new Set(),
  // the console's drives to send to, for its address and code (key): asked, or why not; and the one chosen
  drives: null,
  driveChoice: "",
  // the box that connects to the console: open with Change, its fields filled once as it opens, what it does
  // ("save", "find") and what it says
  connect: { open: false, filled: false, busy: "", text: "", tone: "" },
  // Update MaxPack for the console (UpdateConsole): at work, and what the last one said
  consoleUpdate: { busy: false, text: "", warn: false },
  // Install several packages (pkgqueue.go): the .pkg given, the plan of their order, what the copy to a USB says
  pkgq: { paths: [], plan: null, problems: [], busy: false, text: "", warn: false },
  // Delete what arrived of a send left on the console, at work: its name, and the seconds the console asks to wait
  leftDiscard: null,
  // When done: the time the PC shuts down or hibernates at (0: no count), what it does ("off", "hibernate") and
  // whether it closes the open programs, as the count started; and what status says once it did not (powerFailed)
  shutdownAt: 0,
  powerAction: "",
  powerForce: false,
  powerFailed: "",
  // History: the queues that ended as the window keeps them (History, the oldest first), where its text file is ("" with
  // no folder for the settings, null until asked), what it shows (its find and its filter: "" or "problems") and the
  // cards open, by their work's start (see paintHistory)
  history: [],
  historyFile: null,
  historyView: { find: "", filter: "" },
  historyOpen: new Set(),
};

// whether a queue is running: the window took it, and has not said its end yet
const running = () => !!(state.busy && state.job && state.job.running && !state.job.summary);
// whether the queue running can pause: one of Convert or Verify (what Details does cannot:
// a send would make the console stop the receive)
const canPause = () => running() && queues.includes(state.job.section) && !state.cancelling;

// the ampr-emu-ng that comes with MaxPack, as Setup tells it: its path, "" when the window could not
// put it in its folder; and the runtime a game that lacks one is given: the one chosen in Settings,
// else that one (the window puts it in, see plans in page.go)
const builtInRuntime = () => (state.setup && state.setup.builtInRuntime) || "";
const runtimeInUse = () => state.settings.Runtime || builtInRuntime();
// what Convert makes that plays with ampr-emu-ng in its fakelib/: a folder, an .exfat, an .ffpkg and an .ffpfs, packed or
// converted (a .p5z is given its own by MaxPack for the console when it plays it; an .ffpfsc holds the game's own files
// only, with no fakelib/)
const needsRuntime = mode => ["folder", "exfat", "convert", "ffpkg", "convert_ffpkg", "ffpfs", "convert_ffpfs"].includes(mode);
// whether the engine writes .ffpkg, .ffpfs and .ffpfsc images (Setup's canFfpkg, canFfpfs, canFfpfsc): without one,
// nothing offers that image
const canFfpkg = () => !!(state.setup && state.setup.canFfpkg);
const canFfpfs = () => !!(state.setup && state.setup.canFfpfs);
const canFfpfsc = () => !!(state.setup && state.setup.canFfpfsc);
// whether the engine writes a .pkg (Setup's canPkg): without it, nothing offers one
const canPkg = () => !!(state.setup && state.setup.canPkg);
// maxpack-par2, which makes and uses the repair data, as Setup tells it: without it (a build of the
// window alone) the page offers no repair data, and says why
// whether the engine says what a .pkg is (Setup's canPkgQueue): without it, the section has no install queue
const canPkgQueue = () => !!(state.setup && state.setup.canPkgQueue);
// whether the engine can ask the console to install the packages it received (Setup's canPkgInstall)
const canPkgInstall = () => !!(state.setup && state.setup.canPkgInstall);
const hasPar2 = () => !!(state.setup && state.setup.par2);
// the share of repair data Convert gives each .p5z, .exfat or .ffpkg it packs, 0 for none
const repairOf = () => (state.settings.RepairData && hasPar2() && percents.includes(Number(state.settings.RepairPercent)) ? Number(state.settings.RepairPercent) : 0);

// a text of the language chosen, else the English one
const t = key => (texts[state.lang] && texts[state.lang][key] !== undefined ? texts[state.lang] : texts.en)[key];

function load(name, fallback) {
  try { const value = localStorage.getItem("maxpack." + name); return value === null ? fallback : JSON.parse(value); } catch { return fallback; }
}
function save(name, value) {
  try { localStorage.setItem("maxpack." + name, JSON.stringify(value)); } catch { }
}

// a number with its unit inside text written from right to left keeps its own order (300.2 GB, not
// GB 300.2): the sizes and times are isolated as left to right there (a Go notice does the same)
const isolate = text => languageInfo(state.lang)[3] ? "\u2066" + text + "\u2069" : text;
// the languages that write the decimal mark as a comma (8,4 GB in Spanish); the notice at the end
// of a queue writes sizes the same way (sizeText in notify.go)
const decimalComma = ["ru", "de", "es", "fr", "pt", "it"];
// a size as NXPress writes it: steps of 1024, no decimals for bytes and one from KB on, rounded
// half away from zero, no thousands separator
function size(bytes) {
  const units = ["B", "KB", "MB", "GB", "TB"];
  let value = Number(bytes) || 0, unit = 0;
  while (value >= 1024 && unit < units.length - 1) { value /= 1024; unit++; }
  let text = unit ? (Math.round(value * 10) / 10).toFixed(1) : String(Math.round(value));
  if (decimalComma.includes(state.lang)) text = text.replace(".", ",");
  return isolate(text + " " + units[unit]);
}
function time(seconds) {
  if (seconds < 60) return isolate(seconds + " s");
  const m = Math.floor(seconds / 60), s = seconds % 60;
  return isolate(m < 60 ? `${m} min ${s} s` : `${Math.floor(m / 60)} h ${m % 60} min`);
}
// the language of the window: the one chosen if it is one the window has, else the one of the system
const chooseLanguage = chosen => isLanguage(chosen) ? chosen : systemLanguage(navigator);
const message = error => String((error && error.message) || error || "");
const baseName = path => String(path).split(/[\\/]/).filter(Boolean).pop() || String(path);
// a path in a field cut at its start (direction: rtl) keeps its order with a mark of left to
// right at both ends, as in NXPress: else "E:\" shows as "\:E"
const ltr = path => "\u200E" + path + "\u200E";
// paths are the same on Windows whatever their case
const pathKey = path => (windows ? String(path).toLowerCase() : String(path));

// ---- the rows of the list ----------------------------------------------------------------------

// the rows made so far: each row keeps its number (seq), the order it was added, for a list sorted back to that order
let rowsMade = 0;
function newRow(path, section) {
  const tr = $("row-template").content.firstElementChild.cloneNode(true);
  const row = { path, section, seq: ++rowsMade, game: null, error: "", state: "", detail: "", step: "", phase: "", offset: 0, done: 0, total: 0, out: "", outSize: 0, homebrew: false, warnings: [], renameTo: "", renameBlock: "",
    repair: null, repairSize: 0, names: [], estimates: {}, to: "", toKept: "", tr };
  tr.querySelector(".remove button").addEventListener("click", () => removeRow(row));
  tr.querySelector(".report").addEventListener("click", () => copyReport([row], row.section));
  tr.querySelector(".compare").addEventListener("click", () => compareLevels(row));
  tr.querySelector(".add-dlc").addEventListener("click", () => addDlcTo(row));
  tr.querySelector(".to-verify").addEventListener("click", () => takeTo(row, "verify"));
  tr.querySelector(".repair").addEventListener("click", () => startQueue("repair", [row]));
  tr.querySelector(".to-add-dlc").addEventListener("click", () => growRow(row, "add_dlc"));
  tr.querySelector(".to-update").addEventListener("click", () => growRow(row, "update"));
  tr.querySelector(".to-compact").addEventListener("click", () => compactRow(row));
  tr.querySelector(".to-hide-backups").addEventListener("click", () => setBackupsHidden(row, true));
  tr.querySelector(".to-drop-backups").addEventListener("click", () => dropBackupsRow(row));
  tr.querySelector(".to-compare").addEventListener("click", () => compareFromDetails(row));
  // the card of Details takes the game to Convert, where its To says what it becomes
  tr.querySelector(".to-convert").addEventListener("click", () => takeTo(row, "convert"));
  // the To of a row of Convert, chosen by hand
  tr.querySelector(".to-pick").addEventListener("change", event => setTo(row, event.target.value));
  tr.querySelector(".grow-anyway").addEventListener("click", () => growAnyway(row));
  // Send to the console opens the Console section with the .p5z marked
  tr.querySelector(".to-send").addEventListener("click", () => openConsoleWith([row.path]));
  tr.querySelector(".send-discard").addEventListener("click", () => discardOnConsole(row));
  // a row of the Console section: marked to send, and one that needs repair opens in Details
  tr.querySelector(".pick").addEventListener("change", event => pickRow(row, !!event.target.checked));
  tr.querySelector(".open-details").addEventListener("click", () => repairInDetails(row));
  // a row of a list section has its menu (right-click, or the Menu key and Shift+F10 with the focus on it or inside
  // it): it can take the focus back from the menu, but a click on it leaves the focus where it was
  if (sectionKeys.includes(section)) {
    tr.setAttribute("tabindex", "-1");
    tr.addEventListener("contextmenu", event => rowContextMenu(row, event));
    tr.addEventListener("focus", event => {
      if (event.target !== tr || givingFocus) return;
      const was = event.relatedTarget;
      if (was && was.isConnected && typeof was.focus === "function") was.focus(); else tr.blur();
    });
  }
  // the entrance of a row and the pop of what it saved play once: a row put back in the list
  // (every render puts them all back) does not play them again
  tr.addEventListener("animationend", event => {
    if (event.animationName === "row-in") tr.classList.remove("enter");
    if (event.animationName === "pop") event.target.classList.remove("pop");
  });
  return row;
}

// the engine is asked of a few games at a time: each is two short runs of maxpack-core
const describeAtOnce = 3;
const toDescribe = [];
let describing = 0;
function describe(row) {
  toDescribe.push(row);
  nextDescribe();
}
function nextDescribe() {
  while (describing < describeAtOnce && toDescribe.length) {
    const row = toDescribe.shift();
    if (!state.lists[row.section].includes(row)) continue;
    describing++;
    go.call(row.section === "details" ? "Details" : "Describe", row.path)
      .then(game => {
        row.game = game;
        if (row.section === "details") row.repair = game.Repair || null;
        // what a game of Convert becomes: Convert all to when it can; what the watched folder brings, Settings' Mode,
        // never the original dump. A To it can still become stays (a row read again)
        if (row.section === "convert" && !destinationsOf(row).includes(row.to)) {
          // a game the reviewer of Details took here with its DLC becomes a .p5z, so they go inside it
          row.to = row.wantTo && destinationsOf(row).includes(row.wantTo) ? row.wantTo : defaultTo(row, row.watched ? savedMode() : state.convertAll);
          row.wantTo = "";
          row.toKept = "";
        }
        // the engine found a change of it that had stopped halfway (a power cut) and undid it
        if (game && game.Recovered) toast(t("recoveredToast")(game.Name || baseName(row.path)));
      }, error => { row.error = message(error); })
      .then(() => (row.section === "verify" && protectable(row.game) ? readRepair(row) : null))
      .finally(() => {
        describing--;
        // a row read has its name and size now: a sort chosen takes it to its place, once the reads stop for a moment
        sortSoon(row.section);
        // in Convert a DLC goes inside the games of its title ID: what each row says may change
        paintRows(row.section === "convert" ? [row, ...state.lists.convert.filter(other => other !== row)] : [row]);
        // a game packed already brings the choice of what becomes of its packs
        if (row.section === "convert" && packedZstd(row.game)) paintPackedChoice();
        paintSummary();
        paintStart();
        // a game added to the section whose queue runs joins it (not a repair, nor repair data being
        // added: a game is not given those unasked); one of Rename shows its new name
        if (row.game && running() && state.job.section === row.section && !state.job.rows.includes(row) && !["repair", "protect"].includes(state.job.mode) && !row.watched) join(row);
        if (row.watched) watchSoon();
        if (row.section === "rename") planRenames();
        // a game of Details is reviewed: what is next to it, and what it says of itself
        if (row.section === "details") reviewRow(row);
        nextDescribe();
      });
  }
}

// readRepair asks the window what repair data a .p5z or an image of the list has next to it
async function readRepair(row) {
  row.repair = await go.call("RepairInfo", row.path).catch(() => null);
  paintRow(row);
  if (state.section === row.section) paintOptions();
}

// addPaths adds games to the list of a section, each once; what was added is never hidden by the section's find or
// filter (they go back to all), but for the watched folder's games (watched), which come unasked
function addPaths(section, paths, watched) {
  const list = state.lists[section];
  const have = new Set(list.map(row => pathKey(row.path)));
  const fresh = [];
  let added = 0;
  for (const path of paths || []) {
    if (typeof path !== "string" || have.has(pathKey(path))) continue;
    have.add(pathKey(path));
    const row = newRow(path, section);
    row.tr.classList.add("enter");
    list.push(row);
    fresh.push(row);
    describe(row);
    added++;
  }
  if (added && !watched) resetView(section);
  // a sort chosen takes the rows added to their place, in a section not open too: Start takes them in that order
  if (added && sortFree(section)) sortList(section);
  paintRows(fresh);
  if (added) render();
  return added;
}

async function expandAndAdd(paths, section) {
  if (!paths || !paths.length) return 0;
  const found = await go.call("Expand", paths, section).catch(error => { toast(message(error)); return []; });
  return addPaths(section, found);
}

// the section open shows what came; when it took nothing and another did, that one opens; the one
// the Explorer asked for (its menu, a double click on a .p5z) opens whatever was open, with its game
function showAdded(took, asked, paths) {
  const count = Object.values(took).reduce((sum, n) => sum + n, 0);
  if (asked && state.lists[asked]) {
    // the game asked for is never hidden by the section's find or filter
    resetView(asked);
    if (state.section !== asked) setSection(asked); else render();
    const wanted = new Set((paths || []).map(pathKey));
    const row = state.lists[asked].find(row => wanted.has(pathKey(row.path)));
    if (row && row.tr.scrollIntoView) row.tr.scrollIntoView({ block: "nearest" });
    return;
  }
  if (took[state.section]) return;
  const section = ["convert", "verify", "details"].find(name => took[name]);
  // the section that opens to show what came shows all of it
  if (section) { resetView(section); setSection(section); }
  if (count) toast(t("added")(count));
}

// the spaces the files given to MaxPack go to (see routing.go)
const given = ["convert", "verify", "details"];

// files that reach the window: given to MaxPack (dropped on it, sent to it, from the menu of the
// Explorer or a .p5z opened with a double click), or to another MaxPack while this one was open
async function addSent(files) {
  if (!files) return;
  const took = {};
  for (const section of given) took[section] = await expandAndAdd(files[section], section);
  showAdded(took, files.show, files.show ? files[files.show] : null);
}

// the Verify and Convert of the card of a game in Details: the game goes to that section, which opens
// with it
function takeTo(row, section) {
  // the game taken there is never hidden by that section's find or filter
  resetView(section);
  addPaths(section, [row.path]);
  setSection(section);
  const there = state.lists[section].find(other => pathKey(other.path) === pathKey(row.path));
  if (there && there.tr.scrollIntoView) there.tr.scrollIntoView({ block: "nearest" });
}

// files dropped on the window: to the section open in Verify, Details and Rename; else to Convert, a .p5z
// too (as the files given to MaxPack from outside the window, see addSent); on the Console section, its .p5z and
// images (sendable) go under Other files, marked, and nothing else goes anywhere
async function dropped(paths) {
  showDrop(false);
  // the Saves section uploads the backups dropped on it, one after another, and takes in the saves of a zip
  // somebody else made (as its button does)
  if (state.section === "saves") {
    const plan = savesDropPlan(paths);
    if (plan.other) toast(t("savesDropOnly"));
    for (const p of plan.upload) await savesUpload(p);
    for (const p of plan.take) await savesImportFile(p);
    return;
  }
  if (state.section === "console") {
    // a .pkg goes to the install queue, the rest as before
    const packages = canPkgQueue() ? (paths || []).filter(isPackageFile) : [];
    const rest = (paths || []).filter(path => !packages.includes(path));
    const taken = rest.filter(sendable);
    if (taken.length < rest.length) toast(t("dropConsoleOnlyP5z"));
    if (packages.length) await pkgqAdd(packages);
    if (taken.length) await openConsoleWith(taken);
    return;
  }
  if (state.section === "compare") {
    const p5z = await go.call("Expand", paths || [], "compare").catch(() => []);
    if (!await compareTake(p5z)) toast(t("compareDropOnly"));
    return;
  }
  if (state.section === "verify" || state.section === "details" || state.section === "rename") {
    if (!await expandAndAdd(paths, state.section)) toast(t("dropNothing"));
    return;
  }
  const convert = await expandAndAdd(paths, "convert");
  if (!convert) toast(t("dropNothing"));
  else showAdded({ convert });
}

function removeRow(row) {
  const job = state.job;
  if (running() && job.rows.includes(row)) {
    if (!notStarted.includes(row.state)) return;
    // not started yet: out of the queue, then out of the list
    go.call("Unqueue", job.section, job.rows.indexOf(row)).then(out => {
      if (!out) return;
      row.unqueued = true;
      dropRow(row);
    }, error => toast(message(error)));
    return;
  }
  dropRow(row);
}
function dropRow(row) {
  const list = state.lists[row.section];
  const at = list.indexOf(row);
  if (at >= 0) list.splice(at, 1);
  // the last row gone takes the find and the filter with it, as Clear does: the games added next are not hidden
  if (!list.length) resetView(row.section);
  if (estimating && estimating.row === row) stopEstimate();
  render();
}

function clearList() {
  if (state.busy) return;
  if (estimating && estimating.row.section === state.section) stopEstimate();
  state.lists[state.section] = [];
  // the find box and the filter go with the rows they were for
  resetView(state.section);
  if (state.job && state.job.section === state.section && !running()) state.job = null;
  render();
}

// ---- the menu of a row ---------------------------------------------------------------------------

// the name a row shows: its game's, else its file's until it is read
const shownName = row => (row.game && row.game.Name) || baseName(row.path);
// whether the ✕ of a row is disabled: a game of the queue running that started or ended (Skip this stops the one at
// work, Cancel all of them)
const removeLocked = row => running() && state.job.rows.includes(row) && !notStarted.includes(row.state);
// whether a detail ("code; code: what; ...") has the code, as hasPart of the window does
const hasPart = (detail, code) => String(detail || "").split("; ").some(part => part === code || part.startsWith(code + ": "));

// the menu open on a row of a list section, one at a time: its row, its items ({ key, group, disabled, run, el }), the
// one with the focus, and what had the focus before it opened, which gets it back. givingFocus lets a row take the
// focus back (a click on a row never does), and keyMenu is the row whose menu the Menu key or Shift+F10 opened last,
// and when: the contextmenu event the key brings on that row just after is not a right-click
const rowMenu = { row: null, items: [], at: -1, back: null, place: -1 };
const keyMenu = { row: null, at: 0 };
let givingFocus = false;

// the items of a row's menu, in groups: where it is; what can be copied of it (its title ID only when it has one);
// Skip this for the game at work, or Take it out of the queue for one that waits in it; Verify only this in Verify with
// nothing running; and Remove from the list, disabled when the ✕ is. An item that does not apply is left out
function rowMenuItems(row) {
  // a queue being cancelled skips nothing more and takes nothing out: it ends whole
  const job = state.job, queued = running() && !state.cancelling && job.section === row.section && job.rows.includes(row), id = titleOf(row.game);
  const groups = [
    [["menuShow", () => showFile(row.state === "ok" && row.out ? row.out : row.path)]],
    [id && ["menuCopyId", () => copyText(id)], ["menuCopyName", () => copyText(shownName(row))], ["menuCopyPath", () => copyText(row.path)]],
    [queued && working.includes(row.state) && ["menuSkip", () => skipRow(row)],
      queued && notStarted.includes(row.state) && !row.requeuing && ["menuUnqueue", () => unqueueRow(row)]],
    [row.section === "verify" && !state.busy && verifiable(row.game) && ["menuVerifyOnly", () => startQueue("", [row])]],
    [["menuRemove", () => removeRow(row), removeLocked(row)]],
  ];
  return groups.flatMap((group, n) => group.filter(Boolean).map(([key, run, disabled]) => ({ key, group: n, disabled: !!disabled, run })));
}

// a right-click on a row opens its menu at the pointer (the contextmenu the Menu key brings was handled by its keydown)
function rowContextMenu(row, event) {
  if (!sectionKeys.includes(row.section) || (keyMenu.row === row && Date.now() - keyMenu.at < 300)) return;
  event.preventDefault();
  openRowMenu(row, { x: event.clientX, y: event.clientY });
}

// openRowMenu opens the menu of a row of the section shown: at a place (a right-click), or at the row's start below
// its title (from the keyboard); the focus goes to its first item that can be used
function openRowMenu(row, at) {
  if (!sectionKeys.includes(row.section) || row.section !== state.section) return;
  const back = rowMenu.row ? rowMenu.back : document.activeElement;
  const menu = $("row-menu"), items = rowMenuItems(row), nodes = [];
  items.forEach((item, n) => {
    if (n && item.group !== items[n - 1].group) {
      const line = document.createElement("div");
      line.className = "row-menu-line";
      line.setAttribute("role", "separator");
      nodes.push(line);
    }
    const button = document.createElement("button");
    button.type = "button";
    button.className = "row-menu-item";
    button.setAttribute("role", "menuitem");
    button.tabIndex = -1;
    button.textContent = t(item.key);
    button.disabled = item.disabled;
    if (item.disabled) button.setAttribute("aria-disabled", "true");
    button.addEventListener("click", () => runMenuItem(n));
    item.el = button;
    nodes.push(button);
  });
  menu.replaceChildren(...nodes);
  menu.setAttribute("aria-label", shownName(row));
  Object.assign(rowMenu, { row, items, at: -1, back, place: state.lists[row.section].indexOf(row) });
  menu.hidden = false;
  placeRowMenu(row, at);
  focusMenuItem(nextMenuItem(-1, 1));
}

// the menu inside the window: at the place given, else at the row's start (its end, right to left) below its title;
// one that would go past the bottom opens above the place
function placeRowMenu(row, at) {
  const menu = $("row-menu"), width = Number(menu.offsetWidth) || 0, height = Number(menu.offsetHeight) || 0;
  const rtl = document.documentElement.dir === "rtl";
  let x = at ? at.x - (rtl ? width : 0) : 0, y = at ? at.y : 0;
  if (!at && typeof row.tr.getBoundingClientRect === "function") {
    const box = row.tr.getBoundingClientRect(), title = row.tr.querySelector(".title");
    x = rtl ? box.right - width : box.left;
    y = title && typeof title.getBoundingClientRect === "function" ? title.getBoundingClientRect().bottom : box.top;
  }
  const right = (Number(window.innerWidth) || x + width + 8) - width - 8, bottom = (Number(window.innerHeight) || y + height + 8) - height - 8;
  if (y > bottom) y -= height;
  menu.style.left = Math.round(Math.max(8, Math.min(x, right))) + "px";
  menu.style.top = Math.round(Math.max(8, Math.min(y, bottom))) + "px";
}

// the next item that can be used from one (not counting it), going by step, round from the last to the first; -1 for none
function nextMenuItem(from, step) {
  const items = rowMenu.items, count = items.length;
  for (let k = 1; k <= count; k++) {
    const n = (((from + step * k) % count) + count) % count;
    if (!items[n].disabled) return n;
  }
  return -1;
}
function focusMenuItem(n) {
  if (n < 0) return;
  rowMenu.at = n;
  const button = rowMenu.items[n].el;
  if (button && typeof button.focus === "function") button.focus();
}

// runMenuItem closes the menu, giving the focus back, and does what its item says (not a disabled one)
function runMenuItem(n) {
  const item = rowMenu.items[n];
  if (!item || item.disabled) return;
  closeRowMenu(true);
  item.run();
}

// closeRowMenu closes the menu; giveBack gives the focus back to what had it (else to the row, while it is listed), and
// "opener" only to what had it, while it is in the document (the window lost the focus: nothing else is chosen for it)
function closeRowMenu(giveBack) {
  const row = rowMenu.row, back = rowMenu.back;
  if (!row) return;
  Object.assign(rowMenu, { row: null, items: [], at: -1, back: null, place: -1 });
  const menu = $("row-menu");
  menu.hidden = true;
  menu.replaceChildren();
  if (!giveBack) return;
  const listed = row.section === state.section && state.lists[row.section].includes(row);
  const target = back && back !== document.body && back.isConnected !== false ? back : listed && giveBack !== "opener" ? row.tr : null;
  if (!target || typeof target.focus !== "function") return;
  givingFocus = true;
  try { target.focus(); } finally { givingFocus = false; }
}

// the keys of the menu open: Up and Down (round), Home and End, Enter and Space run, Esc closes, Tab closes and goes
// on from what had the focus. It tells whether the key was the menu's
function menuKey(event) {
  const key = event.key;
  if (key === "ArrowDown" || key === "ArrowUp") focusMenuItem(nextMenuItem(rowMenu.at, key === "ArrowDown" ? 1 : -1));
  else if (key === "Home") focusMenuItem(nextMenuItem(-1, 1));
  else if (key === "End") focusMenuItem(nextMenuItem(rowMenu.items.length, -1));
  else if (key === "Enter" || key === " ") runMenuItem(rowMenu.at);
  else if (key === "Escape") closeRowMenu(true);
  else if (key === "Tab") { closeRowMenu(true); return true; }
  else return false;
  event.preventDefault();
  return true;
}

// the menu closes once its row is painted away: removed, its section left, hidden by the find, or moved in the list
// (a sort, the queue's order kept), which would leave the menu where the row was
function checkRowMenu() {
  const row = rowMenu.row;
  if (row && (state.section !== row.section || (state.lists[row.section] || []).indexOf(row) !== rowMenu.place || row.tr.classList.contains("find-out"))) closeRowMenu(true);
}

// whether an element is the menu of a row or inside it
function inRowMenu(target) {
  const menu = $("row-menu");
  return !!target && (target === menu || rowMenu.items.some(item => item.el === target) || (typeof menu.contains === "function" && menu.contains(target)));
}

// a dialog opens modal with the menu of a row closed first: the keys are the dialog's
function showModal(dialog) {
  closeRowMenu(false);
  dialog.showModal();
}

// the row of the section shown that an element is, or is inside
const rowOfTarget = target => (sectionKeys.includes(state.section) ? (state.lists[state.section] || [])
  .find(row => row.tr === target || (typeof row.tr.contains === "function" && row.tr.contains(target))) : undefined);

// Show in folder: the file manager with the file chosen; one not there any more shows its folder (the window), and
// when that is gone too, the toast says so
function showFile(path) {
  go.call("ShowFile", path).catch(error => toast(message(error) === "not_there" ? t("fileGone") : message(error)));
}
// the Copy items put the text on the clipboard through the window, and say what was copied
function copyText(text) {
  go.call("CopyText", text).then(() => toast(t("copied")(text)), error => toast(message(error)));
}
// Skip this: the game at work stops as a Cancel stops it and the queue goes on; its row ends Skipped (skipped_now) when
// the window says so. The toast says it once the window took it, as the stop can take a moment; a menu left open while
// its game ended asks nothing
function skipRow(row) {
  const job = state.job;
  if (!running() || state.cancelling || !job.rows.includes(row) || !working.includes(row.state)) return;
  go.call("Skip", job.section, job.rows.indexOf(row)).then(out => { if (out) toast(t("skipping")(shownName(row))); }, error => toast(message(error)));
}
// Take it out of the queue: a game that waits leaves the queue (its place keeps a mark, as requeue does) and stays in
// the list, as it was before Start; a watched one is held, so the watched folder does not bring it back until it changes
function unqueueRow(row) {
  const job = state.job, at = job ? job.rows.indexOf(row) : -1;
  if (!running() || at < 0 || !notStarted.includes(row.state)) return;
  go.call("Unqueue", job.section, at).then(out => {
    if (!out || state.job !== job || job.rows[at] !== row) return;
    job.rows[at] = { unqueued: true, state: "", game: row.game, path: row.path };
    Object.assign(row, { state: "", detail: "" });
    if (row.watched) row.watchHeld = true;
    paintRow(row);
    paintStart();
    paintSummary();
  }, error => toast(message(error)));
}

// ---- how far a game is -------------------------------------------------------------------------

// the steps of a game in a queue, each a part of its bar (stepsOf in progress.go): what is made is
// verified before it takes its name, but the original dump, which the engine checks as it writes
// it; an image is read back by the engine first; a .p5z or an image with repair data gets it once
// in its place; a .p5z is verified before it gets repair data, and after it is repaired
function stepsOf(job) {
  // an .ffpkg, an .ffpfs and an .ffpfsc are made as an .exfat is, and converted to as an .exfat is
  const mode = ["ffpkg", "ffpfs", "ffpfsc"].includes(job.mode) ? "exfat" : converts(job.mode) ? "convert" : job.mode;
  if (mode === "p5z") return job.repair ? ["packing", "verifying", "protecting"] : ["packing", "verifying"];
  if (mode === "exfat") return job.repair ? ["packing", "reading_back", "verifying", "protecting"] : ["packing", "reading_back", "verifying"];
  // a .p5z or a MaxPack image converted to an image: its packs copied as they are, read back by the engine, then verified
  if (mode === "convert") return ["converting", "reading_back", "verifying"];
  if (mode === "folder" || mode === "console" || mode === "pkg") return [mode === "console" ? "unpacking" : "packing", "verifying"];
  if (mode === "verify") return ["verifying"];
  if (mode === "protect") return ["verifying", "protecting"];
  if (mode === "repair") return ["repairing", "verifying"];
  if (grows.includes(mode)) return job.repair ? ["growing", "verifying", "protecting"] : ["growing", "verifying"];
  // a .p5z compacted: copied without the room it does not use, the copy verified, and its repair data made again
  if (mode === "compact") return job.repair ? ["compacting", "verifying", "protecting"] : ["compacting", "verifying"];
  // a .p5z sent: its bytes go to the console, which then verifies them
  if (mode === "send") return ["sending", "verifying"];
  return ["unpacking"];
}
// how far the step at work is, from 0 to 1: the phases of a step follow one another (copying the
// loose files, then packing the rest) and their bytes add up to the size of the game; the other
// steps go through the bytes of the file they read
function stepShare(row) {
  if (!row.total) return 0;
  const bySize = (row.step === "packing" || row.step === "unpacking") && row.game;
  const whole = Math.max(row.offset + row.total, bySize ? row.game.OriginalSize || 0 : 0);
  return Math.min(1, (row.offset + row.done) / whole);
}
// the steps of a game of a queue: of its own pair in a queue of Convert (its mode and repair data, kept at Start or as it
// joined), else of the queue's mode
function rowSteps(row, job) {
  return stepsOf({ mode: row.mode || job.mode, repair: row.mode ? row.repair : job.repair });
}
function rowShare(row, job) {
  if (ended.includes(row.state)) return 1;
  const steps = rowSteps(row, job), index = steps.indexOf(row.step);
  return index < 0 ? 0 : (index + stepShare(row)) / steps.length;
}
// the games of a queue, without the ones taken out of it before their turn
const inQueue = job => job.rows.filter(row => row && !row.unqueued);
// how far the queue is (never going back), and the seconds left at the speed of the engine
function progressOf(job) {
  let whole = 0, done = 0;
  for (const row of inQueue(job)) {
    const weight = rowSteps(row, job).length * Math.max(1, row.game ? (job.mode === "send" ? sendSize(row) : row.game.OriginalSize) : 1);
    whole += weight;
    done += rowShare(row, job) * weight;
  }
  job.shown = Math.max(job.shown || 0, whole ? done / whole : 0);
  const rest = job.mode === "send" ? sendLeft(job) : whole - done;
  return { share: job.shown, left: job.rate > 0 ? rest / job.rate : 0 };
}
// the bytes of a send still to go over the network: the speed is the network's, and the console verifies what it
// got at its own drive's, so that step is left out
function sendLeft(job) {
  let rest = 0;
  for (const row of inQueue(job)) {
    if (ended.includes(row.state) || row.step === "verifying") continue;
    rest += sendSize(row) * (row.step === "sending" ? 1 - stepShare(row) : 1);
  }
  return rest;
}

// ---- what a game says ----------------------------------------------------------------------------

// what a game is, by the kind the engine gives it: a folder (a dump, or compressed), a .p5z, or an
// image, which the engine tells by its contents whatever its extension says
function kindName(game) {
  let name;
  switch (game.Kind) {
    case "p5z": return ".p5z";
    case "folder": case "": case undefined: name = game.Packed || game.Packs === "lz4" ? t("kindPacked") : t("kindDump"); break;
    default: name = imageName(game.Kind);
  }
  // a DLC, with files of its own or a license only
  return isDlc(game) ? name + " · " + t(game.DLCData ? "kindDlc" : "kindDlcLicense") : name;
}
// a game packed already: one with zstd packs (Dump Forge, Alembic, a folder for the console, also in an image)
// is compressed from the files it was made of, again or with its packs kept (KeepPacks); one with LZ4 packs
// (ampr_emu, exFAT2AMPR) from its files too, always again (LZ4 chunks cannot go in as they are); what an
// engine that did not say its packs saw packed cannot be
const packedZstd = game => !!game && game.Kind !== "p5z" && game.Packs === "zstd";
const packedAlready = game => !!game && game.Kind !== "p5z" && (game.Packs === "zstd" || game.Packs === "lz4");
const cannotCompress = game => !!game && !!game.Packed && !packedZstd(game);
// what the row of a game packed already says of it: "already packed (zstd, level 5)", or without the level
// when its header gives none; "already packed (LZ4)"
function packedNote(game) {
  if (packedAlready(game) && game.Packs === "lz4") return t("packedLz4");
  if (!packedZstd(game)) return "";
  const level = Number(game.PackedLevel) || 0;
  return level >= 1 && level <= 22 ? t("packedZstd")(level) : t("packedZstdOnly");
}
// an image by its kind: exFAT, UFS2, PFS, a PFS container that holds one of them, or a PS5 package
function imageName(kind) {
  switch (kind) {
    case "exfat": return t("kindImage");
    case "ufs2": return t("kindUfs2");
    case "pfs": return t("kindPfs");
    case "pfsc": return t("kindPfsc");
    case "fpkg": return t("kindFpkg");
  }
  return t("kindOther");
}
const imageKinds = { exfat: ".exfat", ufs2: ".ffpkg", pfs: ".ffpfs", pfsc: ".ffpfsc", fpkg: ".pkg" };
// what a game took before it was compressed, as the end card and what it saved count it (Item.SizeBefore
// in jobs/plan.go): an image's file on disk, what the disk gets back, never more; a folder, the game.
// 0 for an image whose file is not known: nothing is claimed for it
function sizeBefore(game) {
  return Number(imageKinds[game.Kind] ? game.ImageSize : game.OriginalSize) || 0;
}
// what a game of a list takes on disk, as the system's file manager says it: an image's or a package's
// file (which a compressed one makes less than the game in it), else the game
const onDisk = game => Number(imageKinds[game.Kind] && Number(game.ImageSize) > 0 ? game.ImageSize : game.OriginalSize) || 0;
// for a compressed image or package, whose file is not the game's size, what the game takes unpacked,
// said beside what its file takes; "" for anything else (one not compressed differs from its game by its
// room and padding only), or within 1 % of it
function unpackedNote(game) {
  const file = onDisk(game), unpacked = Number(game.OriginalSize) || 0;
  if (!imageKinds[game.Kind] || !game.Compressed || !file || !unpacked || Math.abs(unpacked - file) <= file / 100) return "";
  return t("unpackedSize")(size(unpacked));
}
// the same for a game of a queue, with the DLC that went inside it, which what was made holds too (as
// the window counts what it saved); 0 when the game's is not known
function beforeOf(row) {
  const before = sizeBefore(row.game);
  return before ? before + (Number(row.dlcSentSize) || 0) : 0;
}
// a compressed image (a PFS container, or a PFS image whose files are PFSC-compressed) takes less
// than the game in it, so what a level saves against the game is more than against its file; a PS5
// package's file is not the game's size either (compressed, or with its own padding)
const compressedImage = game => (game.Kind === "pfsc" || game.Kind === "pfs" && !!game.Compressed || game.Kind === "fpkg") && Number(game.ImageSize) > 0;
// a 32-character passcode a PS5 package can have, as the engine takes it (or "", the default)
const validPasscode = p => p === "" || /^[\x21-\x7e]{32}$/.test(p);
// what the page says of an error: a package that needs another passcode says where to give it
const errorText = raw => (/--passcode/.test(raw) ? t("detail_passcode") : raw);
// the extension of an image as the user has it, else the one of its kind
const imageExt = game => ((/\.[^.\\/]+$/.exec(game.Path || "") || [""])[0] || imageKinds[game.Kind] || "").toLowerCase();
// what something made of a compressed image of made bytes takes against its file ("vs your .ffpfsc:
// −8%", or "+3%" when it is bigger); "" for anything else, where the saving is already against what it takes
function vsImage(game, made) {
  if (!compressedImage(game)) return "";
  const image = Number(game.ImageSize), change = Math.round(Math.abs(1 - made / image) * 100);
  return t("vsImage")(imageExt(game), made <= image ? t("smallerBy")(change) : t("largerBy")(change));
}

// ---- what a game of Convert becomes: its To -------------------------------------------------------

// what Settings makes: an .exfat image unless Mode says a .p5z, a folder or an .ffpkg, .ffpfs or .ffpfsc the engine
// writes (any other mode, an old or a broken one, is the .exfat, as the window reads it, and nothing is written: Ruling 8,
// as effectiveMode in page.go). Convert all to starts at it, and the watched folder makes it (it never unpacks a game)
const savedMode = () => {
  const mode = state.settings.Mode;
  const writes = { folder: true, p5z: true, ffpkg: canFfpkg(), ffpfs: canFfpfs(), ffpfsc: canFfpfsc(), pkg: canPkg() };
  return writes[mode] ? mode : "exfat";
};
// the name of what a game becomes, as Convert all to and the To of a row say it
const toLabel = to => t({ exfat: "forExfat", p5z: "forP5z", ffpkg: "forFfpkg", ffpfs: "forFfpfs", ffpfsc: "forFfpfsc", pkg: "forPkg",
  folder: "toConsole", original: "toOriginal" }[to]) || "";
// what a game can become, as the window says it (jobs.Destinations), in the order offered: none for a DLC, which goes
// inside its game, nor for a game Convert does not take
const gameDestinations = game => (game && !isDlc(game) && Array.isArray(game.Destinations) && game.Destinations) || [];
const destinationsOf = row => gameDestinations(row && row.game);
// what a row becomes when nothing else is said (jobs.DefaultTo): all when it can, else the first it can, else ""
function defaultTo(row, all) {
  const list = destinationsOf(row);
  return list.includes(all) ? all : list[0] || "";
}
// the mode a game runs with to become to (jobs.PairMode, Ruling 2): a .p5z, or a MaxPack image but an .ffpfsc, to an
// .exfat is "convert", to an .ffpkg "convert_ffpkg", to an .ffpfs "convert_ffpfs" (never to its own format, which its
// Destinations do not offer); a .p5z to a folder is "console"; anything else is what it becomes ("exfat", "p5z",
// "ffpkg", "ffpfs", "ffpfsc", "pkg", "folder", "original"); "" for no pair
function modeOfPair(game, to) {
  if (!gameDestinations(game).includes(to)) return "";
  const converted = { exfat: "convert", ffpkg: "convert_ffpkg", ffpfs: "convert_ffpfs" }[to];
  const image = maxpackImage(game) && game.Kind !== "pfsc" && imageKinds[game.Kind] !== "." + to;
  if (converted && (game.Kind === "p5z" || image)) return converted;
  if (game.Kind === "p5z" && to === "folder") return "console";
  return to;
}
// a mode that packs a game: only those take its DLC, its level and its packs
const packs = mode => ["exfat", "p5z", "ffpkg", "ffpfs", "folder"].includes(mode);
// a mode that writes the game's own files only (jobs.gameFilesOnly): an .ffpfsc, a .pkg; no level, packs, runtime nor DLC
const gameFilesOnly = mode => mode === "ffpfsc" || mode === "pkg";
// a mode that compresses a game (jobs.Compresses): one that packs, or one of the game's own files (zlib, Kraken)
const compresses = mode => packs(mode) || gameFilesOnly(mode);
// whether a game made by mode may lose its original (jobs.LosesOriginal, Ruling 14): when the mode compresses, but a
// .p5z made into an .ffpfsc or a .pkg keeps it
const losesOriginal = (game, mode) => compresses(mode) && !(gameFilesOnly(mode) && !!game && game.Kind === "p5z");
// a mode whose .p5z or image Convert gives repair data: one made by compressing, but a folder or a .pkg
const takesRepair = mode => compresses(mode) && mode !== "folder" && mode !== "pkg";
// a mode that converts a .p5z or a MaxPack image to an image without packing it again
const converts = mode => ["convert", "convert_ffpkg", "convert_ffpfs"].includes(mode);
// what a row packs to: its To when its pair packs, else ""
const packTo = row => (row && packs(modeOfPair(row.game, row.to)) ? row.to : "");
// a row whose To cannot change now: a game made; any while a queue is planned and asked about (from Plan to Start), or a
// comparison is at work; one in the queue that runs that has started and not ended (one of Convert that waits its
// turn can change it: requeue)
const waitsInQueue = row => running() && state.job.section === "convert" && state.job.rows.includes(row) && notStarted.includes(row.state) && !row.requeuing;
const toLocked = row => row.state === "ok" || (state.busy && !running()) || (running() && state.job.rows.includes(row) && !ended.includes(row.state) && !waitsInQueue(row));
// a row's To chosen by hand: what Convert all to said of it goes, and a row that ended without being made starts again.
// planning: the queue being planned changes it (FAT32's Use a folder), which nothing else may do then
function setTo(row, to, planning) {
  if ((planning ? row.state === "ok" : toLocked(row)) || !destinationsOf(row).includes(to)) return;
  if (!planning && waitsInQueue(row)) return requeue(row, to);
  row.to = to;
  row.toKept = "";
  if (ended.includes(row.state) && row.state !== "ok") Object.assign(row, { state: "", detail: "", out: "", outSize: 0, warnings: [], names: [] });
  paintRow(row);
  paintStart();
  paintSummary();
  // what it would give is of its new To: asked once this change is done and nothing else runs
  Promise.resolve().then(askEstimates);
}
// a game that waits in the queue and gets another To: out of the queue (its place keeps a mark, as the window's
// places do), then in again at its end with the new To. When it started meanwhile, it keeps its To
function requeue(row, to) {
  if (row.to === to) return;
  const job = state.job, at = job.rows.indexOf(row);
  row.requeuing = true;
  paintRow(row);
  go.call("Unqueue", job.section, at).then(out => {
    row.requeuing = false;
    if (out && state.job === job && job.rows[at] === row) {
      job.rows[at] = { unqueued: true, state: "", game: row.game, path: row.path };
      Object.assign(row, { to, toKept: "", state: "" });
      join(row);
    }
    paintRow(row);
    paintStart();
    paintSummary();
  }, error => {
    row.requeuing = false;
    paintRow(row);
    toast(message(error));
  });
}
// Convert all to: every row that can become it does; the others keep theirs, each saying why, with one toast. It is
// kept in Settings unless it is the original dump (the watched folder never unpacks), and the rows the watched folder
// brought follow Settings, not an original dump. It gives how many rows kept theirs.
function convertAllTo(to) {
  state.convertAll = to;
  let kept = 0;
  for (const row of state.lists.convert) {
    const list = destinationsOf(row);
    if (!list.length || toLocked(row) || (row.watched && to === "original")) continue;
    if (list.includes(to)) {
      if (row.to !== to) setTo(row, to);
      row.toKept = "";
      continue;
    }
    kept++;
    row.toKept = t("toKept")(toLabel(to), toLabel(row.to));
  }
  if (to !== "original") keep({ Mode: to });
  if (kept) toast(t("convertAllKept")(kept));
  render();
  return kept;
}

// the warnings of a game in its section: the ones of the list, and the ones of its plan
function rowWarnings(row) {
  const game = row.game, list = [];
  if (!game) return list;
  // a DLC of Convert: why it goes inside no game, or not inside the one that started without it
  if (row.section === "convert" && isDlc(game)) {
    if (dlcErrorOf(row)) return list;   // said as the error of its row
    const { games, late } = dlcStatus(row);
    if (!firstOfItsId(row)) list.push(t("dlcTwin"));
    // its game goes to an .ffpfsc or a .pkg, which take none (Ruling 11)
    else if (!games.length) list.push(ffpfscGamesOf(row).length ? t("detail_dlc_not_in_ffpfsc") : pkgGamesOf(row).length ? t("detail_dlc_not_in_pkg") : t("dlcNoGame")(titleOf(game)));
    if (late.length) list.push(t("dlcLate")(namesOf(late)));
    return list;
  }
  // a game packed already in a way Convert does not take, which can become nothing (a .p5z or an image MaxPack made
  // can: its To says what); one with zstd or LZ4 packs is no warning (its line says it)
  if (row.section === "convert" && cannotCompress(game) && !destinationsOf(row).length) list.push(t("detail_already_packed"));
  // a file compressed already that would come out no smaller, as its estimate says: said, never in the way
  const notSmaller = estimateWarning(row);
  if (notSmaller) list.push(notSmaller);
  // a dump that lacks files of its list makes a backup that lacks them too: said before
  // it is packed, which it still is
  if (row.section === "convert" && !cannotCompress(game)) {
    const c = game.Completeness;
    if (fromDumpTool(c)) list.push(...copyProblems(c));
    else if (missingOf(game)) list.push(t("warn_missing_files")(missingOf(game)));
  }
  // only a .p5z, a compressed folder or an image MaxPack made can be verified: what the engine says is none of them
  // (a dump, or an image named as a .p5z) has nothing to verify, and an image of another tool has no maxpack.sums
  if (row.section === "verify" && !verifiable(game)) list.push(t(gameImage(game) ? "detail_not_maxpack" : "detail_not_packed"));
  // only a folder or an .exfat needs ampr-emu-ng in its fakelib/: MaxPack for the console puts its own in
  // when it plays a .p5z. One that lacks it is given the one in use, when there is one
  // (a game packed already loses the runtime the other tool gave it; a .p5z converted keeps the one it has)
  const pair = row.section === "convert" ? modeOfPair(game, row.to) : "";
  const lacks = needsRuntime(pair) && !runtimeInUse()
    && (converts(pair) ? !game.HasZstdRuntime : !cannotCompress(game) && (packedAlready(game) || !game.HasZstdRuntime));
  // made without a runtime that reads zstd: its note says it already
  const told = row.state === "ok" && /(^|; )runtime_without_zstd($|; )/.test(row.detail);
  if ((lacks || row.warnings.includes("needs_runtime")) && !told) list.push(t("warn_needs_runtime"));
  for (const warning of row.warnings) if (warning !== "needs_runtime") list.push(t("warn_" + warning));
  return list;
}

// detailText says a detail of the window in the language: codes ("exists"), codes with what
// they are about ("tmp_not_deleted: <path>: <why>"), several joined by "; ", and the message of
// the engine when it is not a code; the console's own words of a send it refused stay one part, "; " and all
// (a .pkg's note of files left out and of an original kept has words of its own: mode is the mode of the row)
function detailText(detail, mode) {
  const text = String(detail || "");
  if (/^send_refused: /.test(text)) return partText(text);
  return text.split("; ").filter(Boolean).map(part => partText(part, mode)).join("; ");
}
function partText(part, mode) {
  let found = /^files_bad:(\d+)$/.exec(part);
  if (found) return t("detail_files_bad")(+found[1]);
  found = /^repair_not_possible: (\d+)$/.exec(part);
  if (found) return t("detail_repair_not_possible")(+found[1]);
  found = /^exit_(-?\d+)$/.exec(part);
  if (found) return t("detail_exit")(+found[1]);
  found = /^from_packed_kept:(\d+)$/.exec(part);
  if (found) return t("detail_from_packed_kept")(+found[1]);
  // an image: how many names it cannot hold (listed on the row), and how many files of the dump it lacks
  found = /^bad_names(_ffpkg|_pfs|_pkg)?:(\d+)$/.exec(part);
  if (found) return t("detail_bad_names" + (found[1] || ""))(+found[2]);
  found = /^files_skipped:(\d+)$/.exec(part);
  if (found) return t("detail_files_skipped" + (mode === "pkg" ? "_pkg" : ""))(+found[1]);
  if (part === "original_kept_not_stored" && mode === "pkg") return t("detail_original_kept_pkg");
  // the original dump of an .exfat: how many files of the dump the image did not keep
  found = /^not_stored:(\d+)$/.exec(part);
  if (found) return t("detail_not_stored")(+found[1]);
  found = /^send_letting_go: (\d+)$/.exec(part);
  if (found) return t("detail_send_letting_go")(+found[1]);
  // a .pkg the engine refused as bad input, not of a damaged MaxPack image: its reason, in the engine's words
  found = /^pkg_bad_input:\s*([\s\S]*)$/.exec(part);
  if (found) return t("detail_pkg_bad_input")(found[1]);
  // a file of the game where one of a dlc_emu setup goes: its name
  found = /^emu_taken(?:: (.+))?$/.exec(part);
  if (found) return t("detail_emu_taken")(found[1] || "");
  // the engine's own words of a failure it gave no code of its own ("io; engine_said: ..."): they are said as they are
  found = /^engine_said: ([\s\S]*)$/.exec(part);
  if (found) return found[1];
  found = /^watch_(other|older)_version: (\S+) (\S+)$/.exec(part);
  if (found) return t("detail_watch_" + found[1] + "_version")(found[2], found[3]);
  found = /^([a-z][a-z0-9_]*)(?:: ([\s\S]*))?$/.exec(part);
  // a note that is a warning of the package (pkg_over_450) has its words under warn_
  if (found && typeof texts.en["detail_" + found[1]] !== "string" && typeof texts.en["warn_" + found[1]] === "string") return t("warn_" + found[1]);
  if (found && typeof texts.en["detail_" + found[1]] === "string") {
    const rest = found[2] || "";
    if (found[1] === "verify_failed") return t("detail_verify_failed") + (rest ? ": " + partText(rest) : "");
    return t("detail_" + found[1]) + (rest ? ": " + rest : "");
  }
  return t("detail_other") + ": " + part;
}

// the names an image or a .pkg cannot hold, as the row lists them: each "path — why" (its reason in the language, else
// its code), then how many more there are of total, which the window does not give one by one. format is "exfat" for
// an .exfat, whose own rules some reasons name (badWhy_<why>_exfat: exFAT's characters, its 32 levels); the other
// formats, and none given, have the words that hold for any of them
function badNameLines(names, total, format) {
  const why = name => {
    const own = format ? "badWhy_" + name.why + "_" + format : "";
    if (own && typeof texts.en[own] === "string") return t(own);
    return typeof texts.en["badWhy_" + name.why] === "string" ? t("badWhy_" + name.why) : name.why;
  };
  const lines = (names || []).map(name => name.path + " — " + why(name));
  if (total > lines.length) lines.push(t("badNamesMore")(total - lines.length));
  return lines;
}

// ---- whether a game has every file of its list ---------------------------------------------------

// the files of its list a game lacks, as the engine counts them against the PlayGo table the game
// carries (sce_sys/playgo-hash-table.dat); 0 when it could not be checked, or was not said
function missingOf(game) {
  const c = game && game.Completeness;
  return c && c.Checkable ? Number(c.Missing) || 0 : 0;
}
// whether it was checked against the dump tool's list (ampr_emu.index), not the PlayGo table: it
// tells whether the copy has every file the dump tool wrote, with its size. Neither list proves more
// than what it lists (#11), so both are said with the same weight; a dump without the table is normal
const fromDumpTool = c => !!(c && c.Checkable && c.Source === "dump_index");
// #11: the engine says the PlayGo table was remade by whatever built the package (the game is a
// .pkg), so it lists the files that were there then: one more line in Details and Verify
const tableRebuilt = c => !!(c && c.Checkable && c.Source === "playgo" && c.TableRebuilt);
// what a copy lacks against the dump tool's list: the files missing, and the ones of another size
function copyProblems(c) {
  const list = [];
  if (Number(c.Missing) > 0) list.push(t("copyMissing")(Number(c.Missing)));
  if (Number(c.SizeMismatch) > 0) list.push(t("copyOtherSize")(Number(c.SizeMismatch)));
  return list;
}
// whether it is complete, for its card in Details: yes, how many are missing, or why it cannot be told;
// against the dump tool's list, whether the copy has every file it wrote
function completenessText(c) {
  if (fromDumpTool(c)) {
    const problems = copyProblems(c);
    return problems.length ? t("damagedCopy") + ": " + problems.join(", ") : t("dumpListAll")(c.Listed);
  }
  if (c.Checkable) return c.Missing ? t("completeNo")(c.Missing, c.Listed) : t("completeYes")(c.Listed);
  const why = { no_table: "completeNoTable", unknown_format: "completeUnknownFormat", damaged: "completeDamaged", unreadable: "completeUnreadable",
    dump_index_damaged: "completeDumpIndexDamaged", dump_index_mismatch: "completeDumpIndexMismatch", dump_index_packed: "completeDumpIndexPacked" }[c.Reason];
  return t(why || "completeOther");
}
// the facts of Details of a game against its list, as [name, value]: whether it is complete, whether
// a package's builder remade its list, what of it is not in the list and what dump tools left, with what Convert does with that: it
// leaves it out when the list proves it is not the game's, unless Settings keeps it. A .p5z only
// says what it has. None when the engine said nothing. A fact can have a third element: the keys of the
// lists of paths of the card (pathListKinds) that go under it.
function completenessFacts(game) {
  const c = game && game.Completeness;
  if (!c) return [];
  const dumpTool = fromDumpTool(c);
  const facts = [[t(dumpTool ? "factDumpList" : "factComplete"), completenessText(c), ["MissingPaths", "MismatchPaths"]]];
  if (tableRebuilt(c)) facts.push([t("factFileList"), t("tableRebuilt")]);
  // #7: the backups the dump tool listed and deleted after, which are not missing; #8: not once the user removed them
  // from Details (backupsHidden)
  const backups = dumpTool ? Number(c.DumpBackups) || 0 : 0;
  if (backups && !backupsHidden(game)) facts.push([t("factDumpBackups"), t("dumpBackupsOf")(backups), ["BackupPaths"]]);
  if (c.Checkable && c.ExtraCount) facts.push([t(dumpTool ? "factNotInDumpList" : "factExtra"), t("extraOf")(c.ExtraCount, size(c.ExtraBytes))]);
  if (c.LeftoverCount) {
    const what = t("leftoversOf")(size(c.LeftoverBytes), c.LeftoverCount);
    // only the PlayGo table proves they are not the game's
    const proven = c.Checkable && !dumpTool;
    const fate = game.Kind === "p5z" || cannotCompress(game) ? "" : !proven ? t("leftoversUnproven") : state.settings.KeepLeftovers ? t("leftoversKept") : t("leftoversOut");
    facts.push([t("factLeftovers"), fate ? what + " · " + fate : what]);
  }
  return facts;
}
// #8: whether the user removed the dump backups of a game from Details (Remove from Details), as the window says it
// (GameDetails.BackupsHidden: by the file, and only while the engine says the same list of them). It folds that one row
// of the card, and its list: the verdict, the other facts, the report, Verify and History say what they said, and the
// file is never changed
const backupsHidden = game => !!game && !!game.BackupsHidden;
// the line of a game of Verify: whether what it checked is complete, when that could be told; and,
// on a line of its own, whether a package's builder remade its list
function completeLineText(row) {
  const c = row.game && row.game.Completeness;
  if (row.section !== "verify" || !c || !c.Checkable) return "";
  if (fromDumpTool(c)) {
    const problems = copyProblems(c);
    return problems.length ? t("damagedCopy") + ": " + problems.join(", ") : t("dumpListAll")(c.Listed);
  }
  const text = c.Missing ? t("incompleteLine")(c.Missing, c.Listed) : t("completeLine")(c.Listed);
  return tableRebuilt(c) ? text + "\n" + t("tableRebuilt") : text;
}

// ---- DLC: they go inside their game ----------------------------------------------------------------

// a DLC (a package of additional content, or a dumped DLC folder), as the engine tells it: it is never
// compressed alone, but inside each game of its title ID in Convert that packs
const isDlc = game => !!game && game.Content === "dlc";
// the title ID a game or a DLC goes by: its own, else its content ID's ("PPSA00000" of
// "UP0000-PPSA00000_00-..."), as the engine matches them
const titleOf = game => (game && (game.TitleID || String(game.ContentID || "").slice(7, 16))) || "";
const readRow = row => !!row.game && !row.error;
// a content ID dlc_emu takes, as the engine checks it (mp_dlc_content_id_ok): 36 characters,
// XXXXXX-TITLEID00_00-LABEL of 16, letters and digits
const validContentId = id => /^[A-Za-z0-9]{6}-[A-Za-z0-9]{9}_[A-Za-z0-9]{2}-[A-Za-z0-9]{16}$/.test(String(id || ""));
// the games of Convert a "DLC" row has the content ID of: it is that game, not a DLC of it
const gamesItIs = row => state.lists.convert.filter(other => readRow(other) && !isDlc(other.game) && !!other.game.ContentID && other.game.ContentID === row.game.ContentID);
// why a DLC row of Convert goes inside no game, as an error of its own row ("" when it can go): the
// engine would refuse it, and so stop the whole game it went with
function dlcErrorOf(row) {
  if (row.section !== "convert" || !readRow(row) || !isDlc(row.game)) return "";
  // pack --dlc takes a DLC as it was dumped
  if (row.game.Packed || row.game.Packs) return t("detail_dlc_packed");
  if (!validContentId(row.game.ContentID)) return t("dlcBadId");
  const games = gamesItIs(row);
  return games.length ? t("dlcIsGame")(namesOf(games)) : "";
}
// a DLC row that can go inside a game
const goodDlc = row => readRow(row) && isDlc(row.game) && !dlcErrorOf(row);
// whether a DLC row of Convert is the first of the list with its content ID: another one with it is
// the same DLC, which goes once
const firstOfItsId = row => state.lists.convert.find(other => goodDlc(other) && other.game.ContentID === row.game.ContentID) === row;
// the games of Convert a DLC row goes inside: read, of its title, and packed (a .p5z converted or a game unpacked
// takes none)
function gameRowsOf(row) {
  const id = titleOf(row.game);
  if (!id || !goodDlc(row) || !firstOfItsId(row)) return [];
  return state.lists.convert.filter(other => readRow(other) && !isDlc(other.game) && !cannotCompress(other.game) && !!packTo(other) && titleOf(other.game) === id);
}
// the DLC rows of the title of a game of Convert, in the order of the list, once each
function titleDlcRows(row) {
  const id = titleOf(row.game);
  return id ? state.lists.convert.filter(other => goodDlc(other) && titleOf(other.game) === id && firstOfItsId(other)) : [];
}
// the DLC rows that go inside a game of Convert that packs
function dlcRowsOf(row) {
  if (row.section !== "convert" || !readRow(row) || isDlc(row.game) || cannotCompress(row.game) || !packTo(row)) return [];
  return titleDlcRows(row);
}
// a game of Convert To .ffpfsc, which holds the game's own files only and takes no DLC (Ruling 11)
const toFfpfsc = row => row.section === "convert" && readRow(row) && !isDlc(row.game) && modeOfPair(row.game, row.to) === "ffpfsc";
// the games of Convert To .ffpfsc a DLC row would have gone inside
const ffpfscGamesOf = row => state.lists.convert.filter(other => toFfpfsc(other) && titleOf(other.game) === titleOf(row.game));
// a game of Convert To .pkg, which holds the game only and takes no DLC either
const toPkg = row => row.section === "convert" && readRow(row) && !isDlc(row.game) && modeOfPair(row.game, row.to) === "pkg";
// the games of Convert To .pkg a DLC row would have gone inside
const pkgGamesOf = row => state.lists.convert.filter(other => toPkg(other) && titleOf(other.game) === titleOf(row.game));
// what the DLC with files of their own take
const dlcSize = list => list.filter(other => other.game.DLCData).reduce((sum, other) => sum + (Number(other.game.OriginalSize) || 0), 0);
// the rows of a section still being read: Convert waits for them, as a DLC of a game may be among them
const readingRows = section => (state.lists[section] || []).filter(row => !row.game && !row.error);
// whether what a game of Convert is made with is set: it is made, or in the queue that runs (its DLC
// went with it when it joined)
const setRow = row => row.state === "ok" || (running() && state.job.rows.includes(row));
// how many DLC go inside a game of Convert: the ones that went, once that is set
const dlcCountOf = row => (row.dlcSent && setRow(row) ? row.dlcSent.length : dlcRowsOf(row).length);
// what becomes of a DLC row of Convert: the games of its title (games), the ones that were set
// without it (late), the ones it goes inside (going) and, of those, the ones made (made)
function dlcStatus(row) {
  const games = gameRowsOf(row);
  const late = games.filter(other => setRow(other) && !(other.dlcSent || []).includes(row.path));
  const going = games.filter(other => !late.includes(other));
  return { games, late, going, made: going.filter(other => other.state === "ok") };
}
const namesOf = rows => rows.map(other => other.game.Name).join(", ");
// the line of a DLC of Convert: the games it goes inside, or went inside once they are made; "" for
// one that goes in none (its warning says why)
function dlcLineText(row) {
  if (row.section !== "convert" || !readRow(row) || !isDlc(row.game)) return "";
  const { going, made } = dlcStatus(row);
  if (!going.length) return "";
  return made.length === going.length ? t("dlcPackedInto")(namesOf(made)) : t("dlcGoesWith")(namesOf(going));
}
// the facts of Details of the DLC a game carries (a .p5z made with them), as [name, value]: how many,
// and each one with its content ID and what it has
function dlcFacts(game) {
  const list = (game && game.DLC) || [];
  if (!list.length) return [];
  const data = list.filter(d => d.Data).length;
  return [[t("factDlc"), t("dlcCarried")(data, list.length - data)],
    ...list.map((d, n) => ["DLC " + (n + 1), d.ContentID + " · " + (d.Data ? t("dlcFactData")(size(d.Size), d.Folder) : t("dlcFactLicense"))])];
}
// ---- a .p5z of Details that grows: DLC added to it, or a new dump of its game ---------------------

// Add DLC… and Update the game… of the card of a .p5z: what to add is chosen (DLC packages or
// folders, or a dlc_emu setup the user brings: dlc_emu.ini and its .sprx, or their folder; the new dump as
// a folder, or as an image or package), and then it grows in its place, a queue of its own with its bar,
// its cancel and its end card
async function growRow(row, kind) {
  if (state.busy || !row.game || row.game.Kind !== "p5z") return;
  const dlc = kind === "add_dlc";
  $("grow-title-text").textContent = t(dlc ? "growDlcTitle" : "growDumpTitle");
  $("grow-text").textContent = t(dlc ? "growDlcText" : "growDumpText");
  $("grow-files").textContent = t(dlc ? "growPackages" : "growFile");
  $("grow-folder").textContent = t("growFolder");
  const answer = await ask($("grow-dialog"));
  if (answer !== "files" && answer !== "folder") return;
  const chosen = answer === "folder" ? go.call("ChooseFolder", dlc ? "dlc" : "convert") : dlc ? go.call("ChooseAddDLC") : go.call("ChooseFiles", "convert");
  const paths = await chosen.catch(error => { toast(message(error)); return []; });
  if (!paths || !paths.length) return;
  // the new dump is one: the first chosen
  Object.assign(row, { grow: dlc ? paths : [paths[0]], growKind: kind, force: false });
  startQueue(kind, [row]);
}
// an update that stopped because more than half of the game changed can go on, when the user says so; and DLC
// added that stopped because the game has a file of its own where one of a dlc_emu setup goes can replace it
const canGrowAnyway = row => row.section === "details" && row.state === "error" && !!row.grow
  && (row.growKind === "update" ? /(^|; )mostly_changed($|; )/ : /(^|; )emu_taken(: [^;]*)?($|; )/).test(row.detail);
const growAnywayText = row => t(row.growKind === "update" ? "growAnyway" : "growReplace");
function growAnyway(row) {
  if (!canGrowAnyway(row) || state.busy) return;
  row.force = true;
  startQueue(row.growKind === "update" ? "update" : "add_dlc", [row]);
}

// ---- a .p5z of Details that grew, compacted: a clean copy without the room it does not use -------------------------

// a .p5z that grew can be compacted, only when the user asks: its card says so
const canCompact = game => !!game && game.Kind === "p5z" && Number(game.Grown) > 0;
// Compact… of the card of a .p5z that grew: the engine makes a copy of it without the room it does not use, which is
// verified and only then replaces it (it keeps its name), or goes to another folder the user chooses; a queue of its
// own with its bar, its cancel and its end said in a toast
async function compactRow(row) {
  if (state.busy || !canCompact(row.game)) return;
  $("compact-title-text").textContent = t("compactTitle")(row.game.Name || baseName(row.path));
  $("compact-text").textContent = t("compactText")(size(row.game.UnusedBytes || 0));
  $("compact-replace").checked = true;
  if (await ask($("compact-dialog")) !== "compact") return;
  let dest = "";
  if ($("compact-elsewhere").checked) {
    dest = await go.call("ChooseDest").catch(error => { toast(message(error)); return ""; });
    if (!dest) return;
    // the folder of the .p5z itself, or one with a file of its name already: said now, and nothing starts
    const planned = await go.call("Plan", "details", [itemOf(row)], { Mode: "compact", Dest: dest, Replace: [], Redo: [] }).catch(() => []);
    const block = planned && planned[0] && planned[0].Block;
    if (block) { toast(detailText(block)); return; }
  }
  startQueue("compact", [row], { Dest: dest });
}
// what a compacted .p5z ended as, in a toast: what it takes less now
// (Remove from the file…: how many dump backups went, or that it had none)
function compactSaid(job, summary) {
  const row = job.rows.find(one => one && one.state === "ok");
  if (!row) return;
  const name = row.game ? row.game.Name : baseName(row.path);
  if (!job.dropBackups) toast(t("compactDone")(name, size(summary.Saved || 0)));
  else toast(row.detail === "no_backups" ? name + ": " + t("detail_no_backups") : t("dropDone")(name, Number(row.dropCount) || 0));
}

// ---- the reviewer of Details: what the window found of a game, each with the one button that does it --------------

// a version as people read it: "01.004.000" is 1.004, "01.002.010" is 1.002.010
function shortVersion(version) {
  const parts = String(version || "").split(".");
  if (!parts[0]) return "";
  parts[0] = /^\d+$/.test(parts[0]) ? String(Number(parts[0])) : parts[0];
  if (parts.length > 2 && /^0+$/.test(parts[parts.length - 1])) parts.pop();
  return parts.join(".");
}
// a game of Details the reviewer looks at: read, and not a DLC
const reviewable = row => row.section === "details" && readRow(row) && !isDlc(row.game);
// the lines of the reviewer of a game (what the window found of it: row.review, jobs.Review), in its order, each as
// { code, tone ("up", "warn" or "ok"), title, text, button ("" for none), action, paths }. A .p5z is updated with the
// newer dump or given its DLC in its place, and verified; a game not compressed goes to Convert, with its DLC, or the
// newer one does; the missing files of a game that cannot be verified are only said
function reviewLines(row) {
  if (!reviewable(row) || !Array.isArray(row.review)) return [];
  const game = row.game, p5z = game.Kind === "p5z", lines = [];
  for (const found of row.review) {
    const paths = found.paths || [], count = Number(found.count) || paths.length, line = { code: found.code, paths, button: "", action: "" };
    if (found.code === "newer_version") {
      const there = shortVersion(found.version), here = shortVersion(game.Version);
      Object.assign(line, { tone: "up", title: t("reviewNewer") }, p5z
        ? { text: t("reviewNewerText")(there, here), button: t("reviewUpdateTo")(there), action: "update" }
        : { text: t("reviewNewerPlain")(there, here), button: t("reviewConvertNewer"), action: "convert_newer" });
    } else if (found.code === "missing_dlc") {
      // a game Convert cannot compress again (LZ4 packs) takes no DLC: its line has no button
      const takes = p5z || !cannotCompress(game);
      Object.assign(line, { tone: "warn" }, p5z
        ? { title: t("reviewMissingDlc")(count), text: t("reviewMissingDlcText")(count), button: t("reviewAddDlc")(count), action: "add_dlc" }
        : { title: t("reviewDlcBeside")(count), text: t("reviewDlcBesideText")(count) }, !p5z && takes ? { button: t("reviewConvertWithDlc")(count), action: "convert_dlc" } : {});
    } else if (found.code === "missing_files") {
      const verifies = p5z || verifiable(game);
      Object.assign(line, { tone: "warn", title: t("reviewMissingFiles"), text: t(verifies ? "reviewMissingFilesText" : "reviewMissingFilesDump")(found.missing, found.listed) },
        verifies ? { button: t("verify"), action: "verify" } : {});
    } else if (found.code === "carries_dlc") {
      Object.assign(line, { tone: "ok", title: t("reviewCarriesDlc")(count), text: t("reviewCarriesDlcText")(count) });
    } else continue;
    lines.push(line);
  }
  return lines;
}
// what the list says of a game the reviewer looked at: how many things to look at, or that all is in order; null
// before the window said
function reviewBadge(row) {
  if (!reviewable(row) || !Array.isArray(row.review)) return null;
  const warn = reviewLines(row).filter(line => line.tone !== "ok").length;
  return warn ? { warn: true, text: t("reviewWarnings")(warn) } : { warn: false, text: t("reviewAllGood") };
}
// the button of a line: the update and the DLC of a .p5z start at once with what the window found (nothing is chosen);
// Verify, and Convert with what it found, take it there
function doReview(row, line) {
  if (!line || !line.action) return;
  if (line.action === "verify") return takeTo(row, "verify");
  if (line.action === "convert_newer") return takeAllTo([line.paths[0]], "convert");
  if (line.action === "convert_dlc") return takeAllTo([row.path, ...line.paths], "convert", row.path);
  if (state.busy || !row.game || row.game.Kind !== "p5z" || !line.paths.length) return;
  const kind = line.action === "update" ? "update" : "add_dlc";
  Object.assign(row, { grow: kind === "update" ? [line.paths[0]] : line.paths.slice(), growKind: kind, force: false });
  startQueue(kind, [row]);
}
// the reviewer asks the window of a few games at a time; a game read again is asked again, and only the last answer
// counts
const reviewAtOnce = 2;
const toReview = [];
let reviewing = 0;
function reviewRow(row) {
  if (!reviewable(row)) return;
  row.review = null;
  row.reviewSeq = (row.reviewSeq || 0) + 1;
  if (!toReview.includes(row)) toReview.push(row);
  nextReview();
}
function nextReview() {
  while (reviewing < reviewAtOnce && toReview.length) {
    const row = toReview.shift(), seq = row.reviewSeq;
    if (!state.lists.details.includes(row) || !reviewable(row)) continue;
    reviewing++;
    go.call("Review", itemOf(row))
      .then(found => { if (row.reviewSeq === seq) row.review = Array.isArray(found) ? found : []; }, () => { if (row.reviewSeq === seq) row.review = null; })
      .finally(() => { reviewing--; paintRow(row); nextReview(); });
  }
}
// the badge and the box of the reviewer of a row; the box is made again only when what it says changed
function paintReview(row) {
  const tr = row.tr, badgeBox = tr.querySelector(".review-badge"), box = tr.querySelector(".review"), badge = reviewBadge(row), lines = reviewLines(row);
  badgeBox.hidden = !badge;
  if (badge) {
    badgeBox.textContent = badge.text;
    badgeBox.classList.toggle("warn", badge.warn);
    badgeBox.classList.toggle("ok", !badge.warn);
  }
  box.hidden = !lines.length;
  const list = box.querySelector(".review-list");
  if (!lines.length) { list.replaceChildren(); box.shownKey = ""; return; }
  box.querySelector(".review-head").textContent = t("reviewTitle");
  const key = JSON.stringify(lines.map(line => [line.tone, line.title, line.text, line.button])) + state.busy;
  if (box.shownKey === key) return;
  box.shownKey = key;
  list.replaceChildren(...lines.map(line => {
    const item = document.createElement("li"), mark = document.createElement("span"), words = document.createElement("div");
    const title = document.createElement("b"), text = document.createElement("span");
    item.className = "find " + line.tone;
    mark.className = "find-mark";
    mark.setAttribute("aria-hidden", "true");
    title.textContent = line.title;
    text.textContent = line.text;
    words.className = "find-words";
    words.append(title, text);
    item.append(mark, words);
    if (line.button) {
      const button = document.createElement("button");
      button.textContent = line.button;
      button.className = line.action === "update" || line.action === "add_dlc" ? "primary" : "";
      button.disabled = state.busy && (line.action === "update" || line.action === "add_dlc");
      button.addEventListener("click", () => doReview(row, line));
      item.append(button);
    }
    return item;
  }));
}
// games taken to a section from the reviewer: there, as if dropped; the game asked for (p5zFor) becomes a .p5z, so its
// DLC go inside it
function takeAllTo(paths, section, p5zFor) {
  resetView(section);
  addPaths(section, paths);
  setSection(section);
  const there = p5zFor && state.lists[section].find(other => pathKey(other.path) === pathKey(p5zFor));
  if (there) {
    if (there.game && destinationsOf(there).includes("p5z")) setTo(there, "p5z");
    else there.wantTo = "p5z";
  }
  const first = state.lists[section].find(other => pathKey(other.path) === pathKey(paths[0]));
  if (first && first.tr.scrollIntoView) first.tr.scrollIntoView({ block: "nearest" });
}

// ---- Convert: a newer dump of a game whose older .p5z is where it goes updates that .p5z, when the user says so -----

// askUpdates asks, of the games of a Convert queue going to a .p5z whose game has an older .p5z where it goes, whether to
// update that .p5z with only what changed (the row goes as that update: UpdateOf), compress it whole, or skip it; and the
// same for the others when asked so. It gives "cancel" when the user stops the queue, else "".
async function askUpdates(rows, dest) {
  for (const row of rows) Object.assign(row, { updateOf: "", updateSkip: false });
  const offers = await go.call("UpdateTargets", rows.map(itemOf), dest).catch(() => []);
  const list = (offers || []).filter(offer => rows[offer.index] && rows[offer.index].game);
  let asked = 0, all = "";
  for (const offer of list) {
    const row = rows[offer.index];
    let answer = all;
    if (!answer) {
      asked++;
      $("offer-update-text").textContent = t("offerUpdateText")(row.game.Name, shortVersion(offer.version), shortVersion(row.game.Version));
      $("offer-update-path").textContent = offer.path;
      $("offer-update-all").checked = false;
      $("offer-update-all-row").hidden = list.length - asked < 1;
      $("offer-update-all-text").textContent = t("offerUpdateAll")(list.length - asked);
      answer = await ask($("offer-update-dialog"));
      if ($("offer-update-all").checked) all = answer;
    }
    if (answer === "cancel") return "cancel";
    if (answer === "update") row.updateOf = offer.path;
    else if (answer === "skip") row.updateSkip = true;
  }
  return "";
}
// the buttons of the card of Details, by what the game is: a .p5z does everything; an image MaxPack made (as the
// engine in use writes it: maxpackImage) is verified, converted and sent; one of another tool cannot be verified, and
// is converted and sent; a dump or a package is converted. Convert takes it to that section, where its To says what it
// becomes
function cardButtons(game) {
  if (!game) return [];
  if (game.Kind === "p5z") return ["to-verify", "to-convert", "to-add-dlc", "to-update"].concat(canCompact(game) ? ["to-compact"] : [], ["to-send"], canCompareP5z() ? ["to-compare"] : []);
  if (gameImage(game)) return maxpackImage(game) ? ["to-verify", "to-convert", "to-send"] : ["to-convert", "to-send"];
  return ["to-convert"];
}
// the facts of Details of an image: who made it (one MaxPack made that the engine in use cannot verify reads as
// another tool's, as its card does: maxpackImage), and the files of its dump it does not keep (a .p5z keeps them); the
// image a container holds is said by paintFacts (Inside)
function imageFacts(game) {
  if (!gameImage(game)) return [];
  const facts = [[t("factMadeBy"), t(maxpackImage(game) ? "exfatByMaxpack" : "exfatByOther")]];
  const notStored = Number(game.NotStored) || 0;
  if (notStored > 0) facts.push([t("factNotStored"), t("notStoredFact")(notStored)]);
  return facts;
}
// the facts of Details of a .p5z that grew: how many times, and the room it does not use
function growFacts(game) {
  if (!game || game.Kind !== "p5z" || !game.Grown) return [];
  return [[t("factGrown"), t("grownTimes")(game.Grown)], [t("factUnused"), t("unusedFact")(size(game.UnusedBytes || 0))]];
}
// a row's note that is good news: a repair, or a .p5z grown with nothing else to say (its repair data
// made again counts as good, and so does a name it kept: the DLC went in); and an .exfat verified or unpacked well,
// with the files of its dump it does not keep said (only a .p5z keeps them)
function goodNote(row) {
  if (row.state !== "ok") return false;
  if (/^(repaired|repair_not_needed|sent|send_discarded|from_packed|from_packed_kept:\d+|files_skipped:\d+|not_stored:\d+|relaid)$/.test(row.detail)) return true;
  // and a .p5z compacted, in its place or to another folder, with its repair data made again
  return /^(grown|nothing_to_do)(; emu_added)?(; repair_redone)?(; name_kept)?$/.test(row.detail)
    || /^(compacted|compacted_copy: [^;]+)(; repair_redone)?$/.test(row.detail) || row.detail === "no_backups";
}

// the row button: DLC packages chosen go to Convert, and each one inside the game of its title ID
async function addDlcTo() {
  const paths = await go.call("ChooseDLC").catch(error => { toast(message(error)); return []; });
  if (paths && paths.length) addPaths("convert", paths);
}

function fact(list, name, value) {
  const dt = document.createElement("dt"), dd = document.createElement("dd");
  dt.textContent = name;
  dd.textContent = value;
  list.append(dt, dd);
}

// The card of a game in Details: what it is, as [name, value] facts, and where it is. It is painted again only when
// what it says changed, so a list of paths open in it keeps its scroll and what is selected in it while the window
// paints.
function paintFacts(row) {
  const facts = row.tr.querySelector(".facts"), game = row.game;
  facts.hidden = row.section !== "details" || !game;
  if (facts.hidden) { row.factsShown = ""; return; }
  const items = [], add = (name, value) => items.push([name, value]);
  add(t("factKind"), kindName(game));
  // a container: the image that holds the game
  if (game.Kind === "pfsc" && game.Inner) add(t("factInside"), imageName(game.Inner));
  add(t("factId"), game.TitleID || "—");
  add(t("factVersion"), game.Version || "—");
  add(t("factFiles"), String(game.Files || 0));
  // the lists of the files a copy lacks go under its first line, the dump backups' under theirs (completenessFacts)
  for (const [name, value, keys] of completenessFacts(game)) { add(name, value); if (keys) items.push({ keys }); }
  for (const [name, value] of dlcFacts(game)) add(name, value);
  for (const [name, value] of growFacts(game)) add(name, value);
  for (const [name, value] of imageFacts(game)) add(name, value);
  add(t("factOriginal"), size(game.OriginalSize));
  // an image: what its file takes, less than the game when it is PFSC-compressed; a package, its
  // file, Kraken-compressed or not
  if (game.ImageSize) {
    const fpkg = game.Kind === "fpkg";
    add(t(fpkg ? "factPackageFile" : "factImageFile"), size(game.ImageSize) + (game.Compressed ? " · " + t(fpkg ? "krakenCompressed" : "imageCompressed") : ""));
  }
  add(t("factInstalled"), size(game.InstallSize));
  if (game.P5zSize) add(".p5z", size(game.P5zSize));
  // what it saves: the .p5z, or the compressed folder installed (zstd or LZ4), against the original
  const compressed = !!game.Packed || packedAlready(game), made = game.P5zSize || (compressed ? game.InstallSize : 0);
  if (made && game.OriginalSize > made) add(t("factSaved"), t("smallerBy")(Math.round((1 - made / game.OriginalSize) * 100)) + " · " + size(game.OriginalSize - made));
  add(t("factPacked"), compressed ? t("yes") : t("no"));
  if (compressed) add(t("factPacks"), t("packsOf")(game.PackedFiles || 0, game.Volumes || 0));
  add("ampr-emu-ng", game.HasZstdRuntime ? t("runtimeZstd") : game.HasRuntime ? t("runtimeOld") : t("runtimeNone"));
  // the repair data of a .p5z or an image MaxPack made (its card, as a double click opens it): how much, or none
  if (protectable(game)) add(t("factRepair"), repairFactText(row.repair));
  const lists = pathListsOf(row);
  const hidden = backupsHidden(game) && !!game.BackupsKey;
  const shown = JSON.stringify([items, t("factPath"), game.Path, lists.map(list => [list.key, list.open, list.paths.length]), hidden]);
  if (row.factsShown === shown && row.factsGame === game) return;
  row.factsShown = shown;
  row.factsGame = game;
  facts.replaceChildren();
  for (const item of items) {
    if (Array.isArray(item)) fact(facts, item[0], item[1]);
    else for (const list of lists) if (item.keys.includes(list.key)) facts.append(pathListElement(row, list));
  }
  const where = document.createElement("dd");
  where.className = "path-fact";
  where.textContent = game.Path;
  const label = document.createElement("dt");
  label.textContent = t("factPath");
  facts.append(label, where);
  // #8: at the foot, small, what undoes Remove from Details
  if (hidden) {
    const again = document.createElement("dd"), link = document.createElement("button");
    again.className = "backups-again";
    link.className = "link";
    link.textContent = t("backupsShowAgain");
    link.addEventListener("click", () => setBackupsHidden(row, false));
    again.append(link);
    facts.append(again);
  }
}

// #8: Remove from Details, on the card while the list of the dump backups is open, for a game the window gave a key of
// them (with a note under it: only for this file, which does not change)
const canHideBackups = row => row.section === "details" && !!row.game && !!row.game.BackupsKey && !!row.game.BackupsPrint && !backupsHidden(row.game)
  && pathListsOf(row).some(list => list.key === "BackupPaths" && list.open);
// #9: Remove from the file…, next to it and only for a .p5z: the backups go from the list the file keeps
const canDropBackups = row => canHideBackups(row) && row.game.Kind === "p5z";
function paintHideBackups(row) {
  const button = row.tr.querySelector(".to-hide-backups");
  if (!button) return;
  button.hidden = !canHideBackups(row);
  button.textContent = t("backupsHide");
  button.dataset.hint = t("backupsHideHint");
  const drop = row.tr.querySelector(".to-drop-backups");
  if (drop) {
    drop.hidden = !canDropBackups(row);
    drop.textContent = t("dropCard");
    drop.dataset.hint = t("dropCardHint");
    drop.disabled = state.busy;
  }
  const card = row.tr.querySelector(".card-actions");
  if (card && (!button.hidden || (drop && !drop.hidden))) card.hidden = false;
}
// Remove from the file…: asked first; then it is Compact… with the dump backups out of the list the .p5z keeps (the
// game does not change): a queue of its own with its bar and its cancel, the clean copy verified and only then in the
// place of the .p5z (it keeps its name), its repair data made again when it had some. Its end is said in a toast
// (compactSaid) and every card of that file is read again; what was removed from Details of it goes then
function dropBackupsRow(row) {
  const game = row.game;
  if (state.busy || !game || !canDropBackups(row)) return;
  const count = Number(game.Completeness && game.Completeness.DumpBackups) || 0, name = game.Name || baseName(row.path);
  $("drop-title-text").textContent = t("dropTitle")(count);
  $("drop-text").textContent = t("dropText")(name);
  $("drop-note").textContent = t("dropNote");
  return ask($("drop-dialog")).then(answer => {
    if (answer !== "drop" || state.busy) return;
    row.dropCount = count;
    return startQueue("compact", [row], { Dest: "", DropBackups: true });
  });
}
// Remove from Details (hidden) and Show the dump backups again: the window keeps it in its settings, by the file; every
// card of that file says it then (one with another list of them is not hidden: the window keeps the list seen last)
function setBackupsHidden(row, hidden) {
  const game = row.game;
  if (!game || !game.BackupsKey) return Promise.resolve();
  const asked = hidden ? go.call("HideDumpBackups", game.BackupsKey, game.BackupsPrint) : go.call("ShowDumpBackups", game.BackupsKey);
  return asked.then(() => {
    const rows = state.lists.details.includes(row) ? state.lists.details : state.lists.details.concat([row]);
    for (const other of rows) {
      if (!other.game || other.game.BackupsKey !== game.BackupsKey) continue;
      other.game.BackupsHidden = hidden && other.game.BackupsPrint === game.BackupsPrint;
      if (other.openLists) other.openLists.BackupPaths = false;
      if (other.tr) { paintFacts(other); paintHideBackups(other); }
    }
  }, error => toast(message(error)));
}

// The files a copy lacks against the dump tool's list, apart the ones of another size and the dump backups, as the card of Details
// lists them when asked: { key, open, paths, show, file }, only the lists that have a path (the dump backups', not once
// removed from Details). Each starts folded when the
// card shows a game, and stays as it was while the window paints it again. A report or History never has them.
const pathListKinds = [["MissingPaths", "listMissingShow", "listMissingFile"], ["MismatchPaths", "listOtherSizeShow", "listOtherSizeFile"],
  ["BackupPaths", "listBackupShow", "listBackupFile"]];
function pathListsOf(row) {
  const c = row.game && row.game.Completeness;
  if (!fromDumpTool(c)) return [];
  if (!row.openLists || row.openLists.game !== row.game) row.openLists = { game: row.game };
  return pathListKinds.map(([key, show, file]) => ({ key, show, file, open: !!row.openLists[key], paths: Array.isArray(c[key]) ? c[key].map(String) : [] }))
    .filter(list => list.paths.length && !(list.key === "BackupPaths" && backupsHidden(row.game)));
}
// a list of the card: its button, and once open the paths (text, never markup: they are the game's names) with
// Copy the list and Save as .txt…
function pathListElement(row, list) {
  const box = document.createElement("dd"), toggle = document.createElement("button");
  box.className = "path-list";
  toggle.className = "link path-list-toggle";
  toggle.textContent = list.open ? t("listHide") : t(list.show)(list.paths.length);
  toggle.setAttribute("aria-expanded", String(list.open));
  toggle.addEventListener("click", () => { row.openLists[list.key] = !row.openLists[list.key]; paintFacts(row); paintHideBackups(row); });
  box.append(toggle);
  if (!list.open) return box;
  const paths = document.createElement("pre"), actions = document.createElement("div");
  paths.className = "path-list-box";
  paths.textContent = list.paths.join("\n");
  actions.className = "path-list-actions";
  const copy = document.createElement("button"), save = document.createElement("button");
  copy.className = save.className = "link";
  copy.textContent = t("listCopy");
  save.textContent = t("listSave");
  copy.addEventListener("click", () => go.call("CopyText", list.paths.join("\n")).then(() => toast(t("listCopied")), error => toast(message(error))));
  save.addEventListener("click", () => saveList(row, list));
  actions.append(copy, save);
  box.append(paths, actions);
  return box;
}
// Save as .txt… of a list: the dialog proposes the name of the game's file and what the list is
function saveList(row, list) {
  const name = t(list.file)(baseName(row.game.Path || row.path).replace(/\.(p5z|exfat|ffpkg|ffpfsc?|pkg)$/i, ""));
  return go.call("SaveList", name, list.paths).then(path => { if (path) toast(t("historyExported")(ltr(path))); }, error => toast(message(error)));
}

// what the repair data next to a .p5z or an image is, for its card in Details
function repairFactText(repair) {
  if (!repair || !repair.state || repair.state === "none") return t("repairNone");
  if (repair.state === "match") return t("repairFact")(repair.percent, repair.blocks, size(repair.blockSize));
  return repair.state === "other" ? t("repairOtherShort") : t("repairUnreadableLine");
}
// the line of a .p5z or an image of Verify with repair data: what it can repair; and the set of another file
function repairLineText(row) {
  const repair = row.repair;
  if (row.section !== "verify" || !repair) return "";
  if (repair.state === "match") return t("repairLine")(repair.percent, repair.blocks, size(repair.blockSize), size(repair.capacity));
  if (repair.state === "other") return t("repairOtherLine");
  return repair.state === "unreadable" ? t("repairUnreadableLine") : "";
}
// a .p5z or an image MaxPack made of Verify that the engine found damaged and that has repair data of its own: it
// can be repaired (not again once its repair data was found to be too little)
const canRepair = row => row.section === "verify" && protectable(row.game) && row.state === "error" && !!row.repair && row.repair.state === "match"
  && !/^repair_not_possible/.test(row.detail);

function paintRow(row) {
  const tr = row.tr, game = row.game;
  const icon = tr.querySelector("img.icon"), cover = tr.querySelector(".cover");
  icon.hidden = !(game && game.Icon);
  // the picture is given again only when it changed: every render paints every row
  if (!icon.hidden && icon.shownIcon !== game.Icon) {
    icon.src = game.Icon;
    icon.shownIcon = game.Icon;
  }
  cover.hidden = !icon.hidden;
  cover.classList.toggle("loading", !game && !row.error);
  tr.title = row.path;
  const title = tr.querySelector(".title");
  title.textContent = game ? game.Name : baseName(row.path);
  // its ID, version and what it is (with what the game takes unpacked when its file is not that); until
  // read, that it is being read, or where it is
  const file = tr.querySelector(".file"), dlc = dlcCountOf(row);
  // a folder packed already says it once, with its packs
  const packedFolder = row.section === "convert" && packedAlready(game) && !isDlc(game) && !imageKinds[game.Kind];
  if (game) file.textContent = [game.TitleID, game.Version && t("versionOf")(game.Version), !packedFolder && kindName(game), row.section === "convert" && packedNote(game), dlc && t("withDlc")(dlc), unpackedNote(game)].filter(Boolean).join(" · ");
  else file.textContent = row.error ? row.path : t("reading");
  tr.querySelector(".size").textContent = game ? size(onDisk(game)) : "";
  if (row.section === "convert") paintTo(row);

  // once made: the size before and after (compressed), and where it is
  const sizes = tr.querySelector(".sizes"), where = tr.querySelector(".where");
  // what it took before (an image's file) and takes now
  sizes.hidden = !(row.section === "convert" && game && row.outSize && row.state === "ok" && beforeOf(row));
  if (!sizes.hidden) sizes.textContent = size(beforeOf(row)) + " → " + size(row.outSize) + (row.repairSize ? " · " + t("withRepair")(size(row.repairSize)) : "");
  // what the Estimate button found it would give, before Start
  const estimateLine = tr.querySelector(".estimate-line"), estimated = estimateLineText(row);
  estimateLine.hidden = !estimated;
  estimateLine.textContent = estimated;
  const completeLine = tr.querySelector(".complete-line"), completeText = completeLineText(row);
  completeLine.hidden = !completeText;
  completeLine.textContent = completeText;
  completeLine.classList.toggle("incomplete", !!completeText && (missingOf(game) > 0 || Number(game.Completeness.SizeMismatch) > 0));
  const repairLine = tr.querySelector(".repair-line"), repairText = repairLineText(row);
  repairLine.hidden = !repairText;
  repairLine.textContent = repairText;
  repairLine.classList.toggle("other", !!row.repair && row.repair.state !== "match");
  paintVerdict(row);
  const repairButton = tr.querySelector(".repair");
  repairButton.hidden = !canRepair(row) || !hasPar2();
  repairButton.textContent = t("repairButton");
  repairButton.disabled = state.busy;
  // a DLC of Convert: the games it goes inside
  const goesWith = dlcLineText(row);
  where.hidden = !row.out && !goesWith;
  if (row.out) where.textContent = t("madeAt")(row.out);
  else if (goesWith) where.textContent = goesWith;
  if (row.section === "rename") {
    const to = row.renameTo && !row.renameBlock && row.state !== "ok" ? baseName(row.renameTo) : "";
    const now = row.state === "ok" ? baseName(row.path) : "";
    where.hidden = !to && !now;
    where.textContent = to ? t("renameTo")(to) : now ? t("renamedAs")(now) : "";
  }
  // the names an image cannot hold, each with why, and that a .p5z holds them
  const badNames = tr.querySelector(".bad-names"), names = row.names || [];
  // (an .exfat's count has no suffix: its reasons are told in exFAT's own words where they are exFAT's)
  const badCount = /^bad_names(_ffpkg|_pfs|_pkg)?:(\d+)$/.exec(row.detail || "");
  badNames.hidden = !names.length;
  if (names.length) {
    // a .p5z converted stays a .p5z, which holds them; a game packed, or an image converted, can be made a .p5z instead
    const fromP5z = converts(row.mode) && !!row.game && row.game.Kind === "p5z";
    const format = badCount && !badCount[1] ? "exfat" : "";
    const lines = [...badNameLines(names, badCount ? +badCount[2] : names.length, format), t(fromP5z ? "badNamesHintConvert" : "badNamesHint")];
    badNames.replaceChildren(...lines.map((text, n) => {
      const item = document.createElement("li");
      item.textContent = text;
      if (n === lines.length - 1) item.className = "hint";
      return item;
    }));
  } else badNames.replaceChildren();
  const report = tr.querySelector(".report");
  report.hidden = row.section !== "details" || !game;
  report.textContent = t("copyReport");
  // the card of a game in Details (as a double click on a .p5z opens it): the buttons of what it is (cardButtons).
  // Verify and Convert take it to that section; DLC added to a .p5z, or a new dump of its game, make it grow; Send to
  // the console opens the Console section with it marked, also while a queue runs (Send there then waits for that queue)
  const card = tr.querySelector(".card-actions"), shown = row.section === "details" ? cardButtons(game) : [];
  card.hidden = !shown.length;
  for (const [cls, key] of [["to-verify", "verify"], ["to-convert", "convert"], ["to-add-dlc", "addDlcCard"], ["to-update", "updateCard"], ["to-compact", "compactCard"],
    ["to-send", "sendCard"], ["to-compare", "compareCard"]]) {
    const button = card.querySelector("." + cls);
    button.hidden = !shown.includes(cls);
    button.textContent = t(key);
    // Update the game… says under its name that only what changed is added
    if (cls === "to-update") button.dataset.hint = t("updateCardHint");
    if (["to-add-dlc", "to-update", "to-compact"].includes(cls)) button.disabled = state.busy;
  }
  paintHideBackups(row);
  // what a send that did not end left on the console can be deleted from there, once asked
  const discard = tr.querySelector(".send-discard");
  discard.hidden = !leftOnConsole(row);
  discard.textContent = t("sendDiscard");
  discard.disabled = state.busy;
  const anyway = tr.querySelector(".grow-anyway");
  anyway.hidden = !canGrowAnyway(row);
  anyway.textContent = growAnywayText(row);
  anyway.disabled = state.busy;
  const compare = tr.querySelector(".compare");
  compare.hidden = !canCompare(row) || (running() && state.job.rows.includes(row));
  compare.textContent = t("compareRow");
  compare.disabled = state.busy;
  // DLC packages for a game of Convert that packs (a dumped DLC folder comes with Add folder, or dropped)
  const addDlc = tr.querySelector(".add-dlc");
  addDlc.hidden = !(row.section === "convert" && readRow(row) && !isDlc(game) && !cannotCompress(game) && !!packTo(row) && row.state !== "ok") || (running() && state.job.rows.includes(row));
  addDlc.textContent = t("addDlc");

  const warnings = rowWarnings(row), warn = tr.querySelector(".list-warn");
  warn.hidden = !warnings.length;
  warn.textContent = warnings.join(" · ");

  const note = tr.querySelector(".note"), dlcError = dlcErrorOf(row);
  const said = noteText(row);
  note.hidden = !said;
  note.textContent = said;
  // a repair, or a .p5z grown, that ended well says so as good news, not as a warning
  note.className = "note " + (row.error || dlcError || row.state === "error" ? "bad" : goodNote(row) ? "good" : "warn");
  paintFacts(row);
  paintReview(row);
  paintState(row);
  if (row.section === "console") paintConsoleRow(row);
  // a row painted alone (its state changed in a queue, or it was read) may now show or not with the find and the
  // filter, and change their counts; paintList does it once for all its rows
  if (!paintingList && row.section === state.section) paintFind();
}

// what the note of a row says: why it failed, what became of its DLC, or what the window said of it
function noteText(row) {
  return (row.error && errorText(row.error)) || dlcErrorOf(row) || (row.detail && row.detail !== "cancelled" ? detailText(row.detail, row.mode)
    : row.section === "rename" && row.renameBlock && row.state !== "ok" ? detailText(row.renameBlock) : "");
}

// the From and To of a row of Convert: what it is, and a choice of what it can become, labelled as Convert all to
// says them; a DLC goes inside its game, and a game that can become nothing says so. The choice waits while the row is
// at work in the queue. What Convert all to could not make of it is said under its name
function paintTo(row) {
  const tr = row.tr, game = row.game, list = destinationsOf(row);
  const from = tr.querySelector(".from"), pick = tr.querySelector(".to-pick"), text = tr.querySelector(".to-text"), kept = tr.querySelector(".to-kept");
  from.textContent = game ? kindName(game) : "";
  pick.hidden = !list.length;
  if (list.length) {
    // the choices are made again only when they or the language changed: every render paints every row
    const key = list.join() + "|" + state.lang;
    if (pick.shownKey !== key) {
      pick.replaceChildren(...list.map(to => {
        const option = document.createElement("option");
        option.value = to;
        option.textContent = toLabel(to);
        return option;
      }));
      pick.shownKey = key;
    }
    pick.value = row.to;
    pick.disabled = toLocked(row);
    pick.setAttribute("aria-label", t("colTo") + ": " + ((game && game.Name) || baseName(row.path)));
  }
  text.hidden = !game || !!list.length;
  text.textContent = !game || list.length ? "" : isDlc(game) ? t("toInsideGame") : t("toNone");
  kept.hidden = !row.toKept;
  kept.textContent = row.toKept || "";
}

function paintState(row) {
  const tr = row.tr, job = state.job;
  const badge = tr.querySelector(".badge");
  badge.hidden = !row.state;
  badge.className = "badge " + (ended.includes(row.state) ? row.state : working.includes(row.state) ? "work" : "waiting");
  if (row.section === "rename") badge.hidden = !ended.includes(row.state);
  badge.textContent = row.state ? t("state_" + row.state) : "";
  // the bar: a part for each step, the ones done full, the one at work filling up
  const segs = tr.querySelector(".segs"), step = tr.querySelector(".step");
  const active = running() && job.rows.includes(row) && working.includes(row.state);
  segs.hidden = !active;
  segs.classList.toggle("paused", active && state.paused);
  badge.classList.toggle("paused", active && state.paused);
  step.textContent = "";
  if (active) {
    const steps = rowSteps(row, job), index = steps.indexOf(row.step), share = stepShare(row);
    if (segs.children.length !== steps.length) segs.replaceChildren(...steps.map(() => $("seg-template").content.firstElementChild.cloneNode(true)));
    [...segs.children].forEach((seg, n) => {
      seg.className = "seg " + (["reading_back", "verifying", "protecting"].includes(steps[n]) ? "tone-check" : "tone-work");
      seg.firstElementChild.style.transform = "scaleX(" + (n < index ? 1 : n === index ? share : 0) + ")";
    });
    tellBar(segs, rowShare(row, job), t("progressGame")((row.game && row.game.Name) || baseName(row.path)));
    const phase = row.phase ? t("phase_" + row.phase) : "";
    step.textContent = [phase, t("percent")(Math.floor(rowShare(row, job) * 100)), state.paused ? t("stepPaused") : ""].filter(Boolean).join(" · ");
  }
  // what it saved, once made
  const saved = tr.querySelector(".saved"), game = row.game;
  const before = game ? beforeOf(row) : 0;
  const smaller = row.section === "convert" && row.state === "ok" && game && row.outSize && row.outSize < before;
  const savedText = smaller ? t("smallerBy")(Math.round((1 - row.outSize / before) * 100)) : "";
  if (savedText && !saved.textContent) saved.classList.add("pop");
  saved.textContent = savedText;
  tr.querySelector(".remove button").disabled = removeLocked(row);
  paintRemove(row);
}

// the button that takes a game out of the list is only a sign: it says which game to screen readers
function paintRemove(row) {
  const button = row.tr.querySelector(".remove button"), name = t("removeRow")((row.game && row.game.Name) || baseName(row.path));
  button.setAttribute("aria-label", name);
  button.title = name;
}

// a bar says how far it is to screen readers: a percentage, and whether it is paused
function tellBar(bar, share, label) {
  const percent = Math.floor(Math.min(1, Math.max(0, share)) * 100);
  bar.setAttribute("aria-valuenow", String(percent));
  bar.setAttribute("aria-valuetext", [t("percent")(percent), state.paused && running() ? t("stepPaused") : ""].filter(Boolean).join(" · "));
  if (label) bar.setAttribute("aria-label", label);
}

// ---- the page ----------------------------------------------------------------------------------

// the section shown; the Console section reads the library and the console as it opens, and asks the console
// again only while it is shown. It gives what opening it asked for, once answered
function setSection(section) {
  const was = state.section;
  state.section = section;
  if (was === "console" && section !== "console") leaveConsole();
  if (was === "saves" && section !== "saves") leaveSaves();
  render();
  if (section === "settings") previewNames(state.settings.NameTemplate || defaultTemplate);
  if (section === "saves" && was !== "saves") return enterSaves();
  return section === "console" && was !== "console" ? enterConsole() : Promise.resolve();
}

function paintTexts() {
  // the document says its language and its direction: Arabic is written from right to left
  const [, , tag, rtl] = languageInfo(state.lang);
  document.documentElement.lang = tag || state.lang;
  document.documentElement.dir = rtl ? "rtl" : "ltr";
  document.querySelectorAll("[data-t]").forEach(element => { element.textContent = t(element.dataset.t); });
  document.querySelectorAll("[data-t-title]").forEach(element => { element.title = t(element.dataset.tTitle); });
  document.querySelectorAll("[data-t-label]").forEach(element => { element.setAttribute("aria-label", t(element.dataset.tLabel)); });
  document.querySelectorAll("[data-t-placeholder]").forEach(element => { element.placeholder = t(element.dataset.tPlaceholder); });
}

// the highlight of the open section slides to it: moved, never animated in size
function placeNavHighlight() {
  const on = document.querySelector("nav button.on"), highlight = $("nav-hl");
  if (!on || !on.offsetHeight) return;
  highlight.style.height = on.offsetHeight + "px";
  highlight.style.transform = "translateY(" + on.offsetTop + "px)";
  highlight.classList.add("on");
}

function paintNav() {
  for (const button of document.querySelectorAll("nav button[data-section]")) {
    // Compare shows with an engine that compares two .p5z
    if (button.dataset.section === "compare") button.hidden = !canCompareP5z();
    const on = button.dataset.section === state.section;
    button.classList.toggle("on", on);
    if (on) button.setAttribute("aria-current", "page"); else button.removeAttribute("aria-current");
  }
  placeNavHighlight();
  const setup = state.setup, core = $("side-core");
  core.classList.toggle("bad", !setup || !!setup.coreError);
  core.textContent = !setup ? t("noWindowShort") : setup.coreError ? (setup.coreOtherVersion ? t("coreOtherVersionShort") : t("coreMissingShort")) : "maxpack-core " + (setup.coreVersion.split(" ")[1] || "");
  core.title = setup ? coreText(setup) || setup.coreVersion : "";
}

function paintHead() {
  const section = state.section;
  const button = document.querySelector(`nav button[data-section="${section}"]`);
  const tile = $("title-tile");
  tile.className = "tile " + [...button.classList].filter(name => name.startsWith("tone-")).join(" ");
  tile.replaceChildren(button.querySelector("svg").cloneNode(true));
  $("title").textContent = t(section);
  $("about").textContent = t("about_" + section);
  const tags = takes[section].map(([type, text]) => {
    const tag = document.createElement("i");
    tag.textContent = text ? t(text) : type;
    return tag;
  });
  $("takes").replaceChildren(...tags);
}

// whether rows are being painted together (paintList, paintRows): the find is applied once after them, not per row
let paintingList = false;
// paintRows paints many rows, then applies the find once (paintRow alone applies it for its row's sake)
function paintRows(rows) {
  const was = paintingList;
  paintingList = true;
  try { for (const row of rows) paintRow(row); } finally { paintingList = was; }
  if (!was && rows.some(row => row.section === state.section)) paintFind();
}
function paintList() {
  const list = state.lists[state.section] || [];
  $("empty").hidden = list.length > 0;
  $("files").hidden = list.length === 0;
  $("drop").classList.toggle("filled", list.length > 0);
  $("files").classList.toggle("no-state", !list.some(row => row.state));
  $("files").classList.toggle("convert", state.section === "convert");
  if (sortFree(state.section)) sortList(state.section);
  paintSort();
  paintingList = true;
  try { for (const row of list) paintRow(row); } finally { paintingList = false; }
  placeChildren($("rows"), list.map(row => row.tr));
  paintFind();
}

// ---- the help of the choices and options: out of the way, behind an ⓘ ------------------------------

// the text that tells what a choice or an option does is hidden, and shows in a popup while the pointer rests on its
// name, a finger taps it, or the keyboard is on its control; a small ⓘ after the name tells there is one. The texts stay
// in the page (painted as before, read when the popup opens) and describe their control to screen readers. Warnings,
// what says a state, paths and the texts marked .always stay in sight.
const helpOwners = new WeakMap();
let helpTimer = 0, helpHideTimer = 0, helpOpen = null, helpControl = null, helpWarm = 0, helpCount = 0;
const helpHints = "#options .hint:not(.always), #options label.choice small, #settings .pref-text > small:not(.pref-path):not(.pref-status), #settings .hint:not(.always):not(.pref-path)";

// the name a text of help goes with: the one it names (data-help-name), the name of its card or of its setting, else
// the box, the button or the title before it
function helpName(hint) {
  if (hint.dataset.helpName) return $(hint.dataset.helpName);
  const item = hint.closest("label.choice, .pref-text");
  if (item) return item.querySelector("b");
  for (let element = hint.previousElementSibling; element; element = element.previousElementSibling) {
    if (element.matches("label.check, .level-head")) return element.querySelector("span");
    if (element.matches("button, h2, .label")) return element;
  }
  return null;
}

// the controls a name goes with: its box or radio, those it labels, or the one of its setting; else the name itself
function helpControls(name) {
  const box = name.closest("label") && name.closest("label").querySelector("input, select");
  if (box) return [box];
  const labelled = name.id ? [...document.querySelectorAll('[aria-labelledby~="' + name.id + '"]')] : [];
  if (labelled.length) return labelled;
  const item = name.closest(".pref-item"), own = item && [...item.children].find(child => child.matches("input, select, button"));
  return [own || name];
}

// marks every text of help and its name; done again at each render, it changes nothing that was done, so a hint put
// in later gets its ⓘ and none gets a second
function setupHelp() {
  for (const hint of document.querySelectorAll(helpHints)) {
    const name = helpName(hint);
    if (!name) continue;
    if (!hint.id) hint.id = "help-" + ++helpCount;
    hint.classList.add("help-text");
    name.classList.add("has-help");
    const ids = (name.dataset.help || "").split(" ").filter(Boolean);
    if (!ids.includes(hint.id)) name.dataset.help = [...ids, hint.id].join(" ");
    for (const control of helpControls(name)) {
      const described = (control.getAttribute("aria-describedby") || "").split(" ").filter(Boolean);
      if (!described.includes(hint.id)) control.setAttribute("aria-describedby", [...described, hint.id].join(" "));
      helpOwners.set(control, name);
      if (control === name && !name.matches("button")) name.tabIndex = 0;
    }
  }
}

// the text of a name's help as the page has it now, its lines one under the other
const helpText = name => (name.dataset.help || "").split(" ").filter(Boolean).map(id => ($(id) ? $(id).textContent.trim() : "")).filter(Boolean).join("\n");

function wireHelp() {
  const pop = $("help-pop");
  document.addEventListener("pointerover", event => {
    if (pop.contains(event.target)) { clearTimeout(helpHideTimer); return; }
    // a finger opens it with its tap (pointerdown)
    if (event.pointerType === "touch") return;
    const name = event.target.closest && event.target.closest(".has-help");
    if (!name || event.buttons) return;
    clearTimeout(helpHideTimer);
    if (name === helpOpen) return;
    clearTimeout(helpTimer);
    // a moment on the name first, so nothing flashes while the pointer goes by; one after another comes at once
    helpTimer = setTimeout(() => showHelp(name, null), helpOpen || Date.now() < helpWarm ? 40 : 300);
  });
  document.addEventListener("pointerout", event => {
    if (event.pointerType === "touch") return;
    const name = event.target.closest && event.target.closest(".has-help");
    if (!name && !pop.contains(event.target)) return;
    const to = event.relatedTarget;
    if (to && ((name && name.contains(to)) || pop.contains(to) || (helpOpen && helpOpen.contains(to)))) return;
    // brought by the keyboard, it stays while its control has the focus
    if (helpControl && document.activeElement === helpControl) return;
    clearTimeout(helpTimer);
    helpHideTimer = setTimeout(hideHelp, 180);
  });
  document.addEventListener("focusin", event => {
    // a button of a group (the shares of repair data) shows the help of the group
    const group = event.target.closest && event.target.closest('[role="group"], [role="radiogroup"]');
    const name = helpOwners.get(event.target) || (group && helpOwners.get(group));
    if (name && event.target.matches(":focus-visible")) showHelp(name, event.target);
  });
  document.addEventListener("focusout", event => { if (helpOpen && event.target === helpControl) hideHelp(); });
  document.addEventListener("keydown", event => { if (event.key === "Escape") hideHelp(); });
  // a tap on a name opens it; a click elsewhere closes it, one in the control being filled in leaves it open
  document.addEventListener("pointerdown", event => {
    const name = event.target.closest && event.target.closest(".has-help");
    if (name && event.pointerType !== "mouse") { showHelp(name, null); return; }
    if (!pop.contains(event.target) && !(helpControl && helpControl.contains(event.target))) hideHelp();
  });
  document.addEventListener("scroll", hideHelp, true);
  window.addEventListener("blur", hideHelp);
}

function showHelp(name, control) {
  const text = helpText(name);
  if (!text || !name.getClientRects().length) return;
  clearTimeout(helpTimer);
  clearTimeout(helpHideTimer);
  if (helpOpen && helpOpen !== name) helpOpen.classList.remove("help-open");
  helpOpen = name;
  helpControl = control;
  name.classList.add("help-open");
  const pop = $("help-pop");
  pop.classList.remove("in", "above");
  pop.classList.toggle("wide", text.length > 240);
  // in the tone of the section; in Settings, in the accent
  const tone = name.closest("#settings") ? "" : getComputedStyle($("title-tile")).getPropertyValue("--tone").trim();
  pop.style.setProperty("--help-tone", tone || "var(--accent)");
  pop.querySelector(".help-title span").textContent = name.textContent.trim();
  pop.querySelector(".help-body").textContent = text;
  pop.hidden = false;
  // under the ⓘ, which follows the last word of the name (before it, right to left), or above it when there is no room
  // under; never out of the window; when the keyboard brought it, it leaves the control in sight
  const range = document.createRange();
  range.selectNodeContents(name);
  const words = range.getClientRects();
  const box = name.getBoundingClientRect();
  const last = words.length ? words[words.length - 1] : box;
  const x = document.documentElement.dir === "rtl" ? Math.max(last.left - 13, box.left) : Math.min(last.right + 13, box.right);
  let top = box.top, bottom = box.bottom;
  if (control && control !== name) {
    const field = control.getBoundingClientRect();
    top = Math.min(top, field.top);
    bottom = Math.max(bottom, field.bottom);
  }
  const width = pop.offsetWidth, height = pop.offsetHeight, gap = 10;
  const above = bottom + gap + height > innerHeight - 8 && top - gap - height > 8;
  const left = Math.max(8, Math.min(x - width / 2, innerWidth - width - 8));
  pop.style.left = left + "px";
  pop.style.top = Math.max(8, above ? top - gap - height : bottom + gap) + "px";
  pop.classList.toggle("above", above);
  pop.querySelector(".help-arrow").style.left = Math.max(10, Math.min(x - left - 6, width - 22)) + "px";
  requestAnimationFrame(() => pop.classList.add("in"));
}

function hideHelp() {
  clearTimeout(helpTimer);
  if (!helpOpen) return;
  helpOpen.classList.remove("help-open");
  helpOpen = null;
  helpControl = null;
  helpWarm = Date.now() + 600;
  $("help-pop").classList.remove("in");
  setTimeout(() => { if (!helpOpen) $("help-pop").hidden = true; }, 160);
}

// the page painted again: the popup follows the text of its name (the destination of the choice made, the language),
// and goes with a name no longer in sight or a text left empty
function refreshHelp() {
  if (!helpOpen) return;
  const text = helpText(helpOpen);
  if (!helpOpen.getClientRects().length || !text) hideHelp();
  else $("help-pop").querySelector(".help-body").textContent = text;
}

// ---- find in the list and filter it by result ----------------------------------------------------

// text as the find compares it: lower case, with the accents gone (é is e), so "pokemon" finds "Pokémon"
const folded = text => String(text || "").normalize("NFD").replace(/[\u0300-\u036f]/g, "").toLowerCase();
// whether a row shows with a section's view: its state is the filter's ("pending": not ended), and every word of the
// find is in its name (the file's until it is read), its title ID or its path, so a folder's name finds its games
// the result of a row for the filter: its state once ended, Error for a game that could not be read (as it sorts),
// else "pending"
const resultOf = row => (ended.includes(row.state) ? row.state : row.error ? "error" : "pending");
// the words of a find box, folded; and whether every one of them is in a text (with none, any text is)
const findWords = find => folded(find).split(/\s+/).filter(Boolean);
const hasWords = (words, text) => { const said = folded(text); return words.every(word => said.includes(word)); };
function rowMatches(row, view) {
  if (view.filter && resultOf(row) !== view.filter) return false;
  return hasWords(findWords(view.find), [(row.game && row.game.Name) || baseName(row.path), titleOf(row.game), row.path].join(" "));
}

// the count of the rows shown, said once the user stops typing (it is a live region: read as it changes, not at
// every key): the text waiting to be said, and its timer
let foundWaiting = null, foundTimer = 0;
function sayFound(text) {
  const found = $("list-found");
  if (!text || found.textContent === text) {
    if (foundWaiting !== null) { clearTimeout(foundTimer); foundWaiting = null; }
    if (found.textContent !== text) found.textContent = text;
    return;
  }
  // a paint that changes nothing (a queue's progress) does not put the count off
  if (foundWaiting === text) return;
  clearTimeout(foundTimer);
  foundWaiting = text;
  foundTimer = setTimeout(() => { foundWaiting = null; found.textContent = text; }, 300);
}

// paintFind hides the rows of the section that its view leaves out (they stay in the list: Start takes them all),
// offers the filter once a row ended, with the count of each choice that has rows, and says what shows
function paintFind() {
  const view = state.view[state.section];
  if (!view) return;
  const list = state.lists[state.section] || [];
  const count = { pending: 0 };
  for (const row of list) {
    const key = resultOf(row);
    count[key] = (count[key] || 0) + 1;
  }
  const offered = list.length > count.pending;
  // a choice with no rows left (they ran again, or went) goes back to all
  if (view.filter && (!offered || !count[view.filter])) view.filter = "";
  const select = $("list-filter");
  select.hidden = !offered;
  const choices = offered ? [["", t("filterAll")(list.length)], ...["pending", ...ended].filter(key => count[key])
    .map(key => [key, (key === "pending" ? t("filterPending") : t("state_" + key)) + " (" + count[key] + ")"])] : [];
  // the options are made again only when what they say changes, so an open selector is not closed by a progress
  const said = JSON.stringify(choices);
  if (select.dataset.said !== said) {
    select.dataset.said = said;
    select.replaceChildren(...choices.map(([value, text]) => {
      const option = document.createElement("option");
      option.value = value;
      option.textContent = text;
      return option;
    }));
  }
  select.value = view.filter;
  const box = $("list-find");
  if (box.value !== view.find) box.value = view.find;
  let shown = 0;
  for (const row of list) {
    const show = rowMatches(row, view);
    if (row.tr) row.tr.classList.toggle("find-out", !show);
    if (show) shown++;
  }
  $("list-none").hidden = !list.length || shown > 0;
  sayFound(view.find.trim() || view.filter ? t("listFound")(shown, list.length) : "");
  checkRowMenu();
}
// the find box as the user types in it, and the filter as it is chosen
function findTyped() {
  const view = state.view[state.section];
  if (!view) return;
  view.find = $("list-find").value;
  paintFind();
}
function filterChosen() {
  const view = state.view[state.section];
  if (!view) return;
  view.filter = $("list-filter").value;
  paintFind();
}
// Esc in the find box empties it (it is typing: the queue is not cancelled, see onKey)
function findKey(event) {
  if (event.key !== "Escape" || !$("list-find").value) return;
  event.preventDefault();
  $("list-find").value = "";
  findTyped();
}
// a section's view shows every row again: the box empty and the filter on all
function resetView(section) {
  if (state.view[section]) Object.assign(state.view[section], { find: "", filter: "" });
}
// Show all, where nothing matches
function showAll() {
  if (!state.view[state.section]) return;
  resetView(state.section);
  paintFind();
}

// ---- sort the list ---------------------------------------------------------------------------------

// the headers of the list that sort it (Game, Size and State): each a th with data-sort, its button holding the text
const sortHeads = () => Array.from(document.querySelectorAll("#files th[data-sort]"));
// whether a section's list may be sorted again: a sort is chosen, and its own queue is not running (its rows keep
// their place then, so the order of the work is always the order seen; another section's queue does not hold it), nor
// is any queue being planned and asked about (from Plan to Start, as toLocked): its rows were taken in that order
const sortHeld = section => (state.busy && !running()) || (running() && state.job.section === section);
const sortFree = section => !!(state.view[section] && state.view[section].sortKey) && !sortHeld(section);
// the rank of a state, problems first: error (and a game that could not be read, shown as one), cancelled, skipped,
// not ended (working, waiting or not started), ok
const stateRanks = { error: 0, cancelled: 1, skipped: 2, ok: 4 };
const stateRank = row => (Object.prototype.hasOwnProperty.call(stateRanks, row.state) ? stateRanks[row.state] : row.error ? 0 : 3);
const sortName = row => (row.game && row.game.Name) || baseName(row.path);
// sortList puts the rows of a section in the order of its sort, in place: the list is the order of the work (Start,
// the estimates and the queue take its rows in it). Ties, and no sort, keep the order added; a row not read yet has
// no size, and goes last both ways
function sortList(section) {
  const view = state.view[section], list = state.lists[section];
  if (!view || !list) return;
  const dir = view.sortDir < 0 ? -1 : 1;
  const by = {
    name: (a, b) => dir * sortName(a).localeCompare(sortName(b), undefined, { numeric: true, sensitivity: "base" }),
    size: (a, b) => (!a.game || !b.game ? (a.game ? -1 : 0) + (b.game ? 1 : 0) : dir * (onDisk(a.game) - onDisk(b.game))),
    state: (a, b) => dir * (stateRank(a) - stateRank(b)),
  }[view.sortKey];
  list.sort((a, b) => (by && by(a, b)) || a.seq - b.seq);
}
// placeSorted sorts a section again after rows of it were read, and puts the table of the open one in that order, only
// when it changed (placeChildren): rows put in again play their entrance again, and a To being chosen closes
function placeSorted(section) {
  if (!sortFree(section)) return;
  sortList(section);
  if (section === state.section) placeChildren($("rows"), state.lists[section].map(row => row.tr));
}
// sortSoon sorts a section once its rows stop being read for 400 ms not once per row read
const sortTimers = {};
function sortSoon(section) {
  if (!sortFree(section)) return;
  clearTimeout(sortTimers[section]);
  sortTimers[section] = setTimeout(() => { delete sortTimers[section]; placeSorted(section); }, 400);
}
// a header clicked: ascending, then descending, then back to the order added; nothing while the queue runs
function sortBy(key) {
  const section = state.section, view = state.view[section];
  if (!view || sortHeld(section)) return;
  if (view.sortKey !== key) Object.assign(view, { sortKey: key, sortDir: 1 });
  else if (view.sortDir > 0) view.sortDir = -1;
  else Object.assign(view, { sortKey: "", sortDir: 1 });
  sortList(section);
  render();
}
// the headers say the sort of the open section (aria-sort, and the arrow by its class), and are disabled, saying
// why, while its queue runs
function paintSort() {
  const view = state.view[state.section], held = sortHeld(state.section);
  for (const th of sortHeads()) {
    const on = !!view && view.sortKey === th.dataset.sort, up = on && view.sortDir > 0;
    th.setAttribute("aria-sort", on ? (up ? "ascending" : "descending") : "none");
    th.classList.toggle("sort-asc", up);
    th.classList.toggle("sort-desc", on && !up);
    const button = th.querySelector("button");
    button.disabled = held;
    button.title = held ? t("sortBusy") : "";
  }
}

// what becomes of the packs of a game packed already: shown when Convert has one
function paintPackedChoice() {
  $("packed-block").hidden = state.section !== "convert" || !(state.lists.convert || []).some(row => packedZstd(row.game));
  for (const input of document.querySelectorAll('input[name="packed-games"]')) input.checked = input.value === (state.settings.KeepPacks ? "keep" : "again");
}

function paintOptions() {
  const section = state.section, s = state.settings;
  document.querySelectorAll("#options [data-for]").forEach(block => { block.hidden = !block.dataset.for.split(" ").includes(section); });
  $("options").hidden = section === "details" || section === "settings" || section === "history" || section === "console" || section === "saves"
    || section === "compare";
  $("delete-originals").checked = state.deleteOriginals;
  $("delete-hint").textContent = state.deleteOriginals ? t(s.DeletePermanently ? "deleteForGood" : "deleteToBin") : "";
  $("rename-template").textContent = s.NameTemplate || defaultTemplate;
  const all = state.convertAll;
  for (const input of document.querySelectorAll('input[name="convert-all"]')) input.checked = input.value === all;
  // an .ffpkg, .ffpfs or .ffpfsc is offered (Convert all to, the names preview) only by an engine that writes it
  for (const [needs, can] of [["ffpkg", canFfpkg], ["ffpfs", canFfpfs], ["ffpfsc", canFfpfsc], ["pkg", canPkg]])
    for (const element of document.querySelectorAll('[data-needs="' + needs + '"]')) element.hidden = !can();
  paintPackedChoice();
  paintLevel(s.Level);
  $("dest").textContent = s.LastDest ? ltr(s.LastDest) : t("destNone");
  $("dest").classList.toggle("empty", !s.LastDest);
  $("dest").title = s.LastDest || "";
  // where Convert all to puts each game
  $("dest-hint").textContent = t({ exfat: "destExfatHint", p5z: "destP5zHint", ffpkg: "destFfpkgHint", ffpfs: "destFfpfsHint", ffpfsc: "destFfpfscHint", pkg: "destPkgHint",
    folder: "destFolderHint", original: "destOriginalHint" }[all] || "destExfatHint");
  // the runtime in use: the one chosen, else the built-in one; with neither, only a folder or an .exfat is at a loss
  const runtime = $("runtime-state"), builtIn = !s.Runtime && builtInRuntime();
  runtime.classList.toggle("ok", !!runtimeInUse());
  runtime.classList.toggle("bad", !runtimeInUse() && needsRuntime(all));
  runtime.textContent = s.Runtime || (builtIn ? t("runtimeBuiltIn")(state.setup.builtInRuntimeVersion) : t("runtimeUnset"));
  runtime.title = runtimeInUse();
  $("choose-runtime").textContent = s.Runtime ? t("runtimeChange") : builtIn ? t("runtimeChooseOther") : t("runtimeChoose");
  for (const element of document.querySelectorAll("#options input, #options button")) element.disabled = state.busy;
  paintRepairOptions();
}

// the buttons of the shares of repair data in a group, the one of Settings on, each choosing it
function paintPercents(group, enabled) {
  const chosen = Number(state.settings.RepairPercent) || 5;
  if (group.children.length !== percents.length) {
    group.replaceChildren(...percents.map(percent => {
      const button = document.createElement("button");
      button.setAttribute("role", "radio");
      button.dataset.percent = String(percent);
      button.addEventListener("click", () => { keep({ RepairPercent: percent }); render(); });
      return button;
    }));
  }
  for (const button of group.children) {
    const on = Number(button.dataset.percent) === chosen;
    button.textContent = t("percent")(Number(button.dataset.percent));
    button.classList.toggle("on", on);
    button.setAttribute("aria-checked", on);
    button.disabled = !enabled;
  }
}

// why the window offers no repair data: no maxpack-par2; "" when it does
const repairWhyNot = () => (hasPar2() ? "" : t("repairNoPar2"));

// the repair data in Convert (the box and its share, off until it is ticked, as Settings keeps it; only the games
// packed to a .p5z, an .exfat or an .ffpkg get it) and in Verify (add it to the .p5z of the list, or repair the damaged ones with
// theirs)
function paintRepairOptions() {
  const s = state.settings, why = repairWhyNot(), offered = !why && !state.busy;
  $("repair-data").checked = !!s.RepairData && !why;
  $("repair-data").disabled = !offered;
  paintPercents($("repair-percent"), offered && !!s.RepairData);
  // what the box does is its help; why there is none is a warning in sight
  $("repair-hint").textContent = t("repairDataHint") + " " + t("repairOnlyP5z");
  $("repair-why").hidden = !why;
  $("repair-why").textContent = why;
  const list = state.lists.verify, verifyWhy = hasPar2() ? "" : t("repairNoPar2");
  paintPercents($("verify-percent"), !verifyWhy && !state.busy);
  $("add-repair").disabled = !!verifyWhy || state.busy || !list.some(row => protectable(row.game));
  $("repair-damaged").disabled = !!verifyWhy || state.busy || !list.some(canRepair);
  $("verify-repair-why").hidden = !verifyWhy;
  $("verify-repair-why").textContent = verifyWhy;
}

function paintLevel(level) {
  level = Math.min(22, Math.max(1, Number(level) || 19));
  $("level").value = level;
  $("level-value").textContent = level;
  for (const button of document.querySelectorAll("button[data-level]")) {
    const [, low, high] = presets.find(([at]) => String(at) === button.dataset.level);
    button.classList.toggle("on", level >= low && level <= high);
  }
  $("level-hint").textContent = t("levelHint")(level);
}

function paintSettings() {
  const s = state.settings, setup = state.setup;
  // "" is "System": the language is the one of the system until one is chosen
  for (const button of document.querySelectorAll("button[data-lang]")) {
    const on = button.dataset.lang === (s.Lang || "");
    button.classList.toggle("on", on);
    button.setAttribute("aria-checked", on);
  }
  for (const button of document.querySelectorAll("button[data-theme]")) {
    button.classList.toggle("on", button.dataset.theme === s.Theme);
    button.setAttribute("aria-checked", button.dataset.theme === s.Theme);
  }
  // the built-in ampr-emu-ng, or the one chosen instead of it, which can be dropped to go back to it
  const builtIn = builtInRuntime();
  $("pref-runtime").textContent = s.Runtime || (builtIn ? t("runtimeBuiltIn")(state.setup.builtInRuntimeVersion) : t("runtimeUnset"));
  $("pref-runtime").classList.toggle("bad", !runtimeInUse());
  $("pref-runtime").title = runtimeInUse();
  $("pref-runtime-choose").textContent = runtimeInUse() ? t("runtimeChooseOther") : t("choose");
  $("pref-runtime-clear").textContent = builtIn ? t("runtimeUseBuiltIn") : t("forget");
  $("pref-runtime-clear").hidden = !s.Runtime;
  $("pref-low").checked = !!s.LowPriority;
  $("pref-end-notice").checked = !s.QuietEnd;
  $("pref-store-covers").checked = !!s.StoreCovers;
  paintKeys();
  // the passcode of PS5 packages: empty is the default; one being typed stays as it is
  if (document.activeElement !== $("pref-passcode")) {
    $("pref-passcode").value = s.Passcode || "";
    $("passcode-bad").hidden = true;
  }
  $("pref-leftovers").checked = !s.KeepLeftovers;
  // the watched folder: on only with a folder; what it makes may go to the console too
  $("pref-watch").checked = !!s.WatchOn && !!s.WatchFolder;
  $("pref-watch").disabled = !s.WatchFolder;
  $("pref-watch-folder").textContent = s.WatchFolder || t("watchNoFolder");
  paintWatchStatus(s);
  $("pref-watch-send").checked = !!s.WatchSend;
  $("pref-watch-send").disabled = !s.WatchOn;
  $("pref-watch-send-row").classList.toggle("off", !s.WatchOn);
  const existing = s.WatchOn ? Number(state.watch.existing) || 0 : 0;
  $("pref-watch-existing-row").hidden = !existing;
  $("pref-watch-existing").textContent = t("watchExisting")(existing);
  // the console a .p5z is sent to: one being typed stays as it is
  if (document.activeElement !== $("pref-console-ip")) {
    $("pref-console-ip").value = s.ConsoleIP || "";
    $("console-ip-bad").hidden = true;
  }
  if (document.activeElement !== $("pref-console-code")) {
    $("pref-console-code").value = s.ConsoleCode || "";
    $("console-code-bad").hidden = true;
  }
  // the threads Convert gives the engine: all of them, or the ones a measure found
  const cpu = cpuThreads();
  $("pref-threads").textContent = s.Threads > 0 ? t("threadsSome")(s.Threads, cpu) : t("threadsAll")(cpu);
  $("pref-threads-all").hidden = !(s.Threads > 0);
  $("pref-threads-all").disabled = state.busy;
  $("pref-measure").disabled = state.busy || !go.has() || !!(setup && setup.coreError);
  $("pref-delete").checked = !!s.DeleteOriginals;
  $("pref-forgood").checked = !!s.DeletePermanently;
  $("pref-forgood").disabled = !s.DeleteOriginals;
  $("pref-forgood-row").classList.toggle("off", !s.DeleteOriginals);
  $("pref-repair").checked = !!s.RepairData && hasPar2();
  $("pref-repair").disabled = !hasPar2();
  paintPercents($("pref-repair-percent"), hasPar2());
  $("pref-repair-why").textContent = hasPar2() ? "" : t("repairNoPar2");
  $("pref-log").textContent = setup && setup.logFile ? t("logAt")(setup.logFile) : "";
  $("pref-history-keep").value = String(Number(s.HistoryKeep) || 0);
  const templates = (setup && setup.templates) || [defaultTemplate];
  if ($("templates").children.length !== templates.length) {
    $("templates").replaceChildren(...templates.map(template => {
      const button = document.createElement("button");
      button.setAttribute("role", "radio");
      button.dataset.template = template;
      button.textContent = template;
      button.addEventListener("click", () => setTemplate(template));
      return button;
    }));
  }
  const template = s.NameTemplate || defaultTemplate;
  for (const button of $("templates").children) {
    button.classList.toggle("on", button.dataset.template === template);
    button.setAttribute("aria-checked", button.dataset.template === template);
  }
  if (document.activeElement !== $("template")) $("template").value = template;
  $("about-version").textContent = setup ? setup.version : "—";
  $("about-core").textContent = !setup ? "—" : coreText(setup) || setup.coreVersion;
  $("about-core").classList.toggle("bad", !!(setup && setup.coreError));
  const tile = $("settings-tile");
  if (!tile.firstChild) tile.append(document.querySelector('nav button[data-section="settings"] svg').cloneNode(true));
  paintExplorer();
  paintUpdate();
}

// ---- new versions (Settings › Internet) ----------------------------------------------------------------

// what the look for a new version says: nothing while it is off; in a build without the key, that it cannot
const updateAvailable = () => !!(state.setup && state.setup.updateKey);
function updateText(view) {
  if (!updateAvailable() || (view && view.state === "unavailable")) return t("updateUnavailable");
  if (!state.settings.UpdateCheck) return "";
  if (!view) return t("updateChecking");
  switch (view.state) {
    case "none": return t("updateNone");
    case "found": return t(view.install ? "updateFoundInstall" : "updateFoundPage")(view.version);
    case "error": return typeof texts.en["updateError_" + view.error] === "string" ? t("updateError_" + view.error) : t("updateError_network");
  }
  return "";
}
function paintUpdate() {
  const view = state.update, found = !!view && view.state === "found" && !!state.settings.UpdateCheck;
  $("pref-update").checked = updateAvailable() && !!state.settings.UpdateCheck;
  $("pref-update").disabled = !updateAvailable() || !go.has();
  $("update-status").textContent = state.updateAsked || !updateAvailable() ? updateText(view) : "";
  $("update-status").classList.toggle("warning", !!view && view.state === "error" || !updateAvailable());
  $("update-go").hidden = !found;
  $("update-go").textContent = found ? t(view.install ? "updateInstall" : "updateOpenPage") : "";
}
// looks for a new version once Settings says so: the window asks GitHub once each time MaxPack starts
async function checkUpdate() {
  if (!updateAvailable() || !state.settings.UpdateCheck || state.updateAsked) return;
  state.updateAsked = true;
  state.update = null;
  paintUpdate();
  const view = await go.call("CheckUpdate").catch(() => ({ state: "error", error: "network" }));
  // turned off meanwhile: it is asked again when it is turned on
  if (view && view.state === "off") {
    state.updateAsked = false;
    state.update = null;
  } else {
    state.update = view || { state: "error", error: "network" };
  }
  if (state.update && state.update.state === "found" && !state.updateTold) {
    state.updateTold = true;
    toast(t("updateFoundToast")(state.update.version));
  }
  paintUpdate();
}
// Update: on Windows the installer, checked again, runs and MaxPack closes (not while a queue runs); elsewhere
// the release's page opens
async function runUpdate() {
  const view = state.update;
  if (!view || view.state !== "found") return;
  if (view.install && state.busy) { toast(t("updateWait")); return; }
  await go.call("Update").catch(error => toast(/^busy/.test(message(error)) ? t("updateWait") : message(error)));
}

// ---- MaxPack in the Explorer of Windows (Settings › Windows Explorer) -------------------------------

// the switches of the places, the names the window gives them, and where ExplorerPlaces tells each
const explorerPlaces = [["menu", "menu", "menu"], ["sendto", "sendto", "sendTo"], ["files", "files", "files"]];

// each switch is on while its place is there for this copy of MaxPack; one there for another copy
// (or for this one before it was moved) says so, and turning it on writes it for this one. The
// portable version writes nothing in Windows: its switches stay off, and it says why
function paintExplorer() {
  const setup = state.setup, places = state.explorer, portable = !!(setup && setup.portable);
  $("pref-explorer").hidden = !(setup && setup.explorer);
  $("explorer-portable").hidden = !portable;
  $("explorer-for").hidden = portable;
  for (const [id, , field] of explorerPlaces) {
    const where = places[field] || "";
    $("pref-" + id).checked = where === "here";
    $("pref-" + id).disabled = portable || !go.has() || !!state.explorerBusy;
    $(id + "-status").textContent = where === "moved" ? t("explorerMoved") : id === "files" && where === "here" && places.filesOther ? t("explorerOther") : "";
  }
}
// the entries of the menu of the Explorer, in the language of the page
const menuTexts = () => ({ convert: t("menuConvert"), verify: t("menuVerify"), details: t("menuDetails") });
async function setExplorer(place, on) {
  state.explorerBusy = true;
  paintExplorer();
  try {
    state.explorer = await go.call("SetExplorerPlace", place, on, menuTexts());
  } catch (error) {
    toast(message(error));
    state.explorer = await go.call("ExplorerPlaces").catch(() => state.explorer);
  } finally {
    state.explorerBusy = false;
  }
  render();
}
// what is there for this copy follows it: the menu speaks the language of the page (the installer
// wrote it in its own, and the language may change), and .p5z files get the thumbnails that a
// MaxPack before this one did not add
function relabelMenu() {
  if (state.explorer.menu === "here" || state.explorer.files === "here") go.call("RelabelExplorerMenu", menuTexts()).catch(() => { });
}
async function loadExplorer() {
  if (!state.setup || !state.setup.explorer) return;
  state.explorer = await go.call("ExplorerPlaces").catch(() => state.explorer);
  relabelMenu();
  render();
}

function paintStart() {
  const section = state.section, list = state.lists[section] || [], consoleOn = section === "console";
  const start = $("start"), acts = queues.includes(section) || section === "rename" || consoleOn;
  // the Console section's Send shows whenever a console is set, also beside Cancel while a queue runs (its own sends
  // too): what it sends then waits for that queue to end
  start.hidden = consoleOn ? !consoleSet() : !acts || (running() && section !== "rename");
  start.textContent = consoleOn ? t("sendGo") : acts ? t(section) : "";
  // Convert waits for every row to be read: a DLC still being read must not be left out of its game; and needs a
  // game with something to become. Send, for a .p5z marked and a drive of the console to send it to
  start.disabled = consoleOn ? !go.has() || !!(state.setup && state.setup.coreError) || !pickedRows().length || !chosenDrive()
    : state.busy || !go.has() || !!(state.setup && state.setup.coreError) || !list.some(row => row.game && !(section === "convert" && (isDlc(row.game) || !row.to)))
    || (section === "convert" && readingRows(section).length > 0)
    || (section === "rename" && (running() || !list.some(row => row.renameTo && !row.renameBlock && row.state !== "ok")));
  $("cancel").hidden = !running();
  $("cancel").disabled = state.cancelling;
  // Estimate, beside Start in Convert: what each game would give; Stop estimating while it runs
  const estimate = $("estimate"), run = state.estimateRun;
  estimate.hidden = section !== "convert" || running() || (!run && !list.some(estimable));
  estimate.textContent = t(run ? "estimateStop" : "estimateGo");
  estimate.disabled = run ? run.stopping : state.busy || !go.has() || !!(state.setup && state.setup.coreError) || readingRows("convert").length > 0;
  // Pause and Resume, for the queues that can
  $("pause").hidden = !running() || !queues.includes(state.job.section);
  $("pause").textContent = t(state.paused ? "resume" : "pause");
  $("pause").disabled = !canPause() || state.pausing;
  for (const id of ["add-files", "add-folder", "empty-files", "empty-folder"]) $(id).disabled = !go.has();
  $("clear").disabled = state.busy || list.length === 0;
  paintWhenDone();
}

// what a list holds, at its foot: its games and what they take on disk (as their rows say), the DLC
// (which go inside them) apart
function listedText(list) {
  if (!list.length) return t("nothing");
  const bytes = list.reduce((sum, row) => sum + (row.game ? onDisk(row.game) : 0), 0);
  const dlc = list.filter(row => isDlc(row.game)).length;
  return dlc ? t("listedDlc")(list.length - dlc, dlc, bytes) : t("listed")(list.length, bytes);
}

function paintSummary() {
  const job = state.job, bar = $("total-bar");
  if (running()) {
    const { share, left } = progressOf(job);
    const rows = inQueue(job), finished = rows.filter(row => ended.includes(row.state)).length;
    $("summary-text").textContent = t("working")(finished, rows.length, Math.floor(share * 100));
    bar.hidden = false;
    bar.firstElementChild.style.transform = "scaleX(" + share + ")";
    bar.classList.toggle("paused", state.paused);
    tellBar(bar, share);
    $("status").textContent = state.cancelling ? t("cancelling") : state.paused ? t("pausedStatus")
      : [job.rate > 0 ? t("speed")(size(job.rate)) : "", left >= 1 ? t("timeLeft")(time(Math.round(left))) : ""].filter(Boolean).join(" · ");
    return;
  }
  $("summary-text").textContent = state.section === "console" ? pickedText() : state.section === "compare" ? "" : listedText(state.lists[state.section] || []);
  bar.hidden = true;
  // why Convert waits, else how the last queue of this section ended, in the language of now
  const last = job && job.summary && job.section === state.section;
  const reading = state.section === "convert" ? readingRows("convert").length : 0;
  $("status").textContent = reading ? t("readingWait")(reading) : state.powerFailed || (last ? summaryLine(job.summary) : "");
}

function render() {
  const section = state.section, settings = section === "settings", historyOn = section === "history", consoleOn = section === "console";
  const savesOn = section === "saves", compareOn = section === "compare";
  paintTexts();
  paintNav();
  $("work").hidden = settings || historyOn || savesOn;
  $("settings").hidden = !settings;
  $("history").hidden = !historyOn;
  $("saves").hidden = !savesOn;
  document.body.classList.toggle("busy", state.busy);
  if (historyOn) paintHistory();
  else if (savesOn) paintSaves();
  else if (!settings) {
    paintHead();
    // the Console and Compare sections have their own page in place of the list
    $("drop").hidden = consoleOn || compareOn;
    $("console-page").hidden = !consoleOn;
    $("compare-page").hidden = !compareOn;
    if (consoleOn) paintConsole(); else if (compareOn) paintCompare(); else paintList();
    $("toolbar").hidden = consoleOn || compareOn || !(state.lists[section] || []).length;
  }
  paintDriveSelect();
  paintOptions();
  paintSettings();
  paintStart();
  paintSummary();
  setupHelp();
  refreshHelp();
  // a row of Convert that waits for its estimate gets it once nothing else runs
  askEstimates();
  checkRowMenu();
}

// what is wrong with maxpack-core, in the language; "" when nothing is
function coreText(setup) {
  if (!setup || !setup.coreError) return "";
  return setup.coreOtherVersion ? t("coreOtherVersion") + " (" + setup.coreVersion + ")" : setup.coreError;
}

function banner(text) {
  $("banner").hidden = !text;
  $("banner-text").textContent = text || "";
}

let toastTimer = 0;
function toast(text) {
  if (!text) return;
  clearTimeout(toastTimer);
  // a dialog is drawn over the whole page, its dimmed backdrop included: what is said while one is open goes inside
  // it, to be over the backdrop too, and back to the page when the dialog closes
  const over = [...document.querySelectorAll("dialog[open]")].filter(dialog => dialog.matches(":modal")).pop();
  if ($("toast").parentNode !== (over || document.body)) (over || document.body).append($("toast"));
  if (over) over.addEventListener("close", () => { if (over.contains($("toast"))) document.body.append($("toast")); }, { once: true });
  $("toast").textContent = text;
  $("toast").hidden = false;
  toastTimer = setTimeout(() => { $("toast").hidden = true; }, 4000);
}

// ---- History: the queues that ended --------------------------------------------------------------------------

// what a mode of a queue did, in the words the page says it with elsewhere; for Convert, what each game became
const workModes = { repair: "repairDamaged", protect: "addRepair", add_dlc: "addDlc", update: "growDumpTitle", compact: "compactWork" };
// what a game of Convert became, by the mode it ran with (its To): a .p5z made a folder says the folder, as nextStep
// does, and one made into an image the image
const madeAs = mode => toLabel({ convert: "exfat", convert_ffpkg: "ffpkg", convert_ffpfs: "ffpfs", console: "folder" }[mode] || mode);
// what a work did with a game of it (the export's column)
const gameDoing = (work, row) => (workModes[work.mode] ? t(workModes[work.mode]) : work.section === "convert" ? madeAs((row && row.to) || work.mode) : "");
// what a work did: for Convert each To of its games, once ("Convert: .exfat, .p5z")
const workDoing = work => (workModes[work.mode] || work.section !== "convert" ? gameDoing(work)
  : [...new Set((work.rows || []).map(row => gameDoing(work, row)).filter(Boolean))].join(", "));
// the section of a work and what it did: "Convert: .exfat", "Verify: Add repair data", "Console"
const workWhat = work => [t(work.section) || work.section, workDoing(work)].filter(Boolean).join(": ");
// the result of a game of a work, as its badge says it
const workState = result => (typeof texts.en["state_" + result] === "string" ? t("state_" + result) : result || "");
// a work in one line: what it did, its games and how they ended, how long it took and what it saved
function workLine(work) {
  return [workWhat(work), t("historyGames")((work.rows || []).length), work.failed ? t("gamesFailed")(work.failed) : "",
    work.cancelledGames ? t("gamesCancelled")(work.cancelledGames) : "", work.skipped ? t("gamesSkipped")(work.skipped) : "",
    time(work.seconds || 0), work.saved ? t("saved")(work.saved) : ""].filter(Boolean).join(" · ");
}
// when a work started, as the text file and the export write it: 2026-12-05 14:32, in the PC's time
function workWhen(when) {
  const at = new Date(when), two = n => String(n).padStart(2, "0");
  return at.getFullYear() + "-" + two(at.getMonth() + 1) + "-" + two(at.getDate()) + " " + two(at.getHours()) + ":" + two(at.getMinutes());
}
// a work as the text file keeps it: its line, then a line for each game
function workText(work) {
  const head = [workWhen(work.when), workLine(work), work.watched ? t("historyWatched") : "", work.cancelled ? t("state_cancelled") : ""].filter(Boolean).join(" · ");
  const games = work.rows.map(row => "  " + [workState(row.state), row.name + (row.titleId ? " (" + row.titleId + ")" : ""), row.note,
    row.source + (row.output ? " → " + row.output : "")].filter(Boolean).join(" · "));
  return [head, ...games].join("\n");
}
// a game of a queue as History keeps it: as its row showed it, with the sizes it knew (0 when it did not) and, in a
// queue of Convert, the mode it ran with (each game goes by its own To: the queue's mode is per_row)
function historyRow(row, job) {
  const game = row.game;
  return { name: (game && game.Name) || baseName(row.path), titleId: titleOf(game), state: row.state, note: noteText(row), source: row.path, output: row.out || "",
    before: game ? beforeOf(row) : 0, after: row.state === "ok" ? Number(row.outSize) || 0 : 0, to: job.section === "convert" ? row.mode || job.mode : "" };
}
// the answers of the window to the history asked, in order: one older than the last applied is left (two queues may
// end close together, and their answers come back in any order)
let historyAsked = 0, historyApplied = 0;
function historyAnswered(asked, works) {
  if (asked < historyApplied) return;
  historyApplied = asked;
  state.history = works || [];
  if (state.section === "history") paintHistory();
}
// a queue that ended goes to History when a game of it was tried (and there is a folder to keep it in); the window
// gives back the works kept. A failure is only said: the end of the queue goes on
function keepInHistory(job, summary, cancelled) {
  const count = name => Number(summary[name]) || 0;
  if (!(count("Done") + count("Failed") + count("Skipped") + count("Cancelled")) || state.historyFile === "") return;
  try {
    const work = { when: job.started || Date.now(), section: job.section, mode: job.mode, watched: !!job.watched, cancelled: !!cancelled,
      seconds: Math.round(count("Duration") / 1e9), done: count("Done"), failed: count("Failed"), skipped: count("Skipped"), cancelledGames: count("Cancelled"),
      saved: count("Saved"), rows: inQueue(job).map(row => historyRow(row, job)) };
    work.text = workText(work);
    const asked = ++historyAsked;
    go.call("AddToHistory", work, Number(state.settings.HistoryKeep) || 0).then(works => historyAnswered(asked, works), error => toast(message(error)));
  } catch (error) {
    toast(message(error));
  }
}
// the works kept and where the text file is, asked once as the page starts
async function loadHistory() {
  state.historyFile = await go.call("HistoryFile").catch(() => null);
  state.history = (await go.call("History").catch(() => null)) || [];
  if (state.section === "history") paintHistory();
}

// a work with a problem: a game failed or cancelled, or the queue cancelled
const workProblem = work => work.failed > 0 || work.cancelledGames > 0 || !!work.cancelled;
// the games of a work that a view of History leaves: none of it (null) when it has no problem and only those are
// shown; with words found, its games that have them all in their name, title ID or paths (null when none has)
function historyMatches(work, view) {
  if (view.filter === "problems" && !workProblem(work)) return null;
  const words = findWords(view.find);
  const rows = (work.rows || []).filter(row => hasWords(words, [row.name, row.titleId, row.source, row.output].join(" ")));
  return rows.length || !words.length ? rows : null;
}
// the works History shows, newest first, each with its games shown
const historyShown = () => [...state.history].sort((a, b) => b.when - a.when)
  .map(work => ({ work, rows: historyMatches(work, state.historyView) })).filter(shown => shown.rows);
// the day a work is under: Today, Yesterday, the weekday within a week, else the date, in the language of the window
function workDay(when, now) {
  const midnight = at => { const day = new Date(at); return new Date(day.getFullYear(), day.getMonth(), day.getDate()).getTime(); };
  const days = Math.round((midnight(now) - midnight(when)) / 86400000), tag = languageInfo(state.lang)[2] || state.lang;
  if (days === 0) return t("historyToday");
  if (days === 1) return t("historyYesterday");
  return new Date(when).toLocaleDateString(tag, days > 1 && days < 7 ? { weekday: "long" } : { day: "numeric", month: "long", year: "numeric" });
}
// the works shown by day, as History heads them
function historyGroups(now) {
  const groups = [];
  for (const shown of historyShown()) {
    const label = workDay(shown.work.when, now), last = groups[groups.length - 1];
    if (last && last.label === label) last.works.push(shown);
    else groups.push({ label, works: [shown] });
  }
  return groups;
}
// a card is known by when its work started
const workKey = work => String(work.when);

// a game of a work opened: its result, its name and ID, its note and where it came from and went
function workGame(row) {
  const item = document.createElement("li"), badge = document.createElement("span"), text = document.createElement("div");
  badge.className = "badge " + (ended.includes(row.state) ? row.state : "waiting");
  badge.textContent = workState(row.state);
  const name = document.createElement("b"), id = document.createElement("span"), where = document.createElement("small");
  name.textContent = row.name;
  id.className = "muted";
  id.textContent = row.titleId || "";
  where.className = "work-path";
  where.textContent = ltr(row.source || "") + (row.output ? " → " + ltr(row.output) : "");
  text.className = "work-game";
  text.append(name, id);
  if (row.note) {
    const note = document.createElement("small");
    note.className = "work-note";
    note.textContent = row.note;
    text.append(note);
  }
  text.append(where);
  item.append(badge, text);
  return item;
}
// a work's card: its time and line, and the watched folder's and the cancel's marks; it opens on its games, which are
// made the first time it opens
function workCard(shown) {
  const { work, rows } = shown, tag = languageInfo(state.lang)[2] || state.lang;
  const card = document.createElement("details"), head = document.createElement("summary"), games = document.createElement("ul");
  card.className = "work-card" + (workProblem(work) ? " problem" : "");
  const when = document.createElement("span"), line = document.createElement("span");
  when.className = "work-time";
  when.textContent = new Date(work.when).toLocaleTimeString(tag, { hour: "2-digit", minute: "2-digit" });
  line.className = "work-line";
  line.textContent = workLine(work);
  head.append(when, line);
  for (const [on, text, tone] of [[work.watched, t("historyWatched"), ""], [work.cancelled, t("state_cancelled"), " bad"]]) {
    if (!on) continue;
    const mark = document.createElement("span");
    mark.className = "work-mark" + tone;
    mark.textContent = text;
    head.append(mark);
  }
  games.className = "work-games";
  card.append(head, games);
  let filled = false;
  card.fill = () => { if (!filled) { filled = true; games.replaceChildren(...rows.map(workGame)); } };
  card.open = state.historyOpen.has(workKey(work));
  card.shownOpen = card.open;
  if (card.open) card.fill();
  card.addEventListener("toggle", () => historyToggled(card, work));
  return card;
}
// a card opened or closed by hand stays so (painting it open or closed tells nothing)
function historyToggled(card, work) {
  if (card.open === card.shownOpen) return;
  card.shownOpen = card.open;
  if (card.open) state.historyOpen.add(workKey(work));
  else state.historyOpen.delete(workKey(work));
  if (card.open && card.fill) card.fill();
}

function paintHistory() {
  const tile = $("history-tile");
  if (!tile.firstChild) tile.append(document.querySelector('nav button[data-section="history"] svg').cloneNode(true));
  const view = state.historyView, groups = historyGroups(Date.now()), shown = groups.reduce((sum, group) => sum + group.works.length, 0);
  $("history-tools").hidden = !state.history.length;
  if ($("history-find").value !== view.find) $("history-find").value = view.find;
  $("history-filter").value = view.filter;
  for (const id of ["history-open-all", "history-close-all", "history-export"]) $(id).disabled = !shown;
  const empty = state.historyFile === "" ? t("historyNoFolder") : !state.history.length ? t("historyEmpty") : !shown ? t("nothingFound") : "";
  $("history-empty").hidden = !empty;
  $("history-empty").textContent = empty;
  $("history-list").replaceChildren(...groups.flatMap(group => {
    const head = document.createElement("h2");
    head.className = "history-day";
    head.textContent = group.label;
    return [head, ...group.works.map(workCard)];
  }));
}
// the find of History as the user types in it: the works found open on their games, and the cards open before it
// are open again once it is emptied
function historyFindTyped() {
  const view = state.historyView, was = findWords(view.find).length > 0;
  view.find = $("history-find").value;
  const finding = findWords(view.find).length > 0;
  if (finding && !was) view.openBefore = new Set(state.historyOpen);
  if (finding) {
    state.historyOpen = new Set(view.openBefore);
    for (const shown of historyShown()) state.historyOpen.add(workKey(shown.work));
  } else if (was) state.historyOpen = view.openBefore || new Set();
  paintHistory();
}
// Esc in History's find box empties it (it is typing: the queue is not cancelled, see onKey), as in the lists' box
function historyFindKey(event) {
  if (event.key !== "Escape" || !$("history-find").value) return;
  event.preventDefault();
  $("history-find").value = "";
  historyFindTyped();
}
function historyFilterChosen() {
  state.historyView.filter = $("history-filter").value;
  paintHistory();
}
function historyOpenAll() {
  for (const shown of historyShown()) state.historyOpen.add(workKey(shown.work));
  paintHistory();
}
function historyCloseAll() {
  state.historyOpen.clear();
  paintHistory();
}
// Export: XLSX or CSV, then where (the window asks); a row for each game shown, with the find and the filter
async function exportHistory() {
  const format = await ask($("history-export-dialog"));
  if (format !== "xlsx" && format !== "csv") return;
  const header = ["historyColWhen", "historyColSection", "historyColWhat", "game", "historyColId", "historyColResult", "historyColNote", "historyColSource",
    "historyColOutput", "historyColBefore", "historyColAfter"].map(key => t(key));
  const rows = historyShown().flatMap(({ work, rows: games }) => games.map(row => [workWhen(work.when), t(work.section) || work.section, gameDoing(work, row),
    row.name, row.titleId || "", workState(row.state), row.note || "", row.source || "", row.output || "", row.before || "", row.after || ""]));
  const path = await go.call("ExportHistory", format, { Sheet: t("history"), File: t("historyFileName"), Header: header }, rows)
    .catch(error => { toast(message(error)); return ""; });
  if (path) toast(t("historyExported")(ltr(path)));
}
// Clear history: asked first, then both files go
async function clearHistory() {
  if (await ask($("history-clear-dialog")) !== "clear") return;
  try {
    await go.call("ClearHistory");
    state.history = [];
    state.historyOpen.clear();
  } catch (error) {
    toast(message(error));
  }
  paintHistory();
}
// Open the text file: in the editor of the system; none yet is said in the language of the window
function openHistoryFile() {
  return go.call("OpenHistoryFile").catch(error => toast(message(error) === "the history is empty" ? t("historyFileEmpty") : message(error)));
}
// Settings › Keep in history: a choice that leaves out works kept asks first, saying how many of the oldest go (kept,
// the choice goes back and nothing changes); the choice is saved (0 for All), and once it is, what is past it goes. A
// choice that cannot be saved goes back, and leaves out nothing
async function historyKeepChosen() {
  const select = $("pref-history-keep"), count = Number(select.value) || 0, was = Number(state.settings.HistoryKeep) || 0;
  const goes = count > 0 && state.history.length > count ? state.history.length - count : 0;
  if (goes) {
    $("history-keep-text").textContent = t("historyKeepText")(goes);
    if (await ask($("history-keep-dialog")) !== "trim") { select.value = String(was); return; }
  }
  const before = state.settings;
  state.settings = Object.assign({}, before, { HistoryKeep: count });
  try {
    await go.call("SetSettings", state.settings);
  } catch (error) {
    state.settings = before;
    select.value = String(was);
    toast(message(error));
    return;
  }
  if (state.historyFile === "") return;
  const asked = ++historyAsked;
  const works = await go.call("KeepHistory", count).catch(error => { toast(message(error)); return null; });
  if (works) historyAnswered(asked, works);
}

// ---- When done: the PC shuts down or hibernates once a queue ends ----------------------------------------------

// When done shows where a queue runs (Convert, Verify, the Console section's sends, and the section of the queue
// running), but not with the watched folder on, whose queues never really end, nor while a queue of it runs.
// Hibernate is offered only where the PC can (Setup's hibernate); Close open programs only to shut down, and only
// on Windows: macOS has no such choice, and Linux closes the programs anyway
const whenDoneShown = () => !state.settings.WatchOn && !(running() && state.job.watched)
  && (queues.includes(state.section) || state.section === "console" && consoleSet() || running() && state.job.section === state.section);
function paintWhenDone() {
  const select = $("when-done"), canHibernate = !!(state.setup && state.setup.hibernate);
  $("when-done-hibernate").hidden = $("when-done-hibernate").disabled = !canHibernate;
  if (!canHibernate && select.value === "hibernate") select.value = "";
  $("when-done-row").hidden = !whenDoneShown();
  $("shutdown-force-row").hidden = $("when-done-row").hidden || select.value !== "off" || !windowsPC(navigator.platform);
}
// whether the page runs on Windows, as the platform given says (looked at when asked, as the tests change it)
const windowsPC = platform => /^win/i.test(platform || "");
// what the PC does once a queue ends: "" (nothing), "off" or "hibernate"; never anything with the watched folder on
const whenDone = () => (state.settings.WatchOn ? "" : $("when-done").value);

// the count: the window shuts the PC down (or hibernates it) in 60 s, and the banner counts them, over every
// section, with Keep it on. The window counts too, and checks then that nothing runs
let shutdownTimer = 0;
function startCountdown() {
  state.powerAction = whenDone();
  state.powerForce = state.powerAction === "off" && windowsPC(navigator.platform) && !!$("shutdown-force").checked;
  state.powerFailed = "";
  const asked = state.powerAction === "hibernate" ? go.call("HibernateIn", 60) : go.call("ShutDownIn", 60, state.powerForce);
  asked.catch(error => { hideCountdown(); toast(message(error)); });
  state.shutdownAt = Date.now() + 60000;
  $("shutdown-banner").hidden = false;
  // said once, as it starts: the seconds that tick are not read
  const words = t(state.powerAction === "hibernate" ? "hibernateIn" : "shutdownIn");
  $("shutdown-said").textContent = words(60);
  clearTimeout(shutdownTimer);
  const tick = () => {
    const left = Math.max(0, Math.round((state.shutdownAt - Date.now()) / 1000));
    $("shutdown-text").textContent = words(left);
    placeBanner();
    if (left > 0) shutdownTimer = setTimeout(tick, 1000);
  };
  tick();
}
// where the banner is: a modal dialog open (the end card, a question) leaves the rest of the window inert, so during
// the count the banner goes into the dialog on top (into, else the one with the focus, else the last open), and
// over the window again once none is open or the count ends
function placeBanner(into) {
  const banner = $("shutdown-banner"), at = banner.parentNode;
  let host = into;
  if (!host) {
    if (state.shutdownAt && at && at.tagName === "DIALOG" && at.open) return;
    const open = state.shutdownAt ? [...document.querySelectorAll("dialog[open]")] : [];
    host = open.find(dialog => dialog.contains(document.activeElement)) || open[open.length - 1] || document.body;
  }
  if (host === at) return;
  if (host === document.body) document.body.insertBefore(banner, document.body.firstChild);
  else host.append(banner);
}
// a dialog closed: the banner it held goes to the next one open, or back over the window
function onDialogClosed() {
  if (state.shutdownAt) placeBanner();
}
// the banner goes: the count was called off, here or by the window, or it ended in a failure
function hideCountdown() {
  clearTimeout(shutdownTimer);
  state.shutdownAt = 0;
  $("shutdown-banner").hidden = true;
  $("shutdown-said").textContent = "";
  placeBanner();
}
// the PC stays on: Keep it on, Do nothing chosen during the count, the watched folder turned on, or something
// started during it
function keepOn() {
  go.call("CancelShutDown").catch(() => {});
  hideCountdown();
}
// Keep it on, the button: the PC stays on, and When done goes back to Do nothing, so a later short queue never
// shuts it down by surprise
function keepOnChosen() {
  keepOn();
  $("when-done").value = "";
  paintWhenDone();
}
// When done or Close open programs changed: during the count, Do nothing keeps the PC on, and anything else starts
// the count again with the new choice (the window replaces the shutdown it had)
function whenDoneChanged() {
  paintWhenDone();
  if (!state.shutdownAt) return;
  if (whenDone()) startCountdown();
  else keepOn();
}
// the window called the count off (shutdown:cancelled): something ran when its time came, a queue started, or the
// PC hibernated and is back
function onShutdownCancelled() {
  hideCountdown();
}
// the PC did not shut down or hibernate (shutdown:failed, with why, or "" when it is still on a while after it
// was asked): the status and a toast say so. The window watches a shutdown it asked for even after the page kept the
// PC on, so a failure is said only while the count is at its end (a minute after it was asked for)
function onShutdownFailed(reason) {
  if (!state.shutdownAt || Date.now() < state.shutdownAt - 2000) return;
  hideCountdown();
  const text = (state.powerAction === "hibernate" ? t("hibernateFailed") : t("shutdownFailed")(state.powerForce)) + (reason ? " (" + reason + ")" : "");
  state.powerFailed = text;
  toast(text);
  paintSummary();
}

// the settings are kept whole: SetSettings writes every field (the promise ends once they are kept)
function keep(change) {
  state.settings = Object.assign({}, state.settings, change);
  return go.call("SetSettings", state.settings).catch(error => toast(message(error)));
}

function applyTheme() {
  const theme = state.settings.Theme;
  if (theme === "light" || theme === "dark") document.documentElement.dataset.theme = theme;
  else document.documentElement.removeAttribute("data-theme");
}

// the template of the names: kept when it is one, and what it gives shown with a game of the lists
function setTemplate(template) {
  keep({ NameTemplate: template });
  $("template").value = template;
  render();
  previewNames(template);
  planRenames();
}
// the game of the preview: the first read of the section open, else of any list, else an invented one
function previewGame() {
  const lists = [state.lists[state.section] || [], ...Object.values(state.lists)];
  for (const list of lists) for (const row of list) if (row.game) return itemOf(row);
  return null;
}
let previewAsked = 0;
async function previewNames(template) {
  const asked = ++previewAsked;
  const preview = await go.call("NamePreview", template, previewGame()).catch(() => null);
  if (!preview || asked !== previewAsked) return;
  $("preview-exfat").textContent = preview.Exfat;
  $("preview-p5z").textContent = preview.P5z;
  $("preview-ffpkg").textContent = preview.Ffpkg || "";
  $("preview-ffpfs").textContent = preview.Ffpfs || "";
  $("preview-ffpfsc").textContent = preview.Ffpfsc || "";
  $("preview-pkg").textContent = preview.Pkg || "";
  $("preview-original").textContent = preview.Original;
  $("preview-folder").textContent = preview.Folder;
  $("template-bad").hidden = !preview.Error;
  return preview;
}

async function chooseDest() {
  const dest = await go.call("ChooseDest").catch(error => { toast(message(error)); return ""; });
  if (dest) { keep({ LastDest: dest }); render(); watchSoon(); }
  return dest || "";
}

async function chooseRuntime() {
  const path = await go.call("ChooseRuntime").catch(error => {
    const text = message(error);
    toast(text.startsWith("runtime_not_zstd") ? t("runtimeNotZstd") : text);
    return "";
  });
  if (path) { keep({ Runtime: path }); render(); }
  return path || "";
}

// ---- dialogs -------------------------------------------------------------------------------------

// ask opens a dialog and gives the value of the button pressed: "cancel" with Escape
function ask(dialog) {
  return new Promise(resolve => {
    dialog.returnValue = "";
    dialog.addEventListener("close", () => resolve(dialog.returnValue || "cancel"), { once: true });
    showModal(dialog);
    // the count to shut the PC down stays within reach
    if (state.shutdownAt) placeBanner(dialog);
  });
}

// a line of a list of a dialog: a game and what to know of it
function line(name, text) {
  const item = $("line-template").content.firstElementChild.cloneNode(true);
  item.querySelector("b").textContent = name;
  item.querySelector("span").textContent = text;
  return item;
}

// ---- a queue -------------------------------------------------------------------------------------

// what is sent to the window of a game: no icon, which it does not need; for a game of Convert, what it becomes
// (To) and, when it packs, the DLC that go inside it (their paths, in the order of the list) and what they take
// (itemWith: with those DLC rows, found by the caller)
function itemOf(row) {
  return itemWith(row, dlcRowsOf(row));
}
function itemWith(row, dlc) {
  // a DLC goes inside a game that packs only (a .p5z converted, or a game unpacked, takes none); a game To .ffpfsc or .pkg is
  // given the DLC of its title only for the window to leave them out and say so (Ruling 11)
  if (!packTo(row)) dlc = toFfpfsc(row) || toPkg(row) ? titleDlcRows(row) : [];
  // a license adds no files: only the ones with files of their own take room
  return Object.assign({}, row.game, { Icon: "", To: row.section === "convert" ? row.to || "" : "", AddDLC: dlc.map(other => other.path),
    AddDLCSize: dlcSize(dlc),
    // a .p5z of Details that grows: the DLC to add, or the new dump, and whether to go on with most of it changed
    Grow: row.section === "details" && row.grow ? row.grow.slice() : [], Force: row.section === "details" && !!row.force,
    // the watched folder brought it: its original is always kept (jobs/watched.go)
    Watched: row.section === "convert" && !!row.watched,
    // a game of Convert that updates its game's older .p5z in its place, as the user said (askUpdates)
    UpdateOf: row.section === "convert" ? row.updateOf || "" : "" });
}
// the items of the games a queue starts with or takes, each game told which DLC went inside it, what
// they took and how many of them had files of their own
function itemsOf(rows) {
  const dlc = rows.map(row => dlcRowsOf(row));
  const items = rows.map((row, n) => itemWith(row, dlc[n]));
  rows.forEach((row, n) => Object.assign(row, { dlcSent: dlc[n].map(other => other.path), dlcSentSize: dlcSize(dlc[n]),
    dlcSentData: dlc[n].filter(other => other.game.DLCData).length }));
  return items;
}

// what a section does: Convert, each game by its own To (per_row, as sectionOptions reads it); Verify, verify
function modeOf(section) {
  return section === "convert" ? "per_row" : "verify";
}

// the games of the section that can go: read, not done yet, and of what the section works on (in Convert, a game
// with something to become: a DLC goes inside its game, never alone);
// repair data goes to every .p5z and .exfat MaxPack made of Verify, and a repair to the damaged ones that have theirs
function readyRows(section, kind) {
  if (kind === "protect") return state.lists.verify.filter(row => protectable(row.game));
  if (kind === "repair") return state.lists.verify.filter(canRepair);
  return state.lists[section].filter(row => {
    if (!row.game || row.state === "ok") return false;
    if (section === "convert" && (row.error || isDlc(row.game) || !row.to)) return false;
    if (section === "verify" && !verifiable(row.game)) return false;
    return true;
  });
}

// the words of the FAT32 dialog, as [text, anyway], by what the games too big make (their modes, or one mode): a
// conversion's own when all are converted (an image's anyway when one becomes an .ffpkg or an .ffpfs); a .pkg's own
// when every one is a .pkg; an image's when one is an .ffpkg, an .ffpfs, an .ffpfsc or a .pkg among others (made or
// converted); an .exfat's when one is an .exfat (packed, or converted); else the .p5z's
function fat32Texts(modes) {
  const list = [].concat(modes), image = list.some(mode => ["ffpkg", "convert_ffpkg", "ffpfs", "convert_ffpfs", "ffpfsc", "pkg"].includes(mode));
  if (list.length && list.every(converts)) return ["fat32TextConvert", image ? "fat32AnywayImage" : "fat32AnywayExfat"];
  // every game too big a .pkg: its own words (a .pkg with other images says the image's)
  if (list.length && list.every(mode => mode === "pkg")) return ["fat32TextPkg", "fat32AnywayPkg"];
  if (image) return ["fat32TextImage", "fat32AnywayImage"];
  return list.some(mode => mode === "exfat" || mode === "convert") ? ["fat32TextExfat", "fat32AnywayExfat"] : ["fat32Text", "fat32Anyway"];
}

// plan asks the window what the queue would do, and the user what needs a choice: FAT32, the
// runtime of ampr-emu-ng, games that cannot go to the destination. It gives the plans, or null
// when the user stops it.
async function plan(section, rows, opts, auto) {
  for (;;) {
    const plans = await go.call("Plan", section, rows.map(itemOf), opts);
    const names = n => plans[n].Item.Name;
    // FAT32: a .p5z or an image of more than 4 GiB does not fit; the folder does
    const big = plans.map((p, n) => n).filter(n => ["fat32_too_big", "fat32_too_big_exfat", "fat32_too_big_ffpkg", "fat32_too_big_pfs", "fat32_too_big_pkg"].includes(plans[n].Block));
    // the watched folder asks nothing: what cannot go is left out, with why
    if (big.length && !auto) {
      // each by what its plan makes (a queue of Convert goes per row)
      const modeAt = n => plans[n].Mode || opts.Mode;
      const [text, anyway] = fat32Texts(big.map(modeAt));
      // a conversion has words of its own, with the size of the images: they would not fit, and the .p5z can stay or
      // go to another drive
      const images = big.reduce((sum, n) => sum + (converts(modeAt(n)) ? Number(plans[n].Need) || 0 : 0), 0);
      $("fat32-text").textContent = text === "fat32TextConvert" ? t(text)(size(images)) : t(text);
      $("fat32-anyway").textContent = t(anyway);
      // a conversion is told by the image it makes (the .p5z and the room of the image)
      $("fat32-list").replaceChildren(...big.map(n => line(names(n), size(converts(modeAt(n)) ? plans[n].Need : plans[n].Item.OriginalSize))));
      // only Convert can make a folder instead, of the games too big that pack (a .p5z converted is never turned into
      // an unpack: its words say where the .p5z can go, and it is asked about again; a .p5z made an .ffpfsc too big
      // for FAT32 may be offered "Use a folder")
      const packing = big.filter(n => compresses(modeAt(n)));
      const folder = section === "convert" && packing.length > 0;
      $("fat32-folder").hidden = !folder;
      const answer = await ask($("fat32-dialog"));
      if (answer === "folder" && !folder) return null;
      // the games too big that pack become folders, this time (nothing is kept in Settings)
      if (answer === "folder") { for (const n of packing) setTo(rows[n], "folder", true); render(); continue; }
      if (answer === "anyway") { opts.ContinueFat32 = true; continue; }
      return null;
    }
    // ampr-emu-ng, once, only for a folder or an .exfat (a .p5z is given it by MaxPack for the console
    // when it plays) and only without the built-in one: chosen and kept in the settings, or not given,
    // and then said clearly
    const lacking = plans.map((p, n) => n).filter(n => (plans[n].Warnings || []).includes("needs_runtime") && needsRuntime(plans[n].Mode || opts.Mode));
    if (section === "convert" && (opts.Mode === "per_row" || needsRuntime(opts.Mode)) && lacking.length && !opts.Runtime && !builtInRuntime() && !state.askedRuntime && !auto) {
      $("runtime-list").replaceChildren(...lacking.map(n => line(names(n), plans[n].Item.TitleID || "")));
      const answer = await ask($("runtime-dialog"));
      if (answer === "choose") {
        const path = await chooseRuntime();
        if (path) opts.Runtime = path;
        continue;
      }
      if (answer !== "without") return null;
      state.askedRuntime = true;
    }
    // what cannot go to this destination (or be repaired, or get repair data)
    const blocked = plans.map((p, n) => n).filter(n => plans[n].Block);
    if (blocked.length && !auto) {
      $("block-list").replaceChildren(...blocked.map(n => line(names(n), detailText(plans[n].Block))));
      $("block-skip").hidden = blocked.length === plans.length;
      $("block-dest").hidden = !writes.includes(section);
      const answer = await ask($("block-dialog"));
      if (answer === "dest") {
        const dest = await chooseDest();
        if (!dest) return null;
        opts.Dest = dest;
        continue;
      }
      if (answer !== "skip") return null;
    }
    return plans;
  }
}

// the section a queue of a kind runs in: a send is the Console section's; a .p5z that grows is one of Details;
// another kind (repair, protect) is Verify's; else the watched folder's is Convert (auto), and the section open's
function queueSection(kind, auto) {
  if (kind === "send") return "console";
  if (grows.includes(kind) || kind === "compact") return "details";
  if (kind) return "verify";
  return auto ? "convert" : state.section;
}

// startQueue starts the queue of the section open; kind "protect" adds repair data to the .p5z of
// Verify, and "repair" repairs the damaged ones with theirs (the ones given, or all that can be); a .p5z
// that grows is one of Details, and one sent ("send") a row of the Console section. A queue of Convert goes per
// row: each game by its own To
async function startQueue(kind, only, extra, auto) {
  const section = queueSection(kind, auto);
  if (state.busy || !(queues.includes(section) || section === "details" && !!kind || kind === "send")) return;
  // the user starts other work: the PC stays on, before anything is asked
  if (!auto && state.shutdownAt) keepOn();
  // a DLC still being read would be left out of its game
  if (section === "convert" && readingRows(section).length) {
    if (auto) watchSoon(); else toast(t("readingWait")(readingRows(section).length));
    return;
  }
  const rows = only || readyRows(section, kind);
  if (!rows.length) { toast(kind === "repair" ? t("repairNothing") : kind === "protect" ? t("protectNothing") : t("nothingToDo")); return; }
  const mode = kind || modeOf(section);
  // a .p5z that grows gets its repair data made again when it had some of its own: the bar counts that step
  const own = (grows.includes(mode) || mode === "compact") && rows[0].repair && rows[0].repair.state === "match" ? Number(rows[0].repair.percent) || 0 : 0;
  // Convert: the share of the games compressed to a .p5z or an image (the window gives the others none)
  const repair = mode === "per_row" || mode === "p5z" || mode === "exfat" ? repairOf() : mode === "protect" ? Number(state.settings.RepairPercent) || 5 : own;
  const opts = { Mode: mode, Dest: "", Level: Number(state.settings.Level) || 19, Runtime: state.settings.Runtime || "", ContinueFat32: false, Replace: [], Redo: [],
    // the watched folder never takes an original away (jobs/watched.go)
    DeleteOriginals: section === "convert" && !auto && state.deleteOriginals, DeleteNoBin: false, Repair: repair, Drive: "" };
  Object.assign(opts, extra || {});
  if (writes.includes(section)) {
    // the watched folder asks nothing: without a destination it waits for one
    opts.Dest = state.settings.LastDest || (auto ? "" : await chooseDest());
    if (!opts.Dest) { if (auto && watchSayOnce("nodest")) toast(t("watchNoDest")); return; }
  }
  // nothing else starts while the questions are asked; once the window takes the queue, the page
  // stays busy until job:done (which may even come before Start answers). The estimate of a row gives way, and
  // a count to shut the PC down stops
  state.busy = true;
  if (state.shutdownAt) keepOn();
  stopEstimate();
  stopEstimates();
  render();
  let job = null, started = false, again = "";
  try {
    // a newer dump of a game whose older .p5z is where it goes: updated, compressed whole or skipped, as the user says
    // (the watched folder asks nothing: it says so on the row)
    if (section === "convert" && !auto && await askUpdates(rows, opts.Dest) === "cancel") return;
    const plans = await plan(section, rows, opts, auto);
    if (!plans) return;
    // each game of Convert keeps the mode its plan runs with, and the repair data its pair gets
    if (section === "convert") plans.forEach((p, n) => Object.assign(rows[n], { mode: p.Mode || "", repair: takesRepair(p.Mode) ? opts.Repair : 0 }));
    // what is in the way: replaced (said what goes and how much it takes) or skipped
    const going = [], skipped = [];
    const inTheWay = plans.filter(p => !p.Block && (p.Replace || []).length).length;
    let asked = 0, all = "";
    for (const [n, p] of plans.entries()) {
      const row = rows[n];
      if (p.Block) { skipped.push([row, p.Block]); continue; }
      if (row.updateSkip) { skipped.push([row, "skipped_by_user"]); continue; }
      // the watched folder never replaces what is in the destination, but the .p5z it made itself of a game that
      // grew since (WatchRedo): that one is asked to be made again in its place, apart (the window decides again)
      if ((p.Replace || []).length && auto && p.WatchRedo) { opts.Redo.push(p.Out); going.push(n); continue; }
      if ((p.Replace || []).length) {
        let answer = auto ? "watch" : all;
        if (!answer) {
          asked++;
          $("replace-text").textContent = t("replaceText")(p.Item.Name);
          $("replace-path").textContent = p.Out;
          $("replace-size").textContent = t("replaceSize")(size(p.ReplaceSize));
          $("replace-all").checked = false;
          $("replace-all-row").hidden = inTheWay - asked < 1;
          $("replace-all-text").textContent = t("replaceAll")(inTheWay - asked);
          answer = await ask($("replace-dialog"));
          if ($("replace-all").checked) all = answer;
        }
        if (answer === "cancel") return;
        if (answer === "skip") { skipped.push([row, "skipped_by_user"]); continue; }
        if (answer === "watch") { skipped.push([row, p.WatchSkip || "watch_exists"]); continue; }
        opts.Replace.push(p.Out);
      }
      going.push(n);
    }
    if (!going.length) {
      for (const [row, detail] of auto ? skipped : []) { Object.assign(row, { state: "skipped", detail }); watchEnded(row); }
      if (!auto) toast(t("nothingToDo"));
      return;
    }
    // the originals that go once checked: said with what each takes and where it goes; only a game compressed loses its
    // original (a .p5z converted, unpacked or made an .ffpfsc or a .pkg and an image unpacked keep theirs:
    // losesOriginal); what the watched folder brought keeps its original whatever this queue does (jobs/watched.go),
    // and is not listed
    const goes = going.filter(n => !rows[n].watched && losesOriginal(rows[n].game, plans[n].Mode || opts.Mode));
    if (opts.DeleteOriginals && !auto && goes.length) {
      const answer = await askOriginals(goes.map(n => plans[n]), opts);
      if (answer === "cancel") return;
      if (answer === "keep") opts.DeleteOriginals = false;
    }
    // the space of the whole queue, by drive, before anything starts
    const short = await go.call("Space", section, going.map(n => rows[n]).map(itemOf), opts).catch(() => []);
    if (short && short.length && auto) { if (watchSayOnce("nospace")) toast(t("watchNoSpace")); return; }
    if (short && short.length) {
      $("space-list").replaceChildren(...short.map(drive => line(ltr(drive.Root), t("spaceLine")(size(drive.Need), size(drive.Free)))));
      // a repair writes a whole copy next to the .p5z: without room for it, it does not start
      $("space-text").textContent = mode === "repair" ? t("spaceRepairText") : t("spaceText");
      $("space-dest").hidden = !writes.includes(section);
      $("space-go").hidden = mode === "repair";
      const answer = await ask($("space-dialog"));
      if (answer === "dest") { again = await chooseDest(); return; }
      if (answer !== "go") return;
    }
    // what to know before it starts: two games to one place, no ID (the space was told above)
    const told = w => w === "duplicate_target" || w === "no_title_id";
    const warned = going.filter(n => (plans[n].Warnings || []).some(told));
    if (warned.length && !auto) {
      $("warn-list").replaceChildren(...warned.map(n => line(plans[n].Item.Name, plans[n].Warnings.filter(told).map(w => t("warn_" + w)).join(" · "))));
      if (await ask($("warn-dialog")) !== "go") return;
    }
    // the games left out are said in the list; the others wait for their turn
    for (const [row, detail] of skipped) { Object.assign(row, { state: "skipped", detail, out: "", outSize: 0, warnings: [], names: [] }); watchEnded(row); }
    job = { section, mode: opts.Mode, dropBackups: !!opts.DropBackups, repair: opts.Repair, dest: opts.Dest, runtime: opts.Runtime || builtInRuntime(), rows: going.map(n => rows[n]), shown: 0, rate: 0,
      opts: Object.assign({}, opts, { Replace: [], Redo: [] }), deletes: opts.DeleteOriginals, early: {}, watched: !!auto, started: Date.now() };
    for (const n of going) {
      Object.assign(rows[n], { state: "waiting", detail: "", step: "", phase: "", offset: 0, done: 0, total: 0, out: "", outSize: 0, repairSize: 0, names: [],
        warnings: plans[n].Warnings || [] });
    }
    job.running = true;
    state.job = job;
    if (auto) state.watchSaid = "";
    state.cancelling = false;
    await go.call("Start", section, itemsOf(job.rows), opts);
    started = true;
  } catch (error) {
    toast(message(error));
  } finally {
    if (!started) {
      // what was answered of updating a .p5z is of this queue only, which did not start
      for (const row of rows) Object.assign(row, { updateOf: "", updateSkip: false });
      state.busy = false;
      if (job) for (const row of job.rows) if (row.state === "waiting") row.state = "";
    }
    render();
  }
  // another destination was chosen for the space: the queue is planned again with it
  if (again && !started) startQueue(kind, only, extra, auto);
}

// askOriginals says which originals go once checked, and asks: "delete", "keep" or "cancel". It
// asks when one of them is a folder, or cannot go to the recycle bin (the user says whether those
// are deleted for good: opts.DeleteNoBin); an image that goes to the bin is not asked about.
async function askOriginals(plans, opts) {
  const forGood = !!state.settings.DeletePermanently;
  const noBin = plans.filter(p => p.NoBin);
  if (!plans.some(p => p.Item.Kind === "folder") && !noBin.length) return "delete";
  $("delete-text").textContent = t(forGood ? "deleteTextGood" : "deleteTextBin");
  $("delete-list").replaceChildren(...plans.map(p => line(p.Item.Name, size(p.SourceSize || p.Item.OriginalSize) + " · " + (p.NoBin ? t("noBin_" + p.NoBin) : t(forGood ? "goesForGood" : "goesToBin")))));
  $("delete-nobin-row").hidden = !noBin.length;
  $("delete-nobin").checked = false;
  $("delete-nobin-text").textContent = t("deleteNoBin")(noBin.length);
  const answer = await ask($("delete-dialog"));
  if (answer === "delete" && opts) opts.DeleteNoBin = $("delete-nobin").checked;
  return answer;
}

// The games added to the section whose queue runs join it, a few at a time: with its options, as
// queued, and counted in its totals, its time left and its summary. When the queue takes the
// originals away, the user is asked about theirs; the space of the queue is told again.
const toJoin = [];
let joinTimer = 0;
function join(row) {
  if (!toJoin.includes(row)) toJoin.push(row);
  clearTimeout(joinTimer);
  joinTimer = setTimeout(joinQueue, 250);
}
// keepQueueOrder puts the rows of a queue in the list in the order they run, in the places they already hold there (the
// other rows stay where they are): a game that joined in a later go comes after the ones queued before it, so the
// table shows the order of the work. A row taken out and queued again runs at its last place in the queue
function keepQueueOrder(job) {
  const list = state.lists[job.section], at = new Map();
  job.rows.forEach((row, n) => { if (row) at.set(row, n); });
  const queued = list.filter(row => at.has(row));
  const slots = queued.map(row => list.indexOf(row));
  queued.sort((a, b) => at.get(a) - at.get(b));
  slots.forEach((slot, n) => { list[slot] = queued[n]; });
}
async function joinQueue() {
  const job = state.job;
  if (!running() || job.joining) return;
  let rows = toJoin.splice(0).filter(row => row.game && state.lists[job.section].includes(row) && !job.rows.includes(row)
    && row.state !== "ok" && !(job.section === "convert" && (isDlc(row.game) || !row.to)) && !(job.section === "verify" && !row.game.Packed));
  if (!rows.length) return;
  // they join in the order the list shows them, not the order their reads ended
  const listed = new Map(state.lists[job.section].map((row, n) => [row, n]));
  rows.sort((a, b) => listed.get(a) - listed.get(b));
  job.joining = true;
  try {
    // what the watched folder brings and is in the destination already, as when it starts a queue: the .p5z it
    // made itself of a game that changed since is made again in its place; anything else there stays, and the
    // game is left out, with why
    const redo = [];
    const watched = job.section === "convert" ? rows.filter(row => row.watched) : [];
    if (watched.length) {
      const plans = await go.call("Plan", job.section, watched.map(itemOf), job.opts);
      if (!running()) return;
      const out = [];
      plans.forEach((p, n) => {
        if (p.Block || !(p.Replace || []).length) return;
        if (p.WatchRedo) redo.push(p.Out);
        else out.push([watched[n], p.WatchSkip || "watch_exists"]);
      });
      for (const [row, detail] of out) {
        Object.assign(row, { state: "skipped", detail, out: "", outSize: 0, warnings: [] });
        watchEnded(row);
      }
      paintRows(out.map(([row]) => row));
      rows = rows.filter(row => !out.some(([left]) => left === row));
      if (!rows.length) return;
    }
    let keepOriginals = false;
    // what the watched folder brings is not asked about: its original is always kept, whatever this queue
    // does with the others (jobs/watched.go)
    if (job.deletes && !rows.every(row => row.watched)) {
      const planned = await go.call("Plan", job.section, rows.map(itemOf), Object.assign({}, job.opts, { DeleteOriginals: true }));
      // only a game compressed loses its original (losesOriginal): the others are not asked about
      const plans = planned.filter(p => losesOriginal(p.Item, p.Mode || job.mode));
      const opts = { DeleteNoBin: false };
      const answer = plans.length ? await askOriginals(plans, opts) : "delete";
      if (answer === "cancel" || !running()) return;
      keepOriginals = answer === "keep" || plans.some(p => p.NoBin && !opts.DeleteNoBin);
    }
    const first = await go.call("Append", job.section, itemsOf(rows), [], redo, keepOriginals);
    rows.forEach((row, n) => {
      job.rows[first + n] = row;
      Object.assign(row, { state: "queued", detail: "", step: "", phase: "", offset: 0, done: 0, total: 0, out: "", outSize: 0, warnings: [], unqueued: false });
      // a game of Convert runs by its own pair, with the repair data of its pair
      if (job.section === "convert") {
        const mode = modeOfPair(row.game, row.to);
        Object.assign(row, { mode, repair: takesRepair(mode) ? job.repair : 0 });
      }
      // what the window told of it before the page knew its place
      for (const event of job.early[first + n] || []) onItem(event);
    });
    keepQueueOrder(job);
    toast(t("queuedAdded")(rows.length));
    const short = await go.call("Space", job.section, [], job.opts).catch(() => []);
    if (short && short.length) toast(t("spaceQueued")(ltr(short[0].Root), size(short[0].Need), size(short[0].Free)));
  } catch (error) {
    // the queue ended meanwhile: they stay in the list, to start with the button
  } finally {
    job.joining = false;
    render();
    if (toJoin.length) joinQueue();
  }
}

// ---- Send to the console ----------------------------------------------------------------------------

// the console of Settings: an IP address (four numbers of 0 to 255, and maybe ":port") and the pairing
// code it shows (6 digits); the window checks them again (settings.go)
const validConsoleIp = ip => {
  const found = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})(?::(\d{1,5}))?$/.exec(String(ip));
  // no leading zeros (the engine refuses them)
  return !!found && found.slice(1, 6).every(n => n === undefined || !/^0\d/.test(n)) && found.slice(1, 5).every(n => Number(n) <= 255)
    && (found[5] === undefined || (Number(found[5]) >= 1 && Number(found[5]) <= 65535));
};
const validConsoleCode = code => /^\d{6}$/.test(String(code));
// what a .p5z or an image of the Console section takes to send
const sendSize = row => Number(row.game && (row.game.ImageSize || row.game.P5zSize || row.game.OriginalSize)) || 0;
// the room the console keeps on a drive beyond the .p5z (the contract's margin)
const sendMargin = 256 * 1024 * 1024;
// a drive of the console by the id a send takes ("internal", "usb0", "ext0"...: 0-based, said from 1)
function driveName(id) {
  const usb = /^usb(\d+)$/.exec(id || ""), ext = /^ext(\d+)$/.exec(id || "");
  return id === "internal" ? t("driveInternal") : usb ? t("driveUsb")(Number(usb[1]) + 1) : ext ? t("driveExtended")(Number(ext[1]) + 1) : String(id || "");
}
// a drive of the console by its mount, as a game of it says where it is: the internal storage is /data, a USB
// drive /mnt/usbN and extended storage /mnt/extN (0-based, said from 1, as the console's labels say them)
function mountName(mount) {
  const where = String(mount || ""), drive = /^\/mnt\/(usb|ext)(\d+)\/?$/.exec(where);
  if (/^\/data\/?$/.test(where)) return t("driveInternal");
  if (drive) return drive[1] === "usb" ? t("driveUsb")(Number(drive[2]) + 1) : t("driveExtended")(Number(drive[2]) + 1);
  return where;
}
// a drive of the console to send to: its name, and its free space of its size
function driveText(drive) {
  return t("driveLine")(driveName(drive.id), size(Number(drive.free) || 0), size(Number(drive.total) || 0));
}
// a drive of ConsoleDrives with the free space and size the header has for the same disk (the latest ConsoleState),
// so both say the same; as it is when the console has not listed that disk. The id stays the one the engine takes.
function driveWithState(drive, disks) {
  const usb = /^usb(\d+)$/.exec(drive.id || ""), ext = /^ext(\d+)$/.exec(drive.id || "");
  const label = drive.id === "internal" ? "Internal" : usb ? "USB " + (Number(usb[1]) + 1) : ext ? "Extended " + (Number(ext[1]) + 1) : "";
  const disk = label && (disks || []).find(one => one.label === label);
  return disk ? Object.assign({}, drive, { free: disk.free, total: disk.total }) : drive;
}
// the drives to choose from, with the figures of the header
const stateDrives = () => ((state.drives && state.drives.drives) || []).map(drive => driveWithState(drive, state.console && state.console.disks));
// whether the .p5z of rows fit on a drive, with the console's margin
const driveFits = (drive, rows) => (Number(drive.free) || 0) >= rows.reduce((sum, row) => sum + sendSize(row), 0) + sendMargin;
// why the console could not be asked or refused, in the page's words
function sendErrorText(code, words) {
  const key = code === "no_console" ? "detail_no_console" : "detail_send_" + code;
  return typeof texts.en[key] === "string" ? t(key) : t("detail_other") + ": " + (words || code || "");
}
// the .p5z and images a queue of Convert made well (compressed, or converted), which its end card can send
function madeSendable(job) {
  if (!job || job.section !== "convert") return [];
  const made = ["p5z", "exfat", "ffpkg", "ffpfs", "ffpfsc", "convert", "convert_ffpkg", "convert_ffpfs"];
  return inQueue(job).filter(row => row.state === "ok" && made.includes(row.mode || job.mode) && sendable(row.out)).map(row => row.out);
}

// a send that did not end with the game on the console, where what arrived stays (stopped here or on the
// console, cut off, stalled or slept through, a write error, arrived damaged or refused by the console's check, a
// drive that filled up with part of it there, or a file that changed here while it was sent): it can be deleted there
const leftOnConsole = row => row.section === "console" && !!row.game && (row.game.Kind === "p5z" || gameImage(row.game))
  && /^send_(kept|may_keep|console_stopped|stalled|slept|write_error|unreachable|verify_failed|refused|no_space_kept|source_changed)(:|$)/.test(row.detail || "");
// Delete what arrived on the console of a send that did not end (name: the .p5z as it is said; path: what the
// window is given, of which the console uses only the file name; drive: the drive it is on there). Asked first, as it
// cannot be undone (the next send starts from nothing); nothing else starts meanwhile. hooks.start() runs once it
// goes, and hooks.end(view) with the console's answer once it is done.
async function discardArrived(name, path, drive, hooks) {
  if (state.busy) { toast(t("sendBusy")); return; }
  $("discard-text").textContent = t("discardText")(name);
  if (await ask($("discard-dialog")) !== "delete") return;
  state.busy = true;
  if (hooks.start) hooks.start();
  render();
  let view = null;
  try {
    view = await go.call("DiscardOnConsole", path, drive).catch(error => ({ error: "io", message: message(error) })) || { error: "" };
    // the console could not delete it: its own words go with the text
    if (view.error === "delete_failed" && view.detail) toast(t("detail_send_delete_failed") + ": " + view.detail);
    else if (view.error) toast(sendErrorText(view.error, view.message));
    // nothing of it was there (the console had deleted it, or it never came): said so, not "deleted"
    else toast(t(view.deleted === false ? "discardNothing" : "discardDone")(name));
  } finally {
    state.busy = false;
    if (hooks.end) hooks.end(view || { error: "io" });
    render();
  }
}
// Delete what arrived of the .p5z of a row: while the console lets go of it, the row says so (onDiscardWaiting);
// refused, it is as it was, to try again
function discardOnConsole(row) {
  if (!leftOnConsole(row)) return Promise.resolve();
  const was = row.detail;
  return discardArrived(row.game.Name || baseName(row.path), row.path, row.sentDrive || load("sendDrive", ""), {
    end: view => { row.detail = view.error ? was : view.deleted === false ? "send_nothing_left" : "send_discarded"; },
  });
}

// the console is letting go of a receive of a .p5z to delete (discard:waiting): its row of the Console section says
// so, with the seconds until it is asked again, for the whole wait (Delete what arrived then says what came of it);
// for a send left on the console, its line in the header
function onDiscardWaiting(event) {
  const path = (event && event.path) || "", seconds = Math.max(1, Math.round(Number(event && event.seconds) || 1));
  const row = state.lists.console.find(r => pathKey(r.path) === pathKey(path));
  if (row) {
    row.detail = "send_letting_go: " + seconds;
    paintRow(row);
    return;
  }
  if (state.leftDiscard && state.leftDiscard.name === path) {
    state.leftDiscard.seconds = seconds;
    if (state.section === "console") paintConsoleHead();
  }
}

// the end card of Convert: the .p5z and images it made open in the Console section, marked to send
function sendMade(job) {
  const paths = madeSendable(job);
  return paths.length ? openConsoleWith(paths) : Promise.resolve();
}

// ---- the Console section ------------------------------------------------------------------------------

// What a .p5z of the PC is on the console, by title ID and version (the console gives no SHA-256): "on_console",
// "other_version" or "absent"; "needs_repair" whatever the console has, when something added to it stopped halfway
// (Details repairs it). Its DLC do not count.
function consoleMark(item, games) {
  if (item && item.interrupted) return "needs_repair";
  const same = item && item.titleId ? (games || []).filter(game => game.titleId === item.titleId) : [];
  if (!same.length) return "absent";
  return same.some(game => game.version === item.version) ? "on_console" : "other_version";
}
// what can be marked to send: a .p5z that was read, and that the console does not have in that version (it would
// refuse it); another version can, with its warning
const canSend = (item, games) => !!item && !item.error && ["other_version", "absent"].includes(consoleMark(item, games));
// whether a console game is in the PC's column too: the same title ID and version
const alsoOnPc = (game, items) => !!game.titleId && (items || []).some(item => !item.error && item.titleId === game.titleId && item.version === game.version);
// the header's words for what the window says of the console (ConsoleState), and before it answered
function consoleStateKey(view) {
  if (!view) return "consoleLooking";
  return { connected: "consoleConnected", receive_off: "consoleReceiveOff", unreachable: "consoleUnreachable", no_console: "consoleNone" }[view.state] || "consoleUnreachable";
}
// whether the console said what it has (it does with Receive games from the PC off too)
const consoleKnown = view => !!view && (view.state === "connected" || view.state === "receive_off");
// the console's games as the page knows them now: none while it does not answer
const consoleGames = () => (consoleKnown(state.console) ? state.console.games || [] : []);
// the cover of a console game: its icon on the console, else the one of a row of the PC's .p5z of that title ID (rows:
// the Console section's, with the cover LibraryIcon gave), else none
function consoleCover(game, icons, rows) {
  if (icons && icons[game.titleId]) return icons[game.titleId];
  const pc = (rows || []).find(row => row.item && row.item.titleId === game.titleId && row.icon);
  return pc ? pc.icon : "";
}
// what a game of the console is: a .p5z, an image (the console says ffpkg, ffpfs and ffpfsc where the library says
// ufs2, pfs and pfsc: imageKinds), a package or a folder
const consoleKinds = { p5z: ".p5z", ffpkg: ".ffpkg", ffpfs: ".ffpfs", ffpfsc: ".ffpfsc", pkg: ".pkg" };
const consoleKindText = kind => (kind === "folder" ? t("consoleKindFolder") : consoleKinds[kind] || imageKinds[kind] || String(kind || ""));
// a drive of the console by the label it gives it ("Internal", "USB 1", "Extended 1": from 1), with its free space
// of its size
function diskText(disk) {
  const label = String(disk.label || ""), usb = /^usb\s*(\d+)$/i.exec(label), ext = /^extended\s*(\d+)$/i.exec(label);
  const name = /^internal$/i.test(label) ? t("driveInternal") : usb ? t("driveUsb")(Number(usb[1])) : ext ? t("driveExtended")(Number(ext[1]))
    : label || String(disk.kind || "");
  return t("driveLine")(name, size(Number(disk.free) || 0), size(Number(disk.total) || 0));
}
// the drive of a send left on the console, which says where it is there but not the drive's id: the internal
// storage is /data, a USB drive /mnt/usbN and extended storage /mnt/extN; else the drive chosen last
function leftDrive(path) {
  const where = String(path || "");
  if (/^\/data(\/|$)/.test(where)) return "internal";
  const drive = /^\/mnt\/((?:usb|ext)\d+)(\/|$)/.exec(where);
  return drive ? drive[1] : load("sendDrive", "");
}
// the name of the .p5z a send left there, without the .maxpack-recv the console keeps it under
const leftName = entry => String((entry && (entry.name || (entry.path ? baseName(entry.path) : ""))) || "").replace(/\.maxpack-recv$/i, "");
// a date the console gives (seconds since 1970) as the language writes it
function dateText(at) {
  const seconds = Number(at) || 0, when = new Date(seconds > 1e12 ? seconds : seconds * 1000);
  try {
    return isolate(when.toLocaleDateString(languageInfo(state.lang)[2] || state.lang, { year: "numeric", month: "short", day: "numeric" }));
  } catch {
    return isolate(when.toISOString().slice(0, 10));
  }
}
// the mark of a game's last verify: with its date only when the console's clock was set (a clock that never was
// reads 2012, and a date before 2020 is not one worth showing)
const clockSetFrom = Date.UTC(2020, 0, 1) / 1000;
function verifiedText(verified) {
  const at = Number(verified.at) || 0, seconds = at > 1e12 ? at / 1000 : at, dated = seconds >= clockSetFrom;
  if (verified.ok) return dated ? t("consoleVerified")(dateText(at)) : t("consoleVerifiedNoDate");
  return dated ? t("consoleVerifyFailed")(dateText(at)) : t("consoleVerifyFailedNoDate");
}
// whether the console of Settings is there to send to: its address and its code
const consoleSet = () => validConsoleIp(state.settings.ConsoleIP || "") && validConsoleCode(state.settings.ConsoleCode || "");

// a .p5z or an image of the library as the game of its row: what the queue and the window need of it,
// with the cover of its row; an image's file is its image (ImageSize), as for the images Convert takes
function libraryGame(item, icon) {
  const kind = item.kind || "p5z", bytes = Number(item.size) || 0;
  return { Path: item.path, Name: item.name || baseName(item.path), TitleID: item.titleId || "", Version: item.version || "",
    Kind: kind, OriginalSize: bytes, P5zSize: kind === "p5z" ? bytes : 0, ImageSize: imageKinds[kind] ? bytes : 0, Icon: icon || "" };
}
// a row of the Console section that is sending, or waits to
const queuedRow = row => !!row.sendWait || (running() && state.job.rows.includes(row) && !ended.includes(row.state));
// the rows marked to send that can go now
const pickedRows = () => state.lists.console.filter(row => row.picked && !!row.game && canSend(row.item, consoleGames()) && !queuedRow(row));
// what is marked, at the foot of the section
function pickedText() {
  const rows = pickedRows();
  return rows.length ? t("consolePicked")(rows.length, rows.reduce((sum, row) => sum + sendSize(row), 0)) : t("consolePickNone");
}

// the rows of the Console section are the library's, in its order (the folder's .p5z, then the others): each one
// keeps its row, with what it went through, from one read to the next; one sending or waiting to stays, also when
// its file left the folder meanwhile
function syncConsoleRows(items) {
  const old = new Map(state.lists.console.map(row => [pathKey(row.path), row]));
  const rows = [];
  for (const item of items) {
    const key = pathKey(item.path);
    let row = old.get(key);
    if (!row) {
      row = newRow(item.path, "console");
      row.tr.classList.add("enter");
    }
    old.delete(key);
    Object.assign(row, { item, error: item.error || "", game: item.error ? null : libraryGame(item, row.icon) });
    rows.push(row);
  }
  for (const row of old.values()) if (queuedRow(row)) rows.push(row);
  state.lists.console = rows;
}
// the .p5z given from elsewhere, each once, for the window's life
function addOthers(paths) {
  const have = new Set(state.others.map(pathKey));
  for (const path of paths || []) {
    if (typeof path !== "string" || !path || have.has(pathKey(path))) continue;
    have.add(pathKey(path));
    state.others.push(path);
  }
}
// Send to the console of Details and of the end card of Convert: the Console section opens with them, marked
// (also the ones outside the library, under Other files)
function openConsoleWith(paths) {
  const given = (paths || []).filter(path => typeof path === "string" && path);
  addOthers(given);
  for (const path of given) state.consolePick.add(pathKey(path));
  return state.section === "console" ? loadLibrary() : setSection("console");
}
// the box of a row of the Console section: marks it to send, or not; unticking one that waits to be sent takes it
// back, and it is not sent
function pickRow(row, on) {
  if (row.sendWait) {
    if (on) return;
    withdrawSend(row);
    render();
    return;
  }
  row.picked = !!on;
  paintStart();
  paintSummary();
  paintDriveSelect();
}
// a send that waits, taken back: its row is as it was before it was marked
const withdrawSend = row => Object.assign(row, { sendWait: null, state: "", detail: "", picked: false });
// the rows asked to be marked, once they are there, if they can be sent
function applyPicks() {
  let first = null;
  for (const row of state.lists.console) {
    const key = pathKey(row.path);
    if (!state.consolePick.has(key)) continue;
    state.consolePick.delete(key);
    if (!row.game || !canSend(row.item, consoleGames()) || queuedRow(row)) continue;
    row.picked = true;
    first = first || row;
  }
  return first;
}

// The library: read as the section opens, with Read again, and when the .p5z from elsewhere change. One read at a
// time; one asked meanwhile reads once that one ends (whether it read or broke), and the ones asked after it share it.
// The window keeps what it read of each file, and why one could not be read, until the file changes: Read again
// (retry) has it read again what could not be read.
let libraryChain = Promise.resolve(), libraryQueued = null, libraryRetry = false;
function loadLibrary(retry) {
  if (retry) libraryRetry = true;
  const read = () => { libraryQueued = null; return readLibrary(); };
  if (!libraryQueued) libraryQueued = libraryChain = libraryChain.then(read, read);
  return libraryQueued;
}
async function readLibrary() {
  state.libraryBusy = true;
  if (state.section === "console") render();
  if (libraryRetry) {
    libraryRetry = false;
    await go.call("ForgetLibraryErrors").catch(() => {});
  }
  const view = await go.call("Library", state.others.slice())
    .catch(error => ({ folder: state.settings.LibraryFolder || "", items: [], error: "unreadable", message: message(error) }));
  state.libraryBusy = false;
  state.library = Object.assign({ folder: "", items: [], error: "" }, view || {});
  syncConsoleRows(state.library.items || []);
  const first = applyPicks();
  if (state.section !== "console") return;
  render();
  if (first && first.tr.scrollIntoView) first.tr.scrollIntoView({ block: "nearest" });
  askLibraryIcons();
}
// The covers of the library's .p5z are asked apart from it (it is read often, they are not small): one at a time,
// once for each row that was read, and again only when the size of its file changed
let libraryIconsAsking = false;
async function askLibraryIcons() {
  if (libraryIconsAsking) return;
  libraryIconsAsking = true;
  try {
    for (;;) {
      const row = state.lists.console.find(row => row.game && row.item && row.iconFor !== row.item.size);
      if (!row) return;
      row.iconFor = row.item.size;
      const icon = (await go.call("LibraryIcon", row.path).catch(() => "")) || "";
      row.icon = icon;
      if (row.game) row.game.Icon = icon;
      if (state.section !== "console") continue;
      paintRow(row);
      // a console game without an icon of its own shows this one
      if (consoleGames().some(game => game.titleId === row.item.titleId)) paintConsoleGames();
    }
  } finally {
    libraryIconsAsking = false;
  }
}
// Use this folder: the folder where Convert leaves what it makes becomes the library
async function useLastDest() {
  const folder = state.settings.LastDest || "";
  if (!folder) return;
  await keep({ LibraryFolder: folder });
  return loadLibrary();
}
// Choose…: another folder for the library, which the window keeps
async function chooseLibrary() {
  const folder = await go.call("ChooseLibraryFolder").catch(error => { toast(message(error)); return ""; });
  if (!folder) return;
  // the window kept it: the settings the page writes next keep it too
  state.settings = Object.assign({}, state.settings, { LibraryFolder: folder });
  return loadLibrary();
}
// Needs repair: the .p5z opens in Details, which repairs it
const repairInDetails = row => takeTo(row, "details");

// The console is asked what it has as the section opens and every 3 s while it is shown (the window answers within
// 3 s, and for a while without asking again after it did not answer); its drives once it answers.
let consoleTimer = 0, consolePolling = false;
function enterConsole() {
  state.consoleIconAsked = new Set();
  // the drives again, for their free space now, unless the console refused the code (only Save tries it again)
  if (state.drives && !state.drives.asking && !codeRefused(state.drives.error)) state.drives = null;
  if (consoleTimer) clearInterval(consoleTimer);
  consoleTimer = setInterval(() => { if (state.section === "console") pollConsole(); }, 3000);
  return Promise.all([loadLibrary(), pollConsole()]);
}
function leaveConsole() {
  if (consoleTimer) clearInterval(consoleTimer);
  consoleTimer = 0;
}
async function pollConsole() {
  if (consolePolling) return;
  consolePolling = true;
  const answer = await go.call("ConsoleState").catch(() => null);
  consolePolling = false;
  const view = answer || { state: "unreachable", address: state.settings.ConsoleIP || "", games: [], images: [], disks: [], left: [], receiving: false };
  const changed = JSON.stringify(view) !== JSON.stringify(state.console);
  state.console = view;
  // drives it could not give are asked again once it answers again, unless it refused the code
  if (view.state !== "connected" && state.drives && !state.drives.asking && !state.drives.drives.length && !codeRefused(state.drives.error)) state.drives = null;
  if (changed && state.section === "console") render();
  if (changed && state.section === "saves") paintSaves();
  askIcons(view.games || []);
  sendWaiting();
  return ensureDrives();
}
// the icons of the console's games, one at a time, each asked once each time the section opens
async function askIcons(games) {
  for (const game of games) {
    const id = game.titleId;
    if (!id || state.consoleIconAsked.has(id)) continue;
    state.consoleIconAsked.add(id);
    const icon = await go.call("ConsoleIcon", id).catch(() => "");
    state.consoleIcons[id] = icon || "";
    if (icon && state.section === "console") paintConsoleGames();
    if (icon && state.section === "saves") paintSavesSide();
  }
}

// The console's drives, to choose the one to send to: they take the pairing code, which the console counts when it
// is wrong (five in a row lock this PC out for a minute). So they are asked once the console answers, for its
// address and code, and never again by themselves after it refused the code.
const drivesKey = () => (state.settings.ConsoleIP || "") + " " + (state.settings.ConsoleCode || "");
const codeRefused = error => error === "bad_code" || error === "locked";
async function ensureDrives() {
  const key = drivesKey();
  if (!consoleSet() || !state.console || state.console.state !== "connected" || (state.drives && state.drives.key === key)) return;
  state.drives = { key, drives: [], error: "", message: "", asking: true };
  paintDriveSelect();
  const view = await go.call("ConsoleDrives").catch(error => ({ drives: [], error: "io", message: message(error) })) || { drives: [], error: "io", message: "" };
  if (!state.drives || state.drives.key !== key) return;
  const drives = view.drives || [];
  state.drives = { key, drives, error: view.error || (drives.length ? "" : "no_drive"), message: view.message || "", asking: false };
  if (state.section === "console") render();
}
// the drive to send to: the one chosen, else the last one used, else the first with room for what is marked
function chosenDrive() {
  const drives = stateDrives();
  if (!drives.length) return "";
  for (const id of [state.driveChoice, load("sendDrive", "")]) if (id && drives.some(drive => drive.id === id)) return id;
  const rows = pickedRows();
  return (drives.find(drive => driveFits(drive, rows)) || drives[0]).id;
}

// Send: what is marked goes to the console, to the drive chosen, through the one queue of the window
function sendMarked() {
  const rows = pickedRows(), drive = chosenDrive();
  if (!rows.length || !drive) return;
  save("sendDrive", drive);
  state.driveChoice = drive;
  for (const row of rows) Object.assign(row, { picked: false, sentDrive: drive, redone: false });
  if (state.busy) toast(t("sendQueuedWait"));
  return queueSend(rows, drive, false);
}
// rows to send wait in the list, as Waiting, until nothing else runs (auto: the watched folder's, which ask nothing)
function queueSend(rows, drive, auto) {
  for (const row of rows) Object.assign(row, { state: "waiting", detail: "", sendWait: { drive, auto: !!auto } });
  render();
  return sendWaiting();
}
// the sends that wait go once nothing runs: the first one with the others of its drive (and of its kind); the rest
// when that queue ends (job:done tries again, and so do the console's polls and the watched folder's timer)
async function sendWaiting() {
  if (state.busy) return;
  const waiting = state.lists.console.filter(row => row.sendWait);
  if (!waiting.length) return;
  const { drive, auto } = waiting[0].sendWait;
  const rows = waiting.filter(row => row.sendWait.drive === drive && row.sendWait.auto === auto);
  for (const row of rows) row.sendWait = null;
  await startQueue("send", rows, { Drive: drive }, auto);
  // not started (a question answered with Cancel, an error): they wait no more
  for (const row of rows) if (row.state === "waiting" && !(running() && state.job.rows.includes(row))) row.state = "";
  render();
  if (!state.busy) return sendWaiting();
}

// The box that connects to the console: the address and the code are checked here first, then kept in Settings
// with one question to the console (SaveConsole), whose answer it says.
function connectSay(text, tone) {
  Object.assign(state.connect, { text: text || "", tone: tone || "" });
  paintConnect();
}
async function saveConsole() {
  const c = state.connect;
  if (c.busy) return;
  const ip = $("connect-ip").value.trim(), code = $("connect-code").value.trim();
  if (!validConsoleIp(ip)) { connectSay(t("consoleIpBad"), "bad"); return; }
  if (!validConsoleCode(code)) { connectSay(t("consoleCodeBad"), "bad"); return; }
  // the box stays open until the console takes them, whatever Settings holds meanwhile
  Object.assign(c, { busy: "save", open: true });
  connectSay(t("connectChecking"), "");
  const view = await go.call("SaveConsole", ip, code).catch(error => ({ error: "save_failed", message: message(error) })) || { error: "", message: "" };
  c.busy = "";
  // kept even when the console did not take them, as Settings keeps them; not when Settings could not be written
  if (view.error !== "save_failed" && view.error !== "bad_ip") {
    state.settings = Object.assign({}, state.settings, { ConsoleIP: ip, ConsoleCode: code });
    // the code was tried once: what the console said of it stands until it is saved again
    state.drives = view.error ? { key: drivesKey(), drives: [], error: view.error, message: view.message || "", asking: false } : null;
  }
  if (!view.error) {
    Object.assign(c, { open: false, text: "", tone: "" });
    toast(t("connectOk"));
  } else {
    connectSay(view.error === "save_failed" ? t("connectSaveFailed") + (view.message ? ": " + view.message : "") : sendErrorText(view.error, view.message), "bad");
  }
  render();
  // the header follows the console of Settings now (asking what it has takes no code)
  pollConsole();
}
// Find on the network: the first console with MaxPack that answers fills the address (the code is typed: only the
// console shows it)
async function findConsoles() {
  const c = state.connect;
  if (c.busy) return;
  c.busy = "find";
  connectSay(t("connectFinding"), "");
  const found = await go.call("FindConsoles").catch(() => []) || [];
  c.busy = "";
  if (found.length) {
    $("connect-ip").value = found[0];
    connectSay(t("connectFound")(found.join(", ")), "ok");
  } else {
    connectSay(t("connectNoneFound"), "bad");
  }
}

// Delete what arrived of a send left on the console (receive_left): on its drive, by its name; its line says while
// the console lets go of it, and the console is asked again once it is done
function discardLeft(entry) {
  const name = leftName(entry);
  if (!name) return Promise.resolve();
  return discardArrived(name, name, leftDrive(entry.path), {
    start: () => { state.leftDiscard = { name, seconds: 0 }; },
    end: () => { state.leftDiscard = null; pollConsole(); },
  });
}

// ---- Install several packages ------------------------------------------------------------------------------
// the .pkg of a game, its updates and its DLC are put in the order the console installs them in (game, updates, DLC)
// and copied to a drive with a number in front of each name: the Package Installer of the console lists them so
const isPackageFile = path => /\.pkg$/i.test(path || "");
async function pkgqAdd(paths) {
  const q = state.pkgq;
  const known = new Set(q.paths.map(pathKey));
  const fresh = (paths || []).filter(isPackageFile).filter(path => !known.has(pathKey(path)) && known.add(pathKey(path)));
  if (!fresh.length) return;
  q.paths = q.paths.concat(fresh);
  await pkgqScan();
}
async function pkgqScan() {
  const q = state.pkgq;
  const view = await go.call("PkgQueueScan", q.paths).catch(error => ({ error: "io", message: message(error) }));
  q.text = "";
  if (view && view.error) {
    q.plan = null;
    q.problems = [];
    Object.assign(q, { text: t("pkgqFailed")(view.message || view.error), warn: true });
  } else {
    q.plan = view.plan;
    q.problems = view.plan.problems;
    q.warn = false;
  }
  paintPkgq();
}
// the one line of a package that does not go, and why
function pkgqProblemText(problem) {
  const name = problem.name;
  switch (problem.reason) {
    case "unreadable": return t("pkgqUnreadable")(name, problem.detail);
    case "duplicate_game": return t("pkgqDuplicate")(name);
    case "no_space": return t("pkgqNoSpace")(name);
    case "after_failed": return t("pkgqAfterFailed")(name);
    case "send_failed": return t("pkgqSendFailed")(name, problem.detail || "");
    case "install_failed": return t("pkgqInstallFailed")(name, problem.detail || "");
    default: return t("pkgqCopyFailed")(name, problem.detail || "");
  }
}
function paintPkgq() {
  const q = state.pkgq, section = $("pkgq");
  section.hidden = !canPkgQueue();
  if (section.hidden) return;
  const plan = q.plan, steps = plan ? plan.steps : [];
  $("pkgq-summary").textContent = steps.length ? t("pkgqSummary")(steps.length, plan.games, plan.updates, plan.dlc) : t("pkgqEmpty");
  // an update or a DLC whose game is not in the list: said once
  $("pkgq-note").hidden = !steps.some(step => step.note);
  $("pkgq-note").textContent = t("pkgqNoGame");
  $("pkgq-problems").replaceChildren(...q.problems.filter(problem => problem.reason !== "same_file").map(problem => {
    const li = document.createElement("li");
    li.textContent = pkgqProblemText(problem);
    return li;
  }));
  $("pkgq-status").hidden = !q.text;
  $("pkgq-status").textContent = q.text;
  $("pkgq-status").className = q.warn ? "warning" : "";
  $("pkgq-add").disabled = q.busy;
  $("pkgq-go").disabled = q.busy || !steps.length;
  // Install on the console: only with a console that answers, and an engine that asks it
  $("pkgq-install").hidden = !canPkgInstall() || !consoleKnown(state.console);
  $("pkgq-install").disabled = q.busy || !steps.length;
  $("pkgq-cancel").hidden = !q.busy;
  $("pkgq-clear").disabled = q.busy || (!q.paths.length && !q.text);
}
async function pkgqAddClick() {
  const paths = await go.call("PkgQueueChooseFiles").catch(error => { toast(message(error)); return []; });
  await pkgqAdd(paths);
}
async function pkgqGo() {
  const q = state.pkgq;
  if (q.busy || !q.plan || !q.plan.steps.length) return;
  const dest = await go.call("PkgQueueChooseDest").catch(error => { toast(message(error)); return ""; });
  if (!dest) return;
  Object.assign(q, { busy: true, text: "", warn: false });
  paintPkgq();
  const view = await go.call("PkgQueuePrepare", q.paths, dest).catch(error => ({ error: "io", message: message(error), problems: [] }));
  q.busy = false;
  q.problems = (view && view.problems) || [];
  if (view.error === "no_dest") Object.assign(q, { text: t("pkgqNoFolder"), warn: true });
  else if (view.error) Object.assign(q, { text: t("pkgqFailed")(view.message || view.error), warn: true });
  else if (view.cancelled) Object.assign(q, { text: t("pkgqCancelled"), warn: true });
  else if (view.copied === view.total) Object.assign(q, { text: t("pkgqDone")(view.copied), warn: false });
  else Object.assign(q, { text: t("pkgqDoneSome")(view.copied, view.total), warn: true });
  paintPkgq();
}
function pkgqProgress(p) {
  const q = state.pkgq;
  if (!q.busy || !p) return;
  const pct = p.size ? Math.min(100, Math.floor(100 * p.done / p.size)) : 0;
  q.text = t(p.phase === "sending" ? "pkgqSending" : p.phase === "installing" ? "pkgqInstalling" : "pkgqProgress")(p.index, p.count, pct);
  q.warn = false;
  paintPkgq();
}
// the words of an error of PkgQueueInstall
function pkgqInstallError(view) {
  const keys = { no_console: "pkgqNoConsole", install_unsupported: "pkgqOldConsole", game_running: "pkgqGameRunning", busy: "pkgqConsoleBusy" };
  return keys[view.error] ? t(keys[view.error]) : t("pkgqFailed")(view.message || view.error);
}
async function pkgqInstall() {
  const q = state.pkgq;
  if (q.busy || !q.plan || !q.plan.steps.length) return;
  Object.assign(q, { busy: true, text: "", warn: false });
  paintPkgq();
  const view = await go.call("PkgQueueInstall", q.paths, "").catch(error => ({ error: "io", message: message(error), problems: [] }));
  q.busy = false;
  q.problems = (view && view.problems) || [];
  if (view.error) Object.assign(q, { text: pkgqInstallError(view), warn: true });
  else if (view.cancelled) Object.assign(q, { text: t("pkgqCancelled"), warn: true });
  else if (view.installed === view.total) Object.assign(q, { text: t("pkgqInstalled")(view.installed), warn: false });
  else Object.assign(q, { text: t("pkgqInstalledSome")(view.installed, view.total), warn: true });
  paintPkgq();
}
function pkgqClear() {
  Object.assign(state.pkgq, { paths: [], plan: null, problems: [], text: "", warn: false });
  paintPkgq();
}

// the page of the section: the console at the top, the box that connects to it, the PC's column and the console's
function paintConsole() {
  paintPkgq();
  paintConsoleHead();
  paintConnect();
  paintLibrary();
  paintConsoleGames();
}
function paintConsoleHead() {
  const view = state.console, known = consoleKnown(view);
  $("console-state").textContent = t(consoleStateKey(view));
  $("console-address").textContent = view && view.address ? ltr(view.address) : "";
  $("console-dot").className = "console-dot " + (view ? view.state : "looking");
  // Receive games from the PC is turned on from the console's browser; a console that does not answer is asked again
  const hint = !view ? "" : view.state === "receive_off" ? t("consoleReceiveOffHint") : view.state === "unreachable" ? t("consoleUnreachableHint") : "";
  $("console-hint").hidden = !hint;
  $("console-hint").textContent = hint;
  $("console-hint").className = view && view.state === "receive_off" ? "warning" : "hint";
  $("console-change").hidden = !consoleSet() || state.connect.open;
  $("console-disks").replaceChildren(...(known ? view.disks || [] : []).map(disk => {
    const item = document.createElement("li");
    item.textContent = diskText(disk);
    return item;
  }));
  const left = known ? view.left || [] : [];
  $("console-left-block").hidden = !left.length;
  $("console-left").replaceChildren(...left.map(leftLine));
  paintConsoleUpdate(known);
}
// Update MaxPack for the console: shown while the console answers (and while one is on its way), with what the
// last one said
function paintConsoleUpdate(known) {
  const u = state.consoleUpdate;
  $("console-update").hidden = !known && !u.busy && !u.text;
  $("console-update-go").disabled = u.busy;
  $("console-update-msg").hidden = !u.text;
  $("console-update-msg").textContent = u.text;
  $("console-update-msg").className = u.warn ? "warning" : "";
}
// what an answer of UpdateConsole says, and whether it is a warning
function consoleUpdateText(v) {
  const code = (v && v.error) || "";
  if (!code) return { text: t("consoleUpdateSent")(v.version), warn: false };
  if (code === "up_to_date" || code === "console_not_newer") return { text: t("consoleUpdateLatest")(v.version || v.running || ""), warn: false };
  const keys = { none: "consoleUpdateNone", unreachable: "consoleUpdateUnreachable", console_too_old: "consoleUpdateTooOld",
    unsigned: "consoleUpdateBadRelease", bad_signature: "consoleUpdateBadRelease", not_listed: "consoleUpdateBadRelease",
    bad_download: "consoleUpdateBadRelease", network: "consoleUpdateNetwork", no_key: "consoleUpdateNetwork",
    console_game_running: "consoleUpdateGame", console_update_running: "consoleUpdateBusy",
    console_scan_running: "consoleUpdateBusy", console_install_running: "consoleUpdateBusy", console_signature: "consoleUpdateRefused", console_checksum: "consoleUpdateRefused",
    no_console: "sendNoConsole", busy: "consoleUpdating" };
  if (keys[code]) return { text: t(keys[code]), warn: true };
  return { text: t("consoleUpdateFailed")(v.detail || code), warn: true };
}
async function updateConsole() {
  if (state.consoleUpdate.busy) return;
  state.consoleUpdate = { busy: true, text: t("consoleUpdating"), warn: false };
  paintConsoleUpdate(consoleKnown(state.console));
  const answer = await go.call("UpdateConsole").catch(error => ({ error: "console_failed", detail: message(error) }));
  state.consoleUpdate = Object.assign({ busy: false }, consoleUpdateText(answer));
  paintConsoleUpdate(consoleKnown(state.console));
  pollConsole();
}
// a send left on the console: its name, what arrived of it, and Delete what arrived
function leftLine(entry) {
  const item = document.createElement("li"), name = document.createElement("b"), about = document.createElement("span"), button = document.createElement("button");
  const file = leftName(entry), letting = state.leftDiscard && state.leftDiscard.name === file && state.leftDiscard.seconds;
  name.textContent = file;
  about.textContent = [size(Number(entry.size) || 0), letting ? t("detail_send_letting_go")(state.leftDiscard.seconds) : ""].filter(Boolean).join(" · ");
  button.className = "link";
  button.textContent = t("sendDiscard");
  button.disabled = state.busy;
  button.addEventListener("click", () => discardLeft(entry));
  item.append(name, about, button);
  return item;
}
// the box is open while no console is set, or once Change opens it; its fields are filled once as it opens
function paintConnect() {
  const c = state.connect, open = !consoleSet() || c.open;
  $("console-connect").hidden = !open;
  if (open && !c.filled) {
    $("connect-ip").value = state.settings.ConsoleIP || "";
    $("connect-code").value = state.settings.ConsoleCode || "";
    c.filled = true;
  }
  if (!open) c.filled = false;
  $("connect-cancel").hidden = !consoleSet();
  for (const id of ["connect-save", "connect-find", "connect-ip", "connect-code"]) $(id).disabled = !!c.busy || !go.has();
  $("connect-status").hidden = !c.text;
  $("connect-status").textContent = c.text;
  $("connect-status").className = "connect-status " + c.tone;
}
// the PC's column: the library folder (or the question of which one, the first time), its .p5z and the others
function paintLibrary() {
  const view = state.library, folder = (view && view.folder) || "", dest = state.settings.LastDest || "";
  const noFolder = !!view && view.error === "no_folder";
  $("library-path-row").hidden = !folder;
  $("library-folder").textContent = folder ? ltr(folder) : "";
  $("library-folder").title = folder;
  $("library-ask").hidden = !noFolder;
  $("library-proposed").hidden = !dest;
  $("library-proposed").textContent = dest ? t("libraryProposed")(ltr(dest)) : "";
  $("library-use").hidden = !dest;
  $("library-error").hidden = !(view && view.error === "unreadable");
  $("library-error").textContent = t("libraryUnreadable");
  const rows = state.lists.console, mine = rows.filter(row => !(row.item && row.item.other)), other = rows.filter(row => row.item && row.item.other);
  $("library-reading").hidden = !(state.libraryBusy && !view);
  $("library-empty").hidden = !view || !!view.error || mine.length > 0;
  $("library-empty").textContent = t("libraryEmpty");
  for (const row of rows) paintRow(row);
  placeChildren($("console-rows"), mine.map(row => row.tr));
  $("console-other-block").hidden = !other.length;
  placeChildren($("console-other-rows"), other.map(row => row.tr));
  // the column of the state shows once a row has one, as in the list
  $("console-table").classList.toggle("no-state", !mine.some(row => row.state));
  $("console-other-table").classList.toggle("no-state", !other.some(row => row.state));
  for (const id of ["library-reread", "library-choose", "library-ask-choose", "library-use"]) $(id).disabled = state.libraryBusy || !go.has();
}
// what a row of the Console section adds to a row of the list: its box to mark it, and what it is on the console
function paintConsoleRow(row) {
  const tr = row.tr, item = row.item || {}, games = consoleGames(), mark = consoleMark(item, games);
  const name = (row.game && row.game.Name) || baseName(row.path);
  const sendable = !!row.game && canSend(item, games) && !queuedRow(row);
  if (!sendable) row.picked = false;
  // one that waits to be sent stays ticked, and unticking it takes it back; one being sent stays ticked too
  const pick = tr.querySelector(".pick"), waits = !!row.sendWait, going = !waits && queuedRow(row);
  pick.hidden = false;
  pick.disabled = !sendable && !waits;
  pick.checked = waits || going || !!row.picked;
  pick.setAttribute("aria-label", t("pickToSend")(name));
  pick.title = t("pickToSend")(name);
  // what it is on the console, once the console said what it has; one that needs repair, always
  const shown = !row.error && (consoleKnown(state.console) || mark === "needs_repair");
  const badge = tr.querySelector(".mark");
  badge.hidden = !shown;
  badge.className = "mark " + mark;
  if (mark === "on_console") badge.textContent = t("markOnConsole");
  else if (mark === "other_version") badge.textContent = t("markOtherVersion")([...new Set(games.filter(game => game.titleId === item.titleId).map(game => game.version))].join(", "));
  else if (mark === "needs_repair") badge.textContent = t("markNeedsRepair");
  else badge.textContent = t("markAbsent");
  const why = tr.querySelector(".mark-why");
  why.hidden = !shown || (mark !== "other_version" && mark !== "needs_repair");
  why.textContent = mark === "other_version" ? t("markOtherVersionWarn") : mark === "needs_repair" ? t("needsRepairWhy") : "";
  const open = tr.querySelector(".open-details");
  open.hidden = !shown || mark !== "needs_repair";
  open.textContent = t("repairInDetails");
}
// the console's column: its games and its images, or why there are none to show; nothing in it is a button
function paintConsoleGames() {
  const view = state.console, known = consoleKnown(view), items = (state.library && state.library.items) || [];
  const games = known ? view.games || [] : [], images = known ? view.images || [] : [];
  const why = !view ? t("consoleLooking") : view.state === "no_console" ? t("consoleNoData_none") : view.state === "unreachable" ? t("consoleNoData_unreachable")
    : games.length || images.length ? "" : t("consoleGamesNone");
  $("console-games-why").hidden = !why;
  $("console-games-why").textContent = why;
  placeChildren($("console-games"), games.map(game => consoleGameLine(game, items)));
  // the lines of games no longer there go with them
  const kept = new Set(games.map(consoleLineKey));
  for (const key of consoleLines.keys()) if (!kept.has(key)) consoleLines.delete(key);
  $("console-images-block").hidden = !images.length;
  $("console-images").replaceChildren(...images.map(image => consoleImageLine(image)));
}
// a game of the console: its cover, name, version, what it is, its drive and size (none for a folder), and its marks
// a list's lines, put in only when they are not already there in that order: a line put in again plays its cover's
// entrance once more, and every render paints every list
function placeChildren(parent, nodes) {
  const now = parent.children || [];
  if (now.length === nodes.length && nodes.every((node, n) => now[n] === node)) return;
  parent.replaceChildren(...nodes);
}
// a game keeps its line from one paint to the next (by its file on the console), so its cover is not loaded again
// at every tick of a send
const consoleLines = new Map();
const consoleLineKey = game => [game.path || "", game.titleId || "", game.drive || ""].join("|");
function consoleGameLine(game, items) {
  const key = consoleLineKey(game);
  let line = consoleLines.get(key);
  if (!line) consoleLines.set(key, line = $("console-game-template").content.firstElementChild.cloneNode(true));
  const cover = consoleCover(game, state.consoleIcons, state.lists.console), icon = line.querySelector("img.icon");
  icon.hidden = !cover;
  if (cover && icon.shownIcon !== cover) {
    icon.src = cover;
    icon.shownIcon = cover;
  }
  line.querySelector(".cover").hidden = !!cover;
  line.querySelector(".title").textContent = game.name || game.titleId || "—";
  line.querySelector(".file").textContent = [game.titleId, game.version && t("versionOf")(game.version), consoleKindText(game.kind), mountName(game.drive)].filter(Boolean).join(" · ");
  line.querySelector(".size").textContent = game.kind === "folder" || !Number(game.size) ? "" : size(game.size);
  line.querySelector(".pills").replaceChildren(...consoleGameMarks(game, items).map(([tone, text]) => {
    const pill = document.createElement("span");
    pill.className = "pill " + tone;
    pill.textContent = text;
    return pill;
  }));
  return line;
}
// the marks of a console game, [tone, text] each: its last verify, a duplicate, an image another tool has mounted
// (MaxPack plays it once the console restarts), and whether the PC's column has it too
function consoleGameMarks(game, items) {
  const marks = [];
  if (game.verified) marks.push(game.verified.ok ? ["ok", verifiedText(game.verified)] : ["bad", verifiedText(game.verified)]);
  if (game.status === "duplicate") marks.push(["warn", t("consoleDuplicate")]);
  if (game.heldBy) marks.push(["warn", t("consoleHeldBy")(game.heldBy)]);
  if (alsoOnPc(game, items)) marks.push(["pc", t("markAlsoOnPc")]);
  return marks;
}
// why MaxPack for the console does not play an image, by its code ("" when it says none); a code this page does not
// know reads as one it cannot read
function consoleImageReason(image) {
  const code = image && image.code;
  if (!code) return "";
  return t(typeof texts.en["consoleImg_" + code] === "string" ? "consoleImg_" + code : "consoleImg_unreadable");
}
// an image of the console that is not one of its games: its file, its title ID and why it is not played, with the
// console's own reason as its tooltip
function consoleImageLine(image) {
  const line = $("console-game-template").content.firstElementChild.cloneNode(true);
  line.querySelector("img.icon").hidden = true;
  line.querySelector(".title").textContent = baseName(image.path || "");
  line.querySelector(".file").textContent = [image.titleId, consoleImageReason(image)].filter(Boolean).join(" · ");
  line.title = image.detail || "";
  return line;
}
// the drive to send to, at the foot of the section: the console's drives with their free space, or why there are
// none yet
function paintDriveSelect() {
  const on = state.section === "console", d = state.drives, drives = stateDrives();
  $("console-drive-row").hidden = !on || !drives.length;
  const note = !on || !consoleSet() || !d ? "" : d.asking ? t("sendAsking") : d.error ? sendErrorText(d.error, d.message) : "";
  $("console-drive-note").hidden = !note;
  $("console-drive-note").textContent = note;
  if (!on || !drives.length) return;
  const rows = pickedRows(), select = $("console-drive");
  const options = drives.map(drive => [drive.id, driveText(drive) + (driveFits(drive, rows) ? "" : " · " + t("sendNoRoom"))]);
  const sign = JSON.stringify(options);
  if (select.dataset.sign !== sign) {
    select.replaceChildren(...options.map(([id, text]) => {
      const option = document.createElement("option");
      option.value = id;
      option.textContent = text;
      return option;
    }));
    select.dataset.sign = sign;
  }
  select.value = chosenDrive();
}

// ---- the watched folder ------------------------------------------------------------------------------

// the watched folder turned on or off in Settings; turned on, a count to shut the PC down stops, as its queues never
// really end
function toggleWatch() {
  // and When done goes back to Do nothing: it is hidden while the watched folder is on
  if ($("pref-watch").checked) {
    if (state.shutdownAt) keepOn();
    $("when-done").value = "";
  }
  keep({ WatchOn: $("pref-watch").checked });
  state.watch.error = "";
  render();
}

// what Settings says of the watched folder at work: why it cannot be looked at, else the games that wait for a
// program that keeps writing into them
function paintWatchStatus(s) {
  const what = !s.WatchOn ? "" : state.watch.error === "gone" ? t("watchGone") : state.watch.error ? t("watchUnreadable")
    : state.watch.writing ? t("watchWriting")(state.watch.writing) : "";
  $("pref-watch-status").hidden = !what;
  $("pref-watch-status").textContent = what;
}

// what arrived in the watched folder, whole (watch:found): it goes to Convert as if it had been dropped on
// it, and is compressed with its settings once read, to Settings' Mode; one that came back changed goes again
function onWatchFound(event) {
  const paths = (event && event.paths) || [];
  if (!paths.length) return;
  const wanted = new Set(paths.map(pathKey));
  for (const row of state.lists.convert) {
    if (!wanted.has(pathKey(row.path)) || (running() && state.job.rows.includes(row) && !ended.includes(row.state))) continue;
    Object.assign(row, { state: "", detail: "", game: null, error: "", watchHeld: false, watchTold: "" });
    describe(row);
  }
  addPaths("convert", paths, true);
  for (const row of state.lists.convert) if (wanted.has(pathKey(row.path))) row.watched = true;
  toast(t("watchFound")(paths.length));
  watchSoon();
}
// the watched rows that are not done, and of those the games that can go now: read, whole (one that lacks
// files of its list stays in the list with its warning, held) and not compressed already; a DLC goes inside
// its game, never alone
const watchedRows = () => state.lists.convert.filter(row => row.watched && (!row.state || row.state === "queued"));
const incomplete = game => missingOf(game) > 0 || (fromDumpTool(game && game.Completeness) && copyProblems(game.Completeness).length > 0);
function watchReady(rows) {
  const ready = [];
  for (const row of rows) {
    if (!readRow(row) || row.state || isDlc(row.game) || cannotCompress(row.game)) continue;
    if (incomplete(row.game)) {
      if (!row.watchHeld) Object.assign(row, { watchHeld: true, detail: "watch_incomplete" });
      continue;
    }
    if (!row.watchHeld) ready.push(row);
  }
  return ready;
}
// the window is told how a watched game ended: done (compressed, failed, in the destination already, and every
// reason the watched folder gives for not making it again) until it changes; anything else (cancelled, skipped for
// another reason, a swap that a program held too long) comes again in the next run
// (a redo whose game changed again before its turn comes again too: watch_redo_changed); one skipped with Skip this
// (skipped_now, with whatever else its detail says) is done too: the user skipped it
const watchFinal = row => row.state === "ok" || (row.state === "error" && !/^swap_failed/.test(row.detail))
  || (row.state === "skipped" && (/^((watch_)?exists|watch_(other|older)_version: .*|watch_dates_only|watch_redo_limit|watch_redo_refused)$/.test(row.detail)
    || hasPart(row.detail, "skipped_now")));
// what keeps the watched folder waiting (no destination, no room) is said once per wait, not on every try
function watchSayOnce(what) {
  if (state.watchSaid === what) return false;
  state.watchSaid = what;
  return true;
}
function watchEnded(row) {
  if (!row.watched || !ended.includes(row.state) || row.watchTold === row.state) return;
  row.watchTold = row.state;
  // what it made, when it ended well, of which game and version, and whether it was made again: the window keeps
  // it, to make it again in its place once the game grows (at most twice in a row)
  const ok = row.state === "ok", game = row.game || {};
  go.call("WatchEnded", row.path, watchFinal(row), ok ? row.out || "" : "", ok ? game.TitleID || "" : "", ok ? game.Version || "" : "",
    ok && /(^|; )watch_redone($|; )/.test(row.detail || "")).catch(() => {});
}
// what was in the watched folder when it was turned on: compressed only when asked
async function takeExisting() {
  // they come as what arrives comes (watch:found), once whole
  await go.call("WatchTakeExisting").catch(error => toast(message(error)));
  state.watch.existing = 0;
  render();
}
let watchTimer = 0;
function watchSoon() {
  clearTimeout(watchTimer);
  watchTimer = setTimeout(watchTick, 400);
}
function watchTick() {
  const rows = watchedRows();
  // all of them read first: a DLC must find its game
  if (rows.some(row => !row.game && !row.error)) return;
  const ready = watchReady(rows);
  paintRows(rows);
  if (!ready.length) return;
  if (running() && state.job.section === "convert") { for (const row of ready) join(row); return; }
  if (state.busy) return; // the end of what runs tries again
  startQueue("", ready, undefined, true);
}
// what the watched folder made, once its queue ended, goes to the console too, to the drive last chosen: through the
// Console section, where it shows (the section does not open for it), in the one queue
async function sendWatched(job) {
  const paths = madeSendable(job).filter(path => job.rows.some(row => row && row.watched && row.out === path));
  if (!paths.length) { watchSoon(); return; }
  if (!consoleSet()) { toast(t("sendNoConsole")); watchSoon(); return; }
  // the .p5z made again of a game that changed: the console may have the older copy
  const redone = new Set(job.rows.filter(row => row && row.watched && /(^|; )watch_redone($|; )/.test(row.detail || "")).map(row => pathKey(row.out)));
  addOthers(paths);
  await loadLibrary();
  const wanted = new Set(paths.map(pathKey)), drive = load("sendDrive", "");
  const rows = state.lists.console.filter(row => wanted.has(pathKey(row.path)) && row.game && !queuedRow(row));
  for (const row of rows) Object.assign(row, { redone: redone.has(pathKey(row.path)), sentDrive: drive });
  if (rows.length) queueSend(rows, drive, true);
  watchSoon();
}

// ---- what the window tells of a queue -----------------------------------------------------------

function onItem(event) {
  const job = state.job, row = job && job.rows[event.i];
  if (job && !row && job.running && !job.summary) {
    (job.early[event.i] = job.early[event.i] || []).push(event);
    return;
  }
  if (!row) return;
  if (working.includes(event.state) && event.state !== row.step) Object.assign(row, { step: event.state, phase: "", offset: 0, done: 0, total: 0 });
  row.state = event.state;
  row.detail = event.detail || "";
  // a .p5z the watched folder made again, which the console has already: it has the older copy
  if (row.redone && row.detail === "send_exists") row.detail = "send_exists_older";
  if (event.out) Object.assign(row, { out: event.out, outSize: event.size || 0, homebrew: !!event.homebrew });
  // a .p5z that DLC went into took the name that says them ("[+2 DLC]"): it is there now, in every list. One that
  // could not take it keeps its own, and the user is told once
  if (event.renamed) movePath(row.path, event.renamed);
  if (event.state === "ok" && /(^|; )name_kept($|; )/.test(row.detail)) toast(t("nameKeptToast"));
  row.repairSize = event.repair || 0;
  // the names an .exfat of it cannot hold (the first ones; its detail says how many)
  row.names = event.names || [];
  watchEnded(row);
  paintRow(row);
  paintSummary();
  // a .p5z repaired, or given repair data: what it has next to it now
  if (ended.includes(event.state) && (job.mode === "repair" || job.mode === "protect")) readRepair(row);
}

function onProgress(event) {
  const job = state.job, row = job && job.rows[event.i];
  if (!row) return;
  // a new phase of the same step: the bytes of the one before count as done
  if (row.phase && event.phase !== row.phase) row.offset += row.total;
  Object.assign(row, { phase: event.phase, done: event.done, total: event.total });
  job.rate = event.rate || 0;
  paintState(row);
  paintSummary();
}

// pause or resume the queue running (Pause, Ctrl+P); the window says it once done (job:paused)
async function togglePause() {
  if (!canPause() || state.pausing) return;
  const on = !state.paused;
  state.pausing = true;
  paintStart();
  try {
    await go.call(on ? "Pause" : "Resume");
    onPaused({ paused: on });
  } catch (error) {
    toast(message(error));
  } finally {
    state.pausing = false;
    paintStart();
  }
}
// the queue running is paused, or goes on: its rows, its bar and what it says
function onPaused(event) {
  state.paused = !!(event && event.paused) && running();
  if (state.job) for (const row of inQueue(state.job)) paintState(row);
  paintStart();
  paintSummary();
}

function onDone(summary) {
  // whether the user cancelled this queue: said before it is forgotten
  const job = state.job, cancelled = state.cancelling;
  state.busy = false;
  state.powerFailed = "";
  state.cancelling = false;
  state.paused = false;
  state.pausing = false;
  if (!job) { render(); sendWaiting(); return; }
  // kept in History before anything else, so a shutdown that follows finds it written
  keepInHistory(job, summary, cancelled);
  job.summary = summary;
  render();
  if ((writes.includes(job.section) || grows.includes(job.mode) || job.mode === "send") && summary.Done + summary.Failed > 0) showDone(job, summary);
  // a .p5z that grew is read again, in every list that has it (at its new name, when its DLC gave it one): its version,
  // its DLC, how many times it grew, its repair data (and it is reviewed again then), and in Rename the name it takes;
  // what is next to the other games of Details may have changed with what this queue made
  // so is one compacted (it has not grown any more), and what it saved is said
  const inPlace = grows.includes(job.mode) || job.mode === "compact";
  if (inPlace) {
    const grew = new Set(job.rows.filter(row => row && row.state === "ok").map(row => pathKey(row.path)));
    for (const list of Object.values(state.lists)) for (const row of list) if (grew.has(pathKey(row.path))) describe(row);
  }
  if (job.mode === "compact") compactSaid(job, summary);
  for (const row of state.lists.details) if (!(inPlace && job.rows.includes(row))) reviewRow(row);
  if (job.mode === "repair") toast(t("repairedCount")(summary.Repaired || 0));
  if (job.watched && state.settings.WatchSend && madeSendable(job).length) sendWatched(job);
  else watchSoon();
  if (job.mode === "protect") toast(t("protectedCount")(summary.Protected || 0));
  // the sends that waited for this queue go now
  sendWaiting();
  // When done: the PC shuts down or hibernates in a minute, unless the user cancelled the queue, no game of it was
  // even tried, the watched folder brought it, or sends waited for it (they run now)
  if (whenDone() && !cancelled && !job.watched && summary.Done + summary.Failed + summary.Skipped > 0
    && !state.busy && !state.lists.console.some(row => row.sendWait)) startCountdown();
}

// the games of a queue, in the words of the notice of the system (noticeText in notify.go)
function summaryLine(summary) {
  const parts = [t("gamesDone")(summary.Done)];
  if (summary.Failed) parts.push(t("gamesFailed")(summary.Failed));
  if (summary.Cancelled) parts.push(t("gamesCancelled")(summary.Cancelled));
  if (summary.Skipped) parts.push(t("gamesSkipped")(summary.Skipped));
  if (summary.Saved) parts.push(t("saved")(summary.Saved));
  return parts.join(", ");
}

function showDone(job, summary) {
  $("done-saved").hidden = !summary.Saved;
  $("done-saved").textContent = summary.Saved ? t("saved")(summary.Saved) : "";
  const seconds = Math.round((summary.Duration || 0) / 1e9);
  $("done-stats").textContent = summaryLine(summary);
  // the time it took, the games done, and how fast it went through them on average
  // (a .p5z that grew went through what was added to it, not the whole game: no speed is claimed)
  // (a conversion to an image went through the image it made, not the game unpacked)
  // (a game of Convert that updated its .p5z went through what changed, and counts for none)
  const through = grows.includes(job.mode) ? 0 : inQueue(job).filter(row => row.state === "ok" && row.game && !grows.includes(row.mode))
    .reduce((sum, row) => sum + (job.mode === "send" ? sendSize(row) : converts(row.mode || job.mode) ? row.outSize || 0 : row.game.OriginalSize), 0);
  $("done-tile-time").textContent = time(seconds);
  $("done-tile-games").textContent = String(summary.Done || 0);
  $("done-tile-speed").textContent = seconds > 0 && through ? t("speed")(size(through / seconds)) : "—";
  const originals = [];
  if (summary.Trashed) originals.push(t("doneInBin")(summary.TrashedSize));
  if (summary.Deleted) originals.push(t("doneDeleted")(summary.DeletedSize));
  if (summary.Kept) originals.push(t("doneKept")(summary.Kept));
  $("done-originals").hidden = !originals.length;
  $("done-originals").textContent = originals.join(" ");
  // the repair data made with the games, and the games that did not get the one asked for
  const repair = [];
  if (summary.Protected) repair.push(t("doneRepair")(summary.Protected, summary.ProtectedSize || 0));
  if (summary.Unprotected) repair.push(t("doneNoRepair")(summary.Unprotected));
  $("done-repair").hidden = !repair.length;
  $("done-repair").textContent = repair.join(" ");
  const top = (summary.Top || []).map(game => {
    const item = document.createElement("li");
    const name = document.createElement("span"), saved = document.createElement("b");
    name.textContent = game.Name + (game.TitleID ? " (" + game.TitleID + ")" : "");
    saved.textContent = size(game.Saved);
    item.append(name, saved);
    return item;
  });
  $("done-top").replaceChildren(...top);
  $("done-top-block").hidden = !top.length;
  $("done-next-block").hidden = !summary.Done;
  $("done-next").textContent = nextStep(job);
  // the folders made without a runtime that reads zstd are said again, at the end: none was given
  // (the dump has none, Settings neither and the built-in one was missing), or the one of Settings
  // does not read zstd; a .p5z is never one
  const lacking = job.section === "convert" ? summary.NoZstdRuntime || 0 : 0;
  $("done-runtime").hidden = !lacking;
  $("done-runtime").textContent = lacking ? (job.runtime ? t("doneRuntimeWrong")(lacking) : t("doneNoRuntime")(lacking)) : "";
  // the .p5z and images made can go to the console from here
  $("done-send").hidden = !madeSendable(job).length;
  const dialog = $("done-dialog");
  dialog.classList.toggle("failed", !summary.Done);
  const sizes = summary.Saved > 0 ? doneSizes(job) : null;
  $("done-squeeze").hidden = !sizes;
  if (!dialog.open) showModal(dialog);
  playDone(dialog, sizes, summary.Saved || 0);
}

// what the games packed well took before and take now, when every one of them says its size; null otherwise (nothing
// packed, a size missing). A game of Convert unpacked or converted, or a .p5z made an .ffpfsc or a .pkg (it keeps its
// source), is not counted: it saves nothing. Before is an image's file, what the disk gets back, as the summary's saved is (sizeBefore)
function doneSizes(job) {
  if (job.section !== "convert") return null;
  let before = 0, after = 0;
  for (const row of job.rows) {
    if (!row || row.state !== "ok" || !losesOriginal(row.game, row.mode || job.mode)) continue;
    if (!row.game || !row.outSize || !beforeOf(row)) return null;
    before += beforeOf(row);
    after += row.outSize;
  }
  return before > 0 ? { before, after } : null;
}

// The end of a queue that saved space: the size before is squeezed into the size now, the bar
// with it, and what it saved counts up from 0 with a small burst. With less motion asked for, the
// end at once. Without sizes the dialog is the plain one.
let counting = 0;
function playDone(dialog, sizes, saved) {
  dialog.classList.remove("go");
  counting++;
  if (!sizes) return;
  $("done-before").textContent = size(sizes.before);
  $("done-after").textContent = size(sizes.after);
  $("done-before-text").textContent = t("doneBefore")(size(sizes.before));
  $("done-after-text").textContent = t("doneAfter")(size(sizes.after));
  dialog.style.setProperty("--squeeze", String(Math.max(0.02, Math.min(1, sizes.after / sizes.before))));
  burst();
  if (window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches) {
    dialog.classList.add("go");
    return;
  }
  requestAnimationFrame(() => requestAnimationFrame(() => dialog.classList.add("go")));
  const run = counting, start = performance.now() + 1400, text = $("done-saved");
  text.textContent = t("saved")(0);
  const step = now => {
    if (run !== counting) return;
    const share = Math.max(0, Math.min(1, (now - start) / 900));
    text.textContent = t("saved")(saved * (1 - Math.pow(1 - share, 3)));
    if (share < 1) requestAnimationFrame(step);
  };
  requestAnimationFrame(step);
}

// the dots of the burst, made once: where each flies to is its own --dx and --dy
function burst() {
  const box = $("done-burst");
  if (box.children.length) return;
  for (let n = 0; n < 18; n++) {
    const dot = document.createElement("i"), angle = n / 18 * Math.PI * 2, reach = 70 + (n % 3) * 34;
    dot.style.setProperty("--dx", Math.round(Math.cos(angle) * reach + 120) + "px");
    dot.style.setProperty("--dy", Math.round(Math.sin(angle) * reach * 0.6) + "px");
    box.append(dot);
  }
}

// what to do now with the games made, by where they are: a folder for the console is seen by
// ShadowMountPlus only in homebrew/ at the root of its drive, which the window tells of each one
// (homebrew in job:item); one made elsewhere has to be moved there
function nextStep(job) {
  // a queue of Convert: what to do with each mode made, in this order (a folder packed or unpacked says one thing)
  if (job.mode === "per_row") {
    const made = job.rows.filter(row => row && row.state === "ok");
    const kind = row => (row.mode === "console" ? "folder" : converts(row.mode) ? "convert" : row.mode);
    // a game that updated its game's .p5z (asked in Convert) says what a .p5z that grew says
    return ["exfat", "ffpkg", "ffpfs", "ffpfsc", "pkg", "convert", "p5z", "update", "folder", "original"].filter(mode => made.some(row => kind(row) === mode))
      .map(mode => nextStep(Object.assign({}, job, { mode, rows: made.filter(row => kind(row) === mode) }))).join(" ");
  }
  const next = { p5z: "nextP5z", exfat: "nextExfat", ffpkg: "nextFfpkg", ffpfs: "nextFfpfs", ffpfsc: "nextFfpfsc", pkg: "nextPkg" }[job.mode];
  if (next) return t(next);
  if (converts(job.mode)) return t("nextConvert");
  if (grows.includes(job.mode)) return t("nextGrow");
  if (job.mode === "send") return t("nextSend");
  if (job.mode === "original") return t("nextOriginal")(job.dest);
  const made = job.rows.filter(row => row.state === "ok" && row.out);
  const away = made.filter(row => !row.homebrew);
  if (!away.length) return t("nextFolder");
  const folders = [...new Set(away.map(row => row.out.replace(/[\\/]+[^\\/]+[\\/]*$/, "")))];
  return t("nextMove")(folders.length === 1 ? folders[0] : job.dest);
}

// a game as a report tells it: what it is (for an image, its kind, what a container holds and
// whether it is compressed), its sizes and how it ended, never its name, ID or path (the window
// leaves them out); a game of Details says how it ended in another list
function gameReport(row) {
  const game = row.game || {};
  let ran = row;
  if (!row.state) {
    for (const section of queues) {
      const other = state.lists[section].find(r => r.state && pathKey(r.path) === pathKey(row.path));
      if (other) { ran = other; break; }
    }
  }
  return { Kind: game.Kind || "", Inner: game.Inner || "", Compressed: !!game.Compressed, Packed: !!game.Packed, ImageSize: game.ImageSize || 0,
    Packs: game.Packs || "", PackedLevel: Number(game.PackedLevel) || 0,
    OriginalSize: game.OriginalSize || 0, InstallSize: game.InstallSize || 0,
    P5zSize: game.P5zSize || 0, OutSize: ran.outSize || 0, Volumes: game.Volumes || 0, Files: game.Files || 0,
    HasZstdRuntime: !!game.HasZstdRuntime, HasRuntime: !!game.HasRuntime, State: ran.state || "", Detail: ran.detail || "", Out: ran.out || "",
    // what a game of Convert becomes
    To: (row.section === "convert" && row.to) || "",
    Completeness: completenessCounts(game.Completeness), ...dlcCounts(row) };
}
// how many DLC a game goes with (in Convert: the ones that went, once it is made or in the queue that
// runs) or carries (a .p5z), and how many of them have files of their own: counts only, never their
// content IDs
function dlcCounts(row) {
  const set = !!row.dlcSent && setRow(row);
  if (set && row.dlcSent.length) return { DLC: row.dlcSent.length, DLCData: Number(row.dlcSentData) || 0 };
  const going = set ? [] : dlcRowsOf(row);
  if (going.length) return { DLC: going.length, DLCData: going.filter(other => other.game.DLCData).length };
  const carried = (row.game && row.game.DLC) || [];
  return { DLC: carried.length, DLCData: carried.filter(d => d.Data).length };
}
// of what the engine said against the list of its files, the counts alone
function completenessCounts(c) {
  if (!c) return null;
  const n = key => Number(c[key]) || 0;
  return { Checkable: !!c.Checkable, Reason: String(c.Reason || ""), Source: String(c.Source || ""), TableRebuilt: tableRebuilt(c), Listed: n("Listed"), Present: n("Present"),
    Missing: n("Missing"), SizeMismatch: n("SizeMismatch"), ExtraCount: n("ExtraCount"), ExtraBytes: n("ExtraBytes"), LeftoverCount: n("LeftoverCount"), LeftoverBytes: n("LeftoverBytes"),
    DumpBackups: n("DumpBackups") };
}
// a queue of Convert goes per row: its report says Convert all to as its mode (each game says its To)
function copyReport(rows, section, mode) {
  if (section === "convert" && mode === "per_row") mode = state.convertAll;
  go.call("CopyReport", { Section: section || "", Mode: mode || "", Games: rows.map(gameReport) })
    .then(() => toast(t("reportCopied")), error => toast(message(error)));
}

// ---- Compare the levels on this PC, and Measure this PC --------------------------------------------

// the threads of this PC, as the window says them (the page alone knows the browser's guess)
const cpuThreads = () => (state.setup && state.setup.cpuThreads) || navigator.hardwareConcurrency || 1;
// a game of Convert whose levels can be compared: read, not compressed already, and packed by its To
const canCompare = row => row.section === "convert" && !!row.game && !row.game.Packed && !row.error && !isDlc(row.game) && !!packTo(row);
// what the window says of a comparison or a measure that did not end well
function toolError(error) {
  if (error === "cancelled") return t("state_cancelled");
  if (/^busy/.test(error)) return t("toolBusy");
  return detailText(error);
}

// toolDialog opens the card of a comparison or a measure; closing it (Close, or Escape) while it
// works cancels it
function toolDialog(dialog) {
  if (!dialog.open) showModal(dialog);
}
function cancelTool() {
  const tool = state.tool;
  if (!tool || !tool.running || tool.cancelling) return;
  tool.cancelling = true;
  paintTool();
  go.call("CancelTool").catch(error => toast(message(error)));
}

// compareLevels packs a sample of the game at levels 3, 9, 15 and 19 (CompareLevels), and shows each
// level as the engine tells it: the size of what Convert makes of it, what that saves and how long
// it takes on this PC. A level of the table is chosen with its button, once all are measured.
async function compareLevels(row) {
  if (!row || state.busy || !canCompare(row)) return;
  state.tool = { kind: "levels", row, rows: [], done: 0, total: 0, running: true, cancelling: false, result: null, error: "" };
  state.busy = true;
  // the PC stays on for it: its card would hide the count
  if (state.shutdownAt) keepOn();
  stopEstimate();
  stopEstimates();
  render();
  toolDialog($("levels-dialog"));
  paintTool();
  try {
    const result = await go.call("CompareLevels", itemOf(row));
    Object.assign(state.tool, { result, rows: result.Rows || [] });
  } catch (error) {
    state.tool.error = message(error);
  } finally {
    state.tool.running = false;
    state.busy = false;
    paintTool();
    render();
  }
}

// ---- what compressing a game would give: the Estimate button, and the warning before Start ---------

// The Estimate button of Convert packs a sample of each game of the list, one after another, at the level of
// Settings, as Compare levels does (EstimateGames: the threads of Settings, nothing written), and each row says what
// it would give as its To: "about 6.9 GB → 5.1 GB (26% smaller), about 4 min". A file compressed already (a PS5
// package, a .ffpfsc...) may make an .exfat or a .p5z about as big as it, or bigger: its row says so before Start,
// from the same figures, which an automatic estimate (Estimate: below the other programs, with few threads) gets
// when the button was not pressed. Neither ever stops Start. Each is of what the row packs to (its To: packTo), and what was
// found is kept per level and that: another one says nothing until it is estimated (the window keeps the figures per
// level, so that is quick). A row that packs nothing (a .p5z converted or unpacked, an .exfat unpacked) has none.
let estimating = null;
// what the estimate takes as "about the same size": within 2 % of the file
const sameSize = 0.98;
// the level the estimates are of: the one of Settings
const estimateLevel = () => Number(state.settings.Level) || 19;
// where what an estimate found is kept on a row: by level and what the row packs to (its packTo)
const estimateKey = (level, mode) => (level || estimateLevel()) + ":" + (mode || "");
// what an estimate found of a row for the level chosen and its To: a level of Compare levels; { Error } when the
// button's could not; "asking" or "failed" (an automatic one); undefined when none was asked
const estimateOf = row => (row.estimates || {})[estimateKey(undefined, packTo(row))];
// a single file whose game is compressed in it already: a PFS container, a PS5 package, a PFS image with PFSC
// blocks, or an image of a game packed already (zstd or LZ4 packs)
const compressedFile = game => !!imageKinds[game.Kind] && Number(game.ImageSize) > 0
  && (game.Kind === "pfsc" || game.Kind === "fpkg" || !!game.Compressed || packedAlready(game));
// a row the Estimate button estimates: a game of Convert read, not a DLC, one its To packs, not in a queue
const estimable = row => row.section === "convert" && readRow(row) && !isDlc(row.game) && !!packTo(row) && !row.state;
// what a row packs to that is a file, whose size an estimate can compare with its own: an .exfat, a .p5z, an .ffpkg or
// an .ffpfs, "" else (an .ffpfsc is not estimated: notFfpfscRow)
const packedFile = row => (["exfat", "p5z", "ffpkg", "ffpfs"].includes(packTo(row)) ? packTo(row) : "");
// a row of Convert To .ffpfsc, which no estimate measures (zlib, Ruling 12): its line says so
const notFfpfscRow = row => row.section === "convert" && readRow(row) && !isDlc(row.game) && !row.state && modeOfPair(row.game, row.to) === "ffpfsc";
// the same for a row To .pkg (Kraken, which the estimate does not measure either)
const notPkgRow = row => row.section === "convert" && readRow(row) && !isDlc(row.game) && !row.state && modeOfPair(row.game, row.to) === "pkg";
// whether a row of Convert is to be estimated on its own now: such a file, not asked of this level and its To yet, packed
// to an .exfat, a .p5z or an .ffpkg. A game packed already with zstd packs is not: the engine samples none (analyze
// refuses it), and its row says without one that what its To makes would take about the same (packedSame)
const wantsEstimate = row => estimable(row) && !!packedFile(row) && compressedFile(row.game) && !packedZstd(row.game) && estimateOf(row) === undefined;
// what a row of a game packed already with zstd packs says for an image or a .p5z with Keep packs on: MaxPack keeps
// its packs, so it would take about what its file or folder takes; "" for any other row, with Keep packs off (it is
// packed again: packedRepackText), or for a folder
function packedSameText(row) {
  const mode = packedFile(row);
  if (row.section !== "convert" || row.state || !row.game || !packedZstd(row.game) || !mode || !state.settings.KeepPacks) return "";
  const from = sizeBefore(row.game);
  return from ? t("packedSame")(isolate("." + mode), size(from)) : "";
}
// what Estimate says of a row of a game packed already with zstd packs: with Keep packs on, what packedSameText says;
// off, that it is packed again at the level, whose size cannot be told beforehand (never a warning)
function packedLineText(row) {
  if (state.settings.KeepPacks) return packedSameText(row);
  if (row.section !== "convert" || row.state || !row.game || !packedZstd(row.game) || !packTo(row)) return "";
  return t("packedRepack")(estimateLevel());
}
// what a row's To makes of it and what its game takes now, by its estimate; null without one
function estimateFigures(row) {
  const estimate = estimateOf(row);
  if (!estimate || typeof estimate !== "object" || estimate.Error || row.section !== "convert" || row.state || !row.game || !packTo(row)) return null;
  const from = sizeBefore(row.game), { made, seconds } = levelMade(estimate, packTo(row), row.game.Files);
  return from && made ? { from, made, seconds, auto: !!estimate.Auto } : null;
}
// what the row says of its estimate: "" unless what its To makes would not be smaller than the file, before Start
function estimateWarning(row) {
  if (row.game && packedZstd(row.game)) return compressedFile(row.game) && !isDlc(row.game) ? packedSameText(row) : "";
  const mode = packedFile(row), figures = estimateFigures(row);
  if (!figures || !mode || !compressedFile(row.game)) return "";
  const file = Number(row.game.ImageSize) || 0;
  if (!file || figures.made < file * sameSize) return "";
  return t("notSmaller")(isolate("." + mode), size(figures.made));
}
// the line of a row the Estimate button estimated: what it would give and how long it would take, that it would not
// be smaller, or why there is no estimate; "" otherwise (an automatic estimate's time is not Convert's)
function estimateLineText(row) {
  const estimate = estimateOf(row);
  if (row.section !== "convert" || row.state) return "";
  if (notFfpfscRow(row)) return t("estimateNotFfpfsc");
  if (notPkgRow(row)) return t("estimateNotPkg");
  if (estimate && typeof estimate === "object" && estimate.Packed) return packedLineText(row);
  if (estimate && typeof estimate === "object" && estimate.Error) return t("estimateNone")(detailText(estimate.Error));
  const figures = estimateFigures(row);
  if (!figures || figures.auto) return "";
  if (figures.made >= figures.from) return t("estimateNoSmaller")(size(figures.from), size(figures.made));
  return t("estimateRow")(size(figures.from), size(figures.made), Math.round((1 - figures.made / figures.from) * 100), time(figures.seconds));
}
// askEstimates asks the window the estimate of the next row that wants one, when none is at work; the one at work
// stops when its row no longer packs to a file (its To became a folder, or something unpacked)
function askEstimates() {
  if (estimating && !packedFile(estimating.row)) stopEstimate();
  if (estimating || state.estimateRun || state.busy || !go.has()) return;
  const row = state.lists.convert.find(wantsEstimate);
  if (!row) return;
  const level = estimateLevel(), key = estimateKey(level, packTo(row)), item = itemOf(row);
  estimating = { row, path: item.Path || row.path };
  row.estimates = Object.assign({}, row.estimates, { [key]: "asking" });
  go.call("Estimate", item, level).then(result => {
    if (row.estimates[key] === "asking") row.estimates[key] = Object.assign({}, result, { Auto: true });
  }, error => {
    // stopped (a queue, a comparison, the button, the row taken away, Folder): asked again later; failed: nothing is
    // said of it
    if (row.estimates[key] === "asking") {
      if (/^(cancelled|busy)/.test(message(error))) delete row.estimates[key];
      else row.estimates[key] = "failed";
    }
  }).finally(() => {
    if (estimating && estimating.row === row) estimating = null;
    if (state.lists.convert.includes(row)) paintRow(row);
    askEstimates();
  });
}
// stopEstimate cancels the automatic estimate at work, if any (the one of its row only), once
function stopEstimate() {
  if (!estimating || estimating.stopping) return;
  estimating.stopping = true;
  go.call("CancelEstimate", estimating.path).catch(() => {});
}

// estimateAll is the Estimate button: every row of Convert it takes, at the level of now and for each row's To; while
// it runs, the button stops it
async function estimateAll() {
  if (state.estimateRun) { stopEstimates(); return; }
  const all = state.lists.convert.filter(estimable);
  if (state.busy) return;
  if (!all.length) { toast(t("nothingToDo")); return; }
  // a game packed already with zstd packs gets no sample (the engine refuses one): its row says at once what it
  // would take
  // each row's figures are kept by the level and its To
  const level = estimateLevel(), keyOf = row => estimateKey(level, packTo(row)), rows = all.filter(row => !packedZstd(row.game));
  for (const row of all) if (packedZstd(row.game)) row.estimates = Object.assign({}, row.estimates, { [keyOf(row)]: { Packed: true } });
  paintRows(all.filter(row => packedZstd(row.game)));
  if (!rows.length) return;
  // the PC stays on for it
  if (state.shutdownAt) keepOn();
  const keys = rows.map(keyOf), run = { rows, keys, stopping: false };
  state.estimateRun = run;
  stopEstimate();
  rows.forEach((row, n) => { row.estimates = Object.assign({}, row.estimates, { [keys[n]]: "asking" }); });
  paintStart();
  try {
    const results = await go.call("EstimateGames", rows.map(itemOf), level);
    for (const result of results || []) onEstimateRow(result);
  } catch (error) {
    if (message(error) !== "cancelled") toast(message(error));
  } finally {
    // what was not estimated says nothing: it can be asked again
    rows.forEach((row, n) => { if (row.estimates[keys[n]] === "asking") delete row.estimates[keys[n]]; });
    if (state.estimateRun === run) state.estimateRun = null;
    paintStart();
    render();
  }
}
// a game of the button's run estimated ("estimate:row"): its row says what it would give, or why there is no estimate
function onEstimateRow(event) {
  const run = state.estimateRun, row = run && event && run.rows[event.I];
  if (!row) return;
  row.estimates = Object.assign({}, row.estimates, { [run.keys[event.I]]: event.Error ? { Error: event.Error } : event.Row });
  if (state.lists.convert.includes(row)) paintRow(row);
}
// stopEstimates stops the button's run, once
function stopEstimates() {
  const run = state.estimateRun;
  if (!run || run.stopping) return;
  run.stopping = true;
  paintStart();
  go.call("StopEstimates").catch(() => {});
}

// the level chosen in the table: kept, as the slider keeps it
function useLevel(level) {
  keep({ Level: level });
  paintLevel(level);
  $("levels-dialog").close();
  toast(t("levelChosen")(level));
}

// measurePC packs generated data at a quarter, half, three quarters and all the threads of the PC
// and measures the disk of the destination (MeasurePC); the window keeps the threads it recommends,
// which Convert then uses
async function measurePC() {
  if (state.busy) return;
  const dest = state.settings.LastDest || "";
  state.tool = { kind: "measure", dest, trials: [], done: 0, total: 0, running: true, cancelling: false, result: null, error: "" };
  state.busy = true;
  // the PC stays on for it: its card would hide the count
  if (state.shutdownAt) keepOn();
  stopEstimate();
  stopEstimates();
  render();
  toolDialog($("measure-dialog"));
  paintTool();
  try {
    const result = await go.call("MeasurePC", dest);
    Object.assign(state.tool, { result, trials: result.Trials || [] });
    // what the window kept: the next settings the page writes keep it too
    state.settings = Object.assign({}, state.settings, { Threads: result.Threads || 0 });
  } catch (error) {
    state.tool.error = message(error);
  } finally {
    state.tool.running = false;
    state.busy = false;
    paintTool();
    render();
  }
}

function paintTool() {
  const tool = state.tool;
  if (!tool) return;
  const share = tool.total ? Math.min(1, tool.done / tool.total) : 0;
  const status = tool.running ? (tool.cancelling ? t("cancelling") : t(tool.kind === "levels" ? "levelsWorking" : "measureWorking")(Math.floor(share * 100)))
    : tool.error ? toolError(tool.error) : "";
  const prefix = tool.kind === "levels" ? "levels" : "measure";
  $(prefix + "-bar").hidden = !tool.running;
  $(prefix + "-bar").firstElementChild.style.transform = "scaleX(" + share + ")";
  tellBar($(prefix + "-bar"), share);
  $(prefix + "-status").textContent = status;
  $(prefix + "-status").hidden = !status;
  $(prefix + "-cancel").hidden = !tool.running;
  $(prefix + "-cancel").disabled = tool.cancelling;
  $(prefix + "-close").hidden = tool.running;
  if (tool.kind === "levels") paintLevels(tool);
  else paintMeasure(tool);
}

// what a level of Compare levels makes for what a game packs to, and how long it takes: the .p5z's figures; the folder's; or
// for an .exfat, an .ffpkg or an .ffpfs the folder's with the room of the image (the engine packs the same and writes it
// in an image), files being how many files the game has; null for an .ffpfsc, compressed with zlib, which no level
// measures (Ruling 12)
function levelMade(level, mode, files) {
  if (mode === "ffpfsc" || mode === "pkg") return null;
  if (mode === "p5z") return { made: Number(level.P5zSize) || 0, seconds: Number(level.P5zSeconds) || 0 };
  const folder = Number(level.FolderSize) || 0;
  return { made: ["exfat", "ffpkg", "ffpfs"].includes(mode) ? folder + exfatRoom(folder, files) : folder, seconds: Number(level.FolderSeconds) || 0 };
}
function paintLevels(tool) {
  // what the game packs to: its To (Compare levels takes only a game that packs, and its To waits while it works)
  const game = tool.row.game, mode = packTo(tool.row) || "exfat";
  const original = (tool.result && tool.result.OriginalSize) || game.OriginalSize || 0;
  $("levels-game").textContent = [game.Name, game.TitleID, size(game.OriginalSize)].filter(Boolean).join(" · ");
  $("levels-for").textContent = t("colTo") + ": " + toLabel(mode);
  $("levels-size-head").textContent = mode === "folder" ? t("levelsFolder") : ltr("." + mode);
  const rows = tool.rows.slice().sort((a, b) => a.Level - b.Level).map(level => {
    const tr = $("level-row-template").content.firstElementChild.cloneNode(true);
    const { made, seconds } = levelMade(level, mode, game.Files);
    const saved = Math.max(0, original - made);
    tr.querySelector(".level").textContent = String(level.Level);
    tr.querySelector(".size-cell").textContent = size(made);
    const savedCell = tr.querySelector(".saved-cell");
    savedCell.textContent = original ? size(saved) + " · " + isolate(t("smallerBy")(Math.round(saved / original * 100))) : "—";
    // a compressed image: also against its file, which takes less than the game in it
    const vs = vsImage(game, made);
    if (vs) {
      const line = document.createElement("small");
      line.className = "vs-image";
      line.textContent = isolate(vs);
      savedCell.append(line);
    }
    tr.querySelector(".time-cell").textContent = time(seconds || 0);
    tr.classList.toggle("current", Number(state.settings.Level) === level.Level);
    const use = tr.querySelector(".use");
    use.textContent = t("levelsUse");
    use.hidden = tool.running || !!tool.error;
    use.addEventListener("click", () => useLevel(level.Level));
    return tr;
  });
  $("levels-rows").replaceChildren(...rows);
  // what the savings are against, for a compressed image: the game in it, not its file
  $("levels-image").hidden = !compressedImage(game);
  $("levels-image").textContent = compressedImage(game) ? t("levelsImage")(imageExt(game), size(game.ImageSize), size(original)) : "";
  const result = tool.result;
  $("levels-about").textContent = result ? t("levelsAbout")(size(result.SampleBytes), Math.round((result.SampleRate || 0) * 100), result.Threads || cpuThreads()) : t("compareHint");
}

function paintMeasure(tool) {
  const result = tool.result, s = state.settings;
  $("measure-intro").textContent = t("measureIntro")(cpuThreads(), Number(s.Level) || 19) + " " + (tool.dest ? t("measureDiskOf")(ltr(tool.dest)) : t("measureNoDest"));
  const fastest = Math.max(1, ...tool.trials.map(trial => trial.Rate || 0));
  const rows = tool.trials.map(trial => {
    const tr = $("trial-row-template").content.firstElementChild.cloneNode(true);
    const used = !!result && trial.Threads === result.Recommended;
    tr.classList.toggle("best", used);
    tr.querySelector(".threads").textContent = String(trial.Threads);
    tr.querySelector(".speed span").textContent = t("speed")(size(trial.Rate || 0));
    tr.querySelector(".speed .bar div").style.transform = "scaleX(" + ((trial.Rate || 0) / fastest) + ")";
    tr.querySelector(".used").textContent = used ? t("measureUsed") : "";
    return tr;
  });
  $("measure-rows").replaceChildren(...rows);
  let disk = "";
  if (result && result.DiskMeasured) disk = t("measureDisk")(ltr(tool.dest), t("speed")(size(result.WriteRate)), t("speed")(size(result.ReadRate)));
  else if (result && result.DiskError === "dest_missing") disk = t("detail_dest_missing");
  else if (result && result.DiskError) disk = t("measureDiskFailed")(result.DiskError);
  $("measure-disk").textContent = disk;
  $("measure-disk").hidden = !disk;
  let said = "";
  if (result) {
    if (!result.Threads) said = t("measureResultAll")(result.CPUThreads || cpuThreads());
    else if (result.Threads === result.Fastest) said = t("measureResultFastest")(result.Threads);
    else said = t("measureResultFewer")(result.Threads, result.Fastest);
  } else if (tool.error && !tool.running) {
    said = t("measureNotKept");
  }
  $("measure-result").textContent = said;
  $("measure-result").hidden = !said;
}

// what the window tells while a comparison or a measure works
function onToolProgress(event) {
  const tool = state.tool;
  if (!tool || !tool.running) return;
  tool.done = Math.max(tool.done, event.done || 0);
  tool.total = event.total || tool.total;
  paintTool();
}
function onToolLevel(row) {
  const tool = state.tool;
  if (!tool || !tool.running || tool.kind !== "levels") return;
  tool.rows.push(row);
  paintTool();
}
function onToolTrial(trial) {
  const tool = state.tool;
  if (!tool || !tool.running || tool.kind !== "measure") return;
  tool.trials.push(trial);
  paintTool();
}

// ---- Rename ----------------------------------------------------------------------------------------

// planRenames asks the window the new name of each game of Rename, by the template of Settings
let renamesAsked = 0;
async function planRenames() {
  const rows = state.lists.rename.filter(row => row.game);
  const asked = ++renamesAsked;
  if (!rows.length) return;
  const plans = await go.call("RenamePlan", rows.map(itemOf)).catch(() => null);
  if (!plans || asked !== renamesAsked) return;
  rows.forEach((row, n) => {
    if (row.state === "ok" && plans[n].Block === "same_name") return;
    Object.assign(row, { renameTo: plans[n].To || "", renameBlock: plans[n].Block || "", state: "", detail: "" });
  });
  if (state.section === "rename") render();
}

// movePath: a game took another name, from from to to; it is at the new one in every list that has it, and among the
// .p5z the Console section was given
function movePath(from, to) {
  for (const list of Object.values(state.lists)) {
    for (const other of list) {
      if (pathKey(other.path) !== pathKey(from)) continue;
      other.path = to;
      if (other.game) other.game = Object.assign({}, other.game, { Path: to });
    }
  }
  state.others = state.others.map(path => (pathKey(path) === pathKey(from) ? to : path));
}

// renameAll names the games of Rename as shown; a name taken, a file in use or a game that cannot
// be read is skipped and said
async function renameAll() {
  const rows = state.lists.rename.filter(row => row.game && row.renameTo && !row.renameBlock);
  if (!rows.length || running()) { toast(t("renameNone")); return; }
  // the PC stays on for it
  if (state.shutdownAt) keepOn();
  state.busy = true;
  render();
  try {
    const results = await go.call("Rename", rows.map(itemOf));
    let renamed = 0;
    results.forEach((result, n) => {
      const row = rows[n];
      if (result.State === "ok") {
        renamed++;
        movePath(result.From, result.To);
      }
      Object.assign(row, { state: result.State, detail: result.State === "ok" ? "" : result.Detail });
    });
    toast(t("renamed")(renamed));
  } catch (error) {
    toast(message(error));
  } finally {
    state.busy = false;
    render();
  }
}

// closing the window while a queue runs, asked by the window: the game at work is cancelled and
// the window closes, or it goes on
function askClose() {
  const dialog = $("close-dialog");
  if (dialog.open) return;
  // a paused queue cannot be resumed once MaxPack closes: it says so
  $("close-title-text").textContent = t(state.paused ? "closeTitlePaused" : "closeTitle");
  $("close-text").textContent = t(state.paused ? "closeTextPaused" : "closeText");
  ask(dialog).then(answer => { if (answer === "close") go.call("ConfirmClose").catch(error => toast(message(error))); });
}
// the words of the question the window asks with the dialog of the system when the page cannot
// ask, in the language of the page
function tellCloseTexts() {
  go.call("TellLanguage", state.lang).catch(() => { });
  go.call("CloseTexts", t("closeQuestion"), t("closeYes"), t("closeNo")).catch(() => { });
}

// ---- the keyboard -------------------------------------------------------------------------------------

// the sections Ctrl+1 to Ctrl+4 open, in the order of the menu (Compare, which has no list, is left out)
const sectionKeys = ["convert", "verify", "details", "rename"];
const mac = platform => /mac/i.test(platform || "");

// shortcutOf is what a key pressed does: "addFiles" (Ctrl+O), "addFolder" (Ctrl+Shift+O), "start"
// (Ctrl+Enter), "cancel" (Esc), "pause" (Ctrl+P), "find" (Ctrl+F), "section:<name>" (Ctrl+1 to Ctrl+4), "menu" (the
// Menu key or Shift+F10: the menu of the row with the focus), or "" for
// nothing; ⌘ does what Ctrl does (macOS). The digits go by the key's place, whatever the keyboard writes there, and
// so do O, P and F on a layout without Latin letters
function shortcutOf(event) {
  const ctrl = event.ctrlKey || event.metaKey;
  if (event.key === "Escape") return ctrl || event.shiftKey || event.altKey ? "" : "cancel";
  if (event.key === "ContextMenu" || (event.key === "F10" && event.shiftKey)) return ctrl || event.altKey ? "" : "menu";
  if (!ctrl || event.altKey) return "";
  // the letter printed on the key (AZERTY, Dvorak); with a layout that writes no Latin letters (Russian,
  // Arabic), the letter of the key's place
  let key = String(event.key || "").toLowerCase();
  if (!/^[a-z]$/.test(key)) key = ((/^Key([A-Z])$/.exec(event.code || "") || [])[1] || key).toLowerCase();
  if (key === "o") return event.shiftKey ? "addFolder" : "addFiles";
  if (event.shiftKey) return "";
  if (event.key === "Enter") return "start";
  if (key === "p") return "pause";
  if (key === "f") return "find";
  const digit = /^Digit([1-4])$/.exec(event.code || "") || (!event.code && /^([1-4])$/.exec(key));
  return digit ? "section:" + sectionKeys[Number(digit[1]) - 1] : "";
}

// the shortcuts as Settings › Keyboard lists them: [keys, what they do], with ⌘ on macOS
function keyRows(platform) {
  const m = mac(platform);
  const k = (key, shift) => (m ? (shift ? "⇧" : "") + "⌘" + (key === "Enter" ? "↩" : key) : "Ctrl+" + (shift ? "Shift+" : "") + key);
  return [[k("O"), t("addFiles")], [k("O", true), t("addFolder")], [k("Enter"), t("keyStart")], ["Esc", t("keyCancel")],
    [k("P"), t("keyPause")], [k("F"), t("keyFind")], [k("1") + " … " + k("4"), t("keySections")]];
}
function paintKeys() {
  const list = $("keys-list");
  list.replaceChildren(...keyRows(navigator.platform).flatMap(([keys, text]) => {
    const term = document.createElement("dt"), kbd = document.createElement("kbd"), what = document.createElement("dd");
    kbd.textContent = keys;
    term.append(kbd);
    what.textContent = text;
    return [term, what];
  }));
}

// a key pressed anywhere: the open menu of a row takes the keys pressed in it first (a key from elsewhere closes it);
// nothing while a dialog is open (it has its own keys), and neither Esc nor the menu of a row while typing
function onKey(event) {
  if (rowMenu.row) {
    if (inRowMenu(event.target)) { if (menuKey(event)) return; }
    // Esc closes the menu wherever the focus went (a click on its padding or a disabled item): never the queue's cancel
    else if (event.key === "Escape") { closeRowMenu(true); event.preventDefault(); return; }
    else closeRowMenu(false);
  }
  // Esc on an open help popup closes it, as the menu of a row: never the queue's cancel
  if (helpOpen && event.key === "Escape") { hideHelp(); event.preventDefault(); return; }
  const action = shortcutOf(event);
  if (!action || document.querySelector("dialog[open]")) return;
  // typing: a field that takes text (a checkbox, a radio, a range or a switch takes none, and Esc works there)
  const target = event.target || {};
  const typing = /^(TEXTAREA|SELECT)$/.test(target.tagName || "") || !!target.isContentEditable
    || (target.tagName === "INPUT" && !/^(checkbox|radio|range|button|submit|reset|color|file)$/i.test(target.type || ""));
  if (action === "cancel" && (typing || !running())) return;
  if (action === "menu") {
    const row = typing ? undefined : rowOfTarget(target);
    if (!row) return;
    event.preventDefault();
    openRowMenu(row, null);
    Object.assign(keyMenu, { row, at: Date.now() });
    return;
  }
  const works = state.section !== "settings" && state.section !== "history" && state.section !== "saves";
  if (action === "addFiles" || action === "addFolder") {
    // the Console section's .p5z are its library folder's and the ones sent to it
    if (!works || state.section === "console" || !go.has()) return;
    event.preventDefault();
    // Compare has no list: what is chosen fills its slots (a folder gives the .p5z in it)
    if (state.section === "compare") {
      go.call(action === "addFiles" ? "ChooseFiles" : "ChooseFolder", "compare")
        .then(paths => go.call("Expand", paths || [], "compare")).then(p5z => compareTake(p5z), error => toast(message(error)));
      return;
    }
    go.call(action === "addFiles" ? "ChooseFiles" : "ChooseFolder", state.section).then(paths => addPaths(state.section, paths), error => toast(message(error)));
    return;
  }
  // Ctrl+F gives the focus to the find box, in a list section with rows (where the box shows), or in History with works
  if (action === "find") {
    if (state.section === "history" && state.history.length) { event.preventDefault(); $("history-find").focus(); return; }
    if (!sectionKeys.includes(state.section) || !(state.lists[state.section] || []).length) return;
    event.preventDefault();
    $("list-find").focus();
    return;
  }
  event.preventDefault();
  if (action === "start") { if (works && !$("start").hidden && !$("start").disabled) $("start").click(); return; }
  if (action === "cancel") { askCancel(); return; }
  if (action === "pause") { togglePause(); return; }
  setSection(action.slice("section:".length));
}

// cancelQueue stops the queue running (Cancel, or Esc once asked)
function cancelQueue() {
  if (!running() || state.cancelling) return;
  state.cancelling = true;
  // Cancel of a send takes back the sends that wait behind it too: none starts once it ends
  if (state.job.section === "console") {
    for (const row of state.lists.console) if (row.sendWait) withdrawSend(row);
    render();
  }
  paintStart();
  paintSummary();
  go.call("Cancel").catch(error => toast(message(error)));
}
// Esc asks first: the game at work stops and what it half made goes
async function askCancel() {
  if (!running() || state.cancelling) return;
  if (await ask($("cancel-dialog")) === "cancel-queue") cancelQueue();
}

// ---- the end of a queue, told while the window is not in front ---------------------------------------

// the short sound of the end, made here (two soft notes) for where the notice of the system makes none:
// the window asks for it (job:chime). The sound can only start once the page was touched (the browser's rule)
let audio = null;
function chime() {
  try {
    const Context = window.AudioContext || window.webkitAudioContext;
    if (!Context) return;
    audio = audio || new Context();
    if (audio.state === "suspended") audio.resume();
    const now = audio.currentTime;
    for (const [at, frequency] of [[0, 880], [0.14, 1318.5]]) {
      const tone = audio.createOscillator(), gain = audio.createGain();
      tone.type = "sine";
      tone.frequency.value = frequency;
      gain.gain.setValueAtTime(0.0001, now + at);
      gain.gain.exponentialRampToValueAtTime(0.18, now + at + 0.02);
      gain.gain.exponentialRampToValueAtTime(0.0001, now + at + 0.4);
      tone.connect(gain).connect(audio.destination);
      tone.start(now + at);
      tone.stop(now + at + 0.45);
    }
  } catch { }
}
// the sound is readied by the first touch of the page, so it can play later with the window behind
function readySound() {
  try {
    const Context = window.AudioContext || window.webkitAudioContext;
    if (Context && !audio) audio = new Context();
  } catch { }
}
// the window is told whether it is in front, for the notice of the end
function tellFront() {
  go.call("TellFront", !!(document.hasFocus && document.hasFocus()) && document.visibilityState !== "hidden").catch(() => { });
}

// ---- dropping files ----------------------------------------------------------------------------

// the layer over the window while files are dragged over it, as in NXPress: it goes with the
// drop, also when the system takes the drop and the page gets neither a drop nor a leave, and
// with the mouse moving on it, as no drag goes on then. Nothing dragged over the window is
// taken by its browser (it would open the file).
let dragging = 0;
function showDrop(show) {
  if (!show) dragging = 0;
  $("drop-overlay").hidden = !show;
}
function watchDrops() {
  const keepFromBrowser = event => event.preventDefault();
  window.addEventListener("dragover", keepFromBrowser, true);
  window.addEventListener("drop", keepFromBrowser, true);
  window.addEventListener("dragenter", event => {
    if (!event.dataTransfer || ![...event.dataTransfer.types].includes("Files")) return;
    dragging++;
    showDrop(true);
  });
  window.addEventListener("dragleave", () => { dragging = Math.max(0, dragging - 1); if (!dragging) showDrop(false); });
  window.addEventListener("drop", () => showDrop(false));
  $("drop-overlay").addEventListener("mousemove", () => showDrop(false));
}

// ---- Compare: two versions of a game -------------------------------------------------------------

// The Compare section: two .p5z of a game, Before and After, one button, and what changed in plain words; the list
// of the files is folded under Advanced options. The engine reads only their indexes (compare --json): it takes
// seconds and writes nothing. A slot is { path, game, error } while it is read and once it is.
const comparing = { before: null, after: null, result: null, busy: false, filter: "all", find: "" };
const canCompareP5z = () => !!(state.setup && state.setup.canCompare);
// the most files the list paints: the rest is counted, and Copy the list copies them all
const compareShownMax = 500;
const countText = n => new Intl.NumberFormat(languageInfo(state.lang)[2] || state.lang).format(Number(n) || 0);
const slotOf = which => (which === "before" ? comparing.before : comparing.after);
// the order the versions give: the older one goes Before (unknown or equal versions keep the order given)
const olderFirst = () => {
  const a = comparing.before, b = comparing.after;
  const va = a && a.game && a.game.Version, vb = b && b.game && b.game.Version;
  if (va && vb && va > vb) [comparing.before, comparing.after] = [b, a];
};
const comparable = () => !!(comparing.before && comparing.after && comparing.before.game && comparing.after.game
  && pathKey(comparing.before.path) !== pathKey(comparing.after.path));

// puts the .p5z at path in a slot ("before" or "after"), reads what it is, then keeps the older one Before
async function compareSet(which, path, game) {
  const slot = { path, game: game || null, error: "" };
  comparing[which] = slot;
  comparing.result = null;
  paintCompare();
  if (!slot.game) {
    try { slot.game = await go.call("Describe", path); } catch (error) { slot.error = message(error) || t("detail_cannot_read"); }
  }
  // a slot given another .p5z meanwhile keeps that one
  if (comparing.before !== slot && comparing.after !== slot) return;
  olderFirst();
  paintCompare();
}
// paths given to Compare (dropped, or chosen): two fill both slots; one goes to the first empty slot, else After
async function compareTake(paths) {
  const p5z = (paths || []).filter(p => /\.p5z$/i.test(p));
  if (!p5z.length) return false;
  if (p5z.length >= 2) {
    comparing.after = null;
    await Promise.all([compareSet("before", p5z[0]), compareSet("after", p5z[1])]);
  } else await compareSet(!comparing.before ? "before" : "after", p5z[0]);
  return true;
}
async function compareChoose(which) {
  const paths = await go.call("ChooseFiles", "compare").catch(error => { toast(message(error)); return []; });
  // two chosen at once fill both slots
  if (paths && paths.length >= 2) await compareTake(paths);
  else if (paths && paths.length) await compareSet(which, paths[0]);
}
async function compareRun() {
  if (!comparable() || comparing.busy) return;
  const before = comparing.before, after = comparing.after;
  comparing.busy = true;
  comparing.result = null;
  comparing.filter = "all";
  paintCompare();
  let result;
  try {
    result = await go.call("Compare", before.path, after.path);
  } catch (error) {
    result = { ok: false, error: "", message: message(error) };
  }
  comparing.busy = false;
  // a slot changed meanwhile: the answer is of two others, and is let go
  if (comparing.before === before && comparing.after === after) comparing.result = Object.assign(result || {}, { before: before.path, after: after.path });
  paintCompare();
}
// From the card of a .p5z in Details: Compare opens with it Before, and After to choose
function compareFromDetails(row) {
  comparing.after = null;
  setSection("compare");
  return compareSet("before", row.path, row.game);
}

// what the result says, in plain words: { tone: "ok" | "info" | "bad" | "warn", head, line, counts, extra: [lines],
// verify: the .p5z to verify (one that cannot be read) }
function compareView(result) {
  if (!result) return null;
  if (!result.ok) {
    if (result.error === "other_game") return { tone: "bad", head: t("compareOtherGame"), line: t("compareOtherGameLine"), extra: [] };
    // the file it is about, as it was when compared
    const path = result.which === 1 ? result.before : result.which === 2 ? result.after : "";
    const line = result.which === 1 ? t("compareUnreadableBefore") : result.which === 2 ? t("compareUnreadableAfter") : String(result.message || "");
    return { tone: "warn", head: t("compareUnreadable"), line, extra: [], verify: path || "" };
  }
  const changed = (Number(result.new_files) || 0) + (Number(result.changed_files) || 0) + (Number(result.removed_files) || 0);
  const extra = [];
  const dlcAdded = (result.dlc && result.dlc.added || []).length, dlcRemoved = (result.dlc && result.dlc.removed || []).length;
  if (dlcAdded) extra.push(t("compareDlcAdded")(dlcAdded));
  if (dlcRemoved) extra.push(t("compareDlcRemoved")(dlcRemoved));
  if (!changed) return { tone: "ok", head: t("compareSame"), line: t("compareSameLine")(countText(result.same_files)), extra };
  const from = result.old_version, to = result.new_version;
  const bytes = size(Number(result.update_bytes) || 0);
  extra.unshift(from && to && from !== to ? t("compareUpdateSize")(from, to, bytes) : t("compareUpdateSizeSame")(bytes));
  if (result.mostly_changed) extra.push(t("compareMostly"));
  return {
    tone: "info",
    head: to && to !== from ? t("compareChanged")(to, countText(changed), changed) : t("compareChangedNone")(countText(changed), changed),
    line: t("compareRest")(countText(result.same_files), Number(result.same_files) || 0),
    counts: [["new", result.new_files], ["changed", result.changed_files], ["removed", result.removed_files]].map(([kind, n]) => [kind, Number(n) || 0]),
    extra,
  };
}
// the files of the result that the filter and the find of Advanced options show
function compareFilesShown() {
  const files = (comparing.result && comparing.result.ok && comparing.result.files) || [];
  const words = folded(comparing.find).split(/\s+/).filter(Boolean);
  return files.filter(f => (comparing.filter === "all" || f.status === comparing.filter) && hasWords(words, f.path));
}
const compareStatusText = status => t({ new: "compareStatusNew", changed: "compareStatusChanged", removed: "compareStatusRemoved" }[status] || "compareStatusChanged");
// the list as text, for an issue: a line per file that differs (the filter and find applied)
function compareListText() {
  const r = comparing.result;
  if (!r || !r.ok) return "";
  const head = [(r.name || r.title_id) + " " + (r.old_version || "") + " → " + (r.new_version || ""),
    t("compareCountsLine")(r.new_files, r.changed_files, r.removed_files)];
  const lines = compareFilesShown().map(f => compareStatusText(f.status) + "\t" + f.path + "\t"
    + (f.status === "new" ? "—" : size(f.old_size)) + "\t" + (f.status === "removed" ? "—" : size(f.new_size)));
  return head.concat(lines).join("\n");
}
function compareCopy() {
  const text = compareListText();
  if (text) go.call("CopyText", text).then(() => toast(t("compareCopied")), error => toast(message(error)));
}

function paintCompareSlot(which) {
  const slot = slotOf(which), id = "cmp-" + which, game = slot && slot.game;
  $(id + "-empty").hidden = !!slot;
  $(id + "-filled").hidden = !slot;
  $(id).classList.toggle("filled", !!slot);
  $(id).classList.toggle("bad", !!(slot && slot.error));
  if (!slot) return;
  const icon = $(id + "-icon");
  icon.hidden = !(game && game.Icon);
  if (!icon.hidden && icon.shownIcon !== game.Icon) { icon.src = game.Icon; icon.shownIcon = game.Icon; }
  $(id + "-cover").hidden = !icon.hidden;
  $(id + "-name").textContent = game ? game.Name : baseName(slot.path);
  $(id + "-version").hidden = !(game && game.Version);
  $(id + "-version").textContent = game && game.Version ? t("compareVersion")(game.Version) : "";
  $(id + "-size").textContent = slot.error ? slot.error : game ? size(onDisk(game)) : t("reading");
  $(id).title = slot.path;
}
function paintCompare() {
  if (state.section !== "compare") return;
  paintCompareSlot("before");
  paintCompareSlot("after");
  const same = !!(comparing.before && comparing.after && pathKey(comparing.before.path) === pathKey(comparing.after.path));
  const run = $("cmp-run");
  run.disabled = !comparable() || comparing.busy || !go.has();
  run.textContent = comparing.busy ? t("compareRunning") : t("compareRun");
  $("cmp-hint").hidden = !same;
  $("cmp-hint").textContent = same ? t("compareSameFile") : "";
  const view = compareView(comparing.result), box = $("cmp-result");
  box.hidden = !view;
  if (!view) return;
  box.className = "cmp-result " + view.tone;
  $("cmp-head").textContent = view.head;
  $("cmp-line").textContent = view.line;
  $("cmp-counts").hidden = !view.counts;
  for (const [kind, n] of view.counts || []) {
    $("cmp-n-" + kind).textContent = countText(n);
    $("cmp-l-" + kind).textContent = t("compareCount_" + kind)(n);
  }
  $("cmp-extra").replaceChildren(...view.extra.map(text => { const p = document.createElement("p"); p.textContent = text; return p; }));
  $("cmp-verify").hidden = !view.verify;
  $("cmp-adv").hidden = !(comparing.result && comparing.result.ok && (comparing.result.files || []).length);
  if ($("cmp-adv").hidden) return;
  for (const button of document.querySelectorAll("#cmp-filters button[data-filter]")) {
    const on = button.dataset.filter === comparing.filter;
    button.classList.toggle("on", on);
    button.setAttribute("aria-pressed", on ? "true" : "false");
  }
  const shown = compareFilesShown();
  $("cmp-files").replaceChildren(...shown.slice(0, compareShownMax).map(f => {
    const tr = document.createElement("tr"), cells = [compareStatusText(f.status), f.path,
      f.status === "new" ? "—" : size(f.old_size), f.status === "removed" ? "—" : size(f.new_size)];
    for (const [n, text] of cells.entries()) {
      const td = document.createElement("td");
      if (n === 0) {
        const tag = document.createElement("span");
        tag.className = "cmp-tag " + f.status;
        tag.textContent = text;
        td.append(tag);
      } else td.textContent = n === 1 ? ltr(text) : text;
      tr.append(td);
    }
    return tr;
  }));
  $("cmp-more").hidden = shown.length <= compareShownMax;
  $("cmp-more").textContent = shown.length > compareShownMax ? t("compareMore")(countText(shown.length - compareShownMax)) : "";
}
function wireCompare() {
  for (const which of ["before", "after"]) {
    $("cmp-" + which + "-empty").addEventListener("click", () => compareChoose(which));
    $("cmp-" + which + "-change").addEventListener("click", () => compareChoose(which));
  }
  $("cmp-run").addEventListener("click", compareRun);
  $("cmp-copy").addEventListener("click", compareCopy);
  $("cmp-verify").addEventListener("click", () => {
    const view = compareView(comparing.result);
    if (!view || !view.verify) return;
    resetView("verify");
    addPaths("verify", [view.verify]);
    setSection("verify");
  });
  $("cmp-find").addEventListener("input", event => { comparing.find = event.target.value; paintCompare(); });
  for (const button of document.querySelectorAll("#cmp-filters button[data-filter]"))
    button.addEventListener("click", () => { comparing.filter = button.dataset.filter; paintCompare(); });
}

// ---- Verify: one verdict for each game, in plain words ----------------------------------------------

// What Verify found of a game, said as one word and one line: { tone: "ok" | "bad" | "warn" | "none", head, line };
// null while it was not checked, or when it could not be (the note says why). The lines it said before (complete,
// repair data) go under Advanced options. An image of another tool is never run: its row is skipped (not_maxpack).
function verdictOf(row) {
  if (row.section !== "verify" || !row.game || row.error || !["ok", "error", "skipped"].includes(row.state)) return null;
  if (row.state === "ok") {
    const c = row.game.Completeness;
    // against the dump tool's list it proves only that the copy had what the tool wrote: its line says what it lacked
    if (fromDumpTool(c) && copyProblems(c).length) return { tone: "warn", head: t("verdictIncomplete"), line: completeLineText(row) };
    const missing = fromDumpTool(c) ? 0 : missingOf(row.game);
    return missing > 0 ? { tone: "warn", head: t("verdictIncomplete"), line: t("verdictIncompleteLine")(missing) }
      : { tone: "ok", head: t("verdictOk"), line: t("verdictOkLine") };
  }
  if (hasPart(row.detail, "not_maxpack")) return { tone: "none", head: t("verdictCannot"), line: t("verdictNotMaxpack") };
  if (row.state === "skipped") return null;
  const parts = String(row.detail || "").split("; ");
  // a .p5z whose header, footer or index does not read ends with "io": it is damaged as much as one with bad files
  const damaged = parts.some(part => /^files_bad:\d+$/.test(part) || /^repair_not_possible/.test(part) || part === "invalid"
    || (part === "io" && row.game.Kind === "p5z"));
  if (!damaged) return null;
  if (canRepair(row) && hasPar2()) return { tone: "bad", head: t("verdictRepairable"), line: t("verdictRepairableLine") };
  const tooMuch = parts.some(part => /^repair_not_possible/.test(part));
  return { tone: "bad", head: t("verdictDamaged"), line: t(tooMuch ? "verdictTooMuch" : "verdictNoRepair") };
}
function paintVerdict(row) {
  const tr = row.tr, verdict = verdictOf(row), box = tr.querySelector(".verdict");
  box.hidden = !verdict;
  if (verdict) {
    box.className = "verdict " + verdict.tone;
    box.querySelector(".verdict-head").textContent = verdict.head;
    box.querySelector(".verdict-line").textContent = verdict.line;
  }
  // the technical lines of Verify (complete, repair data) are folded once there is one of them
  const adv = tr.querySelector(".row-adv"), lines = [tr.querySelector(".complete-line"), tr.querySelector(".repair-line")];
  adv.hidden = row.section !== "verify" || lines.every(line => line.hidden);
  adv.querySelector("summary").textContent = t("savesAdvanced");
}

// ---- start -----------------------------------------------------------------------------------------

function wire() {
  wireCompare();
  for (const button of document.querySelectorAll("nav button[data-section]")) button.addEventListener("click", () => setSection(button.dataset.section));
  const chooseFiles = () => go.call("ChooseFiles", state.section).then(paths => addPaths(state.section, paths), error => toast(message(error)));
  const chooseFolder = () => go.call("ChooseFolder", state.section).then(paths => addPaths(state.section, paths), error => toast(message(error)));
  $("add-files").addEventListener("click", chooseFiles);
  $("empty-files").addEventListener("click", chooseFiles);
  $("add-folder").addEventListener("click", chooseFolder);
  $("empty-folder").addEventListener("click", chooseFolder);
  $("clear").addEventListener("click", clearList);
  $("list-find").addEventListener("input", findTyped);
  $("list-find").addEventListener("keydown", findKey);
  $("list-filter").addEventListener("change", filterChosen);
  $("list-show-all").addEventListener("click", showAll);
  for (const th of sortHeads()) th.querySelector("button").addEventListener("click", () => sortBy(th.dataset.sort));
  $("start").addEventListener("click", () => (state.section === "rename" ? renameAll() : state.section === "console" ? sendMarked() : startQueue()));
  // When done: Close open programs shows for Shut down; a choice changed during the count starts it again, and Do
  // nothing keeps the PC on. The banner leaves a dialog that closes
  $("when-done").addEventListener("change", whenDoneChanged);
  $("shutdown-force").addEventListener("change", whenDoneChanged);
  $("shutdown-cancel").addEventListener("click", keepOnChosen);
  document.addEventListener("close", onDialogClosed, true);
  $("estimate").addEventListener("click", estimateAll);
  // the Console section: the box that connects to the console, the library folder, and the drive to send to
  $("console-update-go").addEventListener("click", updateConsole);
  $("pkgq-add").addEventListener("click", pkgqAddClick);
  $("pkgq-go").addEventListener("click", pkgqGo);
  $("pkgq-install").addEventListener("click", pkgqInstall);
  $("pkgq-cancel").addEventListener("click", () => go.call("PkgQueueCancel").catch(() => {}));
  $("pkgq-clear").addEventListener("click", pkgqClear);
  $("console-change").addEventListener("click", () => {
    Object.assign(state.connect, { open: true, filled: false, text: "", tone: "" });
    render();
    $("connect-ip").focus();
  });
  $("connect-cancel").addEventListener("click", () => { Object.assign(state.connect, { open: false, text: "", tone: "" }); render(); });
  $("connect-save").addEventListener("click", saveConsole);
  $("connect-find").addEventListener("click", findConsoles);
  for (const id of ["connect-ip", "connect-code"]) $(id).addEventListener("keydown", event => { if (event.key === "Enter") { event.preventDefault(); saveConsole(); } });
  $("library-reread").addEventListener("click", () => loadLibrary(true));
  $("library-choose").addEventListener("click", chooseLibrary);
  $("library-ask-choose").addEventListener("click", chooseLibrary);
  $("library-use").addEventListener("click", useLastDest);
  $("console-drive").addEventListener("change", () => { state.driveChoice = $("console-drive").value; paintStart(); });
  // the repair data: Convert gives it to each .p5z, .exfat or .ffpkg it packs when ticked (5 % the first time), as Settings
  // keeps it; Verify adds it to the .p5z of the list, or repairs the damaged ones with theirs
  $("repair-data").addEventListener("change", () => { keep({ RepairData: $("repair-data").checked }); render(); });
  $("pref-repair").addEventListener("change", () => { keep({ RepairData: $("pref-repair").checked }); render(); });
  $("add-repair").addEventListener("click", () => startQueue("protect"));
  $("repair-damaged").addEventListener("click", () => startQueue("repair"));
  $("delete-originals").addEventListener("change", () => { state.deleteOriginals = $("delete-originals").checked; render(); });
  $("history-find").addEventListener("input", historyFindTyped);
  $("history-find").addEventListener("keydown", historyFindKey);
  $("history-filter").addEventListener("change", historyFilterChosen);
  $("history-open-all").addEventListener("click", historyOpenAll);
  $("history-close-all").addEventListener("click", historyCloseAll);
  $("history-export").addEventListener("click", exportHistory);
  $("history-text").addEventListener("click", openHistoryFile);
  $("history-clear").addEventListener("click", clearHistory);
  $("pref-history-keep").addEventListener("change", historyKeepChosen);
  $("pref-low").addEventListener("change", () => keep({ LowPriority: $("pref-low").checked }));
  $("pref-end-notice").addEventListener("change", () => keep({ QuietEnd: !$("pref-end-notice").checked }));
  // covers from the store: the games asked once already are asked again once it is on
  $("pref-store-covers").addEventListener("change", async () => {
    await keep({ StoreCovers: $("pref-store-covers").checked });
    saves.coverAsked.clear();
    if (saves.view) paintSaves();
  });
  // new versions: looked for once it is turned on (and kept), and taken with Update
  $("pref-update").addEventListener("change", async () => {
    const on = $("pref-update").checked;
    await keep({ UpdateCheck: on });
    paintUpdate();
    if (on) checkUpdate();
  });
  $("update-go").addEventListener("click", runUpdate);
  // the passcode of PS5 packages: kept once it is one (or empty, the default); the packages that
  // needed another one are read again with it
  $("pref-passcode").addEventListener("input", () => { $("passcode-bad").hidden = validPasscode($("pref-passcode").value.trim()); });
  $("pref-passcode").addEventListener("change", () => {
    const passcode = $("pref-passcode").value.trim();
    $("passcode-bad").hidden = validPasscode(passcode);
    if (!validPasscode(passcode) || passcode === (state.settings.Passcode || "")) return;
    const kept = keep({ Passcode: passcode });
    const again = Object.values(state.lists).flat().filter(row => row.section !== "console" && row.error && /--passcode/.test(row.error));
    for (const row of again) Object.assign(row, { error: "", game: null });
    paintRows(again);
    for (const row of again) describe(row);
    // the library is read again with it once it is kept (the window reads each .p5z again for a new passcode)
    if (state.lists.console.some(row => row.error && /--passcode/.test(row.error))) kept.then(() => loadLibrary());
  });
  // the console's address and code: kept once each one is one (or empty, none)
  for (const [id, bad, valid, key] of [["pref-console-ip", "console-ip-bad", validConsoleIp, "ConsoleIP"], ["pref-console-code", "console-code-bad", validConsoleCode, "ConsoleCode"]]) {
    const ok = value => value === "" || valid(value);
    $(id).addEventListener("input", () => { $(bad).hidden = ok($(id).value.trim()); });
    $(id).addEventListener("change", () => {
      const value = $(id).value.trim();
      $(bad).hidden = ok(value);
      if (ok(value) && value !== (state.settings[key] || "")) keep({ [key]: value });
    });
  }
  // the watched folder: chosen (and turned on), turned on and off, and whether what it makes goes to the console
  $("pref-watch-choose").addEventListener("click", () => go.call("ChooseWatchFolder").then(path => {
    if (path) { keep({ WatchFolder: path }); state.watch.error = ""; render(); }
  }, error => toast(message(error))));
  $("pref-watch").addEventListener("change", toggleWatch);
  $("pref-watch-send").addEventListener("change", () => keep({ WatchSend: $("pref-watch-send").checked }));
  $("pref-watch-existing").addEventListener("click", takeExisting);
  // the end card of Convert sends what it made
  $("done-send").addEventListener("click", () => { const job = state.job; $("done-dialog").close(); sendMade(job); });
  // what dump tools leave behind goes, unless Settings keeps it; the cards of Details say it
  $("pref-leftovers").addEventListener("change", () => { keep({ KeepLeftovers: !$("pref-leftovers").checked }); render(); });
  $("pref-delete").addEventListener("change", () => { keep({ DeleteOriginals: $("pref-delete").checked }); state.deleteOriginals = $("pref-delete").checked; render(); });
  $("pref-forgood").addEventListener("change", () => { keep({ DeletePermanently: $("pref-forgood").checked }); render(); });
  // a template of one's own is kept once it is one; meanwhile the preview says what it gives
  $("template").addEventListener("input", () => previewNames($("template").value));
  $("template").addEventListener("change", async () => {
    const template = $("template").value.trim();
    const preview = await previewNames(template);
    if (preview && !preview.Error) setTemplate(template);
  });
  $("rename-settings").addEventListener("click", () => setSection("settings"));
  // Compare the levels: the first game of Convert that can be, or the one whose link was clicked
  $("compare-levels").addEventListener("click", () => {
    const row = state.lists.convert.find(canCompare);
    if (row) compareLevels(row); else toast(t("compareNeedsGame"));
  });
  $("pref-measure").addEventListener("click", measurePC);
  $("pref-threads-all").addEventListener("click", () => { keep({ Threads: 0 }); render(); });
  for (const [id, place] of explorerPlaces) $("pref-" + id).addEventListener("change", () => setExplorer(place, $("pref-" + id).checked));
  for (const name of ["levels", "measure"]) {
    $(name + "-cancel").addEventListener("click", cancelTool);
    $(name + "-dialog").addEventListener("close", cancelTool);
  }
  $("pref-report").addEventListener("click", () => copyReport([], ""));
  $("done-report").addEventListener("click", () => { const job = state.job; if (job) copyReport(inQueue(job), job.section, job.mode); });
  $("link-bug").addEventListener("click", () => go.call("OpenLink", "bug").catch(error => toast(message(error))));
  $("link-game").addEventListener("click", () => go.call("OpenLink", "game").catch(error => toast(message(error))));
  $("pause").addEventListener("click", togglePause);
  $("cancel").addEventListener("click", cancelQueue);
  document.addEventListener("keydown", onKey);
  // the menu of a row closes with a click outside it, and when the page scrolls, the window changes size or loses the
  // focus; the browser's own menu never opens on it
  document.addEventListener("pointerdown", event => { if (rowMenu.row && !$("row-menu").contains(event.target)) closeRowMenu(false); }, true);
  document.addEventListener("scroll", event => { if (rowMenu.row && event.target !== $("row-menu")) closeRowMenu(false); }, true);
  window.addEventListener("resize", () => closeRowMenu(false));
  window.addEventListener("blur", () => closeRowMenu("opener"));
  $("row-menu").addEventListener("contextmenu", event => event.preventDefault());
  // a click on the menu's padding, a separator or a disabled item leaves the focus on its item
  $("row-menu").addEventListener("mousedown", event => event.preventDefault());
  for (const kind of ["pointerdown", "keydown"]) window.addEventListener(kind, readySound, { once: true });
  for (const kind of ["focus", "blur"]) window.addEventListener(kind, tellFront);
  document.addEventListener("visibilitychange", tellFront);
  wireHelp();
  for (const input of document.querySelectorAll('input[name="convert-all"]')) input.addEventListener("change", () => convertAllTo(input.value));
  for (const input of document.querySelectorAll('input[name="packed-games"]')) input.addEventListener("change", () => { keep({ KeepPacks: input.value === "keep" }); render(); });
  $("level").addEventListener("input", () => paintLevel($("level").value));
  $("level").addEventListener("change", () => { keep({ Level: Number($("level").value) }); paintLevel($("level").value); });
  for (const button of document.querySelectorAll("button[data-level]")) button.addEventListener("click", () => { keep({ Level: Number(button.dataset.level) }); paintLevel(button.dataset.level); });
  $("choose-dest").addEventListener("click", chooseDest);
  $("choose-runtime").addEventListener("click", chooseRuntime);
  $("pref-runtime-choose").addEventListener("click", chooseRuntime);
  $("pref-runtime-clear").addEventListener("click", () => { keep({ Runtime: "" }); state.askedRuntime = false; render(); });
  // "System" (the language is the one of the system again) and the languages of i18n/, each by its
  // own name, whatever the language of the window is
  $("languages").replaceChildren(...[["", ""], ...languages].map(([code, name]) => {
    const button = document.createElement("button");
    button.setAttribute("role", "radio");
    button.dataset.lang = code;
    if (code) button.textContent = name; else button.dataset.t = "themeSystem";
    if (code) button.lang = languageInfo(code)[2] || code;
    button.addEventListener("click", () => { keep({ Lang: code }); state.lang = chooseLanguage(code); tellCloseTexts(); relabelMenu(); render(); });
    return button;
  }));
  for (const button of document.querySelectorAll("button[data-theme]")) button.addEventListener("click", () => { keep({ Theme: button.dataset.theme }); applyTheme(); render(); });
  watchDrops();
  window.addEventListener("resize", placeNavHighlight);
}

async function main() {
  wire();
  render();
  if (!go.has()) { banner(t("noWindow")); return; }
  // the files of the window come by "files:add" once it was asked for what came before: the
  // event is listened to first, so none is lost between the two
  go.on("files:add", addSent);
  go.on("pkgqueue:progress", pkgqProgress);
  go.on("job:item", onItem);
  setupSaves();
  go.on("job:progress", onProgress);
  go.on("job:done", onDone);
  go.on("job:paused", onPaused);
  go.on("shutdown:failed", onShutdownFailed);
  go.on("shutdown:cancelled", onShutdownCancelled);
  go.on("job:chime", chime);
  go.on("close:ask", askClose);
  go.on("tool:progress", onToolProgress);
  go.on("tool:level", onToolLevel);
  go.on("estimate:row", onEstimateRow);
  go.on("tool:trial", onToolTrial);
  go.on("watch:found", onWatchFound);
  go.on("discard:waiting", onDiscardWaiting);
  go.on("watch:skipped", event => { for (const path of (event && event.paths) || []) toast(t("watchSkipped")(baseName(path))); });
  go.on("watch:status", status => {
    const before = Number(state.watch.existing) || 0;
    state.watch = status || { folder: "", error: "", existing: 0 };
    // what was there when it was turned on is said once, and offered in Settings
    if (Number(state.watch.existing) > 0 && !before) toast(t("watchExistingToast")(Number(state.watch.existing)));
    if (state.section === "settings") paintSettings();
  });
  go.onDrop((x, y, paths) => dropped(paths));
  try {
    state.setup = await go.call("Setup");
    state.settings = Object.assign({}, defaults, await go.call("GetSettings"));
  } catch (error) {
    banner(message(error));
  }
  state.lang = chooseLanguage(state.settings.Lang);
  state.deleteOriginals = !!state.settings.DeleteOriginals;
  state.convertAll = savedMode();
  tellCloseTexts();
  tellFront();
  applyTheme();
  const setup = state.setup;
  banner(setup && setup.coreError ? (setup.coreOtherVersion ? coreText(setup) : t("coreMissing") + " " + setup.coreError) : "");
  render();
  addSent(await go.call("PendingFiles").catch(() => null));
  loadExplorer();
  loadHistory();
  checkUpdate();
  offerLeftovers();
  // the watched folder, now that the page listens; what waits (no destination, no room) is tried again now and then,
  // and so are the sends that wait for the queue (after a comparison of levels or a measure, which tell no job:done)
  go.call("StartWatch").then(status => { state.watch = Object.assign({ existing: 0 }, status || state.watch); }, () => {});
  setInterval(() => { if (watchedRows().some(row => !row.state && !row.watchHeld)) watchSoon(); sendWaiting(); }, 30000);
}

// what a run cut short (a crash, a power cut) left apart is offered for deletion as MaxPack opens
async function offerLeftovers() {
  const left = await go.call("Leftovers").catch(() => null);
  if (!left || !left.length) return;
  // a repair cut short puts its .p5z back (the one that verified, else the damaged one as it was);
  // a folder that may have a copy of a .p5z that is in its place stays
  const about = item => [size(item.Size), item.Restore ? t("leftoverRestore")(ltr(item.Restore)) : "", item.Keep ? t("leftoverKeep") : ""].filter(Boolean).join(" · ");
  $("leftover-list").replaceChildren(...left.map(item => line(ltr(item.Path), about(item))));
  // an old .p5z a replace cut short set apart goes back to its name; a repair cut short has words of its own
  const swapped = item => /\.maxpack-old$/i.test(item.Path || "");
  $("leftover-swap").hidden = !left.some(item => item.Restore && swapped(item));
  $("leftover-repair").hidden = !left.some(item => (item.Restore || item.Keep) && !swapped(item));
  if (await ask($("leftover-dialog")) !== "delete") return;
  const failed = await go.call("CleanLeftovers").catch(error => [message(error)]);
  toast(failed && failed.length ? t("leftoverFailed")(failed.length) + " " + failed.join("; ") : t("leftoverDone"));
}

// ---- the Saves section (saves.go) ------------------------------------------------------------------
// The console's saves of a user, the backups it keeps, and the backups in the saves folder of this PC. The console
// makes and restores backups (its job comes in its list, asked every 2 s while the section is open); the window
// downloads and uploads them (saves:progress).

const saves = { picking: false, picked: new Set(), batch: null, history: [], view: null, user: "", drive: "internal", timer: 0, asking: false, transfer: null, busy: false, open: new Set(), icons: {}, iconAsked: new Set(),
  // the list of games: what is typed in its search, its filter, the game chosen and the tab of its detail
  query: "", filter: "all", selected: "", tab: "console", shown: null,
  // what the table of titles says of the games seen, by title id, and the title ids asked
  titles: {}, titlesAsked: new Set(),
  // the title ids whose cover was asked of MaxPack's covers (SavesCover: the ones kept, and the store's with its setting on)
  coverAsked: new Set(), iconBusy: new Set(),
  // the game whose page was painted last (its page comes in only when another one is chosen)
  painted: "" };

// a backup's name: <title id>_<save>_<user>_<date>_<x|o>.mpsave (the save may hold "_"); null for another name
function savesSlotOf(name) {
  const m = /^([A-Z]{4}\d{5})_(.+)_([0-9a-f]{8})_(\d{4})(\d\d)(\d\d)-(\d\d)(\d\d)\d\d_([xo])\.mpsave$/.exec(name || "");
  // secs: the time in the name, which is the console's clock (UTC), so it is told as the saves' own times are
  return m ? { tid: m[1], dir: m[2], uid: m[3], date: `${m[4]}-${m[5]}-${m[6]} ${m[7]}:${m[8]}`, kind: m[9],
    secs: Date.UTC(+m[4], +m[5] - 1, +m[6], +m[7], +m[8], +name.slice(-11, -9)) / 1000 } : null;
}

// what different texts begin with alike, up to its last separator if it has one ("GAME - Save auto", "GAME - Save
// manual": "GAME"); "" for fewer than two different texts (one subtitle that all the saves say names no game)
function savesCommonStart(texts) {
  const kinds = [...new Set(texts.filter(Boolean))];
  if (kinds.length < 2) return "";
  let n = kinds[0].length;
  for (const text of kinds) {
    let i = 0;
    while (i < n && i < text.length && text[i] === kinds[0][i]) i++;
    n = i;
  }
  const start = kinds[0].slice(0, n), cut = Math.max(start.lastIndexOf(" - "), start.lastIndexOf(": "), start.lastIndexOf(" | "), start.lastIndexOf(" – "));
  return (cut > 0 ? start.slice(0, cut) : start).replace(/[\s\-–—:·|/(\[]+$/, "");
}
// the name of the game tid: the console's own when it knows the game (known, by title id); else the title all its
// saves say, or what their subtitles or titles begin with alike; "" when they agree on nothing
function savesGameName(tid, list, known) {
  if (known && known.get(tid)) return known.get(tid);
  const mine = list.filter(s => s.title_id === tid);
  const mains = mine.map(s => s.main_title || ""), subs = mine.map(s => s.sub_title || "");
  if (mains.length && mains[0] && mains.every(m => m === mains[0])) return mains[0];
  for (const texts of [subs, mains]) {
    const start = savesCommonStart(texts);
    if (start.length >= 4) return start;
  }
  return "";
}
// the name of a save in its game's block: what tells it from the others (its title when that is not the game's)
function savesSaveName(s, gameName) {
  // a title that only says the save is empty ("(empty)", as some games title their unused saves) says nothing
  const said = text => (/^\s*\(?\s*empty\s*\)?\s*$/i.test(text || "") ? "" : (text || "").trim());
  const main = said(s.main_title), sub = said(s.sub_title);
  return (main && main !== gameName && !savesRelatedNames(main, gameName) ? main : sub) || s.dir;
}
const savesByName = (a, b) => (!a.name) - (!b.name) || a.name.localeCompare(b.name, undefined, { sensitivity: "base" }) || (a.tid < b.tid ? -1 : a.tid > b.tid ? 1 : 0);
// The saves of the user uid by game, each with its own backups under it (those of this user and that save, the
// newest first), and the backups of no save here apart (another user's, a save or a game that is gone, another file).
function savesGroups(list, backups, uid, known) {
  const games = new Map(), loose = [];
  for (const s of list) {
    if (!games.has(s.title_id)) games.set(s.title_id, { tid: s.title_id, name: savesGameName(s.title_id, list, known), saves: [], copies: 0 });
  }
  // a title the saves of several games say ("Saved data") names none of them: they go by their title id, the title beside it
  const times = new Map();
  for (const game of games.values()) if (game.name && !(known && known.get(game.tid))) times.set(game.name, (times.get(game.name) || 0) + 1);
  // and so does the title of a game's only save ("Preferences", "Profile"): nothing says it is the game's
  const savesOf = tid => list.filter(s => s.title_id === tid).length;
  for (const game of games.values()) {
    if (game.name && !(known && known.get(game.tid)) && (times.get(game.name) > 1 || savesOf(game.tid) < 2)) { game.hint = game.name; game.name = ""; }
  }
  for (const s of list) {
    const game = games.get(s.title_id);
    game.saves.push({ save: s, label: savesSaveName(s, game.name), backups: [] });
  }
  for (const b of [...backups].sort((x, y) => (y.mtime || 0) - (x.mtime || 0))) {
    // the user's own, and a copy for another user whoever made it (a friend's, added from a file): it goes into
    // this user's save of the same name
    const slot = savesSlotOf(b.name), game = slot && (slot.uid === uid || slot.kind === "o") ? games.get(slot.tid) : null;
    const entry = game ? game.saves.find(e => e.save.dir === slot.dir) : null;
    if (!entry) { loose.push(b); continue; }
    entry.backups.push(b);
    game.copies++;
  }
  return { games: [...games.values()].sort(savesByName), loose };
}
// a group's zip (saveszip.go): <title id>_<user>_<date>-<time>.zip, by the clock of the PC that made it; null for another name
function savesZipSlot(name) {
  const m = /^([A-Z]{4}\d{5})_([0-9a-f]{8})_(\d{4})(\d\d)(\d\d)-(\d\d)(\d\d)(\d\d)\.zip$/.exec(name || "");
  return m ? { tid: m[1], uid: m[2], secs: new Date(+m[3], +m[4] - 1, +m[5], +m[6], +m[7], +m[8]).getTime() / 1000 } : null;
}
function savesZipFileName(tid, uid, now) {
  const two = n => String(n).padStart(2, "0");
  return tid + "_" + uid + "_" + now.getFullYear() + two(now.getMonth() + 1) + two(now.getDate()) + "-" + two(now.getHours()) + two(now.getMinutes()) + two(now.getSeconds()) + ".zip";
}
// a backup the user made: not the automatic one, which is what a restore wrote over (taking it would undo the restore)
const savesOwnBackup = b => b.drive !== "auto";
// How far apart two backups of a game's saves may be made and still be one backup of the game (seconds).
const savesSetGap = 180;
// A game's backups as the user made them: the backups of its saves made one after another (a profile, a save, an
// autosave) are one backup of the game: the same kind, each within savesSetGap of the one before, each save once.
// The newest first; never an automatic one. Each: its kind ("x" exact, "o" for another user), when (mtime of its
// newest), its size, and its items {backup, slot, dir, label} in the order of the game's saves.
function savesSets(game) {
  const all = [];
  game.saves.forEach((entry, order) => {
    for (const backup of entry.backups.filter(savesOwnBackup)) {
      const slot = savesSlotOf(backup.name);
      if (slot) all.push({ backup, slot, dir: entry.save.dir, label: entry.label, order });
    }
  });
  all.sort((a, b) => (b.backup.mtime || 0) - (a.backup.mtime || 0));
  const sets = [];
  let last = null;
  for (const item of all) {
    const set = sets[sets.length - 1];
    if (!set || set.kind !== item.slot.kind || set.uid !== item.slot.uid || (last.backup.mtime || 0) - (item.backup.mtime || 0) > savesSetGap || set.items.some(i => i.dir === item.dir)) {
      sets.push({ kind: item.slot.kind, uid: item.slot.uid, mtime: item.backup.mtime || 0, size: 0, items: [] });
    }
    const into = sets[sets.length - 1];
    into.items.push(item);
    into.size += item.backup.size || 0;
    last = item;
  }
  for (const set of sets) {
    set.items.sort((a, b) => a.order - b.order);
    set.items = set.items.map(({ backup, slot, dir, label }) => ({ backup, slot, dir, label }));
  }
  return sets;
}
// A game's copies, wherever they are, as one list: each backup of the game on the console (savesSets), with the same
// files of this PC (loose, or inside a zip that names them); and the files only on this PC as copies of their own
// (loose ones made together are one, a zip is one). game: of savesGroups, files: of savesFileGroups; either may be
// missing. Each: kind, uid, secs (when it was made: the console's own time of a copy it has, as its saves' times;
// the time in its files' names for one only on this PC), size, items {name, dir, label}, console
// and pc (where it is), backups (the console's), loose and zips (this PC's). The newest first.
function savesAllCopies(game, files) {
  const labels = new Map((game ? game.saves : []).map(entry => [entry.save.dir, entry.label]));
  // (named: when the copy was made by its files' names. The console's own time of a file is when it got there, which
  // for a copy sent from this PC, one changed here, is another day by a clock that may be years off)
  const copies = (game ? savesSets(game) : []).map(set => ({ kind: set.kind, uid: set.items[0].slot.uid, secs: set.mtime, size: set.size,
    named: Math.max(...set.items.map(i => i.slot.secs || 0)),
    items: set.items.map(i => ({ name: i.backup.name, dir: i.dir, label: i.label })), backups: set.items.map(i => i.backup), loose: [], zips: [] }));
  const owner = new Map();
  for (const copy of copies) for (const item of copy.items) owner.set(item.name, copy);
  const left = [], item = (name, slot) => ({ name, dir: slot.dir, label: labels.get(slot.dir) || slot.dir });
  for (const entry of files ? files.saves : []) {
    for (const f of entry.files) {
      if (owner.has(f.name)) owner.get(f.name).loose.push(f); else left.push({ f, slot: savesSlotOf(f.name) });
    }
  }
  left.sort((a, b) => b.slot.secs - a.slot.secs);
  let last = null, open = null;
  for (const one of left) {
    if (!open || open.kind !== one.slot.kind || open.uid !== one.slot.uid || last.slot.secs - one.slot.secs > savesSetGap || open.items.some(i => i.dir === one.slot.dir)) {
      copies.push(open = { kind: one.slot.kind, uid: one.slot.uid, secs: one.slot.secs, size: 0, items: [], backups: [], loose: [], zips: [] });
    }
    open.items.push(item(one.f.name, one.slot));
    open.loose.push(one.f);
    open.size += one.f.size || 0;
    last = one;
  }
  // the copies only here own their files too: a zip taken apart is one copy with them, not another
  for (const copy of copies) if (!copy.backups.length) for (const one of copy.items) owner.set(one.name, copy);
  for (const zip of files ? files.zips : []) {
    const inside = (zip.names || []).map(name => ({ name, slot: savesSlotOf(name) })).filter(x => x.slot);
    const owners = new Set(inside.map(x => owner.get(x.name)).filter(Boolean));
    if (owners.size) { for (const copy of owners) copy.zips.push(zip); continue; }
    const made = savesZipSlot(zip.name);
    copies.push({ kind: inside.length ? inside[0].slot.kind : "o", uid: inside.length ? inside[0].slot.uid : made.uid,
      secs: inside.length ? Math.max(...inside.map(x => x.slot.secs)) : made.secs, size: zip.size || 0,
      items: inside.map(x => item(x.name, x.slot)), backups: [], loose: [], zips: [zip] });
  }
  for (const copy of copies) {
    copy.console = copy.backups.length > 0;
    // on this PC only when every one of its files is (loose, or in a zip): part of it here is not the copy
    const here = new Set([...copy.loose.map(f => f.name), ...copy.zips.flatMap(zip => zip.names || [])]);
    copy.pc = copy.items.length ? copy.items.every(one => here.has(one.name)) : copy.zips.length > 0;
    if (!copy.console) copy.items.sort((a, b) => (a.dir < b.dir ? -1 : a.dir > b.dir ? 1 : 0));
  }
  return copies.sort((a, b) => b.secs - a.secs);
}
// What Undo puts back: what the last restore wrote over, which the console kept as automatic backups: the ones made
// together last (each save once). {mtime, backups}, the backups in the order of the game's saves; null for none.
function savesUndo(game) {
  const autos = [];
  game.saves.forEach((entry, order) => { for (const backup of entry.backups) if (!savesOwnBackup(backup)) autos.push({ backup, dir: entry.save.dir, order }); });
  if (!autos.length) return null;
  autos.sort((a, b) => (b.backup.mtime || 0) - (a.backup.mtime || 0));
  const set = [autos[0]];
  for (const one of autos.slice(1)) {
    if ((set[set.length - 1].backup.mtime || 0) - (one.backup.mtime || 0) > savesSetGap || set.some(x => x.dir === one.dir)) break;
    set.push(one);
  }
  return { mtime: autos[0].backup.mtime || 0, backups: set.sort((a, b) => a.order - b.order).map(x => x.backup) };
}
// Restoring these backups into the game tid of the user uid: each into the save of the same name there, those that
// may go there (savesRestoreTargets: an exact backup only into its own save).
function savesPlanFor(backups, users, tid, uid) {
  const plan = [];
  for (const backup of backups) {
    const slot = savesSlotOf(backup.name);
    if (slot && savesRestoreTargets(users, slot, tid, uid).includes(slot.dir)) plan.push({ backup, slot, dir: slot.dir });
  }
  return plan;
}
// Restoring a whole game into the game tid of the user uid (the batch's Restore the last copy): for each save, its
// newest backup that may go into the save of the same name there (savesRestoreTargets: an exact backup only into its
// own save); never an automatic one, nor a copy of another user's (a game's list also holds those since a save from
// someone else can be added: they are restored one by one, on the game's own page).
function savesRestoreAllPlan(game, users, tid, uid) {
  const plan = [];
  for (const entry of game.saves) {
    for (const backup of entry.backups.filter(savesOwnBackup)) {
      const slot = savesSlotOf(backup.name);
      if (!slot || slot.uid !== uid || !savesRestoreTargets(users, slot, tid, uid).includes(slot.dir)) continue;
      plan.push({ backup, slot, dir: slot.dir });
      break;
    }
  }
  return plan;
}
// This PC's backups by game and save (names: the games' names by title id), the newest first, each game's zips with
// it; other files apart.
function savesFileGroups(files, names) {
  const games = new Map(), other = [];
  const gameOf = tid => {
    if (!games.has(tid)) games.set(tid, { tid, name: (names && names.get(tid)) || "", saves: [], zips: [], copies: 0 });
    return games.get(tid);
  };
  for (const f of files) {
    const slot = savesSlotOf(f.name), zip = slot ? null : savesZipSlot(f.name);
    if (zip) { gameOf(zip.tid).zips.push(f); continue; }
    if (!slot) { other.push(f); continue; }
    const game = gameOf(slot.tid);
    let entry = game.saves.find(e => e.dir === slot.dir);
    if (!entry) game.saves.push(entry = { dir: slot.dir, files: [] });
    entry.files.push(f);
    game.copies++;
  }
  for (const game of games.values()) {
    game.saves.sort((a, b) => (a.dir < b.dir ? -1 : a.dir > b.dir ? 1 : 0));
    for (const entry of game.saves) entry.files.sort((a, b) => savesSlotOf(b.name).secs - savesSlotOf(a.name).secs);
    game.zips.sort((a, b) => savesZipSlot(b.name).secs - savesZipSlot(a.name).secs);
  }
  return { games: [...games.values()].sort(savesByName), other };
}

// what an error of saves.go says, in the language
function savesErrorText(error, code, detail) {
  const byError = { no_console: "savesErrNoConsole", unreachable: "consoleUnreachable", bad_code: "savesErrCode", locked: "savesErrLocked",
    receive_off: "consoleReceiveOff", old_console: "savesErrOld", bad_name: "savesErrName", exists: "savesErrExists", io: "savesErrIo",
    cancelled: "savesErrCancelled", stopped: "savesErrCancelled", busy: "savesErrBusy", cheat: "savesCheatFailed", open_failed: "savesErrOpenFailed", seal_failed: "savesErrSealFailed", no_base: "savesErrNoBase",
    bad_account: "savesErrAccount", bad_user: "savesErrUser", bad_backup: "savesErrBackup", no_network: "savesErrNetwork",
    transfer: "savesErrTransfer", bad_title: "savesErrTitle", same_game: "savesErrSameGame", other_platform: "savesErrPlatform",
    ps4_convert: "savesErrPs4Convert" };
  const byCode = { game_running: "savesErrGame", save_in_use: "savesErrGame", no_slot: "savesErrNoSlot", other_slot: "savesErrOtherSlot",
    other_console: "savesErrOtherConsole", other_game: "savesErrOtherGame", bad_backup: "savesErrBad", incomplete_backup: "savesErrBad",
    no_space: "savesErrSpace", too_big: "savesErrTooBig", exists: "savesErrExists", saves_running: "savesErrBusy", upload_running: "savesErrBusy",
    busy: "savesErrBusy", install_running: "savesErrBusy", verify_running: "savesErrBusy", receive_running: "savesErrBusy", copy_running: "savesErrBusy",
    converted: "savesErrConverted", same_game: "savesErrSameGame", other_platform: "savesErrPlatform", ps4: "savesErrPs4Convert" };
  const key = error === "console" ? byCode[code] : byError[error];
  const text = key ? t(key) : t("savesErrOther");
  if (error === "cheat" && detail) return text + " " + detail;
  return detail && (!key || error === "io" || error === "console" || error === "open_failed" || error === "seal_failed") ? text + " (" + detail + ")" : text;
}

// a save's backups: the ones the user made apart from the automatic ones (what a restore wrote over)
function savesSplitBackups(backups) {
  return { own: backups.filter(savesOwnBackup), auto: backups.filter(b => !savesOwnBackup(b)) };
}
// The list of games beside the detail: a line for each game with saves on the console (groups) or backups on this
// PC (pc): its name, region, how many saves, backups on the console and files on this PC, and whether the console
// has it installed (told: what its list says of its games). The installed ones first, then the others, each by
// name; last what belongs to no game: the console's backups of no save ("*loose") and this PC's other files ("*other").
function savesSideList(groups, pc, told, more) {
  const items = new Map();
  const item = (tid, name, hint) => {
    if (!items.has(tid)) {
      // the region: the console's word for an installed game, else the table of titles' (more)
      items.set(tid, { tid, name: name || "", hint: hint || "", region: savesRegionOf(told, tid) || savesRegionOf(more, tid), saves: 0, copies: 0, files: 0,
        installed: !!(told && told[tid]) });
    }
    return items.get(tid);
  };
  for (const game of groups.games) Object.assign(item(game.tid, game.name, game.hint), { saves: game.saves.length, copies: game.copies });
  for (const game of pc.games) item(game.tid, game.name, "").files = game.copies + game.zips.length;
  // all: how many copies the game has as its page counts them (savesAllCopies), which is what its line says
  for (const one of items.values()) one.all = savesAllCopies(groups.games.find(g => g.tid === one.tid), pc.games.find(g => g.tid === one.tid)).length;
  const list = [...items.values()].sort((a, b) => (b.installed - a.installed) || savesByName(a, b));
  if (groups.loose.length) list.push({ tid: "*loose", name: "", hint: "", region: "", saves: 0, copies: groups.loose.length, files: 0, all: groups.loose.length, installed: false });
  if (pc.other.length) list.push({ tid: "*other", name: "", hint: "", region: "", saves: 0, copies: 0, files: pc.other.length, all: pc.other.length, installed: false });
  return list;
}
// The games of the list that the search and the filter leave: the search looks in the name (and the title beside a
// title id) and in the title id, whatever the capitals and the accents; kind is "all", "copies" (with a backup
// somewhere), "ps5" or "ps4". What belongs to no game is no game: it stays only with no search, in "all" and "copies".
function savesSideShown(items, query, kind) {
  const typed = String(query || "").trim(), key = savesNameKey(typed);
  return items.filter(item => {
    const extra = item.tid.startsWith("*");
    if (extra) return !typed && (kind === "all" || kind === "copies");
    if (kind === "copies" && !(item.copies + item.files)) return false;
    if (kind === "ps4" && !item.tid.startsWith("CUSA")) return false;
    if (kind === "ps5" && item.tid.startsWith("CUSA")) return false;
    return !typed || (!!key && (savesNameKey(item.name + " " + item.hint).includes(key) || savesNameKey(item.tid).includes(key)));
  });
}
// the game shown: the one chosen while it is in the list, else the first
function savesPick(items, chosen) {
  return items.some(item => item.tid === chosen) ? chosen : items.length ? items[0].tid : "";
}

function enterSaves() {
  // the games' names come from the console's list of games
  if (!consoleKnown(state.console)) pollConsole();
  enterSavesTimer();
  return loadSaves();
}
function enterSavesTimer() {
  if (saves.timer) clearInterval(saves.timer);
  saves.timer = setInterval(() => { if (state.section === "saves") loadSaves(); }, 2000);
}
function leaveSaves() {
  if (saves.timer) clearInterval(saves.timer);
  saves.timer = 0;
}

async function loadSaves() {
  if (saves.asking) return;
  saves.asking = true;
  const view = await go.call("SavesList").catch(error => ({ error: "unreachable", message: message(error), data: null, files: [] }));
  saves.asking = false;
  // a refused code is not sent again by itself (five wrong ones lock this PC out): only Reread, Connect or coming back
  if (["bad_code", "locked", "receive_off", "no_console", "old_console"].includes(view.error)) leaveSaves();
  else if (state.section === "saves" && !saves.timer) enterSavesTimer();
  // painted again only when something changed: a repaint loses the focus of a button
  // (the backup copies brought from another console: what Open for cheats and Prepare to send back are for)
  view.brought = await go.call("SavesBrought").catch(() => []) || [];
  const changed = JSON.stringify(view) !== JSON.stringify(saves.view);
  saves.view = view;
  if (state.section === "saves" && changed) paintSaves();
}

// a backup copy brought from another console (the Go side reads it in the copy), and a copy for another user of a
// save that has one: the same game, save and user in their names
const savesSameSave = name => String(name).slice(0, -"20120116-220000_x.mpsave".length);
const savesIsBrought = name => ((saves.view && saves.view.brought) || []).includes(name);
const savesBroughtBase = name => /_o\.mpsave$/.test(name) && ((saves.view && saves.view.brought) || []).some(b => savesSameSave(b) === savesSameSave(name));

function savesData() {
  return (saves.view && saves.view.data) || { users: [], backups: [], drives: [], job: null, last: null, games: {} };
}

function paintSaves() {
  const view = saves.view || { error: "", files: [] }, data = savesData();
  const tile = $("saves-tile");
  if (!tile.firstChild) tile.append(document.querySelector('nav button[data-section="saves"] svg').cloneNode(true));
  const failed = view.error ? savesErrorText(view.error, view.code, view.message) : "";
  $("saves-banner").hidden = !failed;
  $("saves-banner-text").textContent = failed;
  $("saves-connect").hidden = !["no_console", "bad_code", "locked", "unreachable"].includes(view.error);
  // the user and the drive backups go to
  const users = data.users || [];
  if (!users.some(u => u.uid === saves.user)) saves.user = users.length ? users[0].uid : "";
  savesFill($("saves-user"), users.map(u => [u.uid, u.uid]), saves.user);
  const drives = data.drives || [];
  if (!drives.includes(saves.drive)) saves.drive = drives[0] || "internal";
  savesFill($("saves-drive"), drives.map(d => [d, savesDriveName(d)]), saves.drive);
  const job = data.job, blocked = !!job || saves.busy || !!view.error;
  // the saves of the user by game, each with its backups; this PC's backups by game; and the list of games beside
  const list = (users.find(u => u.uid === saves.user) || {}).saves || [];
  const known = savesKnownNames();
  const groups = savesGroups(list, data.backups || [], saves.user, known);
  const names = new Map(known);
  for (const game of groups.games) if (game.name && !names.has(game.tid)) names.set(game.tid, game.name);
  const pc = savesFileGroups(view.files || [], names);
  saves.shown = { groups, pc, items: savesSideList(groups, pc, data.games, saves.titles), blocked, failed: !!view.error };
  // what the table of titles says of every game seen (those of the other users too: a backup may go into theirs)
  savesAskTitles([...users.flatMap(u => (u.saves || []).map(s => s.title_id)), ...pc.games.map(game => game.tid)]);
  // their covers: the console gives the icon of any installed game, and a save's own for the others
  if (!view.error) askIcons(groups.games.map(game => ({ titleId: game.tid })));
  if (!view.error) savesAskIcons([...groups.games, ...pc.games.filter(game => !groups.games.some(other => other.tid === game.tid))], saves.user);
  $("saves-folder").textContent = ltr(view.folder || "");
  $("saves-upload-other").disabled = saves.busy || !!view.error;
  paintSavesSide();
  paintSavesJob();
}

// The list of games, as the search and the filter leave it, and the detail of the one chosen.
function paintSavesSide() {
  const shown = saves.shown;
  if (!shown) return;
  const items = savesSideShown(shown.items, saves.query, saves.filter);
  saves.selected = savesPick(items, savesWanted(items));
  for (const button of $("saves-filters").querySelectorAll("button")) button.classList.toggle("on", button.dataset.filter === saves.filter);
  $("saves-none").hidden = shown.failed || items.length > 0;
  $("saves-none").textContent = t(shown.items.length ? "savesNoMatch" : "savesNone");
  const lines = [];
  let apart = false;
  for (const item of items) {
    // the games the console no longer has installed go under a line of their own, once it tells which are
    if (!apart && !item.installed && !item.tid.startsWith("*") && items.some(other => other.installed)) {
      apart = true;
      const head = document.createElement("li");
      head.className = "saves-side-head";
      head.textContent = t("savesNotInstalled");
      lines.push(head);
    }
    lines.push(savesSideLine(item));
  }
  $("saves-games").replaceChildren(...lines);
  paintSavesBatchBar(items);
  // games with no image while the store's covers are off: the way to turn them on, here
  const bare = shown.items.some(item => !item.tid.startsWith("*") && !consoleCover({ titleId: item.tid }, state.consoleIcons, state.lists.console) && !saves.icons[item.tid]);
  $("saves-covers-hint").hidden = !!state.settings.StoreCovers || !bare || shown.failed;
  paintSavesDetail();
}
function savesSideName(item) {
  return item.tid === "*loose" ? t("savesLoose") : item.tid === "*other" ? t("savesOtherFiles") : item.name || item.tid;
}
// what a game's line says under its name: its title id (or the title of its saves), its region and how much it has
function savesSideFacts(item) {
  const extra = item.tid.startsWith("*");
  return [extra ? "" : item.name ? item.tid : item.hint, item.region, item.saves ? t("savesSavesWord") + ": " + item.saves : "",
    item.all ? t("savesBackupsWord") + ": " + item.all : ""].filter(Boolean).join(" · ");
}
function savesCover(tid, className) {
  const cover = tid.startsWith("*") ? "" : consoleCover({ titleId: tid }, state.consoleIcons, state.lists.console) || saves.icons[tid] || "";
  const box = document.createElement(cover ? "img" : "span");
  box.className = className + (cover ? "" : " none");
  if (cover) { box.alt = ""; box.src = cover; }
  return box;
}
function savesSideLine(item) {
  const line = document.createElement("li"), button = document.createElement("button"), text = document.createElement("span");
  const b = document.createElement("b"), small = document.createElement("span");
  button.type = "button";
  button.className = "saves-side-item" + (item.tid === saves.selected ? " selected" : "");
  if (item.tid === saves.selected) button.setAttribute("aria-current", "true");
  b.textContent = savesSideName(item);
  small.className = "muted";
  small.textContent = savesSideFacts(item);
  text.className = "saves-side-text";
  text.append(b, small);
  button.append(savesCover(item.tid, "saves-cover"), text);
  button.addEventListener("click", () => { saves.selected = item.tid; paintSavesSide(); });
  // choosing several: a tick before each game
  if (saves.picking && !item.tid.startsWith("*")) { line.className = "saves-picking"; line.append(savesBatchTick(item)); }
  line.append(button);
  return line;
}

// The detail of the game chosen, in the words of someone who only wants their save: what the game has now (and one
// button to keep a copy of it), its copies in one list wherever they are (the console, this PC, or both), where the
// save can be passed to (the same game of another region, another user, another console), an Undo of the last
// restore, and under "Advanced" the files one by one. What belongs to no game has its own page: the console's
// backups of no save, this PC's other files.
function paintSavesDetail() {
  const shown = saves.shown;
  if (!shown) return;
  const { groups, pc, blocked, failed } = shown, tid = saves.selected;
  const item = shown.items.find(i => i.tid === tid), game = groups.games.find(g => g.tid === tid), files = pc.games.find(g => g.tid === tid);
  const head = $("saves-detail-head"), tools = saves.pcTools || (saves.pcTools = $("saves-pc-tools"));
  $("saves-detail-empty").hidden = !!item;
  $("saves-detail-empty").textContent = t(shown.items.length ? "savesNoMatch" : "savesNone");
  head.hidden = !item;
  $("saves-tabs").hidden = true;
  tools.hidden = false;
  const backupLine = (b, named) => {
    const slot = savesSlotOf(b.name);
    const line = named || !slot ? savesItem(b.name, [size(b.size), savesDriveName(b.drive), savesDate(b.mtime)].join(" · "))
      : savesCopy(b.name, b.mtime, [b.drive === "auto" ? t("savesDriveAuto") : savesKindName(slot), size(b.size), b.drive === "internal" || b.drive === "auto" ? "" : savesDriveName(b.drive)]);
    line.append(savesButton(t("savesDownload"), saves.busy || failed, () => savesDownload(b)));
    if (slot) line.append(savesButton(t("savesRestore"), blocked, () => savesRestore(b, slot)));
    return line;
  };
  const fileLine = (f, named) => {
    const slot = savesSlotOf(f.name);
    const line = named || !slot ? savesItem(f.name, [size(f.size), savesDate(f.mtime)].join(" · ")) : savesCopy(f.name, slot.secs, [savesKindName(slot), size(f.size)]);
    const more = [];
    if (slot && slot.kind === "o") more.push(savesButton(t("savesEdit"), saves.busy, () => savesEditOpen(f.path)), savesButton(t("savesCheats"), saves.busy, () => savesCheatsFor(f, slot)));
    if (slot && slot.kind === "x") more.push(savesButton(t("savesTransfer"), saves.busy || failed, () => savesTransfer(f)));
    line.append(savesButton(t("savesUpload"), saves.busy || failed, () => savesUpload(f.path)), ...more);
    return line;
  };
  const zipLine = f => {
    const line = savesCopy(f.name, savesZipSlot(f.name).secs, [t("savesZipLine"), size(f.size)]);
    line.append(savesButton(t("savesUpload"), saves.busy || failed, () => savesUnzip(f, true), t("savesZipUploadTip")),
      savesButton(t("savesUnzip"), saves.busy, () => savesUnzip(f, false), t("savesUnzipTip")));
    return line;
  };
  if (!item) {
    head.replaceChildren();
    $("saves-pc-home").append(tools);
    $("saves-list").replaceChildren();
    return;
  }
  const title = document.createElement("div"), b = document.createElement("b"), small = document.createElement("span");
  title.className = "saves-detail-title";
  b.textContent = savesSideName(item);
  small.className = "muted";
  small.textContent = savesSideFacts(item);
  title.append(b, small);
  head.replaceChildren(savesCover(tid, "saves-cover big"), title);
  if (tid.startsWith("*")) {
    $("saves-pc-home").append(tools);
    $("saves-list").replaceChildren(...(tid === "*loose" ? groups.loose.map(x => backupLine(x, true)) : pc.other.map(f => fileLine(f, true))));
    return;
  }
  const el = (tag, className, text) => { const node = document.createElement(tag); if (className) node.className = className; if (text) node.textContent = text; return node; };
  const card = (name, ...children) => { const li = el("li", "saves-card"); li.append(el("p", "saves-card-title", name), ...children); return li; };
  const tag = (kind, text) => el("span", "saves-tag " + kind, text);
  const lines = [];

  // 1. the two places, side by side: what the console has now (and one button that keeps a copy of all of it) and
  // what this PC has, with the arrows between them (they move while something goes from one to the other)
  const live = game ? game.saves.map(entry => entry.save).filter(x => x.size != null && !x.broken) : [];
  const copies = savesAllCopies(game, files);
  const place = (kind, icon, name, facts, button) => {
    const box = el("div", "saves-place " + kind);
    box.append(savesIcon(icon, "big"), el("b", "", name), el("span", "muted", facts));
    if (button) box.append(button);
    return box;
  };
  const many = n => t("savesBackupsWord") + ": " + n;
  let consoleBox;
  if (live.length) {
    const latest = Math.max(0, ...live.map(x => x.mtime || 0));
    const keep = savesButton(t("savesKeepCopy"), blocked, () => savesBackupAll(game, "decrypted"), t("savesKeepCopyTip"), "save");
    keep.classList.add("primary");
    consoleBox = place("console", "console", t("savesOnConsole"), [savesDate(latest), many(copies.filter(c => c.console).length)].filter(Boolean).join(" · "), keep);
    consoleBox.title = game.saves.map(entry => entry.label + " (" + entry.save.dir + ")").join("\n");
  } else {
    consoleBox = place("console none", "console", t("savesOnConsole"), t("savesNowNone"), null);
  }
  const pcBox = place("pc", "pc", t("savesOnPc"), many(copies.filter(c => c.pc).length),
    savesButton(t("savesOpenFolder"), false, () => go.call("SavesOpenFolder").catch(error => toast(message(error))), "", "folder"));
  const moving = saves.transfer ? saves.transfer.kind : "";
  const arrows = el("div", "saves-arrows" + (moving === "download" ? " to-pc" : moving === "upload" ? " to-console" : ""));
  arrows.append(savesIcon("right"), savesIcon("left"));
  const scheme = el("li", "saves-scheme");
  scheme.append(consoleBox, arrows, pcBox);
  lines.push(scheme);

  // an Undo of the last restore: what it wrote over, which the console kept
  const undo = game ? savesUndo(game) : null;
  if (undo) {
    const li = el("li", "saves-undo");
    li.append(savesIcon("undo"), el("span", "", t("savesUndoText") + " " + savesDate(undo.mtime) + "."),
      savesButton(t("savesUndo"), blocked, () => savesRestoreAll(game, undo.backups), t("savesUndoTip"), "undo"));
    lines.push(li);
  }

  // a number of the game (its money, an item's count) looked for between two copies kept on this PC
  if (savesValueCopies(copies).length >= 2) {
    const li = el("li", "saves-find");
    li.append(el("span", "", t("savesValueHint")), savesButton(t("savesValue"), saves.busy, () => savesValueOpen(copies)));
    lines.push(li);
  }

  // 2. its copies, in one list: where each one is, and what can be done with it
  const copyLine = copy => {
    // (a copy of one save alone says which: the copy of a save changed here is told from the game's whole copies)
    const line = savesItem(savesDate(copy.named || copy.secs) + (copy.items.length === 1 && copy.items[0].label ? " · " + copy.items[0].label : ""), "");
    line.classList.add("saves-copyline");
    line.prepend(savesIcon("clock", "soft"));
    line.title = copy.items.map(i => i.label + ": " + i.name).join("\n");
    const tags = line.querySelector(".saves-main").lastChild;
    tags.className = "saves-tags";
    const placed = (kind, icon, text) => { const one = tag(kind, text); one.prepend(savesIcon(icon)); return one; };
    if (copy.console) tags.append(placed("console", "console", t("savesDriveConsole")));
    if (copy.pc) tags.append(placed("pc", "pc", t("savesOnPc")));
    if (copy.uid !== saves.user) tags.append(tag("plain", t("savesTagOther")));
    if (copy.kind === "x") tags.append(tag("plain", t("savesTagExact")));
    tags.append(el("span", "muted", size(copy.size)));
    if (copy.console) line.append(savesButton(t("savesRestore"), blocked, () => savesRestoreAll(game, copy.backups), t("savesAllRestoreTip"), "restore"));
    if (copy.console && !copy.pc) {
      const down = savesButton(t("savesDownload"), saves.busy || failed, () => savesDownloadAll(game, copy.backups), t("savesAllDownloadTip"), "right");
      down.classList.add("to-pc");
      line.append(down);
    }
    if (copy.pc && !copy.console) {
      const up = savesButton(t("savesUpload"), saves.busy || failed, () => savesUploadCopy(copy), t("savesZipUploadTip"), "left");
      up.classList.add("to-console");
      line.append(up);
    }
    // the rest, behind "more": edit and cheats for each file here, send to another console, take a zip apart
    const more = [];
    for (const f of copy.loose) {
      const slot = savesSlotOf(f.name), label = (copy.items.find(i => i.name === f.name) || {}).label || slot.dir;
      if (slot.kind === "o") more.push(savesButton(t("savesEdit") + " · " + label, saves.busy, () => savesEditOpen(f.path)), savesButton(t("savesCheats") + " · " + label, saves.busy, () => savesCheatsFor(f, slot)));
    }
    const exact = copy.loose.find(f => savesSlotOf(f.name).kind === "x");
    if (exact) more.push(savesButton(t("savesTransfer"), saves.busy || failed, () => savesTransfer(exact)));
    // the way back of that: a copy for another user of a save that has a backup copy here (one brought from another
    // console) is put back into that save by the console, as a new backup copy to send
    for (const f of copy.loose) {
      if (!savesBroughtBase(f.name)) continue;
      const label = (copy.items.find(i => i.name === f.name) || {}).label || savesSlotOf(f.name).dir;
      more.push(savesButton(t("savesSealBack") + " · " + label, saves.busy || failed, () => savesRun(() => go.call("SavesSealBack", f.name), () => t("savesSealBackDone")), t("savesSealBackTip")));
    }
    // a backup copy is the save sealed (one brought from another console is only that): the console opens it into a
    // copy the editor and the cheats take
    for (const f of copy.loose) {
      if (!savesIsBrought(f.name)) continue;
      const label = (copy.items.find(i => i.name === f.name) || {}).label || savesSlotOf(f.name).dir;
      more.push(savesButton(t("savesOpenBrought") + " · " + label, saves.busy || failed, () => savesRun(() => go.call("SavesOpenBrought", f.name), () => t("savesOpenBroughtDone")), t("savesOpenBroughtTip")));
    }
    if (copy.zips.length && !copy.loose.length) more.push(savesButton(t("savesUnzip"), saves.busy, () => savesUnzip(copy.zips[0], false), t("savesUnzipTip")));
    if (copy.console && copy.pc) more.push(savesButton(t("savesSetDownload"), saves.busy || failed, () => savesDownloadAll(game, copy.backups), t("savesAllDownloadTip")));
    if (more.length) {
      const menu = el("details", "saves-more"), summary = el("summary", "", ""), box = el("div", "saves-more-box");
      summary.append(savesIcon("more"));
      summary.title = t("savesMore");
      summary.setAttribute("aria-label", t("savesMore"));
      box.append(...more);
      menu.append(summary, box);
      line.append(menu);
    }
    return line;
  };
  const copyLines = copies.map(copyLine), list = el("ul", "console-games");
  list.append(...copyLines.slice(0, 4));
  const copyCard = card(t("savesSetsTitle"), copyLines.length ? list : el("p", "muted console-note", t("savesNoSets")));
  if (copyLines.length > 4) {
    const rest = el("ul", "console-games");
    rest.append(...copyLines.slice(4));
    copyCard.append(savesFold("u|" + tid + "|older", t("savesOlder") + ": " + (copyLines.length - 4), "", [rest], "saves-fold saves-older"));
  }
  lines.push(copyCard);

  // 3. where the save can be passed to: the same game of another region, another user, another console
  if (live.length) {
    const known = savesKnownNames(), users = savesData().users || [], names = savesNames(users, known);
    const way = (icon, name, about, run, off) => {
      const button = savesButton("", blocked || !!off, run);
      button.className = "saves-way " + icon;
      button.append(savesIcon(icon === "region" ? "world" : icon, "big"), el("b", "", name), el("span", "muted", about));
      return button;
    };
    const ways = [];
    const others = groups.games.filter(other => savesSameGame(tid, other.tid, names, known, saves.titles));
    for (const other of others) {
      const where = savesRegion(other.tid) || other.tid;
      ways.push(way("region", t("savesMoveRegion") + " " + where, savesGameText(other.tid, other.name, ""), () => savesSendTo(tid, other.tid)),
        way("bring", t("savesBringRegion") + " " + where, savesGameText(other.tid, other.name, ""), () => savesSendTo(other.tid, tid)));
    }
    if (!others.length) ways.push(way("region", t("savesMoveNoRegion"), t("savesMoveNoRegionSub"), () => {}, true));
    for (const user of users.filter(u => u.uid !== saves.user && (u.saves || []).some(x => x.title_id === tid && x.size != null && !x.broken))) {
      ways.push(way("user", t("savesMoveUser") + " " + user.uid, t("savesMoveUserSub"), () => savesSendTo(tid, tid, user.uid)));
    }
    if (!tid.startsWith("CUSA")) ways.push(way("transfer", t("savesTransfer"), t("savesMoveConsoleSub"), () => savesSendToConsole(tid)));
    const grid = el("div", "saves-ways");
    grid.append(...ways);
    lines.push(card(t("savesMoveTitle"), grid));
  }

  // Advanced: the files one by one (the console's saves with every kind of backup, this PC's files), and this PC's folder
  const inner = el("ul", "console-games");
  if (game) {
    if (live.length) {
      const all = el("li", "saves-row");
      all.append(savesButton(t("savesBackupAll"), blocked, () => savesBackupAll(game, "encrypted"), t("savesBackupAllTip")));
      inner.append(all);
    }
    inner.append(el("li", "saves-section", t("savesOneByOne")), ...game.saves.map(entry => {
      const s = entry.save;
      const line = savesItem(entry.label, [s.dir, s.size != null ? size(s.size) : "", savesDate(s.mtime),
        s.ps4 ? t("savesPs4") : "", s.broken ? t("savesBroken") : ""].filter(Boolean).join(" · "));
      if (s.size != null) {
        line.append(savesButton(t("savesExact"), blocked, () => savesBackup(s, "encrypted"), t("savesExactTip")),
          savesButton(t("savesOpen"), blocked, () => savesBackup(s, "decrypted"), t("savesOpenTip")));
        if (!s.ps4 && !s.broken && s.title_id.startsWith("PPSA")) line.append(savesButton(t("savesConvert"), blocked, () => savesConvert(s), t("savesConvertTip")));
      }
      const split = savesSplitBackups(entry.backups), key = "c|" + tid + "|" + s.dir;
      line.append(...savesCopies(key, split.own.map(x => backupLine(x, false))));
      if (split.auto.length) {
        const autos = el("ul", "console-games saves-copies");
        autos.append(...split.auto.map(x => backupLine(x, false)));
        line.append(savesFold(key + "|auto", t("savesAutoCopies") + ": " + split.auto.length, "", [autos], "saves-fold saves-older"));
      }
      return line;
    }));
  }
  if (files) {
    inner.append(el("li", "saves-section", t("savesOnPc")), ...files.zips.map(zipLine), ...files.saves.map(entry => {
      const line = savesItem(entry.dir, "");
      line.append(...savesCopies("p|" + tid + "|" + entry.dir, entry.files.map(f => fileLine(f, false))));
      return line;
    }));
  }
  const toolsHome = el("li", "");
  toolsHome.append(tools);
  inner.append(toolsHome);
  const advanced = el("li", "saves-one");
  advanced.append(savesFold("adv|" + tid, t("savesAdvanced"), "", [inner], "saves-fold"));
  lines.push(advanced);
  $("saves-list").replaceChildren(...lines);
  $("saves-list").classList.toggle("saves-enter", saves.painted !== tid);
  saves.painted = tid;
}

// the console's job, or this PC's download or upload, with its bar
function paintSavesJob() {
  // this PC's download or upload first (Cancel stops it), else the console's job (Cancel asks the console)
  const tr = saves.transfer, job = tr ? null : savesData().job;
  const box = $("saves-job");
  box.hidden = !job && !tr;
  if (box.hidden) return;
  const stage = job ? { copy_image: "savesStageCopy", pack: "savesStagePack", restore_check: "savesStageCheck", auto_backup: "savesStageAuto",
    restore_write: "savesStageWrite", restore_swap: "savesStageSwap" }[job.stage] : "";
  const text = job ? job.title_id + " / " + job.dir + " · " + t(stage || "savesStageWork")
    : t(tr.kind === "upload" ? "savesUploading" : "savesDownloading") + " " + tr.name;
  const done = job ? job.done : tr.done, total = job ? job.total : tr.total;
  $("saves-job-text").textContent = text + (total > 0 ? " · " + size(done) + " / " + size(total) : "");
  const percent = total > 0 ? Math.min(100, Math.round(done * 100 / total)) : 0;
  $("saves-job-bar").firstElementChild.style.transform = "scaleX(" + percent / 100 + ")";
  $("saves-job-bar").setAttribute("aria-valuenow", String(percent));
}

function onSavesProgress(p) {
  if (p && p.kind === "pull") { savesPullProgress(p); return; }
  const arrows = document.querySelector(".saves-arrows");
  if (arrows && p && saves.transfer) {
    arrows.classList.toggle("to-pc", p.kind === "download");
    arrows.classList.toggle("to-console", p.kind === "upload");
  }
  // a late event of a transfer that ended is dropped
  if (!p || !saves.transfer || (saves.transfer.name !== p.name && !saves.transfer.group)) return;
  saves.transfer = saves.transfer.group ? Object.assign({}, p, { group: true }) : p;
  if (state.section === "saves") paintSavesJob();
}

function savesFill(select, items, value) {
  if (select.dataset.items !== JSON.stringify(items)) {
    select.dataset.items = JSON.stringify(items);
    select.replaceChildren(...items.map(([v, text]) => { const o = document.createElement("option"); o.value = v; o.textContent = text; return o; }));
  }
  if (select.value !== value) select.value = value;
}
function savesDriveName(drive) {
  if (drive === "internal") return t("savesDriveConsole");
  if (drive === "auto") return t("savesDriveAuto");
  return drive;
}
function savesDate(secs) {
  return secs ? new Date(secs * 1000).toLocaleString(languageInfo(state.lang)[2] || undefined, { dateStyle: "short", timeStyle: "short" }) : "";
}
// the names by title id: first what the console's list of saves says of its installed games (told: by title id,
// {name, region}), then the others (more)
function savesToldNames(told, more) {
  const names = new Map();
  for (const [tid, game] of Object.entries(told || {})) if (game && game.name) names.set(tid, game.name);
  for (const [tid, name] of more || []) if (name && !names.has(tid)) names.set(tid, name);
  return names;
}
// where the game was published, as the console says it ("EU", "US", "JP", "Asia", "KR"); "" when it does not
function savesRegionOf(told, tid) {
  return (told && told[tid] && told[tid].region) || "";
}
// what the Restore button of a dialog says: where it writes (the game chosen, with its region), once one is chosen
function savesRestoreLabel(text, tid, region) {
  return tid ? text + " → " + [tid, region].filter(Boolean).join(" · ") : text;
}
// a game in a list to choose from
function savesGameText(tid, name, region) {
  return [tid, name, region].filter(Boolean).join(" · ");
}
// What the table of titles that comes with MaxPack says of these title ids (SavesTitles), asked once for each: the
// name, the region and the concept of the games the console does not tell of.
async function savesAskTitles(tids) {
  const fresh = [...new Set(tids)].filter(tid => !saves.titlesAsked.has(tid));
  if (!fresh.length) return;
  for (const tid of fresh) saves.titlesAsked.add(tid);
  const found = await go.call("SavesTitles", fresh).catch(() => null);
  if (!found || !Object.keys(found).length) return;
  Object.assign(saves.titles, found);
  if (state.section === "saves") paintSaves();
}
// a game's region: the console's word for an installed game, else the table of titles'
function savesRegion(tid) {
  return savesRegionOf(savesData().games, tid) || savesRegionOf(saves.titles, tid);
}
// the names of the games, by title id: the console's installed games, then the table of titles, the games MaxPack
// has on the console, and the ones in this PC's library
function savesKnownNames() {
  const more = Object.entries(saves.titles).map(([tid, title]) => [tid, title.name]);
  for (const g of [...consoleGames(), ...((state.library && state.library.items) || []).filter(item => !item.error)]) {
    if (g.titleId && g.name) more.push([g.titleId, g.name]);
  }
  return savesToldNames(savesData().games, more);
}
// what kind of backup a name says: an exact one (only its own save takes it) or one for another user
function savesKindName(slot) {
  return t(slot.kind === "x" ? "savesKindExact" : "savesKindOpen");
}
// a block that opens and closes, and stays as the user left it from one paint to the next (saves.open, by key)
function savesFold(key, head, meta, children, className) {
  const fold = document.createElement("details");
  fold.className = className;
  fold.open = saves.open.has(key);
  fold.addEventListener("toggle", () => { if (fold.open) saves.open.add(key); else saves.open.delete(key); });
  const summary = document.createElement("summary"), b = document.createElement("b"), small = document.createElement("span");
  b.textContent = head;
  small.className = "muted";
  small.textContent = meta;
  summary.append(b, small);
  fold.append(summary, ...children);
  return fold;
}
// The cover MaxPack keeps of a title, or the store's when Settings lets it ask (SavesCover), asked once for each:
// the last resort, for a game with no icon on the console and none in its saves. Not asked while the console's own
// is still to come.
async function savesStoreCover(tid) {
  if (saves.coverAsked.has(tid)) return "";
  saves.coverAsked.add(tid);
  const own = state.consoleIcons[tid] !== undefined ? state.consoleIcons[tid] : await go.call("ConsoleIcon", tid).catch(() => "");
  return own ? "" : go.call("SavesCover", tid).catch(() => "");
}
// The icon of a game the console no longer has installed: the one the system keeps of one of its saves (SavesIcon),
// asked once for each game and user; a game with its own cover never shows it.
async function savesAskIcons(games, uid) {
  for (const game of games) {
    // not every save has one (a game's settings often have none): its saves are tried in turn, a few of them
    const tries = game.saves.map(entry => entry.save).filter(s => s && s.size != null).slice(0, 6);
    const key = uid + "|" + game.tid;
    if (saves.icons[game.tid] || saves.iconBusy.has(key) || (saves.iconAsked.has(key) && saves.coverAsked.has(game.tid))) continue;
    // one run at a time for each game: another paint while this one waits must not go on to the store's cover
    saves.iconBusy.add(key);
    const fresh = !saves.iconAsked.has(key);
    saves.iconAsked.add(key);
    let icon = "";
    for (const s of fresh ? tries : []) {
      icon = await go.call("SavesIcon", uid, game.tid, s.dir).catch(() => "");
      if (icon) break;
    }
    if (!icon) icon = await savesStoreCover(game.tid);
    saves.iconBusy.delete(key);
    if (!icon) continue;
    saves.icons[game.tid] = icon;
    if (state.section === "saves" && !consoleCover({ titleId: game.tid }, state.consoleIcons, state.lists.console)) paintSavesSide();
  }
}
// the backups of a save: the two newest in sight, the older ones folded
function savesCopies(key, lines) {
  if (!lines.length) return [];
  const list = nodes => { const ul = document.createElement("ul"); ul.className = "console-games saves-copies"; ul.append(...nodes); return ul; };
  const shown = [list(lines.slice(0, 2))];
  if (lines.length > 2) shown.push(savesFold(key + "|older", t("savesOlder") + ": " + (lines.length - 2), "", [list(lines.slice(2))], "saves-fold saves-older"));
  return shown;
}
// a backup's line under its save: when it was made and what it is; its file's name is the line's tip
function savesCopy(name, secs, facts) {
  const item = savesItem(savesDate(secs), facts.filter(Boolean).join(" · "));
  item.classList.add("saves-copy");
  item.title = name;
  return item;
}
function savesItem(name, meta) {
  const item = document.createElement("li");
  item.className = "game saves-item";
  const main = document.createElement("div");
  main.className = "saves-main";
  const b = document.createElement("b");
  b.textContent = name;
  const small = document.createElement("span");
  small.className = "muted";
  small.textContent = meta;
  main.append(b, small);
  item.append(main);
  return item;
}
// The pictures of the Saves section, drawn as the menu's are (strokes on a 24 by 24 grid): what a thing is and what
// a button does is seen before it is read.
const savesIcons = {
  console: "M6 9h12a4 4 0 0 1 4 4v1a3 3 0 0 1-5.4 1.8L15.5 15h-7l-1.1.8A3 3 0 0 1 2 14v-1a4 4 0 0 1 4-4zM7 12v2M6 13h2M16 12.5h.01M18 13.5h.01",
  pc: "M4 5h16v10H4zM9 19h6M12 15v4",
  save: "M5 4h11l3 3v13H5zM8 4v5h7V4M8 20v-6h8v6",
  restore: "M4 12a8 8 0 1 0 2.6-5.9M4 5v4h4M12 8v4l3 2",
  clock: "M12 4a8 8 0 1 0 0 16 8 8 0 0 0 0-16zM12 8v4l3 2",
  right: "M5 12h14M13 6l6 6-6 6",
  left: "M19 12H5M11 6l-6 6 6 6",
  world: "M12 4a8 8 0 1 0 0 16 8 8 0 0 0 0-16zM4 12h16M12 4c2.5 2.6 2.5 13.4 0 16M12 4c-2.5 2.6-2.5 13.4 0 16",
  bring: "M12 4a8 8 0 1 0 8 8M20 4l-7 7M13 6v5h5",
  user: "M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM5 20a7 7 0 0 1 14 0",
  transfer: "M4 8h13M13 4l4 4-4 4M20 16H7M11 12l-4 4 4 4",
  folder: "M4 7a2 2 0 0 1 2-2h4l2 2h6a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2z",
  undo: "M9 7L5 11l4 4M5 11h9a5 5 0 0 1 0 10h-3",
  more: "M6 12h.01M12 12h.01M18 12h.01",
  check: "M5 12.5l4.5 4.5L19 7.5",
  wifi: "M5 10a10 10 0 0 1 14 0M8 13.5a6 6 0 0 1 8 0M12 17h.01",
};
function savesIcon(name, className) {
  // drawn as the menu's pictures are: in their namespace (the page names no address of its own)
  const ns = document.querySelector("nav svg").namespaceURI, svg = document.createElementNS(ns, "svg"), path = document.createElementNS(ns, "path");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("aria-hidden", "true");
  svg.setAttribute("class", "saves-ic" + (className ? " " + className : ""));
  path.setAttribute("d", savesIcons[name] || "");
  svg.append(path);
  return svg;
}
function savesButton(text, disabled, onClick, title, icon) {
  const button = document.createElement("button");
  button.type = "button";
  button.textContent = text;
  if (icon) button.prepend(savesIcon(icon));
  button.disabled = disabled;
  if (title) button.title = title;
  button.addEventListener("click", onClick);
  return button;
}

// an action of saves.go: the page waits for it, then says how it went
async function savesRun(call, done, transfer) {
  if (saves.busy) { toast(t("savesErrBusy")); return; }
  saves.busy = true;
  saves.transfer = transfer || null;
  paintSaves();
  const r = await call().catch(error => ({ error: "io", message: message(error) }));
  saves.busy = false;
  saves.transfer = null;
  if (r && r.error) toast(savesErrorText(r.error, r.code, r.message));
  else if (done) toast(done(r));
  saves.view = null;
  await loadSaves();
}

function savesBackup(s, kind) {
  return savesRun(() => go.call("SavesBackup", saves.user, s.title_id, s.dir, kind, saves.drive), () => t("savesBackupStarted"));
}
function savesDownload(b) {
  return savesRun(() => go.call("SavesDownload", b.drive, b.name, b.size || 0), r => t("savesDownloaded") + " " + ltr(r.path),
    { kind: "download", name: b.name, done: 0, total: b.size || 0 });
}
// a game's backups (the newest of each save) down to this PC as one zip
function savesDownloadAll(game, newest) {
  const name = savesZipFileName(game.tid, saves.user, new Date());
  return savesRun(() => go.call("SavesDownloadZip", name, newest.map(b => ({ drive: b.drive, name: b.name, size: b.size }))),
    () => t("savesZipDone"), { kind: "download", name, done: 0, total: 0, group: true });
}
// a zip of this PC back into its backups, in the saves folder; with upload, each one then goes up to the console
async function savesUnzip(f, upload) {
  if (saves.busy) { toast(t("savesErrBusy")); return; }
  saves.busy = true;
  paintSaves();
  const fail = r => (r && r.error ? savesErrorText(r.error, r.code, r.message) : "");
  let r = await go.call("SavesUnzip", f.path).catch(error => ({ error: "io", message: message(error) }));
  let said = fail(r);
  if (!said && upload) {
    const folder = f.path.slice(0, f.path.length - f.name.length);
    for (const name of r.names || []) {
      saves.transfer = { kind: "upload", name, done: 0, total: 0 };
      paintSavesJob();
      const up = await go.call("SavesUpload", folder + name).catch(error => ({ error: "io", message: message(error) }));
      // one the console has already is no failure of the group
      if (up && up.error && !(up.error === "console" && up.code === "exists") && up.error !== "exists") { said = name + ": " + fail(up); break; }
    }
  }
  saves.busy = false;
  saves.transfer = null;
  toast(said || t(upload ? "savesUploaded" : "savesUnzipDone"));
  saves.view = null;
  await loadSaves();
}

// A backup of the whole game: one of each of its saves, one after another (kind "encrypted" or "decrypted"), which
// the list then shows as one backup of the game. It stops at the first that fails.
async function savesBackupAll(game, kind) {
  if (saves.busy) { toast(t("savesErrBusy")); return; }
  if (!savesBackupTodo(game).length) return;
  saves.busy = true;
  paintSaves();
  const made = await savesBackupSteps(game, kind);
  saves.busy = false;
  toast(made.said || t("savesBackedUp") + " " + made.done + "/" + made.total);
  saves.view = null;
  await loadSaves();
  // the names of the backups made, all of them or none: what a chain goes on with
  return !made.said && made.names.length === made.total ? made.names : null;
}
// the saves of a game a backup can be made of: those with their image, not broken
function savesBackupTodo(game) {
  return game.saves.map(entry => entry.save).filter(s => s.size != null && !s.broken);
}
// The backups of a whole game, one after another, with nothing said on the page (savesBackupAll and a batch say it):
// said "" when every one was made (names: theirs), else why it stopped; done of total.
// uid and drive: the user and the drive of a batch, which keeps the ones it began with; else the ones shown.
async function savesBackupSteps(game, kind, uid = saves.user, drive = saves.drive) {
  const todo = savesBackupTodo(game), names = [];
  let said = "", done = 0;
  for (const s of todo) {
    const before = (savesData().last || {}).seq;
    const r = await go.call("SavesBackup", uid, s.title_id, s.dir, kind, drive).catch(error => ({ error: "io", message: message(error) }));
    if (r && r.error) { said = s.dir + ": " + savesErrorText(r.error, r.code, r.message); break; }
    const last = await savesJobEnd(before);
    if (!last || last.end !== "done") { said = s.dir + ": " + savesJobFailed(last); break; }
    if (last.name) names.push(last.name);
    done++;
  }
  return { said, done, total: todo.length, names };
}

// The game of the list as it is now (after a backup the list was asked again).
function savesGameNow(tid) {
  return saves.shown ? saves.shown.groups.games.find(g => g.tid === tid) : null;
}
// Pass the game's saves somewhere else in one go: a copy of all of them for another user is made, then the Restore
// dialog opens on where they go (the same game of another region, or another user's saves), to be confirmed there.
async function savesSendTo(tid, into, user) {
  const game = savesGameNow(tid);
  if (!game) return;
  const names = await savesBackupAll(game, "decrypted");
  if (!names) return;
  // the backups just made, by their names in a list asked now: never an older copy that happens to be the newest
  const view = await savesFresh(), made = view ? savesMade(view.data.backups, names) : null;
  if (!made) { toast(savesErrorText("unreachable")); return; }
  await savesRestoreAll({ tid, saves: [] }, made, into, user);
}
// Pass the game's saves to another console: an exact copy of all of them is made, it comes down to this PC, and the
// transfer's dialog opens with it (savesTransfer sends the game's exact backups together).
async function savesSendToConsole(tid) {
  const game = savesGameNow(tid);
  if (!game) return;
  const names = await savesBackupAll(game, "encrypted");
  if (!names) return;
  const view = await savesFresh(), made = view ? savesMade(view.data.backups, names) : null;
  if (!made) { toast(savesErrorText("unreachable")); return; }
  saves.busy = true;
  let said = "";
  for (const backup of made) {
    saves.transfer = { kind: "download", name: backup.name, done: 0, total: 0 };
    paintSavesJob();
    const r = await go.call("SavesDownload", backup.drive, backup.name, backup.size).catch(error => ({ error: "io", message: message(error) }));
    if (r && r.error && r.error !== "exists") { said = backup.name + ": " + savesErrorText(r.error, r.code, r.message); break; }
  }
  saves.busy = false;
  saves.transfer = null;
  const after = said ? null : await savesFresh();
  if (said || !after) { toast(said || savesErrorText("unreachable")); saves.view = null; await loadSaves(); return; }
  const file = (after.files || []).find(f => f.name === made[0].name);
  if (!file) { toast(t("savesErrIo")); return; }
  await savesTransfer(file);
}
// A copy that is only on this PC up to the console: its zip's backups, or its loose files one after another.
async function savesUploadCopy(copy) {
  if (copy.zips.length) return savesUnzip(copy.zips[0], true);
  if (saves.busy) { toast(t("savesErrBusy")); return; }
  saves.busy = true;
  let said = "";
  for (const f of copy.loose) {
    saves.transfer = { kind: "upload", name: f.name, done: 0, total: 0 };
    paintSavesJob();
    const up = await go.call("SavesUpload", f.path).catch(error => ({ error: "io", message: message(error) }));
    if (up && up.error && !(up.error === "console" && up.code === "exists") && up.error !== "exists") { said = f.name + ": " + savesErrorText(up.error, up.code, up.message); break; }
  }
  saves.busy = false;
  saves.transfer = null;
  toast(said || t("savesUploaded"));
  saves.view = null;
  await loadSaves();
}

// What a console job did, once its list says it is over: no job at work, and what it did last is another thing than
// before it was asked (its seq); null while it is not (also for a console that started again and did nothing).
function savesJobOver(data, before) {
  return data && !data.job && data.last && data.last.seq !== before ? data.last : null;
}
// The backups of these names in a list of the console's, in the list's order; null unless every one is there.
function savesMade(backups, names) {
  const made = (backups || []).filter(b => names.includes(b.name));
  return names.length && made.length === names.length ? made : null;
}
// What the console did last, once its job at work is over (asked every second). A list that cannot be asked a few
// times in a row, or a console with no job that never says it did anything (it started again), ends the wait:
// null, which is the connection's fault and not the job's.
async function savesJobEnd(before) {
  let failed = 0, idle = 0;
  for (;;) {
    await new Promise(resolve => setTimeout(resolve, 1000));
    const view = await go.call("SavesList").catch(() => null);
    if (!view || view.error || !view.data) {
      if (++failed >= 6) return null;
      continue;
    }
    failed = 0;
    saves.view = view;
    if (state.section === "saves") paintSavesJob();
    const over = savesJobOver(view.data, before);
    if (over) return over;
    if (!view.data.job && ++idle >= 20) return null;
    if (view.data.job) idle = 0;
  }
}
// what to say of a job whose end did not come (savesJobEnd gave null) or was not "done"
function savesJobFailed(last) {
  return last ? savesErrorText("console", last.code || last.end || "", last.detail || "") : savesErrorText("unreachable");
}
// The console's list asked now, whatever the timer is doing, and painted: after a chain of jobs the page must show
// what they made before the next step reads it. null when it cannot be asked.
async function savesFresh() {
  const view = await go.call("SavesList").catch(() => null);
  if (!view || view.error || !view.data) return null;
  saves.view = view;
  if (state.section === "saves") paintSaves();
  return view;
}
// Restore a whole game: the game and the user are asked as for one backup; then each save's backup goes into the save
// of the same name, one after another, and it stops at the first that fails (what went before stays restored: the
// console kept its automatic backup of each).
async function savesRestoreAll(game, only, prefer, preferUser) {
  // only: the backups to put back (one copy of the game, or what Undo puts back)
  const planFor = (tid, uid) => savesPlanFor(only, savesData().users || [], tid, uid);
  const users = savesData().users || [], dialog = $("saves-restore-dialog");
  const gameSelect = $("saves-restore-game"), userSelect = $("saves-restore-user"), dirSelect = $("saves-restore-dir"), goButton = $("saves-restore-go");
  const first = only.map(b => savesSlotOf(b.name)).find(Boolean);
  if (!first) return;
  // the games any of its backups may go into: the related ones first, as for one backup
  const open = { tid: game.tid, dir: first.dir, uid: first.uid, kind: "o" };
  const games = savesRestoreGames(users, open).filter(([tid]) => users.some(u => planFor(tid, u.uid).length));
  if (!games.length) { toast(t("savesNeedSlot")); return; }
  // asked for a game or a user that cannot take it (no save of the same name there): said, never opened on another
  if ((prefer && !games.some(g => g[0] === prefer)) || (preferUser && !planFor(prefer || game.tid, preferUser).length)) { toast(t("savesNeedSlot")); return; }
  const known = savesKnownNames(), names = savesNames(users, known);
  for (const item of games) item[1] = savesGameText(item[0], names.get(item[0]), savesRegion(item[0]));
  const choice = savesRestoreChoice(games, open, savesRelatedGames(games, open, names, users, known, saves.titles), prefer);
  savesFill(gameSelect, choice.items, choice.value);
  $("saves-restore-game-box").hidden = false;
  dirSelect.parentElement.hidden = true;
  let plan = [];
  const paint = () => {
    const choices = users.filter(u => planFor(gameSelect.value, u.uid).length).map(u => [u.uid, u.uid]);
    const now = userSelect.value || preferUser || "";
    savesFill(userSelect, choices, choices.some(c => c[0] === now) ? now : choices.some(c => c[0] === saves.user) ? saves.user : choices.length ? choices[0][0] : "");
    plan = gameSelect.value && userSelect.value ? planFor(gameSelect.value, userSelect.value) : [];
    goButton.disabled = !plan.length;
    goButton.textContent = savesRestoreLabel(t("savesRestore"), plan.length ? gameSelect.value : "", savesRegion(gameSelect.value));
    $("saves-restore-text").textContent = plan.length ? t("savesAllRestoreAsk") + " " + gameSelect.value + " · " + t("savesUser") + " " + userSelect.value + ": " + plan.map(x => x.dir).join(", ") + "."
      : t("savesChooseGame");
    const notes = [t("savesAutoNote")];
    if (plan.length && gameSelect.value !== game.tid) notes.push(t("savesOtherGameNote"));
    $("saves-restore-note").textContent = notes.join(" ");
  };
  gameSelect.onchange = () => {
    if (gameSelect.value === "*") savesFill(gameSelect, savesRestoreChoice(games, { tid: "" }).items, "");
    paint();
  };
  userSelect.onchange = paint;
  userSelect.value = "";
  paint();
  const answer = await ask(dialog);
  dirSelect.parentElement.hidden = false;
  if (answer !== "go" || !plan.length) return;
  if (saves.busy) { toast(t("savesErrBusy")); return; }
  const tid = gameSelect.value, uid = userSelect.value;
  saves.busy = true;
  paintSaves();
  const put = await savesRestoreSteps(plan, tid, uid);
  saves.busy = false;
  toast(put.said || t("savesAllRestored") + " " + put.done + "/" + plan.length);
  saves.view = null;
  await loadSaves();
}
// A plan of restores into the game tid of the user uid, one after another, with nothing said on the page: said "" when
// all of it went, else why it stopped (what went before stays restored); done of them.
async function savesRestoreSteps(plan, tid, uid) {
  let said = "", done = 0;
  for (const step of plan) {
    const before = (savesData().last || {}).seq;
    const r = await go.call("SavesRestore", step.backup.drive, step.backup.name, uid, tid, step.dir, tid !== step.slot.tid).catch(error => ({ error: "io", message: message(error) }));
    if (r && r.error) { said = step.dir + ": " + savesErrorText(r.error, r.code, r.message); break; }
    const last = await savesJobEnd(before);
    if (!last || last.end !== "done") { said = step.dir + ": " + savesJobFailed(last); break; }
    done++;
  }
  return { said, done };
}

// ---- Several games at once (the batch) and the history of what was done ----
// The list of games takes ticks ("Choose several"); one action then runs on every game ticked, one after another,
// with one view of how it goes, a short list of how each ended, and a record of each in the history (saveshistory.go).

// the games ticked, with tid ticked or unticked: a game only, never what belongs to no game ("*loose", "*other")
function savesBatchToggle(picked, tid) {
  const next = new Set(picked);
  if (!tid || tid.startsWith("*")) return next;
  if (next.has(tid)) next.delete(tid); else next.add(tid);
  return next;
}
// the games ticked that the list still has
function savesBatchKept(picked, items) {
  return new Set([...picked].filter(tid => items.some(item => item.tid === tid)));
}
// the games ticked, and every game shown (as the search and the filter leave the list)
function savesBatchAll(picked, shown) {
  return new Set([...picked, ...shown.map(item => item.tid).filter(tid => !tid.startsWith("*"))]);
}
// the games ticked in the order of the list
function savesBatchOrder(picked, items) {
  return items.map(item => item.tid).filter(tid => picked.has(tid));
}
// the backups of names into the game tid of the user uid: each into the save of the same name there, those that may
function savesBatchInto(backups, users, tid, uid) {
  const plan = [];
  for (const backup of backups) {
    const slot = savesSlotOf(backup.name);
    if (slot && savesRestoreTargets(users, slot, tid, uid).includes(slot.dir)) plan.push({ backup, slot, dir: slot.dir });
  }
  return plan;
}
// What an action would do with the game tid, for the user uid: can (false with why, a text's key, when the game has
// nothing for it) and what it needs. "backup" and "console" (an exact copy, down to this PC, ready for the transfer)
// need a save with its image; "download" and "restore" the game's newest copy on the console (backups; plan: each
// file into the user's own save of the same name); "region" one other game on the console that is the same game
// (into): with two or more, which one is asked on the game's own page.
function savesBatchStep(action, tid, groups, users, uid, names, known, titles) {
  const game = groups.games.find(g => g.tid === tid);
  const live = game ? game.saves.filter(entry => entry.save.size != null && !entry.save.broken && !entry.save.dir.startsWith("sce_bu_")) : [];
  const no = why => ({ can: false, why });
  // a PS4 save is not sent to another console (as the game's own page has it)
  if (action === "console" && tid.startsWith("CUSA")) return no("savesErrPs4Convert");
  if (action === "backup" || action === "console") return live.length ? { can: true, game } : no("savesBatchNoSaves");
  if (action === "download") {
    const sets = game ? savesSets(game) : [];
    return sets.length ? { can: true, game, backups: sets[0].items.map(item => item.backup) } : no("savesBatchNoCopies");
  }
  if (action === "restore") {
    // the newest copy of each save, as Restore on the game's own page (a copy of one save only is still the newest of that one)
    const plan = game ? savesRestoreAllPlan(game, users, tid, uid) : [];
    return plan.length ? { can: true, game, plan } : no("savesBatchNoCopies");
  }
  if (action === "region") {
    if (!live.length) return no("savesBatchNoSaves");
    const others = groups.games.filter(other => savesSameGame(tid, other.tid, names, known, titles));
    if (!others.length) return no("savesBatchNoRegion");
    // with nobody choosing the game it writes over, only a game the table of titles says is the same one (never one
    // that is only named alike), and only when there is just one
    const concept = id => (titles && titles[id] && titles[id].concept) || "";
    if (others.length > 1 || !concept(tid) || concept(tid) !== concept(others[0].tid)) return no("savesBatchManyRegions");
    return { can: true, game, into: others[0].tid };
  }
  return no("savesBatchNoSaves");
}
// how the games of a batch ended: ok, fail, skip, and left (not ended yet)
function savesBatchCount(items) {
  const n = { ok: 0, fail: 0, skip: 0, left: 0 };
  for (const item of items) if (item.state in n) n[item.state]++; else n.left++;
  return n;
}
function savesBatchSaid(items) {
  const n = savesBatchCount(items), said = [n.ok + " " + t("savesBatchWell")];
  if (n.fail) said.push(n.fail + " " + t("savesBatchBad"));
  if (n.skip) said.push(n.skip + " " + t("savesBatchSkipped"));
  return t("savesBatchDone") + " " + said.join(", ");
}
// the games to try again: those that failed (one skipped had nothing for the action)
function savesBatchAgain(items) {
  return items.filter(item => item.state === "fail").map(item => item.tid);
}
// the history's records of a batch: one for each game that ended
function savesBatchRecords(batch) {
  return batch.items.filter(item => ["ok", "fail", "skip"].includes(item.state)).map(item => ({ at: batch.at, action: batch.action, titleId: item.tid,
    name: item.name || "", result: item.state, detail: item.state === "ok" ? "" : item.text || "" }));
}
// the history as its search (a name or a title id) and its filter ("all", "ok", "fail", "skip") leave it
function savesHistoryShown(entries, query, result) {
  const typed = String(query || "").trim(), key = savesNameKey(typed);
  return (entries || []).filter(e => (result === "all" || !result || e.result === result) &&
    (!typed || (!!key && (savesNameKey(e.name || "").includes(key) || savesNameKey(e.titleId || "").includes(key)))));
}
// a line of the history: when, the game, what was asked, and why it did not go
function savesHistoryLine(e) {
  return [savesDate(e.at), e.name || e.titleId, t("savesHistAct_" + e.action), e.detail || ""];
}

function savesEl(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text != null) node.textContent = text;
  return node;
}
// the bar of the games ticked, under the list
function paintSavesBatchBar(items) {
  const on = !!saves.picking, shown = saves.shown;
  $("saves-batch-toggle").textContent = t(on ? "savesBatchPickDone" : "savesBatchPick");
  $("saves-batch-toggle").classList.toggle("on", on);
  $("saves-batch-bar").hidden = !on;
  if (!on || !shown) return;
  // a list that could not be asked says nothing of which games are left
  if (!shown.failed) saves.picked = savesBatchKept(saves.picked, shown.items);
  const n = saves.picked.size, off = saves.busy || shown.failed || shown.blocked || !n;
  $("saves-batch-count").textContent = t("savesBatchChosen") + " " + n;
  $("saves-batch-all").disabled = !items.some(item => !item.tid.startsWith("*") && !saves.picked.has(item.tid));
  $("saves-batch-none").disabled = !n;
  for (const action of ["backup", "download", "restore", "region", "console"]) $("saves-batch-" + action).disabled = off;
}
// a game's tick in the list
function savesBatchTick(item) {
  const box = document.createElement("input");
  box.type = "checkbox";
  box.className = "saves-batch-tick";
  box.checked = saves.picked.has(item.tid);
  box.setAttribute("aria-label", savesSideName(item));
  box.addEventListener("change", () => { saves.picked = savesBatchToggle(saves.picked, item.tid); paintSavesSide(); });
  return box;
}
// the view of a batch: while it runs, which game it is on and how many are done; then how each ended
function paintSavesBatch() {
  const batch = saves.batch;
  if (!batch) return;
  const n = savesBatchCount(batch.items), ended = batch.items.length - n.left;
  $("saves-batch-title").textContent = batch.over ? savesBatchSaid(batch.items) : t("savesHistAct_" + batch.action) + " · " + t("savesBatchRunning") + " " + ended + "/" + batch.items.length;
  const part = batch.items.length ? ended / batch.items.length : 0;
  $("saves-batch-bar-fill").style.transform = "scaleX(" + part + ")";
  $("saves-batch-progress").setAttribute("aria-valuenow", String(Math.round(part * 100)));
  const marks = { ok: "✔", fail: "✖", skip: "–", run: "⟳", wait: "·" };
  $("saves-batch-list").replaceChildren(...batch.items.map(item => {
    const line = savesEl("li", "saves-batch-line " + item.state);
    line.append(savesEl("span", "saves-batch-mark", marks[item.state] || "·"), savesEl("b", "", item.name || item.tid), savesEl("span", "muted", item.text || ""));
    return line;
  }));
  $("saves-batch-stop").hidden = batch.over;
  $("saves-batch-stop").disabled = batch.stop;
  $("saves-batch-again").hidden = !batch.over || !savesBatchAgain(batch.items).length;
  $("saves-batch-close").hidden = !batch.over;
}
// One game of a batch: what it did, as { state: "ok" | "fail" | "skip", text }.
// batch: its user and drive, the ones it began with (the page's own may change while it runs); skip: the saves of this
// game an earlier try already wrote, which are not written again (the console's Undo keeps what was there first).
async function savesBatchOne(action, tid, batch, skip) {
  const fail = (text, dirs) => ({ state: "fail", text, dirs: dirs || [] });
  const left = plan => plan.filter(step => !(skip || []).includes(step.dir));
  // the console's list as it is now (the games before this one changed it), whatever section is shown
  const view = await savesFresh();
  if (!view) return fail(savesErrorText("unreachable"));
  const users = view.data.users || [], known = savesKnownNames(), names = savesNames(users, known), uid = batch.uid;
  if (!users.some(u => u.uid === uid)) return fail(savesErrorText("unreachable"));
  const groups = savesGroups((users.find(u => u.uid === uid) || {}).saves || [], view.data.backups || [], uid, known);
  const step = savesBatchStep(action, tid, groups, users, uid, names, known, saves.titles);
  if (!step.can) return { state: "skip", text: t(step.why) };
  const ok = { state: "ok", text: t("savesBatchOk_" + action) };
  if (action === "backup") {
    const made = await savesBackupSteps(step.game, "decrypted", uid, batch.drive);
    return made.said ? fail(made.said) : ok;
  }
  if (action === "download") {
    const name = savesZipFileName(tid, uid, new Date());
    saves.transfer = { kind: "download", name, done: 0, total: 0, group: true };
    const r = await go.call("SavesDownloadZip", name, step.backups.map(b => ({ drive: b.drive, name: b.name, size: b.size }))).catch(error => ({ error: "io", message: message(error) }));
    saves.transfer = null;
    return r && r.error ? fail(savesErrorText(r.error, r.code, r.message)) : ok;
  }
  if (action === "restore") {
    const plan = left(step.plan), put = await savesRestoreSteps(plan, tid, uid);
    return put.said ? fail(put.said, plan.slice(0, put.done).map(x => x.dir)) : ok;
  }
  // the two that begin with a copy made now: the files of the save for another region's game, the image for another console
  const made = await savesBackupSteps(step.game, action === "region" ? "decrypted" : "encrypted", uid, batch.drive);
  if (made.said || made.names.length !== made.total) return fail(made.said || savesErrorText("unreachable"));
  const after = await savesFresh(), list = after ? savesMade(after.data.backups, made.names) : null;
  if (!list) return fail(savesErrorText("unreachable"));
  if (action === "region") {
    const plan = left(savesBatchInto(list, after.data.users || [], step.into, uid));
    if (!plan.length) return fail(t("savesNeedSlot"));
    const put = await savesRestoreSteps(plan, step.into, uid);
    return put.said ? fail(put.said, plan.slice(0, put.done).map(x => x.dir)) : { state: "ok", text: t("savesBatchOk_region") + " " + step.into, into: step.into };
  }
  for (const backup of list) {
    saves.transfer = { kind: "download", name: backup.name, done: 0, total: 0 };
    const r = await go.call("SavesDownload", backup.drive, backup.name, backup.size).catch(error => ({ error: "io", message: message(error) }));
    saves.transfer = null;
    if (r && r.error && r.error !== "exists") return fail(backup.name + ": " + savesErrorText(r.error, r.code, r.message));
  }
  return ok;
}
// An action on every game ticked (tids, in the list's order), one after another; a game that fails does not stop the
// rest. Restore and the other region write over saves: asked once, before any of it (asked: already said yes).
// prior: the batch tried again (its user and drive, and what it already wrote of each game).
async function savesBatchRun(action, tids, asked, prior) {
  if (saves.busy) { toast(t("savesErrBusy")); return; }
  if (!tids.length || !saves.shown) return;
  // the user, the drive and the games' names as they are when it is asked for: they stay through all of it
  const uid = prior ? prior.uid : saves.user, drive = prior ? prior.drive : saves.drive, all = saves.shown.items;
  const nameOf = tid => (all.find(item => item.tid === tid) || {}).name || "";
  if (!uid) return;
  if (!asked && (action === "restore" || action === "region")) {
    // what it writes over is said: the user, how many games, and which
    $("saves-batch-ask-text").textContent = t(action === "restore" ? "savesBatchAskRestore" : "savesBatchAskRegion") + " " + tids.length + " · " + t("savesUser") + " " + uid + ". " + t("savesAutoNote");
    $("saves-batch-ask-list").replaceChildren(...tids.map(tid => savesEl("li", "", nameOf(tid) ? nameOf(tid) + " · " + tid : tid)));
    if (await ask($("saves-batch-ask")) !== "go") return;
    if (saves.busy) { toast(t("savesErrBusy")); return; }
  }
  const before = tid => (prior ? (prior.items.find(item => item.tid === tid) || {}).dirs : null) || [];
  const batch = saves.batch = { action, uid, drive, at: Math.floor(Date.now() / 1000), stop: false, over: false,
    items: tids.map(tid => ({ tid, name: nameOf(tid), state: "wait", text: "", dirs: before(tid) })) };
  // the games this batch wrote over (the other region's): one of them is not then passed back over the first
  const written = new Set();
  saves.busy = true;
  paintSaves();
  paintSavesBatch();
  const dialog = $("saves-batch-dialog");
  if (!dialog.open) showModal(dialog);
  for (const item of batch.items) {
    let end;
    if (batch.stop) end = { state: "skip", text: t("savesBatchStopped") };
    else if (written.has(item.tid)) end = { state: "skip", text: t("savesBatchManyRegions") };
    else {
      item.state = "run";
      paintSavesBatch();
      end = await savesBatchOne(action, item.tid, batch, item.dirs).catch(error => ({ state: "fail", text: message(error) }));
      saves.transfer = null;
    }
    item.state = end.state;
    item.text = end.text;
    item.dirs = [...item.dirs, ...(end.dirs || [])];
    if (end.into) written.add(end.into);
    // kept as each game ends: closing MaxPack part of the way loses none of what was done
    await go.call("SavesHistoryAdd", savesBatchRecords({ action, at: batch.at, items: [item] })).catch(() => {});
    paintSavesBatch();
  }
  saves.busy = false;
  batch.over = true;
  saves.view = null;
  await loadSaves();
  paintSavesBatch();
}
function savesBatchStart(action) {
  if (!saves.shown) return;
  return savesBatchRun(action, savesBatchOrder(saves.picked, saves.shown.items), false);
}
// the history: read when it opens, then as its search and filter leave it
async function savesHistoryOpen() {
  saves.history = await go.call("SavesHistory").catch(() => []) || [];
  $("saves-history-search").value = "";
  $("saves-history-filter").value = "all";
  paintSavesHistory();
  showModal($("saves-history-dialog"));
}
function paintSavesHistory() {
  const shown = savesHistoryShown(saves.history || [], $("saves-history-search").value, $("saves-history-filter").value);
  const marks = { ok: "✔", fail: "✖", skip: "–" };
  $("saves-history-none").hidden = shown.length > 0;
  $("saves-history-list").replaceChildren(...shown.map(e => {
    const [when, game, what, why] = savesHistoryLine(e), line = savesEl("li", "saves-batch-line " + e.result);
    line.append(savesEl("span", "saves-batch-mark", marks[e.result] || "·"), savesEl("span", "muted saves-history-when", when), savesEl("b", "", game),
      savesEl("span", "", what), savesEl("span", "muted", why));
    if (e.name) line.title = e.titleId;
    return line;
  }));
}
function wireSavesBatch() {
  $("saves-batch-toggle").addEventListener("click", () => { saves.picking = !saves.picking; if (!saves.picking) saves.picked = new Set(); paintSavesSide(); });
  $("saves-batch-all").addEventListener("click", () => {
    if (saves.shown) saves.picked = savesBatchAll(saves.picked, savesSideShown(saves.shown.items, saves.query, saves.filter));
    paintSavesSide();
  });
  $("saves-batch-none").addEventListener("click", () => { saves.picked = new Set(); paintSavesSide(); });
  for (const action of ["backup", "download", "restore", "region", "console"]) $("saves-batch-" + action).addEventListener("click", () => savesBatchStart(action));
  $("saves-batch-stop").addEventListener("click", () => { if (saves.batch) { saves.batch.stop = true; paintSavesBatch(); } });
  $("saves-batch-again").addEventListener("click", () => { if (saves.batch && saves.batch.over) savesBatchRun(saves.batch.action, savesBatchAgain(saves.batch.items), true, saves.batch); });
  $("saves-batch-close").addEventListener("click", () => $("saves-batch-dialog").close());
  // while it runs the view stays: Escape does not put it away
  $("saves-batch-dialog").addEventListener("cancel", event => { if (saves.batch && !saves.batch.over) event.preventDefault(); });
  // and if it is put away all the same (a second Escape), it comes back: a batch at work is never out of sight
  $("saves-batch-dialog").addEventListener("close", () => { if (saves.batch && !saves.batch.over) showModal($("saves-batch-dialog")); });
  $("saves-history-open").addEventListener("click", savesHistoryOpen);
  $("saves-history-search").addEventListener("input", paintSavesHistory);
  $("saves-history-filter").addEventListener("change", paintSavesHistory);
}

function savesUpload(path) {
  const name = baseName(path);
  return savesRun(() => go.call("SavesUpload", path), () => t("savesUploaded"), { kind: "upload", name, done: 0, total: 0 });
}
async function savesUploadOther() {
  const path = await go.call("SavesChoose").catch(error => { toast(message(error)); return ""; });
  if (path) await savesUpload(path);
}

// the game the list is on: the one asked for (saves.wanted: the game of a save just added) once the list has it,
// which is then asked no more; else the one chosen
function savesWanted(items) {
  if (saves.wanted && items.some(item => item.tid === saves.wanted)) { saves.selected = saves.wanted; saves.wanted = ""; }
  return saves.selected;
}
// what SavesImport did (savesimport.go), in the language: the copies made, or that they were here already, and what
// the file had that was left (a save still sealed by its console; one that could not be read)
function savesImportText(res) {
  if (res.error === "nothing") return t("savesImportNothing");
  const skipped = res.skipped || [], said = [];
  // an error part of the way: what was made before it is said too
  if (res.error) return (res.made ? t("savesImported") + " " + res.made + ". " : "") + savesErrorText(res.error, "", res.message);
  if (res.made) said.push(t("savesImported") + " " + res.made);
  // the ones that were here already are said too, alone or beside the new ones
  if ((res.names || []).length > (res.made || 0)) said.push(t("savesImportThere"));
  if (skipped.some(s => s.why === "encrypted")) said.push(t("savesImportSealed"));
  if (skipped.some(s => s.why !== "encrypted")) said.push(t("savesImportLeft"));
  return said.join(" ");
}
// what the files dropped on the Saves section are for: a backup goes up to the console (upload), a zip is taken in
// as the button "Add a save from someone else" does (take); other: how many are neither
function savesDropPlan(paths) {
  const plan = { upload: [], take: [], other: 0 };
  for (const p of paths || []) {
    if (/\.mpsave$/i.test(p)) plan.upload.push(p);
    else if (/\.zip$/i.test(p)) plan.take.push(p);
    else plan.other++;
  }
  return plan;
}
// a save somebody else made (a zip, or a copy): into the saves folder of this PC, and the list opens on its game
async function savesImport() {
  const path = await go.call("SavesChooseImport").catch(error => { toast(message(error)); return ""; });
  if (path) await savesImportFile(path);
}
async function savesImportFile(path) {
  // one at a time: a second one beside it could make the same copy twice
  if (saves.importing) return;
  saves.importing = true;
  $("saves-import").disabled = true;
  const res = await go.call("SavesImport", path).catch(error => ({ error: "io", message: message(error) }));
  saves.importing = false;
  $("saves-import").disabled = false;
  toast(savesImportText(res));
  // the list opens on the game of what came, as soon as it has it (a list asked before the copy was there does not)
  const slot = savesSlotOf((res.names || [])[0]);
  if (slot) saves.wanted = slot.tid;
  await loadSaves();
  if (state.section === "saves" && saves.view) paintSaves();
}

// the saves of the game tid of the user uid that the backup of slot may be restored into: one with its image, not
// broken, never the system's spare; an exact backup only its own save
function savesRestoreTargets(users, slot, tid, uid) {
  return ((users.find(u => u.uid === uid) || {}).saves || []).filter(s => s.title_id === tid && !s.broken && s.size != null &&
    !s.dir.startsWith("sce_bu_") && (slot.kind === "o" || (tid === slot.tid && uid === slot.uid && s.dir === slot.dir))).map(s => s.dir);
}
// the games a backup may be restored into, as [title id, text]: its own first, and for a backup for another user also
// the other games of its console (PS5 or PS4) with a save that can take it: the same game of another region has
// another title id, and only the user can tell which one that is
function savesRestoreGames(users, slot) {
  const ps4 = tid => tid.startsWith("CUSA"), names = new Map();
  for (const u of users) {
    for (const s of u.saves || []) {
      if (ps4(s.title_id) !== ps4(slot.tid) || (slot.kind !== "o" && s.title_id !== slot.tid)) continue;
      if (!names.has(s.title_id) && savesRestoreTargets(users, slot, s.title_id, u.uid).length) names.set(s.title_id, s.main_title || "");
    }
  }
  return [...names.keys()].sort((a, b) => (b === slot.tid) - (a === slot.tid) || (a < b ? -1 : a > b ? 1 : 0))
    .map(tid => [tid, names.get(tid) ? tid + " · " + names.get(tid) : tid]);
}

// what the Restore dialog opens on: the backup's own game when it has a save here; with that one gone, no game at
// all until the user chooses one of the others (another game is never chosen for them). shown: the games offered at
// first (the related ones); when it leaves some out, a last line ("*") asks for all of them.
// prefer: the game whose page asked for it (a backup of the same game of another region, shown there): the dialog
// opens on that one when it may take the backup.
function savesRestoreChoice(games, slot, shown, prefer) {
  const list = shown || games, own = list.some(g => g[0] === slot.tid);
  const items = own ? [...list] : [["", t("savesChooseGame")], ...list];
  if (list.length < games.length) items.push(["*", t("savesOtherGames")]);
  return { items, value: prefer && list.some(g => g[0] === prefer) ? prefer : own ? slot.tid : "" };
}
// Whether two title ids are the same game of two regions, surely enough to show one's backups on the other's page:
// the table's concept where both have one; else two names the console or the table gives (known) that look alike.
function savesSameGame(a, b, names, known, titles) {
  if (a === b) return false;
  const concept = tid => (titles && titles[tid] && titles[tid].concept) || "";
  if (concept(a) && concept(b)) return concept(a) === concept(b);
  return !!(known && known.get(a) && known.get(b)) && savesRelatedNames(names.get(a) || "", names.get(b) || "");
}
// a name without what regions write differently: its letters and digits, small
function savesNameKey(name) {
  return String(name || "").normalize("NFKD").toLowerCase().replace(/[^\p{L}\p{N}]/gu, "");
}
// whether two names may be the same game's in two regions: the same letters, or names that begin alike for most of
// their length and both end differently in a few letters ("Part I", "Parte I"). A name that only goes on is a sequel
// or another edition ("Hades", "Hades II"), and no name at all says nothing.
function savesRelatedNames(a, b) {
  const x = savesNameKey(a), y = savesNameKey(b);
  if (!x || !y) return false;
  if (x === y) return true;
  let n = 0;
  while (n < x.length && n < y.length && x[n] === y[n]) n++;
  const rest = [x.length - n, y.length - n];
  return n >= 6 && n >= 0.6 * Math.min(x.length, y.length) && rest[0] > 0 && rest[1] > 0 && rest[0] <= 6 && rest[1] <= 6;
}
// the games' names by title id, from the saves of every user (known: the console's own names)
function savesNames(users, known) {
  const all = users.flatMap(u => u.saves || []), names = new Map();
  for (const s of all) if (!names.has(s.title_id)) names.set(s.title_id, savesGameName(s.title_id, all, known));
  return names;
}
// of the games a backup may go into, the ones that may be its own game: itself, and the ones whose name looks like
// its own. A name the console gives both games (known) is enough; one read from the saves may be a title many games
// share ("Saved data"), so it also takes a save of the same name; and so does having no name to compare.
// The table of titles (titles: by title id, {concept}) settles it where it knows both games: Sony gives a game one
// concept for all its regions.
function savesRelatedGames(games, slot, names, users, known, titles) {
  const mine = names.get(slot.tid) || "";
  const sameSave = tid => users.some(u => (u.saves || []).some(s => s.title_id === tid && s.dir === slot.dir));
  const sure = tid => !!known && !!known.get(slot.tid) && !!known.get(tid);
  const concept = tid => (titles && titles[tid] && titles[tid].concept) || "";
  return games.filter(([tid]) => {
    if (tid === slot.tid) return true;
    if (concept(slot.tid) && concept(tid)) return concept(slot.tid) === concept(tid);
    return mine && names.get(tid) ? savesRelatedNames(mine, names.get(tid)) && (sure(tid) || sameSave(tid)) : sameSave(tid);
  });
}
function savesRestoreReady(tid, uid, dir) {
  return !!(tid && uid && dir);
}

// Restore: into a save of the game of the user chosen (an exact backup only into its own save); the dialog names
// the user and the save, and says when the backup is another user's, of another save or of another game (a backup for
// another user may go into the save of the same game of another region)
async function savesRestore(b, slot) {
  const users = savesData().users || [], dialog = $("saves-restore-dialog");
  const gameSelect = $("saves-restore-game"), userSelect = $("saves-restore-user"), dirSelect = $("saves-restore-dir");
  const games = savesRestoreGames(users, slot);
  if (!games.length) { toast(t("savesNeedSlot")); return; }
  // only the games that may be the backup's own are offered at first; "other games" brings them all
  dirSelect.parentElement.hidden = false;
  const known = savesKnownNames(), names = savesNames(users, known);
  for (const game of games) game[1] = savesGameText(game[0], names.get(game[0]), savesRegion(game[0]));
  const related = savesRelatedGames(games, slot, names, users, known, saves.titles);
  const choice = savesRestoreChoice(games, slot, related), goButton = $("saves-restore-go");
  savesFill(gameSelect, choice.items, choice.value);
  // the game is asked only when there is another one to choose
  $("saves-restore-game-box").hidden = games.length < 2 && games[0][0] === slot.tid;
  const paintTargets = () => {
    const dirs = savesRestoreTargets(users, slot, gameSelect.value, userSelect.value);
    savesFill(dirSelect, dirs.map(d => [d, d]), dirs.includes(dirSelect.value) ? dirSelect.value : dirs.includes(slot.dir) ? slot.dir : dirs[0] || "");
    const ready = savesRestoreReady(gameSelect.value, userSelect.value, dirSelect.value);
    goButton.disabled = !ready;
    goButton.textContent = savesRestoreLabel(t("savesRestore"), ready ? gameSelect.value : "", savesRegion(gameSelect.value));
    $("saves-restore-text").textContent = b.name + ": " + (ready ? t("savesRestoreAsk") + " " + gameSelect.value + " " + dirSelect.value + " · " +
      t("savesUser") + " " + userSelect.value + "." : t("savesChooseGame"));
    const notes = [t("savesAutoNote")];
    if (ready && gameSelect.value !== slot.tid) notes.push(t("savesOtherGameNote"));
    if (slot.uid !== userSelect.value || dirSelect.value !== slot.dir) notes.push(t("savesTransferNote"));
    if (dirSelect.value !== slot.dir) notes.push(t("savesOtherDirNote"));
    $("saves-restore-note").textContent = notes.join(" ");
  };
  const paintUsers = () => {
    const choices = users.filter(u => savesRestoreTargets(users, slot, gameSelect.value, u.uid).length).map(u => [u.uid, u.uid]);
    const now = userSelect.value;
    savesFill(userSelect, choices, choices.some(c => c[0] === now) ? now : choices.some(c => c[0] === saves.user) ? saves.user : choices.length ? choices[0][0] : "");
    paintTargets();
  };
  gameSelect.onchange = () => {
    if (gameSelect.value === "*") savesFill(gameSelect, savesRestoreChoice(games, { tid: "" }).items, "");
    paintUsers();
  };
  userSelect.onchange = paintTargets;
  dirSelect.onchange = paintTargets;
  userSelect.value = "";
  dirSelect.value = "";
  paintUsers();
  if (await ask(dialog) !== "go") return;
  const tid = gameSelect.value, uid = userSelect.value, dir = dirSelect.value;
  if (!savesRestoreReady(tid, uid, dir)) return;
  await savesRun(() => go.call("SavesRestore", b.drive, b.name, uid, tid, dir, tid !== slot.tid), () => t("savesRestoreStarted"));
}

// whether a PS5 save of the game `from` may be converted to the title id typed: another PS5 one, PPSA and five digits
// (SavesConvert and the console check it again)
function savesConvertOk(from, typed) {
  const to = String(typed || "").trim().toUpperCase();
  return /^PPSA\d{5}$/.test(to) && to !== from && String(from).startsWith("PPSA");
}
// the title ids offered while typing: the other PS5 games with a save on the console
function savesConvertIds(users, from) {
  const ids = new Set();
  for (const u of users) for (const s of u.saves || []) if (s.title_id !== from && s.title_id.startsWith("PPSA")) ids.add(s.title_id);
  return [...ids].sort();
}

// A backup for the same game of another region: the console makes an exact backup whose image says the other title
// id (SavesConvert), for a console that has that game ("To another console" sends it). The save itself stays as it is.
async function savesConvert(s) {
  const dialog = $("saves-convert-dialog"), id = $("saves-convert-id"), go2 = $("saves-convert-go");
  // the user and the drive as they are now: the list is asked again under the dialog and may change them
  const uid = saves.user, drive = saves.drive;
  $("saves-convert-text").textContent = s.title_id + " " + s.dir + ": " + t("savesConvertText");
  $("saves-convert-ids").replaceChildren(...savesConvertIds(savesData().users || [], s.title_id).map(v => { const o = document.createElement("option"); o.value = v; return o; }));
  id.value = "";
  const refresh = () => { go2.disabled = !savesConvertOk(s.title_id, id.value); };
  id.oninput = refresh;
  refresh();
  if (await ask(dialog) !== "go") return;
  await savesRun(() => go.call("SavesConvert", uid, s.title_id, s.dir, id.value, drive), () => t("savesBackupStarted"));
}

// Transfer an open backup to another console: pose as the source console (SavesTransferSend). The dialog takes the
// other console's account id and user id, and needs both safety boxes ticked (its saves backed up to the cloud, and
// it on the latest system). Only an exact backup ("copia de seguridad") can be sent: the console takes the sealed image.
async function savesTransfer(f) {
  const slot = savesSlotOf(f.name);
  if (!slot || slot.kind !== "x") { toast(t("savesTransferOnlyOpen")); return; }
  const dialog = $("saves-transfer-dialog");
  const account = $("saves-transfer-account"), user = $("saves-transfer-user");
  const cloud = $("saves-transfer-cloud"), fw = $("saves-transfer-fw"), go2 = $("saves-transfer-go");
  const info = await go.call("SavesTransferInfo", f.name).catch(() => ({}));
  account.value = (info && info.account) || ""; user.value = (info && info.user) || slot.uid || ""; cloud.checked = false; fw.checked = false;
  $("saves-transfer-text").textContent = t("savesTransferText");
  $("saves-transfer-text").title = f.name;
  const hex = (el, n) => new RegExp("^[0-9a-fA-F]{" + n + "}$").test(el.value.trim().replace(/^0x/i, ""));
  const refresh = () => { go2.disabled = !(cloud.checked && fw.checked && hex(account, 16) && hex(user, 8)); };
  account.oninput = refresh; user.oninput = refresh; cloud.onchange = refresh; fw.onchange = refresh;
  // the account and the user come from the backup (the same account on both consoles): shown only when they are missing
  $("saves-transfer-other").open = !(hex(account, 16) && hex(user, 8));
  refresh();
  if (await ask(dialog) !== "go") return;
  await savesRun(() => go.call("SavesTransferSend", f.name, account.value.trim(), user.value.trim()),
    () => t("savesTransferSent"), { kind: "transfer", name: f.name });
}

// ---- the editor of a copy for another user (savesedit.go) -------------------------------------------------------
// A page of 256 bytes of a file at a time, as hexadecimal and text. The changes stay here (ed.patches: "file|offset" →
// byte) until "Save as a new copy", which writes them into a new copy beside the one opened.

const ED_PAGE = 256;
let ed = null;

const edKey = (file, offset) => file + "|" + offset;
const edB64ToBytes = text => Uint8Array.from(atob(text || ""), c => c.charCodeAt(0));
const edBytesToB64 = bytes => btoa(String.fromCharCode(...bytes));
const edHex2 = n => n.toString(16).toUpperCase().padStart(2, "0");

async function savesEditOpen(path, at) {
  const view = await go.call("SavesEditOpen", path).catch(error => { toast(message(error)); return null; });
  if (!view) return;
  ed = { id: view.id, name: view.name, files: view.files || [], file: "", page: 0, cursor: 0, data: new Uint8Array(0),
    patches: new Map(), undo: [], diff: [], found: -1, foundLen: 0, nibble: "" };
  const first = (at && ed.files.find(f => f.path === at.file)) || ed.files.find(f => !f.readOnly) || ed.files[0];
  savesFill($("saves-ed-file"), ed.files.map(f => [f.path, f.path.replace(/^files\//, "") + " · " + size(f.size)]), first.path);
  $("saves-ed-name").textContent = ed.name;
  $("saves-lists").hidden = true;
  $("saves-editor").hidden = false;
  await edSelectFile(first.path);
  if (at) await edShow(at.cursor, at.cursor);
  $("saves-ed-grid").focus();
}

async function savesEditLeave() {
  if (!ed) return;
  if (ed.patches.size && await ask($("saves-leave-dialog")) !== "go") return;
  go.call("SavesEditClose", ed.id).catch(() => {});
  ed = null;
  $("saves-editor").hidden = true;
  $("saves-lists").hidden = false;
  loadSaves();
}

const edFileInfo = () => ed.files.find(f => f.path === ed.file) || { size: 0, readOnly: true };

async function edSelectFile(path) {
  ed.file = path;
  ed.diff = [];
  ed.found = -1;
  $("saves-ed-diffs").textContent = "";
  $("saves-ed-nextdiff").hidden = true;
  $("saves-ed-readonly").hidden = !edFileInfo().readOnly;
  await edShow(0, 0);
}

// show the page that holds `offset`, the cursor there (keep: a hex digit typed meanwhile stays)
async function edShow(offset, cursor, keep) {
  const total = edFileInfo().size;
  offset = Math.max(0, Math.min(offset, Math.max(0, total - 1)));
  const page = Math.floor(offset / ED_PAGE) * ED_PAGE;
  if (page !== ed.page || !ed.data.length || ed.dataFile !== ed.file) {
    const text = await go.call("SavesEditRead", ed.id, ed.file, page, ED_PAGE).catch(error => { toast(message(error)); return ""; });
    ed.data = edB64ToBytes(text);
    ed.page = page;
    ed.dataFile = ed.file;
  }
  ed.cursor = Math.max(0, Math.min(cursor, Math.max(0, total - 1)));
  if (!keep) ed.nibble = "";
  edPaint();
}

const edByte = offset => {
  const key = edKey(ed.file, offset);
  return ed.patches.has(key) ? ed.patches.get(key) : ed.data[offset - ed.page];
};
const edInDiff = offset => ed.diff.some(r => offset >= r.offset && offset < r.offset + r.length);

function edPaint() {
  const grid = $("saves-ed-grid"), total = edFileInfo().size, rows = [];
  for (let row = ed.page; row < Math.min(ed.page + ED_PAGE, total); row += 16) {
    const line = document.createElement("div");
    line.className = "saves-ed-row";
    line.setAttribute("role", "row");
    const at = document.createElement("span");
    at.className = "saves-ed-at";
    at.textContent = row.toString(16).toUpperCase().padStart(8, "0");
    line.append(at);
    let text = "";
    for (let off = row; off < Math.min(row + 16, total); off++) {
      const value = edByte(off), cell = document.createElement("span");
      cell.className = "saves-ed-byte" + (ed.patches.has(edKey(ed.file, off)) ? " changed" : "") + (edInDiff(off) ? " differs" : "") +
        (off === ed.cursor ? " cursor" : "") + (ed.found >= 0 && off >= ed.found && off < ed.found + ed.foundLen ? " found" : "");
      cell.setAttribute("role", "gridcell");
      cell.textContent = value === undefined ? "  " : off === ed.cursor && ed.nibble ? ed.nibble.toUpperCase() + "_" : edHex2(value);
      cell.dataset.offset = String(off);
      line.append(cell);
      text += value >= 32 && value < 127 ? String.fromCharCode(value) : ".";
    }
    const chars = document.createElement("span");
    chars.className = "saves-ed-text";
    chars.textContent = text;
    line.append(chars);
    rows.push(line);
  }
  grid.replaceChildren(...rows);
  $("saves-ed-where").textContent = t("savesEdOffset") + " 0x" + ed.cursor.toString(16).toUpperCase() + " (" + ed.cursor + ") / " + total;
  // the numbers under the cursor, little-endian as the PS5 keeps them
  const get = n => { let v = 0; for (let i = n - 1; i >= 0; i--) { const b = edByte(ed.cursor + i); if (b === undefined) return null; v = v * 256 + b; } return v; };
  const values = [[1, get(1)], [2, get(2)], [4, get(4)]].filter(([, v]) => v !== null).map(([n, v]) => (n * 8) + " bits: " + v);
  $("saves-ed-values").textContent = values.join(" · ");
  $("saves-ed-changed").textContent = ed.patches.size ? ed.patches.size + " " + t("savesEdChanged") : "";
  $("saves-ed-prev").disabled = ed.page === 0;
  $("saves-ed-pagenext").disabled = ed.page + ED_PAGE >= total;
  $("saves-ed-undo").disabled = !ed.undo.length;
  $("saves-ed-save").disabled = !ed.patches.size || !!ed.saving;
  $("saves-ed-cheat").disabled = !ed.patches.size || !!ed.saving;
  for (const id of ["saves-ed-replace"]) $(id).disabled = edFileInfo().readOnly || ed.found < 0;
}

// write bytes at offset (one undo step)
function edWrite(offset, bytes) {
  if (ed.saving) return false;
  if (edFileInfo().readOnly) { toast(t("savesEdReadOnly")); return false; }
  if (offset < 0 || offset + bytes.length > edFileInfo().size) { toast(t("savesEdBadOffset")); return false; }
  const step = [];
  bytes.forEach((b, i) => {
    const key = edKey(ed.file, offset + i);
    step.push([key, ed.patches.has(key) ? ed.patches.get(key) : null]);
    const original = offset + i >= ed.page && offset + i < ed.page + ed.data.length ? ed.data[offset + i - ed.page] : undefined;
    if (original === b) ed.patches.delete(key); else ed.patches.set(key, b);
  });
  ed.undo.push(step);
  edPaint();
  return true;
}

function edUndo() {
  const step = ed && !ed.saving && ed.undo.pop();
  if (!step) return;
  for (const [key, before] of step.reverse()) { if (before === null) ed.patches.delete(key); else ed.patches.set(key, before); }
  edPaint();
}

function edPatchList() {
  return [...ed.patches].map(([key, value]) => {
    const cut = key.lastIndexOf("|");
    return { file: key.slice(0, cut), offset: Number(key.slice(cut + 1)), bytes: edBytesToB64([value]) };
  });
}

// the bytes of a text box: hexadecimal ("FF 00 1A") or text
function edParse(text, isHex) {
  if (!isHex) return [...new TextEncoder().encode(text)];
  const clean = text.replace(/\s+/g, "");
  if (!clean || clean.length % 2 || /[^0-9a-f]/i.test(clean)) return null;
  return clean.match(/../g).map(h => parseInt(h, 16));
}

async function edFind() {
  const pattern = $("saves-ed-find").value, isHex = $("saves-ed-hex").checked;
  const bytes = edParse(pattern, isHex);
  if (!bytes || !bytes.length) { toast(t("savesEdBadHex")); return; }
  const from = ed.found >= 0 ? ed.found + 1 : ed.cursor;
  const at = await go.call("SavesEditFind", ed.id, ed.file, pattern, isHex, from, edPatchList()).catch(error => { toast(message(error)); return -1; });
  if (at < 0) { ed.found = -1; toast(t("savesEdNotFound")); edPaint(); return; }
  ed.found = at;
  ed.foundLen = bytes.length;
  await edShow(at, at);
}

function edReplace() {
  if (ed.found < 0) return;
  const bytes = edParse($("saves-ed-with").value, $("saves-ed-hex").checked);
  if (!bytes || !bytes.length) { toast(t("savesEdBadHex")); return; }
  edWrite(ed.found, bytes);
}

async function edCompare() {
  const other = await go.call("SavesChoose").catch(error => { toast(message(error)); return ""; });
  if (!other) return;
  const ranges = await go.call("SavesEditDiff", ed.id, ed.file, other).catch(error => { toast(message(error)); return null; });
  if (!ranges) return;
  ed.diff = ranges;
  const bytes = ranges.reduce((n, r) => n + r.length, 0);
  $("saves-ed-diffs").textContent = ranges.length ? bytes + " " + t("savesEdDiffs") : t("savesEdNoDiffs");
  $("saves-ed-nextdiff").hidden = !ranges.length;
  if (ranges.length) await edShow(ranges[0].offset, ranges[0].offset); else edPaint();
}

async function edNextDiff() {
  const next = ed.diff.find(r => r.offset > ed.cursor) || ed.diff[0];
  if (next) await edShow(next.offset, next.offset);
}

// Save writes the new copy, then the editor goes on with that copy (its file and position): nothing is typed into
// the editor while it writes
async function edSave() {
  if (!ed || ed.saving || !ed.patches.size) return;
  ed.saving = true;
  edPaint();
  const path = await go.call("SavesEditSave", ed.id, edPatchList()).catch(error => { toast(message(error)); return ""; });
  ed.saving = false;
  if (!path) { edPaint(); return; }
  const was = { file: ed.file, cursor: ed.cursor };
  go.call("SavesEditClose", ed.id).catch(() => {});
  ed = null;
  await savesEditOpen(path, was);
  toast(t("savesEdSaved") + " " + ltr(baseName(path)));
}

// the keys of the grid, one after another: a key pressed while a page loads waits for it, so no digit is lost
const ED_MOVES = ["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "PageUp", "PageDown", "Home", "End"];
let edKeyChain = Promise.resolve();
function edKeys(event) {
  if (!ed) return;
  const k = event.key, mod = event.ctrlKey || event.metaKey;
  const undo = mod && k.toLowerCase() === "z", digit = /^[0-9a-f]$/i.test(k) && !mod && !event.altKey;
  if (!ED_MOVES.includes(k) && !undo && !digit) return;
  event.preventDefault();
  edKeyChain = edKeyChain.then(() => edKeyDo(k, undo, digit)).catch(() => {});
}
async function edKeyDo(k, undo, digit) {
  if (!ed || ed.saving) return;
  const total = edFileInfo().size;
  if (undo) { edUndo(); return; }
  if (!digit) {
    const moves = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -16, ArrowDown: 16, PageUp: -ED_PAGE, PageDown: ED_PAGE, Home: -ed.cursor, End: total - 1 - ed.cursor };
    const to = Math.max(0, Math.min(total - 1, ed.cursor + moves[k]));
    await edShow(to, to);
    return;
  }
  if (edFileInfo().readOnly) { toast(t("savesEdReadOnly")); return; }
  ed.nibble += k;
  if (ed.nibble.length < 2) { edPaint(); return; }
  const at = ed.cursor, value = parseInt(ed.nibble, 16);
  ed.nibble = "";
  if (edWrite(at, [value]) && at + 1 < total) await edShow(at + 1, at + 1, true);
}

// what a cheat error of cheats.go ("cheat:<code>:<detail>") or a reason a cheat is off says, in the language
const CHEAT_WHY = { python: "savesWhy_python", savewizard: "savesWhy_savewizard", no_file: "savesWhy_no_file", note: "savesWhy_note",
  no_code: "savesWhy_no_code", search_alone: "savesWhy_search_alone", next_alone: "savesWhy_next_alone", position: "savesWhy_position",
  value: "savesWhy_value", command: "savesWhy_command", mixed: "savesWhy_mixed" };
const CHEAT_ERRORS = { name: "savesCE_name", no_changes: "savesCE_no_changes", files: "savesCE_files", no_title: "savesCE_no_title",
  dup: "savesCE_dup", none: "savesCE_none", off: "savesCE_off", no_target: "savesCE_no_target", read_only: "savesCE_read_only",
  required: "savesCE_required", not_found: "savesCE_not_found", outside: "savesCE_outside", empty: "savesCE_empty", already: "savesCE_already",
  apollo_none: "savesCE_apollo_none", apollo_net: "savesCE_apollo_net", apollo_unfit: "savesCE_apollo_unfit", apollo_unsure: "savesCE_apollo_unsure",
  value_number: "savesCE_value_number", value_same: "savesCE_value_same", value_copies: "savesCE_value_copies", value_other: "savesCE_value_other",
  value_many: "savesValueMany", value_gone: "savesCE_value_gone", value_fit: "savesCE_value_fit", value_moved: "savesCE_value_moved" };
function cheatText(text) {
  const m = /^cheat:([a-z_]+):([\s\S]*)$/.exec(String(text || ""));
  if (!m || !CHEAT_ERRORS[m[1]]) return String(text || "");
  // (the most a place holds ends its sentence)
  if (m[1] === "value_fit") return t(CHEAT_ERRORS[m[1]]) + " " + m[2];
  return t(CHEAT_ERRORS[m[1]]) + (m[2] ? " (" + m[2] + ")" : "");
}
function cheatWhy(c) {
  // "type X)" closes the parenthesis the Save Wizard text opens
  if (c.why === "savewizard") return t("savesWhy_savewizard") + " " + (c.detail || "?") + ")";
  return CHEAT_WHY[c.why] ? t(CHEAT_WHY[c.why]) + (c.detail ? " (" + c.detail + ")" : "") : c.why;
}

// the changes of the editor kept as a cheat of the game, with a name
async function edCheat() {
  if (!ed || !ed.patches.size || ed.saving) return;
  $("saves-cheat-name").value = "";
  const dialog = $("saves-cheat-name-dialog");
  setTimeout(() => $("saves-cheat-name").focus(), 0);
  if (await ask(dialog) !== "go") return;
  const name = $("saves-cheat-name").value.trim();
  if (!name) return;
  try {
    await go.call("SavesCheatAdd", ed.id, name, edPatchList());
    toast(t("savesCheatSaved") + " " + name);
  } catch (error) { toast(cheatText(message(error))); }
}

// the cheats of a copy's game, with a box each; those chosen are applied to a new copy
async function savesCheatsFor(f, slot) {
  // Apollo's collection may have something: any PS4 game, and the PS5 games whose saves a PS4 game's lines open
  const ps4 = await go.call("SavesCheatApolloHas", slot.tid).catch(() => slot.tid.startsWith("CUSA"));
  const list = await go.call("SavesCheats", slot.tid).catch(error => { toast(cheatText(message(error))); return null; });
  if (!list) return;
  // such a game can take Apollo's lines: the dialog opens with its button even when there are none yet
  if (!list.length && !ps4) { toast(t("savesCheatsNone")); return; }
  // a PS5 game takes from Apollo the cheats of its PS4 version, or only the lines that open and sign its saves: once
  // it has them there is no more to fetch, and with those lines alone it has no cheats to tick yet
  const ps5 = !slot.tid.startsWith("CUSA");
  // (the lines MaxPack wrote for a checksum it found are the game's own, not Apollo's: they do not count here)
  const fetched = cheats => cheats.filter(c => c.name !== "Checksum found by MaxPack (Required)");
  if (ps5 && fetched(list).length && fetched(list).every(c => c.required)) { toast(t("savesCheatsNone")); return; }
  if (!fetched(list).length && !ps4) { toast(t("savesCheatsNone")); return; }
  // (cheats the person made for the game in the editor do not count: Apollo's are still to be asked for)
  const fromApollo = cheats => fetched(cheats).some(c => c.required || /\((PS4|community|another region)[,)]/.test(c.name));
  $("saves-cheats-apollo").hidden = !ps4 || (ps5 && fromApollo(list));
  $("saves-cheats-apollo").onclick = async () => {
    $("saves-cheats-apollo").disabled = true;
    const title = await go.call("SavesCheatApolloFor", slot.tid, f.path).catch(error => { toast(cheatText(message(error))); return ""; });
    $("saves-cheats-apollo").disabled = false;
    if (!title) return;
    const got = await go.call("SavesCheats", slot.tid).catch(() => null);
    // they were added, and the list could not be read again: it is said, and the dialog stays as it was
    if (!got) { toast(t("savesCheatApolloDone") + " " + title); return; }
    if (ps5 && fetched(got).every(c => c.required)) {
      // nothing to tick came: the editor now shows the save plain, and cheats are made there
      $("saves-cheats-dialog").close("cancel");
      toast(t("savesCheatsNone"));
      return;
    }
    if (ps5) $("saves-cheats-apollo").hidden = fromApollo(got);
    // what came is Apollo's, or (when Apollo had nothing new) the community's quick codes: said as what it is
    const before = new Set(list.map(c => c.name));
    const community = got.some(c => !before.has(c.name) && /\(community[,)]/.test(c.name));
    toast(t(community ? "savesCheatCommunityDone" : "savesCheatApolloDone") + " " + title);
    savesCheatsPaint(got);
  };
  savesCheatsPaint(list);
  if (await ask($("saves-cheats-dialog")) !== "go") return;
  const chosen = [...document.querySelectorAll("#saves-cheats-list input:checked")].map(box => Number(box.value));
  if (!chosen.length) return;
  await savesRun(() => go.call("SavesCheatApply", f.path, chosen).catch(error => ({ error: "cheat", message: cheatText(message(error)) })),
    path => t("savesCheatApplied") + " " + ltr(baseName(path)));
}

// the name of a cheat as the dialog says it. What MaxPack wrote in it is said in the person's language: where a cheat
// it fetched is from, and the lines for a checksum it found. A cheat that is always applied says so after its name,
// so the "(Required)" of its name is left out
const CHEAT_MARKS = { "PS4": "savesMark_ps4", "PS4, not confirmed": "savesMark_ps4_unconfirmed", "PS4, unchecked": "savesMark_ps4_unchecked",
  "another region, not confirmed": "savesMark_region_unconfirmed", "another region, unchecked": "savesMark_region_unchecked",
  "community, unchecked": "savesMark_community" };
function cheatName(c) {
  if (c.name === "Checksum found by MaxPack (Required)") return t("savesCheatFoundSum");
  const name = c.required ? c.name.replace(/\s*\(Required\)\s*$/i, "") || c.name : c.name;
  const mark = /\s*\(([^()]+)\)$/.exec(name);
  return mark && CHEAT_MARKS[mark[1]] ? name.slice(0, mark.index) + " (" + t(CHEAT_MARKS[mark[1]]) + ")" : name;
}

// the cheats of the dialog, a box each (those that cannot be applied say why)
function savesCheatsPaint(list) {
  $("saves-cheats-none").hidden = list.length > 0;
  $("saves-cheats-list").replaceChildren(...list.map(c => {
    const item = document.createElement("li"), label = document.createElement("label");
    label.className = "check";
    const box = document.createElement("input");
    box.type = "checkbox";
    box.value = String(c.index);
    box.checked = c.applicable && c.default;
    box.disabled = !c.applicable;
    const text = document.createElement("span");
    text.textContent = cheatName(c) + (c.required ? " · " + t("savesCheatRequired") : "") + (c.applicable ? "" : " — " + t("savesCheatOff") + " " + cheatWhy(c));
    label.append(box, text);
    item.append(label);
    return item;
  }));
}

// ---- Bring from another console: the saves of a PS5 that is not modified (savespull.go) ---------------------------

// the transfer at work: its stage ("find" looking for consoles, "choose" one to pick, "ask" asked and not answered
// yet, "press" the console waits for its button, "read" pressed and the list not here yet, "list" the games to tick,
// "fetch" bringing them), the consoles found, the games and the ids ticked, and the bytes of the game at work
let sp = null;

const SAVES_PULL_ERRORS = { no_console: "savesErrNoConsole", no_account: "savesPE_no_account", not_found: "savesPE_not_found",
  other_account: "savesPE_other_account", firmware: "savesPE_firmware", refused: "savesPE_refused", not_pressed: "savesPE_not_pressed",
  transfer: "savesErrTransfer", busy: "savesErrBusy", no_network: "savesPE_no_network", io: "savesErrIo", bad_request: "savesPE_not_found",
  no_transfer: "savesPE_no_transfer" };
// why a transfer did not go on, in words (the detail of what the other console said only where it helps)
function savesPullWhy(r) {
  const key = SAVES_PULL_ERRORS[r.error];
  const text = key ? t(key) : t("savesErrOther");
  return r.message && (!key || r.error === "io" || r.error === "transfer" || r.error === "refused") ? text + " (" + r.message + ")" : text;
}

function savesPullOpen() {
  if (saves.busy) { toast(t("savesErrBusy")); return; }
  sp = { stage: "find", consoles: [], games: [], picked: new Set(), progress: null };
  $("saves-lists").hidden = true;
  $("saves-pull").hidden = false;
  $("saves-pull-ip").value = "";
  savesPullFind();
}

async function savesPullLeave() {
  if (!sp) return;
  const was = sp;
  sp = null;
  $("saves-pull").hidden = true;
  $("saves-lists").hidden = false;
  // a transfer asked for or open is ended, so that the other console goes back to normal
  if (was.stage !== "find" && was.stage !== "choose") {
    await go.call("SavesStop").catch(() => {});
    await go.call("SavesPullClose").catch(() => {});
  }
  loadSaves();
}

async function savesPullFind() {
  if (!sp) return;
  sp.stage = "find";
  savesPullPaint();
  const found = await go.call("SavesPullFind").catch(error => ({ error: "io", message: message(error), consoles: [] }));
  if (!sp || sp.stage !== "find") return;
  sp.consoles = found.consoles || [];
  sp.stage = "choose";
  savesPullPaint();
}

// the console chosen is asked for the transfer; the answer comes once its button was pressed and its list read
async function savesPullAsk(ip) {
  if (!sp || sp.stage !== "choose" || !ip) return;
  sp.stage = "ask";
  savesPullPaint();
  const list = await go.call("SavesPullOpen", ip).catch(error => ({ error: "io", message: message(error), games: [] }));
  if (!sp) { if (!list.error) go.call("SavesPullClose").catch(() => {}); return; }
  if (list.error) {
    if (list.error !== "stopped") toast(savesPullWhy(list));
    sp.stage = "choose";
    savesPullPaint();
    return;
  }
  sp.games = list.games || [];
  sp.picked = new Set();
  sp.stage = "list";
  savesPullPaint();
}

// what the Go side says while it asks (the console waits for its button, the button was pressed) and brings
function savesPullProgress(p) {
  if (!sp) return;
  if (p.name === "power" && sp.stage === "ask") sp.stage = "press";
  else if (p.name === "approved" && (sp.stage === "ask" || sp.stage === "press")) sp.stage = "read";
  else if (sp.stage === "fetch") sp.progress = p;
  else return;
  savesPullPaint();
}

async function savesPullFetch() {
  if (!sp || sp.stage !== "list") return;
  const ids = sp.games.filter(g => sp.picked.has(g.id)).map(g => g.id);
  if (!ids.length) { toast(t("savesPullPick")); return; }
  sp.stage = "fetch";
  sp.progress = null;
  savesPullPaint();
  const r = await go.call("SavesPullFetch", ids).catch(error => ({ error: "io", message: message(error), names: [] }));
  if (!sp) return;
  const brought = (r.names || []).length;
  sp = null;
  $("saves-pull").hidden = true;
  $("saves-lists").hidden = false;
  loadSaves();
  if (r.error && r.error !== "stopped") toast(savesPullWhy(r));
  // (what such a copy is good for is said with it: it is no copy the editor or the cheats open)
  else if (brought) toast(t("savesPullDone") + " " + brought + ". " + t("savesPullDoneNote"));
}

// the three steps, the one at work lit; no address and no id of a console or of a game's save is said but the
// console's own name and the game's code when its name is not known
function savesPullPaint() {
  if (!sp) return;
  const stage = sp.stage, at = { find: 1, choose: 1, ask: 1, press: 2, read: 2, list: 3, fetch: 3 }[stage];
  [1, 2, 3].forEach(n => {
    const li = $("saves-pull-step" + n);
    li.classList.toggle("now", n === at);
    li.classList.toggle("done", n < at);
  });
  $("saves-pull-step1-sub").textContent = stage === "find" ? t("savesPullLooking") : stage === "ask" ? t("savesPullAsking")
    : stage === "choose" ? (sp.consoles.length ? t("savesPullStep1Sub") : t("savesPullNone")) : "";
  $("saves-pull-consoles").replaceChildren(...(stage === "choose" ? sp.consoles.map(c => {
    const li = document.createElement("li");
    li.append(savesButton((c.name || "PS5") + (c.firmware ? " · " + c.firmware : ""), false, () => savesPullAsk(c.ip)));
    return li;
  }) : []));
  $("saves-pull-find").hidden = stage !== "choose";
  $("saves-pull-step2-sub").textContent = stage === "press" ? t("savesPullStep2Sub") : stage === "read" ? t("savesPullPressed") : at < 2 ? t("savesPullStep2Sub") : "";
  const bytes = sp.progress && sp.progress.total ? " · " + size(sp.progress.done) + " / " + size(sp.progress.total) : "";
  $("saves-pull-step3-sub").textContent = stage === "fetch" ? t("savesPullBringing") + bytes : stage === "list" && !sp.games.length ? t("savesPullNoGames") : "";
  $("saves-pull-games").replaceChildren(...(at === 3 ? sp.games.map(g => {
    const li = document.createElement("li"), label = document.createElement("label"), box = document.createElement("input"), name = document.createElement("span"), more = document.createElement("span");
    label.className = "check";
    box.type = "checkbox";
    box.checked = sp.picked.has(g.id);
    box.disabled = stage === "fetch";
    box.addEventListener("change", () => { if (box.checked) sp.picked.add(g.id); else sp.picked.delete(g.id); });
    name.textContent = g.name || g.title_id;
    more.className = "muted";
    more.textContent = [g.user, size(g.size)].filter(Boolean).join(" · ");
    label.append(box, name, more);
    li.append(label);
    return li;
  }) : []));
  $("saves-pull-fetch").hidden = at !== 3 || !sp.games.length;
  $("saves-pull-fetch").disabled = stage === "fetch";
}

function setupSavesPull() {
  $("saves-pull-open").addEventListener("click", savesPullOpen);
  $("saves-pull-back").addEventListener("click", savesPullLeave);
  $("saves-pull-cancel").addEventListener("click", savesPullLeave);
  $("saves-pull-again").addEventListener("click", savesPullFind);
  $("saves-pull-connect").addEventListener("click", () => savesPullAsk($("saves-pull-ip").value.trim()));
  $("saves-pull-ip").addEventListener("keydown", event => { if (event.key === "Enter") savesPullAsk($("saves-pull-ip").value.trim()); });
  $("saves-pull-fetch").addEventListener("click", savesPullFetch);
}

// ---- Find a value: a number that changed between copies of a save, and a new one put there (savesvalue.go) ------

// the search open: the copies to choose among, a row for each copy chosen with what the number was in it (in the
// order the copies were made), and what the last search gave with the numbers to put
let sv = null;
// more places than this is no answer: the person is told to add a copy
const SAVES_VALUE_SHOWN = 30;

// the copies for another user of a game on this PC, the newest first, each told by its time and its save
function savesValueCopies(copies) {
  const out = [];
  for (const copy of copies) for (const f of copy.loose) {
    const slot = savesSlotOf(f.name);
    if (!slot || slot.kind !== "o") continue;
    const label = (copy.items.find(i => i.name === f.name) || {}).label || slot.dir;
    out.push({ path: f.path, secs: slot.secs, dir: slot.dir, text: savesDate(slot.secs) + " · " + label });
  }
  return out.sort((a, b) => b.secs - a.secs);
}

function savesValueOpen(copies) {
  const list = savesValueCopies(copies);
  if (list.length < 2) { toast(t("savesValueNeedTwo")); return; }
  // the two newest copies of one save, the older first; of two saves of the game when it has no such pair (a game
  // may keep the same data in each: Autosave 1, Autosave 2)
  let before = list[1], after = list[0];
  pair: for (let i = 0; i < list.length; i++) for (let j = i + 1; j < list.length; j++) {
    if (list[i].dir === list[j].dir) { after = list[i]; before = list[j]; break pair; }
  }
  sv = { copies: list, rows: [{ path: before.path, value: "" }, { path: after.path, value: "" }], found: null, busy: false };
  $("saves-lists").hidden = true;
  $("saves-value").hidden = false;
  savesValuePaint();
}

function savesValueLeave() {
  sv = null;
  $("saves-value").hidden = true;
  $("saves-lists").hidden = false;
  loadSaves();
}

// a row changed: what was found was of the rows as they were
function savesValueChanged() {
  sv.found = null;
  savesValuePaintFound();
}

// the rows: Before, After (and After 2, 3… of the copies added), each with its copy and its number
function savesValuePaint() {
  $("saves-value-steps").replaceChildren(...sv.rows.map((row, i) => {
    const li = document.createElement("li"), name = document.createElement("b"), pick = document.createElement("select");
    name.textContent = i === 0 ? t("savesValueBefore") : t("savesValueAfter") + (sv.rows.length > 2 ? " " + i : "");
    savesFill(pick, sv.copies.map(c => [c.path, c.text]), row.path);
    pick.setAttribute("aria-label", name.textContent);
    pick.addEventListener("change", () => { row.path = pick.value; savesValueChanged(); });
    const label = document.createElement("label"), said = document.createElement("span"), input = document.createElement("input");
    said.textContent = t(i === 0 ? "savesValueHad" : "savesValueHave");
    input.type = "text";
    input.inputMode = "decimal";
    input.autocomplete = "off";
    input.value = row.value;
    input.addEventListener("input", () => { row.value = input.value; savesValueChanged(); });
    input.addEventListener("keydown", event => { if (event.key === "Enter") savesValueFind(); });
    label.append(said, input);
    li.append(name, pick, label);
    if (i >= 2) li.append(savesButton(t("savesValueDrop"), false, () => { sv.rows.splice(i, 1); sv.found = null; savesValuePaint(); }));
    return li;
  }));
  $("saves-value-more").hidden = sv.rows.length >= Math.min(8, sv.copies.length);
  savesValuePaintFound();
}

// what the search gave: the places that fit, each with a box for the number to put there. No file and no position
// is said: a place is "Place 1". Too many places are not listed
function savesValuePaintFound() {
  const found = sv.found;
  $("saves-value-find").disabled = sv.busy;
  $("saves-value-save").disabled = $("saves-value-cheat").disabled = sv.busy;
  $("saves-value-found").hidden = !found;
  if (!found) return;
  const many = found.total > SAVES_VALUE_SHOWN;
  $("saves-value-status").textContent = !found.total ? t("savesValueNone") : many ? t("savesValueMany") : t("savesValueCount") + " " + found.total;
  $("saves-value-tip").hidden = many || found.total < 2;
  $("saves-value-actions").hidden = many || !found.total;
  // a cheat writes at a fixed place: none is made of a number that is not at the same place in every copy
  $("saves-value-cheat").hidden = found.sites.some(site => site.moved);
  $("saves-value-sites").replaceChildren(...(many ? [] : found.sites.map((site, i) => {
    const li = document.createElement("li"), name = document.createElement("span"), label = document.createElement("label");
    const said = document.createElement("span"), input = document.createElement("input");
    name.textContent = t("savesValueSite") + " " + (i + 1) + " · " + found.from + " → " + found.value;
    said.textContent = t("savesValuePut");
    input.type = "text";
    input.inputMode = "decimal";
    input.autocomplete = "off";
    input.placeholder = t("savesValueKeep");
    input.value = found.put[i] || "";
    input.addEventListener("input", () => { found.put[i] = input.value; });
    label.append(said, input);
    li.append(name, label);
    // how much the place holds, when it is little: a place of one byte is often a chance match
    const most = savesValueMost(site);
    if (most !== null && most <= 65535) {
      const limit = document.createElement("span");
      limit.className = "muted";
      limit.textContent = t("savesValueUpTo") + " " + most;
      li.append(limit);
    }
    return li;
  })));
}

async function savesValueFind() {
  if (!sv || sv.busy) return;
  const steps = sv.rows.map(row => ({ path: row.path, value: row.value.trim() }));
  // (a box left empty is said as that, not as a number MaxPack cannot read)
  if (steps.some(step => !step.value)) { toast(t("savesValueEmpty")); return; }
  sv.busy = true;
  savesValuePaintFound();
  const found = await go.call("SavesValueFind", steps).catch(error => { toast(cheatText(message(error))); return null; });
  if (!sv) return;
  sv.busy = false;
  sv.found = found && { sites: found.sites || [], total: found.total || 0, put: [], from: steps[0].value, path: steps[steps.length - 1].path, value: steps[steps.length - 1].value };
  savesValuePaintFound();
}

// the most a place holds, as a whole number (a place of one byte: 255); null for a float or eight bytes, which hold
// any number a person writes
const savesValueMost = site => (site.float || site.width >= 8 ? null : 2 ** (8 * site.width) - 1);
// the first place whose number does not fit it, said with the place's own name; "" when every number fits
function savesValueTooBig() {
  for (const [i, site] of sv.found.sites.entries()) {
    const put = (sv.found.put[i] || "").trim(), most = savesValueMost(site);
    if (most !== null && /^[0-9]+$/.test(put) && Number(put) > most) return t("savesValueSite") + " " + (i + 1) + ": " + t("savesCE_value_fit") + " " + most;
  }
  return "";
}

// the places with a number to put, as the Go side takes them
const savesValueSets = () => sv.found.sites.map((site, i) => ({ site, value: (sv.found.put[i] || "").trim() })).filter(set => set.value);

// the numbers put, written in a new copy of the last copy of the rows
async function savesValueSave() {
  if (!sv || !sv.found || sv.busy) return;
  const sets = savesValueSets();
  if (!sets.length) { toast(t("savesValuePick")); return; }
  if (savesValueTooBig()) { toast(savesValueTooBig()); return; }
  sv.busy = true;
  savesValuePaintFound();
  const path = await go.call("SavesValueSave", sv.found.path, sv.found.value, sets).catch(error => { toast(cheatText(message(error))); return ""; });
  if (!sv) return;
  sv.busy = false;
  if (!path) { savesValuePaintFound(); return; }
  savesValueLeave();
  toast(t("savesEdSaved") + " " + ltr(baseName(path)));
}

// or kept as a cheat of the game, with a name
async function savesValueCheat() {
  if (!sv || !sv.found || sv.busy) return;
  const sets = savesValueSets();
  if (!sets.length) { toast(t("savesValuePick")); return; }
  if (savesValueTooBig()) { toast(savesValueTooBig()); return; }
  $("saves-cheat-name").value = "";
  setTimeout(() => $("saves-cheat-name").focus(), 0);
  if (await ask($("saves-cheat-name-dialog")) !== "go" || !sv || !sv.found) return;
  const name = $("saves-cheat-name").value.trim();
  if (!name) return;
  try {
    await go.call("SavesValueCheat", sv.found.path, sv.found.value, name, sets);
    toast(t("savesCheatSaved") + " " + name);
  } catch (error) { toast(cheatText(message(error))); }
}

function setupSavesEditor() {
  $("saves-value-back").addEventListener("click", savesValueLeave);
  $("saves-value-find").addEventListener("click", savesValueFind);
  $("saves-value-save").addEventListener("click", savesValueSave);
  $("saves-value-cheat").addEventListener("click", savesValueCheat);
  $("saves-value-more").addEventListener("click", () => {
    const free = sv.copies.find(c => !sv.rows.some(row => row.path === c.path)) || sv.copies[0];
    sv.rows.push({ path: free.path, value: "" });
    sv.found = null;
    savesValuePaint();
  });
  $("saves-ed-cheat").addEventListener("click", edCheat);
  $("saves-cheat-name").addEventListener("keydown", event => {
    if (event.key === "Enter") { event.preventDefault(); $("saves-cheat-name-dialog").close("go"); }
  });
  $("saves-cheat-import").addEventListener("click", async () => {
    const title = await go.call("SavesCheatImport").catch(error => { toast(cheatText(message(error))); return ""; });
    if (title) toast(t("savesCheatImported") + " " + title);
  });
  $("saves-cheat-open").addEventListener("click", () => go.call("SavesOpenCheats").catch(error => toast(message(error))));
  $("saves-ed-back").addEventListener("click", savesEditLeave);
  $("saves-ed-file").addEventListener("change", event => edSelectFile(event.target.value));
  $("saves-ed-goto").addEventListener("keydown", async event => {
    if (event.key !== "Enter") return;
    const text = event.target.value.trim();
    const at = /^0x[0-9a-f]+$/i.test(text) ? parseInt(text.slice(2), 16) : /^[0-9]+$/.test(text) ? parseInt(text, 10) : NaN;
    if (!Number.isFinite(at) || at < 0 || at >= edFileInfo().size) { toast(t("savesEdBadOffset")); return; }
    await edShow(at, at);
    $("saves-ed-grid").focus();
  });
  $("saves-ed-find").addEventListener("keydown", event => { if (event.key === "Enter") { ed.found = -1; edFind(); } });
  $("saves-ed-find").addEventListener("input", () => { ed.found = -1; edPaint(); });
  $("saves-ed-next").addEventListener("click", edFind);
  $("saves-ed-replace").addEventListener("click", edReplace);
  $("saves-ed-prev").addEventListener("click", () => edShow(ed.page - ED_PAGE, ed.page - ED_PAGE));
  $("saves-ed-pagenext").addEventListener("click", () => edShow(ed.page + ED_PAGE, ed.page + ED_PAGE));
  $("saves-ed-compare").addEventListener("click", edCompare);
  $("saves-ed-nextdiff").addEventListener("click", edNextDiff);
  $("saves-ed-undo").addEventListener("click", edUndo);
  $("saves-ed-save").addEventListener("click", edSave);
  $("saves-ed-grid").addEventListener("keydown", edKeys);
  $("saves-ed-grid").addEventListener("click", event => {
    const cell = event.target.closest(".saves-ed-byte");
    if (!cell) return;
    ed.cursor = Number(cell.dataset.offset);
    ed.nibble = "";
    edPaint();
  });
}

function setupSaves() {
  setupSavesEditor();
  setupSavesPull();
  go.on("saves:progress", onSavesProgress);
  $("saves-user").addEventListener("change", event => { saves.user = event.target.value; paintSaves(); });
  $("saves-search").addEventListener("input", event => { saves.query = event.target.value; paintSavesSide(); });
  wireSavesBatch();
  $("saves-covers-on").addEventListener("click", async () => {
    await keep({ StoreCovers: true });
    $("pref-store-covers").checked = true;
    saves.coverAsked.clear();
    paintSaves();
  });
  for (const button of $("saves-filters").querySelectorAll("button")) button.addEventListener("click", () => { saves.filter = button.dataset.filter; paintSavesSide(); });
  for (const button of $("saves-tabs").querySelectorAll("button")) button.addEventListener("click", () => { saves.tab = button.dataset.tab; paintSavesDetail(); });
  $("saves-drive").addEventListener("change", event => { saves.drive = event.target.value; });
  $("saves-reread").addEventListener("click", () => { enterSavesTimer(); loadSaves(); });
  $("saves-open").addEventListener("click", () => go.call("SavesOpenFolder").catch(error => toast(message(error))));
  $("saves-folder-choose").addEventListener("click", async () => {
    const folder = await go.call("SavesChooseFolder").catch(error => { toast(message(error)); return ""; });
    if (folder) { state.settings.SavesFolder = folder; loadSaves(); }
  });
  $("saves-upload-other").addEventListener("click", savesUploadOther);
  $("saves-import").addEventListener("click", savesImport);
  $("saves-connect").addEventListener("click", () => setSection("console"));
  $("saves-job-cancel").addEventListener("click", () => {
    if (saves.transfer) go.call("SavesStop").catch(() => {});
    else go.call("SavesCancel").then(r => { if (r && r.error) toast(savesErrorText(r.error, r.code, r.message)); }, error => toast(message(error)));
  });
}

if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", main);
else main();
