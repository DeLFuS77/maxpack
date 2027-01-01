// SPDX-License-Identifier: GPL-3.0-or-later

package main

// What the page asks of the window: the games it is given (chosen, dropped or sent), what they
// are, the plans of a queue, and the queue itself.

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/DeLFuS77/maxpack/gui/core"
	"github.com/DeLFuS77/maxpack/gui/internal/par2"
	"github.com/DeLFuS77/maxpack/gui/internal/system"
	"github.com/DeLFuS77/maxpack/gui/internal/trash"
	"github.com/DeLFuS77/maxpack/gui/jobs"
	"github.com/DeLFuS77/maxpack/gui/settings"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Game is a game of the list: what jobs plans with (whether it is compressed already too), and its
// icon (a data URL, "" when it has none). Destinations are what it can become in Convert, in the order they are
// offered (jobs.Destinations; none for a DLC or a game Convert does not take).
type Game struct {
	jobs.Item
	Destinations []string `json:"Destinations"`
}

// GameDetails is all the engine says of a game, for Details: with its packs, the files stored
// in them and their volumes (0 when it is not compressed), and the repair data of a .p5z. What the
// file of an image takes is in its Item (ImageSize), less than the game when it is compressed.
type GameDetails struct {
	Game
	InstallSize, P5zSize uint64
	Files                int
	PackedFiles, Volumes uint64
	HasRuntime           bool
	Repair               RepairView
	// BackupsKey and BackupsPrint are what Remove from Details keeps of the dump backups of the game (#8: see
	// dumpbackups.go), "" when it has none; BackupsHidden, whether the user removed them from Details
	BackupsKey, BackupsPrint string
	BackupsHidden            bool
}

// RepairView is the repair data of a .p5z or an image MaxPack makes as the page tells it: State is "none" (it has none),
// "match" (its own), "other" (a set of another file, named as its own: never used) or "unreadable";
// "" for what is neither. For its own set: the percentage of the .p5z it is, how many blocks it
// can repair and of what size, what that is in all (Capacity) and what its files take (Bytes).
type RepairView struct {
	State     string `json:"state"`
	Percent   int    `json:"percent"`
	Blocks    int    `json:"blocks"`
	BlockSize uint64 `json:"blockSize"`
	Capacity  uint64 `json:"capacity"`
	Bytes     uint64 `json:"bytes"`
}

// repairView is the repair data next to the .p5z or the image MaxPack makes (madeImageName) at path.
func repairView(path string) RepairView {
	if !strings.EqualFold(filepath.Ext(path), ".p5z") && !madeImageName(path) {
		return RepairView{}
	}
	info := par2.Inspect(path)
	view := RepairView{State: info.State}
	if info.State == par2.StateMatch {
		view.Percent, view.Blocks, view.BlockSize, view.Capacity, view.Bytes = info.Percent, info.Recovery, info.BlockSize, info.Capacity, info.Bytes
	}
	return view
}

// RepairInfo gives the repair data next to a .p5z or an image MaxPack makes, for Verify and Details.
func (a *App) RepairInfo(path string) RepairView { return repairView(path) }

// Choices are the options of a queue as the page sends them: the ones jobs plans with, the
// destinations the user said may be replaced, and, for the games packed, whether the originals go
// once checked (to the recycle bin, or for good as Settings says) and whether the ones that cannot
// go to the recycle bin are deleted for good. The names of the files and the priority of the
// engine are the ones of Settings, whatever the page sends.
//
// Redo are the destinations the watched folder asks to make again in place of the .p5z it made itself (see
// watchRedo): granted only when the window's own plan says so again.
type Choices struct {
	jobs.Options
	Replace         []string
	Redo            []string
	DeleteOriginals bool
	DeleteNoBin     bool
}

// PlanView is a plan as the page shows it before a queue starts: with what is in the way of it
// takes, to say it when asking whether to replace it; and, when the originals go once checked,
// what the original takes and why it cannot go to the recycle bin ("no_bin", "too_big",
// "too_long"; "" when it can, or when it is deleted for good).
//
// For a game the watched folder brought that is in the destination already: WatchRedo, the .p5z there is the one
// the watched folder made of it, which grew since (it is made again in its place); else Plan.WatchSkip says why
// it is left out.
type PlanView struct {
	jobs.Plan
	ReplaceSize uint64
	SourceSize  uint64
	NoBin       string
	WatchRedo   bool
}

// takes are the games a section works on: an image MaxPack makes (madeImageName) is taken by one that takes the images,
// or by exfat alone (which says all of them).
type takes struct{ dumps, images, p5z, exfat bool }

// madeImageName tells whether a name, in any case, is one of the images MaxPack makes, verifies and sends: an .exfat,
// an .ffpkg, an .ffpfs or an .ffpfsc. Only the name: the engine says whether MaxPack made it once it reads it.
func madeImageName(name string) bool {
	return jobs.IsExfatName(name) || jobs.IsFfpkgName(name) || jobs.IsFfpfsName(name) || jobs.IsFfpfscName(name)
}

