// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"sort"
)

// Two copies of a save compared as the same data moved about: a game that keeps lists of things in its save (items,
// deliveries, buildings) writes what follows a list further on when the list grows, so the same bytes are at
// another place in the next save, and a comparison place by place calls all of them changed. savesAlign finds the
// stretches the two files share wherever they are, and what is left between them is what really changed.

const (
	// the length of the pieces of one file looked for in the other: long enough that a piece found is the same
	// data and not a chance, short enough to find what is left between two changes
	alignPiece = 24
	// the places kept for the same piece (a save repeats records): more would cost time for nothing
	alignPlaces = 4
	// files longer than this are compared place by place only (both are held in memory to align them)
	alignMax = 64 << 20
)

// alignSeg is a stretch two files share: n bytes at a in the first and at b in the second.
type alignSeg struct {
	a, b, n int64
}

// alignHash is a hash of a piece that can be rolled along a file one byte at a time.
const alignBase = 16777619

func alignHashOf(p []byte) uint32 {
	var h uint32
	for _, c := range p {
		h = h*alignBase + uint32(c)
	}
	return h
}

// plain tells whether a piece is one byte repeated (zeros, FF...): such pieces are everywhere and match nothing.
func alignPlain(p []byte) bool {
	for _, c := range p[1:] {
		if c != p[0] {
			return false
		}
	}
	return true
}

