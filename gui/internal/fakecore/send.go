// SPDX-License-Identifier: GPL-3.0-or-later

package fakecore

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// SendFailEnv makes "send" of the modes "sends" end with that code, as the real one ends with each refusal
// of the console (and "verify_failed" with what the console found wrong; "exfat_unsupported", "invalid" and
// "bad_name" as it ends for an .exfat a console of 1.1.0 knows nothing of, an image that is no game's and a name the
// console does not take; "ffpkg_unsupported", "ffpfs_unsupported" and "ffpfsc_unsupported" as it ends for a .ffpkg,
// an .ffpfs or an .ffpfsc a console that takes none of that format refuses;
// "verify_failed+refused" as it ends for an .exfat the console's check refused with nothing
// listed, its words in detail: SendRefusedDetail). "<code>+kept" says the console keeps
// what arrived (4096 bytes), "<code>+slept" that this PC slept meanwhile. For "send --discard", "nothing" says
// there was nothing to delete, "waits" that the console let go of it after two waits, and any other code refuses
// it (with the console's words in detail).
const SendFailEnv = "MP_FAKE_SEND_FAIL"

// SendRefusedDetail is what "verify_failed+refused" says the console said: its words for an .exfat it could not read
// back, which hold a "; " of their own.
const SendRefusedDetail = "it arrived whole but could not be read back now: Input/output error (os error 5); sent again, it goes on from what arrived and is checked again"

// DrivesWaitEnv makes "send --drives" wait that many milliseconds before it answers (a console far away).
const DrivesWaitEnv = "MP_FAKE_DRIVES_WAIT"

// sendExit is the exit code of the real one for each code (maxpack send's usage).
var sendExit = map[string]int{"unreachable": 3, "receive_off": 4, "bad_code": 5, "locked": 6, "exists": 7, "busy": 8,
	"no_space": 9, "fat32": 10, "bad_name": 11, "no_drive": 12, "verify_failed": 13, "console_cancelled": 14,
	"console_stopped": 15, "stalled": 16, "write_error": 17, "delete_failed": 18, "exfat_unsupported": 19,
	"ffpkg_unsupported": 20, "ffpfs_unsupported": 21, "ffpfsc_unsupported": 22, "source_changed": 24}

