// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// pageTree is the body of index.html as nested arrays, [tag, attributes, children] with a string for each text, for
// the checks of the help to build a document of the real page from.
func pageTree(t *testing.T) any {
	t.Helper()
	page, err := html.Parse(strings.NewReader(readPage(t, "index.html")))
	if err != nil {
		t.Fatal(err)
	}
	var convert func(node *html.Node) any
	convert = func(node *html.Node) any {
		if node.Type == html.TextNode {
			return node.Data
		}
		attrs := map[string]string{}
		for _, a := range node.Attr {
			attrs[a.Key] = a.Val
		}
		children := []any{}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == html.ElementNode || child.Type == html.TextNode {
				children = append(children, convert(child))
			}
		}
		return []any{node.Data, attrs, children}
	}
	var body *html.Node
	walk(page, func(node *html.Node) {
		if node.Type == html.ElementNode && node.Data == "body" {
			body = node
		}
	})
	if body == nil {
		t.Fatal("index.html has no body")
	}
	return convert(body)
}

// runHelpPage runs checks (see pageHarness) with the page's own body in the document: helpFixture builds it from
// pageTree, which the harness reads from a file given after the checks.
func runHelpPage(t *testing.T, checks string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node: the page's script cannot be run")
	}
	tree, err := json.Marshal(pageTree(t))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "page.json")
	if err := os.WriteFile(file, tree, 0o644); err != nil {
		t.Fatal(err)
	}
	harness := strings.Replace(pageHarness, "vm.createContext(context);", `context.pageTree = JSON.parse(fs.readFileSync(process.argv[3], "utf8"));
vm.createContext(context);`, 1)
	out, err := exec.Command(node, "-e", harness, "frontend", helpFixture+checks, file).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, problem := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if problem != "" {
			t.Error(problem)
		}
	}
}

