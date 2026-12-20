package pngn

import (
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"io"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/gen2brain/pngn/flate"
)

const (
	ctGray      = 0
	ctTrueColor = 2
	ctPaletted  = 3
	ctGrayAlpha = 4
	ctTrueAlpha = 6
)

// A cb is a color type and a bit depth together.
const (
	cbInvalid = iota
	cbG1
	cbG2
	cbG4
	cbG8
	cbGA8
	cbTC8
	cbP1
	cbP2
	cbP4
	cbP8
	cbTCA8
	cbG16
	cbGA16
	cbTC16
	cbTCA16
)

func paletted(cb int) bool { return cbP1 <= cb && cb <= cbP8 }

const (
	itNone  = 0
	itAdam7 = 1
)

// Chunk order: IHDR, PLTE, tRNS, a run of IDATs, IEND.
const (
	dsStart = iota
	dsIHDR
	dsPLTE
	dsTRNS
	dsIDAT
	dsPost
	dsIEND
)

type decoder struct {
	width, height int
	depth         int
	colorType     int
	interlace     int
	cb            int
	stage         int
	pixelLimit    int

	palette  color.Palette
	maxIndex int

	useTransparent bool
	transparent    [6]byte

	meta     *Metadata
	metaOnly bool

	partial   bool
	ignoreCRC bool
	sawIDAT   bool

	anim    bool
	frames  []frame
	loops   int
	acTL    bool
	count   int
	firstIs bool
	seq     uint32
}

func (d *decoder) bitsPerPixel() int { return bitsPerPixel(d.cb) }

func (d *decoder) rowBytes(w int) int { return rowBytes(d.cb, w) }

func (d *decoder) rawSize() int {
	return rawSize(d.cb, d.width, d.height, d.interlace)
}

func bitsPerPixel(cb int) int {
	switch cb {
	case cbG1, cbP1:
		return 1
	case cbG2, cbP2:
		return 2
	case cbG4, cbP4:
		return 4
	case cbG8, cbP8:
		return 8
	case cbGA8, cbG16:
		return 16
	case cbTC8:
		return 24
	case cbTCA8, cbGA16:
		return 32
	case cbTC16:
		return 48
	case cbTCA16:
		return 64
	}

	return 0
}

// rowBytes reports the length of one filtered row of w pixels, without the
// leading filter type byte.
func rowBytes(cb, w int) int {
	return (bitsPerPixel(cb)*w + 7) / 8
}

// rawSize reports the length of the whole filtered image data.
func rawSize(cb, width, height, interlace int) int {
	if interlace == itNone {
		return height * (1 + rowBytes(cb, width))
	}

	total := 0

	for pass := range numPasses {
		w, h := passSize(pass, width, height)
		if w == 0 || h == 0 {
			continue
		}

		total += h * (1 + rowBytes(cb, w))
	}

	return total
}

// decodeHeader walks as far as DecodeConfig needs: IHDR, and PLTE and tRNS for
// an indexed image.
func (d *decoder) decodeHeader(data []byte, partial bool) error {
	_, err := d.walk(data, true, partial)

	return err
}

func (d *decoder) decodeMetadata(data []byte) (*Metadata, error) {
	d.meta = new(Metadata)
	d.metaOnly = true

	if _, err := d.walk(data, false, false); err != nil {
		return nil, err
	}

	return d.meta, nil
}

func (d *decoder) decode(data []byte) (image.Image, error) {
	idat, err := d.walk(data, false, false)
	if err != nil {
		return nil, err
	}

	if !d.sawIDAT {
		return nil, invalid("no IDAT chunk")
	}

	return d.pixels(idat)
}

