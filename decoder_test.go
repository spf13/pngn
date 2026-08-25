package pngn

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestPaeth proves the branchless predictor identical to the one the
// specification writes, over every input it can ever be given.
func TestPaeth(t *testing.T) {
	for a := range 256 {
		for b := range 256 {
			for c := range 256 {
				got := paeth(byte(a), byte(b), byte(c))
				if want := paethRef(byte(a), byte(b), byte(c)); got != want {
					t.Fatalf("paeth(%d, %d, %d) = %d, want %d", a, b, c, got, want)
				}
			}
		}
	}
}

// TestUnfilterLeftEdge pins the two identities the row loop relies on: with no
// pixel to the left, Average halves the row above and Paeth becomes Up.
func TestUnfilterLeftEdge(t *testing.T) {
	for bpp := 1; bpp <= 8; bpp++ {
		prev := make([]byte, bpp)
		for i := range prev {
			prev[i] = byte(3*i + 1)
		}

		cur := make([]byte, bpp)
		if err := unfilter(ftAverage, cur, prev, bpp); err != nil {
			t.Fatal(err)
		}

		for i := range cur {
			if want := prev[i] / 2; cur[i] != want {
				t.Fatalf("bpp %d average: cur[%d] = %d, want %d", bpp, i, cur[i], want)
			}
		}

		cur = make([]byte, bpp)
		if err := unfilter(ftPaeth, cur, prev, bpp); err != nil {
			t.Fatal(err)
		}

		if !bytes.Equal(cur, prev) {
			t.Fatalf("bpp %d paeth: %v, want %v", bpp, cur, prev)
		}
	}
}

func TestUnfilterBadType(t *testing.T) {
	if err := unfilter(5, make([]byte, 4), make([]byte, 4), 1); err == nil {
		t.Fatal("filter type 5 was accepted")
	}
}

// diff reports the first difference between two decoded images, including the
// concrete type, which is part of what this package promises to match.
func diff(got, want image.Image) error {
	if fmt.Sprintf("%T", got) != fmt.Sprintf("%T", want) {
		return fmt.Errorf("type %T, want %T", got, want)
	}

	if got.Bounds() != want.Bounds() {
		return fmt.Errorf("bounds %v, want %v", got.Bounds(), want.Bounds())
	}

	if g, ok := got.(*image.Paletted); ok {
		w := want.(*image.Paletted)

		if len(g.Palette) != len(w.Palette) {
			return fmt.Errorf("palette of %d entries, want %d", len(g.Palette), len(w.Palette))
		}

		for i := range g.Palette {
			if g.Palette[i] != w.Palette[i] {
				return fmt.Errorf("palette[%d] = %v, want %v", i, g.Palette[i], w.Palette[i])
			}
		}
	}

	b := want.Bounds()

	// Every type a PNG decodes to carries a Pix, so the whole image is one
	// comparison per row rather than one interface call per pixel.
	if gp, gs, ok := pixOf(got); ok {
		wp, ws, _ := pixOf(want)
		n := min(gs, ws)

		for y := range b.Dy() {
			if !bytes.Equal(gp[y*gs:y*gs+n], wp[y*ws:y*ws+n]) {
				return fmt.Errorf("row %d differs", y)
			}
		}

		return nil
	}

	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if got.At(x, y) != want.At(x, y) {
				return fmt.Errorf("pixel (%d, %d) = %v, want %v", x, y, got.At(x, y), want.At(x, y))
			}
		}
	}

	return nil
}

// pixOf reaches the byte buffer behind any of the image types a PNG decodes to.
func pixOf(m image.Image) ([]byte, int, bool) {
	switch m := m.(type) {
	case *image.Gray:
		return m.Pix, m.Stride, true
	case *image.Gray16:
		return m.Pix, m.Stride, true
	case *image.RGBA:
		return m.Pix, m.Stride, true
	case *image.RGBA64:
		return m.Pix, m.Stride, true
	case *image.NRGBA:
		return m.Pix, m.Stride, true
	case *image.NRGBA64:
		return m.Pix, m.Stride, true
	case *image.Paletted:
		return m.Pix, m.Stride, true
	}

	return nil, 0, false
}

// compareWithStdlib decodes one file both ways and reports what happened, so a
// caller can hold a whole corpus to the same rule.
func compareWithStdlib(data []byte) error {
	want, wantErr := png.Decode(bytes.NewReader(data))
	got, gotErr := Decode(bytes.NewReader(data))

	switch {
	case wantErr != nil && gotErr != nil:
		return nil
	case wantErr != nil:
		return fmt.Errorf("decoded a file image/png rejected: %v", wantErr)
	case gotErr != nil:
		return fmt.Errorf("rejected a file image/png decoded: %w", gotErr)
	}

	return diff(got, want)
}

func testdataFiles(t testing.TB) []string {
	t.Helper()

	files, err := filepath.Glob("testdata/*.png")
	if err != nil || len(files) == 0 {
		t.Fatalf("no testdata: %v", err)
	}

	return files
}

