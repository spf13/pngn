/*
Package pngn decodes and encodes PNG images.

	img, err := pngn.Decode(r)

[Decode] returns *[image.Gray], *[image.Gray16], *[image.NRGBA],
*[image.NRGBA64], *[image.Paletted], *[image.RGBA] or *[image.RGBA64], the same
type image/png returns for the same input. The package registers itself with
[image.RegisterFormat].

Every color type and bit depth the specification defines is read, with or
without Adam7 interlacing, and tRNS is applied. A malformed file gives
[ErrInvalid] and a well formed one this package cannot decode gives
[ErrUnsupported].

	img, err := pngn.Decode(r, &pngn.Options{PixelLimit: 1 << 24})

[DecodeConfig] reports the dimensions and color model as the header stores
them.

# Encoding

	err := pngn.Encode(w, img)

[Encode] chooses the color type and bit depth from the image, the same way
image/png does, so a decode and a re-encode keeps a file's shape.
[EncodeOptions] selects the compression level, the row filter, and Adam7
interlacing, which image/png cannot write.

	err := pngn.Encode(w, img, &pngn.EncodeOptions{
		CompressionLevel: pngn.BestCompression,
		Interlace:        true,
	})

# Metadata

[Metadata] holds every ancillary chunk: text, EXIF, an ICC profile, the color
space and HDR chunks, physical size, time, and the chunks this package does not
interpret. [DecodeMetadata] reads them without decoding pixels, and
[EncodeOptions.Metadata] writes them, so a decode and re-encode keeps what
image/png throws away.

	meta, err := pngn.DecodeMetadata(r)

	err := pngn.Encode(w, img, &pngn.EncodeOptions{
		Metadata: &pngn.Metadata{
			Text: []pngn.Text{{Keyword: "Software", Value: "pngn"}},
		},
	})

[DecodeExif] parses the eXIf chunk and [Options.AutoRotate] applies the
orientation it carries.

# Damaged files

[Options.Partial] returns the rows a truncated file did carry rather than an
error, which is what a viewer wants from a download that stopped.
[Options.IgnoreCRC] decodes a chunk whose checksum is wrong. Neither is on by
default, and nothing this package decodes panics on any input.

# Animation

	anim, err := pngn.DecodeAll(r)

[DecodeAll] returns every frame of an APNG, composited onto the canvas and the
size of it, with the delay of each in seconds and the loop count. A file with no
acTL chunk comes back as one frame. [EncodeAll] writes one, using the first
frame as the default image so that a decoder which does not know APNG still sees
something, and writing each later frame as only the rectangle it changes.
*/
package pngn

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"sync"
)

// Errors returned by this package.
var (
	ErrInvalid     = errors.New("invalid PNG")
	ErrUnsupported = errors.New("unsupported PNG feature")
)

// DefaultPixelLimit is the image area, in pixels, accepted when
// [Options.PixelLimit] is zero. It is smaller on a 32 bit platform.
const DefaultPixelLimit = min(1<<28, math.MaxInt>>6)

// Options specifies decoding parameters.
type Options struct {
	// PixelLimit bounds an image's area in pixels. Zero means
	// [DefaultPixelLimit]; a negative value removes the limit.
	PixelLimit int

	// Metadata, when not nil, is filled with the file's ancillary chunks.
	Metadata *Metadata

	// AutoRotate applies the orientation the eXIf chunk carries.
	AutoRotate bool

	// IgnoreCRC decodes a chunk whose checksum is wrong.
	IgnoreCRC bool

	// Partial returns the rows a truncated file did carry, with no error.
	Partial bool
}

func (o *Options) pixelLimit() int {
	if o == nil || o.PixelLimit == 0 {
		return DefaultPixelLimit
	}

	return o.PixelLimit
}

