package pngn

import (
	"bufio"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"io"
	"math"
)

// PNG is a decoded animation.
type PNG struct {
	// Image is every frame, composited and the size of the canvas.
	Image []image.Image

	// Delay is one duration per frame, in seconds.
	Delay []float64

	// LoopCount is the repeat count; zero repeats forever.
	LoopCount int
}

// The dispose operations of an fcTL chunk.
const (
	disposeNone = iota
	disposeBackground
	disposePrevious
)

// The blend operations of an fcTL chunk.
const (
	blendSource = iota
	blendOver
)

const fcTLSize = 26

// control is one fcTL chunk.
type control struct {
	width, height int
	x, y          int
	delayNum      uint16
	delayDen      uint16
	dispose       byte
	blend         byte
}

// frame is one fcTL and the data that follows it.
type frame struct {
	ctl   control
	parts [][]byte
}

// DecodeAll reads every frame of an animated PNG. A file with no acTL chunk
// comes back as a single frame.
func DecodeAll(r io.Reader, opts ...*Options) (*PNG, error) {
	data, err := readAll(r)
	if err != nil {
		return nil, err
	}

	var o *Options
	if len(opts) > 0 {
		o = opts[0]
	}

	var d decoder
	d.pixelLimit = o.pixelLimit()

	rotate := o != nil && o.AutoRotate

	if o != nil {
		d.meta = o.Metadata
		d.partial = o.Partial
		d.ignoreCRC = o.IgnoreCRC
	}

	if rotate && d.meta == nil {
		d.meta = new(Metadata)
	}

	a, err := d.decodeAll(data)
	if err != nil || !rotate || len(d.meta.Exif) == 0 {
		return a, err
	}

	x, err := parseExif(d.meta.Exif)
	if err != nil {
		return a, nil
	}

	for i, m := range a.Image {
		a.Image[i] = autoRotate(m, x.Orientation)
	}

	return a, nil
}

func parseACTL(p []byte) (int, int, error) {
	if len(p) != 8 {
		return 0, 0, invalid("acTL length %d", len(p))
	}

	n := binary.BigEndian.Uint32(p)
	if n == 0 || n > 0x7fffffff {
		return 0, 0, invalid("acTL frame count %d", n)
	}

	return int(n), int(binary.BigEndian.Uint32(p[4:])), nil
}

func (d *decoder) parseFCTL(p []byte) (control, error) {
	var c control

	if len(p) != fcTLSize {
		return c, invalid("fcTL length %d", len(p))
	}

	w := binary.BigEndian.Uint32(p[4:])
	h := binary.BigEndian.Uint32(p[8:])
	x := binary.BigEndian.Uint32(p[12:])
	y := binary.BigEndian.Uint32(p[16:])

	if w == 0 || h == 0 || int64(w) > int64(d.width) || int64(h) > int64(d.height) {
		return c, invalid("frame size %dx%d", w, h)
	}

	if int64(x)+int64(w) > int64(d.width) || int64(y)+int64(h) > int64(d.height) {
		return c, invalid("frame at %d,%d runs off the canvas", x, y)
	}

	c.width, c.height = int(w), int(h)
	c.x, c.y = int(x), int(y)
	c.delayNum = binary.BigEndian.Uint16(p[20:])
	c.delayDen = binary.BigEndian.Uint16(p[22:])
	c.dispose, c.blend = p[24], p[25]

	if c.dispose > disposePrevious || c.blend > blendOver {
		return c, invalid("dispose %d blend %d", c.dispose, c.blend)
	}

	return c, nil
}

