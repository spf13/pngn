package pngn

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// encodeImages returns one image of every type the encoder has a path for,
// including the awkward ones: a sub-byte palette, a palette with transparency,
// premultiplied RGBA that is not opaque, and a non-zero origin.
func encodeImages(t testing.TB) map[string]image.Image {
	t.Helper()

	r := rand.New(rand.NewPCG(3, 4))
	rect := image.Rect(0, 0, 37, 23)

	gray := image.NewGray(rect)
	gray16 := image.NewGray16(rect)
	rgba := image.NewRGBA(rect)
	rgbaOpaque := image.NewRGBA(rect)
	rgba64 := image.NewRGBA64(rect)
	nrgba := image.NewNRGBA(rect)
	nrgba64 := image.NewNRGBA64(rect)

	for y := range rect.Dy() {
		for x := range rect.Dx() {
			v := byte(r.UintN(256))
			a := byte(r.UintN(256))

			gray.SetGray(x, y, color.Gray{Y: v})
			gray16.SetGray16(x, y, color.Gray16{Y: uint16(r.UintN(65536))})
			nrgba.SetNRGBA(x, y, color.NRGBA{R: v, G: v ^ 0x5a, B: v ^ 0xa5, A: a})
			nrgba64.SetNRGBA64(x, y, color.NRGBA64{
				R: uint16(r.UintN(65536)), G: uint16(r.UintN(65536)),
				B: uint16(r.UintN(65536)), A: uint16(r.UintN(65536)),
			})
			rgba.SetRGBA(x, y, color.RGBA{R: v & a, G: (v ^ 0x5a) & a, B: (v ^ 0xa5) & a, A: a})
			rgbaOpaque.SetRGBA(x, y, color.RGBA{R: v, G: v ^ 0x5a, B: v ^ 0xa5, A: 0xff})
			rgba64.SetRGBA64(x, y, color.RGBA64{
				R: uint16(r.UintN(30000)), G: uint16(r.UintN(30000)),
				B: uint16(r.UintN(30000)), A: 0xffff,
			})
		}
	}

	images := map[string]image.Image{
		"gray":       gray,
		"gray16":     gray16,
		"rgba":       rgba,
		"rgbaOpaque": rgbaOpaque,
		"rgba64":     rgba64,
		"nrgba":      nrgba,
		"nrgba64":    nrgba64,
	}

	for _, n := range []int{2, 4, 16, 256} {
		pal := make(color.Palette, n)
		for i := range pal {
			pal[i] = color.NRGBA{R: byte(i * 7), G: byte(i * 11), B: byte(i * 13), A: 0xff}
		}

		p := image.NewPaletted(rect, pal)
		for i := range p.Pix {
			p.Pix[i] = byte(r.IntN(n))
		}

		images["paletted"+strconv.Itoa(n)] = p
	}

	// A palette whose first entries are transparent, so tRNS is written and
	// truncated at the last non-opaque index.
	pal := make(color.Palette, 8)
	for i := range pal {
		a := byte(0xff)
		if i < 3 {
			a = byte(i * 40)
		}

		pal[i] = color.NRGBA{R: byte(i * 30), G: byte(i * 20), B: byte(i * 10), A: a}
	}

	pt := image.NewPaletted(rect, pal)
	for i := range pt.Pix {
		pt.Pix[i] = byte(r.IntN(8))
	}

	images["palettedTRNS"] = pt

	// A sub-image, so the encoder has to honour a non-zero origin.
	images["offset"] = nrgba.SubImage(image.Rect(5, 3, 30, 20))

	return images
}

// sameColors compares two images by color rather than by representation, which
// is what a round trip through a PNG preserves.
func sameColors(got, want image.Image) error {
	b := want.Bounds()

	if got.Bounds().Dx() != b.Dx() || got.Bounds().Dy() != b.Dy() {
		return fmt.Errorf("bounds %v, want %v", got.Bounds(), b)
	}

	for y := range b.Dy() {
		for x := range b.Dx() {
			gr, gg, gb, ga := got.At(got.Bounds().Min.X+x, got.Bounds().Min.Y+y).RGBA()
			wr, wg, wb, wa := want.At(b.Min.X+x, b.Min.Y+y).RGBA()

			if gr != wr || gg != wg || gb != wb || ga != wa {
				return fmt.Errorf("pixel (%d, %d) = %v %v %v %v, want %v %v %v %v",
					x, y, gr, gg, gb, ga, wr, wg, wb, wa)
			}
		}
	}

	return nil
}

