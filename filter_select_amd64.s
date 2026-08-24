//go:build amd64 && !noasm

#include "textflag.h"

// sumAbsSSE sums min(v, 256-v) over whole sixteen byte blocks of p.
TEXT ·sumAbsSSE(SB), NOSPLIT, $0-40
	MOVQ p_base+0(FP), SI
	MOVQ p_len+8(FP), CX
	ANDQ $-16, CX
	XORQ AX, AX
	PXOR X2, X2
	PXOR X3, X3
	TESTQ CX, CX
	JZ   done

loop:
	MOVOU  (SI)(AX*1), X0
	PXOR   X1, X1
	PSUBB  X0, X1
	PMINUB X1, X0
	PSADBW X2, X0
	PADDQ  X0, X3
	ADDQ   $16, AX
	CMPQ   AX, CX
	JB     loop

done:
	MOVOU  X3, X0
	PSRLDQ $8, X0
	PADDQ  X0, X3
	MOVQ   X3, DX
	MOVQ   DX, ret+24(FP)
	MOVQ   AX, ret1+32(FP)
	RET

// sumDiffSSE sums min(d, 256-d) for d = a-b over whole sixteen byte blocks.
TEXT ·sumDiffSSE(SB), NOSPLIT, $0-64
	MOVQ a_base+0(FP), SI
	MOVQ a_len+8(FP), CX
	MOVQ b_base+24(FP), DI
	ANDQ $-16, CX
	XORQ AX, AX
	PXOR X2, X2
	PXOR X3, X3
	TESTQ CX, CX
	JZ   done

loop:
	MOVOU  (SI)(AX*1), X0
	MOVOU  (DI)(AX*1), X4
	PSUBB  X4, X0
	PXOR   X1, X1
	PSUBB  X0, X1
	PMINUB X1, X0
	PSADBW X2, X0
	PADDQ  X0, X3
	ADDQ   $16, AX
	CMPQ   AX, CX
	JB     loop

done:
	MOVOU  X3, X0
	PSRLDQ $8, X0
	PADDQ  X0, X3
	MOVQ   X3, DX
	MOVQ   DX, ret+48(FP)
	MOVQ   AX, ret1+56(FP)
	RET

// sumAbsAVX2 is sumAbsSSE over whole thirty-two byte blocks.
TEXT ·sumAbsAVX2(SB), NOSPLIT, $0-40
	MOVQ  p_base+0(FP), SI
	MOVQ  p_len+8(FP), CX
	ANDQ  $-32, CX
	XORQ  AX, AX
	VPXOR Y2, Y2, Y2
	VPXOR Y3, Y3, Y3
	TESTQ CX, CX
	JZ    done

loop:
	VMOVDQU (SI)(AX*1), Y0
	VPSUBB  Y0, Y2, Y1
	VPMINUB Y1, Y0, Y0
	VPSADBW Y2, Y0, Y0
	VPADDQ  Y0, Y3, Y3
	ADDQ    $32, AX
	CMPQ    AX, CX
	JB      loop

done:
	VEXTRACTI128 $1, Y3, X0
	VPADDQ       X0, X3, X3
	VPSRLDQ      $8, X3, X0
	VPADDQ       X0, X3, X3
	VMOVQ        X3, DX
	VZEROUPPER
	MOVQ         DX, ret+24(FP)
	MOVQ         AX, ret1+32(FP)
	RET

// sumDiffAVX2 is sumDiffSSE over whole thirty-two byte blocks.
TEXT ·sumDiffAVX2(SB), NOSPLIT, $0-64
	MOVQ  a_base+0(FP), SI
	MOVQ  a_len+8(FP), CX
	MOVQ  b_base+24(FP), DI
	ANDQ  $-32, CX
	XORQ  AX, AX
	VPXOR Y2, Y2, Y2
	VPXOR Y3, Y3, Y3
	TESTQ CX, CX
	JZ    done

