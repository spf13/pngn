package flate

import (
	"bytes"
	stdflate "compress/flate"
	"fmt"
	"io"
	"math/rand/v2"
	"testing"
)

// rev reverses the low n bits of v, so that a code DEFLATE packs most
// significant bit first goes into the writer's least significant bit slots.
func rev(v uint32, n uint) uint32 {
	var r uint32

	for i := range n {
		r |= (v >> i & 1) << (n - 1 - i)
	}

	return r
}

// fixedBits builds a stream of fixed Huffman codes, the form this package
// writes into a bit stream least significant bit first.
type fixedBits struct{ w bitWriter }

// raw adds a field that DEFLATE reads least significant bit first.
func (f *fixedBits) raw(v uint32, n uint) { f.w.write(uint16(v), n) }

// code adds a Huffman code, which DEFLATE packs most significant bit first.
func (f *fixedBits) code(v uint32, n uint) { f.w.write(uint16(rev(v, n)), n) }

func (f *fixedBits) literal(c int) {
	switch {
	case c < 144:
		f.code(uint32(0x30+c), 8)
	case c < 256:
		f.code(uint32(0x190+c-144), 9)
	case c < 280:
		f.code(uint32(c-256), 7)
	default:
		f.code(uint32(0xc0+c-280), 8)
	}
}

func (f *fixedBits) header() {
	f.raw(1, 1) // final block
	f.raw(1, 2) // fixed Huffman codes
}

func (f *fixedBits) bytes() []byte {
	f.w.flush()

	return f.w.out
}

// TestInflateInputBoundary pins the input the fast loop needs: it runs only
// while eight bytes remain, so a stream that ends with seven, eight or nine
// bytes at the loop must decode the same on every loop, and must not read past
// its end.
func TestInflateInputBoundary(t *testing.T) {
	t.Cleanup(restoreFastLoop)

	// A final fixed block of three literals and the end of block code: five
	// bytes, every one of them holding a symbol.
	var f fixedBits

	f.header()
	f.literal(0x61)
	f.literal(0x62)
	f.literal(0x63)
	f.literal(256)

	stream := f.bytes()

	// Padding past the end of the last block is never read. Filled with ones,
	// so a loop that reads it sees different codes than the ones the stream
	// ends with, not the zeros a short read invents.
	for pad := 0; pad <= 40; pad++ {
		src := append(bytes.Clone(stream), bytes.Repeat([]byte{0xff}, pad)...)

		// A single block leaves the fast loop at index seven, so a stream of
		// fourteen to sixteen bytes is the seven, eight and nine byte cases.
		t.Run(fmt.Sprintf("pad%d", pad), func(t *testing.T) {
			for _, loop := range fastLoops() {
				setFastLoop(loop)

				got, err := NewDecompressor().Decompress(nil, src, 0)
				if err != nil {
					t.Fatalf("%s, %d bytes: %v", loop, len(src), err)
				}

				if want := []byte("abc"); !bytes.Equal(got, want) {
					t.Fatalf("%s, %d bytes: %q, want %q", loop, len(src), got, want)
				}
			}
		})
	}
}

// TestInflateDistanceBoundary pins the check that a match may not reach past
// the start of the output: a distance one past it is corrupt, both on the slow
// path and in the fast loop, which is given enough bytes to run.
func TestInflateDistanceBoundary(t *testing.T) {
	t.Cleanup(restoreFastLoop)

	for _, tc := range []struct {
		name string
		sym  uint32
		dist int
	}{
		{"one", 0, 1},
		{"equal", 2, 3},
		{"past", 3, 4},
	} {
		var f fixedBits

		f.header()
		f.literal(0x61)
		f.code(257-256, 7) // a length of three
		f.code(tc.sym, 5)
		f.code(0, 7) // end of block

		// Several bytes past the block keep the fast loop running over the
		// match rather than leaving it to the slow path.
		src := append(f.bytes(), bytes.Repeat([]byte{0xff}, 24)...)

		for _, loop := range fastLoops() {
			setFastLoop(loop)

			got, err := NewDecompressor().Decompress(nil, src, 0)

			if tc.dist > 1 {
				if err == nil {
					t.Fatalf("%s/%s: distance %d past the output accepted, %q", tc.name, loop, tc.dist, got)
				}

				continue
			}

			if err != nil {
				t.Fatalf("%s/%s: %v", tc.name, loop, err)
			}

			if want := "aaaa"; string(got) != want {
				t.Fatalf("%s/%s: %q, want %q", tc.name, loop, got, want)
			}
		}
	}
}

// repeating makes n bytes that repeat every period bytes, which compresses to
// matches at that distance, including at the very end.
func repeating(period, n int) []byte {
	r := rand.New(rand.NewPCG(uint64(period), uint64(n)))

	p := make([]byte, period)
	for i := range p {
		p[i] = byte(r.UintN(256))
	}

	b := make([]byte, n)
	for i := range b {
		b[i] = p[i%period]
	}

	return b
}

