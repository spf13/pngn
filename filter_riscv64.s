//go:build riscv64 && riscv64.rva23u64 && !noasm

#include "textflag.h"

// One pixel, V3 the pixel above it and V4 the row's own bytes, both loaded but
// not yet widened. V16 is the pixel to the left after reconstruction and V2 the
// one above that, held as halfwords across iterations. V16 becomes the pixel
// this reconstructs, so it is read before it is written. It is even because
// vnsrl.wi reads it as a two register group.
#define PAETH(n) \
	VSETIVLI  n, E16, M1, TA, MA, X0 \
	VZEXTVF2  V3, V5                 \
	VMINVV    V5, V16, V6            \
	VMAXVV    V5, V16, V7            \
	VADDVV    V2, V2, V8             \
	VADDVV    V2, V8, V8             \
	VSUBVV    V6, V8, V8             \
	VSUBVV    V7, V8, V8             \
	VMSLEVV   V8, V7, V0             \
	VMERGEVVM V6, V2, V0, V10        \
	VMSLEVV   V6, V8, V0             \
	VMERGEVVM V7, V10, V0, V10       \
	VMVVV     V5, V2                 \
	VZEXTVF2  V4, V16                \
	VADDVV    V10, V16, V16          \
	VANDVX    X19, V16, V16          \
	VSETIVLI  n, E8, M1, TA, MA, X0  \
	VNSRLWI   $0, V16, V11

#define PAETHHEAD(n, bpp) \
	MOV cur_base+0(FP), X11   \
	MOV cur_len+8(FP), X12    \
	MOV prev_base+24(FP), X13 \
	MOV  $0, X17              \
	MOV  $255, X19            \
	MOV  bpp, X18             \
	BLTU X12, X18, done       \
	SUB  X18, X12, X12        \
	VSETIVLI n, E16, M1, TA, MA, X0 \
	VMVVX    X0, V16          \
	VMVVX    X0, V2           \
	VSETIVLI n, E8, M1, TA, MA, X0

// The vector length is the pixel, so nothing is read or written past it and the
// loop takes the whole row.
#define PAETHLOOP(n, bpp) \
	VLE8V (X13), V3   \
	VLE8V (X11), V4   \
	PAETH(n)          \
	VSE8V V11, (X11)  \
	ADD  bpp, X11, X11 \
	ADD  bpp, X13, X13 \
	ADD  bpp, X17, X17 \
	BGEU X12, X17, loop

// unfilterPaeth4RVV reconstructs whole pixels of a four byte per pixel Paeth
// row and returns how many bytes it wrote. Starting with a and c zero makes
// the first pixel the Up filter the specification asks for.
TEXT ·unfilterPaeth4RVV(SB), NOSPLIT, $0-56
	PAETHHEAD($4, $4)

loop:
	PAETHLOOP($4, $4)

done:
	MOV X17, ret+48(FP)
	RET

// unfilterPaeth3RVV is unfilterPaeth4RVV at three bytes per pixel.
TEXT ·unfilterPaeth3RVV(SB), NOSPLIT, $0-56
	PAETHHEAD($3, $3)

loop:
	PAETHLOOP($3, $3)

done:
	MOV X17, ret+48(FP)
	RET

// unfilterPaeth8RVV is the sixteen bit form, where one pixel is eight bytes.
TEXT ·unfilterPaeth8RVV(SB), NOSPLIT, $0-56
	PAETHHEAD($8, $8)

loop:
	PAETHLOOP($8, $8)

done:
	MOV X17, ret+48(FP)
	RET

// unfilterPaeth6RVV is unfilterPaeth8RVV at six bytes per pixel.
TEXT ·unfilterPaeth6RVV(SB), NOSPLIT, $0-56
	PAETHHEAD($6, $6)

loop:
	PAETHLOOP($6, $6)

done:
	MOV X17, ret+48(FP)
	RET