func TestDecodeAgainstStdlib(t *testing.T) {
	for _, f := range testdataFiles(t) {
		t.Run(filepath.Base(f), func(t *testing.T) {
			data, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}

			if err := compareWithStdlib(data); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestDecodeCorrupt holds the x-prefixed pngsuite files to the rule the corpus
// states: they must fail, and none of them may panic.
func TestDecodeCorrupt(t *testing.T) {
	for _, f := range testdataFiles(t) {
		if !strings.HasPrefix(filepath.Base(f), "x") {
			continue
		}

		t.Run(filepath.Base(f), func(t *testing.T) {
			data, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}

			if _, err := Decode(bytes.NewReader(data)); err == nil {
				t.Fatal("decoded a file that is corrupt on purpose")
			}
		})
	}
}

func TestDecodeConfigAgainstStdlib(t *testing.T) {
	for _, f := range testdataFiles(t) {
		t.Run(filepath.Base(f), func(t *testing.T) {
			data, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}

			want, wantErr := png.DecodeConfig(bytes.NewReader(data))
			got, gotErr := DecodeConfig(bytes.NewReader(data))

			if (wantErr != nil) != (gotErr != nil) {
				t.Fatalf("error %v, image/png %v", gotErr, wantErr)
			}

			if wantErr != nil {
				return
			}

			if got.Width != want.Width || got.Height != want.Height {
				t.Fatalf("%dx%d, want %dx%d", got.Width, got.Height, want.Width, want.Height)
			}

			if fmt.Sprintf("%T", got.ColorModel) != fmt.Sprintf("%T", want.ColorModel) {
				t.Fatalf("color model %T, want %T", got.ColorModel, want.ColorModel)
			}
		})
	}
}

// TestRegistered checks that image.Decode reaches this package rather than
// image/png, which is what importing it for side effects is for.
func TestRegistered(t *testing.T) {
	data, err := os.ReadFile("testdata/basn6a08.png")
	if err != nil {
		t.Fatal(err)
	}

	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}

	if format != "png" {
		t.Fatalf("format %q", format)
	}

	want, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}

	if err := diff(img, want); err != nil {
		t.Fatal(err)
	}
}

func TestPixelLimit(t *testing.T) {
	data, err := os.ReadFile("testdata/basn6a08.png")
	if err != nil {
		t.Fatal(err)
	}

	// basn6a08 is 32x32, so a limit of 1023 pixels must reject it and 1024 must not.
	if _, err := Decode(bytes.NewReader(data), &Options{PixelLimit: 1023}); err == nil {
		t.Fatal("the pixel limit did not reject an image above it")
	}

	if _, err := Decode(bytes.NewReader(data), &Options{PixelLimit: 1024}); err != nil {
		t.Fatalf("the pixel limit rejected an image at it: %v", err)
	}

	if _, err := Decode(bytes.NewReader(data), &Options{PixelLimit: -1}); err != nil {
		t.Fatalf("a negative pixel limit rejected an image: %v", err)
	}
}

// conformanceFiles returns every PNG under the corpora named by
// CONFORMANCE_DIR, separated by the platform's list separator.
func conformanceFiles(t testing.TB) []string {
	t.Helper()

	env := os.Getenv("CONFORMANCE_DIR")
	if env == "" {
		t.Skip("set CONFORMANCE_DIR")
	}

	var files []string

	for _, dir := range filepath.SplitList(env) {
		err := filepath.WalkDir(dir, func(path string, e os.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return nil
			}

			// The fuzz corpora name their files by hash, so the signature is
			// the only way to find the PNGs among them.
			if strings.EqualFold(filepath.Ext(path), ".png") || hasSignature(path) {
				files = append(files, path)
			}

			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	if len(files) == 0 {
		t.Skip("no PNG corpus in CONFORMANCE_DIR")
	}

	return files
}

// hasSignature reports whether a file begins with the PNG signature.
func hasSignature(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}

	defer f.Close()

	var head [len(signature)]byte
	if _, err := io.ReadFull(f, head[:]); err != nil {
		return false
	}

	return string(head[:]) == signature
}

// TestConformance holds every PNG in the corpora to the same rule as testdata:
// anything image/png decodes, this decodes identically. Files the two disagree
// about accepting are counted and reported rather than failed, because being
// stricter or laxer than image/png is a decision, not a bug.
func TestConformance(t *testing.T) {
	files := conformanceFiles(t)

	var both, neither, onlyStd, onlyPngn int

	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}

		want, wantErr := png.Decode(bytes.NewReader(data))
		got, gotErr := Decode(bytes.NewReader(data))

		switch {
		case wantErr != nil && gotErr != nil:
			neither++
		case wantErr != nil:
			onlyPngn++
		case gotErr != nil:
			onlyStd++
			t.Errorf("%s: rejected a file image/png decoded: %v", f, gotErr)
		default:
			both++

			if err := diff(got, want); err != nil {
				t.Errorf("%s: %v", f, err)
			}
		}
	}

	t.Logf("%d files: %d decoded by both, %d by neither, %d only by image/png, %d only by pngn",
		len(files), both, neither, onlyStd, onlyPngn)
}

// TestMetadataCorpus holds metadata parsing to the rule that it must never
// change what a decode produces and never fail on a file image/png accepts.
func TestMetadataCorpus(t *testing.T) {
	files := conformanceFiles(t)

	var withText, withExif, withICC, withUnknown, total int

	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}

		want, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			continue
		}

		total++

		var meta Metadata

		got, err := Decode(bytes.NewReader(data), &Options{Metadata: &meta})
		if err != nil {
			t.Fatalf("%s: decode with metadata: %v", f, err)
		}

		if err := diff(got, want); err != nil {
			t.Fatalf("%s: %v", f, err)
		}

		m2, err := DecodeMetadata(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("%s: DecodeMetadata: %v", f, err)
		}

		if len(m2.Text) != len(meta.Text) || len(m2.Unknown) != len(meta.Unknown) {
			t.Fatalf("%s: DecodeMetadata disagrees with Decode", f)
		}

		if len(meta.Text) > 0 {
			withText++
		}

		if len(meta.Exif) > 0 {
			withExif++
		}

		if meta.ICCProfile != nil {
			withICC++
		}

		if len(meta.Unknown) > 0 {
			withUnknown++
		}
	}

	t.Logf("%d files: %d with text, %d with eXIf, %d with iCCP, %d with chunks not interpreted",
		total, withText, withExif, withICC, withUnknown)
}

