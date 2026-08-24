//go:build arm64 && !noasm

#include "textflag.h"

// The assembler has none of UADDLP, UADALP, UMULL or UMULL2.
#define UADDLP16B(n, d)    WORD $(0x6e202800 | ((n) << 5) | (d))
#define UADALP8H(n, d)     WORD $(0x6e606800 | ((n) << 5) | (d))
#define UMULL8H(m, n, d)   WORD $(0x2e20c000 | ((m) << 16) | ((n) << 5) | (d))
#define UMULL2_8H(m, n, d) WORD $(0x6e20c000 | ((m) << 16) | ((n) << 5) | (d))

#define HSUM4S(v, d, t) \
	VMOV v.S[0], d  \
	VMOV v.S[1], t  \
	ADD  t, d, d    \
	VMOV v.S[2], t  \
	ADD  t, d, d    \
	VMOV v.S[3], t  \
	ADD  t, d, d

DATA adlerTaps<>+0(SB)/8, $0x191a1b1c1d1e1f20
DATA adlerTaps<>+8(SB)/8, $0x1112131415161718
DATA adlerTaps<>+16(SB)/8, $0x090a0b0c0d0e0f10
DATA adlerTaps<>+24(SB)/8, $0x0102030405060708
GLOBL adlerTaps<>(SB), RODATA|NOPTR, $32

// func adler32NEON(state *[2]uint32, p []byte) int
TEXT ·adler32NEON(SB), NOSPLIT, $0-40
	MOVD state+0(FP), R0
	MOVD p_base+8(FP), R1
	MOVD p_len+16(FP), R2

	AND  $-32, R2, R3
	MOVD R3, ret+32(FP)
	CBZ  R3, done

	MOVD $adlerTaps<>(SB), R6
	VLD1 (R6), [V3.B16, V4.B16]

	VEOR  V0.B16, V0.B16, V0.B16
	VEOR  V1.B16, V1.B16, V1.B16
	VEOR  V2.B16, V2.B16, V2.B16
	MOVWU (R0), R4
	MOVWU 4(R0), R5
	VMOV  R4, V0.S[0]
	VMOV  R5, V1.S[0]

loop:
	VLD1.P 32(R1), [V16.B16, V17.B16]
	VADD   V0.S4, V2.S4, V2.S4

	UADDLP16B(16, 18)
	UADALP8H(18, 0)
	UADDLP16B(17, 19)
	UADALP8H(19, 0)

	UMULL8H(3, 16, 20)
	UMULL2_8H(3, 16, 21)
	UADALP8H(20, 1)
	UADALP8H(21, 1)
	UMULL8H(4, 17, 22)
	UMULL2_8H(4, 17, 23)
	UADALP8H(22, 1)
	UADALP8H(23, 1)

	SUB  $32, R3, R3
	CBNZ R3, loop

	HSUM4S(V0, R7, R11)
	HSUM4S(V2, R8, R11)
	HSUM4S(V1, R9, R11)

	LSL  $5, R8, R8
	ADD  R9, R8, R8
	MOVW R7, (R0)
	MOVW R8, 4(R0)

done:
	RET