// animChunk handles the three chunks an animation adds.
func (d *decoder) animChunk(typ uint32, p []byte) error {
	switch typ {
	case chunkacTL:
		if d.stage < dsIHDR || d.stage >= dsIDAT {
			return invalid("acTL out of order")
		}

		n, plays, err := parseACTL(p)
		if err != nil {
			return err
		}

		d.acTL, d.count, d.loops = true, n, plays

	case chunkfcTL:
		if len(p) < 4 || binary.BigEndian.Uint32(p) != d.seq {
			return invalid("fcTL out of sequence")
		}

		d.seq++

		ctl, err := d.parseFCTL(p)
		if err != nil {
			return err
		}

		if d.stage < dsIDAT {
			if len(d.frames) > 0 {
				return invalid("two fcTL chunks before IDAT")
			}

			if ctl.width != d.width || ctl.height != d.height || ctl.x != 0 || ctl.y != 0 {
				return invalid("first frame is not the whole canvas")
			}

			d.firstIs = true
		}

		d.frames = append(d.frames, frame{ctl: ctl})

	case chunkfdAT:
		if len(p) < 4 || binary.BigEndian.Uint32(p) != d.seq {
			return invalid("fdAT out of sequence")
		}

		d.seq++

		if len(d.frames) == 0 || (d.firstIs && len(d.frames) == 1) {
			return invalid("fdAT before any frame")
		}

		f := &d.frames[len(d.frames)-1]
		f.parts = append(f.parts, p[4:])
	}

	return nil
}

func join(parts [][]byte) []byte {
	if len(parts) == 1 {
		return parts[0]
	}

	n := 0
	for _, p := range parts {
		n += len(p)
	}

	out := make([]byte, 0, n)
	for _, p := range parts {
		out = append(out, p...)
	}

	return out
}

func (d *decoder) decodeAll(data []byte) (*PNG, error) {
	d.anim = true

	idat, err := d.walk(data, false, false)
	if err != nil {
		return nil, err
	}

	if !d.sawIDAT {
		return nil, invalid("no IDAT chunk")
	}

	frames, loops, firstIsIDAT := d.frames, d.loops, d.acTL && d.firstIs

	if !d.acTL {
		frames = nil
	} else if d.count != len(frames) {
		return nil, invalid("acTL says %d frames, %d fcTL chunks", d.count, len(frames))
	}

	var src image.Image

	if len(frames) == 0 {
		still, err := d.imageFrom(d.width, d.height, idat)
		if err != nil {
			return nil, err
		}

		return &PNG{Image: []image.Image{still}, Delay: []float64{0}}, nil
	}

	a := &PNG{LoopCount: loops}
	canvas := newCanvas(d.depth, d.width, d.height)

	for i := range frames {
		f := &frames[i]

		if i == 0 && firstIsIDAT {
			src, err = d.imageFrom(d.width, d.height, idat)
		} else {
			if len(f.parts) == 0 {
				return nil, invalid("frame %d has no data", i)
			}

			src, err = d.imageFrom(f.ctl.width, f.ctl.height, join(f.parts))
		}

		if err != nil {
			return nil, err
		}

		r := image.Rect(f.ctl.x, f.ctl.y, f.ctl.x+f.ctl.width, f.ctl.y+f.ctl.height)

		var saved image.Image
		if f.ctl.dispose == disposePrevious {
			saved = cloneRegion(canvas, r)
		}

		composite(canvas, src, r, f.ctl.blend)

		a.Image = append(a.Image, cloneCanvas(canvas))
		a.Delay = append(a.Delay, delaySeconds(f.ctl))

		switch f.ctl.dispose {
		case disposeBackground:
			clearRegion(canvas, r)
		case disposePrevious:
			restoreRegion(canvas, saved, r)
		}
	}

	return a, nil
}

func delaySeconds(c control) float64 {
	den := float64(c.delayDen)
	if c.delayDen == 0 {
		den = 100
	}

	return float64(c.delayNum) / den
}

// imageFrom decodes one frame's data at the given size.
func (d *decoder) imageFrom(w, h int, data []byte) (image.Image, error) {
	sub := *d
	sub.width, sub.height = w, h
	sub.meta, sub.metaOnly = nil, false

	raw, err := sub.inflate(data)
	if err != nil {
		return nil, err
	}

	defer putRaw(raw)

	return sub.render(raw)
}

