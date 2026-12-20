<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
# Saves: back up, restore, change region and send to another console

> **Beta.** The Saves section is in the pre-releases **MaxPack 1.7.0-beta.2** (PC) and **MaxPack for the console 1.6.0-beta.1**, and it needs both. Some of it has been tried on a real PS5 and some of it has not: every step below says which, and the full list is in [What has been tried](#11-what-has-been-tried). Before you send anything to a console, keep a cloud backup (PS Plus) or a USB copy of that console's saves.

The **Saves** section of the MaxPack window works with the saves of a PS5 that runs MaxPack for the console. With it you can keep copies of a game's saves on the console and on your PC, put a copy back, undo a restore, pass a save to another user of the same console, move a save to the same game of another region, and send a save to another PS5, also one with no jailbreak, through that console's own Data Transfer.

## Contents

1. [What you need](#1-what-you-need)
2. [Get the betas](#2-get-the-betas)
3. [Open Saves](#3-open-saves)
4. [A game's page](#4-a-games-page)
5. [Keep a copy](#5-keep-a-copy)
6. [Put a copy back, and Undo](#6-put-a-copy-back-and-undo)
7. [Copies on this PC](#7-copies-on-this-pc)
8. [Pass your save to another user](#8-pass-your-save-to-another-user)
9. [The same game of another region](#9-the-same-game-of-another-region)
10. [Send a save to another console](#10-send-a-save-to-another-console)
11. [What has been tried](#11-what-has-been-tried)
12. [Common problems](#12-common-problems)
13. [Several games at once, and the history](#13-several-games-at-once-and-the-history)

## 1. What you need

- A PS5 with a jailbreak that runs MaxPack for the console **1.6.0-beta.1**. It was tried on firmware 13.60 with kstuff-ng 1.04; other firmwares and kstuff versions have not been tried.
- MaxPack for the PC **1.7.0-beta.2** on a PC on the same network as the console.
- The PC paired with the console, as for sending games: the console's IP address and its 6-digit pairing code in the **Console** section of the window ([how](guide.md#console-details)). **Receive games from the PC** must be on in the Settings of MaxPack for the console.
- To send a save to another console: a second PS5 on the same network, on the latest system software. It needs no jailbreak.

## 2. Get the betas

Both betas are pre-releases, so the self-update of MaxPack for the console and the **Latest** download links still give the stable versions (1.5.0 for the console, 1.6.0 for the PC). Take the betas by hand:

1. On the PC, open [MaxPack 1.7.0-beta.2](https://github.com/DeLFuS77/maxpack/releases/tag/v1.7.0-beta.2) and download the file for your system, as in [Download and install](guide.md#the-pc).
2. Open [MaxPack for the console 1.6.0-beta.1](https://github.com/DeLFuS77/maxpack-ps5/releases/tag/v1.6.0-beta.1) and download `maxpack.elf`.
3. Send that `maxpack.elf` to the console's ELF loader as always ([how](guide.md#send-maxpackelf)), or put it in the folder of your payload manager in place of the old one.
4. Open the MaxPack page on the console and check that its header says 1.6.0-beta.1.

This version of MaxPack for the console also fixes a hang: on firmware 13.60 with kstuff-ng 1.04, opening MaxPack from the payload manager after playing a game installed from a `.pkg` froze the console. The fix was tried on the build that made it, but not yet on 1.6.0-beta.1 itself, where it was joined with the rest. A `maxpack.elf` sent from the PC keeps the home-screen tile's older copy until MaxPack is started once from a payload folder or updated from its page.

## 3. Open Saves

1. Start MaxPack for the console, then open the MaxPack window on the PC.
2. In the sidebar, under **Console**, open **Saves**. If the PC is not paired yet, it says "Connect to the console first, in the Console section."
3. On the left, choose the **User** of the console whose saves you want, and in **Keep backups on** the drive of the console where the copies go (the internal SSD or one of its drives).
4. The list under it shows every game that has saves on the console, or copies on this PC. Find one by its name or its code (such as `PPSA01234` or `CUSA01234`) in the search box, or narrow the list with **All**, **With backups**, **PS5** and **PS4**.
5. Click a game to open its page on the right.

Each game shows its name, its region and its cover. The console says those of the games that are installed. For a game that is no longer installed, a table of 71,942 PS5 and PS4 titles that comes with MaxPack gives its name, and the icon the console keeps of one of its saves gives the picture. If some games still have no image, the window offers **Use the store's covers**: that turns on **Covers from the PlayStation Store** in Settings, which is off as it comes. With it on, MaxPack asks the store for the cover of each game that has none, by the game's code, once, and keeps it on this PC; the store learns which codes were asked.

## 4. A game's page

From top to bottom:

- **On the console** and **On this PC**, side by side. The first says when the game last saved and how many copies the console has, with the **Keep a copy** button; the second says how many copies this PC has, with **Open folder**. The arrows between them move while a copy goes from one place to the other.
- **Undo**, when a restore was made: see [section 6](#6-put-a-copy-back-and-undo).
- **Backups of the game**: every copy of this game, newest first, wherever it is. Each one is tagged **Console**, **On this PC** or both, **Another user's** when it was made from another user, and **Exact** for an exact backup. Next to it: **Restore** (copies on the console), **Download to PC** (copies on the console that are not on this PC), **Upload to console** (copies on this PC that are not on the console), and **⋯** for the rest. Past the fourth copy, the older ones are folded under **Older**.
- **Pass your save to…**: the same game of another region, another user, another console. See sections [8](#8-pass-your-save-to-another-user), [9](#9-the-same-game-of-another-region) and [10](#10-send-a-save-to-another-console).
- **Advanced options**, folded: the game's saves one by one (most games have more than one: a save, an autosave, a profile), with a button for each kind of backup, the automatic backups, the files on this PC, and this PC's saves folder.

Close the game on the console before you make a copy or restore one; while it runs, the window says "Close the game on the console first."

## 5. Keep a copy

Press **Keep a copy** under **On the console**. The console copies the whole game at once (each of its saves: the save, its autosave, its profile) and checks each copy before it counts. The bar at the top says what it is doing; the new copy then shows first in **Backups of the game**. *Tried on a console.*

There are two kinds of copy, and the window chooses the right one for each button:

| Kind | What it is | Where it can go back |
|---|---|---|
| **A copy for another user** (what **Keep a copy** makes) | The files inside the save. | Any user of this console, after the console signs it again for that user, and the same game of another region. It is also the kind the editor opens. |
| **An exact backup** (tag **Exact**) | The save as the console keeps it, sealed. | This console, this user and this save; and another console, with [To another console](#10-send-a-save-to-another-console). |

To make exact backups, open **Advanced options** and press **Back up the whole game**, or **Backup** next to one save. **Copy for another user** next to one save makes a copy of that save alone.

## 6. Put a copy back, and Undo

1. In **Backups of the game**, press **Restore** on the copy you want (it must be on the console: if it is only on this PC, press its **Upload to console** first).
2. The dialog shows the game, the **User** and, for a single save, the **Save** it goes into, and says which saves it replaces. Change them if you want, then press **Restore**.
3. The console first keeps the save it is about to replace as an **automatic backup**, then writes the copy, checks it and puts it in place.

When it ends, the page offers **Undo** ("A copy was restored on …"): it puts back what that restore wrote over. The automatic backups are also listed under **Advanced options**, next to each save, under **Automatic**. *Restoring a copy was tried on a console; Undo has not been tried on a console yet.*

A copy only goes into a save that already exists. If the window says "Play and save once in this game with that user first.", start the game with that user, let it save once, close it and try again.

## 7. Copies on this PC

The copies on this PC are kept in `Documents\MaxPack\Saves` (or the folder you choose under **Advanced options**, in **The saves folder of this PC**). Each one is a `.mpsave` file; do not rename them, MaxPack reads what each one is from its name.

- **Download to PC** on a copy in **Backups of the game** brings the whole copy to this PC as **one zip**. *Tried on a console.* Under **Advanced options**, **Download to PC** next to one backup brings that backup alone, as a `.mpsave` file.
- **Upload to console** on a copy that is only on this PC sends it back to the console, the zip whole. You can also drop a `.mpsave` on the section, or press **Upload a backup…** under **Advanced options**. *Not tried on a console yet.*
- **⋯** › **Unzip** takes the backups out of a zip into the same folder, without writing over anything.

## 8. Pass your save to another user

Under **Pass your save to…**, press **The user** with the other user's id (it shows for each user of this console who has a save of this game). MaxPack makes a copy for another user of each save of the game, then opens the restore dialog with that user chosen. Press **Restore**: the console signs the save again for that user and keeps the save it replaces as an automatic backup.

The other user must have played and saved this game once. *Not tried on a console yet.*

## 9. The same game of another region

A game has another code in each region (a European and an American copy of the same game have different `PPSA` or `CUSA` codes), and a save carries the code of its game, so the other region's copy does not see it. MaxPack can give the save the other code. There are two ways.

### Way 1: on this console (both games installed)

Use it when the console with the jailbreak has both copies of the game, the one with your save and the other region's. *Tried on a console:* the saves of `PPSA07642` restored into `PPSA03396`, which then loaded them.

1. Install the other region's copy of the game on this console, start it with your user, let it save once and close it.
2. In **Saves**, press **Read again** and open the game that has your save. Under **Pass your save to…** a new button shows: **The version** and the other copy's region.
3. Press it. MaxPack makes a copy for another user of each save of the game, then opens the restore dialog on the other region's game. Check the **Game** and the **User**, and press **Restore**.
4. Start the other region's copy: it loads your save. If it does not, the save it had was kept as an automatic backup: press **Undo**, or restore that backup from **Advanced options**.

The other button, **Bring the save of version** and a region, does the same the other way round: it brings the other copy's save into this one.

The same works by hand: **Restore** on a copy for another user, and in the dialog choose the other game in **Game** (**Other games…** lists all of them). For a PS4 game (`CUSA`), this way is the one to use. A game may keep its region inside its own data, so a few games may not take a save from another region even with the right code. *A PS4 save moved this way has not been tried on a console yet.*

### Way 2: a copy for another console ("Other region")

Use it when the other region's copy of the game is on another console, for example a PS5 with no jailbreak. It works for PS5 saves (`PPSA`) only. *Not tried on a console yet*: the copy keeps a piece of the original game's data, and the other game may not accept it. If you can, use way 1 and then send the save as in [section 10](#10-send-a-save-to-another-console).

1. Open the game, then **Advanced options**. Next to each save, press **Other region**.
2. Type the code of the same game in the other region: four letters and five digits, such as `PPSA03396`. If you do not know it, look the game up by name in a list of PlayStation title ids. Press **Make the backup**. The save itself does not change.
3. Repeat for each save of the game.
4. The new backups carry the other code, so they are listed under the game with that code, or under **Backups with no save** when this console has no save of it. Press **Download to PC** on each of them.
5. Open the game with the other code in the list (it now has copies on this PC) and, on its copy, press **⋯** › **To another console**; then go on as in [section 10](#10-send-a-save-to-another-console), from step 3. These backups cannot be restored on this console: the window says "This backup is for another console: send it with “To another console”."

## 10. Send a save to another console

MaxPack can send a game's saves to a second PS5, also one with **no jailbreak**: the window poses as a PS5 in the other console's Data Transfer, and the other console finds it on the network by itself. *Tried on a console:* the saves of a game sent from a PS5 with MaxPack to a second PS5 with no jailbreak, both with the same PlayStation account, and the game there loaded them. It works for PS5 games; for a PS4 game the button does not show.

### Before you start

- **Back up the other console's saves** to the cloud (PS Plus) or to USB. Data Transfer can write over them.
- The other console must be on the **latest system software**, and on the same network as the PC.
- If the other console already has a save of that game, delete it there first; otherwise its Data Transfer says that there is nothing to transfer.
- Both consoles should use the **same PlayStation account**. Then there is nothing to type. Another account is offered in the dialog (its account id and user id in hexadecimal) but has not been tried, and the save may not open there.

### Steps

1. In **Saves**, open the game and close it on the console that has the jailbreak.
2. Under **Pass your save to…**, press **To another console** ("Without a jailbreak too"). MaxPack makes an exact backup of each save of the game and downloads it to this PC.
3. The dialog **Send this save to another console?** shows three steps: **Copy ready**, **On the other console**, **Choose MaxPack**. Tick **I backed up the other console's saves to the cloud** and **The other console is on the latest system software**, then press **Send**.
4. On the other console, open **Settings › System › System Software › Data Transfer**. It finds **MaxPack** on the network: choose it, and choose the save when it asks what to transfer.
5. The other console restarts by itself at the end of the transfer. **Do not touch its power button** until it is back.
6. Start the game on the other console: your save is there.

*The one-button chain of step 2 has not been tried on a console as one button yet.* What was tried is the same thing step by step, which you can also do yourself: open **Advanced options**, press **Back up the whole game**, then **Download to PC** next to each of the new backups (not on the copy in **Backups of the game**, which comes down as a zip: if you did that, press **⋯** › **Unzip** on it first). Then, in **Backups of the game**, press **⋯** › **To another console** on that copy, and go on from step 3.

### A save you changed

**To another console** sends exact backups. To send a save you restored from a copy for another user, or changed with the editor, restore it on the console with the jailbreak first, then make a new exact backup of it and send that one. Sending a save rebuilt that way was tried on a console.

## 11. What has been tried

On one PS5 on firmware 13.60 with kstuff-ng 1.04, with a second PS5 with no jailbreak on the latest system software:

**Tried on a console**
- A copy of a whole game, and its restore.
- A game's saves passed to the same game of another region (way 1, `PPSA07642` into `PPSA03396`), which then loaded them.
- A game's copies downloaded to the PC as one zip.
- The names, regions and covers of the games.
- A game's saves sent to the second PS5, step by step, with the same PlayStation account on both; the game there loaded them.

**Not tried on a console yet**
- **To another console** as one button.
- A backup made under another code (way 2) and sent to the second console.
- A copy uploaded from the PC to the console.
- A save passed to another user.
- **Undo**.
- A PS4 save moved to another region's game.
- Sending to a console that uses another PlayStation account.
- The fix for the hang after playing a game installed from a `.pkg`, on 1.6.0-beta.1 itself (it was tried on the build that made it).

If you try one of these, say how it went in an issue: [PC](https://github.com/DeLFuS77/maxpack/issues) or [console](https://github.com/DeLFuS77/maxpack-ps5/issues), in English or Spanish.

## 12. Common problems

**"Connect to the console first, in the Console section."** Pair the PC with the console in **Console** ([how](guide.md#console-details)) and check that MaxPack for the console is open.

**"MaxPack on the console is too old for saves: update it."** Send MaxPack for the console 1.6.0-beta.1, as in [section 2](#2-get-the-betas). Its self-update does not offer a beta.

**"Close the game on the console first."** Close the game completely (not only rest mode) and try again.

**"Play and save once in this game with that user first."** / **"That user has no save of this game: play and save once first."** A copy goes into a save that exists. Start the game with that user, let it save, close it.

**"A backup goes back only to the console that made it."** / **"A backup goes back only to its own save."** It is an exact backup. Use a copy for another user (**Keep a copy**) to restore into another user, another save or another console's game.

**"This backup is for another console: send it with “To another console”."** It was made with **Other region**: download it and send it as in [section 10](#10-send-a-save-to-another-console).

**"There is not enough free space on the console."** Free some space on the drive chosen in **Keep backups on**, or choose another drive there.

**The other console does not find MaxPack in Data Transfer.** Check that the PC and the other console are on the same network, that the MaxPack window stays open while it sends, and that the PC's firewall lets MaxPack answer on the network. If the window says "Could not find this PC's address toward the console.", check the PC's network connection.

**The other console says there is nothing to transfer.** It already has a save of that game: back it up, delete it there, and send again.

**"The transfer did not finish."** Sending only reads the saves of the console with the jailbreak, so nothing changes there. Let the other console finish what it is doing, then try again.

**"The backup is damaged or incomplete."** Use another copy of the game; the console never restores a copy that does not pass its check.

## 13. Several games at once, and the history

This part is newer than the betas above and has not been tried on a console yet.

**Choose several**, over the list of games, puts a tick beside each game. Tick the ones you want (the search and the filters still work, and **Choose all** ticks the games shown). A bar under the list says how many are chosen and has one button for each thing it can do with all of them, one game after another:

- **Keep a copy**: a copy of each game, as the button of a game's page makes it.
- **Download to this PC**: the newest copy of each game, as one zip for each.
- **Restore the last copy**: the newest copy of each game back over its own save. It asks once, before it starts, naming the user and the games; the console keeps what each restore writes over, so **Undo** on the game's page still works.
- **Pass to the other region**: for each game the console also has in one other region, its save goes over the save of that one. A game with two or more other regions, or one MaxPack is not sure is the same game, is skipped: do it from the game's page, where you choose. When both regions of a game are ticked, only the first in the list is passed.
- **Prepare for another console**: an exact copy of each PS5 game is made and brought to this PC. Sending is still done from each game's page (section 10), one game at a time.

While it works, one window shows which game it is on and how many are done. **Stop** lets the game at work finish and leaves the rest. A game that fails does not stop the others, and a game that has nothing for that action (no save, or no copy) is skipped and says why. At the end the window lists how each game ended, and **Try the failed ones again** repeats only those, and only what was left of each. All of it is done as the user and on the drive chosen when it started.

**History**, beside Choose several, lists what was done: the date, the game, what was asked and how it ended, with the reason when it did not go. Search it by game or title id, or show only what went well, what had a problem or what was skipped. It is kept on this PC only, and holds the newest 500 lines.
