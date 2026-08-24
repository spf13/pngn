// The Paeth predictor, shared by the selection sums and the forward filters.
// V21 min(a,b), V22 max(a,b), V20 above left, result V23 as bytes.

#define PAETHRVV(vl) \
	VMINUVV   V19, V18, V21          \
	VMAXUVV   V19, V18, V22          \
	VSETVLI   vl, E16, M2, TA, MA, X16 \
	VZEXTVF2  V21, V2                \
	VZEXTVF2  V22, V4                \
	VZEXTVF2  V20, V6                \
	VADDVV    V6, V6, V8             \
	VADDVV    V6, V8, V8             \
	VSUBVV    V2, V8, V8             \
	VSUBVV    V4, V8, V8             \
	VMSLEVV   V8, V4, V0             \
	VMERGEVVM V2, V6, V0, V10        \
	VMSLEVV   V2, V8, V0             \
	VMERGEVVM V4, V10, V0, V10       \
	VSETVLI   vl, E8, M1, TA, MA, X16 \
	VNSRLWI   $0, V10, V23
