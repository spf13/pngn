//go:build amd64 && !noasm

#include "textflag.h"

// One pixel: X0 left, X1 above left, X2 above, X3 own bytes. X2 and X3 become
// the next X1 and X0. The threshold 3c-a-b is taken as (3c-b)-a, so that only
// one subtraction waits on the pixel to the left.
#define PAETH \
	PUNPCKLBW X15, X2 \
	PUNPCKLBW X15, X3 \
	MOVOU     X1, X6  \
	PADDW     X1, X6  \
	PADDW     X1, X6  \
	PSUBW     X2, X6  \
	MOVOU     X0, X4  \
	PMINSW    X2, X4  \
	MOVOU     X0, X5  \
	PMAXSW    X2, X5  \
	PSUBW     X0, X6  \
	MOVOU     X5, X7  \
	PCMPGTW   X6, X7  \
	PCMPGTW   X4, X6  \
	MOVOU     X1, X8  \
	PAND      X7, X8  \
	PANDN     X4, X7  \
	POR       X7, X8  \
	PAND      X6, X8  \
	PANDN     X5, X6  \
	POR       X6, X8  \
	PADDB     X8, X3  \
	MOVOU     X2, X1  \
	MOVOU     X3, X0  \
	PACKUSWB  X3, X3

#define PAETHHEAD(sub) \
	MOVQ cur_base+0(FP), SI  \
	MOVQ cur_len+8(FP), CX   \
	MOVQ prev_base+24(FP), BX \
	XORQ AX, AX              \
	PXOR X15, X15            \
	PXOR X0, X0              \
	PXOR X1, X1              \
	SUBQ sub, CX

// unfilterPaeth4SSE reconstructs a Paeth row at four bytes per pixel.
TEXT ·unfilterPaeth4SSE(SB), NOSPLIT, $0-56
	PAETHHEAD($4)
	JB done

loop:
	MOVL (BX)(AX*1), X2
	MOVL (SI)(AX*1), X3
	PAETH
	MOVL X3, (SI)(AX*1)
	ADDQ $4, AX
	CMPQ AX, CX
	JBE  loop

done:
	MOVQ AX, ret+48(FP)
	RET

// unfilterPaeth3SSE is unfilterPaeth4SSE at three bytes per pixel.
TEXT ·unfilterPaeth3SSE(SB), NOSPLIT, $0-56
	PAETHHEAD($4)
	JB done

loop:
	MOVL (BX)(AX*1), X2
	MOVL (SI)(AX*1), X3
	PAETH
	MOVL X3, DX
	MOVW DX, (SI)(AX*1)
	SHRL $16, DX
	MOVB DX, 2(SI)(AX*1)
	ADDQ $3, AX
	CMPQ AX, CX
	JBE  loop

done:
	MOVQ AX, ret+48(FP)
	RET

// unfilterPaeth8SSE is the sixteen bit form.
TEXT ·unfilterPaeth8SSE(SB), NOSPLIT, $0-56
	PAETHHEAD($8)
	JB done

loop:
	MOVQ (BX)(AX*1), X2
	MOVQ (SI)(AX*1), X3
	PAETH
	MOVQ X3, (SI)(AX*1)
	ADDQ $8, AX
	CMPQ AX, CX
	JBE  loop

done:
	MOVQ AX, ret+48(FP)
	RET

// unfilterPaeth6SSE is unfilterPaeth8SSE at six bytes per pixel.
TEXT ·unfilterPaeth6SSE(SB), NOSPLIT, $0-56
	PAETHHEAD($8)
	JB done

loop:
	MOVQ (BX)(AX*1), X2
	MOVQ (SI)(AX*1), X3
	PAETH
	MOVQ X3, DX
	MOVL DX, (SI)(AX*1)
	SHRQ $32, DX
	MOVW DX, 4(SI)(AX*1)
	ADDQ $6, AX
	CMPQ AX, CX
	JBE  loop

done:
	MOVQ AX, ret+48(FP)
	RET

// unfilterUpSSE adds prev into cur over sixteen byte blocks.
TEXT ·unfilterUpSSE(SB), NOSPLIT, $0-56
	MOVQ cur_base+0(FP), SI
	MOVQ cur_len+8(FP), CX
	MOVQ prev_base+24(FP), BX
	XORQ AX, AX
	ANDQ $-16, CX
	JZ   done

loop:
	MOVOU (SI)(AX*1), X0
	MOVOU (BX)(AX*1), X1
	PADDB X1, X0
	MOVOU X0, (SI)(AX*1)
	ADDQ  $16, AX
	CMPQ  AX, CX
	JB    loop

