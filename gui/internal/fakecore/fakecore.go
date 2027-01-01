// SPDX-License-Identifier: GPL-3.0-or-later

// Package fakecore lets the binary of a test stand in for maxpack-core: a test runs itself as the
// engine (os.Args[0]) with MP_FAKE_CORE saying how that engine behaves. Only the tests use it.
package fakecore

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Env says that the binary is to act as the engine, and how:
//   - "stubborn": tells some progress and then ignores cancel, for a minute;
//   - "old": an engine of before --capabilities: it knows --version and nothing else;
//   - "partial": an engine that says it can do less than the window needs;
//   - "writes-stubborn": writes part of its output (-o) and then ignores cancel, for a minute;
//   - "writes-slow-clean": writes part of its output and, once cancelled (the line "cancel", or
//     its input closed), takes MP_FAKE_CLEAN_MS (1000 by default) to take it away, as a big
//     batch of zstd on a slow disk does; then it leaves <output>.cleaned and ends as cancelled.
//   - "exists": something that is not the engine's is at its output (-o) when it looks: it writes
//     part of it and refuses with error "exists" (exit 1), as the real one does.
//   - "no-zstd-runtime": pack writes its output and ends well, saying that what it made carries no
//     runtime that reads zstd (runtime_without_zstd), as the real one does for a dump without one
//     and no --runtime; verify ends well.
//   - "from-packed": pack writes its output and ends well, saying it was made from a game packed already
//     at level 5 (from_packed, packed_level), its packs kept when given --keep-packs (kept_packs), as
//     the real one does; and a game whose folder ends in "-dump" was not packed. verify ends well.
//   - "priority": ends well at once, saying the priority it runs at ("priority" in its result: see
//     NormalPriority and LowPriority).
//   - "compacts": compact IN -o OUT writes OUT as IN without its "+grown" (refusing an OUT that is there, "exists"),
//     tells some progress and ends well; verify ends well. "compacts-bad-verify" finds a damaged file when it verifies;
//     "compacts-waits" writes part of OUT and waits for cancel there (it then deletes it, as the real one does), and
//     "compacts-verify-waits" waits for cancel as it verifies.
//   - "writes": pack and unpack write their output (in an empty folder that is there too), tell
//     some progress and end well; verify ends well.
//   - "bad-verify": as "writes", but verify finds a damaged file.
//   - "writes-one-waits": as "writes", but a pack or unpack whose output (-o) has WaitsEnv in it writes part of it,
//     tells some progress and waits for cancel (the line "cancel", or its input closed), then ends as cancelled
//     (exit 130) and leaves what it wrote, as an engine stopped before it took it away would.
//   - "writes-info": as "writes", and info --json as "info" (by the name of the file, its tmp name too).
//   - "info": info --json says of a game what the JSON file InfoEnv has under the name of its file
//     or folder, and fails for any other; icon writes the head of a PNG (-o) for a game whose JSON
//     there has "icon": true, and finds none for any other. info --json takes --read-only before the
//     path, and icon takes it before the path too. When CallsEnv names a file, each call of info or
//     icon adds a line to it: its arguments, separated by tabs.
//   - "levels": analyze --levels tells two levels (3 and 19) as it goes and in its result, with the
//     threads it was given (8 without --threads); given a list after --levels, only the ones of them in it; and the priority it runs at.
//   - "measure": measure tries 2, 4, 6 and 8 threads of 8, recommends 6 (8 is the fastest) at the
//     level given, and says the disk of the folder given (none without one).
//   - "waits": tells some progress and waits for cancel (the line "cancel", or its input closed),
//     then ends as cancelled.
//   - "grows": add and update append "+grown" to the .p5z they are given, tell some progress and end
//     well, saying what a real one says; verify ends well; info --json is as "info".
//   - "mostly": as "grows", but update refuses with error "mostly_changed" unless given --force, and add of a
//     folder named dlc_emu refuses with error "emu_taken" (file "fakelib/libSceAppContent.sprx") unless given
//     --replace. In both, add of a folder named dlc_emu says "emu_files":3.
//   - "drops": drop-backups appends "+dropped" to the .p5z it is given and says it removed 2 dump backups, as the real
//     one says it; of a file whose name starts with "none" it removes none and writes nothing; one whose name starts
//     with "busy" is refused with error "busy", and one whose name starts with "bad" with what the real one says on
//     stderr of a list it cannot write again (error "io"); exit 1 for both. Each call goes to CallsEnv when set.
//   - "grows-verify-waits": as "grows", but verify tells some progress and waits for cancel, then ends
//     as cancelled.
//   - "sends": send --drives lists two drives, and send of a .p5z tells the progress of its bytes and of
//     the console's verify and ends well (writing <p5z>.sent: see send.go), or with the refusal
//     SendFailEnv names;
//   - "sends-waits": as "sends", but it waits for cancel while it sends, then ends as cancelled.
//   - "pauses": verify ends well at once; pack and unpack write part of their output; it tells some
//     progress and reads its input,
//     each line kept in the file LinesEnv names: "pause" says {"event":"paused"}, "resume" says
//     {"event":"resumed"} and ends well (as "writes" does), "cancel" or the end of the input ends as
//     cancelled.
//   - "ticks": prints a line every 10 ms, for a minute (to be suspended).
//   - "exfat": pack … --exfat -o OUT writes OUT (the head of an exFAT volume, then some bytes), tells the
//     progress of packing and then of its read-back (the phase "verifying", as the real one tells it), and
//     ends well; or fails as ExfatFailEnv says, as the real one does. verify ends well, with SkippedEnv
//     files of the dump skipped (0 by default): the ones only a .p5z keeps; of a file whose name starts with
//     "foreign" (an .exfat another tool made, with no maxpack.sums) it fails with not_maxpack, exit 1.
//     unpack … --original -o OUT writes OUT/eboot.bin and ends well, saying the SkippedEnv files of the dump it
//     does not hold (not_stored, a list of their names; none by default). Given a source that ends in .p5z, pack
//     converts it, as the real one does: it tells the progress of copying its packs and then of its read-back, and
//     its result adds relaid (as RelaidEnv says), bytes and runtime_without_zstd. pack … --ffpkg -o OUT does all that
//     --exfat does (ExfatFailEnv, its read-back), writing the head of a UFS2 image instead; the names it cannot hold
//     are those "a UFS2 image cannot hold". pack … --ffpfs or --ffpfsc -o OUT does the same, writing the head of a PFS
//     image (version 2, the magic); the names it cannot hold are those "a PFS image cannot hold", and --ffpfsc also
//     fails as not_whole and bad_input. As the real one routes it, a source that ends in .p5z is converted unless
//     given --ffpfsc, and one that ends in .exfat, .ffpkg or .ffpfs, given the flag of another of those three formats
//     and with a name that does not start with "foreign" (an image MaxPack made), is converted as a .p5z is; --ffpfsc
//     and a source that ends in .ffpfsc are always compressed. verify of a "foreign*" image fails with not_maxpack
//     too. Any other pack or unpack (a .p5z, a folder) does as "writes" does, so one queue can hold every pair of
//     Convert. Each call of it goes to CallsEnv when that is set.
const Env = "MP_FAKE_CORE"

