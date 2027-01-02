<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
# MaxPack guide

MaxPack compresses PS5 games (your own dump, as a folder, as an image (`.exfat`, `.ffpkg`, `.ffpfs`
or `.ffpfsc`) or as a PS5 debug package, `.pkg`) so they take less space and can be played without being decompressed. This guide goes from start to finish: download,
compress on the PC, take the game to the PS5 and play it. Every step is a single action.

> **Before you start:** playing a `.p5z` and the library have been tested on one PS5 (firmware 13.60) with
> three games, but the console installer has not been tested on a real PS5 yet. What is tested and what is
> missing is in [section 8](#8-what-is-tested-and-what-is-missing). Always keep your original dump. MaxPack is for
> backups of games you own, and you use it at your own risk: see [section 10](#10-legal-and-disclaimer).

![The MaxPack window](img/window-light.jpg)

## Contents

1. [What MaxPack is and what you need](#1-what-maxpack-is-and-what-you-need)
2. [The quick way](#2-the-quick-way)
3. [Download and install](#3-download-and-install)
4. [The PC window](#4-the-pc-window), with [Saves](#saves-beta-details)
5. [MaxPack on the console](#5-maxpack-on-the-console)
6. [The command line](#6-the-command-line)
7. [Common problems](#7-common-problems)
8. [What is tested and what is missing](#8-what-is-tested-and-what-is-missing)
9. [Licences and credits](#9-licences-and-credits)
10. [Legal and disclaimer](#10-legal-and-disclaimer)

## 1. What MaxPack is and what you need

MaxPack stores the game in zstd packs (format `AMPRZPK1`). On the console, **ampr-emu-ng** reads them
while you play, so the game is never fully decompressed. Only the files the system needs as plain
files stay loose: executables and modules, `sce_sys/`, `fakelib/` and little else.

For reference, on the PC Starfall Odyssey went from 8.39 GB to a 2.33 GB `.p5z`, and
Iron Harbor from 133.59 GB to 79.32 GB ([report](reports/phase1.md)).

### The three pieces

MaxPack is three programs, each in its own repository (all GPL-3.0). You download each one from its
**Releases**.

| Piece | Where it runs | Repository | What it is for |
|---|---|---|---|
| **MaxPack for the PC** (the window and the `maxpack` command line) | PC | [DeLFuS77/maxpack](https://github.com/DeLFuS77/maxpack) | Convert (compress and decompress), verify and inspect a game. |
| **MaxPack for the console** (`maxpack.elf`) | PS5 | [DeLFuS77/maxpack-ps5](https://github.com/DeLFuS77/maxpack-ps5) | Mounts games like Kraken Mount, plays a `.p5z` as it is and has an installer. |
| **ampr-emu-ng** (`libSceAmpr.sprx`) | PS5 | [DeLFuS77/ampr-emu-ng](https://github.com/DeLFuS77/ampr-emu-ng) | The runtime that reads the packs while you play. MaxPack for the console and the PC window already carry it inside: you only download it for the `maxpack` command line. |

MaxPack for the PC 1.2.0 and MaxPack for the console 1.1.0 both carry ampr-emu-ng
v0.5.1-maxpack.2 inside.

### Four ways to take a game to the PS5

In the window, each game of **Convert** says what it becomes in its **To**, and **Convert all to** sets
them all at once:
- **.exfat**: one `.exfat` file per game, the default. It holds the folder for the
  console inside an exFAT volume, with the SHA-256 of every file, so MaxPack can verify, repair and
  unpack it. It is made to be mounted like any `.exfat` image by MaxPack for the console,
  ShadowMountPlus or Kraken Mount. It has been tried on a console with MaxPack for the console, not yet
  with the other two (see [section 8](#8-what-is-tested-and-what-is-missing)).
- **.p5z**: one `.p5z` file per game. It is the smallest, takes DLC and updates later, and
  keeps well on the PC or on a USB drive. A `.p5z` can become an image afterwards: drop
  it on **Convert**, or press **Convert** on its card in Details.
- **.ffpkg**, when the engine writes it: one `.ffpkg` file per game, an image in UFS2 (FreeBSD's file
  system) that holds the same folder and the same `maxpack.sums` as an `.exfat`, so it is verified,
  repaired and unpacked the same way. It is made to be mounted by MaxPack for the console or ShadowMountPlus; it has not been tried
  on a PS5 yet (see [section 8](#8-what-is-tested-and-what-is-missing) and
  [To: .ffpkg](pc-window.md#to-ffpkg)).
- **.ffpfs**, when the engine writes it: one `.ffpfs` file per game, a PFS image (the PlayStation File System)
  with the same folder and the same `maxpack.sums`, verified, repaired and unpacked the same way
  ([To: .ffpfs](pc-window.md#to-ffpfs)).
- **.ffpfsc**, when the engine writes it: one `.ffpfsc` file per game, the game's own files (no packs, no
  runtime) in an `.ffpfs` stored compressed with zlib inside a PFS container, with its `maxpack.sums`; only from a
  game whose original dump is whole, and without its DLC ([To: .ffpfsc](pc-window.md#to-ffpfsc)).

  Both are made to be mounted by MaxPack for the console or ShadowMountPlus; neither has been tried on a PS5 yet
  (see [section 8](#8-what-is-tested-and-what-is-missing)).
- **.pkg**, when the engine writes it: a PS5 package that the console installs (Debug Settings › Game › Package
  Installer) with a kstuff that supports packages: the game's own files, Kraken-compressed, with the game's own
  licence; from a game that gives every file of its dump a package carries, and without its DLC. It has been tried on
  a PS5 on firmware 13.60
  ([To: .pkg](pc-window.md#to-pkg), [the format](pkg-image.md)).
- **Folder for the PS5**: one folder per game, ready to mount with ShadowMountPlus or Kraken Mount.

From a `.p5z`, or an `.exfat`, `.ffpkg`, `.ffpfs` or `.ffpfsc` MaxPack made, **Convert** also gives back the
**Original dump**.

### What you need

**On the PC**
- 64-bit Windows, macOS 13 or later (Apple silicon or Intel) or 64-bit Linux with GTK 3 and
  WebKitGTK 4.1.
- Your game: a PS5 dump as a folder or as an image in one of the formats ShadowMountPlus mounts:
  `.exfat`, `.ffpkg` (UFS2), `.ffpfs` (PFS) or `.ffpfsc` (a PFS container, usually compressed, with one
  of the others inside). MaxPack reads them itself, with nothing to mount and no temporary space, and
  the result is the same as from the dump folder ([source-images.md](source-images.md)). Or a PS5
  debug package (FPKG, `.pkg`): MaxPack decrypts it with its passcode as it reads it (32 zeros unless
  whoever made it chose another; give it in Settings › **FPKG passcode**). Retail packages, PS4
  packages and patches cannot be compressed
  ([source-images.md](source-images.md#ps5-packages-fpkg-pkg)); a DLC goes inside its game
  ([DLC inside the `.p5z`](#dlc-inside-the-p5z)).
- Space at the destination. MaxPack warns you if there is less free space than the original game takes
  (the game, not its image: an `.ffpfsc` is compressed and usually takes less than the game in it, as
  a Kraken-compressed `.pkg` does).
- Nothing else for the runtime: the window comes with
  [MaxPack's copy of ampr-emu-ng](https://github.com/DeLFuS77/ampr-emu-ng) (`libSceAmpr.sprx`) and puts
  it in the `fakelib/` of the games that do not carry one that reads zstd.

**On the PS5**
- A jailbroken PS5 and an ELF loader on port 9021 (elfldr, etaHEN or Payload Manager). kstuff must be
  loaded.
- A **exFAT** USB drive if any `.p5z` or image is over 4 GiB: FAT32 does not take files that big.
  Formatting a USB drive erases what is on it.
- To open the MaxPack page: the PS5 browser, or a phone or a PC on your network.

> MaxPack never writes to the source game and carries no secret key: to write a package it uses only Sony's
> public RSA moduli. It decrypts nothing, makes no licence and breaks no protection (a package carries
> the game's own licence, and a game without one is refused); the only encryption it reads is that of a debug
> package (`.pkg`), with its passcode. On the console it never compresses anything: compressing is done on the PC.

## 2. The quick way

Pick one.

### A. Play an `.exfat` image (the default)

One file per game, which MaxPack for the console, ShadowMountPlus and Kraken Mount are made to mount as
it is, with nothing installed. It has been tried on a console with MaxPack for the console, from the
internal SSD; with ShadowMountPlus and Kraken Mount, and from a USB drive, take this as what the image
is made for, not as something tested yet.

1. Download MaxPack for your system ([section 3](#3-download-and-install)) and, for the console, the
   loader you will use: `maxpack.elf` for MaxPack for the console (1.2.0 or later), or ShadowMountPlus or
   Kraken Mount.
2. Open MaxPack on the PC and drop your games on **Convert**.
3. In **Convert all to**, leave **.exfat** (each row says it in its **To**).
4. Pick the **Destination**: the root of an exFAT USB drive, or a folder on the PC. A game whose image
   would pass 4 GiB cannot go to a FAT32 drive ([why](#fat32-and-the-4-gib-limit)).
5. If you want, press **Estimate**, beside **Start**: it says what each game would give, and warns of a
   file that is compressed already and would come out no smaller.
6. If you want the originals gone once their copy is checked, tick **Delete the originals once
   checked**. An original whose image lacks files of it (what MaxPack replaces with its own) stays.
7. Press **Convert**. The engine reads each image back, and MaxPack verifies it; it ends up as
   `<Title> [<TITLE_ID>].exfat`. A game with names an image cannot hold is not made, and the row lists
   them: choose `.p5z` for it.
8. Copy the `.exfat` files to `homebrew/` on the USB drive or on the PS5's internal storage, or send
   them with the **Console** section ([Console](#console-details)).
9. With MaxPack for the console: send `maxpack.elf` to the ELF loader (port 9021), open
   `http://<PS5 IP>:8095`, and press **Play** on the game. With ShadowMountPlus or Kraken Mount, mount
   it as you do any `.exfat` image; with ShadowMountPlus leave its fakelib mode on "Default (Full)" and
   its AMPR auto-update off ([why](#shadowmountplus-replaces-ampr-emu-ng-and-the-game-does-not-start)).

### B. Play a `.p5z` as it is, with MaxPack on the console

The `.p5z` stays on its USB drive or its disk. It is not installed.

1. Download MaxPack for your system and `maxpack.elf`
   ([section 3](#3-download-and-install)).
2. Open MaxPack on the PC and drop your games on **Convert**.
3. In **Convert all to**, choose **.p5z**.
4. Pick the **Destination**: the root of an exFAT USB drive, or a folder on the PC.
5. If you want the originals gone once their copy is checked, tick **Delete the originals once
   checked** (to the recycle bin; Settings can make it for good).
6. Press **Convert**. Each game is verified when it finishes and ends up as `<Title> [<TITLE_ID>].p5z`.
6. If you did not save them on the USB drive already, copy the `.p5z` files to it. Leave them in the
   root, or in `homebrew/`.
7. Plug the USB drive into the PS5.
8. Send `maxpack.elf` to the ELF loader (port 9021).
9. Open `http://<PS5 IP>:8095` in a browser.
10. Find the game in the library, open it and press **Play** (or open it from the PS5 home screen).

The first time, MaxPack prepares the game for a while. More in [section 5](#5-maxpack-on-the-console).

### C. Install the game on the console

To have the game as a folder on the PS5 SSD (for example, to unplug the USB drive).

1. Do steps 1 to 9 of way B, with a `.p5z`.
2. On the page, open the **Install** tab.
3. Pick the game and the drive to install it on.
4. Press **Install**.
5. When it finishes, the game shows in the library, ready to **Play**.

### D. A folder for ShadowMountPlus or Kraken Mount, without MaxPack on the console

1. Do steps 1 and 2 of way A.
2. In **Convert all to**, choose **Folder for the PS5**.
3. As the destination, pick the root of the USB drive (for example `E:\`). Each game goes to
   `E:\homebrew\<TITLE_ID>`.
4. There is no runtime to download: the window puts the ampr-emu-ng that comes with it
   (`libSceAmpr.sprx`) in the `fakelib/` of each game that does not carry one. Kraken Mount comes with
   its own ampr-emu-ng too.
5. Press **Convert** and plug the USB drive into the PS5.
6. With ShadowMountPlus: add or rescan the game and leave its fakelib mode on "Default (Full)". With
   Kraken Mount there is nothing more to do.
7. Leave ShadowMountPlus's AMPR auto-update off
   ([why](#shadowmountplus-replaces-ampr-emu-ng-and-the-game-does-not-start)).

## 3. Download and install

### The PC

1. Open the [MaxPack Releases](https://github.com/DeLFuS77/maxpack/releases).
2. Download the file for your system:

| System | File |
|---|---|
| Windows | `maxpack-windows-x64-setup.exe` (installer) or `maxpack-windows-x64-portable.zip` (portable) |
| macOS with Apple silicon | the Apple silicon `.dmg` |
| macOS with Intel | the Intel `.dmg` |
| Linux | `maxpack-linux-x64.tar.gz` |

Then, depending on your system:
- **Windows (installer).** Run it. It puts MaxPack in your user folder, without administrator
  rights, with a shortcut. If you want, tick its places in the Explorer: the right-click menu, Send to
  and opening `.p5z` files with a double click, which also shows each `.p5z` with its game's cover (all
  off unless you tick them; Settings changes them later). Uninstall it from "Installed apps"; that
  takes them away too.
- **Windows (portable).** Unzip it anywhere. `MaxPack.exe` and `maxpack-core.exe` must stay together.
  Settings are saved in its `settings` folder, which has a short `README.txt` saying what is kept there.
- **macOS.** Open the `.dmg` and drag `MaxPack.app` to Applications.
- **Linux.** Unpack the `.tar.gz` and run `sh install.sh`. It puts MaxPack in the applications menu
  and `maxpack` in `~/.local/bin`, and a freedesktop thumbnailer for the covers of `.p5z` files, which
  file managers that run thumbnailers outside a sandbox use, such as Thunar; others may. GNOME Files
  (its sandbox cannot see `~/.local`) and KDE Dolphin (it does not use `.thumbnailer` files) show no
  covers.
  `sh install.sh --uninstall` removes it all.

The first time, Windows and macOS warn you because the program is not signed:
- **Windows:** "Windows protected your PC" appears. Press **More info**, then **Run anyway**.
- **macOS:** right-click `MaxPack.app` and choose **Open**. On macOS 15 or later, if that does not
  work, try to open it once, then in System Settings, Privacy & Security, press **Open Anyway**.

There is only one window: opening MaxPack with games (dragging them to its icon, Send to, the
right-click menu or a double click on a `.p5z`, for example) adds them to the window that is already
open, which comes to the front. Folders, images, packages and `.p5z` files go to Convert; only a double
click on a `.p5z` opens Details. More details
for each system: [pc-window.md](pc-window.md#1-download-and-open).

### The console

1. Open the [MaxPack for the console Releases](https://github.com/DeLFuS77/maxpack-ps5/releases).
2. Download `maxpack.elf`.
3. You do not need to download ampr-emu-ng: `maxpack.elf` has its own copy inside.

The **Saves** section of the window is in MaxPack 1.7.0 for the PC and needs [MaxPack for the console 1.6.0](https://github.com/DeLFuS77/maxpack-ps5/releases/tag/v1.6.0) or newer, which the console's self-update offers ([saves.md](saves.md#2-get-what-it-needs)).

### ampr-emu-ng (only for the command line)

The window and `maxpack.elf` already carry it. You only need it to give it to the `maxpack` command
line (`--runtime`), or to use another release in the window (**Settings**, **Choose another…**):

1. Open the [ampr-emu-ng Releases](https://github.com/DeLFuS77/ampr-emu-ng/releases).
2. Download `libSceAmpr.sprx`.

## 4. The PC window

The sidebar has four work sections (Convert, Verify, Details and Rename), History and Settings. Everything is explained, with screenshots, in [pc-window.md](pc-window.md). Under **Console**, 1.7.0 adds **Saves**, for the saves of the console ([below](#saves-beta-details)).

### Convert ([details](pc-window.md#2-convert))

Convert takes any game and says in each row what it is (**From**) and what it becomes (**To**): from a
dump folder, an image or a package, an `.exfat`, an `.ffpkg`, an `.ffpfs`, an `.ffpfsc`, a `.p5z`, or an image another
tool made; to an `.exfat`, a `.p5z`, an `.ffpkg`, an `.ffpfs`, an `.ffpfsc` or a `.pkg` (each of those four only when
the engine writes it), a folder for the PS5 or, from a `.p5z` or an image MaxPack made, its original dump. **Convert all to**
sets every row that has it and leaves the others as they were, saying so. It starts at the last `.exfat`, `.p5z`,
`.ffpkg`, `.ffpfs`, `.ffpfsc`, `.pkg` or folder you chose.

1. Drop the games on the window, or use **Add files** or **Add folder**. Dump folders and images are
   fine: `.exfat`, `.ffpkg`, `.ffpfs` and `.ffpfsc`, the ones ShadowMountPlus mounts, PS5 debug
   packages (`.pkg`), a `.zstd` (an exFAT image with a game packed already in it) and a `.p5z`. A game
   kept as an image or a package goes to an image, a `.p5z` or a folder in one step: no dumping it
   again, no other tool and no temporary space.
   **Add folder** takes several folders at once, and each one can be a game or a folder with games
   right below it.
   A game's DLC (their `.pkg`, or dumped DLC folders) can come along: drop them with it, or use
   **Add DLC** under the game. Each one goes inside every game of the list with its title ID, and the
   game's row says how many ("with 2 DLC"); see [DLC inside the `.p5z`](#dlc-inside-the-p5z).
   With a long list, **Find in the list** (Ctrl+F) shows only the games whose name, title ID or path hold what
   you type, and the filter beside it (**All**, **Not finished**, **OK**, **Error**...) narrows it by result.
   Click **Game**, **Size** or **State** to sort. Hidden rows still run, and the work follows the order you see.
   See [Find, filter and sort](pc-window.md#find-filter-and-sort).
   Right-click a row (or press the Menu key) for its menu: **Show in folder**, **Copy title ID**, **Copy name**,
   **Copy path**, **Skip this**, **Take it out of the queue**, **Verify only this** and **Remove from the list**.
   See [The menu on each row](pc-window.md#the-menu-on-each-row).
2. Check each row's **To**, or choose **Convert all to**: ".exfat" (one `.exfat`, the
   first time), ".p5z" (one `.p5z`), ".ffpkg" (one `.ffpkg`), ".ffpfs" (one `.ffpfs`), ".ffpfsc" (one
   `.ffpfsc`), ".pkg" (one PS5 package), "Folder for the PS5" (a folder in `homebrew/`) or "Original dump" (from a `.p5z` or a MaxPack
   image). A `.p5z`, a MaxPack `.exfat`, a MaxPack `.ffpkg` and a MaxPack `.ffpfs` become one another by copying
   their packs, and nothing is compressed again; an `.ffpfsc` is always compressed, from the game's own files.
   See [To: .exfat](pc-window.md#to-exfat), [To: .ffpkg](pc-window.md#to-ffpkg),
   [To: .ffpfs](pc-window.md#to-ffpfs), [To: .ffpfsc](pc-window.md#to-ffpfsc) and [To: .pkg](pc-window.md#to-pkg).
3. Pick the **Destination**.
4. For the games that pack, change the **Compression level** if you want: 1 to 22, 19 by default, with the shortcuts
   **Light**, **Medium** and **Maximum**. 20 to 22 use a lot of memory and take much longer, to save
   little more. To choose with numbers, **Compare the levels on this PC** (under the level, or
   **Compare levels** under a game) compresses a sample of the game at levels 3, 9, 15 and 19 and
   shows, for each, the size of what the row's **To** makes (the `.p5z`, the folder, or the `.exfat`, which is
   the folder's size plus the room the image takes), what it saves and how long compressing the whole
   game takes on this PC; **Use** on a row sets that level. It writes nothing, and **Cancel** or closing
   the card stops it. **Estimate**, beside **Start**, does the same for every game of the list at once,
   at the level chosen: each row says "About 6.9 GB → 5.1 GB (26% smaller), about 4 min", and nothing is
   written. A file that is compressed already (a `.pkg`, an `.ffpfsc`, an image with compressed files)
   says before **Start** when what its **To** makes would be about the same size or bigger ("This file
   is already compressed: ... You can keep it as it is"); a row that does not pack (a `.p5z` or an image converted or
   unpacked) is not estimated. A game packed already with zstd packs (an
   `.exfat` or a folder) is not sampled: with its packs kept, its row says "Already packed: MaxPack keeps
   its packs as they are, so the .exfat would take about the same (...)"; packed again, **Estimate** says
   its size cannot be estimated beforehand. Neither ever blocks.
5. If you want, tick **Add repair data** and choose **1 %**, **5 %** (what it proposes) or **10 %** (see
   [Repair data](#repair-data) below). For a game made into a `.p5z` or an image here; a folder, an
   original dump and a conversion between a `.p5z` and the images have none.
6. Press **Convert**.

What it does by itself:
- A game packed already with zstd packs (a folder made by Dump Forge, Alembic or MaxPack itself, or an
  image with one inside, such as ModGames44's `.zstd`) is compressed from the files it was made of: its
  row says "already packed (zstd, level 5)", and **Games packed already**, in the panel, says what becomes
  of its packs: **Compress again (smaller)**, the default, or **Keep their packs (faster)**. One packed with
  LZ4 packs (`ampr_assets`: drakmor's ampr_emu, exFAT2AMPR, Dump Forge's LZ4 option) says "already packed
  (LZ4)" and is always compressed again, whatever that choice says. Once made, its row says it was made from
  a packed game, and what it saved is against what the packed game took on disk. A DLC packed already goes
  inside no game ("a DLC packed already"). See [A game packed already](#a-game-packed-already).
- A dump that lacks files of the list it carries says so on its row ("3 files of its file list are
  missing") before anything starts, and is compressed all the same: dump it again if you can (see
  [Whether a dump is complete](#whether-a-dump-is-complete)). A copy that lacks files its dump tool
  wrote, or has them cut short, says so too ("2 files the dump tool wrote are missing"): copy it again.
- What dump tools leave behind (a `decrypted/` folder, `.auth_info` files) is left out, when the game's
  own file list (`playgo-hash-table.dat`) shows it is not the game's; Settings can keep it.
- Each game is written apart (`<name>.maxpack-tmp`) and verified, and only then takes its name. For an
  image the engine first reads it back, every file against its `maxpack.sums`
  (**Checking the image**), then the window's Verify runs.
- An image's name has at most 63 bytes before its extension: a long title is cut, the ID stays. A game with
  names an exFAT, UFS2 or PFS image cannot hold (a PFS image takes plain ASCII names only, and no two that differ
  only in case), or without `eboot.bin` and `sce_sys/param.json` at its root, makes no
  image: its row says so, lists the names (the first 100, with why) and says that a `.p5z` holds any
  name.
- With **Delete the originals once checked**, the original of an `.exfat`, `.ffpkg` or `.ffpfs` that lacks files of it
  (what MaxPack replaces with its own, which a `.p5z` and an `.ffpfsc` keep) is kept, and its row says why; so is a
  `.p5z` made into an `.ffpfsc` or a `.pkg`; so is the original of a game made into a `.pkg` that leaves out files of it.
- A game To `.ffpfsc` takes no level, packs or runtime (the engine compresses it with zlib), goes without its DLC
  and is not estimated; a MaxPack image that lacks files of its dump is not offered `.ffpfsc`: make it from the
  `.p5z`.
- A game To `.pkg` takes no level, packs or runtime, goes without its DLC and is not estimated either; it is
  offered only when the engine writes it and the game gives every file of its dump a package carries: unlike an
  `.ffpfsc`, a MaxPack image that lacks only its dump's own `ampr_emu.index` and AMPR runtime (which a package leaves
  out anyway) is offered it. What it needs on the console is in [Installing a `.pkg`](#installing-a-pkg).
- Before it starts, it checks that the whole queue fits on the destination drive, and says so with the
  numbers if it may not. It counts each game's own size, as `maxpack-core` reads it, not what its image
  takes: what is made of an `.ffpfsc` (or of a Kraken-compressed `.pkg`) may take more than the file
  did.
- Games you add to Convert while it works join the queue, each with its own **To**.
- The PC does not go to sleep while there is work, and progress also shows on the taskbar (Windows) or
  in the Dock (macOS).
- With **Add repair data**, once each `.p5z` or image is made, verified and in its place, it makes its
  repair data next to it (a step of its own in its bar). If that fails or you cancel it, the game is still done (its
  `.p5z` is good) and its row says why; nothing of the set is left behind.
- At the end it says how much was saved, how long it took, what saved the most, how much repair data it
  made, and what to do next; **Copy report** there copies a text for an issue, with no game names. For a
  game that was an image or a package, what was saved is against its file, what the disk got back: an
  `.ffpfsc` is compressed already, so it is less than against the game in it.
- **Cancel** stops the game in progress, deletes what it had written and leaves the destination as it
  was.
- **Pause** stops the work at its next batch, so the CPU and the disk are free for something else, and
  starts nothing new; **Resume** goes on from there. It is in Verify too. A paused queue
  cannot be resumed after MaxPack closes.
- **When done**, next to **Start**, shuts down or hibernates the PC once the queue ends, after a 60-second
  countdown with **Keep it on**, which also sets it back to **Do nothing**. It is not saved: MaxPack always
  opens with **Do nothing**. **Close open programs** is offered on Windows only, and macOS asks for permission
  the first time.

**Unpacking** is a **To** too. A `.p5z` becomes the **Original dump**, with every file
checked against its SHA-256, or the **Folder for the PS5**. An image MaxPack made becomes the
**Original dump** too (every file checked against its `maxpack.sums`); the files MaxPack replaced with its
own are not in an `.exfat`, `.ffpkg` or `.ffpfs`, so they are not rebuilt, and the row says how many (an `.ffpfsc`
has them all). An image of another tool is never unpacked: it has no **Original dump**. If the game was an image (`.exfat`, `.ffpkg`, `.ffpfs` or
`.ffpfsc`) or a package (`.pkg`), the original dump comes out as a folder with its files, not as an
image or a package. A game unpacked or converted from a `.p5z` never has its original deleted. The watched
folder never unpacks.

### Verify

Reads a `.p5z`, a compressed folder, or an `.exfat`, `.ffpkg`, `.ffpfs` or `.ffpfsc` MaxPack made, and checks that it is
still whole. It changes nothing. An image is checked against its `maxpack.sums`, and the files of the dump it does not
keep are not counted as damage. An image of another tool (Dump Forge's, a raw exFAT dump, MkPFS's) cannot be
verified because MaxPack did not make it. Another image or a package is not checked here: convert it,
and what is made of it is verified. Under a `.p5z`
with repair data it says how much it can repair ("Repair data: 5 % — can repair up to 200 blocks of
1.3 MB, 268.8 MB in all"); a `.p5z` that Verify finds damaged and that has repair data of its own gets
**Repair**. **Add repair data** and **Repair the damaged ones**, on the right, do it for the whole list.
See [Repair data](#repair-data). Under a game made from a dump that carried a list of its files it also
says whether that dump was complete ("Complete: all 1234 files of its file list", or how many are
missing), and under a package "This list was remade by whatever built the package"; without it, from the
list the dump tool wrote, whether the copy had every file it wrote ("All 95 files the dump tool wrote
are there", or "Damaged copy: ...").
Once checked, each row says what it found in a few words: **All good**; **Good, but incomplete** (the file
is whole, but the game it was made from lacked some files); **Damaged — it can be repaired** (it has
repair data of its own, and **Repair** is under it); **Damaged — it cannot be repaired** (no repair data,
or too much damage for them: make it again from the original game); or **It cannot be checked** (an image
MaxPack did not make). The lines about completeness and repair data are folded under **Advanced
options** on the row.

### Compare

Takes two `.p5z` of the same game, **Before** and **After**, and says what changed between them: "Version
1.05 changes 132 files", with how many files are new, changed and removed, how much the files that
differ take, and the DLC one has and the other does not. It reads only the two indexes: it takes
seconds and changes neither file. Drop the two `.p5z` on the window, or choose each one; whatever the
order, the older version goes Before. Two `.p5z` of different games are not compared ("They are
different games"). One the engine cannot read, damaged or left half updated, is named, with **Verify
it**. **Advanced options**, folded, has the list of the files that differ, with a filter (all, new,
changed, removed), a search and **Copy the list**. The card of a `.p5z` in Details has **Compare with
another version…**, which opens Compare with that `.p5z` Before. The section shows when the engine
compares (`maxpack --capabilities` says `"compare":true`). The command line's `maxpack compare` does the
same (see [compare](#compare-two-versions-of-a-game)).

### Details

Shows the title, ID, version, sizes, files, packs and whether it carries a runtime that reads zstd, and
whether it is complete: **Complete** says yes, how many files of its file list are missing, or why it
cannot tell; on a package, **File list** says "This list was remade by whatever built the package";
**Not in its file list** and **Left by dump tools** say what of it is not the game's and what it takes.
A dump without that list but with its dump tool's, which is normal, shows **Dump tool's list** instead
(all the files it wrote are there, or what is missing or of another size) and **Not in the dump tool's
list**. When files are missing, **See the N
missing** under that line shows their paths, one per line, with **Copy the list** and **Save as .txt…**;
**See the N of another size** does the same for the files of another size. When the dump tool listed
backups it made and deleted after (`<name>.bak`, or `<name>.bak_YYYYMMDD_HHMMSS` such as
`eboot_decrypted.self.bak_20261212_101500`), they are not missing: **Dump backups** says how many, already
deleted and not needed to play, and **See the N** under it lists them in the same way. With that list open,
**Remove from Details** (on the card, next to **Compact…** when a `.p5z` has it) folds that line away for this
file only: MaxPack remembers it in its settings, and the file, its `ampr_emu.index` included, is not changed.
**Show the dump backups again**, small at the foot of the card, undoes it; if the engine later finds another list
of backups for that file, the line comes back on its own. **Compact…** keeps it folded away: in its place, and in
the copy it saves in another folder. It folds that line only: the verdict, the other facts,
Verify and the report say what they said. For a `.p5z`, **Remove from the file…** next to it takes the backups out of the file
itself, so they stop showing in any app: after you confirm, MaxPack deletes those rows from the dump tool's list the
`.p5z` keeps inside (its original `ampr_emu.index`) and nothing else; the game does not change and plays the same.
It works as **Compact…** does and takes as long (`maxpack compact --drop-backups`, below): a clean copy of the
`.p5z` is written next to it with the new list, verified, and only then takes the place of the `.p5z`, with the same
name; if anything fails or you cancel, the copy goes and the `.p5z` stays as it was. The copy is a fresh `.p5z`,
not one that grew (any room an update left goes too), so the console's installer takes it, and repair data the
`.p5z` had of its own are made again for it, of the same share. When it is unpacked again, that list is no longer
identical to the one of the original dump. The report you copy
says how many; it and History keep the counts only. An image says what it is (exFAT, UFS2
or PFS image, or PFS container and the image inside it) and what its file takes, with "PFSC
compression" when it is compressed: its original size is the game's. A `.pkg` says "PS5 package
(FPKG)" and, under **Package file**, what it takes ("Kraken compression" when its blocks are
compressed).
A DLC says so after what it is ("DLC", or "DLC, license only"), and a `.p5z` made with DLC lists them
under **DLC**: how many have files of their own and how many are licenses only, then each one with its
content ID and, for one with files, what they take and the folder they are in (`addcont0/`...).
**Copy report** under a game copies a text for an issue on GitHub, without its name or ID (of its DLC,
only how many). A `.p5z` is a
card that also says what it saved and its repair data (how much, or none), with **Verify**, which
takes it to that section, **Convert**, which takes it to Convert to choose what it becomes (an `.exfat`, an `.ffpkg` or
an `.ffpfs` made without compressing anything again, an `.ffpfsc`, a folder, or its original dump), **Add DLC…** and **Update
the game…**, which grow it in its place (see [Grow a `.p5z`](#add-update-and-compact-grow-a-p5z)),
and **Send to the console** (see below). Details converts nothing itself. An image MaxPack made is a
card too, with **Made by** and **Not in it** (the files of the dump the image does not keep) and
**Verify**, **Convert** and **Send to the console**; one of another tool says it cannot be verified and
has **Convert** and **Send to the console**. A dump or an image has **Convert**. A `.p5z` that grew says
how many times under **Grown**, and the room it does not use under **Space not in use**.
Its card then also has **Compact…**, which you start yourself: it makes a clean copy without that room,
verifies it, and only then replaces the original (with the same name), or saves the copy in another folder you
choose. If anything fails or you cancel, the copy is deleted and the original stays as it was; repair data
are made again for the copy when the original had them.
A double click on a `.p5z` opens it here, when MaxPack opens `.p5z` files (see below).

### Rename

Names `.p5z` files, dump folders, images and packages by what each holds (an image within its 63 bytes), with the template of
Settings > File names (for example `{title} [{id}] [{region}] [v{version}]`). The new names show before
anything changes; **Rename** applies them. An image or a package keeps its extension, unless it is another kind than
its extension says (a renamed image): then it gets the extension of what it is, so its name says it
(MaxPack for the console, for one, finds images by their extension). A name already taken, a file in
use or a game that cannot be read is skipped and said; nothing is replaced. The repair data of a `.p5z`
is renamed with it, all or nothing.

### History ([details](pc-window.md#history))

Every queue that ended, newest first and by day, each a card that opens to show what came of each game.
A queue is kept when at least one game of it was tried, and the watched folder's queues are kept and
marked **watched folder**. **Find a game** and the filter (**All**, **With problems**) narrow it;
**Open all** and **Close all** open or close the cards; **Export…** writes the games shown to an
**XLSX** or a **CSV**; **Open the text file** opens `history.txt`; **Clear history…** asks, then removes
it. It is kept in `history.json` and `history.txt` in the settings folder, with dates as
`YYYY-MM-DD HH:MM`; with no settings folder nothing is kept. Settings > **Keep in history** sets how many
of the last queues stay: 100, 500 (the default), 1000 or **All**.

### Settings ([details](pc-window.md#4-settings))

Language (11 to choose from, or **System**), theme (System, Light or Dark) and the runtime for the games
that lack one: the ampr-emu-ng that comes with MaxPack ("Built in: ampr-emu-ng v0.5.1-maxpack.2"), or a
`libSceAmpr.sprx` you pick with **Choose another…**; **Use the built-in one** goes back to it. MaxPack
only accepts a `libSceAmpr.sprx` that reads zstd.

- **While working:** **Low priority** (the engine runs below the other programs, so the PC stays
  usable), **Threads to compress** with **Measure this PC** (about half a minute: it compresses
  generated data with a quarter, half, three quarters and all of the processor's threads at the level
  of Convert, measures the disk of the destination with a temporary file it deletes, and keeps the
  fewest threads that go as fast as the most, which Convert then uses; **Use them all** goes back to
  the default), **Repair data for each .p5z and image** (off by default, 1, 5 or 10 %: what Convert starts with),
  **Delete the originals once checked** (off by default) and **Delete them for good, not to the recycle
  bin**. What is removed is written in `maxpack.log`, in the settings folder. **Leave out what dump
  tools leave behind** (on by default): the `decrypted/` folder and the `.auth_info` files some dump
  tools leave stay out of what Convert makes, when the game's own file list (`playgo-hash-table.dat`)
  shows they are not the game's; a game without that list keeps them.
- **File names:** the template of the names of the images and `.p5z` files and the originals unpacked, with
  `{title}`, `{id}`, `{version}` and `{region}`, three ready-made ones and a preview. `{title} [{id}]`
  is the default, the names of before. A folder for the console keeps its `TITLE_ID`.
- **Keep in history:** how many of the last queues History keeps: 100, 500 (the default), 1000 or
  **All**. Choosing fewer leaves out the oldest at once.
- **FPKG passcode:** only for a PS5 package (`.pkg`) made with a passcode other than the default (32
  zeros, what fake packages use): its 32 characters; empty is the default. A package that needs
  another one says so in its row ("give it in Settings › FPKG passcode") and is read again once you
  give it. **Copy report** says whether one was given, never which.
- **Windows Explorer** (Windows only, each off until you turn it on, for you only, no administrator):
  - **Right-click menu:** **Convert with MaxPack** on folders, images (`.exfat`, `.ffpkg`,
    `.ffpfs`, `.ffpfsc`), PS5 packages (`.pkg`) and `.p5z` files, **Verify with MaxPack** and
    **Details** on `.p5z` files. A menu an older MaxPack wrote (**Compress with MaxPack**) still opens
    Convert, and is rewritten the first time the window opens. On Windows 11 they are under **Show more options**. On the images and packages it is only
    that entry: the program that opens them
    and their icon stay as they were.
  - **Send to › MaxPack:** to give it several games at once; they go to Convert, a `.p5z` too.
  - **Open .p5z files with MaxPack:** a double click shows the card of the game in Details. If another
    program already opens them, choose MaxPack once in **Open with › Choose another app › Always**.
    With it on, the Explorer shows each `.p5z` with its game's cover (its `sce_sys/icon0.png`) in the
    views with medium icons or larger, whichever program opens them; a `.p5z` still being copied or
    damaged shows the normal icon.

  The portable version writes nothing in Windows and leaves them off. Uninstalling MaxPack takes them
  away. [Details](pc-window.md#windows-explorer).
- **Sound and notice at the end** (in While working, on by default): when a queue ends while MaxPack is
  not in front, a notice of the system with its sound (a short sound of MaxPack where there is no notice).
- **Keyboard:** **Ctrl+O** add files, **Ctrl+Shift+O** add a folder, **Ctrl+Enter** start, **Esc** cancel
  (it asks first), **Ctrl+P** pause or resume, **Ctrl+F** find in the list, **Ctrl+1** to **Ctrl+4** Convert,
  Verify, Details and Rename (⌘ on macOS).
- **Internet:** MaxPack's window goes on the internet for nothing, unless you turn on **Look for new
  versions** (off by default): then, once each time it starts, it asks GitHub for the latest release, and
  offers a newer one only once its list of files is signed by the author (on Windows, with its installer
  downloaded and checked: **Update** runs it). The release keys are built in, a main one and a spare.
- **About:** the versions, **Copy report**, and the links to report a bug or a game.

### Repair data

A `.p5z`, or an `.exfat`, `.ffpkg`, `.ffpfs` or `.ffpfsc` MaxPack made, can carry standard **PAR2** repair data next to
it, and MaxPack repairs a damaged one with it back to the exact bytes it was made with. Everything below says `.p5z`, and
goes for a MaxPack image too (`<name>.exfat.par2`, `<name>.ffpkg.par2`, `<name>.ffpfs.par2`, `<name>.ffpfsc.par2`);
an image of another tool gets none. Nothing else is
needed: `maxpack-par2` (par2cmdline-turbo)
comes with MaxPack, next to `maxpack-core`.

- **What it is:** two files next to the `.p5z`, named after it: `<name>.p5z.par2` (a small index) and
  `<name>.p5z.volA+B.par2` (the recovery data). Keep them in the same folder as the `.p5z`, and copy them
  with it. Any PAR2 tool (par2cmdline, MultiPar, QuickPar) can read them too.
- **How much:** 1, 5 or 10 % of the `.p5z`. That is what it takes, and the most it can repair: the
  `.p5z` is cut into about 4000 blocks (of about 25 MB for a game of 100 GB, 32 MiB at most), and each
  damaged spot, from one bad byte to a whole block, uses up one block of repair data. 5 % of 4000 blocks
  repairs up to 200 damaged blocks anywhere in the file.
- **Making it** reads the `.p5z` once more and takes about as long as reading it at 600-700 MB/s on a
  fast PC (about 10 s for 5.6 GB, about 3 minutes for 100 GB), with up to 960 MiB of memory.
- **Repairing:** in **Verify**, a `.p5z` the engine finds damaged and that has repair data of its own
  gets **Repair**. Its drive needs room for a whole copy of it (MaxPack checks it first, and says so with
  the numbers). The repaired `.p5z` is verified before it takes the damaged one's place; if it cannot be
  repaired (too much damage), the `.p5z` stays exactly as it was. If MaxPack is closed or the PC stops in
  the middle, the next start offers to put the `.p5z` back (the repaired one if it was already verified,
  else the damaged one as it was).
- **A set of another file:** repair data is only used for the `.p5z` it was made for (same size, same
  start of the file). Repair data with the `.p5z`'s name that is of another file (an older `.p5z` of the
  same name, say) is shown as "repair data of another file" and never used nor replaced: delete it by
  hand, then **Add repair data**.
- **Renamed:** **Rename** renames the repair data with its `.p5z`. Inside, the set still has the name the
  `.p5z` had when it was made; MaxPack gives par2 the `.p5z` itself, so it still verifies and repairs. In
  MultiPar or QuickPar, after a rename, add the `.p5z` by hand when they say the file is missing.
- **On the console:** MaxPack for the console ignores the `.par2` files: it only lists `.p5z` files,
  images and game folders. You do not need to copy them to the console; keep them with the `.p5z` on the
  PC or on the USB drive.
- **On the command line:** the `maxpack` command line does not make or use repair data; `maxpack-par2`
  does, see [Repair data with par2](#repair-data-with-par2).

### Console ([details](pc-window.md#console))

**Console** in the menu shows your images (`.exfat`, `.ffpkg`, `.ffpfs`, `.ffpfsc`) and `.p5z` on the PC beside what
the console has, and sends it what it lacks. An image goes as a `.p5z` does (any of the folder, even one of another
tool; the console checks it is a game); a console before MaxPack for the console 1.2.0 says to update it for an
`.exfat`, one before 1.3.0 for an `.ffpkg`, and one before 1.4.0 for an `.ffpfs` or an `.ffpfsc`. On the right, an `.exfat` another tool has mounted shows "mounted by ShadowMount+" (or Kraken Mount) until the console
restarts, and the images MaxPack for the console does not play are listed apart with their reason. Connect once: **Change** takes the console's IP address and the 6-digit pairing code it shows in
its Settings > **Receive games from the PC** (which must be on), or **Find on the network** looks for
it; **Save** checks the code. On the left, the `.p5z` of one folder of yours (it proposes the
destination of Convert), each marked **On the console**, **Another version on the console** (it can
be sent, with a warning), **Not on the console** or **Needs repair** (open it in Details); on the right,
what the console has, view only. Tick the `.p5z` and press **Send**, to the drive you choose (one where
they do not fit says so); a send waits for a running job (untick it to take it back). **Send to the
console** on a card in Details, and on the end card of Convert, open this section with those files
marked, and a `.p5z` dropped on the section is marked there too. What the watched folder sends waits
there without opening it. Nothing changes on the PC or the console but what you send, what **Delete
what arrived on the console** deletes and a `.p5z` you open in Details (which repairs it). The bar says
the speed and the time left, then the console's verify, and the end card how it went. If the connection
breaks it goes on from what the console has. **Cancel**, or closing the window, stops it and the console
keeps what arrived: the next send goes on from there. **Delete what arrived on the console** deletes it
there, once you say so; it shows too when a drive of the console has no room for it while part of
it is there already from before (that part takes room: delete it, or choose another drive), and says so when
nothing of it was there. While the console lets go of that receive it waits (up to 75 s) and its row says so
for the whole wait: a stop on the PC tells the console at once that the PC left, and one it could not tell is
let go of a minute after its last data. What this PC slept during a send is never counted against the console.
The code goes only to `maxpack-core`, in its environment: never into a log nor into **Copy report**.
**Update MaxPack for the console**, under the console's state, is for a console with no internet: once pressed, the window
gets the latest signed version from GitHub, checks it, and sends it to the console, which checks it again and starts it.

### Saves ([details](pc-window.md#saves))

**Saves** in the menu is for the saves of the games on the console: keep copies of them, put one back, and pass a
save to the same game of another region, to another user or to another PS5. It needs MaxPack for the console
(1.6.0 or later for everything below), connected as in **Console**, and the game closed on the console
while a copy is made or put back. Nothing here deletes a save or a copy, and nothing is written over on this PC.

**The list of games** is on the left: the games that have saves on the console or copies on this PC, each with
its cover, its name, its title id, its region and how many saves and copies it has. Type in **Search by name or
code** to find one by a piece of its name or of its title id (capitals and accents do not matter), and the
buttons under it leave **All**, the ones **With backups**, or those of **PS5** or **PS4**. The games the console
no longer has installed come under **Not installed**. **User** chooses whose saves are shown, and **Keep backups
on** the drive of the console the copies go to.

**A save somebody else gave you** comes as a `.zip`. Under the list, with this PC's folder, **Add a save from
someone else…** asks for that file (or drop the `.zip` on the Saves section) and takes the saves in it into
your saves folder; the list then opens on
their game, where they show as a copy tagged **On this PC** and **Another user's**. Put it on the console (the
arrow on its line) and **Restore** it, which puts it into your own save of that game (play and save once first,
so the console has a save to put it in). When it is of the same game of another region, which you have no save
of, the copy is listed on the console under **Backups with no save** at the end of the list: Restore there and
choose your game. A save that is still locked by
the console that made it (a console's own USB export, or Save Wizard's files) cannot be opened yet: MaxPack
says so and leaves it.

**The page of a game** is on the right, in this order:
- **On the console** and **On this PC**, side by side: what each has. **Keep a copy** copies the whole game at
  once (its save, its autosave and its profile, whatever the game has), one after another, and they show as one
  copy. **Open folder** opens the folder of this PC the copies come down to (`Documents\MaxPack\Saves`, or the
  one you choose under Advanced options).
- **A copy was restored on ...**, with **Undo**, when a copy was put back: the console keeps what a restore
  writes over, and Undo puts that back.
- **Backups of the game**: every copy in one list, the newest first, wherever it is. Each one is tagged
  **Console**, **On this PC** or both (it is on this PC only when all of its files are), and **Exact** or
  **Another user's** when it is. **Restore** asks into which game and which user, says so on its button, and puts
  it back. **Download to PC** brings a copy of the console down as one `.zip`, and **Upload to console** takes
  one that is only here back up. Behind **⋯**: **Edit** and **Cheats** for each file of a copy on this PC,
  **Unzip**, and **To another console**.
- **Pass your save to…**: **The version EU** (or US, JP...) appears when the console has the same game of another
  region, and **Bring the save of version ...** is the same the other way; **The user ...** when another user of
  the console has the game; and **To another console**. Each one makes a fresh copy of the whole game first and
  then asks you to confirm where it goes.
- **Advanced options**: the saves one by one with both kinds of copy, the automatic copies, the files of this
  PC, and this PC's folder.

**Two kinds of copy.** The one **Keep a copy** makes can be restored by any user, also into the same game of
another region, and can be edited. An **Exact** one is the save as the console keeps it: only its own user
restores it into its own save, and it is the one that goes to another console. Before a restore the console
makes an automatic copy of what it is about to write over.

**The same game of another region.** A game has another title id in each region, and to the console they are
two games: a save of one is not seen by the other. MaxPack puts the saves of one into the saves of the other,
which must exist: install the other one, open it once so that it makes its save, and close it. The page tells
which games are the same one by Sony's own number for the game, or by their names.

**To another console**, also one with no jailbreak, for a PS5 game. MaxPack makes an exact copy of the game's
saves, brings it down and sends it posing as a PS5 in Data Transfer; the other console finds it on the network.
On the other console, signed in to the same PlayStation account: back its saves up to the cloud first, delete
there the save of the game if it has one, and open Settings > System > System Software > Data Transfer, where it
shows MaxPack. Do not touch its power button; it restarts by itself at the end. With another account, **The
other console uses another PlayStation account** takes that account's id and user.

**Names, regions and covers.** The console says the name and the region of each installed game. For the ones
that are no longer installed, a table of PlayStation titles that comes with MaxPack gives the name and the
region, and the picture is the icon the console keeps of one of the game's saves. A game that still has no
picture offers **Use the store's covers**, which is Settings' **Covers from the PlayStation Store**: with it on,
MaxPack asks the PlayStation Store for the cover by the game's title id, once, and keeps it on this PC; the
store then knows which title ids were asked. It is off as it comes, and until it is on MaxPack does not go to
the store.

**Edit and Cheats**, on a copy made for another user that is on this PC: **Edit** opens its files in a hex
editor (search, compare with another copy, undo), and **Cheats** applies the cheats you have for that game,
written by hand or fetched from Apollo's collection when you ask. Upload the copy and restore it to play it.

### Watched folder ([details](pc-window.md#watched-folder))

Settings > **Watched folder**, off until you choose a folder and turn it on: while the window is open
(minimized too), each dump folder (with `sce_sys/param.json`; a game with its `eboot.bin`), image or
`.pkg` that arrives at the top of that folder goes to Convert as if you had dropped it there, once
nothing new in the folder has changed for a minute (so a game and its DLC that arrive together go
together, the DLC inside it). It is made with the settings of Convert: the destination, the image,
`.p5z` or folder last chosen in **Convert all to** (never the original dump: it never unpacks), the level
and the repair data. **Its originals are always kept**: the watched folder only compresses (and
sends, when asked), whatever Settings says of originals. A game whose files changed while it was compressed
(it was still arriving) fails ("it changed while it was being compressed"): nothing made of it is kept, it is not
sent, and it is compressed again once it is whole. It never replaces what is in the destination already:
that game is skipped. But the `.p5z` it made itself (an `.exfat` never) is made again when its game grew or lost files after it was
compressed (a copy that stalled for a minute and went on): while the destination still has that very file (the
size and date it had when it was made, which MaxPack keeps), of the same game in the same version, the new one
takes its place, written apart and checked as always, and the row says "it changed after it was compressed:
compressed again". It does so at most twice in a row ("compress it by hand"), never for a change of dates alone
nor for a version that is not known, and the window decides it again before anything is made (the game must
still be what was handed over) and right before the swap, where it reads what was made and what it would
replace: unless both are the game and version planned, and that file is still the one it made with the watched
folder on, nothing is replaced. The `.p5z` replaced goes to the recycle bin as `<name>.p5z.maxpack-old-<date>`;
on a drive without one it stays beside it under that name, and the row says which. Sent to the console too, a console
that has the older copy says so: delete it there first. A new version of a game (an update dump) whose `.p5z`
is in the destination is skipped with both versions on its row: put it in with Details › **Update with a new
dump…**; an older dump is said to be older, and left. Nothing is updated by itself. A game that lacks files of its list
stays in the list with its warning instead. Turning it on, or
choosing another folder, takes what is there as not new: Settings offers to compress it, and those go as what
arrives goes, once whole. What ended (compressed, failed or skipped as there) is not handed over again until it
changes (MaxPack keeps that in `watched.json` next to its settings); what never ran (no destination, cancelled,
the window closed) comes again the next time. A file another program still has open for writing is still
arriving: Windows says so when MaxPack opens it, and on Linux MaxPack looks in `/proc` for the programs of
your own user (not those of other users, nor a writer on another machine of a share); macOS has no such look,
only the quiet minute. So is a `.part`, `.crdownload`, `.!qB` or `.filepart` download, or an empty
placeholder. A game a program keeps writing into waits, and after a couple of minutes Settings says which one.
What the window itself puts in the folder (a game unpacked there, a folder for the console made there) is never new.
On a share that drops, closing the window or choosing another folder does not wait for a look at work, and what
one listing misses is forgotten only once it is missing from 3 in a row (an empty listing, or one that lists it
but cannot check it, forgets nothing); what systems
write into folders (`.DS_Store`, `._*`, `Thumbs.db`, `desktop.ini`, `.Spotlight-V100`, `$RECYCLE.BIN`...) never
counts; one whose file cannot be opened is left alone, and said, until it changes. With **Send them to the console too**, each image or `.p5z` made goes on to the console, to the drive
chosen last. The subfolders are not looked into, and nothing runs with the window closed: what arrived
meanwhile is found when it opens.

### Saves (beta) ([details](saves.md))

**Saves**, under **Console** in the sidebar, is for the saves of a PS5 that runs MaxPack for the console. It is in MaxPack 1.7.0 and needs MaxPack for the console 1.6.0 or newer, with the PC paired as for **Console**. Choose a user of the console and a game: **Keep a copy** copies the whole game (its save, its autosave and its profile); **Backups of the game** lists its copies on the console and on this PC, with **Restore**, **Download to PC** and **Upload to console**; **Undo** puts back what the last restore wrote over; and **Pass your save to…** sends it to the same game of another region, to another user of the console, or to another PS5, also one with no jailbreak, through that console's own Data Transfer. Some of it has been tried on a real PS5 and some of it has not: [saves.md](saves.md) goes through it step by step and says which is which.

## 5. MaxPack on the console

### Send `maxpack.elf`

1. Plug in the USB drive with your games.
2. Send `maxpack.elf` to the ELF loader, port 9021. With `nc`:
   `nc -w 3 <PS5 IP> 9021 < maxpack.elf`.
3. Wait for the console notification.
4. Open `http://<PS5 IP>:8095` in the browser of the PS5, a phone or a PC. Use the IP, not a name.

If MaxPack was already loaded, open the page directly.

### What it does at start

- **It looks for games** on the internal SSD, on the M.2 drive and on USB drives: folders, FPKG
  (`.pkg`) and `.p5z`.
- **It registers them** on the home screen and **mounts them when you launch them**, like Kraken Mount.
- **The first time:** it imports the search paths you had added by hand in ShadowMountPlus or in
  Kraken Mount, and adopts the games they had already registered, without duplicating them.
- It writes nothing to `/data/krakenmount` or `/data/shadowmount`: you can go back to them.
- It never registers or mounts a title that is already installed on the console.

### The library

The main page lists your games.
- **Search:** type part of the name or the `TITLE_ID`.
- **Filter by drive:** press the pill of a drive (Internal, USB 1...). Pressing again shows them all.
  **Unmount** on a USB pill gets it ready to be unplugged.
- **Open the sheet:** press a game.
- **Play:** in the sheet, it starts the game on the console, also from a phone. It is off if another
  game is open, if the game is not "Ready" or if another mounter is running.
- **Hide:** "Hide from the library" removes it from the list, but it stays mounted and on the home
  screen. **Show hidden** (next to the search box) shows hidden games, dimmed.
- **Copy report:** in the sheet, gives a text with the MaxPack version, the firmware, the mounter, the
  game, its source, its state, ampr-emu-ng, the last crash and the last lines of the log. Paste it in
  an issue ([how to report](#how-to-report-a-result)).
- **Rebuild cache:** redoes what MaxPack stores for that game. Only needed if something breaks.

If a game closes by itself, the sheet says so ("Last crash").

### Play a `.p5z` as it is

A `.p5z` on a drive that MaxPack scans shows up as one more game, without installing it. Where to put
it: the root of the USB drive, or `homebrew/` of a USB drive, of the M.2 drive or of the internal SSD
(`/data/homebrew`).

What you need to know:
- **The `.p5z` has to stay where it is.** MaxPack mounts it read-only at launch. If you move it to
  another drive, MaxPack recognises it (it says "moved to...").
- **On the internal SSD only the loose files** of the game are copied (executables, `sce_sys/`...),
  not the packs, which are read from the `.p5z` itself. The loose files plus 256 MiB must fit. If they
  do not, the game shows "Error", says how much is missing and mounts by itself once you free space.
- **A damaged `.p5z`** or one with more than 256 volumes is not a game: it shows under ".p5z files
  that cannot be played".
- **If the same game exists twice,** the folder wins, then the FPKG and last the `.p5z`. The other one
  shows as a duplicate.
- The file name may have accents, ™ or Japanese. Only control characters are not allowed.
- When you launch it, the console says "ampr-emu-ng: v0.5.1 (p5z) running".

### Install a game (Install tab)

1. Open the **Install** tab.
2. Pick the game. It shows what it saves and what it will take.
3. Pick the drive. Each one says whether the game fits; if it does not, the copy does not start.
4. Press **Install**.

What it installs:
- a `.p5z`: it copies the packs as they are and only decompresses the small files that go loose;
- as they are, without compressing anything: folders and `.exfat`, `.ffpkg`, `.ffpfs` and `.ffpfsc`
  images. A `.ffpkg`, `.ffpfs` or `.ffpfsc` must have the ID in its name (for example
  `StarfallOdyssey-PPSA01234.ffpkg`). MaxPack does not mount the images: they are made to be mounted by
  ShadowMountPlus.

Where it looks: on every USB drive and on extended storage (in the root and one level down), and in
`/data/maxpack/`. If something does not show up, type its path by hand.

Other things:
- **Replace:** if the game is already on the console, the page says what will be deleted and how much
  it takes, and asks for confirmation. The old copy is deleted only when the new one is installed and
  verified.
- **Pause and Resume:** if it is interrupted (USB drive removed, rest mode), the game shows under
  **Unfinished installs**, with **Resume** and **Discard**.
- **Delete the `.p5z`:** the checkbox "Delete the .p5z once it is installed and verified" rereads the
  whole game before deleting the `.p5z`.
- **Verify and Uninstall** the games installed with MaxPack. Close the game first: with a game open,
  it does not let you uninstall or replace.

If an installed game is also on a USB drive as a `.p5z`, the installed one (a folder) wins.

### Page settings

- **Scan paths:** where it looks for games.
- **Excluded paths:** MaxPack never opens those paths.
- **MaxPack libraries at launch:** in the sheet of an unpacked folder game, it can be turned off for a
  game that must run as it is. A `.pkg`, a `.p5z` or a zstd or LZ4 folder cannot run without them.
- The bundled DLC and PlayGo emulators, cleaning up games that disappear and other settings inherited
  from Kraken Mount.
- **Purge cache**, **Rebuild all** and **Stop MaxPack**.

### The MaxPack icon

MaxPack puts its own icon on the PS5 home screen.
- If MaxPack is not running, open it: it shows "Starting MaxPack..." and starts in a few seconds.
- If it says "maxpack.elf is not saved yet", send `maxpack.elf` once to port 9021 and try again.

### Living with ShadowMountPlus and Kraken Mount

MaxPack does not mount while ShadowMountPlus or Kraken Mount is running. It tells you with a
notification and the page says "MaxPack only installs". Nothing breaks: the page and the installer keep
working (what you install is registered in ShadowMountPlus). When the other one closes, MaxPack mounts
again within a few seconds.

Keep in mind:
- **Pick one to mount.** If you start both, MaxPack waits.
- The MaxPack icon is not registered while another mounter runs. It arrives when that one closes.
- With ShadowMountPlus, the game must carry ampr-emu-ng in its `fakelib/`. Leave `auto_update_ampr`
  off ([why](#shadowmountplus-replaces-ampr-emu-ng-and-the-game-does-not-start)).

### Go back to ShadowMountPlus or Kraken Mount

1. On the MaxPack page, press **Stop MaxPack**.
2. Start ShadowMountPlus or Kraken Mount as usual.

Your games, their cache and their settings stay as they were. To go back to MaxPack, close them and
send `maxpack.elf` again.

### Where games must be

Each folder game goes in `homebrew/<TITLE_ID>`, in the root of the drive. The `.par2` files of the repair
data of a `.p5z` are ignored on the console: there is no need to copy them there.

| Drive | On the PS5 | On the PC (example) |
|---|---|---|
| Internal storage | `/data/homebrew/<TITLE_ID>` | - |
| USB | `/mnt/usb0/homebrew/<TITLE_ID>` (or `usb1`...`usb7`) | `E:\homebrew\<TITLE_ID>` |
| Extended storage | `/mnt/ext0/homebrew/<TITLE_ID>` (or `ext1`) | - |

### Copy files over FTP

If you copy games to the console over FTP, set the client to **binary mode** (in FileZilla: Transfer,
Transfer type, Binary). Otherwise files with no extension, such as `sce_sys/keystone`, fail with
"504 STOR in ASCII mode".

## 6. The command line

The window does everything most people need. The command line is for scripts, for measuring in detail
how each way of compressing a game would do (`analyze`, which the window does not have; the window does
compare the levels and measure the PC) or if you prefer typing commands.

**Where it is:**
- **Windows:** `MaxPack.exe` with arguments acts as `maxpack`. It is in
  `%LOCALAPPDATA%\Programs\MaxPack` (with the installer) or in the folder of the portable zip.
  `maxpack-core.exe`, next to it, also works.
- **Linux:** after `sh install.sh`, `maxpack` (in `~/.local/bin`).
- **macOS:** `/Applications/MaxPack.app/Contents/MacOS/maxpack`.
- **Building it yourself:** `maxpack`, as the [README](../README.md#build-from-source) explains.

The examples use `maxpack`. On Windows, type `MaxPack.exe` (or its full path) instead. With no
arguments, `MaxPack` opens the window; `maxpack --help` shows the usage.

```
maxpack analyze <folder|image|package> [options]
maxpack analyze <folder|image|package> --levels [L,L,...] [options]
maxpack pack <folder|image|package> -o <output> [options]
maxpack pack <folder|image|package> -o <game.exfat> --exfat [options]
maxpack pack <folder|image|package> -o <game.ffpkg> --ffpkg [options]
maxpack pack <folder|image|package> -o <game.ffpfs> --ffpfs [options]
maxpack pack <folder|image|package|game.p5z> -o <game.ffpfsc> --ffpfsc [--threads N] [--passcode P] [--leave-out-leftovers] [--progress json]
maxpack pack <folder|image|package|game.p5z> -o <game.pkg> --pkg [--pkg-level stored|fast|balanced|smallest] [--passcode P] [--threads N] [--leave-out-leftovers] [--progress json]
maxpack pack <game.p5z> -o <image> --exfat|--ffpkg|--ffpfs [--runtime FILE]
maxpack pack <game.exfat|game.ffpkg|game.ffpfs> -o <image> --exfat|--ffpkg|--ffpfs
maxpack unpack <game.p5z|game.exfat|game.ffpkg|game.ffpfs|game.ffpfsc> --folder|--original -o <folder> [--threads N]
maxpack add <game.p5z> --dlc <DLC> [--dlc ...] [options]
maxpack update <game.p5z> <new dump> [options]
maxpack compact <in.p5z> -o <out.p5z> [--threads N] [--drop-backups]
maxpack compare <before.p5z> <after.p5z> [--json]
maxpack info <game.p5z|game.exfat|game.ffpkg|game.ffpfs|game.ffpfsc>
maxpack info --json <folder|image|package|game.p5z>
maxpack info --play <game.p5z>
maxpack info --sums <game.p5z>
maxpack icon <folder|image|package|game.p5z> -o <icon.png>
maxpack verify <game.p5z|game.exfat|game.ffpkg|game.ffpfs|game.ffpfsc|folder> [--against <source>] [--threads N]
maxpack verify --quick <game.p5z|game.exfat|game.ffpkg|game.ffpfs|game.ffpfsc> [--json]
maxpack measure [<folder>] [options]
maxpack --version
maxpack --capabilities
```

An image is an `.exfat`, `.ffpkg`, `.ffpfs` or `.ffpfsc`, and a package a PS5 debug package (FPKG,
`.pkg`); MaxPack tells which by its contents, so a renamed one works too. A package made with a
passcode other than the default (32 zeros) needs `--passcode <its 32 characters>`, which `pack`,
`analyze`, `info`, `icon`, `add`, `update` and `verify --against` take. A damaged image or package stops with the reason
(see [source-images.md](source-images.md#what-stops-it)).

Exit codes: 0 success, 1 error, 2 wrong usage and 130 cancelled.

### `pack`: compress

```
maxpack pack "D:\dumps\MyGame.exfat" -o "E:\homebrew\PPSA00000" --runtime "D:\ampr-emu-ng\libSceAmpr.sprx"
maxpack pack "D:\dumps\MyGame.exfat" -o "D:\games\MyGame [PPSA00000].p5z" --p5z --runtime "D:\ampr-emu-ng\libSceAmpr.sprx"
```

| Option | What it does | Example |
|---|---|---|
| `-o OUTPUT` | Where to put the result: with `--folder`, a new or empty folder; with `--p5z`, `--exfat` or `--ffpkg`, a file that does not exist, in a folder that does. | `-o "E:\homebrew\PPSA00000"` |
| `--folder` | Folder output, ready for the console. It is what you get if you say nothing. | `--folder` |
| `--p5z` | Output in a single `.p5z` file. | `--p5z` |
| `--exfat` | Output in a single `.exfat` image that any loader of exFAT images mounts. See [`pack --exfat`](#pack---exfat-one-image-for-any-loader). | `--exfat` |
| `--ffpkg` | Output in a single `.ffpkg` image, a UFS2 file system in the format of ShadowMountPlus's `mkufs2.sh`. See [`pack --ffpkg`](#pack---ffpkg-one-ufs2-image). | `--ffpkg` |
| `--level N` | zstd level, 1 to 22 (19 by default). | `--level 22` |
| `--threads N` | Threads (by default, all the CPU's). The result is the same with any number. | `--threads 8` |
| `--passcode P` | The 32-character passcode of a package, when it is not the default (32 zeros). | `--passcode MyPasscode-0123456789abcdefghijk` |
| `--runtime FILE` | The `libSceAmpr.sprx` of ampr-emu-ng, which is put in `fakelib/`. | `--runtime "D:\ampr-emu-ng\libSceAmpr.sprx"` |
| `--keep-loose GLOB` | Also leave loose whatever matches. Can be repeated. `*` and `?` work inside one folder; `**`, across any number of folders. | `--keep-loose "**/*.bnk"` |
| `--max-file-size N` | Only with `--p5z`: if the `.p5z` is going to pass N bytes, it stops and deletes it. | `--max-file-size 4294967295` (FAT32) |
| `--volume-limit N` | For testing: each pack volume takes at most N bytes (from 262208 to 4294901760, the default). Lets a small game have several volumes; you do not need it to play. | `--volume-limit 524288` |
| `--keep-packs` | For a game packed already with zstd packs: its packs' chunks go in as they are, decompressed only to check them and hash each file, which is faster; what is made keeps their zstd level, and `--level` is not used. LZ4 packs are always compressed again. See [A game packed already](#a-game-packed-already). | `--keep-packs` |
| `--leave-out-leftovers` | Leaves out what dump tools leave behind (`decrypted/`, `*.auth_info`, the entitlement files), only when the game's `sce_sys/playgo-hash-table.dat` proves it is not the game's; without one, everything stays and it says so. See [Whether a dump is complete](#whether-a-dump-is-complete). | `--leave-out-leftovers` |
| `--dlc DLC` | Puts a DLC of the game inside what is made: its `.pkg` (opened with the same `--passcode`) or a dumped DLC folder. Can be repeated. See [DLC inside the `.p5z`](#dlc-inside-the-p5z). | `--dlc "D:\dlc\Bonus.pkg"` |
| `--progress json` | One JSON line per event on stdout; the text for people stays on stderr. | `--progress json` |
| `--control stdin` | Reads the input: the line `cancel`, or closing the input, cancels and deletes what was written; `pause` stops the work at its next batch and `resume` goes on from there. | `--control stdin` |

What it guarantees:
- It never writes to the source, and the output cannot be the game or inside it.
- It does not accept an output that is not empty, or a `.p5z`, `.exfat`, `.ffpkg`, `.ffpfs` or `.ffpfsc` that
  already exists.
- A game packed already with zstd or LZ4 packs is packed from the files it was made of (below); one with
  damaged packs or a file missing is refused. It refuses paths that differ only in letter case.
- An interrupted pack does not mount, and an interrupted or damaged `.p5z` is detected when opened.
- With the same options, the result is identical byte for byte.

Warnings it may print at the end:
- `warning: the fakelib/libSceAmpr.sprx runtime does not seem to read zstd packs: use ampr-emu-ng's libSceAmpr.sprx (--runtime)`
- `warning: sce_sys/param.json gives no TITLE_ID for the game (titleId): MaxPack's installer will not accept this .p5z` (the last part appears only with `--p5z`)
- `warning: the dump is incomplete: 3 of the 1234 files of its file list are missing: what was made of it lacks them too`
- `warning: damaged copy: 2 of the 95 files the dump tool wrote are missing, 1 has another size: what was made of it lacks them too`
- `note: kept: 1 file (7.00 KB) that looks like what dump tools leave behind: only the game's sce_sys/playgo-hash-table.dat proves it is not the game's (--leave-out-leftovers)`

With `--progress json`, the lines look like this:

```
{"event":"progress","phase":"packing","done":3137495,"total":3137495}
{"event":"result","ok":true,"original_size":3147695,"output_size":2106626,"loose_bytes":10200,"packed_bytes":3137495,"stored_bytes":2066945,"volumes":1,"runtime_without_zstd":true}
```

`--control stdin` is meant for a user interface. By hand, type `cancel` and press Enter. If the input
is already closed (for example with `< /dev/null`), it cancels at once. The line `pause` stops the work
at its next batch: each thread ends the block it has (a few MiB) and takes no other, and nothing more is
read or written, so the CPU and the disk are free while the memory stays as it is. `resume` goes on from
there, and the result is the same as without the pause. With `--progress json` they say
`{"event":"paused"}` and `{"event":"resumed"}` (never after the `result` line); a `cancel` (or the end of
the input) while paused cancels as usual. `unpack`, `verify` (also `--quick`), `add`, `update` and
`compact` take them too. `analyze --levels` and `measure` do not, as a pause would go into what they
time, and neither does `send`. The result line also has
`left_out_files` and `left_out_bytes`, `dlc_data`, `dlc_license` and `dlc_bytes` (the DLC put inside,
below), `from_packed`, `packed_level` and `kept_packs` (a game packed already, below) and `completeness`.

### `pack --exfat`: one image for any loader

```
maxpack pack "D:\dumps\MyGame.exfat" -o "E:\images\PPSA00000.exfat" --exfat --runtime "D:\ampr-emu-ng\libSceAmpr.sprx"
```

`--exfat` writes the game as a single `.exfat` file: the same tree `--folder` makes (the loose files, the
packs, both indexes, `fakelib/`, and with `--dlc` the `addcontN/` folders and `dlc_emu.ini`), laid out
inside an exFAT volume, made to be mounted like any other `.exfat` image by ShadowMountPlus and Kraken Mount. It also
holds `maxpack.sums`, hidden at its root: the SHA-256 of every file the image holds and of every file of
the dump, the list MaxPack checks the image against. The format is in [exfat-image.md](exfat-image.md).

It is made in one pass, straight from the dump, with no folder in between. Before the first file, MaxPack
works out from the sizes the most the packs can take, and lays the image out for that; then each file is
appended as it is made, and the folders, the FAT and the boot region are written at the end. The image
ends with 0.5 % of its data free (64 MiB to 512 MiB).

- `-o` must be `<name>.exfat`, with a name of 1 to 63 bytes (`bad_name`, exit code 2), a file that
  does not exist (`exists`) in a folder that does. Without `--exfat`, an `-o` that ends in `.exfat`
  stops with "add --exfat (or --folder for a folder of that name)".
- It takes the other pack options but `--max-file-size`.
- Before anything is written, it refuses a game whose loose files have names an exFAT image cannot hold
  (a `:` or a `?`, two names that differ only in case, ...), all of them at once: each one on stderr as
  `bad name: <path>: <why>`, with the code `bad_names`. The names of the packed files do not count (they
  are only inside the packs). A source without `eboot.bin` and `sce_sys/param.json` at its root is
  refused too (`not_a_game`).
- Once written, the image is read back as a quick verify reads it: every file it holds against
  `maxpack.sums` ("Verifying the image", the phase `verifying` with `--progress json`). One that does
  not read back as it was written is deleted, with the code `verify_failed`. A cancel, also during that
  read, deletes it and exits with 130, as any other.
- The same dump and options give the same bytes, whatever `--threads` is. The result line's
  `output_size` is the image's size.
- `maxpack.sums` is never in `ampr_emu.index`, and an image packed again (into a `.p5z`, say) leaves it
  out, whether the image has packs or not; with packs, the other files MaxPack adds go too, as for
  [a game packed already](#a-game-packed-already).
- [`info`](#info-and-icon-what-a-game-says), [`verify`](#verify-check) (`--quick` too) and
  [`unpack --original`](#unpack-decompress-a-p5z-or-an-image) read the image through `maxpack.sums`. An
  `.exfat` keeps every file of the dump but those MaxPack replaces with its own (the dump tool's
  `ampr_emu.index`, a `fakelib/libSceAmpr.sprx` that `--runtime` replaces): only a `.p5z` keeps those, and
  `maxpack.sums` lists them as `replaced`.

#### From a `.p5z` or another MaxPack image

```
maxpack pack "D:\games\MyGame [PPSA00000].p5z" -o "E:\images\PPSA00000.exfat" --exfat
maxpack pack "D:\games\MyGame [PPSA00000].p5z" -o "E:\images\PPSA00000.ffpkg" --ffpkg
maxpack pack "D:\games\MyGame [PPSA00000].p5z" -o "E:\images\PPSA00000.ffpfs" --ffpfs
maxpack pack "E:\images\PPSA00000.exfat" -o "E:\images\PPSA00000.ffpkg" --ffpkg
maxpack pack "E:\images\PPSA00000.ffpkg" -o "E:\images\PPSA00000.ffpfs" --ffpfs
```

A `.p5z` is packed already, so its image (an `.exfat` with `--exfat`, an `.ffpkg` with `--ffpkg`, an `.ffpfs`
with `--ffpfs`) is made without compressing anything again: it holds the folder `unpack --folder` would write
(the same files, byte for byte), with `maxpack.sums`, and nothing goes through a folder in between. The `.p5z`
is only read, except that a change of it that was interrupted (`add`, `update`) is undone first, as every
command that opens a `.p5z` does.

- **The packs:** the volumes of a `.p5z` as packed are copied as they are, byte for byte. Those of a `.p5z`
  that grew (`add`, `update`) hold their chunks in any order and with room between them, so they are laid
  out again as `unpack --folder` lays them out, with a new `ampr_zstd.index` (and its `archive_id`, which
  `maxpack.sums` gives too); the chunks themselves are copied as they are, once each volume of the `.p5z` has
  been read whole against its SHA-256 (a damaged one stops it, and no image is left). The result line says
  which: `relaid`.
- **`--runtime FILE`:** that `libSceAmpr.sprx` goes to `fakelib/` instead of the one the `.p5z` has (or
  goes in, when it has none), and `ampr_emu.index` is made again with its row. A `fakelib/libSceAmpr.sprx`
  of the dump that it replaces is `replaced` in `maxpack.sums`: only the `.p5z` keeps it. Without it, the
  image has the `.p5z`'s runtime, if any; `runtime_without_zstd` says, as for any pack, when the one it
  has does not seem to read zstd packs.
- **Options:** `-o`, `--runtime`, `--threads`, `--volume-limit` (for the volumes laid out again) and
  `--progress json` and `--control stdin` go with it. `--level`, `--keep-packs`, `--keep-loose`, `--dlc`,
  `--leave-out-leftovers` and `--max-file-size` stop it with exit code 2 ("does not go with a .p5z: its
  packs are copied as they are"), and so does a `.p5z` given without an image flag ("a .p5z is packed
  already: pack --exfat, --ffpkg, --ffpfs or --ffpfsc makes an image of it; unpack --folder, the folder").
  A `.p5z` is told by its first bytes, not by its name. `--leave-out-leftovers` is refused for `--exfat`,
  `--ffpkg` and `--ffpfs`, where the packs are copied as they are; with `--ffpfsc` the `.p5z` is not copied
  (its original files go into the container, see `pack --ffpfsc`) and the flag is taken.
- **The DLC** a `.p5z` carries (`addcontN/` and `dlc_emu.ini`) go into the image with the game.
- Everything else is as above: the names checked first (`bad_names`, `not_a_game`), the read-back
  (`verify_failed`), a cancel (130) that leaves nothing, the same bytes from the same `.p5z`. The progress
  is "Copying into the image" (the phase `copying`), then "Verifying the image". The result line has
  `original_size` (the dump's, as `pack` gives it: the files of the dump the image holds, loose or packed,
  without the ones `maxpack.sums` says `replaced`), `output_size` (the image's), `bytes` (what the image's
  files take), `relaid` and `runtime_without_zstd`.

An `.exfat`, `.ffpkg` or `.ffpfs` MaxPack made (one with `maxpack.sums`) goes into **another** of these three
kinds the same way, with nothing compressed again: `--exfat`, `--ffpkg` or `--ffpfs`, any but its own.

- **What it holds:** the same files, byte for byte, the volumes too, and the same `maxpack.sums`, byte for
  byte: the new image is what packing the game into that kind would have made, without packing it again.
- **Each file is checked on the way:** it is hashed as it is copied (a volume from byte 64, its header by its
  fields) against the source's `maxpack.sums`. One that is missing, of another size or another SHA-256 stops
  it ("the source image does not match its maxpack.sums: <path>: verify it", the code `bad_input`, exit code
  1), and no image is left: a damaged file is never vouched for by the new image's `maxpack.sums`. A
  damaged `maxpack.sums` stops it the same way.
- **Options:** `-o`, `--threads`, `--progress json` and `--control stdin` go with it. `--level`,
  `--keep-packs`, `--keep-loose`, `--dlc`, `--leave-out-leftovers`, `--max-file-size`, `--runtime` and
  `--volume-limit` stop it with exit code 2 ("does not go with a MaxPack image: its files are copied as
  they are").
- Everything else is as for a `.p5z`: the names checked first, the read-back, a cancel that leaves nothing,
  the same bytes from the same image. The text says `Converted to <image> (N s): its files copied as they
  are`, and the result line has `original_size`, `output_size`, `bytes` and `"copied":true`.
- A MaxPack image into its own kind, an image of another tool (one without `maxpack.sums`) into any kind,
  and a MaxPack `.ffpfsc` into an `.exfat`, `.ffpkg`, `.ffpfs` or `.p5z` are packed as any image is: its
  files compressed again (an `.ffpfsc`'s are the dump's own, its `maxpack.sums` left out), and no `copied`
  in the result line.

### `pack --ffpkg`: one UFS2 image

```
maxpack pack "D:\dumps\MyGame.exfat" -o "E:\images\PPSA00000.ffpkg" --ffpkg --runtime "D:\ampr-emu-ng\libSceAmpr.sprx"
```

`--ffpkg` writes the game as a single `.ffpkg` file: the same tree `--folder` makes, inside a UFS2 file
system laid out as FreeBSD's `newfs` lays it out, the format of ShadowMountPlus's `mkufs2.sh`. It holds
`maxpack.sums` at its root too, the same file, byte for byte, as an `.exfat` of the same pack; there it is
visible, as UFS2 has no hidden files. The format is in [ffpkg-image.md](ffpkg-image.md).

It is made in one pass, straight from the dump, as `--exfat` is: the file system is laid out first for the
most the packs can take, then each file is appended as it is made, and the folders, the inodes, the
cylinder groups and the superblocks are written at the end. The image ends with 0.5 % of its data free
(64 MiB to 512 MiB).

- `-o` must be `<name>.ffpkg`, with a name of 1 to 63 bytes (`bad_name`, exit code 2: "the image's name
  without .ffpkg must be 1 to 63 bytes", or "the image's name must end in .ffpkg"), a file that does not
  exist (`exists`) in a folder that does. Without `--ffpkg`, an `-o` that ends in `.ffpkg` stops with
  "add --ffpkg (or --folder for a folder of that name)".
- It takes the other pack options but `--max-file-size`.
- Before anything is written, it refuses a game whose loose files have names a UFS2 image cannot hold, all
  of them at once: each one on stderr as `bad name: <path>: <why>`, with the code `bad_names`. Those are a
  name of more than 255 bytes (exFAT and NTFS count 255 characters, so a name of accented or CJK letters
  can pass it), a `\`, a control character (a tab, a line feed) or invalid UTF-8, which a Linux folder can
  hold, and `.snap` at the root, which `newfs` makes. A source without `eboot.bin` and
  `sce_sys/param.json` at its root is refused too (`not_a_game`).
- Once written, the image is read back as a quick verify reads it ("Verifying the image", the phase
  `verifying` with `--progress json`): its layout first, then every file it holds against `maxpack.sums`.
  One that does not read back as it was written is deleted (`verify_failed`). A cancel, also during that
  read, deletes it and exits with 130.
- The same dump and options give the same bytes, whatever `--threads` is: nothing in it comes from the
  clock or chance. The text result says `.ffpkg: <size>`, and the result line's `output_size` is the
  image's size.
- `maxpack.sums` is never in `ampr_emu.index`, and an image packed again (into a `.p5z`, say) leaves it
  out, whether the image has packs or not, as for an `.exfat`.
- [`info`](#info-and-icon-what-a-game-says), [`verify`](#verify-check) (`--quick` too) and
  [`unpack --original`](#unpack-decompress-a-p5z-or-an-image) read it through `maxpack.sums`, as
  they read an `.exfat`: it keeps the same files of the dump, and says "not in the .ffpkg" of the others. An
  `.ffpkg` of another tool (UFS2Tool's, `mkufs2.sh`'s) has no `maxpack.sums`: `info` describes it, and
  `verify` says `not_maxpack`.

### `pack --ffpfs`: one PFS image

```
maxpack pack "D:\dumps\MyGame.exfat" -o "E:\images\PPSA00000.ffpfs" --ffpfs --runtime "D:\ampr-emu-ng\libSceAmpr.sprx"
```

`--ffpfs` writes the game as a single `.ffpfs` file: the same tree `--folder` makes, inside an unsigned PFS
image (the PS5's own file system) in the layout of MkPFS's `pack folder --raw`, every file stored as it is.
It holds `maxpack.sums` at its root, the same file, byte for byte, as an `.exfat` of the same pack. The
format is in [pfs-image.md](pfs-image.md).

It is made in one pass, straight from the dump, as `--exfat` is: room is kept at the start for the metadata
of the largest tree the packs can make, each file is appended as it is made, and the inodes, the folders and
the path table of the files written go into that room at the end.

- `-o` must be `<name>.ffpfs`, with a name of 1 to 63 bytes (`bad_name`, exit code 2), a file that does not
  exist (`exists`) in a folder that does. Without `--ffpfs`, an `-o` that ends in `.ffpfs` stops with "add
  --ffpfs (or --folder for a folder of that name)".
- It takes the other pack options but `--max-file-size`.
- Before anything is written, it refuses a game whose loose files have names a PFS image cannot hold, all of
  them at once (`bad_names`, each one on stderr as `bad name: <path>: <why>`): MaxPack writes printable ASCII
  names only, as MkPFS does, and refuses two names of one folder equal but for case (the image is
  case-insensitive), a `\`, a control character or DEL, a name over 255 bytes, more than 64 folder levels and
  `maxpack.sums` at the root. A source without `eboot.bin` and `sce_sys/param.json` at its root is refused
  too (`not_a_game`).
- Once written, it is read back as a quick verify reads it ("Verifying the image", the phase `verifying` with
  `--progress json`); one that does not read back as it was written is deleted (`verify_failed`). A cancel,
  also during that read, deletes it and exits with 130. The same dump and options give the same bytes,
  whatever `--threads` is. The text result says `.ffpfs: <size>`, and the result line's `output_size` is the
  image's size.
- An `.ffpfs` packed again (into a `.p5z`, say) leaves its `maxpack.sums` out, as an `.exfat` does.
- [`info`](#info-and-icon-what-a-game-says), [`verify`](#verify-check) (`--quick` too) and
  [`unpack --original`](#unpack-decompress-a-p5z-or-an-image) read it through `maxpack.sums`, as they read an
  `.exfat`: it keeps the same files of the dump, and says "not in the .ffpfs" of the others. An `.ffpfs` of
  another tool (MkPFS's) has no `maxpack.sums`: `info` describes it, and `verify` says `not_maxpack`.

### `pack --ffpfsc`: the original files in a compressed PFS container

```
maxpack pack "D:\dumps\MyGame.exfat" -o "E:\images\PPSA00000.ffpfsc" --ffpfsc
```

`--ffpfsc` writes the game's own files, the dump as it was with nothing packed and no runtime added, into an
`.ffpfs` that is stored compressed (PFSC, 64 KiB zlib blocks) inside a second PFS image, as MkPFS's two
passes make it. The inner image is named `<TITLE_ID>.ffpfs` (`game.ffpfs` without one) and holds
`maxpack.sums`, which lists every file as an original, with level 0. It is made to be mounted without
ampr-emu-ng: it is a smaller copy of the dump, not a packed game.

- Its source is any that gives the dump whole: a dump, another tool's image or package, a game packed by
  another tool (read from its packs), a `.p5z` (the files it was made of), or a MaxPack image that keeps every
  file of the dump. One whose `maxpack.sums` lists files only a `.p5z` keeps (the dump's own
  `ampr_emu.index` or runtime, which the image replaced) is refused with `not_whole`: "its original dump
  cannot be made whole: <n> files of it are only in a .p5z". A MaxPack image is checked against its
  `maxpack.sums` first ("Checking the source image") and each file again as it is copied; one that does not
  match is refused with `bad_input`: "the source image does not match its maxpack.sums: <path>: verify it".
  One that does not give back a file of the dump (the dump's own `fakelib/libSceAmpr.sprx`, which a packed
  image keeps as its runtime and not as an original) is refused with `bad_input` too: "the source image does
  not keep <path>, a file of its original dump, whole".
- It takes `--threads N` (the threads that compress; the bytes do not depend on them), `--passcode`,
  `--leave-out-leftovers`, `--progress json` and `--control stdin`. `--level`, `--keep-packs`, `--keep-loose`,
  `--dlc`, `--runtime`, `--volume-limit` and `--max-file-size` stop it with exit code 2: "<option> does not go
  with --ffpfsc: a .ffpfsc holds the game's own files, compressed with zlib".
- `-o` must be `<name>.ffpfsc` (a name of 1 to 63 bytes, a file that does not exist, as for `--exfat`);
  without `--ffpfsc`, an `-o` that ends in `.ffpfsc` stops with "add --ffpfsc (or --folder for a folder of
  that name)".
- Every file of the game must have a name a PFS image can hold (as for `--ffpfs`, but now every file counts,
  not only the loose ones): the others are refused at once with `bad_names`. `not_a_game` as for `--ffpfs`.
- The phases are "Packing" and then "Verifying the image" (`packing` and `verifying` with `--progress json`);
  the read-back inflates every block. A cancel deletes it and exits with 130. The text result says
  `.ffpfsc: <size>`; the result line has `output_size`, `original_size` and `files`.
- A `.ffpfsc` is never copied as it is into another kind, nor another kind into it: packed into an `.exfat`,
  `.ffpkg`, `.ffpfs` or `.p5z`, its files are compressed as any dump's are (its `maxpack.sums` left out).
- [`info`](#info-and-icon-what-a-game-says), [`verify`](#verify-check) (`--quick` too) and
  [`unpack --original`](#unpack-decompress-a-p5z-or-an-image) read it through the `maxpack.sums` of the image
  inside, every block inflated. It keeps every file of the dump loose and has no packs, so its `verify` is its
  `verify --quick` (nothing skipped) and `unpack --original` gives back the whole dump. A `.ffpfsc` of
  another tool has no `maxpack.sums`: `info` describes it, and `verify` says `not_maxpack`.

### `pack --pkg`: a PS5 package the console installs

```
maxpack pack "D:\dumps\MyGame.exfat" -o "E:\packages\PPSA00000.pkg" --pkg
maxpack pack "D:\games\MyGame [PPSA00000].p5z" -o "E:\packages\PPSA00000.pkg" --pkg --pkg-level smallest
```

`--pkg` writes the game's own files, as the dump had them, into a PS5 debug package (FPKG) compressed with Kraken,
which the console installs from **Debug Settings › Game › Package Installer** and then plays as an installed game. The
bytes it writes are in [pkg-image.md](pkg-image.md).

- Its source is any that gives the dump whole, as for `--ffpfsc`: a dump, another tool's image or package, a game
  packed by another tool (read from its packs), a `.p5z`, or a MaxPack image that keeps every file of the dump a
  package carries (checked against its `maxpack.sums` first, as for `--ffpfsc`). Unlike `--ffpfsc`, it takes a MaxPack
  image that lacks only its dump's own `ampr_emu.index` and AMPR runtime, which MaxPack replaced with its own and a
  package leaves out anyway; one that lacks any other file of the dump stops with `not_whole`. `info --json` says in
  `not_stored_for_pkg` how many files of the dump an image lacks for a package, and 0 means it can be made.
- `--pkg-level` is `stored` (the same layout, nothing compressed), `fast`, `balanced` (the default) or `smallest`.
  The bytes do not depend on `--threads`. `--passcode` is, as always, the passcode of a package that is read; with
  `--pkg` it is also the passcode of the package made. `--leave-out-leftovers` is as for `--ffpfsc`. `--level`,
  `--keep-packs`, `--keep-loose`, `--dlc`, `--runtime`, `--volume-limit` and `--max-file-size` stop it with exit
  code 2: a package holds the game's own files, and no DLC goes in (`not_a_game` for a DLC).
- `-o` must be `<name>.pkg` (a name of 1 to 63 bytes, a file that does not exist, as for `--exfat`).
- **What it leaves out**, because the console makes it at install or it is not the game's: the AMPR emulator and the
  packs of a game packed already, `maxpack.sums`, what dump and packaging tools leave behind, and an Unreal game's
  `Saved/`. The result says how many files that is (`left_out`).
- **The licence and the keystone are the game's own.** MaxPack never makes either: a game without a valid
  `sce_sys/license.dat` for its content ID stops with `no_licence`, and one without `sce_sys/keystone` with
  `no_keystone`. The executables must be fake-signed already: a plain ELF stops it with `unsigned_executables`. MaxPack
  uses only Sony's public RSA moduli, never a secret or a private key.
- `sce_sys/param.json` goes in rewritten (its DRM type, its content and title IDs, `kernel.appSizeInGib` removed...);
  the executables that are fake-signed already get the package's content ID in their NPDRM block (the result says
  how many, `content_id_set`).
- **Codes** (`--progress json`'s `error`, the error code): `bad_names` (a name a PFS image cannot hold; every one is listed),
  `not_a_game` (a DLC or other content), `not_whole`, `bad_input` (a damaged source, an `sce_sys` file over
  256 MiB, or those files passing 1 GiB in all), `unsigned_executables`, `no_licence`, `no_keystone`, `too_big` (over 1 TiB, a folder with too many entries,
  or more files than a package holds) and `verify_failed` (the read-back did not match: the `.pkg` is deleted).
- **450 GiB.** A package whose size plus the room its `param.json` keeps for add-ons (`acSizeInGib`) passes 450 GiB
  is written, with a warning: that is the ceiling ps5upload gives for 13.x, from a firmware analysis; neither ps5upload
  nor MaxPack measured it. By ps5upload's analysis, firmware 13.x installs such a package but does not start it. The
  result line carries `warning`.
- The phases are "Packing" and then "Verifying the package" (`packing` and `verifying` with `--progress json`; from
  a MaxPack image, "Checking the source image" comes first, `working`): every
  file is read back from the package and its SHA-256 compared. A cancel deletes it and exits with 130. The text result
  says `.pkg: <size>`; the result line has `output_size`, `bytes` (the game's), `files`, `left_out`, `content_id_set`
  and `title_id`.
- A `.pkg` carries no `maxpack.sums`: `verify` and `verify --quick` do not take it (the read-back is its check),
  and the **Console** tab does not send it.

#### Installing a `.pkg`

Copy the `.pkg` to the root of an exFAT USB drive, plug it into the PS5 and install it from Debug Settings › Game ›
Package Installer (close MaxPack for the console during the install). The console needs a **kstuff with package
support for its firmware**: on firmware 13.60 it was tried as follows (see [pkg-image.md](pkg-image.md#what-has-been-tried)).
With Kstuff Lite 1.11 (fake packages up to firmware 11.60) a package installed but did not start
(`sceFsMountPprPkg` 0x80020016); with kstuff-ng 1.04 it started. A 9.5 GB game (8.44 GB as a balanced package) installed
and started. A 580.6 GB game (216.18 GB as a balanced package) installed on an M.2 drive in about 9 minutes, and its
package did not mount: it started once `kernel.appSizeInGib` was removed by hand from the installed copy of its
`param.json`; the engine now leaves it out of the package itself, and a package written that way has not been
installed yet. On firmware 11.xx–12.xx ps5upload says the install size check counts `appSizeInGib`; without it a
package over 256 GiB may be refused there — not tried. No other firmware, kstuff or game was tried.

If MaxPack for the console had registered the title already (played from its `.p5z`), the installer asks whether to
overwrite it: yes. MaxPack for the console 1.4.1 then sees the installed copy and does not register or mount the
title's `.p5z`.

On a PC with a Ryzen 9 7950X3D (32 threads), the 580.6 GB game from its `.p5z` became the 216.18 GB package in 3836 s
(about 151 MB/s of game data, the read-back included), and the 9.5 GB game became 8.44 GB in 68 s (about 140 MB/s).

### A game packed already

A game packed already with zstd packs, `ampr_zstd.index` and its `ampr_zstd-000.pak`, `ampr_zstd-001.pak`...
(the format of Dump Forge, Alembic, ModGames44's `.zstd` and MaxPack's own `--folder`), is taken by `pack`
wherever it is: a folder, an exFAT, UFS2 or PFS image (MaxPack tells an image by its contents, so a `.zstd`
is read as the exFAT image it is), or a `.pkg` with packs in it. It is packed from the files it was made of:
the zstd packs as below, and LZ4 ones as [their part](#lz4-packs) says.

- **What goes in:** its loose files and the files in its packs, with the sizes the packs give and the dates
  its `ampr_emu.index` gives (it lists every file of the game). Left out: the packs and both indexes, which
  are made again, `ampr_commands.bin` and the runtime's logs (`apr_emu.log`, `ampr_emu.log`), and the
  other tool's runtime, `fakelib/libSceAmpr.sprx`: give MaxPack's with `--runtime` for a folder (a `.p5z`
  gets one from MaxPack for the console when it plays).
- **Compressed again** (the default): the files of its packs are decompressed as they are read and go
  through the normal packing, at `--level` and by MaxPack's rules of what goes loose, whatever the other
  tool packed or left loose. What comes out has the files of the dump it was made of, with their contents
  and dates. It is, byte for byte, the `.p5z` that dump gives with the same level and options when the
  other tool kept the dates of its loose files (to the second) and the dump had no `ampr_emu.index`,
  `fakelib/libSceAmpr.sprx`, `ampr_commands.bin` or runtime logs of its own (a dump tool's
  `ampr_emu.index` is kept in a `.p5z` of the dump as the original it replaced, and a packed game no
  longer has it).
- **`--keep-packs`** (faster): the chunks of its packs go into what is made as they are, decompressed only
  to check them and to hash each file, and what is made keeps the level of the packs (for example the 5 of
  Dump Forge); `--level` is not used. A file the packs have that MaxPack leaves loose (`eboot.bin`, the
  `.prx`, `sce_sys/`...) comes out of them and goes loose; a file the other tool left loose that MaxPack
  packs is compressed, at the packs' level. Each compressed chunk is read once: the bytes written are the
  ones decoded and hashed. The result does not depend on the thread count either.
- **Refused**, with a code for `--progress json`, nothing made and nothing written to the source:
  `packs_damaged` for packs or indexes that are damaged or disagree (a volume missing or of another size, a
  header, a CRC, a compressed block that is not one zstd frame or does not decode, a packed file its
  `ampr_emu.index` does not list or lists with another size, no `ampr_emu.index`, a volume without
  `ampr_zstd.index`); `packed_and_loose` for a file both loose and in the packs whose two copies differ, in
  their size or in a byte (told as it is read), or a file that is also the folder of another (ASCII case
  aside): keep only one; `packed_file_missing` for a file its `ampr_emu.index` lists that is neither loose nor
  in the packs, or is loose of another size (a copy cut short; what is left out, OS junk and what dump tools
  leave behind aside); `packs_lz4` for LZ4 packs MaxPack does not read (below); `dlc_packed` for a DLC packed
  already (no `eboot.bin`). A loose copy that is the packed file itself, byte for byte (a game packed in
  place, its files kept beside the packs, which the runtime plays from the packs), is no refusal: the file is
  taken once, from the packs. A read of the source that fails (a drive unplugged, an image cut short) is said
  as it is, with the code `io`, not as damaged packs. A block stored as it is (not compressed) has no checksum
  in the format: a byte changed in one cannot be told.
- **Names:** `ampr_zstd.index` and its volumes are read under the exact names the console's runtime opens;
  one that differs only in case is taken only when there is none so (a file system that ignores case), and
  left out like the other AMPR files. The index may take 512 MiB at most, as the runtime's.
- **What it says:** `made from a packed game (zstd level 5): compressed again at level 19` (or `its packs
  kept as they are`), and in the result line `from_packed`, `packed_level` and `kept_packs`. `info --json`
  of the game says `packs` (`zstd`, `lz4` or `""`), `packed_level` (0 when its header gives none) and
  `unpacked_size`, what its files take unpacked; its `completeness` and whether it is a DLC are of the files
  it was made of, as `pack` reads them, in a folder, an image or a package alike. The `.p5z` itself has no
  mark of it (its format does not change): its manifest has the SHA-256
  of each file as it came out of the packs, and `unpack --original` gives the game unpacked, not the packed
  folder it was made from.
- **Not yet:** a DLC packed already is refused by `pack` (`dlc_packed`), `pack --dlc` and `add`, and `update`
  still refuses a new dump that is packed already.

#### LZ4 packs

A game packed already with LZ4 packs, `ampr_assets.index` (its manifest, `AMPRPAK4`) and its volumes
`ampr_assets-000.pak`, `ampr_assets-001.pak`... (`AMPRDAT3`), with `ampr_assets.index.crc` and
`ampr_assets.index.runtime` beside them when the packer wrote them (the format of drakmor's ampr_emu,
exFAT2AMPR on the console and Dump Forge's LZ4 option), is taken by `pack` the same way, wherever it is:

- **What goes in:** its manifest lists every file of the game, loose or packed, with its size and date: the
  loose files and the files of its packs go in with them. Left out: the manifest, its `.crc` and `.runtime`,
  the volumes, any other AMPR file (an `ampr_emu.index` the tool wrote too, `ampr_commands.bin`, the
  runtime's logs) and the other tool's `fakelib/libSceAmpr.sprx`.
- **Always compressed again:** LZ4 chunks cannot go into a `.p5z`, which holds zstd ones, so `--keep-packs`
  does not apply: given, `pack` compresses it again all the same and says so. What comes out is, byte for
  byte, the `.p5z` its dump gives at the same level and options, on the conditions above for zstd packs.
- **What is checked** (what ampr_emu's and ampr-emu-ng's readers check), first the manifest and the volumes:
  the manifest's header and CRCs, safe paths (no `..`, nothing outside the game) and their hashes, the sizes
  and block geometry of each file, each pack's record and its volume's header, size and CRC, and each chunk:
  inside its pack's payload and on its I/O pages, at most 1 MiB, raw or LZ4. Each file has a range of chunk
  records of its own, and there are no more files, chunks or packs than ampr-emu-ng's runtime takes
  (2,000,000, 16,000,000 and 1,024). A block shared by several files (the packers deduplicate blocks) is fine.
  Then each chunk as it is read: decoded, it must give its size and, when there is an `ampr_assets.index.crc`,
  its CRC. Without that file, a damaged LZ4 chunk is told only when it does not decode to its size, and a
  damaged raw one cannot be told. A `.runtime` that is not right (the console's runtime refuses the packs
  then) is refused too.
- **Refused**, with the same codes, nothing made: `packs_damaged` for anything above that is not right, a
  volume missing or of another size, a file twice in the manifest and volumes without their manifest;
  `packed_file_missing` for a file the manifest lists that is not there, or is loose of another size;
  `packed_and_loose` for a file both in the packs and loose beside them whose two copies differ (the same file
  kept beside the packs, as `ampr_pack.py pack --root app0 --output app0` leaves a game, is taken once), or
  one that is also the folder of another; `packs_lz4` for a manifest of an older version (`AMPRPAK1` to
  `AMPRPAK3`: ampr_emu's `convert_ampr_pack_v3.py` makes an `AMPRPAK3` one the current one; the others must be
  packed again) and for a game with zstd and LZ4 packs at once (give it as it was dumped).
- **What it says:** `made from a packed game (LZ4 packs): compressed again at level 19`, with
  `(--keep-packs keeps zstd packs only)` when it was given, and `"packs":"lz4"` in the result line
  (`packed_level` 0, `kept_packs` false). `info --json` says `"packs":"lz4"`, `packed_files` and `volumes`
  of its packs and `unpacked_size`; `packed` stays false (it is for the zstd packs MaxPack makes and reads).

### DLC inside the `.p5z`

One `.p5z` can hold a game and its DLC, and the console plays them from it with nothing installed:

```
maxpack pack "D:\dumps\MyGame" --dlc "D:\dlc\Bonus.pkg" --dlc "D:\dlc\SeasonPass" -o "D:\games\MyGame [PPSA00000].p5z" --p5z
```

- A DLC is a PS5 package of additional content (`.pkg`, a debug package; it is opened with the same
  `--passcode` as the game, or the default), or a dumped DLC folder: one with `sce_sys/param.json` and no
  `eboot.bin`. Each must be of the game: the title ID in its content ID is the game's (its
  `param.json`'s `titleId`, else the one in its content ID).
- A DLC with files of its own goes, all its files, to `addcont0/`, `addcont1/`... inside the game, in
  the order given (at most 100: `addcont0` to `addcont99`). A DLC whose files are all in `sce_sys/` is a
  license only and adds no folder. What dump tools leave behind (`decrypted/`, `*.auth_info`,
  `entitlements.txt`, `entitlement_key.dat`) and the OS's files (`Thumbs.db`, `.DS_Store`...) are no
  files of a DLC: they are left out, and make no license a DLC with files.
- MaxPack writes `dlc_emu.ini` at the game's root: a `[PSAC]` section with the `content_id` and
  `mount_point=/app0/addcontN` of each DLC with files, and a `[PSAL]` one with the `content_id` and
  `download_status=NO_EXTRA_DATA` of each license. On the console, dlc_emu (drakmor's) reads it and
  tells the game those DLC are installed, mounted where the file says, which is a folder inside the
  `.p5z`; MaxPack for the console finds the `dlc_emu.ini` loose in the `.p5z` and adds dlc_emu by
  itself. A game whose **Fakelib** setting on the console is **Off** gets no dlc_emu, so it sees none
  of its DLC.
- Everything else is as always: the DLC are files of the game, loose or packed by the same rules (a
  DLC's `sce_sys/` stays loose, as the game's does, so its `addcontN/` folder is a real one on the disk
  the game runs from, also in the console's cache of a `.p5z`), and the `.p5z` is still of format
  version 1. It plays, verifies and decompresses as any other, and its
  original (`unpack --original`) is the dump with the `addcontN/` folders and the `dlc_emu.ini`, what you
  would make by hand to use dlc_emu with a game in a folder. `pack --folder` does the same in a folder.
- `info --json` lists the DLC a game carries (`dlc`, below), and the check of whether a dump is
  complete never counts `addcontN/` or `dlc_emu.ini` as files of more.
- What stops it, before anything is written (with `--progress json`, the error code in brackets): a
  game whose dump already has a `dlc_emu.ini` (`dlc_has_ini`): MaxPack does not mix two lists, since
  dlc_emu only shows the DLC of its file; more than 100 DLC with files, or so many that the
  `dlc_emu.ini` would pass the 32 KiB dlc_emu reads (`dlc_too_many`); and (`dlc_refused`) a DLC of
  another game, the same DLC twice (by content ID, or by its last 16 characters, the label dlc_emu
  shows it by), a content ID that is not the 36 characters dlc_emu takes, a "DLC" with the game's own
  content ID (it is the game), a game given as a DLC, a DLC
  folder without `param.json` or already packed, a game with no title ID, or a game that already has a
  folder where a DLC would go. A DLC package made with another passcode says so (`passcode`).
- A DLC that comes out later goes into a `.p5z` made before with `maxpack add` (next section). Not yet:
  PS5 patches in `.pkg` form, and PS4 DLC.

### `add`, `update` and `compact`: grow a `.p5z`

A `.p5z` can take a DLC that comes out later, or a new version of its game, without packing it again:
MaxPack **appends** to it what is new and leaves everything it had where it was. If it stops, or the
power goes, the `.p5z` stays as it was (below).

```
maxpack add "D:\games\MyGame [PPSA00000].p5z" --dlc "D:\dlc\Chapter2.pkg"
maxpack update "D:\games\MyGame [PPSA00000].p5z" "D:\dumps\MyGame v1.02"
maxpack compact "D:\games\MyGame [PPSA00000].p5z" -o "D:\games\MyGame compact.p5z"
```

- **`add`** puts DLC in as `pack --dlc` would have: each one with files of its own in the `addcontN/`
  after the last the game has, and `dlc_emu.ini` written again with the DLC it had and the new ones. The
  same checks as `pack --dlc`; a `.p5z` whose `dlc_emu.ini` MaxPack did not write (a game's own, written
  by hand) is refused (`dlc_has_ini`), and so is a DLC it has already. The game's files are not read
  again: only the DLC.
- **`add` with a dlc_emu setup** you bring (MaxPack has none of its files): `--dlc` also takes a file
  named `dlc_emu.ini`, which goes to the game's root, a `.sprx`, which goes to `fakelib/`, or a folder that
  is not a DLC (no `sce_sys/param.json`) with those at its top or in its `fakelib/` (anything else in it is
  left out). A file the game has already with the same bytes stays as it is; a different one stops it and
  nothing is written (`emu_taken`; with `--progress json` the result says the game's file in `file`), unless
  `--replace` is given. Its `dlc_emu.ini` must list a DLC dlc_emu takes (`emu_ini_bad`) and does not go with
  DLC to add (`emu_with_dlc`: MaxPack writes that file for them); two different files for one place stop it
  (`emu_twice`); a `dlc_emu.ini` that replaces the game's must still list the DLC with files of their own the
  game's lists, in the same folders (`emu_drops_dlc`); a DLC whose folder is empty (no file, or only files of 0 bytes) has no files of its own, and `info` counts it as a license. The `.sprx` may go with DLC: MaxPack then writes the `dlc_emu.ini` of the DLC as ever. The
  result says how many files went in (`emu_files`).

  ```
  maxpack add "D:\games\MyGame [PPSA00000].p5z" --dlc "D:\dlc_emu"
  ```
- **`update`** makes the `.p5z` the new dump given (a folder, an image or a package). It must be a game,
  with its `eboot.bin` (a DLC, as a folder or a package, is refused: `not_a_game`; DLC go in with `add`),
  the same game, by the title ID of its `param.json` (`other_game`; none: `no_title_id`), in another
  version (`same_version`). It reads the whole new dump to compare it with the `.p5z`'s list by path, size and
  SHA-256 (the `comparing` phase), compresses only what is new or changed, and drops what the dump no
  longer has. The DLC the `.p5z` carries stay, unless the new dump has a `dlc_emu.ini` of its own; a new
  dump with files where they are is refused (`dlc_refused`). When more than half of the game's bytes
  changed it stops (`mostly_changed`): packing the new dump again gives a smaller `.p5z`; `--force` goes
  on anyway. `--leave-out-leftovers` and `--keep-loose` are `pack`'s, for the new dump.
- Both: `--threads N`; `--max-file-size N` (the whole `.p5z` may not pass it: on FAT32, 4294967295;
  `too_big`); `--volume-limit N` (for testing); `--passcode`; `--progress json` and `--control stdin`.
  Before writing anything they stop when the disk has not the room for the raw size of what they add
  (plus 1 % and 64 MiB; `no_space`), when the `.p5z` would have more than 256 volumes, the most the
  console takes (`too_many_volumes`), when another program holds the same `.p5z` so that MaxPack cannot be its
  only writer (`busy`: another MaxPack changing it; on Windows also the Explorer while it makes its cover, or an
  antivirus while it checks it; try again in a moment), or
  when the new dump is packed already (`already_packed`) or would leave the packs empty
  (`no_packs_left`).
- They say what they did: the files the same, new, changed and removed, what was stored, what the
  `.p5z` grew by, its volumes and the room it no longer uses. The `--progress json` result line has
  `same_files`, `new_files`, `changed_files`, `removed_files`, `stored_bytes`, `added_bytes`, `p5z_size`,
  `volumes`, `unused_bytes`, `grown`, `nothing` (nothing changed: nothing written), `par2`,
  `journal_left`, `dlc_data`, `dlc_license` and `dlc_bytes`.
- **Cut short:** before it appends, MaxPack writes `<name>.p5z.maxpack-append` with the size the `.p5z`
  had and its footer. A failure or a cancel cuts the `.p5z` back to that size and deletes it; after a
  power cut or a crash, the next command that opens the `.p5z` (and so the window) does, and says "an
  interrupted change ... was undone". When the append had already ended (only the file was left, say
  because another program had it open: `journal_left`, and a warning), the next open keeps the `.p5z`
  as it grew and deletes the file. Leave that file where it is, next to its `.p5z` and with its name.
- **The console:** a `.p5z` that grew has an index of version 2, and its packs need ampr-emu-ng
  `v0.5.1-maxpack.2` or later (its p5z mode takes chunks in any order and room between them): play it
  from the `.p5z` with MaxPack for the console. The installer of the console refuses it (`grown_p5z`);
  `unpack --folder` lays its volumes out again, so the folder it gives works anywhere (each volume is read
  whole against its SHA-256 first: a damaged one stops it).
- **Repair data:** the PAR2 data of a `.p5z` no longer match it once it grew: the command line says so,
  and the window makes them again when the `.p5z` had them.
- **Its name:** `add` leaves the name of the `.p5z` as it is. The window's **Add DLC…** then gives it the name
  that says its DLC (`[+2 DLC]`, by the naming template of Settings), unless another file has that name.
- **`compact`** makes a new `.p5z` without the room `add` and `update` leave (old indexes, the files an
  update replaced), copying what is stored as it is: nothing is compressed again. It is of version 1,
  the same `.p5z` packing that dump gives. `info` says how much room a `.p5z` does not use. The format is
  in [p5z-format.md](p5z-format.md#a-p5z-that-grew-index-version-2).
  `compact` does not verify the copy: the window's **Compact…** (Details) does, before the copy replaces
  the original or goes to the folder you chose.
- **`compact --drop-backups`** also takes the dump backups out of the dump tool's list the copy keeps (its
  original `ampr_emu.index`, which `unpack --original` gives back): the rows the completeness counts as
  `dump_backups` (named `<name>.bak` or `<name>.bak_YYYYMMDD_HHMMSS`, and not in the `.p5z`), and nothing else. A
  row of a file the `.p5z` holds, even one named like a backup, stays; so does every other row. The list is
  written again without them, with the date it had; the game, MaxPack's own `ampr_emu.index` (the runtime's) and
  the packs are copied as they are, and the copy is the `.p5z` a fresh pack of the dump with that list gives. With
  no dump backups, or no dump tool's list, nothing is written (the result line says `"nothing":true`). A list
  that the runtime's rules would not take (two rows that differ only in case) is refused and nothing is written.
  Its result line also has `removed` (how many rows went). The window's **Remove from the file…** (Details) is
  this, verified and in the place of the `.p5z`, as **Compact…** does.

  ```
  maxpack compact "D:\games\MyGame [PPSA00000].p5z" -o "D:\games\MyGame clean.p5z" --drop-backups
  ```

### `unpack`: decompress a `.p5z` or an image

| Option | What it does | Example |
|---|---|---|
| `--folder` | A `.p5z` only: extracts the folder for the console, the same as `pack --folder`. An `.exfat`, an `.ffpkg` or an `.ffpfs` is that folder already: it stops with exit code 2 ("an .exfat is the folder already: copy its files, or play it as it is", or "an .ffpkg ...", "an .ffpfs ..."). A `.ffpfsc` holds the dump's own files, not that folder: it stops with exit code 2 too ("a .ffpfsc holds the game's own files: pack --folder makes the folder of it"). | `maxpack unpack "D:\games\MyGame.p5z" --folder -o "E:\homebrew\PPSA00000"` |
| `--original` | Rebuilds the original dump bit for bit and checks every SHA-256. | `maxpack unpack "D:\games\MyGame.p5z" --original -o "D:\dumps\MyGame"` |
| `-o FOLDER` | A new or empty folder. | `-o "D:\dumps\MyGame"` |
| `--threads N` | Threads. | `--threads 8` |
| `--progress json`, `--control stdin` | As in `pack`. | `--progress json` |

**From an `.exfat`, an `.ffpkg`, an `.ffpfs` or a `.ffpfsc`** that MaxPack made
(`maxpack unpack "E:\images\PPSA00000.exfat" --original -o "D:\dumps\MyGame"`): `--original` writes every
file of the dump that its `maxpack.sums` lists, the loose ones copied from the image and the packed ones
decoded from its packs, `--threads` at a time, each one checked against its SHA-256 and dated as it was. The
files of the dump that MaxPack replaced with its own (the dump tool's `ampr_emu.index`, a
`fakelib/libSceAmpr.sprx` that `--runtime` replaced) are not in the image, so they are not rebuilt: only a
`.p5z` keeps them. Each one is said on stderr as `warning: <path>: not in the .exfat (only a .p5z keeps it)`
(of an `.ffpkg`, `not in the .ffpkg`, and so on), the result line's `not_stored` lists them (it is `[]` for a
`.p5z`, which keeps everything, and for a `.ffpfsc`, which keeps every file of the dump), and the exit code
is still 0. An image without `maxpack.sums` was not made by MaxPack: it stops with "cannot be verified: it
was not made by MaxPack (it has no maxpack.sums)", the code `not_maxpack` and exit code 1, and nothing is
written. One whose `maxpack.sums` is damaged (or that cannot be read as an exFAT, UFS2 or PFS image) stops
the same way with what is wrong and the code `invalid`, as `verify --quick` says it.

### `compare`: two versions of a game

```
maxpack compare "D:\games\MyGame v1.02.p5z" "D:\games\MyGame v1.05.p5z"
maxpack compare "D:\games\MyGame v1.02.p5z" "D:\games\MyGame v1.05.p5z" --json
```

Says which files of the game two `.p5z` of it differ in: new (only in the second), changed (in both,
with another size or SHA-256) and removed (only in the first), from their indexes alone. Nothing is
decompressed and nothing is written, so it takes seconds whatever the size. A file's date is not
compared. It prints the title and the two versions, the counts, what an update would store (the
files new and changed, before compressing; when that is more than half of the game, it says that
compressing the new version whole gives a smaller `.p5z`), the DLC folders (`addcont0/`...) only one of
the two has, then a line per file that differs.

With `--json` it prints one object: `ok`, `title_id`, `name`, `old_version`, `new_version`,
`same_files`, `new_files`, `changed_files`, `removed_files`, `new_bytes`, `changed_bytes`,
`removed_bytes`, `update_bytes`, `total_bytes`, `mostly_changed`, `dlc` (`added` and `removed`) and
`files` (each with `path`, `status`: `new`, `changed` or `removed`, `old_size` and `new_size`). When
it cannot compare them it prints `ok: false`, `error`, `which` (1 or 2, the file it is about, 0 for
both) and `message`, and exits with 1: `other_game` (two different games), `not_p5z`, `unreadable`
(a damaged index), or `interrupted_append` (a `.p5z` whose update was cut: open it with MaxPack
first, `verify --quick` for one, and it is undone). A wrong use exits with 2.

### `verify`: check

| Use | What it does | Example |
|---|---|---|
| With a `.p5z` | Checks every file against its SHA-256. | `maxpack verify "D:\games\MyGame.p5z"` |
| With an `.exfat`, an `.ffpkg`, an `.ffpfs` or a `.ffpfsc` | One MaxPack made (MaxPack tells an image by its first bytes: an exFAT boot sector, a UFS2 superblock, a PFS header): checks every file it holds against its `maxpack.sums`, as `--quick` does, then decodes every packed file of the dump from its packs and checks it against its SHA-256, in parallel. The files of the dump only a `.p5z` keeps are skipped (below). A `.ffpfsc` has no packs and keeps every file: it is checked as `--quick` checks it. | `maxpack verify "E:\images\PPSA00000.ffpkg"` |
| With a folder | Checks the packs and the indexes. | `maxpack verify "E:\homebrew\PPSA00000"` |
| `--against SOURCE` | Folders only: also compares it with the original game. The DLC `pack --dlc` put inside (`addcontN/`) are not in it: they are only read from the packs. A `.p5z` or an image MaxPack made carries its own SHA-256 hashes (exit code 2). | `maxpack verify "E:\homebrew\PPSA00000" --against "D:\dumps\MyGame.exfat"` |
| `--threads N` | Threads. | `--threads 8` |
| `--quick` | A `.p5z`, an `.exfat`, an `.ffpkg`, an `.ffpfs` or a `.ffpfsc`: checks that its bytes are the ones it was written with, without decompressing the packs: at the speed of the disk. Of a `.p5z`, each volume's and each stored file's SHA-256, and each volume's header; it is what MaxPack for the console runs on a `.p5z` sent to it (details in [the format](p5z-format.md#the-quick-verify)). Of an `.exfat`, its layout, each file it holds against `maxpack.sums` (a volume from byte 64, its header by its own fields) and whether it holds a file `maxpack.sums` does not list (details in [the format](exfat-image.md#how-maxpack-reads-it)). Of an `.ffpkg` the same, its layout checked as [the layout check](ffpkg-image.md#the-layout-check) says, and of an `.ffpfs` or a `.ffpfsc` as [pfs-image.md](pfs-image.md) says (a `.ffpfsc`'s files read through its container, every block inflated). | `maxpack verify --quick "D:\games\MyGame.p5z"` |
| `--json` | With `--quick`: the result as one JSON object (`ok`, `bytes`, `total`, `bad_count`, `bad`). | `--quick --json` |
| `--progress json`, `--control stdin` | As in `pack`. | `--control stdin` |

`verify --quick` ends with, for example, `verify --quick: 18 OK, 0 failed: 3 volumes and 15 files, 2.09 MB
read (0 s)`, and lists what failed on stderr (`FAILED: ampr_zstd-001.pak: the SHA-256 does not match
(expected ..., found ...)`). Each one in `bad` has a `why`: `sha256`, `header`, `read` (and `data`, a stored
file of a `.p5z` that does not decompress); of an image also `missing` (`maxpack.sums` lists it, the image
does not have it), `size` (another size) and `extra` (the image has it, `maxpack.sums` does not list it).

When it ends it prints, for example, `verify: 216 OK, 0 failed (0 s)`, and then whether the dump it was
made of is complete (`complete: all 1234 files of its file list`, or how many are missing, or
`not checked: ...`; a package adds `this list was remade by whatever built the package`; see [Whether a dump is complete](#whether-a-dump-is-complete)). If any file fails,
it exits with code 1; a dump that was not complete is no failure of the `.p5z`. With `--progress json`, the
result line has `files_ok`, `files_bad` and `files_skipped`.

**An image (`.exfat`, `.ffpkg`, `.ffpfs`, `.ffpfsc`):** its OK and failed count the files it holds and the packed files of the dump (a loose file of
the dump is the file it holds: `maxpack.sums` must give that file the dump's size and SHA-256). The files of
the dump that MaxPack replaced with its own (the dump tool's `ampr_emu.index`, a runtime that `--runtime`
replaced) are not in it: each one is said on stderr as `skipped: <path>: not in the .exfat (only a .p5z keeps
it)` (or `not in the .ffpkg`, `not in the .ffpfs`) and counted as skipped, as in `verify: 217 OK, 0 failed, 2 skipped (0 s)`. An
image without
`maxpack.sums` was made by another tool, and there is nothing to check it against: `verify` and
`verify --quick` stop with "<path> cannot be verified: it was not made by MaxPack (it has no maxpack.sums)",
the code `not_maxpack` and exit code 1. `info` still describes it. One whose layout or `maxpack.sums` is
damaged cannot be checked against it either: both stop with what is wrong, the code `invalid` and exit code 1.

### `pkginfo`: what a PS5 package is

```
maxpack pkginfo <a.pkg> [b.pkg ...]
```

Prints one JSON array with an object for each package, in the order given: `{"path", "kind", "content_id", "title_id"}`
(`kind` is `game`, `update` or `dlc`), or `{"path", "error"}` for one it cannot use (a PS4 or retail package, not a package, damaged).
It reads only the headers (a few KiB), decrypts nothing and takes no passcode. A game's and a DLC's content ID is in the
header of the package; an update's (`\x7FLIH`) is looked for in its first 64 KiB, and is `""` when none is found. The window
uses it to put several packages in the order the console installs them in (see
[Install several packages](pc-window.md#install-several-packages)). The exit code is 0 when it answered, whatever it said of each.

### `pkginstall`: the console installs the packages it received

```
maxpack pkginstall <ps5-ip> --code <6 digits> [--drive ID] <name[@title]> ... [--json]
```

After `send` of each `.pkg` (a PS5 package goes like an image: its whole-file SHA-256 is checked by the console, and the
engine refuses a file that is not a PS5 package before any request), this asks the console to install them in the order
given, with `POST /api/receive/install` (`{"drive","packages":[{"name","title"}]}`), and watches `GET /api/receive/install`
every 2 s. The console installs one at a time and never cancels the task at work; a failed package leaves out the later ones of
its title. With `--progress json` it prints `{"event":"progress","phase":"installing","index","count","name","state","done",
"total","copy"}` and a result with each package's `state` (`done`, `failed`, `skipped`) and `error`. Exit 0 when all were
installed, 1 when some were not, 3 and up for the console's refusals (`install_unsupported` for a console before 1.7.0,
`game_running`, `busy`, `missing`, `bad_code`, `unreachable`). **Not tried on a console.**

### `send`: a `.p5z` or an image to the console

`maxpack send` sends a `.p5z` or an image (`.exfat`, `.ffpkg`, `.ffpfs`, `.ffpfsc`) to MaxPack for the console over
the network. The
console writes it to `<drive>/homebrew/` as `<name>.maxpack-recv`, runs the quick verify on it when it has it whole, and only
then gives it its name, so its library never sees half a game; one that arrived damaged keeps its
`.maxpack-recv` name and the console says what did not match. If the connection breaks, the PC or the
console goes off, you press Ctrl+C or you cancel, the console keeps what arrived and the same command goes on
from there. A receive the console pauses (idle for 10 minutes, or a write error) is started again by itself;
one stopped on the console's page is not (exit code 15), and goes on when you send it again. Only `--discard`,
or `--delete-on-cancel` with a cancel, makes the console delete what it received. When a drive has no room for
it and part of it is there already (from a send that stopped, or a resume after a write error), the refusal
says how much is there (exit code 9, `kept` and `have` in the JSON): delete it with `--discard`, or send it to
another drive. What this PC sleeps during a send is never counted against the console: it compares a clock that
counts the sleep (the tick count on Windows, `CLOCK_BOOTTIME` on Linux, `CLOCK_MONOTONIC` on macOS) with one that
does not (the unbiased interrupt time, `CLOCK_MONOTONIC`, `CLOCK_UPTIME_RAW`), and on waking the stall starts
again; a stall after that says the PC slept meanwhile, and one gap of `--stall` between two looks (the program
stopped) says the PC slept (exit code 16, `slept` in the JSON). Every end after the receive began that is not a
whole send (Ctrl+C, `cancel`, the end of the input, a stall, the `.p5z` unreadable here, an answer that is not
right) tells the console the PC left (`/leave`), so that it lets go of the receive at once; "kept" is said only
when something arrived.

A send ends as sent only when the console verified this very file. The PC notes the file's size and date when it
opens it, and looks again before the finish and after each new start: a file that changed meanwhile stops with exit
code 24 (`source_changed`). When another send of the same name and size shares the receive and its finish is taken
first, the console verifies that one: the PC says the console is busy (exit code 8) rather than taking that verify as
its own, unless the console says it verifies this image's SHA-256. A `.p5z` carries none, so there it is always
busy. After a restart of the console's payload at the finish, `exists` counts as sent only when the size (and an
image's SHA-256, when the console kept it) the console says of the file there are this file's; a MaxPack for the
console of 1.7.3 or before says neither, and there, on that path only, it counts as sent as before.

An `.exfat` goes the same way, with one addition (send contract v4): the console verifies it against the
SHA-256 of the whole file, which the PC computes while it sends and gives in `finish`'s body. When the console
already has the first part of it (a resume, or its offset went back), the PC first reads those bytes from the
file to hash them (`--json`: `progress` of the phase `hashing`), then goes on, so the hash is always of the
file as it is here. An image of another tool can be sent too, as long as it is an exFAT image of at least
1 MiB with `eboot.bin` and `sce_sys/param.json` at its root: it is checked here before any request, and
otherwise stops with exit code 1 (`invalid`). A MaxPack for the console before 1.2.0 knows no images and
answers `bad_name` to the name: it ends with exit code 19 (`exfat_unsupported`, "update MaxPack for the
console to 1.2.0 or later"), also with `--discard`. When the console's check of an `.exfat` fails with nothing
listed (it is not a game image the console can play, the file that arrived is not the length sent, or it could
not be read back now), the message is the console's own, which says whether a send of it again goes on from
what arrived or starts again; it is in the JSON's `detail` too, and the exit code is 13 as for a damaged one.

An `.ffpkg` goes exactly as an `.exfat` (the same contract v4: the SHA-256 of the whole file in `finish`, the
same hashing on a resume, the same reading of the console's check). An image of another tool can be sent too,
as long as it is a UFS2 image MaxPack reads, of at least 1 MiB, with `eboot.bin` and `sce_sys/param.json` at its
root: it is checked here before any request, and otherwise stops with exit code 1 (`invalid`). A MaxPack for
the console before 1.3.0 takes no `.ffpkg` and answers `bad_name` to the name: it ends with exit code 20
(`ffpkg_unsupported`, "update MaxPack for the console to 1.3.0 or later"), also with `--discard`.

An `.ffpfs` and an `.ffpfsc` go exactly as an `.exfat` too (the same contract v4). An image of another tool can be
sent, as long as it is at least 1 MiB with `eboot.bin` and `sce_sys/param.json` at the root of the game, and: an
`.ffpfs`, a PFS image MaxPack reads; an `.ffpfsc`, a PFS container holding one exFAT, UFS2 or PFS image, one level
deep, as a `.ffpfsc` is made to be mounted by MaxPack for the console (a container inside a container is refused). It is checked
here before any request, and otherwise stops with exit code 1 (`invalid`). A MaxPack for the console before 1.4.0
takes no PFS image and answers `bad_name` to the name: it ends with exit code 21 for an `.ffpfs`
(`ffpfs_unsupported`) or 22 for an `.ffpfsc` (`ffpfsc_unsupported`), "update MaxPack for the console to 1.4.0 or
later", also with `--discard`.

On the console, turn on Settings > **Receive games from the PC**: its page then shows a 6-digit pairing
code. Without it the console takes nothing: anyone on the home network could write to its drives. The code
travels in clear on the home network (there is no encryption), so another device there could read it.

| Use | What it does | Example |
|---|---|---|
| `send <game.p5z\|game.exfat\|game.ffpkg\|game.ffpfs\|game.ffpfsc> <ps5-ip> --code C` | Sends it to the console's internal storage (or its first drive). | `maxpack send "D:\games\MyGame [PPSA00000].p5z" 192.168.1.20 --code 482913` |
| `--drive ID` | To another drive of the console: `internal`, `usb0`... | `--drive usb0` |
| `send --drives <ps5-ip> --code C` | Lists the console's drives with their free space (`--json`: as JSON). | `maxpack send --drives 192.168.1.20 --code 482913` |
| `send --discard <game.p5z\|game.exfat\|game.ffpkg\|game.ffpfs\|game.ffpfsc> <ps5-ip> --code C` | Deletes what the console received of it (its `.maxpack-recv`) on that drive (`--drive`), with the console's own request for it: never a new receive, so a full drive does not refuse it. Only its name is used (the `.p5z` need not be on the PC any more). It says when nothing of it was there; a `.p5z` that is there whole is never touched. While the console lets go of a receive of it (409 `busy` with `retry_after`), it waits and asks again, up to 75 s (`--json`: `{"event":"waiting","seconds":N}` lines); still busy then, exit code 8. A console without that request: `discard_unsupported` (exit code 1). | `maxpack send --discard "D:\games\MyGame [PPSA00000].p5z" 192.168.1.20 --code 482913` |
| `<ps5-ip>` | The console's IP address, as its page shows it (no leading zeros); `a.b.c.d:port` when it is not on port 8095. | `192.168.1.20` |
| `MAXPACK_SEND_CODE` | The code can come in this environment variable instead of `--code`, so other programs of the PC do not see it on the command line (the window does that). | |
| `--json` | One JSON line per event on stdout, as `--progress json`: `started` (the drive, and what the console had already), `progress` of the phases `hashing` (an image only: the bytes the console has already, read here to hash them), `sending` (with `rate` in bytes a second and `eta` in seconds) and `verifying` (the console's), `retry`, `paused`, and the `result` (with `kept` and `have` when it did not end: whether the console keeps what arrived, and how much; `slept` when this PC slept through it). With `--discard`, one line: `ok`, `deleted` (whether there was anything) and `had` (its bytes). | `--json` |
| `--control stdin` | `cancel` stops it, and the console keeps what arrived; so does the end of the input (a window closed or gone). `pause` is not taken: the console would stop the receive. | |
| `--delete-on-cancel` | With `--control stdin`: `cancel` makes the console delete what it received (the end of the input still keeps it). Off by default. | |
| `--chunk N`, `--retries N`, `--retry-wait MS` | Bytes per request (default 32 MiB, at most 64 MiB); tries after a broken connection (10, but 1 while the console has never answered: "no answer" in about 11 s; any answer begins the count again); the wait after the first one (1 s, doubling up to 30 s; at most 30000). The connect waits 5 s at most. | `--retries 20` |
| `--stall S` | What the console has, and its verify, not moving for S seconds stops it, and the console keeps what arrived (default 300). | `--stall 600` |

While it sends it prints the share, the MB/s and the time left, then the console's verify, and ends
with `Sent and verified: <name> on <drive> of the console`. Each way it can end has its own exit code
and message:

| Code | Means |
|---|---|
| 0 | Sent, and the console verified it. |
| 1 | An error on the PC (the `.p5z` cannot be read, is not a whole `.p5z`, or another program holds it: another MaxPack changing it, the Explorer making its cover, an antivirus), or an answer the console should not give. |
| 2 | Usage. |
| 3 | No answer from the console after the tries: is MaxPack for the console open, on the same network, at that address? |
| 4 | Receiving games from the PC is off on the console. |
| 5 | Wrong pairing code. |
| 6 | 5 wrong codes in a row: the console takes none from this PC for a minute. |
| 7 | The `.p5z` is already on that drive. |
| 8 | The console is busy (another receive, an install, a verify or a test compression; with `--discard`, a receive of that very file at work). |
| 9 | Not enough free space on that drive (the file and 256 MiB more); when part of it is there already, how much (delete it with `--discard`). |
| 10 | The drive is FAT32 and the `.p5z` is 4 GiB or more. |
| 11 | A file name the console does not take: a plain `*.p5z`, `*.exfat`, `*.ffpkg`, `*.ffpfs` or `*.ffpfsc` name of at most 200 bytes, without `/`, `\`, `..` or control characters. |
| 12 | The console has no such drive. |
| 13 | It arrived damaged: what did not match is listed (`FAILED: ...`); send it again. An image the console's check refused with nothing listed says the console's reason instead. |
| 14 | The receive was cancelled on the console. |
| 15 | It was stopped on the console's page: the console keeps what arrived; send it again to go on. |
| 16 | Nothing moved on the console for `--stall` seconds, or this PC slept that long while sending: it keeps what arrived. |
| 17 | The console could not write it to that drive, again and again (full, read-only or failing). |
| 18 | `--discard`: the console could not delete it (what it said follows). |
| 19 | An `.exfat`: this MaxPack for the console takes no images (it answered `bad_name` to the name): update it to 1.2.0 or later. |
| 20 | An `.ffpkg`: this MaxPack for the console takes no `.ffpkg` images (it answered `bad_name` to the name): update it to 1.3.0 or later. |
| 21 | An `.ffpfs`: this MaxPack for the console takes no `.ffpfs` images (it answered `bad_name` to the name): update it to 1.4.0 or later. |
| 22 | An `.ffpfsc`: this MaxPack for the console takes no `.ffpfsc` images (it answered `bad_name` to the name): update it to 1.4.0 or later. |
| 24 | The file changed on this PC (its size or its date) while it was being sent: send it again once nothing changes it. |
| 130 | Cancelled or stopped here (`kept` in the JSON says whether the console keeps what arrived). |

What the console answers, for anyone writing a client (port 8095, the same server as its page, every
request with the header `X-MaxPack-Code: <6 digits>`; refusals are JSON `{"error":"<code>","detail":"..."}`):

| Request | Answer |
|---|---|
| `GET /api/receive/drives` | `{"drives":[{"id":"internal","free":N,"total":N,"fs":"..."},...]}` |
| `POST /api/receive/start` with `{"name","size","drive"}` | `{"id":"<token>","have":N}`; `have` > 0 when a `.maxpack-recv` of that name and size is there. 409 `exists` (after 1.7.3 with `size`, the bytes of the file there, and `sha256`, the SHA-256 an image was sent with while it is that file), 409 `not_a_file` (after 1.7.3: something that is not a file is at `<name>.maxpack-recv`) or `busy`, 507 `no_space` (with `have`, the bytes of a `.maxpack-recv` of that name there already, and `need`, how many more the drive would need), 400 `bad_name` or `fat32`, 404 `no_drive`. Names are `*.p5z`, `*.exfat`, `*.ffpkg`, `*.ffpfs` or `*.ffpfsc` (ASCII case-insensitive); a console before 1.2.0 answers `bad_name` to an `.exfat` name, one before 1.3.0 to an `.ffpkg` name and one before 1.4.0 to an `.ffpfs` or `.ffpfsc` name, which the PC says as `exfat_unsupported`, `ffpkg_unsupported`, `ffpfs_unsupported` or `ffpfsc_unsupported` |
| `PUT /api/receive/data?id=&offset=` with the bytes (64 MiB at most) | `{"have":N}`; `offset` must be `have`, else 409 `offset` with `{"have":N}` |
| `GET /api/receive/status?id=` | `{"have","size","state":"receiving|verifying|done|failed|cancelled|paused","reason":"idle|write_error|stopped","verify":{"bytes","total","bad":[...]},"sha256"}`; `sha256` (after 1.7.3) is the SHA-256 of the image finish it verifies or verified, `null` for a `.p5z` |
| `POST /api/receive/finish?id=` | 202: the console verifies it; `done` once it has its name, `failed` with what did not match. For an image (v4: an `.exfat`, `.ffpkg`, `.ffpfs` or `.ffpfsc`) it carries `Content-Type: application/json` and `{"sha256":"<64 lowercase hex>"}`, the SHA-256 of the whole file (400 `bad_sha256` without it): the console verifies the file against it, and a mismatch is `failed` with `[{"path":<name>,"why":"sha256","expected":...,"found":...}]`. A `.p5z`'s finish has no body. A finish on a receive that verifies (or verified) one already answers 409 `state` with the `sha256` it verifies, or (after 1.7.3) 409 `sha_mismatch` when this finish carries another |
| `POST /api/receive/cancel?id=` | The partial file goes; `cancelled` |
| `POST /api/receive/leave?id=` | The PC stopped and keeps what arrived: the console pauses that receive (`reason: left`, resumed by `start` as an idle one) and answers `{"have":N}`; on one that is not receiving, it changes nothing. The PC tries once, 2 s, and reads nothing back |
| `POST /api/receive/discard` with `{"name","drive"}` | Deletes `<name>.maxpack-recv` on that drive if it is there, whatever its size and with no space check, and ends a paused receive of it (one receiving with no request for 60 s is paused first): `{"deleted":true,"bytes":N}`, or `{"deleted":false}` when nothing is there. Never a `.p5z`. 409 `busy` while a receive of it is at work (`retry_after`: seconds until it lets go of it; none while it verifies), 400 `bad_name`, 404 `no_drive`, 500 `delete_failed` with the system's words in `detail` |

Every route answers 403 `receive_off` while receiving is off, 401 `bad_code` without the right code, and
429 `locked` for a minute after 5 wrong codes in a row from one address. A paused receive (idle, a write error,
or stopped on the console's page) answers PUT and finish with 409 `paused` (its `reason` and `have`), and a
`start` with the same name and size resumes it; a token the console does not know (it restarted, or the receive
ended) gets 404 `unknown_id`, and the PC starts it again, never after a `stopped`. The PC strips control
characters from everything the console sends, keeps at most 64 items of what failed and 1024 bytes of any
string.

### `info` and `icon`: what a game says

| Command | What it does | Example |
|---|---|---|
| `info` | Title, ID, version, files, packs and size of a `.p5z` or an image (`.exfat`, `.ffpkg`, `.ffpfs`, `.ffpfsc`), for people. Of an image, also whether MaxPack made it (`made by MaxPack`, or `not made by MaxPack (it has no maxpack.sums): it cannot be verified`) and the files of the dump it does not keep (`Not stored:`). | `maxpack info "D:\games\MyGame.p5z"` |
| `info --json` | The same for a `.p5z`, a folder or an image, in one JSON line. It is what the window reads. | `maxpack info --json "D:\dumps\MyGame.exfat"` |
| `info --play` | What the console needs to play a `.p5z` without installing it, in JSON. It is for development. | `maxpack info --play "D:\games\MyGame.p5z"` |
| `info --sums` | What the `.p5z`'s index records of its packs: `level N`, `archive_id <hex>` and one `ampr_zstd-NNN.pak <size> <sha256>` line per volume, in the lines MaxPack for the console prints after packing, so that `diff` compares the two. | `maxpack info --sums "D:\games\MyGame.p5z"` |
| `icon` | Saves the game's `sce_sys/icon0.png`. Exits with code 1 if it has none. | `maxpack icon "D:\dumps\MyGame.exfat" -o icon.png` |

Example of `info` on a small test `.p5z` (the numbers are those of a tiny test game; yours will be bigger):

```
Title:      (no name)
ID:         TEST00001   version 01.000.000
Files:      213 (3 loose, 210 packed), original 3.15 MB
Packs:      zstd level 19, 3.14 MB -> 2.07 MB in 1 volumes
.p5z:       2.09 MB
```

The `info --json` line carries `kind` (`folder`, `p5z`, `exfat`, `ufs2` for an `.ffpkg`, `pfs` for an
`.ffpfs`, `pfsc` for an `.ffpfsc`, or `fpkg` for a `.pkg`), `inner` (for `pfsc`, the kind of the image
inside, else `""`), `compressed` (whether reading it decompresses PFSC or Kraken blocks), `title_id`,
`version`, `name`, `content_id` (from `param.json`, also of a `.p5z`, an image or a package; its first two letters are the region,
and it is `""` when `param.json` gives none), `original_size`, `install_size`, `p5z_size`, `files`,
`packed_files`, `volumes`, `has_runtime`, `has_zstd_runtime`, `packed`, `packs`, `packed_level`,
`unpacked_size` (of a game packed already: see [A game packed already](#a-game-packed-already)),
`maxpack_image` (`true` for an `.exfat`, `.ffpkg`, `.ffpfs` or `.ffpfsc` MaxPack made whose `maxpack.sums`
reads; `kind` stays `exfat`, `ufs2`, `pfs` or `pfsc` (with `inner` `pfs`), and an image of another tool is `false`: then `title_id`, `version`,
`name`, `original_size`, `files` and `packed_files` are those of the dump `maxpack.sums` lists, and
`packed_level` its level; an image whose `maxpack.sums` is damaged is described as any other, and `verify`
says what is wrong), `not_stored` (of such an image, the files of the dump it does not keep, which only a
`.p5z` keeps; else 0), `not_stored_for_pkg` (how many of the files the image does not keep a package
(`pack --pkg`) would need; 0 means `pack --pkg` can make the package from this image), `content`,
`dlc_data`, `dlc` and `completeness` (below). Of a `.p5z` it also has `loose_bytes`, `grown`, `unused_bytes`, `recovered`, and
what `info --sums` prints: `archive_id` (32 lowercase hex digits), `level` (the packs' zstd level) and
`volume_sums`, one `{"name","size","sha256"}` per volume (left out when the index cannot give them).

**Comparing two packs of the same game** (the PC's and the console's): `info --sums` prints, for each
volume, what the index records, which is its whole size (its 64-byte header too) and the SHA-256 of its
bytes from 64 to its end (the header has its own CRC; `tail -c +65 ampr_zstd-000.pak | sha256sum` of a
volume that `unpack --folder` wrote gives the same). MaxPack for the console prints the same lines after
its `#` notes; without those notes, `diff` of the two is empty for the same game packed with the same
level and volume limit. A `.p5z` that grew lists its old volumes as they were and the new ones after.

`content` is `game`, or `dlc` for a DLC (a package of additional content, or a folder or image with
`sce_sys/param.json` and no `eboot.bin`); then `dlc_data` says whether it has files of its own (else it
is a license only), and its `title_id` is the one in its content ID, the one `pack --dlc` checks. `dlc`
lists the DLC a game carries, as its own `dlc_emu.ini` says them (`[]` when it has none, or one that
cannot be read or passes 32 KiB), read as dlc_emu reads it, so one written by hand lists what dlc_emu
takes (comments after `#`, a `[PSAC]` without `mount_point` in `addcont0`, `addcont1`... as dlc_emu puts
it, an entry dlc_emu skips left out): each with its `content_id`, `data` (files of its own), `folder`
(where they are, `""` for a license) and the `size` and `files` in that folder:

```
"content":"game","dlc_data":false,"dlc":[{"content_id":"UP0000-PPSA00000_00-ABCDEFGHIJKLMNOP","data":true,"folder":"addcont0","size":312196,"files":6}]
```

`icon` and `info --json` take a DLC package too; `analyze` and `pack` take only a game (a DLC goes with
`pack --dlc`).

### Whether a dump is complete

A PS5 package lists the files of its image in `sce_sys/playgo-hash-table.dat`: one 64-bit hash per
path (the hash of the PS5 flat path table, of the path in upper case), and no names. When a dump
carries it, MaxPack checks the dump's files against it, in `analyze`, `info --json`, `pack` and
`verify`. It only reads the table: nothing is written, and nothing stops because of what it finds.
That table tells whether the files of its list are all there, not that they are all the files the
game had: whatever builds a package (an fpkg builder, or `pack --pkg`) writes its own from the files it
packs, so MaxPack says "all 1234 files of its file list", never "of the original package".

- **Missing** are files the list has and the dump does not. Only their number is known: the list has
  no names. A dump with missing files makes a `.p5z` that lacks them too; dump the game again if you
  can.
- **Extra** are files the dump has and the list does not, such as the emulators a dump tool adds
  (`fakelib/`). OS junk (`Thumbs.db`, `.DS_Store`, `._*`, `__MACOSX/`...) is not
  counted, nor is anything in `sce_sys/` that the list does not have: a dump puts there the package's
  own entries (`param.json`, the PlayGo tables...), which are not files of the image; nor what
  `pack --dlc` adds, or a user adds by hand for dlc_emu: `dlc_emu.ini` at the root and the
  `addcont0/` to `addcont99/` folders.
- **Leftovers** are the extra files dump tools are known to leave: a `decrypted/` folder at the root
  (the raw copies of the executables), `*.auth_info` files next to the executables, and
  `entitlements.txt` and `entitlement_key.dat` at the root. `pack --leave-out-leftovers` (on in the
  window) leaves them out, only when the list shows they are not the game's: a file the list has is
  the game's, whatever its name.
- `sce_sys/about/right.sprx` is not counted, listed or not: package builders add their own.
- **Without the table, the dump tool's list.** Most dumps do not carry the table, but most carry the
  list their dump tool wrote: `ampr_emu.index` at the root (every file it wrote, with its size; the
  index ampr_emu and ampr-emu-ng read). Then the dump is checked against it, and `source` says so
  (`dump_index`; `playgo` for the table). It tells whether the copy has every file the dump tool wrote,
  with the size it wrote (`missing`, `size_mismatch`), which finds a copy cut short or damaged: "all 95
  files the dump tool wrote are there", or "damaged copy: ...". A dump without the PlayGo table is
  normal, and this check weighs the same as the table's: neither list proves more than what it lists.
  - Not counted, as a fine dump differs from its list in them: info and checksum files that are not the game's (`*.nfo`, `*.sfv`,
    `*.diz`), the emulators you change (`fakelib/`, `fakelib2/`, `dlc_emu.ini`), what the game writes
    while it runs (anything under a `Saved/` folder, `*.log`), the runtime's files (`ampr_commands.bin`,
    `apr_emu.log`), the list itself, and what a decryptor leaves in the folder when the list is made
    before it is cleaned (a `decrypted/` folder at the root, backups stamped with the time such as
    `eboot.bin_decrypted.self.bak_1766741234`, copies named `*_decrypted.self` or `*_decrypted.sprx`).
    Rows that differ only in case are one file, as for the runtime. The dates are never compared:
    copies and archives change them.
  - Dump backups: a row that is not there and whose name ends in `.bak`, or in `.bak_` with 8 digits,
    `_` and 6 digits (`eboot_decrypted.self.bak_20261212_101500`, a backup the dump tool made and
    deleted), is not missing: `dump_backups` counts them and `backup_paths` names them. Such a file that
    is there is checked as any other row. A name close to theirs (`save.bak2`) is a file of
    the game. Against the PlayGo table nothing of this changes.
  - Extra are the files the list does not have (added after the dump, such as backports in
    `fakelib/`; never `dlc_emu.ini`, `addcont0/` to `addcont99/` or a `*.log`); leftovers are only said by their names: the dump tool writes them too, so this list
    does not prove they are not the game's, and `--leave-out-leftovers` keeps them.
  - The table wins when there is one. A `.p5z` keeps the dump tool's list (the original
    `ampr_emu.index`) and says the same as the dump it was made of; a compressed folder carries
    MaxPack's own list, which is not used.
- **Not checked**: a dump without either list (`no_table`), with a table in another format
  (`unknown_format`) or whose size does not match its count (`damaged`), and no dump tool's list; or
  with a dump tool's list that cannot be trusted: damaged (`dump_index_damaged`), one of which nothing
  is there or that most files disagree with in size, as another game's or version's would
  (`dump_index_mismatch`), or one whose files are in AMPRPAK4 or zstd packs, not loose
  (`dump_index_packed`). Then the leftovers by those names are said, but kept.

The `completeness` object of `info --json` (and of `analyze --json`, and of the result line of `verify`
and `pack` with `--progress json`, without the paths):

```
"completeness":{"checkable":true,"reason":"","source":"playgo","table_rebuilt":false,"listed":1234,"present":1231,"missing":3,"size_mismatch":0,"extra_count":2,"extra_bytes":10240,"leftover_count":1,"leftover_bytes":8192,"dump_backups":0,"extra_paths":["decrypted/eboot.bin","fakelib/libScePlayGo.sprx"],"missing_paths":[],"mismatch_paths":[],"backup_paths":[]}
```

`extra_paths` are the first 20 extra files, by path. `missing_paths` are all the files the dump tool's
list (`"source":"dump_index"`) names that are not there, and `mismatch_paths` all the ones that are there
with another size, and `backup_paths` all the dump backups it names that are not there; the PlayGo table has hashes, not names, so all three are always empty against it. A `.p5z` is checked against the table it carries
(the table is one of the game's files), with the files of the dump it was made of; a compressed folder,
with its loose files and the ones in its packs; a PS5 package (`.pkg`), as a dump, with the files it
holds. A builder that makes its own table (ProsperoPkgTool does, see
[source-images.md](source-images.md#ps5-packages-fpkg-pkg), and so does `pack --pkg`) lists the files it
put in the package, not the ones the game had before: such a package is checked against what its
builder listed, and what it lists is never a leftover.

`table_rebuilt` is `true` when the list it was checked against is the PlayGo table of a PS5 package
(`.pkg`): its builder always writes that table again, so the window and `verify` add "this list was
remade by whatever built the package". It is a simple rule, on purpose: only the package itself counts.
The files that sound like a builder's (`sce_sys/license.dat` and `license.info`, `pfs-version.dat`,
`.dds` icons) are in dumps too, and a folder, an image or a `.p5z` made from a package keeps no sign of
it, so they say `false`. It is never `true` against the dump tool's list, and it never tells whether a
copy is authentic.

### `analyze`: measure before compressing

Measures how much each way of compressing a game would save, without writing anything:

```
maxpack analyze "D:\dumps\MyGame.exfat" --json report.json
```

| Option | What it does | Example |
|---|---|---|
| `--sample N%` | How much of the game is compressed to measure (2 % by default, at least 1 GiB). | `--sample 5%` |
| `--full` | Measures the whole game, with no sample. Slower, but exact. | `--full` |
| `--json FILE` | Also saves the report as JSON. It cannot be inside the game. | `--json report.json` |
| `--threads N` | Threads (by default, all the CPU's). | `--threads 8` |
| `--keep-loose GLOB` | As in `pack`. | `--keep-loose "**/*.bnk"` |
| `--no-dedup` | Skips the deduplication pass, which reads the whole game. | `--no-dedup` |
| `--no-transport` | Does not measure the transport `.p5z` (zstd 19, long window). | `--no-transport` |
| `--list` | Only lists the files and whether they would go loose or packed, without measuring. | `maxpack analyze "D:\dumps\MyGame.exfat" --list` |

Progress goes to stderr and the report to stdout. How to read it:
[analyze-report.md](analyze-report.md). "Saved" is against the game; for a compressed image (an
`.ffpfsc`, or an `.ffpfs` with compressed files), which takes less than the game in it, the report says
so and also compares the `.p5z` estimate with the image file.

### `analyze --levels`: compare the levels on this PC

Tells, for a few zstd levels, the size the game would take and how long compressing it takes on this
PC, without writing anything:

```
maxpack analyze "D:\dumps\MyGame.exfat" --levels
maxpack analyze "D:\dumps\MyGame.exfat" --levels 1,6,12,19 --json levels.json
```

It reads the sample of `analyze` (2 % of what is packed, at least 1 GiB) once, as `pack` reads a game,
to know how fast the game is read; compresses the loose files as a `.p5z` does (zstd 19, long window,
frames of up to 32 MiB; at least 256 MiB of them); and then packs the sample at each level with the
same code and the same threads as `pack`, into nothing. For each level it says the size of the `.p5z`,
what it saves, the size of the folder for the console, and the time to compress the whole game: the
loose files, then the packs at the speed the sample was packed or read at, whichever is slower. At
level 19 the size is exactly what `analyze` estimates for `v1-l19` (the same sample, extrapolated the
same way); with `--full` it is exactly what `pack` makes of the packs. For a compressed image, a line
under the table compares each `.p5z` with the image file too ("Against the image file: level 3
-78.8 %, level 19 -83.2 %"), as "saved" is against the game in it.

| Option | What it does | Example |
|---|---|---|
| `--levels [LIST]` | The levels, 1 to 22 separated by commas (3, 9, 15 and 19 by default). | `--levels 1,6,12,19` |
| `--sample N%`, `--full` | As in `analyze`. A bigger sample is more exact and takes longer. | `--sample 5%` |
| `--threads N` | Threads (by default, all the CPU's): the times are for this many. | `--threads 16` |
| `--keep-loose GLOB` | As in `pack`. | `--keep-loose "**/*.bnk"` |
| `--json FILE` | Also saves the table as JSON (`levels`, with `level`, `p5z_size`, `folder_size`, `p5z_seconds`, `folder_seconds` and `rate` in bytes a second). | `--json levels.json` |
| `--progress json`, `--control stdin` | As in `pack`: one `level` line per level as it is measured, and the table in the `result` line. | |

The sizes are estimates from the sample; the times assume the game is read about as fast as its sample
was (a game on a hard drive reads faster whole than its scattered sample, so its times may come out
longer than they are).

### `measure`: measure this PC

Measures how fast this PC compresses, with no game, and the disk of a folder:

```
maxpack measure "E:\games"
```

It compresses generated data (like a game's: noise, text, structured records and zeros) with the same
code as `pack` at 25, 50, 75 and 100 % of the CPU's threads, each for about 3 seconds, and recommends the
fewest threads that are less than 5 % slower than the fastest (`--threads` for `pack`). With a folder
(the destination), it writes a temporary file there (`.maxpack-measure.tmp`, synced to the disk as it
goes), reads it back past the system's cache and deletes it, each for at most 3 seconds; that file is
the only thing it writes, and it goes even when cancelled or when something fails. It takes about half
a minute.

| Option | What it does | Example |
|---|---|---|
| `<folder>` | Also measures its disk (writes, then reads). | `"E:\games"` |
| `--level N` | zstd level (19 by default). | `--level 12` |
| `--seconds S` | About how long each part lasts, 0.1 to 60 (3 by default). | `--seconds 5` |
| `--json FILE` | Also saves the result as JSON (`trials`, `recommended_threads`, `fastest_threads`, `disk`). | `--json measure.json` |
| `--progress json`, `--control stdin` | As in `pack`: one `trial` line per count of threads. | |

### Repair data with par2

The `maxpack` command line does not make or use repair data: `maxpack-par2` (par2cmdline-turbo, next to
`maxpack-core`: in the folder of MaxPack on Windows and Linux, in `MaxPack.app/Contents/MacOS` on macOS)
does, with the usual `par2` commands. What the window does, by hand (`-n1` gives one recovery file; the
window also chooses the blocks, with `-s` and `-c`, about 4000 of them, and `-m960`):

| Use | Command |
|---|---|
| Make 5 % | `maxpack-par2 create -r5 -n1 "MyGame.p5z.par2" "MyGame.p5z"` |
| Check it | `maxpack-par2 verify "MyGame.p5z.par2"` |
| Check one that was renamed | `maxpack-par2 verify "New name.p5z.par2" "New name.p5z"` |
| Repair it | `maxpack-par2 repair "MyGame.p5z.par2"`, then `maxpack verify "MyGame.p5z"` |

`repair` keeps the damaged file as `MyGame.p5z.1` and writes the repaired one as `MyGame.p5z`: once
`maxpack verify` says it is good, delete the `.1`. Do not use `-p`, which deletes the damaged one
before you could check the repaired one. For a renamed `.p5z`, par2 writes the repaired file under the
name the set has inside: the window avoids that by repairing in a folder of its own, so use the window
for those, or rename the file back first.

### Others

| Command | What it does | Example |
|---|---|---|
| `--version` | The engine's version and the zstd and zlib versions. | `maxpack --version` prints `maxpack 1.0.0 (zstd 1.5.6, zlib 1.3.1)` |
| `--capabilities` | What this version can do, in JSON. The window uses it to know whether its `maxpack-core` is good enough. `"ffpkg":true` says it writes and reads `.ffpkg` images, and `"send_ffpkg":true` that `send` takes them; `"pkg":true`, that `pack --pkg` writes a `.pkg`; `"ffpfs":true` and `"ffpfsc":true`, that `pack` writes `.ffpfs` and `.ffpfsc` images, and `"send_ffpfs":true` and `"send_ffpfsc":true` that `send` takes them. | `maxpack --capabilities` |
| `--help` | The usage, with all the options (also `-h` or `help`). | `maxpack --help` |

## 7. Common problems

The phrases in quotes are the ones you see on screen: in the window, on the command line, on the
MaxPack page or on the console.

The messages of the Saves section, and what to do with each one, are in [saves.md](saves.md#13-common-problems).

### The console hangs when MaxPack starts after playing a game

On firmware 13.60 with kstuff-ng 1.04, starting MaxPack for the console from the payload manager after playing a game installed from a `.pkg` could freeze the console before MaxPack started. The fix ships in MaxPack for the console 1.6.0: its `maxpack.elf` is half the size and loads fine after such a game. The fix was tried on the build that made it, not on 1.6.0-beta.1 itself. Update from the console's own update button, or put [1.6.0's](https://github.com/DeLFuS77/maxpack-ps5/releases/tag/v1.6.0) `maxpack.elf` in your payload manager's folder in place of the old one.

### The game does not show up in MaxPack for the console

1. Is it on a drive that MaxPack scans? See [where games must be](#where-games-must-be). A `.p5z` works
   in the root of the USB drive or in `homebrew/`.
2. Is another mounter running? If the page says "Another mounter is running" or "only installs",
   MaxPack waits for ShadowMountPlus or Kraken Mount to close.
3. Is it under ".p5z files that cannot be played"? Then it is damaged: [see below](#a-damaged-p5z).
4. Is it hidden? Press **Show hidden**.
5. Is it in an excluded path? Check **Excluded paths** in Settings.
6. Is the same game also there as a folder or an FPKG? That copy wins, and the `.p5z` shows as a
   duplicate.
7. Is the title installed on the console? MaxPack does not register or mount a copy of an installed
   title: it shows "Error" and the sheet explains why.

### Another mounter is running

What you see: a notification "MaxPack: ShadowMount+ is running; ..." or "MaxPack: Kraken Mount is
running; MaxPack mounts no games until it stops", and the page says "only installs".

What to do: close the other mounter (in Kraken Mount, **Stop**) and wait a few seconds. MaxPack mounts
again by itself. If you want MaxPack to mount, do not start both at once.

### "port 8095 busy" or MaxPack was already loaded

- "MaxPack: port 8095 busy, not started...": another copy is running, for example the old
  `maxpack.elf` of MaxPack's phase-2 installer (it had the same name and used the same port). Remove
  it from every autoload list (the loader's, etaHEN's or kstuff's), restart the console and send only
  the new one.
- If MaxPack was already loaded, open the page directly.

### "Does not fit: ... more needed" or the game shows "Error" for lack of space

What you see: the game with "Error" and, in the sheet, how much is missing; or, in **Install**, the
drive with "Does not fit: ... more needed".

What to do: free space on that drive. To play a `.p5z` from the internal SSD you need the size of its
loose files plus 256 MiB; if you free it, the game mounts by itself. Or put the `.p5z` on a USB drive.

### Send to the console: no answer, or the code is refused

- **No answer:** MaxPack for the console must be open on the console, on the same network as the PC, at
  the address of Settings (its page shows it). A firewall on the PC may block `maxpack-core`.
- **"Receive games from the PC" is off,** or the code changed: turn it on in MaxPack for the console's
  Settings and give the 6 digits it shows now. After 5 wrong codes in a row the console takes none from
  that PC for a minute.
- **It arrived damaged:** the console keeps it as `<name>.maxpack-recv` and says what did not match.
  Check the `.p5z` on the PC (`maxpack verify --quick`), then send it again; if the PC copy is damaged
  too, repair it or compress the game again.
- **"The console did not accept it", with the console's own words (an `.exfat` or an `.ffpkg`):** its check refused the
  image with nothing listed as damaged: it is not a game it can play, the length sent was not the one
  announced, or it could not be read back just now. Send it again; the console's words say whether it goes
  on from what it has or starts again.
- **"Update MaxPack for the console to 1.2.0 or later":** the console you sent an `.exfat` to does not
  take images yet. For an `.ffpkg` the window says to update it, or to give the file a plainer name: the
  console does not say which, and one before 1.3.0 takes no `.ffpkg`.
- **"Not enough free space, and what arrived of it before is still there":** a send that stopped (or a drive
  that filled up while it wrote) left part of the `.p5z` there, and it takes room. **Delete what arrived on
  the console** (or `maxpack send --discard`) frees it; or send it to another drive. While the console is
  still at work on that receive, the delete waits for it to let go (up to 75 s), and says so.
- **"This PC slept while it was sending":** the console keeps what arrived; send it again to go on.
- **"The console has the older copy of it":** the watched folder made the `.p5z` again (its game changed
  after it was compressed), and the console has the one made before. Delete that one on the console, then
  send it again.

### A damaged `.p5z`

What you see: the file shows under ".p5z files that cannot be played", with "Damaged or incomplete",
and a notification "<file> cannot be played: it is damaged or incomplete". A momentary read failure (a
USB drive that resets) does not count: MaxPack retries first.

What to do:
1. Verify the `.p5z` on the PC with **Verify**.
2. If it fails and it has repair data, press **Repair** under it.
3. Else, copy the file to the USB drive again.
4. If it still fails, compress the game again.

### Repair: "too much damage for its repair data"

The damaged spots need more blocks than the repair data has (it says how many more). The `.p5z` is as it
was. Copy it again from where it came from, or compress the game again; next time choose a bigger share
of repair data (10 %).

### "Repair data of another file is next to it"

The `.par2` files with the name of this `.p5z` were made for another file (an older `.p5z` with the same
name, for example): they are never used, nor replaced. Delete them by hand, then **Add repair data**.

### "A repair cut short left its folder"

MaxPack was closed or stopped while it repaired. Close and open MaxPack: it offers to put the `.p5z` back
where it was (the repaired one if it was already verified, else the damaged one as it was). A folder
named `<name>.p5z.maxpack-repair` that it keeps has a copy of a `.p5z` that is also in its place: look
at both before you delete it.

### The game closes by itself

What you see: the sheet says "Last crash".

What to do: in the sheet, press **Copy report** and paste it in an issue
([how to report](#how-to-report-a-result)).

### How to copy a crash report

1. Open the page (`http://<PS5 IP>:8095`) from a phone or a PC.
2. Open the game's sheet.
3. Press **Copy report**. It says "Report copied".
4. Paste the text where you will report it.

From the PS5 browser, if it cannot copy, the text appears selected below: copy it by hand. You also
have it at `http://<PS5 IP>:8095/api/report/<TITLE_ID>`. The whole log is in
`/data/maxpack/maxpack.log` and at the bottom of the page.

### The page is slow or does not answer after rest mode

Wait a few seconds: it comes back by itself. If not, send `maxpack.elf` again.

### ShadowMountPlus replaces ampr-emu-ng and the game does not start

ShadowMountPlus has the option `auto_update_ampr`. If you turn it on, it replaces ampr-emu-ng with
drakmor's old `ampr_emu`, which does not read MaxPack's zstd packs, and compressed games stop starting
([issue #214](https://github.com/drakmor/ShadowMountPlus/issues/214)). It comes off: leave it that
way.

With ShadowMountPlus, its default fakelib mode ("Full") uses the `libSceAmpr.sprx` that the game
itself carries in `fakelib/`, and adds its backport if needed. If it works, when the game starts you
see "ampr-emu-ng: v... (zstd) running".

### The game does not show up in ShadowMountPlus

1. **Is it in `homebrew/`?** If you converted it to "Folder for the PS5" into another folder, MaxPack
   tells you when it finishes: "ShadowMountPlus only sees them in homebrew/". Move it to
   `homebrew/<TITLE_ID>`.
2. **Did you install it from MaxPack for the console?** Look at the page:
   - if it says ShadowMountPlus is not running and the games will be registered when it starts: load
     ShadowMountPlus.
   - "Pending in ShadowMountPlus: ...": ShadowMountPlus put the scan off (for example, because a game
     is open). MaxPack retries every minute. To do it by hand, add the game's path in
     ShadowMountPlus.
3. **Do you use Kraken Mount?** Then ShadowMountPlus must not be running.

If it shows up but does not start:
- Most likely it is the runtime: see
  [The runtime does not read zstd](#the-runtime-does-not-read-zstd-ampr-emu-ng-is-missing) and check
  that the game's fakelib mode is "Default (Full)".
- A file that the game opens with `mmap` cannot be packed. Leave it loose by packing again with
  `--keep-loose "<path or pattern>"` (command line only).
- What to write down if it fails: [test-on-ps5.md](test-on-ps5.md#4-what-to-check-design-68).

### FTP: "504 STOR in ASCII mode"

Set the client to binary mode. In FileZilla: Transfer, Transfer type, Binary. Files with no extension,
such as `sce_sys/keystone`, fail in ASCII mode.

### FAT32 and the 4 GiB limit

What you see in the window:
- "The destination is FAT32", before starting, if the destination is FAT32 and the original game (with
  the DLC that go inside it) is over 4 GiB.
- For an `.exfat` or an `.ffpkg`, the same before starting, by the size of the image (the game and the room the image
  takes), so a game just under 4 GiB may be warned: "the destination is FAT32: if the .exfat passes 4
  GiB, the drive refuses it and it is deleted", or "as an .exfat it does not fit in FAT32".
- "the .p5z reached 4 GiB, which FAT32 does not take: it stopped and was deleted", if you went on and
  it did not fit.
- A `.p5z` converted to `.exfat` or `.ffpkg` on a FAT32 drive says the image would not fit by its size, and that
  the `.p5z` can stay or be converted on an exFAT or NTFS drive. An `.ffpkg` says `.ffpkg` in each of these texts.
- An `.ffpfs` or an `.ffpfsc` is judged by the size of the image in the same way, with the texts of an image: "if
  the image passes 4 GiB, the drive refuses it and it is deleted", or "as an .ffpfs or .ffpfsc it does not fit in
  FAT32".

What to do:
- **Use a folder** switches to "Folder for the PS5", whose parts fit in FAT32 (only in Convert, only for the big games that pack: a `.p5z` or an image converted keeps its To).
- **Go on anyway** tries it. If a `.p5z` is going to pass 4 GiB minus one byte, MaxPack stops and
  deletes what it wrote. For an image it runs with no size cap, which the engine refuses with
  `--exfat`, `--ffpkg`, `--ffpfs` and `--ffpfsc`: the drive refuses the write past 4 GiB, and the engine deletes the
  image and says so.
- Best: a USB drive in exFAT, which has no such limit.

On the command line, `--max-file-size 4294967295` does the same as **Go on anyway** for a `.p5z`; an
image takes no such option.

### An `.exfat` or `.ffpkg` that was not made: names it cannot hold

What you see: the row of the game says "N names of it an .exfat image cannot hold: nothing was made" (an
`.ffpkg` says ".ffpkg image", an `.ffpfs` or `.ffpfsc` "a PFS image (.ffpfs, .ffpfsc)": it takes plain ASCII
names only), lists
the first 100 with why each one is refused (a character the image does not take, a name that is not valid
UTF-8, two names that differ only in case, a path that is too long or too deep...) and "and N more". Or
"an .exfat needs eboot.bin and sce_sys/param.json at the root of the game, and this one lacks them".

What to do: a `.p5z` holds any name: choose **.p5z** as the **To** of that game (a `.p5z`
converted to an image says the same and leaves it a `.p5z`). Or rename the files
listed in the dump and compress it again. Nothing was written, and the original is as it was.

### Not enough space on the PC

What you see:
- "may not fit in the destination", before starting. The result usually takes less, so you can press
  **Start anyway**. What it counts is the size of the game, not of its image: an `.ffpfsc` is
  compressed, so the game in it is usually bigger than the file.
- "the new one and the one there do not fit at once: choose another destination or make room", with
  **Replace**: that game does not start.

What to do: free space or pick another destination.

### The game is already at the destination (Replace)

What you see: "It is already there", with what would be deleted and how much it takes, and three
buttons: **Cancel**, **Skip** and **Replace**.

If you choose **Replace**, the new one is written apart, in `<destination>.maxpack-tmp`, and verified;
only then is the old one deleted. That is why both have to fit at once. If anything fails, the old one
stays intact.

### The runtime does not read zstd (ampr-emu-ng is missing)

This only matters for folders made as "Folder for the PS5" and for `.exfat`, `.ffpkg` and `.ffpfs` images (an `.exfat` made to be mounted by MaxPack for the console, ShadowMountPlus or Kraken Mount; an `.ffpkg` or `.ffpfs` by MaxPack for the console or ShadowMountPlus; an `.ffpfsc` holds no runtime). A `.p5z` is never warned: MaxPack for the console puts its own ampr-emu-ng in when it plays
one. And the window puts the ampr-emu-ng that comes with it in every game that lacks one, so you only
see this if you chose in **Settings** a file that does not read zstd, or if the window could not write
its copy to its folder (then Settings says "Not chosen").

What you see:
- In the window: "ampr-emu-ng is missing", or "carries no ampr-emu-ng that reads zstd: it will not
  start until given one".
- When it finishes: "done, but its libSceAmpr.sprx does not read zstd: it will not start until given
  the one of ampr-emu-ng".
- In Settings, if you pick another file: "That libSceAmpr.sprx does not read zstd: it is not the one of
  ampr-emu-ng. Choose another."
- On the command line: `warning: the fakelib/libSceAmpr.sprx runtime does not seem to read zstd packs`.

What to do:
1. In **Settings**, press **Use the built-in one**. If Settings shows no built-in one, download
   `libSceAmpr.sprx` from the [ampr-emu-ng Releases](https://github.com/DeLFuS77/ampr-emu-ng/releases)
   and choose it there.
2. Compress the game again.
3. If you no longer have the dump, convert the `.p5z` to "Original dump" to get it
   back.

### A `.p5z` without TITLE_ID

What you see: "its param.json does not give the ID of the game (TITLE_ID)" in the window, or
`warning: sce_sys/param.json gives no TITLE_ID for the game (titleId)` on the command line.

What to do: check that the dump is complete and that its `sce_sys/param.json` has the `titleId`.

### "maxpack-core of another version" or "maxpack-core missing"

What you see: the window does not let you start any job.

What to do: put next to MaxPack the `maxpack-core` that came with it. The easiest way is to reinstall
MaxPack or to unzip the whole portable zip again.

### An add or an update that stopped

If the power went or MaxPack crashed while it added DLC to a `.p5z` or updated one, the `.p5z` is
longer than it was and a file `<name>.p5z.maxpack-append` is next to it. Do not delete that file: the
next time MaxPack reads the `.p5z` (the window lists it, or any command opens it) it cuts the `.p5z`
back to what it was, deletes that file and says so. Until then, MaxPack reads the `.p5z` as it was.
If the add or the update had ended and only that file was left, MaxPack keeps the `.p5z` as it grew and
deletes the file.

Do not rename or move the `.p5z` (or that file) before MaxPack has opened it once: the file is found by
the `.p5z`'s name, and a `.p5z` under another name is read as it is, with the half-written end that
makes it fail to open. Give it back its name, or put the file next to it with the new name followed by
`.maxpack-append`.

If that file cannot be read (another program has it open, a USB drive that is waking up), MaxPack
leaves it and the `.p5z` as they are: an add, an update or a compact stops saying so, and other commands
warn. Try again once the file can be read.

### "Another program has this .p5z open"

Add DLC, Update the game, compact and Send need to be the only ones writing the `.p5z` (or, for Send,
that no change of it is at work). Another MaxPack changing it holds it; on Windows, so does the Explorer
while it reads it to make its cover (it opens the file itself and lets others only read it; MaxPack's cover
provider only reads what the Explorer gives it), and an antivirus while it checks it. Nothing is changed:
try again in a moment, once the Explorer has made the cover or the antivirus is done.

### Copies left by a run that did not end

If MaxPack was closed by a crash or a power cut while it worked, it left the copy it was making apart,
as `<name>.maxpack-tmp` (or an old one it was replacing, as `<name>.maxpack-old`). The next time it
opens it lists them with their size and offers to delete them; they are not games you can use.

### The originals stay

With **Delete the originals once checked**, an original stays when its new copy failed, was cancelled
or could not take its name, when its image lacks files of it (what MaxPack replaces with its own is
not in an image, and a `.p5z` keeps it: "the original stays: the .exfat lacks files of it that a .p5z
keeps"), and also when it cannot go to the recycle bin: a network folder or a USB
drive has none, and a big game may not fit in the recycle bin of its drive (on Windows it holds 5 to
10 % of the drive by default). Tick "Delete for good the ones that cannot go to the recycle bin" before
the queue starts, or choose **Delete them for good** in Settings.

### Cancelling

- **In the window,** **Pause** stops the work without losing anything, and **Resume** goes on from there
  (not after MaxPack closes). **Cancel** (or closing the window while work is running) deletes what had been
  written and leaves the destination as it was; with **Replace**, the old one stays intact. Games that
  were waiting do not start, and the ones already done stay. It can take a few seconds. If something
  cannot be deleted, the row says so, with the path: "what was half written could not be deleted".
- **On the console,** **Pause** stops an install without losing what was done. Under **Unfinished
  installs**, **Resume** goes on and **Discard** deletes what was copied.
- **On the command line,** `--control stdin` lets you cancel with the line `cancel`. The engine deletes
  what it was writing and exits with code 130. The lines `pause` and `resume` stop the work at its next
  batch and go on from there.

### "N files of its file list are missing"

The dump carries a list of its files (`sce_sys/playgo-hash-table.dat`) and some of them are not in it: the dump, or its copy to the PC, did not finish. MaxPack compresses it all the
same, and what it makes lacks them too. What to do: dump the game again, or copy it again from the
console, and check it in Details before compressing. The list has no names, so MaxPack cannot say
which files they are. See [Whether a dump is complete](#whether-a-dump-is-complete).

### "N files the dump tool wrote are missing" or "not the size the dump tool wrote"

The dump has no PlayGo list of its files, which is normal, so MaxPack checked it against the list its dump
tool wrote (`ampr_emu.index`), and the copy lacks some of those files, or has some of another size: the
copy from the console to the PC, or between drives, did not finish or was damaged. MaxPack compresses it
all the same, and what it makes lacks them too. What to do: copy the dump again from the console, or
from where it was whole, and check it in Details. See
[Whether a dump is complete](#whether-a-dump-is-complete).

### Other window warnings

- "the destination is the game itself, or inside it: choose another destination".
- "another game of the list goes to the same place": two games with the same ID going to the same
  destination.
- "the destination is gone (was the USB taken out?)".
- "the new one failed its verification and was deleted": try again and, if it happens again, try
  another destination.

The full list is in [pc-window.md](pc-window.md#6-warnings).

## 8. What is tested and what is missing

### Tested on a real PS5

24 Nov 2026, one PS5 on firmware 13.60 ([test-on-ps5.md](test-on-ps5.md)). Games are identified by letters,
not by name:
- **Playing a `.p5z` as it is**, with MaxPack for the console and its ampr-emu-ng, with three games:
  - Game A: 7.8 to 2.3 GiB (-70 %), 1 volume, internal SSD, Fakelib Full. It plays, saves and loads.
  - Game B: 69.0 to 33.2 GiB (-51 %), 9 volumes, M.2 SSD over USB-C, Full. Played without problems.
  - Game C: 124.4 to 74.1 GiB (-40 %), 19 volumes, same M.2 SSD, with only ampr-emu-ng in its `fakelib/`
    (what Fakelib Off does; set by hand during the test, then with the 1.0.0 setting). It reaches the main
    menu and opens its saves. With the dump's backport libraries it showed a black screen, and with the
    bundled PlayGo stub it stalled at the add-on check.
- **A zstd-packed folder** of game A under ShadowMountPlus 1.7beta12: it boots, saves and loads. The
  default fakelib mode ("Default (Full)") keeps the game's `libSceAmpr.sprx` and adds its backport.
- **An `.exfat` image** (1 Dec 2026, MaxPack 1.3.0-beta.1 and MaxPack for the console 1.2.0-beta.2):
  game D, a `.p5z` made into a 25.4 GB `.exfat` (with nothing compressed again), sent from the Console
  tab over Wi-Fi (23 MB/s) and checked by the console as it arrived, on the internal SSD. It plays, saves
  and loads, **Verify quickly** passes, and it stays mounted when `maxpack.elf` is sent again without a
  restart. Not tried yet: from a USB drive, or with ShadowMountPlus or Kraken Mount.
- **PS5 packages, on the same console: 6 and 7 Dec 2026, firmware 13.60, packages copied to the root of an exFAT USB
  drive and installed from Debug Settings › Game › Package Installer (MaxPack for the console closed during the
  install). With Kstuff Lite 1.11 a package installed but did not start (`sceFsMountPprPkg` 0x80020016); with
  kstuff-ng 1.04 it started. A 9.5 GB game (8.44 GB as a balanced package) installed and started. A 580.6 GB game
  (216.18 GB as a balanced package) installed on an M.2 drive in about 9 minutes; it started once
  `kernel.appSizeInGib` was removed by hand from the installed copy of its `param.json`; the engine now leaves it out
  of the package itself, and a package written that way has not been installed yet. Started that way, it played its
  opening scene smoothly. No other firmware, kstuff or game was tried
  ([pkg-image.md](pkg-image.md#what-has-been-tried)).
- **The library, launching and cleaning up** from MaxPack for the console worked with those games.
- **Saves** (9 Dec 2026, firmware 13.60 with kstuff-ng 1.04, with the code of the betas MaxPack 1.7.0-beta.2 and MaxPack for the console 1.6.0-beta.1, as their release notes list it): a copy of a whole game and its restore; a game's saves passed to the same game of another region (`PPSA07642` into `PPSA03396`), which then loaded them; a game's copies downloaded to the PC as one zip; the games' names, regions and covers; and a game's saves sent, step by step, to a second PS5 with no jailbreak and the same PlayStation account, where the game loaded them ([saves.md](saves.md#12-what-has-been-tried)).
- **Drives:** reads from the M.2 SSD took about 2 ms each. A mechanical USB hard drive was far too slow
  for a large `.p5z`.

Every game tried is in the
[compatibility list](https://github.com/DeLFuS77/maxpack-ps5/blob/main/docs/compatibility.md) of the
console repository, which identifies games only by these numbers.

- **Saves** (9 and 10 Dec 2026, firmware 13.60 with kstuff-ng 1.04, MaxPack for the console 1.6.0-beta.1's
  code and the window of 1.7.0-beta.2): copies of a whole game and their restore; the saves of a game passed to
  the same game of another region, which then loaded them (one by one, as one copy, and brought from the other
  game's page); a game's copies down to the PC as one `.zip`; the names, regions and covers of the games; and a
  save sent to a second PS5 with no jailbreak, which loaded it (step by step, before the one button existed).

### Tested on the PC

- **With real games** ([report](reports/phase1.md)): Starfall Odyssey (pack, verify and rebuild the original
  dump, with zero failures; the `ampr_emu.index` came out identical to the dump's) and
  Iron Harbor (133 GB, with files up to 72 GB; pack to `.p5z` and verify, with zero failures).
- **Images** ([source-images.md](source-images.md)): `.ffpfs` and `.ffpfsc` made by MkPFS 1.1.0 (with an
  exFAT, a UFS2 and a PFS image inside) and images from MaxPack's own generators read exactly the
  game's files and pack to the same `.p5z` as the dump folder. No `.ffpkg` made by UFS2Tool or FreeBSD's
  `newfs`/`makefs` has been tried yet, only ones that follow FreeBSD's layout, made by the generator.
  The window's tests take them as a user does (a folder with an image given to Convert, the plan, the
  queue to a `.p5z` and to a folder, the image deleted once its `.p5z` is verified, Details, Rename) with
  the real engine.
- **PS5 packages** ([source-images.md](source-images.md#ps5-packages-fpkg-pkg)): packages from
  MaxPack's own generator, which follows ProsperoPkgTool's builder (stored and Kraken-compressed, one
  with another passcode, 21 damaged ones), read exactly the files put in them and pack to the same
  `.p5z` as the folder they were made from, less what the builder changes. No package made by
  ProsperoPkgTool or another builder has been tried yet. The window's tests take one through the
  queue to a `.p5z`, and one with another passcode with and without it in Settings.
- **DLC** (`pack --dlc`): DLC from MaxPack's own generator, as packages of additional content and as
  folders, with files of their own and licenses only, go inside a test game; the `.p5z` verifies, lists
  them and unpacks to the game, its `addcontN/` folders and the `dlc_emu.ini`; up to 100 with files and
  every refusal are tried. No DLC package made by another builder has been tried yet.
- **Games packed already** (`pack` of a folder with zstd packs): packed again, a test game packed to a
  folder gives the `.p5z` of the dump byte for byte, at 1, 2 and every thread, also from an exFAT image of
  that folder and from a folder packed with another split of loose and packed files; with `--keep-packs`
  its chunks are the packs' bytes, the `.p5z` verifies and unpacks to the dump with its dates; a changed
  byte and a file missing are refused. No folder made by Dump Forge or Alembic, nor a real `.zstd`, has
  been tried yet: only ones that follow their format, made by MaxPack.
- **Games packed already with LZ4 packs:** a test game made into LZ4 packs by a test tool (several packs, 4
  KiB and 64 KiB pages, LZ4, raw and shared chunks, streaming, random-access and hot files, with and without
  the CRC file and the runtime profile, another split of loose and packed files, packed in place with its
  files kept beside the packs) gives the dump's `.p5z` byte for byte at 1 and every thread, also from an exFAT
  image of it; a damaged chunk (with the CRC file and without it), a wrong CRC, a chunk out of its pack, every
  rule of the manifest broken one at a time, files that claim the same chunks, counts over the runtime's, a
  loose copy that differs and a file missing are refused, and a cancel says so. The manifest that
  ampr-emu-ng's tests keep from drakmor's Python tools is read with its sizes and dates. The two LZ4 test
  packs ps5upload publishes, made by drakmor's `ampr_pack.py` from the same files (one with LZ4 HC, raw and
  shared chunks in one pack, the other stored in three packs), give the same `.p5z` byte for byte, and its
  files match their CRC files. No game packed by exFAT2AMPR or Dump Forge's LZ4 option has been tried yet.
- **On every change, in GitHub Actions:** the engine is built and passes its tests on Windows and Linux;
  the window is built and passes its tests on Windows, Linux and macOS; the packages are installed,
  compress a test image and are uninstalled.
- **PS5 packages MaxPack writes** (`pack --pkg`): read back by MaxPack's own reader, file by file, at every level.
- **Repair data:** the tests pack a test image to a `.p5z` with 5 % of repair data, damage it in several
  places, repair it and check that its bytes are the ones made; with more damage than it can repair, the
  `.p5z` stays as it was; making the set cancelled leaves nothing; a renamed `.p5z` still repairs; and the
  set of another file is never used. They run with the real `maxpack-par2` in GitHub Actions on Windows,
  Linux and macOS, and were run on Windows by hand.

### Not tested on a console yet

- **Saves**: **Add a save from someone else** (the copies it makes were only checked against the console's reader
  of copies on a PC: none was restored on a console, and no zip from another tool was tried);
  **To another console** as one button (its three steps were tried one by one); a copy made under
  another title id (Advanced options > **Other region**) sent to a second console; **Undo**; a copy uploaded
  from the PC, also from a `.zip`; and a save passed to another user.
- **The console installer** (the Install tab): it has not been tested on a real PS5.
- **DLC inside a `.p5z`** (`pack --dlc`): that a game reads a DLC with files of its own from
  `/app0/addcont0` inside a `.p5z` has not been tried on a real PS5 yet; only licenses written by hand in
  a `dlc_emu.ini`.
- **A `.p5z` that grew** (`add`, `update`): its packs need ampr-emu-ng `v0.5.1-maxpack.2` with the p5z
  rules for chunks in any order, not released yet, and MaxPack for the console with it; neither has
  played one on a real PS5. On the PC it is tested end to end: a grown `.p5z` decompresses bit for bit
  and verifies, an update gives the files (and, compacted, the bytes) of packing the new dump, and an
  append cut short at each of its steps leaves the `.p5z` exactly as it was.
- **An `.exfat` made by MaxPack:** mounting it with ShadowMountPlus, Kraken Mount or MaxPack for the
  console, playing it, and sending it to a console (`send` of an `.exfat`) have not been tried on a real
  PS5. On the PC the window makes, verifies, unpacks, converts and sends one with the real engine (the
  console's side against a stand-in of its routes), and CI checks every test image with `fsck.exfat`.
- **An `.ffpkg` made by MaxPack:** mounting it with ShadowMountPlus, Kraken Mount or MaxPack for the console,
  playing it, and sending it to a console (`send` of an `.ffpkg`) have not been tried on a real PS5. On the
  PC the engine makes it, reads it back, verifies it, unpacks it and converts it to and from a `.p5z` and an
  `.exfat`, and its tests check it against the layout FreeBSD's `newfs` gives. The CI check that runs
  `fsck_ffs` and a read-only kernel mount in a FreeBSD VM is written but has not run yet. In the window, it is
  made, read back, verified, repaired, unpacked, converted and sent as an `.exfat` is, against the real engine. A MaxPack for the
  console before 1.3.0 takes no `.ffpkg` ([`send`](#send-a-p5z-or-an-image-to-the-console) says so).
- **An `.ffpfs` or `.ffpfsc` made by MaxPack:** mounting it with ShadowMountPlus or MaxPack for the console,
  playing it, and sending it to a console (`send` of either) have not been tried on a real PS5. On the PC the
  engine makes them, reads them back, verifies and unpacks them and converts an `.ffpfs` to and from a `.p5z`, an
  `.exfat` and an `.ffpkg`, and CI checks each test image with MkPFS 1.1.0 and an independent reader
  ([pfs-image.md](pfs-image.md#what-the-ci-checks)). In the window, they are made, read back, verified,
  repaired, unpacked and sent as an `.exfat` is, against the real engine. A MaxPack for the console before 1.4.0
  takes neither ([`send`](#send-a-p5z-or-an-image-to-the-console) says so).
- **Sending a `.p5z` to the console** (`maxpack send`, Send to the console): tested against a stand-in of
  the console's routes (start, a connection cut in the middle, going on from what the console has, every
  refusal, a verify that fails), and the quick verify against copies with a byte changed in a volume, a
  volume header and a loose file; not yet against MaxPack for the console on a real PS5.
- **Saves** (beta): the actions on several games at once and the History (tried only against a console that stands in), **To another console** as one button, a backup made under another title id (**Other region**) and sent to another console, a copy uploaded from the PC, a save passed to another user, **Undo**, a PS4 save moved to another region's game, a console with another PlayStation account, and the fix for the hang after playing a game installed from a `.pkg` on MaxPack for the console 1.6.0-beta.1 itself ([saves.md](saves.md#12-what-has-been-tried)).
- A side-by-side timing of a `.p5z` against a packed folder, and more games, firmwares and drives.
- The Windows installer with a double click and the on-screen wizard. If something does not work, use
  the portable zip and report it.

The list of console tests still pending is in
[`docs/console-tests.md`](https://github.com/DeLFuS77/maxpack-ps5/blob/main/docs/console-tests.md) and the games
already tested are in
[`docs/compatibility.md`](https://github.com/DeLFuS77/maxpack-ps5/blob/main/docs/compatibility.md),
both in the MaxPack for the console repository.

### How to report a result

1. On the MaxPack page, open the game's sheet and press **Copy report**. It includes the row ready for
   the compatibility list.
2. Open an issue in the matching repository: PC in
   [DeLFuS77/maxpack](https://github.com/DeLFuS77/maxpack/issues), console in
   [DeLFuS77/maxpack-ps5](https://github.com/DeLFuS77/maxpack-ps5/issues) and the runtime in
   [DeLFuS77/ampr-emu-ng](https://github.com/DeLFuS77/ampr-emu-ng/issues). You can write in English or
   Spanish.
3. Paste the report and say whether it worked, with your firmware, drive and Fakelib mode. You do not
   need to name the game.

Report what works too: it helps fill the compatibility list.

## 9. Licences and credits

**MaxPack** is free software under the GPL-3.0-or-later licence ([LICENSE](../LICENSE)), by DeLFuS77,
and comes with no warranty. Its three pieces (PC, console and ampr-emu-ng) are GPL-3.0. The window is
based on [NXPress](https://github.com/DeLFuS77/NXPress), by the same author.

**What is inside MaxPack for the PC:**
- [zstd](https://github.com/facebook/zstd) 1.5.6 (Meta): BSD or GPLv2, your choice.
- [zlib](https://github.com/madler/zlib) 1.3.1 (Jean-loup Gailly and Mark Adler): zlib licence.
- [ProsperoPkgTool](https://github.com/pearlxcore/ProsperoPkgTool), by pearlxcore (MIT): the engine's
  reading of PS5 debug packages and its Kraken decoder are ported from it, with
  [Alembic](https://github.com/fthdgn-gh/Alembic) (GPL-3.0-or-later), which ports the same, as a second
  reading.
- [ps5upload](https://github.com/phantomptr/ps5upload), by phantomptr (GPL-3.0-or-later): the package writer
  of `pack --pkg` (the layout, the writers, PlayGo and the Kraken encoder) is ported from its
  `ps5upload-fpkg`, and its encoder is written from [powzix/ooz](https://github.com/powzix/ooz) (GPL-3.0-or-later,
  Copyright (C) 2016, Powzix). The public RSA moduli it wraps keys under are those of the Prospero publishing
  tools as [LibProsperoPKG](https://github.com/drakmor/LibProsperoPKG) (GPL-3.0) publishes them
  ([THIRD_PARTY_NOTICES](../THIRD_PARTY_NOTICES)).
- [ampr-emu-ng](https://github.com/DeLFuS77/ampr-emu-ng) `v0.5.1-maxpack.2` (GPL-3.0-or-later): the
  `libSceAmpr.sprx` that the window puts in `fakelib/`, MaxPack's own copy of quer3q's ampr-emu-ng with
  the `.p5z` mode.
- The window, in Go: [Wails](https://github.com/wailsapp/wails) v2 (MIT); on Windows, go-webview2
  (MIT), go-ole (MIT) and go-toast (MIT or Unlicense); on Linux, godbus (BSD); golang.org/x/net, x/sys
  and x/text (BSD); and other small libraries under MIT, BSD or Apache-2.0 licences. The list with
  versions is in [gui/go.mod](../gui/go.mod).
- [PlayStation-Titles](https://github.com/andshrew/PlayStation-Titles), by andshrew (MIT): the table of PS5 and
  PS4 title ids of the Saves section (the name, the region and the game each one is) is made from it.
- [SQLite for Go](https://gitlab.com/cznic/sqlite) (BSD): it writes the database a transfer to another console
  carries.
- The window's page is shown with the system's web view (WebView2, WebKitGTK or WebKit), which is not
  inside MaxPack.

**What is inside MaxPack for the console** (full notices in `THIRD_PARTY_NOTICES` of
[maxpack-ps5](https://github.com/DeLFuS77/maxpack-ps5)):
- [Kraken Mount](https://github.com/quer3q/kraken-mount), by quer3q (GPL-3.0-or-later): the base of
  MaxPack for the console, which keeps its history and its licence.
- [ampr-emu-ng](https://github.com/DeLFuS77/ampr-emu-ng): the runtime. It is its own copy of
  [ampr-emu-ng](https://github.com/quer3q/ampr-emu-ng), by quer3q, which in turn is a fork of
  [ampr_emu](https://github.com/drakmor/ampr_emu), by drakmor (GPL-3.0). The one included is
  `v0.5.1-maxpack.2`: quer3q's v0.5.1 with the `.p5z` mode.
- [dlc_emu](https://github.com/drakmor/dlc_emu) and [pgo_stub](https://github.com/drakmor/pgo_stub), by
  drakmor: the DLC and PlayGo emulators.
- [ShadowMountPlus](https://github.com/drakmor/ShadowMountPlus), by drakmor (GPL-3.0): the home screen
  registration, the `fakelib` layer and the backports come from there.
- [PS5 Dump Forge](https://github.com/quer3q/ps5-dump-forge), by quer3q (GPL-3.0): its Kraken decoder,
  and the same zstd packs that MaxPack writes.
- [ps5-payload-sdk](https://github.com/ps5-payload-dev/sdk) (GPL-3.0),
  [zstd](https://github.com/facebook/zstd), [zlib](https://zlib.net) and
  [SQLite](https://www.sqlite.org).

[ampr_emu](https://github.com/drakmor/ampr_emu) is also where the `ampr_emu.index` index format comes
from, which MaxPack generates for each game. The hash of the PS5 flat path table and the layout of
`playgo-hash-table.dat`, with which MaxPack tells whether a dump is complete, are adapted from
[ProsperoPkgTool](https://github.com/pearlxcore/ProsperoPkgTool), by pearlxcore (MIT). MaxPack's package writer
(`pack --pkg`) ports [ps5upload](https://github.com/phantomptr/ps5upload), by phantomptr (GPL-3.0-or-later); see
[THIRD_PARTY_NOTICES](../THIRD_PARTY_NOTICES).

MaxPack is not affiliated with or endorsed by Sony Interactive Entertainment. It is for compressing
your own game dumps and homebrew; no game content is included or distributed with it. The full legal
notice is in [section 10](#10-legal-and-disclaimer).

## 10. Legal and disclaimer

> [!IMPORTANT]
> MaxPack is for backups of games you own. Piracy is not supported.

- **Your own games only.** MaxPack (the PC app, MaxPack for the console and MaxPack's copy of
  ampr-emu-ng) is meant for backups of games you own, dumped from your own console, and for homebrew.
- **No content included.** It includes and distributes no games, firmware, secret or private keys or other
  copyrighted content, and it does not help you obtain any.
- **No circumvention.** It does not bypass, remove or weaken encryption, keys or DRM, and it carries
  no secret key: to write a package it uses only Sony's public RSA moduli, it decrypts nothing, makes no
  licence and breaks no protection (a package carries the game's own licence, and a game without one is refused). It compresses, stores and serves the files of a dump. The only encryption it reads
  is that of a debug package (FPKG), the kind homebrew tools make from a dump, with the passcode its
  maker chose: the keys come from the package's own content ID and that passcode, as the tool that
  made it derives them. Retail packages are refused.
- **Piracy is not supported.** Issues, reports and questions about pirated content will not be
  answered.
- **No warranty.** It is free software provided "as is", without warranty of any kind, under the GNU
  General Public License v3.0 or later (see its sections 15 and 16). You use it at your own risk.
- **No liability.** The authors and contributors are not responsible for data loss, lost or damaged
  saves, damage to your console or your storage, bans of accounts or consoles, or any other problem
  that comes from using it. Keep your original dumps and back up your saves.
- **Not affiliated.** MaxPack is not affiliated with, endorsed or sponsored by Sony Interactive
  Entertainment. "PlayStation" and "PS5" are trademarks of their respective owners, as are any other
  names mentioned.

## More documentation

- [pc-window.md](pc-window.md): the PC window, with screenshots.
- [saves.md](saves.md): the Saves section (beta), step by step: copies, restore, another region, another console.
- [test-on-ps5.md](test-on-ps5.md): trying a packed game by hand on the console.
- [p5z-format.md](p5z-format.md): the `.p5z` format.
- [analyze-report.md](analyze-report.md): how to read the `analyze` report.
- [design/maxpack.md](design/maxpack.md): the full design.
- [README](../README.md): download, quick start and building MaxPack.
- [MaxPack for the console](https://github.com/DeLFuS77/maxpack-ps5) and its
  [DESIGN.md](https://github.com/DeLFuS77/maxpack-ps5/blob/main/DESIGN.md).
- [ampr-emu-ng and the p5z mode](https://github.com/DeLFuS77/ampr-emu-ng/blob/main/docs/p5z-mode.md).