done:
	MOVQ AX, ret+48(FP)
	RET

// unfilterUpAVX2 is unfilterUpSSE over thirty-two byte blocks.
TEXT ·unfilterUpAVX2(SB), NOSPLIT, $0-56
	MOVQ cur_base+0(FP), SI
	MOVQ cur_len+8(FP), CX
	MOVQ prev_base+24(FP), BX
	XORQ AX, AX
	ANDQ $-32, CX
	JZ   done

loop:
	VMOVDQU (SI)(AX*1), Y0
	VMOVDQU (BX)(AX*1), Y1
	VPADDB  Y1, Y0, Y0
	VMOVDQU Y0, (SI)(AX*1)
	ADDQ    $32, AX
	CMPQ    AX, CX
	JB      loop

	VZEROUPPER

done:
	MOVQ AX, ret+48(FP)
	RET

DATA upOnes<>+0(SB)/8, $0x0101010101010101
DATA upOnes<>+8(SB)/8, $0x0101010101010101
GLOBL upOnes<>(SB), RODATA|NOPTR, $16

// One pixel of an Average row: X0 left, X2 above, X3 own bytes. PAVGB rounds
// up, so the low bit of a xor b comes back off.
#define AVG \
	MOVOU X0, X4 \
	PAVGB X2, X4 \
	MOVOU X0, X5 \
	PXOR  X2, X5 \
	PAND  X7, X5 \
	PSUBB X5, X4 \
	PADDB X4, X3 \
	MOVOU X3, X0

#define AVGHEAD(sub) \
	MOVQ cur_base+0(FP), SI   \
	MOVQ cur_len+8(FP), CX    \
	MOVQ prev_base+24(FP), BX \
	XORQ AX, AX               \
	PXOR X0, X0               \
	MOVOU upOnes<>(SB), X7    \
	SUBQ sub, CX

// unfilterAvg4SSE reconstructs an Average row at four bytes per pixel.
TEXT ·unfilterAvg4SSE(SB), NOSPLIT, $0-56
	AVGHEAD($4)
	JB done

loop:
	MOVL (BX)(AX*1), X2
	MOVL (SI)(AX*1), X3
	AVG
	MOVL X3, (SI)(AX*1)
	ADDQ $4, AX
	CMPQ AX, CX
	JBE  loop

done:
	MOVQ AX, ret+48(FP)
	RET

// unfilterAvg3SSE is unfilterAvg4SSE at three bytes per pixel.
TEXT ·unfilterAvg3SSE(SB), NOSPLIT, $0-56
	AVGHEAD($4)
	JB done

loop:
	MOVL (BX)(AX*1), X2
	MOVL (SI)(AX*1), X3
	AVG
	MOVL X3, DX
	MOVW DX, (SI)(AX*1)
	SHRL $16, DX
	MOVB DX, 2(SI)(AX*1)
	ADDQ $3, AX
	CMPQ AX, CX
	JBE  loop

done:
	MOVQ AX, ret+48(FP)
	RET

// unfilterAvg8SSE is the sixteen bit form.
TEXT ·unfilterAvg8SSE(SB), NOSPLIT, $0-56
	AVGHEAD($8)
	JB done

loop:
	MOVQ (BX)(AX*1), X2
	MOVQ (SI)(AX*1), X3
	AVG
	MOVQ X3, (SI)(AX*1)
	ADDQ $8, AX
	CMPQ AX, CX
	JBE  loop

done:
	MOVQ AX, ret+48(FP)
	RET

// unfilterAvg6SSE is unfilterAvg8SSE at six bytes per pixel.
TEXT ·unfilterAvg6SSE(SB), NOSPLIT, $0-56
	AVGHEAD($8)
	JB done

loop:
	MOVQ (BX)(AX*1), X2
	MOVQ (SI)(AX*1), X3
	AVG
	MOVQ X3, DX
	MOVL DX, (SI)(AX*1)
	SHRQ $32, DX
	MOVW DX, 4(SI)(AX*1)
	ADDQ $6, AX
	CMPQ AX, CX
	JBE  loop

done:
	MOVQ AX, ret+48(FP)
	RET

// One pixel of a Sub row: X0 left, X3 own bytes. prev is not read.
#define SUBPIX \
	PADDB X0, X3 \
	MOVOU X3, X0

