package sudoku

import (
	"errors"
	"math/bits"
	"sync"

	"golang.org/x/exp/slices"
)

// ASCII codec (handshake only). A plaintext byte b maps to grid
// Grids[perm[b]], where perm is a keyed permutation of the 288 grids, and is
// sent as four hints that single out that grid among all 288, in random
// order. Padding bytes may precede any hint.
//
// In the Dense layout a hint for value v at cell p is the byte 0x40|v<<4|p,
// except that 0x7F is sent as '\n', and padding bytes come from 0x20..0x3F:
// every byte on the wire is printable ASCII or '\n'. In the LowEntropy
// layout they are the bytes of the original Sudoku's entropy layout, the
// hint v<<5|p and the padding 0x10..0x17 and 0x80..0x87, and the stream
// begins with a byte off the Dense alphabet, a pad if need be, so that its
// first byte tells its layout.

var ErrASCII = errors.New("sudoku: malformed ASCII stream")

// hintSet holds the bytes of a layout. A hint is indexed by cell<<2|v.
type hintSet struct {
	hint [64]byte
	pad  [32]byte  // drawn from by 5 random bits
	of   [256]byte // byte -> hint, isPad or notHint
}

const (
	isPad   = 64
	notHint = 0xFF
)

var hintSets [2]hintSet

func init() {
	for l := range hintSets {
		h := &hintSets[l]
		for i := 0; i < 64; i++ {
			cell, v := byte(i>>2), byte(i&3)
			if l == int(Dense) {
				h.hint[i] = 0x40 | v<<4 | cell
				h.pad[i&31] = 0x20 | byte(i&31)
			} else {
				h.hint[i] = v<<5 | cell
				h.pad[i&31] = 0x10<<(3*(i>>3&1)) | byte(i&7)
			}
		}
		for b := range h.of {
			h.of[b] = notHint
		}
		for i, b := range h.hint {
			h.of[b] = byte(i)
		}
		for _, b := range h.pad {
			h.of[b] = isPad
		}
	}
	d := &hintSets[Dense]
	d.hint[63], d.of['\n'] = '\n', 63 // 0x7F goes as '\n', and reads as itself too
}

// LayoutOf returns the layout of the ASCII stream whose first byte is b.
func LayoutOf(b byte) Layout {
	if hintSets[Dense].of[b] != notHint {
		return Dense
	}
	return LowEntropy
}

type gridSet [5]uint64 // bit g set for grid index g

var (
	// hintGrids[cell<<2|v] is the set of grids with value v at cell.
	hintGrids [64]gridSet
	// puzzles[puzzleStart[g]:puzzleStart[g+1]] are the hint quadruples
	// (one cell<<2|v per byte, ascending cell) that identify grid g
	// uniquely.
	puzzles     []uint32
	puzzleStart [289]uint32
)

// puzzleCount is len(puzzles), so that init allocates them once.
const puzzleCount = 25728

func init() {
	for g, grid := range Grids {
		for c, v := range grid {
			hintGrids[c<<2|int(v)][g>>6] |= 1 << (g & 63)
		}
	}
	// Equivalent grids share the same distinguishing cells. Only the
	// values depend on the permutation of the first row.
	puzzles = make([]uint32, puzzleCount)
	var quads [288][]uint16
	for g, grid := range Grids {
		quads[g] = quadClasses[classOf(grid)]
		puzzleStart[g+1] = puzzleStart[g] + uint32(len(quads[g]))
	}
	// Compute disjoint output ranges before launching the workers. Eight
	// chunks cover all 288 grids; no worker appends or changes the offsets.
	var wg sync.WaitGroup
	const block = len(quads) / 8
	for start := 0; start < len(Grids); start += block {
		start := start
		wg.Add(1)
		go func() {
			defer wg.Done()
			for g := start; g < start+block; g++ {
				grid := Grids[g]
				for j, q := range quads[g] {
					var p uint32
					for i := 0; i < 4; i++ {
						c := uint8(q >> (4 * i) & 15)
						p |= uint32(c<<2|grid[c]) << (8 * i)
					}
					puzzles[int(puzzleStart[g])+j] = p
				}
			}
		}()
	}
	wg.Wait()
}

func (s gridSet) and(t *gridSet) gridSet {
	for i := range s {
		s[i] &= t[i]
	}
	return s
}