func newCanvas(depth, w, h int) draw.Image {
	if depth == 16 {
		return image.NewNRGBA64(image.Rect(0, 0, w, h))
	}

	return image.NewNRGBA(image.Rect(0, 0, w, h))
}

func cloneCanvas(m draw.Image) image.Image {
	switch m := m.(type) {
	case *image.NRGBA:
		c := image.NewNRGBA(m.Rect)
		copy(c.Pix, m.Pix)

		return c

	case *image.NRGBA64:
		c := image.NewNRGBA64(m.Rect)
		copy(c.Pix, m.Pix)

		return c
	}

	return m
}

func cloneRegion(m draw.Image, r image.Rectangle) image.Image {
	dst := newCanvas(depthOf(m), r.Dx(), r.Dy())
	draw.Draw(dst, dst.Bounds(), m, r.Min, draw.Src)

	return dst
}

func restoreRegion(m draw.Image, saved image.Image, r image.Rectangle) {
	draw.Draw(m, r, saved, saved.Bounds().Min, draw.Src)
}

func clearRegion(m draw.Image, r image.Rectangle) {
	switch m := m.(type) {
	case *image.NRGBA:
		for y := r.Min.Y; y < r.Max.Y; y++ {
			row := m.Pix[m.PixOffset(r.Min.X, y) : m.PixOffset(r.Max.X-1, y)+4]
			clear(row)
		}

	case *image.NRGBA64:
		for y := r.Min.Y; y < r.Max.Y; y++ {
			row := m.Pix[m.PixOffset(r.Min.X, y) : m.PixOffset(r.Max.X-1, y)+8]
			clear(row)
		}
	}
}

func depthOf(m draw.Image) int {
	if _, ok := m.(*image.NRGBA64); ok {
		return 16
	}

	return 8
}

// over is the specification's alpha composite in integers; full is 255 or 65535.
func over(sc, sa, dc, da, full uint32) (uint32, uint32) {
	a := sa*full + da*(full-sa)
	if a == 0 {
		return 0, 0
	}

	c := (uint64(sc)*uint64(sa)*uint64(full) + uint64(dc)*uint64(da)*uint64(full-sa)) / uint64(a)

	return uint32(c), (a + full/2) / full
}

func composite(dst draw.Image, src image.Image, r image.Rectangle, blend byte) {
	if blend == blendSource {
		draw.Draw(dst, r, src, src.Bounds().Min, draw.Src)

		return
	}

	switch dst := dst.(type) {
	case *image.NRGBA:
		compositeNRGBA(dst, src, r)
	case *image.NRGBA64:
		compositeNRGBA64(dst, src, r)
	}
}

func compositeNRGBA(dst *image.NRGBA, src image.Image, r image.Rectangle) {
	b := src.Bounds()

	for y := range r.Dy() {
		o := dst.PixOffset(r.Min.X, r.Min.Y+y)

		for x := range r.Dx() {
			s := color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			p := dst.Pix[o : o+4 : o+4]

			switch {
			case s.A == 0xff || p[3] == 0:
				p[0], p[1], p[2], p[3] = s.R, s.G, s.B, s.A

			case s.A != 0:
				sa, da := uint32(s.A), uint32(p[3])

				cr, a := over(uint32(s.R), sa, uint32(p[0]), da, 0xff)
				cg, _ := over(uint32(s.G), sa, uint32(p[1]), da, 0xff)
				cb, _ := over(uint32(s.B), sa, uint32(p[2]), da, 0xff)

				p[0], p[1], p[2], p[3] = uint8(cr), uint8(cg), uint8(cb), uint8(a)
			}

			o += 4
		}
	}
}

