//go:build amd64 && !noasm

#include "textflag.h"

// One pixel, X2 the pixel above it and X3 the row's own bytes, both loaded but
// not yet unpacked. X0 is the pixel to the left after reconstruction and X1 the
// one above that, held as words across iterations. X2 becomes the next X1 and
// X3 the next X0, so the pack must come last.
#define PAETH \
	PUNPCKLBW X15, X2 \
	PUNPCKLBW X15, X3 \
	MOVOU     X0, X4  \
	PMINSW    X2, X4  \
	MOVOU     X0, X5  \
	PMAXSW    X2, X5  \
	MOVOU     X1, X6  \
	PADDW     X1, X6  \
	PADDW     X1, X6  \
	PSUBW     X4, X6  \
	PSUBW     X5, X6  \
	MOVOU     X5, X7  \
	PCMPGTW   X6, X7  \
	MOVOU     X7, X8  \
	PAND      X1, X8  \
	PANDN     X4, X7  \
	POR       X7, X8  \
	MOVOU     X6, X7  \
	PCMPGTW   X4, X7  \
	PAND      X7, X8  \
	PANDN     X5, X7  \
	POR       X7, X8  \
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

// unfilterPaeth4SSE reconstructs whole pixels of a four byte per pixel Paeth
// row and returns how many bytes it wrote. Starting with a and c zero makes
// the first pixel the Up filter the specification asks for.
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

// unfilterPaeth3SSE is unfilterPaeth4SSE at three bytes per pixel. It reads
// four and writes three, so it stops with a whole pixel still to go.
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

// unfilterPaeth8SSE is the sixteen bit form, where one pixel is eight bytes and
// fills the register.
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

// unfilterPaeth6SSE is unfilterPaeth8SSE at six bytes per pixel. It reads eight
// and writes six, so it stops with a whole pixel still to go.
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

// unfilterUpSSE adds prev into cur over whole sixteen byte blocks. Up has no
// horizontal dependency, so it runs at the full register width.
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

// One pixel of an Average row. X0 is the pixel to the left after
// reconstruction, X2 the one above and X3 the row's own bytes. PAVGB rounds up,
// so the low bit of a xor b comes back off. Nothing widens: the predictor fits
// a byte.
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

// unfilterAvg4SSE reconstructs whole pixels of a four byte per pixel Average
// row and returns how many bytes it wrote. Starting with a zero makes the first
// pixel the half of prev the specification asks for.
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

// One pixel of a Sub row. X0 is the pixel to the left after reconstruction and
// X3 the row's own bytes. Nothing widens and prev is not read at all.
#define SUBPIX \
	PADDB X0, X3 \
	MOVOU X3, X0

#define SUBHEAD(sub) \
	MOVQ cur_base+0(FP), SI \
	MOVQ cur_len+8(FP), CX  \
	XORQ AX, AX             \
	PXOR X0, X0             \
	SUBQ sub, CX

// unfilterSub4SSE reconstructs whole pixels of a four byte per pixel Sub row
// and returns how many bytes it wrote.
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
