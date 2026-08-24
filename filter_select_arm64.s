//go:build arm64 && !noasm

#include "textflag.h"
#include "paeth_arm64.h"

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
	UHADD16B(5, 4, 6)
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

	PAETHNEON(VUXTL, B8)
	XTN8B(14, 17)
	PAETHNEON(VUXTL2, B16)
	XTN2_16B(14, 17)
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
