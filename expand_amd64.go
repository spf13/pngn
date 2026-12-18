//go:build amd64 && !noasm

package pngn

//go:noescape
func expandSSSE3(dst, src []byte, mask *[32]byte, step int) int

// expandKernel spreads src over dst sixteen bytes at a time: each block of dst
// is the step bytes at the matching place in src, shuffled and or-ed by mask. It
// returns the number of dst bytes written.
func expandKernel(dst, src []byte, mask *[32]byte, step int) int {
	if !hasSSE4 {
		return 0
	}

	return expandSSSE3(dst, src, mask, step)
}
