package flate

import (
	"encoding/binary"
	"slices"
)

const maxOverread = 8

// Decompressor holds the decode tables. Reuse one across streams; it is not
// safe for concurrent use.
type Decompressor struct {
	src   []byte
	pos   int
	bits  uint64
	nbits uint
	zeros int
	clean int

	// fn, when set, is handed the output each time at least step more bytes
	// than it has already seen have been decoded. emitted is how much of the
	// output it has seen; it only grows, and never past len(out).
	fn      func(out []byte) error
	emitted int
	step    int

	litlen  [litlenEnough]uint32
	offset  [offsetEnough]uint32
	precode [precodeEnough]uint32

	lens   [numLitlenSyms + numOffsetSyms]uint8
	count  [maxCodeLen + 1]int
	sorted [numLitlenSyms + numOffsetSyms]uint16
}

// NewDecompressor returns a Decompressor ready to use.
func NewDecompressor() *Decompressor { return new(Decompressor) }

// Clean reports how many bytes of the last output came from input that was
// really there, for a stream that ended early. It is -1 when none was invented.
func (d *Decompressor) Clean() int { return d.clean }

// mark records the output length at the first byte read past the input.
func (d *Decompressor) mark(n int) {
	if d.zeros != 0 && d.clean < 0 {
		d.clean = n
	}
}

func (d *Decompressor) refill() {
	if d.pos+8 <= len(d.src) {
		d.bits |= binary.LittleEndian.Uint64(d.src[d.pos:]) << d.nbits
		d.pos += int(63-d.nbits) >> 3
		d.nbits |= 56

		return
	}

	d.refillSlow()
}

func (d *Decompressor) refillSlow() {
	for d.nbits < 56 {
		var b uint64

		if d.pos < len(d.src) {
			b = uint64(d.src[d.pos])
			d.pos++
		} else {
			d.zeros++
		}

		d.bits |= b << d.nbits
		d.nbits += 8
	}
}

// consumed counts the input bytes used. It is computed in int64 so that a
// source of 1<<28 bytes or more does not wrap pos*8 on a 32-bit int.
func (d *Decompressor) consumed() int {
	return int((int64(d.pos)*8 + int64(d.zeros)*8 - int64(d.nbits) + 7) / 8)
}

// Decompress appends the decompressed form of the raw DEFLATE stream src to
// dst. A limit above zero bounds the output and stops with [ErrLimit]. Whatever
// was decoded is returned even when the error is not nil.
func (d *Decompressor) Decompress(dst, src []byte, limit int) ([]byte, error) {
	d.fn = nil

	return d.decompress(dst, src, limit)
}

// flush hands out to fn and records how much of the output it has seen.
func (d *Decompressor) flush(out []byte) error {
	d.emitted = len(out)

	return d.fn(out)
}

// due reports whether fn is owed output n bytes long. It compares lengths by
// subtraction, which stays in [0, n] because emitted never passes n, so no sum
// can overflow even on a 32-bit int or with step at math.MaxInt, where
// emitted+step would.
func (d *Decompressor) due(n int) bool {
	return d.fn != nil && n-d.emitted >= d.step
}

func (d *Decompressor) decompress(dst, src []byte, limit int) ([]byte, error) {
	d.src = src
	d.pos = 0
	d.bits = 0
	d.nbits = 0
	d.zeros = 0
	d.clean = -1

	out := dst

	for {
		if d.due(len(out)) {
			if err := d.flush(out); err != nil {
				return out, err
			}
		}

		d.refill()
		d.mark(len(out))

		if d.nbits < 3 || d.zeros > maxOverread {
			return out, ErrTruncated
		}

		final := d.bits&1 != 0
		btype := (d.bits >> 1) & 3
		d.bits >>= 3
		d.nbits -= 3

		var err error

		switch btype {
		case 0:
			out, err = d.stored(out, limit)
		case 1:
			out, err = d.block(out, &fixedLitlen, &fixedOffset, limit)
		case 2:
			if err = d.dynamic(); err == nil {
				out, err = d.block(out, &d.litlen, &d.offset, limit)
			}
		default:
			err = ErrCorrupt
		}

		if err != nil {
			return out, err
		}

		if final {
			if d.zeros*8 > int(d.nbits) {
				return out, ErrTruncated
			}

			return out, nil
		}
	}
}

