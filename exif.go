package pngn

import (
	"encoding/binary"
	"image"
	"image/draw"
	"io"
)

// Exif is the metadata an eXIf chunk carries. An absent tag stays zero.
type Exif struct {
	// Orientation is 1 to 8; 1 is upright.
	Orientation int

	// Width and Height are what the EXIF tags claim, not the IHDR.
	Width, Height int

	Make     string
	Model    string
	Software string

	// DateTime and DateTimeOriginal are "YYYY:MM:DD HH:MM:SS".
	DateTime         string
	DateTimeOriginal string

	// ExposureTime is in seconds and FocalLength in millimetres.
	ExposureTime float64
	FNumber      float64
	ISOSpeed     int
	FocalLength  float64
	Flash        int

	// GPSLatitude and GPSLongitude are decimal degrees, GPSAltitude metres.
	GPSLatitude  float64
	GPSLongitude float64
	GPSAltitude  float64

	Copyright string
	Artist    string
}

const (
	tagImageWidth       = 0x0100
	tagImageLength      = 0x0101
	tagMake             = 0x010f
	tagModel            = 0x0110
	tagOrientation      = 0x0112
	tagSoftware         = 0x0131
	tagDateTime         = 0x0132
	tagArtist           = 0x013b
	tagCopyright        = 0x8298
	tagExifIFD          = 0x8769
	tagGPSIFD           = 0x8825
	tagExposureTime     = 0x829a
	tagFNumber          = 0x829d
	tagISOSpeed         = 0x8827
	tagDateTimeOriginal = 0x9003
	tagFlash            = 0x9209
	tagFocalLength      = 0x920a

	tagGPSLatitudeRef  = 0x0001
	tagGPSLatitude     = 0x0002
	tagGPSLongitudeRef = 0x0003
	tagGPSLongitude    = 0x0004
	tagGPSAltitudeRef  = 0x0005
	tagGPSAltitude     = 0x0006
)

const (
	typeByte      = 1
	typeASCII     = 2
	typeShort     = 3
	typeLong      = 4
	typeRational  = 5
	typeSByte     = 6
	typeUndefined = 7
	typeSShort    = 8
	typeSLong     = 9
	typeSRational = 10
	typeFloat     = 11
	typeDouble    = 12
)

var typeSize = [13]int{0, 1, 1, 2, 4, 8, 1, 1, 2, 4, 8, 4, 8}

type tiff struct {
	p  []byte
	be bool
}

func (t *tiff) u16(off int) uint16 {
	if off < 0 || off+2 > len(t.p) {
		return 0
	}

	if t.be {
		return binary.BigEndian.Uint16(t.p[off:])
	}

	return binary.LittleEndian.Uint16(t.p[off:])
}

func (t *tiff) u32(off int) uint32 {
	if off < 0 || off+4 > len(t.p) {
		return 0
	}

	if t.be {
		return binary.BigEndian.Uint32(t.p[off:])
	}

	return binary.LittleEndian.Uint32(t.p[off:])
}

func (t *tiff) str(off, n int) string {
	if off < 0 || n < 0 || off+n > len(t.p) {
		return ""
	}

	s := t.p[off : off+n]
	for i, b := range s {
		if b == 0 {
			return string(s[:i])
		}
	}

	return string(s)
}

// entry is one IFD field, already located in the file.
type entry struct {
	tag    uint16
	format uint16
	count  int
	value  int
}

func (t *tiff) rational(e entry) float64 {
	if e.format != typeRational && e.format != typeSRational {
		return float64(t.integer(e))
	}

	den := t.u32(e.value + 4)
	if den == 0 {
		return 0
	}

	if e.format == typeSRational {
		return float64(int32(t.u32(e.value))) / float64(int32(den))
	}

	return float64(t.u32(e.value)) / float64(den)
}

func (t *tiff) integer(e entry) int {
	switch e.format {
	case typeByte, typeSByte, typeUndefined:
		if e.value < len(t.p) {
			return int(t.p[e.value])
		}
	case typeShort:
		return int(t.u16(e.value))
	case typeSShort:
		return int(int16(t.u16(e.value)))
	case typeLong:
		return int(t.u32(e.value))
	case typeSLong:
		return int(int32(t.u32(e.value)))
	}

	return 0
}

// degrees converts a three rational GPS coordinate to decimal degrees.
func (t *tiff) degrees(e entry) float64 {
	if e.format != typeRational || e.count < 3 {
		return 0
	}

	var v [3]float64

	for i := range v {
		den := t.u32(e.value + 8*i + 4)
		if den == 0 {
			return 0
		}

		v[i] = float64(t.u32(e.value+8*i)) / float64(den)
	}

	return v[0] + v[1]/60 + v[2]/3600
}

const maxIFDEntries = 4096

// walkIFD calls fn for every entry of the IFD at off.
func (t *tiff) walkIFD(off int, fn func(entry)) {
	if off < 8 || off+2 > len(t.p) {
		return
	}

	n := int(t.u16(off))
	if n > maxIFDEntries || off+2+12*n > len(t.p) {
		return
	}

	for i := range n {
		q := off + 2 + 12*i

		e := entry{tag: t.u16(q), format: t.u16(q + 2), count: int(t.u32(q + 4))}
		if e.format == 0 || int(e.format) >= len(typeSize) || e.count < 0 || e.count > len(t.p) {
			continue
		}

		size := typeSize[e.format] * e.count

		e.value = q + 8
		if size > 4 {
			e.value = int(t.u32(q + 8))
			if e.value < 0 || e.value+size > len(t.p) {
				continue
			}
		}

		fn(e)
	}
}

