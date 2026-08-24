//go:build riscv64 && riscv64.rva23u64 && !noasm

package pngn

//go:noescape
func filterDiffRVV(dst, a, b []byte) int

//go:noescape
func filterAvgRVV(dst, v, a, b []byte) int

//go:noescape
func filterPaethRVV(dst, v, a, b, c []byte) int

func filterDiffKernel(dst, a, b []byte) int {
	if len(dst) == 0 {
		return 0
	}

	return filterDiffRVV(dst, a, b)
}

func filterAvgKernel(dst, v, a, b []byte) int {
	if len(dst) == 0 {
		return 0
	}

	return filterAvgRVV(dst, v, a, b)
}

func filterPaethKernel(dst, v, a, b, c []byte) int {
	if len(dst) == 0 {
		return 0
	}

	return filterPaethRVV(dst, v, a, b, c)
}