// The images are the ones ShadowMountPlus mounts, a package and a .zstd (jobs.TakenExts).
var sectionTakes = map[string]takes{
	// Convert takes every game: each row says what it can become (jobs.Destinations)
	"convert": {dumps: true, images: true, p5z: true, exfat: true},
	// Rename names .p5z files, dump folders and images by what they are
	"rename": {dumps: true, images: true, p5z: true},
	// .p5z, compressed folders, .exfat, .ffpkg, .ffpfs and .ffpfsc; the page tells a folder that is not compressed, and an
	// image that MaxPack did not make
	"verify":  {dumps: true, p5z: true, exfat: true},
	"details": {dumps: true, images: true, p5z: true},
	// Compare takes two .p5z of a game
	"compare": {p5z: true},
}

// imagePatterns are the images in the "Add files" dialog: "*.exfat;*.ffpkg;*.ffpfs;*.ffpfsc;*.pkg;*.zstd".
var imagePatterns = func() string {
	patterns := make([]string, len(jobs.TakenExts))
	for i, ext := range jobs.TakenExts {
		patterns[i] = "*" + ext
	}
	return strings.Join(patterns, ";")
}()

// the files a section takes in the "Add files" dialog (its folders, with "Add folder")
var sectionPatterns = map[string]string{
	"convert": imagePatterns + ";*.p5z",
	"verify":  "*.p5z;*.exfat;*.ffpkg;*.ffpfs;*.ffpfsc",
	"details": imagePatterns + ";*.p5z",
	"rename":  imagePatterns + ";*.p5z",
	"compare": "*.p5z",
}

var errNoWindow = errors.New("no window")

// file tells whether the section takes a file, by its extension: the engine says what it is once
// it reads it.
func (k takes) file(path string) bool {
	switch {
	case madeImageName(path):
		return k.images || k.exfat
	case jobs.IsImageName(path):
		return k.images
	case strings.EqualFold(filepath.Ext(path), ".p5z"):
		return k.p5z
	}
	return false
}

// isDump tells whether a folder is a game: it has sce_sys/param.json, as the engine reads it.
func isDump(path string) bool {
	info, err := os.Stat(filepath.Join(path, "sce_sys", "param.json"))
	return err == nil && !info.IsDir()
}

// pathKey makes paths comparable: clean and, on Windows, in lower case.
func pathKey(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	return path
}

// Expand gives the games of a section among the paths given: a game itself (a dump folder, an
// image or a .p5z, as the section takes them), or the ones one level below a folder that is not a
// game. Each comes once, in the order given, and by name within a folder.
func (a *App) Expand(paths []string, section string) []string {
	found := []string{}
	if section == "dlc" {
		return a.expandDLC(paths)
	}
	k, ok := sectionTakes[section]
	if !ok {
		return found
	}
	seen := map[string]bool{}
	add := func(path string) {
		if key := pathKey(path); !seen[key] {
			seen[key] = true
			found = append(found, path)
		}
	}
	// a game of the section at path; with below, a folder that is not a game is looked into
	var take func(path string, below bool)
	take = func(path string, below bool) {
		info, err := os.Stat(path)
		switch {
		case err != nil:
		case !info.IsDir():
			if k.file(path) {
				add(path)
			}
		case isDump(path):
			if k.dumps {
				add(path)
			}
		case below:
			entries, _ := os.ReadDir(path)
			for _, entry := range entries {
				take(filepath.Join(path, entry.Name()), false)
			}
		}
	}
	for _, path := range paths {
		take(filepath.Clean(path), true)
	}
	return found
}

// expandDLC gives what Add DLC… takes among the paths: a dlc_emu setup the user brings (isEmu) as it is, and the
// rest as Convert takes it (DLC packages, dumped DLC folders), in the order given.
func (a *App) expandDLC(paths []string) []string {
	found := []string{}
	seen := map[string]bool{}
	for _, path := range paths {
		got := []string{path}
		if !isEmu(path) {
			got = a.Expand([]string{path}, "convert")
		}
		for _, p := range got {
			if key := pathKey(p); !seen[key] {
				seen[key] = true
				found = append(found, p)
			}
		}
	}
	return found
}

// emuFile is a file of a dlc_emu setup by its name: dlc_emu.ini, or a .sprx library.
func emuFile(name string) bool {
	return strings.EqualFold(name, "dlc_emu.ini") || strings.EqualFold(filepath.Ext(name), ".sprx")
}

