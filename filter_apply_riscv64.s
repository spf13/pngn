//go:build riscv64 && riscv64.rva23u64 && !noasm

#include "textflag.h"
#include "paeth_riscv64.h"

// filterDiffRVV writes a-b. Filtering reads the row rather than its own output,
// so the vector length is whatever the machine has.
TEXT ·filterDiffRVV(SB), NOSPLIT, $0-80
	MOV dst_base+0(FP), X11
	MOV dst_len+8(FP), X12
	MOV a_base+24(FP), X13
	MOV b_base+48(FP), X14
	MOV $0, X17

loop:
	VSETVLI X12, E8, M8, TA, MA, X15
	VLE8V   (X13), V8
	VLE8V   (X14), V16
	VSUBVV  V16, V8, V8
	VSE8V   V8, (X11)

	ADD  X15, X11, X11
	ADD  X15, X13, X13
	ADD  X15, X14, X14
	ADD  X15, X17, X17
	SUB  X15, X12, X12
	BNEZ X12, loop

	MOV X17, ret+72(FP)
	RET

// filterAvgRVV writes v - (a+b)/2. The halving add is (a&b) + ((a^b)>>1), which
// is exact and stays in bytes, so it needs no widening and no change of length.
TEXT ·filterAvgRVV(SB), NOSPLIT, $0-104
	MOV dst_base+0(FP), X11
	MOV dst_len+8(FP), X12
	MOV v_base+24(FP), X13
	MOV a_base+48(FP), X14
	MOV b_base+72(FP), X19
	MOV $0, X17

loop:
	VSETVLI X12, E8, M8, TA, MA, X15
	VLE8V   (X13), V8
	VLE8V   (X14), V16
	VLE8V   (X19), V24
	VANDVV  V24, V16, V0
	VXORVV  V24, V16, V16
	VSRLVI  $1, V16, V16
	VADDVV  V0, V16, V16
	VSUBVV  V16, V8, V8
	VSE8V   V8, (X11)

	ADD  X15, X11, X11
	ADD  X15, X13, X13
	ADD  X15, X14, X14
	ADD  X15, X19, X19
	ADD  X15, X17, X17
	SUB  X15, X12, X12
	BNEZ X12, loop

	MOV X17, ret+96(FP)
	RET

// filterPaethRVV writes v - paeth(a, b, c).
TEXT ·filterPaethRVV(SB), NOSPLIT, $0-128
	MOV dst_base+0(FP), X11
	MOV dst_len+8(FP), X12
	MOV v_base+24(FP), X13
	MOV a_base+48(FP), X14
	MOV b_base+72(FP), X19
	MOV c_base+96(FP), X20
	MOV $0, X17

loop:
	VSETVLI X12, E8, M1, TA, MA, X15
	VLE8V   (X13), V16
	VLE8V   (X14), V18
	VLE8V   (X19), V19
	VLE8V   (X20), V20

	PAETHRVV(X15)

	VSUBVV V23, V16, V16
	VSE8V  V16, (X11)

	ADD  X15, X11, X11
	ADD  X15, X13, X13
	ADD  X15, X14, X14
	ADD  X15, X19, X19
	ADD  X15, X20, X20
	ADD  X15, X17, X17
	SUB  X15, X12, X12
	BNEZ X12, loop

	MOV X17, ret+120(FP)
	RET
