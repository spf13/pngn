//go:build amd64 && !noasm

#include "textflag.h"

// expandSSSE3 writes dst in sixteen byte blocks, each one the sixteen bytes of
// src at the block's input offset passed through PSHUFB with the first half
// of mask and then POR with the second. The input offset advances by step per
// block, and a block runs only while sixteen bytes of src remain to load.
TEXT ·expandSSSE3(SB), NOSPLIT, $0-72
	MOVQ   dst_base+0(FP), DI
	MOVQ   dst_len+8(FP), CX
	MOVQ   src_base+24(FP), SI
	MOVQ   src_len+32(FP), DX
	MOVQ   mask+48(FP), BX
	MOVQ   step+56(FP), R8
	MOVOU  (BX), X1
	MOVOU  16(BX), X2
	XORQ   AX, AX

loop:
	CMPQ   CX, $16
	JB     done
	CMPQ   DX, $16
	JB     done
	MOVOU  (SI), X0
	PSHUFB X1, X0
	POR    X2, X0
	MOVOU  X0, (DI)(AX*1)
	ADDQ   $16, AX
	SUBQ   $16, CX
	ADDQ   R8, SI
	SUBQ   R8, DX
	JMP    loop

done:
	MOVQ AX, ret+64(FP)
	RET