// send is "send" of the modes "sends" and "sends-waits": --drives lists two drives; a .p5z or an image (.exfat,
// .ffpkg, .ffpfs, .ffpfsc) is "sent" (the engine writes <file>.sent with the address, drive and code it was given),
// with the progress of the bytes and of the console's verify, as the real one tells them; an image is first hashed
// (the phase "hashing" of the contract v4, as when the console has part of it already). The code comes in
// MAXPACK_SEND_CODE; one on the
// command line is refused, as is none.
func send(mode string, args []string) int {
	code := os.Getenv("MAXPACK_SEND_CODE")
	for _, a := range args {
		if a == "--code" {
			fmt.Println(`{"event":"result","ok":false,"error":"code_on_the_command_line"}`)
			return 2
		}
	}
	fail, extra, _ := strings.Cut(os.Getenv(SendFailEnv), "+")
	if code == "" {
		fail = "bad_code"
	}
	if hasArg(args, "--drives") {
		if path := os.Getenv(CallsEnv); path != "" {
			if f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
				fmt.Fprintln(f, strings.Join(args, "	"))
				f.Close()
			}
		}
		if wait, _ := strconv.Atoi(os.Getenv(DrivesWaitEnv)); wait > 0 {
			time.Sleep(time.Duration(wait) * time.Millisecond)
		}
		if fail != "" {
			fmt.Printf("{\"ok\":false,\"error\":%q,\"message\":\"the console says %s\"}\n", fail, fail)
			return sendExit[fail]
		}
		fmt.Println(`{"drives":[{"id":"internal","free":600000000000,"total":825000000000,"fs":"ufs"},` +
			`{"id":"usb0","free":1500000000000,"total":2000000000000,"fs":"exfat"}]}`)
		return 0
	}
	if hasArg(args, "--discard") {
		var rest []string
		for _, a := range args[1:] {
			if a != "--discard" {
				rest = append(rest, a)
			}
		}
		if (fail != "" && fail != "nothing" && fail != "waits") || len(rest) < 2 {
			fmt.Printf("{\"ok\":false,\"error\":%q,\"message\":\"no\",\"detail\":\"the console says %s\"}\n", fail, fail)
			if n, ok := sendExit[fail]; ok {
				return n
			}
			return 1
		}
		if fail == "waits" { // the console lets go of a receive of it at work: asked again twice
			fmt.Println(`{"event":"waiting","seconds":1}`)
			fmt.Println(`{"event":"waiting","seconds":1}`)
		}
		drive := ""
		for i := 0; i+1 < len(rest); i++ {
			if rest[i] == "--drive" {
				drive = rest[i+1]
			}
		}
		os.WriteFile(rest[0]+".discarded", []byte("drive "+drive+" code "+code), 0o644)
		if fail == "nothing" {
			fmt.Println(`{"ok":true,"name":"x.p5z","drive":"` + drive + `","deleted":false,"had":0}`)
			return 0
		}
		fmt.Println(`{"ok":true,"name":"x.p5z","drive":"` + drive + `","deleted":true,"had":4096}`)
		return 0
	}
	if len(args) < 3 {
		return 2
	}
	os.WriteFile(args[1]+".args", []byte(strings.Join(args, " ")), 0o644)
	p5z, address, drive := args[1], args[2], ""
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--drive" {
			drive = args[i+1]
		}
	}
	info, err := os.Stat(p5z)
	if err != nil {
		fmt.Println(`{"event":"result","ok":false,"error":"bad_input"}`)
		return 1
	}
	size := uint64(info.Size())
	fmt.Printf("{\"event\":\"started\",\"name\":%q,\"drive\":%q,\"have\":0,\"size\":%d}\n", info.Name(), drive, size)
	if ext := strings.ToLower(filepath.Ext(p5z)); ext == ".exfat" || ext == ".ffpkg" || ext == ".ffpfs" || ext == ".ffpfsc" {
		fmt.Println(`{"event":"progress","phase":"hashing","done":1,"total":1}`)
	}
	fmt.Printf("{\"event\":\"progress\",\"phase\":\"sending\",\"done\":%d,\"total\":%d,\"rate\":1000000,\"eta\":1}\n", size/2, size)
	if mode == "sends-waits" {
		waitCancel()
		fmt.Println(`{"event":"result","ok":false,"error":"cancelled","kept":true}`)
		return 130
	}
	switch fail {
	case "":
	case "verify_failed":
		fmt.Printf("{\"event\":\"progress\",\"phase\":\"verifying\",\"done\":%d,\"total\":%d}\n", size, size)
		if extra == "refused" {
			detail, _ := json.Marshal(SendRefusedDetail)
			fmt.Printf("{\"event\":\"result\",\"ok\":false,\"error\":\"verify_failed\",\"message\":\"no\",\"detail\":%s,\"bad\":[]}\n", detail)
			return 13
		}
		bad, _ := json.Marshal([]map[string]any{{"path": "ampr_zstd-001.pak", "volume": 1, "why": "sha256"}})
		fmt.Printf("{\"event\":\"result\",\"ok\":false,\"error\":\"verify_failed\",\"bad\":%s}\n", bad)
		return 13
	default:
		have := 0
		if extra != "" {
			have = 4096
		}
		fmt.Printf("{\"event\":\"result\",\"ok\":false,\"error\":%q,\"message\":\"no\",\"kept\":%v,\"slept\":%v,\"have\":%d}\n",
			fail, extra != "", extra == "slept", have)
		if n, ok := sendExit[fail]; ok {
			return n
		}
		return 1
	}
	fmt.Printf("{\"event\":\"progress\",\"phase\":\"sending\",\"done\":%d,\"total\":%d,\"rate\":1000000,\"eta\":0}\n", size, size)
	fmt.Printf("{\"event\":\"progress\",\"phase\":\"verifying\",\"done\":%d,\"total\":%d}\n", size/2, size)
	fmt.Printf("{\"event\":\"progress\",\"phase\":\"verifying\",\"done\":%d,\"total\":%d}\n", size, size)
	record := "to " + address + " drive " + drive + " code " + code
	if err := os.WriteFile(p5z+".sent", []byte(strings.TrimSpace(record)), 0o644); err != nil {
		fmt.Println(`{"event":"result","ok":false,"error":"io"}`)
		return 1
	}
	fmt.Printf("{\"event\":\"result\",\"ok\":true,\"name\":%q,\"drive\":%q,\"size\":%d,\"sent\":%d,\"resumed_from\":0,\"retries\":0}\n",
		info.Name(), drive, size, size)
	return 0
}
