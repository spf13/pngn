//go:build !amd64 || noasm

package flate

const fastAsm = false

func inflateFastKernel([]byte, int, int, []byte, int, uint64, uint, *[litlenEnough]uint32, *[offsetEnough]uint32) (int, int, uint64, uint, int) {
	panic("unreachable")
}
