#include "neon_arm64.h"

// The Paeth predictor, shared by the filter selection sums and the forward
// filters. Both compares are >=, which is the specification's tie order. The
// result is V14, which the caller narrows before asking for the other half.

#define PAETHNEON(XTL, arr) \
	XTL   V7.arr, V9.H8            \
	XTL   V8.arr, V10.H8           \
	XTL   V6.arr, V11.H8           \
	VADD  V11.H8, V11.H8, V12.H8   \
	VADD  V11.H8, V12.H8, V12.H8   \
	VSUB  V9.H8, V12.H8, V12.H8    \
	VSUB  V10.H8, V12.H8, V12.H8   \
	CMGE8H(10, 12, 13)             \
	VBSL  V11.B16, V9.B16, V13.B16 \
	CMGE8H(12, 9, 14)              \
	VBSL  V13.B16, V10.B16, V14.B16
