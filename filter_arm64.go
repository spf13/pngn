//go:build arm64 && !noasm

package pngn

//go:noescape
func unfilterPaeth3NEON(cur, prev []byte) int

//go:noescape
func unfilterPaeth4NEON(cur, prev []byte) int

//go:noescape
func unfilterPaeth6NEON(cur, prev []byte) int

//go:noescape
func unfilterPaeth8NEON(cur, prev []byte) int

func unfilterPaethKernel(cur, prev []byte, bpp int) int {
	if len(prev) < len(cur) {
		return 0
	}

	switch bpp {
	case 3:
		return unfilterPaeth3NEON(cur, prev)
	case 4:
		return unfilterPaeth4NEON(cur, prev)
	case 6:
		return unfilterPaeth6NEON(cur, prev)
	case 8:
		return unfilterPaeth8NEON(cur, prev)
	}

	return 0
}
