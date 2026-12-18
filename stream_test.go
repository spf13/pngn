package pngn

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math/rand/v2"
	"runtime"
	"strings"
	"testing"

	"github.com/gen2brain/pngn/flate"
)

// rawPNG wraps already filtered image data in a PNG, the IDAT split into
// chunks of uneven size.
func rawPNG(w, h, depth, colorType int, interlace bool, raw []byte) []byte {
	var b bytes.Buffer

	chunk := func(typ string, p []byte) {
		b.Write(binary.BigEndian.AppendUint32(nil, uint32(len(p))))
		b.WriteString(typ)
		b.Write(p)
		b.Write(binary.BigEndian.AppendUint32(nil, crc32.Update(crc32.ChecksumIEEE([]byte(typ)), crc32.IEEETable, p)))
	}

	b.WriteString(signature)

	ihdr := binary.BigEndian.AppendUint32(nil, uint32(w))
	ihdr = binary.BigEndian.AppendUint32(ihdr, uint32(h))
	ihdr = append(ihdr, byte(depth), byte(colorType), 0, 0, 0)

	if interlace {
		ihdr[12] = 1
	}

	chunk("IHDR", ihdr)

	z, err := flate.CompressZlib(nil, raw, 6)
	if err != nil {
		panic(err)
	}

	for n := 5000; len(z) > 0; n += 7777 {
		k := min(n, len(z))
		chunk("IDAT", z[:k])
		z = z[k:]
	}

	chunk("IEND", nil)

	return b.Bytes()
}

// filtered makes filtered data for an image: smooth rows that compress, with a
// little noise and a random filter type on each row.
func filtered(cb, w, h int, interlace bool, seed uint64) []byte {
	r := rand.New(rand.NewPCG(seed, seed))
	il := itNone
	if interlace {
		il = itAdam7
	}

	raw := make([]byte, rawSize(cb, w, h, il))

	for i := range raw {
		raw[i] = byte(i/7) + byte(r.UintN(4))
	}

	// Filter bytes: every row of every pass starts with one.
	off := 0

	for pass := range numPasses {
		pw, ph := w, h

		if interlace {
			pw, ph = passSize(pass, w, h)
		}

		if pw == 0 || ph == 0 {
			continue
		}

		rb := 1 + rowBytes(cb, pw)

		for range ph {
			raw[off] = byte(r.UintN(5))
			off += rb
		}

		if !interlace {
			break
		}
	}

	return raw
}

// TestDecodeStreamed holds images large enough to be reconstructed while they
// inflate, on one goroutine and on two, to image/png.
func TestDecodeStreamed(t *testing.T) {
	cases := []struct {
		w, h, depth, colorType int
		interlace              bool
	}{
		{701, 521, 8, ctTrueColor, false},
		{1023, 555, 8, ctTrueAlpha, false},
		{513, 401, 16, ctTrueColor, false},
		{301, 777, 16, ctTrueAlpha, true},
		{999, 1001, 8, ctGrayAlpha, false},
		{1001, 999, 16, ctGrayAlpha, true},
		{1500, 900, 8, ctGray, false},
		{1201, 803, 8, ctTrueColor, true},
		{257, 300, 8, ctTrueColor, false},
	}

	for _, procs := range []int{1, 4} {
		prev := runtime.GOMAXPROCS(procs)

		for i, c := range cases {
			name := fmt.Sprintf("procs%d/%dx%d_d%d_ct%d_i%v", procs, c.w, c.h, c.depth, c.colorType, c.interlace)

			t.Run(name, func(t *testing.T) {
				cb := colorBits(c.depth, c.colorType)
				data := rawPNG(c.w, c.h, c.depth, c.colorType, c.interlace, filtered(cb, c.w, c.h, c.interlace, uint64(i)))

				if err := compareWithStdlib(data); err != nil {
					t.Fatal(err)
				}
			})
		}

		runtime.GOMAXPROCS(prev)
	}
}

// TestDecodeStreamedErrors checks that reconstructing while inflating keeps
// the errors of doing one after the other: a bad filter type is reported only
// when the stream itself is good.
func TestDecodeStreamedErrors(t *testing.T) {
	const w, h = 1200, 700

	cb := colorBits(8, ctTrueColor)

	for _, procs := range []int{1, 4} {
		prev := runtime.GOMAXPROCS(procs)

		for _, row := range []int{0, 1, h / 2, h - 1} {
			raw := filtered(cb, w, h, false, 9)
			raw[row*(1+rowBytes(cb, w))] = 9

			data := rawPNG(w, h, 8, ctTrueColor, false, raw)

			_, err := Decode(bytes.NewReader(data))
			if err == nil || !strings.Contains(err.Error(), "filter type 9") {
				t.Fatalf("procs %d, bad filter on row %d: %v", procs, row, err)
			}

			// The same with the data cut short: that error wins.
			short := rawPNG(w, h, 8, ctTrueColor, false, raw[:len(raw)-1000])

			_, err = Decode(bytes.NewReader(short))
			if err == nil || !strings.Contains(err.Error(), "not enough pixel data") {
				t.Fatalf("procs %d, bad filter on row %d and short data: %v", procs, row, err)
			}
		}

		runtime.GOMAXPROCS(prev)
	}
}
