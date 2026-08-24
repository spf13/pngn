//go:build amd64 && !noasm

package flate

//go:noescape
func adler32AVX2(state *[2]uint32, p []byte) int

//go:noescape
func adler32SSE(state *[2]uint32, p []byte) int

func adler32Kernel(state *[2]uint32, p []byte) int {
	switch {
	case hasAVX2 && len(p) >= 64:
		return adler32AVX2(state, p)
	case hasSSE4 && len(p) >= 32:
		return adler32SSE(state, p)
	}

	return 0
}
