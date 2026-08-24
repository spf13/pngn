package pngn

import (
	"bytes"
	"compress/zlib"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/gen2brain/pngn/flate"
)

// benchFiles names the corpus files the decode benchmarks run over: three
// photographs and three pieces of screen content, which compress very
// differently and stress different parts of the pipeline.
var benchFiles = []string{
	"kadid10k/I01.png",
	"gb82/city-lossless.png",
	"gb82/bulb-lossless.png",
	"gb82-sc/codec_wiki.png",
	"gb82-sc/graph.png",
	"pngsuite/basn3p08.png",
}

// benchData finds one corpus file by its path within a CONFORMANCE_DIR root.
func benchData(b *testing.B, rel string) []byte {
	b.Helper()

	env := os.Getenv("CONFORMANCE_DIR")
	if env == "" {
		b.Skip("set CONFORMANCE_DIR")
	}

	for _, dir := range filepath.SplitList(env) {
		data, err := os.ReadFile(filepath.Join(dir, rel))
		if err == nil {
			return data
		}
	}

	b.Skipf("%s not found in CONFORMANCE_DIR", rel)

	return nil
}

// benchDataT is benchData for a test rather than a benchmark.
func benchDataT(t *testing.T, rel string) []byte {
	t.Helper()

	env := os.Getenv("CONFORMANCE_DIR")
	if env == "" {
		t.Skip("set CONFORMANCE_DIR")
	}

	for _, dir := range filepath.SplitList(env) {
		data, err := os.ReadFile(filepath.Join(dir, rel))
		if err == nil {
			return data
		}
	}

	t.Skipf("%s not found in CONFORMANCE_DIR", rel)

	return nil
}