// stdRoundTrip is what image/png makes of an image after a write and a read.
// It is the reference for the encoder, because a premultiplied *image.RGBA
// cannot survive the trip through the non-premultiplied samples PNG stores, and
// both encoders lose the same precision in the same place.
func stdRoundTrip(t testing.TB, m image.Image) image.Image {
	t.Helper()

	var buf bytes.Buffer

	if err := png.Encode(&buf, m); err != nil {
		t.Fatal(err)
	}

	ref, err := png.Decode(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}

	return ref
}

// TestEncodeRoundTrip is the acceptance test: everything this encodes, both
// decoders read back as image/png would have written and read it.
func TestEncodeRoundTrip(t *testing.T) {
	for name, m := range encodeImages(t) {
		ref := stdRoundTrip(t, m)

		for _, level := range []CompressionLevel{DefaultCompression, NoCompression, BestSpeed, BestCompression} {
			for _, interlace := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%d/%v", name, level, interlace), func(t *testing.T) {
					var buf bytes.Buffer

					opts := &EncodeOptions{CompressionLevel: level, Interlace: interlace}
					if err := Encode(&buf, m, opts); err != nil {
						t.Fatal(err)
					}

					got, err := Decode(bytes.NewReader(buf.Bytes()))
					if err != nil {
						t.Fatalf("pngn could not read its own output: %v", err)
					}

					if err := sameColors(got, ref); err != nil {
						t.Fatalf("pngn: %v", err)
					}

					std, err := png.Decode(bytes.NewReader(buf.Bytes()))
					if err != nil {
						t.Fatalf("image/png could not read the output: %v", err)
					}

					if err := sameColors(std, ref); err != nil {
						t.Fatalf("image/png: %v", err)
					}
				})
			}
		}
	}
}