func TestDecodeExifOrientation(t *testing.T) {
	for _, o := range []int{1, 2, 3, 4, 5, 6, 7, 8} {
		src := image.NewNRGBA(image.Rect(0, 0, 3, 2))
		for y := range 2 {
			for x := range 3 {
				src.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 0, A: 0xff})
			}
		}

		var buf bytes.Buffer

		opts := &EncodeOptions{Metadata: &Metadata{Exif: exifWithOrientation(o)}}
		if err := Encode(&buf, src, opts); err != nil {
			t.Fatal(err)
		}

		x, err := DecodeExif(bytes.NewReader(buf.Bytes()))
		if err != nil {
			t.Fatalf("orientation %d: %v", o, err)
		}

		if x.Orientation != o {
			t.Fatalf("orientation %d read back as %d", o, x.Orientation)
		}

		got, err := Decode(bytes.NewReader(buf.Bytes()), &Options{AutoRotate: true})
		if err != nil {
			t.Fatal(err)
		}

		w, h := 3, 2
		if o >= 5 {
			w, h = 2, 3
		}

		if b := got.Bounds(); b.Dx() != w || b.Dy() != h {
			t.Fatalf("orientation %d: %dx%d, want %dx%d", o, b.Dx(), b.Dy(), w, h)
		}
	}
}

// exifWithOrientation builds the smallest little-endian TIFF stream carrying
// one orientation tag.
func exifWithOrientation(o int) []byte {
	p := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0}
	p = append(p, 0x12, 0x01, 3, 0, 1, 0, 0, 0, byte(o), 0, 0, 0)

	return append(p, 0, 0, 0, 0)
}

// apngCase is one file of the conformance suite and what its README says the
// decoder should do with it.
type apngCase struct {
	name   string
	frames int
	loops  int
	delay  []float64
}

var apngValid = []apngCase{
	{"2frame_simple.png", 2, 0, []float64{0.5, 0.5}},
	{"3frame_rgb.png", 3, 0, nil},
	{"10frame_gradient.png", 10, 0, nil},
	{"dispose_none.png", 3, 0, nil},
	{"dispose_background.png", 3, 0, nil},
	{"dispose_previous.png", 3, 0, nil},
	{"blend_source.png", 3, 0, nil},
	{"blend_over.png", 3, 0, nil},
	{"offset_frames.png", 5, 0, nil},
	{"loop_infinite.png", 2, 0, nil},
	{"loop_once.png", 2, 1, nil},
	{"loop_3times.png", 2, 3, nil},
	{"fast_animation.png", 3, 0, []float64{0.01, 0.01, 0.01}},
	{"slow_animation.png", 3, 0, []float64{2, 2, 2}},
	{"variable_delay.png", 3, 0, []float64{0.1, 0.5, 1}},
	{"rgba_8bit.png", 2, 0, nil},
	{"rgb_8bit.png", 2, 0, nil},
	{"gray_8bit.png", 2, 0, nil},
	{"palette_8bit.png", 3, 0, nil},
	{"default_is_first.png", 2, 0, nil},
	{"default_separate.png", 2, 0, nil},
	{"single_frame.png", 1, 0, nil},
}

var apngEdge = []apngCase{
	{"zero_delay.png", 3, 0, []float64{0, 0, 0}},
	{"many_frames.png", 50, 0, nil},
	{"1x1_animated.png", 3, 0, nil},
}

// TestDecodeExifFull reads every tag the parser knows from one payload.
func TestDecodeExifFull(t *testing.T) {
	data, err := os.ReadFile("testdata/m_exif_full.png")
	if err != nil {
		t.Fatal(err)
	}

	got, err := DecodeExif(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}

	want := Exif{
		Orientation:      6,
		Width:            640,
		Height:           480,
		Make:             "Canon",
		Model:            "EOS 5D",
		Software:         "pngn",
		DateTime:         "2026:08:25 00:30:00",
		DateTimeOriginal: "2026:08:25 00:29:00",
		ExposureTime:     1.0 / 250,
		FNumber:          2.8,
		ISOSpeed:         400,
		FocalLength:      50,
		Flash:            9,
		GPSLatitude:      44 + 48.0/60 + 30.0/3600,
		GPSLongitude:     20 + 27.0/60 + 15.0/3600,
		GPSAltitude:      117,
		Copyright:        "None",
		Artist:           "Milan",
	}

	if math.Abs(got.ExposureTime-want.ExposureTime) > 1e-12 ||
		math.Abs(got.GPSLatitude-want.GPSLatitude) > 1e-9 ||
		math.Abs(got.GPSLongitude-want.GPSLongitude) > 1e-9 {
		t.Fatalf("got %+v, want %+v", *got, want)
	}

	got.ExposureTime, got.GPSLatitude, got.GPSLongitude = want.ExposureTime, want.GPSLatitude, want.GPSLongitude

	if *got != want {
		t.Fatalf("got %+v, want %+v", *got, want)
	}

	if raw, err := RawExif(bytes.NewReader(data)); err != nil || len(raw) == 0 {
		t.Fatalf("RawExif gave %d bytes: %v", len(raw), err)
	}
}