func BenchmarkDecode(b *testing.B) {
	for _, rel := range benchFiles {
		data := benchData(b, rel)

		cfg, err := DecodeConfig(bytes.NewReader(data))
		if err != nil {
			b.Fatal(err)
		}

		pixels := int64(cfg.Width * cfg.Height)

		b.Run(filepath.Base(rel)+"/pngn", func(b *testing.B) {
			b.SetBytes(pixels)

			for b.Loop() {
				if _, err := Decode(bytes.NewReader(data)); err != nil {
					b.Fatal(err)
				}
			}
		})

		b.Run(filepath.Base(rel)+"/stdlib", func(b *testing.B) {
			b.SetBytes(pixels)

			for b.Loop() {
				if _, err := png.Decode(bytes.NewReader(data)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkDecodeConfig(b *testing.B) {
	data := benchData(b, "gb82/city-lossless.png")

	b.Run("pngn", func(b *testing.B) {
		for b.Loop() {
			if _, err := DecodeConfig(bytes.NewReader(data)); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("stdlib", func(b *testing.B) {
		for b.Loop() {
			if _, err := png.DecodeConfig(bytes.NewReader(data)); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkPaeth(b *testing.B) {
	cur := make([]byte, 4096)
	prev := make([]byte, 4096)

	for i := range prev {
		prev[i] = byte(i * 7)
		cur[i] = byte(i * 13)
	}

	b.Run("branchless", func(b *testing.B) {
		b.SetBytes(int64(len(cur)))

		for b.Loop() {
			for i := 4; i < len(cur); i++ {
				cur[i] += paeth(cur[i-4], prev[i], prev[i-4])
			}
		}
	})

	b.Run("reference", func(b *testing.B) {
		b.SetBytes(int64(len(cur)))

		for b.Loop() {
			for i := 4; i < len(cur); i++ {
				cur[i] += paethRef(cur[i-4], prev[i], prev[i-4])
			}
		}
	})
}

func BenchmarkEncode(b *testing.B) {
	for _, rel := range benchFiles {
		data := benchData(b, rel)

		m, err := Decode(bytes.NewReader(data))
		if err != nil {
			b.Fatal(err)
		}

		pixels := int64(m.Bounds().Dx() * m.Bounds().Dy())

		for _, level := range []CompressionLevel{DefaultCompression, BestSpeed} {
			name := "default"
			if level == BestSpeed {
				name = "speed"
			}

			b.Run(filepath.Base(rel)+"/"+name+"/pngn", func(b *testing.B) {
				opts := &EncodeOptions{CompressionLevel: level}
				b.SetBytes(pixels)

				for b.Loop() {
					if err := Encode(io.Discard, m, opts); err != nil {
						b.Fatal(err)
					}
				}
			})

			std := &png.Encoder{CompressionLevel: png.DefaultCompression}
			if level == BestSpeed {
				std.CompressionLevel = png.BestSpeed
			}

			b.Run(filepath.Base(rel)+"/"+name+"/stdlib", func(b *testing.B) {
				b.SetBytes(pixels)

				for b.Loop() {
					if err := std.Encode(io.Discard, m); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// TestEncodeSize reports the output size against image/png. It is a report, not
// an assertion: both drive the same compress/flate until M4.
func TestEncodeSize(t *testing.T) {
	var ours, theirs int64

	for _, rel := range benchFiles {
		data := benchDataT(t, rel)

		m, err := Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}

		var a, b bytes.Buffer

		if err := Encode(&a, m); err != nil {
			t.Fatal(err)
		}

		if err := png.Encode(&b, m); err != nil {
			t.Fatal(err)
		}

		ours += int64(a.Len())
		theirs += int64(b.Len())

		t.Logf("%-28s pngn %8d  image/png %8d  %+.2f%%", rel, a.Len(), b.Len(),
			100*float64(a.Len()-b.Len())/float64(b.Len()))
	}

	t.Logf("total: pngn %d, image/png %d, %+.2f%%", ours, theirs,
		100*float64(ours-theirs)/float64(theirs))
}

// TestEncodeLevels reports what each compression level costs and saves over the
// whole benchmark corpus, which is what picking the default turns on.
func TestEncodeLevels(t *testing.T) {
	imgs := make([]image.Image, len(benchFiles))
	std := 0

	for i, rel := range benchFiles {
		m, err := Decode(bytes.NewReader(benchDataT(t, rel)))
		if err != nil {
			t.Fatal(err)
		}

		var buf bytes.Buffer
		if err := png.Encode(&buf, m); err != nil {
			t.Fatal(err)
		}

		imgs[i], std = m, std+buf.Len()
	}

	base := testing.Benchmark(func(b *testing.B) {
		for b.Loop() {
			for _, m := range imgs {
				if err := png.Encode(io.Discard, m); err != nil {
					b.Fatal(err)
				}
			}
		}
	})

	t.Logf("image/png: %8d bytes, %v", std, base.T/time.Duration(base.N))

	for level := CompressionLevel(1); level <= 9; level++ {
		opts := &EncodeOptions{CompressionLevel: level}
		size := 0

		for _, m := range imgs {
			var buf bytes.Buffer
			if err := Encode(&buf, m, opts); err != nil {
				t.Fatal(err)
			}

			size += buf.Len()
		}

		r := testing.Benchmark(func(b *testing.B) {
			for b.Loop() {
				for _, m := range imgs {
					if err := Encode(io.Discard, m, opts); err != nil {
						b.Fatal(err)
					}
				}
			}
		})

		took := r.T / time.Duration(r.N)

		t.Logf("level %d:   %8d bytes (%+.2f%%), %v (%.2fx)", level, size,
			100*float64(size-std)/float64(std), took, float64(base.T/time.Duration(base.N))/float64(took))
	}
}

// rawStream builds the filtered image data of a corpus file, which is what the
// compressor actually sees. It is the input the matchfinder has to be fast on.
func rawStream(b *testing.B, rel string) []byte {
	b.Helper()

	m, err := Decode(bytes.NewReader(benchData(b, rel)))
	if err != nil {
		b.Fatal(err)
	}

	e := encoder{m: m, bounds: m.Bounds()}
	e.pick()

	raw := make([]byte, rawSize(e.cb, e.bounds.Dx(), e.bounds.Dy(), e.interlace))
	e.fill(raw)

	return raw
}

// BenchmarkCompressRaw times the compressor alone, on real filtered PNG rows,
// against the compressor it replaced. This is the number the matchfinder work
// is against; BenchmarkEncode adds the filter selection on top of it.
func BenchmarkCompressRaw(b *testing.B) {
	for _, rel := range benchFiles {
		raw := rawStream(b, rel)
		dst := make([]byte, 0, len(raw)/2+64)

		for _, level := range []int{1, 6, 9} {
			b.Run(filepath.Base(rel)+"/"+strconv.Itoa(level)+"/pngn", func(b *testing.B) {
				c := flate.NewCompressor()
				b.SetBytes(int64(len(raw)))

				for b.Loop() {
					if _, err := c.CompressZlib(dst[:0], raw, level); err != nil {
						b.Fatal(err)
					}
				}
			})

			b.Run(filepath.Base(rel)+"/"+strconv.Itoa(level)+"/stdlib", func(b *testing.B) {
				var buf bytes.Buffer

				w, _ := zlib.NewWriterLevel(&buf, level)
				b.SetBytes(int64(len(raw)))

				for b.Loop() {
					buf.Reset()
					w.Reset(&buf)

					if _, err := w.Write(raw); err != nil {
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
