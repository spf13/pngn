//go:build arm64 && !noasm

package pngn

//go:noescape
func unfilterSub3NEON(cur []byte) int

//go:noescape
func unfilterSub4NEON(cur []byte) int

//go:noescape
func unfilterSub6NEON(cur []byte) int

//go:noescape
func unfilterSub8NEON(cur []byte) int

//go:noescape
func unfilterUpNEON(cur, prev []byte) int

//go:noescape
func unfilterAvg3NEON(cur, prev []byte) int

//go:noescape
func unfilterAvg4NEON(cur, prev []byte) int

//go:noescape
func unfilterAvg6NEON(cur, prev []byte) int

//go:noescape
func unfilterAvg8NEON(cur, prev []byte) int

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

func unfilterUpKernel(cur, prev []byte) int {
	if len(prev) < len(cur) {
		return 0
	}

	if len(cur) < 32 {
		return 0
	}

	return unfilterUpNEON(cur, prev)
}

func unfilterAvgKernel(cur, prev []byte, bpp int) int {
	if len(prev) < len(cur) {
		return 0
	}

	switch bpp {
	case 3:
		return unfilterAvg3NEON(cur, prev)
	case 4:
		return unfilterAvg4NEON(cur, prev)
	case 6:
		return unfilterAvg6NEON(cur, prev)
	case 8:
		return unfilterAvg8NEON(cur, prev)
	}

	return 0
}

func unfilterSubKernel(cur []byte, bpp int) int {
	switch bpp {
	case 3:
		return unfilterSub3NEON(cur)
	case 4:
		return unfilterSub4NEON(cur)
	case 6:
		return unfilterSub6NEON(cur)
	case 8:
		return unfilterSub8NEON(cur)
	}

	return 0
}
