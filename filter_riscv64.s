//go:build riscv64 && riscv64.rva23u64 && !noasm

#include "textflag.h"

// One pixel: V16 left, V2 above left, V3 above, V4 own bytes. V16 must be
// even, vnsrl.wi reads it as a two register group.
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

// The vector length is the pixel, so the loop takes the whole row.
#define PAETHLOOP(n, bpp) \
	VLE8V (X13), V3   \
	VLE8V (X11), V4   \
	PAETH(n)          \
	VSE8V V11, (X11)  \
	ADD  bpp, X11, X11 \
	ADD  bpp, X13, X13 \
	ADD  bpp, X17, X17 \
	BGEU X12, X17, loop

// unfilterPaeth4RVV reconstructs a Paeth row at four bytes per pixel.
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

// unfilterUpRVV adds prev into cur at whatever vector length the machine has.
TEXT ·unfilterUpRVV(SB), NOSPLIT, $0-56
	MOV cur_base+0(FP), X11
	MOV cur_len+8(FP), X12
	MOV prev_base+24(FP), X13
	MOV $0, X17

loop:
	VSETVLI X12, E8, M8, TA, MA, X15
	VLE8V   (X11), V8
	VLE8V   (X13), V16
	VADDVV  V16, V8, V8
	VSE8V   V8, (X11)

	ADD  X15, X11, X11
	ADD  X15, X13, X13
	ADD  X15, X17, X17
	SUB  X15, X12, X12
	BNEZ X12, loop

	MOV X17, ret+48(FP)
	RET

// One pixel of an Average row: V16 left, V3 above, V4 own bytes.
#define AVG \
	VWADDUVV V3, V16, V6  \
	VNSRLWI  $1, V6, V5   \
	VADDVV   V5, V4, V4   \
	VMVVV    V4, V16

#define AVGHEAD(n, bpp) \
	MOV cur_base+0(FP), X11   \
	MOV cur_len+8(FP), X12    \
	MOV prev_base+24(FP), X13 \
	MOV  $0, X17              \
	MOV  bpp, X18             \
	BLTU X12, X18, done       \
	SUB  X18, X12, X12        \
	VSETIVLI n, E8, M1, TA, MA, X0 \
	VMVVX    X0, V16

#define AVGLOOP(bpp) \
	VLE8V (X13), V3   \
	VLE8V (X11), V4   \
	AVG               \
	VSE8V V4, (X11)   \
	ADD  bpp, X11, X11 \
	ADD  bpp, X13, X13 \
	ADD  bpp, X17, X17 \
	BGEU X12, X17, loop

// unfilterAvg4RVV reconstructs an Average row at four bytes per pixel.
TEXT ·unfilterAvg4RVV(SB), NOSPLIT, $0-56
	AVGHEAD($4, $4)

loop:
	AVGLOOP($4)

done:
	MOV X17, ret+48(FP)
	RET

// unfilterAvg3RVV is unfilterAvg4RVV at three bytes per pixel.
TEXT ·unfilterAvg3RVV(SB), NOSPLIT, $0-56
	AVGHEAD($3, $3)

loop:
	AVGLOOP($3)

done:
	MOV X17, ret+48(FP)
	RET

// unfilterAvg8RVV is the sixteen bit form.
TEXT ·unfilterAvg8RVV(SB), NOSPLIT, $0-56
	AVGHEAD($8, $8)

loop:
	AVGLOOP($8)

done:
	MOV X17, ret+48(FP)
	RET

// unfilterAvg6RVV is unfilterAvg8RVV at six bytes per pixel.
TEXT ·unfilterAvg6RVV(SB), NOSPLIT, $0-56
	AVGHEAD($6, $6)

loop:
	AVGLOOP($6)

done:
	MOV X17, ret+48(FP)
	RET

// One pixel of a Sub row: V16 left, V4 own bytes. prev is not read.
#define SUBPIX \
	VADDVV V16, V4, V4 \
	VMVVV  V4, V16

#define SUBHEAD(n, bpp) \
	MOV cur_base+0(FP), X11 \
	MOV cur_len+8(FP), X12  \
	MOV  $0, X17            \
	MOV  bpp, X18           \
	BLTU X12, X18, done     \
	SUB  X18, X12, X12      \
	VSETIVLI n, E8, M1, TA, MA, X0 \
	VMVVX    X0, V16

#define SUBLOOP(bpp) \
	VLE8V (X11), V4   \
	SUBPIX               \
	VSE8V V4, (X11)   \
	ADD  bpp, X11, X11 \
	ADD  bpp, X17, X17 \
	BGEU X12, X17, loop

// unfilterSub4RVV reconstructs a Sub row at four bytes per pixel.
TEXT ·unfilterSub4RVV(SB), NOSPLIT, $0-32
	SUBHEAD($4, $4)

loop:
	SUBLOOP($4)

done:
	MOV X17, ret+24(FP)
	RET

// unfilterSub3RVV is unfilterSub4RVV at three bytes per pixel.
TEXT ·unfilterSub3RVV(SB), NOSPLIT, $0-32
	SUBHEAD($3, $3)

loop:
	SUBLOOP($3)

done:
	MOV X17, ret+24(FP)
	RET

// unfilterSub8RVV is the sixteen bit form.
TEXT ·unfilterSub8RVV(SB), NOSPLIT, $0-32
	SUBHEAD($8, $8)

loop:
	SUBLOOP($8)

done:
	MOV X17, ret+24(FP)
	RET

// unfilterSub6RVV is unfilterSub8RVV at six bytes per pixel.
TEXT ·unfilterSub6RVV(SB), NOSPLIT, $0-32
	SUBHEAD($6, $6)

loop:
	SUBLOOP($6)

done:
	MOV X17, ret+24(FP)
	RET
