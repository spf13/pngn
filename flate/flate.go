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

// DecompressZlib is [Decompressor.Decompress] over a zlib stream.
func (d *Decompressor) DecompressZlib(dst, src []byte, limit int) ([]byte, error) {
	if len(src) < 2 {
		return dst, ErrTruncated
	}

	cmf, flg := src[0], src[1]

	switch {
	case cmf&0x0f != 8, cmf>>4 > 7, (uint16(cmf)<<8|uint16(flg))%31 != 0, flg&0x20 != 0:
		return dst, ErrCorrupt
	}

	start := len(dst)

	out, err := d.Decompress(dst, src[2:], limit)
	if err != nil {
		return out, err
	}

	end := 2 + d.consumed()
	if end+4 > len(src) {
		return out, ErrTruncated
	}

	if got := Adler32(1, out[start:]); got != binary.BigEndian.Uint32(src[end:]) {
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

func put(d *Decompressor) {
	d.src = nil
	pool.Put(d)
}
