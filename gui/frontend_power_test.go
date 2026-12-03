// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// powerQueue is a queue of Convert that the user started and that ended, for the checks of When done: the page
// is set to it, and onDone(summary) then says how it ended. The toasts are kept in toasts, and render paints only
// the actions bar (the harness has no sections to paint). The banner starts over the window: the body takes it
// back with insertBefore, and the open dialogs are found as the page looks for them.
const powerQueue = `
  document.body.insertBefore = node => { node.parentNode = document.body; };
  document.querySelectorAll = selector => (selector === "dialog[open]" ? [$("warn-dialog"), $("done-dialog")].filter(dialog => dialog.open) : []);
  $("shutdown-banner").parentNode = document.body;
  for (const id of ["done-dialog", "warn-dialog"]) {
    const dialog = $(id);
    dialog.tagName = "DIALOG";
    dialog.append = node => { node.parentNode = dialog; };
    dialog.contains = node => !!node && node.parentNode === dialog;
  }
  const toasts = [];
  toast = text => toasts.push(text);
  render = () => { paintStart(); paintSummary(); };
  $("shutdown-banner").hidden = true;
  state.setup = { hibernate: true, coreVersion: "maxpack-core 1.0.0" };
  state.section = "convert";
  const queueOf = watched => { state.busy = true; state.job = { section: "convert", mode: "p5z", rows: [], running: true, watched: !!watched }; calls.length = 0; };
`

// TestPageWhenDoneHidden: the When done choice shows where a queue runs, and not with the watched folder on, in
// Rename, or while a watched queue runs; Hibernate only where the PC can; Close open programs only to shut down,
// and never on macOS.
func TestPageWhenDoneHidden(t *testing.T) {
	runPage(t, powerQueue+`
  for (const key of ["whenDone", "whenDoneNothing", "whenDoneOff", "whenDoneHibernate", "shutdownForce", "shutdownForceHint", "keepOn", "hibernateFailed"])
    if (typeof t(key) !== "string" || !t(key)) say("no text " + key);
  for (const key of ["shutdownIn", "hibernateIn", "shutdownFailed"]) if (typeof t(key) !== "function") say("no text " + key);
  render();
  if ($("when-done-row").hidden) say("When done is hidden in Convert");
  if ($("when-done-hibernate").hidden) say("Hibernate is hidden where the PC can hibernate");
  if (!$("shutdown-force-row").hidden) say("Close open programs shows for Do nothing");
  $("when-done").value = "off";
  render();
  if ($("shutdown-force-row").hidden) say("Close open programs is hidden for Shut down");
  $("when-done").value = "hibernate";
  render();
  if (!$("shutdown-force-row").hidden) say("Close open programs shows for Hibernate");
  state.settings.ConsoleIP = "192.168.1.20";
  state.settings.ConsoleCode = "482913";
  for (const section of ["verify", "console"]) {
    state.section = section;
    render();
    if ($("when-done-row").hidden) say("When done is hidden in " + section);
  }
  state.section = "rename";
  render();
  if (!$("when-done-row").hidden) say("When done shows in Rename");
  state.section = "convert";
  state.settings.WatchOn = true;
  render();
  if (!$("when-done-row").hidden) say("When done shows with the watched folder on");
  state.settings.WatchOn = false;
  queueOf(true);
  render();
  if (!$("when-done-row").hidden) say("When done shows while a watched queue runs");
  queueOf(false);
  render();
  if ($("when-done-row").hidden) say("When done is hidden while a queue runs");
  state.busy = false;
  state.job = null;
  // macOS: no choice to close the programs
  navigator.platform = "MacIntel";
  $("when-done").value = "off";
  render();
  if (!$("shutdown-force-row").hidden) say("Close open programs shows on macOS");
  navigator.platform = "Win32";
  // a PC that cannot hibernate: the choice goes, and so does a Hibernate chosen
  state.setup = { hibernate: false, coreVersion: "maxpack-core 1.0.0" };
  $("when-done").value = "hibernate";
  render();
  if (!$("when-done-hibernate").hidden) say("Hibernate shows where the PC cannot hibernate");
  if ($("when-done").value !== "") say("Hibernate stays chosen where the PC cannot: " + $("when-done").value);
`)
}

