//go:build amd64 && !noasm

#include "textflag.h"

// Taps 64 down to 1. SSE reads the last 32, AVX2 all 64.
DATA adlerTaps<>+0(SB)/8, $0x393a3b3c3d3e3f40
DATA adlerTaps<>+8(SB)/8, $0x3132333435363738
DATA adlerTaps<>+16(SB)/8, $0x292a2b2c2d2e2f30
DATA adlerTaps<>+24(SB)/8, $0x2122232425262728
DATA adlerTaps<>+32(SB)/8, $0x191a1b1c1d1e1f20
DATA adlerTaps<>+40(SB)/8, $0x1112131415161718
DATA adlerTaps<>+48(SB)/8, $0x090a0b0c0d0e0f10
DATA adlerTaps<>+56(SB)/8, $0x0102030405060708
GLOBL adlerTaps<>(SB), RODATA|NOPTR, $64

DATA adlerOnes<>+0(SB)/8, $0x0001000100010001
DATA adlerOnes<>+8(SB)/8, $0x0001000100010001
DATA adlerOnes<>+16(SB)/8, $0x0001000100010001
DATA adlerOnes<>+24(SB)/8, $0x0001000100010001
GLOBL adlerOnes<>(SB), RODATA|NOPTR, $32

#define HSUMD(v, t, d) \
	PSHUFD $0xee, v, t \
	PADDD  t, v        \
	PSHUFD $0x55, v, t \
	PADDD  t, v        \
	MOVL   v, d

#define VHSUMD(vy, vx, tx, d)   \
	VEXTRACTI128 $1, vy, tx \
	VPADDD  tx, vx, vx      \
	VPSHUFD $0xee, vx, tx   \
	VPADDD  tx, vx, vx      \
	VPSHUFD $0x55, vx, tx   \
	VPADDD  tx, vx, vx      \
	MOVL    vx, d

// func adler32SSE(state *[2]uint32, p []byte) int
TEXT ·adler32SSE(SB), NOSPLIT, $0-40
	MOVQ  state+0(FP), DI
	MOVQ  p_base+8(FP), SI
	MOVQ  p_len+16(FP), CX
	ANDQ  $-32, CX
	MOVQ  CX, ret+32(FP)
	TESTQ CX, CX
	JZ    sse_done

	PXOR  X3, X3
	MOVOU adlerTaps<>+32(SB), X4
	MOVOU adlerTaps<>+48(SB), X5
	MOVOU adlerOnes<>+0(SB), X6

	MOVL (DI), AX
	MOVQ AX, X0
	MOVL 4(DI), AX
	MOVQ AX, X1
	PXOR X2, X2

sse_loop:
	MOVOU (SI), X7
	MOVOU 16(SI), X8
	PADDD X0, X2

	MOVOU     X7, X9
	PSADBW    X3, X9
	PADDD     X9, X0
	PMADDUBSW X4, X7
	PMADDWL   X6, X7
	PADDD     X7, X1

	MOVOU     X8, X9
	PSADBW    X3, X9
	PADDD     X9, X0
	PMADDUBSW X5, X8
	PMADDWL   X6, X8
	PADDD     X8, X1

	ADDQ $32, SI
	SUBQ $32, CX
	JNZ  sse_loop

	HSUMD(X0, X9, AX)
	HSUMD(X2, X9, BX)
	HSUMD(X1, X9, DX)

	SHLQ $5, BX
	ADDQ BX, DX
	MOVL AX, (DI)
	MOVL DX, 4(DI)

sse_done:
	RET

// func adler32AVX2(state *[2]uint32, p []byte) int
TEXT ·adler32AVX2(SB), NOSPLIT, $0-40
	MOVQ  state+0(FP), DI
	MOVQ  p_base+8(FP), SI
	MOVQ  p_len+16(FP), CX
	ANDQ  $-64, CX
	MOVQ  CX, ret+32(FP)
	TESTQ CX, CX
	JZ    avx2_done

	VPXOR   Y3, Y3, Y3
	VMOVDQU adlerTaps<>+0(SB), Y4
	VMOVDQU adlerTaps<>+32(SB), Y5
	VMOVDQU adlerOnes<>+0(SB), Y6

	VPXOR Y2, Y2, Y2
	MOVL  (DI), AX
	VMOVQ AX, X0
	MOVL  4(DI), AX
	VMOVQ AX, X1

avx2_loop:
	VMOVDQU (SI), Y7
	VMOVDQU 32(SI), Y8
	VPADDD  Y0, Y2, Y2

	VPSADBW    Y3, Y7, Y9
	VPADDD     Y9, Y0, Y0
	VPMADDUBSW Y4, Y7, Y7
	VPMADDWD   Y6, Y7, Y7
	VPADDD     Y7, Y1, Y1

	VPSADBW    Y3, Y8, Y9
	VPADDD     Y9, Y0, Y0
	VPMADDUBSW Y5, Y8, Y8
	VPMADDWD   Y6, Y8, Y8
	VPADDD     Y8, Y1, Y1

	ADDQ $64, SI
	SUBQ $64, CX
	JNZ  avx2_loop

	VHSUMD(Y0, X0, X9, AX)
	VHSUMD(Y2, X2, X9, BX)
	VHSUMD(Y1, X1, X9, DX)

	SHLQ $6, BX
	ADDQ BX, DX
	MOVL AX, (DI)
	MOVL DX, 4(DI)

avx2_done:
	VZEROUPPER
	RET
