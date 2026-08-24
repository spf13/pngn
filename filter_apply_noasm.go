//go:build noasm || (!amd64 && !arm64 && !(riscv64 && riscv64.rva23u64))

package pngn

func filterDiffKernel([]byte, []byte, []byte) int { return 0 }

func filterAvgKernel([]byte, []byte, []byte, []byte) int { return 0 }

func filterPaethKernel([]byte, []byte, []byte, []byte, []byte) int { return 0 }