// TestPageShutdownAfterQueue: with Shut down chosen, a queue that ends asks the window to shut the PC down in 60 s,
// and the banner counts them; Close open programs goes with it.
func TestPageShutdownAfterQueue(t *testing.T) {
	runPage(t, powerQueue+`
  $("when-done").value = "off";
  queueOf(false);
  onDone({ Done: 1, Failed: 0, Skipped: 0 });
  if (!calls.includes("ShutDownIn [60,false]")) say("the window was not asked to shut down: " + calls);
  if ($("shutdown-banner").hidden) say("no banner");
  if ($("shutdown-text").textContent !== t("shutdownIn")(60)) say("the banner says: " + $("shutdown-text").textContent);
  if (!state.shutdownAt) say("no time to shut down at");
  keepOn();
  // with failed games too, and closing the programs
  $("shutdown-force").checked = true;
  queueOf(false);
  onDone({ Done: 0, Failed: 2, Skipped: 0 });
  if (!calls.includes("ShutDownIn [60,true]")) say("failed games, forced: " + calls);
  keepOn();
  // with Do nothing, nothing
  $("when-done").value = "";
  queueOf(false);
  onDone({ Done: 1, Failed: 0, Skipped: 0 });
  if (calls.some(call => /^(ShutDownIn|HibernateIn)/.test(call)) || !$("shutdown-banner").hidden) say("Do nothing shut down: " + calls);
`)
}

// TestPageHibernateAfterQueue: with Hibernate chosen, the window is asked to hibernate in 60 s.
func TestPageHibernateAfterQueue(t *testing.T) {
	runPage(t, powerQueue+`
  $("when-done").value = "hibernate";
  queueOf(false);
  onDone({ Done: 1, Failed: 0, Skipped: 0 });
  if (calls.filter(call => /^(ShutDownIn|HibernateIn)/.test(call)).join() !== "HibernateIn [60]") say("the window was not asked to hibernate: " + calls);
  if ($("shutdown-banner").hidden || $("shutdown-text").textContent !== t("hibernateIn")(60)) say("the banner says: " + $("shutdown-text").textContent);
`)
}

// TestPageNoShutdownAfterCancel: a queue the user cancelled, a watched one, or any with the watched folder on, never
// shuts the PC down; nor does one that ends with sends waiting, which go then.
func TestPageNoShutdownAfterCancel(t *testing.T) {
	runPage(t, powerQueue+`
  $("when-done").value = "off";
  const asked = () => calls.some(call => /^(ShutDownIn|HibernateIn)/.test(call)) || !$("shutdown-banner").hidden || state.shutdownAt;
  queueOf(false);
  cancelQueue();
  onDone({ Done: 1, Failed: 0, Skipped: 0, Cancelled: 3 });
  if (asked()) say("a cancelled queue shuts down: " + calls);
  queueOf(true);
  onDone({ Done: 1, Failed: 0, Skipped: 0 });
  if (asked()) say("a watched queue shuts down: " + calls);
  state.settings.WatchOn = true;
  queueOf(false);
  onDone({ Done: 1, Failed: 0, Skipped: 0 });
  if (asked()) say("a queue with the watched folder on shuts down: " + calls);
  state.settings.WatchOn = false;
  // a send waits for the queue: it goes, and the PC stays on
  window.answers = { Plan: [{ Item: { Name: "Iron Bay" }, Block: "", Warnings: [], Replace: null }], Space: [], Start: null };
  state.lists.console = [{ path: "D:/lib/B.p5z", item: { Path: "D:/lib/B.p5z", Kind: "p5z" }, game: { Kind: "p5z", Name: "Iron Bay", TitleID: "PPSA01235" }, state: "waiting", sendWait: { drive: "usb0", auto: false } }];
  queueOf(false);
  onDone({ Done: 1, Failed: 0, Skipped: 0 });
  for (let n = 0; n < 50; n++) await null;
  if (calls.some(call => /^(ShutDownIn|HibernateIn)/.test(call))) say("it shut down with a send waiting: " + calls);
`)
}

// TestPageNoShutdownWhenNothingRan: a queue where no game was even tried never shuts the PC down.
func TestPageNoShutdownWhenNothingRan(t *testing.T) {
	runPage(t, powerQueue+`
  $("when-done").value = "off";
  queueOf(false);
  onDone({ Done: 0, Failed: 0, Skipped: 0, Cancelled: 0 });
  if (calls.some(call => /^(ShutDownIn|HibernateIn)/.test(call)) || !$("shutdown-banner").hidden) say("nothing ran and it shuts down: " + calls);
  // skipped games were tried
  queueOf(false);
  onDone({ Done: 0, Failed: 0, Skipped: 1 });
  if (!calls.includes("ShutDownIn [60,false]")) say("skipped games, and it stays on: " + calls);
`)
}