func (d *Decompressor) stored(out []byte, limit int) ([]byte, error) {
	d.bits >>= d.nbits & 7
	d.nbits &^= 7

	if d.nbits < 32 {
		d.refill()
	}

	if d.nbits < 32 {
		return out, ErrTruncated
	}

	n := uint16(d.bits)
	inv := uint16(d.bits >> 16)
	d.bits >>= 32
	d.nbits -= 32

	if n != ^inv {
		return out, ErrCorrupt
	}

	// Give the whole bytes still in the bit buffer back to the input. Only the
	// real ones count; the rest are zeros refill invented past the end.
	held := int(d.nbits) / 8
	if held < d.zeros {
		return out, ErrTruncated
	}

	d.pos -= held - d.zeros
	d.bits = 0
	d.nbits = 0
	d.zeros = 0

	if limit > 0 && len(out)+int(n) > limit {
		return out, ErrLimit
	}

	if d.pos+int(n) > len(d.src) {
		out = append(out, d.src[d.pos:]...)
		d.clean = len(out)

		return out, ErrTruncated
	}

	out = append(out, d.src[d.pos:d.pos+int(n)]...)
	d.pos += int(n)

	return out, nil
}

func (d *Decompressor) dynamic() error {
	if d.nbits < 14 {
		d.refill()
	}

	if d.nbits < 14 {
		return ErrTruncated
	}

	hlit := int(d.bits&0x1f) + 257
	hdist := int((d.bits>>5)&0x1f) + 1
	hclen := int((d.bits>>10)&0xf) + 4
	d.bits >>= 14
	d.nbits -= 14

	var pl [numPrecodeSyms]uint8

	for i := range hclen {
		if d.nbits < 3 {
			d.refill()

			if d.nbits < 3 {
				return ErrTruncated
			}
		}

		pl[precodeOrder[i]] = uint8(d.bits & 7)
		d.bits >>= 3
		d.nbits -= 3
	}

	if err := d.buildTable(d.precode[:], pl[:], precodeBits, kindPrecode); err != nil {
		return err
	}

	n := hlit + hdist
	lens := d.lens[:n]

	for i := 0; i < n; {
		if d.nbits < precodeBits+7 {
			d.refill()

			if d.zeros > maxOverread {
				return ErrTruncated
			}
		}

		e := d.precode[d.bits&precodeMask]
		if entryOp(e) == opInvalid {
			return ErrCorrupt
		}

		d.bits >>= entryBits(e)
		d.nbits -= entryBits(e)

		var rep int
		var val uint8

		switch sym := entryVal(e); {
		case sym < 16:
			lens[i] = uint8(sym)
			i++

			continue

		case sym == 16:
			if i == 0 {
				return ErrCorrupt
			}

			rep = 3 + int(d.bits&3)
			val = lens[i-1]
			d.bits >>= 2
			d.nbits -= 2

		case sym == 17:
			rep = 3 + int(d.bits&7)
			d.bits >>= 3
			d.nbits -= 3

		default:
			rep = 11 + int(d.bits&0x7f)
			d.bits >>= 7
			d.nbits -= 7
		}

		if i+rep > n {
			return ErrCorrupt
		}

		for range rep {
			lens[i] = val
			i++
		}
	}

	if lens[256] == 0 {
		return ErrCorrupt
	}

	if err := d.buildTable(d.litlen[:], lens[:hlit], litlenBits, kindLitlen); err != nil {
		return err
	}

	return d.buildTable(d.offset[:], lens[hlit:], offsetBits, kindOffset)
}

