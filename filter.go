package pngn

import "math"

// Filter types for filter method 0.
const (
	ftNone    = 0
	ftSub     = 1
	ftUp      = 2
	ftAverage = 3
	ftPaeth   = 4
)

// unfilter reconstructs cur in place. prev is the row above, all zero for the
// first row of a pass, and bpp the byte distance to the pixel on the left.
func unfilter(ft byte, cur, prev []byte, bpp int) error {
	switch ft {
	case ftNone:

	case ftSub:
		i := max(unfilterSubKernel(cur, bpp), bpp)

		for ; i < len(cur); i++ {
			cur[i] += cur[i-bpp]
		}

	case ftUp:
		i := unfilterUpKernel(cur, prev)

		for ; i < len(cur); i++ {
			cur[i] += prev[i]
		}

	case ftAverage:
		i := unfilterAvgKernel(cur, prev, bpp)

		for ; i < bpp && i < len(cur); i++ {
			cur[i] += prev[i] / 2
		}

		for ; i < len(cur); i++ {
			cur[i] += byte((int(cur[i-bpp]) + int(prev[i])) / 2)
		}

	case ftPaeth:
		i := unfilterPaethKernel(cur, prev, bpp)

		for ; i < bpp && i < len(cur); i++ {
			cur[i] += prev[i]
		}

		for ; i < len(cur); i++ {
			cur[i] += paeth(cur[i-bpp], prev[i], prev[i-bpp])
		}

	default:
		return invalid("filter type %d", ft)
	}

	return nil
}

// paeth is the predictor without its branches, identical to paethRef.
func paeth(a, b, c byte) byte {
	thresh := 3*int(c) - int(a) - int(b)
	lo := int(min(a, b))
	hi := int(max(a, b))

	v := int(c)
	if hi <= thresh {
		v = lo
	}

	if thresh <= lo {
		v = hi
	}

	return byte(v)
}

// paethRef is the predictor as section 9.4 writes it.
func paethRef(a, b, c byte) byte {
	pc := int(c)
	pa := int(b) - pc
	pb := int(a) - pc
	pc = abs(pa + pb)
	pa = abs(pa)
	pb = abs(pb)

	switch {
	case pa <= pb && pa <= pc:
		return a
	case pb <= pc:
		return b
	}

	return c
}

func abs(v int) int {
	if v < 0 {
		return -v
	}

	return v
}

// abs8 reads a filtered byte as the signed deviation it stands for.
func abs8(v byte) int {
	if v < 128 {
		return int(v)
	}

	return 256 - int(v)
}

// chooseFilter returns the filter type to write a row with. FilterAdaptive
// picks the smallest sum of absolute deviations.
func chooseFilter(method FilterMethod, cur, prev []byte, bpp int) byte {
	if method != FilterAdaptive {
		return byte(method - FilterNone)
	}

	best, sum := byte(ftUp), sumUp(cur, prev, math.MaxInt)

	if s := sumPaeth(cur, prev, bpp, sum); s < sum {
		best, sum = ftPaeth, s
	}

	if s := sumNone(cur, sum); s < sum {
		best, sum = ftNone, s
	}

	if s := sumSub(cur, bpp, sum); s < sum {
		best, sum = ftSub, s
	}

	if s := sumAverage(cur, prev, bpp, sum); s < sum {
		best = ftAverage
	}

	return best
}

func sumNone(cur []byte, limit int) int {
	if s, n := sumAbsKernel(cur); n > 0 {
		return int(s) + sumAbsScalar(cur[n:])
	}

	sum := 0

	for _, v := range cur {
		sum += abs8(v)
		if sum >= limit {
			return sum
		}
	}

	return sum
}

func sumSub(cur []byte, bpp, limit int) int {
	n := min(bpp, len(cur))

	if len(cur) > n {
		if s, k := sumDiffKernel(cur[n:], cur); k > 0 {
			return sumAbsScalar(cur[:n]) + int(s) + sumDiffScalar(cur[n+k:], cur[k:])
		}
	}

	sum := 0

	for _, v := range cur[:n] {
		sum += abs8(v)
	}

	for i := n; i < len(cur); i++ {
		sum += abs8(cur[i] - cur[i-bpp])
		if sum >= limit {
			return sum
		}
	}

	return sum
}

func sumUp(cur, prev []byte, limit int) int {
	if s, n := sumDiffKernel(cur, prev); n > 0 {
		return int(s) + sumDiffScalar(cur[n:], prev[n:])
	}

	sum := 0

	for i, v := range cur {
		sum += abs8(v - prev[i])
		if sum >= limit {
			return sum
		}
	}

	return sum
}

func sumAverage(cur, prev []byte, bpp, limit int) int {
	n := min(bpp, len(cur))

	if len(cur) > n {
		if s, k := sumAvgKernel(cur[n:], cur, prev[n:]); k > 0 {
			return avgHead(cur, prev, n) + int(s) +
				sumAvgScalar(cur[n+k:], cur[k:], prev[n+k:])
		}
	}

	sum := 0

	for i := range n {
		sum += abs8(cur[i] - prev[i]/2)
	}

	for i := n; i < len(cur); i++ {
		sum += abs8(cur[i] - byte((int(cur[i-bpp])+int(prev[i]))/2))
		if sum >= limit {
			return sum
		}
	}

	return sum
}

// avgHead is the first bpp bytes of an Average row, where the left neighbour
// is zero.
func avgHead(cur, prev []byte, n int) int {
	sum := 0

	for i := range n {
		sum += abs8(cur[i] - prev[i]/2)
	}

	return sum
}

func sumPaeth(cur, prev []byte, bpp, limit int) int {
	n := min(bpp, len(cur))

	if len(cur) > n {
		if s, k := sumPaethKernel(cur[n:], cur, prev[n:], prev); k > 0 {
			return sumDiffScalar(cur[:n], prev[:n]) + int(s) +
				sumPaethScalar(cur[n+k:], cur[k:], prev[n+k:], prev[k:])
		}
	}

	sum := 0

	for i := range n {
		sum += abs8(cur[i] - prev[i])
	}

	for i := n; i < len(cur); i++ {
		sum += abs8(cur[i] - paeth(cur[i-bpp], prev[i], prev[i-bpp]))
		if sum >= limit {
			return sum
		}
	}

	return sum
}

// applyFilter writes the filtering of cur into dst, which unfilter reverses.
func applyFilter(dst, cur, prev []byte, bpp int, ft byte) {
	n := min(bpp, len(cur))

	switch ft {
	case ftNone:
		copy(dst, cur)

	case ftSub:
		copy(dst[:n], cur[:n])
		i := n + filterDiffKernel(dst[n:], cur[n:], cur)

		for ; i < len(cur); i++ {
			dst[i] = cur[i] - cur[i-bpp]
		}

	case ftUp:
		i := filterDiffKernel(dst, cur, prev)

		for ; i < len(cur); i++ {
			dst[i] = cur[i] - prev[i]
		}

	case ftAverage:
		for i := range n {
			dst[i] = cur[i] - prev[i]/2
		}

		i := n + filterAvgKernel(dst[n:], cur[n:], cur, prev[n:])

		for ; i < len(cur); i++ {
			dst[i] = cur[i] - byte((int(cur[i-bpp])+int(prev[i]))/2)
		}

	case ftPaeth:
		for i := range n {
			dst[i] = cur[i] - prev[i]
		}

		i := n + filterPaethKernel(dst[n:], cur[n:], cur, prev[n:], prev)

		for ; i < len(cur); i++ {
			dst[i] = cur[i] - paeth(cur[i-bpp], prev[i], prev[i-bpp])
		}
	}
}
