//go:build amd64 && !noasm

package flate

import (
	"bytes"
	stdflate "compress/flate"
	"slices"
	"testing"
)

// TestInflateFastLoopMatrix pins the loops the dispatcher offers: the Go loop
// and both assembly forms when the processor can run them, and each of the four
// combinations of the two flags the dispatch reads decodes the same stream to
// the same bytes. Only the BMI2 form needs an instruction set, so the other
// three run everywhere.
func TestInflateFastLoopMatrix(t *testing.T) {
	t.Cleanup(restoreFastLoop)

	want := []string{"go", "asm"}

	if cpuidBMI2() {
		want = append(want, "bmi2")
	}

	if got := fastLoops(); !slices.Equal(got, want) {
		t.Fatalf("loops %v, want %v", got, want)
	}

	wantOut := repeating(5, 1<<13)
	src := deflateWith(t, stdflate.BestSpeed, wantOut)

	for _, asm := range []bool{false, true} {
		for _, bmi2 := range []bool{false, true} {
			if bmi2 && !cpuidBMI2() {
				continue
			}

			fastAsm = asm
			fastBMI2 = bmi2

			got, err := NewDecompressor().Decompress(nil, src, 0)
			if err != nil {
				t.Fatalf("fastAsm %v, fastBMI2 %v: %v", asm, bmi2, err)
			}

			if !bytes.Equal(got, wantOut) {
				t.Fatalf("fastAsm %v, fastBMI2 %v: %d bytes, want %d", asm, bmi2, len(got), len(wantOut))
			}
		}
	}
}