// (pack --pkg takes the same: see packPkg; "over_450_gib" is no failure but the package's warning.)
// ExfatFailEnv makes pack --exfat of the mode "exfat" fail as the real one does (and "files_bad:<part>" makes only
// the verify of a file whose name has <part> in it fail as "files_bad" does): "bad_names" says three names an
// image cannot hold on stderr ("bad name: <path>: <why>") and writes nothing; "not_a_game" writes nothing;
// "verify_failed" writes its output, tells its read-back and then deletes it; with --ffpfsc, "not_whole" and
// "bad_input" write nothing. Each ends with that error, exit 1.
// Two more stand in for what goes wrong around it: "waits" writes its output, tells its read-back and waits for
// cancel (the line "cancel", or its input closed), then ends as cancelled (exit 130) and leaves its output, as an
// engine stopped before it took it away would; "files_bad" packs well, and verify then finds a damaged file.
const ExfatFailEnv = "MP_FAKE_EXFAT_FAIL"

// SkippedEnv is what verify of the mode "exfat" says of files_skipped, the files of the dump it skipped, as JSON:
// 0 by default, "none" leaves it out, and any other value goes as it is ("-1", "1.5", "\"2\"", "null"...).
const SkippedEnv = "MP_FAKE_SKIPPED"

// RelaidEnv, "1", makes the mode "exfat" say of a .p5z it converts that its packs were laid out again (relaid), as
// the real one says of a .p5z that grew.
const RelaidEnv = "MP_FAKE_RELAID"

// WaitsEnv is the part of an output's name that makes "writes-one-waits" wait for cancel there.
const WaitsEnv = "MP_FAKE_WAITS"

// LinesEnv is the file where "pauses" keeps each line of its input.
const LinesEnv = "MP_FAKE_LINES"

// CallsEnv is the file where "info" keeps each call of info and icon, "sends" each call of send --drives, and "exfat" each
// of its calls, one line of tab-separated arguments.
const CallsEnv = "MP_FAKE_CALLS"

// InfoEnv is the file of what "info" says of each game: {"<name>": {<info --json>}, ...}.
const InfoEnv = "MP_FAKE_INFO"

// FfpkgEnv, "0", makes the mode "exfat" leave "ffpkg" out of --capabilities, as an engine of before .ffpkg does.
const FfpkgEnv = "MP_FAKE_FFPKG"

// FfpfsEnv, "0", makes the mode "exfat" leave "ffpfs" and "send_ffpfs" out of --capabilities.
const FfpfsEnv = "MP_FAKE_FFPFS"

// FfpfscEnv, "0", does the same for "ffpfsc" and "send_ffpfsc".
const FfpfscEnv = "MP_FAKE_FFPFSC"

// PkgLeftOutEnv is how many files of the dump pack --pkg says it left out (left_out of its result), 0 by default;
// "none" leaves left_out out of its result.
const PkgLeftOutEnv = "MP_FAKE_PKG_LEFT_OUT"

