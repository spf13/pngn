//go:build amd64 && !noasm

#include "textflag.h"
#include "paeth_amd64.h"

DATA applyOnes<>+0(SB)/8, $0x0101010101010101
DATA applyOnes<>+8(SB)/8, $0x0101010101010101
DATA applyOnes<>+16(SB)/8, $0x0101010101010101
DATA applyOnes<>+24(SB)/8, $0x0101010101010101
GLOBL applyOnes<>(SB), RODATA|NOPTR, $32

// filterDiffSSE writes a-b over whole sixteen byte blocks. Filtering reads the
// row rather than its own output, so it runs at the full register width.
TEXT ·filterDiffSSE(SB), NOSPLIT, $0-80
	MOVQ  dst_base+0(FP), DI
	MOVQ  dst_len+8(FP), CX
	MOVQ  a_base+24(FP), SI
	MOVQ  b_base+48(FP), BX
	ANDQ  $-16, CX
	XORQ  AX, AX
	TESTQ CX, CX
	JZ    done

loop:
	MOVOU (SI)(AX*1), X0
	MOVOU (BX)(AX*1), X1
	PSUBB X1, X0
	MOVOU X0, (DI)(AX*1)
	ADDQ  $16, AX
	CMPQ  AX, CX
	JB    loop

done:
	MOVQ AX, ret+72(FP)
	RET

// filterDiffAVX2 is filterDiffSSE over thirty-two byte blocks.
TEXT ·filterDiffAVX2(SB), NOSPLIT, $0-80
	MOVQ  dst_base+0(FP), DI
	MOVQ  dst_len+8(FP), CX
	MOVQ  a_base+24(FP), SI
	MOVQ  b_base+48(FP), BX
	ANDQ  $-32, CX
	XORQ  AX, AX
	TESTQ CX, CX
	JZ    done

loop:
	VMOVDQU (SI)(AX*1), Y0
	VMOVDQU (BX)(AX*1), Y1
	VPSUBB  Y1, Y0, Y0
	VMOVDQU Y0, (DI)(AX*1)
	ADDQ    $32, AX
	CMPQ    AX, CX
	JB      loop

	VZEROUPPER

done:
	MOVQ AX, ret+72(FP)
	RET

// filterAvgSSE writes v - (a+b)/2 over sixteen byte blocks. PAVGB rounds up, so
// the low bit of a xor b comes back off.
TEXT ·filterAvgSSE(SB), NOSPLIT, $0-104
	MOVQ  dst_base+0(FP), DI
	MOVQ  dst_len+8(FP), CX
	MOVQ  v_base+24(FP), SI
	MOVQ  a_base+48(FP), BX
	MOVQ  b_base+72(FP), R8
	ANDQ  $-16, CX
	XORQ  AX, AX
	MOVOU applyOnes<>(SB), X7
	TESTQ CX, CX
	JZ    done

loop:
	MOVOU (SI)(AX*1), X0
	MOVOU (BX)(AX*1), X4
	MOVOU (R8)(AX*1), X5
	MOVOU X4, X6
	PAVGB X5, X6
	PXOR  X5, X4
	PAND  X7, X4
	PSUBB X4, X6
	PSUBB X6, X0
	MOVOU X0, (DI)(AX*1)
	ADDQ  $16, AX
	CMPQ  AX, CX
	JB    loop

done:
	MOVQ AX, ret+96(FP)
	RET

// filterAvgAVX2 is filterAvgSSE over thirty-two byte blocks.
TEXT ·filterAvgAVX2(SB), NOSPLIT, $0-104
	MOVQ    dst_base+0(FP), DI
	MOVQ    dst_len+8(FP), CX
	MOVQ    v_base+24(FP), SI
	MOVQ    a_base+48(FP), BX
	MOVQ    b_base+72(FP), R8
	ANDQ    $-32, CX
	XORQ    AX, AX
	VMOVDQU applyOnes<>(SB), Y7
	TESTQ   CX, CX
	JZ      done

loop:
	VMOVDQU (SI)(AX*1), Y0
	VMOVDQU (BX)(AX*1), Y4
	VMOVDQU (R8)(AX*1), Y5
	VPAVGB  Y5, Y4, Y6
	VPXOR   Y5, Y4, Y4
	VPAND   Y7, Y4, Y4
	VPSUBB  Y4, Y6, Y6
	VPSUBB  Y6, Y0, Y0
	VMOVDQU Y0, (DI)(AX*1)
	ADDQ    $32, AX
	CMPQ    AX, CX
	JB      loop

	VZEROUPPER

done:
	MOVQ AX, ret+96(FP)
	RET

// filterPaethSSE writes v - paeth(a, b, c) over sixteen byte blocks.
TEXT ·filterPaethSSE(SB), NOSPLIT, $0-128
	MOVQ  dst_base+0(FP), DI
	MOVQ  dst_len+8(FP), CX
	MOVQ  v_base+24(FP), SI
	MOVQ  a_base+48(FP), BX
	MOVQ  b_base+72(FP), R8
	MOVQ  c_base+96(FP), R9
	ANDQ  $-16, CX
	XORQ  AX, AX
	PXOR  X2, X2
	TESTQ CX, CX
	JZ    done

loop:
	MOVOU  (SI)(AX*1), X0
	MOVOU  (BX)(AX*1), X4
	MOVOU  (R8)(AX*1), X5
	MOVOU  (R9)(AX*1), X6
	MOVOU  X4, X1
	PMINUB X5, X1
	PMAXUB X4, X5

	PAETHSSE(PUNPCKLBW, X12)
	PAETHSSE(PUNPCKHBW, X13)

	PACKUSWB X13, X12
	PSUBB    X12, X0
	MOVOU    X0, (DI)(AX*1)
	ADDQ     $16, AX
	CMPQ     AX, CX
	JB       loop

done:
	MOVQ AX, ret+120(FP)
	RET

// filterPaethAVX2 is filterPaethSSE over thirty-two byte blocks.
TEXT ·filterPaethAVX2(SB), NOSPLIT, $0-128
	MOVQ  dst_base+0(FP), DI
	MOVQ  dst_len+8(FP), CX
	MOVQ  v_base+24(FP), SI
	MOVQ  a_base+48(FP), BX
	MOVQ  b_base+72(FP), R8
	MOVQ  c_base+96(FP), R9
	ANDQ  $-32, CX
	XORQ  AX, AX
	VPXOR Y2, Y2, Y2
	TESTQ CX, CX
	JZ    done

loop:
	VMOVDQU (SI)(AX*1), Y0
	VMOVDQU (BX)(AX*1), Y4
	VMOVDQU (R8)(AX*1), Y5
	VMOVDQU (R9)(AX*1), Y6
	VPMINUB Y5, Y4, Y1
	VPMAXUB Y5, Y4, Y5

	PAETHAVX(VPUNPCKLBW, Y12)
	PAETHAVX(VPUNPCKHBW, Y13)

	VPACKUSWB Y13, Y12, Y12
	VPSUBB    Y12, Y0, Y0
	VMOVDQU   Y0, (DI)(AX*1)
	ADDQ      $32, AX
	CMPQ      AX, CX
	JB        loop

	VZEROUPPER

done:
	MOVQ AX, ret+120(FP)
	RET
