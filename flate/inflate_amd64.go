//go:build amd64 && !noasm

package flate

// fastAsm selects an assembly loop for Decompressor.fast, and fastBMI2 the one
// that uses BMI2. Tests change them to reach every loop.
var (
	fastAsm  = true
	fastBMI2 = cpuidBMI2()
)

func cpuidBMI2() bool

//go:noescape
func inflateFastAsm(buf []byte, n, end int, src []byte, pos int, bits uint64, nbits uint, litlen *[litlenEnough]uint32, offset *[offsetEnough]uint32) (int, int, uint64, uint, int)

//go:noescape
func inflateFastBMI2(buf []byte, n, end int, src []byte, pos int, bits uint64, nbits uint, litlen *[litlenEnough]uint32, offset *[offsetEnough]uint32) (int, int, uint64, uint, int)

func inflateFastKernel(buf []byte, n, end int, src []byte, pos int, bits uint64, nbits uint, litlen *[litlenEnough]uint32, offset *[offsetEnough]uint32) (int, int, uint64, uint, int) {
	if fastBMI2 {
		return inflateFastBMI2(buf, n, end, src, pos, bits, nbits, litlen, offset)
	}

	return inflateFastAsm(buf, n, end, src, pos, bits, nbits, litlen, offset)
}