// savesAlign gives the stretches a and b share, in the order of both files. Each piece of a (one every alignPiece
// bytes) found in b begins a stretch, grown both ways while the bytes are the same; of all the stretches found, the
// ones kept are those that follow one another in both files and share the most bytes in all (a stretch of data that
// changed places with other data is left out), so what is between two of them is, in each file, what the other
// does not have there.
func savesAlign(a, b []byte) []alignSeg {
	if len(a) < alignPiece || len(b) < alignPiece {
		return nil
	}
	// where each piece of a is. Nearly every place of b is the start of no piece of a, and asking the index for each
	// is what two long files with nothing in common cost: a bit for each hash there is, some sixteen bits a piece
	// so that few are set, answers "none" for most without the index
	index := map[uint32][]int32{}
	bits := 1 << 16
	for bits < len(a)/alignPiece*16 {
		bits <<= 1
	}
	known := make([]uint64, bits/64)
	mask := uint32(bits - 1)
	for at := 0; at+alignPiece <= len(a); at += alignPiece {
		p := a[at : at+alignPiece]
		if alignPlain(p) {
			continue
		}
		h := alignHashOf(p)
		if len(index[h]) < alignPlaces {
			index[h] = append(index[h], int32(at))
			known[h&mask>>6] |= 1 << (h & 63)
		}
	}
	// base^(piece-1), to take the oldest byte out of the rolling hash
	var top uint32 = 1
	for i := 1; i < alignPiece; i++ {
		top *= alignBase
	}
	// every stretch found, in the order of b, none over another in b
	var found []alignSeg
	h := alignHashOf(b[:alignPiece])
	for at := 0; ; {
		var best alignSeg
		var places []int32
		if known[h&mask>>6]&(1<<(h&63)) != 0 {
			places = index[h]
		}
		for _, place := range places {
			pa := int64(place)
			if !bytes.Equal(a[pa:pa+alignPiece], b[at:at+alignPiece]) {
				continue
			}
			sa, sb := pa, int64(at)
			floor := int64(0)
			if n := len(found); n > 0 {
				floor = found[n-1].b + found[n-1].n
			}
			for sa > 0 && sb > floor && a[sa-1] == b[sb-1] {
				sa--
				sb--
			}
			ea, eb := pa+alignPiece, int64(at)+alignPiece
			for ea < int64(len(a)) && eb < int64(len(b)) && a[ea] == b[eb] {
				ea++
				eb++
			}
			if ea-sa > best.n {
				best = alignSeg{sa, sb, ea - sa}
			}
		}
		if best.n > 0 {
			found = append(found, best)
			at = int(best.b + best.n)
			if at+alignPiece > len(b) {
				break
			}
			h = alignHashOf(b[at : at+alignPiece])
			continue
		}
		if at+alignPiece >= len(b) {
			break
		}
		h = (h-uint32(b[at])*top)*alignBase + uint32(b[at+alignPiece])
		at++
	}
	if len(found) == 0 {
		return nil
	}
	// the chain that shares the most: each stretch after the one before it in a too. The most a chain ending at a
	// stretch can share is its own length plus the most of a chain ending before it begins in a; those are kept by
	// where the stretches end in a, in a tree that answers "the most up to here"
	ends := make([]int64, len(found))
	for i, s := range found {
		ends[i] = s.a + s.n
	}
	sort.Slice(ends, func(i, j int) bool { return ends[i] < ends[j] })
	type top2 struct {
		sum int64
		seg int
	}
	tree := make([]top2, len(ends)+1)
	for i := range tree {
		tree[i].seg = -1
	}
	most := func(upTo int) top2 { // over the ends[0..upTo)
		out := top2{seg: -1}
		for i := upTo; i > 0; i -= i & -i {
			if tree[i].sum > out.sum {
				out = tree[i]
			}
		}
		return out
	}
	sum, before := make([]int64, len(found)), make([]int, len(found))
	last := top2{seg: -1}
	for i, s := range found {
		// the stretches that end in a at or before this one begins, or a little into it: a stretch grown as far
		// as the bytes are the same takes the first bytes of the next when they happen to be those of what came
		// between the two in b (a record that begins or ends as its neighbour does). What they both took is cut
		// from the later one below
		prev := most(sort.Search(len(ends), func(k int) bool { return ends[k] > s.a+alignPiece-1 }))
		sum[i], before[i] = prev.sum+s.n, prev.seg
		if sum[i] > last.sum {
			last = top2{sum[i], i}
		}
		for k := sort.Search(len(ends), func(k int) bool { return ends[k] >= s.a+s.n }) + 1; k < len(tree); k += k & -k {
			if sum[i] > tree[k].sum {
				tree[k] = top2{sum[i], i}
			}
		}
	}
	var segs []alignSeg
	for i := last.seg; i >= 0; i = before[i] {
		segs = append(segs, found[i])
	}
	for i, j := 0, len(segs)-1; i < j; i, j = i+1, j-1 {
		segs[i], segs[j] = segs[j], segs[i]
	}
	// what two stretches both took of a is the earlier one's
	out := segs[:0]
	var endA int64
	for _, s := range segs {
		if over := endA - s.a; over > 0 {
			s.a, s.b, s.n = s.a+over, s.b+over, s.n-over
		}
		if s.n > 0 {
			out = append(out, s)
			endA = s.a + s.n
		}
	}
	return out
}

// alignGap is what two files do not share between two stretches they do: n bytes at a in the first where the
// second has m bytes at b. With n == m it is data changed in place; else data that grew, shrank, came or went.
type alignGap struct {
	a, n, b, m int64
}

// savesAlignGaps gives what is between the stretches a and b share, from start to end.
func savesAlignGaps(segs []alignSeg, lenA, lenB int64) []alignGap {
	var gaps []alignGap
	var atA, atB int64
	for _, s := range segs {
		if s.a > atA || s.b > atB {
			gaps = append(gaps, alignGap{atA, s.a - atA, atB, s.b - atB})
		}
		atA, atB = s.a+s.n, s.b+s.n
	}
	if atA < lenA || atB < lenB {
		gaps = append(gaps, alignGap{atA, lenA - atA, atB, lenB - atB})
	}
	return gaps
}

