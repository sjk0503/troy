//go:build darwin

#include "textflag.h"

// Jumps into libSystem's getattrlist. See spelling_darwin.go.
TEXT getattrlistTrampoline<>(SB),NOSPLIT,$0-0
	JMP	libc_getattrlist(SB)

GLOBL	·getattrlistTrampolineAddr(SB), RODATA, $8
DATA	·getattrlistTrampolineAddr(SB)/8, $getattrlistTrampoline<>(SB)