// walk stops at the color model when header is set, and otherwise returns the
// concatenated IDAT payloads.
func (d *decoder) walk(data []byte, header, partial bool) ([]byte, error) {
	if len(data) < len(signature) || string(data[:len(signature)]) != signature {
		if partial && len(data) < len(signature) {
			return nil, errNeedMore
		}

		return nil, invalid("bad signature")
	}

	c := chunkReader{data: data, off: len(signature), prefix: partial, ignoreCRC: d.ignoreCRC, salvage: d.partial && !partial}

	var idat []byte

	for {
		typ, payload, err := c.next()
		if err == io.EOF {
			if header {
				return nil, errNeedMore
			}

			if d.stage != dsIEND && !d.partial {
				return nil, invalid("no IEND chunk")
			}

			break
		}

		if err != nil {
			if c.trunc && d.partial && !header {
				break
			}

			return nil, err
		}

		if d.stage == dsStart && typ != chunkIHDR {
			return nil, invalid("first chunk is %s, not IHDR", name(typ))
		}

		if d.stage == dsIDAT && typ != chunkIDAT {
			d.stage = dsPost
		}

		switch typ {
		case chunkIHDR:
			if d.stage != dsStart {
				return nil, invalid("repeated IHDR")
			}

			if err := d.parseIHDR(payload); err != nil {
				return nil, err
			}

			d.stage = dsIHDR

			if header && !paletted(d.cb) {
				return nil, nil
			}

		case chunkPLTE:
			if d.stage != dsIHDR {
				return nil, invalid("PLTE out of order")
			}

			if err := d.parsePLTE(payload); err != nil {
				return nil, err
			}

			d.stage = dsPLTE

		case chunktRNS:
			if d.stage != dsIHDR && d.stage != dsPLTE {
				return nil, invalid("tRNS out of order")
			}

			if err := d.parseTRNS(payload); err != nil {
				return nil, err
			}

			d.stage = dsTRNS

		case chunkIDAT:
			if d.stage < dsIHDR || d.stage > dsIDAT {
				return nil, invalid("IDAT out of order")
			}

			if paletted(d.cb) && d.palette == nil {
				return nil, invalid("indexed image with no PLTE")
			}

			if header {
				return nil, nil
			}

			if d.metaOnly {
				d.stage = dsIDAT

				continue
			}

			// The payloads are joined where they lie: a payload's capacity
			// runs to the end of data, so each append moves the next one
			// down over the chunk framing already read. data is the
			// decoder's own copy.
			if idat == nil {
				idat = payload
			} else {
				idat = append(idat, payload...)
			}

			d.stage = dsIDAT
			d.sawIDAT = true

		case chunkIEND:
			if len(payload) != 0 && !d.partial {
				return nil, invalid("IEND length %d", len(payload))
			}

			d.stage = dsIEND

		case chunkacTL, chunkfcTL, chunkfdAT:
			if !d.anim {
				if d.meta != nil {
					d.ancillary(typ, payload)
				}

				break
			}

			if err := d.animChunk(typ, payload); err != nil {
				return nil, err
			}

		default:
			if critical(typ) {
				return nil, unsupported("critical chunk %s", name(typ))
			}

			if d.meta != nil {
				d.ancillary(typ, payload)
			}
		}

		if d.stage == dsIEND {
			break
		}
	}

	return idat, nil
}

func (d *decoder) parseIHDR(p []byte) error {
	if len(p) != 13 {
		return invalid("IHDR length %d", len(p))
	}

	w := int64(binary.BigEndian.Uint32(p[0:]))
	h := int64(binary.BigEndian.Uint32(p[4:]))

	if w <= 0 || h <= 0 {
		return invalid("dimensions %dx%d", w, h)
	}

	if w > 0x7fffffff || h > 0x7fffffff {
		return invalid("dimensions %dx%d", w, h)
	}

	if d.pixelLimit >= 0 && w*h > int64(d.pixelLimit) {
		return unsupported("image area %d exceeds the pixel limit %d", w*h, d.pixelLimit)
	}

	d.depth = int(p[8])
	d.colorType = int(p[9])

	if p[10] != 0 {
		return unsupported("compression method %d", p[10])
	}

	if p[11] != 0 {
		return unsupported("filter method %d", p[11])
	}

	if p[12] != itNone && p[12] != itAdam7 {
		return invalid("interlace method %d", p[12])
	}

	d.interlace = int(p[12])
	d.width, d.height = int(w), int(h)
	d.cb = colorBits(d.depth, d.colorType)

	if d.cb == cbInvalid {
		return unsupported("bit depth %d with color type %d", d.depth, d.colorType)
	}

	if n := int64(d.bitsPerPixel())*w + 7; n/8 != int64(int(n/8)) {
		return unsupported("row of %d pixels overflows an int", w)
	}

	return nil
}

func colorBits(depth, colorType int) int {
	switch depth {
	case 1:
		switch colorType {
		case ctGray:
			return cbG1
		case ctPaletted:
			return cbP1
		}
	case 2:
		switch colorType {
		case ctGray:
			return cbG2
		case ctPaletted:
			return cbP2
		}
	case 4:
		switch colorType {
		case ctGray:
			return cbG4
		case ctPaletted:
			return cbP4
		}
	case 8:
		switch colorType {
		case ctGray:
			return cbG8
		case ctTrueColor:
			return cbTC8
		case ctPaletted:
			return cbP8
		case ctGrayAlpha:
			return cbGA8
		case ctTrueAlpha:
			return cbTCA8
		}
	case 16:
		switch colorType {
		case ctGray:
			return cbG16
		case ctTrueColor:
			return cbTC16
		case ctGrayAlpha:
			return cbGA16
		case ctTrueAlpha:
			return cbTCA16
		}
	}

	return cbInvalid
}