// TestAPNGAgainstApngdis composites every animation with apngdis and compares.
func TestAPNGAgainstApngdis(t *testing.T) {
	if _, err := exec.LookPath("apngdis"); err != nil {
		t.Skip("apngdis not installed")
	}

	for _, f := range apngFiles(t) {
		t.Run(filepath.Base(f), func(t *testing.T) {
			data, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}

			mine, err := DecodeAll(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}

			deep := data[24] == 8

			checkApngdis(t, data, mine, deep)

			var buf bytes.Buffer
			if err := EncodeAll(&buf, mine); err != nil {
				t.Fatal(err)
			}

			checkApngdis(t, buf.Bytes(), mine, deep)
		})
	}
}

// checkApngdis disassembles data and compares every frame and delay with want.
func checkApngdis(t *testing.T, data []byte, want *PNG, deep bool) {
	t.Helper()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.png"), data, 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("apngdis", "a.png", "f")
	cmd.Dir = dir

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("apngdis: %v: %s", err, out)
	}

	frames, err := filepath.Glob(filepath.Join(dir, "f*.png"))
	if err != nil {
		t.Fatal(err)
	}

	num := func(p string) int {
		n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(filepath.Base(p), "f"), ".png"))

		return n
	}

	slices.SortFunc(frames, func(a, b string) int { return num(a) - num(b) })

	if len(frames) > 0 && num(frames[0]) == 0 {
		frames = frames[1:]
	}

	if len(frames) != len(want.Image) {
		t.Fatalf("apngdis found %d frames, want %d", len(frames), len(want.Image))
	}

	for i, p := range frames {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}

		got, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}

		if deep {
			if err := sameColors(got, want.Image[i]); err != nil {
				t.Fatalf("frame %d: %v", i, err)
			}
		} else if got.Bounds() != want.Image[i].Bounds() {
			t.Fatalf("frame %d is %v, want %v", i, got.Bounds(), want.Image[i].Bounds())
		}

		text, err := os.ReadFile(strings.TrimSuffix(p, ".png") + ".txt")
		if err != nil {
			t.Fatal(err)
		}

		var a, b int
		if _, err := fmt.Sscanf(strings.TrimSpace(string(text)), "delay=%d/%d", &a, &b); err != nil {
			t.Fatalf("frame %d delay %q: %v", i, text, err)
		}

		if d := float64(a) / float64(b); math.Abs(d-want.Delay[i]) > 1e-9 {
			t.Fatalf("frame %d delay %v, want %v", i, want.Delay[i], d)
		}
	}
}

// apngFiles lists the embedded animations, and the conformance suite as well
// when CONFORMANCE_DIR names it.
func apngFiles(t *testing.T) []string {
	t.Helper()

	files, err := filepath.Glob("testdata/a_*.png")
	if err != nil || len(files) == 0 {
		t.Fatalf("no embedded animations: %v", err)
	}

	if env := os.Getenv("CONFORMANCE_DIR"); env != "" {
		for _, dir := range filepath.SplitList(env) {
			for _, sub := range []string{"valid", "edge"} {
				more, err := filepath.Glob(filepath.Join(dir, "apng-conformance", sub, "*.png"))
				if err == nil {
					files = append(files, more...)
				}
			}
		}
	}

	return files
}

func apngDir(t *testing.T) string {
	t.Helper()

	env := os.Getenv("CONFORMANCE_DIR")
	if env == "" {
		t.Skip("set CONFORMANCE_DIR")
	}

	for _, dir := range filepath.SplitList(env) {
		p := filepath.Join(dir, "apng-conformance")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}

	t.Skip("no apng-conformance in CONFORMANCE_DIR")

	return ""
}

func TestDecodeAllConformance(t *testing.T) {
	dir := apngDir(t)

	run := func(sub string, cases []apngCase) {
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				f, err := os.Open(filepath.Join(dir, sub, c.name))
				if err != nil {
					t.Fatal(err)
				}

				defer f.Close()

				a, err := DecodeAll(f)
				if err != nil {
					t.Fatalf("%v", err)
				}

				if len(a.Image) != c.frames {
					t.Fatalf("%d frames, want %d", len(a.Image), c.frames)
				}

				if len(a.Delay) != len(a.Image) {
					t.Fatalf("%d delays for %d frames", len(a.Delay), len(a.Image))
				}

				if a.LoopCount != c.loops {
					t.Fatalf("loop count %d, want %d", a.LoopCount, c.loops)
				}

				want := a.Image[0].Bounds()
				for i, m := range a.Image {
					if m.Bounds() != want {
						t.Fatalf("frame %d is %v, want %v", i, m.Bounds(), want)
					}
				}

				for i, d := range c.delay {
					if a.Delay[i] != d {
						t.Fatalf("delay %d is %v, want %v", i, a.Delay[i], d)
					}
				}
			})
		}
	}

	run("valid", apngValid)
	run("edge", apngEdge)
}