#define SUBHEAD(sub) \
	MOVQ cur_base+0(FP), SI \
	MOVQ cur_len+8(FP), CX  \
	XORQ AX, AX             \
	PXOR X0, X0             \
	SUBQ sub, CX

// unfilterSub4SSE reconstructs a Sub row at four bytes per pixel.
TEXT ·unfilterSub4SSE(SB), NOSPLIT, $0-32
	SUBHEAD($4)
	JB done

loop:
	MOVL (SI)(AX*1), X3
	SUBPIX
	MOVL X3, (SI)(AX*1)
	ADDQ $4, AX
	CMPQ AX, CX
	JBE  loop

done:
	MOVQ AX, ret+24(FP)
	RET

// unfilterSub3SSE is unfilterSub4SSE at three bytes per pixel.
TEXT ·unfilterSub3SSE(SB), NOSPLIT, $0-32
	SUBHEAD($4)
	JB done

loop:
	MOVL (SI)(AX*1), X3
	SUBPIX
	MOVL X3, DX
	MOVW DX, (SI)(AX*1)
	SHRL $16, DX
	MOVB DX, 2(SI)(AX*1)
	ADDQ $3, AX
	CMPQ AX, CX
	JBE  loop

done:
	MOVQ AX, ret+24(FP)
	RET

// unfilterSub8SSE is the sixteen bit form.
TEXT ·unfilterSub8SSE(SB), NOSPLIT, $0-32
	SUBHEAD($8)
	JB done

loop:
	MOVQ (SI)(AX*1), X3
	SUBPIX
	MOVQ X3, (SI)(AX*1)
	ADDQ $8, AX
	CMPQ AX, CX
	JBE  loop

done:
	MOVQ AX, ret+24(FP)
	RET

// unfilterSub6SSE is unfilterSub8SSE at six bytes per pixel.
TEXT ·unfilterSub6SSE(SB), NOSPLIT, $0-32
	SUBHEAD($8)
	JB done

loop:
	MOVQ (SI)(AX*1), X3
	SUBPIX
	MOVQ X3, DX
	MOVL DX, (SI)(AX*1)
	SHRQ $32, DX
	MOVW DX, 4(SI)(AX*1)
	ADDQ $6, AX
	CMPQ AX, CX
	JBE  loop

done:
	MOVQ AX, ret+24(FP)
	RET

// PAETHAVX is PAETH in three operand form, with no copies left on the path
// from one pixel to the next.
#define PAETHAVX \
	VPUNPCKLBW X15, X2, X2 \
	VPUNPCKLBW X15, X3, X3 \
	VPADDW     X1, X1, X6  \
	VPADDW     X1, X6, X6  \
	VPSUBW     X2, X6, X6  \
	VPMINSW    X2, X0, X4  \
	VPMAXSW    X2, X0, X5  \
	VPSUBW     X0, X6, X6  \
	VPCMPGTW   X6, X5, X7  \
	VPCMPGTW   X4, X6, X6  \
	VPAND      X7, X1, X8  \
	VPANDN     X4, X7, X7  \
	VPOR       X7, X8, X8  \
	VPAND      X6, X8, X8  \
	VPANDN     X5, X6, X6  \
	VPOR       X6, X8, X8  \
	VPADDB     X8, X3, X0  \
	VMOVDQA    X2, X1      \
	VPACKUSWB  X0, X0, X3

// unfilterPaeth4AVX is unfilterPaeth4SSE with PAETHAVX.
TEXT ·unfilterPaeth4AVX(SB), NOSPLIT, $0-56
	PAETHHEAD($4)
	JB done

loop:
	MOVL (BX)(AX*1), X2
	MOVL (SI)(AX*1), X3
	PAETHAVX
	MOVL X3, (SI)(AX*1)
	ADDQ $4, AX
	CMPQ AX, CX
	JBE  loop

done:
	MOVQ AX, ret+48(FP)
	RET

// unfilterPaeth3AVX is unfilterPaeth3SSE with PAETHAVX.
TEXT ·unfilterPaeth3AVX(SB), NOSPLIT, $0-56
	PAETHHEAD($4)
	JB done

loop:
	MOVL (BX)(AX*1), X2
	MOVL (SI)(AX*1), X3
	PAETHAVX
	MOVL X3, DX
	MOVW DX, (SI)(AX*1)
	SHRL $16, DX
	MOVB DX, 2(SI)(AX*1)
	ADDQ $3, AX
	CMPQ AX, CX
	JBE  loop

done:
	MOVQ AX, ret+48(FP)
	RET
