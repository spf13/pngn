package pngn

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
)

const signature = "\x89PNG\r\n\x1a\n"

// Chunk type codes, as the four bytes read big-endian.
const (
	chunkIHDR = 'I'<<24 | 'H'<<16 | 'D'<<8 | 'R'
	chunkPLTE = 'P'<<24 | 'L'<<16 | 'T'<<8 | 'E'
	chunkIDAT = 'I'<<24 | 'D'<<16 | 'A'<<8 | 'T'
	chunkIEND = 'I'<<24 | 'E'<<16 | 'N'<<8 | 'D'
	chunktRNS = 't'<<24 | 'R'<<16 | 'N'<<8 | 'S'

	chunkgAMA = 'g'<<24 | 'A'<<16 | 'M'<<8 | 'A'
	chunkcHRM = 'c'<<24 | 'H'<<16 | 'R'<<8 | 'M'
	chunksRGB = 's'<<24 | 'R'<<16 | 'G'<<8 | 'B'
	chunkiCCP = 'i'<<24 | 'C'<<16 | 'C'<<8 | 'P'
	chunkcICP = 'c'<<24 | 'I'<<16 | 'C'<<8 | 'P'
	chunkmDCV = 'm'<<24 | 'D'<<16 | 'C'<<8 | 'V'
	chunkcLLI = 'c'<<24 | 'L'<<16 | 'L'<<8 | 'I'
	chunksBIT = 's'<<24 | 'B'<<16 | 'I'<<8 | 'T'
	chunkbKGD = 'b'<<24 | 'K'<<16 | 'G'<<8 | 'D'
	chunkhIST = 'h'<<24 | 'I'<<16 | 'S'<<8 | 'T'
	chunksPLT = 's'<<24 | 'P'<<16 | 'L'<<8 | 'T'
	chunkpHYs = 'p'<<24 | 'H'<<16 | 'Y'<<8 | 's'
	chunktIME = 't'<<24 | 'I'<<16 | 'M'<<8 | 'E'
	chunktEXt = 't'<<24 | 'E'<<16 | 'X'<<8 | 't'
	chunkzTXt = 'z'<<24 | 'T'<<16 | 'X'<<8 | 't'
	chunkiTXt = 'i'<<24 | 'T'<<16 | 'X'<<8 | 't'
	chunkeXIf = 'e'<<24 | 'X'<<16 | 'I'<<8 | 'f'

	chunkacTL = 'a'<<24 | 'c'<<16 | 'T'<<8 | 'L'
	chunkfcTL = 'f'<<24 | 'c'<<16 | 'T'<<8 | 'L'
	chunkfdAT = 'f'<<24 | 'd'<<16 | 'A'<<8 | 'T'
)

func critical(typ uint32) bool { return typ&(1<<29) == 0 }

func name(typ uint32) string {
	return string([]byte{byte(typ >> 24), byte(typ >> 16), byte(typ >> 8), byte(typ)})
}

var errNeedMore = errors.New("pngn: need more data")

// chunkReader walks the chunks of a datastream held whole in memory. Payloads
// alias the input. prefix says data is the front of a longer file.
type chunkReader struct {
	data      []byte
	off       int
	prefix    bool
	ignoreCRC bool
	salvage   bool
	trunc     bool
}

// tail returns what is left of a chunk the file stops in the middle of.
func (c *chunkReader) tail() (uint32, []byte, error) {
	c.trunc = true

	typ := binary.BigEndian.Uint32(c.data[c.off+4:])
	body := c.data[c.off+8:]
	c.off = len(c.data)

	return typ, body, nil
}

func (c *chunkReader) short(format string, a ...any) error {
	c.trunc = true

	if c.prefix {
		return errNeedMore
	}

	return invalid(format, a...)
}

func (c *chunkReader) next() (uint32, []byte, error) {
	if c.off == len(c.data) {
		return 0, nil, io.EOF
	}

	if len(c.data)-c.off < 12 {
		if c.salvage && len(c.data)-c.off >= 8 {
			return c.tail()
		}

		return 0, nil, c.short("chunk header runs past the end of the file")
	}

	n := binary.BigEndian.Uint32(c.data[c.off:])
	if n > 0x7fffffff {
		return 0, nil, invalid("chunk length %d", n)
	}

	if int64(n) > int64(len(c.data)-c.off-12) {
		if c.salvage {
			return c.tail()
		}

		return 0, nil, c.short("chunk length %d runs past the end of the file", n)
	}

	body := c.data[c.off+4 : c.off+8+int(n)]
	want := binary.BigEndian.Uint32(c.data[c.off+8+int(n):])

	if got := crc32.ChecksumIEEE(body); got != want && !c.ignoreCRC {
		return 0, nil, invalid("chunk %s checksum %#08x, want %#08x", name(binary.BigEndian.Uint32(body)), got, want)
	}

	c.off += 12 + int(n)

	return binary.BigEndian.Uint32(body), body[4:], nil
}
