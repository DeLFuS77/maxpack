// SPDX-License-Identifier: GPL-3.0-or-later

package jobs

// Sending a .p5z or an .exfat to the console (Details › Send to the console, and the end card of Compress): the
// engine sends it (maxpack send) to MaxPack for the console, which verifies it when it has it whole (an .exfat by
// the SHA-256 of the whole file, contract v4) and only then gives it its name. Nothing is written on the PC. If the
// connection breaks the engine goes on from what the console has. Cancelled (or the window closed), the console
// keeps what arrived and the next send goes on from there: only Delete what arrived on the console
// (App.DiscardOnConsole) deletes it.

import (
	"context"
	"strings"

	"github.com/DeLFuS77/maxpack/gui/core"
)

// SendCodeEnv is how the engine gets the pairing code: in its environment, never on its command line,
// where other programs of the PC could read it.
const SendCodeEnv = core.SendCodeEnv

// isSendable tells whether it goes to the console: a .p5z, or an image (.exfat, .ffpkg, .ffpfs, .ffpfsc) of any tool
// named by its kind (Ruling 6; the engine checks it is a game's image of 1 MiB or more before it sends anything).
func isSendable(it Item) bool {
	return isP5z(it) || namedImage(it)
}

// PlanSend plans sending each .p5z and image (.exfat, .ffpkg, .ffpfs, .ffpfsc) to the console at o.Console, to
// o.Drive (the engine's choice when it is ""). Out is "" and Need 0: nothing is written on the PC. Anything else
// cannot go ("not_sendable"); without the console's address or its code nothing can ("no_console").
func PlanSend(items []Item, o Options) []Plan {
	plans := make([]Plan, len(items))
	for i, it := range items {
		p := Plan{Item: it}
		switch {
		case o.Console == "" || o.ConsoleCode == "":
			p.Block = "no_console"
		case !isSendable(it):
			p.Block = "not_sendable"
		default:
			p.Args = []string{"send", it.Path, o.Console}
			if o.Drive != "" {
				p.Args = append(p.Args, "--drive", o.Drive)
			}
		}
		plans[i] = p
	}
	return plans
}

// sendFailure is the detail of a send that did not end well: the console's refusals and what the engine
// says of them get send_ codes, which the page says in words of their own (a "busy" console is not a .p5z
// another MaxPack is changing); a .p5z that arrived damaged says what the console found wrong, and an .exfat whose
// check the console refused with nothing listed (no game it plays, not the length sent, not read back now) says the
// console's own words ("send_refused: <detail>", one part however they read).
func sendFailure(code string, result core.Event) string {
	kept, _ := result.Raw["kept"].(bool)
	switch code {
	case "cancelled":
		// stopped here: the console keeps what arrived (the window never tells the engine to delete it); an engine
		// that had to be killed (core.CancelGrace) said nothing of what arrived: the console may keep some
		if kept {
			return "send_kept"
		}
		if killed, _ := result.Raw["killed"].(bool); killed {
			return "send_may_keep"
		}
		return code
	case "no_space":
		// the drive has no room, and part of it is there already, taking some: it can be deleted
		if kept {
			return "send_no_space_kept"
		}
	case "stalled":
		// this PC slept through it, not the console
		if slept, _ := result.Raw["slept"].(bool); slept {
			return "send_slept"
		}
	case "io", "bad_input":
		return code
	case "p5z_busy":
		return "busy"
	}
	if strings.HasPrefix(code, "exit_") || strings.Contains(code, " ") {
		return code // the engine ended without a word, or a message of its own
	}
	detail := "send_" + code
	if code == "verify_failed" {
		var bad []string
		list, _ := result.Raw["bad"].([]any)
		for _, entry := range list {
			if b, ok := entry.(map[string]any); ok {
				if path, _ := b["path"].(string); path != "" {
					bad = append(bad, path)
				}
			}
		}
		if len(bad) > 0 {
			detail += ": " + strings.Join(bad, ", ")
		} else if words, _ := result.Raw["detail"].(string); strings.TrimSpace(words) != "" {
			return "send_refused: " + words
		}
	}
	return detail
}

// sendOne sends a .p5z or an image (.exfat, .ffpkg, .ffpfs, .ffpfsc): sending (an image the console has part of is
// hashed here first, the phase "hashing", within it), then verifying while the console verifies it, and ok ("sent")
// once the console says it is whole and named. An .exfat that is no game image the console takes, or whose name it
// does not take, says so in words of its own (a console that takes no images at all says exfat_unsupported). Any
// other image (Ruling 7) that is no game's says send_invalid_<its format> (send_invalid_ffpkg, send_invalid_ffpfs,
// send_invalid_ffpfsc); one the console takes no image of its format for, or whose name it does not take (a console
// before 1.3.0 answers bad_name to any), says send_<its format>_unsupported.
func (r *Runner) sendOne(ctx context.Context, i int, p Plan, o Options) outcome {
	r.item(i, StateSending, "")
	verifying := false
	result, ok, failure := r.engine(ctx, i, p.Args, o, func(e core.Event) {
		if e.Kind == "progress" && e.Phase == "verifying" && !verifying {
			verifying = true
			r.item(i, StateVerifying, "")
		}
	})
	if !ok {
		detail := sendFailure(failure, result)
		format := imageTo[p.Item.Kind] // "" for a .p5z
		switch {
		case format == ToExfat && (detail == "send_invalid" || detail == "send_bad_name"):
			detail += "_exfat"
		case format == "" || format == ToExfat:
		case detail == "send_invalid":
			detail = "send_invalid_" + format
		case detail == "send_bad_name" || strings.HasPrefix(detail, "send_") && strings.HasSuffix(detail, "_unsupported"):
			detail = "send_" + format + "_unsupported"
		}
		return outcome{state: endState(false, failure), detail: detail}
	}
	return outcome{state: StateOK, detail: "sent"}
}
