<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
# The MaxPack window for the PC

MaxPack has a window for Windows, macOS and Linux. It does the same as the command line
(`maxpack pack`, `unpack`, `verify` and `info`), without typing commands: you drop the games, choose
what each one becomes and press **Convert**.

![The window with the light theme](img/window-light.jpg)

![The window with the dark theme](img/window-dark.jpg)

## 1. Download and open

The releases are in **Releases** at https://github.com/DeLFuS77/maxpack/releases. Download the package
for your system (the installer or the portable zip on Windows, the `.dmg` or the `.tar.gz` on macOS,
the `.tar.gz` on Linux) and, if you want to check it, compare its SHA-256 with the one in
`SHA256SUMS`, on the same page. Every package carries `LICENSE` and `THIRD_PARTY_NOTICES` (the
licences of the third-party software they include).

Then follow the steps for your system.

**Windows**
- `maxpack-windows-x64-setup.exe` is the installer. It installs MaxPack in your user folder, without
  administrator rights, with a shortcut, and you uninstall it from "Installed apps". A page of its own
  offers MaxPack's places in the Windows Explorer (the right-click menu, Send to and opening `.p5z`
  files, with their covers as thumbnails), each off until you tick it: see
  [Windows Explorer](#windows-explorer). The uninstaller takes them all away.
- `maxpack-windows-x64-portable.zip` is the portable version: unzip it anywhere and open
  `MaxPack.exe`. It has a `settings` folder next to it, and while that is there MaxPack keeps all its
  data (settings, window size and position) in it and nothing in your user profile. It is handy for a
  USB drive. It writes nothing in Windows: no notifications and no places in the Explorer (so no
  covers on `.p5z` files either).
- `MaxPack.exe` and `maxpack-core.exe` must stay together. The window uses `maxpack-core.exe` to do
  its work, and if it is missing the window tells you what is missing. If the one there is of another
  version (an old one that does not do everything the window needs), the window says "maxpack-core of
  another version" and does not let you start: put next to MaxPack the `maxpack-core` that came with
  it.

> Neither the installer nor `MaxPack.exe` is signed: Windows SmartScreen will warn you the first time
> ("Windows protected your PC"). Press **More info** and **Run anyway**.

> The Windows installer is checked automatically on every build (silent install with its places in the
> Explorer, an update while the covers' DLL is in use, compress a test image and uninstall), but it has
> not been tested by hand yet with a double click and the on-screen wizard. If something does not work,
> use the portable zip and report it. The covers are checked by a test that loads their DLL as the
> Explorer does, and on Linux by running the thumbnailer's command; not yet by hand in a file manager.

**macOS**
- Open the `.dmg` and drag `MaxPack.app` to Applications. The `.tar.gz` carries the same app.
- The app is not notarized. The first time, open it with a right click, **Open**. On macOS 15 or
  later, if that does not work, try to open it once, then in System Settings, Privacy & Security,
  press **Open Anyway**.
- The Apple silicon and Intel versions are different: choose the one for your Mac.

**Linux**
- Unpack the `.tar.gz` and run `sh install.sh`. It puts MaxPack in the applications menu, with its
  icon, and `maxpack` in `~/.local/bin`; and, in `~/.local/share`, the type of `.p5z` files and a
  freedesktop thumbnailer, which gives each `.p5z` its game's cover (its `sce_sys/icon0.png`, which
  `maxpack-core icon` takes out). `sh install.sh --uninstall` removes it all.
- Where the covers show: in file managers that run `.thumbnailer` files outside a sandbox, such as
  Thunar (through Tumbler); other file managers may show them too. **GNOME Files** runs thumbnailers in
  a sandbox that cannot see `~/.local`, where this install puts the engine, so it shows no covers, and
  **KDE Dolphin** does not use `.thumbnailer` files. A file manager that tried a `.p5z` before may
  remember that it failed (in `~/.cache/thumbnails/fail`): deleting that folder lets it try again.
- It needs GTK 3 and WebKitGTK 4.1, which almost every desktop has.

On all three systems, opening MaxPack with games or folders (dragging them to the icon, Send to, the
right-click menu or a double click on a `.p5z` on Windows, the Finder, or the command line) adds them to
the window that is already open, which comes to the front: there is only one. With none open, the window
opens with them. Folders, images (`.exfat`, `.ffpkg`, `.ffpfs`, `.ffpfsc`), PS5 packages (`.pkg`) and
`.p5z` files all go to **Convert**, unless the right-click menu asked for another section; only a double
click on a `.p5z` (**Open with MaxPack**) opens **Details**. Files dropped on **Verify**, **Details** or
**Rename** stay there, an image MaxPack made too; on any other section they go to Convert. A menu an
older MaxPack wrote (its entries said Compress) opens Convert as well. With command-line options
(`MaxPack pack ...`, `MaxPack --version`) it behaves like `maxpack`, as always.

## 2. Convert

Convert takes any game the window reads, a dump folder, an image, a PS5 package or a `.p5z`,
and says in each row what it is (**From**) and what it becomes (**To**). **Convert all to**,
in the side panel, sets every row at once; the **To** of a row can still be changed by hand. Pairs that
used to be in two sections (packing a dump, unpacking a `.p5z`, turning a `.p5z` into an image) are one
queue now, each row run as its own pair.

| From | To (in this order) |
|---|---|
| A dump folder, or an image MaxPack reads (`.zstd`) | **.exfat**, **.p5z**, **.ffpkg**, **.ffpfs**, **.ffpfsc**, **.pkg**, **Folder for the PS5** |
| A package (`.pkg`), another tool's or MaxPack's | **.exfat**, **.p5z**, **.ffpkg**, **.ffpfs**, **.ffpfsc**, **Folder for the PS5**, never its own format |
| An `.exfat` another tool made | **.exfat**, **.p5z**, **.ffpkg**, **.ffpfs**, **.ffpfsc**, **.pkg**, **Folder for the PS5** |
| An `.ffpkg`, `.ffpfs` or `.ffpfsc` another tool made | **.exfat**, **.p5z**, **.ffpkg**, **.ffpfs**, **.ffpfsc**, **.pkg**, **Folder for the PS5**, but never its own format |
| An `.exfat` MaxPack made | **.p5z**, **.ffpkg** and **.ffpfs** (its packs copied, nothing compressed again), **.ffpfsc**, **.pkg**, **Folder for the PS5**, **Original dump** (it is an `.exfat` already) |
| An `.ffpkg` MaxPack made | **.exfat** and **.ffpfs** (its packs copied, nothing compressed again), **.p5z**, **.ffpfsc**, **.pkg**, **Folder for the PS5**, **Original dump** (it is an `.ffpkg` already) |
| An `.ffpfs` MaxPack made | **.exfat** and **.ffpkg** (its packs copied, nothing compressed again), **.p5z**, **.ffpfsc**, **.pkg**, **Folder for the PS5**, **Original dump** (it is an `.ffpfs` already) |
| An `.ffpfsc` MaxPack made | **.exfat**, **.p5z**, **.ffpkg**, **.ffpfs**, **.pkg**, **Folder for the PS5** (each made from the game's files it holds), **Original dump** (it is an `.ffpfsc` already) |
| A `.p5z` | **.exfat**, **.ffpkg** and **.ffpfs** (its packs copied, nothing compressed again), **.ffpfsc**, **.pkg**, **Folder for the PS5**, **Original dump** |
| A DLC | **Inside its game** (see [DLC](#dlc)); a row that has nowhere to go says "Nothing to convert it to" and stays out of the queue |

**.ffpkg**, **.ffpfs**, **.ffpfsc** and **.pkg** each show only when the engine (`maxpack-core`) writes it: with an
older one that format is not in the table, and every image of it is taken as another tool's. **.ffpfsc** is not
offered for a MaxPack image whose dump is not whole in it (the files MaxPack replaced with its own are only in the
`.p5z`, see [To: .ffpfsc](#to-ffpfsc)). **.pkg** is: when what the image lacks is only its dump's own `ampr_emu.index`
and AMPR runtime, which a package leaves out anyway; a MaxPack image that lacks any other file of its dump is not
offered **.pkg** either (see [To: .pkg](#to-pkg)). An image another tool made has no **Original dump**: it has nothing
of MaxPack's to check it against and is never unpacked.

- **The default of a row** is the **Convert all to** chosen when it is read, if the row has that
  destination, else the first of its list (the order of the table). **Convert all to** starts at the last
  **.exfat image**, **.p5z**, **.ffpkg image**, **.ffpfs**, **.ffpfsc**, **.pkg** or **Folder for the PS5** you chose, which
  Settings keeps (the first time, **.exfat**).
- **Convert all to** sets the **To** of every row that has it. The rows that cannot become it keep what
  they had and each says so ("It cannot become .p5z: it stays .exfat."), with one notice counting them;
  a **To** you change by hand takes that note away. **Original dump** is set for the rows but is not
  kept in Settings: the choice that is kept, and the watched folder's, is the last of the others.
- A row's **To** is locked from the moment the queue is planned until it ends, and on a row done; on a
  row that failed or was cancelled, changing it starts the row again.
- The side panel has a block for each thing a pair may use, and each applies only to the rows whose pair
  uses it: **Convert all to**, the compression **level**, **Games packed already**, the **Destination**
  (its hint follows **Convert all to**), **Delete the originals once checked**, **Add repair data** and
  ampr-emu-ng. Level, games packed already and repair data are for the rows that pack (a row To `.ffpfsc` or `.pkg`
  takes no level and no packs; repair data only for a `.p5z` or an image made here: a folder, an original dump and a
  conversion between a `.p5z`, an `.exfat`, an `.ffpkg` and an `.ffpfs` get none).
- The explanation of each choice and option (the cards of **Convert all to** and **Games packed already**, the hints of
  the side panel and of Settings) is behind a small ⓘ after its name: rest the pointer on the name, tap it, or reach
  its control with the keyboard, and it shows in a popup. Warnings, what says a state (the deletion of the originals,
  levels 20 to 22, why there is no repair data), paths and the notes of Settings that read as a whole (the fields of
  a file name, the Explorer, the internet, the licence) stay in sight.
- **Estimate**, the automatic estimate of a compressed file, its warning and **Compare levels** are
  asked per row, by the row's **To**: a row that packs to an `.exfat`, an `.ffpkg` or a `.p5z` is estimated for that,
  one To `.ffpfs` as To `.exfat`, and one that does not pack (a `.p5z` or an image converted or unpacked, a folder) is not
  estimated and has no warning. A row To `.ffpfsc` is not estimated either ("an .ffpfsc is compressed with zlib,
  which the estimate does not measure") and has no **Compare levels**; nor does a row To `.pkg` ("a .pkg is
  compressed with Kraken, which the estimate does not measure"). Changing a row's **To** asks again.
- **Delete the originals once checked** is for the pairs that pack only (a game packed to `.exfat`,
  `.ffpkg`, `.ffpfs`, `.ffpfsc`, `.pkg`, `.p5z` or folder). A `.p5z` or an image converted or unpacked, and a `.p5z` made
  into an `.ffpfsc` or a `.pkg`, are never touched, whatever was ticked. The original of a game made into a `.pkg` stays
  too when the package leaves out files of it, and its row says so ("the original stays: the package leaves out files
  of it").

How to use it:

1. Drop games or folders here, or use **Add files** and **Add folder**. PS5 dump folders, images and
   packages are fine (see [Images](#images)). **Add folder** takes several folders at once (on Linux, when `zenity`
   is there; else one at a time), and each one can be a game or a folder with games right below it;
   several dropped at once are each taken the same way. Each game shows its title, ID, version and size.
   A game packed already with zstd packs (a folder made by Dump Forge, Alembic or MaxPack, or an image
   with one, such as a `.zstd`) shows "already packed (zstd, level 5)", one with LZ4 packs (drakmor's
   ampr_emu, exFAT2AMPR, Dump Forge's LZ4 option) "already packed (LZ4)", and both are compressed from the
   files they were made of (see [Games packed already](#games-packed-already)).
   A game's DLC can come along (see [DLC](#dlc) below).
2. Check **From** and **To** of each row, or choose **Convert all to**: **.exfat**,
   **.p5z**, **.ffpkg**, **.ffpfs**, **.ffpfsc**, **Folder for the PS5** or **Original dump** (see
   [To: .exfat](#to-exfat) and the six after it, below).
3. For the rows that pack, choose the compression **level**, 1 to 22 (19 by default), or one of the shortcuts **Light**,
   **Medium** and **Maximum**. 20 to 22 use a lot of memory and take much longer to gain little.
   **Compare the levels on this PC** (under the level, for the first game of the list) or **Compare
   levels** (under each game) shows what each level gives that game here (see below).
4. Choose the **Destination** and press **Convert**. Each game is verified when it finishes. If you
   want to know first what the games that pack would give, press **Estimate**, beside it (see below).
5. If you want, tick **Delete the originals once checked** (see below). Only for the games that pack.
6. If you want, tick **Add repair data** and choose **1 %**, **5 %** or **10 %** (see below). Only for a
   game made into a `.p5z` or an image here: for a folder, an original dump or a conversion
   between them it is off, and says why.

**Compare the levels on this PC.** A card compresses a sample of the game (2 % of what is packed, at
least 1 GiB, read once) at levels 3, 9, 15 and 19, with the same code and the same threads as Convert,
and fills a table as each level is measured: the level, the size of what
the row's **To** makes (the `.p5z`; the folder; or, for the `.exfat`, the folder's figures plus the room the
image takes, under the head `.exfat` or `.ffpkg`), what it saves and how long compressing the whole game takes on
this PC. The level in use is highlighted, and **Use** on a row sets that level once all are measured.
Nothing is written. **Cancel**, Escape or closing the card stops it; nothing else starts meanwhile. The
sizes are estimates from the sample; the times assume the game is read about as fast as its sample was,
so a game on a hard drive may compress faster than they say. It is `maxpack analyze --levels` (see
the [guide](guide.md#analyze---levels-compare-the-levels-on-this-pc)).

**Estimate.** The **Estimate** button, beside **Start**, compresses a sample of each game of the list at
the level chosen (the same sample, and the threads of Settings, as **Compare levels**; nothing is
written) and each row says what its **To** would give: "About 6.9 GB → 5.1 GB (26% smaller), about 4
min", or "About 6.9 GB → 7.0 GB: no smaller". The time is the packing alone. What it found is kept for
that level and that **To**, so asking again is quick, and another level or another **To**
is asked anew. While it runs the button says **Stop estimating**, and a queue that starts stops it. A
row it cannot estimate says why. A row whose **To** is a folder, or that does not pack, is not
estimated and says nothing.

**A file that is compressed already.** A PS5 package (`.pkg`), a PFS container (`.ffpfsc`) or an image
with compressed files may give an `.exfat`, an `.ffpkg`, an `.ffpfs` or a `.p5z` as big as the file, or bigger: compressing it
again gains nothing. As such a file is added, MaxPack estimates it by itself
(below the other programs, with half the threads and 4 at most), and a row whose result would be no
smaller than its file (within 2 %) says so before **Start**: "This file is already compressed: MaxPack's
.exfat would be about the same size or bigger (…). You can keep it as it is." It is a warning only:
nothing is blocked, and **Start** compresses it if you want. A row that does not pack has none.

**A game packed already** with zstd packs (an `.exfat` or an `.ffpkg` MaxPack or another tool made, a folder of Dump
Forge or Alembic) is never sampled: the engine estimates no game packed already. With **Keep their packs**
chosen, its row says at once, and **Estimate** says the same: "Already packed: MaxPack keeps its packs as
they are, so the .exfat would take about the same (…)", with what its file or folder takes. It is a warning
only, as above, and with a **To** of a folder it says nothing. Compressed again, there is no warning,
and **Estimate** says "Already packed: it will be packed again at level 19; its size cannot be estimated
beforehand."

**Complete dumps.** A dump that carries a list of its files (`sce_sys/playgo-hash-table.dat`) is
checked against it as it is added: one that lacks some shows "3 files of its file list are missing" on
its row, before anything starts. It is compressed all the
same, and what is made lacks them too: dump it again if you can. Details says more (below). What dump
tools leave behind (a `decrypted/` folder, `.auth_info` files) is left out of what is made, when the
list proves it is not the game's; **Leave out what dump tools leave behind**, in Settings, keeps it.
Most dumps do not carry that list, but most carry the one their dump tool wrote (`ampr_emu.index`):
then the copy is checked against it, and a copy that lacks files the dump tool wrote, or has them of
another size, says so ("2 files the dump tool wrote are missing"), and one that has them all says "All
95 files the dump tool wrote are there". A dump without `playgo-hash-table.dat` is normal: both lists
weigh the same, and neither proves more than what it lists (whatever builds a package remakes the
PlayGo one from the files it packs). Nothing is left out because of the dump tool's list. See
[the guide](guide.md#whether-a-dump-is-complete).

Before anything starts, MaxPack adds up what the games may take on each drive (each one at most its
original size, the game's and not its image's, with its repair data when it gets some; an `.exfat` takes
what is made plus the free room the image keeps, 0.5 % of it, 64 to 512 MiB, a little for its FAT, and
64 KiB for each file of the game, the most the end of a file can leave unused in the image, for 4096 files
at most; an `.ffpfs` the same; an `.ffpfsc` at most the game, 128 KiB for each of its files, one 8192th of the
game and 1 MiB, an upper bound for a game that does not compress)
and, if the queue
may not fit, says so with the numbers: "up to 322.4 GB needed, 118.2 GB free". You can choose another
destination or **Start anyway**: a game that fills its drive fails, and its original stays as it was.

While a queue runs, games you add to the same section join it, each with its own **To**: they show as
**Queued**, are done after the others, and count in the progress, the time left and the summary at the end.
The **✕** of a game that has not started takes it out of the queue and out of the list. The [menu on each row](#the-menu-on-each-row) can also skip the game at work or take one out of the queue only. Games added to another section wait
there, as before.

**Every output is written apart.** The new image, `.p5z` or folder is written with `.maxpack-tmp`
after its name (`<name>.exfat.maxpack-tmp`), hidden on Windows, and verified there; only then does it take its name. Something that came to that name
meanwhile is never replaced: the game says so and the new copy goes. If MaxPack is closed by a crash or
a power cut in the middle, the next time it opens it offers to delete what was left apart, with its
size; **Not now** asks again the next time.

**Delete the originals once checked** (off by default; Settings has the default, and the box next to
Convert the choice for this run): each original (the dump folder, or the image) goes to the recycle bin
(the Recycle Bin of Windows, the Trash of macOS, the trash of Linux), or for good if Settings says so,
only once its new copy is made, verified and in its place. Only for a game packed to an image, a `.p5z` or a
folder: never a `.p5z` converted, unpacked or made into an `.ffpfsc`, an image converted or unpacked or a game
verified, and never when anything failed or was cancelled.
- Before the queue starts, MaxPack lists the originals that go, with their size, when one of them is a
  folder or cannot go to the recycle bin. **Keep the originals** starts the queue without deleting any.
- Some drives have no recycle bin (network folders, USB drives), and a game can be bigger than the
  recycle bin of its drive holds (on Windows it is 5 to 10 % of the drive by default). Those are
  kept, unless you tick "Delete for good the ones that cannot go to the recycle bin".
- An `.exfat` does not keep every file of a dump: the ones MaxPack replaces with its own (the dump
  tool's `ampr_emu.index`, a `fakelib/libSceAmpr.sprx` of the dump) are not in it, and a `.p5z` keeps
  them. When the image lacks files of its original, the original is never deleted, whatever was ticked,
  and its row says why ("the original stays: the .exfat lacks files of it that a .p5z keeps"); the same
  when the check does not say plainly how many files it lacks.
- Each game says what became of its original, the summary at the end tells how much went to the
  recycle bin (its space comes back once it is emptied), and the log of the window (`maxpack.log`, in
  its settings folder; Settings shows where) keeps every original removed.

**Add repair data** (off by default; Settings has the default and keeps the share; 5 % the first time)
gives each `.p5z` or image a standard PAR2 set next to it, so a damaged one can be repaired back to
the exact bytes it was made with (see [Repair data](#5-repair-data)). Once the `.p5z` is made, verified and in its
place, its bar gets a third step, **Repair data**, with its progress; Cancel stops it too. If making it
fails or is cancelled, the game is still done (its `.p5z` is good), its row says why, and no part of the
set is left: `maxpack-par2` makes it in `<name>.p5z.maxpack-par2`, and its files take their names next to
the `.p5z` only once they are all made. Each `.p5z` done says what its set takes ("7.8 GB → 3.3 GB ·
repair data 168.4 MB"), and the card at the end counts the repair data made and the games left without
it. A new `.p5z` that replaces an old one of the same name takes the old one's set away with it. All of
this goes the same for an `.exfat` (`<name>.exfat.par2`), an `.ffpkg` (`<name>.ffpkg.par2`), an `.ffpfs` and an
`.ffpfsc`.

![MaxPack compressing, with the progress of each game](img/window-working.jpg)

While there is work, the PC does not go to sleep. Progress also shows on the taskbar (Windows) or in
the Dock (macOS). When it ends while MaxPack is not in front, the system notifies you, with its sound
(Settings › While working › **Sound and notice at the end**, on by default); in front, the end card says
it. The portable version of Windows does not notify: to send notifications it would have to register in
the Windows registry, and the portable one writes nothing there, so it plays a short sound of its own
instead (as on Linux, whose notices make none).

**Pause** (next to **Cancel**, in Convert and Verify) frees the PC for something else
without losing anything:
- the game at work stops at its next batch: each thread ends the block it has (a few MiB), then nothing
  more is read, compressed or written, so the CPU and the disk are idle; the memory it uses stays;
- nothing else starts: not the next game, nor the verification or the repair data of this one
  (`maxpack-par2`, which cannot be told to pause, is suspended);
- the bars stand still, the status says "Paused", the taskbar shows it paused (the Dock keeps its
  percentage), the watched folder is not looked at, and the PC may go to sleep meanwhile;
- **Resume** goes on from where it stopped, and what is made is the same as without the pause;
- **Cancel** while paused cancels as usual. A paused queue cannot be resumed once MaxPack closes:
  closing the window says so before it cancels it. A queue whose last game ends while it is paused has
  nothing to resume: its end card comes at once.

Low priority (Settings) is still there apart: it keeps the work going, but behind everything else.

**When done** (next to **Start**) says what the PC does once the queue ends: **Do nothing**, **Shut down**
or **Hibernate**. It can be changed while the queue runs.
- When the queue ends, a banner counts down 60 seconds, "The PC shuts down in 42 s", with **Keep it on**. While
  the end card or a question is open, the banner is shown inside it, so **Keep it on** can always be pressed.
- Changing the choice (or **Close open programs**) during the count starts it again with the new one; **Do
  nothing** keeps the PC on.
- **Keep it on**, or turning the watched folder on, keeps the PC on and sets the choice back to **Do nothing**,
  so a later short queue never shuts the PC down by surprise. Starting other work also keeps it on, and so does
  closing MaxPack.
- It does nothing after a queue you cancelled, or one where no game ran, and it is hidden while the
  watched folder is on, whose queues never really end. Games that failed do not stop it: they are in the
  end card and the log.
- **Close open programs** (only with **Shut down**, and only on Windows) closes them without saving their
  work, so a program with unsaved work cannot keep the PC on. Linux closes them anyway; macOS asks them.
- macOS asks for permission the first time MaxPack shuts it down (MaxPack asks System Events to do it).
- **Hibernate** is offered only when the PC can hibernate (Windows with hibernation on, Linux when
  `systemctl can-hibernate` says yes), so never on macOS.
- If the PC is still on a while after it was asked to shut down, or the system refused, the status line says
  so, with the reason the system gave when there is one.
- The choice is not saved: MaxPack always opens with **Do nothing**, so it never shuts the PC down by
  surprise.

Cancelling, or closing the window while work is running, stops the current game without leaving
anything half made or unverified:
- what it had written is deleted, and the destination is left as it was: without the game if it was
  not there, or empty if it was an empty folder; with **Replace**, the old one stays intact;
- `maxpack-core` finishes what it has in hand first and then deletes, so with a big game or a slow USB
  drive it can take a few seconds;
- if you close the window, `maxpack-core` is not cut off: it goes on by itself until it has deleted
  everything, even if the window is already gone;
- if something cannot be deleted (for example, a file open in another program), the row says so, with
  the path, so you can delete it yourself.

When it ends, the result shows. Its next step says what each kind of game made is for (an `.exfat`, an `.ffpkg`, an
`.ffpfs`, an `.ffpfsc`, a `.p5z` converted, a `.p5z`, a folder, an original dump), in that order. If the queue compressed and saved space, the size before squeezes down
to the size now, with a bar that shrinks, and the GB saved count up. For a game that was an image, the
size before is the image's file, so what it says is saved is what the disk gets back. Below, you see what saved the most
and what to do next. If the system asks for less motion, the final numbers show without animation.

![The result: what saved the most and what to do next](img/window-result.jpg)

### Find, filter and sort

Every section's list (Convert, Verify, Details and Rename) has its own find, filter and sort, so changing section
does not change them.

- **Find in the list** (Ctrl+F) shows only the rows whose name, title ID or path hold every word you type, in
  any order, ignoring case and accents. Esc in the box empties it. "Showing 3 of 40" says how many are shown, and
  "Nothing matches" comes with **Show all**.
- The filter beside it appears once a game has ended: **All**, **Not finished** (everything that has not ended
  yet) and each result there is (**OK**, **Error**, **Skipped**, **Cancelled**), each with its count. A row that
  could not be read counts as **Error**. A choice that has no rows left goes back to **All**.
- Hidden rows are not skipped. They stay in the list and still run, and **Start**, **Clear list** and the
  counts work on the whole list.
- **Clear list** empties the find and sets the filter back to **All**. The sort stays.
- Rows you add yourself (dropped, **Add files**, **Add folder**, sent from Details or the Explorer, or a DLC
  chosen) empty that section's find and set the filter to **All**, so you see what you added. Rows that come from
  the watched folder do not, so a find stays while it fills the list.
- Click **Game**, **Size** or **State** to sort up, again to sort down, and a third time to go back to the
  order added. A row that could not be read sorts with **Error**.
- The work follows the order you see: what you sort is what runs, first to last. That order is kept from the plan
  to **Start** and while that section's queue runs, and the headings are off then ("The order is kept while the
  queue runs"). Games added while it runs join it in the order shown. With a sort chosen, rows still being read
  are put in place once the reads stop.

### The menu on each row

Every row of a list (Convert, Verify, Details and Rename) has a menu: right-click it, or press the Menu key or
Shift+F10 with the focus on a button in the row (Tab to it; the row itself is not a Tab stop). The arrow keys, Home and End move through it,
Enter or Space runs the item, and Esc closes it and gives the focus back. An item that does not apply to that
row is left out.

- **Show in folder** opens the folder with the file selected: the output once the game is **OK**, else the game
  itself. If the file is gone it says "The file is not there any more".
- **Copy title ID** (only when the game has one), **Copy name** and **Copy path** put it on the clipboard and say
  "Copied: ...".
- **Skip this** (while that section's queue runs, on the game at work, and not while the queue is being
  cancelled) stops it as **Cancel** would and goes on to the next game, without ending the queue. A message says
  "Skipping ..." once the skip is taken; the row keeps its step until the game stops, then ends as **Skipped**,
  "Skipped by you". What was half written is taken away and the original is left untouched, as with **Cancel**.
  If the skip lands while the repair data is being written, or while a `.p5z` that got DLC or an update is being
  verified, the game stays **OK** (with its note): it was already made. A game skipped from the watched folder's
  queue is not picked up again until its file changes.
- **Take it out of the queue** (on a game still waiting in a running queue) drops it from this run and keeps it
  in the list, **Queued** no more, to run in a later one. **Remove from the list** takes it out of the list, as
  the **✕** does, and is off while the game is at work or has ended in the queue.
- **Verify only this** (in Verify, with nothing running) verifies just that game.

### Games packed already

When the list has a game packed already with zstd packs, the panel shows **Games packed already**:

- **Compress again (smaller)**, the default: its packs are read decompressed and compressed at the level
  above, by MaxPack's rules; the `.p5z` has the files and dates its dump has (byte for byte its dump's
  `.p5z` on the conditions [the guide](guide.md#a-game-packed-already) says).
- **Keep their packs (faster)**: the chunks of its packs go in as they are, checked as they are read; what
  is made keeps their level (the level above is not used for it). What MaxPack leaves loose comes out of
  the packs.

A game with LZ4 packs is always compressed again, whatever the choice: LZ4 chunks cannot go into a `.p5z`
(the choice does not show for it alone, and the report says "always compressed again").

The choice is kept for next time. Either way the other tool's runtime (`fakelib/libSceAmpr.sprx`) is left
out: for a **Folder for the PS5**, an `.exfat`, an `.ffpkg` or an `.ffpfs` it gets the ampr-emu-ng in use, as a dump
does (an `.ffpfsc` holds no runtime). The room it needs is
what its files take unpacked; what it saved is against what it took on disk. Once made, its row says "made
from a packed game, compressed again" or "made from a packed game, its packs kept (zstd level 5)". A game
whose packs are damaged, that lacks a file its list (`ampr_emu.index`, or the LZ4 packs' `ampr_assets.index`)
gives (or has one cut short), or has a file both loose and in its packs whose two copies differ, fails and
says so; nothing of it is left (the same file kept loose beside its packs is taken once). Its DLC go inside it as they go inside a dump. A DLC packed already goes inside no game: its row says
it is not taken yet. See [the guide](guide.md#a-game-packed-already).

### Images

A game kept as an image moves to another image, a `.p5z` or a folder for the console in one step: no dumping it
again, no other tool and no temporary space. MaxPack takes the images
[ShadowMountPlus](https://github.com/drakmor/ShadowMountPlus) mounts, and PS5 debug packages,
everywhere it takes a dump folder
(dropping them, **Add files**, **Add folder**, the right-click menu, Send to, Details, Rename and
**Compare levels**):

| extension | what it is |
|---|---|
| `.exfat` | exFAT image |
| `.ffpkg` | UFS2 image |
| `.ffpfs` | PFS image (its files may be PFSC-compressed) |
| `.ffpfsc` | PFS container: a PFS image whose only file is another image, usually PFSC-compressed |
| `.pkg` | PS5 debug package (FPKG): decrypted with its passcode as it is read (see below) |
| `.zstd` | an exFAT image with a game packed already in it, as ModGames44 names it (see [Games packed already](#games-packed-already)); dropped, with **Add files**, **Add folder** and in the watched folder, not in the right-click menu (a plain zstd file has that extension too) |

- `maxpack-core` reads them itself, read-only, without mounting anything, and tells what each one is by
  its contents: the extension only puts it in the list. A renamed image opens too; Details says what it
  is, and Rename gives it the extension of what it is. The `.p5z` is the one of the same game as a
  folder; only the files' dates can differ, as the image gives them
  ([source-images.md](source-images.md)).
- **The room it needs is the game's; what it saves is against the image's file.** The size of its
  row, and the total at the foot of the list, is what the image's (or package's) file takes on disk,
  as your file manager says; when it is compressed (an `.ffpfsc`, or a `.pkg` with compressed blocks)
  and the game in it takes more unpacked, the line under its name says so ("512.0 GB unpacked"). The
  space of the queue counts the size of the game in the image, as `maxpack-core` reads it: an `.ffpfsc`
  is compressed, so the game in it (and what is made of it) can be bigger than the file. What a game
  saved, under it, on the card at the end ("before" and "saved"), in the notice and in **Copy
  report**, is against the image's file on disk, what your disk gets back, never against the game.
  **Compare levels** says what each level saves against the game, and for a compressed image
  (`.ffpfsc`, or an `.ffpfs` with compressed files) or a package also against your file ("vs your .ffpfsc: −8 %"),
  with a line saying which is which. Details shows both sizes: the original size and, under **Image
  file**, what the file takes ("PFSC compression" when it is compressed).
- **The image is the original.** With **Delete the originals once checked**, it is the image (or the
  package) that goes,
  once its image, `.p5z` or folder is made, verified and in its place, as a dump folder would. An
  image MaxPack made takes its own repair data with it, the same way (to the recycle bin, or deleted
  for good).
- A `.p5z` made from an image or a package becomes the game's folder, or its original dump, not an image
  or a package.
- **Verify** does not take images or packages of other tools: there is nothing of MaxPack's in them to
  check. What is made of them is verified. The images it takes are an `.exfat`, an `.ffpkg`, an `.ffpfs` and an
  `.ffpfsc` MaxPack made, which carry their own list of checksums (see [To: .exfat](#to-exfat),
  [To: .ffpkg](#to-ffpkg), [To: .ffpfs](#to-ffpfs) and [To: .ffpfsc](#to-ffpfsc)).
- **PS5 packages (`.pkg`).** A debug package (FPKG, a "fake PKG") is read like an image: `maxpack-core`
  decrypts and decompresses it as it reads it, with nothing installed or written. It needs the passcode
  it was made with: the default (32 zeros, what fake packages use) unless Settings › **FPKG passcode**
  has another. A package made with another one says so in its row ("this package was made with another
  passcode: give it in Settings › FPKG passcode"); give it there, and the rows that needed it are read
  again. Retail packages, PS4 packages and patches are not taken, and the row says why; a package of
  additional content is a DLC, which goes inside its game ([DLC](#dlc)). What comes out is the files the package holds, and its builder did not keep the dump as it
  was: it fake-signs the executables, adds a few `sce_sys` files (`pfs-version.dat`, `right.sprx`, the
  PlayGo tables, `.dds` pictures), makes its own `playgo-chunk.dat`, and gives every file the date it
  built the package. So the `.p5z` is the one of what the builder packed, not always byte for byte of
  your first dump ([source-images.md](source-images.md#ps5-packages-fpkg-pkg)). Details shows "PS5
  package (FPKG)" and, under **Package file**, what it takes ("Kraken compression" when its blocks are
  compressed).

### DLC

A game's DLC go inside what is made of it, its `.p5z` or its folder for the console, and play from
there with nothing installed (`maxpack pack --dlc`, see the
[guide](guide.md#dlc-inside-the-p5z)).
- **Adding them.** A DLC is its package (`.pkg`, a debug package of additional content, opened with the
  passcode of Settings as a game's is) or a dumped DLC folder (`sce_sys/param.json` and no `eboot.bin`).
  Drop them with the game, add them with **Add files** or **Add folder**, or press **Add DLC** under a
  game, which asks for `.pkg` files. MaxPack tells a DLC from a game as it reads it: its row says "DLC",
  or "DLC, license only" for one with no files of its own.
- **Each DLC goes inside the game of its title ID**, the one in its content ID, wherever the two are in
  the list and whichever was read first; with two games of that ID (two versions), inside both. The
  game's row says how many go inside it ("with 2 DLC"), and the DLC's row which game it goes inside
  ("Goes inside Starfall Odyssey", and once made "Went inside ..."). A DLC is never compressed alone, and
  its original is never deleted, whatever **Delete the originals once checked** says.
- **A DLC that goes in none says why:** there is no game of its ID in the list ("No game of PPSA10009
  in the list: add it and this DLC goes inside it"), it is the same DLC as another one of the list (only
  the first goes), or it came after its game started ("compress it again to put this DLC inside"). One
  that `maxpack-core` would refuse says it as an error on its own row and goes inside no game, so it
  never stops one: it has no content ID that dlc_emu takes (36 characters, in its `param.json`), or it
  has the content ID of a game of the list (it is that game, not a DLC of it).
- **Convert waits for every row to be read**, as a game's DLC may be among them: until then it says
  how many are still being read ("1 is still being read: Convert waits for them, so no DLC is left
  out"), and a DLC is never left out of its game for being read late.
- The room a game needs counts its DLC with files of their own, and so does what it saved: what is made
  holds them too. A license only adds no files, only its line in the game's `dlc_emu.ini`.
- **What stops a game:** a dump that already has a `dlc_emu.ini` of its own ("its dump has a
  dlc_emu.ini of its own"): MaxPack writes that file for the DLC it puts inside and does not mix two
  lists; take the DLC out of the list, or that file out of the dump. More than 100 DLC with files of
  their own for one game stops it too. Either way nothing is left written.
- **Details** says what a DLC is and lists the DLC of a `.p5z` made with them: how many, and each one
  with its content ID and what its files take, or "license only". **Copy report** says how many, never
  which.
- On the console, the `.p5z` needs dlc_emu, which MaxPack for the console adds by itself when it finds
  the `dlc_emu.ini`: a game whose **Fakelib** setting is **Off** gets none, and sees none of its DLC.

A DLC goes inside a game whose **To** packs (`.exfat`, `.ffpkg`, `.ffpfs`, `.p5z` or folder) and whose source is
not a `.p5z`; the other rows get no DLC, and a DLC with no such game says what it says without one. A game To
`.ffpfsc` or `.pkg` goes without its DLC (see [To: .ffpfsc](#to-ffpfsc) and [To: .pkg](#to-pkg)).

### To: .exfat

It is where **Convert all to** starts the first time. Each game is saved in **one `.exfat` file**, named `<Title> [<TITLE_ID>].exfat`
by the template of Settings: an image of the folder for the console, with the loose files, the zstd
packs, both indexes and `fakelib/`, and the DLC with their `dlc_emu.ini` (they go inside it as they go
inside a `.p5z`). It is made to be mounted like any other `.exfat` image by MaxPack for the console
(1.2.0 or later), ShadowMountPlus or Kraken Mount. It has been tried on a console with MaxPack for the
console; with the other two, take that as what it is made for, not as something tested yet. Its format is in [exfat-image.md](exfat-image.md).

- **`maxpack.sums`.** The image also holds this file, hidden at its root: the SHA-256 of every file it
  holds and of every file of the dump. It is what MaxPack checks the image against, so it can verify,
  repair and unpack the images it made (see below).
- **Checked as a step of its own.** Once written, the engine reads the image back, every file against
  `maxpack.sums` (the step **Checking the image**, between Packing and Verifying); one that does not
  read back as it was written is deleted and the game fails. Then the window's own Verify runs, as for
  a `.p5z`.
- **The name.** An `.exfat` name has at most 63 bytes before `.exfat`: a long or non-Latin title is cut
  at a whole character and the ID stays, so the name always passes. The same in Rename and in Convert.
- **Names an image cannot hold.** Before anything is written, a game with loose files whose names exFAT
  cannot hold (a `:` or a `?`, two names that differ only in case, a name that is not valid UTF-8, a
  path that is too deep or too long...) is refused with all of them listed: its row says "N names of it
  an .exfat image cannot hold: nothing was made", lists the first 100 with why each one is refused (and
  "and N more"), and says that a `.p5z` holds any name: choose `.p5z` as its **To**. The names
  of the files that go inside the packs do not count.
- **Not a game.** A source without `eboot.bin` and `sce_sys/param.json` at its root makes no image: its
  row says an `.exfat` needs them.
- **FAT32.** An `.exfat` is judged on a FAT32 destination by the size of the image, which is what the
  drive must hold: the game's files and the room the image takes, not the game alone. From 4 GiB less
  one byte up it is warned (see [Warnings](#6-warnings)).
- **What the image does not keep.** The files MaxPack replaces with its own (the dump tool's
  `ampr_emu.index`, a `fakelib/libSceAmpr.sprx` of the dump) are not in the image; a `.p5z` keeps them.
  With **Delete the originals once checked**, such an original is kept (see above).
- **The runtime.** It gets the ampr-emu-ng as a folder does: the warning that a game without one that
  reads zstd will not start, the question for one once, and the note at the end.
- **Repair data** works for it as for a `.p5z`.

- **From an `.ffpkg` MaxPack made.** It becomes an `.exfat` as a `.p5z` does, with its packs copied and
  nothing compressed again: the same steps, the same rules, and the source stays as it was.
- **From a `.p5z`.** A `.p5z` becomes an image without compressing anything again: its packs are copied
  as they are (the engine's `maxpack pack <game.p5z> --exfat`). The image goes to the **Destination**
  of Convert, as every row of the section does, named after the `.p5z` when that fits in 63 bytes; one
  already there is asked about (**Replace**). The `.p5z` is never changed, moved or deleted, and no
  original is removed. It uses the threads of Settings and no passcode, makes no repair data (an old
  set of a replaced image goes with it), and has the steps **Converting**, **Checking the image** and
  **Verifying**; its end card offers **Send to the console**. A `.p5z` that grew (DLC added, updated)
  has its packs laid out again, with nothing compressed again; a damaged one is not converted. A `.p5z`
  with names an image cannot hold stays a `.p5z`, which holds any name, and says so. The runtime goes
  in only when the `.p5z` has none that reads zstd. On a FAT32 drive, an image over 4 GiB is warned with
  the words of a conversion (the `.p5z` can stay, or be converted on an exFAT or NTFS drive).

A saved choice of `.p5z` from before (MaxPack 1.2.0 or earlier, when it was **Made for**) becomes
`.exfat` once, the first time this version reads it; choose **.p5z** in **Convert all to**
afterwards and it stays so. Settings only keeps `.exfat`, `.p5z`, `.ffpkg`, `.ffpfs`, `.ffpfsc`, `.pkg` and folder (an
`.ffpkg`, `.ffpfs`, `.ffpfsc` or `.pkg` saved with an engine that does not write it reads as `.exfat`, and nothing is
written): any other value an older
window saved (an original dump, the console, verify) reads as `.exfat`, and nothing is written to Settings
for this until you change a setting.

Afterwards:
1. Copy the `.exfat` files to `homebrew/` on a USB drive or on the console's internal storage, or send
   them from [Console](#console).
2. MaxPack for the console, ShadowMountPlus or Kraken Mount mounts them, with nothing installed. With
   ShadowMountPlus, see [test-on-ps5.md](test-on-ps5.md) for its fakelib mode.

### To: .p5z

Each game is saved in **one `.p5z` file** named `<Title> [<TITLE_ID>].p5z`. It is the smallest, takes
DLC and updates later, and keeps well on the PC or on a USB drive. It needs no runtime from you: MaxPack
for the console puts its own ampr-emu-ng in when it plays it, and the window puts the one that comes with
it in the `.p5z` of a game that does not carry one. A `.p5z` holds any name, which an `.exfat` may not.

Afterwards:
1. Copy the `.p5z` files to a USB drive.
2. Plug the USB drive into the PS5 and open it with MaxPack for the console, which is the payload from
   [DeLFuS77/maxpack-ps5](https://github.com/DeLFuS77/maxpack-ps5) (`maxpack.elf`;
   [how its installation works](ps5-installer.md)). It plays the `.p5z` as it is, or installs the game
   in `<drive>/homebrew/<TITLE_ID>` still compressed on the console.

A `.p5z` can also become an image later: drop it on Convert, or press **Convert** on its card in
Details.

### To: .ffpkg

Each game is saved in **one `.ffpkg` file**, named `<Title> [<TITLE_ID>].ffpkg` by the template of Settings. It
is an image like the `.exfat` one, in UFS2, FreeBSD's file system, made to be mounted by MaxPack for the console or
ShadowMountPlus. It holds the `--folder` tree (the loose files, the zstd packs, both indexes, `fakelib/` and the
DLC with their `dlc_emu.ini`) and `maxpack.sums` at its root, as an `.exfat` does; in an `.ffpkg` it is visible,
because UFS2 has no hidden flag. It shows in **To** and **Convert all to** only when the engine
(`maxpack-core`) writes it; with an older one nothing offers it. Its format is in [ffpkg-image.md](ffpkg-image.md).

- **Compressed as an `.exfat` is.** A game packs into it with the same level, packs, DLC, runtime, repair
  data and originals rule, and the same steps (Packing, **Checking the image**, Verifying and, with repair
  data, Repair data).
- **The name.** As in an `.exfat`: at most 63 bytes before `.ffpkg`, the title cut at a whole character
  and the TITLE_ID kept. The same in Rename and in Convert.
- **Room and FAT32.** The room it needs is counted as an `.exfat`'s, and on a FAT32 drive it is judged by
  the size of the image in the same way (warned from 4 GiB less one byte, with the texts of an image).
- **Checked as a step of its own.** The engine reads it back, every file against `maxpack.sums`; one that
  does not read back as it was written is deleted and the game fails. Then the window's own Verify runs.
- **Names it cannot hold.** A game with loose files whose names UFS2 cannot hold (a `\`, a control
  character, a name that is not valid UTF-8, a name of more than 255 bytes, a path deeper than 64 folders, a
  folder with too many subfolders...), or one called `.snap` or `maxpack.sums` at the root, is refused with
  all of them listed: its row says "N names of it an .ffpkg image cannot hold: nothing was made", and that
  a `.p5z` holds any name. A source without `eboot.bin` and `sce_sys/param.json` at its root makes no
  image either.
- **Without compressing again.** A `.p5z` becomes an `.ffpkg` with its packs copied, as it becomes an
  `.exfat`, and so does a MaxPack `.exfat`; a MaxPack `.ffpkg` becomes an `.exfat` the same way. The source
  is never changed, moved or deleted, no repair data is made, and the steps are **Converting**,
  **Checking the image** and **Verifying**. An `.ffpkg` another tool made is compressed, as any image of
  another tool: it has nothing of MaxPack's to copy from.
- **Repair data and verify** work for a MaxPack `.ffpkg` as for an `.exfat` (`<name>.ffpkg.par2`, and so on);
  one another tool made has no `maxpack.sums` and gets neither. The **Console** tab lists and sends any
  `.ffpkg`.
- **What it does not keep, the runtime and Original dump** are as for an `.exfat`: the files MaxPack replaces
  with its own are not in the image, the runtime goes in as for an `.exfat`, and a MaxPack `.ffpkg` unpacks
  to its original dump, every file checked against `maxpack.sums`.

Not yet tried on a PS5 with ShadowMountPlus.

Afterwards: copy the `.ffpkg` files to `homebrew/` on the console's storage, or send them from
[Console](#console).

### To: .ffpfs

Each game is saved in **one `.ffpfs` file**, named `<Title> [<TITLE_ID>].ffpfs` by the template of Settings. It is
an image like the `.exfat` one, in PFS, the PlayStation File System (unsigned, in the layout of MkPFS 1.1.0), made to
be mounted by MaxPack for the console or ShadowMountPlus. It holds the `--folder` tree (the
loose files, the zstd packs, both indexes, `fakelib/` and the DLC with their `dlc_emu.ini`) and `maxpack.sums` at
its root, visible as in an `.ffpkg`. It shows in **To** and **Convert all to** only when the engine
(`maxpack-core`) writes it. It has not been tried on a console yet. Its format is in [pfs-image.md](pfs-image.md).

- **Compressed as an `.exfat` is.** A game packs into it with the same level, packs, DLC, runtime, repair
  data and originals rule, and the same steps (Packing, **Checking the image**, Verifying and, with repair
  data, Repair data). **Estimate** and **Compare levels** give it what they give an `.exfat`.
- **The name.** As in an `.exfat`: at most 63 bytes before `.ffpfs`, the title cut at a whole character
  and the TITLE_ID kept. The same in Rename and in Convert.
- **Room and FAT32.** The room it needs is counted as an `.exfat`'s, and on a FAT32 drive it is judged by
  the size of the image in the same way (warned from 4 GiB less one byte, with the texts of an image; one
  that cannot fit says "as an .ffpfs or .ffpfsc it does not fit in FAT32").
- **Checked as a step of its own.** The engine reads it back, its layout and every file against
  `maxpack.sums`; one that does not read back as it was written is deleted and the game fails. Then the
  window's own Verify runs.
- **Names it cannot hold.** A PFS image takes plain ASCII names only (no accented or non-Latin letter, no
  `/` or `\`), no two names of a folder that differ only in case, names of 1 to 255 bytes, 64 folders deep at
  most and a path under 1018 bytes, and no `maxpack.sums` of the game's own at the root. A game with loose
  files that break this is refused with all of them listed: its row says "N names of it a PFS image (.ffpfs,
  .ffpfsc) cannot hold: nothing was made", and that a `.p5z` holds any name. A source without `eboot.bin`
  and `sce_sys/param.json` at its root makes no image either.
- **Without compressing again.** A `.p5z` becomes an `.ffpfs` with its packs copied, as it becomes an
  `.exfat`, and so do a MaxPack `.exfat` and `.ffpkg`; a MaxPack `.ffpfs` becomes an `.exfat` or an `.ffpkg`
  the same way. The source is never changed, moved or deleted, no repair data is made, and the steps are
  **Converting**, **Checking the image** and **Verifying**. An `.ffpfs` another tool made is compressed, as any
  image of another tool: it has nothing of MaxPack's to copy from.
- **Repair data and verify** work for a MaxPack `.ffpfs` as for an `.exfat` (`<name>.ffpfs.par2`, and so on);
  one another tool made has no `maxpack.sums` and gets neither. The **Console** tab lists and sends any
  `.ffpfs`.
- **What it does not keep, the runtime and Original dump** are as for an `.exfat`: the files MaxPack replaces
  with its own are not in the image (so a MaxPack `.ffpfs` that lacks them cannot become an `.ffpfsc`), the
  runtime goes in as for an `.exfat`, and a MaxPack `.ffpfs` unpacks to its original dump, every file checked
  against `maxpack.sums`.

Not yet tried on a PS5 with ShadowMountPlus.

Afterwards: copy the `.ffpfs` files to `homebrew/` on the console's storage, or send them from
[Console](#console).

### To: .ffpfsc

Each game is saved in **one `.ffpfsc` file**, named `<Title> [<TITLE_ID>].ffpfsc` by the template of Settings: a
PFS container whose only file is an `.ffpfs` (`<TITLE_ID>.ffpfs`), stored compressed with zlib in 64 KiB
blocks. That inner image holds **the game's own files**, as the dump has them: no zstd packs, no `fakelib/`
and no runtime, with `maxpack.sums` at its root. It is made to be mounted by MaxPack for the console or
ShadowMountPlus. It shows in **To** and **Convert all to** only when the engine (`maxpack-core`) writes it. It
has not been tried on a console yet. Its format is in [pfs-image.md](pfs-image.md#ffpfsc).

- **Compressed its own way.** It takes no level, no packs, no games packed already choice and no runtime (and
  no warning about one): the engine compresses it with zlib (level 9). A game packed already goes in as
  the files it was made of. **Estimate** and **Compare levels** do not measure zlib: its row says "Not
  estimated" and has no **Compare levels**. The steps are those of an `.exfat` (Packing, **Checking the image**,
  Verifying and, with repair data, Repair data), and **Leave out what dump tools leave behind** applies.
- **The name.** As in an `.exfat`: at most 63 bytes before `.ffpfsc`, the title cut at a whole character
  and the TITLE_ID kept. The same in Rename and in Convert.
- **Room and FAT32.** The room it needs is an upper bound: the game, 128 KiB for each of its files, one 8192th
  of the game and 1 MiB, what it would take if nothing compressed. On a FAT32 drive it is judged as an
  `.ffpfs` is, with the same texts.
- **Checked as a step of its own.** The engine reads it back, the container, its blocks and the image inside
  them, and every file against `maxpack.sums`; one that does not read back is deleted and the game fails.
  Then the window's own Verify runs.
- **Names it cannot hold** are those of an `.ffpfs`, with the same row ("... a PFS image (.ffpfs, .ffpfsc)
  cannot hold"), and so is a source without `eboot.bin` and `sce_sys/param.json`.
- **From any game whose original dump is whole.** A dump folder, an image or package of any tool and a `.p5z`
  become an `.ffpfsc`; so does a MaxPack `.exfat`, `.ffpkg` or `.ffpfs` that holds every file of its dump. One
  that lacks some (the files MaxPack replaced with its own, which only a `.p5z` keeps) is not offered it: make
  the `.ffpfsc` from its `.p5z`. Should the engine still find such files missing, the row says so ("its
  original dump cannot be made whole ... make the .ffpfsc from the .p5z"), and a MaxPack image that does not
  match its `maxpack.sums` says to verify it first. Every `.ffpfsc` is compressed: from a `.p5z` or a MaxPack
  image too, nothing is copied as it is.
- **The originals.** As for an `.exfat`, but a `.p5z` made into an `.ffpfsc` always stays, whatever **Delete
  the originals once checked** says.
- **No DLC.** An `.ffpfsc` holds the game's own files only: a game To `.ffpfsc` goes without its DLC, and says
  so ("its DLC does not go into an .ffpfsc ... it is left out"), and each of its DLC rows says it is left out.
- **Repair data and verify** work for a MaxPack `.ffpfsc` as for an `.exfat` (`<name>.ffpfsc.par2`, and so on);
  Verify reads the image inside, through the container. One another tool made has no `maxpack.sums` and gets
  neither. The **Console** tab lists and sends any `.ffpfsc`.
- **Original dump and the other formats.** A MaxPack `.ffpfsc` unpacks to its original dump, every file checked
  against `maxpack.sums`, with nothing left out. It becomes an `.exfat`, `.ffpkg`, `.ffpfs`, `.p5z` or folder by
  being compressed from the files it holds, as a dump would; never by copying.

Not yet tried on a PS5 with ShadowMountPlus.

Afterwards: copy the `.ffpfsc` files to `homebrew/` on the console's storage, or send them from
[Console](#console).

### To: .pkg

Each game is saved in **one `.pkg` file**, named `<Title> [<TITLE_ID>].pkg` by the template of Settings: a PS5 package
that the console installs and plays as an installed game, with a kstuff that supports packages on its firmware. It holds
**the game's own files**, Kraken-compressed, with the game's own licence and keystone; no zstd packs, no `fakelib/`
emulator and no runtime. It shows in **To** and **Convert all to** only when the engine (`maxpack-core`) writes it, and
only for a game that gives every file of its dump a package carries (see below). Its format is in
[pkg-image.md](pkg-image.md), and what was tried on a console in [What has been tried](pkg-image.md#what-has-been-tried).

- **Compressed its own way.** It takes no level, no packs, no games packed already choice and no runtime. **Estimate**
  and **Compare levels** do not measure Kraken: its row says "Not estimated". The window always writes it at the
  engine's default level, `balanced`; the other levels (`stored`, `fast`, `smallest`) are for the command line
  ([`pack --pkg`](guide.md#pack---pkg-a-ps5-package-the-console-installs)). The steps are Packing and **Verifying the
  package** (the engine reads every file back from the package and compares its SHA-256; one that does not match is
  deleted and the game fails).
- **The passcode.** A package is made with Settings' **FPKG passcode** when one is set, and with the default (32
  zeros) otherwise; only the default passcode has been tried on a console.
- **The name.** As in an `.exfat`: at most 63 bytes before `.pkg`, the title cut at a whole character and the
  TITLE_ID kept. The same in Rename and in Convert.
- **Names it cannot hold** are those of an `.ffpfs`, and a source without `eboot.bin` and `sce_sys/param.json` makes
  no package; the row lists them.
- **From any game that gives every file of its dump a package carries**: a dump folder, an image of any tool and a
  `.p5z` (a `.pkg` is never made a `.pkg` again), and a MaxPack image that keeps those files. Unlike an `.ffpfsc`, a
  MaxPack image that lacks only its dump's own `ampr_emu.index` and AMPR runtime (which MaxPack replaced with its own)
  is offered it, as a package leaves those out anyway; one that lacks any other file of its dump is not: make the
  `.pkg` from its `.p5z`.
- **What the engine refuses**, each with its own message on the row: executables that are plain ELF and not
  fake-signed ("a package needs them signed"), a game with no licence of its own for its content ID or no
  `sce_sys/keystone` (MaxPack does not make either), a game that is too big for a package or has too many files, a
  DLC or other content that is not a full game.
- **No DLC.** A `.pkg` holds the game's own files only: a game To `.pkg` goes without its DLC and says so ("a .pkg
  holds only the game: its DLC stay out"), and each of its DLC rows says it is left out.
- **What is left out of it:** the AMPR emulator and the packs of a game packed already, what dump tools leave
  behind and an Unreal game's `Saved/`. The row says how many files of the dump are not in the package ("a package leaves out what the console makes
  at install and what is not the game's"). Because of that, with **Delete the originals once checked** the original is
  kept (see above); a `.p5z` made into a `.pkg` always stays.
- **Room and FAT32.** On a FAT32 drive a `.pkg` bigger than 4 GiB cannot be written: the row warns when it may be, and
  with **Go on anyway** the drive refuses it and MaxPack deletes what it wrote and tells you. A package whose size plus
  the room its `param.json` keeps for add-ons may pass 450 GiB is warned about too: by ps5upload's analysis, firmware
  13.x installs such a package but does not start it (a ceiling neither ps5upload nor MaxPack measured).
- **No repair data, no Verify and not sent.** A `.pkg` carries no `maxpack.sums`, so Add repair data, Verify and the
  **Console** tab do not take it; the read-back at the end of the conversion is its check.

When it is made, the end card says how to install it: copy it to the root of an exFAT USB drive and install it on the
PS5 from Debug Settings › Game › Package Installer, with a kstuff that supports packages on your firmware. It has been
tried on a PS5 on firmware 13.60: it installed and started with kstuff-ng 1.04, and installed but did not start with
Kstuff Lite 1.11; see [Installing a `.pkg`](guide.md#installing-a-pkg) for the games and the numbers.

### To: Folder for the PS5

Each game is saved in **a folder ready for the console**, with the zstd packs that ampr-emu-ng serves.
- If the destination is the root of a drive (for example `E:\` or a USB drive), each game goes to
  `<destination>/homebrew/<TITLE_ID>`.
- If you choose any other folder, each game goes inside it, with its `<TITLE_ID>`.

Afterwards:
1. Put the folders in `homebrew/` on the USB drive or on the internal storage of the PS5. If you made
   them in another folder, move them there: ShadowMountPlus only looks in `homebrew/`.
2. ShadowMountPlus will see and mount them. Since they do not go through the installer, you set each
   game's fakelib mode in ShadowMountPlus, so that it does not change ampr-emu-ng:
   [test-on-ps5.md](test-on-ps5.md). Kraken Mount comes with its own ampr-emu-ng.

From a `.p5z` the same folder is made by unpacking it (`maxpack unpack <game.p5z> --folder`), with every
file checked, and no compression level or originals apply. From an image MaxPack made, it is packed
again from the image, as a dump would be. The folder of an image of another tool is made as of any image.

### To: Original dump

Only from a `.p5z`, or an image MaxPack made. The files of the game come back as they were, with every
file checked against its SHA-256 and dated with its original dates, in a folder named by the template of
Settings, inside the **Destination**. Nothing of the `.p5z` is changed, and no original is deleted. It
uses all the threads.

- From an image MaxPack made, every file is checked against `maxpack.sums`. The files MaxPack replaced
  with its own are not in an `.exfat`, `.ffpkg` or `.ffpfs`, so they are not rebuilt (only a `.p5z` and an
  `.ffpfsc` keep them): the row says how many ("N files of the dump are not in the .exfat...").
- An image of another tool is never unpacked: it has no **Original dump**, and a **Convert all to**
  of **Original dump** leaves it as it was and says so on its row.
- **Original dump** is not kept in Settings, and the [watched folder](#watched-folder) never unpacks a
  game: it uses the last image, `.p5z` or folder chosen in **Convert all to**.

## 3. Verify, Details and Rename

- **Verify** reads a `.p5z`, a compressed folder, or a MaxPack image (`.exfat`, `.ffpkg`, `.ffpfs` or `.ffpfsc`), and
  checks that it is still whole. It changes nothing. For an image it reads every file against `maxpack.sums` and decodes every
  packed file of the dump (an `.ffpfsc` through its container); the files of the dump that the image does not keep
  are not checked, and its row says so, as a note and not as damage. An image made by another tool (a Dump Forge
  image, a raw exFAT dump, an MkPFS image) has no `maxpack.sums`, and a MaxPack image whose format the engine in
  use does not write is taken as one: the row says it cannot be verified because MaxPack did not make it,
  and nothing is run. It does not take other images or packages (see [Images](#images)). When the dump it was made of
  carried a list of its files, a line under it says whether that dump was complete ("Complete: all
  1234 files of its file list", or "Incomplete: 3 of the 1234 files of its file list are missing"), and
  a package adds "This list was remade by whatever built the package"; without it, from the dump tool's
  list, "All 95 files the dump tool wrote are there" or "Damaged copy: ...". Under a `.p5z` with repair data it says what
  it can repair; a damaged one with repair data of its own gets **Repair**, and **Add repair data** and
  **Repair the damaged ones** do it for the list (see [Repair data](#5-repair-data)). Once checked, each row says
  what it found in a few words, with a coloured dot: **All good**, **Good, but incomplete** (the file is whole,
  but the game it was made from lacked some files), **Damaged — it can be repaired** (with **Repair** under it),
  **Damaged — it cannot be repaired** (no repair data of its own, or too much damage for them), or **It cannot be
  checked** (an image MaxPack did not make). The completeness and repair data lines fold under **Advanced
  options** on the row.
- **Compare**, in Check, takes two `.p5z` of the same game, **Before** and **After**, and says what changed:
  "Version 1.05 changes 132 files", with how many are new, changed and removed, how much the files that differ
  take ("Going from 1.02 to 1.05 is about 8.4 GB of files"), and the DLC one has and the other does not. It reads
  only their indexes (`maxpack compare`): it takes seconds and changes neither. Drop both on the window or choose
  each one; the older version goes Before, whatever the order. Two different games are not compared ("They are
  different games"); a `.p5z` that cannot be read (damaged, or an update cut halfway) is named, with **Verify
  it**, which takes it to Verify. **Advanced options**, folded, lists the files that differ, with a filter (all,
  new, changed, removed), a search and **Copy the list**. The section shows only with an engine that compares.
- **Details** shows what a game says: title, ID, version, sizes, files, packs and whether it carries a
  runtime that reads zstd. **Complete** says whether it has every file of the list it carries ("Yes:
  all 1234 files of its file list", how many are missing, or why it cannot tell: no list, a list of
  another format, a damaged one); on a package, **File list** adds "This list was remade by whatever built
  the package", since its builder wrote that list from the files it packed; **Not in its file list** what
  it has that the list does not, with its size; **Left by dump tools** what of that dump tools leave
  behind, with its size and whether Convert leaves it out (only when the list shows it is not the
  game's). Without that list, **Dump tool's list** says whether the copy has every file its dump tool
  wrote, with its size ("All 95 files the dump tool wrote are there"), and **Not in the dump tool's
  list** what was added since. An image or a package says what it
  is (a container, also the image inside it) and what its file takes. An `.exfat`, `.ffpkg`, `.ffpfs` or `.ffpfsc`
  says who made it and, for one of MaxPack's, how many files of the dump are not in it. **Copy report** under each game
  copies a text for an issue on GitHub (see
  [Copy report](#copy-report)). A `.p5z` shows as a card with what it saved against the original, its
  volumes and its repair data (how much, or none), and five buttons: **Verify** takes it to that section,
  and **Convert** takes it to [Convert](#2-convert), where you choose what it becomes and start it;
  **Add DLC…** and **Update the game…** grow it in its place (below); and **Send to the console**.
  With an engine that compares, it also has **Compare with another version…**, which opens Compare with
  this `.p5z` Before.
  A MaxPack image is a card too, with **Made by** ("MaxPack: it can be verified and repaired"),
  **Not in it** (how many files of the dump are replaced by MaxPack's own) and three buttons: **Verify**,
  **Convert** and **Send to the console**. One of another tool says "another tool: it cannot be verified"
  and has **Convert** and **Send to the console**. A dump or an image has **Convert**. A `.p5z` opened
  with a double click (see [Windows Explorer](#windows-explorer)) opens here. Details converts nothing
  itself: its button only takes the game to Convert.
- **Add DLC…** asks for DLC packages (`.pkg`) or dumped DLC folders and puts them into the `.p5z` as
  Convert would have (`maxpack add`). It also takes a dlc_emu setup you bring yourself (MaxPack does not
  come with it or download it): its folder, or `dlc_emu.ini` and its `.sprx` files. `dlc_emu.ini` goes to
  the game's root and each `.sprx` to its `fakelib/`, without unpacking the game; anything else in the
  folder (a readme) is left out. When the game already has a different file with one of those names (a
  backport's `libSceAppContent.sprx`, or a list of DLC of its own), nothing is changed and the row names
  that file; **Replace it with mine** under it puts yours in its place (a `dlc_emu.ini` only if it still
  lists the DLC with files of their own the game's lists). The same file is no clash. A
  `dlc_emu.ini` must list a DLC dlc_emu takes, and does not go with DLC packages at once (MaxPack writes
  that file for the DLC it adds). **Update the game…** (under it: "Only what changed is added") asks for the new
  version of the game
  (a folder, or an image or package) and adds only the files it changes (`maxpack update`). Only what is
  new is written, at the end of the `.p5z`; then it is verified and, when it had repair data of its own,
  they are made again of the same share. Once DLC went in, the `.p5z` takes the name that says them, by the
  template of Settings (`Game [PPSA00000] [+2 DLC].p5z`), with its repair data, and its row in every list
  follows it; a name it has already stays. When another file has that name, or it cannot be renamed, it keeps
  its own, nothing is replaced, and a notice says so: the DLC went in all the same. Each runs with its bar (Adding, then Verifying), **Cancel** and
  the end card, which says that a `.p5z` that grew plays from the `.p5z` with MaxPack for the console
  and needs ampr-emu-ng v0.5.1-maxpack.2 or later. Cancelled, failed or cut by a power cut, the `.p5z`
  stays as it was (the engine undoes the append; a power cut, the next time the `.p5z` is read, with a
  notice). Cancelled during the verification that follows, it has grown already: the row says so, and
  that it was not verified (**Verify** on its card does it). When more than half of the game changed,
  the update stops and says that compressing the new dump again gives a smaller `.p5z`; **Update
  anyway** under it goes on. The card then says how many
  times it grew and the space it does not use (the command line's `maxpack compact` makes a copy
  without it). See [the guide](guide.md#add-update-and-compact-grow-a-p5z).
- **Review**, on each game of Details: what MaxPack finds of it, in plain words, each with one button that does it. It
  looks at what the game says of itself and at what is next to it, on the first level of its folder only (64 files at
  most, read without writing anything):
  - **A newer version of this game is next to it** (a dump, image or package of a later version): on a `.p5z`,
    **Update to 1.004** updates it at once with only what changed, as **Update the game…** does with that dump chosen;
    on a game not compressed, **Convert the new one** takes it to Convert.
  - **A DLC of this game is missing** (a DLC of its title next to it that it does not carry): on a `.p5z`, **Add the
    DLC** adds it at once; on a game not compressed, **Convert with its DLC** takes the game and its DLC to Convert, as a
    `.p5z`, so they go inside.
  - **Files are missing** (the file list it carries says so): **Verify** on a `.p5z` or a MaxPack
    image; a dump only says to dump it again.
  - **This .p5z carries 2 DLC**, in green.

  The list says beside each name how many things there are to look at, or **All in order**. A game is reviewed again
  when it is read again, and when a queue ends.
- **Rename**, in Check, names `.p5z` files, dump folders, images and packages by what each one holds,
  with the template of Settings > File names. An image or a package keeps its extension, or gets the one of what it is when it
  was renamed, so its name says it (MaxPack for the console, for one, finds images by their extension).
  Add them and each shows its new name before anything changes; **Rename** applies it. A name that
  something else in the folder already has, two games of the list that would get the same name, a file
  another program has open and a game that cannot be read are skipped, and the row says why. Nothing is
  ever replaced, and the game stays in its folder. A folder for the console keeps its `TITLE_ID`. The
  repair data of a `.p5z` is renamed with it, all or nothing; a name of it that is taken blocks the
  rename as the name of the `.p5z` does. An image keeps its name within 63 bytes before its extension (`.exfat`,
  `.ffpkg`, `.ffpfs` or `.ffpfsc`; the title gives way first), and its repair data goes with it as a `.p5z`'s does.

## History

**History**, in the sidebar above Settings, lists every queue that ended, newest first and grouped by
day: **Today**, **Yesterday**, then the weekday within a week, else the date. Each queue is a card with
its section and what it did, how many games ended each way, how long it took and what it saved; open it
to see each game with its result, name and title ID, its note, and the file it came from and the one it
made. A queue is kept when at least one game of it was tried, in any section. The queues of the
[watched folder](#watched-folder) are kept too and say **watched folder**; one you cancelled says so.

- **Find a game** shows only the games whose name, title ID or path hold every word you type, and the
  queues that have any; the filter (**All** or **With problems**) leaves only the queues where a game
  failed or was cancelled, or that you cancelled. **Open all** and **Close all** open or close the cards
  shown.
- **Export…** asks for **XLSX** or **CSV**, then where to save it, and writes one row for each game of
  the queues shown, with the find and the filter applied: date and time, section, what it did, game,
  title ID, result, note, source, output, and the size before and after in bytes (empty when the window
  did not know it). The date and time read `YYYY-MM-DD HH:MM`, in the time of the PC. In languages where
  Excel separates columns with `;`, the XLSX file opens best.
- **Open the text file** opens `history.txt` in the editor of the system; it says so when the history
  is empty and there is no file yet. **Clear history…** asks first, then removes the history and the text
  file, and cannot be undone.
- **Keep in history**, in [Settings](#4-settings): the last 100, 500, 1000 queues or all of them
  (500 by default). Choosing fewer than the queues kept asks first, saying how many of the oldest go;
  once you say yes, they go.

The history is kept in two files in the settings folder: `history.json`, which the window reads, and
`history.txt`, which any editor opens (a queue per paragraph, in the language of the window, dated
`YYYY-MM-DD HH:MM`). With no settings folder on the PC nothing is kept, and the page says it.

## 4. Settings

Everything can be reached with the keyboard: the Tab key goes through the page in its order and the
focus always shows; the bars and the buttons that are only a sign say what they are to screen readers,
and what changes by itself (the status of the queue, the notices) is read out. Text reads at 4.5:1 at
least in both themes, and nothing moves when the system asks for less motion.

- **Language** and **Theme** (System, Light or Dark). The window speaks English, Russian, Chinese,
  German, Spanish, French, Japanese, Portuguese (Brazil), Italian, Korean and Arabic (written from right to
  left), each shown by its own name. Until you choose one it uses the language of your system, or English
  if the window does not have it; **System** goes back to that. The window's notice and its question when
  you close it with games at work follow the language too.
- **Runtime for the games that lack one.** The zstd packs are served by ampr-emu-ng, and some dumps
  carry none, or an old `libSceAmpr.sprx` that does not read them. For those games MaxPack puts the
  `libSceAmpr.sprx` of ampr-emu-ng in their `fakelib/`, in both modes. MaxPack comes with its own
  (Settings shows "Built in: ampr-emu-ng v0.5.1-maxpack.2"), which it writes to its settings folder and
  uses by itself: there is nothing to download. **Choose another…** takes a `libSceAmpr.sprx` of your
  own instead, which MaxPack remembers; **Use the built-in one** goes back to the one that comes with it.
  - A `.p5z` is never warned about the runtime: MaxPack for the console puts its own ampr-emu-ng in
    when it plays one. The warnings below are for folders made as "Folder for the PS5" and for `.exfat`, `.ffpkg`
    and `.ffpfs` images; an `.ffpfsc` holds no runtime and is not warned either.
  - MaxPack checks that the one you choose reads zstd (the one of ampr-emu-ng carries the mark
    `AMPRZPK1`). If it does not, it does not accept it and asks for another: with it, the game would be
    compressed and verified fine, but it would not start.
  - If a game still comes out with a runtime that does not read zstd, its row says so when it ends, and
    the summary counts how many games will not start until you give them the one of ampr-emu-ng.
  - If a folder needs one and there is none (the built-in one could not be written and Settings has
    none), MaxPack asks for it once before starting.
  - If you go on without it, it warns you that the game will not start until it has ampr-emu-ng, and
    lets you go on.

- **While working.** **Low priority** runs `maxpack-core` below the other programs, so the PC stays
  usable while it works (below normal on Windows, `nice` on macOS and Linux); it goes a little slower
  when the other programs need the processor. **Threads to compress** says how many threads Convert
  gives `maxpack-core`: all of the processor's (the default), or the ones **Measure this PC** found.
  The measure takes about half a minute and needs no game: a card shows how fast generated data
  compresses with a quarter, half, three quarters and all the threads, at the level of Convert, then
  the speed of the disk of the destination (a temporary file is written there, read back and deleted;
  with no destination chosen, only the processor is measured), and keeps the fewest threads that are
  less than 5 % slower than the fastest: on a PC whose last threads add little, Convert goes as fast
  and leaves the PC freer. **Use them all** goes back to all of them. Verify and the games unpacked (a
  `.p5z` or a MaxPack image to a folder or an original dump) always use all of them. **Cancel**, Escape or closing the card stops it, and the threads stay as they were.
  **Leave out what dump tools leave behind** (on by default): the `decrypted/` folder and the
  `.auth_info` files some dump tools leave stay out of what Convert makes, only when the game's own
  file list (`playgo-hash-table.dat`) shows they are not the game's; a game without that list keeps
  them.
  **Sound and notice at the end** (on by default): a queue that ends while MaxPack is not in front
  says so with a notice of the system and its sound.
  **Repair data for each .p5z and image** is the default of the box next to Convert, with its share (1, 5 or
  10 %). **Delete the originals once checked** is the default of the box next to Convert, and **Delete
  them for good, not to the recycle bin** skips the recycle bin.
- **File names.** The name of each image, each `.p5z` and each original dump unpacked comes from a
  template (an image has its title cut so that the name is at most 63 bytes before its extension):
  `{title}`, `{id}`, `{version}` (the one of `param.json`, such as 01.000.021) and `{region}` (USA,
  EUR, JPN, ASIA or KOR, from the first two letters of the content ID). A bracket whose placeholders
  are all empty goes. The default, `{title} [{id}]`, gives the names of before; the other two add the
  version, and the region and the version. You can write your own; the preview shows what it gives with
  a game of your lists, or with an invented one. A folder for the console keeps its `TITLE_ID`, which
  the console looks for. The region is known for every kind of game: `maxpack-core` reads the content
  ID of its `param.json`, also inside a `.p5z`, an image or a package; a game whose `param.json` gives
  none has no region, and its bracket goes.
- **Keep in history.** How many of the last queues [History](#history) keeps: 100, 500 (the default),
  1000 or **All**. Choosing fewer than the queues kept asks first, then leaves out the oldest.
- **FPKG passcode.** Only for PS5 packages (`.pkg`) made with a passcode other than the default (32
  zeros, what fake packages use): type its 32 characters (letters, digits or signs, no spaces); empty is
  the default. One that is not 32 such characters is not kept, and the box says why. Once it changes,
  the packages of the lists that needed another passcode are read again with it. It goes to
  `maxpack-core` as `--passcode` for every game it reads; **Copy report** says whether one was given,
  never which.
- **MaxPack for the console:** the console's IP address (as its page shows it; `a.b.c.d:port` when it
  is not on port 8095) and the 6-digit pairing code it shows in its Settings > Receive games from the
  PC, for [Console](#console). The code is kept in the settings file and goes
  only to `maxpack-core`, in its environment, never on a command line, into a log or into **Copy
  report** (which says only whether an address and a code were given).
- **Watched folder:** one folder, off by default; see [Watched folder](#watched-folder).
- **Windows Explorer** (Windows only): the right-click menu, Send to › MaxPack and opening `.p5z`
  files with MaxPack (with their covers as thumbnails), each a switch, off until you turn it on. See
  [Windows Explorer](#windows-explorer).
- **Keyboard** lists the shortcuts (⌘ in place of Ctrl on macOS):
  - **Ctrl+O** adds files and **Ctrl+Shift+O** a folder to the section open;
  - **Ctrl+Enter** starts (as its button, when it can);
  - **Esc** cancels the queue running, once you say yes (also with a checkbox, a choice or a slider in focus;
    not while you type in a field); with a card open, Esc closes the card instead;
  - **Ctrl+P** pauses or resumes the queue;
  - **Ctrl+F** puts the cursor in **Find in the list**, or in History's **Find a game**;
  - **Menu key** or **Shift+F10**, with the focus on a row, opens [its menu](#the-menu-on-each-row);
  - **Ctrl+1** to **Ctrl+4** open Convert, Verify, Details and Rename.
- **Internet.** MaxPack's window goes on the internet for nothing, unless you turn on **Look for new
  versions** (off by default; see [What goes on the internet](../README.md#what-goes-on-the-internet)):
  - once each time MaxPack starts, it asks GitHub for the latest release of DeLFuS77/maxpack;
  - only when that is newer does it download the release's `SHA256SUMS` and `SHA256SUMS.minisig`, and it
    offers the new version only when the signature is valid for one of the release keys built into MaxPack
    (the main one, or the spare one that signs if the first is lost);
  - the signature must also name that version (`MaxPack X.Y.Z`), so the signed list of an older release
    is never offered under a newer number;
  - on Windows it then downloads the installer, checks its SHA-256 against the signed list, and **Update**
    runs it (checked again first) and closes MaxPack; not while a queue runs. The installer stays in the
    settings folder (`updates/`) and is used again at the next start, so it is downloaded once; it goes
    once MaxPack is up to date;
  - on macOS, on Linux and in the portable version, **Open its page** opens the release on GitHub;
  - a release not signed, or signed with another key, is not offered, and nothing past its list is
    downloaded. The line under the switch says what it found.

  A build without any release key (`gui/internal/update/release.pub` empty) would say "Not available in
  this build", and its switch could not be turned on.
- **About** has **Copy report** and the links to report a bug or a game.

### Windows Explorer

Three places of MaxPack in the Explorer, each one off until you turn it on in Settings, or tick it in the
installer. Each is for you only (it is written in your part of the registry, or in your own Send to
folder), needs no administrator, and goes away when you turn it off or uninstall MaxPack.

- **Right-click menu.** **Convert with MaxPack** on a folder, an image (`.exfat`, `.ffpkg`, `.ffpfs`,
  `.ffpfsc`), a PS5 package (`.pkg`) or a `.p5z`, and **Verify with MaxPack** and **Details** on a `.p5z`,
  each with MaxPack's icon. A menu an older MaxPack wrote, whose entry said **Compress with MaxPack**, is
  rewritten in place the first time the window opens, and until then it opens Convert too; a `.p5z` gets its
  new entry then as well. Several files chosen at once go to the window together. On the images and the
  packages it is only that entry: the program that opens them and their icon stay the ones you had
  (other tools open them). A menu that MaxPack 1.0.4 or before put there gets the entries on `.ffpkg`,
  `.ffpfs` and `.ffpfsc`, and one of 1.0.5 the entry on `.pkg`, the first time the window opens.
  On Windows 11 they are under **Show more options** (or Shift+F10): its compact menu only takes the
  entries of apps installed as packages, which MaxPack is not. The menu speaks the language of the
  window, and changes with it.
- **Send to › MaxPack.** MaxPack in the Send to menu of a right click: the files and folders chosen go to
  the window, all of them to Convert, a `.p5z` too.
- **Open .p5z files with MaxPack.** A double click on a `.p5z` opens its card in **Details**. MaxPack is
  also in **Open with** and in Settings › Apps › Default apps. If another program already opens `.p5z`
  files, MaxPack leaves it, as Windows wants: choose MaxPack once in **Open with › Choose another app ›
  Always**, and Settings tells you while that is still to do.

  With it, the Explorer also shows each `.p5z` with its game's cover (its `sce_sys/icon0.png`) as its
  thumbnail, in the views with medium icons or larger, whichever program opens `.p5z` files. The covers
  come from `maxpack-thumbs.dll`, next to `MaxPack.exe`, which the Explorer runs in a process of its
  own. It reads only the start and the end of the `.p5z`, its index and the cover, never the game: a
  `.p5z` still being copied, damaged or that is not a `.p5z` shows the normal icon. If MaxPack 1.0.6 or
  before turned this on, the covers come the first time the window opens. The Explorer keeps the
  thumbnails it made: a folder it had already shown may keep the old icons until Windows makes them
  again (Disk Cleanup › Thumbnails empties that cache).

If MaxPack is moved (or another copy put a place there), Settings says the place is for another copy:
turn it on and it points to this one. The **portable version** writes nothing in Windows, neither in
the registry nor in your folders: its switches stay off and Settings says why. Install MaxPack to have
them.

### Copy report

A plain text for an issue on GitHub: MaxPack's version, the engine's, the system and its version, the
CPU threads, the memory, the settings that matter (mode, which for a Convert queue is the last
**Convert all to**; level, threads, runtime built in or your own,
low priority, the originals, the template of the names, whether an FPKG passcode was given, what becomes
of the packs of a game packed already) and, for
the games it is about, what each one becomes (its **To**), whether each is complete against the list it carries (the counts: files
listed, missing, not in the list and left by dump tools, and whether a package's builder remade the list, never which), what each one is
(for an image, its kind: "PFS container (.ffpfsc) with an exFAT image inside, compressed", and what its
file takes, which its row for the list is against), what a game packed already is packed with and at what
level, its sizes, its volumes, how many DLC it has or goes
with and how many of them have files of their own, and how it ended. It never has a game's name, its
title ID, a DLC's content ID or a path. For a
`.p5z` (or a game just compressed) it ends with the row for the
[compatibility list](https://github.com/DeLFuS77/maxpack-ps5/blob/main/docs/compatibility.md), with the
sizes and the volumes filled in and a `?` for what only the console knows. **Report a bug** and **Report
a game** open the forms of [maxpack-ps5](https://github.com/DeLFuS77/maxpack-ps5/issues) in your
browser.

### Console

**Console** in the menu shows your images (`.exfat`, `.ffpkg`, `.ffpfs`, `.ffpfsc`) and `.p5z` on the PC beside what
the console has, and sends it what it lacks. It reads, never writes: nothing is changed on the PC or on the console but what you send, what
**Delete what arrived on the console** deletes there, and a `.p5z` you open with **Open in Details**
(Details repairs it).

- **Connecting.** The header says the console's state: **Connected**, **Receive games from the PC is
  off on the console** (turn it on in the Settings of MaxPack for the console), **Not answering** (is
  MaxPack for the console open, on the same network as this PC? it is asked again every few seconds) or
  **No console yet**. **Change** opens the box: the console's IP address (as its page shows it) and the
  6-digit pairing code it shows in its Settings > Receive games from the PC. **Save** checks the code
  with the console once, and keeps both in Settings, where they can be changed too. **Find on the
  network** looks for MaxPack for the console on this PC's local network (its /24) and offers what
  answers. Without a console, the section says to connect to see what it has.
- **The header** also lists the console's drives as it says them (internal storage, each USB drive and
  extended storage, with its free space of its size), and **Sends left halfway** with **Delete what
  arrived on the console** (see below) when a send stopped before the end.
- **Update MaxPack for the console**, at the foot of the header while the console answers, is for a console
  with no internet. Only when it is pressed (nothing goes to GitHub before), the window asks the console which
  version it runs, gets the latest release of MaxPack for the console from GitHub and checks it as the console
  does: its `SHA256SUMS` signed by one of the release keys with the trusted comment exactly
  `MaxPack for the console X.Y.Z` (the version of the release's tag; a pre-release is never sent), and the SHA-256
  of `maxpack.elf` against that list, downloaded only once the signature checks out. If the console runs an older
  version, the three files go to it (`PUT /api/self_update/file`), and the console checks them again before it
  keeps the new version (with the previous one, for **Go back** in its own Settings) and starts it. The line
  under the button says what came of it: sent, the console already has the latest version, a release that is not
  signed or does not match, GitHub not reached, a game running or the console busy, a console too old to take an
  update from the PC (before the version with Settings › Updates: update it once on the console itself), or the
  console's own words when it refused it.
- **On the PC** (left) lists the images and `.p5z` of one folder of yours, the library: the first
  level only, not its subfolders. The first time it proposes the destination folder of Convert (**Use this folder**) or
  you choose another; **Read again** lists it again, and reads again a `.p5z` that could not be read
  (else only once its size, its date or the passcode changes). Each `.p5z` is read with the engine's
  read-only mode (`info --json --read-only`, and `icon --read-only` for the cover), so nothing is ever
  written to it, not even to undo an interrupted change. **Other files** holds the `.p5z` from outside
  the library that come from elsewhere: **Send to the console** on a card in Details and on the end card
  of Convert opens this section with those files marked, and a `.p5z` dropped on this section is marked
  the same way (other files dropped on it are left out, and it says so). What the
  [watched folder](#watched-folder) makes, with **Send them to the console too**, waits here to be sent,
  without opening the section.
- **An image** (`.exfat`, `.ffpkg`, `.ffpfs` or `.ffpfsc`) is listed by its extension beside the `.p5z`, and any of
  the folder may be marked and sent: the engine checks, as it sends, that it is a game of at least 1 MiB (`eboot.bin`
  and `sce_sys/param.json` at its root), and one that is not says so ("it is not a game image the console
  takes"; for an `.ffpfsc`, "it is not a container the console takes", one PFS image holding an exFAT, UFS2 or
  PFS image with the game at its root). That includes the images of other tools, which MaxPack cannot verify but
  can send. What is neither a `.p5z` nor one of those images is never sent ("only a .p5z, an .exfat, an .ffpkg, an
  .ffpfs or an .ffpfsc goes to the console").
- **The marks** compare each `.p5z` with what the console has, by title ID and version:
  - **On the console**: the same game in the same version is there already.
  - **Another version on the console**: it can be sent, with a warning: the console would have both
    copies, play one and list the other as a duplicate; delete the old one on the console.
  - **Not on the console**: it is not there.
  - **Needs repair**: something being added to it (a DLC, say) stopped halfway. It is not sent like
    this: **Open in Details** repairs it.
- **On the console** (right) lists its games, view only: cover, name, version, size, drive, kind
  (`.exfat`, `.ffpkg`, `.ffpfs`, `.ffpfsc`, `.p5z`, `.pkg` or folder), the date it was verified (or failed to be),
  **duplicate** when two copies of a game are there and **Also on the PC** when you have its `.p5z`.
  An image game is listed with the rest. One that another tool has mounted (ShadowMount+ or Kraken
  Mount) is held: its row says "mounted by <tool>: restart the console to play it with MaxPack", and it
  stays so until the console restarts. Apart, **Images MaxPack for the console does not play** lists the
  images found on the console's drives that are not its games, each with its reason when it has one: not
  an exFAT image, damaged or cut short so that MaxPack cannot read it, no game inside (`eboot.bin` and
  `sce_sys/param.json`), a `sce_sys/param.json` that cannot be read, or one that could not be mounted;
  the console's own detail shows as the line's tooltip.
- **Sending.** Tick the images or `.p5z` and press **Send**, with the destination drive chosen (the
  one of the next time); several go one after another. A console without image support (MaxPack for the
  console before 1.2.0) says to update it to 1.2.0 or later when you send it an `.exfat`; one before 1.3.0 says to update it, or to give
  the file a plainer name, when you send it an `.ffpkg`, and one before 1.4.0 the same when you send it an `.ffpfs`
  or an `.ffpfsc`. There is one queue: a send started while Convert
  or another job is working (another send too) says **Waiting** and goes once that ends.
  Unticking a row that waits takes it back, and **Cancel** of a send takes back those waiting behind it.
- **Drives.** A drive where the file does not fit with the console's margin (256 MiB) says so. A
  drive that is FAT32 takes no file of 4 GiB or more.
- **While it sends,** each row has its bar in two parts, the bytes and then the console's verify, with
  the speed and the time left at the foot. The console verifies it once it has it whole (the SHA-256
  of every volume and loose file of a `.p5z`, of the whole file of an image) and only then gives it its name, so its library never sees half a
  game. An image that resumes first reads what the console already has (**Checking what the console
  has**, shown within Sending). If the connection breaks, `maxpack-core` waits a moment and goes on from
  what the console has; a
  receive the console pauses (idle, a write error) is started again, one stopped on the console is not.
  **Cancel**, or closing the window, stops it: the console keeps what arrived, and the next send goes on
  from there.
- **Delete what arrived on the console** shows on a row whose send stopped, was stopped on the console,
  stalled (or this PC slept), could not be written, got no answer or arrived damaged, and on one that found
  no room on the drive while part of it is there from before (that part takes room): it asks first, then the
  console deletes what it received of it, and the next send starts from nothing. It is the console's own
  request for it, which a full drive does not refuse; when nothing of it was there, the row says so. While the
  console lets go of that receive it waits, up to 75 s, and its row says so (with the seconds) for the whole
  wait; a stop here (Cancel, closing the window) tells the console at once that the PC left. An engine that had to be killed after a cancel says the console
  may keep some. A console without that request says to update it; one that could not delete says why.
- **The end card** says how many went and how fast. A row that ended well says that the console
  verified it; the others say why in words of their own: no answer, receiving off, wrong code (or too
  many), already there, the console busy, no room, a FAT32 drive, a name it does not take, a drive it
  no longer has, cancelled on the console, or arrived damaged with what did not match (the console keeps
  it aside as `<name>.maxpack-recv`; send it again). An image the console's check refused with
  nothing listed (not a game it can play, not the length sent, or not read back now) says the console's
  own words after "The console did not accept it", not that it arrived damaged, and can be deleted
  there like a damaged one; a name or a file the console does not take as an image has words of its own
  for each kind of image. A send this PC slept through says the PC slept, not that
  nothing moved on the console.
- **The code** goes only to `maxpack-core`, in its environment, never on a command line, into a log or
  into **Copy report**.

### Install several packages

A game on the console is often several `.pkg`: the game, its updates and its DLC, and they only install in that order. The
Console section has a card, **Install several packages**, that puts them in order. Add the `.pkg` with **Add packages**,
or drop them on the Console section, in any order; the card says only how many there are of each kind ("4 packages: a game,
1 update, 2 DLC.") and one line for each package that cannot go (one the engine cannot read, a second game of the same title).

**Copy to a USB in order** asks for a folder (the root of the USB the Package Installer of the console reads) and copies
the packages there with their place in front of each name: `01-game.pkg`, `02-update.pkg`, `03-dlc.pkg`. Nothing is
installed from the PC and nothing is sent to the console: the installation is the console's, from **Debug Settings › Game ›
Package Installer**, starting with the first.

- **The order**: each game in the order given, and after it its updates (the oldest first, by the app version in the file
  name, `-A0105-`, else by name with its numbers as numbers), then its DLC. The engine says what each package is with
  `maxpack pkginfo`, from its headers only (a few KiB of each), so adding a hundred is quick.
- **A game that is not in the list**: its updates and DLC still go, after the games, with one line saying so; the game may be
  on the console already. A package with no title MaxPack can read goes the same way.
- **If one fails**: a package that cannot be copied (no room, a write error) is left out together with the later packages
  of its game, which would fail on the console without it; the other games go on, and each problem is one line. One that is
  in the folder already with the same size is not copied again, so the same button resumes after a full drive.
- **Stop** ends the copy at once and takes away the package being copied; what was copied before stays.
- **Install on the console** (needs MaxPack for the console 1.7.0 or later; the button shows only with a console that
  answers): sends the packages to the console in that order, then the console installs them one after another with its own
  installer, and the card says "Sending 2 of 4…" and "The console is installing 3 of 4…". A package that does not arrive,
  or that the console cannot install, is left out together with the later ones of its game; the other games go on. Until
  one is installed the packages sit in `homebrew/pkg-install/` on the console's drive (where the scan does not list them); a
  package the installer reports as completed is deleted from there, one that failed stays. An update or DLC whose game is not
  installed (nor in the same run before it) is refused by the console, saying so. The console does not play a game while it
  installs. **Stop** keeps the packages not started from starting; the one at work is never
  cancelled, because cancelling a local update can delete the game under it. **Tried on a PS5 (firmware 13.60): one base game installed and started, and a DLC without its game was refused. A full run of game, update and DLC in one go is not tried yet.**
- **What has not been tried**: that the Package Installer lists the files by their numbers, in that order, and the update's
  header: the engine reads an update's (`\x7FLIH`) content ID by looking for it in the first 64 KiB, because no update package
  was at hand to read its layout from.

### Saves

**Saves** in the menu works with MaxPack for the console, which does the work on the saves: the window asks it
for its list every two seconds while the section is open, tells it what to copy or put back, and moves the
copies between the console and this PC. The [guide](guide.md#saves-details) says how to use it; this is what it does
underneath.

**A copy** is a file `<title id>_<save>_<user>_<date>-<time>_<kind>.mpsave`, made by the console and kept on
the drive of **Keep backups on**. `<save>` is the save's own name (`SAVEFILE00`, `sce_sdmemory`...; a game's
save, its autosave and its profile are separate saves), `<user>` the user's id on the console (8 hex digits),
the date and time are the console's clock, and `<kind>` is `x` for an exact copy (the save as the console keeps
it, which only that user's own save takes back) or `o` for one made for another user (the save's files, which
any user's save of the same console family takes, also that of the same game of another region). The console
also makes an `x` copy by itself of what each restore writes over, in its own `auto` place: those are the
**Automatic** ones, and what **Undo** puts back.

**A copy of the game.** The page shows as one copy the files made one after another: the same kind, each
within three minutes of the one before, each save once. **Keep a copy** makes one of each save of the game, one
console job after another, and stops at the first that fails, saying which. The same copy on this PC (its files
loose, or inside a `.zip` that names them) is the same line, tagged **On this PC** only when every one of its
files is here.

**A chain of jobs** (Keep a copy, a Restore of several files, Pass your save to...) waits for each job to end
before the next. If the console's list cannot be asked for a few seconds it waits; if it stays that way, or the
console has no job and says nothing new for 20 seconds (it started again), the chain ends and says the console
does not answer, which is not a failed job: what was done before stays done. A chain goes on with the copies
it made itself, found again by their names, never with whichever copy is the newest.

**Restore** asks for the game, the user and, for one file, the save it goes into. It opens on the copy's own
game; the other games offered at first are the ones that are the same game (Sony's own number for the game in
the table of titles, or the names the console gives), and **Other games...** brings the rest. The button says
the game it writes into. What cannot be is not offered, and the console checks it again: an exact copy outside
its own save, a save of another console family, a game that is running ("Close the game on the console first"),
a user with no save of that game ("play and save once first": the console never makes a save, it writes into
one that exists).

**On this PC** the copies are in the saves folder (`Documents\MaxPack\Saves`, or the one chosen under Advanced
options). **Download to PC** on a copy of the game brings its files down to a folder of their own and writes
one `<title id>_<user>_<date>-<time>.zip` (by this PC's clock); nothing is left when one of them fails, and a
file that is there is never written over. **Upload to console** on such a zip takes its copies out into the
saves folder and uploads each one; **Unzip** only takes them out. A copy downloaded from Advanced options comes
down as its own `.mpsave`.

**Add a save from someone else** (`gui/savesimport.go`; a `.zip` dropped on the section does the same, while a
`.mpsave` dropped there goes up to the console) reads a `.zip`, or a `.mpsave`, and tells what is in it
by what it is, never by the folders around it. A `.mpsave` at any depth must be a zip of stored entries with a
`manifest.json` of format 1 that lists files that are there: it goes to the saves folder under the name the
manifest gives it (its own when that agrees), never over a file that is there: the same copy again is that one,
another copy of the same name goes beside it, named a second later; a copy that says no date takes the one its
name had. A folder with
`sce_sys/param.sfo` (the outermost, when one is inside another) is a save's own files: they are read one by one
into a new copy for another user (`files/<path>` stored, then `manifest.json` with each file's size and SHA-256,
`skipped` empty, `imported`, `imported_from` and `imported_digest`), written beside its place, read back, and
only then named `<title id>_<dir>_<user>_<date>-<time>_o.mpsave`. The game is the param.sfo's `TITLE_ID`, the
save its `SAVEDATA_DIRECTORY`, the user the one in `PARAMS` (`00000000` when it says none); what the param.sfo
does not say is taken from the folder (`<user>_<title id>_<dir>`, as Apollo Save Tool names it, or a title id
above and the folder's own name). On the console, a copy for another user is listed under the save of its
name of the user shown, whoever made it (it restores into that save); an exact one only under its own user's.
The saves of one file get one time, so the list shows them as one copy, and
the same files taken again give the copy made before (unless the editor changed it since). One file may put
at most 32 GiB in the saves folder, 8 GiB a save. Left and told: a save with a file name no copy can have
that is not UTF-8, the same file twice, or a name that is a file and a folder at once (a copy that left files out
would lose them on the console), one that names no game,
one with nothing but its `sce_sys`, and a save still sealed (`sdimg_<dir>`, or a file with its 96-byte key
`<name>.bin` beside it): only a console opens those, and no console job does it yet. Nothing in the zip is ever
written out under the name it has there.

**To another console** needs an exact copy on this PC. The one button makes it (every save of the game),
downloads the files and opens the transfer with the first; the transfer sends the game's exact copies together.
The account and the user it sends them as are read from the copy, which is right when both consoles use the same
PlayStation account; they can be typed under **The other console uses another PlayStation account**. Both boxes
must be ticked: the other console's saves backed up to the cloud, and its system software up to date.
**Other region**, under Advanced options, asks the console for an exact copy written under another title id, for
a second console that has that game; such a copy is never restored on this console.

**Names and pictures.** A game's name is, in this order: what the console says of an installed game, the table
of PlayStation titles inside MaxPack (`gui/titles`, made from andshrew/PlayStation-Titles), the games MaxPack has
on the console, this PC's library, and last what the game's saves themselves say, which is used only when two
or more of its saves agree and no other game says the same (a lone "Saved data" names no game: it shows by its
title id, with that beside it). The region is the console's, else the table's. The picture is the console's
icon of an installed game, else the icon the console keeps of one of the game's saves (the first six are
tried), else, only with **Covers from the PlayStation Store** on, the store's cover: asked by title id in the
store of the title's region and then the others, then by the other title ids of the same game, kept in the
`covers` folder of MaxPack's data and not asked again. A store that cannot be reached is asked again another
time. With the setting off MaxPack makes no request to the store.

### Watched folder

Settings > Watched folder: **Choose…** picks the folder, the switch turns it on and off, and **Send them
to the console too** sends what it makes. Turning it on, or choosing another folder, takes a snapshot: what is
there then is not new, and **Compress the N already there** converts it when you ask. It works while the window is open,
minimized too: no service stays in the system.

- **What counts:** at the top of the folder only, a dump folder (it has `sce_sys/param.json`; a game
  also its `eboot.bin`, a DLC not), an image (`.exfat`, `.ffpkg`, `.ffpfs`, `.ffpfsc`) or a `.pkg`.
  Its subfolders, other files and what MaxPack writes apart (`*.maxpack-tmp`) are not looked at.
- **When:** the folder is looked at every 5 seconds; what is new goes once nothing new has changed (in
  size, date or number of files) for a minute, all of it at once, so a game and its DLC go together.
- **How:** as if dropped on Convert: its row, its bar and the end card, with the destination, level and
  repair data of Convert, and it makes what the **Convert all to** you last chose says among `.exfat`
  image, `.p5z`, `.ffpkg` image, `.ffpfs`, `.ffpfsc`, `.pkg` and folder (Settings keeps that choice); nothing is asked. It never unpacks: **Original
  dump** is not kept as that choice, and a source that cannot become the saved one (an `.exfat` MaxPack
  made, in a folder watched for `.exfat`) is left as it is, with its row saying why.
- **Its original is always kept,** whatever Settings or the queue it joins say of originals: the watched
  folder only compresses (and sends, when asked), and the row says so. A game whose files changed while it was
  compressed (read through each file before and after) fails, nothing made of it is kept or sent, and it comes
  again once it is whole. Without a destination it waits for one. What
  is in the destination already is skipped ("it is in the destination already"), and nothing is
  replaced, but for one case: a game it compressed well that grew or lost files afterwards (its copy stalled
  for a minute, and went on) is compressed again in place of the `.p5z` it made, while the destination still
  has that very file (the size and date it had, kept in `watched.json`), of the same game in the same version;
  written apart and checked as always, only that `.p5z` is replaced, and the row says "it changed after it
  was compressed: compressed again". At most twice in a row (then "compress it by hand"), never for a change
  of dates alone (nor of a game of one file), nor when its version is not known; the page asks for it apart and
  the window decides it again before anything is made (the game must still be as it was handed over, else it
  comes again) and right before the swap, where it reads what was made and what it would replace: both must be
  the game and version planned, that file still the one it made, the watched folder on; else nothing is
  replaced (the row says so). The `.p5z` replaced goes to the recycle bin as `<name>.p5z.maxpack-old-<date>`, or,
  on a drive without one, stays beside it under that name: never deleted for good. That redo is for a `.p5z` only: an `.exfat` in the destination is "in the
  destination already" and is never made again. A new version of a game (an update dump) whose `.p5z` is in the destination is skipped
  with both versions on its row: **Update the game…** on its card in Details puts it in; an older dump
  is said to be older. Nothing is updated by itself. A game that lacks files of its list (the 1.0.6 check) stays in
  the list with its warning. When a queue of Convert is running, what arrives joins it, with the same
  rules.
- **Never twice:** what ended (compressed, failed, or skipped as in the destination already) is kept in
  `watched.json` next to the settings, with what it was then; it is handed over again only once it changes.
  What never ran (no destination, no room, cancelled, the window closed) is tried again the next time it is
  stable: those waiting in Convert every 30 s and when a destination is chosen, the others in the next run.
- **Still arriving:** on Windows each file is read through itself (a listing may lag behind a file being
  written), and one another program still holds open for writing is still arriving. On Linux, MaxPack looks
  in `/proc` for a file of it that a program of your own user holds open for writing (not the programs of
  other users, nor a writer on another machine of a network share). macOS has no such look: there only the
  quiet minute and the names of downloads tell a file still arriving. All that is pending is looked for in
  `/proc` at once, once per look. A game that waits a couple of minutes for a program writing into it is named
  in Settings ("Waiting for a program that still writes into…"). A `.part`, `.crdownload`,
  `.!qB`, `.!ut` or `.filepart` download, or an empty file in place of a download, is never a game. What systems
  write into folders (`.DS_Store`, `._*`, `Thumbs.db`, `desktop.ini`, `.Spotlight-V100`, `$RECYCLE.BIN`,
  `System Volume Information`...) never makes a dump new or changing. One whose file cannot be opened (not
  because a program writes it) is looked at three times, then left alone, and said, until it changes.
- **Compress the N already there** goes through the same checks: they go once whole, by the next looks.
- **What the window puts there** (a game unpacked to the watched folder, a folder for the console made there) is
  never new to it.
- **To the console too:** each image or `.p5z` the watched folder made goes on to the console of Settings, to
  the drive chosen last, once its queue ends. Its send shows in [Console](#console), on its row (under
  **Other files** when it is not in the library folder): it waits there, without the section opening,
  and goes with its bar and its end card as any send. One made again after its game changed, which the
  console has already, says the console has the older copy: delete it there first, then send it again. A `.pkg`
  it made (with **Convert all to** set to `.pkg`) is not sent: the **Console** tab does not send a `.pkg`; install
  it from a USB drive (see [To: .pkg](#to-pkg)).
- **The folder gone** (a USB drive taken out) is said in Settings, and watching goes on when it is back.
- **A share that drops:** the looks hold nothing else, so closing the window or choosing another folder does
  not wait for a slow listing, and once it is stopped nothing more of it is told; what one listing misses is
  forgotten only once it is missing from 3 in a row, and a listing that fails, an empty one (a share that went
  from its mount point) or one that lists an entry it cannot check forgets nothing.

### Saves (beta)

**Saves**, under **Console** in the sidebar, is in MaxPack 1.7.0 and needs MaxPack for the console 1.6.0 or newer. It uses the pairing of **Console** above. On the left, the **User** of the console, the drive where the console keeps its copies (**Keep backups on**), a search by name or title id and the filters **All**, **With backups**, **PS5** and **PS4**; on the right, the page of the game chosen: **On the console** and **On this PC** with **Keep a copy**, **Undo** after a restore, **Backups of the game** with **Restore**, **Download to PC**, **Upload to console** and **⋯**, **Pass your save to…** (the same game of another region, another user, another console), and **Advanced options**, folded, with the saves one by one, the exact backups, **Other region** and this PC's saves folder. Every button, in order, with what has been tried on a console: [saves.md](saves.md).
**Several games at once.** **Choose several** ticks games of the list (never what belongs to no game), and one action runs on each in the list's order (`savesBatchRun` in `gui/frontend/app.js`). Before each game the console's list is asked again, so a game sees what the ones before it changed. What an action does with a game is decided by `savesBatchStep`: a copy and the exact copy for another console need a save with its image; download and restore take the game's newest copy on the console (never an automatic backup), restore putting each file into the user's own save of the same name; the other region needs exactly one other game on the console that is the same game. Restore and the other region are asked once, with the user and the games named, and the other region only goes to a game the table of titles gives the same concept (never one that is only named alike), never back over a game the same batch already wrote. The batch keeps the user and the drive it began with, whatever the page shows meanwhile. A game that fails is marked and the next one goes on; **Stop** is looked at between games. Each game, as it ends, is one record of the history (`gui/saveshistory.go`: `saves-history.json` in MaxPack's data folder, the newest 500, with when, the action, the title id, the name the list gave it, the result and why).

## 5. Repair data

A `.p5z` can carry standard **PAR2** repair data next to it, and MaxPack repairs a damaged `.p5z` with it
back to the exact bytes it was made with. `maxpack-par2` (par2cmdline-turbo, built from its source) comes
with MaxPack, next to `maxpack-core`; a build of the window without it offers no repair data, and says
why.

- **Which files.** A `.p5z`, and an `.exfat`, `.ffpkg`, `.ffpfs` or `.ffpfsc` MaxPack made. An image of another
  tool gets none ("only a .p5z or an image MaxPack made has repair data"): Add repair data and Repair skip it, and
  say why. What this section says of the `.p5z` goes for a MaxPack image too, with `<name>.exfat.par2`,
  `<name>.exfat.volA+B.par2`, `<name>.exfat.maxpack-par2` and `<name>.exfat.maxpack-repair`; making the
  set and repairing read, and for a repair copy, the whole image.
- **The files.** `<name>.p5z.par2` (a small index) and `<name>.p5z.volA+B.par2` (the recovery data),
  next to the `.p5z`. Keep them with it and copy them with it. Any PAR2 tool reads them.
- **How much.** 1, 5 or 10 % of the `.p5z`: what the set takes, and the most it can repair. The `.p5z` is
  cut into about 4000 blocks, each a whole number of 4 KiB (so a bad sector is in one block) and 32 MiB
  at most; each damaged spot, from one byte to a whole block, uses up one block of the set. Under a
  `.p5z` with repair data, Verify says it: "Repair data: 5 % — can repair up to 200 blocks of 1.3 MB,
  268.8 MB in all".
- **Its own set only.** A set is used only for the `.p5z` it protects: one file of its size and of the
  MD5 of its first 16 KiB (or, when those 16 KiB are damaged, of the MD5 of some of its other blocks).
  Files named as its set that are of another file show "repair data of another file" and are never
  used, nor replaced; ones that cannot be read show so.
- **Repair.** When Verify finds a `.p5z` damaged and it has repair data of its own, **Repair** shows
  under it; **Repair the damaged ones** does it for all of them in the list. MaxPack first checks that
  the drive of the `.p5z` has room for a whole copy of it (plus a margin), and if not, says so with the
  numbers and does not start. The `.p5z` is moved (on its own drive, so at once) into
  `<name>.p5z.maxpack-repair`, where `maxpack-par2` repairs it as par2 does: it keeps the damaged one as
  `<name>.1` and writes the repaired one. `maxpack-core` verifies the repaired one before it takes the
  `.p5z`'s place, and only then does the damaged one go. If it cannot be repaired (too much damage: the
  row says how many more blocks were needed), what was repaired does not verify, or you cancel, the
  `.p5z` goes back exactly as it was. The bar has two steps, **Repairing** and **Verifying**.
- **A repair cut short.** The folder of the repair has a file that says how far it went. At the next
  start MaxPack offers to put the `.p5z` back: the repaired one if it was already verified, else the
  damaged one as it was. A folder that may have a copy of a `.p5z` that is also in its place is kept,
  and said: look at both. Nothing is ever deleted without asking.
- **Add repair data.** In Verify, **Add repair data** gives a set, of the share chosen above it, to every
  `.p5z` in the list: each is verified by `maxpack-core` first, and only a good one gets one. One that
  already has its own of that share keeps it; of another share, it is replaced.
- **Rename.** Rename takes the set with its `.p5z`. The set keeps, inside, the name the `.p5z` had when
  it was made; MaxPack gives `maxpack-par2` the `.p5z` itself, so a renamed one still verifies and
  repairs. In MultiPar or QuickPar, after a rename, add the `.p5z` by hand when they say the file is
  missing.
- **Copy report** says the share of repair data of Settings, never a name.
- **On the console.** MaxPack for the console ignores the `.par2` files: there is no need to copy them
  there.
- **By hand.** The `par2` commands that do the same are in the
  [guide](guide.md#repair-data-with-par2).

## 6. Warnings

- **FAT32.** FAT32 does not take files over 4 GiB, and a `.p5z` or an image can go over that. If the
  destination is FAT32 and the original game, with the DLC that go inside it, is over 4 GiB, MaxPack
  tells you before starting:
  - **Use a folder** switches to "Folder for the PS5", whose parts fit in FAT32;
  - **Go on anyway** tries it. MaxPack never writes more to a `.p5z` than fits in FAT32 (4 GiB minus one
    byte): before going over, it stops, deletes what it wrote and tells you it does not fit.

  For an `.exfat` the test is the size of the image, the game and the room the image takes, against 4
  GiB less one byte, so a game just under 4 GiB may be warned; the warning says so in its own words
  ("the destination is FAT32: if the .exfat passes 4 GiB, the drive refuses it and it is deleted"), and
  a game that cannot fit says "as an .exfat it does not fit in FAT32". **Go on anyway** then runs with no
  size cap (the engine refuses one with an `.exfat`): the drive refuses the write past 4 GiB, and the
  engine deletes the image and tells you. A `.p5z` converted to `.exfat` has a text of its own for it, by
  the size of the image: the `.p5z` can stay, or be converted on an exFAT or NTFS drive. **Use a folder**
  changes the **To** of the big games that pack to **Folder for the PS5** (not kept in Settings) and
  plans again; a `.p5z` or an image converted keeps its **To**, and it is not offered when every big game is a
  conversion.

  An `.ffpkg` is judged as an `.exfat` is, with texts that say `.ffpkg`; an `.ffpfs` and an `.ffpfsc` too, with the
  texts of an image ("if the image passes 4 GiB", "as an .ffpfs or .ffpfsc it does not fit in FAT32").

  With an exFAT USB drive there is no limit.
- **Space.** If what the queue may take on a drive is more than is free there, MaxPack says so before
  it starts, with the numbers, and you can choose another destination or **Start anyway**. With
  **Replace**, the new one and the old one have to fit at the same time: if they do not, that game does
  not start.
- **Replace.** If the game is already at the destination, MaxPack asks before touching anything. If you
  accept, the new one is written apart, in `<destination>.maxpack-tmp` (as every new one is), verified,
  and only then is the old one set aside and deleted. If you cancel, or anything fails (for example, you pull out the USB
  drive), the old one stays intact and with no leftovers.
- **A newer version of a game you already have as a `.p5z`.** Before a game going to `.p5z` starts, MaxPack looks
  for an older `.p5z` of the same game where it goes (the destination, or the game's own folder without one), whatever
  its name. If there is one, it asks: **Update that .p5z** (first, as it is faster: only what changed is added, and its
  DLC stay, as **Update the game…** in Details does), **Compress it whole**, **Skip** or **Cancel**; with several, "The
  same for the others" answers the rest. The game's row then runs as that update (Adding, then Verifying). The watched
  folder asks nothing: its row says it, as before.
- **The source is never the destination.** If they are the same, or the destination is inside the
  source game, it asks for another.
- **Two games with the same ID** going to the same destination are flagged before starting.
- **Names an image cannot hold,** and **not a game.** The image is not made, nothing is written, and the row
  says so (see [To: .exfat](#to-exfat), [To: .ffpkg](#to-ffpkg) and [To: .ffpfs](#to-ffpfs)); a `.p5z` holds
  any name.
- **A file compressed already.** Before **Start**, a row says when MaxPack's `.exfat`, `.ffpkg`, `.ffpfs` or `.p5z` would be
  about the same size as the file or bigger, and a game packed already that it would take about the same;
  it never blocks (see [Convert](#2-convert)).
- **An original kept.** With **Delete the originals once checked**, an original whose image lacks
  files of it stays, and its row says why.
- **A runtime that does not read zstd** in a game that goes into an `.exfat`, an `.ffpkg` or an `.ffpfs` is warned as
  for a folder.
- **No ID.** If a game's `param.json` does not give its ID (TITLE_ID), MaxPack warns you before
  starting for a `.p5z`: MaxPack for the console does not accept a `.p5z` without one. A
  `param.json` with a BOM or with padding at the end is read fine.
- MaxPack never writes to the source game and carries no secret key: to write a package it uses only Sony's public
  RSA moduli. It decrypts nothing, makes no licence and breaks no protection (a package carries the game's
  own licence, and a game without one is refused). The only encryption it reads is that of a debug package (`.pkg`),
  with the passcode it was made with.
