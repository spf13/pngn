package pngn

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image/png"
	"math/rand/v2"
	"runtime"
	"strings"
	"sync/atomic"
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

	// The level only decides how long the compression takes, and these tests
	// compress megabytes of rows, so the quickest level is the one to use.
	z, err := flate.CompressZlib(nil, raw, 1)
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

	// A cheap mix rather than a random call per byte, which costs more than
	// everything else these tests do under the race detector.
	for i := range raw {
		raw[i] = byte(i/7) + byte(uint32(i)*0x9e3779b9>>29)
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
// inflate, on one goroutine and on two, and compares them with image/png.
func TestDecodeStreamed(t *testing.T) {
	cases := []struct {
		w, h, depth, colorType int
		interlace              bool
	}{
		{701, 521, 8, ctTrueColor, false},
		{513, 401, 16, ctTrueAlpha, false},
		{750, 700, 8, ctGrayAlpha, false},
		{1500, 900, 8, ctGray, false},
		{512, 560, 16, ctGrayAlpha, true},
		{760, 700, 8, ctTrueColor, true},
	}

	for i, c := range cases {
		name := fmt.Sprintf("%dx%d_d%d_ct%d_i%v", c.w, c.h, c.depth, c.colorType, c.interlace)

		t.Run(name, func(t *testing.T) {
			cb := colorBits(c.depth, c.colorType)

			// Every one of these must reach the worker threshold, or the
			// second goroutine never runs and this tests less than it says.
			if size := rawSize(cb, c.w, c.h, itNone); size < workerMin {
				t.Fatalf("image of %d bytes does not reach the worker threshold", size)
			}

			data := rawPNG(c.w, c.h, c.depth, c.colorType, c.interlace, filtered(cb, c.w, c.h, c.interlace, uint64(i)))

			want, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}

			prev := runtime.GOMAXPROCS(0)
			t.Cleanup(func() { runtime.GOMAXPROCS(prev) })

			for _, procs := range []int{1, 4} {
				runtime.GOMAXPROCS(procs)

				got, err := Decode(bytes.NewReader(data))
				if err != nil {
					t.Fatalf("procs %d: %v", procs, err)
				}

				if err := diff(got, want); err != nil {
					t.Fatalf("procs %d: %v", procs, err)
				}
			}
		})
	}
}

// TestDecodeAbortsOnBadRow proves a bad filter byte ends the inflate where it
// is found: on a multi-mebibyte image it stops after the first step instead of
// decoding the whole image, on one goroutine and on two, and reports the same
// error as before the streamed reconstruction.
func TestDecodeAbortsOnBadRow(t *testing.T) {
	const w, h = 1600, 1200

	cb := colorBits(8, ctTrueColor)
	size := rawSize(cb, w, h, itNone)

	// Zero rows reconstruct as well as any other and compress in a moment.
	raw := make([]byte, size)
	raw[0] = 9

	data := rawPNG(w, h, 8, ctTrueColor, false, raw)

	if size < workerMin {
		t.Fatalf("image of %d bytes does not reach the worker threshold", size)
	}

	want := invalid("filter type 9").Error()

	for _, procs := range []int{1, 4} {
		t.Run(fmt.Sprintf("procs%d", procs), func(t *testing.T) {
			prev := runtime.GOMAXPROCS(procs)
			t.Cleanup(func() { runtime.GOMAXPROCS(prev) })

			var calls atomic.Int64

			orig := decompressStream

			t.Cleanup(func() { decompressStream = orig })

			decompressStream = func(dst, src []byte, limit, step int, fn func([]byte, bool) error) ([]byte, error) {
				return orig(dst, src, limit, step, func(out []byte, final bool) error {
					calls.Add(1)

					return fn(out, final)
				})
			}

			_, err := Decode(bytes.NewReader(data))
			if err == nil || err.Error() != want {
				t.Fatalf("got %v, want %s", err, want)
			}

			// The inflater hands out streamStep at a time, so a full decode is
			// size/streamStep steps; row 0 is in the first one. The worker may
			// lag by the sixteen spans the queue holds, so allow for those.
			if n, full := calls.Load(), int64(size/streamStep); n >= full/2 {
				t.Fatalf("%d inflate steps before the abort, a full decode takes %d", n, full)
			}
		})
	}
}

// TestDecodeStreamedErrors checks that reconstructing while inflating keeps
// the errors of doing one after the other: a bad filter type is reported only
// when the stream itself is good, and a bad row ends the inflate where it is
// found rather than after the rest of the image has been decoded.
func TestDecodeStreamedErrors(t *testing.T) {
	const w, h = 900, 400

	cb := colorBits(8, ctTrueColor)
	size := rawSize(cb, w, h, itNone)

	// Both the streamed reconstruction and the worker goroutine need an image
	// past their thresholds, or this would test neither.
	if size < workerMin || size < 8*streamStep {
		t.Fatalf("image of %d bytes does not reach the streaming thresholds", size)
	}

	// Zero rows reconstruct as well as any other and compress in a moment.
	base := make([]byte, size)

	// The last thousand bytes of the short data cut the last row in half.
	short := base[:size-1000]

	bad := func(raw []byte, row int) []byte {
		raw = bytes.Clone(raw)
		raw[row*(1+rowBytes(cb, w))] = 9

		return raw
	}

	type streamCase struct {
		name string
		data []byte
		want string
	}

	var cases []streamCase

	for _, row := range []int{0, 1, h / 2, h - 1} {
		cases = append(cases, streamCase{
			fmt.Sprintf("row%d", row),
			rawPNG(w, h, 8, ctTrueColor, false, bad(base, row)),
			"filter type 9",
		})
	}

	// A row that arrives before the stream ends is still the first error; the
	// last row is cut short and never reconstructed, leaving the stream's own.
	for _, row := range []int{0, 1, h / 2} {
		cases = append(cases, streamCase{
			fmt.Sprintf("short/row%d", row),
			rawPNG(w, h, 8, ctTrueColor, false, bad(short, row)),
			"filter type 9",
		})
	}

	cases = append(cases,
		streamCase{"short/rowlast", rawPNG(w, h, 8, ctTrueColor, false, bad(short, h-1)), "not enough pixel data"},
		streamCase{"short", rawPNG(w, h, 8, ctTrueColor, false, short), "not enough pixel data"},
	)

	for _, procs := range []int{1, 4} {
		t.Run(fmt.Sprintf("procs%d", procs), func(t *testing.T) {
			prev := runtime.GOMAXPROCS(procs)
			t.Cleanup(func() { runtime.GOMAXPROCS(prev) })

			for _, c := range cases {
				_, err := Decode(bytes.NewReader(c.data))
				if err == nil || !strings.Contains(err.Error(), c.want) {
					t.Fatalf("%s: %v", c.name, err)
				}
			}
		})
	}
}
