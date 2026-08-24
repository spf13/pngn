// The Paeth predictor, shared by the filter selection sums and the forward
// filters. Both compares are >=, which is the specification's tie order.

// One half of a block, X1 the smaller of a and b, X5 the larger, X6 the byte
// above left, unpacked to words by UNPACK.
#define PAETHSSE(UNPACK, dst) \
	MOVOU   X1, X7   \
	UNPACK  X2, X7   \
	MOVOU   X5, X8   \
	UNPACK  X2, X8   \
	MOVOU   X6, X9   \
	UNPACK  X2, X9   \
	MOVOU   X9, X10  \
	PADDW   X9, X10  \
	PADDW   X9, X10  \
	PSUBW   X7, X10  \
	PSUBW   X8, X10  \
	MOVOU   X8, X11  \
	PCMPGTW X10, X11 \
	MOVOU   X11, dst \
	PAND    X9, dst  \
	PANDN   X7, X11  \
	POR     X11, dst \
	MOVOU   X10, X11 \
	PCMPGTW X7, X11  \
	PAND    X11, dst \
	PANDN   X8, X11  \
	POR     X11, dst

// PAETHAVX is PAETHSSE with Y1, Y5 and Y6 the same three inputs.
#define PAETHAVX(UNPACK, dst) \
	UNPACK   Y2, Y1, Y7    \
	UNPACK   Y2, Y5, Y8    \
	UNPACK   Y2, Y6, Y9    \
	VPADDW   Y9, Y9, Y10   \
	VPADDW   Y9, Y10, Y10  \
	VPSUBW   Y7, Y10, Y10  \
	VPSUBW   Y8, Y10, Y10  \
	VPCMPGTW Y10, Y8, Y11  \
	VPAND    Y9, Y11, dst  \
	VPANDN   Y7, Y11, Y11  \
	VPOR     Y11, dst, dst \
	VPCMPGTW Y7, Y10, Y11  \
	VPAND    Y11, dst, dst \
	VPANDN   Y8, Y11, Y11  \
	VPOR     Y11, dst, dst
