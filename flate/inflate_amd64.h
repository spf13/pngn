// The loop of Decompressor.fast, shared by the two forms in inflate_amd64.s,
// which define REFILL, DROP and LOWBITS for their instruction sets.
//
// The bit buffer is R8. R9 counts its bits in its low six bits only: a whole
// table entry, whose low byte is the codeword length, is subtracted from it.
// The input is SI at index R10, the output DI at index R11, and the length and
// distance tables are R14 and R15. AX, BX, CX, DX, R12 and R13 are scratch.

	MOVQ buf_base+0(FP), DI
	MOVQ n+24(FP), R11
	MOVQ src_base+40(FP), SI
	MOVQ pos+64(FP), R10
	MOVQ bits+72(FP), R8
	MOVQ nbits+80(FP), R9
	MOVQ litlen+88(FP), R14
	MOVQ offset+96(FP), R15

	REFILL
	MOVQ R8, AX
	ANDQ $0x7ff, AX
	MOVL (R14)(AX*4), AX

loop:
	CMPQ R11, end+32(FP)
	JGT  out
	LEAQ 8(R10), CX
	CMPQ CX, src_len+48(FP)
	JGT  out

	TESTL $0xf000, AX
	JNE   not_literal

literal:
	// Up to three literals per refill, the last one stored after it.
	MOVL AX, BX
	SHRL $16, BX
	DROP(AX)
	MOVQ R8, AX
	ANDQ $0x7ff, AX
	MOVL (R14)(AX*4), AX

lit_have:
	// BX holds a literal to store and AX the entry that follows it.
	TESTL $0xf000, AX
	JNE   lit_store

	MOVB BX, (DI)(R11*1)
	INCQ R11
	MOVL AX, BX
	SHRL $16, BX
	DROP(AX)
	MOVQ R8, AX
	ANDQ $0x7ff, AX
	MOVL (R14)(AX*4), AX
	TESTL $0xf000, AX
	JNE   lit_store

	MOVB BX, (DI)(R11*1)
	INCQ R11
	MOVL AX, BX
	SHRL $16, BX
	DROP(AX)
	MOVQ R8, AX
	ANDQ $0x7ff, AX
	MOVL (R14)(AX*4), AX

lit_store:
	REFILL
	MOVB BX, (DI)(R11*1)
	INCQ R11
	JMP  loop

not_literal:
	MOVL AX, DX
	SHRL $12, DX
	ANDL $15, DX
	CMPL DX, $3
	JNE  litlen_root

	// A subtable, indexed by the bits past the root's eleven.
	MOVL AX, CX
	SHRL $8, CX
	ANDL $15, CX
	MOVQ R8, R12
	SHRQ $11, R12
	LOWBITS(R12, DX)
	SHRL $16, AX
	ADDL DX, AX
	MOVL (R14)(AX*4), AX
	SHRQ $11, R8
	SUBQ $11, R9
	MOVL AX, DX
	SHRL $12, DX
	ANDL $15, DX
	TESTL DX, DX
	JNE  litlen_root

	// A literal from a subtable goes through the same bundling as one from
	// the root, so that the two forms of the loop stop at the same symbol
	// when the input runs out.
	MOVL AX, BX
	SHRL $16, BX
	DROP(AX)
	MOVQ R8, AX
	ANDQ $0x7ff, AX
	MOVL (R14)(AX*4), AX
	JMP  lit_have

litlen_root:
	DROP(AX)
	CMPL DX, $1
	JEQ  eob
	CMPL DX, $2
	JNE  corrupt

	// The length, with its extra bits.
	MOVL AX, BX
	SHRL $16, BX
	MOVL AX, CX
	SHRL $8, CX
	ANDL $15, CX
	LOWBITS(R8, DX)
	ADDQ DX, BX
	DROP(CX)

	// The distance code.
	MOVQ R8, AX
	ANDQ $0xff, AX
	MOVL (R15)(AX*4), AX
	MOVL AX, DX
	SHRL $12, DX
	ANDL $15, DX
	CMPL DX, $3
	JNE  dist_root

	MOVL AX, CX
	SHRL $8, CX
	ANDL $15, CX
	MOVQ R8, R12
	SHRQ $8, R12
	LOWBITS(R12, DX)
	SHRL $16, AX
	ADDL DX, AX
	MOVL (R15)(AX*4), AX
	SHRQ $8, R8
	SUBQ $8, R9
	MOVL AX, DX
	SHRL $12, DX
	ANDL $15, DX

dist_root:
	DROP(AX)
	CMPL DX, $2
	JNE  corrupt

	// The distance, with its extra bits.
	MOVL AX, DX
	SHRL $16, DX
	MOVL AX, CX
	SHRL $8, CX
	ANDL $15, CX
	LOWBITS(R8, AX)
	ADDQ AX, DX
	DROP(CX)

	CMPQ DX, R11
	JGT  corrupt

	REFILL

	// Copy BX bytes from DX back. R13 reads, CX writes, sixteen bytes at a
	// time: what a block writes past the end of the match is rewritten later,
	// and fastSlack leaves room for it.
	LEAQ (DI)(R11*1), CX
	MOVQ CX, R13
	SUBQ DX, R13
	ADDQ BX, R11
	CMPQ DX, BX
	JB   overlap

copy16:
	MOVOU (R13), X0
	MOVOU X0, (CX)
	ADDQ  $16, R13
	ADDQ  $16, CX
	SUBQ  $16, BX
	JG    copy16
	JMP   copied

overlap:
	// The match overlaps itself. Copy what lies between R13 and CX, which
	// repeats with the period of the distance, and so double it each round;
	// loading only bytes written a round before keeps clear of stores still
	// in flight, which word copies at the distance itself run into.
	MOVQ DX, R12

chunk:
	CMPQ R12, BX
	JLE  chunk_ok
	MOVQ BX, R12

chunk_ok:
	LEAQ (CX)(R12*1), DX
	SUBQ R12, BX
	MOVQ R13, AX

block:
	MOVOU (AX), X0
	MOVOU X0, (CX)
	ADDQ  $16, AX
	ADDQ  $16, CX
	SUBQ  $16, R12
	JG    block

	MOVQ  DX, CX
	TESTQ BX, BX
	JLE   copied
	MOVQ  CX, R12
	SUBQ  R13, R12
	JMP   chunk

copied:
	MOVQ R8, AX
	ANDQ $0x7ff, AX
	MOVL (R14)(AX*4), AX
	JMP  loop

out:
	MOVQ $0, AX
	JMP  ret

eob:
	MOVQ $1, AX
	JMP  ret

corrupt:
	MOVQ $2, AX

ret:
	ANDQ $63, R9
	MOVQ R11, ret+104(FP)
	MOVQ R10, ret1+112(FP)
	MOVQ R8, ret2+120(FP)
	MOVQ R9, ret3+128(FP)
	MOVQ AX, ret4+136(FP)
	RET