// isEmu is a dlc_emu setup, as the engine's add takes it: a file emuFile names, or a folder that is not a dump
// with one of those at its top, or a .sprx in its fakelib/.
func isEmu(path string) bool {
	info, err := os.Stat(path)
	switch {
	case err != nil:
		return false
	case !info.IsDir():
		return emuFile(filepath.Base(path))
	case isDump(path):
		return false
	}
	entries, _ := os.ReadDir(path)
	for _, entry := range entries {
		if !entry.IsDir() && emuFile(entry.Name()) {
			return true
		}
		if entry.IsDir() && strings.EqualFold(entry.Name(), "fakelib") {
			inside, _ := os.ReadDir(filepath.Join(path, entry.Name()))
			for _, lib := range inside {
				if !lib.IsDir() && strings.EqualFold(filepath.Ext(lib.Name()), ".sprx") {
					return true
				}
			}
		}
	}
	return false
}

// engine is maxpack-core: the one the tests give, else the one next to the program.
func (a *App) engine() (string, error) {
	if a.core != "" {
		return a.core, nil
	}
	return core.Locate()
}

// maxIcon is the most an icon may take: anything bigger is not one, and is left out.
const maxIcon = 4 << 20

// iconURL is the icon of a game as a data URL, for the list: the engine writes it in a
// temporary folder, which goes once it is read. A game with no icon has "".
func iconURL(engine, path string) string {
	folder, err := os.MkdirTemp("", "maxpack-icon-")
	if err != nil {
		return ""
	}
	defer os.RemoveAll(folder)
	out := filepath.Join(folder, "icon0.png")
	if core.Icon(engine, path, out) != nil {
		return ""
	}
	data, err := os.ReadFile(out)
	if err != nil || len(data) == 0 || len(data) > maxIcon {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
}

// describe asks the engine what a game is, and for its icon.
func (a *App) describe(path string) (Game, map[string]any, error) {
	engine, err := a.engine()
	if err != nil {
		return Game{}, nil, err
	}
	info, err := core.Info(engine, path)
	if err != nil {
		return Game{}, nil, err
	}
	game := Game{Item: jobs.FromInfo(path, info)}
	game.Destinations = append([]string{}, jobs.Destinations(game.Item)...)
	game.Icon = iconURL(engine, path)
	return game, info, nil
}

// Describe gives a game of the list: its title, ID, version, size and icon.
func (a *App) Describe(path string) (Game, error) {
	game, _, err := a.describe(path)
	return game, err
}

// Compare tells which files of the game two .p5z of it differ in, as the engine's `compare --json` says it:
// before is the older one. It only reads their indexes: it takes seconds and writes nothing.
func (a *App) Compare(before, after string) (map[string]any, error) {
	engine, err := a.engine()
	if err != nil {
		return nil, err
	}
	return core.Compare(engine, before, after)
}

// Details gives all the engine says of a game: Describe, and its sizes installed and as a .p5z,
// its files, its packs and its runtime of ampr-emu-ng; for an image, what its file takes; and for a .p5z or an
// .exfat, .ffpkg, .ffpfs or .ffpfsc, its repair data.
func (a *App) Details(path string) (GameDetails, error) {
	game, info, err := a.describe(path)
	if err != nil {
		return GameDetails{}, err
	}
	number := func(key string) uint64 { n, _ := info[key].(float64); return uint64(n) }
	carries, _ := info["has_runtime"].(bool)
	details := GameDetails{Game: game, InstallSize: number("install_size"), P5zSize: number("p5z_size"),
		Files: int(number("files")), PackedFiles: number("packed_files"), Volumes: number("volumes"),
		HasRuntime: carries}
	if game.Kind == "p5z" || game.Kind == "exfat" || game.Kind == "ufs2" || game.Kind == "pfs" || game.Kind == "pfsc" {
		details.Repair = repairView(path)
	}
	dumpBackupsView(&details, info)
	return details, nil
}

// sectionOptions are the options of a queue of a section: its mode, whatever the page sent.
func sectionOptions(section string, o jobs.Options) (jobs.Options, error) {
	switch section {
	case "convert":
		// each game goes by its own pair (Item.To): the queue's mode is per_row, never saved
		o.Mode = jobs.ModePerRow
	case "verify":
		// Verify also repairs a .p5z with its repair data, and adds repair data to one
		if o.Mode != jobs.ModeRepair && o.Mode != jobs.ModeProtect {
			o.Mode = jobs.ModeVerify
		}
	case "details":
		// the card of a .p5z adds DLC to it, makes it a new dump of its game, compacts it, or sends it to the
		// console: nothing else (it takes a game to Convert for the rest)
		if o.Mode != jobs.ModeAddDLC && o.Mode != jobs.ModeUpdate && o.Mode != jobs.ModeCompact && o.Mode != jobs.ModeSend {
			return o, fmt.Errorf("the section %q only adds DLC to a .p5z, updates one, compacts one and sends one", section)
		}
	case "console":
		// the Console section sends .p5z to the console: nothing else
		if o.Mode != jobs.ModeSend {
			return o, fmt.Errorf("the section %q only sends a .p5z to the console", section)
		}
	default:
		return o, fmt.Errorf("the section %q does not do jobs", section)
	}
	// the dump backups go out of a .p5z's list only with Compact (Remove from the file…, #9)
	if o.Mode != jobs.ModeCompact {
		o.DropBackups = false
	}
	return o, nil
}

// drives are the drives the plans ask: the ones of the system, or the stand-in of the tests.
func (a *App) drives() jobs.FS {
	if a.fs != nil {
		return a.fs
	}
	return jobs.SystemFS()
}

// inHomebrew tells whether a game made for the console is where ShadowMountPlus looks for it:
// a folder in homebrew/ at the root of its drive. Elsewhere (the destination was not the root
// of a drive) it has to be moved there.
func inHomebrew(out string, drives jobs.FS) bool {
	parent := filepath.Dir(filepath.Clean(out))
	return strings.EqualFold(filepath.Base(parent), "homebrew") && pathKey(filepath.Dir(parent)) == pathKey(drives.Root(out))
}

// plans are the plans of a queue of a section. In Convert each game goes by its own pair (its To; an empty one is
// Settings' Mode, or what the game can become first: jobs.DefaultTo), each with the options its pair runs with
// (jobs.OptionsFor). To pack, or to convert a .p5z to an .exfat, a game that does not carry a runtime that reads
// zstd is given the one chosen in Settings (o.Runtime) or, when none was chosen, the ampr-emu-ng that comes with
// MaxPack. The names of the files, the priority of the engine and the threads it packs (or converts) with are the
// ones of Settings; the originals go only for a game packed and when the page asked: to the recycle bin, or for
// good when Settings says so.
func (a *App) plans(section string, items []jobs.Item, choices Choices) ([]jobs.Plan, jobs.Options, error) {
	o, err := sectionOptions(section, choices.Options)
	if err != nil {
		return nil, o, err
	}
	convert := section == "convert"
	if convert && o.Runtime == "" {
		o.Runtime = a.builtInRuntime()
	}
	saved, _ := settings.Load()
	if convert {
		items = fillTo(items, effectiveMode(saved.Mode))
	}
	o.NameTemplate, o.LowPriority, o.KeepLeftovers, o.KeepPacks = saved.NameTemplate, saved.LowPriority, saved.KeepLeftovers, saved.KeepPacks
	// the console is the one of Settings, whatever the page sent; its drive is the page's choice
	o.Console, o.ConsoleCode = "", ""
	if o.Mode == jobs.ModeSend {
		o.Console, o.ConsoleCode = saved.ConsoleIP, saved.ConsoleCode
	}
	// the threads a measure of this PC found, to compress and for par2 (0: all the CPU's)
	o.Threads = 0
	grows := o.Mode == jobs.ModeAddDLC || o.Mode == jobs.ModeUpdate
	compact := o.Mode == jobs.ModeCompact
	if convert || o.Mode == jobs.ModeRepair || o.Mode == jobs.ModeProtect || grows || compact {
		o.Threads = saved.Threads
	}
	// repair data only for a .p5z and an image, of a percentage the window offers; in Convert, the share of the
	// games packed to one (jobs.OptionsFor gives the others none)
	if (!convert && o.Mode != jobs.ModeProtect) || !par2.ValidPercent(o.Repair) {
		o.Repair = 0
	}
	// a .p5z that grows, or one compacted, gets its repair data made again when it had some of its own (see
	// jobs/grow.go and jobs/compact.go): their share, for the steps of its bar
	if (grows || compact) && len(items) > 0 {
		if info := par2.Inspect(items[0].Path); info.State == par2.StateMatch {
			o.Repair = info.Percent
		}
	}
	if o.Mode == jobs.ModeProtect && o.Repair == 0 {
		o.Repair = saved.RepairPercent
	}
	o.Originals, o.OriginalsNoBin = jobs.OriginalsKeep, false
	if convert && choices.DeleteOriginals {
		o.Originals, o.OriginalsNoBin = jobs.OriginalsTrash, choices.DeleteNoBin
		if saved.DeletePermanently {
			o.Originals, o.OriginalsNoBin = jobs.OriginalsDelete, false
		}
	}
	plans := planWith(items, o, a.drives())
	if convert {
		watchedOnlyPacks(plans, effectiveMode(saved.Mode))
		a.watchRedo(plans)
	}
	return plans, o, nil
}

// watchedOnlyPacks blocks what the watched folder brought that it would not pack to Settings' Mode, whatever the page
// sent: a game that cannot become that Mode is left alone (an .exfat MaxPack made, in a folder watched for .exfat, is
// not made a .p5z instead: "watch_not_destination"), and one whose To unpacks never runs ("watch_never_unpacks").
func watchedOnlyPacks(plans []jobs.Plan, mode jobs.Mode) {
	for i := range plans {
		p := &plans[i]
		if !p.Item.Watched || p.Block != "" {
			continue
		}
		switch {
		case !slices.Contains(jobs.Destinations(p.Item), string(mode)):
			p.Block = "watch_not_destination"
		case !jobs.Compresses(p.Mode):
			p.Block = "watch_never_unpacks"
		}
	}
}

// logWatchedLeft writes in the log each game the watched folder brought that a queue leaves alone (watchedOnlyPacks).
func (a *App) logWatchedLeft(plans []jobs.Plan) {
	for _, p := range plans {
		switch p.Block {
		case "watch_not_destination":
			a.log("Watched folder: left alone, it cannot become what Settings makes (" + p.Item.To + " asked): " + p.Item.Path)
		case "watch_never_unpacks":
			a.log("Watched folder: left alone, it is never unpacked (" + p.Item.To + " asked): " + p.Item.Path)
		}
	}
}

// fillTo gives the games with an empty To what they become by default (Ruling 8): mode, the Convert all to of
// Settings, when they can; else the first of what they can become. The games given are left as they are.
func fillTo(items []jobs.Item, mode jobs.Mode) []jobs.Item {
	filled := make([]jobs.Item, len(items))
	for i, it := range items {
		if it.To == "" {
			it.To = jobs.DefaultTo(it, string(mode))
		}
		filled[i] = it
	}
	return filled
}

// planWith plans games with the options of a queue: a queue of Convert by each game's pair (jobs.PlanTo).
func planWith(items []jobs.Item, o jobs.Options, drives jobs.FS) []jobs.Plan {
	switch o.Mode {
	case jobs.ModePerRow:
		return jobs.PlanTo(items, o, drives)
	case jobs.ModeVerify:
		return jobs.PlanVerify(items)
	case jobs.ModeRepair:
		return jobs.PlanRepair(items, o, drives)
	case jobs.ModeProtect:
		return jobs.PlanProtect(items, o, drives)
	case jobs.ModeOriginal, jobs.ModeConsole:
		return jobs.PlanDecompress(items, o, drives)
	case jobs.ModeAddDLC, jobs.ModeUpdate:
		return jobs.PlanGrow(items, o, drives)
	case jobs.ModeCompact:
		return jobs.PlanCompact(items, o, drives)
	case jobs.ModeSend:
		return jobs.PlanSend(items, o)
	case jobs.ModeConvert, jobs.ModeConvertFfpkg, jobs.ModeConvertFfpfs:
		return jobs.PlanConvert(items, o, drives)
	}
	return jobs.PlanCompress(items, o, drives)
}

// Plan gives what a queue of a section would do with the games, before it starts: where each
// goes, what it replaces and how much that takes, what to warn of and what cannot go; with the
// originals to go, what each takes and whether it can go to the recycle bin.
func (a *App) Plan(section string, items []jobs.Item, opts Choices) ([]PlanView, error) {
	plans, o, err := a.plans(section, items, opts)
	if err != nil {
		return nil, err
	}
	if section == "convert" {
		a.watchVersions(plans)
	}
	views := make([]PlanView, len(plans))
	for i, p := range plans {
		views[i] = PlanView{Plan: p, WatchRedo: p.ReplaceIf != nil}
		for _, path := range p.Replace {
			views[i].ReplaceSize += jobs.SizeOf(path)
		}
		// only a game packed loses its original (jobs.OptionsFor), and never a .p5z made into an .ffpfsc
		if o.Originals != jobs.OriginalsKeep && p.Block == "" && jobs.LosesOriginal(p.Item, planMode(p, o.Mode)) {
			views[i].SourceSize = jobs.SizeOf(p.Item.Path)
			if o.Originals == jobs.OriginalsTrash {
				views[i].NoBin = a.binOf(p.Item.Path)
			}
		}
	}
	return views, nil
}

// binOf tells why an original cannot go to the recycle bin, "" when it can.
func (a *App) binOf(path string) string {
	if a.trashCheck != nil {
		return a.trashCheck(path)
	}
	why, ok := trash.Why(trash.Check(path))
	if !ok {
		return ""
	}
	return map[string]string{trash.NoBin: "no_bin", trash.TooBig: "too_big", trash.TooLong: "too_long"}[why.Reason]
}

// Space tells, before a queue starts, the drives where what its games may take is more than is
// free, with the numbers; none when it fits. The page asks it with the games that go. While a
// queue of the section runs, the games it has not started yet count too.
func (a *App) Space(section string, items []jobs.Item, opts Choices) ([]jobs.Drive, error) {
	plans, o, err := a.plans(section, items, opts)
	if err != nil {
		return nil, err
	}
	a.mutex.Lock()
	q := a.queue
	a.mutex.Unlock()
	if q != nil && q.section == section {
		plans, o = append(q.jobs.Waiting(), plans...), q.o
	}
	return jobs.Space(plans, o, a.drives()), nil
}

// Start starts a queue of a section and returns at once: the page is told each state of a game
// (job:item), its progress (job:progress) and, at the end, what the queue did (job:done). The
// games are planned again, so what changed since Plan counts: something in the way that the
// user did not say may be replaced (opts.Replace) stays as it is, and its game is skipped
// ("exists"). One queue at a time; games are added to it with Append.
func (a *App) Start(section string, items []jobs.Item, opts Choices) error {
	plans, o, err := a.plans(section, items, opts)
	if err != nil {
		return err
	}
	consent(plans, opts.Replace, opts.Redo)
	ctx, cancel := context.WithCancelCause(context.Background())
	q := &queue{ctx: ctx, cancel: cancel, done: make(chan struct{}), section: section, o: o, jobs: jobs.NewQueue(plans)}
	if pausable[section] {
		q.pause = core.NewPause()
	}
	a.mutex.Lock()
	if a.queue != nil || a.toolCancel != nil {
		measuring := a.toolCancel != nil
		a.mutex.Unlock()
		cancel(nil)
		if measuring {
			return errBusy
		}
		return errors.New("a job is already running")
	}
	// an estimate (a row's, or the Estimate button's) gives way to the queue, whose engine starts once its own ended
	// (estimateWait at most); none starts meanwhile, as the queue is there
	var estimateEnded chan struct{}
	if a.estimateCancel != nil {
		a.estimateCancel(nil)
		estimateEnded = a.estimateEnded
	}
	a.queue = q
	// new work called off a shutdown still to come
	cancelled := a.stopShutdown()
	a.mutex.Unlock()
	if cancelled {
		a.send("shutdown:cancelled", nil)
	}
	a.logWatchedLeft(plans)
	if estimateEnded != nil {
		select {
		case <-estimateEnded:
		case <-time.After(estimateWait):
		}
	}
	go func() {
		sum := a.runQueue(ctx, q)
		a.mutex.Lock()
		a.queue = nil
		a.mutex.Unlock()
		cancel(nil)
		close(q.done)
		// told once the next queue can start
		a.send("job:done", sum)
	}()
	return nil
}

// consent skips the games whose destination has something the user did not say may be replaced (replace), but
// for the .p5z the watched folder made itself (redo) while the window's own plan still says it may be made again
// (ReplaceIf): asked for and not granted, it is skipped as watch_redo_refused. A replace the user said yes to is
// the user's: no redo then.
func consent(plans []jobs.Plan, replace, redo []string) {
	accepted, redone := map[string]bool{}, map[string]bool{}
	for _, path := range replace {
		accepted[pathKey(path)] = true
	}
	for _, path := range redo {
		redone[pathKey(path)] = true
	}
	for i, p := range plans {
		if len(p.Replace) == 0 || p.Block != "" {
			plans[i].ReplaceIf = nil
			continue
		}
		switch out := pathKey(p.Out); {
		case accepted[out]:
			plans[i].ReplaceIf = nil
		case redone[out] && p.ReplaceIf != nil:
		case redone[out]:
			plans[i].Block = "watch_redo_refused"
		default:
			plans[i].Block, plans[i].ReplaceIf = "exists", nil
		}
	}
}

// Append adds games to the queue of a section that runs: they are planned with its options, told
// to the page as queued (job:item) and done after the ones there. A game whose destination has
// something in it is skipped when its turn comes, unless replace says it may be replaced (or redo, for the
// .p5z the watched folder made, as in Start); with keepOriginals the originals of these games stay, whatever
// the queue does with the others. In Convert each goes by its own pair (an empty To as in plans), whatever the
// games there are; one whose output is the source of a game there, or whose source a game there makes, is skipped
// (duplicate_target), and one with no pair never runs.
// It gives the index in the queue of the first one; an error when no queue of that section runs
// or it is cancelled (the page then leaves them as they are).
func (a *App) Append(section string, items []jobs.Item, replace, redo []string, keepOriginals bool) (int, error) {
	a.mutex.Lock()
	q := a.queue
	a.mutex.Unlock()
	if q == nil || q.section != section || q.ctx.Err() != nil {
		return 0, errors.New("no queue of this section is running")
	}
	convert := section == "convert"
	saved, _ := settings.Load()
	if convert {
		items = fillTo(items, effectiveMode(saved.Mode))
	}
	plans := planWith(items, q.o, a.drives())
	if convert {
		watchedOnlyPacks(plans, effectiveMode(saved.Mode))
		a.watchRedo(plans)
	}
	q.mutex.Lock()
	defer q.mutex.Unlock()
	there := q.jobs.All()
	// only a game still to do or at work reads its source and makes its output: one that ended, was taken out or
	// is blocked may have what it made (or its source) converted again
	open := q.jobs.Open()
	sources := make([]jobs.Item, len(open))
	for n, other := range open {
		sources[n] = other.Item
	}
	for i := range plans {
		plans[i].KeepOriginal = keepOriginals
		// the same place as a game of the queue: the second meets the first
		for _, other := range there {
			if other.Out != "" && pathKey(other.Out) == pathKey(plans[i].Out) {
				plans[i].Warnings = append(plans[i].Warnings, "duplicate_target")
				break
			}
		}
		if !convert || plans[i].Block != "" {
			continue
		}
		// one would replace what the other reads
		mine := []jobs.Item{plans[i].Item}
		if jobs.MakesSourceOf(plans[i], sources) || slices.ContainsFunc(open, func(other jobs.Plan) bool { return jobs.MakesSourceOf(other, mine) }) {
			plans[i].Block = "duplicate_target"
		}
		// a game of Convert runs by its pair only
		if plans[i].Mode == "" && plans[i].Block == "" {
			plans[i].Block = "no_destination"
		}
	}
	// what is in the way, once a game blocked here is (it is not asked about)
	consent(plans, replace, redo)
	first, ok := q.jobs.Add(plans...)
	if !ok {
		return 0, errors.New("the queue has ended")
	}
	a.logWatchedLeft(plans)
	if q.share != nil {
		q.share.add(plans, q.o.Mode, q.o.Repair)
	}
	for i := range plans {
		a.send("job:item", itemEvent{I: first + i, State: jobs.StateQueued})
	}
	return first, nil
}

// Unqueue takes game i out of the queue of a section before its turn; false when it started
// already, or no queue of that section runs.
func (a *App) Unqueue(section string, i int) bool {
	a.mutex.Lock()
	q := a.queue
	a.mutex.Unlock()
	if q == nil || q.section != section {
		return false
	}
	q.mutex.Lock()
	defer q.mutex.Unlock()
	if !q.jobs.Remove(i) {
		return false
	}
	if q.share != nil {
		q.share.remove(i)
	}
	return true
}

// Skip stops game i of the queue of a section when it is the one at work: it ends Skipped ("skipped_now") and the
// queue goes on with the next. False for a game waiting or ended, or when no queue of that section runs.
func (a *App) Skip(section string, i int) bool {
	a.mutex.Lock()
	q := a.queue
	a.mutex.Unlock()
	if q == nil || q.section != section || q.jobs == nil {
		return false
	}
	return q.jobs.Skip(i)
}

// queue is the queue running: its context, how to stop it (with why: core.ErrClosing when the
// window closes), when the Runner returned (with what it made and did not verify taken away), its
// section and options, its games, how far it is (share, with the mutex of its progress) and its pause
// (nil for a queue that cannot pause).
type queue struct {
	ctx     context.Context
	cancel  context.CancelCauseFunc
	done    chan struct{}
	section string
	o       jobs.Options
	jobs    *jobs.Queue
	mutex   sync.Mutex
	share   *share
	pause   *core.Pause
}

// pausable are the sections whose queue can pause: Convert and Verify (with its repairs and repair data). What
// Details does (DLC added, an update, a send) cannot: a send would make the console stop the receive.
var pausable = map[string]bool{"convert": true, "verify": true}

// pausedEvent is "job:paused": the queue running is paused, or goes on.
type pausedEvent struct {
	Paused bool `json:"paused"`
}

var errNotPausable = errors.New("no queue that can pause is running")

// Pause pauses the queue running: the game at work stops at its next batch (the CPU and the disk go
// idle, memory stays), and nothing else starts until Resume. The page is told ("job:paused"). Cancel still
// cancels; closing the window cancels it as when it runs.
func (a *App) Pause() error { return a.setPaused(true) }

// Resume lets a paused queue go on from where it was.
func (a *App) Resume() error { return a.setPaused(false) }

func (a *App) setPaused(on bool) error {
	a.mutex.Lock()
	q := a.queue
	a.mutex.Unlock()
	if q == nil || q.pause == nil || q.ctx.Err() != nil {
		return errNotPausable
	}
	if q.pause.Set(on) {
		a.send("job:paused", pausedEvent{Paused: on})
	}
	return nil
}

// queuePaused tells whether a queue runs and is paused.
func (a *App) queuePaused() bool {
	a.mutex.Lock()
	q := a.queue
	a.mutex.Unlock()
	return q != nil && q.pause.On()
}

// Cancel stops the queue running: the game at work stops without leaving anything half made,
// and the ones waiting are not started.
func (a *App) Cancel() { a.stop(nil) }

// stop cancels the queue running, if any, with why.
func (a *App) stop(why error) {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	if a.queue != nil {
		a.queue.cancel(why)
	}
}

// working tells whether a queue is running.
func (a *App) working() bool {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	return a.queue != nil
}

// ChooseFiles asks for files of a section, and gives its games among them.
func (a *App) ChooseFiles(section string) ([]string, error) {
	if a.ctx == nil {
		return []string{}, errNoWindow
	}
	options := wailsruntime.OpenDialogOptions{}
	if pattern := sectionPatterns[section]; pattern != "" {
		options.Filters = []wailsruntime.FileFilter{{DisplayName: strings.ReplaceAll(pattern, ";", ", "), Pattern: pattern}}
	}
	paths, err := wailsruntime.OpenMultipleFilesDialog(a.ctx, options)
	if err != nil {
		return []string{}, err
	}
	return a.Expand(paths, section), nil
}

// ChooseDLC asks for DLC packages (.pkg), for the button of a game of Convert, and gives the ones of
// Convert among them: the page tells a DLC from a game once the engine reads it, and puts it with
// the game of its title ID. A dumped DLC folder is added as any folder is.
func (a *App) ChooseDLC() ([]string, error) {
	return a.chooseDLC("*.pkg", "convert")
}

// ChooseAddDLC asks, for Add DLC… of a .p5z, for DLC packages and the files of a dlc_emu setup the user brings
// (dlc_emu.ini, *.sprx), and gives what of them Add DLC… takes (see expandDLC).
func (a *App) ChooseAddDLC() ([]string, error) {
	// *.ini and not dlc_emu.ini: some systems' dialogs take only extensions (expandDLC leaves out any other .ini)
	return a.chooseDLC("*.pkg;*.ini;*.sprx", "dlc")
}

func (a *App) chooseDLC(pattern, section string) ([]string, error) {
	if a.ctx == nil {
		return []string{}, errNoWindow
	}
	paths, err := wailsruntime.OpenMultipleFilesDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Filters: []wailsruntime.FileFilter{{DisplayName: strings.ReplaceAll(pattern, ";", ", "), Pattern: pattern}},
	})
	if err != nil {
		return []string{}, err
	}
	return a.Expand(paths, section), nil
}