func first(s string) byte {
	if s == "" {
		return 0
	}

	return s[0]
}

func parseExif(p []byte) (*Exif, error) {
	if len(p) < 8 {
		return nil, invalid("eXIf too short")
	}

	t := &tiff{p: p}

	switch {
	case p[0] == 'I' && p[1] == 'I':
	case p[0] == 'M' && p[1] == 'M':
		t.be = true
	default:
		return nil, invalid("eXIf byte order %q", p[:2])
	}

	if t.u16(2) != 42 {
		return nil, invalid("eXIf magic %d", t.u16(2))
	}

	e := new(Exif)

	var sub, gps int

	t.walkIFD(int(t.u32(4)), func(f entry) {
		switch f.tag {
		case tagOrientation:
			e.Orientation = t.integer(f)
		case tagImageWidth:
			e.Width = t.integer(f)
		case tagImageLength:
			e.Height = t.integer(f)
		case tagMake:
			e.Make = t.str(f.value, f.count)
		case tagModel:
			e.Model = t.str(f.value, f.count)
		case tagSoftware:
			e.Software = t.str(f.value, f.count)
		case tagDateTime:
			e.DateTime = t.str(f.value, f.count)
		case tagArtist:
			e.Artist = t.str(f.value, f.count)
		case tagCopyright:
			e.Copyright = t.str(f.value, f.count)
		case tagExifIFD:
			sub = t.integer(f)
		case tagGPSIFD:
			gps = t.integer(f)
		}
	})

	t.walkIFD(sub, func(f entry) {
		switch f.tag {
		case tagExposureTime:
			e.ExposureTime = t.rational(f)
		case tagFNumber:
			e.FNumber = t.rational(f)
		case tagISOSpeed:
			e.ISOSpeed = t.integer(f)
		case tagDateTimeOriginal:
			e.DateTimeOriginal = t.str(f.value, f.count)
		case tagFlash:
			e.Flash = t.integer(f)
		case tagFocalLength:
			e.FocalLength = t.rational(f)
		}
	})

	var latRef, lonRef, altRef byte

	t.walkIFD(gps, func(f entry) {
		switch f.tag {
		case tagGPSLatitudeRef:
			latRef = first(t.str(f.value, f.count))
		case tagGPSLatitude:
			e.GPSLatitude = t.degrees(f)
		case tagGPSLongitudeRef:
			lonRef = first(t.str(f.value, f.count))
		case tagGPSLongitude:
			e.GPSLongitude = t.degrees(f)
		case tagGPSAltitudeRef:
			altRef = byte(t.integer(f))
		case tagGPSAltitude:
			e.GPSAltitude = t.rational(f)
		}
	})

	if latRef == 'S' {
		e.GPSLatitude = -e.GPSLatitude
	}

	if lonRef == 'W' {
		e.GPSLongitude = -e.GPSLongitude
	}

	if altRef == 1 {
		e.GPSAltitude = -e.GPSAltitude
	}

	return e, nil
}

// DecodeExif reads the eXIf chunk of a PNG and parses it.
func DecodeExif(r io.Reader) (*Exif, error) {
	p, err := RawExif(r)
	if err != nil {
		return nil, err
	}

	return parseExif(p)
}

// RawExif returns the eXIf payload verbatim, for [EncodeOptions].
func RawExif(r io.Reader) ([]byte, error) {
	m, err := DecodeMetadata(r)
	if err != nil {
		return nil, err
	}

	if len(m.Exif) == 0 {
		return nil, unsupported("no eXIf chunk")
	}

	return m.Exif, nil
}

func newLike(m image.Image, r image.Rectangle) draw.Image {
	switch m := m.(type) {
	case *image.Gray:
		return image.NewGray(r)
	case *image.Gray16:
		return image.NewGray16(r)
	case *image.RGBA:
		return image.NewRGBA(r)
	case *image.RGBA64:
		return image.NewRGBA64(r)
	case *image.NRGBA:
		return image.NewNRGBA(r)
	case *image.NRGBA64:
		return image.NewNRGBA64(r)
	case *image.Paletted:
		return image.NewPaletted(r, m.Palette)
	}

	return nil
}

// autoRotate applies an EXIF orientation, returning m unchanged for 1 and for
// anything it cannot rebuild.
func autoRotate(m image.Image, orientation int) image.Image {
	if orientation <= 1 || orientation > 8 {
		return m
	}

	b := m.Bounds()
	w, h := b.Dx(), b.Dy()

	dw, dh := w, h
	if orientation >= 5 {
		dw, dh = h, w
	}

	dst := newLike(m, image.Rect(0, 0, dw, dh))
	if dst == nil {
		return m
	}

	srcPal, _ := m.(*image.Paletted)
	dstPal, _ := dst.(*image.Paletted)

	for y := range h {
		for x := range w {
			var dx, dy int

			switch orientation {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}

			if dstPal != nil {
				dstPal.SetColorIndex(dx, dy, srcPal.ColorIndexAt(b.Min.X+x, b.Min.Y+y))

				continue
			}

			dst.Set(dx, dy, m.At(b.Min.X+x, b.Min.Y+y))
		}
	}

	return dst
}
