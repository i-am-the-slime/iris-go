//go:build arm64

#include "textflag.h"

// Adapted from gopurs's isNonIncreasingInt32Asm in runtime/simd_arm64.s (MIT, Copyright (c)
// 2026 0x1; see THIRD_PARTY_NOTICES): each element compared with the one after it, which a lane
// shift of the previous register pair supplies, over 64-bit instead of 32-bit lanes.

// The pairs xs[j], xs[j+1] for j < 64*rounds, from the registers holding xs[i:i+2] (P) and the
// eight elements after them: STEP(prev, next, into) sets into's lanes where the pair is out of
// order.
#define PAIRS(STEP) \
	MOVD	ptr+0(FP), R0 \
	MOVD	rounds+8(FP), R2 \
	VLD1.P	16(R0), [V8.D2] \
round: \
	VEOR	V24.B16, V24.B16, V24.B16 \
	MOVD	$8, R5 \
eighth: \
	VLD1.P	64(R0), [V0.D2, V1.D2, V2.D2, V3.D2] \
	VEXT	$8, V0.B16, V8.B16, V4.B16 \
	VEXT	$8, V1.B16, V0.B16, V5.B16 \
	VEXT	$8, V2.B16, V1.B16, V6.B16 \
	VEXT	$8, V3.B16, V2.B16, V7.B16 \
	STEP(V8, V4) \
	STEP(V0, V5) \
	STEP(V1, V6) \
	STEP(V2, V7) \
	VORR	V4.B16, V5.B16, V4.B16 \
	VORR	V6.B16, V7.B16, V6.B16 \
	VORR	V4.B16, V6.B16, V4.B16 \
	VORR	V4.B16, V24.B16, V24.B16 \
	VORR	V3.B16, V3.B16, V8.B16 \
	SUBS	$1, R5, R5 \
	BNE	eighth \
	VMOV	V24.D[0], R3 \
	VMOV	V24.D[1], R4 \
	ORR	R3, R4, R3 \
	CBNZ	R3, found \
	SUBS	$1, R2, R2 \
	BNE	round \
	MOVD	$0, R3 \
	MOVB	R3, ret+16(FP) \
	RET \
found: \
	MOVD	$1, R3 \
	MOVB	R3, ret+16(FP) \
	RET

#define RISES(prev, next) VCMGT prev.D2, next.D2, next.D2
#define FALLS(prev, next) VCMGT next.D2, prev.D2, next.D2

// func anyRiseAsm(ptr *int, rounds int) bool
TEXT ·anyRiseAsm(SB), NOSPLIT, $0-17
	PAIRS(RISES)

// func anyFallAsm(ptr *int, rounds int) bool
TEXT ·anyFallAsm(SB), NOSPLIT, $0-17
	PAIRS(FALLS)
