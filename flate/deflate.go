package flate

import (
	"encoding/binary"
	"slices"
)

// tokensPerBlock is how many literals and matches accumulate before a block is
// emitted, the same bound zlib uses.
const tokensPerBlock = 16384

// A token is a literal, or a match packed as its length and distance.
const (
	tokenMatch   = 1 << 31
	tokenLenBits = 9
	tokenLenMask = 1<<tokenLenBits - 1
)

func literalToken(b byte) uint32 { return uint32(b) }

func matchToken(length, dist int) uint32 {
	return tokenMatch | uint32(length) | uint32(dist)<<tokenLenBits
}

// tokenParts unpacks a match. The flag has to come off before the shift, or it
// lands in the distance.
func tokenParts(t uint32) (int, int) {
	return int(t & tokenLenMask), int((t &^ tokenMatch) >> tokenLenBits)
}

// Compressor holds the match finder and the Huffman working buffers. Reuse one
// across streams; it is not safe for concurrent use.
type Compressor struct {
	mf matchFinder
	w  bitWriter

	tokens []uint32

	litFreq  [maxLitlenSyms]int32
	distFreq [maxOffsetSyms]int32
	preFreq  [maxPrecodeSyms]int32

	litLens  [maxLitlenSyms]uint8
	litCodes [maxLitlenSyms]uint16
	distLens [maxOffsetSyms]uint8
	distCode [maxOffsetSyms]uint16
	preLens  [maxPrecodeSyms]uint8
	preCodes [maxPrecodeSyms]uint16

	allLens [maxLitlenSyms + maxOffsetSyms]uint8
	rle     []uint32

	scratch *huffScratch
}

// NewCompressor returns a Compressor ready to use.
func NewCompressor() *Compressor {
	c := new(Compressor)
	c.init()

	return c
}

func (c *Compressor) init() {
	if c.scratch != nil {
		return
	}

	c.tokens = make([]uint32, 0, tokensPerBlock)
	c.rle = make([]uint32, 0, maxLitlenSyms+maxOffsetSyms)
	c.scratch = newHuffScratch()
}

// Compress appends the DEFLATE form of src to dst. level runs from 1 to 9, or
// zero for stored blocks only.
func (c *Compressor) Compress(dst, src []byte, level int) ([]byte, error) {
	if level < 0 || level > 9 {
		return dst, ErrLevel
	}

	c.init()

	c.w.out = slices.Grow(dst, len(src)/2+64)
	c.w.bits, c.w.nbits = 0, 0

	if level == 0 {
		c.stored(src)

		return c.w.out, nil
	}

	c.tokens = c.tokens[:0]
	clear(c.litFreq[:])
	clear(c.distFreq[:])

	cfg := levels[level]

	switch {
	case cfg.chain == 0 && cfg.long:
		c.fastLong(src, cfg)
	case cfg.chain == 0:
		c.fast(src, cfg)
	case cfg.lazy == 0:
		c.mf.chain(len(src), cfg.long)
		c.greedy(src, cfg)
	default:
		c.mf.chain(len(src), cfg.long)
		c.lazy(src, cfg)
	}

	c.w.flush()

	return c.w.out, nil
}

// fastMargin is how far from the end the skipping search stops.
const fastMargin = 11