// alignPadding tells whether what two files have between two stretches they share is padding and not data: one
// byte repeated (zeros, most often) on each side, of whatever lengths, or on one side with nothing on the other
// (a file is padded to its length, and the padding shrinks as the data grows).
func alignPadding(a, b []byte) bool {
	if len(a) == 0 && len(b) == 0 {
		return false
	}
	if (len(a) > 0 && !alignPlain(a)) || (len(b) > 0 && !alignPlain(b)) {
		return false
	}
	return len(a) == 0 || len(b) == 0 || a[0] == b[0]
}

// alignWorth is the share of two files (1 in this many bytes) that must differ place by place for them to be
// compared as data moved: below it they are the same data at the same places, with a few values changed.
const alignWorth = 50

// savesDiffAligned gives what differs between a file of two copies once the data they share is matched up, as
// stretches of the first copy's file; ok false when it is not the way to compare them: a file too long to hold,
// two files that differ in little, or that share too little for the matching to mean anything.
func savesDiffAligned(c, other *savesEditCopy, file string) ([]SavesRange, bool) {
	sa, sb := c.files[file].size, other.files[file].size
	if sa > alignMax || sb > alignMax || sa == 0 || sb == 0 {
		return nil, false
	}
	a, e1 := c.readAt(file, 0, sa)
	b, e2 := other.readAt(file, 0, sb)
	if e1 != nil || e2 != nil {
		return nil, false
	}
	differ := int64(0)
	for i := int64(0); i < min(sa, sb); i++ {
		if a[i] != b[i] {
			differ++
		}
	}
	if sa == sb && differ*alignWorth < sa {
		return nil, false
	}
	segs := savesAlign(a, b)
	shared := int64(0)
	for _, s := range segs {
		shared += s.n
	}
	// matched up they must differ in less than place by place, or the matching found nothing worth it
	gaps := savesAlignGaps(segs, sa, sb)
	left := int64(0)
	var ranges []SavesRange
	add := func(at, n int64) {
		if k := len(ranges); k > 0 && ranges[k-1].Offset+ranges[k-1].Length >= at {
			ranges[k-1].Length = max(ranges[k-1].Length, at+n-ranges[k-1].Offset)
		} else if len(ranges) < savesEditMaxRanges {
			ranges = append(ranges, SavesRange{Offset: at, Length: n})
		}
	}
	for _, g := range gaps {
		if alignPadding(a[g.a:g.a+g.n], b[g.b:g.b+g.m]) {
			continue
		}
		// the same length on both sides is data changed in place: the bytes that differ, each as it is
		if g.n == g.m {
			for i := int64(0); i < g.n; i++ {
				if a[g.a+i] != b[g.b+i] {
					add(g.a+i, 1)
					left++
				}
			}
			continue
		}
		// what is told of the rest is its data in this copy: long runs of zeros inside it are padding between
		// the data (a save keeps its parts apart, each padded), and count for nothing
		told := false
		for at := g.a; at < g.a+g.n; {
			zeros := at
			for zeros < g.a+g.n && a[zeros] == 0 {
				zeros++
			}
			if zeros-at >= alignPiece || zeros == g.a+g.n {
				at = zeros
				if at == g.a+g.n {
					break
				}
			}
			end := at
			for run := int64(0); end < g.a+g.n && run < alignPiece; end++ {
				if a[end] == 0 {
					run++
				} else {
					run = 0
				}
			}
			for end > at && a[end-1] == 0 {
				end--
			}
			if end > at {
				add(at, end-at)
				left += end - at
				told = true
			}
			at = max(end, at+1)
		}
		// data that came into the other copy and has no byte here is told at the byte it comes before
		if !told {
			add(min(g.a, sa-1), 1)
			for _, c := range b[g.b : g.b+g.m] {
				if c != 0 {
					left++
				}
			}
		}
	}
	if shared == 0 || left >= differ+max(sa, sb)-min(sa, sb) {
		return nil, false
	}
	if ranges == nil {
		ranges = []SavesRange{}
	}
	return ranges, true
}
