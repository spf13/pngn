//go:build riscv64 && riscv64.rva23u64 && !noasm

package pngn

//go:noescape
func sumAbsRVV(p []byte) (uint64, int)

//go:noescape
func sumDiffRVV(a, b []byte) (uint64, int)

//go:noescape
func sumAvgRVV(v, a, b []byte) (uint64, int)

//go:noescape
func sumPaethRVV(v, a, b, c []byte) (uint64, int)

func sumAbsKernel(p []byte) (uint64, int) {
	if len(p) >= 16 {
		return sumAbsRVV(p)
	}

	return 0, 0
}

func sumDiffKernel(a, b []byte) (uint64, int) {
	if len(a) >= 16 {
		return sumDiffRVV(a, b)
	}

	return 0, 0
}

func sumAvgKernel(v, a, b []byte) (uint64, int) {
	if len(v) >= 16 {
		return sumAvgRVV(v, a, b)
	}

	return 0, 0
}

func sumPaethKernel(v, a, b, c []byte) (uint64, int) {
	if len(v) >= 16 {
		return sumPaethRVV(v, a, b, c)
	}

	return 0, 0
}
