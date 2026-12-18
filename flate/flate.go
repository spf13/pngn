/*
Package flate compresses and decompresses DEFLATE and zlib streams.

The whole stream is passed in at once and the output is appended to dst, so
neither direction needs an io.Reader or an io.Writer. A limit above zero bounds
the decompressed output; whatever was decoded is returned even when the error is
not nil.

	out, err := flate.DecompressZlib(nil, src, 0)

	d := flate.NewDecompressor()
	out, err = d.DecompressZlib(out[:0], src, limit)

Compression takes a level from 1 to 9, or zero for the default, matching the
levels compress/flate uses.

	out, err := flate.CompressZlib(nil, src, 0)

	c := flate.NewCompressor()
	out, err = c.CompressZlib(out[:0], src, 9)

A Compressor and a Decompressor hold the tables their calls reuse, so a caller
doing many of either should keep one rather than call the package functions. A
single one of them is not safe for concurrent use; the package functions are,
because they take one from a pool.
*/
package flate

import (
	"encoding/binary"
	"errors"
	"sync"
)

// Errors returned by this package.
var (
	ErrCorrupt   = errors.New("flate: corrupt input")
	ErrTruncated = errors.New("flate: truncated input")
	ErrLimit     = errors.New("flate: output limit exceeded")
	ErrChecksum  = errors.New("flate: checksum mismatch")
	ErrLevel     = errors.New("flate: invalid compression level")
)

// CompressZlib appends the zlib form of src to dst: the two byte header of
// RFC 1950, the DEFLATE data, and the Adler-32 of src.
func (c *Compressor) CompressZlib(dst, src []byte, level int) ([]byte, error) {
	if level < 0 || level > 9 {
		return dst, ErrLevel
	}

	const cmf = 8 | 7<<4

	var flevel byte

	switch {
	case level <= 1:
		flevel = 0
	case level < 6:
		flevel = 1
	case level == 6:
		flevel = 2
	default:
		flevel = 3
	}

	flg := flevel << 6
	flg |= byte(31 - (cmf<<8|uint16(flg))%31)

	out, err := c.Compress(append(dst, cmf, flg), src, level)
	if err != nil {
		return out, err
	}

	return binary.BigEndian.AppendUint32(out, Adler32(1, src)), nil
}

// Compress appends the DEFLATE form of src to dst. See
// [Compressor.Compress].
func Compress(dst, src []byte, level int) ([]byte, error) {
	c := cpool.Get().(*Compressor)
	defer cpool.Put(c)

	return c.Compress(dst, src, level)
}

// CompressZlib appends the zlib form of src to dst. See
// [Compressor.CompressZlib].
func CompressZlib(dst, src []byte, level int) ([]byte, error) {
	c := cpool.Get().(*Compressor)
	defer cpool.Put(c)

	return c.CompressZlib(dst, src, level)
}

var cpool = sync.Pool{New: func() any { return NewCompressor() }}

// WindowSize is how far back in the output a DEFLATE stream may refer.
const WindowSize = 1 << 15

// DecompressZlib is [Decompressor.Decompress] over a zlib stream.
func (d *Decompressor) DecompressZlib(dst, src []byte, limit int) ([]byte, error) {
	d.fn = nil

	return d.decompressZlib(dst, src, limit, nil)
}

// DecompressZlibFunc is [Decompressor.DecompressZlib] that hands the output to
// fn while it is decoded, so the caller can work on it while it is still in
// cache. fn gets all of the output so far, dst included, each time at least step
// more bytes of it have been decoded, and once more with final set when the
// stream has ended, before the checksum is compared.
//
// The decoder no longer reads the bytes of out that lie more than [WindowSize]
// before its end, nor any of them on the final call, and the checksum has
// already covered them, so fn may change those in place. An error from fn stops
// decompression and is returned.
func (d *Decompressor) DecompressZlibFunc(dst, src []byte, limit, step int, fn func(out []byte, final bool) error) ([]byte, error) {
	if fn == nil {
		return d.DecompressZlib(dst, src, limit)
	}

	start := len(dst)
	sum := uint32(1)
	done := start

	d.step = max(step, 1)
	d.emitted = start
	d.fn = func(out []byte) error {
		sum = Adler32(sum, out[done:])
		done = len(out)

		return fn(out, false)
	}

	defer func() { d.fn = nil }()

	final := func(out []byte) (uint32, error) {
		sum = Adler32(sum, out[done:])
		done = len(out)

		return sum, fn(out, true)
	}

	return d.decompressZlib(dst, src, limit, final)
}

// decompressZlib checks the header and trailer around decompress. final, when
// set, gives the checksum of the whole output instead of it being computed here.
func (d *Decompressor) decompressZlib(dst, src []byte, limit int, final func([]byte) (uint32, error)) ([]byte, error) {
	if len(src) < 2 {
		return dst, ErrTruncated
	}

	cmf, flg := src[0], src[1]

	switch {
	case cmf&0x0f != 8, cmf>>4 > 7, (uint16(cmf)<<8|uint16(flg))%31 != 0, flg&0x20 != 0:
		return dst, ErrCorrupt
	}

	start := len(dst)

	out, err := d.decompress(dst, src[2:], limit)
	if err != nil {
		return out, err
	}

	end := 2 + d.consumed()
	if end+4 > len(src) {
		return out, ErrTruncated
	}

	var got uint32

	if final != nil {
		if got, err = final(out); err != nil {
			return out, err
		}
	} else {
		got = Adler32(1, out[start:])
	}

	if got != binary.BigEndian.Uint32(src[end:]) {
		return out, ErrChecksum
	}

	return out, nil
}

var pool = sync.Pool{New: func() any { return new(Decompressor) }}

// Decompress appends the decompressed form of the raw DEFLATE stream src to
// dst. See [Decompressor.Decompress].
func Decompress(dst, src []byte, limit int) ([]byte, error) {
	d := pool.Get().(*Decompressor)
	defer put(d)

	return d.Decompress(dst, src, limit)
}

// DecompressZlib appends the decompressed form of the zlib stream src to dst.
// See [Decompressor.DecompressZlib].
func DecompressZlib(dst, src []byte, limit int) ([]byte, error) {
	d := pool.Get().(*Decompressor)
	defer put(d)

	return d.DecompressZlib(dst, src, limit)
}

// DecompressZlibFunc appends the decompressed form of the zlib stream src to
// dst, handing the output to fn as it goes. See
// [Decompressor.DecompressZlibFunc].
func DecompressZlibFunc(dst, src []byte, limit, step int, fn func(out []byte, final bool) error) ([]byte, error) {
	d := pool.Get().(*Decompressor)
	defer put(d)

	return d.DecompressZlibFunc(dst, src, limit, step, fn)
}

func put(d *Decompressor) {
	d.src = nil
	pool.Put(d)
}