// helpFixture is a small document of the page's body: elements with their classes, attributes, data-*, texts and
// hidden, found by id and by the selectors the page uses (tags, #id, .class, [attr], [attr="x"], [attr~="x"], :not(),
// :focus-visible, descendant and >). The listeners of the document and the window are kept in listeners and called by
// fire; the timers wait in timers until runTimers. Every text of data-t is put in (paintTexts).
const helpFixture = `
  const fallback = document.getElementById;
  class El {
    constructor(tag, attrs, parent) {
      this.tagName = tag.toUpperCase(); this.localName = tag; this.attributes = Object.assign({}, attrs); this.parentElement = parent; this.nodes = [];
      this.dataset = {};
      for (const [key, value] of Object.entries(attrs)) if (key.startsWith("data-")) this.dataset[key.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase())] = value;
      this.hidden = "hidden" in attrs; this.disabled = "disabled" in attrs; this.value = attrs.value || ""; this.checked = "checked" in attrs;
      this.tabIndex = ["button", "input", "select", "textarea"].includes(tag) ? 0 : -1;
      this.style = { props: {}, setProperty(name, value) { this.props[name] = value; } };
      const on = new Set(String(attrs.class || "").split(/\s+/).filter(Boolean));
      this.classList = { add: (...names) => names.forEach(n => on.add(n)), remove: (...names) => names.forEach(n => on.delete(n)), contains: n => on.has(n),
        toggle(n, yes) { if (yes === undefined ? !on.has(n) : yes) on.add(n); else on.delete(n); return on.has(n); }, [Symbol.iterator]: () => on[Symbol.iterator]() };
      this.offsetWidth = 240; this.offsetHeight = 80;
    }
    get id() { return this.attributes.id || ""; }
    set id(value) { this.attributes.id = String(value); }
    get className() { return [...this.classList].join(" "); }
    get children() { return this.nodes.filter(n => n instanceof El); }
    get firstChild() { return this.nodes[0] || null; }
    get previousElementSibling() { if (!this.parentElement) return null; const all = this.parentElement.children; return all[all.indexOf(this) - 1] || null; }
    get textContent() { return this.nodes.map(n => (n instanceof El ? n.textContent : typeof n === "string" ? n : n && n.textContent || "")).join(""); }
    set textContent(text) { this.nodes = [String(text)]; }
    getAttribute(name) { return name in this.attributes ? this.attributes[name] : null; }
    setAttribute(name, value) { this.attributes[name] = String(value); }
    removeAttribute(name) { delete this.attributes[name]; }
    hasAttribute(name) { return name in this.attributes; }
    append(...nodes) { for (const n of nodes) { if (n instanceof El) n.parentElement = this; this.nodes.push(n); } }
    replaceChildren(...nodes) { this.nodes = []; this.append(...nodes); }
    addEventListener() {}
    showModal() { this.open = true; this.attributes.open = ""; }
    close() { this.open = false; delete this.attributes.open; }
    focus() { document.activeElement = this; }
    contains(other) { for (let e = other; e; e = e.parentElement) if (e === this) return true; return false; }
    matches(selector) { return selectorList(selector).some(parts => matchComplex(this, parts, parts.length - 1)); }
    closest(selector) { for (let e = this; e instanceof El; e = e.parentElement) if (e.matches(selector)) return e; return null; }
    querySelectorAll(selector) { const found = []; const visit = e => { for (const c of e.children) { if (c.matches(selector)) found.push(c); visit(c); } }; visit(this); return found; }
    querySelector(selector) { return this.querySelectorAll(selector)[0] || null; }
    getClientRects() { for (let e = this; e instanceof El; e = e.parentElement) if (e.hidden) return []; return [this.getBoundingClientRect()]; }
    getBoundingClientRect() { return { left: 300, right: 420, top: 200, bottom: 220, width: 120, height: 20 }; }
  }
  // a selector list: each complex selector as [compound, combinator, compound, ...]
  const selectorList = selector => {
    const lists = [];
    let parts = [], word = "", depth = 0;
    const end = () => { if (word) parts.push(word); word = ""; };
    for (const c of selector + ",") {
      if (!depth && !word && !/[\s,>]/.test(c) && parts.length && parts[parts.length - 1] !== ">") parts.push(" ");
      if (c === "(" || c === "[") depth++;
      if (c === ")" || c === "]") depth--;
      if (depth) { word += c; continue; }
      if (c === ",") { end(); lists.push(parts); parts = []; }
      else if (c === ">") { end(); parts.push(">"); }
      else if (/\s/.test(c)) end();
      else word += c;
    }
    return lists;
  };
  const matchCompound = (e, compound) => {
    const tag = compound.match(/^[a-z0-9]+/i);
    if (tag && e.localName !== tag[0].toLowerCase()) return false;
    for (const [part] of compound.slice(tag ? tag[0].length : 0).matchAll(/#[\w-]+|\.[\w-]+|\[[^\]]+\]|:not\((?:[^()]|\([^()]*\))*\)|:[\w-]+/g)) {
      if (part[0] === "#" && e.id !== part.slice(1)) return false;
      if (part[0] === "." && !e.classList.contains(part.slice(1))) return false;
      if (part[0] === "[") {
        const [, name, op, value] = part.match(/^\[([\w-]+)(?:(~?=)["']?([^"'\]]*)["']?)?\]$/);
        const has = e.getAttribute(name);
        if (has === null) return false;
        if (op === "=" && has !== value) return false;
        if (op === "~=" && !has.split(/\s+/).includes(value)) return false;
      }
      if (part.startsWith(":not(") && e.matches(part.slice(5, -1))) return false;
      if (part === ":focus-visible" && !e.focusVisible) return false;
    }
    return true;
  };
  const matchComplex = (e, parts, i) => {
    if (!matchCompound(e, parts[i])) return false;
    if (i === 0) return true;
    if (parts[i - 1] === ">") return e.parentElement instanceof El && matchComplex(e.parentElement, parts, i - 2);
    for (let p = e.parentElement; p instanceof El; p = p.parentElement) if (matchComplex(p, parts, i - 2)) return true;
    return false;
  };
  const build = (node, parent) => {
    if (typeof node === "string") return node;
    const [tag, attrs, children] = node;
    const e = new El(tag, attrs, parent);
    e.nodes = children.map(child => build(child, e));
    return e;
  };
  const body = build(pageTree, null);
  const make = (tag, attrs, parent) => { const e = new El(tag, attrs || {}, parent); if (parent) parent.nodes.push(e); return e; };
  document.body = body;
  document.getElementById = id => body.querySelector("#" + id) || fallback(id);
  document.querySelectorAll = selector => body.querySelectorAll(selector);
  document.querySelector = selector => body.querySelector(selector);
  const listeners = {};
  document.addEventListener = (type, fn) => (listeners[type] = listeners[type] || []).push(fn);
  window.addEventListener = document.addEventListener;
  const fire = (type, props) => { for (const fn of listeners[type] || []) fn(Object.assign({ type, buttons: 0, pointerType: "mouse", relatedTarget: null }, props)); };
  let timers = [];
  setTimeout = fn => { timers.push(fn); return timers.length; };
  clearTimeout = id => { if (id) timers[id - 1] = null; };
  const runTimers = () => { for (let round = 0; round < 5; round++) { const now = timers; timers = []; now.forEach(fn => fn && fn()); } };
  requestAnimationFrame = fn => fn();
  getComputedStyle = () => ({ getPropertyValue: () => "" });
  innerWidth = 1280; innerHeight = 800;
  document.createRange = () => ({ selectNodeContents() {}, getClientRects: () => [] });
  paintTexts();
  const pop = $("help-pop");
  const popTitle = () => pop.querySelector(".help-title span").textContent;
  const popBody = () => pop.querySelector(".help-body").textContent;
  // the card of a choice of Convert all to, by its value: its name and its text
  const choice = value => document.querySelector('input[name="convert-all"][value="' + value + '"]').closest("label.choice");
  // the hint lines and smalls kept in sight (every one of the panels and Settings that is not help)
  const hintOf = key => document.querySelector('[data-t="' + key + '"]');
`

