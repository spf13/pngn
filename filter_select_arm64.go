//go:build arm64 && !noasm

package pngn

//go:noescape
func sumAbsNEON(p []byte) (uint64, int)

//go:noescape
func sumDiffNEON(a, b []byte) (uint64, int)

//go:noescape
func sumAvgNEON(v, a, b []byte) (uint64, int)

//go:noescape
func sumPaethNEON(v, a, b, c []byte) (uint64, int)

func sumAbsKernel(p []byte) (uint64, int) {
	if len(p) >= 16 {
		return sumAbsNEON(p)
	}

	return 0, 0
}

func sumDiffKernel(a, b []byte) (uint64, int) {
	if len(a) >= 16 {
		return sumDiffNEON(a, b)
	}

	return 0, 0
}

func sumAvgKernel(v, a, b []byte) (uint64, int) {
	if len(v) >= 16 {
		return sumAvgNEON(v, a, b)
	}

	return 0, 0
}

func sumPaethKernel(v, a, b, c []byte) (uint64, int) {
	if len(v) >= 16 {
		return sumPaethNEON(v, a, b, c)
	}

	return 0, 0
}
