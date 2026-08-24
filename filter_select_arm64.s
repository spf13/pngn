//go:build arm64 && !noasm

#include "textflag.h"

// The assembler has neither UADDLP nor UADALP.
#define UADDLP16B(n, d) WORD $(0x6e202800 | ((n) << 5) | (d))
#define UADALP8H(n, d)  WORD $(0x6e606800 | ((n) << 5) | (d))

#define HSUM4S(v, d, t) \
	VMOV v.S[0], d  \
	VMOV v.S[1], t  \
	ADD  t, d, d    \
	VMOV v.S[2], t  \
	ADD  t, d, d    \
	VMOV v.S[3], t  \
	ADD  t, d, d

// sumAbsNEON sums min(v, 256-v) over whole sixteen byte blocks of p.
TEXT ·sumAbsNEON(SB), NOSPLIT, $0-40
	MOVD p_base+0(FP), R0
	MOVD p_len+8(FP), R1
	AND  $-16, R1, R1
	MOVD $0, R2
	VEOR V2.B16, V2.B16, V2.B16
	VEOR V3.B16, V3.B16, V3.B16
	CBZ  R1, done

loop:
	VLD1.P 16(R0), [V0.B16]
	VSUB   V0.B16, V2.B16, V1.B16
	VUMIN  V1.B16, V0.B16, V0.B16
	UADDLP16B(0, 4)
	UADALP8H(4, 3)
	ADD    $16, R2, R2
	CMP    R1, R2
	BLO    loop

done:
	HSUM4S(V3, R3, R4)
	MOVD R3, ret+24(FP)
	MOVD R2, ret1+32(FP)
	RET

// sumDiffNEON sums min(d, 256-d) for d = a-b over whole sixteen byte blocks.
TEXT ·sumDiffNEON(SB), NOSPLIT, $0-64
	MOVD a_base+0(FP), R0
	MOVD a_len+8(FP), R1
	MOVD b_base+24(FP), R5
	AND  $-16, R1, R1
	MOVD $0, R2
	VEOR V2.B16, V2.B16, V2.B16
	VEOR V3.B16, V3.B16, V3.B16
	CBZ  R1, done

loop:
	VLD1.P 16(R0), [V0.B16]
	VLD1.P 16(R5), [V5.B16]
	VSUB   V5.B16, V0.B16, V0.B16
	VSUB   V0.B16, V2.B16, V1.B16
	VUMIN  V1.B16, V0.B16, V0.B16
	UADDLP16B(0, 4)
	UADALP8H(4, 3)
	ADD    $16, R2, R2
	CMP    R1, R2
	BLO    loop

done:
	HSUM4S(V3, R3, R4)
	MOVD R3, ret+48(FP)
	MOVD R2, ret1+56(FP)
	RET

// sumAvgNEON sums min(d, 256-d) for d = v - (a+b)/2 over sixteen byte blocks.
TEXT ·sumAvgNEON(SB), NOSPLIT, $0-88
	MOVD v_base+0(FP), R0
	MOVD v_len+8(FP), R1
	MOVD a_base+24(FP), R5
	MOVD b_base+48(FP), R6
	AND  $-16, R1, R1
	MOVD $0, R2
	VEOR V2.B16, V2.B16, V2.B16
	VEOR V3.B16, V3.B16, V3.B16
	CBZ  R1, done

loop:
	VLD1.P 16(R0), [V0.B16]
	VLD1.P 16(R5), [V4.B16]
	VLD1.P 16(R6), [V5.B16]
	VUHADD V5.B16, V4.B16, V6.B16
	VSUB   V6.B16, V0.B16, V0.B16
	VSUB   V0.B16, V2.B16, V1.B16
	VUMIN  V1.B16, V0.B16, V0.B16
	UADDLP16B(0, 8)
	UADALP8H(8, 3)
	ADD    $16, R2, R2
	CMP    R1, R2
	BLO    loop

done:
	HSUM4S(V3, R3, R4)
	MOVD R3, ret+72(FP)
	MOVD R2, ret1+80(FP)
	RET

// One half of a block, V7 the smaller of a and b, V8 the larger, V6 the byte
// above left, widened to halfwords by XTL.
#define PAETHNEON(XTL, arr, dst) \
	XTL   V7.arr, V9.H8            \
	XTL   V8.arr, V10.H8           \
	XTL   V6.arr, V11.H8           \
	VADD  V11.H8, V11.H8, V12.H8   \
	VADD  V11.H8, V12.H8, V12.H8   \
	VSUB  V9.H8, V12.H8, V12.H8    \
	VSUB  V10.H8, V12.H8, V12.H8   \
	VCMGE V10.H8, V12.H8, V13.H8   \
	VBSL  V11.B16, V9.B16, V13.B16 \
	VCMGE V12.H8, V9.H8, dst.H8    \
	VBSL  V13.B16, V10.B16, dst.B16

// sumPaethNEON sums min(d, 256-d) for d = v - paeth(a, b, c) over sixteen byte
// blocks. The predictor needs nine bits, so it runs widened to halfwords.
TEXT ·sumPaethNEON(SB), NOSPLIT, $0-112
	MOVD v_base+0(FP), R0
	MOVD v_len+8(FP), R1
	MOVD a_base+24(FP), R5
	MOVD b_base+48(FP), R6
	MOVD c_base+72(FP), R7
	AND  $-16, R1, R1
	MOVD $0, R2
	VEOR V2.B16, V2.B16, V2.B16
	VEOR V3.B16, V3.B16, V3.B16
	CBZ  R1, done

loop:
	VLD1.P 16(R0), [V0.B16]
	VLD1.P 16(R5), [V4.B16]
	VLD1.P 16(R6), [V5.B16]
	VLD1.P 16(R7), [V6.B16]
	VUMIN  V5.B16, V4.B16, V7.B16
	VUMAX  V5.B16, V4.B16, V8.B16

	PAETHNEON(VUXTL, B8, V15)
	PAETHNEON(VUXTL2, B16, V16)

	VXTN   V15.H8, V17.B8
	VXTN2  V16.H8, V17.B16
	VSUB   V17.B16, V0.B16, V0.B16
	VSUB   V0.B16, V2.B16, V1.B16
	VUMIN  V1.B16, V0.B16, V0.B16
	UADDLP16B(0, 18)
	UADALP8H(18, 3)
	ADD    $16, R2, R2
	CMP    R1, R2
	BLO    loop

done:
	HSUM4S(V3, R3, R4)
	MOVD R3, ret+96(FP)
	MOVD R2, ret1+104(FP)
	RET
