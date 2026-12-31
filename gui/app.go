// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/DeLFuS77/maxpack/gui/bundled"
	"github.com/DeLFuS77/maxpack/gui/core"
	"github.com/DeLFuS77/maxpack/gui/internal/dt"
	"github.com/DeLFuS77/maxpack/gui/internal/par2"
	"github.com/DeLFuS77/maxpack/gui/internal/system"
	"github.com/DeLFuS77/maxpack/gui/internal/update"
	"github.com/DeLFuS77/maxpack/gui/internal/watch"
	"github.com/DeLFuS77/maxpack/gui/jobs"
	"github.com/DeLFuS77/maxpack/gui/settings"

	wailsoptions "github.com/wailsapp/wails/v2/pkg/options"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// App is what the window asks for: its methods are called from the page.
type App struct {
	ctx context.Context
	// what the window was started with, until the page takes it
	start launch
	// lets the next MaxPack start, once this window takes files
	started func()

	mutex     sync.Mutex
	pending   FilesAdd // files that came before the page asked for them
	pageReady bool
	queue     *queue // the queue running (see Start), nil when there is none
	// stops the comparison of levels or the measure at work (see tools.go), nil when none is
	toolCancel context.CancelCauseFunc
	// stops the estimate of a row of Compress at work (see Estimate), nil when none is
	estimateCancel context.CancelCauseFunc
	// the game the estimate at work is of, and closed once it ended
	estimatePath  string
	estimateEnded chan struct{}
	// whether the estimate at work is the Estimate button's run (EstimateGames), and what estimates found
	estimateList bool
	estimates    map[string]estimateKept

	// the shutdown or hibernation still to come once a queue ended (see power.go), nil when
	// none is, and which request it is, so a late timer knows it was replaced
	shutdown      *time.Timer
	shutdownRound int

	// closing while a queue runs (see closing.go): the words the page told for the question,
	// and whether the user said to cancel and close
	closeAsk, closeYes, closeNo string
	// the language the page speaks (TellLanguage), for what the Go side says
	pageLang       string
	closeConfirmed atomic.Bool

	// the files of the history (history.go), written one at a time
	historyMutex sync.Mutex

	// the download or upload of the Saves section at work (saves.go), nil when none is
	savesStop context.CancelFunc
	// a transfer open with another console to bring its saves (savespull.go), nil when none is
	savesPull *savesPullSession

	// what the tests stand in for; the zero values are the real ones
	savesTarget  func() (address, code string) // the console of the Saves section, instead of Settings'
	savesFolder  func() string                 // the saves folder, instead of Settings' or Documents'
	savesPullDial    func(ctx context.Context, port int) (net.Conn, error) // the other console's channels, instead of the network
	savesPullConsole func(ip net.IP) dt.Console                             // what the other console says of itself, instead of asking it
	savesPullDeriver dt.Deriver                                             // the session keys, instead of the jailbroken console's
	savesPullIdle    time.Duration                                          // how long an open transfer waits for what to bring, instead of ten minutes
	savesPiece   int64                         // the size of an upload's pieces, instead of 64 MiB
	coversBase   string                        // the store's address of a title's image, instead of the store's own
	coversFolder func() string                 // the covers folder, instead of the one in MaxPack's data
	// the title ids no store had a cover of, not asked again while MaxPack runs (covers.go)
	coversNone map[string]bool
	emit       func(event string, data any)
	extras     extras
	core       string        // the engine, when not the one Locate finds
	par2       string        // maxpack-par2, when not the one par2.Locate finds ("-" for none)
	fs         jobs.FS       // the drives, when not the ones of the system
	lang       func() string // the language of the notices, when not the one of the settings
	onEvent    func(i int, e core.Event)
	onItem     func(i int, state, detail string)
	// the dialog that chooses a file, when not the one of the system
	openFile func(ctx context.Context, options wailsruntime.OpenDialogOptions) (string, error)
	// the dialog that asks where to save a file, when not the one of the system
	saveFile func(ctx context.Context, options wailsruntime.SaveDialogOptions) (string, error)
	// whether an original can go to the recycle bin ("" when it can, else why: "no_bin",
	// "too_big", "too_long"), the clipboard and the browser, when not the ones of the system
	trashCheck func(path string) string
	clipboard  func(text string) error
	openURL    func(url string)
	// the dialog that chooses folders, when not the one of the system
	chooseFolders func() ([]string, error)

	// what the Console tab read of each .p5z of its list (see library.go), and its cover, by pathKey
	libraryMutex sync.Mutex
	libraryCache map[string]libraryEntry
	libraryIcons map[string]libraryIconEntry

	// what the reviewer of Details read of the games and DLC next to a game (see review.go), by pathKey
	reviewMutex sync.Mutex
	reviewCache map[string]reviewEntry

	// what the Console tab asked of the console (see consolestate.go): the back-off after a failure, and its icons
	consoleMutex   sync.Mutex
	consoleBackoff consoleBackoffState
	consoleIcons   map[consoleIconKey]string
	consoleCalls   map[string]*consoleCall

	notices      sync.Once
	noticesReady bool
	// whether the window is in front, as the page tells it (TellFront), and the stand-in of the tests
	pageFront atomic.Bool
	front     func() bool

	// the ampr-emu-ng that comes with MaxPack, written once to the folder of the settings (see
	// builtInRuntime): its path, "" when it could not be written
	runtimeOnce sync.Once
	runtimePath string

	// the watched folder (see watch.go): the watcher at work, whether the page listens, and how often and how
	// long when not the ones of watch.go (the tests); the watchers still at work (one stopped ends its look on
	// its own), and the stand-in of the tests for a look
	watchMutex             sync.Mutex
	watch                  *watching
	watchListening         bool
	watchEvery, watchQuiet time.Duration
	watchLoops             sync.WaitGroup
	watchPoll              func(*watch.Watcher) ([]string, error)
	watchWritingAfter      time.Duration

	// the question of the console's drives at work (see send.go), and how long it may take when not drivesTimeout
	drivesCancel  context.CancelFunc
	// pkgInfo is what the engine says of some packages (the tests give another), and pkgCancel stops the copy of
	// PkgQueuePrepare at work, if any
	pkgInfo   func(paths []string) ([]core.PackageInfo, error)
	pkgCancel context.CancelFunc
	// pkgRun runs the engine for the install of PkgQueueInstall (the tests give another)
	pkgRun func(ctx context.Context, args []string, env []string, onEvent func(core.Event)) (core.Event, int, error)
	drivesTimeout time.Duration

	// the look for a new version of this start (see update.go), and the stand-ins of the tests: where it
	// looks, how an installer is run and how MaxPack closes
	updateMutex sync.Mutex
	update      *updating
	updates     *update.Config
	// an update of MaxPack for the console is on its way (UpdateConsole)
	consoleUpdating bool
	updateClient    *http.Client
	runInstaller    func(path string) error
	quit            func()
}

