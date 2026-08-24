//go:build riscv64 && riscv64.rva23u64 && !noasm

package flate

//go:noescape
func adler32RVV(state *[2]uint32, p []byte) int

func adler32Kernel(state *[2]uint32, p []byte) int {
	return adler32RVV(state, p)
}