// ASCII holds one keyed byte<->grid mapping; it is immutable and may be
// shared by any number of encoders and decoders.
type ASCII struct {
	grid   [256]uint16 // byte -> grid index
	byteOf [288]int16  // grid index -> byte, or -1
}

// NewASCII derives the mapping from key; label separates independent
// mappings under one key, such as the two directions.
func NewASCII(key []byte, label string) *ASCII {
	a := new(ASCII)
	for i := range a.byteOf {
		a.byteOf[i] = -1
	}
	var grid [288]uint16
	fillPermutation(NewStream(key, label), grid[:])
	for b, g := range grid[:256] {
		a.grid[b] = g
		a.byteOf[g] = int16(b)
	}
	return a
}

// ASCIIEncoder appends encoded bytes with padding at a fixed ratio to hints.
type ASCIIEncoder struct {
	a    *ASCII
	h    *hintSet
	lead bool // a LowEntropy stream yet to begin
	r    rng
	pad  padder
}

func (a *ASCII) NewEncoder(l Layout, paddingRate float64) *ASCIIEncoder {
	e := &ASCIIEncoder{a: a, h: &hintSets[l], lead: l == LowEntropy}
	var x uint64
	e.r, x = newRNG().next()
	e.pad = newPadder(paddingRate, x)
	return e
}

func (e *ASCIIEncoder) Append(dst, p []byte) []byte {
	w := len(dst)
	for _, b := range p {
		g := e.a.grid[b]
		var x uint64
		e.r, x = e.r.next()
		lo, hi := puzzleStart[g], puzzleStart[g+1]
		q := puzzles[lo+uint32(below(x, int(hi-lo)))]
		h := [4]byte{e.h.hint[q&63], e.h.hint[q>>8&63], e.h.hint[q>>16&63], e.h.hint[q>>24&63]}
		for i := 3; i > 0; i-- { // shuffle hints with spare bits of x
			j := int(x&0xff) % (i + 1)
			x >>= 8
			h[i], h[j] = h[j], h[i]
		}
		for _, c := range h {
			for e.pad.gap() == 0 {
				var x uint64
				e.r, x = e.r.next()
				e.pad = e.pad.spent(x)
				dst = append(dst, e.h.pad[x&31])
			}
			e.pad = e.pad.passed(1)
			dst = append(dst, c)
		}
	}
	if e.lead && len(dst) > w {
		e.lead = false
		if LayoutOf(dst[w]) == Dense {
			var x uint64
			e.r, x = e.r.next()
			dst = slices.Insert(dst, w, e.h.pad[x&31])
		}
	}
	return dst
}

// ASCIIDecoder is the streaming inverse of ASCIIEncoder.
type ASCIIDecoder struct {
	a    *ASCII
	of   *[256]byte
	set  gridSet
	hint int
}

func (a *ASCII) NewDecoder(l Layout) *ASCIIDecoder {
	return &ASCIIDecoder{a: a, of: &hintSets[l].of}
}

// Decode decodes from src into dst until dst is full or src is used up and
// returns the bytes written and consumed. Bytes past the last one consumed
// belong to whatever follows the ASCII stream.
func (d *ASCIIDecoder) Decode(dst, src []byte) (n, used int, err error) {
	for used < len(src) && n < len(dst) {
		c := d.of[src[used]]
		used++
		if c == isPad {
			continue
		}
		if c == notHint {
			return n, used, ErrASCII
		}
		h := &hintGrids[c&63]
		if d.hint == 0 {
			d.set = *h
		} else {
			d.set = d.set.and(h)
		}
		if d.hint++; d.hint < 4 {
			continue
		}
		d.hint = 0
		g := -1
		for i, w := range d.set {
			if w != 0 {
				if g >= 0 || w&(w-1) != 0 {
					return n, used, ErrASCII
				}
				g = i<<6 | bits.TrailingZeros64(w)
			}
		}
		if g < 0 || d.a.byteOf[g] < 0 {
			return n, used, ErrASCII
		}
		dst[n] = byte(d.a.byteOf[g])
		n++
	}
	return n, used, nil
}

//go:generate go test -run ^TestTables$ -update-tables

// classOf normalizes the first row to 0,1,2,3.
func classOf(grid Grid) (key Grid) {
	var name [4]uint8
	for i, v := range grid[:4] {
		name[v] = uint8(i)
	}
	for c, v := range grid {
		key[c] = name[v]
	}
	return
}