loop:
	VMOVDQU (SI)(AX*1), Y0
	VMOVDQU (DI)(AX*1), Y4
	VPSUBB  Y4, Y0, Y0
	VPSUBB  Y0, Y2, Y1
	VPMINUB Y1, Y0, Y0
	VPSADBW Y2, Y0, Y0
	VPADDQ  Y0, Y3, Y3
	ADDQ    $32, AX
	CMPQ    AX, CX
	JB      loop

done:
	VEXTRACTI128 $1, Y3, X0
	VPADDQ       X0, X3, X3
	VPSRLDQ      $8, X3, X0
	VPADDQ       X0, X3, X3
	VMOVQ        X3, DX
	VZEROUPPER
	MOVQ         DX, ret+48(FP)
	MOVQ         AX, ret1+56(FP)
	RET

DATA avgOnes<>+0(SB)/8, $0x0101010101010101
DATA avgOnes<>+8(SB)/8, $0x0101010101010101
DATA avgOnes<>+16(SB)/8, $0x0101010101010101
DATA avgOnes<>+24(SB)/8, $0x0101010101010101
GLOBL avgOnes<>(SB), RODATA|NOPTR, $32

// sumAvgSSE sums min(d, 256-d) for d = v - (a+b)/2 over sixteen byte blocks.
// PAVGB rounds up, so the low bit of a xor b comes back off.
TEXT ·sumAvgSSE(SB), NOSPLIT, $0-88
	MOVQ  v_base+0(FP), SI
	MOVQ  v_len+8(FP), CX
	MOVQ  a_base+24(FP), DI
	MOVQ  b_base+48(FP), BX
	ANDQ  $-16, CX
	XORQ  AX, AX
	PXOR  X2, X2
	PXOR  X3, X3
	MOVOU avgOnes<>(SB), X7
	TESTQ CX, CX
	JZ    done

loop:
	MOVOU  (SI)(AX*1), X0
	MOVOU  (DI)(AX*1), X4
	MOVOU  (BX)(AX*1), X5
	MOVOU  X4, X6
	PAVGB  X5, X6
	PXOR   X5, X4
	PAND   X7, X4
	PSUBB  X4, X6
	PSUBB  X6, X0
	PXOR   X1, X1
	PSUBB  X0, X1
	PMINUB X1, X0
	PSADBW X2, X0
	PADDQ  X0, X3
	ADDQ   $16, AX
	CMPQ   AX, CX
	JB     loop

done:
	MOVOU  X3, X0
	PSRLDQ $8, X0
	PADDQ  X0, X3
	MOVQ   X3, DX
	MOVQ   DX, ret+72(FP)
	MOVQ   AX, ret1+80(FP)
	RET

// sumAvgAVX2 is sumAvgSSE over thirty-two byte blocks.
TEXT ·sumAvgAVX2(SB), NOSPLIT, $0-88
	MOVQ    v_base+0(FP), SI
	MOVQ    v_len+8(FP), CX
	MOVQ    a_base+24(FP), DI
	MOVQ    b_base+48(FP), BX
	ANDQ    $-32, CX
	XORQ    AX, AX
	VPXOR   Y2, Y2, Y2
	VPXOR   Y3, Y3, Y3
	VMOVDQU avgOnes<>(SB), Y7
	TESTQ   CX, CX
	JZ      done

loop:
	VMOVDQU (SI)(AX*1), Y0
	VMOVDQU (DI)(AX*1), Y4
	VMOVDQU (BX)(AX*1), Y5
	VPAVGB  Y5, Y4, Y6
	VPXOR   Y5, Y4, Y4
	VPAND   Y7, Y4, Y4
	VPSUBB  Y4, Y6, Y6
	VPSUBB  Y6, Y0, Y0
	VPSUBB  Y0, Y2, Y1
	VPMINUB Y1, Y0, Y0
	VPSADBW Y2, Y0, Y0
	VPADDQ  Y0, Y3, Y3
	ADDQ    $32, AX
	CMPQ    AX, CX
	JB      loop