func compositeNRGBA64(dst *image.NRGBA64, src image.Image, r image.Rectangle) {
	b := src.Bounds()

	for y := range r.Dy() {
		o := dst.PixOffset(r.Min.X, r.Min.Y+y)

		for x := range r.Dx() {
			s := color.NRGBA64Model.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA64)
			p := dst.Pix[o : o+8 : o+8]

			da := uint32(p[6])<<8 | uint32(p[7])

			switch {
			case s.A == 0xffff || da == 0:
				binary.BigEndian.PutUint16(p[0:], s.R)
				binary.BigEndian.PutUint16(p[2:], s.G)
				binary.BigEndian.PutUint16(p[4:], s.B)
				binary.BigEndian.PutUint16(p[6:], s.A)

			case s.A != 0:
				sa := uint32(s.A)

				cr, a := over(uint32(s.R), sa, uint32(p[0])<<8|uint32(p[1]), da, 0xffff)
				cg, _ := over(uint32(s.G), sa, uint32(p[2])<<8|uint32(p[3]), da, 0xffff)
				cb, _ := over(uint32(s.B), sa, uint32(p[4])<<8|uint32(p[5]), da, 0xffff)

				binary.BigEndian.PutUint16(p[0:], uint16(cr))
				binary.BigEndian.PutUint16(p[2:], uint16(cg))
				binary.BigEndian.PutUint16(p[4:], uint16(cb))
				binary.BigEndian.PutUint16(p[6:], uint16(a))
			}

			o += 8
		}
	}
}

// EncodeAll writes an animated PNG, with the first frame as the default image.
func EncodeAll(w io.Writer, a *PNG, opts ...*EncodeOptions) error {
	if a == nil || len(a.Image) == 0 {
		return invalid("no frames")
	}

	if len(a.Delay) != len(a.Image) {
		return invalid("%d delays for %d frames", len(a.Delay), len(a.Image))
	}

	if a.LoopCount < 0 || int64(a.LoopCount) > 0xffffffff {
		return invalid("loop count %d", a.LoopCount)
	}

	var o EncodeOptions
	if len(opts) > 0 && opts[0] != nil {
		o = *opts[0]
	}

	if o.Interlace {
		return unsupported("interlaced animation")
	}

	b := a.Image[0].Bounds()
	for i, m := range a.Image {
		if m.Bounds().Dx() != b.Dx() || m.Bounds().Dy() != b.Dy() {
			return invalid("frame %d is %v, want %v", i, m.Bounds(), b)
		}
	}

	e := encoder{m: a.Image[0], bounds: b, level: o.CompressionLevel, filter: o.Filter, meta: o.Metadata}

	if e.level < NoCompression || e.level > BestCompression {
		return invalid("compression level %d", e.level)
	}

	if e.filter < FilterAdaptive || e.filter > FilterPaeth {
		return invalid("filter method %d", e.filter)
	}

	e.pick()

	if e.palette == nil && e.colorType != ctTrueAlpha && e.colorType != ctGrayAlpha {
		for _, m := range a.Image[1:] {
			if opaque(m) {
				continue
			}

			if e.colorType == ctGray {
				e.colorType = ctGrayAlpha
			} else {
				e.colorType = ctTrueAlpha
			}

			e.cb = colorBits(e.depth, e.colorType)

			break
		}
	}

	return e.writeAll(w, a)
}

func (e *encoder) writeAll(w io.Writer, a *PNG) error {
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

	var actl [8]byte

	binary.BigEndian.PutUint32(actl[0:], uint32(len(a.Image)))
	binary.BigEndian.PutUint32(actl[4:], uint32(a.LoopCount))

	if err := writeChunk(bw, chunkacTL, actl[:]); err != nil {
		return err
	}

	seq := uint32(0)
	full := image.Rect(0, 0, e.bounds.Dx(), e.bounds.Dy())

	for i, m := range a.Image {
		r := full
		if i > 0 {
			r = changed(a.Image[i-1], m)
		}

		if err := writeFCTL(bw, &seq, r, a.Delay[i]); err != nil {
			return err
		}

		sub := e.frameEncoder(m, r)

		if i == 0 {
			if err := sub.writeIDAT(bw); err != nil {
				return err
			}

			continue
		}

		if err := sub.writeFrame(bw, &seq); err != nil {
			return err
		}
	}

	if err := e.writeUnknown(bw, true); err != nil {
		return err
	}

	if err := writeChunk(bw, chunkIEND, nil); err != nil {
		return err
	}

	return bw.Flush()
}