// fast is the skipping search: one bucket per position, a step that grows with
// the run of unmatched bytes, and literals emitted in bulk.
func (c *Compressor) fast(src []byte, cfg level) {
	table := c.mf.shorts()
	base := c.mf.begin(len(src))

	start, nextEmit, s := 0, 0, 0
	sLimit := len(src) - fastMargin

	if sLimit <= 0 {
		c.literals(src, 0, len(src), &start)
		c.block(src, start, len(src), true)

		return
	}

	cv := le64(src, s)

outer:
	for {
		var t int

		nextS := s

		for {
			h := hash5(cv)
			t = int(table[h] - base)

			nextS = s + cfg.every + (s-nextEmit)>>cfg.skip
			if nextS > sLimit {
				break outer
			}

			now := le64(src, nextS)
			table[h] = int32(s) + base

			if uint(s-t-1) < windowSize && uint32(cv) == le32(src, t) {
				table[hash5(now)] = int32(nextS) + base

				break
			}

			cv = now
			s = nextS
		}

		for {
			l := extend(src, t, s)

			for t > 0 && s > nextEmit && src[t-1] == src[s-1] {
				s--
				t--
				l++
			}

			c.literals(src, nextEmit, s, &start)
			c.match(src, l, s-t, s+l, &start)

			s += l
			nextEmit = s

			if nextS >= s {
				s = nextS + 1
			}

			if s >= sLimit {
				break outer
			}

			x := le64(src, s-2)
			table[hash5(x)] = int32(s-2) + base
			x >>= 16

			h := hash5(x)
			t = int(table[h] - base)
			table[h] = int32(s) + base

			if uint(s-t-1) >= windowSize || uint32(x) != le32(src, t) {
				cv = x >> 8
				s++

				continue outer
			}
		}
	}

	c.literals(src, nextEmit, len(src), &start)
	c.block(src, start, len(src), true)
}

// fastLong is the skipping search with a second, longer hash, a repeat of the
// last distance, and a look past the end of a match for a longer one.
func (c *Compressor) fastLong(src []byte, cfg level) {
	table, long := c.mf.shorts(), c.mf.longs()
	base := c.mf.begin(len(src))

	start, nextEmit, s := 0, 0, 0
	sLimit := len(src) - fastMargin

	if sLimit <= 0 {
		c.literals(src, 0, len(src), &start)
		c.block(src, start, len(src), true)

		return
	}

	cv := le64(src, s)
	repeat := 1

outer:
	for {
		var t, l int

		nextS := s

		for {
			hs, hl := hash4(cv), hash7(cv)

			s = nextS
			nextS = s + cfg.every + (s-nextEmit)>>cfg.skip

			if nextS > sLimit {
				break outer
			}

			short := int(table[hs] - base)
			cand := long[hl]

			next := le64(src, nextS)
			here := int32(s) + base
			table[hs] = here
			long[hl][0], long[hl][1] = here, cand[0]

			hs, hl = hash4(next), hash7(next)
			ahead := int32(nextS) + base

			t, l = 0, 0

			for _, v := range cand[:2] {
				if c := int(v - base); uint(s-c-1) < windowSize && uint32(cv) == le32(src, c) {
					if n := extend(src, c, s); n > l {
						t, l = c, n
					}
				}
			}

			if c := short; uint(s-c-1) < windowSize && uint32(cv) == le32(src, c) {
				if n := extend(src, c, s); n > l {
					t, l = c, n
				}
			}

			if l != 0 {
				table[hs] = ahead
				e := &long[hl]
				e[0], e[1] = ahead, e[0]

				if c := s + 1 - repeat; cfg.rep && uint(repeat-1) < windowSize && c >= 0 &&
					le32(src, c) == uint32(cv>>8) {
					if n := extend(src, c, s+1); n > l {
						t, l, s = c, n, s+1

						break
					}
				}

				cand = long[hl]

				for _, v := range cand[:2] {
					if c := int(v - base); uint(nextS-c-1) < windowSize && le32(src, c) == uint32(next) {
						if n := extend(src, c, nextS); n > l {
							t, l, s = c, n, nextS
						}
					}
				}

				break
			}

			cv = next
		}

		if l == 0 {
			l = extend(src, t, s)
		}

		if sAt := s + l; sAt < sLimit {
			const skipStart = 2

			cand := long[hash7(le64(src, sAt))]
			s2 := s + skipStart

			for _, v := range cand[:2] {
				t2 := int(v-base) - l + skipStart
				if off := s2 - t2; uint(off-1) < windowSize && t2 >= 0 {
					if n := matchLen(src[t2:], src[s2:], min(len(src)-s2, maxMatch)); n > l {
						t, l, s = t2, n, s2
					}
				}
			}
		}

		for t > 0 && s > nextEmit && src[t-1] == src[s-1] {
			s--
			t--
			l++
		}

		c.literals(src, nextEmit, s, &start)
		c.match(src, l, s-t, s+l, &start)

		repeat = s - t
		s += l
		nextEmit = s

		if nextS >= s {
			s = nextS + 1
		}

		if s >= sLimit {
			break outer
		}

		for i := nextS + 1; i < s-1; i += 2 {
			v := le64(src, i)
			here := int32(i) + base
			hl, hl2 := hash7(v), hash7(v>>8)

			table[hash4(v)] = here
			e := &long[hl]
			e[0], e[1] = here, e[0]
			e2 := &long[hl2]
			e2[0], e2[1] = here+1, e2[0]
		}

		cv = le64(src, s)
	}

	c.literals(src, nextEmit, len(src), &start)
	c.block(src, start, len(src), true)
}

