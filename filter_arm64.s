//go:build arm64 && !noasm

#include "textflag.h"

// One pixel, V2 the pixel above it and V3 the row's own bytes, both loaded but
// not yet widened. V0 is the pixel to the left after reconstruction and V1 the
// one above that, held as halfwords across iterations. V2 becomes the next V1
// and V3 the next V0, so the narrowing must come last.
#define PAETH(arr) \
	VUXTL V2.B8, V2.H8           \
	VUXTL V3.B8, V3.H8           \
	VSMIN V2.arr, V0.arr, V4.arr \
	VSMAX V2.arr, V0.arr, V5.arr \
	VADD  V1.arr, V1.arr, V6.arr \
	VADD  V1.arr, V6.arr, V6.arr \
	VSUB  V4.arr, V6.arr, V6.arr \
	VSUB  V5.arr, V6.arr, V6.arr \
	VCMGE V5.arr, V6.arr, V7.arr \
	VMOV  V7.B16, V8.B16         \
	VBSL  V1.B16, V4.B16, V8.B16 \
	VCMGE V6.arr, V4.arr, V7.arr \
	VBSL  V8.B16, V5.B16, V7.B16 \
	VADD  V7.B16, V3.B16, V3.B16 \
	VMOV  V2.B16, V1.B16         \
	VMOV  V3.B16, V0.B16         \
	VXTN  V3.H8, V3.B8

#define PAETHHEAD(sub) \
	MOVD cur_base+0(FP), R0   \
	MOVD cur_len+8(FP), R3    \
	MOVD prev_base+24(FP), R1 \
	MOVD $0, R2               \
	VEOR V0.B16, V0.B16, V0.B16 \
	VEOR V1.B16, V1.B16, V1.B16 \
	SUBS sub, R3, R3

// unfilterPaeth4NEON reconstructs whole pixels of a four byte per pixel Paeth
// row and returns how many bytes it wrote. Starting with a and c zero makes
// the first pixel the Up filter the specification asks for.
TEXT ·unfilterPaeth4NEON(SB), NOSPLIT, $0-56
	PAETHHEAD($4)
	BLO done

loop:
	FMOVS (R1), F2
	FMOVS (R0), F3
	PAETH(H4)
	FMOVS F3, (R0)
	ADD   $4, R0
	ADD   $4, R1
	ADD   $4, R2
	CMP   R3, R2
	BLS   loop

done:
	MOVD R2, ret+48(FP)
	RET

// unfilterPaeth3NEON is unfilterPaeth4NEON at three bytes per pixel. It reads
// four and writes three, so it stops with a whole pixel still to go.
TEXT ·unfilterPaeth3NEON(SB), NOSPLIT, $0-56
	PAETHHEAD($4)
	BLO done

loop:
	FMOVS (R1), F2
	FMOVS (R0), F3
	PAETH(H4)
	VMOV V3.S[0], R9
	MOVH R9, (R0)
	LSR  $16, R9, R9
	MOVB R9, 2(R0)
	ADD  $3, R0
	ADD  $3, R1
	ADD  $3, R2
	CMP  R3, R2
	BLS  loop

done:
	MOVD R2, ret+48(FP)
	RET

// unfilterPaeth8NEON is the sixteen bit form, where one pixel is eight bytes
// and fills the register.
TEXT ·unfilterPaeth8NEON(SB), NOSPLIT, $0-56
	PAETHHEAD($8)
	BLO done

loop:
	FMOVD (R1), F2
	FMOVD (R0), F3
	PAETH(H8)
	FMOVD F3, (R0)
	ADD   $8, R0
	ADD   $8, R1
	ADD   $8, R2
	CMP   R3, R2
	BLS   loop

done:
	MOVD R2, ret+48(FP)
	RET

// unfilterPaeth6NEON is unfilterPaeth8NEON at six bytes per pixel. It reads
// eight and writes six, so it stops with a whole pixel still to go.
TEXT ·unfilterPaeth6NEON(SB), NOSPLIT, $0-56
	PAETHHEAD($8)
	BLO done

loop:
	FMOVD (R1), F2
	FMOVD (R0), F3
	PAETH(H8)
	VMOV V3.D[0], R9
	MOVW R9, (R0)
	LSR  $32, R9, R9
	MOVH R9, 4(R0)
	ADD  $6, R0
	ADD  $6, R1
	ADD  $6, R2
	CMP  R3, R2
	BLS  loop

done:
	MOVD R2, ret+48(FP)
	RET
