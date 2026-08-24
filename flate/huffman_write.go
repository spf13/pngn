package flate

import (
	"encoding/binary"
	"math/bits"
	"slices"
)

const (
	maxLitlenSyms  = 286
	maxOffsetSyms  = 30
	maxPrecodeSyms = numPrecodeSyms

	symBits = 9
	symMask = 1<<symBits - 1
)

// huffCode is a canonical Huffman code. The codewords are stored reversed,
// which is the order DEFLATE writes them into the bit stream.
type huffCode struct {
	lens  []uint8
	codes []uint16
}

// build assigns code lengths of at most maxLen bits from the symbol counts and
// derives the codewords. A code of fewer than two symbols is padded.
func (h *huffCode) build(freq []int32, maxLen int, scratch *huffScratch) {
	n := len(freq)
	clear(h.lens[:n])

	keys := scratch.keys[:0]

	for sym, f := range freq {
		if f > 0 {
			keys = append(keys, uint64(f)<<symBits|uint64(sym))
		}
	}

	switch len(keys) {
	case 0:
		return
	case 1:
		h.lens[keys[0]&symMask] = 1

		// A one symbol code is incomplete, which only the distance alphabet may
		// be. Pad it wherever there is room for a second symbol.
		if n >= 2 {
			other := 0
			if keys[0]&symMask == 0 {
				other = 1
			}

			h.lens[other] = 1
		}

		h.assign(n, maxLen, scratch)

		return
	}

	slices.Sort(keys)

	used := scratch.used[:0]
	for _, k := range keys {
		used = append(used, int32(k&symMask))
	}

	scratch.keys = keys[:0]

	depth := scratch.depth[:0]
	depth = h.tree(freq, used, depth, scratch)

	for i, sym := range used {
		h.lens[sym] = uint8(min(depth[i], maxLen))
	}

	h.limit(used, maxLen, scratch)
	h.assign(n, maxLen, scratch)

	scratch.used = used[:0]
}

// tree merges the leaves in frequency order and returns the depth of each one.
// Both queues come out sorted, so the merge never needs a heap.
func (h *huffCode) tree(freq []int32, used []int32, depth []int, scratch *huffScratch) []int {
	n := len(used)

	nodes := scratch.nodes[:0]
	for _, sym := range used {
		nodes = append(nodes, hnode{freq: freq[sym], left: -1, right: -1})
	}

	leaf, inner := 0, n

	for len(nodes) < 2*n-1 {
		a := pick(nodes, &leaf, &inner, n)
		b := pick(nodes, &leaf, &inner, n)
		nodes = append(nodes, hnode{freq: nodes[a].freq + nodes[b].freq, left: a, right: b})
	}

	d := scratch.d[:2*n-1]
	clear(d)

	// A node is always built after its children, so walking down from the last
	// one reaches every parent before either child.
	for i := len(nodes) - 1; i >= n; i-- {
		d[nodes[i].left] = d[i] + 1
		d[nodes[i].right] = d[i] + 1
	}

	scratch.nodes = nodes[:0]

	return append(depth, d[:n]...)
}

type hnode struct {
	freq        int32
	left, right int32
}

// pick takes the smaller of the next unused leaf and the next unused internal
// node, which is what keeps the merge linear.
func pick(nodes []hnode, leaf, inner *int, n int) int32 {
	if *leaf < n && (*inner >= len(nodes) || nodes[*leaf].freq <= nodes[*inner].freq) {
		i := *leaf
		*leaf++

		return int32(i)
	}

	i := *inner
	*inner++

	return int32(i)
}

// limit reshapes an over-long code so no codeword passes maxLen, then hands the
// lengths back out in frequency order. used is in ascending order.
func (h *huffCode) limit(used []int32, maxLen int, scratch *huffScratch) {
	count := &scratch.count
	clear(count[:])

	for _, sym := range used {
		count[h.lens[sym]]++
	}

	// Kraft's sum, in units of 2^-maxLen. Clamping an over-long codeword can
	// only push it above one, never below.
	kraft := 0
	for l := 1; l <= maxLen; l++ {
		kraft += count[l] << (maxLen - l)
	}

	if kraft <= 1<<maxLen {
		return
	}

	// Move one leaf down a level and put an over-long one beside it. That is
	// one symbol out of the deepest level and one unit off the sum.
	for kraft > 1<<maxLen {
		count[maxLen]--

		l := maxLen - 1
		for l > 1 && count[l] == 0 {
			l--
		}

		count[l]--
		count[l+1] += 2
		kraft--
	}

	// The shortest codewords go to the most frequent symbols.
	i := len(used) - 1

	for l := 1; l <= maxLen; l++ {
		for range count[l] {
			h.lens[used[i]] = uint8(l)
			i--
		}
	}
}

// assign derives the canonical codewords from the lengths, reversed.
func (h *huffCode) assign(n, maxLen int, scratch *huffScratch) {
	count := &scratch.count
	clear(count[:])

	for _, l := range h.lens[:n] {
		count[l]++
	}

	count[0] = 0

	var next [maxCodeLen + 1]int

	code := 0

	for l := 1; l <= maxLen; l++ {
		code = (code + count[l-1]) << 1
		next[l] = code
	}

	for sym, l := range h.lens[:n] {
		if l == 0 {
			h.codes[sym] = 0

			continue
		}

		h.codes[sym] = bits.Reverse16(uint16(next[l])) >> (16 - l)
		next[l]++
	}
}

// huffScratch holds the working buffers of a code build, so that a compressor
// allocates them once rather than once per block.
type huffScratch struct {
	keys  []uint64
	used  []int32
	nodes []hnode
	depth []int
	d     []int
	count [maxCodeLen + 1]int
}

func newHuffScratch() *huffScratch {
	n := maxLitlenSyms

	return &huffScratch{
		keys:  make([]uint64, 0, n),
		used:  make([]int32, 0, n),
		nodes: make([]hnode, 0, 2*n),
		depth: make([]int, 0, n),
		d:     make([]int, 2*n),
	}
}

// bitWriter appends a DEFLATE bit stream, least significant bit first.
type bitWriter struct {
	out   []byte
	bits  uint64
	nbits uint
}

func (w *bitWriter) write(code uint16, n uint) {
	w.bits |= uint64(code) << w.nbits
	w.nbits += n

	if w.nbits >= 32 {
		var b [4]byte

		binary.LittleEndian.PutUint32(b[:], uint32(w.bits))
		w.out = append(w.out, b[:]...)
		w.bits >>= 32
		w.nbits -= 32
	}
}

// align pads to the next byte boundary, which a stored block starts on.
func (w *bitWriter) align() {
	w.write(0, (8-w.nbits%8)%8)
	w.flush()
}

func (w *bitWriter) flush() {
	for w.nbits >= 8 {
		w.out = append(w.out, byte(w.bits))
		w.bits >>= 8
		w.nbits -= 8
	}

	if w.nbits > 0 {
		w.out = append(w.out, byte(w.bits))
		w.bits = 0
		w.nbits = 0
	}
}
