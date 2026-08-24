//go:build amd64 && !noasm

package pngn

//go:noescape
func filterDiffAVX2(dst, a, b []byte) int

//go:noescape
func filterDiffSSE(dst, a, b []byte) int

//go:noescape
func filterAvgAVX2(dst, v, a, b []byte) int

//go:noescape
func filterAvgSSE(dst, v, a, b []byte) int

//go:noescape
func filterPaethAVX2(dst, v, a, b, c []byte) int

//go:noescape
func filterPaethSSE(dst, v, a, b, c []byte) int

func filterDiffKernel(dst, a, b []byte) int {
	switch {
	case hasAVX2 && len(dst) >= 32:
		return filterDiffAVX2(dst, a, b)
	case hasSSE4 && len(dst) >= 16:
		return filterDiffSSE(dst, a, b)
	}

	return 0
}

func filterAvgKernel(dst, v, a, b []byte) int {
	switch {
	case hasAVX2 && len(dst) >= 32:
		return filterAvgAVX2(dst, v, a, b)
	case hasSSE4 && len(dst) >= 16:
		return filterAvgSSE(dst, v, a, b)
	}

	return 0
}

func filterPaethKernel(dst, v, a, b, c []byte) int {
	switch {
	case hasAVX2 && len(dst) >= 32:
		return filterPaethAVX2(dst, v, a, b, c)
	case hasSSE4 && len(dst) >= 16:
		return filterPaethSSE(dst, v, a, b, c)
	}

	return 0
}