func TestDecodeAllRejects(t *testing.T) {
	dir := apngDir(t)

	reject := []string{"bad_sequence.png", "frame_out_of_bounds.png", "truncated_fdat.png", "no_fdat.png"}

	for _, name := range reject {
		f, err := os.Open(filepath.Join(dir, "invalid", name))
		if err != nil {
			t.Fatal(err)
		}

		a, err := DecodeAll(f)
		f.Close()

		if err == nil {
			t.Fatalf("%s: accepted, %d frames", name, len(a.Image))
		}

		if !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrUnsupported) {
			t.Fatalf("%s: %v", name, err)
		}
	}

	// A file with frame chunks but no acTL is a still image, which is what a
	// decoder that does not know APNG sees.
	f, err := os.Open(filepath.Join(dir, "invalid", "missing_actl.png"))
	if err != nil {
		t.Fatal(err)
	}

	defer f.Close()

	a, err := DecodeAll(f)
	if err != nil {
		t.Fatal(err)
	}

	if len(a.Image) != 1 {
		t.Fatalf("missing_actl: %d frames, want 1", len(a.Image))
	}

	// delay_den of zero means 100, so the delay is 500 ms rather than an error.
	g, err := os.Open(filepath.Join(dir, "invalid", "zero_delay_den.png"))
	if err != nil {
		t.Fatal(err)
	}

	defer g.Close()

	b, err := DecodeAll(g)
	if err != nil {
		t.Fatal(err)
	}

	if b.Delay[0] != 0.5 {
		t.Fatalf("zero_delay_den: delay %v, want 0.5", b.Delay[0])
	}
}

// TestDecodeAllStill holds DecodeAll to returning what Decode returns when the
// file carries no animation.
func TestDecodeAllStill(t *testing.T) {
	for _, f := range testdataFiles(t) {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}

		want, err := Decode(bytes.NewReader(data))
		if err != nil {
			continue
		}

		a, err := DecodeAll(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}

		if animated := bytes.Contains(data, []byte("acTL")); !animated {
			if len(a.Image) != 1 {
				t.Fatalf("%s: %d frames, want 1", f, len(a.Image))
			}

			if err := diff(a.Image[0], want); err != nil {
				t.Fatalf("%s: %v", f, err)
			}

			continue
		}

		if len(a.Image) == 0 {
			t.Fatalf("%s: no frames", f)
		}

		if len(a.Image) != len(a.Delay) {
			t.Fatalf("%s: %d frames but %d delays", f, len(a.Image), len(a.Delay))
		}

		b := a.Image[0].Bounds()

		for i, m := range a.Image {
			if m.Bounds() != b {
				t.Fatalf("%s: frame %d is %v, want %v", f, i, m.Bounds(), b)
			}
		}
	}
}

func FuzzDecodeAll(f *testing.F) {
	for _, name := range []string{"testdata"} {
		files, _ := filepath.Glob(filepath.Join(name, "*.png"))
		for _, p := range files {
			if data, err := os.ReadFile(p); err == nil {
				f.Add(data)
			}
		}
	}

	if env := os.Getenv("CONFORMANCE_DIR"); env != "" {
		for _, dir := range filepath.SplitList(env) {
			for _, sub := range []string{"valid", "invalid", "edge"} {
				files, _ := filepath.Glob(filepath.Join(dir, "apng-conformance", sub, "*.png"))
				for _, p := range files {
					if data, err := os.ReadFile(p); err == nil {
						f.Add(data)
					}
				}
			}
		}
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		a, err := DecodeAll(bytes.NewReader(data), &Options{PixelLimit: 1 << 20})
		if err != nil {
			return
		}

		if len(a.Image) != len(a.Delay) {
			t.Fatalf("%d frames, %d delays", len(a.Image), len(a.Delay))
		}

		for _, m := range a.Image {
			if m.Bounds() != a.Image[0].Bounds() {
				t.Fatalf("frame bounds %v and %v", m.Bounds(), a.Image[0].Bounds())
			}
		}
	})
}

// truncate cuts a PNG at a fraction of its length.
func truncate(data []byte, num, den int) []byte {
	return data[:len(data)*num/den]
}

func TestDecodePartial(t *testing.T) {
	for _, f := range testdataFiles(t) {
		if strings.HasPrefix(filepath.Base(f), "x") {
			continue
		}

		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}

		want, err := Decode(bytes.NewReader(data))
		if err != nil {
			continue
		}

		for _, num := range []int{1, 2, 3, 4, 7} {
			short := truncate(data, num, 8)

			// Without the option a truncated file is an error, never a panic.
			if _, err := Decode(bytes.NewReader(short)); err == nil {
				t.Fatalf("%s at %d/8: a truncated file decoded", f, num)
			}

			got, err := Decode(bytes.NewReader(short), &Options{Partial: true})
			if err != nil {
				// Too short to hold a usable header is still an error.
				continue
			}

			if got.Bounds() != want.Bounds() {
				t.Fatalf("%s at %d/8: bounds %v, want %v", f, num, got.Bounds(), want.Bounds())
			}
		}
	}
}

