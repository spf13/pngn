package flate

import (
	"hash/adler32"
	"math/rand/v2"
	"strconv"
	"testing"
)

// adlerLengths covers every boundary a kernel has: empty, under one block, each
// block size and one either side of it, both NMAX edges, and several NMAX blocks.
func adlerLengths() []int {
	lens := []int{0, 1, 2, 3, 15, 16, 17}

	for _, n := range []int{32, 64, 128, 256} {
		lens = append(lens, n-1, n, n+1, 2*n, 3*n+7)
	}

	lens = append(lens,
		adlerNMAX-1, adlerNMAX, adlerNMAX+1,
		2*adlerNMAX, 2*adlerNMAX+37, 5*adlerNMAX+1234,
	)

	return lens
}

// adlerData returns content that drives the accumulators to their extremes as
// well as random content: all 0xff is the worst case for both sums.
func adlerData(t testing.TB, n int, kind string) []byte {
	t.Helper()

	p := make([]byte, n)

	switch kind {
	case "zero":
	case "max":
		for i := range p {
			p[i] = 0xff
		}
	case "ramp":
		for i := range p {
			p[i] = byte(i)
		}
	default:
		r := rand.New(rand.NewPCG(1, uint64(n)))
		for i := range p {
			p[i] = byte(r.UintN(256))
		}
	}

	return p
}

func TestAdler32Scalar(t *testing.T) {
	for _, n := range adlerLengths() {
		for _, kind := range []string{"zero", "max", "ramp", "random"} {
			p := adlerData(t, n, kind)

			if got, want := adler32Scalar(1, p), adler32.Checksum(p); got != want {
				t.Fatalf("len %d %s: got %#08x, want %#08x", n, kind, got, want)
			}
		}
	}
}

func TestAdler32Update(t *testing.T) {
	for _, tier := range simdTiers() {
		t.Run(tier, func(t *testing.T) {
			defer restoreTier()
			setTier(tier)

			for _, n := range adlerLengths() {
				for _, kind := range []string{"zero", "max", "ramp", "random"} {
					p := adlerData(t, n, kind)

					if got, want := Adler32(1, p), adler32.Checksum(p); got != want {
						t.Fatalf("len %d %s: got %#08x, want %#08x", n, kind, got, want)
					}
				}
			}
		})
	}
}

// TestAdler32Incremental checks the running form: a stream split at every
// offset must give the same sum as the whole buffer at once.
func TestAdler32Incremental(t *testing.T) {
	for _, tier := range simdTiers() {
		t.Run(tier, func(t *testing.T) {
			defer restoreTier()
			setTier(tier)

			p := adlerData(t, 4096, "random")
			want := adler32.Checksum(p)

			for split := 0; split <= len(p); split++ {
				got := Adler32(Adler32(1, p[:split]), p[split:])
				if got != want {
					t.Fatalf("split %d: got %#08x, want %#08x", split, got, want)
				}
			}
		})
	}
}

// TestAdler32Kernel pins the kernel bit-identical to the scalar reference and
// checks it reports a consumed count the driver can trust.
func TestAdler32Kernel(t *testing.T) {
	for _, tier := range simdTiers() {
		t.Run(tier, func(t *testing.T) {
			defer restoreTier()
			setTier(tier)

			for _, n := range adlerLengths() {
				if n > adlerNMAX {
					continue
				}

				for _, kind := range []string{"zero", "max", "ramp", "random"} {
					p := adlerData(t, n, kind)
					state := [2]uint32{1, 0}

					got := adler32Kernel(&state, p)
					if got < 0 || got > n {
						t.Fatalf("len %d %s: consumed %d", n, kind, got)
					}

					s1, s2 := uint32(1), uint32(0)
					for _, b := range p[:got] {
						s1 += uint32(b)
						s2 += s1
					}

					if state[0] != s1 || state[1] != s2 {
						t.Fatalf("len %d %s consumed %d: got (%d, %d), want (%d, %d)",
							n, kind, got, state[0], state[1], s1, s2)
					}
				}
			}
		})
	}
}

// TestAdler32NoWrite proves the kernel leaves the state alone when it declines
// the input, which is what lets the driver fall through to the scalar tail.
func TestAdler32NoWrite(t *testing.T) {
	for _, tier := range simdTiers() {
		t.Run(tier, func(t *testing.T) {
			defer restoreTier()
			setTier(tier)

			for n := range 32 {
				state := [2]uint32{0x1234, 0x5678}

				if got := adler32Kernel(&state, make([]byte, n)); got != 0 {
					continue
				}

				if state != [2]uint32{0x1234, 0x5678} {
					t.Fatalf("len %d: kernel wrote %v after consuming nothing", n, state)
				}
			}
		})
	}
}

func BenchmarkAdler32(b *testing.B) {
	for _, n := range []int{64, 1024, 65536, 1 << 20} {
		p := adlerData(b, n, "random")

		for _, tier := range simdTiers() {
			b.Run(strconv.Itoa(n)+"/"+tier, func(b *testing.B) {
				defer restoreTier()
				setTier(tier)

				b.SetBytes(int64(n))

				for b.Loop() {
					sink = Adler32(1, p)
				}
			})
		}

		b.Run(strconv.Itoa(n)+"/stdlib", func(b *testing.B) {
			b.SetBytes(int64(n))

			for b.Loop() {
				sink = adler32.Checksum(p)
			}
		})
	}
}

var sink uint32

// TestAdler32KernelEngaged fails if a kernel declines input it should take. A
// kernel that always returns zero passes every other test in this file.
func TestAdler32KernelEngaged(t *testing.T) {
	for _, tier := range simdTiers() {
		t.Run(tier, func(t *testing.T) {
			defer restoreTier()
			setTier(tier)

			state := [2]uint32{1, 0}
			got := adler32Kernel(&state, adlerData(t, 4096, "random"))

			switch {
			case hasKernel(tier) && got < 4096-64:
				t.Fatalf("kernel consumed %d of 4096", got)
			case !hasKernel(tier) && got != 0:
				t.Fatalf("no kernel expected, but %d bytes were consumed", got)
			}
		})
	}
}