func invalid(format string, a ...any) error {
	return fmt.Errorf("pngn: %w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

func unsupported(format string, a ...any) error {
	return fmt.Errorf("pngn: %w: %s", ErrUnsupported, fmt.Sprintf(format, a...))
}

type readerWithLen interface {
	Len() int
}

// maxSourceSize bounds what a seekable reader may claim to hold.
const maxSourceSize = math.MaxInt32

func readAll(r io.Reader) ([]byte, error) {
	if rl, ok := r.(readerWithLen); ok {
		if n := rl.Len(); n > 0 {
			data := make([]byte, n)
			if _, err := io.ReadFull(r, data); err != nil {
				return nil, err
			}

			return data, nil
		}
	}

	ra, raOK := r.(io.ReaderAt)
	sk, skOK := r.(io.Seeker)

	if raOK && skOK {
		if cur, err := sk.Seek(0, io.SeekCurrent); err == nil {
			if end, err := sk.Seek(0, io.SeekEnd); err == nil {
				if n := end - cur; n > 0 && n <= maxSourceSize {
					data := make([]byte, n)

					if _, err := io.ReadFull(io.NewSectionReader(ra, cur, n), data); err != nil {
						return nil, err
					}

					return data, nil
				}

				if _, err := sk.Seek(cur, io.SeekStart); err != nil {
					return nil, err
				}
			}
		}
	}

	return io.ReadAll(r)
}

// Decode reads a PNG image from r and returns it as an [image.Image].
func Decode(r io.Reader, opts ...*Options) (image.Image, error) {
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

	m, err := d.decode(data)
	if err != nil || !rotate || len(d.meta.Exif) == 0 {
		return m, err
	}

	x, err := parseExif(d.meta.Exif)
	if err != nil {
		return m, nil
	}

	return autoRotate(m, x.Orientation), nil
}

// DecodeMetadata reads every ancillary chunk of a PNG without decoding pixels.
func DecodeMetadata(r io.Reader, opts ...*Options) (*Metadata, error) {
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

	if o != nil {
		d.partial = o.Partial
		d.ignoreCRC = o.IgnoreCRC
	}

	return d.decodeMetadata(data)
}

const (
	ihdrSize   = len(signature) + 12 + 13
	headerSize = 16384
)

var headerPool = sync.Pool{
	New: func() any {
		b := make([]byte, headerSize)

		return &b
	},
}

// DecodeConfig returns the color model and dimensions of a PNG image without
// decoding the pixels. Both are as the header stores them.
func DecodeConfig(r io.Reader) (image.Config, error) {
	bufp := headerPool.Get().(*[]byte)
	defer headerPool.Put(bufp)

	buf := *bufp

	n, err := readPrefix(r, buf[:ihdrSize])
	if err != nil {
		return image.Config{}, err
	}

	cfg, cfgErr, done := tryHeader(buf[:n], n == ihdrSize)
	if done {
		return cfg, cfgErr
	}

	m, err := readPrefix(r, buf[n:])
	if err != nil {
		return image.Config{}, err
	}

	n += m

	cfg, cfgErr, done = tryHeader(buf[:n], n == len(buf))
	if done {
		return cfg, cfgErr
	}

	rest, err := io.ReadAll(r)
	if err != nil {
		return image.Config{}, err
	}

	data := make([]byte, n+len(rest))
	copy(data, buf[:n])
	copy(data[n:], rest)

	cfg, cfgErr, _ = tryHeader(data, false)

	return cfg, cfgErr
}

func readPrefix(r io.Reader, buf []byte) (int, error) {
	n, err := io.ReadFull(r, buf)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return n, err
	}

	return n, nil
}

// tryHeader reports done as false only when a complete prefix did not carry
// the answer.
func tryHeader(data []byte, partial bool) (image.Config, error, bool) {
	d := decoder{pixelLimit: DefaultPixelLimit}

	err := d.decodeHeader(data, partial)
	if err == nil {
		return d.config(), nil, true
	}

	if !partial {
		return image.Config{}, err, true
	}

	return image.Config{}, err, false
}

func (d *decoder) config() image.Config {
	return image.Config{
		ColorModel: d.colorModel(),
		Width:      d.width,
		Height:     d.height,
	}
}

func (d *decoder) colorModel() color.Model {
	switch d.cb {
	case cbG1, cbG2, cbG4, cbG8:
		return color.GrayModel
	case cbGA8, cbTCA8:
		return color.NRGBAModel
	case cbTC8:
		return color.RGBAModel
	case cbP1, cbP2, cbP4, cbP8:
		return d.palette
	case cbG16:
		return color.Gray16Model
	case cbGA16, cbTCA16:
		return color.NRGBA64Model
	case cbTC16:
		return color.RGBA64Model
	}

	return nil
}

func init() {
	image.RegisterFormat("png", signature, func(r io.Reader) (image.Image, error) {
		return Decode(r)
	}, DecodeConfig)
}
