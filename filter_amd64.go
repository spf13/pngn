//go:build amd64 && !noasm

package pngn

//go:noescape
func unfilterPaeth3SSE(cur, prev []byte) int

//go:noescape
func unfilterPaeth4SSE(cur, prev []byte) int

//go:noescape
func unfilterPaeth6SSE(cur, prev []byte) int

//go:noescape
func unfilterPaeth8SSE(cur, prev []byte) int

func unfilterPaethKernel(cur, prev []byte, bpp int) int {
	if len(prev) < len(cur) {
		return 0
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
