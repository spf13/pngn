//go:build arm64 && !noasm

package flate

//go:noescape
func adler32NEON(state *[2]uint32, p []byte) int

func adler32Kernel(state *[2]uint32, p []byte) int {
	if len(p) < 32 {
		return 0
	}

	return adler32NEON(state, p)
}