// TestPageHelpHidesHints: the texts of the choice cards, the hints of the option panels and those of Settings
// (History's how-many-to-keep with them) become help: hidden, with their name marked; warnings, states, paths,
// texts without a name and those kept on purpose stay as they were. Doing it again adds no second ⓘ, and a hint put
// in later gets its own.
func TestPageHelpHidesHints(t *testing.T) {
	runHelpPage(t, `
  setupHelp();
  const helped = (hint, name, what) => {
    if (!hint) { say(what + ": no hint"); return; }
    if (!hint.classList.contains("help-text")) say(what + ": the hint is not hidden");
    if (!name) { say(what + ": no name"); return; }
    if (!name.classList.contains("has-help")) say(what + ": the name " + name.textContent + " has no ⓘ");
    if (!String(name.dataset.help || "").split(" ").includes(hint.id)) say(what + ": the name " + name.textContent + " points to " + name.dataset.help + ", not " + hint.id);
  };
  for (const label of document.querySelectorAll("#options label.choice")) helped(label.querySelector("small"), label.querySelector("b"), "the card " + label.querySelector("b").textContent);
  if (document.querySelectorAll("#options label.choice").length < 9) say("only " + document.querySelectorAll("#options label.choice").length + " cards");
  helped(hintOf("compareHint"), $("compare-levels"), "Compare levels");
  helped($("dest-hint"), document.querySelector('#options [data-t="dest"]'), "Destination");
  helped($("repair-hint"), $("repair-data").closest("label").querySelector("span"), "Repair data");
  helped(hintOf("verifyHint"), document.querySelector('#options h2[data-t="verify"]'), "Verify");
  helped(hintOf("addRepairHint"), $("add-repair"), "Add repair data");
  helped(hintOf("repairDamagedHint"), $("repair-damaged"), "Repair the damaged");
  helped(hintOf("renameHint"), document.querySelector('#options h2[data-t="prefNames"]'), "Rename");
  const runtime = document.querySelector('#options [data-t="runtimeHint"]');
  helped(runtime, runtime.parentElement.querySelector(".label"), "ampr-emu-ng in the options");
  for (const [key, name] of [["lowPriorityHint", "low-name"], ["endNoticeHint", "end-notice-name"], ["prefLeftoversHint", "leftovers-name"], ["prefRepairHint", "repair-name"],
    ["deleteSettingHint", "delete-name"], ["deletePermanentlyHint", "forgood-name"], ["historyKeepHint", "history-keep-name"], ["consoleIpHint", "console-ip-name"],
    ["consoleCodeHint", "console-code-name"], ["watchHint", "watch-name"], ["watchOriginalsHint", "watch-name"], ["watchSendHint", "watch-send-name"],
    ["explorerMenuHint", "menu-name"], ["explorerSendToHint", "sendto-name"], ["explorerFilesHint", "files-name"], ["updateHint", "update-name"], ["namesHint", "names-name"]])
    helped(hintOf(key), $(name), key);
  for (const key of ["prefPasscodeHint", "measureHint"]) helped(hintOf(key), hintOf(key).parentElement.querySelector("b"), key);
  helped(document.querySelector('#settings [data-t="runtimeHint"]'), document.querySelector('#settings [data-t="runtimeTitle"]'), "ampr-emu-ng in Settings");
  // what stays in sight
  const kept = [$("about"), $("level-hint"), $("delete-hint"), $("repair-why"), $("verify-repair-why"), hintOf("namesFields"), $("explorer-for"), hintOf("internetText"), hintOf("legal"),
    $("pref-log"), hintOf("watchExistingHint"), hintOf("reportHint"), $("template-bad"), $("explorer-portable"), $("console-hint"), hintOf("historyAbout"),
    ...document.querySelectorAll(".pref-status, .pref-path, .warning")];
  for (const element of kept) if (!element || element.classList.contains("help-text")) say("hidden, though it stays in sight: " + (element ? element.id || element.dataset.t : element));
  for (const id of ["level-hint", "delete-hint"]) if (!$(id).classList.contains("always")) say(id + " is not marked to stay");
  // no ⓘ outside the panels and Settings, nor on a name of what stays
  for (const name of document.querySelectorAll(".has-help")) if (!name.closest("#options, #settings")) say("an ⓘ outside the panels: " + name.textContent);
  if ($("level-name").classList.contains("has-help") || $("delete-originals").closest("label").querySelector("span").classList.contains("has-help")) say("the name of a text that stays has an ⓘ");
  // again: the same, no second ⓘ
  const before = [...document.querySelectorAll(".has-help")].map(name => name.dataset.help).join("|");
  const described = $("pref-low").getAttribute("aria-describedby");
  setupHelp();
  if ([...document.querySelectorAll(".has-help")].map(name => name.dataset.help).join("|") !== before) say("setupHelp again changed the names");
  if ($("pref-low").getAttribute("aria-describedby") !== described) say("setupHelp again: " + $("pref-low").getAttribute("aria-describedby"));
  // a hint put in later gets its ⓘ
  const later = make("small", {}, $("low-name").parentElement);
  later.textContent = "one more line";
  setupHelp();
  if (!later.classList.contains("help-text") || !$("low-name").dataset.help.split(" ").includes(later.id)) say("a hint put in later: " + later.id + " / " + $("low-name").dataset.help);
  // the popup is there, hidden, out of the reading
  if (!pop.hidden || pop.getAttribute("aria-hidden") !== "true" || !pop.querySelector(".help-arrow")) say("the popup: hidden " + pop.hidden + ", aria-hidden " + pop.getAttribute("aria-hidden"));
`)
	style := readPage(t, "style.css")
	for _, want := range []string{
		`.help-text { display: none !important; }`,
		`.has-help::after {`,
		`.help-pop {`,
		`.page-head p { margin: 6px 0 0; max-width: 120ch; }`,
	} {
		if !strings.Contains(style, want) {
			t.Errorf("style.css lacks %s", want)
		}
	}
	if !regexp.MustCompile(`(?s)\.has-help::after \{[^}]*mask:[^}]*background-color: var\(--muted\)`).MatchString(style) &&
		!regexp.MustCompile(`(?s)\.has-help::after \{[^}]*background-color: var\(--muted\)[^}]*mask:`).MatchString(style) {
		t.Error("the ⓘ is not a mask in the muted color, which follows the theme")
	}
}

