// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"encoding/binary"
	"math/rand"
	"testing"
)

// alignSample is a save of records with no pattern, then padding.
func alignSample() []byte {
	r := rand.New(rand.NewSource(7))
	data := make([]byte, 0x6000)
	r.Read(data[:0x4000])
	return data
}

// Two files that share their data at other places are matched up: a record that came in the middle moves what
// follows it, and what differs is the record and a value changed further on, not everything after the record.
func TestSavesAlign(t *testing.T) {
	a := alignSample()
	record := bytes.Repeat([]byte{0xAB, 0xCD, 0x12, 0x34}, 4)
	b := append(append(append([]byte(nil), a[:0x1000]...), record...), a[0x1000:len(a)-len(record)]...)
	binary.LittleEndian.PutUint32(b[0x3000+len(record):], 99999)
	segs := savesAlign(a, b)
	gaps := savesAlignGaps(segs, int64(len(a)), int64(len(b)))
	var data []alignGap
	for _, g := range gaps {
		if !alignPadding(a[g.a:g.a+g.n], b[g.b:g.b+g.m]) {
			data = append(data, g)
		}
	}
	if len(data) != 2 || data[0] != (alignGap{0x1000, 0, 0x1000, 16}) || data[1].a < 0x3000 || data[1].a+data[1].n > 0x3004 || data[1].n != data[1].m {
		t.Fatalf("%+v", data)
	}
	// each stretch is the same bytes in both, and they follow one another in both
	var endA, endB int64
	for _, s := range segs {
		if s.a < endA || s.b < endB || !bytes.Equal(a[s.a:s.a+s.n], b[s.b:s.b+s.n]) {
			t.Fatalf("stretch %+v after %d, %d", s, endA, endB)
		}
		endA, endB = s.a+s.n, s.b+s.n
	}
	// nothing shared, or files too short: no stretch
	if got := savesAlign(a, bytes.Repeat([]byte{1, 2, 3}, 0x1000)); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	if got := savesAlign(a[:10], a[:10]); got != nil {
		t.Fatalf("%+v", got)
	}
	// data that changed places with other data: the longer part is kept in order, the other is told as changed
	swapped := append(append(append([]byte(nil), a[0x2000:0x4000]...), a[:0x2000]...), a[0x4000:]...)
	if segs = savesAlign(a, swapped); len(segs) == 0 {
		t.Fatal("nothing shared")
	}
	endA, endB = 0, 0
	for _, s := range segs {
		if s.a < endA || s.b < endB {
			t.Fatalf("stretches out of order: %+v", segs)
		}
		endA, endB = s.a+s.n, s.b+s.n
	}
}

// The comparison of the editor tells what really changed between two copies whose data moved: the record that came
// and the value changed after it. Two copies with a few values changed in place are compared place by place.
func TestSavesEditDiffOfMovedData(t *testing.T) {
	a := alignSample()
	record := bytes.Repeat([]byte{0xAB, 0xCD, 0x12, 0x34}, 4)
	b := append(append(append([]byte(nil), a[:0x1000]...), record...), a[0x1000:len(a)-len(record)]...)
	binary.LittleEndian.PutUint32(b[0x3000+len(record):], 99999)
	small := append([]byte(nil), a...)
	small[0x2000] ^= 0xFF
	dir := t.TempDir()
	make1 := func(name string, data []byte) string {
		files := map[string][]byte{"files/memory.dat": data, "files/sce_sys/param.sfo": make([]byte, 64)}
		return editFixtureDir(t, dir, name, "decrypted", "SAVE", files, []string{"files/memory.dat", "files/sce_sys/param.sfo"})
	}
	first := make1("PPSA08576_SAVE_11dcf0c6_20120116-210804_o.mpsave", a)
	moved := make1("PPSA08576_SAVE_11dcf0c6_20120116-210805_o.mpsave", b)
	little := make1("PPSA08576_SAVE_11dcf0c6_20120116-210806_o.mpsave", small)
	app := &App{}
	app.savesFolder = func() string { return dir }
	view, err := app.SavesEditOpen(first)
	if err != nil {
		t.Fatal(err)
	}
	ranges, err := app.SavesEditDiff(view.ID, "files/memory.dat", moved)
	if err != nil || len(ranges) != 2 || ranges[0].Offset != 0x1000 || ranges[0].Length != 1 || ranges[1].Offset < 0x3000 || ranges[1].Offset+ranges[1].Length > 0x3004 {
		t.Fatalf("%+v %v", ranges, err)
	}
	ranges, err = app.SavesEditDiff(view.ID, "files/memory.dat", little)
	if err != nil || len(ranges) != 1 || ranges[0] != (SavesRange{Offset: 0x2000, Length: 1}) {
		t.Fatalf("%+v %v", ranges, err)
	}
}