// TestInflateMatchTailBoundary decodes matches that are copied sixteen bytes
// at a time with the distances and lengths that reach every case of the copy,
// ending at, just before and just past the slack the fast loop is given.
func TestInflateMatchTailBoundary(t *testing.T) {
	t.Cleanup(restoreFastLoop)

	type tailCase struct {
		name string
		want []byte
	}

	var cases []tailCase

	for _, period := range []int{1, 2, 3, 4, 7, 8, 15, 16, 32} {
		for _, n := range []int{fastSlack - 1, fastSlack, fastSlack + 1, 2*fastSlack + 5} {
			cases = append(cases, tailCase{fmt.Sprintf("period%d/%d", period, n), repeating(period, n)})
		}
	}

	// A run of one byte after a short head starts a longest match a few bytes
	// into the output, and is the shape a copy with too little room writes
	// past the end of the buffer.
	cases = append(cases, tailCase{"run/head", append(repeating(29, 20), bytes.Repeat([]byte{0x5a}, 3*fastSlack)...)})

	canary := bytes.Repeat([]byte{0xa5}, 32)

	for _, tc := range cases {
		want := tc.want
		src := deflateWith(t, stdflate.BestSpeed, want)

		// Bytes past the last block are never read, and give the fast loop
		// the whole word it needs before it starts.
		src = append(src, bytes.Repeat([]byte{0xff}, 32)...)

		for _, pre := range []int{0, 1, 3, 7} {
			for _, spare := range []int{0, 1, fastSlack - 1, fastSlack, fastSlack + 1} {
				// Cap the destination just past, at, or below what the slack
				// needs, so the loop writes to the end of its room, and guard
				// what lies past the cap: the sixteen byte copies may write to
				// the end of the slack, never past it.
				size := pre + len(want) + spare
				guard := make([]byte, size+len(canary))
				copy(guard[size:], canary)

				dst := guard[:pre:size]

				for _, loop := range fastLoops() {
					setFastLoop(loop)

					got, err := NewDecompressor().Decompress(dst, src, 0)
					if err != nil {
						t.Fatalf("%s/%s, %d pre, %d spare: %v", tc.name, loop, pre, spare, err)
					}

					if !bytes.Equal(got[pre:], want) {
						t.Fatalf("%s/%s, %d pre, %d spare: %d bytes of output", tc.name, loop, pre, spare, len(got)-pre)
					}

					if !bytes.Equal(guard[size:], canary) {
						t.Fatalf("%s/%s, %d pre, %d spare: wrote past the cap", tc.name, loop, pre, spare)
					}
				}
			}
		}
	}
}

// TestInflateTruncatedTailBoundary cuts a stream at every length in its final
// bytes. compress/flate is the oracle: a stream it reads must decode, to the
// same bytes, on every loop, and one it rejects must not be accepted.
func TestInflateTruncatedTailBoundary(t *testing.T) {
	t.Cleanup(restoreFastLoop)

	for _, want := range [][]byte{periodic()[:1<<13], repeating(17, 1<<12)} {
		src := deflateWith(t, stdflate.BestSpeed, want)

		if len(src) < 32 {
			t.Fatalf("stream of %d bytes is too short to cut", len(src))
		}

		for cut := range 32 {
			bad := src[:len(src)-cut]

			var buf bytes.Buffer
			_, stdErr := io.Copy(&buf, stdflate.NewReader(bytes.NewReader(bad)))

			got, err := decodeEachLoop(t, bad, 0)

			switch {
			case stdErr == nil && err != nil:
				t.Fatalf("%d bytes cut: rejected a stream compress/flate read: %v", cut, err)
			case stdErr == nil && !bytes.Equal(got, buf.Bytes()):
				t.Fatalf("%d bytes cut: %d bytes, compress/flate says %d", cut, len(got), buf.Len())
			case stdErr != nil && err == nil:
				t.Fatalf("%d bytes cut: accepted a stream compress/flate rejected: %v", cut, stdErr)
			}
		}
	}
}

// TestInflateCorruptTailBoundary flips a bit in every one of the last bytes of
// a stream that runs in the fast loop, and checks the loops fail the same way.
func TestInflateCorruptTailBoundary(t *testing.T) {
	t.Cleanup(restoreFastLoop)

	src := deflateWith(t, stdflate.BestSpeed, periodic()[:1<<13])

	for i := len(src) - 32; i < len(src); i++ {
		for bit := range 8 {
			bad := bytes.Clone(src)
			bad[i] ^= 1 << bit

			decodeEachLoop(t, bad, 0)
		}
	}
}
