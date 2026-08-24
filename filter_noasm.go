//go:build noasm || (!amd64 && !arm64 && !(riscv64 && riscv64.rva23u64))

package pngn

func unfilterPaethKernel([]byte, []byte, int) int { return 0 }

func unfilterUpKernel([]byte, []byte) int { return 0 }

func unfilterAvgKernel([]byte, []byte, int) int { return 0 }

func unfilterSubKernel([]byte, int) int { return 0 }
