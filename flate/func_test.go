package flate

import (
	"bytes"
	"compress/zlib"
	"errors"
	"math"
	"testing"
)

func zlibOf(t *testing.T, p []byte) []byte {
	t.Helper()

	var buf bytes.Buffer

	w := zlib.NewWriter(&buf)
	w.Write(p)
	w.Close()

	return buf.Bytes()
}

// TestDecompressZlibFunc checks what fn is handed: output that only grows, at
// least step bytes apart, then the whole of it once with final set.
func TestDecompressZlibFunc(t *testing.T) {
	for name, want := range samples(t) {
		src := zlibOf(t, want)

		for _, step := range []int{1, 100, 4096, 1 << 16, 1 << 30} {
			prefix := []byte("prefix")
			last := len(prefix)
			finals := 0

			got, err := NewDecompressor().DecompressZlibFunc(bytes.Clone(prefix), src, 0, step, func(out []byte, final bool) error {
				if final {
					finals++
				} else if len(out)-last < step {
					t.Fatalf("%s/%d: handed %d bytes after %d", name, step, len(out), last)
				}

				if !bytes.Equal(out[len(prefix):], want[:len(out)-len(prefix)]) {
					t.Fatalf("%s/%d: output differs at %d bytes", name, step, len(out))
				}

				last = len(out)

				return nil
			})
			if err != nil {
				t.Fatalf("%s/%d: %v", name, step, err)
			}

			if finals != 1 || last != len(got) || !bytes.Equal(got[len(prefix):], want) {
				t.Fatalf("%s/%d: %d final calls, last saw %d of %d bytes", name, step, finals, last, len(got))
			}
		}
	}
}

// TestDecompressZlibFuncChanges checks that fn may rewrite what lies before
// the window, and all of it on the final call, without the decoder or the
// checksum seeing the change.
func TestDecompressZlibFuncChanges(t *testing.T) {
	want := samples(t)["far"]
	src := zlibOf(t, want)
	done := 0

	got, err := DecompressZlibFunc(nil, src, len(want), 1000, func(out []byte, final bool) error {
		upto := len(out) - WindowSize
		if final {
			upto = len(out)
		}

		for ; done < upto; done++ {
			out[done] = ^out[done]
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	for i := range got {
		got[i] = ^got[i]
	}

	if !bytes.Equal(got, want) {
		t.Fatal("output differs")
	}
}

func TestDecompressZlibFuncErrors(t *testing.T) {
	want := samples(t)["text"]
	src := zlibOf(t, want)

	stop := errors.New("stop")
	calls := 0

	_, err := DecompressZlibFunc(nil, src, 0, 1000, func([]byte, bool) error {
		if calls++; calls == 3 {
			return stop
		}

		return nil
	})
	if !errors.Is(err, stop) || calls != 3 {
		t.Fatalf("%v after %d calls", err, calls)
	}

	bad := bytes.Clone(src)
	bad[len(bad)-1] ^= 1

	finals := 0

	_, err = DecompressZlibFunc(nil, bad, 0, 1000, func(_ []byte, final bool) error {
		if final {
			finals++
		}

		return nil
	})
	if !errors.Is(err, ErrChecksum) || finals != 1 {
		t.Fatalf("bad checksum: %v, %d final calls", err, finals)
	}

	// A plain call after one with fn must not call it.
	d := NewDecompressor()

	d.DecompressZlibFunc(nil, src, 0, 10, func([]byte, bool) error { return stop })

	if _, err := d.DecompressZlib(nil, src, 0); err != nil {
		t.Fatal(err)
	}
}

// TestDecompressZlibFuncStep checks that a step near math.MaxInt, large enough
// that len(dst)+step or done+step would wrap negative, still hands fn nothing
// before the final call, and that a step of zero or less, which becomes one
// byte, hands it growing output only. The boundary itself is checked on the
// due test, which needs no output of that size.
func TestDecompressZlibFuncStep(t *testing.T) {
	d := NewDecompressor()
	d.fn = func([]byte) error { return nil }

	for _, tc := range []struct {
		emitted, n, step int
		due              bool
	}{
		{0, 0, math.MaxInt, false},
		{math.MaxInt, math.MaxInt, math.MaxInt, false},
		{0, math.MaxInt, math.MaxInt, true},
		{10, 14, 5, false},
		{10, 15, 5, true},
	} {
		d.emitted, d.step = tc.emitted, tc.step

		if got := d.due(tc.n); got != tc.due {
			t.Fatalf("emitted %d, n %d, step %d: due %t, want %t", tc.emitted, tc.n, tc.step, got, tc.due)
		}
	}

	d.fn = nil

	if d.due(math.MaxInt) {
		t.Fatal("due with no fn")
	}

	for name, want := range map[string][]byte{
		"empty": nil,
		"small": bytes.Repeat([]byte("pngn"), 1000),
	} {
		src := zlibOf(t, want)

		for _, step := range []int{math.MaxInt, math.MaxInt - 1, math.MaxInt / 2, 1, 0, -1} {
			prefix := []byte("p")
			last, nonfinal, finals := len(prefix), 0, 0

			got, err := DecompressZlibFunc(bytes.Clone(prefix), src, 0, step, func(out []byte, final bool) error {
				if final {
					finals++
				} else {
					nonfinal++
				}

				if !final && len(out)-last < max(step, 1) {
					t.Fatalf("%s/%d: handed %d bytes after %d", name, step, len(out), last)
				}

				if !bytes.Equal(out[len(prefix):], want[:len(out)-len(prefix)]) {
					t.Fatalf("%s/%d: output differs at %d bytes", name, step, len(out))
				}

				last = len(out)

				return nil
			})
			if err != nil {
				t.Fatalf("%s/%d: %v", name, step, err)
			}

			if finals != 1 || last != len(got) || !bytes.Equal(got[len(prefix):], want) {
				t.Fatalf("%s/%d: %d final calls, last saw %d of %d bytes", name, step, finals, last, len(got))
			}

			if step >= len(want) && nonfinal != 0 {
				t.Fatalf("%s/%d: %d non-final calls", name, step, nonfinal)
			}
		}
	}
}
