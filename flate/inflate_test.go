package flate

import (
	"bytes"
	stdflate "compress/flate"
	"compress/zlib"
	"errors"
	"io"
	"math/rand/v2"
	"strconv"
	"testing"
)

// samples returns inputs that between them reach every path a decoder has:
// stored blocks, fixed and dynamic Huffman codes, matches at every distance,
// long runs, and data that does not compress at all.
func samples(t testing.TB) map[string][]byte {
	t.Helper()

	r := rand.New(rand.NewPCG(1, 2))

	incompressible := make([]byte, 1<<16)
	for i := range incompressible {
		incompressible[i] = byte(r.UintN(256))
	}

	// Text-like: a small alphabet with repeated words, which is what produces
	// dynamic codes with long codewords.
	words := []string{"the", "quick", "brown", "fox", "jumps", "over", "lazy", "dog", "a", "of"}

	var text bytes.Buffer
	for text.Len() < 1<<17 {
		text.WriteString(words[r.IntN(len(words))])
		text.WriteByte(' ')
	}

	// Long-distance matches: a 40 KB block repeated, which needs distances past
	// the 8 KB the shorter samples reach.
	far := make([]byte, 40<<10)
	for i := range far {
		far[i] = byte(r.UintN(256))
	}

	far = append(far, far...)

	// A run of one byte, which is the pattern-doubling path in appendMatch.
	runs := make([]byte, 1<<16)
	for i := range runs {
		runs[i] = byte(i / 4096)
	}

	sparse := make([]byte, 1<<15)
	for i := 0; i < len(sparse); i += 3 {
		sparse[i] = 0xff
	}

	return map[string][]byte{
		"empty":          {},
		"one":            {0x42},
		"two":            {0x42, 0x42},
		"zeros":          make([]byte, 1<<16),
		"runs":           runs,
		"sparse":         sparse,
		"text":           text.Bytes(),
		"incompressible": incompressible,
		"far":            far,
	}
}

func deflateWith(t testing.TB, level int, p []byte) []byte {
	t.Helper()

	var buf bytes.Buffer

	w, err := stdflate.NewWriter(&buf, level)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := w.Write(p); err != nil {
		t.Fatal(err)
	}

	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

// TestInflateAgainstStdlib is the acceptance test: anything compress/flate
// writes, at any level, this reads back byte for byte.
func TestInflateAgainstStdlib(t *testing.T) {
	d := NewDecompressor()

	for name, want := range samples(t) {
		for level := stdflate.HuffmanOnly; level <= stdflate.BestCompression; level++ {
			t.Run(name+"/"+strconv.Itoa(level), func(t *testing.T) {
				src := deflateWith(t, level, want)

				got, err := d.Decompress(nil, src, 0)
				if err != nil {
					t.Fatalf("%d bytes in, %d out: %v", len(src), len(got), err)
				}

				if !bytes.Equal(got, want) {
					t.Fatalf("%d bytes, want %d", len(got), len(want))
				}
			})
		}
	}
}

func TestInflateZlibAgainstStdlib(t *testing.T) {
	d := NewDecompressor()

	for name, want := range samples(t) {
		for level := zlib.HuffmanOnly; level <= zlib.BestCompression; level++ {
			t.Run(name+"/"+strconv.Itoa(level), func(t *testing.T) {
				var buf bytes.Buffer

				w, err := zlib.NewWriterLevel(&buf, level)
				if err != nil {
					t.Fatal(err)
				}

				if _, err := w.Write(want); err != nil {
					t.Fatal(err)
				}

				if err := w.Close(); err != nil {
					t.Fatal(err)
				}

				got, err := d.DecompressZlib(nil, buf.Bytes(), 0)
				if err != nil {
					t.Fatal(err)
				}

				if !bytes.Equal(got, want) {
					t.Fatalf("%d bytes, want %d", len(got), len(want))
				}
			})
		}
	}
}

// TestInflateExactCapacity is how pngn calls this: a destination whose capacity
// is already the answer, so nothing is allocated and nothing grows.
func TestInflateExactCapacity(t *testing.T) {
	d := NewDecompressor()

	for name, want := range samples(t) {
		if len(want) == 0 {
			continue
		}

		t.Run(name, func(t *testing.T) {
			src := deflateWith(t, stdflate.DefaultCompression, want)
			dst := make([]byte, 0, len(want))

			got, err := d.Decompress(dst, src, len(want))
			if err != nil {
				t.Fatal(err)
			}

			if !bytes.Equal(got, want) {
				t.Fatalf("%d bytes, want %d", len(got), len(want))
			}

			if cap(got) != cap(dst) {
				t.Fatalf("the destination grew from %d to %d", cap(dst), cap(got))
			}
		})
	}
}

func TestInflateLimit(t *testing.T) {
	d := NewDecompressor()

	want := bytes.Repeat([]byte("abcdefgh"), 4096)
	src := deflateWith(t, stdflate.DefaultCompression, want)

	for _, limit := range []int{1, 17, 4095, len(want) - 1} {
		got, err := d.Decompress(nil, src, limit)

		if !errors.Is(err, ErrLimit) {
			t.Fatalf("limit %d: %v, want ErrLimit", limit, err)
		}

		if len(got) > limit {
			t.Fatalf("limit %d: returned %d bytes", limit, len(got))
		}

		if !bytes.Equal(got, want[:len(got)]) {
			t.Fatalf("limit %d: the returned prefix is wrong", limit)
		}
	}

	if _, err := d.Decompress(nil, src, len(want)); err != nil {
		t.Fatalf("a limit of exactly the output size: %v", err)
	}
}

// TestInflateTruncated feeds every prefix of a real stream. Each must fail
// without panicking and without running away. A truncated header can poison the
// codes, so only a stored stream is held to returning a prefix of the answer.
func TestInflateTruncated(t *testing.T) {
	d := NewDecompressor()

	want := bytes.Repeat([]byte("the quick brown fox "), 512)

	for _, level := range []int{stdflate.NoCompression, stdflate.BestSpeed, stdflate.BestCompression} {
		src := deflateWith(t, level, want)

		for n := range len(src) {
			got, err := d.Decompress(nil, src[:n], 1<<20)
			if err == nil {
				t.Fatalf("level %d prefix %d of %d: no error", level, n, len(src))
			}

			if len(got) > 1<<20 {
				t.Fatalf("level %d prefix %d: %d bytes past the limit", level, n, len(got))
			}

			if level == stdflate.NoCompression && !bytes.Equal(got, want[:min(len(got), len(want))]) {
				t.Fatalf("level %d prefix %d: %d bytes are not a prefix of the answer", level, n, len(got))
			}
		}
	}
}

// TestInflateCorrupt flips every bit of a short stream. The decoder may accept
// or reject; it may not panic, and it may not run away.
func TestInflateCorrupt(t *testing.T) {
	d := NewDecompressor()

	src := deflateWith(t, stdflate.DefaultCompression, bytes.Repeat([]byte("hello world "), 64))

	for i := range src {
		for bit := range 8 {
			bad := bytes.Clone(src)
			bad[i] ^= 1 << bit

			out, err := d.Decompress(nil, bad, 1<<20)
			if err == nil && len(out) > 1<<20 {
				t.Fatalf("byte %d bit %d: %d bytes past the limit", i, bit, len(out))
			}
		}
	}
}

// TestInflateReuse checks that a Decompressor carries no state between streams.
func TestInflateReuse(t *testing.T) {
	d := NewDecompressor()
	all := samples(t)

	for range 3 {
		for name, want := range all {
			src := deflateWith(t, stdflate.DefaultCompression, want)

			got, err := d.Decompress(nil, src, 0)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}

			if !bytes.Equal(got, want) {
				t.Fatalf("%s: %d bytes, want %d", name, len(got), len(want))
			}
		}
	}
}

