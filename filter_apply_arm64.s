//go:build arm64 && !noasm

#include "textflag.h"
#include "paeth_arm64.h"

// filterDiffNEON writes a-b over whole thirty-two byte blocks. Filtering reads
// the row rather than its own output, so it runs at the full register width.
TEXT ·filterDiffNEON(SB), NOSPLIT, $0-80
	MOVD dst_base+0(FP), R0
	MOVD dst_len+8(FP), R3
	MOVD a_base+24(FP), R1
	MOVD b_base+48(FP), R5
	MOVD $0, R2
	AND  $-32, R3, R3

loop:
	VLD1.P 32(R1), [V0.B16, V1.B16]
	VLD1.P 32(R5), [V2.B16, V3.B16]
	VSUB   V2.B16, V0.B16, V0.B16
	VSUB   V3.B16, V1.B16, V1.B16
	VST1.P [V0.B16, V1.B16], 32(R0)
	ADD    $32, R2, R2
	CMP    R3, R2
	BLO    loop

	MOVD R2, ret+72(FP)
	RET

// filterAvgNEON writes v - (a+b)/2 over sixteen byte blocks. UHADD is the
// truncating halving add the specification asks for.
TEXT ·filterAvgNEON(SB), NOSPLIT, $0-104
	MOVD dst_base+0(FP), R0
	MOVD dst_len+8(FP), R3
	MOVD v_base+24(FP), R1
	MOVD a_base+48(FP), R5
	MOVD b_base+72(FP), R6
	MOVD $0, R2
	AND  $-16, R3, R3
	CBZ  R3, done

loop:
	VLD1.P 16(R1), [V0.B16]
	VLD1.P 16(R5), [V4.B16]
	VLD1.P 16(R6), [V5.B16]
	UHADD16B(5, 4, 6)
	VSUB   V6.B16, V0.B16, V0.B16
	VST1.P [V0.B16], 16(R0)
	ADD    $16, R2, R2
	CMP    R3, R2
	BLO    loop

done:
	MOVD R2, ret+96(FP)
	RET

// filterPaethNEON writes v - paeth(a, b, c) over sixteen byte blocks.
TEXT ·filterPaethNEON(SB), NOSPLIT, $0-128
	MOVD dst_base+0(FP), R0
	MOVD dst_len+8(FP), R3
	MOVD v_base+24(FP), R1
	MOVD a_base+48(FP), R5
	MOVD b_base+72(FP), R6
	MOVD c_base+96(FP), R7
	MOVD $0, R2
	AND  $-16, R3, R3
	CBZ  R3, done

loop:
	VLD1.P 16(R1), [V0.B16]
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
	VST1.P [V0.B16], 16(R0)
	ADD    $16, R2, R2
	CMP    R3, R2
	BLO    loop

done:
	MOVD R2, ret+120(FP)
	RET
