package flate

import (
	"bytes"
	stdflate "compress/flate"
	"errors"
	"math/rand/v2"
	"strconv"
	"testing"
)

// periodic repeats patterns of every period from one to twenty, in runs long
// and short, so that matches reach every distance the copy has a case for.
func periodic() []byte {
	r := rand.New(rand.NewPCG(3, 4))

	var b []byte

	for period := 1; period <= 20; period++ {
		for _, run := range []int{3, 7, 8, 9, 15, 16, 17, 31, 64, 258, 600} {
			pat := make([]byte, period)
			for i := range pat {
				pat[i] = byte(r.UintN(256))
			}

			for i := range run {
				b = append(b, pat[i%period])
			}

			b = append(b, byte(r.UintN(256)), byte(r.UintN(256)))
		}
	}

	return b
}

// decodeEachLoop decompresses src once with each fast loop this machine can
// run, and fails unless they agree on the output and the error.
func decodeEachLoop(t *testing.T, src []byte, limit int) ([]byte, error) {
	t.Helper()

	defer restoreFastLoop()

	var first []byte
	var firstErr error

	loops := fastLoops()

	for i, loop := range loops {
		setFastLoop(loop)

		got, err := NewDecompressor().Decompress(nil, src, limit)

		if i == 0 {
			first, firstErr = got, err

			continue
		}

		if !errors.Is(err, firstErr) || !bytes.Equal(got, first) {
			t.Fatalf("%s: %d bytes, %v; %s: %d bytes, %v", loops[0], len(first), firstErr, loop, len(got), err)
		}
	}

	return first, firstErr
}

// TestInflateFastLoops checks the fast loops against each other and against
// what was compressed, at every level.
func TestInflateFastLoops(t *testing.T) {
	all := samples(t)
	all["periodic"] = periodic()

	for name, want := range all {
		for level := stdflate.HuffmanOnly; level <= stdflate.BestCompression; level++ {
			t.Run(name+"/"+strconv.Itoa(level), func(t *testing.T) {
				got, err := decodeEachLoop(t, deflateWith(t, level, want), 0)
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

// TestInflateFastLoopsCorrupt flips bits all through a stream that spends
// most of its time in the fast loop. The loops must fail the same way.
func TestInflateFastLoopsCorrupt(t *testing.T) {
	src := deflateWith(t, stdflate.DefaultCompression, periodic()[:1<<13])

	for i := 0; i < len(src); i += 7 {
		for bit := range 8 {
			bad := bytes.Clone(src)
			bad[i] ^= 1 << bit

			decodeEachLoop(t, bad, 1<<20)
		}
	}
}
