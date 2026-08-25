package flate

import (
	"encoding/binary"
	"math"
	"math/bits"
)

const (
	minMatch = 3
	maxMatch = 258

	windowSize = 32768
	windowMask = windowSize - 1

	hashBits  = 16
	hashSize  = 1 << hashBits
	hashShift = 32 - hashBits

	fastBits = 15
	fastSize = 1 << fastBits

	longBits = 15
	longSize = 1 << longBits

	// posBase keeps an empty entry a full window and one byte behind, which is
	// one further than the longest legal distance.
	posBase = windowSize + 1

	prime4 = 2654435761
	prime5 = 889523592379
	prime7 = 58295818150454627
)

// level holds the search effort. A chain of zero selects the skipping tables,
// which use skip, every, long and rep; the other four are zlib's.
type level struct {
	good  int
	lazy  int
	nice  int
	chain int

	skip  int
	every int
	long  bool
	rep   bool
}

var levels = [10]level{
	{},
	{skip: 5, every: 2},
	{skip: 6, every: 2},
	{skip: 6, every: 1},
	{skip: 7, every: 1, long: true, rep: true},
	{good: 8, lazy: 8, nice: 32, chain: 4, long: true},
	{good: 8, lazy: 16, nice: 32, chain: 8, long: true},
	{good: 8, lazy: 16, nice: 64, chain: 64, long: true},
	{good: 8, lazy: 32, nice: 128, chain: 512, long: true},
	{good: 32, lazy: 258, nice: 258, chain: 4096, long: true},
}

// matchFinder holds both searches: a chained hash over four byte prefixes and
// the skipping tables. Positions everywhere are stored offset by off.
type matchFinder struct {
	head *[hashSize]int32
	prev *[windowSize]int32
	tab  *[fastSize]int32
	long *[longSize]slot
	off  int32
	span int32
	next int
	wide bool
}

// slot is the four most recent positions a long hash has seen, two to a word.
type slot [2]uint64

func (e *slot) push2(here int32) {
	e[0] = e[0]<<32 | uint64(uint32(here))
}

func (e *slot) push(here int32) {
	w0, w1 := e[0], e[1]
	e[1] = w0>>32 | w1<<32
	e[0] = w0<<32 | uint64(uint32(here))
}

func (m *matchFinder) chain(n int, wide bool) {
	if m.head == nil {
		m.head = new([hashSize]int32)
		m.prev = new([windowSize]int32)
	}

	if wide {
		m.longs()
	}

	m.wide = wide
	m.next = 0

	m.begin(n)
}

// begin readies the tables for a stream of n bytes and returns the offset that
// positions are stored with. It grows past the end of every stream.
func (m *matchFinder) begin(n int) int32 {
	m.off += m.span
	m.span = int32(n) + windowSize

	if m.off < posBase || int64(m.off)+int64(n) > math.MaxInt32 {
		if m.head != nil {
			clear(m.head[:])
		}

		if m.tab != nil {
			clear(m.tab[:])
		}

		if m.long != nil {
			clear(m.long[:])
		}

		m.off = posBase
	}

	return m.off
}

func (m *matchFinder) shorts() *[fastSize]int32 {
	if m.tab == nil {
		m.tab = new([fastSize]int32)
	}

	return m.tab
}

func (m *matchFinder) longs() *[longSize]slot {
	if m.long == nil {
		m.long = new([longSize]slot)
	}

	return m.long
}

func le32(src []byte, pos int) uint32 {
	return binary.LittleEndian.Uint32(src[pos : pos+4])
}

func le64(src []byte, pos int) uint64 {
	return binary.LittleEndian.Uint64(src[pos : pos+8])
}

func hashChain(v uint64) uint32 {
	return (uint32(v) * 0x9e3779b1 >> hashShift) & (hashSize - 1)
}

func hash4(v uint64) uint32 {
	return ((uint32(v) * prime4) >> (32 - fastBits)) & (fastSize - 1)
}

