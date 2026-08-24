//go:build riscv64 && riscv64.rva23u64 && !noasm

package pngn

//go:noescape
func unfilterSub3RVV(cur []byte) int

//go:noescape
func unfilterSub4RVV(cur []byte) int

//go:noescape
func unfilterSub6RVV(cur []byte) int

//go:noescape
func unfilterSub8RVV(cur []byte) int

//go:noescape
func unfilterUpRVV(cur, prev []byte) int

//go:noescape
func unfilterAvg3RVV(cur, prev []byte) int

//go:noescape
func unfilterAvg4RVV(cur, prev []byte) int

//go:noescape
func unfilterAvg6RVV(cur, prev []byte) int

//go:noescape
func unfilterAvg8RVV(cur, prev []byte) int

//go:noescape
func unfilterPaeth3RVV(cur, prev []byte) int

//go:noescape
func unfilterPaeth4RVV(cur, prev []byte) int

//go:noescape
func unfilterPaeth6RVV(cur, prev []byte) int

//go:noescape
func unfilterPaeth8RVV(cur, prev []byte) int

func unfilterPaethKernel(cur, prev []byte, bpp int) int {
	if len(prev) < len(cur) {
		return 0
	}

	switch bpp {
	case 3:
		return unfilterPaeth3RVV(cur, prev)
	case 4:
		return unfilterPaeth4RVV(cur, prev)
	case 6:
		return unfilterPaeth6RVV(cur, prev)
	case 8:
		return unfilterPaeth8RVV(cur, prev)
	}

	return 0
}

func unfilterUpKernel(cur, prev []byte) int {
	if len(prev) < len(cur) {
		return 0
	}

	if len(cur) == 0 {
		return 0
	}

	return unfilterUpRVV(cur, prev)
}

func unfilterAvgKernel(cur, prev []byte, bpp int) int {
	if len(prev) < len(cur) {
		return 0
	}

	switch bpp {
	case 3:
		return unfilterAvg3RVV(cur, prev)
	case 4:
		return unfilterAvg4RVV(cur, prev)
	case 6:
		return unfilterAvg6RVV(cur, prev)
	case 8:
		return unfilterAvg8RVV(cur, prev)
	}

	return 0
}

func unfilterSubKernel(cur []byte, bpp int) int {
	switch bpp {
	case 3:
		return unfilterSub3RVV(cur)
	case 4:
		return unfilterSub4RVV(cur)
	case 6:
		return unfilterSub6RVV(cur)
	case 8:
		return unfilterSub8RVV(cur)
	}

	return 0
}