// Setup is what the page shows before anything is chosen.
type Setup struct {
	Version     string `json:"version"`
	Core        string `json:"core"`
	CoreVersion string `json:"coreVersion"`
	CoreError   string `json:"coreError"`
	// CoreOtherVersion: maxpack-core is there but is of another version (CoreError says so)
	CoreOtherVersion bool `json:"coreOtherVersion"`
	// CanFfpkg: the engine writes .ffpkg (it does all the window needs and says "ffpkg")
	CanFfpkg bool `json:"canFfpkg"`
	// CanFfpfs, CanFfpfsc: the same for .ffpfs and .ffpfsc, each on its own
	CanFfpfs  bool `json:"canFfpfs"`
	CanFfpfsc bool `json:"canFfpfsc"`
	// CanPkg: the engine writes .pkg (pack --pkg), on its own
	CanPkg bool `json:"canPkg"`
	// CanCompare: the engine compares two .p5z (`compare`), for the Compare section
	CanCompare bool   `json:"canCompare"`
	// CanPkgQueue: the engine says what a .pkg is (`pkginfo`), for the install queue of the Console section
	CanPkgQueue bool `json:"canPkgQueue"`
	// CanPkgInstall: the engine asks the console to install the packages it received (`pkginstall`)
	CanPkgInstall bool `json:"canPkgInstall"`
	Lang       string `json:"lang"`
	Theme      string `json:"theme"`
	// BuiltInRuntime is the libSceAmpr.sprx of the ampr-emu-ng that comes with MaxPack, in the
	// folder of the settings, and BuiltInRuntimeVersion its release; both "" when it could not be
	// written there (then a game needs one chosen in Settings, as before)
	BuiltInRuntime        string `json:"builtInRuntime"`
	BuiltInRuntimeVersion string `json:"builtInRuntimeVersion"`
	// LogFile is where the window writes what it removed (the originals once checked)
	LogFile string `json:"logFile"`
	// Templates are the templates of the names Settings offers, the default first
	Templates []string `json:"templates"`
	// CPUThreads are the threads of this PC, which Compress gives the engine unless a measure
	// found fewer to be as fast (Settings.Threads)
	CPUThreads int `json:"cpuThreads"`
	// Explorer: this system has Settings › Windows Explorer (see shell.go); Portable: this copy
	// keeps everything next to it, and writes nothing in Windows
	Explorer bool `json:"explorer"`
	Portable bool `json:"portable"`
	// Par2 is maxpack-par2, which makes and uses the repair data of a .p5z, and Par2Version what it
	// says of itself; Par2Error, why there is none (a build of the window without it): the page then
	// offers no repair data, and says why
	Par2        string `json:"par2"`
	Par2Version string `json:"par2Version"`
	Par2Error   string `json:"par2Error"`
	// UpdateKey: this build has the key that checks new versions, so Settings can offer to look for them
	UpdateKey bool `json:"updateKey"`
	// Hibernate: this PC can hibernate, so the page offers it as what to do when done
	Hibernate bool `json:"hibernate"`
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	// the ampr-emu-ng that comes with MaxPack is written now, before anything asks for it
	a.builtInRuntime()
	// what the window was started with waits for the page, as what other MaxPack send does
	a.receive(a.start)
	a.start = launch{}
	if a.started != nil {
		a.started()
	}
}

