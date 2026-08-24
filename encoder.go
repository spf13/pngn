package pngn

import (
	"bufio"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"io"

	"github.com/gen2brain/pngn/flate"
)

// CompressionLevel is the DEFLATE level an image is written at.
type CompressionLevel int

const (
	DefaultCompression CompressionLevel = 0
	NoCompression      CompressionLevel = -1
	BestSpeed          CompressionLevel = 1
	BestCompression    CompressionLevel = 9
)

// FilterMethod selects how each row is filtered before compression.
type FilterMethod int

const (
	// FilterAdaptive picks the filter with the smallest sum of absolute
	// deviations, per row. It is what libpng and image/png do.
	FilterAdaptive FilterMethod = iota
	FilterNone
	FilterSub
	FilterUp
	FilterAverage
	FilterPaeth
)

// idatSize is the largest IDAT chunk written.
const idatSize = 1 << 16

// EncodeOptions specifies encoding parameters.
type EncodeOptions struct {
	// CompressionLevel is 1 to 9, [NoCompression], or zero for
	// [DefaultCompression].
	CompressionLevel CompressionLevel

	// Filter selects the row filter. The zero value is [FilterAdaptive].
	Filter FilterMethod

	// Interlace writes the image in seven Adam7 passes.
	Interlace bool

	// Metadata is the ancillary chunks to write.
	Metadata *Metadata
}

type encoder struct {
	m         image.Image
	cb        int
	depth     int
	colorType int
	interlace int
	level     CompressionLevel
	filter    FilterMethod

	palette color.Palette
	bounds  image.Rectangle
	meta    *Metadata

	// Fast paths for the concrete image types, nil when the generic one is used.
	gray     *image.Gray
	gray16   *image.Gray16
	rgba     *image.RGBA
	rgba64   *image.RGBA64
	nrgba    *image.NRGBA
	nrgba64  *image.NRGBA64
	paletted image.PalettedImage
}

// Encode writes m to w in PNG format.
func Encode(w io.Writer, m image.Image, opts ...*EncodeOptions) error {
	b := m.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 || int64(b.Dx()) >= 1<<32 || int64(b.Dy()) >= 1<<32 {
		return invalid("image size %dx%d", b.Dx(), b.Dy())
	}

	e := encoder{m: m, bounds: b}

	if len(opts) > 0 && opts[0] != nil {
		o := opts[0]
		e.level = o.CompressionLevel
		e.filter = o.Filter

		e.meta = o.Metadata

		if o.Interlace {
			e.interlace = itAdam7
		}
	}

	if e.level < NoCompression || e.level > BestCompression {
		return invalid("compression level %d", e.level)
	}

	if e.filter < FilterAdaptive || e.filter > FilterPaeth {
		return invalid("filter method %d", e.filter)
	}

	e.pick()

	return e.write(w)
}

// pick chooses the PNG color type and bit depth, the same way image/png does,
// so that a decode and re-encode keeps the image's type.
func (e *encoder) pick() {
	if pm, ok := e.m.(image.PalettedImage); ok {
		if pal, ok := pm.ColorModel().(color.Palette); ok && len(pal) > 0 && len(pal) <= 256 {
			e.paletted = pm
			e.palette = pal
			e.colorType = ctPaletted

			switch {
			case len(pal) <= 2:
				e.depth = 1
			case len(pal) <= 4:
				e.depth = 2
			case len(pal) <= 16:
				e.depth = 4
			default:
				e.depth = 8
			}

			e.cb = colorBits(e.depth, e.colorType)

			return
		}
	}

	switch e.m.ColorModel() {
	case color.GrayModel:
		e.colorType, e.depth = ctGray, 8
	case color.Gray16Model:
		e.colorType, e.depth = ctGray, 16
	case color.RGBAModel, color.NRGBAModel, color.AlphaModel:
		e.depth = 8
		if opaque(e.m) {
			e.colorType = ctTrueColor
		} else {
			e.colorType = ctTrueAlpha
		}
	default:
		e.depth = 16
		if opaque(e.m) {
			e.colorType = ctTrueColor
		} else {
			e.colorType = ctTrueAlpha
		}
	}

	e.cb = colorBits(e.depth, e.colorType)

	e.bind()
}

type opaquer interface {
	Opaque() bool
}

func opaque(m image.Image) bool {
	if o, ok := m.(opaquer); ok {
		return o.Opaque()
	}

	b := m.Bounds()

	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, a := m.At(x, y).RGBA(); a != 0xffff {
				return false
			}
		}
	}

	return true
}

func (e *encoder) write(w io.Writer) error {
	bw := bufio.NewWriterSize(w, idatSize+12)

	if _, err := io.WriteString(bw, signature); err != nil {
		return err
	}

	if err := e.writeIHDR(bw); err != nil {
		return err
	}

	if err := e.writeBeforePLTE(bw); err != nil {
		return err
	}

	if e.palette != nil {
		if err := e.writePLTE(bw); err != nil {
			return err
		}
	}

	if err := e.writeBeforeIDAT(bw); err != nil {
		return err
	}

	if err := e.writeIDAT(bw); err != nil {
		return err
	}

	if err := e.writeUnknown(bw, true); err != nil {
		return err
	}

	if err := writeChunk(bw, chunkIEND, nil); err != nil {
		return err
	}

	return bw.Flush()
}

