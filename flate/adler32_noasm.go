package flate

const (
	adlerBase = 65521
	adlerNMAX = 5552
)

// adler32Scalar is the reference every kernel matches exactly.
func adler32Scalar(adler uint32, p []byte) uint32 {
	s1 := adler & 0xffff
	s2 := adler >> 16

	for len(p) > 0 {
		n := min(len(p), adlerNMAX)

		for _, b := range p[:n] {
			s1 += uint32(b)
			s2 += s1
		}

		s1 %= adlerBase
		s2 %= adlerBase
		p = p[n:]
	}

	return s2<<16 | s1
}

// Adler32 returns the checksum of RFC 1950 section 9 for p appended to the
// running sum adler, which starts at 1 for a new stream.
func Adler32(adler uint32, p []byte) uint32 {
	state := [2]uint32{adler & 0xffff, adler >> 16}

	for len(p) > 0 {
		block := p[:min(len(p), adlerNMAX)]
		p = p[len(block):]

		s1, s2 := state[0], state[1]

		if n := adler32Kernel(&state, block); n > 0 {
			block = block[n:]
			s1, s2 = state[0], state[1]
		}

		for _, b := range block {
			s1 += uint32(b)
			s2 += s1
		}

		state[0] = s1 % adlerBase
		state[1] = s2 % adlerBase
	}

	return state[1]<<16 | state[0]
}
