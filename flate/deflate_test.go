package flate

import (
	"bytes"
	stdflate "compress/flate"
	"compress/zlib"
	"errors"
	"io"
	"strconv"
	"testing"
)

// TestDeflateRoundTrip is the acceptance test: everything this writes, both
// decompressors read back byte for byte.
func TestDeflateRoundTrip(t *testing.T) {
	c := NewCompressor()
	d := NewDecompressor()

	for name, want := range samples(t) {
		for level := range 10 {
			t.Run(name+"/"+strconv.Itoa(level), func(t *testing.T) {
				src, err := c.Compress(nil, want, level)
				if err != nil {
					t.Fatal(err)
				}

				got, err := d.Decompress(nil, src, 0)
				if err != nil {
					t.Fatalf("%d bytes in, %d out: %v", len(src), len(got), err)
				}

				if !bytes.Equal(got, want) {
					t.Fatalf("pngn read back %d bytes, want %d", len(got), len(want))
				}

				var buf bytes.Buffer

				if _, err := io.Copy(&buf, stdflate.NewReader(bytes.NewReader(src))); err != nil {
					t.Fatalf("compress/flate: %v", err)
				}

				if !bytes.Equal(buf.Bytes(), want) {
					t.Fatalf("compress/flate read back %d bytes, want %d", buf.Len(), len(want))
				}
			})
		}
	}
}

func TestDeflateZlibRoundTrip(t *testing.T) {
	c := NewCompressor()

	for name, want := range samples(t) {
		for level := range 10 {
			t.Run(name+"/"+strconv.Itoa(level), func(t *testing.T) {
				src, err := c.CompressZlib(nil, want, level)
				if err != nil {
					t.Fatal(err)
				}

				zr, err := zlib.NewReader(bytes.NewReader(src))
				if err != nil {
					t.Fatal(err)
				}

				var buf bytes.Buffer

				if _, err := io.Copy(&buf, zr); err != nil {
					t.Fatalf("compress/zlib: %v", err)
				}

				if !bytes.Equal(buf.Bytes(), want) {
					t.Fatalf("read back %d bytes, want %d", buf.Len(), len(want))
				}

				got, err := DecompressZlib(nil, src, 0)
				if err != nil {
					t.Fatal(err)
				}

				if !bytes.Equal(got, want) {
					t.Fatalf("pngn read back %d bytes, want %d", len(got), len(want))
				}
			})
		}
	}
}

// TestDeflateAppends checks that the destination is appended to rather than
// replaced, which is how pngn hands it a buffer that already holds a header.
func TestDeflateAppends(t *testing.T) {
	prefix := []byte("keep me")

	out, err := Compress(bytes.Clone(prefix), []byte("hello hello hello"), 6)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.HasPrefix(out, prefix) {
		t.Fatalf("the prefix was lost: %q", out[:len(prefix)])
	}

	got, err := Decompress(nil, out[len(prefix):], 0)
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != "hello hello hello" {
		t.Fatalf("%q", got)
	}
}

func TestDeflateLevel(t *testing.T) {
	for _, level := range []int{-1, 10, 100} {
		if _, err := Compress(nil, []byte("x"), level); !errors.Is(err, ErrLevel) {
			t.Fatalf("level %d: %v, want ErrLevel", level, err)
		}

		if _, err := CompressZlib(nil, []byte("x"), level); !errors.Is(err, ErrLevel) {
			t.Fatalf("level %d zlib: %v, want ErrLevel", level, err)
		}
	}
}

// TestDeflateReuse checks that a Compressor carries no state between streams.
func TestDeflateReuse(t *testing.T) {
	c := NewCompressor()
	d := NewDecompressor()
	all := samples(t)

	for range 3 {
		for level := range 10 {
			for name, want := range all {
				src, err := c.Compress(nil, want, level)
				if err != nil {
					t.Fatal(err)
				}

				got, err := d.Decompress(nil, src, 0)
				if err != nil {
					t.Fatalf("%s level %d: %v", name, level, err)
				}

				if !bytes.Equal(got, want) {
					t.Fatalf("%s level %d: %d bytes, want %d", name, level, len(got), len(want))
				}
			}
		}
	}
}

func FuzzDeflateRoundTrip(f *testing.F) {
	for _, p := range samples(f) {
		f.Add(p, 6)
	}

	f.Add([]byte{}, 0)
	f.Add([]byte{0}, 1)

	f.Fuzz(func(t *testing.T, src []byte, level int) {
		if level < 0 || level > 9 {
			t.Skip()
		}

		out, err := Compress(nil, src, level)
		if err != nil {
			t.Fatal(err)
		}

		got, err := Decompress(nil, out, 0)
		if err != nil {
			t.Fatalf("%d bytes at level %d: %v", len(src), level, err)
		}

		if !bytes.Equal(got, src) {
			t.Fatalf("%d bytes back, want %d", len(got), len(src))
		}

		var buf bytes.Buffer

		if _, err := io.Copy(&buf, stdflate.NewReader(bytes.NewReader(out))); err != nil {
			t.Fatalf("compress/flate: %v", err)
		}

		if !bytes.Equal(buf.Bytes(), src) {
			t.Fatalf("compress/flate read back %d bytes, want %d", buf.Len(), len(src))
		}
	})
}

// TestDeflateSize reports the output size against compress/flate.
func TestDeflateSize(t *testing.T) {
	c := NewCompressor()

	for level := 1; level <= 9; level++ {
		var ours, theirs int

		for _, want := range samples(t) {
			out, err := c.Compress(nil, want, level)
			if err != nil {
				t.Fatal(err)
			}

			ours += len(out)
			theirs += len(deflateWith(t, level, want))
		}

		t.Logf("level %d: pngn %d, compress/flate %d, %+.2f%%", level, ours, theirs,
			100*float64(ours-theirs)/float64(theirs))
	}
}

func BenchmarkDeflate(b *testing.B) {
	for name, want := range samples(b) {
		if len(want) < 1<<15 {
			continue
		}

		for _, level := range []int{1, 6, 9} {
			b.Run(name+"/"+strconv.Itoa(level)+"/pngn", func(b *testing.B) {
				c := NewCompressor()
				dst := make([]byte, 0, len(want))
				b.SetBytes(int64(len(want)))

				for b.Loop() {
					if _, err := c.Compress(dst[:0], want, level); err != nil {
						b.Fatal(err)
					}
				}
			})

			b.Run(name+"/"+strconv.Itoa(level)+"/stdlib", func(b *testing.B) {
				var buf bytes.Buffer

				w, _ := stdflate.NewWriter(&buf, level)
				b.SetBytes(int64(len(want)))

				for b.Loop() {
					buf.Reset()
					w.Reset(&buf)

					if _, err := w.Write(want); err != nil {
						b.Fatal(err)
					}

					if err := w.Close(); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