// TestPageHelpPopupOnHover: the pointer on a name opens the popup after a moment, with the name and its text; leaving
// closes it, so do Esc, a click elsewhere, a scroll and the window losing the focus. A tap opens it at once.
func TestPageHelpPopupOnHover(t *testing.T) {
	runHelpPage(t, `
  setupHelp();
  wireHelp();
  const name = choice("p5z").querySelector("b"), elsewhere = $("dest");
  fire("pointerover", { target: name });
  if (!pop.hidden) say("open at once, before the moment");
  runTimers();
  if (pop.hidden || !pop.classList.contains("in")) say("the pointer on the name does not open it");
  if (popTitle() !== t("forP5z") || popBody() !== t("forP5zHint")) say("the popup: " + popTitle() + " / " + popBody());
  if (!name.classList.contains("help-open")) say("the name is not marked open");
  if (pop.style.props["--help-tone"] === undefined) say("no tone given");
  // onto the popup: it stays
  fire("pointerout", { target: name, relatedTarget: pop.querySelector(".help-body") });
  runTimers();
  if (pop.hidden) say("closed when the pointer went onto it");
  // away from both: it closes
  fire("pointerout", { target: pop, relatedTarget: elsewhere });
  runTimers();
  if (!pop.hidden || name.classList.contains("help-open")) say("still open after the pointer left");
  const open = target => { fire("pointerover", { target }); runTimers(); if (pop.hidden) say("did not open on " + target.textContent); };
  open(name);
  fire("keydown", { key: "Escape" });
  runTimers();
  if (!pop.hidden) say("Esc does not close it");
  open(name);
  fire("pointerdown", { target: elsewhere });
  runTimers();
  if (!pop.hidden) say("a click elsewhere does not close it");
  open(name);
  fire("scroll", { target: $("options") });
  runTimers();
  if (!pop.hidden) say("a scroll does not close it");
  open(name);
  fire("blur", { target: window });
  runTimers();
  if (!pop.hidden) say("the window losing the focus does not close it");
  // in Settings, a name and its two lines
  $("settings").hidden = false;
  open($("watch-name"));
  if (popTitle() !== t("watchOn") || !popBody().includes(t("watchHint")) || !popBody().includes(t("watchOriginalsHint"))) say("the watched folder: " + popTitle() + " / " + popBody());
  fire("keydown", { key: "Escape" });
  runTimers();
  // a hidden name opens nothing
  $("settings").hidden = true;
  fire("pointerover", { target: $("watch-name") });
  runTimers();
  if (!pop.hidden) say("opened for a name not in sight");
  // a tap: open at once, the finger lifting leaves it, a tap elsewhere closes it
  const tap = (target, more) => { fire("pointerover", Object.assign({ target, pointerType: "touch" }, more)); fire("pointerdown", Object.assign({ target, pointerType: "touch" }, more)); };
  tap(name);
  if (pop.hidden || popTitle() !== t("forP5z")) say("a tap on the name does not open it");
  fire("pointerout", { target: name, pointerType: "touch" });
  runTimers();
  if (pop.hidden) say("closed as the finger lifted");
  tap(elsewhere);
  runTimers();
  if (!pop.hidden) say("a tap elsewhere does not close it");
`)
}

