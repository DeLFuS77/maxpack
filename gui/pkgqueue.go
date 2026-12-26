// SPDX-License-Identifier: GPL-3.0-or-later

package main

// Several .pkg for the console (Console › Install packages): the engine says what each one is, OrderPackages puts
// them in the order they are installed in (game, updates, DLC), and PkgQueuePrepare copies them to a drive (the USB
// the Package Installer of the console reads) with a number in front of each name, so the installer lists them in
// that order. Nothing is installed from here.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/DeLFuS77/maxpack/gui/core"
	"github.com/DeLFuS77/maxpack/gui/internal/system"
	"github.com/DeLFuS77/maxpack/gui/settings"
)

// PkgQueueView is what the page shows of the packages it was given: the plan, or why there is none ("no_engine":
// the engine does not say what a package is; "io": it could not ask, with Message).
type PkgQueueView struct {
	Plan    PkgPlan `json:"plan"`
	Error   string  `json:"error"`
	Message string  `json:"message"`
}

func (a *App) packagesInfo(paths []string) ([]core.PackageInfo, error) {
	if a.pkgInfo != nil {
		return a.pkgInfo(paths)
	}
	engine, err := a.engine()
	if err != nil {
		return nil, err
	}
	return core.PackagesInfo(engine, paths)
}

// PkgQueueScan says what the packages at paths are and the order they go in. It reads only their headers.
func (a *App) PkgQueueScan(paths []string) PkgQueueView {
	infos, err := a.packagesInfo(paths)
	if err != nil {
		return PkgQueueView{Plan: PkgPlan{Steps: []PkgStep{}, Problems: []PkgProblem{}}, Error: "io", Message: err.Error()}
	}
	return PkgQueueView{Plan: OrderPackages(infos)}
}

// PkgQueueChooseFiles asks for .pkg files and gives the ones chosen.
func (a *App) PkgQueueChooseFiles() ([]string, error) {
	if a.ctx == nil {
		return []string{}, errNoWindow
	}
	paths, err := wailsruntime.OpenMultipleFilesDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Filters: []wailsruntime.FileFilter{{DisplayName: "*.pkg", Pattern: "*.pkg"}},
	})
	if err != nil {
		return []string{}, err
	}
	return paths, nil
}

// PkgQueueChooseDest asks for the folder the packages are copied to (the root of the USB drive), "" if none.
func (a *App) PkgQueueChooseDest() (string, error) {
	if a.ctx == nil {
		return "", errNoWindow
	}
	return wailsruntime.OpenDirectoryDialog(a.ctx, wailsruntime.OpenDialogOptions{})
}

// PkgPrepareView is what PkgQueuePrepare did: how many packages are in the folder in order, which ones were left
// out and why (Problems, as the plan's, plus "no_space", "write_failed" with Detail, and "after_failed": an earlier
// package of its game did not go, and it would fail on the console without it), and whether it was cancelled.
type PkgPrepareView struct {
	Copied    int          `json:"copied"`
	Total     int          `json:"total"`
	Problems  []PkgProblem `json:"problems"`
	Cancelled bool         `json:"cancelled"`
	Error     string       `json:"error"`
	Message   string       `json:"message"`
}

type pkgProgress struct {
	Index int    `json:"index"` // the package at work, from 1
	Count int    `json:"count"`
	Name  string `json:"name"`
	Done  uint64 `json:"done"`  // bytes of it copied
	Size  uint64 `json:"size"`  // its bytes
}

// numbered is the name a package has in the folder: its place in the queue, two digits (three from 100 packages).
func numbered(index, count int, name string) string {
	width := 2
	if count >= 100 {
		width = 3
	}
	return fmt.Sprintf("%0*d-%s", width, index, name)
}

