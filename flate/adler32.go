//go:build noasm || (!amd64 && !arm64 && !(riscv64 && riscv64.rva23u64))

package flate

func adler32Kernel(*[2]uint32, []byte) int { return 0 }