// TestPageHelpKeyboard: a control whose name has help shows it while it has the focus of the keyboard, not of a
// click, and hides it as it loses it; a name with no control of its own takes the focus itself.
func TestPageHelpKeyboard(t *testing.T) {
	runHelpPage(t, `
  setupHelp();
  wireHelp();
  const radio = choice("exfat").querySelector("input");
  radio.focusVisible = true;
  radio.focus();
  fire("focusin", { target: radio });
  if (pop.hidden || popTitle() !== t("forExfat") || popBody() !== t("forExfatHint")) say("the keyboard on the radio: " + pop.hidden + " " + popTitle());
  // the pointer leaving the name does not close what the keyboard brought
  fire("pointerout", { target: choice("exfat").querySelector("b"), relatedTarget: $("dest") });
  runTimers();
  if (pop.hidden) say("the pointer leaving closed what the keyboard brought");
  fire("focusout", { target: radio });
  runTimers();
  if (!pop.hidden) say("still open after the focus left");
  // a click gives the focus too, without :focus-visible: no popup
  const other = choice("p5z").querySelector("input");
  other.focus();
  fire("focusin", { target: other });
  runTimers();
  if (!pop.hidden) say("opened by a click's focus");
  // Settings: the switch
  $("settings").hidden = false;
  $("pref-low").focusVisible = true;
  fire("focusin", { target: $("pref-low") });
  if (pop.hidden || popTitle() !== t("lowPriority")) say("the switch of Low priority: " + popTitle());
  fire("focusout", { target: $("pref-low") });
  runTimers();
  // a name with no control: it takes the focus itself (its hint as paintOptions writes it)
  $("dest-hint").textContent = t("destExfatHint");
  const dest = document.querySelector('#options [data-t="dest"]');
  if (dest.tabIndex !== 0) say("Destination cannot take the focus: " + dest.tabIndex);
  dest.focusVisible = true;
  fire("focusin", { target: dest });
  if (pop.hidden || popTitle() !== t("dest") || popBody() !== t("destExfatHint")) say("Destination by the keyboard: " + popTitle() + " / " + popBody());
  fire("focusout", { target: dest });
  runTimers();
  if (!pop.hidden) say("Destination stays after its focus left");
  // a button of a group (the share of repair data in Settings) shows the help of the group's name
  const group = $("pref-repair-percent"), button = make("button", { role: "radio" }, group);
  button.focusVisible = true;
  fire("focusin", { target: button });
  if (pop.hidden || popTitle() !== t("prefRepair")) say("a button of the group: " + popTitle());
`)
}