// PkgQueuePrepare copies the packages at paths to the folder dest, in the order of OrderPackages, each with its
// number in front. A package that cannot be copied is left out, and so are the ones of its game after it; the other
// games go on. One that is there already with the same size is not copied again.
func (a *App) PkgQueuePrepare(paths []string, dest string) PkgPrepareView {
	view := PkgPrepareView{Problems: []PkgProblem{}}
	if st, err := os.Stat(dest); err != nil || !st.IsDir() {
		view.Error = "no_dest"
		return view
	}
	infos, err := a.packagesInfo(paths)
	if err != nil {
		view.Error, view.Message = "io", err.Error()
		return view
	}
	plan := OrderPackages(infos)
	view.Problems = append(view.Problems, plan.Problems...)
	view.Total = len(plan.Steps)
	ctx, cancel := context.WithCancel(context.Background())
	a.mutex.Lock()
	if a.pkgCancel != nil {
		a.mutex.Unlock()
		cancel()
		view.Error = "busy"
		return view
	}
	a.pkgCancel = cancel
	a.mutex.Unlock()
	defer func() {
		cancel()
		a.mutex.Lock()
		a.pkgCancel = nil
		a.mutex.Unlock()
	}()
	failed := map[string]bool{} // the games a package of which did not go
	for i, step := range plan.Steps {
		if ctx.Err() != nil {
			view.Cancelled = true
			break
		}
		if step.Title != "" && failed[step.Title] {
			view.Problems = append(view.Problems, PkgProblem{Path: step.Path, Name: step.Name, Title: step.Title, Reason: "after_failed"})
			continue
		}
		err := a.copyPackage(ctx, step, filepath.Join(dest, numbered(i+1, len(plan.Steps), step.Name)), i+1, len(plan.Steps))
		switch {
		case err == nil:
			view.Copied++
		case errors.Is(err, context.Canceled):
			view.Cancelled = true
		default:
			reason, detail := "write_failed", err.Error()
			if errors.Is(err, errNoSpace) {
				reason, detail = "no_space", ""
			} else if errors.Is(err, errInDest) {
				reason, detail = "in_dest", ""
			}
			view.Problems = append(view.Problems, PkgProblem{Path: step.Path, Name: step.Name, Title: step.Title, Reason: reason, Detail: detail})
			if step.Title != "" {
				failed[step.Title] = true
			}
		}
		if view.Cancelled {
			break
		}
	}
	return view
}

// PkgQueueCancel stops the copy of PkgQueuePrepare at work, if any: what it had copied stays, and the package it
// was copying is taken away.
func (a *App) PkgQueueCancel() {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	if a.pkgCancel != nil {
		a.pkgCancel()
	}
}

var (
	errNoSpace = errors.New("no room on the drive")
	errInDest  = errors.New("it is in the folder already")
)

// copyPackage copies a package to out, through a ".part" file that takes its name once whole. One already there
// with the size it has is left as it is.
func (a *App) copyPackage(ctx context.Context, step PkgStep, out string, index, count int) error {
	src, err := os.Open(step.Path)
	if err != nil {
		return err
	}
	defer src.Close()
	st, err := src.Stat()
	if err != nil {
		return err
	}
	size := uint64(st.Size())
	if same, _ := sameFile(step.Path, out); same {
		return errInDest
	}
	if have, err := os.Stat(out); err == nil && have.Mode().IsRegular() && uint64(have.Size()) == size {
		return nil
	}
	// an earlier copy of the same package under another number is not counted: the room needed is the package's
	if free, err := system.FreeSpace(filepath.Dir(out)); err == nil && free < size {
		return errNoSpace
	}
	part := out + ".part"
	dst, err := os.Create(part)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			dst.Close()
			os.Remove(part)
		}
	}()
	buf := make([]byte, 4<<20)
	var done uint64
	last := time.Now()
	a.send("pkgqueue:progress", pkgProgress{Index: index, Count: count, Name: step.Name, Size: size})
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, rerr := src.Read(buf)
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				if isNoSpace(werr) {
					return errNoSpace
				}
				return werr
			}
			done += uint64(n)
			if time.Since(last) > 250*time.Millisecond {
				last = time.Now()
				a.send("pkgqueue:progress", pkgProgress{Index: index, Count: count, Name: step.Name, Done: done, Size: size})
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if err := dst.Close(); err != nil {
		if isNoSpace(err) {
			return errNoSpace
		}
		return err
	}
	if err := os.Rename(part, out); err != nil {
		return err
	}
	ok = true
	a.send("pkgqueue:progress", pkgProgress{Index: index, Count: count, Name: step.Name, Done: size, Size: size})
	return nil
}

