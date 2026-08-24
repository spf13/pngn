//go:build arm64 && !noasm

#include "textflag.h"
#include "neon_arm64.h"

// One pixel: V0 left, V1 above left, V2 above, V3 own bytes. V2 and V3 become
// the next V1 and V0.
#define PAETH \
	VUXTL V2.B8, V2.H8           \
	VUXTL V3.B8, V3.H8           \
	SMIN8H(2, 0, 4)              \
	SMAX8H(2, 0, 5)              \
	VADD  V1.H8, V1.H8, V6.H8    \
	VADD  V1.H8, V6.H8, V6.H8    \
	VSUB  V4.H8, V6.H8, V6.H8    \
	VSUB  V5.H8, V6.H8, V6.H8    \
	CMGE8H(5, 6, 7)              \
	VMOV  V7.B16, V8.B16         \
	VBSL  V1.B16, V4.B16, V8.B16 \
	CMGE8H(6, 4, 7)              \
	VBSL  V8.B16, V5.B16, V7.B16 \
	VADD  V7.B16, V3.B16, V3.B16 \
	VMOV  V2.B16, V1.B16         \
	VMOV  V3.B16, V0.B16         \
	XTN8B(3, 3)

#define PAETHHEAD(sub) \
	MOVD cur_base+0(FP), R0   \
	MOVD cur_len+8(FP), R3    \
	MOVD prev_base+24(FP), R1 \
	MOVD $0, R2               \
	VEOR V0.B16, V0.B16, V0.B16 \
	VEOR V1.B16, V1.B16, V1.B16 \
	SUBS sub, R3, R3

// unfilterPaeth4NEON reconstructs a Paeth row at four bytes per pixel.
TEXT ·unfilterPaeth4NEON(SB), NOSPLIT, $0-56
	PAETHHEAD($4)
	BLO done

loop:
	FMOVS (R1), F2
	FMOVS (R0), F3
	PAETH
	FMOVS F3, (R0)
	ADD   $4, R0
	ADD   $4, R1
	ADD   $4, R2
	CMP   R3, R2
	BLS   loop

done:
	MOVD R2, ret+48(FP)
	RET

// unfilterPaeth3NEON is unfilterPaeth4NEON at three bytes per pixel.
TEXT ·unfilterPaeth3NEON(SB), NOSPLIT, $0-56
	PAETHHEAD($4)
	BLO done

loop:
	FMOVS (R1), F2
	FMOVS (R0), F3
	PAETH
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

// unfilterPaeth8NEON is the sixteen bit form.
TEXT ·unfilterPaeth8NEON(SB), NOSPLIT, $0-56
	PAETHHEAD($8)
	BLO done

loop:
	FMOVD (R1), F2
	FMOVD (R0), F3
	PAETH
	FMOVD F3, (R0)
	ADD   $8, R0
	ADD   $8, R1
	ADD   $8, R2
	CMP   R3, R2
	BLS   loop

done:
	MOVD R2, ret+48(FP)
	RET

// unfilterPaeth6NEON is unfilterPaeth8NEON at six bytes per pixel.
TEXT ·unfilterPaeth6NEON(SB), NOSPLIT, $0-56
	PAETHHEAD($8)
	BLO done

loop:
	FMOVD (R1), F2
	FMOVD (R0), F3
	PAETH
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

// unfilterUpNEON adds prev into cur over thirty-two byte blocks.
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

// One pixel of an Average row: V0 left, V2 above, V3 own bytes.
#define AVG \
	UHADD8B(2, 0, 4)             \
	VADD   V4.B8, V3.B8, V3.B8   \
	VMOV   V3.B16, V0.B16

#define AVGHEAD(sub) \
	MOVD cur_base+0(FP), R0   \
	MOVD cur_len+8(FP), R3    \
	MOVD prev_base+24(FP), R1 \
	MOVD $0, R2               \
	VEOR V0.B16, V0.B16, V0.B16 \
	SUBS sub, R3, R3

// unfilterAvg4NEON reconstructs an Average row at four bytes per pixel.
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

// One pixel of a Sub row: V0 left, V3 own bytes. prev is not read.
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