// TestPageHelpDescribedBy: the control a name goes with is described by the hint, which keeps its id (or gets one),
// after what described it already, once.
func TestPageHelpDescribedBy(t *testing.T) {
	runHelpPage(t, `
  $("pref-low").setAttribute("aria-describedby", "low-more");
  setupHelp();
  setupHelp();
  const low = hintOf("lowPriorityHint");
  if (!low.id) say("the hint of Low priority has no id");
  if ($("pref-low").getAttribute("aria-describedby") !== "low-more " + low.id) say("Low priority: " + $("pref-low").getAttribute("aria-describedby"));
  const card = choice("p5z"), small = card.querySelector("small");
  if (card.querySelector("input").getAttribute("aria-describedby") !== small.id) say("the radio of .p5z: " + card.querySelector("input").getAttribute("aria-describedby"));
  if ($("dest-hint").id !== "dest-hint") say("the id of the destination's hint changed: " + $("dest-hint").id);
  if (document.querySelector('#options [data-t="dest"]').getAttribute("aria-describedby") !== "dest-hint") say("Destination is not described by its hint");
  if ($("repair-data").getAttribute("aria-describedby") !== "repair-hint") say("the box of repair data: " + $("repair-data").getAttribute("aria-describedby"));
  if ($("compare-levels").getAttribute("aria-describedby") !== hintOf("compareHint").id) say("Compare levels: " + $("compare-levels").getAttribute("aria-describedby"));
  const watch = $("pref-watch").getAttribute("aria-describedby") || "";
  if (watch !== hintOf("watchHint").id + " " + hintOf("watchOriginalsHint").id) say("the watched folder: " + watch);
  if ($("level").getAttribute("aria-describedby")) say("the level is described by a text that stays: " + $("level").getAttribute("aria-describedby"));
  const ids = [...document.querySelectorAll("[id]")].map(e => e.id), twice = ids.filter((id, n) => ids.indexOf(id) !== n);
  if (twice.length) say("ids twice: " + twice);
`)
}