// PkgEnv, "0", does the same for "pkg".
const PkgEnv = "MP_FAKE_PKG"

// CompareEnv, in any mode, names a file whose text `compare` prints as its answer, as the real one prints its
// JSON: exit 1 when that text says "ok":false, else 0; each call adds its arguments, separated by tabs, to the file
// CallsEnv names, when one does. "0" makes the mode "exfat" leave "compare" out of --capabilities.
const CompareEnv = "MP_FAKE_COMPARE"

// compare answers `compare` with the text of the file CompareEnv names.
func compare(args []string) int {
	if path := os.Getenv(CallsEnv); path != "" {
		if f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			fmt.Fprintln(f, strings.Join(args, "	"))
			f.Close()
		}
	}
	text, err := os.ReadFile(os.Getenv(CompareEnv))
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	fmt.Println(strings.TrimSpace(string(text)))
	if strings.Contains(string(text), `"ok":false`) {
		return 1
	}
	return 0
}

// required copies core.Required (this package cannot import core); TestFakeCapabilitiesMatchRequired checks it.
const required = "progress_json control_stdin max_file_size info_json icon packs content_id levels measure images fpkg passcode completeness dlc grow pause import exfat send_exfat"

// capabilities answers --capabilities of the mode "exfat": every key of core.Required, and "ffpkg", "ffpfs"
// (with "send_ffpfs") and "ffpfsc" (with "send_ffpfsc"), "pkg" and "compare" unless FfpkgEnv, FfpfsEnv, FfpfscEnv, PkgEnv
// or CompareEnv is "0".
func capabilities() {
	var b strings.Builder
	b.WriteString("{")
	for _, key := range strings.Fields(required) {
		fmt.Fprintf(&b, "%q:true,", key)
	}
	pfs, pfsc := os.Getenv(FfpfsEnv) != "0", os.Getenv(FfpfscEnv) != "0"
	fmt.Fprintf(&b, `"ffpkg":%t,"ffpfs":%t,"send_ffpfs":%t,"ffpfsc":%t,"send_ffpfsc":%t,"pkg":%t,"compare":%t,"pkginfo":true,"pkg_install":true}`, os.Getenv(FfpkgEnv) != "0", pfs, pfs, pfsc, pfsc,
		os.Getenv(PkgEnv) != "0", os.Getenv(CompareEnv) != "0")
	fmt.Println(b.String())
}

// Main acts as the engine and exits when Env says so, or as maxpack-par2 when Par2Env does and it
// is run as par2; else it returns at once.
func Main() {
	if mode := os.Getenv(Par2Env); mode != "" && par2Call(os.Args[1:]) {
		os.Exit(par2(mode, os.Args[1:]))
	}
	mode := os.Getenv(Env)
	if mode == "" {
		return
	}
	os.Exit(run(mode, os.Args[1:]))
}

