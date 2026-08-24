//go:build amd64 && !noasm

package pngn

//go:noescape
func sumAbsAVX2(p []byte) (uint64, int)

//go:noescape
func sumAbsSSE(p []byte) (uint64, int)

//go:noescape
func sumDiffAVX2(a, b []byte) (uint64, int)

//go:noescape
func sumDiffSSE(a, b []byte) (uint64, int)

//go:noescape
func sumAvgAVX2(v, a, b []byte) (uint64, int)

//go:noescape
func sumAvgSSE(v, a, b []byte) (uint64, int)

//go:noescape
func sumPaethAVX2(v, a, b, c []byte) (uint64, int)

//go:noescape
func sumPaethSSE(v, a, b, c []byte) (uint64, int)

func sumAbsKernel(p []byte) (uint64, int) {
	switch {
	case hasAVX2 && len(p) >= 32:
		return sumAbsAVX2(p)
	case hasSSE4 && len(p) >= 16:
		return sumAbsSSE(p)
	}

	return 0, 0
}

func sumDiffKernel(a, b []byte) (uint64, int) {
	switch {
	case hasAVX2 && len(a) >= 32:
		return sumDiffAVX2(a, b)
	case hasSSE4 && len(a) >= 16:
		return sumDiffSSE(a, b)
	}

	return 0, 0
}

func sumAvgKernel(v, a, b []byte) (uint64, int) {
	switch {
	case hasAVX2 && len(v) >= 32:
		return sumAvgAVX2(v, a, b)
	case hasSSE4 && len(v) >= 16:
		return sumAvgSSE(v, a, b)
	}

	return 0, 0
}

func sumPaethKernel(v, a, b, c []byte) (uint64, int) {
	switch {
	case hasAVX2 && len(v) >= 32:
		return sumPaethAVX2(v, a, b, c)
	case hasSSE4 && len(v) >= 16:
		return sumPaethSSE(v, a, b, c)
	}

	return 0, 0
}