func sameFile(a, b string) (bool, error) {
	sa, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	sb, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	return os.SameFile(sa, sb), nil
}

// isNoSpace tells a write that failed because the drive is full.
func isNoSpace(err error) bool {
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "no space left") || strings.Contains(text, "not enough space") || strings.Contains(text, "disk is full")
}

// ---- installing on the console -------------------------------------------------------------------------------------------------

// PkgInstallView is what PkgQueueInstall did: how many packages the console installed, which did not (Problems: "send_failed" or
// "install_failed" with the engine's or the console's words in Detail, "after_failed" as in PkgPrepareView, "unreadable" and
// "duplicate_game" as in the plan), and whether it was cancelled. Error: "no_console" (Settings has no address or no code),
// "install_unsupported" (a console before MaxPack 1.7.0), "game_running", "busy", "unreachable", "bad_code", "receive_off", "io".
type PkgInstallView struct {
	Installed int          `json:"installed"`
	Total     int          `json:"total"`
	Problems  []PkgProblem `json:"problems"`
	Cancelled bool         `json:"cancelled"`
	Error     string       `json:"error"`
	Message   string       `json:"message"`
}

// pkgInstallProgress is "pkgqueue:progress" while it sends or the console installs: phase "sending" or "installing", the
// package at work (from 1) of count, and its percent.
type pkgInstallProgress struct {
	Phase string `json:"phase"`
	Index int    `json:"index"`
	Count int    `json:"count"`
	Name  string `json:"name"`
	Done  uint64 `json:"done"`
	Size  uint64 `json:"size"`
}

func (a *App) runPkgEngine(ctx context.Context, args []string, env []string, onEvent func(core.Event)) (core.Event, int, error) {
	if a.pkgRun != nil {
		return a.pkgRun(ctx, args, env, onEvent)
	}
	engine, err := a.engine()
	if err != nil {
		return core.Event{}, -1, err
	}
	return core.RunWith(ctx, engine, args, core.RunOptions{Env: env}, onEvent)
}

