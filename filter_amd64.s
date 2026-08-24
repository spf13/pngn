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