// TestPageKeepOn: Keep it on asks the window to stay on and the banner goes; so does a queue started during the
// count, and the window calling it off (shutdown:cancelled).
func TestPageKeepOn(t *testing.T) {
	runPage(t, powerQueue+`
  $("when-done").value = "off";
  queueOf(false);
  onDone({ Done: 1, Failed: 0, Skipped: 0 });
  calls.length = 0;
  keepOn();
  if (calls.join() !== "CancelShutDown") say("Keep it on asks: " + calls);
  if (!$("shutdown-banner").hidden || state.shutdownAt) say("the banner stays after Keep it on");
  // a queue started during the count
  queueOf(false);
  onDone({ Done: 1, Failed: 0, Skipped: 0 });
  calls.length = 0;
  state.busy = false;
  state.settings.LastDest = "D:/out";
  state.lists.convert = [{ path: "D:/g/Iron Bay", game: { Kind: "folder", Name: "Iron Bay", TitleID: "PPSA01235" }, to: "p5z", state: "" }];
  await startQueue();
  if (!calls.includes("CancelShutDown") || !$("shutdown-banner").hidden) say("a queue started during the count: " + calls);
  // the window called it off
  state.busy = false;
  queueOf(false);
  onDone({ Done: 1, Failed: 0, Skipped: 0 });
  calls.length = 0;
  onShutdownCancelled();
  if (!$("shutdown-banner").hidden || state.shutdownAt) say("the banner stays after shutdown:cancelled");
  if (calls.length) say("shutdown:cancelled asks the window: " + calls);
`)
}

// TestPageShutdownFailed: the PC did not shut down (or hibernate) once the count ended: the status and a toast say
// so, with why when the window knows. A failure told when no count ended (one of before Keep it on) is not said.
func TestPageShutdownFailed(t *testing.T) {
	runPage(t, powerQueue+`
  $("when-done").value = "off";
  queueOf(false);
  onDone({ Done: 1, Failed: 0, Skipped: 0 });
  state.shutdownAt = Date.now();
  onShutdownFailed("");
  if ($("status").textContent !== t("shutdownFailed")(false)) say("the status: " + $("status").textContent);
  if (toasts[toasts.length - 1] !== t("shutdownFailed")(false)) say("the toast: " + toasts);
  if (!$("shutdown-banner").hidden || state.shutdownAt) say("the banner stays after it failed");
  render();
  if ($("status").textContent !== t("shutdownFailed")(false)) say("the status once painted again: " + $("status").textContent);
  // forced, with why
  $("shutdown-force").checked = true;
  queueOf(false);
  onDone({ Done: 1, Failed: 0, Skipped: 0 });
  state.shutdownAt = Date.now();
  onShutdownFailed("access denied");
  if (!$("status").textContent.startsWith(t("shutdownFailed")(true)) || !$("status").textContent.includes("access denied")) say("forced: " + $("status").textContent);
  // hibernate
  $("when-done").value = "hibernate";
  queueOf(false);
  onDone({ Done: 1, Failed: 0, Skipped: 0 });
  state.shutdownAt = Date.now();
  onShutdownFailed("");
  if ($("status").textContent !== t("hibernateFailed")) say("hibernate: " + $("status").textContent);
  // kept on, or still counting: a late failure is not said
  toasts.length = 0;
  $("when-done").value = "off";
  queueOf(false);
  onDone({ Done: 1, Failed: 0, Skipped: 0 });
  keepOn();
  onShutdownFailed("");
  queueOf(false);
  onDone({ Done: 1, Failed: 0, Skipped: 0 });
  onShutdownFailed("");
  if (toasts.length || $("shutdown-banner").hidden) say("a late failure is said: " + toasts);
`)
}

