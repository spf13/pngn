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

// unfilterUpNEON adds prev into cur over whole thirty-two byte blocks. Up has
// no horizontal dependency, so it runs at the full register width.
TEXT ·unfilterUpNEON(SB), NOSPLIT, $0-56
	MOVD cur_base+0(FP), R0
	MOVD cur_len+8(FP), R3
	MOVD prev_base+24(FP), R1
	MOVD $0, R2
	AND  $-32, R3, R3

loop:
	VLD1   (R0), [V0.B16, V1.B16]
	VLD1.P 32(R1), [V2.B16, V3.B16]
	VADD   V2.B16, V0.B16, V0.B16
	VADD   V3.B16, V1.B16, V1.B16
	VST1.P [V0.B16, V1.B16], 32(R0)
	ADD    $32, R2, R2
	CMP    R3, R2
	BLO    loop

	MOVD R2, ret+48(FP)
	RET

// One pixel of an Average row. V0 is the pixel to the left after
// reconstruction, V2 the one above and V3 the row's own bytes. VUHADD is the
// truncating halving add, so nothing widens and nothing needs correcting.
#define AVG \
	VUHADD V2.B8, V0.B8, V4.B8   \
	VADD   V4.B8, V3.B8, V3.B8   \
	VMOV   V3.B16, V0.B16

#define AVGHEAD(sub) \
	MOVD cur_base+0(FP), R0   \
	MOVD cur_len+8(FP), R3    \
	MOVD prev_base+24(FP), R1 \
	MOVD $0, R2               \
	VEOR V0.B16, V0.B16, V0.B16 \
	SUBS sub, R3, R3

// unfilterAvg4NEON reconstructs whole pixels of a four byte per pixel Average
// row and returns how many bytes it wrote. Starting with a zero makes the first
// pixel the half of prev the specification asks for.
TEXT ·unfilterAvg4NEON(SB), NOSPLIT, $0-56
	AVGHEAD($4)
	BLO done

loop:
	FMOVS (R1), F2
	FMOVS (R0), F3
	AVG
	FMOVS F3, (R0)
	ADD   $4, R0
	ADD   $4, R1
	ADD   $4, R2
	CMP   R3, R2
	BLS   loop

done:
	MOVD R2, ret+48(FP)
	RET

// unfilterAvg3NEON is unfilterAvg4NEON at three bytes per pixel.
TEXT ·unfilterAvg3NEON(SB), NOSPLIT, $0-56
	AVGHEAD($4)
	BLO done

loop:
	FMOVS (R1), F2
	FMOVS (R0), F3
	AVG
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

// unfilterAvg8NEON is the sixteen bit form.
TEXT ·unfilterAvg8NEON(SB), NOSPLIT, $0-56
	AVGHEAD($8)
	BLO done

loop:
	FMOVD (R1), F2
	FMOVD (R0), F3
	AVG
	FMOVD F3, (R0)
	ADD   $8, R0
	ADD   $8, R1
	ADD   $8, R2
	CMP   R3, R2
	BLS   loop

done:
	MOVD R2, ret+48(FP)
	RET

// unfilterAvg6NEON is unfilterAvg8NEON at six bytes per pixel.
TEXT ·unfilterAvg6NEON(SB), NOSPLIT, $0-56
	AVGHEAD($8)
	BLO done

loop:
	FMOVD (R1), F2
	FMOVD (R0), F3
	AVG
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

// One pixel of a Sub row. V0 is the pixel to the left after reconstruction and
// V3 the row's own bytes. Nothing widens and prev is not read at all.
#define SUBPIX \
	VADD V0.B8, V3.B8, V3.B8 \
	VMOV V3.B16, V0.B16

#define SUBHEAD(sub) \
	MOVD cur_base+0(FP), R0 \
	MOVD cur_len+8(FP), R3  \
	MOVD $0, R2             \
	VEOR V0.B16, V0.B16, V0.B16 \
	SUBS sub, R3, R3

// unfilterSub4NEON reconstructs whole pixels of a four byte per pixel Sub row
// and returns how many bytes it wrote.
TEXT ·unfilterSub4NEON(SB), NOSPLIT, $0-32
	SUBHEAD($4)
	BLO done

loop:
	FMOVS (R0), F3
	SUBPIX
	FMOVS F3, (R0)
	ADD  $4, R0
	ADD  $4, R2
	CMP  R3, R2
	BLS  loop

done:
	MOVD R2, ret+24(FP)
	RET

// unfilterSub3NEON is unfilterSub4NEON at three bytes per pixel.
TEXT ·unfilterSub3NEON(SB), NOSPLIT, $0-32
	SUBHEAD($4)
	BLO done

loop:
	FMOVS (R0), F3
	SUBPIX
	VMOV V3.S[0], R9
	MOVH R9, (R0)
	LSR  $16, R9, R9
	MOVB R9, 2(R0)
	ADD  $3, R0
	ADD  $3, R2
	CMP  R3, R2
	BLS  loop

done:
	MOVD R2, ret+24(FP)
	RET

// unfilterSub8NEON is the sixteen bit form.
TEXT ·unfilterSub8NEON(SB), NOSPLIT, $0-32
	SUBHEAD($8)
	BLO done

loop:
	FMOVD (R0), F3
	SUBPIX
	FMOVD F3, (R0)
	ADD  $8, R0
	ADD  $8, R2
	CMP  R3, R2
	BLS  loop

done:
	MOVD R2, ret+24(FP)
	RET

// unfilterSub6NEON is unfilterSub8NEON at six bytes per pixel.
TEXT ·unfilterSub6NEON(SB), NOSPLIT, $0-32
	SUBHEAD($8)
	BLO done

loop:
	FMOVD (R0), F3
	SUBPIX
	VMOV V3.D[0], R9
	MOVW R9, (R0)
	LSR  $32, R9, R9
	MOVH R9, 4(R0)
	ADD  $6, R0
	ADD  $6, R2
	CMP  R3, R2
	BLS  loop

done:
	MOVD R2, ret+24(FP)
	RET
