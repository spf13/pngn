package pngn

import (
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"io"
	"sync"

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

	raw, err := d.inflate(idat)
	if err != nil {
		return nil, err
	}

	defer putRaw(raw)

	return d.render(raw)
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
	var parts [][]byte
	var total int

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

			switch {
			case idat == nil && parts == nil:
				idat = payload
			case parts == nil:
				parts = [][]byte{idat, payload}
				total = len(idat) + len(payload)
			default:
				parts = append(parts, payload)
				total += len(payload)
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

	if parts != nil {
		idat = make([]byte, 0, total)
		for _, p := range parts {
			idat = append(idat, p...)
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
func (d *decoder) inflatePartial(buf, idat []byte, size int) ([]byte, error) {
	dec := flate.NewDecompressor()

	raw, err := dec.DecompressZlib(buf[:0], idat, size)
	if err != nil && errors.Is(err, flate.ErrLimit) {
		putRaw(buf)

		return nil, invalid("too much pixel data")
	}

	good := len(raw)
	if c := dec.Clean(); err != nil && c >= 0 && c < good {
		good = c
	}

	n := rowStart(d.cb, d.width, d.height, d.interlace, good)
	raw = raw[:size]

	clear(raw[n:])

	return raw, nil
}

func (d *decoder) inflate(idat []byte) ([]byte, error) {
	size := d.rawSize()
	buf := getRaw(size)

	if d.partial {
		return d.inflatePartial(buf, idat, size)
	}

	raw, err := flate.DecompressZlib(buf[:0], idat, size)
	if err != nil {

		putRaw(buf)

		if errors.Is(err, flate.ErrLimit) {
			return nil, invalid("too much pixel data")
		}

		return nil, invalid("%s", err)
	}

	if len(raw) != size {
		putRaw(buf)

		return nil, invalid("not enough pixel data")
	}

	return raw, nil
}

func (d *decoder) render(raw []byte) (image.Image, error) {
	t := d.newTarget()
	bpp := max(d.bitsPerPixel()/8, 1)

	zero := make([]byte, d.rowBytes(d.width))

	off := 0
	last := 1

	if d.interlace == itAdam7 {
		last = numPasses
	}

	for pass := range last {
		w, h := d.width, d.height
		xOffset, xStep, yOffset, yStep := 0, 1, 0, 1

		if d.interlace == itAdam7 {
			w, h = passSize(pass, d.width, d.height)
			p := passes[pass]
			xOffset, xStep, yOffset, yStep = p.xOffset, p.xStep, p.yOffset, p.yStep
		}

		if w == 0 || h == 0 {
			continue
		}

		rb := d.rowBytes(w)
		prev := zero[:rb]

		for y := range h {
			cur := raw[off+1 : off+1+rb]

			if err := unfilter(raw[off], cur, prev, bpp); err != nil {
				return nil, err
			}

			d.convertRow(t, cur, yOffset+y*yStep, xOffset, xStep, w)

			prev = cur
			off += 1 + rb
		}
	}

	if t.paletted != nil && d.maxIndex >= len(t.paletted.Palette) && d.maxIndex < cap(t.paletted.Palette) {
		t.paletted.Palette = t.paletted.Palette[:d.maxIndex+1]
	}

	return t.img, nil
}