done:
	VEXTRACTI128 $1, Y3, X0
	VPADDQ       X0, X3, X3
	VPSRLDQ      $8, X3, X0
	VPADDQ       X0, X3, X3
	VMOVQ        X3, DX
	VZEROUPPER
	MOVQ         DX, ret+72(FP)
	MOVQ         AX, ret1+80(FP)
	RET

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

// sumPaethSSE sums min(d, 256-d) for d = v - paeth(a, b, c) over sixteen byte
// blocks. The predictor needs nine bits, so it runs unpacked to words.
TEXT ·sumPaethSSE(SB), NOSPLIT, $0-112
	MOVQ  v_base+0(FP), SI
	MOVQ  v_len+8(FP), CX
	MOVQ  a_base+24(FP), DI
	MOVQ  b_base+48(FP), BX
	MOVQ  c_base+72(FP), R8
	ANDQ  $-16, CX
	XORQ  AX, AX
	PXOR  X2, X2
	PXOR  X3, X3
	TESTQ CX, CX
	JZ    done

loop:
	MOVOU  (SI)(AX*1), X0
	MOVOU  (DI)(AX*1), X4
	MOVOU  (BX)(AX*1), X5
	MOVOU  (R8)(AX*1), X6
	MOVOU  X4, X1
	PMINUB X5, X1
	PMAXUB X4, X5

	PAETHSSE(PUNPCKLBW, X12)
	PAETHSSE(PUNPCKHBW, X13)

	PACKUSWB X13, X12
	PSUBB    X12, X0
	PXOR     X4, X4
	PSUBB    X0, X4
	PMINUB   X4, X0
	PSADBW   X2, X0
	PADDQ    X0, X3
	ADDQ     $16, AX
	CMPQ     AX, CX
	JB       loop

done:
	MOVOU  X3, X0
	PSRLDQ $8, X0
	PADDQ  X0, X3
	MOVQ   X3, DX
	MOVQ   DX, ret+96(FP)
	MOVQ   AX, ret1+104(FP)
	RET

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

// sumPaethAVX2 is sumPaethSSE over thirty-two byte blocks.
TEXT ·sumPaethAVX2(SB), NOSPLIT, $0-112
	MOVQ  v_base+0(FP), SI
	MOVQ  v_len+8(FP), CX
	MOVQ  a_base+24(FP), DI
	MOVQ  b_base+48(FP), BX
	MOVQ  c_base+72(FP), R8
	ANDQ  $-32, CX
	XORQ  AX, AX
	VPXOR Y2, Y2, Y2
	VPXOR Y3, Y3, Y3
	TESTQ CX, CX
	JZ    done

loop:
	VMOVDQU (SI)(AX*1), Y0
	VMOVDQU (DI)(AX*1), Y4
	VMOVDQU (BX)(AX*1), Y5
	VMOVDQU (R8)(AX*1), Y6
	VPMINUB Y5, Y4, Y1
	VPMAXUB Y5, Y4, Y5

	PAETHAVX(VPUNPCKLBW, Y12)
	PAETHAVX(VPUNPCKHBW, Y13)

	VPACKUSWB Y13, Y12, Y12
	VPSUBB    Y12, Y0, Y0
	VPSUBB    Y0, Y2, Y4
	VPMINUB   Y4, Y0, Y0
	VPSADBW   Y2, Y0, Y0
	VPADDQ    Y0, Y3, Y3
	ADDQ      $32, AX
	CMPQ      AX, CX
	JB        loop

done:
	VEXTRACTI128 $1, Y3, X0
	VPADDQ       X0, X3, X3
	VPSRLDQ      $8, X3, X0
	VPADDQ       X0, X3, X3
	VMOVQ        X3, DX
	VZEROUPPER
	MOVQ         DX, ret+96(FP)
	MOVQ         AX, ret1+104(FP)
	RET