// fastSlack is the most one fast iteration writes, a longest match rounded up
// to a whole sixteen byte block plus three literals.
const fastSlack = maxMatch + 16 + 3

// wordCopyMax is the longest match copied a word at a time; past it the call to
// memmove is cheaper than the loop.
const wordCopyMax = 32

func (d *Decompressor) fast(out []byte, litlen *[litlenEnough]uint32, offset *[offsetEnough]uint32, limit int) ([]byte, bool, error) {
	n := len(out)

	if cap(out)-n < fastSlack {
		out = slices.Grow(out, fastSlack)
	}

	buf := out[:cap(out)]
	end := len(buf) - fastSlack

	if limit > 0 && limit-fastSlack < end {
		end = limit - fastSlack
	}

	// Stop where fn is next due, without emitting step past it, so it keeps
	// seeing step sized pieces. The comparison adds nothing that can overflow:
	// past the due point emitted+step is at or past end anyway.
	if d.fn != nil && d.step < end-d.emitted {
		end = d.emitted + d.step
	}

	// The bit buffer lives in locals for the loop so that it stays in
	// registers, and is written back on every way out. The loop runs only while
	// eight bytes of input remain, so its refill needs no slow path.
	src := d.src
	pos := d.pos
	bits := d.bits
	nbits := d.nbits

	if pos+8 > len(src) {
		return buf[:n], false, nil
	}

	if fastAsm {
		var status int

		n, pos, bits, nbits, status = inflateFastKernel(buf, n, end, src, pos, bits, nbits, litlen, offset)
		d.pos, d.bits, d.nbits = pos, bits, nbits

		switch status {
		case 1:
			return buf[:n], true, nil
		case 2:
			return buf[:n], false, ErrCorrupt
		}

		return buf[:n], false, nil
	}

	bits |= binary.LittleEndian.Uint64(src[pos:]) << (nbits & 63)
	pos += int(63-nbits) >> 3
	nbits |= 56

	e := litlen[bits&litlenMask]

	for n <= end && pos+8 <= len(src) {
		nb := entryBits(e)

		if entryOp(e) == opSubtable {
			sub := (bits >> litlenBits) & (1<<entryExtra(e) - 1)
			e = litlen[entryVal(e)+uint32(sub)]
			nb = litlenBits + entryBits(e)
		}

		bits >>= nb & 63
		nbits -= nb

		switch entryOp(e) {
		case opLiteral:
			lit := byte(entryVal(e))
			e = litlen[bits&litlenMask]

			if entryOp(e) == opLiteral {
				buf[n] = lit
				n++
				lit = byte(entryVal(e))
				bits >>= entryBits(e) & 63
				nbits -= entryBits(e)
				e = litlen[bits&litlenMask]

				if entryOp(e) == opLiteral {
					buf[n] = lit
					n++
					lit = byte(entryVal(e))
					bits >>= entryBits(e) & 63
					nbits -= entryBits(e)
					e = litlen[bits&litlenMask]
				}
			}

			bits |= binary.LittleEndian.Uint64(src[pos:]) << (nbits & 63)
			pos += int(63-nbits) >> 3
			nbits |= 56

			buf[n] = lit
			n++

			continue

		case opEOB:
			d.pos, d.bits, d.nbits = pos, bits, nbits

			return buf[:n], true, nil

		case opBase:

		default:
			return buf[:n], false, ErrCorrupt
		}

		length := int(entryVal(e))

		if x := entryExtra(e); x != 0 {
			length += int(bits & (1<<x - 1))
			bits >>= x & 63
			nbits -= x
		}

		de := offset[bits&offsetMask]
		nb = entryBits(de)

		if entryOp(de) == opSubtable {
			sub := (bits >> offsetBits) & (1<<entryExtra(de) - 1)
			de = offset[entryVal(de)+uint32(sub)]
			nb = offsetBits + entryBits(de)
		}

		bits >>= nb & 63
		nbits -= nb

		if entryOp(de) != opBase {
			return buf[:n], false, ErrCorrupt
		}

		dist := int(entryVal(de))

		if x := entryExtra(de); x != 0 {
			dist += int(bits & (1<<x - 1))
			bits >>= x & 63
			nbits -= x
		}

		if dist > n {
			return buf[:n], false, ErrCorrupt
		}

		bits |= binary.LittleEndian.Uint64(src[pos:]) << (nbits & 63)
		pos += int(63-nbits) >> 3
		nbits |= 56

		e = litlen[bits&litlenMask]

		if dist >= 8 && length <= wordCopyMax {
			for i := 0; i < length; i += 8 {
				binary.LittleEndian.PutUint64(buf[n+i:], binary.LittleEndian.Uint64(buf[n+i-dist:]))
			}
		} else {
			for i := 0; i < length; {
				i += copy(buf[n+i:n+length], buf[n-dist:n+i])
			}
		}

		n += length
	}

	d.pos, d.bits, d.nbits = pos, bits, nbits

	return buf[:n], false, nil
}