// TestDecodePartialRows holds Partial to returning the rows that did arrive,
// unchanged, rather than an approximation of them.
func TestDecodePartialRows(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 64, 64))

	r := rand.NewChaCha8([32]byte{7})
	for i := range src.Pix {
		src.Pix[i] = byte(r.Uint64())
	}

	var buf bytes.Buffer
	if err := Encode(&buf, src, &EncodeOptions{Filter: FilterNone}); err != nil {
		t.Fatal(err)
	}

	data := buf.Bytes()

	full, err := Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}

	got, err := Decode(bytes.NewReader(truncate(data, 3, 4)), &Options{Partial: true})
	if err != nil {
		t.Fatal(err)
	}

	a := got.(*image.NRGBA)
	b := full.(*image.NRGBA)

	rows := 0

	for y := range 64 {
		o := a.PixOffset(0, y)
		if !bytes.Equal(a.Pix[o:o+64*4], b.Pix[o:o+64*4]) {
			break
		}

		rows++
	}

	if rows < 32 || rows == 64 {
		t.Fatalf("%d of 64 rows survived a 3/4 truncation", rows)
	}

	for y := rows; y < 64; y++ {
		o := a.PixOffset(0, y)
		for _, v := range a.Pix[o : o+64*4] {
			if v != 0 {
				t.Fatalf("row %d past the truncation is not blank", y)
			}
		}
	}

	t.Logf("%d of 64 rows survived a 3/4 truncation", rows)
}

func TestDecodeIgnoreCRC(t *testing.T) {
	src := image.NewGray(image.Rect(0, 0, 8, 8))
	for i := range src.Pix {
		src.Pix[i] = byte(i)
	}

	var buf bytes.Buffer
	if err := Encode(&buf, src); err != nil {
		t.Fatal(err)
	}

	data := buf.Bytes()

	// The IHDR CRC is the four bytes before the next chunk's length.
	data[len(signature)+8+13]++

	if _, err := Decode(bytes.NewReader(data)); err == nil {
		t.Fatal("a bad CRC decoded")
	}

	got, err := Decode(bytes.NewReader(data), &Options{IgnoreCRC: true})
	if err != nil {
		t.Fatal(err)
	}

	if err := diff(got, src); err != nil {
		t.Fatal(err)
	}
}

func FuzzDecode(f *testing.F) {
	for _, p := range testdataFiles(f) {
		if data, err := os.ReadFile(p); err == nil {
			f.Add(data)
		}
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		opts := []*Options{
			{PixelLimit: 1 << 20},
			{PixelLimit: 1 << 20, Partial: true},
			{PixelLimit: 1 << 20, IgnoreCRC: true, Partial: true},
			{PixelLimit: 1 << 20, Metadata: new(Metadata), AutoRotate: true},
		}

		for _, o := range opts {
			m, err := Decode(bytes.NewReader(data), o)
			if err != nil {
				continue
			}

			b := m.Bounds()
			if b.Dx() <= 0 || b.Dy() <= 0 {
				t.Fatalf("decoded %v", b)
			}
		}
	})
}

func FuzzDecodeConfig(f *testing.F) {
	for _, p := range testdataFiles(f) {
		if data, err := os.ReadFile(p); err == nil {
			f.Add(data)
		}
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		cfg, err := DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return
		}

		if cfg.Width <= 0 || cfg.Height <= 0 {
			t.Fatalf("config %dx%d", cfg.Width, cfg.Height)
		}

		if cfg.ColorModel == nil {
			t.Fatal("no color model")
		}
	})
}

// TestSumKernels proves the vector sums bit-identical to the scalar reference.
func TestSumKernels(t *testing.T) {
	defer restoreTier()

	for _, tier := range simdTiers() {
		setTier(tier)
		t.Run(tier, func(t *testing.T) { testSumKernels(t, tier) })
	}
}

func testSumKernels(t *testing.T, tier string) {
	a := make([]byte, 256*256)
	b := make([]byte, 256*256)

	for i := range a {
		a[i] = byte(i >> 8)
		b[i] = byte(i)
	}

	for _, n := range []int{0, 1, 2, 3, 15, 16, 17, 31, 32, 33, 63, 64, 65, 127, 255, 256, 1000, 4096, 65536} {
		if n > len(a) {
			continue
		}

		for _, off := range []int{0, 1, 3, 7} {
			if off+n > len(a) {
				continue
			}

			p, q := a[off:off+n], b[off:off+n]

			if got, want := sumNone(p, math.MaxInt), sumAbsScalar(p); got != want {
				t.Fatalf("sumNone(%d bytes at %d) = %d, want %d", n, off, got, want)
			}

			if got, want := sumUp(p, q, math.MaxInt), sumDiffScalar(p, q); got != want {
				t.Fatalf("sumUp(%d bytes at %d) = %d, want %d", n, off, got, want)
			}

			for _, bpp := range []int{1, 2, 3, 4, 6, 8} {
				if got, want := sumSub(p, bpp, math.MaxInt), subScalar(p, bpp); got != want {
					t.Fatalf("sumSub(%d bytes at %d, bpp %d) = %d, want %d", n, off, bpp, got, want)
				}

				if got, want := sumAverage(p, q, bpp, math.MaxInt), avgScalar(p, q, bpp); got != want {
					t.Fatalf("sumAverage(%d bytes at %d, bpp %d) = %d, want %d", n, off, bpp, got, want)
				}

				if got, want := sumPaeth(p, q, bpp, math.MaxInt), paethScalar(p, q, bpp); got != want {
					t.Fatalf("sumPaeth(%d bytes at %d, bpp %d) = %d, want %d", n, off, bpp, got, want)
				}
			}
		}
	}

	big := bytes.Repeat([]byte{128}, 1<<20)
	if got, want := sumNone(big, math.MaxInt), 128*len(big); got != want {
		t.Fatalf("sumNone of %d saturated bytes = %d, want %d", len(big), got, want)
	}

	// Without this the whole test would pass by never reaching the assembly.
	for _, k := range []int{
		second(sumAbsKernel(big)),
		second(sumDiffKernel(big, big)),
		second(sumAvgKernel(big, big, big)),
		second(sumPaethKernel(big, big, big, big)),
	} {
		if hasKernel(tier) != (k > 0) {
			t.Fatalf("tier %s took %d bytes", tier, k)
		}
	}

	testPaethTriples(t)
}