func (d *decoder) parsePLTE(p []byte) error {
	np := len(p) / 3

	if len(p)%3 != 0 || np == 0 || np > 256 || np > 1<<uint(d.depth) {
		return invalid("PLTE length %d", len(p))
	}

	switch d.cb {
	case cbP1, cbP2, cbP4, cbP8:
	case cbTC8, cbTCA8, cbTC16, cbTCA16:
		return nil
	default:
		return invalid("PLTE with color type %d", d.colorType)
	}

	pal := make(color.Palette, 256)

	for i := range np {
		pal[i] = color.RGBA{R: p[3*i], G: p[3*i+1], B: p[3*i+2], A: 0xff}
	}

	for i := np; i < 256; i++ {
		pal[i] = color.RGBA{A: 0xff}
	}

	d.palette = pal[:np]

	return nil
}

func (d *decoder) parseTRNS(p []byte) error {
	switch d.cb {
	case cbG1, cbG2, cbG4, cbG8, cbG16:
		if len(p) != 2 {
			return invalid("tRNS length %d for greyscale", len(p))
		}

		copy(d.transparent[:], p)

		switch d.cb {
		case cbG1:
			d.transparent[1] *= 0xff
		case cbG2:
			d.transparent[1] *= 0x55
		case cbG4:
			d.transparent[1] *= 0x11
		}

		d.useTransparent = true

	case cbTC8, cbTC16:
		if len(p) != 6 {
			return invalid("tRNS length %d for truecolor", len(p))
		}

		copy(d.transparent[:], p)
		d.useTransparent = true

	case cbP1, cbP2, cbP4, cbP8:
		if len(p) > 256 {
			return invalid("tRNS length %d for indexed", len(p))
		}

		if d.palette == nil {
			return invalid("tRNS before PLTE")
		}

		if len(d.palette) < len(p) {
			d.palette = d.palette[:len(p)]
		}

		for i, a := range p {
			c := d.palette[i].(color.RGBA)
			d.palette[i] = color.NRGBA{R: c.R, G: c.G, B: c.B, A: a}
		}

	default:
		return invalid("tRNS with color type %d", d.colorType)
	}

	return nil
}

var rawPool sync.Pool

func getRaw(n int) []byte {
	if p, ok := rawPool.Get().(*[]byte); ok && cap(*p) >= n {
		return (*p)[:n]
	}

	return make([]byte, n)
}

func putRaw(b []byte) {
	rawPool.Put(&b)
}

// rowStart is the offset of the row the byte at n falls in.
func rowStart(cb, width, height, interlace, n int) int {
	if interlace == itNone {
		stride := 1 + rowBytes(cb, width)

		return n / stride * stride
	}

	off := 0

	for pass := range numPasses {
		w, h := passSize(pass, width, height)
		if w == 0 || h == 0 {
			continue
		}

		stride := 1 + rowBytes(cb, w)

		size := h * stride
		if n < off+size {
			return off + (n-off)/stride*stride
		}

		off += size
	}

	return off
}

// inflatePartial keeps the whole rows a truncated stream produced from input
// that was really there, and blanks the rest.
func (d *decoder) inflatePartial(buf, idat []byte) ([]byte, error) {
	dec := flate.NewDecompressor()

	raw, err := dec.DecompressZlib(buf[:0], idat, len(buf))
	if err != nil && errors.Is(err, flate.ErrLimit) {
		return nil, invalid("too much pixel data")
	}

	good := len(raw)
	if c := dec.Clean(); err != nil && c >= 0 && c < good {
		good = c
	}

	n := rowStart(d.cb, d.width, d.height, d.interlace, good)
	raw = raw[:len(buf)]

	clear(raw[n:])

	return raw, nil
}

// streamStep is how much output the inflater produces between handing rows
// to be reconstructed, small enough for them to still be in cache.
const streamStep = 64 << 10

// workerMin is the least filtered data worth reconstructing on a second
// goroutine while the first one inflates.
const workerMin = 1 << 20

// decompressStream inflates the image data and hands the rows to be
// reconstructed as it goes. Tests replace it to watch what the decoder asks of
// the inflater.
var decompressStream = flate.DecompressZlibFunc

