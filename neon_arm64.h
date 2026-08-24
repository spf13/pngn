#ifndef PNGN_NEON_ARM64_H
#define PNGN_NEON_ARM64_H

// Mnemonics the assembler gained only in Go 1.27, encoded by hand so the
// package builds on the Go the boards run. Operands are in the assembler's
// order: Vm, Vn, Vd.

#define SMIN8H(m, n, d)   WORD $(0x4e606c00 | ((m) << 16) | ((n) << 5) | (d))
#define SMAX8H(m, n, d)   WORD $(0x4e606400 | ((m) << 16) | ((n) << 5) | (d))
#define CMGE8H(m, n, d)   WORD $(0x4e603c00 | ((m) << 16) | ((n) << 5) | (d))
#define UHADD8B(m, n, d)  WORD $(0x2e200400 | ((m) << 16) | ((n) << 5) | (d))
#define UHADD16B(m, n, d) WORD $(0x6e200400 | ((m) << 16) | ((n) << 5) | (d))
#define XTN8B(n, d)       WORD $(0x0e212800 | ((n) << 5) | (d))
#define XTN2_16B(n, d)    WORD $(0x4e212800 | ((n) << 5) | (d))

#endif
