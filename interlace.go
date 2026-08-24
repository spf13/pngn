package pngn

// Adam7, https://www.w3.org/TR/png-3/#8Interlace
const numPasses = 7

var passes = [numPasses]struct {
	xStep, yStep, xOffset, yOffset int
}{
	{8, 8, 0, 0},
	{8, 8, 4, 0},
	{4, 8, 0, 4},
	{4, 4, 2, 0},
	{2, 4, 0, 2},
	{2, 2, 1, 0},
	{1, 2, 0, 1},
}

// passSize reports the dimensions of one pass of a w by h image.
func passSize(pass, w, h int) (int, int) {
	p := passes[pass]

	return (w - p.xOffset + p.xStep - 1) / p.xStep, (h - p.yOffset + p.yStep - 1) / p.yStep
}