func run(mode string, args []string) int {
	if len(args) > 0 && args[0] == "--version" {
		fmt.Println("maxpack 1.0.0 (zstd 1.5.6, zlib 1.3.1)")
		return 0
	}
	if len(args) > 0 && args[0] == "compare" && os.Getenv(CompareEnv) != "" && os.Getenv(CompareEnv) != "0" {
		return compare(args)
	}
	switch mode {
	case "old":
		fmt.Fprintln(os.Stderr, "error: unknown command:", args)
		return 2
	case "partial":
		if len(args) > 0 && args[0] == "--capabilities" {
			fmt.Println(`{"progress_json":true,"control_stdin":true}`)
			return 0
		}
		return 2
	case "priority":
		fmt.Printf("{\"event\":\"result\",\"ok\":true,\"files_bad\":0,\"priority\":%q}\n", priority())
		return 0
	case "info", "writes-info":
		if mode == "writes-info" && !(len(args) >= 3 && args[0] == "info") {
			return run("writes", args)
		}
		if path := os.Getenv(CallsEnv); path != "" && len(args) > 0 && (args[0] == "info" || args[0] == "icon") {
			if f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
				fmt.Fprintln(f, strings.Join(args, "	"))
				f.Close()
			}
		}
		if len(args) >= 3 && args[0] == "info" && args[1] == "--json" {
			target := args[2]
			if target == "--read-only" && len(args) >= 4 {
				target = args[3]
			}
			var infos map[string]json.RawMessage
			data, _ := os.ReadFile(os.Getenv(InfoEnv))
			json.Unmarshal(data, &infos)
			if info, ok := infos[filepath.Base(target)]; ok {
				fmt.Println(string(info))
				return 0
			}
			fmt.Fprintln(os.Stderr, "error: not a game:", target)
			return 1
		}
		if len(args) >= 4 && args[0] == "icon" {
			target, out := args[1], ""
			if target == "--read-only" {
				target = args[2]
			}
			for i := 1; i+1 < len(args); i++ {
				if args[i] == "-o" {
					out = args[i+1]
				}
			}
			var infos map[string]struct {
				Icon bool `json:"icon"`
			}
			data, _ := os.ReadFile(os.Getenv(InfoEnv))
			json.Unmarshal(data, &infos)
			if info, ok := infos[filepath.Base(target)]; ok && info.Icon && out != "" {
				// the signature of a PNG and its first chunk's head: the window keeps the bytes as they are
				png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13, 'I', 'H', 'D', 'R'}
				if os.WriteFile(out, png, 0o644) == nil {
					return 0
				}
			}
		}
		fmt.Fprintln(os.Stderr, "error: no icon")
		return 1
	case "writes", "bad-verify", "writes-one-waits":
		if len(args) > 0 && args[0] == "verify" {
			if mode == "bad-verify" {
				fmt.Println(`{"event":"result","ok":false,"files_bad":1}`)
				return 1
			}
			fmt.Println(`{"event":"result","ok":true,"files_bad":0}`)
			return 0
		}
		out := output(args)
		if out == "" {
			fmt.Fprintln(os.Stderr, "error: missing -o")
			return 2
		}
		if err := writePart(out, hasArg(args, "--p5z")); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
		progress()
		if waits := os.Getenv(WaitsEnv); mode == "writes-one-waits" && waits != "" && strings.Contains(out, waits) {
			waitCancel()
			fmt.Println(`{"event":"result","ok":false,"error":"cancelled"}`)
			return 130
		}
		fmt.Println(`{"event":"result","ok":true,"original_size":10,"output_size":8}`)
		return 0
	case "stubborn":
		progress()
		time.Sleep(time.Minute)
		return 0
	case "levels":
		threads, list := "8", ""
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "--threads" {
				threads = args[i+1]
			}
			if args[i] == "--levels" && args[i+1] != "" && strings.Trim(args[i+1], "0123456789,") == "" {
				list = "," + args[i+1] + ","
			}
		}
		levels := [][2]string{
			{"3", `"level":3,"packed":500,"p5z_size":520,"folder_size":530,"rate":400,"p5z_seconds":2,"folder_seconds":2`},
			{"19", `"level":19,"packed":380,"p5z_size":400,"folder_size":410,"rate":50,"p5z_seconds":9,"folder_seconds":8`},
		}
		var told []string
		for n, level := range levels {
			if list != "" && !strings.Contains(list, ","+level[0]+",") {
				continue
			}
			fmt.Printf("{\"event\":\"progress\",\"phase\":\"working\",\"done\":%d,\"total\":2}\n", n+1)
			fmt.Println(`{"event":"level",` + level[1] + `}`)
			told = append(told, "{"+level[1]+"}")
		}
		fmt.Printf("{\"event\":\"result\",\"ok\":true,\"threads\":%s,\"original_size\":1000,\"sample_bytes\":700,\"sample_rate\":1,"+
			"\"priority\":%q,\"levels\":[%s]}\n", threads, priority(), strings.Join(told, ","))
		return 0
	case "measure":
		level, disk := "19", "null"
		for i := 1; i < len(args); i++ {
			if args[i] == "--level" && i+1 < len(args) {
				level = args[i+1]
			}
		}
		if len(args) > 1 && args[1] != "" && args[1][0] != '-' {
			disk = `{"written":4096,"write_rate":1000,"read":4096,"read_rate":2000}`
		}
		trials := ""
		for n, rate := range []int{100, 200, 300, 310} {
			trial := fmt.Sprintf(`{"threads":%d,"bytes":1000,"seconds":1,"rate":%d}`, 2*(n+1), rate)
			fmt.Printf("{\"event\":\"progress\",\"phase\":\"working\",\"done\":%d,\"total\":4}\n", n+1)
			fmt.Println(`{"event":"trial",` + trial[1:])
			if n > 0 {
				trials += ","
			}
			trials += trial
		}
		fmt.Printf("{\"event\":\"result\",\"ok\":true,\"cpu_threads\":8,\"level\":%s,\"trials\":[%s],\"recommended_threads\":6,"+
			"\"fastest_threads\":8,\"disk\":%s}\n", level, trials, disk)
		return 0
	case "grows", "mostly", "grows-verify-waits":
		if len(args) > 0 && args[0] == "info" {
			return run("info", args)
		}
		if len(args) > 0 && args[0] == "verify" {
			if mode == "grows-verify-waits" {
				progress()
				waitCancel()
				fmt.Println(`{"event":"result","ok":false,"error":"cancelled"}`)
				return 130
			}
			fmt.Println(`{"event":"result","ok":true,"files_bad":0}`)
			return 0
		}
		if len(args) < 2 || (args[0] != "add" && args[0] != "update") {
			fmt.Fprintln(os.Stderr, "error: not add or update:", args)
			return 2
		}
		if mode == "mostly" && args[0] == "update" && !hasArg(args, "--force") {
			fmt.Println(`{"event":"result","ok":false,"error":"mostly_changed"}`)
			return 1
		}
		emu := ""
		for _, a := range args {
			if strings.EqualFold(filepath.Base(a), "dlc_emu") {
				emu = `,"emu_files":3`
			}
		}
		if mode == "mostly" && args[0] == "add" && emu != "" && !hasArg(args, "--replace") {
			fmt.Println(`{"event":"result","ok":false,"error":"emu_taken","file":"fakelib/libSceAppContent.sprx"}`)
			return 1
		}
		f, err := os.OpenFile(args[1], os.O_APPEND|os.O_WRONLY, 0)
		if err == nil {
			_, err = f.WriteString("+grown")
			f.Close()
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
		fmt.Println(`{"event":"progress","phase":"comparing","done":1,"total":2}`)
		progress()
		fmt.Println(`{"event":"result","ok":true,"same_files":3,"new_files":1,"changed_files":0,"removed_files":0,` +
			`"added_bytes":6,"grown":1,"unused_bytes":0,"nothing":false,"par2":false` + emu + `}`)
		return 0
	case "compacts", "compacts-bad-verify", "compacts-waits", "compacts-verify-waits":
		return compacts(mode, args)
	case "drops":
		return drops(args)
	case "sends", "sends-waits":
		if len(args) > 0 && args[0] == "send" {
			return send(mode, args)
		}
		fmt.Fprintln(os.Stderr, "error: not send:", args)
		return 2
	case "pauses":
		return pauses(args)
	case "exfat":
		return exfat(args)
	case "ticks":
		for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			fmt.Println("tick")
		}
		return 0
	case "waits":
		progress()
		waitCancel()
		fmt.Println(`{"event":"result","ok":false,"error":"cancelled"}`)
		return 130
	case "exists":
		out := output(args)
		if out == "" {
			fmt.Fprintln(os.Stderr, "error: missing -o")
			return 2
		}
		if err := writePart(out, hasArg(args, "--p5z")); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
		fmt.Println(`{"event":"result","ok":false,"error":"exists"}`)
		return 1
	case "from-packed":
		if len(args) > 0 && args[0] == "verify" {
			fmt.Println(`{"event":"result","ok":true,"files_bad":0}`)
			return 0
		}
		out := output(args)
		if out == "" {
			fmt.Fprintln(os.Stderr, "error: missing -o")
			return 2
		}
		if err := writePart(out, hasArg(args, "--p5z")); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
		from := len(args) > 1 && !strings.HasSuffix(args[1], "-dump")
		fmt.Printf("{\"event\":\"result\",\"ok\":true,\"original_size\":10,\"output_size\":8,\"from_packed\":%v,\"packed_level\":%d,\"kept_packs\":%v}\n",
			from, map[bool]int{true: 5}[from], from && hasArg(args, "--keep-packs"))
		return 0
	case "no-zstd-runtime":
		if len(args) > 0 && args[0] == "verify" {
			fmt.Println(`{"event":"result","ok":true,"files_bad":0}`)
			return 0
		}
		out := output(args)
		if out == "" {
			fmt.Fprintln(os.Stderr, "error: missing -o")
			return 2
		}
		if err := writePart(out, hasArg(args, "--p5z")); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
		fmt.Println(`{"event":"result","ok":true,"original_size":10,"output_size":8,"runtime_without_zstd":true}`)
		return 0
	case "writes-stubborn", "writes-slow-clean":
		out := output(args)
		if out == "" {
			fmt.Fprintln(os.Stderr, "error: missing -o")
			return 2
		}
		if err := writePart(out, hasArg(args, "--p5z")); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
		progress()
		if mode == "writes-stubborn" {
			time.Sleep(time.Minute)
			return 0
		}
		waitCancel()
		wait := 1000
		if ms, err := strconv.Atoi(os.Getenv("MP_FAKE_CLEAN_MS")); err == nil {
			wait = ms
		}
		time.Sleep(time.Duration(wait) * time.Millisecond)
		os.RemoveAll(out)
		os.WriteFile(out+".cleaned", []byte("limpio"), 0o644)
		fmt.Println(`{"event":"result","ok":false,"error":"cancelled"}`)
		return 130
	}
	fmt.Fprintln(os.Stderr, "MP_FAKE_CORE unknown:", mode)
	return 2
}