// TestPageWatchStopsShutdown: turning the watched folder on during the count keeps the PC on.
func TestPageWatchStopsShutdown(t *testing.T) {
	runPage(t, powerQueue+`
  $("when-done").value = "off";
  queueOf(false);
  onDone({ Done: 1, Failed: 0, Skipped: 0 });
  if (!state.shutdownAt) say("no count");
  calls.length = 0;
  state.settings.WatchFolder = "D:/watch";
  $("pref-watch").checked = true;
  toggleWatch();
  if (!calls.includes("CancelShutDown") || !$("shutdown-banner").hidden || state.shutdownAt) say("the watched folder turned on, and the count goes on: " + calls);
  if (!state.settings.WatchOn) say("the watched folder is not on");
  // turned off, nothing is asked
  calls.length = 0;
  $("pref-watch").checked = false;
  toggleWatch();
  if (calls.includes("CancelShutDown")) say("turned off, it asks: " + calls);
`)
}

// TestPageShutdownForceMac: on macOS the PC is never asked to close the open programs, even with the box checked.
func TestPageShutdownForceMac(t *testing.T) {
	runPage(t, powerQueue+`
  navigator.platform = "MacIntel";
  $("when-done").value = "off";
  $("shutdown-force").checked = true;
  queueOf(false);
  onDone({ Done: 1, Failed: 0, Skipped: 0 });
  if (!calls.includes("ShutDownIn [60,false]")) say("macOS, the box checked: " + calls);
`)
}

// countingOff starts a count to shut the PC down after a Convert queue, with the dialogs of the harness keeping
// which node is in them (powerQueue).
const countingOff = `
  $("when-done").value = "off";
  queueOf(false);
  onDone({ Done: 1, Failed: 0, Skipped: 0 });
  if (!state.shutdownAt) say("no count");
`

// TestPageCountOverDialog: the end card (a modal dialog) leaves the rest of the window inert, so the count and Keep it
// on go into the dialog on top while it is open, and back over the window once the count ends.
func TestPageCountOverDialog(t *testing.T) {
	runPage(t, powerQueue+countingOff+`
  if (!$("done-dialog").open) say("no end card");
  if ($("shutdown-banner").parentNode !== $("done-dialog")) say("the count is not in the end card");
  // a question asked during the count takes it, and gives it back once answered
  const asked = ask($("warn-dialog"));
  if ($("shutdown-banner").parentNode !== $("warn-dialog")) say("the count is not in the question");
  $("warn-dialog").open = false;
  onDialogClosed();
  await null;
  if ($("shutdown-banner").parentNode !== $("done-dialog")) say("the count did not go back to the end card");
  // Keep it on, from the end card, keeps the PC on, and the banner goes back over the window
  calls.length = 0;
  keepOnChosen();
  if (!calls.includes("CancelShutDown")) say("Keep it on from the end card: " + calls);
  if ($("shutdown-banner").parentNode !== document.body || !$("shutdown-banner").hidden) say("the banner stays in the end card");
`)
}

// TestPageWhenDoneChangedDuringCount: a choice changed during the count starts it again with it; Do nothing keeps the
// PC on.
func TestPageWhenDoneChangedDuringCount(t *testing.T) {
	runPage(t, powerQueue+countingOff+`
  calls.length = 0;
  $("shutdown-force").checked = true;
  whenDoneChanged();
  if (!calls.includes("ShutDownIn [60,true]")) say("Close open programs checked during the count: " + calls);
  calls.length = 0;
  $("when-done").value = "hibernate";
  whenDoneChanged();
  if (!calls.includes("HibernateIn [60]") || $("shutdown-text").textContent !== t("hibernateIn")(60)) say("Hibernate chosen during the count: " + calls);
  if (!state.shutdownAt) say("no count after the choice changed");
  calls.length = 0;
  $("when-done").value = "";
  whenDoneChanged();
  if (calls.join() !== "CancelShutDown" || state.shutdownAt) say("Do nothing chosen during the count: " + calls);
  // with no count, a change asks nothing
  calls.length = 0;
  $("when-done").value = "off";
  whenDoneChanged();
  if (calls.length) say("a change with no count asks: " + calls);
`)
}

// TestPageShutdownForceWindowsOnly: Close open programs is a choice of Windows only; on Linux it is hidden and the
// PC is never asked to close the programs.
func TestPageShutdownForceWindowsOnly(t *testing.T) {
	runPage(t, powerQueue+`
  navigator.platform = "Linux x86_64";
  $("when-done").value = "off";
  render();
  if (!$("shutdown-force-row").hidden) say("Close open programs shows on Linux");
  $("shutdown-force").checked = true;
  queueOf(false);
  onDone({ Done: 1, Failed: 0, Skipped: 0 });
  if (!calls.includes("ShutDownIn [60,false]")) say("Linux, the box checked: " + calls);
  keepOn();
  navigator.platform = "Win32";
  $("when-done").value = "off";
  render();
  if ($("shutdown-force-row").hidden) say("Close open programs is hidden on Windows");
`)
}

