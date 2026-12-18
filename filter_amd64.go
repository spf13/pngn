//go:build amd64 && !noasm

package pngn

//go:noescape
func unfilterUpAVX2(cur, prev []byte) int

//go:noescape
func unfilterSub3SSE(cur []byte) int

//go:noescape
func unfilterSub4SSE(cur []byte) int

//go:noescape
func unfilterSub6SSE(cur []byte) int

//go:noescape
func unfilterSub8SSE(cur []byte) int

//go:noescape
func unfilterUpSSE(cur, prev []byte) int

//go:noescape
func unfilterAvg3SSE(cur, prev []byte) int

//go:noescape
func unfilterAvg4SSE(cur, prev []byte) int

//go:noescape
func unfilterAvg6SSE(cur, prev []byte) int

//go:noescape
func unfilterAvg8SSE(cur, prev []byte) int

//go:noescape
func unfilterPaeth3SSE(cur, prev []byte) int

//go:noescape
func unfilterPaeth4SSE(cur, prev []byte) int

//go:noescape
func unfilterPaeth3AVX(cur, prev []byte) int

//go:noescape
func unfilterPaeth4AVX(cur, prev []byte) int

//go:noescape
func unfilterPaeth6SSE(cur, prev []byte) int

//go:noescape
func unfilterPaeth8SSE(cur, prev []byte) int

func unfilterPaethKernel(cur, prev []byte, bpp int) int {
	if len(prev) < len(cur) {
		return 0
	}

	switch {
	case bpp == 3 && hasAVX2:
		return unfilterPaeth3AVX(cur, prev)
	case bpp == 4 && hasAVX2:
		return unfilterPaeth4AVX(cur, prev)
	}

	switch bpp {
	case 3:
		return unfilterPaeth3SSE(cur, prev)
	case 4:
		return unfilterPaeth4SSE(cur, prev)
	case 6:
		return unfilterPaeth6SSE(cur, prev)
	case 8:
		return unfilterPaeth8SSE(cur, prev)
	}

	return 0
}

func unfilterUpKernel(cur, prev []byte) int {
	if len(prev) < len(cur) {
		return 0
	}

	switch {
	case hasAVX2 && len(cur) >= 32:
		return unfilterUpAVX2(cur, prev)
	case len(cur) >= 16:
		return unfilterUpSSE(cur, prev)
	}

	return 0
}

func unfilterAvgKernel(cur, prev []byte, bpp int) int {
	if len(prev) < len(cur) {
		return 0
	}

	switch bpp {
	case 3:
		return unfilterAvg3SSE(cur, prev)
	case 4:
		return unfilterAvg4SSE(cur, prev)
	case 6:
		return unfilterAvg6SSE(cur, prev)
	case 8:
		return unfilterAvg8SSE(cur, prev)
	}

	return 0
}

func unfilterSubKernel(cur []byte, bpp int) int {
	switch bpp {
	case 3:
		return unfilterSub3SSE(cur)
	case 4:
		return unfilterSub4SSE(cur)
	case 6:
		return unfilterSub6SSE(cur)
	case 8:
		return unfilterSub8SSE(cur)
	}

	return 0
}