func progress() {
	fmt.Println(`{"event":"progress","phase":"packing","done":1,"total":2}`)
}

func output(args []string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-o" {
			return args[i+1]
		}
	}
	return ""
}

func hasArg(args []string, a string) bool {
	for _, x := range args {
		if x == a {
			return true
		}
	}
	return false
}

// writePart leaves part of an output: a .p5z begun, or a folder with a file.
func writePart(out string, p5z bool) error {
	if p5z {
		return os.WriteFile(out, []byte("MAXPKP5Z a medias"), 0o644)
	}
	if err := os.MkdirAll(filepath.Join(out, "sce_sys"), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "eboot.bin"), []byte("a medias"), 0o644)
}

// waitCancel waits for the line "cancel" or the end of the input.
func waitCancel() {
	lines := bufio.NewScanner(os.Stdin)
	for lines.Scan() {
		if lines.Text() == "cancel" {
			return
		}
	}
}

// compacts is the modes "compacts", "compacts-bad-verify", "compacts-waits" and "compacts-verify-waits" (see Env).
func compacts(mode string, args []string) int {
	if len(args) > 0 && args[0] == "verify" {
		switch mode {
		case "compacts-bad-verify":
			fmt.Println(`{"event":"result","ok":false,"files_bad":1}`)
			return 1
		case "compacts-verify-waits":
			progress()
			waitCancel()
			fmt.Println(`{"event":"result","ok":false,"error":"cancelled"}`)
			return 130
		}
		fmt.Println(`{"event":"result","ok":true,"files_bad":0}`)
		return 0
	}
	out := output(args)
	if len(args) < 2 || args[0] != "compact" || out == "" {
		fmt.Fprintln(os.Stderr, "error: not compact:", args)
		return 2
	}
	if _, err := os.Stat(out); err == nil {
		fmt.Println(`{"event":"result","ok":false,"error":"exists"}`)
		return 1
	}
	data, err := os.ReadFile(args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	made := []byte(strings.ReplaceAll(string(data), "+grown", ""))
	if mode == "compacts-waits" {
		made = made[:len(made)/2]
	}
	if err := os.WriteFile(out, made, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	fmt.Println(`{"event":"progress","phase":"copying","done":1,"total":2}`)
	if mode == "compacts-waits" {
		waitCancel()
		os.Remove(out)
		fmt.Println(`{"event":"result","ok":false,"error":"cancelled"}`)
		return 130
	}
	fmt.Printf("{\"event\":\"result\",\"ok\":true,\"p5z_size\":%d,\"saved_bytes\":%d}\n", len(made), len(data)-len(made))
	return 0
}

// exfat is the mode "exfat" (see Env and ExfatFailEnv).
func exfat(args []string) int {
	if len(args) > 0 && args[0] == "--capabilities" {
		capabilities()
		return 0
	}
	if path := os.Getenv(CallsEnv); path != "" {
		if f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			fmt.Fprintln(f, strings.Join(args, "	"))
			f.Close()
		}
	}
	if len(args) > 1 && args[0] == "verify" && strings.HasPrefix(filepath.Base(args[1]), "foreign") {
		fmt.Fprintln(os.Stderr, "error:", args[1], "cannot be verified: it was not made by MaxPack (it has no maxpack.sums)")
		fmt.Println(`{"event":"result","ok":false,"error":"not_maxpack"}`)
		return 1
	}
	if len(args) > 0 && args[0] == "unpack" && hasArg(args, "--original") && output(args) != "" {
		out := output(args)
		if err := os.MkdirAll(out, 0o755); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
		if err := os.WriteFile(filepath.Join(out, "eboot.bin"), []byte("the game"), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
		fmt.Println(`{"event":"progress","phase":"unpacking","done":1,"total":1}`)
		n, _ := strconv.Atoi(os.Getenv(SkippedEnv))
		names := []string{}
		for i := 0; i < n; i++ {
			name := fmt.Sprintf("sce_sys/kept%d.bin", i)
			fmt.Fprintf(os.Stderr, "warning: %s: not in the .exfat (only a .p5z keeps it)\n", name)
			names = append(names, name)
		}
		said, _ := json.Marshal(names)
		fmt.Printf("{\"event\":\"result\",\"ok\":true,\"not_stored\":%s}\n", said)
		return 0
	}
	if len(args) > 0 && args[0] == "verify" {
		fmt.Println(`{"event":"progress","phase":"verifying","done":1,"total":1}`)
		if fail := os.Getenv(ExfatFailEnv); fail == "files_bad" ||
			strings.HasPrefix(fail, "files_bad:") && strings.Contains(filepath.Base(args[1]), strings.TrimPrefix(fail, "files_bad:")) {
			fmt.Fprintln(os.Stderr, "FAILED: eboot.bin: the SHA-256 does not match")
			fmt.Println(`{"event":"result","ok":false,"files_ok":2,"files_bad":1,"files_skipped":0}`)
			return 1
		}
		skipped := ""
		switch said := os.Getenv(SkippedEnv); said {
		case "":
			skipped = `,"files_skipped":0`
		case "none":
		default:
			skipped = `,"files_skipped":` + said
		}
		fmt.Println(`{"event":"result","ok":true,"files_ok":3,"files_bad":0` + skipped + `}`)
		return 0
	}
	out := output(args)
	// the image the flag asks for (by its extension), "" for none
	to := ""
	for _, ext := range []string{".exfat", ".ffpkg", ".ffpfs", ".ffpfsc", ".pkg"} {
		if hasArg(args, "--"+ext[1:]) {
			to = ext
		}
	}
	// a .p5z, a folder, an original dump: as "writes"
	if len(args) > 1 && (args[0] == "pack" && to == "" || args[0] == "unpack") && out != "" {
		if err := writePart(out, hasArg(args, "--p5z")); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
		progress()
		fmt.Println(`{"event":"result","ok":true,"original_size":10,"output_size":8}`)
		return 0
	}
	if len(args) < 2 || args[0] != "pack" || to == "" || out == "" {
		fmt.Fprintln(os.Stderr, "error: not pack <source> -o <image> --exfat (or --ffpkg, --ffpfs, --ffpfsc):", args)
		return 2
	}
	if to == ".pkg" {
		return packPkg(args, out)
	}
	kind, head := "an exFAT", []byte("\xEB\x76\x90EXFAT   an image")
	switch to {
	case ".ffpkg":
		kind, head = "a UFS2", []byte("\x19\x01\x54\x19UFS2 an image")
	case ".ffpfs", ".ffpfsc":
		// a PFS header: its version (2) and its magic, then some bytes
		kind = "a PFS"
		head = append(binary.LittleEndian.AppendUint64(binary.LittleEndian.AppendUint64(nil, 2), 20130315), " an image"...)
	}
	fail := os.Getenv(ExfatFailEnv)
	if to == ".ffpfsc" && (fail == "not_whole" || fail == "bad_input") {
		fmt.Fprintln(os.Stderr, "error: refused as "+fail+":", args[1])
		fmt.Printf("{\"event\":\"result\",\"ok\":false,\"error\":%q}\n", fail)
		return 1
	}
	switch fail {
	case "bad_names":
		fmt.Fprintln(os.Stderr, "bad name: a:b.bin: forbidden_char")
		fmt.Fprintln(os.Stderr, "bad name: q?.bin: forbidden_char")
		fmt.Fprintln(os.Stderr, "bad name: x/ä.bin: case_clash")
		fmt.Fprintln(os.Stderr, "\nerror: 3 names "+kind+" image cannot hold: a:b.bin, q?.bin, x/ä.bin")
		fmt.Println(`{"event":"result","ok":false,"error":"bad_names"}`)
		return 1
	case "not_a_game":
		fmt.Fprintln(os.Stderr, "error: not a game (no eboot.bin or sce_sys/param.json):", args[1])
		fmt.Println(`{"event":"result","ok":false,"error":"not_a_game"}`)
		return 1
	}
	if err := os.WriteFile(out, head, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	// a .p5z, or an image MaxPack made of another format, is converted: its packs copied as they are, then the image
	// read back. An .ffpfsc is never converted, nor is anything made into one
	ext := strings.ToLower(filepath.Ext(args[1]))
	mine := !strings.HasPrefix(filepath.Base(args[1]), "foreign")
	copies := ext == ".exfat" || ext == ".ffpkg" || ext == ".ffpfs"
	if to != ".ffpfsc" && (ext == ".p5z" || mine && copies && ext != to) {
		fmt.Println(`{"event":"progress","phase":"copying","done":1,"total":2}`)
		fmt.Println(`{"event":"progress","phase":"verifying","done":1,"total":1}`)
		fmt.Printf("{\"event\":\"result\",\"ok\":true,\"original_size\":10,\"output_size\":8,\"bytes\":8,\"relaid\":%v,\"runtime_without_zstd\":false}\n",
			os.Getenv(RelaidEnv) == "1")
		return 0
	}
	// as the real one, it also tells its progress in words on stderr, each line written over the one before
	fmt.Println(`{"event":"progress","phase":"packing","done":1,"total":2}`)
	fmt.Fprint(os.Stderr, "Packing (zstd level 19):  50.0 %")
	fmt.Println(`{"event":"progress","phase":"verifying","done":1,"total":1}`)
	fmt.Fprint(os.Stderr, "\rVerifying the image: 100.0 %\n")
	if fail == "waits" {
		waitCancel()
		fmt.Println(`{"event":"result","ok":false,"error":"cancelled"}`)
		return 130
	}
	if fail == "verify_failed" {
		os.Remove(out)
		fmt.Fprintln(os.Stderr, "error: the image does not read back as it was written")
		fmt.Println(`{"event":"result","ok":false,"error":"verify_failed"}`)
		return 1
	}
	fmt.Println(`{"event":"result","ok":true,"original_size":10,"output_size":8}`)
	return 0
}

// packPkg is pack --pkg of the mode "exfat": it writes OUT (a small file), tells the progress of packing and then of
// its read-back (the phases "packing" and "verifying"; from a MaxPack image, "working" first, as the real one checks the
// source image), and ends well with the package's numbers; or fails with the code ExfatFailEnv names (bad_names,
// not_a_game, not_whole, bad_input with the real one's words for a param.json that is not JSON, unsigned_executables,
// no_licence, no_keystone, too_big or verify_failed, which writes OUT and deletes it), or ends well with
// "warning":"over_450_gib" when it says that.
func packPkg(args []string, out string) int {
	fail := os.Getenv(ExfatFailEnv)
	switch fail {
	case "bad_names":
		fmt.Fprintln(os.Stderr, "bad name: a:b.bin: forbidden_char")
		fmt.Fprintln(os.Stderr, "bad name: q?.bin: forbidden_char")
		fmt.Fprintln(os.Stderr, "bad name: x/ä.bin: case_clash")
		fmt.Fprintln(os.Stderr, "\nerror: 3 names a package cannot hold: a:b.bin, q?.bin, x/ä.bin")
		fmt.Println(`{"event":"result","ok":false,"error":"bad_names"}`)
		return 1
	case "bad_input":
		// as the real one says it of a game whose param.json is not JSON, its progress before it on stderr: the code
		// of a damaged source too, which only its words tell apart
		fmt.Fprint(os.Stderr, "Packing:  10.0 %\r")
		fmt.Fprintln(os.Stderr, "\nerror: sce_sys/param.json is not valid JSON")
		fmt.Fprintln(os.Stderr, "(nothing is left written in "+out+")")
		fmt.Println(`{"event":"result","ok":false,"error":"bad_input"}`)
		return 1
	case "not_a_game", "not_whole", "unsigned_executables", "no_licence", "no_keystone", "too_big":
		fmt.Fprintln(os.Stderr, "error: refused as "+fail+":", args[1])
		fmt.Printf("{\"event\":\"result\",\"ok\":false,\"error\":%q}\n", fail)
		return 1
	}
	if err := os.WriteFile(out, []byte("a PS5 package"), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	if ext := strings.ToLower(filepath.Ext(args[1])); ext == ".exfat" || ext == ".ffpkg" || ext == ".ffpfs" {
		fmt.Println(`{"event":"progress","phase":"working","done":1,"total":2}`)
	}
	fmt.Println(`{"event":"progress","phase":"packing","done":1,"total":2}`)
	fmt.Println(`{"event":"progress","phase":"verifying","done":1,"total":1}`)
	if fail == "verify_failed" {
		os.Remove(out)
		fmt.Fprintln(os.Stderr, "error: the package does not read back as it was written")
		fmt.Println(`{"event":"result","ok":false,"error":"verify_failed"}`)
		return 1
	}
	// the files of the dump it leaves out: PkgLeftOutEnv, 0 by default; "none" says nothing of them
	leftOut := `,"left_out":0`
	switch n, err := strconv.Atoi(os.Getenv(PkgLeftOutEnv)); {
	case os.Getenv(PkgLeftOutEnv) == "none":
		leftOut = ""
	case err == nil && n > 0:
		leftOut = `,"left_out":` + strconv.Itoa(n)
	}
	warning := ""
	if fail == "over_450_gib" {
		warning = `,"warning":"over_450_gib"`
	}
	fmt.Println(`{"event":"result","ok":true,"files":2,"bytes":10,"output_size":4,"title_id":"TEST00001"` + leftOut + `,"content_id_set":0` + warning + `}`)
	return 0
}

// pauses is the mode "pauses" (see Env).
func pauses(args []string) int {
	if len(args) > 0 && args[0] == "verify" {
		fmt.Println(`{"event":"result","ok":true,"files_bad":0}`)
		return 0
	}
	out := output(args)
	if out != "" {
		if err := writePart(out, hasArg(args, "--p5z")); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
	}
	progress()
	lines := bufio.NewScanner(os.Stdin)
	for lines.Scan() {
		if path := os.Getenv(LinesEnv); path != "" {
			if f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
				fmt.Fprintln(f, lines.Text())
				f.Close()
			}
		}
		switch lines.Text() {
		case "pause":
			fmt.Println(`{"event":"paused"}`)
		case "resume":
			fmt.Println(`{"event":"resumed"}`)
			fmt.Println(`{"event":"result","ok":true,"files_bad":0,"original_size":10,"output_size":8}`)
			return 0
		case "cancel":
			if out != "" {
				os.RemoveAll(out)
			}
			fmt.Println(`{"event":"result","ok":false,"error":"cancelled"}`)
			return 130
		}
	}
	if out != "" {
		os.RemoveAll(out)
	}
	fmt.Println(`{"event":"result","ok":false,"error":"cancelled"}`)
	return 130
}

// drops is the mode "drops" (see Env).
func drops(args []string) int {
	if path := os.Getenv(CallsEnv); path != "" {
		if f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			fmt.Fprintln(f, strings.Join(args, "	"))
			f.Close()
		}
	}
	if len(args) < 2 || args[0] != "drop-backups" {
		fmt.Fprintln(os.Stderr, "error: not drop-backups:", args)
		return 2
	}
	name := filepath.Base(args[1])
	switch {
	case strings.HasPrefix(name, "busy"):
		fmt.Fprintln(os.Stderr, "error: another program has", args[1], "open: try again in a moment")
		fmt.Println(`{"event":"result","ok":false,"error":"busy"}`)
		return 1
	case strings.HasPrefix(name, "bad"):
		fmt.Fprintln(os.Stderr, "error: the dump tool's list (ampr_emu.index) cannot be written again without its dump "+
			"backups: invalid ampr_emu.index: two rows differ only in case")
		fmt.Println(`{"event":"result","ok":false,"error":"io"}`)
		return 1
	case strings.HasPrefix(name, "none"):
		fmt.Println(`{"event":"result","ok":true,"removed":0,"nothing":true,"added_bytes":0,"par2":false,"journal_left":false}`)
		return 0
	}
	f, err := os.OpenFile(args[1], os.O_APPEND|os.O_WRONLY, 0)
	if err == nil {
		_, err = f.WriteString("+dropped")
		f.Close()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	_, par2Err := os.Stat(args[1] + ".par2")
	fmt.Printf("{\"event\":\"result\",\"ok\":true,\"removed\":2,\"nothing\":false,\"added_bytes\":8,\"par2\":%t,\"journal_left\":false}\n",
		par2Err == nil)
	return 0
}