// extend measures the match at t against the one at s, which are known to agree
// on their first four bytes.
func extend(src []byte, t, s int) int {
	return 4 + matchLen(src[t+4:], src[s+4:], min(len(src)-s, maxMatch)-4)
}

// literals appends src[from:to] as literal tokens, ending a block whenever the
// token buffer fills. start tracks where the open block began.
func (c *Compressor) literals(src []byte, from, to int, start *int) {
	for from < to {
		n := min(to-from, tokensPerBlock-len(c.tokens))

		for _, b := range src[from : from+n] {
			c.tokens = append(c.tokens, uint32(b))
			c.litFreq[b]++
		}

		from += n

		if len(c.tokens) >= tokensPerBlock {
			c.block(src, *start, from, false)
			*start = from
		}
	}
}

// match appends one match, splitting it when it runs past what a single length
// code can say. end is the position just after it.
func (c *Compressor) match(src []byte, length, dist, end int, start *int) {
	for length > 0 {
		n := length

		if n > maxMatch {
			n = maxMatch
			if length-n < minMatch {
				n = maxMatch - minMatch
			}
		}

		c.add(matchToken(n, dist))
		length -= n
	}

	if len(c.tokens) >= tokensPerBlock {
		c.block(src, *start, end, false)
		*start = end
	}
}

// greedy takes the first match it finds, which is what the low levels do.
func (c *Compressor) greedy(src []byte, cfg level) {
	start, pos := 0, 0

	for pos < len(src) {
		length, dist := 0, 0

		if pos+4 <= len(src) {
			length, dist = c.mf.search(src, pos, cfg, cfg.chain)
		}

		if length >= minMatch {
			c.add(matchToken(length, dist))
			pos += length
		} else {
			c.add(literalToken(src[pos]))
			pos++
		}

		if len(c.tokens) >= tokensPerBlock {
			c.block(src, start, pos, false)
			start = pos
		}
	}

	c.block(src, start, len(src), true)
}

// lazy holds a match for one position, so a longer one starting a byte later
// can take its place, and gates the next search on the held length.
func (c *Compressor) lazy(src []byte, cfg level) {
	start, pos := 0, 0
	held, heldDist := 0, 0
	pending := false

	for pos < len(src) {
		prevLen, prevDist := held, heldDist
		held, heldDist = 0, 0

		if pos+4 <= len(src) {
			switch {
			case prevLen >= cfg.lazy:
				c.mf.catchUp(src, pos)
				c.mf.insert(src, pos)
				c.mf.next = pos + 1
			case prevLen >= cfg.good:
				held, heldDist = c.mf.search(src, pos, cfg, cfg.chain>>2)
			default:
				held, heldDist = c.mf.search(src, pos, cfg, cfg.chain)
			}
		}

		switch {
		case prevLen >= minMatch && held <= prevLen:
			c.add(matchToken(prevLen, prevDist))
			pos += prevLen - 1
			held, pending = 0, false

		case pending:
			c.add(literalToken(src[pos-1]))
			pos++

		default:
			pending = true
			pos++
		}

		if len(c.tokens) >= tokensPerBlock {
			// A held literal is not in the tokens yet, so the block ends
			// before it.
			end := pos
			if pending {
				end--
			}

			c.block(src, start, end, false)
			start = end
		}
	}

	if pending {
		c.add(literalToken(src[len(src)-1]))
	}

	c.block(src, start, len(src), true)
}