func (d *Decompressor) block(out []byte, litlen *[litlenEnough]uint32, offset *[offsetEnough]uint32, limit int) ([]byte, error) {
	for {
		if d.due(len(out)) {
			if err := d.flush(out); err != nil {
				return out, err
			}
		}

		if d.pos+8 <= len(d.src) && (limit <= 0 || len(out)+fastSlack <= limit) {
			var done bool
			var err error

			if out, done, err = d.fast(out, litlen, offset, limit); done || err != nil {
				return out, err
			}
		}

		if d.nbits < maxCodeLen {
			d.refill()
			d.mark(len(out))

			if d.zeros > maxOverread {
				return out, ErrTruncated
			}
		}

		e := litlen[d.bits&litlenMask]
		nb := entryBits(e)

		if entryOp(e) == opSubtable {
			sub := (d.bits >> litlenBits) & (1<<entryExtra(e) - 1)
			e = litlen[entryVal(e)+uint32(sub)]
			nb = litlenBits + entryBits(e)
		}

		d.bits >>= nb
		d.nbits -= nb

		switch entryOp(e) {
		case opLiteral:
			if limit > 0 && len(out) >= limit {
				return out, ErrLimit
			}

			out = append(out, byte(entryVal(e)))

			continue

		case opEOB:
			return out, nil

		case opBase:

		default:
			return out, ErrCorrupt
		}

		length := int(entryVal(e))

		if d.nbits < maxCodeLen+18 {
			d.refill()
			d.mark(len(out))

			if d.zeros > maxOverread {
				return out, ErrTruncated
			}
		}

		if x := entryExtra(e); x != 0 {
			length += int(d.bits & (1<<x - 1))
			d.bits >>= x
			d.nbits -= x
		}

		de := offset[d.bits&offsetMask]
		nb = entryBits(de)

		if entryOp(de) == opSubtable {
			sub := (d.bits >> offsetBits) & (1<<entryExtra(de) - 1)
			de = offset[entryVal(de)+uint32(sub)]
			nb = offsetBits + entryBits(de)
		}

		d.bits >>= nb
		d.nbits -= nb

		if entryOp(de) != opBase {
			return out, ErrCorrupt
		}

		dist := int(entryVal(de))

		if x := entryExtra(de); x != 0 {
			dist += int(d.bits & (1<<x - 1))
			d.bits >>= x
			d.nbits -= x
		}

		if dist > len(out) {
			return out, ErrCorrupt
		}

		if limit > 0 && len(out)+length > limit {
			return out, ErrLimit
		}

		out = appendMatch(out, dist, length)
	}
}

func appendMatch(out []byte, dist, length int) []byte {
	n := len(out)

	if n+length > cap(out) {
		out = slices.Grow(out, length)
	}

	out = out[:n+length]

	// The source grows as the destination is written, so a match that overlaps
	// itself doubles rather than being copied a byte at a time.
	for i := 0; i < length; {
		i += copy(out[n+i:n+length], out[n-dist:n+i])
	}

	return out
}