// PkgQueueInstall sends the packages at paths to the console of Settings, in the order of OrderPackages, and has the console
// install them in that order. A package that does not arrive (or whose game's earlier package did not install) is left out with
// the rest of its game; the other games go on. NOT tried on a console: what the console does with them is its installer's.
func (a *App) PkgQueueInstall(paths []string, drive string) PkgInstallView {
	view := PkgInstallView{Problems: []PkgProblem{}}
	saved, _ := settings.Load()
	if saved.ConsoleIP == "" || saved.ConsoleCode == "" {
		view.Error = "no_console"
		return view
	}
	infos, err := a.packagesInfo(paths)
	if err != nil {
		view.Error, view.Message = "io", err.Error()
		return view
	}
	plan := OrderPackages(infos)
	view.Problems = append(view.Problems, plan.Problems...)
	view.Total = len(plan.Steps)
	ctx, cancel := context.WithCancel(context.Background())
	a.mutex.Lock()
	if a.pkgCancel != nil {
		a.mutex.Unlock()
		cancel()
		view.Error = "busy"
		return view
	}
	a.pkgCancel = cancel
	a.mutex.Unlock()
	defer func() {
		cancel()
		a.mutex.Lock()
		a.pkgCancel = nil
		a.mutex.Unlock()
	}()
	env := []string{core.SendCodeEnv + "=" + saved.ConsoleCode}
	failed := map[string]bool{}
	var sent []PkgStep
	for i, step := range plan.Steps {
		if ctx.Err() != nil {
			view.Cancelled = true
			break
		}
		if step.Title != "" && failed[step.Title] {
			view.Problems = append(view.Problems, PkgProblem{Path: step.Path, Name: step.Name, Title: step.Title, Reason: "after_failed"})
			continue
		}
		args := []string{"send", step.Path, saved.ConsoleIP}
		if drive != "" {
			args = append(args, "--drive", drive)
		}
		result, _, err := a.runPkgEngine(ctx, args, env, func(e core.Event) {
			if e.Kind == "progress" && e.Phase == "sending" {
				a.send("pkgqueue:progress", pkgInstallProgress{Phase: "sending", Index: i + 1, Count: len(plan.Steps), Name: step.Name, Done: e.Done, Size: e.Total})
			}
		})
		ok, _ := result.Raw["ok"].(bool)
		switch {
		case ctx.Err() != nil:
			view.Cancelled = true
		case err == nil && ok:
			if got, _ := result.Raw["drive"].(string); drive == "" && got != "" {
				drive = got // the console's choice for the first goes for the rest, which the installer is told too
			}
			sent = append(sent, step)
		default:
			code, _ := result.Raw["error"].(string)
			detail := code
			if m, _ := result.Raw["message"].(string); m != "" {
				detail = m
			} else if err != nil {
				detail = err.Error()
			}
			view.Problems = append(view.Problems, PkgProblem{Path: step.Path, Name: step.Name, Title: step.Title, Reason: "send_failed", Detail: detail})
			if step.Title != "" {
				failed[step.Title] = true
			}
		}
		if view.Cancelled {
			break
		}
	}
	if view.Cancelled || len(sent) == 0 {
		return view
	}
	// the console installs what arrived, in the order it was sent in
	args := []string{"pkginstall", saved.ConsoleIP}
	if drive != "" {
		args = append(args, "--drive", drive)
	}
	for _, step := range sent {
		name := step.Name
		if step.Title != "" {
			name += "@" + step.Title
		}
		args = append(args, name)
	}
	byName := map[string]PkgStep{}
	for _, step := range sent {
		byName[step.Name] = step
	}
	result, _, err := a.runPkgEngine(ctx, args, env, func(e core.Event) {
		if e.Kind == "progress" && e.Phase == "installing" {
			index, _ := e.Raw["index"].(float64)
			count, _ := e.Raw["count"].(float64)
			name, _ := e.Raw["name"].(string)
			a.send("pkgqueue:progress", pkgInstallProgress{Phase: "installing", Index: int(index), Count: int(count), Name: name, Done: e.Done, Size: e.Total})
		}
	})
	if ctx.Err() != nil {
		view.Cancelled = true
	}
	list, _ := result.Raw["packages"].([]any)
	for _, entry := range list {
		p, _ := entry.(map[string]any)
		name, _ := p["name"].(string)
		state, _ := p["state"].(string)
		why, _ := p["error"].(string)
		step := byName[name]
		switch state {
		case "done":
			view.Installed++
		case "failed":
			view.Problems = append(view.Problems, PkgProblem{Path: step.Path, Name: name, Title: step.Title, Reason: "install_failed", Detail: why})
		case "skipped":
			view.Problems = append(view.Problems, PkgProblem{Path: step.Path, Name: name, Title: step.Title, Reason: "after_failed"})
		}
	}
	if code, _ := result.Raw["error"].(string); code != "" && code != "install_failed" && len(list) == 0 {
		view.Error = code
		view.Message, _ = result.Raw["message"].(string)
	} else if err != nil && len(list) == 0 && !view.Cancelled {
		view.Error, view.Message = "io", err.Error()
	}
	return view
}
