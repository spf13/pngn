//go:build riscv64 && riscv64.rva23u64 && !noasm

package pngn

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
