//go:build amd64 && !noasm

#include "textflag.h"

// REFILL tops the bit buffer up to at least 56 bits from the eight bytes at
// the input index, which the loop has checked are there, and moves the index
// past the whole bytes it took: 7 - n/8 of them, n being the count before.
#define REFILL \
	MOVQ (SI)(R10*1), R13 \
	MOVQ R9, CX           \
	SHLQ CX, R13          \
	ORQ  R13, R8          \
	MOVL R9, R13          \
	NOTL R13              \
	ANDL $63, R13         \
	SHRL $3, R13          \
	ADDQ R13, R10         \
	ORQ  $56, R9

// DROP consumes as many bits as the low six bits of r say.
#define DROP(r) \
	MOVL r, CX  \
	SHRQ CX, R8 \
	SUBQ r, R9

// LOWBITS sets dst to the low CX bits of src.
#define LOWBITS(src, dst) \
	MOVL $1, dst   \
	SHLQ CX, dst   \
	DECQ dst       \
	ANDQ src, dst

// func inflateFastAsm(buf []byte, n, end int, src []byte, pos int, bits uint64, nbits uint, litlen *[litlenEnough]uint32, offset *[offsetEnough]uint32) (int, int, uint64, uint, int)
//
// inflateFastAsm is the loop of Decompressor.fast, symbol for symbol. It runs
// while n is at most end and eight bytes of input remain, and the caller
// guarantees fastSlack bytes of buf past end and eight bytes of src at pos. It
// returns the new state and 0 when it ran out of room, 1 at the end of the
// block, or 2 on a bad code or distance.
TEXT ·inflateFastAsm(SB), NOSPLIT, $0-144
#include "inflate_amd64.h"

#undef REFILL
#undef DROP
#undef LOWBITS

#define REFILL \
	SHLXQ R9, (SI)(R10*1), R13 \
	ORQ   R13, R8              \
	MOVL  R9, R13              \
	NOTL  R13                  \
	ANDL  $63, R13             \
	SHRL  $3, R13              \
	ADDQ  R13, R10             \
	ORQ   $56, R9

#define DROP(r) \
	SHRXQ r, R8, R8 \
	SUBQ  r, R9

#define LOWBITS(src, dst) \
	BZHIQ CX, src, dst

// inflateFastBMI2 is inflateFastAsm with the shifts of BMI2.
TEXT ·inflateFastBMI2(SB), NOSPLIT, $0-144
#include "inflate_amd64.h"