// TestEncodeFilters holds every filter method to the same round trip, so that
// applyFilter and unfilter stay inverses of each other.
func TestEncodeFilters(t *testing.T) {
	images := encodeImages(t)

	for _, f := range []FilterMethod{FilterAdaptive, FilterNone, FilterSub, FilterUp, FilterAverage, FilterPaeth} {
		for name, m := range images {
			t.Run(fmt.Sprintf("%d/%s", f, name), func(t *testing.T) {
				var buf bytes.Buffer

				if err := Encode(&buf, m, &EncodeOptions{Filter: f}); err != nil {
					t.Fatal(err)
				}

				got, err := png.Decode(bytes.NewReader(buf.Bytes()))
				if err != nil {
					t.Fatal(err)
				}

				if err := sameColors(got, stdRoundTrip(t, m)); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

// TestEncodeMatchesStdlibType checks that a file this writes has the color type
// image/png would have chosen, so a decode and re-encode does not change shape.
func TestEncodeMatchesStdlibType(t *testing.T) {
	for name, m := range encodeImages(t) {
		t.Run(name, func(t *testing.T) {
			var ours, theirs bytes.Buffer

			if err := Encode(&ours, m); err != nil {
				t.Fatal(err)
			}

			if err := png.Encode(&theirs, m); err != nil {
				t.Fatal(err)
			}

			a, err := DecodeConfig(bytes.NewReader(ours.Bytes()))
			if err != nil {
				t.Fatal(err)
			}

			b, err := DecodeConfig(bytes.NewReader(theirs.Bytes()))
			if err != nil {
				t.Fatal(err)
			}

			if fmt.Sprintf("%T", a.ColorModel) != fmt.Sprintf("%T", b.ColorModel) {
				t.Fatalf("color model %T, image/png writes %T", a.ColorModel, b.ColorModel)
			}

			// The IHDR bytes carry the depth and color type.
			if !bytes.Equal(ours.Bytes()[8:8+21], theirs.Bytes()[8:8+21]) {
				t.Fatalf("IHDR %x, image/png writes %x", ours.Bytes()[8:8+21], theirs.Bytes()[8:8+21])
			}
		})
	}
}

// TestEncodeCorpusRoundTrip runs every embedded file through every combination
// of filter, interlace and level, which is where the option sweep lives.
func TestEncodeCorpusRoundTrip(t *testing.T) {
	filters := []FilterMethod{FilterAdaptive, FilterNone, FilterSub, FilterUp, FilterAverage, FilterPaeth}
	levels := []CompressionLevel{DefaultCompression, NoCompression, BestCompression}

	for _, f := range testdataFiles(t) {
		t.Run(filepath.Base(f), func(t *testing.T) {
			data, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}

			src, err := Decode(bytes.NewReader(data))
			if err != nil {
				t.Skipf("not decodable: %v", err)
			}

			for _, filter := range filters {
				for _, level := range levels {
					for _, interlace := range []bool{false, true} {
						var buf bytes.Buffer

						opts := &EncodeOptions{Filter: filter, CompressionLevel: level, Interlace: interlace}
						if err := Encode(&buf, src, opts); err != nil {
							t.Fatalf("%+v: %v", opts, err)
						}

						got, err := Decode(bytes.NewReader(buf.Bytes()))
						if err != nil {
							t.Fatalf("%+v: %v", opts, err)
						}

						if err := sameColors(got, src); err != nil {
							t.Fatalf("%+v: %v", opts, err)
						}
					}
				}
			}
		})
	}
}

func TestEncodeRejects(t *testing.T) {
	m := image.NewGray(image.Rect(0, 0, 4, 4))

	if err := Encode(&bytes.Buffer{}, image.NewGray(image.Rect(0, 0, 0, 4))); err == nil {
		t.Fatal("a zero width image was accepted")
	}

	if err := Encode(&bytes.Buffer{}, m, &EncodeOptions{CompressionLevel: 10}); err == nil {
		t.Fatal("compression level 10 was accepted")
	}

	if err := Encode(&bytes.Buffer{}, m, &EncodeOptions{Filter: 9}); err == nil {
		t.Fatal("filter method 9 was accepted")
	}
}

// TestEncodeConformance re-encodes every corpus file this can decode, both
// interlace ways. TestEncodeCorpusRoundTrip sweeps the options; this sweeps the
// files.
func TestEncodeConformance(t *testing.T) {
	files := conformanceFiles(t)

	kept, skipped := 0, 0

	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}

		src, err := Decode(bytes.NewReader(data))
		if err != nil {
			skipped++

			continue
		}

		kept++

		for _, opts := range []*EncodeOptions{{}, {Interlace: true}} {
			var buf bytes.Buffer

			if err := Encode(&buf, src, opts); err != nil {
				t.Fatalf("%s %+v: %v", f, opts, err)
			}

			got, err := Decode(bytes.NewReader(buf.Bytes()))
			if err != nil {
				t.Fatalf("%s %+v: %v", f, opts, err)
			}

			// The type may legitimately narrow: an NRGBA image whose alpha is
			// all 0xff is written as truecolor, exactly as image/png writes it.
			if err := sameColors(got, src); err != nil {
				t.Fatalf("%s %+v: %v", f, opts, err)
			}

			std, err := png.Decode(bytes.NewReader(buf.Bytes()))
			if err != nil {
				t.Fatalf("%s %+v: image/png: %v", f, opts, err)
			}

			if err := sameColors(std, src); err != nil {
				t.Fatalf("%s %+v: image/png: %v", f, opts, err)
			}
		}
	}

	t.Logf("%d files re-encoded both interlace ways, %d not decodable", kept, skipped)
}

// fullMetadata is one of every chunk this package understands.
func fullMetadata() *Metadata {
	when := time.Date(2026, time.August, 24, 13, 45, 7, 0, time.UTC)
	intent := RelativeColorimetric

	return &Metadata{
		Text: []Text{
			{Keyword: "Software", Value: "CBconvert"},
			{Keyword: "Description", Value: "Thumbnail of x", Compressed: true},
			{Keyword: "Title", Value: "café"},
			{Keyword: "Comment", Value: "世界", International: true, Language: "ja", Translated: "コメント"},
			{Keyword: "Note", Value: "世界 compressed", International: true, Compressed: true},
		},
		Exif:            exifWithOrientation(6),
		ICCProfile:      &ICCProfile{Name: "sRGB profile", Profile: bytes.Repeat([]byte("icc"), 300)},
		Gamma:           45455,
		Chroma:          &Chroma{WhiteX: 31270, WhiteY: 32900, RedX: 64000, RedY: 33000, GreenX: 30000, GreenY: 60000, BlueX: 15000, BlueY: 6000},
		RenderingIntent: &intent,
		CICP:            &CICP{ColorPrimaries: 9, TransferCharacteristics: 16, MatrixCoefficients: 0, FullRange: true},
		MasteringDisplay: &MasteringDisplay{
			RedX: 34000, RedY: 16000, GreenX: 13250, GreenY: 34500, BlueX: 7500, BlueY: 3000,
			WhiteX: 15635, WhiteY: 16450, MaxLuminance: 10000000, MinLuminance: 1,
		},
		ContentLight: &ContentLight{MaxCLL: 10000000, MaxFALL: 4000000},
		Physical:     &Physical{X: 2835, Y: 2835, Unit: UnitMetre},
		Time:         &when,
		SuggestedPalettes: []SuggestedPalette{
			{Name: "eight", Depth: 8, Entries: []SuggestedPaletteEntry{{R: 0xff, G: 0x80, B: 0x40, A: 0xff, Frequency: 7}}},
			{Name: "sixteen", Depth: 16, Entries: []SuggestedPaletteEntry{{R: 0xffff, G: 0x8000, B: 0x4000, A: 0xffff, Frequency: 3}}},
		},
		Unknown: []Chunk{
			{Type: "prVt", Data: []byte("before")},
			{Type: "prWt", Data: []byte("also before")},
			{Type: "prVt", Data: []byte("after"), After: true},
			{Type: "prWt", Data: []byte("also after"), After: true},
			{Type: "prXt", Data: []byte("third after"), After: true},
		},
	}
}

func TestMetadataRoundTrip(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for i := range src.Pix {
		src.Pix[i] = byte(i * 3)
	}

	want := fullMetadata()
	want.SignificantBits = &SignificantBits{Red: 8, Green: 8, Blue: 8, Alpha: 7}
	want.Background = &Background{R: 0xffff, G: 0, B: 0x8000}

	var buf bytes.Buffer
	if err := Encode(&buf, src, &EncodeOptions{Metadata: want}); err != nil {
		t.Fatal(err)
	}

	got, err := DecodeMetadata(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("metadata differs:\n got %+v\nwant %+v", got, want)
	}

	m, err := Decode(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}

	if err := sameColors(m, src); err != nil {
		t.Fatalf("metadata changed the pixels: %v", err)
	}
}

func TestMetadataPaletted(t *testing.T) {
	pal := color.Palette{color.NRGBA{A: 0xff}, color.NRGBA{R: 0xff, A: 0xff}, color.NRGBA{G: 0xff, A: 0xff}}

	src := image.NewPaletted(image.Rect(0, 0, 4, 4), pal)
	for i := range src.Pix {
		src.Pix[i] = byte(i % 3)
	}

	want := &Metadata{
		Background:      &Background{Index: 2},
		Histogram:       []uint16{9, 4, 3},
		SignificantBits: &SignificantBits{Red: 5, Green: 5, Blue: 5},
	}

	var buf bytes.Buffer
	if err := Encode(&buf, src, &EncodeOptions{Metadata: want}); err != nil {
		t.Fatal(err)
	}

	got, err := DecodeMetadata(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("metadata differs:\n got %+v\nwant %+v", got, want)
	}
}

func TestMetadataRejects(t *testing.T) {
	src := image.NewGray(image.Rect(0, 0, 2, 2))

	bad := []Metadata{
		{Text: []Text{{Keyword: "", Value: "x"}}},
		{Text: []Text{{Keyword: " lead", Value: "x"}}},
		{Text: []Text{{Keyword: "trail ", Value: "x"}}},
		{Text: []Text{{Keyword: "two  spaces", Value: "x"}}},
		{Text: []Text{{Keyword: strings.Repeat("k", 80), Value: "x"}}},
		{Text: []Text{{Keyword: "caf世", Value: "x"}}},
		{ICCProfile: &ICCProfile{Name: "", Profile: []byte("p")}},
		{SuggestedPalettes: []SuggestedPalette{{Name: "s", Depth: 4}}},
	}

	for i, m := range bad {
		if err := Encode(io.Discard, src, &EncodeOptions{Metadata: &m}); err == nil {
			t.Fatalf("%d: %+v was accepted", i, m)
		}
	}
}

// TestMetadataCorpusRoundTrip re-encodes every corpus file's metadata and holds
// it to reproducing itself.
func TestMetadataCorpusRoundTrip(t *testing.T) {
	var carried int

	for _, f := range conformanceFiles(t) {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}

		var meta Metadata

		src, err := Decode(bytes.NewReader(data), &Options{Metadata: &meta})
		if err != nil {
			continue
		}

		if meta.Gamma == 0 && meta.ICCProfile == nil && len(meta.Text) == 0 && meta.Physical == nil {
			continue
		}

		meta.SignificantBits, meta.Background, meta.Histogram = nil, nil, nil

		var buf bytes.Buffer
		if err := Encode(&buf, src, &EncodeOptions{Metadata: &meta}); err != nil {
			t.Fatalf("%s: %v", f, err)
		}

		got, err := DecodeMetadata(bytes.NewReader(buf.Bytes()))
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}

		got.SignificantBits, got.Background, got.Histogram = nil, nil, nil

		if !reflect.DeepEqual(got, &meta) {
			t.Fatalf("%s: metadata differs:\n got %+v\nwant %+v", f, got, &meta)
		}

		carried++
	}

	t.Logf("%d files round tripped their metadata", carried)
}