func FuzzInflate(f *testing.F) {
	for _, p := range samples(f) {
		f.Add(deflateWith(f, stdflate.DefaultCompression, p))
		f.Add(deflateWith(f, stdflate.NoCompression, p))
	}

	// A final stored block of one byte, too short for refill to read a whole
	// word. Rejected as truncated until the rewind stopped counting the zeros
	// refill invents past the end.
	f.Add([]byte("1\x01\x00\xfe\xff0"))

	f.Fuzz(func(t *testing.T, src []byte) {
		got, err := decodeEachLoop(t, src, 1<<22)

		// compress/flate is the oracle: when it reads a stream, so must this,
		// and to the same bytes.
		var buf bytes.Buffer

		_, stdErr := io.Copy(&buf, stdflate.NewReader(bytes.NewReader(src)))

		if stdErr == nil {
			if err != nil {
				t.Fatalf("rejected a stream compress/flate read: %v", err)
			}

			if !bytes.Equal(got, buf.Bytes()) {
				t.Fatalf("%d bytes, compress/flate says %d", len(got), buf.Len())
			}
		}
	})
}

func BenchmarkInflate(b *testing.B) {
	for name, want := range samples(b) {
		if len(want) < 1<<15 {
			continue
		}

		src := deflateWith(b, stdflate.DefaultCompression, want)
		dst := make([]byte, 0, len(want))

		b.Run(name+"/pngn", func(b *testing.B) {
			d := NewDecompressor()
			b.SetBytes(int64(len(want)))

			for b.Loop() {
				if _, err := d.Decompress(dst[:0], src, 0); err != nil {
					b.Fatal(err)
				}
			}
		})

		b.Run(name+"/stdlib", func(b *testing.B) {
			b.SetBytes(int64(len(want)))
			r := stdflate.NewReader(bytes.NewReader(src))

			for b.Loop() {
				r.(stdflate.Resetter).Reset(bytes.NewReader(src), nil)

				if _, err := io.ReadFull(r, dst[:cap(dst)]); err != nil && err != io.EOF {
					b.Fatal(err)
				}
			}
		})
	}
}