// pixels inflates the image data and reconstructs it into an image. Rows are
// reconstructed as soon as the inflater is done reading them, on a second
// goroutine when there is a spare processor and enough data.
func (d *decoder) pixels(idat []byte) (image.Image, error) {
	size := d.rawSize()
	buf := getRaw(size)

	defer putRaw(buf)

	r := d.newRows()

	if d.partial {
		raw, err := d.inflatePartial(buf, idat)
		if err != nil {
			return nil, err
		}

		return r.finish(raw)
	}

	type span struct {
		out  []byte
		upto int
	}

	var work chan span
	var done chan struct{}
	var bad atomic.Pointer[error]

	if size >= workerMin && runtime.GOMAXPROCS(0) > 1 {
		work = make(chan span, 16)
		done = make(chan struct{})

		go func() {
			defer close(done)

			for s := range work {
				r.advance(s.out, s.upto)

				// r.err is published through bad, which the inflater checks
				// before it hands over the next span, so a bad row stops the
				// inflate instead of letting it decode the rest of the image.
				// The copy keeps the publisher off the field, which advance
				// writes.
				if r.err != nil {
					err := r.err
					bad.Store(&err)
				}
			}
		}()
	}

	raw, err := decompressStream(buf[:0], idat, size, streamStep, func(out []byte, final bool) error {
		upto := len(out) - flate.WindowSize
		if final {
			upto = len(out)
		}

		if work != nil {
			work <- span{out, upto}

			// The worker may have found the row in that span bad; its error is
			// the one to report, and it ends the inflate here.
			if p := bad.Load(); p != nil {
				return *p
			}

			return nil
		}

		r.advance(out, upto)

		return r.err
	})

	if work != nil {
		close(work)
		<-done
	}

	// A row error ends the inflate, so it is reported before the errors that
	// would have come after it if the whole stream had been decoded.
	if r.err != nil {
		return nil, r.err
	}

	if err != nil {
		if errors.Is(err, flate.ErrLimit) {
			return nil, invalid("too much pixel data")
		}

		return nil, invalid("%s", err)
	}

	if len(raw) != size {
		return nil, invalid("not enough pixel data")
	}

	return r.image(), nil
}

// rows reconstructs the filtered image data a row at a time, in place, and
// writes each row into the image.
type rows struct {
	d    *decoder
	t    *target
	bpp  int
	zero []byte
	last int

	pass, y  int
	w, h, rb int
	xOffset  int
	xStep    int
	yOffset  int
	yStep    int
	off      int
	prev     []byte
	err      error
}

func (d *decoder) newRows() *rows {
	r := &rows{
		d:    d,
		t:    d.newTarget(),
		bpp:  max(d.bitsPerPixel()/8, 1),
		zero: make([]byte, d.rowBytes(d.width)),
		last: 1,
		pass: -1,
	}

	if d.interlace == itAdam7 {
		r.last = numPasses
	}

	r.nextPass()

	return r
}

// nextPass moves to the first row of the next pass that has any pixels.
func (r *rows) nextPass() {
	for r.pass++; r.pass < r.last; r.pass++ {
		r.w, r.h = r.d.width, r.d.height
		r.xOffset, r.xStep, r.yOffset, r.yStep = 0, 1, 0, 1

		if r.d.interlace == itAdam7 {
			r.w, r.h = passSize(r.pass, r.d.width, r.d.height)
			p := passes[r.pass]
			r.xOffset, r.xStep, r.yOffset, r.yStep = p.xOffset, p.xStep, p.yOffset, p.yStep
		}

		if r.w != 0 && r.h != 0 {
			break
		}
	}

	r.y = 0
	r.rb = r.d.rowBytes(r.w)
	r.prev = r.zero[:min(r.rb, len(r.zero))]
}

// advance reconstructs every row that lies wholly before upto in raw. It stops
// for good at the first bad row, recording why in err.
func (r *rows) advance(raw []byte, upto int) {
	for r.err == nil && r.pass < r.last {
		end := r.off + 1 + r.rb
		if end > upto {
			return
		}

		cur := raw[r.off+1 : end]

		if err := unfilter(raw[r.off], cur, r.prev, r.bpp); err != nil {
			r.err = err

			return
		}

		r.d.convertRow(r.t, cur, r.yOffset+r.y*r.yStep, r.xOffset, r.xStep, r.w)

		r.prev = cur
		r.off = end

		if r.y++; r.y == r.h {
			r.nextPass()
		}
	}
}

// image returns the finished image.
func (r *rows) image() image.Image {
	t, d := r.t, r.d

	if t.paletted != nil && d.maxIndex >= len(t.paletted.Palette) && d.maxIndex < cap(t.paletted.Palette) {
		t.paletted.Palette = t.paletted.Palette[:d.maxIndex+1]
	}

	return t.img
}

// finish reconstructs all of raw.
func (r *rows) finish(raw []byte) (image.Image, error) {
	r.advance(raw, len(raw))

	if r.err != nil {
		return nil, r.err
	}

	return r.image(), nil
}