// testPaethTriples runs every (a, b, c) the predictor can be given through the
// kernel, in blocks, against the scalar sum of the same block.
func testPaethTriples(t *testing.T) {
	const block = 1 << 13

	v := make([]byte, block)
	a := make([]byte, block)
	b := make([]byte, block)
	c := make([]byte, block)

	for base := 0; base < 1<<24; base += block {
		for i := range block {
			n := base + i
			a[i], b[i], c[i] = byte(n>>16), byte(n>>8), byte(n)
			v[i] = byte(n * 7)
		}

		s, k := sumPaethKernel(v, a, b, c)

		got := int(s) + sumPaethScalar(v[k:], a[k:], b[k:], c[k:])
		if want := sumPaethScalar(v, a, b, c); got != want {
			t.Fatalf("triples at %d = %d, want %d", base, got, want)
		}
	}
}

func second(_ uint64, n int) int { return n }

// avgScalar is sumAverage with no kernel and no early-out.
func avgScalar(cur, prev []byte, bpp int) int {
	n := min(bpp, len(cur))
	sum := 0

	for i := range n {
		sum += abs8(cur[i] - prev[i]/2)
	}

	for i := n; i < len(cur); i++ {
		sum += abs8(cur[i] - byte((int(cur[i-bpp])+int(prev[i]))/2))
	}

	return sum
}

// paethScalar is sumPaeth with no kernel and no early-out.
func paethScalar(cur, prev []byte, bpp int) int {
	n := min(bpp, len(cur))
	sum := 0

	for i := range n {
		sum += abs8(cur[i] - prev[i])
	}

	for i := n; i < len(cur); i++ {
		sum += abs8(cur[i] - paeth(cur[i-bpp], prev[i], prev[i-bpp]))
	}

	return sum
}

// subScalar is sumSub with no kernel and no early-out.
func subScalar(cur []byte, bpp int) int {
	n := min(bpp, len(cur))
	sum := sumAbsScalar(cur[:n])

	for i := n; i < len(cur); i++ {
		sum += abs8(cur[i] - cur[i-bpp])
	}

	return sum
}

// TestReadAllSources proves every kind of reader gives the same image, whatever
// path readAll takes for it.
func TestReadAllSources(t *testing.T) {
	data, err := os.ReadFile("testdata/basn6a08.png")
	if err != nil {
		t.Fatal(err)
	}

	want, err := Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}

	f, err := os.Open("testdata/basn6a08.png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	for _, c := range []struct {
		name string
		r    io.Reader
		fail bool
	}{
		{"file", f, false},
		{"bytes.Reader", bytes.NewReader(data), false},
		{"plain reader", struct{ io.Reader }{bytes.NewReader(data)}, false},
		{"seeker at end", io.NewSectionReader(bytes.NewReader(data), int64(len(data)), 0), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			if s, ok := c.r.(io.Seeker); ok && c.name == "file" {
				if _, err := s.Seek(0, io.SeekStart); err != nil {
					t.Fatal(err)
				}
			}

			got, err := Decode(c.r)
			if c.fail {
				if err == nil {
					t.Fatal("want an error from an exhausted reader")
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s decoded differently", c.name)
			}
		})
	}

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}

	var head [8]byte
	if _, err := io.ReadFull(f, head[:]); err != nil {
		t.Fatal(err)
	}

	rest, err := readAll(f)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(rest, data[8:]) {
		t.Fatalf("readAll from offset 8 gave %d bytes, want %d", len(rest), len(data)-8)
	}
}

// TestUnfilter proves the reconstruction kernels bit-identical to the scalar
// loops they replace.
func TestUnfilter(t *testing.T) {
	defer restoreTier()

	for _, tier := range simdTiers() {
		setTier(tier)
		t.Run(tier, func(t *testing.T) { testUnfilter(t, tier) })
	}
}

