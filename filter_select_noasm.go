package pngn

// sumAbsScalar is the reference the sumAbs kernels match exactly.
func sumAbsScalar(p []byte) int {
	sum := 0

	for _, v := range p {
		sum += abs8(v)
	}

	return sum
}

// sumDiffScalar is the reference the sumDiff kernels match exactly.
func sumDiffScalar(a, b []byte) int {
	sum := 0

	for i, v := range a {
		sum += abs8(v - b[i])
	}

	return sum
}

// sumAvgScalar is the reference the sumAvg kernels match exactly.
func sumAvgScalar(v, a, b []byte) int {
	sum := 0

	for i, c := range v {
		sum += abs8(c - byte((int(a[i])+int(b[i]))/2))
	}

	return sum
}

// sumPaethScalar is the reference the sumPaeth kernels match exactly.
func sumPaethScalar(v, a, b, c []byte) int {
	sum := 0

	for i, x := range v {
		sum += abs8(x - paeth(a[i], b[i], c[i]))
	}

	return sum
}