func writeChunk(w io.Writer, typ uint32, data []byte) error {
	var hdr [8]byte

	binary.BigEndian.PutUint32(hdr[0:], uint32(len(data)))
	binary.BigEndian.PutUint32(hdr[4:], typ)

	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}

	if _, err := w.Write(data); err != nil {
		return err
	}

	sum := crc32.Update(crc32.ChecksumIEEE(hdr[4:8]), crc32.IEEETable, data)

	var tail [4]byte
	binary.BigEndian.PutUint32(tail[:], sum)

	_, err := w.Write(tail[:])

	return err
}

func (e *encoder) writeIHDR(w io.Writer) error {
	var p [13]byte

	binary.BigEndian.PutUint32(p[0:], uint32(e.bounds.Dx()))
	binary.BigEndian.PutUint32(p[4:], uint32(e.bounds.Dy()))
	p[8] = byte(e.depth)
	p[9] = byte(e.colorType)
	p[12] = byte(e.interlace)

	return writeChunk(w, chunkIHDR, p[:])
}

func (e *encoder) writePLTE(w io.Writer) error {
	var rgb [3 * 256]byte
	var alpha [256]byte

	last := -1

	for i, c := range e.palette {
		n := color.NRGBAModel.Convert(c).(color.NRGBA)
		rgb[3*i], rgb[3*i+1], rgb[3*i+2] = n.R, n.G, n.B
		alpha[i] = n.A

		if n.A != 0xff {
			last = i
		}
	}

	if err := writeChunk(w, chunkPLTE, rgb[:3*len(e.palette)]); err != nil {
		return err
	}

	if last < 0 {
		return nil
	}

	return writeChunk(w, chunktRNS, alpha[:last+1])
}

func (e *encoder) zlibLevel() int {
	switch e.level {
	case DefaultCompression:
		return 6
	case NoCompression:
		return 0
	}

	return int(e.level)
}

// bind points the fast paths at the image when its type has one.
func (e *encoder) bind() {
	switch m := e.m.(type) {
	case *image.Gray:
		e.gray = m
	case *image.Gray16:
		e.gray16 = m
	case *image.RGBA:
		e.rgba = m
	case *image.RGBA64:
		e.rgba64 = m
	case *image.NRGBA:
		e.nrgba = m
	case *image.NRGBA64:
		e.nrgba64 = m
	case image.PalettedImage:
		e.paletted = m
	}
}

func (e *encoder) writeIDAT(w io.Writer) error {
	return e.writeFrame(w, nil)
}

// writeFrame writes the image as IDAT chunks, or as fdAT chunks when seq is
// not nil.
func (e *encoder) writeFrame(w io.Writer, seq *uint32) error {
	size := rawSize(e.cb, e.bounds.Dx(), e.bounds.Dy(), e.interlace)
	raw := getRaw(size)

	defer putRaw(raw)

	e.fill(raw)

	data, err := flate.CompressZlib(getRaw(size/3 + 128)[:0], raw, e.zlibLevel())
	if err != nil {
		return err
	}

	defer putRaw(data)

	if seq == nil {
		for p := data; len(p) > 0; {
			n := min(len(p), idatSize)

			if err := writeChunk(w, chunkIDAT, p[:n]); err != nil {
				return err
			}

			p = p[n:]
		}

		return nil
	}

	buf := getRaw(idatSize)

	defer putRaw(buf)

	for p := data; len(p) > 0; {
		n := min(len(p), idatSize-4)

		binary.BigEndian.PutUint32(buf, *seq)
		copy(buf[4:], p[:n])
		*seq++

		if err := writeChunk(w, chunkfdAT, buf[:4+n]); err != nil {
			return err
		}

		p = p[n:]
	}

	return nil
}

// fill writes the filter type and the filtered bytes of every row.
func (e *encoder) fill(raw []byte) {
	bpp := max(bitsPerPixel(e.cb)/8, 1)
	stride := rowBytes(e.cb, e.bounds.Dx())

	cur := make([]byte, stride)
	prev := make([]byte, stride)

	// Filtering an index is arithmetic on a number that names a color, which
	// costs more than it saves, and a stored stream is not helped by it either.
	method := e.filter
	if method == FilterAdaptive && (e.palette != nil || e.level == NoCompression) {
		method = FilterNone
	}

	off := 0
	last := 1

	if e.interlace == itAdam7 {
		last = numPasses
	}

	for pass := range last {
		w, h := e.bounds.Dx(), e.bounds.Dy()
		xOffset, xStep, yOffset, yStep := 0, 1, 0, 1

		if e.interlace == itAdam7 {
			w, h = passSize(pass, e.bounds.Dx(), e.bounds.Dy())
			p := passes[pass]
			xOffset, xStep, yOffset, yStep = p.xOffset, p.xStep, p.yOffset, p.yStep
		}

		if w == 0 || h == 0 {
			continue
		}

		n := rowBytes(e.cb, w)
		clear(prev[:n])

		for y := range h {
			c, p := cur[:n], prev[:n]
			e.row(c, yOffset+y*yStep, xOffset, xStep, w)

			ft := chooseFilter(method, c, p, bpp)
			raw[off] = ft
			applyFilter(raw[off+1:off+1+n], c, p, bpp, ft)

			cur, prev = prev, cur
			off += 1 + n
		}
	}
}