// Setup says what the window runs with. It never fails: a missing or broken maxpack-core, or one
// of another version (one that does not do all the window needs, as --capabilities says), is
// reported in CoreError and the window opens all the same.
func (a *App) Setup() (setup Setup) {
	defer func() {
		jobs.SetFfpkg(setup.CanFfpkg)
		jobs.SetFfpfs(setup.CanFfpfs)
		jobs.SetFfpfsc(setup.CanFfpfsc)
		jobs.SetPkg(setup.CanPkg)
	}()
	saved, _ := settings.Load()
	core.SetPasscode(saved.Passcode)
	setup = Setup{Version: version, Lang: saved.EffectiveLang(), Theme: saved.Theme, LogFile: logFile(), Templates: jobs.Templates, CPUThreads: runtime.NumCPU(),
		Explorer: shell.available(), Portable: isPortable(), UpdateKey: a.updateAvailable(), Hibernate: system.CanHibernate()}
	if builtIn := a.builtInRuntime(); builtIn != "" {
		setup.BuiltInRuntime, setup.BuiltInRuntimeVersion = builtIn, bundled.Version()
	}
	if program, err := a.par2Program(); err != nil {
		setup.Par2Error = err.Error()
	} else if v, err := par2.Version(program); err != nil {
		setup.Par2Error = err.Error()
	} else {
		setup.Par2, setup.Par2Version = program, v
	}
	path, err := core.Locate()
	if err != nil {
		setup.CoreError = err.Error()
		return setup
	}
	setup.Core = path
	if setup.CoreVersion, err = core.Version(path); err != nil {
		setup.CoreError = err.Error()
		return setup
	}
	if can, err := core.Capabilities(path); err != nil || len(core.MissingOf(can)) > 0 {
		setup.CoreError, setup.CoreOtherVersion = "maxpack-core is of another version", true
	} else {
		setup.CanFfpkg, setup.CanFfpfs, setup.CanFfpfsc = can["ffpkg"], can["ffpfs"], can["ffpfsc"]
		setup.CanPkg = can["pkg"]
		setup.CanCompare = can["compare"]
		setup.CanPkgQueue = can["pkginfo"]
		setup.CanPkgInstall = can["pkg_install"]
	}
	return setup
}

// par2Program is maxpack-par2: the one the tests give, else the one next to the program.
func (a *App) par2Program() (string, error) {
	switch a.par2 {
	case "":
		return par2.Locate()
	case "-":
		return "", errors.New("maxpack-par2 not found")
	}
	return a.par2, nil
}

// builtInRuntime is the path of the ampr-emu-ng that comes with MaxPack: it is written to the folder
// of the settings once a run, only when it is not there or is not this one (bundled.Install), so
// the engine can be given it. "" when it could not be written.
func (a *App) builtInRuntime() string {
	a.runtimeOnce.Do(func() {
		if folder, err := settings.Dir(); err == nil {
			a.runtimePath, _ = bundled.Install(folder)
		}
	})
	return a.runtimePath
}

// GetSettings gives what the user chose in earlier runs.
func (a *App) GetSettings() settings.Settings {
	saved, _ := settings.Load()
	return saved
}

// SetSettings keeps what the user chose; what is not valid goes back to its default. The passcode
// of PS5 packages goes to the engine's runs from now on, and the watched folder is the one it says. The dump
// backups removed from Details stay as saved, whatever the page sends.
func (a *App) SetSettings(s settings.Settings) error {
	core.SetPasscode(s.Normalize().Passcode)
	before, _ := settings.Load()
	// the dump backups removed from Details are the window's (HideDumpBackups): what the page has of them may be old
	s.HiddenDumpBackups = before.HiddenDumpBackups
	if err := settings.Save(s); err != nil {
		return err
	}
	// the watched folder of Settings from now on: turned on, or another folder, it takes what is there as not new
	now := s.Normalize()
	a.rewatch(now.WatchOn && (!before.WatchOn || before.WatchFolder != now.WatchFolder))
	return nil
}

// bringToFront puts this window in front of the others (a variable, for the tests).
var bringToFront = system.BringToFront

// secondInstance takes what another MaxPack was started with (from the menu of the Explorer, Send
// to, a double click on a .p5z, or files dropped on MaxPack): this window comes to the front and
// the files go to the page, to the space the Explorer asked for or the one that fits them (see
// spaceOf). Wails calls it from its own goroutine, which the window coming to the front may wait
// for, so that goes apart.
func (a *App) secondInstance(data wailsoptions.SecondInstanceData) {
	go bringToFront()
	if start, ok := windowLaunch(absolute(data.Args, data.WorkingDirectory)); ok {
		a.receive(start)
	}
}