func testUnfilter(t *testing.T, tier string) {
	r := rand.NewChaCha8([32]byte{23})

	for _, ft := range []byte{ftSub, ftUp, ftAverage, ftPaeth} {
		for _, bpp := range []int{1, 2, 3, 4, 6, 8} {
			for _, pixels := range []int{0, 1, 2, 3, 4, 5, 7, 8, 15, 16, 17, 100, 511} {
				cur := make([]byte, pixels*bpp)
				prev := make([]byte, len(cur))

				for i := range cur {
					cur[i], prev[i] = byte(r.Uint64()), byte(r.Uint64())
				}

				want := slices.Clone(cur)
				unfilterRow(ft, want, prev, bpp)

				got := unfilterGuarded(t, ft, cur, prev, bpp)
				if !bytes.Equal(got, want) {
					t.Fatalf("filter %d, bpp %d, %d pixels: got %v, want %v", ft, bpp, pixels, got, want)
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

				want := slices.Clone(cur)
				unfilterRow(ft, want, prev, bpp)

				got := unfilterGuarded(t, ft, cur, prev, bpp)
				if !bytes.Equal(got, want) {
					t.Fatalf("filter %d, bpp %d, seed %d: rows differ", ft, bpp, v)
				}
			}
		}
	}

	row := make([]byte, 4096)

	for _, k := range []int{
		unfilterPaethKernel(row, row, 4),
		unfilterAvgKernel(row, row, 4),
		unfilterSubKernel(row, 4),
		unfilterUpKernel(row, row),
	} {
		if hasBaseKernel() != (k > 0) {
			t.Fatalf("tier %s took %d bytes", tier, k)
		}
	}
}

// unfilterGuarded reconstructs one row with a guard after it and after prev,
// and fails if a kernel wrote outside the row it was given.
func unfilterGuarded(t *testing.T, ft byte, cur, prev []byte, bpp int) []byte {
	t.Helper()

	const guard = 64

	row := make([]byte, len(cur)+guard)
	copy(row, cur)

	above := make([]byte, len(prev)+guard)
	copy(above, prev)

	for i := range guard {
		row[len(cur)+i], above[len(prev)+i] = 0xA5, 0x5A
	}

	if err := unfilter(ft, row[:len(cur)], above[:len(prev)], bpp); err != nil {
		t.Fatalf("filter %d, bpp %d, %d bytes: %v", ft, bpp, len(cur), err)
	}

	for i := range guard {
		if row[len(cur)+i] != 0xA5 || above[len(prev)+i] != 0x5A {
			t.Fatalf("filter %d, bpp %d, %d bytes: wrote past the row", ft, bpp, len(cur))
		}
	}

	return row[:len(cur)]
}

// unfilterRow is unfilter with no kernel.
func unfilterRow(ft byte, cur, prev []byte, bpp int) {
	head := min(bpp, len(cur))

	switch ft {
	case ftSub:
		for i := bpp; i < len(cur); i++ {
			cur[i] += cur[i-bpp]
		}

	case ftUp:
		for i := range cur {
			cur[i] += prev[i]
		}

	case ftAverage:
		for i := range head {
			cur[i] += prev[i] / 2
		}

		for i := bpp; i < len(cur); i++ {
			cur[i] += byte((int(cur[i-bpp]) + int(prev[i])) / 2)
		}

	case ftPaeth:
		for i := range head {
			cur[i] += prev[i]
		}

		for i := bpp; i < len(cur); i++ {
			cur[i] += paethRef(cur[i-bpp], prev[i], prev[i-bpp])
		}
	}
}

func TestSumKernelsRandom(t *testing.T) {
	defer restoreTier()

	for _, tier := range simdTiers() {
		setTier(tier)
		t.Run(tier, testSumKernelsRandom)
	}
}

func testSumKernelsRandom(t *testing.T) {
	r := rand.NewChaCha8([32]byte{11})

	a := make([]byte, 4099)
	b := make([]byte, 4099)

	for range 200 {
		for i := range a {
			a[i] = byte(r.Uint64())
			b[i] = byte(r.Uint64())
		}

		n := int(r.Uint64() % uint64(len(a)+1))
		p, q := a[:n], b[:n]

		if got, want := sumNone(p, math.MaxInt), sumAbsScalar(p); got != want {
			t.Fatalf("sumNone(%d) = %d, want %d", n, got, want)
		}

		if got, want := sumUp(p, q, math.MaxInt), sumDiffScalar(p, q); got != want {
			t.Fatalf("sumUp(%d) = %d, want %d", n, got, want)
		}

		for _, bpp := range []int{1, 3, 4, 8} {
			if got, want := sumSub(p, bpp, math.MaxInt), subScalar(p, bpp); got != want {
				t.Fatalf("sumSub(%d, bpp %d) = %d, want %d", n, bpp, got, want)
			}

			if got, want := sumAverage(p, q, bpp, math.MaxInt), avgScalar(p, q, bpp); got != want {
				t.Fatalf("sumAverage(%d, bpp %d) = %d, want %d", n, bpp, got, want)
			}

			if got, want := sumPaeth(p, q, bpp, math.MaxInt), paethScalar(p, q, bpp); got != want {
				t.Fatalf("sumPaeth(%d, bpp %d) = %d, want %d", n, bpp, got, want)
			}
		}
	}
}

// TestAnimated covers the acTL scan against every file of the corpus, with
// DecodeAll's own frame count as the oracle.
func TestAnimated(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "*.png"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no corpus: %v", err)
	}

	var apng, still int
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}

		got, aerr := Animated(bytes.NewReader(data))
		anim, derr := DecodeAll(bytes.NewReader(data))

		if aerr != nil {
			if derr == nil {
				t.Errorf("%s: Animated says %v but DecodeAll read it", f, aerr)
			}

			continue
		}

		if derr != nil {
			continue
		}

		if want := len(anim.Image) > 1; want && !got {
			t.Errorf("%s: Animated false, but DecodeAll made %d frames", f, len(anim.Image))
		}

		if got {
			apng++
		} else {
			still++
		}
	}

	if apng == 0 || still == 0 {
		t.Fatalf("%d animated and %d still, want both kinds", apng, still)
	}
	t.Logf("%d animated, %d still", apng, still)
}

func TestAnimatedNotPNG(t *testing.T) {
	for _, c := range []struct{ name, data string }{
		{"empty", ""},
		{"short", "\x89PNG"},
		{"jpeg", "\xff\xd8\xff\xe0"},
	} {
		if _, err := Animated(strings.NewReader(c.data)); err == nil {
			t.Errorf("%s: no error", c.name)
		}
	}

	// A truncated PNG is a still image, not an error.
	if got, err := Animated(strings.NewReader(signature + "\x00\x00")); err != nil || got {
		t.Errorf("truncated gave %v %v, want false and no error", got, err)
	}
}
