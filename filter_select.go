//go:build noasm || (!amd64 && !arm64 && !(riscv64 && riscv64.rva23u64))

package pngn

func sumAbsKernel([]byte) (uint64, int) { return 0, 0 }

func sumDiffKernel([]byte, []byte) (uint64, int) { return 0, 0 }

func sumAvgKernel([]byte, []byte, []byte) (uint64, int) { return 0, 0 }

func sumPaethKernel([]byte, []byte, []byte, []byte) (uint64, int) { return 0, 0 }