func (c *Compressor) add(t uint32) {
	c.tokens = append(c.tokens, t)

	if t&tokenMatch == 0 {
		c.litFreq[t]++

		return
	}

	length, dist := tokenParts(t)

	c.litFreq[257+int(lengthSym[length])]++
	c.distFreq[distSym(dist)]++
}

// stored writes src as uncompressed blocks, which is what level zero is.
func (c *Compressor) stored(src []byte) {
	for {
		n := min(len(src), 65535)
		final := n == len(src)

		c.w.write(boolBit(final), 1)
		c.w.write(0, 2)
		c.w.align()

		var hdr [4]byte
		binary.LittleEndian.PutUint16(hdr[0:], uint16(n))
		binary.LittleEndian.PutUint16(hdr[2:], ^uint16(n))

		c.w.out = append(c.w.out, hdr[:]...)
		c.w.out = append(c.w.out, src[:n]...)

		if final {
			return
		}

		src = src[n:]
	}
}

func boolBit(b bool) uint16 {
	if b {
		return 1
	}

	return 0
}

// block emits the tokens gathered so far as whichever of a stored, fixed or
// dynamic block is smallest.
func (c *Compressor) block(src []byte, start, end int, final bool) {
	// Every block ends with symbol 256, which has to be in the code.
	c.litFreq[256]++

	hlit := maxLitlenSyms
	for hlit > 257 && c.litFreq[hlit-1] == 0 {
		hlit--
	}

	hdist := maxOffsetSyms
	for hdist > 1 && c.distFreq[hdist-1] == 0 {
		hdist--
	}

	lit := huffCode{lens: c.litLens[:], codes: c.litCodes[:]}
	dist := huffCode{lens: c.distLens[:], codes: c.distCode[:]}

	lit.build(c.litFreq[:hlit], maxCodeLen, c.scratch)
	dist.build(c.distFreq[:hdist], maxCodeLen, c.scratch)

	// A block with no matches has no distance code at all. Some readers refuse
	// an empty alphabet, so it gets one dummy one-bit codeword.
	if !slices.ContainsFunc(c.distLens[:hdist], func(l uint8) bool { return l != 0 }) {
		c.distLens[0] = 1
		dist.assign(hdist, maxCodeLen, c.scratch)
	}

	extra := 0

	for i := 257; i < hlit; i++ {
		extra += int(c.litFreq[i]) * int(lengthExtra[i-257])
	}

	for i := range hdist {
		extra += int(c.distFreq[i]) * int(distExtra[i])
	}

	header, hclen := c.header(hlit, hdist)
	dynamic := 3 + header + extra + weigh(c.litFreq[:hlit], c.litLens[:hlit]) + weigh(c.distFreq[:hdist], c.distLens[:hdist])
	fixed := 3 + extra + weighFixed(c.litFreq[:hlit], c.distFreq[:hdist])

	// A stored block restarts on a byte boundary and carries a four byte length.
	size := end - start
	stored := 3 + 7 + 32 + 8*size
	if size > 65535 {
		stored = 1 << 30
	}

	switch {
	case stored <= dynamic && stored <= fixed:
		c.w.write(boolBit(final), 1)
		c.w.write(0, 2)
		c.w.align()

		var hdr [4]byte
		binary.LittleEndian.PutUint16(hdr[0:], uint16(size))
		binary.LittleEndian.PutUint16(hdr[2:], ^uint16(size))

		c.w.out = append(c.w.out, hdr[:]...)
		c.w.out = append(c.w.out, src[start:end]...)

	case fixed < dynamic:
		c.w.write(boolBit(final), 1)
		c.w.write(1, 2)
		c.tokensOut(fixedLitCodes[:], fixedLitLens[:], fixedDistCodes[:], fixedDistLens[:])

	default:
		c.w.write(boolBit(final), 1)
		c.w.write(2, 2)
		c.writeHeader(hlit, hdist, hclen)
		c.tokensOut(c.litCodes[:], c.litLens[:], c.distCode[:], c.distLens[:])
	}

	c.tokens = c.tokens[:0]
	clear(c.litFreq[:])
	clear(c.distFreq[:])
}

