// SPDX-License-Identifier: GPL-3.0-or-later

// Package core runs maxpack-core, the engine of MaxPack, and reads what it says.
package core

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// CancelGrace is how long Run waits for the engine to stop after asking it to cancel, before it
// kills it. It is only for an engine that hangs: one that cancels finishes the batch at work
// first (a 32 MiB zstd 19 frame on each thread) and then takes away what it wrote, which on a slow
// USB takes a while; killed before, it would leave that half written.
var CancelGrace = 120 * time.Second

// ErrClosing is the cause of a cancel because the window closes (context.WithCancelCause): the
// engine is asked to cancel and its input is closed, but it is never killed, so it takes away
// what it wrote on its own even once the window is gone.
var ErrClosing = errors.New("the window is closing")

// Required is what the window needs of the engine, as `maxpack --capabilities` says it: an engine
// that does not say one of them is of another version. "images": it reads the images ShadowMountPlus
// mounts (.ffpkg, .ffpfs, .ffpfsc), which the window offers besides folders and .exfat; "fpkg" and
// "passcode": it reads PS5 debug packages (.pkg), with the passcode of Settings; "completeness":
// info --json says whether a game has every file of the original package, and pack takes
// --leave-out-leftovers; "dlc": pack takes --dlc, and info --json says what a DLC is and the DLC a
// game carries; "grow": add, update and compact grow a .p5z by appending, and info --json says how
// many times one grew; "pause": --control stdin takes "pause" and "resume"; "import": pack takes a game
// packed already with zstd packs, and --keep-packs, and info --json says its packs; "exfat": pack takes
// --exfat and reads the image back before it ends, and verify, unpack and info read an .exfat it made;
// "send_exfat": send takes an .exfat (send contract v4, its SHA-256 in finish, the phase "hashing").
// What the window only offers when the engine says it is in Optional.
var Required = []string{"progress_json", "control_stdin", "max_file_size", "info_json", "icon", "packs", "content_id", "levels", "measure", "images", "fpkg", "passcode", "completeness", "dlc", "grow", "pause", "import", "exfat", "send_exfat"}

// Optional is what the window offers only when the engine says it, as `maxpack --capabilities` does; an
// engine without one of them is not of another version (it is not in Missing). "ffpkg": pack takes --ffpkg
// and writes a .ffpkg image, and a .p5z, .exfat or .ffpkg MaxPack made is converted to one without
// compressing again. "ffpfs" and "ffpfsc": pack takes --ffpfs and --ffpfsc and writes a .ffpfs or a .ffpfsc image
// (each on its own; the engine's "send_ffpfs" and "send_ffpfsc" are the same for send). "pkg": pack takes --pkg and
// writes a PS5 package (.pkg). "compare": `compare` tells which files two .p5z of a game differ in.
var Optional = []string{"ffpkg", "ffpfs", "ffpfsc", "pkg", "compare", "pkginfo", "pkg_install"}

// passcode is the one of Settings › FPKG passcode ("" is the default, which the engine knows).
var passcode atomic.Value

// SetPasscode gives the engine, from now on, the passcode of a PS5 package that is not the default
// ("" for the default). Every run of the engine that reads a game (info, icon, pack, analyze) takes it.
func SetPasscode(p string) { passcode.Store(p) }

// PasscodeArgs are the arguments of the passcode for a run of the engine that reads a game: none for
// the default.
func PasscodeArgs() []string {
	if p, _ := passcode.Load().(string); p != "" {
		return []string{"--passcode", p}
	}
	return nil
}

// ValidPasscode tells whether p is a passcode a package can have: 32 printable ASCII characters,
// no spaces (as the engine wants it).
func ValidPasscode(p string) bool {
	if len(p) != 32 {
		return false
	}
	for i := 0; i < len(p); i++ {
		if p[i] < 0x21 || p[i] > 0x7E {
			return false
		}
	}
	return true
}

// Event is a line of the engine: "progress" or the final "result".
type Event struct {
	Kind, Phase string
	Done, Total uint64
	Raw         map[string]any
}

// Name is the file of the engine next to the window.
func Name() string {
	if runtime.GOOS == "windows" {
		return "maxpack-core.exe"
	}
	return "maxpack-core"
}

