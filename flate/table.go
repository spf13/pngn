package flate

const (
	maxCodeLen = 15

	numLitlenSyms  = 288
	numOffsetSyms  = 32
	numPrecodeSyms = 19

	precodeBits = 7
	litlenBits  = 11
	offsetBits  = 8

	precodeMask = 1<<precodeBits - 1
	litlenMask  = 1<<litlenBits - 1
	offsetMask  = 1<<offsetBits - 1

	precodeEnough = 128
	litlenEnough  = 2342
	offsetEnough  = 402
)

const (
	kindPrecode = iota
	kindLitlen
	kindOffset
)

// entry: bits 0..7 codeword length, 8..11 extra bits, 12..15 op, 16..31 value.
const (
	opLiteral = iota
	opEOB
	opBase
	opSubtable
	opInvalid
)

func mkEntry(op, extra, val, bits int) uint32 {
	return uint32(bits) | uint32(extra)<<8 | uint32(op)<<12 | uint32(val)<<16
}

func entryBits(e uint32) uint  { return uint(e) & 0xff }
func entryExtra(e uint32) uint { return uint(e>>8) & 0xf }
func entryOp(e uint32) uint32  { return (e >> 12) & 0xf }
func entryVal(e uint32) uint32 { return e >> 16 }

func makeEntry(kind, sym, bits int) uint32 {
	switch kind {
	case kindPrecode:
		return mkEntry(opLiteral, 0, sym, bits)

	case kindLitlen:
		switch {
		case sym < 256:
			return mkEntry(opLiteral, 0, sym, bits)
		case sym == 256:
			return mkEntry(opEOB, 0, 0, bits)
		case sym < 286:
			i := sym - 257

			return mkEntry(opBase, int(lengthExtra[i]), int(lengthBase[i]), bits)
		}

		return mkEntry(opInvalid, 0, 0, bits)

	default:
		if sym < 30 {
			return mkEntry(opBase, int(distExtra[sym]), int(distBase[sym]), bits)
		}

		return mkEntry(opInvalid, 0, 0, bits)
	}
}

func (d *Decompressor) buildTable(table []uint32, lens []uint8, rootBits, kind int) error {
	count := &d.count
	clear(count[:])

	for _, l := range lens {
		count[l]++
	}

	maxLen := 0

	for l := maxCodeLen; l >= 1; l-- {
		if count[l] != 0 {
			maxLen = l

			break
		}
	}

	root := table[:1<<rootBits]

	if maxLen == 0 {
		fill(root, mkEntry(opInvalid, 0, 0, 1))

		return nil
	}

	minLen := 1

	for l := 1; l <= maxCodeLen; l++ {
		if count[l] != 0 {
			minLen = l

			break
		}
	}

	left := 1

	for l := 1; l <= maxCodeLen; l++ {
		left <<= 1
		left -= count[l]

		if left < 0 {
			return ErrCorrupt
		}
	}

	if left > 0 {
		if kind == kindPrecode || maxLen != 1 {
			return ErrCorrupt
		}

		fill(root, mkEntry(opInvalid, 0, 0, 1))
	}

	var offs [maxCodeLen + 2]int

	total := 0

	for l := 1; l <= maxCodeLen; l++ {
		offs[l] = total
		total += count[l]
	}

	sorted := d.sorted[:total]

	for sym, l := range lens {
		if l != 0 {
			sorted[offs[l]] = uint16(sym)
			offs[l]++
		}
	}

	huff := 0
	sym := 0
	l := minLen
	next := 0
	curr := rootBits
	drop := 0
	low := -1
	used := 1 << rootBits
	mask := used - 1

	for {
		e := makeEntry(kind, int(sorted[sym]), l-drop)

		incr := 1 << (l - drop)
		span := 1 << curr

		for f := span; f != 0; {
			f -= incr
			table[next+(huff>>drop)+f] = e
		}

		bit := 1 << (l - 1)
		for huff&bit != 0 {
			bit >>= 1
		}

		if bit != 0 {
			huff = huff&(bit-1) + bit
		} else {
			huff = 0
		}

		sym++
		count[l]--

		if count[l] == 0 {
			if l == maxLen {
				break
			}

			l = int(lens[sorted[sym]])
		}

		if l > rootBits && huff&mask != low {
			if drop == 0 {
				drop = rootBits
			}

			next += span
			curr = l - drop
			rest := 1 << curr

			for curr+drop < maxLen {
				rest -= count[curr+drop]
				if rest <= 0 {
					break
				}

				curr++
				rest <<= 1
			}

			used += 1 << curr
			if used > len(table) {
				return ErrCorrupt
			}

			low = huff & mask
			table[low] = mkEntry(opSubtable, curr, next, rootBits)
		}
	}

	return nil
}

func fill(t []uint32, e uint32) {
	for i := range t {
		t[i] = e
	}
}