// ChooseFolder asks for folders, several at once where the dialog of the system takes them (on
// Windows, macOS, and Linux with zenity; else one, with the dialog of the window): each one a
// game, or a folder with games one level below.
func (a *App) ChooseFolder(section string) ([]string, error) {
	if a.ctx == nil {
		return []string{}, errNoWindow
	}
	choose := a.chooseFolders
	if choose == nil {
		choose = func() ([]string, error) { return system.ChooseFolders("MaxPack") }
	}
	paths, err := choose()
	if errors.Is(err, system.ErrNoMultiPicker) {
		var path string
		path, err = wailsruntime.OpenDirectoryDialog(a.ctx, wailsruntime.OpenDialogOptions{})
		paths = []string{path}
	}
	if err != nil {
		return []string{}, err
	}
	chosen := []string{}
	for _, path := range paths {
		if path != "" {
			chosen = append(chosen, path)
		}
	}
	return a.Expand(chosen, section), nil
}

// ChooseDest asks for the folder the games go to, from the last one chosen; "" when none is.
func (a *App) ChooseDest() (string, error) {
	if a.ctx == nil {
		return "", errNoWindow
	}
	options := wailsruntime.OpenDialogOptions{CanCreateDirectories: true}
	if saved, _ := settings.Load(); saved.LastDest != "" {
		if info, err := os.Stat(saved.LastDest); err == nil && info.IsDir() {
			options.DefaultDirectory = saved.LastDest
		}
	}
	return wailsruntime.OpenDirectoryDialog(a.ctx, options)
}