// Locate finds the engine: MAXPACK_CORE, else next to the program.
func Locate() (string, error) {
	if path := os.Getenv("MAXPACK_CORE"); path != "" {
		if info, err := os.Stat(path); err != nil || info.IsDir() {
			return "", fmt.Errorf("maxpack-core not found at %s (MAXPACK_CORE)", path)
		}
		return path, nil
	}
	program, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("maxpack-core not found: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(program); err == nil {
		program = resolved
	}
	path := filepath.Join(filepath.Dir(program), Name())
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return "", fmt.Errorf("maxpack-core not found: it should be next to the program, at %s", path)
	}
	return path, nil
}

// Version is what the engine says of itself ("maxpack 1.0 (zstd ..., zlib ...)").
func Version(core string) (string, error) {
	out, err := hide(exec.Command(core, "--version")).Output()
	if err != nil {
		return "", fmt.Errorf("maxpack-core does not respond: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// Capabilities is what the engine says it can do, as `--capabilities` gives it; an error when it does
// not answer it (an engine of before it) or answers something else.
func Capabilities(core string) (map[string]bool, error) {
	var stderr bytes.Buffer
	command := hide(exec.Command(core, "--capabilities"))
	command.Stderr = &stderr
	out, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("maxpack-core does not say what it can do: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	var can map[string]bool
	if err := json.Unmarshal(out, &can); err != nil {
		return nil, fmt.Errorf("maxpack-core does not say properly what it can do: %w", err)
	}
	return can, nil
}

// Missing gives what of Required the engine does not do, from `--capabilities`; an error when it
// does not answer it (an engine of before it).
func Missing(core string) ([]string, error) {
	can, err := Capabilities(core)
	if err != nil {
		return nil, err
	}
	return MissingOf(can), nil
}

// MissingOf is what of Required the capabilities in can do not say.
func MissingOf(can map[string]bool) []string {
	missing := []string{}
	for _, need := range Required {
		if !can[need] {
			missing = append(missing, need)
		}
	}
	return missing
}

func parse(line []byte) (Event, bool) {
	var raw map[string]any
	if json.Unmarshal(line, &raw) != nil {
		return Event{}, false
	}
	var numbers struct {
		Event, Phase string
		Done, Total  uint64
	}
	json.Unmarshal(line, &numbers)
	return Event{Kind: numbers.Event, Phase: numbers.Phase, Done: numbers.Done, Total: numbers.Total, Raw: raw}, true
}

// Run runs the engine with args plus --progress json --control stdin, and gives each line but the result
// to onEvent (which may be nil): its progress, and "paused" and "resumed" as it pauses (RunOptions.Pause). When ctx ends it asks the engine to cancel, closes its input and
// waits for it, up to CancelGrace; an engine that does not stop by then is killed, and Run gives a
// result of its own ({"ok": false, "error": "cancelled"}) with code 130, as an engine that
// cancelled would. When ctx ends with the cause ErrClosing the engine is never killed. It gives
// the result, and the exit code of the engine.
func Run(ctx context.Context, core string, args []string, onEvent func(Event)) (Event, int, error) {
	return RunWith(ctx, core, args, RunOptions{}, onEvent)
}

// RunOptions are how the engine is run.
type RunOptions struct {
	// Low runs it below the other programs, so the PC stays usable while it works: below normal on
	// Windows (its threads go with it), nice 10 on macOS and Linux
	Low bool
	// Env are variables ("NAME=value") the engine gets in its environment as well as the window's
	Env []string
	// Pause, when there is one, is the pause of the queue: the engine is told "pause" on its input while
	// it is on (also when it starts so), and "resume" once it is off
	Pause *Pause
	// Stderr, when there is one, also gets what the engine writes on its stderr, as it comes (the names an
	// .exfat cannot hold, which its result only counts); it is written to until RunWith returns
	Stderr io.Writer
}

// alsoTo is RunOptions.Stderr as the engine's stderr is copied to it: a write it refuses never stops that copy,
// which would leave the engine writing to a closed pipe.
type alsoTo struct{ w io.Writer }

func (a alsoTo) Write(b []byte) (int, error) {
	a.w.Write(b)
	return len(b), nil
}

// RunWith is Run with options.
func RunWith(ctx context.Context, core string, args []string, options RunOptions, onEvent func(Event)) (Event, int, error) {
	command, started := engineCommand(core, append(append([]string{}, args...), "--progress", "json", "--control", "stdin"), options.Low)
	if len(options.Env) > 0 {
		command.Env = append(os.Environ(), options.Env...)
	}
	stdin, err := command.StdinPipe()
	if err != nil {
		return Event{}, -1, err
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		return Event{}, -1, err
	}
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if options.Stderr != nil {
		command.Stderr = io.MultiWriter(&stderr, alsoTo{options.Stderr})
	}
	if err := command.Start(); err != nil {
		return Event{}, -1, err
	}
	if started != nil {
		started(command.Process)
	}
	// what the engine is told on its input: the pause as it is now, and cancel; never after it is closed
	var input sync.Mutex
	inputClosed := false
	say := func(line string) {
		input.Lock()
		defer input.Unlock()
		if !inputClosed {
			stdin.Write([]byte(line + "\n"))
		}
	}
	closeInput := func() {
		input.Lock()
		defer input.Unlock()
		if !inputClosed {
			inputClosed = true
			stdin.Close()
		}
	}
	if options.Pause != nil {
		// each change says the pause as it is when its turn comes, so the last line said is the last state
		tell := func() {
			input.Lock()
			defer input.Unlock()
			if inputClosed {
				return
			}
			if options.Pause.On() {
				stdin.Write([]byte("pause\n"))
			} else {
				stdin.Write([]byte("resume\n"))
			}
		}
		defer options.Pause.Listen(func(bool) { tell() })()
		if options.Pause.On() {
			tell()
		}
	}
	ended := make(chan struct{})
	stopped := make(chan struct{})
	var killed atomic.Bool
	go func() {
		defer close(stopped)
		select {
		case <-ctx.Done():
			say("cancel")
			closeInput()
			if errors.Is(context.Cause(ctx), ErrClosing) {
				<-ended
				return
			}
			select {
			case <-ended:
			case <-time.After(CancelGrace):
				killed.Store(true)
				command.Process.Kill()
			}
		case <-ended:
			closeInput()
		}
	}()

	var result Event
	reader := bufio.NewReaderSize(stdout, 1<<16)
	for {
		line, err := reader.ReadBytes('\n')
		if event, ok := parse(bytes.TrimSpace(line)); ok {
			if event.Kind == "result" {
				result = event
			} else if onEvent != nil {
				onEvent(event)
			}
		}
		if err != nil {
			break
		}
	}
	waitErr := command.Wait()
	close(ended)
	<-stopped

	if killed.Load() {
		// "killed": it said nothing of how it ended (what a send leaves on the console stays there)
		return Event{Kind: "result", Raw: map[string]any{"event": "result", "ok": false, "error": "cancelled", "killed": true}}, 130, nil
	}
	code := command.ProcessState.ExitCode()
	var exit *exec.ExitError
	if waitErr != nil && !errors.As(waitErr, &exit) {
		return result, code, waitErr
	}
	if result.Kind != "result" {
		message := strings.TrimSpace(stderr.String())
		return result, code, fmt.Errorf("maxpack-core ended without a result (code %d): %s", code, message)
	}
	if ok, _ := result.Raw["ok"].(bool); !ok && result.Raw != nil {
		if _, said := result.Raw[EngineErrorKey]; !said {
			if line := EngineError(stderr.String()); line != "" {
				result.Raw[EngineErrorKey] = line
			}
		}
	}
	return result, code, nil
}

// EngineErrorKey is where RunWith puts, in the result of a run that failed, the engine's own words of why (EngineError).
const EngineErrorKey = "engine_error"

// engineErrorMax is how much of the engine's words of an error is kept, in bytes.
const engineErrorMax = 300

// EngineError is the last "error: ..." line the engine wrote on its stderr, without "error: ", in English as the engine
// writes it, for a report: each path in it becomes <file> with its extension (a path says the name of the user, a
// file's name that of a game), "; " becomes ", " (it separates the parts of a detail) and it is cut to 300 bytes.
// "" when there is none.
func EngineError(stderr string) string {
	line := ""
	for _, l := range strings.Split(stderr, "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(l), "error: "); ok && strings.TrimSpace(rest) != "" {
			line = strings.TrimSpace(rest)
		}
	}
	line = strings.ReplaceAll(HidePaths(line), "; ", ", ")
	if len(line) > engineErrorMax {
		cut := engineErrorMax
		for cut > 0 && !utf8.RuneStart(line[cut]) {
			cut--
		}
		line = line[:cut] + "…"
	}
	return line
}

// pathIn is a path in a message: from a drive (C:\ or C:/), a UNC or long prefix (two backslashes) or a folder of
// users and disks on macOS and Linux, up to a ": ", ";", a quote, the end of the line or of the message. What comes
// before a slash of the Unix kind has to be the start or a space, a quote, "(" or "=". Words after a path up to there
// go with it: a name with spaces cannot be told from them.
var pathIn = regexp.MustCompile(`(?i)(?:\b[a-z]:[\\/]|\\\\|(?:^|[\s"'(=])/(?:home|users|volumes|media|mnt|run|tmp|var|private|root|opt|srv)/)(?:[^:;"'\r\n]|:[^\s])*`)

// pathExt is the extension at the end of a path's last part.
var pathExt = regexp.MustCompile(`\.[A-Za-z0-9_-]{1,12}$`)

// HidePaths puts <file>, with the extension of the file, in the place of each path in s (pathIn).
func HidePaths(s string) string {
	return pathIn.ReplaceAllStringFunc(s, func(p string) string {
		lead := ""
		if p != "" && (p[0] == ' ' || p[0] == '\t' || p[0] == '"' || p[0] == '\'' || p[0] == '(' || p[0] == '=') {
			lead, p = p[:1], p[1:]
		}
		p = strings.TrimRight(p, " .,)")
		name := p[strings.LastIndexAny(p, `\/`)+1:]
		return lead + "<file>" + pathExt.FindString(name)
	})
}

// Info is `info --json` of a folder, an image or a .p5z.
func Info(core, path string) (map[string]any, error) {
	var stderr bytes.Buffer
	command := hide(exec.Command(core, append([]string{"info", "--json", path}, PasscodeArgs()...)...))
	command.Stderr = &stderr
	out, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("info of %s: %w: %s", path, err, strings.TrimSpace(stderr.String()))
	}
	var info map[string]any
	if err := json.Unmarshal(out, &info); err != nil {
		return nil, fmt.Errorf("info of %s: invalid response: %w", path, err)
	}
	return info, nil
}

// InfoReadOnly is Info of a .p5z that never undoes an interrupted change of it (`--read-only`): the
// file is not written, and its "interrupted_append" says whether a change was left half done.
func InfoReadOnly(core, path string) (map[string]any, error) {
	var stderr bytes.Buffer
	command := hide(exec.Command(core, append([]string{"info", "--json", "--read-only", path}, PasscodeArgs()...)...))
	command.Stderr = &stderr
	out, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("info of %s: %w: %s", path, err, strings.TrimSpace(stderr.String()))
	}
	var info map[string]any
	if err := json.Unmarshal(out, &info); err != nil {
		return nil, fmt.Errorf("info of %s: invalid response: %w", path, err)
	}
	return info, nil
}

// Compare is `compare --json` of two .p5z of a game: what the engine says of them, also when it could not
// compare them ("ok" false, with its "error", "which" and "message"); an error only when it said nothing
// of them. The engine never writes either .p5z.
func Compare(core, before, after string) (map[string]any, error) {
	var stderr bytes.Buffer
	command := hide(exec.Command(core, "compare", before, after, "--json"))
	command.Stderr = &stderr
	out, err := command.Output()
	var said map[string]any
	if json.Unmarshal(out, &said) == nil && said != nil {
		return said, nil
	}
	if err != nil {
		return nil, fmt.Errorf("compare: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil, fmt.Errorf("compare: invalid response")
}

// Icon writes the icon of the game to out, as a PNG; an error when it has none.
func Icon(core, path, out string) error {
	var stderr bytes.Buffer
	command := hide(exec.Command(core, append([]string{"icon", path, "-o", out}, PasscodeArgs()...)...))
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("icon of %s: %w: %s", path, err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// IconReadOnly is Icon of a .p5z that never undoes an interrupted change of it (`--read-only`).
func IconReadOnly(core, path, out string) error {
	var stderr bytes.Buffer
	command := hide(exec.Command(core, append([]string{"icon", "--read-only", path, "-o", out}, PasscodeArgs()...)...))
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("icon of %s: %w: %s", path, err, strings.TrimSpace(stderr.String()))
	}
	return nil
}
