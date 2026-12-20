//go:build darwin

#include "textflag.h"

// The calls into the Objective-C runtime and AppKit go through here, called by the runtime as
// a C function (see objc_darwin.go). DI holds a callFrame:
//
//	  0  fn
//	  8  integer arguments (8 × 8 bytes; the first six are used here)
//	 72  floating point arguments (8 × 8 bytes, X0 ... X7)
//	136  AX, DX after the call
//	152  X0, X1 after the call
//
// The integer and the floating point arguments go in their own registers, as the System V
// calling convention has it; nothing goes on the stack. NOFRAME keeps the assembler from
// saving BP on its own: the pushes below are what keeps the stack aligned to 16 at the call.
TEXT trayCallTrampoline<>(SB),NOSPLIT|NOFRAME,$0-0
	PUSHQ	BP
	MOVQ	SP, BP
	PUSHQ	BX
	SUBQ	$8, SP
	MOVQ	DI, BX
	MOVSD	72(BX), X0
	MOVSD	80(BX), X1
	MOVSD	88(BX), X2
	MOVSD	96(BX), X3
	MOVSD	104(BX), X4
	MOVSD	112(BX), X5
	MOVSD	120(BX), X6
	MOVSD	128(BX), X7
	MOVQ	16(BX), SI
	MOVQ	24(BX), DX
	MOVQ	32(BX), CX
	MOVQ	40(BX), R8
	MOVQ	48(BX), R9
	MOVQ	8(BX), DI
	MOVQ	0(BX), R11
	// For a function with variable arguments: how many vector registers may hold one.
	MOVL	$8, AX
	CALL	R11
	MOVQ	AX, 136(BX)
	MOVQ	DX, 144(BX)
	MOVSD	X0, 152(BX)
	MOVSD	X1, 160(BX)
	ADDQ	$8, SP
	POPQ	BX
	POPQ	BP
	XORL	AX, AX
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
