// SPDX-License-Identifier: GPL-3.0-or-later

package main

import "testing"

// powerQueue is a queue of Convert that the user started and that ended, for the checks of When done: the page
// is set to it, and onDone(summary) then says how it ended. The toasts are kept in toasts, and render paints only
// the actions bar (the harness has no sections to paint).
const powerQueue = `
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