// TestEncodeAllRoundTrip re-encodes every conformance animation and holds the
// result to producing the same frames, delays and loop count.
func TestEncodeAllRoundTrip(t *testing.T) {
	dir := apngDir(t)

	for _, sub := range []string{"valid", "edge"} {
		files, err := filepath.Glob(filepath.Join(dir, sub, "*.png"))
		if err != nil {
			t.Fatal(err)
		}

		for _, f := range files {
			t.Run(filepath.Base(f), func(t *testing.T) {
				data, err := os.ReadFile(f)
				if err != nil {
					t.Fatal(err)
				}

				want, err := DecodeAll(bytes.NewReader(data))
				if err != nil {
					t.Fatal(err)
				}

				var buf bytes.Buffer
				if err := EncodeAll(&buf, want); err != nil {
					t.Fatal(err)
				}

				got, err := DecodeAll(bytes.NewReader(buf.Bytes()))
				if err != nil {
					t.Fatal(err)
				}

				if len(got.Image) != len(want.Image) {
					t.Fatalf("%d frames, want %d", len(got.Image), len(want.Image))
				}

				if got.LoopCount != want.LoopCount {
					t.Fatalf("loop count %d, want %d", got.LoopCount, want.LoopCount)
				}

				for i := range want.Image {
					if got.Delay[i] != want.Delay[i] {
						t.Fatalf("frame %d delay %v, want %v", i, got.Delay[i], want.Delay[i])
					}

					if err := sameColors(got.Image[i], want.Image[i]); err != nil {
						t.Fatalf("frame %d: %v", i, err)
					}
				}

				// A still decoder must see the first frame.
				m, err := Decode(bytes.NewReader(buf.Bytes()))
				if err != nil {
					t.Fatal(err)
				}

				if err := sameColors(m, want.Image[0]); err != nil {
					t.Fatalf("default image: %v", err)
				}
			})
		}
	}
}