// frameEncoder returns an encoder for the region r of m.
func (e *encoder) frameEncoder(m image.Image, r image.Rectangle) *encoder {
	sub := *e
	sub.meta = nil

	b := m.Bounds()
	sub.bounds = r.Add(b.Min)
	sub.m = m

	if s, ok := m.(interface {
		SubImage(image.Rectangle) image.Image
	}); ok {
		sub.m = s.SubImage(sub.bounds)
	}

	sub.gray, sub.gray16 = nil, nil
	sub.rgba, sub.rgba64 = nil, nil
	sub.nrgba, sub.nrgba64 = nil, nil
	sub.paletted = nil
	sub.bind()

	return &sub
}

func writeFCTL(w io.Writer, seq *uint32, r image.Rectangle, delay float64) error {
	var p [fcTLSize]byte

	num, den := rational(delay)

	binary.BigEndian.PutUint32(p[0:], *seq)
	binary.BigEndian.PutUint32(p[4:], uint32(r.Dx()))
	binary.BigEndian.PutUint32(p[8:], uint32(r.Dy()))
	binary.BigEndian.PutUint32(p[12:], uint32(r.Min.X))
	binary.BigEndian.PutUint32(p[16:], uint32(r.Min.Y))
	binary.BigEndian.PutUint16(p[20:], num)
	binary.BigEndian.PutUint16(p[22:], den)
	p[24], p[25] = disposeNone, blendSource

	*seq++

	return writeChunk(w, chunkfcTL, p[:])
}

// rational splits a delay in seconds into an fcTL numerator and denominator.
func rational(delay float64) (uint16, uint16) {
	if delay <= 0 {
		return 0, 1000
	}

	for _, den := range [...]uint16{1000, 100, 60, 30, 25, 24, 10, 1} {
		n := delay * float64(den)
		if n <= 0xffff && n == math.Trunc(n) {
			return uint16(n), den
		}
	}

	n := min(delay*1000, 0xffff)

	return uint16(n + 0.5), 1000
}

// changed is the smallest rectangle holding every pixel two frames differ in.
func changed(prev, cur image.Image) image.Rectangle {
	pb, cb := prev.Bounds(), cur.Bounds()
	w, h := cb.Dx(), cb.Dy()

	minX, minY := w, h
	maxX, maxY := -1, -1

	for y := range h {
		for x := range w {
			pr, pg, pb2, pa := prev.At(pb.Min.X+x, pb.Min.Y+y).RGBA()
			cr, cg, cb2, ca := cur.At(cb.Min.X+x, cb.Min.Y+y).RGBA()

			if pr == cr && pg == cg && pb2 == cb2 && pa == ca {
				continue
			}

			minX, maxX = min(minX, x), max(maxX, x)
			minY, maxY = min(minY, y), max(maxY, y)
		}
	}

	if maxX < 0 {
		return image.Rect(0, 0, 1, 1)
	}

	return image.Rect(minX, minY, maxX+1, maxY+1)
}

// Animated reports whether r holds an APNG, reading no further than the acTL
// chunk an animation declares before its first frame.
func Animated(r io.Reader) (bool, error) {
	var head [len(signature)]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return false, invalid("bad signature")
	}

	if string(head[:]) != signature {
		return false, invalid("bad signature")
	}

	var hdr [8]byte
	for {
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			return false, nil
		}

		switch binary.BigEndian.Uint32(hdr[4:]) {
		case chunkacTL:
			return true, nil
		case chunkIDAT, chunkIEND:
			return false, nil
		}

		skip := int64(binary.BigEndian.Uint32(hdr[:4])) + 4
		if _, err := io.CopyN(io.Discard, r, skip); err != nil {
			return false, nil
		}
	}
}
