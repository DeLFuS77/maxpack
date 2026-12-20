// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/DeLFuS77/maxpack/gui/core"
	"github.com/DeLFuS77/maxpack/gui/jobs"
)

// maxNeighbours is the most games and DLC next to a game the reviewer reads, by name: a folder of downloads with
// hundreds of files is not read whole for one card.
const maxNeighbours = 64

// reviewEntry is what was read of a game or DLC next to another, for as long as it stays the same (its file's, or its
// dump folder's param.json, size and time).
type reviewEntry struct {
	size     int64
	mtime    time.Time
	passcode string
	item     jobs.Item
	ok       bool
}

// UpdateOffer is a game of a Convert queue that can update its game's older .p5z (Path, of Version) in its place with
// only what changed, instead of being compressed whole: the page asks the user which.
type UpdateOffer struct {
	Index   int    `json:"index"`
	Path    string `json:"path"`
	Version string `json:"version"`
}

// neighbourCandidate tells whether an entry of a folder may be a game or a DLC: a dump folder, a .p5z, a game image or
// a package. Anything else is never read.
func neighbourCandidate(folder string, entry os.DirEntry) bool {
	name := entry.Name()
	if entry.IsDir() {
		return isDump(filepath.Join(folder, name))
	}
	if !entry.Type().IsRegular() {
		return false
	}
	return strings.EqualFold(filepath.Ext(name), ".p5z") || jobs.IsImageName(name) || madeImageName(name) || jobs.IsPkgName(name)
}

// neighbours reads the games and DLC on the first level of folder (no further down) but the one at except, at most
// maxNeighbours: the ones named with title first (a name made by MaxPack says it), then by name; with onlyP5z, the .p5z
// only. It uses the engine's read-only call: nothing of them is written. One the engine cannot read is left out.
// Nothing when the folder cannot be listed or there is no engine.
func (a *App) neighbours(folder, except, title string, onlyP5z bool) []jobs.Item {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil
	}
	engine, err := a.engine()
	if err != nil {
		return nil
	}
	var paths []string
	for _, entry := range entries {
		path := filepath.Join(folder, entry.Name())
		if onlyP5z && !strings.EqualFold(filepath.Ext(entry.Name()), ".p5z") {
			continue
		}
		if neighbourCandidate(folder, entry) && (except == "" || pathKey(path) != pathKey(except)) {
			paths = append(paths, path)
		}
	}
	named := func(path string) bool {
		return title != "" && strings.Contains(strings.ToUpper(filepath.Base(path)), strings.ToUpper(title))
	}
	sort.SliceStable(paths, func(i, j int) bool {
		if named(paths[i]) != named(paths[j]) {
			return named(paths[i])
		}
		return strings.ToLower(filepath.Base(paths[i])) < strings.ToLower(filepath.Base(paths[j]))
	})
	if len(paths) > maxNeighbours {
		paths = paths[:maxNeighbours]
	}
	read := make([]reviewEntry, len(paths))
	var wait sync.WaitGroup
	slots := make(chan struct{}, libraryReaders)
	for i, path := range paths {
		wait.Add(1)
		slots <- struct{}{}
		go func() {
			defer wait.Done()
			defer func() { <-slots }()
			read[i] = a.neighbour(engine, path)
		}()
	}
	wait.Wait()
	items := []jobs.Item{}
	for _, entry := range read {
		if entry.ok {
			items = append(items, entry.item)
		}
	}
	return items
}

// neighbour reads one game or DLC, or gives what was kept of it while it is the same.
func (a *App) neighbour(engine, path string) reviewEntry {
	stamp := path
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		stamp = filepath.Join(path, "sce_sys", "param.json")
	}
	info, err := os.Stat(stamp)
	if err != nil {
		return reviewEntry{}
	}
	key, passcode := pathKey(path), strings.Join(core.PasscodeArgs(), " ")
	a.reviewMutex.Lock()
	kept, found := a.reviewCache[key]
	a.reviewMutex.Unlock()
	if found && kept.size == info.Size() && kept.mtime.Equal(info.ModTime()) && kept.passcode == passcode {
		return kept
	}
	entry := reviewEntry{size: info.Size(), mtime: info.ModTime(), passcode: passcode}
	if read, err := core.InfoReadOnly(engine, path); err == nil {
		entry.item, entry.ok = jobs.FromInfo(path, read), true
	}
	// one the engine could not read is kept too: it is the same until it changes
	a.reviewMutex.Lock()
	if a.reviewCache == nil {
		a.reviewCache = map[string]reviewEntry{}
	}
	a.reviewCache[key] = entry
	a.reviewMutex.Unlock()
	return entry
}

// Review is what the reviewer of Details says of a game (jobs.Review), from what it says of itself and the games and
// DLC next to it, on the first level of its folder. It writes nothing.
func (a *App) Review(game jobs.Item) []jobs.Finding {
	var others []jobs.Item
	if game.Path != "" && !game.IsDLC() {
		others = a.neighbours(filepath.Dir(game.Path), game.Path, jobs.TitleOf(game), false)
	}
	return jobs.Review(game, others)
}

// UpdateTargets are the games of a Convert queue going to a .p5z that can update their game's older .p5z in the folder
// each goes to (dest, or its own folder without one) with only what changed (jobs.UpdateTarget). It writes nothing.
func (a *App) UpdateTargets(items []jobs.Item, dest string) []UpdateOffer {
	offers := []UpdateOffer{}
	read := map[string][]jobs.Item{}
	for i, it := range items {
		if it.To != jobs.ToP5z {
			continue
		}
		folder := dest
		if folder == "" {
			folder = filepath.Dir(it.Path)
		}
		// the .p5z of the folder, the ones named with this game's title ID first, read once for each title
		key := pathKey(folder) + "|" + jobs.TitleOf(it)
		if _, done := read[key]; !done {
			read[key] = a.neighbours(folder, "", jobs.TitleOf(it), true)
		}
		if target, ok := jobs.UpdateTarget(it, read[key]); ok {
			offers = append(offers, UpdateOffer{Index: i, Path: target.Path, Version: target.Version})
		}
	}
	return offers
}