// ChooseRuntime asks for the libSceAmpr.sprx of ampr-emu-ng that reads zstd, for the dumps that
// do not carry one, in place of the one that comes with MaxPack; "" when none is chosen. One that
// does not read zstd is refused (the error starts with "runtime_not_zstd", which the page says in
// its language): a game given it would pack, verify and not start.
func (a *App) ChooseRuntime() (string, error) {
	if a.ctx == nil {
		return "", errNoWindow
	}
	open := wailsruntime.OpenFileDialog
	if a.openFile != nil {
		open = a.openFile
	}
	path, err := open(a.ctx, wailsruntime.OpenDialogOptions{
		Filters: []wailsruntime.FileFilter{{DisplayName: "libSceAmpr.sprx", Pattern: "*.sprx"}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if err := readsZstd(path); err != nil {
		return "", err
	}
	return path, nil
}

// runtimeMax is the most a libSceAmpr.sprx may take, as the engine takes it.
const runtimeMax = 64 << 20

// readsZstd tells whether a libSceAmpr.sprx reads the packs zstd: the one of ampr-emu-ng carries
// the mark AMPRZPK1, as the engine looks for it.
func readsZstd(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() || info.Size() == 0 || info.Size() > runtimeMax {
		return fmt.Errorf("runtime_not_zstd: %s does not look like a libSceAmpr.sprx (%d bytes)", path, info.Size())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Contains(data, []byte("AMPRZPK1")) {
		return fmt.Errorf("runtime_not_zstd: %s does not read zstd: it is not ampr-emu-ng's libSceAmpr.sprx", path)
	}
	return nil
}

// effectiveMode is the saved Mode as the window reads it: an "ffpkg", "ffpfs", "ffpfsc" or "pkg" kept while the engine does
// not write that format reads as exfat (as the page does), each by its own capability; nothing is written back to
// Settings.
func effectiveMode(mode jobs.Mode) jobs.Mode {
	switch {
	case mode == jobs.ModeFfpkg && !jobs.CanFfpkg(), mode == jobs.ModeFfpfs && !jobs.CanFfpfs(),
		mode == jobs.ModeFfpfsc && !jobs.CanFfpfsc(), mode == jobs.ModePkg && !jobs.CanPkg():
		return jobs.ModeExfat
	}
	return mode
}