func hash5(v uint64) uint32 {
	return uint32(((v<<24)*prime5)>>(64-fastBits)) & (fastSize - 1)
}

func hash7(v uint64) uint32 {
	return uint32(((v<<8)*prime7)>>(64-longBits)) & (longSize - 1)
}

// insert links pos into its bucket and returns the position that was at the
// head of it, which is before the window when the bucket was empty.
func (m *matchFinder) insert(src []byte, pos int) int {
	here := int32(pos) + m.off

	var h uint32

	if m.wide && pos+8 <= len(src) {
		v := le64(src, pos)
		h = hashChain(v)

		m.long[hash7(v)].push(here)
	} else {
		h = hashChain(uint64(le32(src, pos)))
	}

	return m.link(pos, h, here)
}

func (m *matchFinder) link(pos int, h uint32, here int32) int {
	h &= hashSize - 1

	prev := m.head[h]
	m.prev[pos&windowMask] = prev
	m.head[h] = here

	return int(prev - m.off)
}

func (m *matchFinder) catchUp(src []byte, pos int) {
	if m.next < pos {
		m.fill(src, pos)
	}
}

func (m *matchFinder) fill(src []byte, pos int) {
	if m.wide {
		head, prev, long, off := m.head, m.prev, m.long, m.off
		end := min(pos, len(src)-7)
		win := src[:end+7]
		n := m.next

		for ; n < end; n++ {
			v := le64(win, n)
			here := int32(n) + off

			long[hash7(v)].push(here)

			h := hashChain(v)
			prev[n&windowMask] = head[h]
			head[h] = here
		}

		m.next = n
	}

	for ; m.next < pos; m.next++ {
		if m.next+4 <= len(src) {
			m.insert(src, m.next)
		}
	}
}

// search returns the longest match for the bytes at pos, and how far back it
// starts. It reports a length of zero when there is nothing worth coding.
func (m *matchFinder) search(src []byte, pos int, cfg level, chain int) (int, int) {
	m.catchUp(src, pos)

	most := min(len(src)-pos, maxMatch)
	if most < minMatch {
		return 0, 0
	}

	head := le32(src, pos)
	best, dist := minMatch-1, 0

	off := m.off
	here := int32(pos) + off

	var h uint32

	if m.wide && pos+8 <= len(src) {
		v := le64(src, pos)
		e := &m.long[hash7(v)]
		w0, w1 := e[0], e[1]

		for _, c := range [4]int32{int32(w0), int32(w0 >> 32), int32(w1), int32(w1 >> 32)} {
			if t := int(c - off); uint(pos-t-1) < windowSize && le32(src, t) == head {
				if n := matchLen(src[t:], src[pos:], most); n > best {
					best, dist = n, pos-t

					if n >= cfg.nice {
						break
					}
				}
			}
		}

		e.push(here)
		h = hashChain(v)
	} else {
		h = hashChain(uint64(head))
	}

	cand := m.link(pos, h, here)
	m.next = pos + 1

	if best >= cfg.nice || best >= most {
		return best, dist
	}

	prev, tail := m.prev, src[pos+best]

	for uint(pos-cand-1) < windowSize && chain > 0 {
		chain--

		if src[cand+best] == tail && le32(src, cand) == head {
			if n := matchLen(src[cand:], src[pos:], most); n > best {
				best, dist = n, pos-cand

				if n >= cfg.nice || n >= most {
					break
				}

				tail = src[pos+best]
			}
		}

		next := int(prev[cand&windowMask] - off)
		if next >= cand {
			break
		}

		cand = next
	}

	if best < minMatch {
		return 0, 0
	}

	return best, dist
}

func matchLen(a, b []byte, most int) int {
	n := 0

	for n+8 <= most {
		x := binary.LittleEndian.Uint64(a[n:]) ^ binary.LittleEndian.Uint64(b[n:])
		if x != 0 {
			return n + bits.TrailingZeros64(x)/8
		}

		n += 8
	}

	for n < most && a[n] == b[n] {
		n++
	}

	return n
}
