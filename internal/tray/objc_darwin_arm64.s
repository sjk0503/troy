//go:build darwin

#include "textflag.h"

// The calls into the Objective-C runtime and AppKit go through here, called by the runtime as
// a C function (see objc_darwin.go). R0 holds a callFrame:
//
//	  0  fn
//	  8  x0 ... x7     (8 × 8 bytes)
//	 72  d0 ... d7     (8 × 8 bytes)
//	136  x0, x1 after the call
//	152  d0, d1 after the call
//
// The integer and the floating point arguments go in their own registers, as the arm64 C
// calling convention has it; nothing goes on the stack.
TEXT trayCallTrampoline<>(SB),NOSPLIT|NOFRAME,$0-0
	STP.W	(R29, R30), -32(RSP)
	MOVD	RSP, R29
	MOVD	R19, 16(RSP)
	MOVD	R0, R19
	FMOVD	72(R19), F0
	FMOVD	80(R19), F1
	FMOVD	88(R19), F2
	FMOVD	96(R19), F3
	FMOVD	104(R19), F4
	FMOVD	112(R19), F5
	FMOVD	120(R19), F6
	FMOVD	128(R19), F7
	MOVD	16(R19), R1
	MOVD	24(R19), R2
	MOVD	32(R19), R3
	MOVD	40(R19), R4
	MOVD	48(R19), R5
	MOVD	56(R19), R6
	MOVD	64(R19), R7
	MOVD	8(R19), R0
	MOVD	0(R19), R16
	CALL	(R16)
	MOVD	R0, 136(R19)
	MOVD	R1, 144(R19)
	FMOVD	F0, 152(R19)
	FMOVD	F1, 160(R19)
	MOVD	16(RSP), R19
	LDP.P	32(RSP), (R29, R30)
	MOVD	$0, R0
	RET

GLOBL	·trayCallAddr(SB), RODATA, $8
DATA	·trayCallAddr(SB)/8, $trayCallTrampoline<>(SB)

// Jumps into libSystem's dlopen and dlsym.
TEXT trayDlopenTrampoline<>(SB),NOSPLIT,$0-0
	JMP	tray_libc_dlopen(SB)

GLOBL	·trayDlopenAddr(SB), RODATA, $8
DATA	·trayDlopenAddr(SB)/8, $trayDlopenTrampoline<>(SB)

TEXT trayDlsymTrampoline<>(SB),NOSPLIT,$0-0
	JMP	tray_libc_dlsym(SB)

GLOBL	·trayDlsymAddr(SB), RODATA, $8
DATA	·trayDlsymAddr(SB)/8, $trayDlsymTrampoline<>(SB)
