//go:build !darwin

package core

// platformSettings are applied to every connection a store opens, after the common ones.
// Elsewhere fsync and FlushFileBuffers already flush the drive, so there is nothing to add.
const platformSettings = ""