// TestPageHelpTextFollowsChanges: the popup reads the hint as it is when it opens, and follows it while open when the
// page paints it again; a hint left empty closes it. The repair data's reason for none is a warning of its own, in sight.
func TestPageHelpTextFollowsChanges(t *testing.T) {
	runHelpPage(t, `
  state.section = "convert";
  state.setup = { par2: "maxpack-par2" };
  state.convertAll = "exfat";
  paintOptions();
  setupHelp();
  wireHelp();
  const dest = document.querySelector('#options [data-t="dest"]');
  fire("pointerover", { target: dest });
  runTimers();
  if (popBody() !== t("destExfatHint")) say("the destination for .exfat: " + popBody());
  fire("keydown", { key: "Escape" });
  runTimers();
  state.convertAll = "p5z";
  paintOptions();
  fire("pointerover", { target: dest });
  runTimers();
  if (popBody() !== t("destP5zHint")) say("the destination for .p5z: " + popBody());
  // painted again while open
  state.convertAll = "folder";
  paintOptions();
  refreshHelp();
  if (popBody() !== t("destFolderHint")) say("not followed while open: " + popBody());
  $("dest-hint").textContent = "";
  refreshHelp();
  runTimers();
  if (!pop.hidden) say("open on an empty hint");
  // no maxpack-par2: the reason is a warning in sight, the hint stays what the box does
  state.setup = {};
  paintRepairOptions();
  if ($("repair-why").hidden || $("repair-why").textContent !== t("repairNoPar2")) say("the reason for no repair data: " + $("repair-why").hidden + " " + $("repair-why").textContent);
  if ($("repair-hint").textContent !== t("repairDataHint") + " " + t("repairOnlyP5z")) say("the repair hint: " + $("repair-hint").textContent);
  state.setup = { par2: "maxpack-par2" };
  paintRepairOptions();
  if (!$("repair-why").hidden) say("the reason shows with maxpack-par2");
`)
}

// TestPageHelpEscDuringQueue: with a queue running, Esc on an open popup only closes it (as in the menu of a row): it
// neither cancels nor asks to; the next Esc, with the popup closed, asks as before.
func TestPageHelpEscDuringQueue(t *testing.T) {
	runHelpPage(t, `
  setupHelp();
  // as wire() does: the page's keys first, then the help's
  document.addEventListener("keydown", onKey);
  wireHelp();
  state.section = "convert";
  state.busy = true;
  state.job = { section: "convert", mode: "p5z", rows: [], running: true };
  const esc = () => { const event = { key: "Escape", target: document.body, preventDefault() { event.prevented = true; } }; fire("keydown", event); return event; };
  fire("pointerover", { target: choice("p5z").querySelector("b") });
  runTimers();
  if (pop.hidden) say("the popup did not open");
  let event = esc();
  runTimers();
  if (!pop.hidden) say("Esc did not close the popup");
  if ($("cancel-dialog").open || calls.includes("Cancel")) say("Esc on the popup asks to cancel the queue: " + calls);
  if (!event.prevented) say("Esc on the popup is not taken");
  event = esc();
  if (!$("cancel-dialog").open || calls.includes("Cancel")) say("Esc with the popup closed: dialog " + $("cancel-dialog").open + ", calls " + calls);
`)
}
