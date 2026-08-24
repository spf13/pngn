#include "neon_arm64.h"

// The Paeth predictor, shared by the selection sums and the forward filters.
// One half of a block: V7 min(a,b), V8 max(a,b), V6 above left, result V14.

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
