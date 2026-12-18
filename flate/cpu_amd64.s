//go:build amd64 && !noasm

#include "textflag.h"

// cpuidAVX2 reports AVX2 support and that the OS saves the YMM state.
TEXT ·cpuidAVX2(SB), NOSPLIT, $0-1
	MOVL $0, AX
	CPUID
	CMPL AX, $7
	JL   no_avx2

	MOVL $1, AX
	MOVL $0, CX
	CPUID
	BTL  $27, CX           // OSXSAVE
	JNC  no_avx2

	BTL  $28, CX           // AVX
	JNC  no_avx2

	MOVL   $0, CX
	XGETBV                 // XCR0 bits 1 and 2
	ANDL   $6, AX
	CMPL   AX, $6
	JNE    no_avx2

	MOVL $7, AX
	MOVL $0, CX
	CPUID
	BTL  $5, BX
	JNC  no_avx2

	MOVB $1, ret+0(FP)
	RET

no_avx2:
	MOVB $0, ret+0(FP)
	RET

// cpuidSSE41 reports SSSE3 and SSE4.1, the GOAMD64=v2 baseline.
TEXT ·cpuidSSE41(SB), NOSPLIT, $0-1
	MOVL $1, AX
	MOVL $0, CX
	CPUID
	ANDL $0x00080200, CX   // bit 9 SSSE3, bit 19 SSE4.1
	CMPL CX, $0x00080200
	JNE  no_sse

	MOVB $1, ret+0(FP)
	RET

no_sse:
	MOVB $0, ret+0(FP)
	RET

// cpuidBMI2 reports BMI2, for SHLX, SHRX and BZHI.
TEXT ·cpuidBMI2(SB), NOSPLIT, $0-1
	MOVL $0, AX
	CPUID
	CMPL AX, $7
	JL   no_bmi2

	MOVL $7, AX
	MOVL $0, CX
	CPUID
	BTL  $8, BX
	JNC  no_bmi2

	MOVB $1, ret+0(FP)
	RET

no_bmi2:
	MOVB $0, ret+0(FP)
	RET