// Data that came between two stretches and begins as what follows it does, or ends as what is before it does (a
// record with the tag or the zero of its neighbours): both stretches are kept, and what is told is where it came.
func TestSavesAlignSharedBoundaryByte(t *testing.T) {
	a := alignSample()
	for name, edge := range map[string]func(r []byte){
		"begins as what follows": func(r []byte) { r[0] = a[0x3000] },
		"ends as what is before": func(r []byte) { r[len(r)-1] = a[0x2fff] },
	} {
		record := bytes.Repeat([]byte{0xAB, 0xCD, 0x12, 0x34}, 8)
		edge(record)
		b := append(append(append([]byte(nil), a[:0x3000]...), record...), a[0x3000:len(a)-len(record)]...)
		var shared int64
		for _, s := range savesAlign(a, b) {
			if !bytes.Equal(a[s.a:s.a+s.n], b[s.b:s.b+s.n]) {
				t.Fatalf("%s: stretch %+v is not the same bytes", name, s)
			}
			shared += s.n
		}
		if shared < 0x4000-2 {
			t.Fatalf("%s: only %#x bytes shared", name, shared)
		}
	}
}

// Bytes that are zero in this copy and data in the other, changed in place among data that moved, are all told.
func TestSavesEditDiffTellsAnEmptiedSlot(t *testing.T) {
	a := alignSample()
	record := bytes.Repeat([]byte{0xAB, 0xCD, 0x12, 0x34}, 4)
	b := append(append(append([]byte(nil), a[:0x1000]...), record...), a[0x1000:len(a)-len(record)]...)
	// a slot of 40 bytes emptied in this copy: the other copy has its data
	slot := append([]byte(nil), a[0x3000:0x3028]...)
	copy(a[0x3000:], make([]byte, 40))
	dir := t.TempDir()
	make1 := func(name string, data []byte) string {
		files := map[string][]byte{"files/memory.dat": data, "files/sce_sys/param.sfo": make([]byte, 64)}
		return editFixtureDir(t, dir, name, "decrypted", "SAVE", files, []string{"files/memory.dat", "files/sce_sys/param.sfo"})
	}
	first := make1("PPSA08576_SAVE_11dcf0c6_20120116-210804_o.mpsave", a)
	moved := make1("PPSA08576_SAVE_11dcf0c6_20120116-210805_o.mpsave", b)
	app := &App{}
	app.savesFolder = func() string { return dir }
	view, _ := app.SavesEditOpen(first)
	ranges, err := app.SavesEditDiff(view.ID, "files/memory.dat", moved)
	told := int64(0)
	for _, r := range ranges {
		if r.Offset >= 0x3000 && r.Offset+r.Length <= 0x3028 {
			told += r.Length
		}
	}
	nonzero := int64(0)
	for _, c := range slot {
		if c != 0 {
			nonzero++
		}
	}
	if err != nil || told < nonzero {
		t.Fatalf("%d of %d bytes of the slot told: %+v %v", told, nonzero, ranges, err)
	}
}
