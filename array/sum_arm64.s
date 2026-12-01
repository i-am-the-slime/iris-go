//go:build arm64

#include "textflag.h"

// Adapted from gopurs runtime/simd_arm64.s sumInt32Asm (MIT, Copyright (c) 2026 0x1;
// see THIRD_PARTY_NOTICES): the same NEON loop over 64-bit lanes.

// func sumIntsAsm(ptr *int, n int) int
TEXT ·sumIntsAsm(SB), NOSPLIT, $0-24
	MOVD	ptr+0(FP), R0
	MOVD	n+8(FP), R1
	VEOR	V0.B16, V0.B16, V0.B16
	SUBS	$16, R1, R1
	BLT	sum_restore16
	VEOR	V1.B16, V1.B16, V1.B16
	VEOR	V2.B16, V2.B16, V2.B16
	VEOR	V3.B16, V3.B16, V3.B16
	VEOR	V16.B16, V16.B16, V16.B16
	VEOR	V17.B16, V17.B16, V17.B16
	VEOR	V18.B16, V18.B16, V18.B16
	VEOR	V19.B16, V19.B16, V19.B16

sum_loop16:
	VLD1.P	64(R0), [V4.D2, V5.D2, V6.D2, V7.D2]
	VLD1.P	64(R0), [V20.D2, V21.D2, V22.D2, V23.D2]
	VADD	V4.D2, V0.D2, V0.D2
	VADD	V5.D2, V1.D2, V1.D2
	VADD	V6.D2, V2.D2, V2.D2
	VADD	V7.D2, V3.D2, V3.D2
	VADD	V20.D2, V16.D2, V16.D2
	VADD	V21.D2, V17.D2, V17.D2
	VADD	V22.D2, V18.D2, V18.D2
	VADD	V23.D2, V19.D2, V19.D2
	SUBS	$16, R1, R1
	BGE	sum_loop16

	VADD	V16.D2, V0.D2, V0.D2
	VADD	V17.D2, V1.D2, V1.D2
	VADD	V18.D2, V2.D2, V2.D2
	VADD	V19.D2, V3.D2, V3.D2
	VADD	V1.D2, V0.D2, V0.D2
	VADD	V3.D2, V2.D2, V2.D2
	VADD	V2.D2, V0.D2, V0.D2

sum_restore16:
	ADD	$16, R1
	VMOV	V0.D[0], R2
	VMOV	V0.D[1], R3
	ADD	R3, R2, R2

sum_tail1:
	CBZ	R1, sum_done
	MOVD.P	8(R0), R4
	ADD	R4, R2, R2
	SUB	$1, R1
	B	sum_tail1

sum_done:
	MOVD	R2, ret+16(FP)
	RET
