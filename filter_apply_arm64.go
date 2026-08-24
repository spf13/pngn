//go:build arm64 && !noasm

package pngn

//go:noescape
func filterDiffNEON(dst, a, b []byte) int

//go:noescape
func filterAvgNEON(dst, v, a, b []byte) int

//go:noescape
func filterPaethNEON(dst, v, a, b, c []byte) int

func filterDiffKernel(dst, a, b []byte) int {
	if len(dst) >= 32 {
		return filterDiffNEON(dst, a, b)
	}

	return 0
}

func filterAvgKernel(dst, v, a, b []byte) int {
	if len(dst) >= 16 {
		return filterAvgNEON(dst, v, a, b)
	}

	return 0
}

func filterPaethKernel(dst, v, a, b, c []byte) int {
	if len(dst) >= 16 {
		return filterPaethNEON(dst, v, a, b, c)
	}

	return 0
}
