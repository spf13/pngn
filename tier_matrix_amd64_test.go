//go:build amd64 && !noasm

package pngn

import (
	"bytes"
	"image"
	"image/color"
	"slices"
	"testing"
)

// TestTierMatrix pins the kernels the dispatcher offers on this processor: the
// scalar loops, SSE when the processor has it, and AVX2 when it has that. Every
// one of them must encode to the same bytes and decode to the same pixels, so
// that -tags noasm and every GOAMD64 level are covered by running this.
func TestTierMatrix(t *testing.T) {
	t.Cleanup(restoreTier)

	want := []string{"scalar"}

	if cpuidSSE41() {
		want = append(want, "sse")
	}

	if cpuidAVX2() {
		want = append(want, "avx2")
	}

	if got := simdTiers(); !slices.Equal(got, want) {
		t.Fatalf("tiers %v, want %v", got, want)
	}

	src := image.NewRGBA(image.Rect(0, 0, 97, 61))

	for y := range 61 {
		for x := range 97 {
			src.SetRGBA(x, y, color.RGBA{R: uint8(x * 3), G: uint8(y * 5), B: uint8(x ^ y), A: 0xff})
		}
	}

	var first []byte

	for _, tier := range simdTiers() {
		setTier(tier)

		var buf bytes.Buffer

		if err := Encode(&buf, src); err != nil {
			t.Fatalf("%s: %v", tier, err)
		}

		if first == nil {
			first = buf.Bytes()
		} else if !bytes.Equal(first, buf.Bytes()) {
			t.Fatalf("%s: encoded %d bytes, %s encoded %d", tier, len(buf.Bytes()), simdTiers()[0], len(first))
		}

		got, err := Decode(bytes.NewReader(buf.Bytes()))
		if err != nil {
			t.Fatalf("%s: %v", tier, err)
		}

		if err := sameColors(got, src); err != nil {
			t.Fatalf("%s: %v", tier, err)
		}
	}
}
