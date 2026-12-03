//go:build darwin

#include "textflag.h"

// Jumps into libSystem's getattrlist. See acl_darwin.go.
TEXT clientsGetattrlistTrampoline<>(SB),NOSPLIT,$0-0
	JMP	clients_libc_getattrlist(SB)

GLOBL	·clientsGetattrlistAddr(SB), RODATA, $8
DATA	·clientsGetattrlistAddr(SB)/8, $clientsGetattrlistTrampoline<>(SB)