func weigh(freq []int32, lens []uint8) int {
	n := 0

	for i, f := range freq {
		n += int(f) * int(lens[i])
	}

	return n
}

func weighFixed(litFreq, distFreq []int32) int {
	n := 0

	for i, f := range litFreq {
		n += int(f) * int(fixedLitLens[i])
	}

	for _, f := range distFreq {
		n += int(f) * 5
	}

	return n
}

// header builds the run length coded sequence of code lengths and the precode
// over it, and reports how many bits the two come to.
func (c *Compressor) header(hlit, hdist int) (int, int) {
	lens := c.allLens[:0]
	lens = append(lens, c.litLens[:hlit]...)
	lens = append(lens, c.distLens[:hdist]...)

	c.rle = c.rle[:0]
	clear(c.preFreq[:])

	emit := func(sym, val uint32, n uint) {
		c.rle = append(c.rle, sym|val<<8|uint32(n)<<16)
		c.preFreq[sym]++
	}

	for i := 0; i < len(lens); {
		l := lens[i]

		j := i + 1
		for j < len(lens) && lens[j] == l {
			j++
		}

		run := j - i

		if l == 0 {
			for run >= 11 {
				n := min(run, 138)
				emit(18, uint32(n-11), 7)
				run -= n
			}

			for run >= 3 {
				n := min(run, 10)
				emit(17, uint32(n-3), 3)
				run -= n
			}

			for range run {
				emit(0, 0, 0)
			}
		} else {
			emit(uint32(l), 0, 0)
			run--

			for run >= 3 {
				n := min(run, 6)
				emit(16, uint32(n-3), 2)
				run -= n
			}

			for range run {
				emit(uint32(l), 0, 0)
			}
		}

		i = j
	}

	pre := huffCode{lens: c.preLens[:], codes: c.preCodes[:]}
	pre.build(c.preFreq[:], precodeBits, c.scratch)

	hclen := maxPrecodeSyms
	for hclen > 4 && c.preLens[precodeOrder[hclen-1]] == 0 {
		hclen--
	}

	bits := 5 + 5 + 4 + 3*hclen

	for _, r := range c.rle {
		bits += int(c.preLens[r&0xff]) + int(r>>16)
	}

	return bits, hclen
}

func (c *Compressor) writeHeader(hlit, hdist, hclen int) {
	c.w.write(uint16(hlit-257), 5)
	c.w.write(uint16(hdist-1), 5)
	c.w.write(uint16(hclen-4), 4)

	for i := range hclen {
		c.w.write(uint16(c.preLens[precodeOrder[i]]), 3)
	}

	for _, r := range c.rle {
		sym := r & 0xff
		c.w.write(c.preCodes[sym], uint(c.preLens[sym]))

		if n := uint(r >> 16); n != 0 {
			c.w.write(uint16(r>>8&0xff), n)
		}
	}
}

func (c *Compressor) tokensOut(litCodes []uint16, litLens []uint8, distCodes []uint16, distLens []uint8) {
	for _, t := range c.tokens {
		if t&tokenMatch == 0 {
			c.w.write(litCodes[t], uint(litLens[t]))

			continue
		}

		length, d := tokenParts(t)

		ls := int(lengthSym[length])
		c.w.write(litCodes[257+ls], uint(litLens[257+ls]))

		if n := lengthExtra[ls]; n != 0 {
			c.w.write(uint16(length-int(lengthBase[ls])), uint(n))
		}

		ds := distSym(d)
		c.w.write(distCodes[ds], uint(distLens[ds]))

		if n := distExtra[ds]; n != 0 {
			c.w.write(uint16(d-int(distBase[ds])), uint(n))
		}
	}

	c.w.write(litCodes[256], uint(litLens[256]))
}
