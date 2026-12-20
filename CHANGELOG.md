# Changelog

All notable changes to MaxPack are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project uses
[semantic versioning](https://semver.org/).

## [Unreleased]

### Added

- **Cheats for saves that protect themselves**: a cheat file may now decrypt the save, change it, and sign and encrypt it again. MaxPack applies the lines Apollo's files use for that: `DECRYPT` and `ENCRYPT blowfish_ecb("key")` of a range, `hmac_sha1("key")`, a CRC-32 with `set crc_*` parameters, `set pointer`, a variable written at the pointer (`write next`), and positions such as `[end]+0x0F`, `EOF-3` or `pointer`. A "(Required)" cheat that decrypts runs before the cheats chosen, the others after them. Checked with a real save of The Last of Us Part I (PPSA07642) and the lines of Apollo's file for The Last of Us Part II: unchanged, the save comes back byte for byte. Not tried on a console yet.
- **The editor shows such a save plain**: when a game's cheats file has the lines that decrypt its save, the editor, its search and its comparison with another copy work on the plain save, and **Save** signs and encrypts it again. A copy is shown plain only when those lines give it back byte for byte; any other is shown as it is. A change kept with **Save as a cheat** is written for the plain save.
- **The Last of Us Part I (PS5)**: **Find Apollo's cheats** now brings the lines that open and sign its saves, taken from Apollo's file of The Last of Us Part II. It brings no cheats: the save is laid out otherwise.
- **Saves kept packed**: a save file compressed in pieces (Death Stranding's `checkpoint.dat`) is read unpacked by the editor, its search, its comparison and the cheats, and packed again when the copy is saved.
- **Death Stranding Director's Cut (PS5)**: **Find Apollo's cheats** now brings the cheats of the PS4 game for health and for materials, each marked `(PS4)`: on real saves the checksum is the one those lines compute, the bytes the cheats search for are there, and what they write over is data of the same kind. Three cheats (bandwidth, porter grade, a trophy) are left out, as the save is laid out otherwise there. Not tried on a console yet.
- **A checksum is checked before a cheat is applied**: for a PS5 game, when the cheats file has lines that compute the save's checksum, the copy must come with the checksum they compute. Otherwise the save is laid out another way and nothing is applied.
- **The editor keeps a checksum right**: when those lines compute the checksum a copy came with, **Save** computes it again for the changed save.
- **A PS5 game's PS4 cheats, found and checked by MaxPack**: **Find Apollo's cheats** on a copy of a PS5 game's save now looks in Apollo's collection for the game's PS4 versions (the table of titles that comes with MaxPack pairs them) and adds a file only when its lines open that copy or compute the checksum it came with. Its cheats come marked `(PS4, not confirmed)`: the check says the save is of the PS4 kind, not that each cheat is right. When the files found do not fit, or have nothing to check by, none is added and MaxPack says which.
- **More of Apollo's lines**: `murmur3_32:seed` (the checksum of the Resident Evil saves and of Monster Hunter Rise) and `DECRYPT`/`ENCRYPT aes_ecb("key")`; a range may end one past the file's last byte (`EOF+1`), as some files write it.
- **Apollo's cheats come with MaxPack**: the 218 files of Apollo's PS4 collection that carry no keys are inside MaxPack, so **Find Apollo's cheats** works with no connection. With one, MaxPack asks the collection what it has now and fetches only a file that is new or changed; a file that carries a game's keys never comes with MaxPack and is fetched the first time it is needed. What is fetched is kept in `Cheats/Apollo` in the saves folder.
- **PS4 cheats that find their own place**: when the PS4 version's file has nothing to check a PS5 copy by (no checksum, no cipher), MaxPack now adds the cheats that begin with a search and find their bytes in that copy, marked `(PS4, unchecked)`. The bytes found say the save has that stretch, not that what follows is laid out as on PS4: such a cheat may be wrong for the PS5 game, so keep the copy it was applied to. Cheats that write at a fixed place are not added.
- **Lines that decrypt a save must prove their key**: the checksum that makes them the save's own has to be computed on the plain save, before it is encrypted again. One computed on the encrypted save, or on a stretch those lines never decrypted, is right with any key and no longer counts; nor does one that is computed and written nowhere.
- **A PS4 version's cheats are taken whole only when every file they change is checked**: lines that fit one file of the save no longer vouch for the cheats of another. Of a file with nothing to check it by, only the cheats that find their own place are added.
- **A cheat for every file (`:*`) is for the game's own files**: the files the console keeps of the save (`sce_sys`) are not among them, so such a cheat is no longer refused as one that changes a file that cannot be changed.
- **What is fetched from Apollo is checked**: only a cheats file is used, and it is kept only when it is the file the collection's listing names. When the collection cannot be reached it is asked once, then left alone for five minutes.
- **A packed file that was not changed is written as it was kept**, byte for byte.
- **A PS4 game takes Apollo's file of another region**: Apollo's collection has a game under one or two of its title ids. A PS4 game with no file under its own now tries the files of the game's other regions against the copy, as a PS5 game tries its PS4 versions, and adds what fits, marked `(another region, not confirmed)` or `(another region, unchecked)`.
- **A save's checksum, found by MaxPack**: when a game's cheats file has no lines for the checksum of a file about to be changed (in the editor, or by a cheat), MaxPack looks for it in the copy: a field near the start or the end of the file that holds the MD5, SHA-1, SHA-256, CRC-32, CRC-32C or MurmurHash3 of what follows it, of a stretch whose length is kept beside it, or of what is before it. What it finds it writes as `(Required)` lines in the game's cheats file, for the file of that save folder alone, and keeps the checksum right from then on; a copy of that save whose checksum those lines do not give takes no cheat. Nothing is taken on a guess: the lines must give, run by the cheats engine on the copy as it came, the very bytes the copy has; and a checksum of 32 bits is taken only when the same lines hold for another copy of the same save. On a real Death Stranding save it finds, in a third of a second, the same lines Apollo's file has.
- **Comparing two copies whose data moved**: a game that keeps lists in its save writes what follows a list further on when the list grows, and two such saves differ nearly everywhere place by place. **Compare with another copy…** now matches up the data the two copies share wherever it is, and shows what really changed: the values changed in place, and where data came, went or changed its length. Two copies with a few values changed are compared place by place, as before. On two real Death Stranding autosaves five minutes apart it shows a third of what the old comparison showed.
- **The community's quick codes, as a second source**: when Apollo's collection gives nothing new for a game, **Find Apollo's cheats** now looks at the Save Wizard quick codes that the community gathers in [SaveWizard-Resources](https://github.com/sterben-Dev10/SaveWizard-Resources) (32 files, some 620 cheats: Days Gone, Ghost of Tsushima, God of War Ragnarök, Horizon, Elden Ring, Fallout 4, Hades, Death Stranding, the Atelier games and others). Nothing of them comes with MaxPack: a game's file is fetched when asked for and kept in `Cheats/Community` in the saves folder. They say neither the game's version nor the save's file, so only the cheats that begin with a search and find their bytes in a file of the copy are added, for that file, marked `(community, unchecked)`; a cheat the game already has is not added twice; and none is offered when Apollo's file says the save is laid out otherwise or is protected in a way MaxPack does not run.
- **Bring from another console** (not yet tried with two real consoles): in Saves, the window can now pose as the console that receives and bring to this PC the saves of a PS5 without the jailbreak, over that console's Data Transfer. It finds the consoles on your network, the other console asks for one press of its power button, and you tick the games to bring. Each save is kept as a backup copy of that console, which **To another console** can send back as it is. **Open for cheats** then sends such a copy to the console with the jailbreak, which opens it into a copy the editor and the cheats take, and **Prepare to send back** has that console put a changed copy's files back into the save as it was brought, as a new backup copy to send (both need a MaxPack for the console that is not released yet, and neither has been tried on a console). Nothing is written to the other console. See [docs/saves.md](docs/saves.md#bring-saves-from-another-console).
- **Find a value**: a new screen on a game's page in Saves. Choose two copies of the save, say what a number was in each (your money, an item's count), and MaxPack lists the places that fit; write the number you want and save it as a new copy, or as a cheat. A third copy leaves fewer places. It looks for whole numbers of 1 to 8 bytes in both byte orders and for floats, in saves kept packed or encrypted too, and follows a number whose place moved between copies. See [docs/saves.md](docs/saves.md#find-a-value).
- **Add a save from someone else** (Saves, with this PC's folder, or a zip dropped on the section): takes a zip, or a copy, that another person made. A copy MaxPack made goes to the saves folder under the name its manifest gives it, wherever it is in the zip and whatever it was renamed to. A save's own files in the open (a folder with `sce_sys/param.sfo`, as Apollo Save Tool and the save dumpers leave it) become a copy for another user, listed under its game: restore it into your own save of that game, or of the same game of another region. A save still sealed by the console that made it (a console's USB export, Save Wizard) is told and left: MaxPack cannot open those yet. On the console, a copy for another user now shows under the game's save of the same name whoever made it, with **Restore**, instead of under Backups with no save. Not tried on a console yet, nor with a zip from another tool: the copies it writes were checked against the console's own reader of copies.
- **Compare** (in the sidebar, under Check): two `.p5z` of the same game, Before and After, and what changed between them in plain words: how many files are new, changed and removed, how much the files that differ take, and the DLC one has and the other does not. It reads only their indexes, so it takes seconds and changes neither. The list of the files that differ, with a filter, a search and **Copy the list**, is folded under **Advanced options**. The card of a `.p5z` in Details has **Compare with another version…**.
- **`maxpack compare <before.p5z> <after.p5z> [--json]`**, the same from the command line; `--capabilities` says `"compare":true`.
- **Verify says a verdict for each game**: All good, Good but incomplete, Damaged (it can be repaired, or it cannot), or It cannot be checked. The completeness and repair data lines are folded under **Advanced options** on the row.
- **Saves, several games at once**: **Choose several** puts a tick beside each game of the list (the search and the filters still work, with **Choose all** for the games shown), and one action then runs on every game ticked, one after another: **Keep a copy**, **Download to this PC** (the game's newest copy, as one zip), **Restore the last copy** (into each game's own saves; asked once, before any of it), **Pass to the other region** (when the console has just one other region of the game) and **Prepare for another console** (an exact copy of each game, brought to this PC). One view shows how it goes, with **Stop**; a game that fails does not stop the rest, and a game with nothing for the action is skipped and said. At the end it lists how each game ended, with **Try the failed ones again**.
- **Saves, History**: what was done with the saves, the newest first (when, the game, what was asked, how it ended and why), with a search by game or title id and a filter by result. It is kept on this PC (`saves-history.json` in MaxPack's data folder, the newest 500); nothing of a save is in it. Neither has been tried on a console yet: both were tried against a console that stands in.
- **A game's name says its DLC**: a `.p5z` or an image that carries DLC, or is compressed with them, ends its name with how many, `[+2 DLC]`, whatever the naming template; **Rename** gives it to the ones made before. A `.pkg` and an `.ffpfsc`, which take no DLC, do not say it.
- **Add DLC… names the `.p5z` by its DLC**: once the DLC went in, the `.p5z` takes the name that says them (`[+2 DLC]`), by the naming template of Settings, with its repair data, and the list and Details follow it. When another file has that name, or the rename fails, it keeps its own name, nothing is replaced, and a short notice says so.
- **A review of each game, in plain words** (Details): what MaxPack finds of a game and next to it, on the first level of its folder, each with one button that does it: a newer version of it next to it (**Update to 1.004** on a `.p5z`, with only what changed; **Convert the new one** otherwise), its DLC next to it and not inside (**Add the DLC** on a `.p5z`; **Convert with its DLC** otherwise, as a `.p5z`), missing files (**Verify**), and the DLC a `.p5z` carries. The list says beside each name how many things there are to look at, or **All in order**. It reads what is next to a game without writing anything.
- **Update only what changed, where you look for it**: Details' **Update with a new dump…** is now **Update the game…**, with "Only what changed is added" under it; and a game going to `.p5z` in Convert whose older `.p5z` is where it goes (whatever its name, also one ending in `[+N DLC]`) is offered **Update that .p5z** first, instead of compressing it whole.
- **Update MaxPack for the console** (Console, in the console's card), for a console with no internet: only when pressed, the window gets the latest release of MaxPack for the console from GitHub, checks that its `SHA256SUMS` is signed by one of the release keys for that version (`MaxPack for the console X.Y.Z`) and that `maxpack.elf` matches it, and sends the three files to a console that runs an older version, which checks them again before it installs it. It says what came of it in the 11 languages. It needs a MaxPack for the console that takes an update from the PC (Settings › Updates on the console).
- **`tools/releasesign -console -dir <folder> X.Y.Z`** signs a release of MaxPack for the console the same way, with the trusted comment the console requires, and checks that its `payloads.json` names the signed `maxpack.elf` ([Releasing](docs/releasing.md#releases-of-maxpack-for-the-console)).

### Fixed

- **The checksum of a long save is found again**: in a long file MaxPack spent its whole search on stretches that run to the end of the file and never reached a checksum kept some way into the header, so a change saved in the editor to Death Stranding's save, with no cheats file for the game, was left with a wrong MD5. A stretch bounded by a length kept beside the checksum is now tried first.
- **Messages over an open dialog**: a short message said while a dialog was open (cheats added, cheats that do not fit the save, no internet) was drawn under the dialog's dimmed backdrop and could hardly be read. It is now drawn over it.
- **Cheat names in your language**: the marks MaxPack writes after the name of a cheat it fetched (`(PS4, not confirmed)`, `(community, unchecked)` and the others) and the name of the lines for a checksum it found are said in the window's language in the cheats dialog. The cheats file keeps them in English. A cheat that is always applied no longer says `(Required)` twice.
- The editor opens a copy of a save whose name has a dot (`GriffinSave.6`).

## [1.7.0-beta.2] - 2026-12-09

The tag 1.7.0-beta.1 built no packages (the engine still said 1.6.0); this is the same, with the engine's version raised. A pre-release: parts of it have not been tried on a console yet (they are named at the end of this paragraph), so it is a beta. It needs MaxPack for the console 1.6.0-beta.1. The window has a **Saves** section, for the saves of a PS5 that runs MaxPack for the console: copies of a game's saves, on the console and on this PC, a save put back, passed to the same game of another region, to another user or to another console, an editor and cheats. Tried on a PS5 on firmware 13.60: copies of a game and their restore, a game's saves into the same game of another region (PPSA07642 into PPSA03396, which then loaded them), a game's copies down to the PC as one zip, the games' names, regions and covers, and a save sent to a second PS5 that has no jailbreak. Not tried on a console yet: the one-button chain to another console, a backup converted to another title id sent to that second console, a copy uploaded from the PC, and a save passed to another user.

### Added

- **Saves** (in the sidebar, under Console; it needs MaxPack for the console, paired as Send to console is): a list of the games that have saves on the console or copies on this PC, with a search by name or title id and filters (all, with copies, PS5, PS4), beside the page of the game chosen.
- **A game's page, in plain words**: what the console has now and one button, **Keep a copy**, that copies the whole game (its save, its autosave and its profile, together); the game's copies in one list wherever they are, each tagged **Console**, **On this PC** or both, with **Restore**, the arrow that takes it to the other place, and the rest behind **⋯** (edit, cheats, unzip, to another console); and **Advanced options**, folded, with the saves one by one, the exact backup and this PC's folder.
- **Pass your save to…**: the same game of another region (a PS5 game has another title id in each region, and so does a PS4 one), in either direction; another user of the console; and another console, also one with no jailbreak, where MaxPack poses as a PS5 in Data Transfer and the other console finds it on the network (three steps on screen, nothing to type when both consoles use the same PlayStation account).
- **Undo**: the console keeps what each restore wrote over, and the page offers to put it back.
- **A game's copies as one zip** on this PC, which goes back up to the console whole or is taken apart into its backups.
- **The games by their names, regions and covers**: the console says the name and the region of each installed game, and a table of PlayStation titles that comes with MaxPack (71,942 PS5 and PS4 titles, from andshrew/PlayStation-Titles, MIT) names the ones that are no longer installed and tells the same game of another region. A game with no image shows the icon the console keeps of one of its saves, and, with **Covers from the PlayStation Store** on in Settings (off as it comes: until then MaxPack does not go to the store), its cover from the store, asked once and kept on this PC.
- **An editor and cheats** for a copy made for another user: a hex editor with search, compare and undo, and cheats from the Apollo collection or written by hand.

### Fixed

- `THIRD_PARTY_NOTICES` lists what the Saves section brought: the modules of SQLite for Go, the table of PlayStation titles and the collection of cheats it can fetch from; `tools/gen_third_party.py` writes all of them.

## [1.6.0] - 2026-12-07

MaxPack for the PC writes a PS5 package (`.pkg`) that the console installs, in Convert as a destination. The engine and the window have passed their tests on the PC. On a PS5 on firmware 13.60 with kstuff-ng 1.04, the package MaxPack made of a 9.5 GB game installed and started; that of a 580.6 GB game installed and played its opening scene: it started once `kernel.appSizeInGib` was removed by hand from the installed copy of its `param.json`; the engine now leaves it out of the package itself, and a package written that way has not been installed yet (the details are in the Added lines and in `docs/pkg-image.md`). The window itself has not yet had a test in the real window.

### Added

- **`pack --pkg`** writes a game's own files as a PS5 package (`.pkg`) that the console installs from Debug Settings › Game › Package Installer, with a kstuff that supports packages: Kraken-compressed (`--pkg-level stored|fast|balanced|smallest`, `balanced` by default), with the game's own licence and keystone, in the layout of phantomptr/ps5upload (a port in C, GPL-3.0-or-later; the Kraken encoder, the package writers and PlayGo). The bytes do not depend on `--threads`, and every file is read back from the package and compared before it counts. It leaves out the AMPR emulator and packs, what dump tools leave behind and an Unreal game's `Saved/`, and says how many files that is. A game with no licence of its own or no keystone (`no_licence`, `no_keystone`), executables that are plain ELF (`unsigned_executables`), a DLC (`not_a_game`) or a source that cannot give its dump whole (`not_whole`) is refused; so is a package over 1 TiB (`too_big`), and one that with its add-on room passes 450 GiB is written with a warning. `info --json` gains `not_stored_for_pkg`, and `--capabilities` `"pkg":true`. Only Sony's public RSA moduli are in it, never a secret key; `naps_meta_18.dat` is not written. [The format](docs/pkg-image.md).
- **.pkg in Convert** (**To** and **Convert all to**, when the engine writes it and the game gives every file of its dump a package carries): one `.pkg` per game, without its DLC, not estimated, with its messages in the 11 languages. When it is made, the end card says how to install it; **Delete the originals once checked** keeps the original of a game whose package leaves files of it out, and a `.p5z` made into a `.pkg` stays. A `.pkg` carries no `maxpack.sums`: it takes no repair data, is not verified later and is not sent from **Console**.
- **Tried on a console** (PS5, firmware 13.60; packages on the root of an exFAT USB drive, installed from Package Installer): with Kstuff Lite 1.11 a package installed but did not start (`sceFsMountPprPkg` 0x80020016); with kstuff-ng 1.04 it started. A 9.5 GB game (8.44 GB as a balanced package) installed and started. A 580.6 GB game (216.18 GB as a balanced package) installed on an M.2 drive in about 9 minutes; it started once `kernel.appSizeInGib` was removed by hand from the installed copy of its `param.json`; the engine now leaves it out of the package itself, and a package written that way has not been installed yet. Started that way, it played its opening scene smoothly. `naps_meta_18.dat` and any secret key were not needed. No other firmware, kstuff or game was tried.
- **Speed on the PC** (Ryzen 9 7950X3D, 32 threads; sources and outputs on USB SSDs or NVMe): the 580.6 GB game, from its `.p5z`, became the 216.18 GB package in 3836 s (about 151 MB/s of game data, the read-back included), and the 9.5 GB game became 8.44 GB in 68 s (about 140 MB/s). The size of the large game's package is close to that of Sony's own package of the same game.

## [1.5.0] - 2026-12-05

The first stable version since 1.2.0. It holds everything in the pre-releases 1.3.0-beta.1 to 1.5.0-beta.2 below, and the changes here to 1.5.0-beta.2.

### Added

- **History** (in the sidebar, above Settings): every queue that ended, newest first and grouped by day (**Today**, **Yesterday**, then the weekday or the date), each a card that opens to show what came of each game: its result, name, title ID, note, and the file it came from and the one it made. A queue is kept when at least one game of it was tried, whatever the section; the queues of the watched folder are kept too, marked **watched folder**, and one you cancelled is marked as such. **Find a game** (name, title ID or either path, every word you type) and a filter (**All**, **With problems**) narrow it; **Open all** and **Close all** open or close the cards. **Export…** asks for **XLSX** or **CSV** and where to save it, and writes one row for each game shown, with the find and the filter applied; **Open the text file** opens `history.txt` in the editor of the system, and **Clear history…** asks first, then removes both files. Dates in the text file and the export read `YYYY-MM-DD HH:MM`. The list is kept in `history.json` and `history.txt` in the settings folder; with no settings folder nothing is kept, and the page says so. Settings has **Keep in history** (**100**, **500**, **1000** or **All**, **500** by default): fewer than are kept leaves out the oldest at once. It has passed its tests on the PC, but not yet a test in the real window.

### Changed

- **Shorter panels**: the explanation of each choice and option (the cards of **Convert all to** and **Games packed already**, the hints of the side panel and of Settings) is now behind a small ⓘ after its name, and shows in a popup when you rest the pointer on the name, tap it, or reach its control with the keyboard; screen readers still read it with its control. Warnings and what says a state stay in sight, and so does why there is no repair data, now a warning of its own. The description under the title of a section reads in fewer, longer lines on a wide window.

## [1.5.0-beta.2] - 2026-12-05

A pre-release, with the changes below to 1.5.0-beta.1: the window only, the engine is the same. They have passed their tests on the PC, but not yet a test in the real window on every system.

### Added

- **When done** (next to **Start**): **Do nothing**, **Shut down** or **Hibernate** the PC once the queue ends, to leave a library compressing at night. A banner counts down 60 seconds first, with **Keep it on**, and stays within reach over the end card or any question asked meanwhile; changing the choice during the count starts it again with the new one. **Keep it on**, or turning the watched folder on, keeps the PC on and sets the choice back to **Do nothing**; starting other work also keeps it on. It does nothing after a queue you cancelled, or one where no game ran, and it is hidden while the watched folder is on. **Close open programs** (Windows only) closes the programs that would otherwise keep the PC on, without saving their work. **Hibernate** is offered only when the PC can hibernate, so never on macOS. macOS asks for permission the first time MaxPack shuts it down. The choice is not saved: MaxPack always opens with **Do nothing**. If the PC does not shut down, the status line says so, with the reason the system gave when there is one.
- **Find and filter the list** (Convert, Verify, Details and Rename, each with its own): the **Find in the list** box (Ctrl+F) shows only the rows whose name, title ID or path hold every word you type, ignoring case and accents, and a filter by result (**All**, **Not finished**, **OK**, **Error**, and so on, each with its count) appears once a game has ended; a game that could not be read counts as **Error**. "Showing 3 of 40" says how many are shown, and **Show all** clears both. Hidden rows are not skipped: they still run, and **Start**, **Clear list** and the counts work on the whole list. **Clear list** also empties the find and sets the filter back to **All**; the sort stays. Rows you add yourself (dropped, **Add files**, **Add folder**, sent from Details or the Explorer, a DLC chosen) empty the find and set the filter to **All**; rows from the watched folder do not.
- **Sort the list** by **Game**, **Size** or **State**: click a heading to sort up, again to sort down, and a third time to go back to the order added. A row that could not be read sorts with **Error**. The work follows the order you see, which is kept from the plan to **Start** and while that section's queue runs (the headings are off then, and say why), and games added while it runs join it in the order shown; with a sort chosen, the list sorts again once the reads stop.
- **A menu on each row** of the list (Convert, Verify, Details and Rename): right-click a row, or press the Menu key or Shift+F10 with the focus on a button in it. **Show in folder** (the output once the game is **OK**, else its source), **Copy title ID** (when it has one), **Copy name** and **Copy path**, **Verify only this** (in Verify, with nothing running) and **Remove from the list** (as the **✕**, so off while the game runs or has ended in the queue). While that section's queue runs, **Skip this** stops the game at work and goes on to the next, and **Take it out of the queue** drops one still waiting but keeps it in the list. A message says "Skipping ..." once the skip is taken, and the row turns **Skipped**, "Skipped by you", when the game stops: what was half written is taken away and the original is left untouched. One skipped while its repair data is being written, or while a `.p5z` that got DLC or an update is being verified, stays **OK** with its note, as it was already made. **Skip this** is not offered while the queue is being cancelled. A game skipped from the watched folder's queue is not picked up again until its file changes.

## [1.5.0-beta.1] - 2026-12-02

A pre-release, with the changes below to 1.4.0-beta.2. The `.ffpfs` and `.ffpfsc` images have passed their tests on the PC and MkPFS's own checks, but have not been tried on a console yet.

### Added

- **`pack --ffpfs`** writes a game as a single `.ffpfs` image (an unsigned PFS image, in the layout of MkPFS 1.1.0, made to be mounted by MaxPack for the console or ShadowMountPlus), in one pass from the dump: the same tree `--folder` makes, `maxpack.sums` at its root, and the same bytes for the same dump whatever `--threads` is. Once written, the image is read back (its layout, then every file against `maxpack.sums`) and deleted if it does not read back as written. Not tried on a console yet.
- **`pack --ffpfsc`** writes the game's original files, none packed and no runtime added, as an `.ffpfs` stored compressed (zlib level 9, 64 KiB blocks) inside a PFS container. A source that cannot give its whole original dump (a MaxPack `.exfat` with `replaced` originals) is refused with `not_whole`. Not tried on a console yet.
- **A `.p5z` or a MaxPack image to an `.ffpfs`, and an `.ffpfs` to the other kinds**, without compressing again: the packs and the files are copied as they are, each one checked against `maxpack.sums` on the way.
- **`verify`, `verify --quick`, `unpack --original` and `info` read an `.ffpfs` and an `.ffpfsc`** MaxPack made, through their `maxpack.sums`, as they read an `.exfat`; the quick verify also checks the image's layout. An image of another tool has no `maxpack.sums`: `info` describes it and `verify` says `not_maxpack`.
- **`--capabilities` says `"ffpfs":true`, `"ffpfsc":true`, `"send_ffpfs":true` and `"send_ffpfsc":true`**, so the window can tell whether its engine writes and sends these images.
- **`send` takes an `.ffpfs` and an `.ffpfsc`** as it takes an `.exfat` (contract v4). A MaxPack for the console that does not take them makes `send` end with exit code 21 (`ffpfs_unsupported`) or 22 (`ffpfsc_unsupported`), "update MaxPack for the console to 1.4.0 or later". Not tried against a real console yet.
- **A CI check against MkPFS 1.1.0**: in the linux job, each test image goes through `mkpfs verify` and `mkpfs unpack` and the files are compared with `maxpack.sums`; on every machine an independent Python reader (`tools/pfs_ref.py`) lists the same images.
- **Convert**: **.ffpfs** (a PFS image) and **.ffpfsc** (the game's own files in a zlib-compressed PFS container) in **To** and **Convert all to**, when the engine writes them. A game is compressed into a `.ffpfs` as into an `.exfat`, and a `.p5z` or a MaxPack `.exfat`, `.ffpkg` or `.ffpfs` become one another without compressing again; a `.ffpfsc` is made from any game whose original dump is whole. Both are verified, repaired and unpacked to their original dump as a MaxPack `.exfat` is, and the **Console** tab lists and sends them.

### Changed

- **Convert**: an `.ffpkg` asked to become the folder for the console as it is now says it is already one image for the PS5, made to be mounted as it is (keep it, or choose Original dump). An `.ffpkg` made by MaxPack has not been tried on a console yet.

## [1.4.0-beta.2] - 2026-12-02

A pre-release, with the changes below to 1.3.0-beta.3 (1.4.0-beta.1 was tagged with the engine still saying 1.3.0, so its build stopped and it was never released). The `.ffpkg` images have passed their tests on the PC and FreeBSD's own checks, but have not been tried on a console yet.

### Added

- **Convert**: **.ffpkg** (a UFS2 image) in **To** and **Convert all to**, when the engine writes it. A game is compressed into it as into an `.exfat`; a `.p5z`, a MaxPack `.exfat` and a MaxPack `.ffpkg` become one another without compressing anything again. A MaxPack `.ffpkg` is verified, repaired and unpacked to its original dump as a MaxPack `.exfat` is, and the **Console** tab lists and sends any `.ffpkg`.
- **`pack --ffpkg`** writes a game as a single `.ffpkg` image (UFS2, in the format of ShadowMountPlus's `mkufs2.sh`), in one pass from the dump: the geometry of `newfs -O 2 -b 65536 -f 65536 -m 0 -S 4096`, the same tree `--folder` makes, `maxpack.sums` at its root, and the same bytes for the same dump whatever `--threads` is. Once written, the image is read back (its layout, then every file against `maxpack.sums`) and deleted if it does not read back as written. `-o` must be `<name>.ffpkg` with a name of 1 to 63 bytes (`bad_name`, exit code 2), and a game with names an `.ffpkg` cannot hold (over 255 bytes, a `\`, a control character, invalid UTF-8, `.snap` at the root) is refused with all of them listed at once (`bad_names`). Not tried on a console yet.
- **A `.p5z` to `.ffpkg`**, and a MaxPack `.exfat` to `.ffpkg` and back (`pack <game.p5z|game.exfat|game.ffpkg> -o <image> --ffpkg|--exfat`), without compressing again: the packs and the files are copied as they are, each one checked against `maxpack.sums` on the way.
- **`verify`, `verify --quick`, `unpack --original` and `info` read a `.ffpkg`** MaxPack made, through its `maxpack.sums`, as they read an `.exfat`; the quick verify also checks the image's layout. An `.ffpkg` of another tool has no `maxpack.sums`: `info` describes it and `verify` says `not_maxpack`.
- **`--capabilities` says `"ffpkg":true` and `"send_ffpkg":true`**, so the window can tell whether its engine writes and sends `.ffpkg` images.
- **`send` takes an `.ffpkg`** as it takes an `.exfat` (contract v4: the SHA-256 of the whole file in `finish`). A MaxPack for the console before 1.3.0 does not take it: `send` ends with exit code 20 (`ffpkg_unsupported`, "update MaxPack for the console to 1.3.0 or later"). Not tried against a real console yet.
- **A FreeBSD CI check for the `.ffpkg` images** (`ffpkg-freebsd`): in a FreeBSD 14.3 VM, each test image goes through `fsck_ffs -n`, a read-only kernel mount whose files are compared with `maxpack.sums`, and a geometry comparison with `newfs`.

### Fixed

- **Arabic**: some texts showed "200E" next to a file extension, as a direction mark had lost its backslash. Each mark is written as an escape again, and a check of the texts refuses one that is not.

## [1.3.0-beta.3] - 2026-12-01

A pre-release, with the changes below to 1.3.0-beta.2.

### Changed

- **Convert**: the **To** choices are named by what they make, without notes: ".exfat", ".p5z", "Folder for
  the PS5" and "Original dump".
- **Convert**: a game that waits its turn in the queue that runs can still change its **To**; it leaves the
  queue and joins it again, at its end, with the new one. A game that started keeps its **To**.

## [1.3.0-beta.2] - 2026-12-01

A pre-release, with the fixes below to 1.3.0-beta.1; the `.exfat` images now start on a console with
MaxPack for the console (1.2.0-beta.2), tried from its internal storage.

### Fixed

- **Console** tab, while a game is sent: the time left counts only what is still to go over the network (it
  counted the console's check at the network's speed, and said about twice the real time); the covers no
  longer flicker at each tick of the bar; and the row of the game being sent shows its box ticked.

## [1.3.0-beta.1] - 2026-12-01

A pre-release: everything below works on the PC, and the `.exfat` images have not been tried on a
console yet.

### Added

- **Convert makes an `.exfat`** (**To**: ".exfat image (any loader)"): one image per game, named
  by the template with its title cut so that the name is at most 63 bytes before `.exfat`, written apart
  and checked in a step of its own (**Checking the image**, the engine's read-back) before the window's
  Verify. A game with names an exFAT image cannot hold is not made: its row lists the first 100 with why
  each one is refused (and how many more) and says that a `.p5z` holds any name; a source without
  `eboot.bin` and `sce_sys/param.json` is refused too. An `.exfat` gets the runtime, the DLC and the
  repair data a `.p5z` or a folder gets; on a FAT32 drive it is judged by the size of the image (the game
  and the room the image takes) and has texts of its own. With **Delete the originals once checked**, an
  original whose `.exfat` lacks files of it (what MaxPack replaces with its own, which only a `.p5z`
  keeps) stays, and its row says why. The **To** options are ".exfat image (any loader)", ".p5z (for
  keeping)", "Folder for the PS5" and, from a `.p5z` or a MaxPack `.exfat`, its original dump. It is made to be mounted by MaxPack for the console, ShadowMountPlus or
  Kraken Mount; it has not been tried on a console yet.
- **Estimate**, a button beside Start in Convert: it compresses a sample of each game of the list at the
  chosen level (Compare levels' sample, nothing written) and each row says what its **To** would give and
  how long it would take; a row that does not pack is not estimated. A file compressed already (a `.pkg`, an `.ffpfsc`, an image with compressed
  files) is estimated by itself as it is added, and its row warns before Start when what its To makes
  would be about the same size as the file or bigger. A game packed already with zstd packs (an `.exfat`
  MaxPack or another tool made, a Dump Forge or Alembic folder) is not sampled: with Keep packs, MaxPack
  keeps its packs as they are, so its row says what its To makes would take about the same; packed again,
  Estimate says its size cannot be estimated beforehand. Neither ever blocks.
- **A `.p5z` converted to `.exfat`** in Convert (its **To**): the image goes to the destination, its packs
  copied as they are (nothing compressed again), checked by the engine and by Verify; the `.p5z` is never
  changed, no original is removed and its end card offers Send. A `.p5z` that grew has its packs laid out again.
- **Verify, Original dump (To) and repair data of an `.exfat` MaxPack made**, and Details cards for
  it (**Made by**, **Not in it**). The files of the dump an image does not keep are said and not counted as
  damage. An `.exfat` of another tool has no `maxpack.sums`: it says it cannot be verified, is never
  unpacked or repaired, and can still be sent.
- **`.exfat` in the Console tab**: the library lists `.exfat` and `.p5z`, and any `.exfat` can be marked
  and sent (a console without image support says to update MaxPack for the console to 1.2.0 or later; the
  console's own words are shown when it refuses an image with nothing listed as damaged); the console's
  `.exfat` games show with their kind, one another tool has mounted shows "mounted by <tool>", and the
  images MaxPack for the console does not play are listed with their reasons. The watched folder makes
  and sends `.exfat` images when the last **Convert all to** says so.
- **`pack --exfat`**: the game in a single `.exfat` image, written in one pass straight from the dump, with no
  folder in between. It holds the same tree as `--folder` (the loose files, the packs, both indexes, `fakelib/`,
  and with `--dlc` the `addcontN/` folders and `dlc_emu.ini`) plus `maxpack.sums`, hidden at its root: the
  SHA-256 of every file the image holds and of every file of the dump (version 1, in
  [docs/exfat-image.md](docs/exfat-image.md)). The geometry is fixed: the volume at byte 0 with no partition
  table, 512-byte sectors, 64 KiB clusters and one FAT; the label is the TITLE_ID, the dates are the files' own
  (in UTC), and the image ends with 0.5 % of its data free (64 MiB to 512 MiB). The same dump and options give
  the same bytes, whatever `--threads` is. It is made to be mounted by any loader of exFAT images, such as
  ShadowMountPlus or Kraken Mount; it has not been tried on a console yet. Once written, the image is read
  back as `verify --quick` reads it (the phase `verifying`); one that does not read back is deleted
  (`verify_failed`). `-o` must be `<name>.exfat` with a name of 1 to 63 bytes (`bad_name`), and a game with names
  an exFAT image cannot hold (a `:` or a `?`, two names that differ only in case, ...) is refused with all of
  them listed (`bad_names`), as is a source without `eboot.bin` and `sce_sys/param.json` at its root
  (`not_a_game`). `pack --volume-limit N` makes smaller volumes, for testing.
- **`pack <game.p5z> --exfat`**: a `.p5z` into an image without compressing anything again: its packs are
  copied as they are, except those of a `.p5z` that grew (`add`, `update`), which are laid out again with a new
  `ampr_zstd.index` (`relaid` in the result line). `--runtime` goes with it; the options that change the packs
  (`--level`, `--keep-packs`, `--dlc`, ...) are refused.
- **`verify`, `verify --quick`, `unpack --original` and `info` on an `.exfat`**: they read the image through its
  `maxpack.sums`. `verify --quick` reports `sha256`, `header`, `read`, `missing`, `size` and `extra`; `verify`
  also decodes every packed file of the dump; `unpack --original` rebuilds the dump, dated with the original
  dates, and lists as not stored what only a `.p5z` keeps (`not_stored`); `info` takes the title, version,
  name and sizes from `maxpack.sums` (`maxpack_image`, `not_stored`). An `.exfat` without `maxpack.sums` was
  made by another tool: `not_maxpack` (exit code 1). `verify --json` says `files_skipped`.
- **`send` of an `.exfat`** (send contract v4): the same upload as a `.p5z`, and the finish request carries the
  SHA-256 of the whole file, hashed while it is sent (and, on a resume, over what the console already has
  first). A console without image support says `bad_name` and `send` ends with exit code 19
  (`exfat_unsupported`): update MaxPack for the console to 1.2.0 or later. An image the console's check refuses
  with nothing listed (not a game it can play, not the length sent, or not read back now) is said in the
  console's words, also in `detail`, rather than as arrived damaged (exit code 13 either way).
- `--capabilities` says `exfat` and `send_exfat`.
- **fsck in CI**: every test image goes through `fsck.exfat -n` and a read-only kernel mount on Linux, and
  `fsck_exfat -n` on macOS, besides a check with an independent reader that its files are the ones
  `maxpack.sums` lists (`tests/tools/test_exfat_fsck.py`).

### Changed

- **Convert** takes the place of Compress and Decompress: drop any game and each row says what it is (From) and what it becomes (To: `.exfat`, `.p5z`, a folder for the PS5, or, from a `.p5z` or a MaxPack `.exfat`, its original dump); **Convert all to** sets every row at once and starts at the last `.exfat`, `.p5z` or folder chosen. Files dropped or opened from the Explorer go there, a `.p5z` too. Details no longer converts: its card takes a game to Convert.
- The default of **Convert all to** is `.exfat`, and a saved `.p5z` choice moves to it once (the first save of
  any setting marks it done, so a `.p5z` picked afterwards stays). The window needs an engine that says
  `exfat` and `send_exfat` in `--capabilities`.
- A pre-release installed by hand (1.3.0-beta.1) is offered its final version and anything newer, never an
  older release; `releasesign` signs pre-releases too.
- The Windows description of MaxPack (Default apps) says it converts games to `.exfat`, `.p5z` or folders.

### Fixed

- `unpack --folder` of a `.p5z` that grew (`add`, `update`) reads each of its volumes whole against its SHA-256
  before it lays the packs out again, and a damaged one stops it ("the SHA-256 does not match"): their chunks
  used to be copied into the folder unchecked. `pack <game.p5z> --exfat` does the same.

## [1.2.0] - 2026-11-28

### Added

- **Console** in the PC window: your `.p5z` of one library folder beside what the console has, each marked
  (on the console, another version on it, not there, needs repair), and what the console lists (games with
  cover, version, size, drive, verified date, duplicates), view only. Connect once with its IP address and
  code, or find it on the local network; tick the `.p5z` and send them to a drive, in one queue with the
  other jobs, and delete what a stopped send left. The send dialog of Details is gone: its **Send to the
  console** button opens this section with the file marked.
- `info --json --read-only` and `icon --read-only` read a `.p5z` without undoing an interrupted change; `info --json` says `interrupted_append` for it (and `--capabilities` says `read_only_info`).

## [1.1.0] - 2026-11-27

### Added

- **Games packed already with zstd packs** (`ampr_zstd.index` and its `ampr_zstd-NNN.pak`, as Dump Forge,
  Alembic, ModGames44's `.zstd` exFAT image and MaxPack's own `--folder` have them) go to a `.p5z`, from a
  folder, an exFAT, UFS2 or PFS image or a `.pkg` alike: `pack` reads them as the files they were made of, its
  loose ones and the ones in its packs, decompressed as they are read, with the dates of `ampr_emu.index`; the
  packs, both indexes, `ampr_commands.bin`, the runtime's logs and the other tool's `fakelib/libSceAmpr.sprx` are
  left out. Compressed again (the default), the `.p5z` has the files and dates of the dump they were made of,
  whatever the other tool packed or left loose, and is byte for byte that dump's `.p5z` at the same level and
  options when the tool kept the dates of the loose files and the dump had no `ampr_emu.index` or runtime
  files of its own. `--keep-packs` copies the chunks of the packs as they are, each read once and
  decompressed only to check it and hash each file, and keeps their level; what MaxPack leaves loose comes
  out of the packs, and what it packs that the packs lack is compressed at their level. Refused with a code in
  `--progress json`, nothing made and nothing written to the source: damaged packs or indexes, a chunk that
  is not one zstd frame (`packs_damaged`); a file both loose and packed whose two copies differ, or a file
  that is a folder too (`packed_and_loose`; the same file kept loose beside the packs, as a game packed in
  place has it, is taken once, from the packs, its copy compared as it is read); a file `ampr_emu.index` lists that is not there, or loose of another size
  (`packed_file_missing`); LZ4 packs MaxPack does not read (`packs_lz4`, below); a DLC packed already
  (`dlc_packed`). A read of the source that fails is said as such (`io`). The index and volumes are the ones named exactly as the
  console's runtime opens them; the index may take 512 MiB, as the runtime's. Before, a packed game was
  refused, and one with LZ4 packs was packed as if it were a dump. The `.p5z` format does not change: `pack`
  says `made from a packed game` (`from_packed`, `packed_level` and `kept_packs` in its result), and
  `info --json` of a game says `packs`, `packed_level` and `unpacked_size`, and reads a packed game as `pack`
  does for its completeness and whether it is a DLC. `pack --dlc` of a DLC packed already, and `update` with a
  new dump packed already, are still refused. The window: a game packed already is no longer skipped in
  Compress, and a `.zstd` is taken as an image; its row says "already packed (zstd, level N)", **Games packed
  already** in the panel chooses **Compress again (smaller)** (the default) or **Keep their packs (faster)**,
  the room it needs is that of its files unpacked, what it saved is against what it took on disk, the
  ampr-emu-ng in use goes into a folder made of it, its DLC go inside it, and once made its row says what it
  was made from; a DLC packed already goes inside no game.
  The report says the packs of each game and the choice. Texts in every language.
- **Games packed already with LZ4 packs** (`ampr_assets.index`, `AMPRPAK4`, and its `ampr_assets-NNN.pak`, with
  the `.crc` and `.runtime` files when there are, as drakmor's ampr_emu, exFAT2AMPR and Dump Forge's LZ4 option
  make them) go to a `.p5z` too, from a folder, an image or a `.pkg`: read as the files they were made of, with
  the sizes and dates of the manifest, and always compressed again (LZ4 chunks cannot go into a `.p5z`:
  `--keep-packs` keeps zstd packs only, and says so). The `.p5z` is byte for byte the dump's, on the same
  conditions as from zstd packs. The reader, in C, is ported from ampr_emu's and ampr-emu-ng's
  (GPL-3.0-or-later) and makes all their checks: the headers and CRCs of the manifest and of each volume, safe
  paths and their hashes, sizes, each chunk inside its pack and on its pages, at most 1 MiB, raw or LZ4 (shared
  chunks allowed), each file with chunk records of its own, no more files, chunks or packs than ampr-emu-ng
  takes, and each chunk decoded against its size and the CRC file. Damaged packs (`packs_damaged`), a file
  missing (`packed_file_missing`) and a loose copy that differs from the packed file (`packed_and_loose`) are
  refused as with zstd packs; a game packed in place, its files kept beside the packs as
  `ampr_pack.py pack --root app0 --output app0` leaves it, is taken. `packs_lz4` is now only for an older manifest
  (`AMPRPAK1` to `AMPRPAK3`) or zstd and LZ4 packs in one game. LZ4 blocks are decoded with lz4 1.10.0
  (BSD-2-Clause), a new submodule in `third_party/lz4`, of which only `lib/lz4.c` is built. `info --json` says
  `"packs":"lz4"`, its packed files, volumes and size unpacked, and `pack`'s result says `packs`. The window
  takes them in Compress, its row says "already packed (LZ4)" and, once made, "made from a packed game,
  compressed again"; the choice for packed games does not apply to them, and the report says so. Texts in
  every language.
- **ampr_emu.index's hash table is checked in one pass:** a forged one (no empty slot, every row far from
  where its hash starts), which `pack` of a packed game reads, took rows × slots steps (minutes, or much
  longer).

- **Look for new versions** (Settings › Internet, off by default; until it is on, MaxPack does not go on the
  internet): once each time the window starts, it asks GitHub's API for the latest release of
  DeLFuS77/maxpack and, only when it is newer, downloads its `SHA256SUMS` and `SHA256SUMS.minisig` and
  checks the minisign signature (Ed25519, both the signature and its trusted comment; prehashed and legacy)
  with the release keys built into the window, with Go's standard library; the trusted comment must be
  `MaxPack` and the tag's version, so an old signed list put under a newer tag is refused. Only then does it
  offer it: on Windows the installer is downloaded, checked against the signed list (and again before it
  runs; kept for the next start while it is whole, and deleted once up to date), and **Update** runs it and
  closes MaxPack; on macOS, Linux and the portable version, **Open its page**. Only
  GitHub's hosts over HTTPS. The keys (`gui/internal/update/release.pub`) are the author's release keys,
  the main one (`64300306F44900F2`) and a spare (`7090921881F567B0`), the same that sign NXPress's releases;
  a signature by either is taken. `docs/releasing.md` says how each release is signed.
- **`tools/releasesign`** (in `gui/`, ported from NXPress, by the same author): `go run ./tools/releasesign
  X.Y.Z` checks the draft of `vX.Y.Z` (each file against `SHA256SUMS`, and `gh attestation verify` against the
  commit of the tag), asks for the private release key without showing it, signs `SHA256SUMS` with the
  trusted comment `MaxPack X.Y.Z`, checks it with the keys of `release.pub`, uploads `SHA256SUMS.minisig`
  and publishes when told; `-check` tells whether a stored key is one of them.
- **Keyboard shortcuts** in the window: Ctrl+O adds files, Ctrl+Shift+O a folder, Ctrl+Enter starts, Esc
  cancels the queue once asked (also with a checkbox, a choice or a slider in focus, not while typing in a
  field), Ctrl+P pauses or resumes, Ctrl+1 to Ctrl+5 open the sections (⌘ on macOS), with any keyboard layout
  (Russian and Arabic ones too). Settings › Keyboard lists them.
- **Accessibility:** the bars are progress bars with their value (and whether they are paused), the ✕ of a
  row says which game it takes out, the status of the queue and the notices are read out, and every text
  reads at 4.5:1 at least in both themes (links in a darker blue; coral and amber darker in the light
  theme).
- **Sound and notice at the end** (Settings › While working, on by default): a queue that ends while the
  window is not in front is told by a notice of the system with its sound; where there is no notice (the
  portable version) or it makes none (Linux), by a short sound of MaxPack. In front, only the end card.
- **Pause and resume:** `--control stdin` takes the lines `pause` and `resume` (pack, unpack, verify,
  add, update and compact; not analyze --levels and measure, which time what they do, nor send). A pause stops the work at its next batch: the
  threads end the block they have and take no other, and nothing more is read or written, so the CPU and
  the disk are free; memory stays. Resuming goes on from there with the same result. With `--progress
  json` they say `{"event":"paused"}` and `{"event":"resumed"}`; a cancel while paused cancels. In C,
  `mp_pause_set` (`src/analyze/mp_parallel.h`). In the window, **Pause** and **Resume** next to Cancel in
  Compress, Decompress and Verify: nothing else starts while paused (`maxpack-par2`, which cannot pause, is
  suspended), the taskbar shows it paused (the Dock of macOS keeps its percentage), the watched folder waits,
  and the PC may sleep. A queue whose last game ends while paused ends at once, with its end card, notice and
  sound. Closing the window with a paused queue says it cannot be resumed after MaxPack closes.
- **Send to the console:** `maxpack send <game.p5z> <ps5-ip> --code <6 digits> [--drive <id>]` sends a
  `.p5z` to MaxPack for the console over the network, which verifies it when it has it whole and only
  then gives it its name. It shows the MB/s and the time left, goes on from what the console has after
  a broken connection, a pause of the console or a stop (Ctrl+C, a cancel, the window closed: the console
  keeps what arrived; `--delete-on-cancel` and `send --discard` delete it), and ends with what the console's verify
  says, with an exit code and a message for each refusal (receiving off, wrong code, already there,
  busy, no space, FAT32, file name, no such drive, arrived damaged). `send --discard` deletes what a send
  left with the console's own request for it (`POST /api/receive/discard`), never a new receive, so a drive
  that is full does not refuse it; it uses only the name of the `.p5z`, never touches one whole there, and
  says when nothing of it was there (`"deleted":false`); exit code 18 when the console could not delete it (with its words), and its own code
  (`discard_unsupported`) for a console that has no such request. While the console lets go of a receive of it
  at work (`409 busy` with `retry_after`) it waits and asks again, for up to 75 s, saying so. Every end of a
  send after its receive began that is not a whole send (Cancel, the window closed, Ctrl+C, `--control stdin`
  cancel, a stall, the `.p5z` unreadable here, an answer of the console that is not right) tells the console the
  PC left (`POST /api/receive/leave`), so that it lets go of the receive at once; a receive paused that way
  (`left`) is resumed as an idle one. A drive with no room where part of it is already (a send that stopped, a resume after
  a write error, or an earlier and bigger copy of it) says how much is there (`kept`, `have`); "kept" is said
  only when something arrived. What this PC slept during a send is never counted against the console: two clocks
  tell it (one that counts sleep and one that does not, on Windows, Linux and macOS), and the stall starts again
  on waking; a stall that comes after says the PC slept meanwhile, and one gap of `--stall` between two looks
  says the PC slept (`slept`), not that nothing moved on the console. `info --json` reads a `.p5z` under the
  name it is made apart with (`<name>.p5z.maxpack-tmp`). `send --drives` lists the console's
  drives with their free space; `--json` gives progress lines for a front end. In the window: Settings
  > MaxPack for the console (its IP address and pairing code; the code goes only to `maxpack-core`, in
  its environment, never into a log or a report), and **Send to the console** on the card of a `.p5z`
  in Details and on the end card of Compress, with the drive and its free space, the bar, Cancel and
  the end card; several `.p5z` go one after another. **Delete what arrived on the console**, on the row,
  shows after a send that stopped or did not end, also one that found no room while part of it was there,
  or whose engine had to be killed after a cancel (the console may keep some then); its row says, for the whole
  wait, that the console is letting go of the receive (and the window waits up to 5 minutes for it). The send card says the console checks every volume and
  loose file. Needs MaxPack for the console with Settings > Receive games from the PC.
- **Quick verify:** `maxpack verify --quick <game.p5z>` (text and `--json`) checks a `.p5z`'s header,
  footer and index, each volume's SHA-256 and header, and each stored file's SHA-256, without
  decompressing the packs: at the speed of the disk. In C, `mp_p5z_verify_quick`
  (`src/pack/mp_verify_quick.h`), with progress and cancel, for MaxPack for the console to check what it
  receives. It works on `.p5z` files as packed and grown, and reads one whose append stopped as it was.
- **Watched folder** (Settings > Watched folder, off by default): while the window is open, each dump
  folder, image or `.pkg` that arrives at the top of one folder is compressed with the settings of
  Compress once nothing new in it has changed for a minute (and no program holds a file of it open for
  writing: on Windows, and on Linux for the user's own programs, by `/proc`; macOS has no such look;
  downloads at work are left alone), its DLC with it; what is in the destination already is skipped, a game
  that lacks files of its list stays in the list with its warning, and what ended is not handed over again
  until it changes. A game it compressed well that grows or loses files afterwards (a copy that stalled for a
  minute and went on) is compressed again in place of the `.p5z` it made, only while that very file (its size
  and date, kept) is still there and the game is the same in the same version, at most twice in a row, and its
  row says so; the window decides it again before anything is made (the source must still be what was handed
  over) and right before the swap, where it reads what was made and what it would replace (`info --json`): both
  must be the game and version planned, and the version kept for next time is the one the made `.p5z` says. The
  `.p5z` it replaces goes to the recycle bin under a dated name (`<name>.p5z.maxpack-old-<date>`), or stays
  beside it under that name where there is no bin, and the row says which: never deleted for good. Anything
  else there stays (a change of dates alone is no reason, nor is a version not known on either side). A new version of a game whose `.p5z` is in the
  destination is skipped with both versions on its row, pointing to Details › Update with a new dump…; an
  older dump is said to be older; nothing is updated by itself. What the window puts in the folder (Decompress
  there, a folder for the console made there) is never new. On a share that drops, closing the window or
  choosing another folder does not wait for a look at work, and what a listing misses is forgotten only after
  3 listings in a row (an empty listing, or one that cannot check an entry, forgets nothing). A game a program
  keeps writing into waits, and Settings says which one after a couple of minutes. What is
  there when it is turned on is offered, not compressed. Its originals are always kept, whatever Settings
  says (a queue started with its games in it does not list them as going): it only compresses (and sends),
  and a game that changed while it was compressed fails and comes again once whole. **Send them to the
  console too** sends each `.p5z` made; a console that has the older copy of one made again says so. Windows,
  macOS and Linux (it looks every 5 seconds).
- The HTTP client of the engine takes headers of its own and a response as soon as its `Content-Length`
  has arrived.

### Changed

- **Verifying and packing are faster on CPUs with SHA instructions, and the loose files of a `.p5z` use
  all the threads, with the same output byte for byte.** SHA-256, which `verify --quick` computes over
  a `.p5z`'s volumes and files and `pack`, `unpack` and `verify` over every file, runs on the x86 SHA
  extensions on the console too when its CPU reports them (only the PC build used them; the console
  read a 35.5 GB `.p5z` in `verify --quick` at about 182 MB/s, the speed of the portable code) and on
  the ARMv8 SHA-2 instructions on Macs with Apple silicon. Elsewhere it stays on the portable code, and
  the instructions are used only once they give its digests. On a 32-thread PC they hash at about
  2 GB/s, against 0.4 GB/s for the portable code. The loose files' zstd 19 frames (up to 32 MiB each)
  went through one 32 MiB slot per thread, so while a large frame was compressed the small files
  behind it left the other threads idle; now up to as many bytes as those slots held, in pieces of any
  size, are compressed at once, and a generated game with 228 MB of loose files packs to a `.p5z` in
  6.1 s instead of 9.7 with the default threads (7.3 s instead of 12.4 with 5). Frames, order and
  index are the same: a new identity test packs many small loose files among files of over 32 MiB at
  1, 3 and 8 threads to the bytes the previous engine wrote.

### Fixed

- **The size of an image or a package in the lists** is what its file takes on disk, as the file manager
  says (a compressed `.pkg` showed the size of the game in it, which can be more than twice its file, with
  nothing saying so); for a compressed one, the line under its name adds what the game takes unpacked when
  that is more than 1 % apart ("512.0 GB unpacked"), and the foot of the list adds up the files. The
  space a queue needs is still counted from the game, and what it saved from the file, as before.
- **Growing a `.p5z` in the window:** a cancel during the verification that follows an update (or DLC
  added) said "Cancelled", although the `.p5z` had grown already, and the same update tried again then
  failed with `same_version`. The row now says that it grew and was not verified, ends as done, and
  Details reads it again. An update no longer warns that it "may not fit" for the size of the whole new
  dump: what it adds is known only once the engine compared it, and the engine stops before writing
  anything when that does not fit.
- **FAT32:** a game under 4 GiB whose DLC take it over 4 GiB gets the FAT32 warning before starting (and
  `--max-file-size` when you go on), instead of failing as it is written.
- **Compress with DLC:** the foot of the list counts the DLC apart from the games ("2 games, 2 DLC"),
  and **Copy report** of a game made counts the DLC that went inside it, not the DLC rows the list has
  now.
- **A `dlc_emu.ini` written by hand** is listed (Details, `info --json`) as dlc_emu reads it: comments
  after `#`, spaces inside the brackets, keys the same without `_`, `-` and case, a `[PSAC]` without
  `mount_point` in `addcont0`, `addcont1`... as dlc_emu puts it, and the entries dlc_emu skips (a content
  ID or a label it does not take, a label already taken, a mount point of 16 characters or more) left
  out.
- `unpack --folder` of a `.p5z` that grew: its progress ended below 100 %, as it counted the room
  between the chunks, which is not written.
- A malformed `.p5z` (its CRCs right, as a crafted one has them) is refused where it was not: `compact`
  of one with volumes or packed files but no `ampr_zstd.index` (it wrote a copy without them), `add` and
  `update` of one whose header names another `archive_id` or level than its packs (what grew would not
  open), and `info --play` (`mp_play_open`, what MaxPack for the console plays through) of one whose
  volume records are not the volumes of its packs. `info --play` also refuses a `.p5z` of more than 256
  volumes, the most `maxpack.image` takes; `mp_play_open` leaves that to the console, which says "too
  many volumes" rather than "damaged".
- **Covers:** the reader of the thumbnail provider reads an icon's frames only as large as zstd makes
  them, and at most 64, so a hostile `.p5z` cannot make the Explorer read far more than an icon.
- **Uninstall:** with the Explorer still holding the thumbnail provider, the uninstaller left
  `maxpack-thumbs.dll` and the install folder behind. It now moves the DLL to the temporary folder (sets
  it aside in the folder when that is on another drive), and never leaves a delete at a restart on the
  DLL's own path, which would take the DLL of a later install.
- The switch **Open .p5z files with MaxPack**, in the installer and in Settings, says that it also shows
  each `.p5z` with its game's cover in the Explorer, in the eleven languages.
- **A `.p5z` another program holds:** Add DLC, Update and compact said "another MaxPack is changing this
  .p5z" also when the Explorer held it to make its cover, or an antivirus to check it, which sent you looking
  for a second MaxPack. They now say what may hold it (another MaxPack, the Explorer making its cover, an
  antivirus) and to try again in a moment. MaxPack's cover provider only reads the stream the Explorer opens.
- **Update:** while an antivirus held the thumbnail provider without delete sharing, the installer showed
  NSIS's "Error opening file for writing" with Abort/Retry/Ignore. It now keeps the one there until the next
  update, asks nothing, and a line in the install's details says so.
- **A swap held for a moment:** replacing a `.p5z` (Replace, or the watched folder making its own again) waits
  a few seconds for a program that holds the old one (the Explorer making its cover, an antivirus) instead of
  failing and throwing the verified new one away; a power cut between its two renames leaves the old one
  journaled (the journal is on the disk before the renames begin), and **Clean** puts it back, with words of
  its own ("a replace cut short does not lose the .p5z that was there").
- The choice of what to add to a `.p5z` (Add DLC, Update) is no longer drawn as a warning.

## [1.0.7] - 2026-11-26

### Added

- **A `.p5z` grows without packing it again.** `maxpack add <game.p5z> --dlc <DLC>` puts DLC that come
  out later into a `.p5z` already made, as `pack --dlc` would have (the next `addcontN/`, `dlc_emu.ini`
  written again with the DLC it had and the new ones). `maxpack update <game.p5z> <new dump>` makes it a
  new version of its game: it compares the new dump with the `.p5z`'s list by path, size and SHA-256,
  compresses only what is new or changed, drops what is gone and keeps the DLC; it must be the same game
  in another version (a DLC given as the new dump is refused: `not_a_game`), and when more than half of
  the game changed it stops unless given `--force`. Both
  only **append**: new regions, new volumes after the old ones (same `archive_id` and level), a new
  index and footer; nothing before the old end is written again. The new index is of **version 2**
  (`prev_size` and `grown` after version 1's fields), which readers of before refuse; a `.p5z` that never
  grew stays of version 1, byte for byte. Its packs follow ampr-emu-ng's p5z rules (chunks in any order,
  room between them, headers that count fewer volumes), which need ampr-emu-ng `v0.5.1-maxpack.2`; at
  most 256 volumes. Tested on the PC end to end; not yet on a PS5.
- **Cut short, nothing lost.** Before appending, MaxPack writes `<name>.p5z.maxpack-append` (the size and
  footer the `.p5z` had). A failure or a cancel cuts the `.p5z` back exactly; after a power cut, every
  command that opens the `.p5z` (and so the window) does, and says so; a reader meanwhile sees the
  `.p5z` as it was. Another MaxPack never undoes an append at work. The journal's name is flushed to
  disk before the first byte is appended; one that cannot be read is left alone with its `.p5z` (`add`,
  `update` and `compact` stop saying so); an append that had ended before its journal could be deleted
  is kept, and `add`/`update` say so (`journal_left`).
- `maxpack compact <in.p5z> -o <out.p5z>`: a copy without the room `add` and `update` leave, copying
  what is stored and laying the chunks out again, nothing compressed again; it is of version 1, the
  `.p5z` packing that dump gives. `info` says how many times a `.p5z` grew and the room it does not use;
  `info --json` has `grown`, `unused_bytes` and `recovered`; `info --play` ends with
  `"index_version":2,"grown":N` for one that grew. `unpack --folder` of one that grew lays its volumes
  out again, so the folder works anywhere; the console installer refuses one (`grown_p5z`).
  `--capabilities` has `grow`. The repair data of a `.p5z` that grew no longer match it: MaxPack says so.
- **The window:** in Details, the card of a `.p5z` has **Add DLC…** and **Update with a new dump…**, each
  with its bar, **Cancel** and end card; the `.p5z` is verified after it grows, and gets its repair data
  again when it had some. An update of most of the game says so and offers **Update anyway**. Details
  says how many times a `.p5z` grew and the space it does not use. In its 11 languages.
- `maxpack info --sums <game.p5z>`: what the index records of its packs, as `level N`, `archive_id <hex>`
  and one `ampr_zstd-NNN.pak <size> <sha256>` line per volume (the SHA-256 of its bytes after its 64-byte
  header), the lines MaxPack for the console prints after packing on the console, so that `diff` compares
  the two packs. `info --json` of a `.p5z` has the same as `archive_id`, `level` and `volume_sums`; in C,
  `mp_p5z_sums_get`, `mp_p5z_sums_lines` and `mp_p5z_sums_json`. For `.p5z` files that grew too.
- **DLC inside the `.p5z`.** `pack --dlc <DLC>` (as many as needed) puts a game's DLC inside what is
  made of it: a PS5 package of additional content (`.pkg`, with the same passcode) or a dumped DLC
  folder (`sce_sys/param.json` and no `eboot.bin`), of the game's title ID. Each DLC with files of its
  own goes, all its files, to `addcont0/`, `addcont1/`... in the order given (at most 100); a license
  only adds no folder. MaxPack writes `dlc_emu.ini` at the root: `[PSAC]` with the `content_id` and
  `mount_point=/app0/addcontN` of each DLC with files, `[PSAL]` with `download_status=NO_EXTRA_DATA`
  for each license. On the console, MaxPack for the console finds that file loose in the `.p5z` and
  adds dlc_emu, which tells the game its DLC are installed where the file says, inside the `.p5z`: one
  file with the game and its DLC, nothing installed. The `.p5z` is still of format version 1, so MaxPack
  for the console 1.0.1 plays it; it verifies and unpacks as any other, and its original is the dump
  with the `addcontN/` folders and the `dlc_emu.ini`. A DLC's `sce_sys/` stays loose, as the game's
  does, so its `addcontN/` folder is a real one in the console's cache too. It stops before writing anything, with the reason
  and an error code for `--progress json`, for a dump that has its own `dlc_emu.ini` (`dlc_has_ini`: two
  lists are not mixed), more than 100 DLC with files or an ini over the 32 KiB dlc_emu reads
  (`dlc_too_many`), and (`dlc_refused`) a DLC of another game, the same one twice, a content ID that is
  not 36 characters, a "DLC" with the game's own content ID, a game given as a DLC, a DLC folder
  without `param.json` or already packed, or a game with no title ID. What dump tools leave behind and
  the OS's files are left out of a DLC, and make no license a DLC with files. The result line has `dlc_data`, `dlc_license` and `dlc_bytes`. A game whose
  **Fakelib** setting on the console is **Off** gets no dlc_emu and sees none of its DLC. That a game
  reads a DLC with files of its own from inside a `.p5z` has not been tried on a real PS5 yet.
- `info --json` says `content` (`game` or `dlc`), `dlc_data` (a DLC with files of its own, not a license
  only) and `dlc`: the DLC a game carries, from its own `dlc_emu.ini`, each with its content ID, whether
  it has data, its folder, and the size and files in it. A DLC's `title_id` is its content ID's. `info`
  and `icon` open a DLC package; `analyze` and `pack` still take only a game, and a DLC package given as
  one says to use `--dlc`. `--capabilities` has `dlc`.
- **The window:** in Compress, a game's DLC are dropped with it, added with **Add files** or **Add
  folder**, or with **Add DLC** under the game; each goes inside every game of the list with its title
  ID. The game's row says how many ("with 2 DLC"), the DLC's row which game it goes inside, or why it
  goes in none (no game of its ID in the list, the same DLC twice, or it came after its game started).
  One the engine would refuse (no content ID dlc_emu takes, or the content ID of a game of the list) is
  an error on its own row and never stops a game. Compress waits until every row is read, so no DLC is
  left out for being read late. A
  DLC is never compressed alone and its original is never deleted. Details says what a DLC is and lists
  the DLC of a `.p5z`; **Copy report** says how many, never which. In its 11 languages.

- **`.p5z` covers in the file manager.** With **Open .p5z files with MaxPack** on (Settings › Windows
  Explorer, or the installer), the Windows Explorer shows each `.p5z` with its game's cover, its
  `sce_sys/icon0.png`, as its thumbnail, in the views with medium icons or larger, whichever program
  opens `.p5z` files. It is `maxpack-thumbs.dll`, next to `MaxPack.exe`: a thumbnail provider of the
  Explorer, registered for you only (under `HKEY_CURRENT_USER`, no administrator) with that place and
  taken away with it, or when you uninstall MaxPack. It reads only the header, the footer and the index
  of the `.p5z` and the cover itself, never the game, within caps (an index of 64 MiB compressed or
  128 MiB unpacked, a cover of 8 MiB and 4096 pixels a side): a `.p5z` still being copied, damaged,
  over a cap or not a `.p5z` at all shows the normal icon. The cover is decoded with WIC, which comes
  with Windows, and the DLL carries its own C runtime. A place that MaxPack 1.0.6 or before turned on
  gets the covers the first time the window opens. An update goes in while the Explorer has the DLL
  loaded: the installer sets the loaded one aside and deletes it when it can. The portable version has
  no DLL, and still writes nothing in Windows.
- **Linux:** `install.sh` also installs, in `~/.local/share`, the type of `.p5z` files
  (`application/x-maxpack-p5z`, by the name and by the first bytes) and a freedesktop thumbnailer
  that runs `maxpack-core icon`, for the covers in file managers that run `.thumbnailer` files outside
  a sandbox, such as Thunar (through Tumbler); others may show them too. GNOME Files runs thumbnailers
  in a sandbox that cannot see `~/.local`, where this install puts the engine, and KDE Dolphin does not
  use `.thumbnailer` files: neither shows the covers. `install.sh --uninstall` removes them. The menu entry says MaxPack opens `.p5z` files.

### Changed

- The check of whether a dump is complete never counts `dlc_emu.ini` or the `addcont0/` to `addcont99/`
  folders at the root as files of more, against either list: what `pack --dlc` adds, or a user adds by
  hand for dlc_emu. So a dump that carries its own `dlc_emu.ini` no longer counts it as one.
- The ampr-emu-ng that comes with MaxPack is now
  [v0.5.1-maxpack.2](https://github.com/DeLFuS77/ampr-emu-ng/releases/tag/v0.5.1-maxpack.2), the release
  that also plays a `.p5z` that grew. Settings says "Built in: ampr-emu-ng v0.5.1-maxpack.2".

## [1.0.6] - 2026-11-25

### Added

- **PS5 debug packages (FPKG, `.pkg`) as the source** (engine: `pack`, `analyze` and `--levels`,
  `info`, `icon`, `verify --against`): MaxPack reads the debug packages ("fake PKGs") that
  ProsperoPkgTool and the tools that port it make of a dump, itself and read-only. It decrypts
  (AES-128-XTS; AES-128-CBC for the `sce_sys` files the package keeps outside its PFS) and decodes
  (Kraken) each block as it reads it, with nothing installed, mounted or written and no other tool.
  The keys come from the package's content ID and its passcode: the default of 32 zeros, or the one
  given with `--passcode <32 characters>`; MaxPack carries no keys. A package made with another
  passcode says so (`this package was made with another passcode; give it with --passcode`, and the
  error code `passcode` with `--json`). Retail packages (`retail packages need keys this tool does not
  have`), PS4 packages, patches and additional content are refused with the reason: only a full PS5
  game is packed. What comes out is the package's files: its PFS's `uroot`, with the `sce_sys` files
  of its CNT put back where a dump has them. So the `.p5z` is that of the folder the package was made
  from, less what its builder changed: ProsperoPkgTool fake-signs the executables, adds
  `pfs-version.dat`, `keystone` and `right.sprx` when they are missing, makes its own PlayGo files and
  `.dds` pictures, and dates every file when it built the package. A damaged or hostile package stops
  with the reason. Formats and checks: [docs/source-images.md](docs/source-images.md#ps5-packages-fpkg-pkg).
- `info --json` says `kind` `fpkg` for a package, `compressed` when its blocks are Kraken-compressed,
  and `content_id` from its `param.json` (or the package's own); `analyze --json` says it in
  `source.kind`; `--capabilities` has `fpkg` and `passcode`.
- Speed, on a 32-thread PC, for a generated 3.00 GB game (6,584 files) as a Kraken `.pkg` (2.25 GB),
  a stored `.pkg` (3.11 GB) and an `.ffpkg` (3.96 GB): reading it with every file's SHA-256, from the
  cache, 5401 MB/s from the Kraken package, 7348 from the stored one and 4786 from the `.ffpkg`. The
  blocks are decrypted and decoded by the reading threads, 16 for a package (Kraken decodes about
  600 MB/s per thread), with the CPU's AES instructions on 64-bit x86 PCs that have them (a portable
  AES elsewhere). Packing to a `.p5z` with all 32 threads: 8.4 s at level 3 from either package and
  8.2 s from the `.ffpkg`; 18.8 to 18.9 s at level 19 from all three. Peak memory 552 MiB, against
  504 MiB from the `.ffpkg`. The three `.p5z` are identical.
- **The PC window takes them too**, everywhere it takes an image: dropping them, **Add files** (the
  dialogs show `*.pkg`), **Add folder**, the command line, Send to, Compress, **Compare levels**, Details
  and Rename; and **Compress with MaxPack** on `.pkg` files in the right-click menu (Windows, for you
  only; only that entry: the program that opens them and their icon stay as they were; a menu of 1.0.5
  gets it the first time the window opens). Details says "PS5 package (FPKG)" and, under **Package
  file**, what it takes ("Kraken compression"); the room is the game's and the saving is against the
  package's file, as for an image; **Copy report** says the kind, and whether a passcode was given,
  never which.
  - **Settings › FPKG passcode**: for packages made with a passcode other than the default. A package
    that needs one says so in its row, in the 11 languages, and is read again once it is given.
  - The window needs an engine that says `fpkg` and `passcode` in `--capabilities`.
- **Whether a dump is complete** (engine and window). A PS5 package lists the files of its image in
  `sce_sys/playgo-hash-table.dat` (one hash per path, no names), and a dump that still carries it is
  checked against it: how many files the original package has, how many the dump has, how many are
  missing, what the dump has that the package does not (OS junk and the package's own entries in
  `sce_sys/` aside) and, of that, what dump tools leave behind (a `decrypted/` folder at the root,
  `*.auth_info` files, `entitlements.txt` and `entitlement_key.dat`). `sce_sys/about/right.sprx` is
  not counted: package builders add their own. A dump without the table, or with one of another
  format, is not checked, and says why.
  - `analyze` (text and JSON), `info --json` and `verify` (text and its JSON result) gain
    `completeness`: `checkable`, `reason`, `listed`, `present`, `missing`, `extra_count`,
    `extra_bytes`, `leftover_count`, `leftover_bytes`, and the first extra paths (`extra_paths`, in
    `analyze --json` and `info --json`). A `.p5z` is checked against the table it carries, a compressed
    folder with the files in its packs, and a PS5 package (`.pkg`) as a dump, with its files (a builder
    that makes its own table, as ProsperoPkgTool does, lists what it put in the package). `pack` warns
    when files are missing and packs all the same; its JSON result has the counts too. No change to the
    `.p5z` format. `--capabilities` has `completeness`, which the window needs.
  - `pack --leave-out-leftovers` leaves out what dump tools leave behind, only when the table proves it
    is not the game's: without one, everything stays and `pack` says so. `verify --against` does not
    count what was left out as missing.
  - **The window**: a Compress row warns "3 files of the original game are missing" before anything is
    packed; Details (and the card of a `.p5z`) says whether the game is complete, what is not in the
    original package and what dump tools left, with its size; Verify says it under each `.p5z` and
    compressed folder it can check. Settings › While working has **Leave out what dump tools leave
    behind** (on): what Compress does with them when the table proves they are not the game's. **Copy
    report** has the counts, never a name or a path. In the 11 languages.
  - **Without that table, the dump tool's list.** Most dumps do not carry the table; most carry the
    list their dump tool wrote, `ampr_emu.index` (every file it wrote, with its size). It is checked
    instead, and said so (`source`: `playgo` or `dump_index`): it tells whether the copy has every
    file the dump tool wrote with the size it wrote (`missing`, and the new `size_mismatch`), which
    finds copies cut short or damaged; never that the dump is complete. What a fine dump differs from
    its list in is not counted: info and checksum files that are not the game's (`*.nfo`, `*.sfv`, `*.diz`), the emulators the user
    changes (`fakelib/`, `fakelib2/`, `dlc_emu.ini`), what the game writes while it runs (`Saved/`,
    `*.log`) and the runtime's own files; on 15 real dumps it raised no false alarm
    (12 checked, 3 without a list). A list that cannot be trusted is not used, and the reason says why
    (`dump_index_damaged`, `dump_index_mismatch` for another game or version, `dump_index_packed`).
    The table wins when there is one, and only the table proves leftovers are not the game's. A
    `.p5z` keeps the dump tool's list, and says the same as its dump; a compressed folder has
    MaxPack's own list, which is not used. The window says "All 95 files the dump tool wrote are
    here" or "Damaged copy: 2 files the dump tool wrote are missing", never "complete", in Compress,
    Details, Verify and Copy report.
  - The hash and the table's layout are adapted from
    [ProsperoPkgTool](https://github.com/pearlxcore/ProsperoPkgTool) by pearlxcore (MIT); its notice is
    in `src/core/mp_playgo.c` and in `THIRD_PARTY_NOTICES`.

## [1.0.5] - 2026-11-25

### Added

- **ShadowMountPlus images as the source** (engine: `pack`, `analyze` and `--levels`, `info`, `icon`):
  besides dump folders and `.exfat`, MaxPack now packs `.ffpkg` (UFS2), `.ffpfs` (PFS, also with
  MkPFS's per-file compression) and `.ffpfsc` (a PFS container, usually PFSC-compressed, with an
  exFAT, UFS2 or PFS image inside, up to three deep). It reads them itself, read-only: nothing to
  mount, no other tool and no temporary space. What a file is comes from its contents, so a renamed
  image opens; the extension only words the message when it is none of them. The `.p5z` (or the
  folder for the console) is byte for byte that of the same game packed from its folder; the only
  thing that can differ is the files' dates, which are the ones the image gives (MkPFS writes the time
  it built the image, and 2024-01-01 in its exFAT images). A damaged or hostile image stops with the
  reason (truncated, loops, blocks out of range or used twice, sizes that overflow, PFSC blocks that
  do not inflate, odd names, links, devices, signed or encrypted PFS...). PKGs are still refused.
  Formats and checks: [docs/source-images.md](docs/source-images.md).
- **The PC window takes them too**, everywhere it took an `.exfat`: dropping them, **Add files** (the
  dialogs of Windows, macOS and Linux show `*.exfat;*.ffpkg;*.ffpfs;*.ffpfsc`), **Add folder** and the
  folders it looks into, the command line, Send to and the right-click menu (they go to Compress, or to
  Details), Compress, **Compare levels**, Details and Rename. A game moves from its image to a `.p5z` (or
  a folder for the console) in one step, and with **Delete the originals once checked** the image is the
  original that goes. The extension only puts a file in a list: what it is comes from the engine.
  - **Details** says the kind in words in the 11 languages (exFAT, UFS2 or PFS image, or PFS container
    and the image inside it) and what the image file takes, with "PFSC compression" when it is
    compressed. **Copy report** says the kind ("PFS container (.ffpfsc) with an exFAT image inside,
    compressed"), never "dump folder", and no names or paths.
  - **The room is the game's; the saving is against the image's file.** The list and the space of the
    queue count the size of the game as the engine reads it (an `.ffpfsc` is usually smaller than the
    game in it, and may be smaller than what is made of it). What a game saved (under it, the card at
    the end, the notice, **Copy report** and its row for the compatibility list) is against the image's
    file on disk, what the disk gets back, never against the game; a dump folder is against the game.
    **Compare levels** also says, for a compressed image, what each level gives against its file ("vs
    your .ffpfsc: −8 %"), and says the savings are against the game in it. `analyze` and `analyze
    --levels` say the same in their text for a compressed image.
  - **Rename** keeps an image's extension, or gives a renamed one the extension of what it is, so its
    name says it (MaxPack for the console finds images by their extension). In **Verify**, anything that
    is not compressed (an image named as a `.p5z` too) says there is nothing to verify, as a dump folder
    does; Verify does not take images, as it never took an `.exfat`.
  - **Windows Explorer:** **Compress with MaxPack** on `.ffpkg`, `.ffpfs` and `.ffpfsc` too, for you
    only, off until you turn it on, and removed with it and on uninstall; it is only that entry, the
    program that opens them and their icon stay. A menu that MaxPack 1.0.4 or before wrote gets the new
    entries the first time the window opens. On macOS the app lists the three extensions among what it
    can open (as an alternate, never the default).
  - The window needs an engine that says `images` in `--capabilities`.
- `info --json` adds `inner` (for a container, the image inside: `exfat`, `ufs2` or `pfs`) and
  `compressed`, and `kind` can be `ufs2`, `pfs` or `pfsc`; `analyze --json` says the same in
  `source.kind` and `source.inner`; `--capabilities` has `images`.
- Speed, on a 32-thread PC with an NVMe, for a generated 6 GB game (5,305 files) as an `.exfat` and a
  `.ffpfsc` made from it by MkPFS 1.1.0 (4.3 GB) and as an `.ffpkg`: reading it with every file's
  SHA-256, from the cache, 3192 MB/s from the `.exfat`, 3278 from the `.ffpkg` and 3058 from the
  `.ffpfsc`; from the disk (the cache emptied first), 2984, 2835 and 3033 MB/s. PFSC is inflated by
  the reading threads: an image that needs it is read by 16 instead of 4 (zlib inflates about
  510 MB/s per thread; with 4 the `.ffpfsc` read at 1972 MB/s). Packing to a `.p5z` with all
  32 threads takes the same from the three: 8.6 s at level 3 (median of three) and 28 to 30.5 s at
  level 19, where the compression is the limit; peak memory 1.03 GB (private), as from the `.exfat`.

## [1.0.4] - 2026-11-25

### Added

- **Repair data for a `.p5z`** (PC window): a standard PAR2 set next to the `.p5z`
  (`<name>.p5z.par2`, a small index, and one recovery file `<name>.p5z.volA+B.par2`), and MaxPack
  repairs a damaged `.p5z` with it back to the exact bytes it was made with. Any PAR2 tool can read
  and use the set too.
  - **Compress** has **Add repair data** with **1, 5 or 10 %**, off until you tick it (5 % the first
    time) and remembered in Settings, which has it too. Only for a `.p5z`: it is disabled, with the
    reason, for a folder to play from the USB and in Decompress. Once the `.p5z` is made, verified by
    the engine and in its place, the game gets a step of its own that makes the set, with its
    progress and Cancel. If making it fails or is cancelled the game is still done (its `.p5z` is
    good), its row says why, and nothing of the set is left: par2 works in
    `<name>.p5z.maxpack-par2` and its files take their names next to the `.p5z` only once all are
    made. The space of the queue counts the set, the card at the end counts the repair data made, and
    **Copy report** says the setting.
  - **Verify** says under each `.p5z` what its repair data can repair ("Repair data: 5 % — can repair
    up to 200 blocks of 1.3 MB, 268.8 MB in all"). A set is the `.p5z`'s own only if it protects one
    file of its size and of the MD5 of its first 16 KiB (or, when those 16 KiB are damaged, of the MD5
    of some of its other blocks); any other is "repair data of another file" and is never used, nor
    replaced.
  - **Repair** (on a `.p5z` the engine found damaged, or **Repair the damaged ones** for the list)
    checks first that its drive has room for a whole copy, and says it with the numbers. The `.p5z` is
    moved, on its own drive, into `<name>.p5z.maxpack-repair`, where par2 repairs it (the damaged one
    is kept there as `<name>.1`, never purged); the engine verifies the repaired one before it takes
    the `.p5z`'s place, and only then does the damaged one go. If par2 cannot repair it (too much
    damage: it says how many more blocks were needed), what it repaired does not verify, or it is
    cancelled, the `.p5z` goes back exactly as it was. A crash or a kill in the middle leaves the
    folder with a file that says how far the repair went: the leftovers offered at the next start put
    back the one that verified, else the damaged one as it was, and keep a folder that may hold a copy
    of a `.p5z` that is in its place; nothing is deleted unasked.
  - **Add repair data** (Verify) gives a set to `.p5z` files that are there, several at once: each is
    verified by the engine first, and only a good one gets a set; one that has its own of the same
    share keeps it, one of another share is replaced.
  - **Details** (and the card of a double click on a `.p5z`) says whether it has repair data, and how
    much.
  - **Rename** renames the set with its `.p5z` (index and recovery file), all or nothing. The set keeps
    the name the `.p5z` had inside; MaxPack gives par2 the `.p5z` itself, so a renamed pair still
    verifies and repairs.
  - A new `.p5z` written over an old one of the same name takes the old one's set away with it.
  - **maxpack-par2** is par2cmdline-turbo 1.5.0, built from its source (the submodule
    `third_party/par2cmdline-turbo`, GPL-2.0-or-later) in the CI of every system and shipped next to
    `maxpack-core` in the installer, the portable zip, `MaxPack.app` and the Linux package. A build of
    the window without it offers no repair data and says why. The `maxpack` command line does not
    change: the guide gives the `par2` commands. MaxPack for the console ignores the `.par2` files.
- How a set is made, measured on a Ryzen 9 7950X3D (32 threads) with a Samsung 990 PRO and a
  generated `.p5z` of 5.63 GB that the cache did not hold: about 4000 blocks, each a whole number of
  4 KiB (a bad sector is in one block only) and 32 MiB at most (a bad byte of a 100 GB game costs one
  block of about 25 MB; past 128 GB the blocks stay at 32 MiB and there are more of them), and par2
  limited to 960 MiB of memory.

  | Share | Set | Time | Speed | CPU (of 32 threads) | Peak memory |
  |---|---|---|---|---|---|
  | 1 % | 54.3 MiB (40 blocks of 1.34 MiB) | 7.6 s | 738 MB/s | 8 % | 94 MiB |
  | 5 % | 269.5 MiB (200 blocks) | 9.1 s | 618 MB/s | 22 % | 309 MiB |
  | 10 % | 538.3 MiB (400 blocks) | 11.9 s | 473 MB/s | 36 % | 578 MiB |

  With 8 threads the times are the same (7.4, 9.2 and 11.2 s). Making the set does not get down to
  "one more read" of the `.p5z` on this NVMe: the drive reads it in 0.9 s (6.2 GB/s) and the engine
  verifies it in 3.3 s, but par2 must hash the whole file with MD5, one stream, and goes at that
  speed whatever its blocks (2000, 4000 or 8000 blocks took 9.4, 10.3 and 11.9 s at 5 % before the
  blocks were aligned to 4 KiB). The set of a 100 GB game at 5 % needs more than 960 MiB: par2 then
  hashes in a pass of its own and computes in several, which on this file, given as little memory for
  its size, took 10.4 s instead of 9.3 and 60 MiB. Repairing 3 damaged spots with the 5 % set took
  22.8 s (par2 reads the file, writes it again and reads what it wrote), 45 MiB, and the engine's
  verification of the result 3.0 s. These numbers come from an MSVC build of par2cmdline-turbo; the
  Windows packages are built with clang-cl, as par2cmdline-turbo's own releases, which also has its
  assembly MD5 and should be as fast or faster.

## [1.0.3] - 2026-11-25

### Added

- **MaxPack in the Windows Explorer** (PC window, Settings › Windows Explorer, and the installer; each
  off until you turn it on, for this user only, no administrator): a right-click menu with **Compress
  with MaxPack** on folders and `.exfat` images and **Verify with MaxPack** and **Details** on `.p5z`
  files (on Windows 11, under Show more options); **Send to › MaxPack**; and **Open .p5z files with
  MaxPack**, a double click that shows the game's card in Details, with MaxPack's icon, in Open with and
  in Default apps, never taking `.p5z` from a program the user chose. The menu speaks the language of
  the window. The uninstaller takes all of it away; the portable version writes nothing in Windows and
  says so in Settings.
- **Files from the Explorer go to their place** (PC window): a second MaxPack started from the menu,
  Send to or a double click hands its files to the window open, which comes to the front; folders and
  images go to Compress, a `.p5z` to Details, or to the section the menu asked for. With no window open,
  it opens with them. The command line works as before.
- **The card of a `.p5z` in Details** (PC window): what it saved against the original, its volumes, and
  **Verify** and **Decompress**, which take it to those sections.

### Changed

- **Reading the game is about four times faster**, above all from an `.exfat` image or from a disk
  whose data is not already in the system's cache. 1.0.2 read every 256 KiB block with a request of
  its own on one thread, and computed its SHA-256 before asking for the next one (for a folder it
  also opened and closed the file for every block), so the disk waited for the hash and the hash for
  the disk, and the disk only ever had one small request to work on. Now a read-ahead of up to 4
  threads reads 4 MiB at a time (a whole run of an image's clusters in one request), keeps up to
  256 MiB read ahead of the compression, and computes each file's SHA-256 on the way, several files
  at once. On a 32-thread PC with an NVMe, reading a generated 8 GB `.exfat` image (contiguous and
  fragmented files, thousands of small ones) that the cache did not hold went from 768 to 2820 MB/s,
  and a 3 GB folder from 737 to 3526 MB/s; from the cache, from 1784 to 3237 and from 1520 to
  4338 MB/s (SHA-256s included; median of three runs).
- What that gives when packing, on the same PC with all 32 threads: at level 3 the 8 GB image packs
  to a `.p5z` in 9.2 s instead of 15.4 (the packs alone at 1766 MB/s instead of 735) and the 3 GB
  folder in 5.8 s instead of 8.2 (1751 MB/s instead of 710), both read from the disk; to a folder,
  with the game in the cache, in 3.4 s instead of 5.2 and 1.2 s instead of 2.4. At level 19 an NVMe
  was already fast enough: the compression is what holds it back, and the times stay the same (34
  s, 15 s) with the CPU 96-97 % busy. The gain at level 19 is on slower disks, where 1.0.2's
  compression threads waited for one 256 KiB request at a time: a hard disk now gets several requests
  of 4 MiB at once.
- `analyze --levels` reads its sample through the same read-ahead, so its times follow the new
  reading.
- **The output is the same, byte for byte.** Same chunks in the same order, volumes, index and
  SHA-256s as 1.0.2: the identity tests (hashes recorded with 1.0.1) still pass at 1, 2 and all the
  CPU's threads, and both engines wrote identical bytes from the same input in every benchmark run
  (levels 3 and 19, `.p5z` and folder, image and folder, 8 and 32 threads). New tests compare the
  read-ahead with plain reading (bytes, order and SHA-256s, at 1 to 16 threads, several piece sizes
  and memory limits down to a single piece) and check that a file that vanishes, a truncated image
  and a cancel stop it with the same message as before. The exFAT reader itself did not change.
- Memory: up to 256 MiB more while the packs are written (what is read ahead), and less at the start
  of the packs of a `.p5z`: the frames of its loose files are finished and their compression
  contexts freed before the packs begin, not when the first block of the packs is written, so the two
  are no longer in memory together. Measured at 32 threads: a `.p5z` peaks at 1022 MiB instead of
  1126-1260, a folder at 371-506 MiB instead of 112-247.
- `tools/bench_pack.py` also generates an `.exfat` image (`gen-exfat`), takes an image as input, and
  can drop the input from the system's cache before every run (`--cold`, `evict`); `mp_readbench`
  (built with the tests) measures the reading alone, the 1.0.2 way or through the read-ahead.


## [1.0.2] - 2026-11-24

### Added

- **Delete the originals once checked** (PC window, off by default): in Settings, and as a box next to
  Compress for each run. Each original goes to the recycle bin (Windows, macOS and Linux), or for good
  with **Delete them for good, not to the recycle bin**, only once its new `.p5z` or folder is made,
  verified and in its place; never when decompressing or verifying, nor when anything failed. Before
  the queue starts, the originals that go are listed with their size when one is a folder or cannot go
  to the recycle bin (a network or USB drive, a game bigger than the bin holds), which are kept unless
  you say to delete those for good. Each game, the card at the end and `maxpack.log` say what was
  removed.
- **Low priority** (PC window, Settings, off by default): `maxpack-core` runs below normal priority on
  Windows and through `nice` on macOS and Linux, so the PC stays usable while it works.
- **The space of the whole queue** (PC window) is checked before anything starts, drive by drive, and
  told with the numbers when it may not fit.
- **The card at the end** (PC window) shows the time the queue took, the games done and the average
  speed next to the space saved and what saved the most, and what became of the originals.
- **Copy report** (PC window: Details, the card at the end, Settings > About): a plain text for a GitHub
  issue with MaxPack's and the engine's versions, the system, CPU threads, memory, the settings that
  matter and, for the games it is about, their kind, sizes, volumes and result, with the row for the
  compatibility list; never a game's name, title ID or path. **Report a bug** and **Report a game** open
  the forms of maxpack-ps5.
- **What goes on the internet** (README): the window makes no connection of its own and the command
  line never goes online; Settings > Internet says so. There is no switch, as there is nothing to turn
  off.
- **File names by a template** (PC window, Settings > File names): `{title}`, `{id}`, `{version}` and
  `{region}` (from the content ID: USA, EUR, JPN, ASIA, KOR), a bracket left empty dropped, three
  ready-made templates and one of your own, with a live preview. The default, `{title} [{id}]`, gives the
  names of 1.0.1; a folder for the console keeps its `TITLE_ID`.
- **Rename** (PC window, in Check): names `.p5z` files, dump folders and `.exfat` images by what each
  holds, with the template of Settings, showing the new names before anything changes. A name taken, a
  file in use or a game that cannot be read is skipped and said; nothing is replaced.
- **Add folder takes several folders at once** (PC window): the folder dialog of Windows and of macOS
  takes several, and so does Linux's with `zenity` (one at a time without it). Several folders dropped
  at once were already taken; each keeps the rule of one folder.
- **Games added while a queue runs join it** (PC window): in the same section they show as queued, are
  done with the same options and count in the progress, the time left, the space check and the card at
  the end; one taken out before its turn leaves the queue.
- **Compare the levels on this PC** (PC window, under the level and under each game in Compress;
  `maxpack analyze <dump> --levels [L,L,...]`): a sample of the game (the one of `analyze`, 2 % of what
  is packed and at least 1 GiB) is packed at levels 3, 9, 15 and 19 with the same code and threads as
  `pack`, and the loose files are compressed as a `.p5z` compresses them, to tell for each level the
  size of the `.p5z` and of the folder, what it saves, and the time to pack the whole game on this PC.
  A card fills its table as each level is measured, and a level is chosen from it. Nothing is
  written; it can be cancelled. Text, `--json FILE`, and `level` lines with `--progress json`.
- **Measure this PC** (PC window, Settings > While working; `maxpack measure [<folder>]`): with no
  game, generated data is packed with the code of `pack` at 25, 50, 75 and 100 % of the CPU's threads,
  and the fewest threads less than 5 % slower than the fastest are recommended; the disk of the
  destination is written and read with a temporary file that is deleted, also on a cancel. The window
  keeps those threads (**Threads to compress**) and gives them to the engine when compressing; **Use
  them all** goes back to the default. About half a minute.
- **The content ID in `info --json`** (`content_id`, from `param.json`) for folders, `.exfat` images
  and `.p5z` files, made before 1.0.2 too: the `{region}` of the names now works for every game.

### Changed

- **Packing is more than twice as fast.** The engine used to read a batch of blocks and compute
  their SHA-256 on one thread, then start threads to compress the batch and wait for the slowest
  one, and then write it on one thread, so most cores sat idle most of the time. Now the three
  overlap: one thread reads ahead and hashes, a pool of threads that lives for the whole pack
  compresses, and the blocks are written in order as they are ready. The loose files of a `.p5z`
  (zstd frames of up to 32 MiB) go the same way, and one file's frames no longer wait for the
  previous file's.
- **SHA-256 uses the CPU's SHA instructions** where there are any (64-bit x86 PCs: AMD since Zen,
  Intel since Ice Lake and the Atom cores since Goldmont), about five times faster than before; the
  other CPUs, and the console, keep the portable code. With the pipeline the hashing had become what
  held the packing back. It also speeds up `verify`, `unpack` and every other check.
- Together, on a 32-thread PC, a generated 3 GB game packs to a `.p5z` in 15.9 s instead of 35.5 s
  at level 19 (the packs alone at 258 MB/s instead of 106, with the CPU 90 % busy instead of 39 %)
  and in 7.4 s instead of 25.7 s at level 3. The loose files of a `.p5z` are always compressed at
  level 19 in frames of up to 32 MiB, and no frame can be cut into parts without changing the
  bytes, so a game with large loose files gains less.
- **The output is the same, byte for byte.** Same chunks in the same order, same volumes, same
  index and same SHA-256s as 1.0.1, with any number of threads: new tests pack the test images and a
  synthetic game (many small files, a few large ones, frames of exactly 32 MiB and several volumes)
  at 1, 2 and all the CPU's threads and compare them with hashes recorded with 1.0.1. Cancelling,
  progress (the same events, always increasing) and errors behave as before.
- Memory: while the packs are written the engine now holds less (a ring of 4 blocks per thread
  instead of batches of 8, and the `.p5z` frames' compression contexts are freed before the packs
  start). While the loose files of a `.p5z` are compressed it can hold more at once than before,
  because frames of several files are compressed together, up to the same limit as 1.0.1 (8 frames).
- `tools/bench_pack.py` generates a synthetic game and compares two builds of the engine: time,
  MB/s, CPU, memory and identical output.


- **Every output of the PC window is written apart**, not only one that replaces another: the new
  `.p5z` or folder is written as `<name>.maxpack-tmp` (hidden on Windows), verified there by the engine,
  and only then renamed to its name, never over something that came there meanwhile. A cancel, an error
  or a kill takes away only what was written apart. What a crash or a power cut leaves is offered for
  deletion the next time MaxPack opens. A folder for the console is now verified every time, not only
  when it replaces another.


## [1.0.1] - 2026-11-24

MaxPack for the PC now brings its own ampr-emu-ng, and stops asking for it where it is not needed.

### Fixed

- A game made for the **MaxPack installer** (`.p5z`) no longer shows "carries no ampr-emu-ng that reads
  zstd: it will not start until given one", and **Compress** no longer opens the "ampr-emu-ng is
  missing" dialog for it. Neither was true: MaxPack for the console puts its own ampr-emu-ng in when it
  plays a `.p5z`. The warning, the dialog and the note when it ends ("done, but its libSceAmpr.sprx does
  not read zstd") are now only for folders made to **Play from the USB**.
- The hint of **MaxPack installer** says what is true now, in the eleven languages: the `.p5z` plays as
  it is on the PS5 with MaxPack for the console, or installs with its installer.

### Changed

- **ampr-emu-ng comes with the PC window.** The `libSceAmpr.sprx` of the release
  [`v0.5.1-maxpack.1`](https://github.com/DeLFuS77/ampr-emu-ng/releases/tag/v0.5.1-maxpack.1) is inside
  MaxPack (`gui/bundled/ampr-emu-ng`, checked against the release's SHA-256 by the tests). The window
  writes it to its settings folder and puts it in the `fakelib/` of every game that does not carry one
  that reads zstd, in both modes: there is nothing to download. Settings shows "Built in: ampr-emu-ng
  v0.5.1-maxpack.1"; **Choose another…** takes a `libSceAmpr.sprx` of your own, which still wins, and
  **Use the built-in one** goes back to it. The `maxpack` command line is unchanged: it takes
  `--runtime` as before.
- `THIRD_PARTY_NOTICES` names the bundled ampr-emu-ng, its licence (GPL-3.0-or-later) and its
  Corresponding Source. The [guide](docs/guide.md), the [PC window](docs/pc-window.md) and the README
  no longer tell you to download `libSceAmpr.sprx` for the window.

## [1.0.0] - 2026-11-24

First public release of MaxPack for the PC.

MaxPack lets you play compressed PS5 game dumps. It packs a game you own into zstd packs that the
console reads while you play, so the game is never decompressed on the PS5. You keep one `.p5z` file
per game and can play it directly on the console with MaxPack for the console.

### Compression results

Measured on the PC at the default level (zstd 19):

| Game | Original | Packed |
|---|---|---|
| Starfall Odyssey | 8.39 GB | 2.33 GB as a `.p5z` (2.25 GB as a folder, -72.4 %) |
| Iron Harbor | 133.59 GB | 79.32 GB as a `.p5z` (-40.6 % in the packs) |

Both were packed, verified and (Starfall Odyssey) rebuilt bit for bit with zero failures. Starfall Odyssey also started,
saved and loaded a save game on a real PS5 (firmware 13.60, ShadowMountPlus 1.7beta12). See
[docs/reports/phase1.md](docs/reports/phase1.md).

### What is included

- **PC app** for Windows, macOS (Apple silicon and Intel) and Linux. Drop your games, choose what they
  are for and press **Compress**:
  - **Compress**, **Decompress**, **Verify** and **Details** sections;
  - made for the **MaxPack installer** (one `.p5z` per game) or to **Play from the USB** (a folder in
    `homebrew/<TITLE_ID>`);
  - compression levels 1 to 22 (19 by default) with the shortcuts Light, Medium and Maximum;
  - every game is verified when it finishes; **Cancel** leaves nothing half made;
  - warnings for FAT32 (4 GiB limit), lack of space, games that are already at the destination
    (**Replace** writes the new copy apart and deletes the old one only after verifying) and runtimes
    that do not read zstd;
  - eleven languages (English, Russian, Chinese, German, Spanish, French, Japanese, Portuguese, Italian,
    Korean and Arabic), starting in the language of the system, light and dark themes, progress on the taskbar or Dock, system notification
    when finished, and a single window.
- **`maxpack` command line**: `analyze`, `pack`, `unpack`, `verify`, `info`, `icon`, `--version` and
  `--capabilities`, with `--progress json` and `--control stdin` for other programs. The same input and
  options give the same bytes with any number of threads.
- **The `.p5z` format**: one file with the zstd packs as they are, the loose files and indexes
  compressed, and a SHA-256 for every file of the original dump. `unpack --original` gives back the
  original dump bit for bit; a truncated or damaged `.p5z` is detected when opened. Documented in
  [docs/p5z-format.md](docs/p5z-format.md).
- **Packs compatible with ampr-emu-ng** (`AMPRZPK1`, 256 KiB blocks) and a generated `ampr_emu.index`,
  so the games work with ShadowMountPlus and Kraken Mount, and with MaxPack for the console.
- **Packages**: Windows installer and portable zip, macOS `.dmg` for Apple silicon and for Intel, and a
  Linux `.tar.gz` with an `install.sh`, with a `SHA256SUMS` file. They are not signed.
- **Documentation**: a step-by-step [guide](docs/guide.md) (download, PC window, command line, the
  console, ShadowMountPlus and Kraken Mount, troubleshooting), the [PC window](docs/pc-window.md) with
  screenshots, and the design documents.

### Safe by design

- MaxPack never writes to the source game, and does not touch keys, encryption or DRM.
- It refuses an output that is not empty, games that are already packed and outputs inside the source.

### Known limits

- PKG, `.ffpkg`, `.ffpfs` and `.ffpfsc` cannot be compressed yet.
- Playing a `.p5z` as it is and the library have been tested on one PS5 (firmware 13.60) with three games
  of 1, 9 and 19 volumes; the installer has not been tested on a real PS5 yet. See the section "What is tested and what is missing" of the
  [guide](docs/guide.md#8-what-is-tested-and-what-is-missing).
- The Windows installer has been tested automatically but not by hand with a double click and the
  wizard; if it does not work, use the portable zip.

### Related repositories

- [maxpack-ps5](https://github.com/DeLFuS77/maxpack-ps5): MaxPack for the console (`maxpack.elf`).
- [ampr-emu-ng](https://github.com/DeLFuS77/ampr-emu-ng): the runtime (`libSceAmpr.sprx`).

### Legal

MaxPack is for backups of games you own. It includes no games, firmware, keys or other copyrighted
content, does not help to obtain them and does not bypass encryption, keys or DRM; piracy is not
supported. It is provided "as is", without warranty, under the GPL-3.0-or-later: use it at your own
risk. The authors are not responsible for data loss, lost saves, damage to the console or storage,
bans or any other problem. MaxPack is not affiliated with or endorsed by Sony Interactive
Entertainment. Full text: [Legal and disclaimer](README.md#legal-and-disclaimer).

[Unreleased]: https://github.com/DeLFuS77/maxpack/compare/v1.7.0-beta.2...HEAD
[1.7.0-beta.2]: https://github.com/DeLFuS77/maxpack/releases/tag/v1.7.0-beta.2
[1.6.0]: https://github.com/DeLFuS77/maxpack/releases/tag/v1.6.0
[1.5.0]: https://github.com/DeLFuS77/maxpack/releases/tag/v1.5.0
[1.5.0-beta.2]: https://github.com/DeLFuS77/maxpack/releases/tag/v1.5.0-beta.2
[1.5.0-beta.1]: https://github.com/DeLFuS77/maxpack/releases/tag/v1.5.0-beta.1
[1.4.0-beta.2]: https://github.com/DeLFuS77/maxpack/releases/tag/v1.4.0-beta.2
[1.3.0-beta.3]: https://github.com/DeLFuS77/maxpack/releases/tag/v1.3.0-beta.3
[1.3.0-beta.2]: https://github.com/DeLFuS77/maxpack/releases/tag/v1.3.0-beta.2
[1.3.0-beta.1]: https://github.com/DeLFuS77/maxpack/releases/tag/v1.3.0-beta.1
[1.2.0]: https://github.com/DeLFuS77/maxpack/releases/tag/v1.2.0
[1.1.0]: https://github.com/DeLFuS77/maxpack/releases/tag/v1.1.0
[1.0.7]: https://github.com/DeLFuS77/maxpack/releases/tag/v1.0.7
[1.0.6]: https://github.com/DeLFuS77/maxpack/releases/tag/v1.0.6
[1.0.5]: https://github.com/DeLFuS77/maxpack/releases/tag/v1.0.5
[1.0.4]: https://github.com/DeLFuS77/maxpack/releases/tag/v1.0.4
[1.0.3]: https://github.com/DeLFuS77/maxpack/releases/tag/v1.0.3
[1.0.2]: https://github.com/DeLFuS77/maxpack/releases/tag/v1.0.2
[1.0.1]: https://github.com/DeLFuS77/maxpack/releases/tag/v1.0.1
[1.0.0]: https://github.com/DeLFuS77/maxpack/releases/tag/v1.0.0