func TestEncodeAllRejects(t *testing.T) {
	m := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	other := image.NewNRGBA(image.Rect(0, 0, 5, 4))

	bad := []*PNG{
		nil,
		{},
		{Image: []image.Image{m}},
		{Image: []image.Image{m, other}, Delay: []float64{0, 0}},
		{Image: []image.Image{m}, Delay: []float64{0}, LoopCount: -1},
	}

	for i, a := range bad {
		if err := EncodeAll(io.Discard, a); err == nil {
			t.Fatalf("%d: accepted", i)
		}
	}

	if err := EncodeAll(io.Discard, &PNG{Image: []image.Image{m}, Delay: []float64{0}},
		&EncodeOptions{Interlace: true}); err == nil {
		t.Fatal("interlaced animation accepted")
	}
}

func FuzzEncode(f *testing.F) {
	for _, p := range testdataFiles(f) {
		if data, err := os.ReadFile(p); err == nil {
			f.Add(data, uint8(0), uint8(0), false)
		}
	}

	f.Fuzz(func(t *testing.T, data []byte, level, filter uint8, interlace bool) {
		src, err := Decode(bytes.NewReader(data), &Options{PixelLimit: 1 << 18})
		if err != nil {
			return
		}

		opts := &EncodeOptions{
			CompressionLevel: CompressionLevel(int(level%11) - 1),
			Filter:           FilterMethod(filter % 6),
			Interlace:        interlace,
		}

		var buf bytes.Buffer
		if err := Encode(&buf, src, opts); err != nil {
			t.Fatalf("%+v: %v", opts, err)
		}

		got, err := Decode(bytes.NewReader(buf.Bytes()))
		if err != nil {
			t.Fatalf("%+v: reading back: %v", opts, err)
		}

		if err := sameColors(got, src); err != nil {
			t.Fatalf("%+v: %v", opts, err)
		}
	})
}

