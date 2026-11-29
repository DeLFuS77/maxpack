// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"testing"

	"github.com/DeLFuS77/maxpack/gui/jobs"
)

// A queue of Compress makes a .p5z or a folder when the page says so, and an .exfat for any other mode it sends.
func TestSectionCompressModes(t *testing.T) {
	for sent, want := range map[jobs.Mode]jobs.Mode{jobs.ModeP5z: jobs.ModeP5z, jobs.ModeFolder: jobs.ModeFolder,
		jobs.ModeExfat: jobs.ModeExfat, "": jobs.ModeExfat, jobs.ModeOriginal: jobs.ModeExfat} {
		if o, err := sectionOptions("compress", jobs.Options{Mode: sent}); err != nil || o.Mode != want {
			t.Errorf("%q: %q %v, expected %q", sent, o.Mode, err, want)
		}
	}
}