// TestPageKeepOnResets: Keep it on, and turning the watched folder on, set When done back to Do nothing, so a later
// short queue never shuts the PC down by surprise.
func TestPageKeepOnResets(t *testing.T) {
	runPage(t, powerQueue+countingOff+`
  keepOnChosen();
  if ($("when-done").value !== "") say("Keep it on leaves the choice: " + $("when-done").value);
  queueOf(false);
  onDone({ Done: 1, Failed: 0, Skipped: 0 });
  if (state.shutdownAt) say("a queue after Keep it on shuts down");
  $("when-done").value = "hibernate";
  state.settings.WatchFolder = "D:/watch";
  $("pref-watch").checked = true;
  toggleWatch();
  if ($("when-done").value !== "") say("the watched folder turned on leaves the choice: " + $("when-done").value);
`)
}

// TestPageOtherWorkKeepsOn: a queue the user starts stops the count before it asks where to write; so do Estimate and
// Rename.
func TestPageOtherWorkKeepsOn(t *testing.T) {
	runPage(t, powerQueue+countingOff+`
  calls.length = 0;
  state.busy = false;
  state.settings.LastDest = "";
  window.answers = { ChooseDest: "" };
  state.lists.convert = [{ path: "D:/g/Iron Bay", game: { Kind: "folder", Name: "Iron Bay", TitleID: "PPSA01235" }, to: "p5z", state: "" }];
  await startQueue();
  if (calls.indexOf("CancelShutDown") < 0 || calls.indexOf("CancelShutDown") > calls.indexOf("ChooseDest")) say("a queue started stops the count after asking: " + calls);
  // Estimate
  queueOf(false);
  onDone({ Done: 1, Failed: 0, Skipped: 0 });
  calls.length = 0;
  window.answers = { EstimateGames: [] };
  state.lists.convert = [{ section: "convert", path: "D:/g/Iron Bay", item: { Path: "D:/g/Iron Bay", Kind: "folder" }, game: { Kind: "folder", Name: "Iron Bay", TitleID: "PPSA01235", OriginalSize: 1, Destinations: ["p5z"] }, to: "p5z", state: "" }];
  state.lists.convert.forEach(row => { if (!estimable(row)) say("the row cannot be estimated"); });
  await estimateAll();
  if (!calls.includes("CancelShutDown") || state.shutdownAt) say("Estimate during the count: " + calls);
  // Rename
  queueOf(false);
  onDone({ Done: 1, Failed: 0, Skipped: 0 });
  calls.length = 0;
  window.answers = { Rename: [] };
  state.busy = false;
  state.job = null;
  state.lists.rename = [{ path: "D:/g/A", item: { Path: "D:/g/A", Kind: "folder" }, game: { Kind: "folder", Name: "A", TitleID: "PPSA01236" }, renameTo: "B", state: "" }];
  await renameAll();
  if (!calls.includes("CancelShutDown") || state.shutdownAt) say("Rename during the count: " + calls);
`)
}

// TestPageCountReadOnce: the count is said once as it starts, in a live node of its own, not at every second.
func TestPageCountReadOnce(t *testing.T) {
	runPage(t, powerQueue+countingOff+`
  if ($("shutdown-said").textContent !== t("shutdownIn")(60)) say("the count is not said: " + $("shutdown-said").textContent);
  keepOn();
  if ($("shutdown-said").textContent) say("the count is still said once kept on");
`)
	page, err := os.ReadFile(filepath.Join("frontend", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	banner := regexp.MustCompile(`<div id="shutdown-banner"[^\n]*`).Find(page)
	if banner == nil {
		t.Fatal("no banner")
	}
	if open := regexp.MustCompile(`^<div[^>]*>`).Find(banner); strings.Contains(string(open), "role=") || strings.Contains(string(open), "aria-live") {
		t.Errorf("the banner is a live region, read again at every second: %s", open)
	}
	if !regexp.MustCompile(`<span id="shutdown-text" aria-hidden="true">`).Match(banner) {
		t.Errorf("the seconds are read: %s", banner)
	}
	if !regexp.MustCompile(`<span id="shutdown-said" class="visually-hidden" role="status">`).Match(banner) {
		t.Errorf("no live node said once: %s", banner)
	}
}