// TestApplyFilter proves the forward filter kernels bit-identical to the scalar
// loops they replace, and that every filtered row unfilters back.
func TestApplyFilter(t *testing.T) {
	defer restoreTier()

	for _, tier := range simdTiers() {
		setTier(tier)
		t.Run(tier, func(t *testing.T) { testApplyFilter(t, tier) })
	}
}

func testApplyFilter(t *testing.T, tier string) {
	r := rand.NewChaCha8([32]byte{37})

	for _, ft := range []byte{ftNone, ftSub, ftUp, ftAverage, ftPaeth} {
		for _, bpp := range []int{1, 2, 3, 4, 6, 8} {
			for _, pixels := range []int{0, 1, 2, 3, 4, 5, 7, 8, 15, 16, 17, 100, 511} {
				cur := make([]byte, pixels*bpp)
				prev := make([]byte, len(cur))

				for i := range cur {
					cur[i], prev[i] = byte(r.Uint64()), byte(r.Uint64())
				}

				want := make([]byte, len(cur))
				applyRow(ft, want, cur, prev, bpp)

				got := applyGuarded(t, ft, cur, prev, bpp)
				if !bytes.Equal(got, want) {
					t.Fatalf("filter %d, bpp %d, %d pixels: got %v, want %v", ft, bpp, pixels, got, want)
				}

				back := slices.Clone(got)
				if err := unfilter(ft, back, prev, bpp); err != nil {
					t.Fatal(err)
				}

				if !bytes.Equal(back, cur) {
					t.Fatalf("filter %d, bpp %d, %d pixels: does not unfilter back", ft, bpp, pixels)
				}
			}
		}
	}

	// Every byte value in each of the three neighbour positions.
	for _, ft := range []byte{ftSub, ftUp, ftAverage, ftPaeth} {
		for _, bpp := range []int{3, 4, 6, 8} {
			cur := make([]byte, 256*bpp)
			prev := make([]byte, len(cur))

			for v := range 256 {
				for i := range cur {
					cur[i], prev[i] = byte(i+v), byte(i*7+v)
				}

				want := make([]byte, len(cur))
				applyRow(ft, want, cur, prev, bpp)

				if got := applyGuarded(t, ft, cur, prev, bpp); !bytes.Equal(got, want) {
					t.Fatalf("filter %d, bpp %d, seed %d: rows differ", ft, bpp, v)
				}
			}
		}
	}

	dst, row := make([]byte, 4096), make([]byte, 4096)

	for _, k := range []int{
		filterDiffKernel(dst, row, row),
		filterAvgKernel(dst, row, row, row),
		filterPaethKernel(dst, row, row, row, row),
	} {
		if hasKernel(tier) != (k > 0) {
			t.Fatalf("tier %s took %d bytes", tier, k)
		}
	}
}

// applyGuarded filters one row into a buffer with a guard after it and fails if
// a kernel wrote outside the row it was given.
func applyGuarded(t *testing.T, ft byte, cur, prev []byte, bpp int) []byte {
	t.Helper()

	const guard = 64

	dst := make([]byte, len(cur)+guard)
	for i := range guard {
		dst[len(cur)+i] = 0xA5
	}

	applyFilter(dst[:len(cur)], cur, prev, bpp, ft)

	for i := range guard {
		if dst[len(cur)+i] != 0xA5 {
			t.Fatalf("filter %d, bpp %d, %d bytes: wrote past the row", ft, bpp, len(cur))
		}
	}

	return dst[:len(cur)]
}

// applyRow is applyFilter with no kernel.
func applyRow(ft byte, dst, cur, prev []byte, bpp int) {
	head := min(bpp, len(cur))

	switch ft {
	case ftNone:
		copy(dst, cur)

	case ftSub:
		copy(dst[:head], cur[:head])

		for i := bpp; i < len(cur); i++ {
			dst[i] = cur[i] - cur[i-bpp]
		}

	case ftUp:
		for i := range cur {
			dst[i] = cur[i] - prev[i]
		}

	case ftAverage:
		for i := range head {
			dst[i] = cur[i] - prev[i]/2
		}

		for i := bpp; i < len(cur); i++ {
			dst[i] = cur[i] - byte((int(cur[i-bpp])+int(prev[i]))/2)
		}

	case ftPaeth:
		for i := range head {
			dst[i] = cur[i] - prev[i]
		}

		for i := bpp; i < len(cur); i++ {
			dst[i] = cur[i] - paethRef(cur[i-bpp], prev[i], prev[i-bpp])
		}
	}
}
