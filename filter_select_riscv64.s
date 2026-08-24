//go:build riscv64 && riscv64.rva23u64 && !noasm

#include "textflag.h"

// sumAbsRVV sums min(v, 256-v) over whole vector length blocks of p.
TEXT ·sumAbsRVV(SB), NOSPLIT, $0-40
	MOV p_base+0(FP), X11
	MOV p_len+8(FP), X12

	MOV     $0, X17
	VSETVLI X0, E8, M1, TA, MA, X15
	BLTU    X12, X15, done

	VSETVLI X15, E32, M4, TA, MA, X16
	VMVVX   X0, V0

loop:
	VSETVLI X15, E8, M1, TA, MA, X16
	VLE8V   (X11), V16
	VRSUBVX X0, V16, V17
	VMINUVV V17, V16, V16

	VSETVLI  X15, E32, M4, TA, MA, X16
	VZEXTVF4 V16, V20
	VADDVV   V20, V0, V0

	ADD  X15, X11, X11
	ADD  X15, X17, X17
	SUB  X15, X12, X12
	BGEU X12, X15, loop

	VMVVX     X0, V20
	VREDSUMVS V20, V0, V20
	VMVXS     V20, X18

	MOV X18, ret+24(FP)
	MOV X17, ret1+32(FP)
	RET

done:
	MOV $0, X18
	MOV X18, ret+24(FP)
	MOV X17, ret1+32(FP)
	RET

// sumDiffRVV sums min(d, 256-d) for d = a-b over whole vector length blocks.
TEXT ·sumDiffRVV(SB), NOSPLIT, $0-64
	MOV a_base+0(FP), X11
	MOV a_len+8(FP), X12
	MOV b_base+24(FP), X13

	MOV     $0, X17
	VSETVLI X0, E8, M1, TA, MA, X15
	BLTU    X12, X15, done

	VSETVLI X15, E32, M4, TA, MA, X16
	VMVVX   X0, V0

loop:
	VSETVLI X15, E8, M1, TA, MA, X16
	VLE8V   (X11), V16
	VLE8V   (X13), V18
	VSUBVV  V18, V16, V16
	VRSUBVX X0, V16, V17
	VMINUVV V17, V16, V16

	VSETVLI  X15, E32, M4, TA, MA, X16
	VZEXTVF4 V16, V20
	VADDVV   V20, V0, V0

	ADD  X15, X11, X11
	ADD  X15, X13, X13
	ADD  X15, X17, X17
	SUB  X15, X12, X12
	BGEU X12, X15, loop

	VMVVX     X0, V20
	VREDSUMVS V20, V0, V20
	VMVXS     V20, X18

	MOV X18, ret+48(FP)
	MOV X17, ret1+56(FP)
	RET

done:
	MOV $0, X18
	MOV X18, ret+48(FP)
	MOV X17, ret1+56(FP)
	RET

// sumAvgRVV sums min(d, 256-d) for d = v - (a+b)/2 over vector length blocks.
TEXT ·sumAvgRVV(SB), NOSPLIT, $0-88
	MOV v_base+0(FP), X11
	MOV v_len+8(FP), X12
	MOV a_base+24(FP), X13
	MOV b_base+48(FP), X14

	MOV     $0, X17
	VSETVLI X0, E8, M1, TA, MA, X15
	BLTU    X12, X15, done

	VSETVLI X15, E32, M4, TA, MA, X16
	VMVVX   X0, V0

loop:
	VSETVLI  X15, E8, M1, TA, MA, X16
	VLE8V    (X11), V16
	VLE8V    (X13), V18
	VLE8V    (X14), V19
	VWADDUVV V19, V18, V24
	VNSRLWI  $1, V24, V17
	VSUBVV   V17, V16, V16
	VRSUBVX  X0, V16, V17
	VMINUVV  V17, V16, V16

	VSETVLI  X15, E32, M4, TA, MA, X16
	VZEXTVF4 V16, V20
	VADDVV   V20, V0, V0

	ADD  X15, X11, X11
	ADD  X15, X13, X13
	ADD  X15, X14, X14
	ADD  X15, X17, X17
	SUB  X15, X12, X12
	BGEU X12, X15, loop

	VMVVX     X0, V20
	VREDSUMVS V20, V0, V20
	VMVXS     V20, X18

	MOV X18, ret+72(FP)
	MOV X17, ret1+80(FP)
	RET

done:
	MOV $0, X18
	MOV X18, ret+72(FP)
	MOV X17, ret1+80(FP)
	RET

// sumPaethRVV sums min(d, 256-d) for d = v - paeth(a, b, c) over vector length
// blocks. The predictor needs nine bits, so it runs widened to halfwords.
TEXT ·sumPaethRVV(SB), NOSPLIT, $0-112
	MOV v_base+0(FP), X11
	MOV v_len+8(FP), X12
	MOV a_base+24(FP), X13
	MOV b_base+48(FP), X14
	MOV c_base+72(FP), X19

	MOV     $0, X17
	VSETVLI X0, E8, M1, TA, MA, X15
	BLTU    X12, X15, done

	VSETVLI X15, E32, M4, TA, MA, X16
	VMVVX   X0, V28

loop:
	VSETVLI X15, E8, M1, TA, MA, X16
	VLE8V   (X11), V16
	VLE8V   (X13), V18
	VLE8V   (X14), V19
	VLE8V   (X19), V20
	VMINUVV V19, V18, V21
	VMAXUVV V19, V18, V22

	VSETVLI   X15, E16, M2, TA, MA, X16
	VZEXTVF2  V21, V2
	VZEXTVF2  V22, V4
	VZEXTVF2  V20, V6
	VADDVV    V6, V6, V8
	VADDVV    V6, V8, V8
	VSUBVV    V2, V8, V8
	VSUBVV    V4, V8, V8
	VMSLEVV   V8, V4, V0
	VMERGEVVM V2, V6, V0, V10
	VMSLEVV   V2, V8, V0
	VMERGEVVM V4, V10, V0, V10

	VSETVLI X15, E8, M1, TA, MA, X16
	VNSRLWI $0, V10, V23
	VSUBVV  V23, V16, V16
	VRSUBVX X0, V16, V17
	VMINUVV V17, V16, V16

	VSETVLI  X15, E32, M4, TA, MA, X16
	VZEXTVF4 V16, V24
	VADDVV   V24, V28, V28

	ADD  X15, X11, X11
	ADD  X15, X13, X13
	ADD  X15, X14, X14
	ADD  X15, X19, X19
	ADD  X15, X17, X17
	SUB  X15, X12, X12
	BGEU X12, X15, loop

	VMVVX     X0, V24
	VREDSUMVS V24, V28, V24
	VMVXS     V24, X18

	MOV X18, ret+96(FP)
	MOV X17, ret1+104(FP)
	RET

done:
	MOV $0, X18
	MOV X18, ret+96(FP)
	MOV X17, ret1+104(FP)
	RET
